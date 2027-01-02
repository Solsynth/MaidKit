package app

import (
	"fmt"
	"path/filepath"
	"strings"

	"src.solsynth.dev/islandui/iuf/blueprints/iui"
	s "src.solsynth.dev/islandui/iuf/style"
	"src.solsynth.dev/islandui/iuf/ui"
)

type activeForwardEntry struct {
	ServerName string
	Item       portForwardItem
}

func (a *App) activeForwardsSnapshot() []activeForwardEntry {
	servers := a.servers.Get()
	var out []activeForwardEntry
	for _, srv := range servers {
		m := a.metrics[srv.ID]
		if m == nil {
			continue
		}
		for _, item := range m.forwards.Get() {
			out = append(out, activeForwardEntry{
				ServerName: srv.Name,
				Item:       item,
			})
		}
	}
	return out
}

func (a *App) activeTaskCounts() (tasks int, forwards int) {
	if fm := a.fileManager; fm != nil && fm.transferBusy.Get() {
		tasks++
	}
	forwards = len(a.activeForwardsSnapshot())
	return tasks, forwards
}

// runningTasksButton is the workspace rail indicator for active background
// tasks (file transfers) and active SSH port forwards (including MaidCafe).
func (a *App) runningTasksButton() {
	p := a.colors
	ui.Dynamic(func() {
		tasks, forwards := a.activeTaskCounts()
		total := tasks + forwards
		label := "Running tasks & forwards"
		if total > 0 {
			label = fmt.Sprintf("%d active (%d task, %d forward)", total, tasks, forwards)
		}
		btn := ui.ButtonBase().Label(label).Tooltip(label).Style(s.Of(
			s.Width(28), s.Height(26), s.Padding(0), s.NoShrink(true),
			s.Radius(iui.RadiusControl), s.Background(s.Transparent),
			s.Align(s.Center), s.Justify(s.Center),
			s.Hover(s.Background(p.ContainerHigh)),
			s.Pressed(s.Background(p.ContainerHighest)),
		))
		btn.OnClick(func() { a.tasksOpen.Set(true) })
		btn.Children(func() {
			box := ui.Box().Style(s.Of(s.Position(s.Relative), s.Width(18), s.Height(18)))
			box.Children(func() {
				iconColor := p.OnSurfaceVariant
				if total > 0 {
					iconColor = p.Primary
				}
				iui.BoltIcon.Element(18).Style(s.TextColor(iconColor))
				if total > 0 {
					badge := fmt.Sprint(total)
					if total > 99 {
						badge = "99+"
					}
					badgeBox := ui.Box().Style(s.Of(
						s.Position(s.Absolute), s.Top(-6), s.Right(-8),
						s.MinWidth(14), s.Height(14), s.Padding(0, 3),
						s.Radius(iui.RadiusCapsule), s.Background(p.Primary),
						s.Align(s.Center), s.Justify(s.Center),
					))
					badgeBox.Children(func() {
						ui.Text(badge).Style(s.Of(
							s.Font(iui.FontSans), s.FontSize(9), s.FontWeight(s.Bold),
							s.TextColor(p.OnPrimary), s.NoWrap(true),
						))
					})
				}
			})
		})
	})
}

func (a *App) runningTasksDialog() {
	p := a.colors
	appDialog(a.tasksOpen, iui.DialogOptions{
		Title: "Running tasks & port forwards", MaxWidth: 560, MaxHeight: 680,
		OnClose: func() { a.tasksOpen.Set(false) },
	}, func() {
		ui.Dynamic(func() {
			forwards := a.activeForwardsSnapshot()
			hasTransfer := a.fileManager != nil && a.fileManager.transferBusy.Get()
			ui.Column().Style(s.Width(s.Fill), s.Gap(16)).Children(func() {
				// Running tasks section.
				ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
					ui.Text("Background tasks").Style(s.Of(
						s.Font(uiFontSans), s.FontSize(12.5), s.FontWeight(s.Semibold),
						s.TextColor(p.OnSurface),
					))
					if !hasTransfer {
						ui.Text("No active transfers or background jobs.").Style(s.Of(
							s.Font(uiFontSans), s.FontSize(12), s.TextColor(p.OnSurfaceVariant),
						))
					} else {
						fm := a.fileManager
						kind := fm.transferKind.Get()
						name := filepath.Base(fm.transferSource.Get())
						if name == "" || name == "." {
							name = fm.transferRemote.Get()
						}
						done := fm.transferDone.Get()
						total := fm.transferTotal.Get()
						detail := formatMaidcafeBytes(done)
						if total > 0 {
							pct := float64(done) / float64(total) * 100
							detail = fmt.Sprintf("%s / %s (%.0f%%)", formatMaidcafeBytes(done), formatMaidcafeBytes(total), pct)
						}
						row := ui.Row().Style(s.Of(
							s.Width(s.Fill), s.Padding(10, 12), s.Gap(10), s.Align(s.Center),
							s.Radius(iui.RadiusControl), s.Background(p.Container),
						))
						row.Children(func() {
							a.appSpinner(14)
							ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
								title := strings.Title(kind)
								if name != "" {
									title += " · " + name
								}
								ui.Text(title).Style(s.Of(
									s.Font(uiFontSans), s.FontSize(12.5), s.FontWeight(s.Semibold),
									s.TextColor(p.OnSurface), s.NoWrap(true), s.Overflow(s.Clip),
								))
								ui.Text(detail).Style(s.Of(
									s.Font(uiFontMono), s.FontSize(11), s.TextColor(p.OnSurfaceVariant),
								))
							})
							if fm.transferCancel != nil {
								iui.Button("Cancel", iui.ButtonOptions{
									Kind: iui.KindQuiet, Size: iui.SizeXSmall,
									OnClick: func() { fm.transferCancel() },
								})
							}
						})
					}
				})

				// Port forwarding section.
				ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
					ui.Text(fmt.Sprintf("Active port forwards (%d)", len(forwards))).Style(s.Of(
						s.Font(uiFontSans), s.FontSize(12.5), s.FontWeight(s.Semibold),
						s.TextColor(p.OnSurface),
					))
					if len(forwards) == 0 {
						ui.Text("No active SSH port forwards.").Style(s.Of(
							s.Font(uiFontSans), s.FontSize(12), s.TextColor(p.OnSurfaceVariant),
						))
					} else {
						ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
							for _, entry := range forwards {
								item := entry.Item
								row := ui.Row().Style(s.Of(
									s.Width(s.Fill), s.Padding(8, 12), s.Gap(10), s.Align(s.Center), s.Wrap(true),
									s.Radius(iui.RadiusControl), s.Background(p.Container),
								))
								row.Children(func() {
									ui.Column().Style(s.Grow(1), s.MinWidth(160), s.Gap(2)).Children(func() {
										ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Wrap(true)).Children(func() {
											label := item.Label
											if label == "" {
												label = entry.ServerName
											}
											ui.Text(label).Style(s.Of(
												s.Font(uiFontSans), s.FontSize(12.5), s.FontWeight(s.Semibold),
												s.TextColor(p.OnSurface),
											))
											iui.Chip(entry.ServerName)
											if item.System {
												iui.Chip("MaidCafe")
											}
										})
										route := item.BindAddr
										if item.TargetAddr != "" {
											route += " → " + item.TargetAddr
										}
										ui.Text(route).Style(s.Of(
											s.Font(uiFontMono), s.FontSize(11), s.TextColor(p.OnSurfaceVariant),
										))
									})
								})
							}
						})
					}
				})

				ui.Row().Style(s.Justify(s.End)).Children(func() {
					iui.Button("Close", iui.ButtonOptions{
						Kind: iui.KindQuiet, OnClick: func() { a.tasksOpen.Set(false) },
					})
				})
			})
		})
	})
}
