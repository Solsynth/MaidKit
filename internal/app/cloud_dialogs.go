package app

import (
	"strings"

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

func (a *App) cloudSignInDialog() {
	c := a.cloud
	iui.Dialog(c.signInOpen, iui.DialogOptions{
		Title: "Sign in to Solar Network", MaxWidth: 520,
		OnClose: c.closeSignInDialog,
	}, func() {
		ui.Dynamic(func() {
			state := c.deviceState.Get()
			ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
				switch state {
				case "starting":
					ui.Text("Requesting a device code from Solarpass…").Style(s.FontSize(13), s.TextColor(iui.Dim))
					ui.Row().Style(s.Justify(s.End)).Children(func() {
						iui.Button("Cancel", iui.ButtonOptions{Kind: iui.KindQuiet, OnClick: c.cancelSignIn})
					})
				case "pending":
					userCode := c.deviceUserCode.Get()
					verifyURI := c.deviceVerifyURI.Get()
					completeURI := c.deviceVerifyComplete.Get()
					ui.Text("Open the verification page and enter this code:").Style(s.FontSize(13), s.TextColor(iui.Dim))
					ui.Row().Style(s.Gap(10), s.Align(s.Center), s.Wrap(true)).Children(func() {
						ui.Text(userCode).Style(s.FontSize(24), s.FontWeight(s.Bold), s.TextColor(iui.BaseContent))
						iui.CopyButton(userCode, iui.CopyOptions{Label: "Copy code"})
					})
					if verifyURI != "" {
						ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
							ui.Text(verifyURI).Style(iui.MonoStyle, s.FontSize(12), s.TextColor(iui.BaseContent))
							iui.CopyButton(verifyURI, iui.CopyOptions{Label: "Copy verification URI"})
						})
					}
					if completeURI != "" && completeURI != verifyURI {
						ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
							ui.Text(completeURI).Style(iui.MonoStyle, s.FontSize(11), s.TextColor(iui.Faint))
							iui.CopyButton(completeURI, iui.CopyOptions{Label: "Copy complete URL"})
						})
					}
					ui.Row().Style(s.Gap(8), s.Wrap(true), s.Align(s.Center)).Children(func() {
						target := completeURI
						if target == "" {
							target = verifyURI
						}
						iui.PillButton("Open verification page", iui.ExternalIcon, iui.ButtonOptions{
							Kind: iui.KindPrimary,
							OnClick: func() {
								a.openExternalURL(target)
							},
						})
						iui.Button("Cancel sign-in", iui.ButtonOptions{Kind: iui.KindQuiet, OnClick: c.cancelSignIn})
					})
					ui.Text("Waiting for approval in the browser…").Style(s.FontSize(11.5), s.TextColor(iui.Faint))
				case "failed":
					iui.Note(iui.ToneDanger, c.deviceError.Get())
					ui.Row().Style(s.Justify(s.End), s.Gap(8)).Children(func() {
						iui.Button("Cancel", iui.ButtonOptions{Kind: iui.KindQuiet, OnClick: c.cancelSignIn})
						iui.ButtonPrimary("Try again", iui.ButtonOptions{OnClick: c.startDeviceFlow})
					})
				default:
					ui.Text("Sign in with your Solarpass account to connect MaidCafe Cloud and notifications.").Style(s.FontSize(13), s.TextColor(iui.Dim))
					ui.Row().Style(s.Justify(s.End), s.Gap(8)).Children(func() {
						iui.Button("Cancel", iui.ButtonOptions{Kind: iui.KindQuiet, OnClick: c.cancelSignIn})
						iui.ButtonPrimary("Start sign-in", iui.ButtonOptions{OnClick: c.startDeviceFlow})
					})
				}
			})
		})
	})
}

func (a *App) cloudRegisterDaemonDialog() {
	c := a.cloud
	iui.Dialog(c.registerOpen, iui.DialogOptions{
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
					iui.TextField(c.registerWorkspaceID, iui.FieldOptions{Label: "Workspace ID"}).Style(s.Width(s.Fill))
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
	iui.Dialog(c.renameOpen, iui.DialogOptions{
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
	iui.Dialog(c.credOpen, iui.DialogOptions{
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
	iui.Dialog(c.secretOpen, iui.DialogOptions{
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
						s.Radius(iui.RadiusControl), s.Background(iui.Base100),
					))
					box.Children(func() {
						ui.Text(snippet).Style(s.Of(
							iui.MonoStyle, s.FontSize(11.5), s.TextColor(iui.BaseContent),
							s.Wrap(true),
						))
					})
					ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
						iui.CopyButton(snippet, iui.CopyOptions{Label: "Copy snippet"})
						iui.Button("Done", iui.ButtonOptions{Kind: iui.KindQuiet, OnClick: func() { c.secretOpen.Set(false) }})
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
	iui.Dialog(c.syncConflict, iui.DialogOptions{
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
