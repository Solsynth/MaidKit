package app

import (
	"context"
	"regexp"
	"strings"
	"time"

	"maidkit/internal/model"

	"src.solsynth.dev/islandui/iuf/blueprints/iui"
	s "src.solsynth.dev/islandui/iuf/style"
	"src.solsynth.dev/islandui/iuf/ui"
)

type cronEntryKind int

const (
	cronKindJob cronEntryKind = iota
	cronKindEnv
	cronKindComment
	cronKindBlank
	cronKindUnknown
)

// cronEntry mirrors Flutter's CronEntry: one line from a user crontab.
type cronEntry struct {
	Raw        string
	Kind       cronEntryKind
	Minute     string
	Hour       string
	DayOfMonth string
	Month      string
	DayOfWeek  string
	Command    string
	EnvName    string
	EnvValue   string
}

func (e cronEntry) isJob() bool     { return e.Kind == cronKindJob }
func (e cronEntry) isEnv() bool     { return e.Kind == cronKindEnv }
func (e cronEntry) isComment() bool { return e.Kind == cronKindComment }
func (e cronEntry) isBlank() bool   { return e.Kind == cronKindBlank }

func (e cronEntry) scheduleLabel() string {
	if !e.isJob() {
		return ""
	}
	return strings.Join([]string{e.Minute, e.Hour, e.DayOfMonth, e.Month, e.DayOfWeek}, " ")
}

func padLeftZero(value string, width int) string {
	if len(value) >= width {
		return value
	}
	return strings.Repeat("0", width-len(value)) + value
}

func hasCronListOperator(field string) bool {
	return strings.ContainsAny(field, ",-/")
}

// scheduleSummary is the human-friendly schedule summary shown in list rows.
func (e cronEntry) scheduleSummary() string {
	if !e.isJob() {
		return ""
	}
	m, h, dom, mon, dow := e.Minute, e.Hour, e.DayOfMonth, e.Month, e.DayOfWeek
	if m == "*" && h == "*" && dom == "*" && mon == "*" && dow == "*" {
		return "Every minute"
	}
	if strings.HasPrefix(m, "*/") && h == "*" && dom == "*" && mon == "*" && dow == "*" {
		return "Every " + m[2:] + " minutes"
	}
	if m != "*" && !hasCronListOperator(m) &&
		h != "*" && !hasCronListOperator(h) &&
		dom == "*" && mon == "*" && dow == "*" {
		return "Daily at " + padLeftZero(h, 2) + ":" + padLeftZero(m, 2)
	}
	return e.scheduleLabel()
}

// crontabDocument mirrors Flutter's CrontabDocument.
type crontabDocument struct {
	Entries []cronEntry
	Exists  bool
}

func (d crontabDocument) jobs() []cronEntry {
	out := make([]cronEntry, 0, len(d.Entries))
	for _, entry := range d.Entries {
		if entry.isJob() {
			out = append(out, entry)
		}
	}
	return out
}

var cronEnvPattern = regexp.MustCompile(`^([A-Za-z_][A-Za-z0-9_]*)=(.*)$`)

func parseCronLine(line string) cronEntry {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		return cronEntry{Raw: line, Kind: cronKindBlank}
	}
	if strings.HasPrefix(trimmed, "#") {
		return cronEntry{Raw: line, Kind: cronKindComment}
	}
	// Environment assignment: NAME=value (no spaces around = required by cron).
	if match := cronEnvPattern.FindStringSubmatch(trimmed); match != nil && !strings.HasPrefix(trimmed, "@") {
		// A job line always has at least 6 fields; env rarely collides.
		if len(strings.Fields(trimmed)) < 6 {
			return cronEntry{
				Raw:      line,
				Kind:     cronKindEnv,
				EnvName:  match[1],
				EnvValue: match[2],
			}
		}
	}
	// @reboot, @daily, etc.
	if strings.HasPrefix(trimmed, "@") {
		parts := strings.Fields(trimmed)
		if len(parts) >= 2 {
			return cronEntry{
				Raw:     line,
				Kind:    cronKindJob,
				Minute:  parts[0],
				Command: strings.Join(parts[1:], " "),
			}
		}
	}
	fields := strings.Fields(trimmed)
	if len(fields) >= 6 {
		return cronEntry{
			Raw:        line,
			Kind:       cronKindJob,
			Minute:     fields[0],
			Hour:       fields[1],
			DayOfMonth: fields[2],
			Month:      fields[3],
			DayOfWeek:  fields[4],
			Command:    strings.Join(fields[5:], " "),
		}
	}
	return cronEntry{Raw: line, Kind: cronKindUnknown}
}

// parseCrontab parses standard user crontab text into structured entries.
func parseCrontab(text string) crontabDocument {
	normalized := strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
	lines := strings.Split(normalized, "\n")
	// crontab -l often ends with a trailing newline; keep blank lines only if
	// they are mid-file.
	for len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	entries := make([]cronEntry, 0, len(lines))
	for _, line := range lines {
		entries = append(entries, parseCronLine(line))
	}
	return crontabDocument{Entries: entries, Exists: true}
}

// loadServerCrontab reads the SSH user's crontab (`crontab -l`).
func (a *App) loadServerCrontab(srv model.Server, st *serverDetailState) {
	if st.cronLoading.Peek() {
		return
	}
	st.cronLoading.Set(true)
	st.cronError.Set("")
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		defer cancel()
		out, err := a.detailRunCommand(ctx, srv, st, "crontab -l")
		a.post(func() {
			st.cronLoading.Set(false)
			if err != nil {
				if strings.Contains(strings.ToLower(err.Error()), "no crontab") {
					doc := crontabDocument{Exists: false}
					st.cronDocument.Set(&doc)
					st.cronError.Set("")
					return
				}
				st.cronError.Set(err.Error())
				return
			}
			doc := parseCrontab(out)
			st.cronDocument.Set(&doc)
		})
	}()
}

func (a *App) detailCrontabTab(srv model.Server, st *serverDetailState) {
	p := a.colors
	col := ui.Column().Style(s.Of(s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0)))
	col.Children(func() {
		// Toolbar: job summary + refresh.
		bar := ui.Row().Style(s.Of(s.Width(s.Fill), s.Padding(12, 16), s.Gap(8), s.Align(s.Center), s.NoShrink(true)))
		bar.Children(func() {
			ui.Box().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
				ui.Dynamic(func() {
					doc := st.cronDocument.Get()
					if doc == nil {
						return
					}
					jobs := doc.jobs()
					label := "No jobs for " + srv.Username
					if len(jobs) > 0 {
						label = formatCount(len(jobs), "job") + " · " + srv.Username
					}
					ui.Text(label).Style(s.Of(
						s.Font(uiFontSans), s.FontSize(12), s.TextColor(p.OnSurfaceVariant),
						s.NoWrap(true), s.Overflow(s.Clip),
					))
				})
			})
			ui.Dynamic(func() {
				if st.cronLoading.Get() {
					ui.Spinner().Style(s.Width(16), s.Height(16), s.TextColor(p.Primary))
				}
			})
			ui.Dynamic(func() {
				iui.IconButton("Refresh crontab", iui.RefreshIcon, iui.ButtonOptions{
					Kind: iui.KindQuiet, Size: iui.SizeSmall,
					Disabled: st.cronLoading.Get(),
					OnClick:  func() { a.loadServerCrontab(srv, st) },
				})
			})
		})

		iui.ScrollView(iui.ScrollOptions{Color: p.Container}, func() {
			ui.Dynamic(func() {
				loading := st.cronLoading.Get()
				errMsg := st.cronError.Get()
				doc := st.cronDocument.Get()

				wrap := ui.Column().Style(s.Of(s.Width(s.Fill), s.Padding(0, 16, 16, 16), s.Gap(4)))
				wrap.Children(func() {
					if loading && doc == nil {
						ui.Row().Style(s.Of(s.Padding(24), s.Justify(s.Center), s.Align(s.Center), s.Gap(8))).Children(func() {
							ui.Spinner().Style(s.Width(18), s.Height(18), s.TextColor(p.Primary))
							ui.Text("Loading crontab…").Style(s.FontSize(13), s.TextColor(p.OnSurfaceVariant))
						})
						return
					}
					if errMsg != "" && doc == nil {
						iui.EmptyState(iui.EmptyStateOptions{
							Icon:  iui.ScheduleIcon,
							Title: "Crontab unavailable",
							Body:  errMsg,
							Action: func() {
								a.tonalButton("Retry", iui.RefreshIcon, func() { a.loadServerCrontab(srv, st) })
							},
						})
						return
					}
					if doc == nil {
						iui.EmptyState(iui.EmptyStateOptions{
							Icon:  iui.ScheduleIcon,
							Title: "Crontab not loaded",
							Body:  "Read this user's scheduled jobs from the host's crontab.",
							Action: func() {
								a.tonalButton("Load crontab", iui.RefreshIcon, func() { a.loadServerCrontab(srv, st) })
							},
						})
						return
					}

					if errMsg != "" {
						iui.Note(iui.ToneDanger, errMsg)
					}
					jobs := doc.jobs()
					if len(jobs) == 0 {
						title := "No crontab installed"
						body := "crontab -l reported no crontab for this user."
						if doc.Exists {
							title = "No scheduled jobs"
							body = "This user's crontab has no cron jobs."
						}
						iui.EmptyState(iui.EmptyStateOptions{
							Icon:  iui.ScheduleIcon,
							Title: title,
							Body:  body,
							Action: func() {
								a.tonalButton("Refresh", iui.RefreshIcon, func() { a.loadServerCrontab(srv, st) })
							},
						})
						return
					}

					for _, job := range jobs {
						job := job
						row := ui.Row().Style(s.Of(
							s.Width(s.Fill), s.Padding(8, 10), s.Gap(10), s.Align(s.Center),
							s.Radius(iui.RadiusMark),
							s.Hover(s.Background(p.ContainerHigh.Alpha(0.6))),
						))
						row.Children(func() {
							iui.ScheduleIcon.Element(16).Style(s.TextColor(p.OnSurfaceVariant), s.NoShrink(true))
							info := ui.Column().Style(s.Of(s.Grow(1), s.MinWidth(0), s.Gap(2)))
							info.Children(func() {
								command := job.Command
								if command == "" {
									command = job.Raw
								}
								ui.Text(command).Style(s.Of(
									s.Font(uiFontMono), s.FontSize(13), s.TextColor(p.OnSurface),
									s.LineHeight(1.35), s.MaxLines(2),
								))
								schedule := job.scheduleSummary()
								if schedule == "" {
									schedule = job.scheduleLabel()
								}
								ui.Text(schedule).Style(s.Of(
									s.Font(uiFontMono), s.FontSize(12), s.TextColor(p.OnSurfaceVariant),
									s.NoWrap(true), s.Overflow(s.Clip),
								))
							})
						})
					}
				})
			})
		})
	})
}
