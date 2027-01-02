package app

import (
	"strings"

	"maidkit/assets"
	"maidkit/internal/cloud"

	"src.solsynth.dev/islandui/iuf/blueprints/iui"
	s "src.solsynth.dev/islandui/iuf/style"
	"src.solsynth.dev/islandui/iuf/ui"
)

func (a *App) openExternalURL(url string) {
	url = strings.TrimSpace(url)
	if url == "" {
		return
	}
	if a.uiCtx != nil {
		a.uiCtx.OpenURL(url)
		return
	}
	ui.Current().OpenURL(url)
}

func (a *App) cloudDialogs() {
	a.cloudSignInDialog()
	a.cloudRegisterDaemonDialog()
	a.cloudRenameDaemonDialog()
	a.cloudCredentialDialog()
	a.cloudSecretDialog()
	a.cloudSyncConflictDialog()
}

// cloudSignInDialog is the Solarpass gate card: the app's own icon and name,
// one plain explanation of what signing in connects, then a single full-width
// action. The browser step runs in the system authentication sheet through
// IUF's oauth module; failures land inline above the button.
func (a *App) cloudSignInDialog() {
	c := a.cloud
	p := a.colors
	ui.DialogBase(c.signInOpen, func(backdrop, panel ui.Element) {
		backdrop.Style(
			s.Background(s.RGBA(0, 0, 0, 0.55)),
			s.Padding(24), s.Align(s.Center), s.Justify(s.Center),
		)
		panel.Style(s.Of(
			s.Direction(s.Vertical), s.Width(s.Fill), s.MaxWidth(420),
			s.Radius(radiusXl), s.Background(p.ContainerLow), s.TextColor(p.OnSurface),
			s.Font(uiFontSans), s.Padding(32, 32, 28, 32),
			s.BorderWidth(0),
			s.Shadow(s.BoxShadow{Y: 30, Blur: 80, Spread: -40, Color: s.RGBA(0, 0, 0, 0.70)}),
			pageMotion, s.Enter(s.Opacity(0), s.Y(8), s.Scale(0.97)), s.Exit(s.Opacity(0), s.Y(6), s.Scale(0.98)),
		)).Label("Sign in to Solar Network")
		panel.Children(func() {
			ui.Dynamic(func() {
				busy := c.signInBusy.Get()
				errMsg := c.signInError.Get()
				ui.Column().Style(s.Of(s.Width(s.Fill), s.Align(s.Center), s.Gap(16))).Children(func() {
					if img := assets.AppIcon(); img != nil {
						ui.Image(func() ui.ImageSource { return img }).Fit(ui.Cover).Style(s.Of(
							s.Width(96), s.Height(96), s.Radius(22), s.Overflow(s.Clip),
						))
					}
					ui.Column().Style(s.Of(s.Width(s.Fill), s.Gap(10), s.Align(s.Center))).Children(func() {
						ui.Text("MaidKit").Style(s.Of(
							s.Font(uiFontSans), s.FontSize(28), s.FontWeight(s.Bold),
							s.LetterSpacing(-0.5), s.TextColor(p.OnSurface), s.TextAlign(s.Center),
						))
						ui.Text("Sign in with Solarpass to connect MaidCafe Cloud, notifications and vault sync.").Style(s.Of(
							s.Font(uiFontSans), s.FontSize(14), s.LineHeight(1.5),
							s.TextColor(p.OnSurfaceVariant), s.TextAlign(s.Center),
						))
						ui.Text("Your SSH vault stays on this device.").Style(s.Of(
							s.Font(uiFontSans), s.FontSize(12.5), s.LineHeight(1.4),
							s.TextColor(p.OnSurfaceVariant), s.TextAlign(s.Center), s.Opacity(0.78),
						))
					})
					if errMsg != "" {
						ui.Row().Style(s.Of(
							s.Width(s.Fill), s.Background(p.ErrorContainer), s.Radius(radiusLg),
							s.Padding(12, 14), s.Gap(10), s.Align(s.Center),
						)).Children(func() {
							iui.ErrorIcon.Element(20).Style(s.TextColor(p.OnErrorContainer), s.NoShrink(true))
							ui.Text(errMsg).Style(s.Of(
								s.Font(uiFontSans), s.FontSize(12.5), s.LineHeight(1.45),
								s.TextColor(p.OnErrorContainer), s.Grow(1),
							))
						})
					}
					label := "Continue with Solar Network"
					if busy {
						label = "Signing in…"
					}
					btn := ui.ButtonBase().Label(label).Disabled(busy)
					base := s.Of(
						s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.Center), s.Gap(8),
						s.Width(s.Fill), s.Height(48), s.Radius(radiusPill),
						s.Background(p.Primary), s.TextColor(p.OnPrimary),
					)
					if busy {
						btn.Style(s.Of(base, s.Disabled(s.Opacity(0.55))))
					} else {
						btn.Style(s.Of(base,
							s.Hover(s.Background(p.Primary.Alpha(0.90))),
							s.Pressed(s.Background(p.Primary.Alpha(0.80))),
						))
						btn.OnClick(c.startSignIn)
					}
					btn.Children(func() {
						iui.LoginIcon.Element(18).Style(s.TextColor(p.OnPrimary), s.NoShrink(true))
						ui.Text(label).Style(
							s.Font(uiFontSans), s.FontSize(14), s.FontWeight(s.Semibold),
							s.TextColor(p.OnPrimary), s.NoWrap(true),
						)
					})
					quiet := "Not now"
					if busy {
						quiet = "Cancel sign-in"
					}
					iui.Button(quiet, iui.ButtonOptions{Kind: iui.KindQuiet, OnClick: c.cancelSignIn})
				})
			})
		})
	})
}

func (a *App) cloudRegisterDaemonDialog() {
	c := a.cloud
	appDialog(c.registerOpen, iui.DialogOptions{
		Title: "Register daemon", MaxWidth: 520,
		OnClose: func() { c.registerOpen.Set(false) },
	}, func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
			ui.Dynamic(func() {
				workspaces := c.workspaces.Get()
				ids := make([]string, 0, len(workspaces))
				names := map[string]string{}
				for _, ws := range workspaces {
					ids = append(ids, ws.ID)
					label := ws.Name
					if label == "" {
						label = ws.Slug
					}
					names[ws.ID] = label
				}
				if len(ids) > 0 {
					sel := iui.SelectNamed(c.registerWorkspaceID, ids, func(id string) string {
						if name, ok := names[id]; ok {
							return name
						}
						return id
					}, iui.SelectOptions{Label: "Workspace"})
					sel.Style(s.Width(s.Fill))
				} else {
					ui.Text("No workspaces available.").Style(s.FontSize(12), s.TextColor(iui.Faint))
				}
			})
			iui.TextField(c.registerName, iui.FieldOptions{Label: "Daemon name", Placeholder: "prod-web"}).Style(s.Width(s.Fill))
			ui.Dynamic(func() {
				if msg := c.registerError.Get(); msg != "" {
					iui.Note(iui.ToneDanger, msg)
				}
				if c.registerBusy.Get() {
					ui.Text("Registering daemon…").Style(s.FontSize(12), s.TextColor(iui.Dim))
				}
				disabled := c.registerBusy.Get()
				ui.Row().Style(s.Gap(8), s.Justify(s.End), s.Align(s.Center), s.Width(s.Fill), s.PaddingTop(4)).Children(func() {
					iui.Button("Cancel", iui.ButtonOptions{Kind: iui.KindQuiet, OnClick: func() { c.registerOpen.Set(false) }})
					iui.ButtonPrimary("Create daemon", iui.ButtonOptions{Disabled: disabled, OnClick: c.submitRegisterDaemon})
				})
			})
		})
	})
}

func (a *App) cloudRenameDaemonDialog() {
	c := a.cloud
	appDialog(c.renameOpen, iui.DialogOptions{
		Title: "Rename daemon", MaxWidth: 440,
		OnClose: func() { c.renameOpen.Set(false) },
	}, func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
			iui.TextField(c.renameName, iui.FieldOptions{Label: "Daemon name"}).Style(s.Width(s.Fill))
			ui.Dynamic(func() {
				if msg := c.renameError.Get(); msg != "" {
					iui.Note(iui.ToneDanger, msg)
				}
				dialogActions("Cancel", func() { c.renameOpen.Set(false) }, "Save name", iui.ToneNeutral, c.submitRenameDaemon, nil)
			})
		})
	})
}

func (a *App) cloudCredentialDialog() {
	c := a.cloud
	appDialog(c.credOpen, iui.DialogOptions{
		Title: "New cloud credential", MaxWidth: 560,
		OnClose: func() { c.credOpen.Set(false) },
	}, func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
			iui.TextField(c.credLabel, iui.FieldOptions{Label: "Label", Placeholder: "github-actions"}).Style(s.Width(s.Fill))
			iui.TextField(c.credDaemons, iui.FieldOptions{
				Label: "Daemon IDs", Placeholder: "daemon-1, daemon-2", Hint: "Comma-separated; leave empty for no restriction.",
			}).Style(s.Width(s.Fill))
			iui.TextField(c.credHosts, iui.FieldOptions{
				Label: "Host IDs", Placeholder: "host-1", Hint: "Comma-separated host identifiers.",
			}).Style(s.Width(s.Fill))
			iui.TextField(c.credActions, iui.FieldOptions{
				Label: "Action names", Placeholder: "restart, backup", Hint: "Comma-separated action scripts.",
			}).Style(s.Width(s.Fill))
			ui.Dynamic(func() {
				if msg := c.credError.Get(); msg != "" {
					iui.Note(iui.ToneDanger, msg)
				}
				if c.credBusy.Get() {
					ui.Text("Creating credential…").Style(s.FontSize(12), s.TextColor(iui.Dim))
				}
				disabled := c.credBusy.Get()
				ui.Row().Style(s.Gap(8), s.Justify(s.End), s.Align(s.Center), s.Width(s.Fill), s.PaddingTop(4)).Children(func() {
					iui.Button("Cancel", iui.ButtonOptions{Kind: iui.KindQuiet, OnClick: func() { c.credOpen.Set(false) }})
					iui.ButtonPrimary("Create credential", iui.ButtonOptions{Disabled: disabled, OnClick: c.submitCredential})
				})
			})
		})
	})
}

func (a *App) cloudSecretDialog() {
	c := a.cloud
	appDialog(c.secretOpen, iui.DialogOptions{
		Title: "One-time secret", MaxWidth: 620,
		OnClose: func() { c.secretOpen.Set(false) },
	}, func() {
		ui.Dynamic(func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
				if title := c.secretTitle.Get(); title != "" {
					ui.Text(title).Style(s.FontSize(15), s.FontWeight(s.Bold), s.TextColor(iui.BaseContent))
				}
				if hint := c.secretHint.Get(); hint != "" {
					iui.Note(iui.ToneWarning, hint)
				}
				value := c.secretValue.Get()
				if value != "" {
					ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
						ui.Text(value).Style(s.Of(
							iui.MonoStyle, s.FontSize(12), s.TextColor(iui.BaseContent),
							s.Grow(1), s.MinWidth(0), s.Wrap(true),
						))
						iui.CopyButton(value, iui.CopyOptions{Label: "Copy token"})
					})
				}
				snippet := c.secretSnippet.Get()
				if snippet != "" {
					box := ui.Column().Style(s.Of(
						s.Width(s.Fill), s.Padding(10, 12),
						s.Radius(radiusMd), s.Background(iui.Base100),
					))
					box.Children(func() {
						ui.Text(snippet).Style(s.Of(
							iui.MonoStyle, s.FontSize(11.5), s.TextColor(iui.BaseContent),
							s.Wrap(true),
						))
					})
					ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
						iui.CopyButton(snippet, iui.CopyOptions{Label: "Copy snippet"})
					})
				}
				ui.Row().Style(s.Justify(s.End)).Children(func() {
					iui.Button("Close", iui.ButtonOptions{Kind: iui.KindQuiet, OnClick: func() { c.secretOpen.Set(false) }})
				})
			})
		})
	})
}

func (a *App) cloudSyncConflictDialog() {
	c := a.cloud
	appDialog(c.syncConflict, iui.DialogOptions{
		Title: "Cloud sync conflict", MaxWidth: 520,
		OnClose: func() { c.syncConflict.Set(false) },
	}, func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
			ui.Text("Both this vault and the cloud copy changed since the last sync.").Style(
				s.FontSize(13), s.TextColor(iui.Dim), s.LineHeight(1.55),
			)
			ui.Text("Download the remote vault to replace local data, or overwrite the remote copy with this device's vault.").Style(
				s.FontSize(12), s.TextColor(iui.Faint), s.LineHeight(1.5),
			)
			ui.Row().Style(s.Gap(8), s.Wrap(true), s.Justify(s.End), s.Align(s.Center)).Children(func() {
				iui.Button("Cancel", iui.ButtonOptions{Kind: iui.KindQuiet, OnClick: func() { c.syncConflict.Set(false) }})
				iui.Button("Download remote", iui.ButtonOptions{
					Kind:    iui.KindNeutral,
					OnClick: func() { c.resolveSyncConflict(cloud.ConflictDownloadRemote) },
				})
				iui.Button("Overwrite remote", iui.ButtonOptions{
					Kind:    iui.KindDanger,
					OnClick: func() { c.resolveSyncConflict(cloud.ConflictOverwriteRemote) },
				})
			})
		})
	})
}
