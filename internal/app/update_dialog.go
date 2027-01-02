package app

import (
	"fmt"
	"strings"

	"maidkit/internal/update"

	"src.solsynth.dev/islandui/iuf/blueprints/iui"
	s "src.solsynth.dev/islandui/iuf/style"
	"src.solsynth.dev/islandui/iuf/ui"
)

// updateDialog renders the window-level software update dialog. It is
// installed once with the other window layers and opens when a newer release
// is found or the user asks for release notes.
func (a *App) updateDialog() {
	ext := a.settingsExtras()
	appDialog(ext.update.open, iui.DialogOptions{
		Title:     "Software update",
		MaxWidth:  580,
		MaxHeight: 740,
	}, func() {
		ui.Dynamic(func() {
			rel := ext.update.release.Get()
			if rel == nil {
				ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
					ui.Text("No release information is available.").Style(
						s.FontSize(13.5), s.TextColor(iui.Dim), s.LineHeight(1.5),
					)
					ui.Row().Style(s.Width(s.Fill), s.Justify(s.End)).Children(func() {
						iui.Button("Check for updates", iui.ButtonOptions{
							Kind: iui.KindPrimary, OnClick: a.checkForUpdates,
						})
					})
				})
				return
			}
			a.updateDialogBody(rel)
		})
	})
}

func releaseVersion(rel *update.Release) string {
	if rel == nil {
		return ""
	}
	if v := strings.TrimSpace(rel.Version); v != "" {
		return v
	}
	return strings.TrimSpace(rel.TagName)
}

func (a *App) updateDialogBody(rel *update.Release) {
	ext := a.settingsExtras()
	platform, arch := updateTarget()
	art := updateArtifactFor(rel, platform, arch)
	channelLabel := a.updateChannelLabel(a.updateChannel())
	autoInstall := art != nil && supportsAutoInstall(platform)

	ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(3)).Children(func() {
			ui.Text(releaseDisplayName(rel)).Style(
				s.FontSize(16), s.FontWeight(s.Bold), s.TextColor(iui.BaseContent),
			)
			version := releaseVersion(rel)
			meta := "Version " + version
			if channelLabel != "" {
				meta += " · " + channelLabel + " channel"
			}
			ui.Text(meta).Style(s.FontSize(12.5), s.TextColor(iui.Dim))
			if !rel.CreatedAt.IsZero() {
				ui.Text("Published "+rel.CreatedAt.Format("2006-01-02")).Style(
					s.FontSize(12), s.TextColor(iui.Faint),
				)
			}
		})
		ui.Row().Style(s.Width(s.Fill), s.Gap(16), s.Wrap(true)).Children(func() {
			ui.Column().Style(s.Gap(1)).Children(func() {
				ui.Text("Installed version").Style(s.FontSize(11.5), s.TextColor(iui.Faint))
				ui.Text(CurrentVersion).Style(s.FontSize(13.5), s.FontWeight(s.Medium), s.TextColor(iui.BaseContent))
			})
			ui.Column().Style(s.Gap(1)).Children(func() {
				ui.Text("Latest version").Style(s.FontSize(11.5), s.TextColor(iui.Faint))
				ui.Text(releaseVersion(rel)).Style(s.FontSize(13.5), s.FontWeight(s.Medium), s.TextColor(iui.BaseContent))
			})
		})
		if art != nil {
			download := "Build: " + platform + " · " + arch
			if name := strings.TrimSpace(art.FileName); name != "" {
				download += " · " + name
			}
			if art.Size > 0 {
				download += " · " + formatUpdateBytes(art.Size)
			}
			ui.Text(download).Style(s.FontSize(12), s.TextColor(iui.Dim), s.LineHeight(1.45))
		} else {
			ui.Text("No build is published for "+platform+" · "+arch+".").Style(
				s.FontSize(12), s.TextColor(iui.Dim), s.LineHeight(1.45),
			)
		}
		if art != nil && !supportsAutoInstall(platform) {
			ui.Text("Automatic installation is not available on this platform. Open the release page to download it.").Style(
				s.FontSize(12), s.TextColor(iui.Faint), s.LineHeight(1.45),
			)
		}
		ui.Text("Release notes").Style(s.FontSize(12.5), s.FontWeight(s.Semibold), s.TextColor(iui.Dim))
		notes := ui.Box().Style(s.Of(
			s.Width(s.Fill), s.Padding(12), s.Radius(radiusMd),
			s.Background(iui.Base200),
		))
		notes.Children(func() {
			body := strings.TrimSpace(rel.Body)
			if body == "" {
				ui.Text("No release notes were provided.").Style(
					s.FontSize(13), s.TextColor(iui.Dim),
				)
				return
			}
			iui.MarkdownContent(body)
		})
		a.updateInstallStatus()
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Wrap(true), s.Align(s.Center), s.Justify(s.End)).Children(func() {
			if strings.TrimSpace(rel.HTMLURL) != "" {
				iui.Button("Open release page", iui.ButtonOptions{
					Kind: iui.KindNeutral,
					OnClick: func() {
						a.openExternalURL(rel.HTMLURL)
					},
				})
			}
			if autoInstall {
				ui.Dynamic(func() {
					phase := updateInstallPhase(ext.update.installPhase.Get())
					if phase == updateInstallIdle || phase == updateInstallCancelled || phase == updateInstallFailed {
						label := "Download & install"
						if phase == updateInstallFailed {
							label = "Retry download"
						}
						iui.Button(label, iui.ButtonOptions{
							Kind: iui.KindPrimary, OnClick: a.startUpdateInstall,
						})
					}
				})
			}
			iui.Button("Close", iui.ButtonOptions{
				Kind:    iui.KindQuiet,
				OnClick: func() { ext.update.open.Set(false) },
			})
		})
	})
}

func (a *App) updateInstallStatus() {
	ext := a.settingsExtras()
	ui.Dynamic(func() {
		phase := updateInstallPhase(ext.update.installPhase.Get())
		if phase == updateInstallIdle {
			return
		}
		ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)).Children(func() {
			switch phase {
			case updateInstallDownloading:
				received := ext.update.installReceived.Get()
				total := ext.update.installTotal.Get()
				text := "Downloading update"
				if pct := updatePercent(received, total); pct != "" {
					text += "… " + pct
					if total > 0 {
						text += " (" + formatUpdateBytes(received) + " of " + formatUpdateBytes(total) + ")"
					}
				} else {
					text += "…"
				}
				ui.Text(text).Style(s.Grow(1), s.MinWidth(0), s.FontSize(13), s.TextColor(iui.BaseContent))
				iui.Button("Cancel download", iui.ButtonOptions{
					Kind: iui.KindNeutral, Size: iui.SizeSmall, OnClick: a.cancelUpdateInstall,
				})
			case updateInstallReady:
				ui.Text("Update downloaded and ready to install.").Style(
					s.Grow(1), s.MinWidth(0), s.FontSize(13), s.TextColor(iui.BaseContent),
				)
				iui.Button("Install update", iui.ButtonOptions{
					Kind: iui.KindPrimary, Size: iui.SizeSmall, OnClick: a.confirmUpdateInstall,
				})
				iui.Button("Discard", iui.ButtonOptions{
					Kind: iui.KindQuiet, Size: iui.SizeSmall, OnClick: a.cancelUpdateInstall,
				})
			case updateInstallInstalling:
				ui.Text("Installing update…").Style(
					s.Grow(1), s.MinWidth(0), s.FontSize(13), s.TextColor(iui.BaseContent),
				)
			case updateInstallDone:
				ui.Text(ext.update.installMsg.Get()).Style(
					s.Grow(1), s.MinWidth(0), s.FontSize(13), s.TextColor(iui.Success), s.LineHeight(1.45),
				)
			case updateInstallFailed:
				msg := ext.update.installError.Get()
				if msg == "" {
					msg = "The update could not be installed."
				}
				ui.Text(msg).Style(
					s.Grow(1), s.MinWidth(0), s.FontSize(13), s.TextColor(iui.Error), s.LineHeight(1.45),
				)
			case updateInstallCancelled:
				ui.Text("Update download cancelled.").Style(
					s.Grow(1), s.MinWidth(0), s.FontSize(13), s.TextColor(iui.Dim),
				)
			}
		})
	})
}

func updatePercent(received, total int64) string {
	if total <= 0 {
		return ""
	}
	pct := received * 100 / total
	if pct > 100 {
		pct = 100
	}
	if pct < 0 {
		pct = 0
	}
	return fmt.Sprintf("%d%%", pct)
}

func formatUpdateBytes(n int64) string {
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	units := []string{"KB", "MB", "GB", "TB"}
	value := float64(n)
	index := -1
	for value >= 1024 && index < len(units)-1 {
		value /= 1024
		index++
	}
	if value >= 10 {
		return fmt.Sprintf("%.0f %s", value, units[index])
	}
	return strings.TrimSuffix(fmt.Sprintf("%.1f", value), ".0") + " " + units[index]
}
