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

const (
	systemdFilterAll      = "all"
	systemdFilterActive   = "active"
	systemdFilterFailed   = "failed"
	systemdFilterInactive = "inactive"

	systemdSheetStatus = "status"
	systemdSheetLogs   = "logs"
)

// systemdTabState holds the Services tab's filter and unit sheet state.
type systemdTabState struct {
	filter *ui.Signal[string]

	sheetOpen    *ui.Signal[bool]
	sheetUnit    *ui.Signal[string]
	sheetMode    *ui.Signal[string]
	sheetLoading *ui.Signal[bool]
	sheetError   *ui.Signal[string]
	sheetText    *ui.Signal[string]
}

func newSystemdTabState() *systemdTabState {
	return &systemdTabState{
		filter:       ui.NewSignal(systemdFilterAll),
		sheetOpen:    ui.NewSignal(false),
		sheetUnit:    ui.NewSignal(""),
		sheetMode:    ui.NewSignal(systemdSheetStatus),
		sheetLoading: ui.NewSignal(false),
		sheetError:   ui.NewSignal(""),
		sheetText:    ui.NewSignal(""),
	}
}

func systemdStateFor(st *serverDetailState) *systemdTabState {
	return st.extraFor("systemd", func() any { return newSystemdTabState() }).(*systemdTabState)
}

type systemdFilterChip struct {
	ID    string
	Label string
}

func (snap systemdSnapshot) inactiveCount() int {
	n := 0
	for _, u := range snap.Units {
		if !u.isActive() && !u.isFailed() {
			n++
		}
	}
	return n
}

func systemdFilterLabels(snap systemdSnapshot) []systemdFilterChip {
	return []systemdFilterChip{
		{ID: systemdFilterAll, Label: fmt.Sprintf("All (%d)", len(snap.Units))},
		{ID: systemdFilterActive, Label: fmt.Sprintf("Active (%d)", snap.activeCount())},
		{ID: systemdFilterFailed, Label: fmt.Sprintf("Failed (%d)", snap.failedCount())},
		{ID: systemdFilterInactive, Label: fmt.Sprintf("Inactive (%d)", snap.inactiveCount())},
	}
}

func systemdUnitMatchesFilter(u systemdUnit, filter string) bool {
	switch filter {
	case systemdFilterActive:
		return u.isActive()
	case systemdFilterFailed:
		return u.isFailed()
	case systemdFilterInactive:
		return !u.isActive() && !u.isFailed()
	default:
		return true
	}
}

func (a *App) writeClipboard(text string) {
	if text == "" {
		return
	}
	if a.uiCtx != nil {
		a.uiCtx.WriteClipboard(text)
		return
	}
	ui.Current().WriteClipboard(text)
}

// openSystemdUnitSheet loads `systemctl status` or journal logs for a unit and
// shows them in the shared unit sheet.
func (a *App) openSystemdUnitSheet(srv model.Server, st *serverDetailState, unit systemdUnit, mode string) {
	ss := systemdStateFor(st)
	var (
		cmd string
		err error
	)
	if mode == systemdSheetLogs {
		cmd, err = systemdUnitLogsCommand(srv.Username, unit.Name, 200)
	} else {
		mode = systemdSheetStatus
		cmd, err = systemdUnitStatusCommand(srv.Username, unit.Name)
	}
	if err != nil {
		a.notify(iui.ToneDanger, err.Error())
		return
	}
	ss.sheetUnit.Set(unit.Name)
	ss.sheetMode.Set(mode)
	ss.sheetError.Set("")
	ss.sheetText.Set("")
	ss.sheetLoading.Set(true)
	ss.sheetOpen.Set(true)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		out, rc, runErr := a.detailRunCaptured(ctx, srv, st, cmd)
		a.post(func() {
			ss.sheetLoading.Set(false)
			if runErr != nil {
				ss.sheetError.Set(runErr.Error())
				return
			}
			text := strings.TrimSpace(out)
			if mode == systemdSheetLogs {
				if text == "" {
					if rc != 0 {
						ss.sheetError.Set(fmt.Sprintf("Could not read logs for %s (exit %d).", unit.Name, rc))
						return
					}
					text = "No journal entries for " + unit.Name + "."
				}
				ss.sheetText.Set(text)
				return
			}
			if text == "" {
				ss.sheetError.Set(fmt.Sprintf("Could not read status for %s (exit %d).", unit.Name, rc))
				return
			}
			ss.sheetText.Set(text)
		})
	}()
}

func (a *App) systemdUnitDialog(srv model.Server, st *serverDetailState, ss *systemdTabState) {
	p := a.colors
	appDialog(ss.sheetOpen, iui.DialogOptions{
		Title:     "Service unit",
		MaxWidth:  860,
		MaxHeight: 720,
		OnClose:   func() { ss.sheetOpen.Set(false) },
	}, func() {
		ui.Dynamic(func() {
			unit := ss.sheetUnit.Get()
			mode := ss.sheetMode.Get()
			loading := ss.sheetLoading.Get()
			errMsg := ss.sheetError.Get()
			text := ss.sheetText.Get()

			col := ui.Column().Style(s.Of(s.Width(s.Fill), s.Gap(10)))
			col.Children(func() {
				row := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)))
				row.Children(func() {
					label := unit
					if mode == systemdSheetLogs {
						label = "Logs · " + unit
					} else {
						label = "Status · " + unit
					}
					ui.Text(label).Style(s.Of(
						s.Font(uiFontMono), s.FontSize(12.5), s.FontWeight(s.Medium),
						s.Grow(1), s.MinWidth(0), s.NoWrap(true), s.Overflow(s.Clip),
						s.TextColor(p.OnSurface),
					))
					status := "Ready"
					if loading {
						status = "Loading…"
					} else if errMsg != "" {
						status = "Failed"
					}
					ui.Text(status).Style(s.Of(
						s.Font(uiFontSans), s.FontSize(11.5), s.TextColor(p.OnSurfaceVariant), s.NoShrink(true),
					))
				})
				if loading {
					ui.Row().Style(s.Of(s.Gap(8), s.Align(s.Center), s.Padding(16))).Children(func() {
						a.appSpinner(16)
						ui.Text("Loading…").Style(s.FontSize(12.5), s.TextColor(p.OnSurfaceVariant))
					})
				} else if errMsg != "" {
					iui.Note(iui.ToneDanger, errMsg)
					ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(8))).Children(func() {
						iui.Button("Retry", iui.ButtonOptions{
							Kind: iui.KindQuiet, Size: iui.SizeSmall,
							OnClick: func() { a.openSystemdUnitSheet(srv, st, systemdUnit{Name: unit}, mode) },
						})
					})
				} else {
					textWrap := ui.Column().Style(s.Of(
						s.Width(s.Fill), s.Padding(10, 12), s.Radius(iui.RadiusMark),
						s.Background(p.ContainerHigh.Alpha(0.5)),
					))
					textWrap.Children(func() {
						ui.Text(text).Style(s.Of(
							s.Font(uiFontMono), s.FontSize(11.5), s.TextColor(p.OnSurface),
							s.LineHeight(1.45),
						))
					})
				}
				footer := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(8), s.Justify(s.End), s.Align(s.Center)))
				footer.Children(func() {
					iui.Button("Close", iui.ButtonOptions{
						Kind: iui.KindQuiet, Size: iui.SizeSmall,
						OnClick: func() { ss.sheetOpen.Set(false) },
					})
					iui.Button("Copy", iui.ButtonOptions{
						Kind:     iui.KindOutline,
						Size:     iui.SizeSmall,
						Disabled: loading || errMsg != "" || text == "",
						OnClick: func() {
							a.writeClipboard(text)
							a.notify(iui.ToneSuccess, "Copied to clipboard")
						},
					})
				})
			})
		})
	})
}
