package app

import (
	"context"
	"fmt"
	"strings"
	"time"

	"maidkit/internal/model"

	"src.solsynth.dev/islandui/iuf/blueprints/iui"
	s "src.solsynth.dev/islandui/iuf/style"
	"src.solsynth.dev/islandui/iuf/ui"
)

// crontabTabState holds the crontab job editor and busy state.
type crontabTabState struct {
	busy *ui.Signal[bool]

	dialogOpen *ui.Signal[bool]
	editIndex  *ui.Signal[int]
	minute     *ui.Signal[string]
	hour       *ui.Signal[string]
	dayOfMonth *ui.Signal[string]
	month      *ui.Signal[string]
	dayOfWeek  *ui.Signal[string]
	command    *ui.Signal[string]
	formError  *ui.Signal[string]
}

func newCrontabTabState() *crontabTabState {
	return &crontabTabState{
		busy:       ui.NewSignal(false),
		dialogOpen: ui.NewSignal(false),
		editIndex:  ui.NewSignal(-1),
		minute:     ui.NewSignal("0"),
		hour:       ui.NewSignal("*"),
		dayOfMonth: ui.NewSignal("*"),
		month:      ui.NewSignal("*"),
		dayOfWeek:  ui.NewSignal("*"),
		command:    ui.NewSignal(""),
		formError:  ui.NewSignal(""),
	}
}

func crontabStateFor(st *serverDetailState) *crontabTabState {
	return st.extraFor("crontab", func() any { return newCrontabTabState() }).(*crontabTabState)
}

func (cs *crontabTabState) draftFromSignals() cronJobDraft {
	return cronJobDraft{
		Minute:     cs.minute.Peek(),
		Hour:       cs.hour.Peek(),
		DayOfMonth: cs.dayOfMonth.Peek(),
		Month:      cs.month.Peek(),
		DayOfWeek:  cs.dayOfWeek.Peek(),
		Command:    cs.command.Peek(),
	}
}

// openCronJobDialog opens the add/edit sheet. jobIndex < 0 adds a new job.
func (a *App) openCronJobDialog(st *serverDetailState, jobIndex int, entry cronEntry) {
	cs := crontabStateFor(st)
	if cs.busy.Peek() {
		return
	}
	if jobIndex < 0 {
		cs.minute.Set("0")
		cs.hour.Set("*")
		cs.dayOfMonth.Set("*")
		cs.month.Set("*")
		cs.dayOfWeek.Set("*")
		cs.command.Set("")
	} else if strings.HasPrefix(entry.Minute, "@") {
		cs.minute.Set(entry.Minute)
		cs.hour.Set("*")
		cs.dayOfMonth.Set("*")
		cs.month.Set("*")
		cs.dayOfWeek.Set("*")
		cs.command.Set(entry.Command)
	} else {
		orStar := func(v string) string {
			if strings.TrimSpace(v) == "" {
				return "*"
			}
			return v
		}
		cs.minute.Set(orStar(entry.Minute))
		cs.hour.Set(orStar(entry.Hour))
		cs.dayOfMonth.Set(orStar(entry.DayOfMonth))
		cs.month.Set(orStar(entry.Month))
		cs.dayOfWeek.Set(orStar(entry.DayOfWeek))
		cs.command.Set(entry.Command)
	}
	cs.editIndex.Set(jobIndex)
	cs.formError.Set("")
	cs.dialogOpen.Set(true)
}

func (a *App) submitCronJobDialog(srv model.Server, st *serverDetailState) {
	cs := crontabStateFor(st)
	if cs.busy.Peek() {
		return
	}
	draft := cs.draftFromSignals().trimmed()
	if msg := validateCronJob(draft); msg != "" {
		cs.formError.Set(msg)
		return
	}
	doc := st.cronDocument.Peek()
	if doc == nil {
		return
	}
	entry := cronJobEntry(draft)
	index := cs.editIndex.Peek()
	var next crontabDocument
	success := "Cron job added"
	if index >= 0 {
		next = doc.replacingJob(index, entry)
		success = "Cron job updated"
	} else {
		next = doc.addingJob(entry)
	}
	cs.formError.Set("")
	cs.dialogOpen.Set(false)
	a.persistCronDocument(srv, st, next, success)
}

// requestCronJobDelete confirms removing a job before installing the new
// crontab.
func (a *App) requestCronJobDelete(srv model.Server, st *serverDetailState, jobIndex int, entry cronEntry) {
	cs := crontabStateFor(st)
	if cs.busy.Peek() {
		return
	}
	command := entry.Command
	if command == "" {
		command = entry.Raw
	}
	body := fmt.Sprintf("Remove this job from %s's crontab?\n\n%s", srv.Username, command)
	if summary := entry.scheduleSummary(); summary != "" {
		body += "\n" + summary
	}
	a.openConfirm("Remove cron job?", body, "Remove", iui.ToneDanger, func() {
		a.confirmOpen.Set(false)
		doc := st.cronDocument.Peek()
		if doc == nil {
			return
		}
		a.persistCronDocument(srv, st, doc.removingJob(jobIndex), "Cron job removed")
	})
}

// persistCronDocument installs (or removes) the user's crontab and updates the
// tab state on success.
func (a *App) persistCronDocument(srv model.Server, st *serverDetailState, doc crontabDocument, success string) {
	cs := crontabStateFor(st)
	if cs.busy.Peek() {
		return
	}
	cs.busy.Set(true)
	cmd, remove := cronInstallCommand(doc)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		out, rc, err := a.detailRunCaptured(ctx, srv, st, cmd)
		a.post(func() {
			cs.busy.Set(false)
			if err != nil {
				a.notify(iui.ToneDanger, "Crontab update failed: "+err.Error())
				return
			}
			if rc != 0 {
				msg := strings.TrimSpace(out)
				if remove && strings.Contains(strings.ToLower(msg), "no crontab") {
					next := crontabDocument{Exists: false}
					st.cronDocument.Set(&next)
					a.notify(iui.ToneSuccess, success)
					return
				}
				if msg == "" {
					msg = fmt.Sprintf("command exited with code %d", rc)
				}
				a.notify(iui.ToneDanger, "Crontab update failed: "+msg)
				return
			}
			next := doc
			st.cronDocument.Set(&next)
			a.notify(iui.ToneSuccess, success)
		})
	}()
}

func (a *App) crontabJobDialog(srv model.Server, st *serverDetailState, cs *crontabTabState) {
	p := a.colors
	appDialog(cs.dialogOpen, iui.DialogOptions{
		Title:     "Cron job",
		MaxWidth:  560,
		MaxHeight: 640,
		OnClose:   func() { cs.dialogOpen.Set(false) },
	}, func() {
		ui.Dynamic(func() {
			editing := cs.editIndex.Get() >= 0
			busy := cs.busy.Get()
			errMsg := cs.formError.Get()
			draft := cronJobDraft{
				Minute:     cs.minute.Get(),
				Hour:       cs.hour.Get(),
				DayOfMonth: cs.dayOfMonth.Get(),
				Month:      cs.month.Get(),
				DayOfWeek:  cs.dayOfWeek.Get(),
				Command:    cs.command.Get(),
			}
			heading := "Add cron job"
			submitLabel := "Add job"
			if editing {
				heading = "Edit cron job"
				submitLabel = "Save"
			}
			col := ui.Column().Style(s.Of(s.Width(s.Fill), s.Gap(10)))
			col.Children(func() {
				ui.Text(heading).Style(s.Of(
					s.Font(uiFontSans), s.FontSize(14), s.FontWeight(s.Bold), s.TextColor(p.OnSurface),
				))
				ui.Text("Schedule").Style(s.Of(
					s.Font(uiFontSans), s.FontSize(11.5), s.FontWeight(s.Medium), s.TextColor(p.OnSurfaceVariant),
				))
				row1 := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(8)))
				row1.Children(func() {
					iui.TextField(cs.minute, iui.FieldOptions{Label: "Minute", Placeholder: "0", Size: iui.FieldSmall}).
						Style(s.Grow(1), s.MinWidth(0))
					iui.TextField(cs.hour, iui.FieldOptions{Label: "Hour", Placeholder: "*", Size: iui.FieldSmall}).
						Style(s.Grow(1), s.MinWidth(0))
				})
				row2 := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(8)))
				row2.Children(func() {
					iui.TextField(cs.dayOfMonth, iui.FieldOptions{Label: "Day of month", Placeholder: "*", Size: iui.FieldSmall}).
						Style(s.Grow(1), s.MinWidth(0))
					iui.TextField(cs.month, iui.FieldOptions{Label: "Month", Placeholder: "*", Size: iui.FieldSmall}).
						Style(s.Grow(1), s.MinWidth(0))
					iui.TextField(cs.dayOfWeek, iui.FieldOptions{Label: "Day of week", Placeholder: "*", Size: iui.FieldSmall}).
						Style(s.Grow(1), s.MinWidth(0))
				})
				ui.Text("Use * for every value, */5 for steps, or 1-5 and comma lists. Names such as MON or JAN work too. An @reboot-style macro goes in Minute and ignores the other fields.").Style(s.Of(
					s.Font(uiFontSans), s.FontSize(11), s.TextColor(p.OnSurfaceVariant), s.LineHeight(1.4),
				))
				command := iui.TextArea(cs.command, iui.FieldOptions{
					Label:       "Command",
					Placeholder: "/usr/local/bin/backup.sh",
				})
				command.Style(s.Of(s.Width(s.Fill), s.MinHeight(84)))
				if preview := draft.preview(); preview != "" && strings.TrimSpace(draft.Command) != "" {
					ui.Text("Schedule: " + preview).Style(s.Of(
						s.Font(uiFontMono), s.FontSize(11.5), s.TextColor(p.OnSurfaceVariant),
					))
				}
				if errMsg != "" {
					iui.Note(iui.ToneDanger, errMsg)
				}
				row := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(8), s.Justify(s.End), s.Align(s.Center)))
				row.Children(func() {
					iui.Button("Cancel", iui.ButtonOptions{
						Kind: iui.KindQuiet, Size: iui.SizeSmall, Disabled: busy,
						OnClick: func() { cs.dialogOpen.Set(false) },
					})
					iui.Button(submitLabel, iui.ButtonOptions{
						Kind: iui.KindPrimary, Size: iui.SizeSmall, Disabled: busy,
						OnClick: func() { a.submitCronJobDialog(srv, st) },
					})
				})
			})
		})
	})
}
