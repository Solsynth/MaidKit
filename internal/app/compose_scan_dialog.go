package app

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"maidkit/internal/model"

	"src.solsynth.dev/islandui/iuf/blueprints/iui"
	s "src.solsynth.dev/islandui/iuf/style"
	"src.solsynth.dev/islandui/iuf/ui"
)

// openComposeScanDialog asks where to scan for compose projects. A scan is
// the only way a project becomes managed, so the operator names the starting
// point rather than the daemon discovering one; an empty path/depth uses the
// daemon's configured policy, which the dialog shows.
func (a *App) openComposeScanDialog(srv model.Server, m *serverMetric, st *serverDetailState) {
	if m == nil || m.getDaemon() == nil {
		a.notify(iui.ToneDanger, "Scanning compose stacks needs the MaidCafe daemon.")
		return
	}
	db := containerStateFor(st)
	db.scanPath.Set("")
	db.scanDepth.Set("")
	db.scanErr.Set("")
	db.scanBusy.Set(false)
	db.scanOpen.Set(true)
}

// submitComposeScan runs the signed scan with the dialog's path and depth.
func (a *App) submitComposeScan(srv model.Server, m *serverMetric, st *serverDetailState) {
	db := containerStateFor(st)
	if db.scanBusy.Peek() {
		return
	}
	if m == nil || m.getDaemon() == nil {
		db.scanErr.Set("Scanning compose stacks needs the MaidCafe daemon.")
		return
	}
	path := strings.TrimSpace(db.scanPath.Peek())
	depth := 0
	if raw := strings.TrimSpace(db.scanDepth.Peek()); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed <= 0 {
			db.scanErr.Set("Depth must be a positive number.")
			return
		}
		depth = parsed
	}
	db.scanErr.Set("")
	db.scanBusy.Set(true)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		outcome, err := m.getDaemon().ScanComposeStacks(ctx, path, depth)
		a.post(func() {
			db.scanBusy.Set(false)
			if err != nil {
				db.scanErr.Set(err.Error())
				a.notify(iui.ToneDanger, "Scan failed: "+err.Error())
				return
			}
			db.scanOpen.Set(false)
			if outcome.Changed() {
				a.notify(iui.ToneSuccess, fmt.Sprintf("Scanned: %d found, %d added, %d updated, %d removed",
					outcome.Found, len(outcome.Added), len(outcome.Updated), len(outcome.Removed)))
			} else {
				a.notify(iui.ToneNeutral, fmt.Sprintf("Scan found %d stack(s), no changes", outcome.Found))
			}
			a.loadServerContainers(srv, m, st)
		})
	}()
}

// composeScanDialog renders the scan dialog with optional path and depth.
func (a *App) composeScanDialog(srv model.Server, m *serverMetric, st *serverDetailState) {
	db := containerStateFor(st)
	p := a.colors
	appDialog(db.scanOpen, iui.DialogOptions{
		Title:     "Scan compose stacks",
		MaxWidth:  520,
		MaxHeight: 560,
		OnClose:   func() { db.scanOpen.Set(false) },
	}, func() {
		ui.Dynamic(func() {
			busy := db.scanBusy.Get()
			errMsg := db.scanErr.Get()
			policy := "Leave both empty to scan the daemon's configured roots."
			if stacks := db.stacks.Get(); stacks != nil && len(stacks.Scan.Roots) > 0 {
				policy = fmt.Sprintf("Daemon default: %s · depth %d", strings.Join(stacks.Scan.Roots, ", "), stacks.Scan.Depth)
			}
			ui.Column().Style(s.Of(s.Width(s.Fill), s.Gap(10))).Children(func() {
				ui.Text("A scan decides which directories the daemon will run compose commands in. Name a starting path, a depth, or both.").Style(s.Of(
					s.Font(uiFontSans), s.FontSize(12), s.TextColor(p.OnSurfaceVariant), s.LineHeight(1.45),
				))
				iui.TextField(db.scanPath, iui.FieldOptions{
					Label: "Path (optional)", Placeholder: "/opt/stacks", Size: iui.FieldSmall, Disabled: busy,
				}).Style(s.Width(s.Fill))
				ui.Text(policy).Style(s.Of(
					s.Font(uiFontSans), s.FontSize(11), s.TextColor(p.OnSurfaceVariant),
				))
				iui.TextField(db.scanDepth, iui.FieldOptions{
					Label: "Depth (optional)", Placeholder: "3", Size: iui.FieldSmall, Disabled: busy,
				}).Style(s.Width(s.Fill))
				if errMsg != "" {
					iui.Note(iui.ToneDanger, errMsg)
				}
				row := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(8), s.Justify(s.End), s.Align(s.Center)))
				row.Children(func() {
					iui.Button("Cancel", iui.ButtonOptions{
						Kind: iui.KindQuiet, Size: iui.SizeSmall, Disabled: busy,
						OnClick: func() { db.scanOpen.Set(false) },
					})
					iui.Button("Scan now", iui.ButtonOptions{
						Kind: iui.KindPrimary, Size: iui.SizeSmall, Disabled: busy,
						OnClick: func() { a.submitComposeScan(srv, m, st) },
					})
				})
			})
		})
	})
}
