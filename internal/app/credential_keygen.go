package app

import (
	"strconv"
	"strings"

	"maidkit/internal/model"

	"src.solsynth.dev/islandui/iuf/blueprints/iui"
	s "src.solsynth.dev/islandui/iuf/style"
	"src.solsynth.dev/islandui/iuf/ui"
)

// copyToClipboard writes text through the UI context when a window exists.
func (a *App) copyToClipboard(text string) {
	if a.uiCtx != nil && text != "" {
		a.uiCtx.WriteClipboard(text)
	}
}

// openCredentialKeyGenerator opens the SSH key pair generator dialog for the
// credential form.
func (a *App) openCredentialKeyGenerator(form *credentialForm) {
	if form == nil {
		return
	}
	form.keyGenType.Set("ed25519")
	form.keyGenBits.Set("3072")
	form.keyGenComment.Set(defaultSSHComment)
	form.keyGenPassphrase.Set(form.passphrase.Peek())
	form.keyGenError.Set("")
	form.keyGenPrivate.Set("")
	form.keyGenPublic.Set("")
	form.keyGenBusy.Set(false)
	form.keyGenOpen.Set(true)
}

func (a *App) generateCredentialKeyPair(form *credentialForm) {
	if form == nil || form.keyGenBusy.Peek() {
		return
	}
	form.keyGenError.Set("")
	form.keyGenPrivate.Set("")
	form.keyGenPublic.Set("")
	form.keyGenBusy.Set(true)
	keyType := form.keyGenType.Peek()
	bits := 0
	if keyType == "rsa" {
		var err error
		bits, err = strconv.Atoi(form.keyGenBits.Peek())
		if err != nil {
			form.keyGenBusy.Set(false)
			form.keyGenError.Set("Choose a valid RSA key size.")
			return
		}
	}
	comment := strings.TrimSpace(form.keyGenComment.Peek())
	passphrase := form.keyGenPassphrase.Peek()
	go func() {
		priv, pub, err := generateSSHKeyPair(keyType, bits, passphrase, comment)
		a.post(func() {
			form.keyGenBusy.Set(false)
			if err != nil {
				form.keyGenError.Set(err.Error())
				return
			}
			form.keyGenPrivate.Set(priv)
			form.keyGenPublic.Set(pub)
			form.keyGenError.Set("")
		})
	}()
}

// useGeneratedCredentialKey inserts the generated pair into the credential
// form and copies its public key for authorized_keys.
func (a *App) useGeneratedCredentialKey(form *credentialForm) {
	if form == nil {
		return
	}
	priv := form.keyGenPrivate.Peek()
	pub := form.keyGenPublic.Peek()
	if priv == "" || pub == "" {
		return
	}
	form.kind.Set(string(model.CredentialPrivateKey))
	form.privateKey.Set(priv)
	form.passphrase.Set(form.keyGenPassphrase.Peek())
	form.generatedPublic.Set(pub)
	if strings.TrimSpace(form.name.Peek()) == "" {
		name := strings.TrimSpace(form.keyGenComment.Peek())
		if name == "" {
			name = defaultSSHComment
		}
		form.name.Set(name)
	}
	a.copyToClipboard(pub)
	form.keyGenOpen.Set(false)
	a.notify(iui.ToneSuccess, "Generated key inserted; public key copied to clipboard")
}

func (a *App) credentialKeyGeneratorDialog() {
	ui.DynamicOn(a.credentialForm.Get, func(form *credentialForm) {
		if form == nil {
			return
		}
		appDialog(form.keyGenOpen, iui.DialogOptions{
			Title:     "Generate SSH key",
			MaxWidth:  520,
			MaxHeight: 560,
			OnClose:   func() { form.keyGenOpen.Set(false) },
		}, func() {
			ui.Dynamic(func() {
				pub := form.keyGenPublic.Get()
				busy := form.keyGenBusy.Get()
				if pub != "" {
					ui.Column().Style(s.Gap(10), s.Width(s.Fill)).Children(func() {
						ui.Text("Public key ready to install on servers:").Style(
							s.FontSize(iui.FontBodySize), s.TextColor(iui.Dim), s.LineHeight(1.5),
						)
						box := ui.Box().Style(s.Of(
							s.Width(s.Fill), s.Padding(10, 12), s.Radius(iui.RadiusControl),
							s.Background(iui.Base100),
						))
						box.Children(func() {
							ui.Text(pub).Style(s.Of(
								iui.MonoStyle, s.FontSize(11.5), s.TextColor(iui.BaseContent),
								s.LineHeight(1.5), s.Wrap(true),
							))
						})
						ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
							iui.CopyButton(pub, iui.CopyOptions{Label: "Copy public key"})
						})
						ui.Text("The private key is inserted into the credential form; its public key is copied for authorized_keys.").Style(
							s.FontSize(iui.FontLabelSize), s.TextColor(iui.Faint), s.LineHeight(1.4),
						)
						ui.Row().Style(s.Gap(8), s.Justify(s.End), s.Align(s.Center), s.Width(s.Fill), s.PaddingTop(4)).Children(func() {
							iui.Button("Cancel", iui.ButtonOptions{
								Kind: iui.KindQuiet, OnClick: func() { form.keyGenOpen.Set(false) },
							})
							iui.ButtonPrimary("Use key", iui.ButtonOptions{
								OnClick: func() { a.useGeneratedCredentialKey(form) },
							})
						})
					})
					return
				}
				ui.Column().Style(s.Gap(12), s.Width(s.Fill)).Children(func() {
					iui.Select(form.keyGenType, []string{"ed25519", "rsa"},
						iui.SelectOptions{Label: "Key type"}).Style(s.Width(s.Fill))
					ui.Show(func() bool { return form.keyGenType.Get() == "rsa" }, func() {
						iui.Select(form.keyGenBits, []string{"2048", "3072", "4096"},
							iui.SelectOptions{Label: "RSA key size (bits)"}).Style(s.Width(s.Fill))
					})
					iui.TextField(form.keyGenComment, iui.FieldOptions{
						Label: "Key comment", Placeholder: defaultSSHComment,
					}).Style(s.Width(s.Fill))
					iui.TextField(form.keyGenPassphrase, iui.FieldOptions{
						Label: "Key passphrase (optional)", Password: true,
					}).Style(s.Width(s.Fill))
					ui.DynamicOn(form.keyGenError.Get, func(message string) {
						if message != "" {
							iui.Note(iui.ToneDanger, message)
						}
					})
					ui.Row().Style(s.Gap(8), s.Justify(s.End), s.Align(s.Center), s.Width(s.Fill), s.PaddingTop(4)).Children(func() {
						iui.Button("Cancel", iui.ButtonOptions{
							Kind: iui.KindQuiet, OnClick: func() { form.keyGenOpen.Set(false) },
						})
						label := "Generate key"
						if busy {
							label = "Generating…"
						}
						iui.ButtonPrimary(label, iui.ButtonOptions{
							Disabled: busy,
							OnClick:  func() { a.generateCredentialKeyPair(form) },
						})
					})
				})
			})
		})
	})
}
