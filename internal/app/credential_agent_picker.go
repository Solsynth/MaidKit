package app

import (
	"strings"

	"maidkit/internal/sshx"

	"src.solsynth.dev/islandui/iuf/blueprints/iui"
	s "src.solsynth.dev/islandui/iuf/style"
	"src.solsynth.dev/islandui/iuf/ui"
)

// openCredentialAgentKeyPicker opens the SSH-agent identity picker for the
// credential dialog.
func (a *App) openCredentialAgentKeyPicker(form *credentialForm) {
	if form == nil {
		return
	}
	form.agentKeyError.Set("")
	form.agentKeysOpen.Set(true)
	a.reloadCredentialAgentKeys(form)
}

func (a *App) reloadCredentialAgentKeys(form *credentialForm) {
	if form == nil || form.agentKeyBusy.Peek() {
		return
	}
	form.agentKeyBusy.Set(true)
	form.agentKeyLoaded.Set(false)
	go func() {
		keys, err := sshx.ListAgentKeys()
		a.post(func() {
			form.agentKeyBusy.Set(false)
			form.agentKeyLoaded.Set(true)
			if err != nil {
				form.agentKeyList.Set(nil)
				form.agentKeyError.Set(err.Error())
				return
			}
			form.agentKeyList.Set(keys)
			form.agentKeyError.Set("")
		})
	}()
}

func (a *App) credentialAgentKeyPickerDialog() {
	ui.DynamicOn(a.credentialForm.Get, func(form *credentialForm) {
		if form == nil {
			return
		}
		appDialog(form.agentKeysOpen, iui.DialogOptions{
			Title:    "SSH agent keys",
			MaxWidth: 520,
			OnClose: func() {
				form.agentKeysOpen.Set(false)
			},
		}, func() {
			ui.Column().Style(s.Gap(10), s.Width(s.Fill)).Children(func() {
				ui.Text("Choose which identity the agent offers for this credential.").Style(
					s.FontSize(iui.FontBodySize), s.TextColor(iui.Dim), s.LineHeight(1.5),
				)
				ui.Dynamic(func() {
					if form.agentKeyBusy.Get() {
						ui.Text("Loading identities…").Style(s.FontSize(12.5), s.TextColor(iui.Faint))
						return
					}
					if err := form.agentKeyError.Get(); err != "" {
						iui.Note(iui.ToneDanger, err)
						return
					}
					if !form.agentKeyLoaded.Get() {
						return
					}
					keys := form.agentKeyList.Get()
					if len(keys) == 0 {
						iui.Note(iui.ToneNeutral, "The SSH agent has no identities. Load a key with ssh-add and refresh.")
						return
					}
					selected := strings.TrimSpace(form.publicKey.Peek())
					ui.Column().Style(s.Gap(2), s.Width(s.Fill)).Children(func() {
						for _, key := range keys {
							k := key
							active := selected != "" && selected == k.PublicKey()
							bg := iui.Base100
							if active {
								bg = iui.CardBg
							}
							row := ui.Row().Style(s.Of(
								s.Width(s.Fill), s.Align(s.Center), s.Gap(10),
								s.Padding(10, 8), s.Radius(iui.RadiusControl),
								s.Background(bg),
							))
							row.OnClick(func() {
								form.publicKey.Set(k.PublicKey())
								form.comment.Set(k.Comment)
								form.agentKeysOpen.Set(false)
							})
							row.Children(func() {
								ui.Text(k.Display()).Style(
									s.Grow(1), s.FontSize(13), s.TextColor(iui.BaseContent),
									s.NoWrap(true), s.MaxLines(1), s.Overflow(s.Clip),
								)
								if active {
									ui.Text("Selected").Style(s.FontSize(11.5), s.TextColor(iui.Primary))
								}
							})
						}
					})
				})
				ui.Row().Style(s.Gap(8), s.Justify(s.End), s.Align(s.Center), s.Width(s.Fill), s.PaddingTop(4)).Children(func() {
					iui.Button("Refresh", iui.ButtonOptions{
						Kind: iui.KindQuiet, Disabled: form.agentKeyBusy.Peek(),
						OnClick: func() { a.reloadCredentialAgentKeys(form) },
					})
					iui.Button("Close", iui.ButtonOptions{
						Kind: iui.KindNeutral,
						OnClick: func() {
							form.agentKeysOpen.Set(false)
						},
					})
				})
			})
		})
	})
}
