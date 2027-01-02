package app

import (
	"fmt"
	"strings"

	"maidkit/internal/model"
	"maidkit/internal/sshx"

	"src.solsynth.dev/islandui/iuf/blueprints/iui"
	s "src.solsynth.dev/islandui/iuf/style"
	"src.solsynth.dev/islandui/iuf/ui"
)

// credentialForm holds the editable fields of the credential dialog.
type credentialForm struct {
	id              int64
	existing        model.CredentialType
	name            *ui.Signal[string]
	kind            *ui.Signal[string]
	password        *ui.Signal[string]
	privateKey      *ui.Signal[string]
	passphrase      *ui.Signal[string]
	publicKey       *ui.Signal[string]
	comment         *ui.Signal[string]
	generatedPublic *ui.Signal[string]
	revealSecret    *ui.Signal[bool]
	errorMsg        *ui.Signal[string]

	agentKeysOpen  *ui.Signal[bool]
	agentKeyBusy   *ui.Signal[bool]
	agentKeyError  *ui.Signal[string]
	agentKeyLoaded *ui.Signal[bool]
	agentKeyList   *ui.Signal[[]sshx.AgentKey]

	keyGenOpen       *ui.Signal[bool]
	keyGenType       *ui.Signal[string]
	keyGenBits       *ui.Signal[string]
	keyGenComment    *ui.Signal[string]
	keyGenPassphrase *ui.Signal[string]
	keyGenBusy       *ui.Signal[bool]
	keyGenError      *ui.Signal[string]
	keyGenPrivate    *ui.Signal[string]
	keyGenPublic     *ui.Signal[string]
}

func newCredentialForm(credential *model.Credential) *credentialForm {
	form := &credentialForm{
		name:             ui.NewSignal(""),
		kind:             ui.NewSignal(string(model.CredentialPassword)),
		password:         ui.NewSignal(""),
		privateKey:       ui.NewSignal(""),
		passphrase:       ui.NewSignal(""),
		publicKey:        ui.NewSignal(""),
		comment:          ui.NewSignal(""),
		generatedPublic:  ui.NewSignal(""),
		revealSecret:     ui.NewSignal(false),
		errorMsg:         ui.NewSignal(""),
		agentKeysOpen:    ui.NewSignal(false),
		agentKeyBusy:     ui.NewSignal(false),
		agentKeyError:    ui.NewSignal(""),
		agentKeyLoaded:   ui.NewSignal(false),
		agentKeyList:     ui.NewSignalFunc[[]sshx.AgentKey](nil, nil),
		keyGenOpen:       ui.NewSignal(false),
		keyGenType:       ui.NewSignal("ed25519"),
		keyGenBits:       ui.NewSignal("3072"),
		keyGenComment:    ui.NewSignal(defaultSSHComment),
		keyGenPassphrase: ui.NewSignal(""),
		keyGenBusy:       ui.NewSignal(false),
		keyGenError:      ui.NewSignal(""),
		keyGenPrivate:    ui.NewSignal(""),
		keyGenPublic:     ui.NewSignal(""),
	}
	if credential != nil {
		form.id = credential.ID
		form.existing = credential.Type
		form.name.Set(credential.Name)
		form.kind.Set(string(credential.Type))
	}
	return form
}

func (a *App) credentialsPage() {
	pageScroll(func() {
		iui.PageHeader(iui.PageHeaderOptions{
			Title:       "Credentials",
			Eyebrow:     "SECURITY",
			Description: "Named passwords, private keys and SSH-agent identities encrypted inside the vault. Servers can share one credential.",
			Actions: func() {
				iui.ButtonPrimary("Add credential", iui.ButtonOptions{OnClick: func() { a.openCredentialEditor(nil) }})
			},
		})
		ui.Dynamic(func() {
			items := a.credentials.Get()
			if len(items) == 0 {
				iui.EmptyState(iui.EmptyStateOptions{
					Icon:  iui.KeyIcon,
					Title: "No saved credentials",
					Body:  "Saving credentials here lets several servers share the same password or key, and lets you rotate it in one place.",
					Action: func() {
						iui.ButtonPrimary("Add credential", iui.ButtonOptions{OnClick: func() { a.openCredentialEditor(nil) }})
					},
				})
				return
			}
			counts := map[int64]int{}
			for _, srv := range a.servers.Peek() {
				if srv.CredentialID != nil {
					counts[*srv.CredentialID]++
				}
			}
			ui.Column().Style(s.Of(
				s.Width(s.Fill), s.Padding(4), s.Gap(2),
				s.Radius(iui.RadiusCard), s.Background(iui.CardBg),
			)).Children(func() {
				ui.For(a.credentials, func(c model.Credential) int64 { return c.ID }, func(c model.Credential) {
					cred := c
					row := ui.Row().Style(s.Of(
						pageMotion, s.Enter(s.Opacity(0), s.Y(6)), s.Exit(s.Opacity(0)),
						s.Width(s.Fill), s.Padding(10, 12), s.Gap(12), s.Align(s.Center),
						s.Radius(iui.RadiusControl), s.Background(iui.Base100),
					))
					row.Children(func() {
						iui.KeyIcon.Element(18).Style(s.TextColor(iui.Primary), s.NoShrink(true))
						col := ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2))
						col.Children(func() {
							ui.Text(cred.Name).Style(
								s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(iui.BaseContent),
							)
							ui.Text(credentialTypeLabel(cred.Type)).Style(
								s.FontSize(11.5), s.TextColor(iui.Faint),
							)
						})
						used := counts[cred.ID]
						if used > 0 {
							iui.Chip(formatCount(used, "server"))
						}
						iui.IconButton("Edit credential "+cred.Name, iui.EditIcon, iui.ButtonOptions{
							Kind: iui.KindQuiet, Size: iui.SizeXSmall,
							OnClick: func() { a.openCredentialEditor(&cred) },
						})
						iui.IconButton("Delete credential "+cred.Name, iui.DeleteIcon, iui.ButtonOptions{
							Kind: iui.KindQuiet, Size: iui.SizeXSmall,
							OnClick: func() { a.deleteCredential(cred) },
						})
					})
				})
			})
		})
	})
}

func credentialTypeLabel(kind model.CredentialType) string {
	switch kind {
	case model.CredentialPassword:
		return "Password"
	case model.CredentialPrivateKey:
		return "Private key"
	case model.CredentialAgent:
		return "SSH agent"
	case model.CredentialNone:
		return "None"
	default:
		return string(kind)
	}
}

func formatCount(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

func (a *App) openCredentialEditor(credential *model.Credential) {
	form := newCredentialForm(credential)
	if credential != nil && a.store != nil {
		if cred, err := a.store.DecryptCredential(a.ctx, *credential); err == nil {
			if cred.Password != nil {
				form.password.Set(*cred.Password)
			}
			if cred.PrivateKey != nil {
				form.privateKey.Set(*cred.PrivateKey)
			}
			if cred.KeyPassphrase != nil {
				form.passphrase.Set(*cred.KeyPassphrase)
			}
			if cred.AgentPublicKey != nil {
				form.publicKey.Set(*cred.AgentPublicKey)
			}
			if cred.AgentComment != nil {
				form.comment.Set(*cred.AgentComment)
			}
		} else {
			form.errorMsg.Set("Could not read the saved secret: " + friendlyError(err))
		}
	}
	a.credentialForm.Set(form)
	a.credentialFormOpen.Set(true)
}

func (a *App) credentialDialog() {
	appDialog(a.credentialFormOpen, iui.DialogOptions{
		Title: "Credential", MaxWidth: 560, MaxHeight: 760,
		OnClose: func() {
			a.credentialFormOpen.Set(false)
			a.credentialForm.Set(nil)
		},
	}, func() {
		ui.DynamicOn(a.credentialForm.Get, func(form *credentialForm) {
			if form == nil {
				return
			}
			heading := "New credential"
			if form.id != 0 {
				heading = "Edit credential"
			}
			ui.Column().Style(s.Gap(12), s.Width(s.Fill)).Children(func() {
				ui.Text(heading).Style(s.FontSize(15), s.FontWeight(s.Bold), s.TextColor(iui.BaseContent))
				iui.TextField(form.name, iui.FieldOptions{Label: "Name", Placeholder: "prod-root"}).Style(s.Width(s.Fill))
				ui.Dynamic(func() {
					options := []string{"password", "privateKey", "sshAgent"}
					if form.id != 0 {
						options = []string{string(form.existing)}
					}
					sel := iui.Select(form.kind, options, iui.SelectOptions{Label: "Type"})
					sel.Style(s.Width(s.Fill))
					if form.id != 0 {
						sel.Disabled(true)
					}
				})
				keepHint := ""
				if form.id != 0 {
					keepHint = "Leave blank to keep the saved secret"
				}
				ui.DynamicOn(form.kind.Get, func(kind string) {
					switch model.CredentialType(kind) {
					case model.CredentialPrivateKey:
						ui.Row().Style(s.Gap(8), s.Wrap(true), s.Align(s.Center)).Children(func() {
							a.outlinedActionButton("Import key file", iui.UploadIcon, func() {
								a.importCredentialKeyFile(form)
							})
							a.outlinedActionButton("Generate SSH key", iui.KeyIcon, func() {
								a.openCredentialKeyGenerator(form)
							})
						})
						iui.TextArea(form.privateKey, iui.FieldOptions{
							Label: "Private key", Placeholder: "-----BEGIN OPENSSH PRIVATE KEY-----",
						}).Style(s.Of(s.Width(s.Fill), s.MinHeight(84)))
						iui.TextField(form.passphrase, iui.FieldOptions{Label: "Key passphrase", Password: true, Placeholder: keepHint}).Style(s.Width(s.Fill))
						ui.Dynamic(func() {
							key := strings.TrimSpace(form.privateKey.Get())
							if key == "" {
								return
							}
							iui.CopyButton(key, iui.CopyOptions{Label: "Copy private key"})
						})
						ui.DynamicOn(form.generatedPublic.Get, func(pub string) {
							if pub == "" {
								return
							}
							iui.Note(iui.ToneSuccess, "Public key ready to install on servers:")
							ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
								ui.Text(pub).Style(s.Of(
									s.Grow(1), s.MinWidth(0), s.FontSize(11), s.TextColor(iui.BaseContent),
									s.NoWrap(true), s.Overflow(s.Clip),
								))
								iui.CopyButton(pub, iui.CopyOptions{Label: "Copy public key"})
							})
						})
					case model.CredentialAgent:
						ui.Dynamic(func() {
							pub := strings.TrimSpace(form.publicKey.Get())
							comment := strings.TrimSpace(form.comment.Get())
							summary := "No SSH-agent identity chosen yet."
							if pub != "" {
								summary = "Selected identity"
								if comment != "" {
									summary = "Selected identity: " + comment
								}
							}
							ui.Text(summary).Style(s.FontSize(12.5), s.TextColor(iui.Dim))
						})
						ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
							iui.Button("Choose from agent", iui.ButtonOptions{
								Kind:    iui.KindNeutral,
								OnClick: func() { a.openCredentialAgentKeyPicker(form) },
							})
							ui.Dynamic(func() {
								pub := strings.TrimSpace(form.publicKey.Get())
								if pub != "" {
									iui.CopyButton(pub, iui.CopyOptions{Label: "Copy agent public key"})
								}
							})
						})
						iui.TextField(form.publicKey, iui.FieldOptions{Label: "Agent public key (base64 wire blob)", Placeholder: keepHint}).Style(s.Width(s.Fill))
						iui.TextField(form.comment, iui.FieldOptions{Label: "Agent comment"}).Style(s.Width(s.Fill))
					default:
						ui.Dynamic(func() {
							reveal := form.revealSecret.Get()
							pw := form.password.Get()
							ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.End)).Children(func() {
								ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
									iui.TextField(form.password, iui.FieldOptions{
										Label: "Password", Password: !reveal, Placeholder: keepHint,
									}).Style(s.Width(s.Fill))
								})
								toggleLabel := "Show password"
								toggleIcon := iui.ViewIcon
								if reveal {
									toggleLabel = "Hide password"
									toggleIcon = iui.VisibilityOffIcon
								}
								iui.IconButton(toggleLabel, toggleIcon, iui.ButtonOptions{
									Kind: iui.KindQuiet, Tooltip: toggleLabel,
									OnClick: func() { form.revealSecret.Set(!form.revealSecret.Peek()) },
								})
								if pw != "" {
									iui.CopyButton(pw, iui.CopyOptions{Label: "Copy password"})
								}
								a.outlinedActionButton("Generate", iui.AutoFixHighIcon, func() {
									pw, err := generatePassword(20, true, true, true, true)
									if err != nil {
										form.errorMsg.Set(err.Error())
										return
									}
									form.password.Set(pw)
									form.revealSecret.Set(true)
								})
							})
						})
					}
				})
				ui.DynamicOn(form.errorMsg.Get, func(message string) {
					if message != "" {
						iui.Note(iui.ToneDanger, message)
					}
				})
				dialogActions("Cancel", func() {
					a.credentialFormOpen.Set(false)
					a.credentialForm.Set(nil)
				}, "Save credential", iui.ToneNeutral, a.saveCredential, nil)
			})
		})
		a.credentialKeyGeneratorDialog()
		a.credentialAgentKeyPickerDialog()
	})
}

func (a *App) saveCredential() {
	form := a.credentialForm.Peek()
	if form == nil {
		return
	}
	form.errorMsg.Set("")
	name := strings.TrimSpace(form.name.Peek())
	if name == "" {
		form.errorMsg.Set("A credential needs a name.")
		return
	}
	kind := model.CredentialType(form.kind.Peek())
	keepSecret := form.id != 0 && kind == form.existing
	var cred *model.ServerCredential
	switch kind {
	case model.CredentialPassword:
		if pw := form.password.Peek(); pw != "" {
			c := model.NewPasswordCredential(pw)
			cred = &c
		}
	case model.CredentialPrivateKey:
		if key := strings.TrimSpace(form.privateKey.Peek()); key != "" {
			if strings.TrimSpace(form.passphrase.Peek()) == "" && privateKeyNeedsPassphrase(key) {
				form.errorMsg.Set("This private key is passphrase-protected; enter its passphrase.")
				return
			}
			c := model.NewKeyCredential(key, form.passphrase.Peek())
			cred = &c
		}
	case model.CredentialAgent:
		if pub := strings.TrimSpace(form.publicKey.Peek()); pub != "" {
			c := model.AgentCredential(pub, strings.TrimSpace(form.comment.Peek()))
			cred = &c
		}
	default:
		form.errorMsg.Set("Unsupported authentication type.")
		return
	}
	if cred == nil && !keepSecret {
		form.errorMsg.Set("Enter the credential secret.")
		return
	}
	var err error
	var saved model.Credential
	if form.id == 0 {
		if cred == nil {
			form.errorMsg.Set("Enter the credential secret.")
			return
		}
		saved, err = a.store.CreateCredential(a.ctx, name, *cred)
	} else {
		saved, err = a.store.UpdateCredential(a.ctx, form.id, name, cred)
	}
	if err != nil {
		form.errorMsg.Set(friendlyError(err))
		return
	}
	a.credentialFormOpen.Set(false)
	a.credentialForm.Set(nil)
	a.refreshData()
	a.notify(iui.ToneSuccess, "Saved credential \""+saved.Name+"\"")
}

func (a *App) deleteCredential(credential model.Credential) {
	target := credential
	a.openConfirm("Delete credential?", "\""+target.Name+"\" will be deleted. Servers using it keep working with their own connection details, but lose the shared credential until edited.", "Delete credential", iui.ToneDanger, func() {
		if err := a.store.DeleteCredential(a.ctx, target.ID); err != nil {
			a.notify(iui.ToneDanger, friendlyError(err))
			return
		}
		a.confirmOpen.Set(false)
		a.refreshData()
		a.notify(iui.ToneSuccess, "Credential \""+target.Name+"\" deleted")
	})
}
