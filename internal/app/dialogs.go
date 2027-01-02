package app

import (
	"fmt"
	"strconv"
	"strings"

	"maidkit/internal/model"

	"src.solsynth.dev/islandui/iuf/blueprints/iui"
	s "src.solsynth.dev/islandui/iuf/style"
	"src.solsynth.dev/islandui/iuf/ui"
)

// appDialog presents an IslandUI dialog whose body has consistent insets.
// iui.Dialog leaves body padding to the caller; MaidKit's dialogs are forms,
// notes, and lists aligned with the header's horizontal inset.
func appDialog(open *ui.Signal[bool], o iui.DialogOptions, body func()) {
	iui.Dialog(open, o, func() {
		ui.Column().Style(s.Of(
			s.Width(s.Fill),
			s.Padding(4, 20, 20, 20),
		)).Children(body)
	})
}

func dialogActions(cancelLabel string, onCancel func(), confirmLabel string, tone iui.Tone, onConfirm func(), disabled func() bool) ui.Element {
	row := ui.Row().Style(s.Gap(8), s.Justify(s.End), s.Align(s.Center), s.Width(s.Fill), s.PaddingTop(4))
	row.Children(func() {
		iui.Button(cancelLabel, iui.ButtonOptions{Kind: iui.KindQuiet, OnClick: onCancel})
		kind := iui.KindPrimary
		if tone == iui.ToneDanger {
			kind = iui.KindDanger
		}
		opts := iui.ButtonOptions{Kind: kind, OnClick: onConfirm}
		if disabled != nil {
			opts.Disabled = disabled()
		}
		iui.Button(confirmLabel, opts)
	})
	return row
}

// confirmDialog renders the shared confirmation dialog.
func (a *App) confirmDialog() {
	appDialog(a.confirmOpen, iui.DialogOptions{
		Title: "Confirm action",
		OnClose: func() {
			a.confirmAction.Set(nil)
		},
	}, func() {
		ui.Column().Style(s.Gap(12), s.Width(s.Fill)).Children(func() {
			ui.DynamicOn(a.confirmTitle.Get, func(title string) {
				ui.Text(title).Style(s.FontSize(15), s.FontWeight(s.Bold), s.TextColor(iui.BaseContent))
			})
			ui.DynamicOn(a.confirmBody.Get, func(body string) {
				ui.Text(body).Style(s.FontSize(iui.FontBodySize), s.TextColor(iui.Dim), s.LineHeight(1.55))
			})
			ui.DynamicOn(a.confirmTone.Get, func(tone iui.Tone) {
				ui.Dynamic(func() {
					label := a.confirmLabel.Get()
					dialogActions("Cancel", func() {
						a.confirmOpen.Set(false)
					}, label, tone, func() {
						if action := a.confirmAction.Get(); action != nil {
							action()
						}
					}, nil)
				})
			})
		})
	})
}

// serverEditorDialog renders the server create/edit form.
func (a *App) serverEditorDialog() {
	appDialog(a.serverFormOpen, iui.DialogOptions{
		Title:     "Server",
		MaxWidth:  620,
		MaxHeight: 720,
		OnClose: func() {
			a.serverForm.Set(nil)
		},
	}, func() {
		ui.DynamicOn(a.serverForm.Get, func(form *serverForm) {
			if form == nil {
				return
			}
			a.serverFormBody(form)
			a.agentKeyPickerDialog(form)
			a.tailscalePickerDialog(form)
			ui.Watch(func() string { return form.connectionType.Get() }, func(next, prev string) {
				if next == string(model.ConnectionSerial) && prev != string(model.ConnectionSerial) {
					a.scanSerialDevices(form)
				}
			})
		})
	})
}

func (a *App) serverFormBody(form *serverForm) {
	heading := "New server"
	if form.id != 0 {
		heading = "Edit server"
	}
	ui.Column().Style(s.Gap(12), s.Width(s.Fill)).Children(func() {
		ui.Text(heading).Style(s.FontSize(15), s.FontWeight(s.Bold), s.TextColor(iui.BaseContent))
		iui.TextField(form.name, iui.FieldOptions{Label: "Name", Placeholder: "prod-db"}).Style(s.Width(s.Fill))

		ui.Row().Style(s.Gap(12)).Children(func() {
			ui.Column().Style(s.Grow(1)).Children(func() {
				iui.Select(form.connectionType, []string{"ssh", "serial", "maidcafe"},
					iui.SelectOptions{Label: "Connection type"}).Style(s.Width(s.Fill))
			})
			ui.Column().Style(s.Grow(1), s.Width(120)).Children(func() {
				iui.TextField(form.port, iui.FieldOptions{Label: "Port"}).Style(s.Width(s.Fill))
			})
		})

		ui.Show(func() bool { return form.connectionType.Get() != string(model.ConnectionSerial) }, func() {
			ui.Row().Style(s.Gap(12)).Children(func() {
				ui.Column().Style(s.Grow(1)).Children(func() {
					ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
						iui.TextField(form.host, iui.FieldOptions{Label: "Host", Placeholder: "10.0.0.1"}).Style(s.Width(s.Fill))
						ui.Show(func() bool { return form.connectionType.Get() == string(model.ConnectionSSH) }, func() {
							iui.IconButton("Pick tailnet machine", iui.PublicIcon, iui.ButtonOptions{
								Kind: iui.KindQuiet, Size: iui.SizeSmall,
								OnClick: func() { a.openTailscalePicker(form) },
							})
						})
					})
				})
				ui.Column().Style(s.Grow(1)).Children(func() {
					iui.TextField(form.username, iui.FieldOptions{Label: "Username", Placeholder: "root"}).Style(s.Width(s.Fill))
				})
			})
		})
		ui.Show(func() bool { return form.connectionType.Get() == string(model.ConnectionSerial) }, func() {
			ui.Row().Style(s.Gap(12), s.Align(s.End)).Children(func() {
				ui.Column().Style(s.Grow(1)).Children(func() {
					iui.TextField(form.serialDevice, iui.FieldOptions{Label: "Serial device", Placeholder: "/dev/tty.usbserial"}).Style(s.Width(s.Fill))
				})
				ui.Column().Style(s.Width(120)).Children(func() {
					iui.TextField(form.serialBaud, iui.FieldOptions{Label: "Baud"}).Style(s.Width(s.Fill))
				})
				ui.Dynamic(func() {
					busy := form.serialScanBusy.Get()
					label := "Scan serial devices"
					if busy {
						label = "Scanning…"
					}
					iui.Button(label, iui.ButtonOptions{
						Kind: iui.KindNeutral, Disabled: busy,
						OnClick: func() { a.scanSerialDevices(form) },
					})
				})
			})
			ui.DynamicOn(form.serialScanError.Get, func(msg string) {
				if msg != "" {
					iui.Note(iui.ToneDanger, msg)
				}
			})
			ui.Dynamic(func() {
				devices := form.serialDevices.Get()
				if len(devices) == 0 {
					return
				}
				ui.Column().Style(s.Gap(6), s.Width(s.Fill)).Children(func() {
					ui.Text("Detected serial devices").Style(iui.EyebrowStyle)
					ui.Row().Style(s.Gap(6), s.Wrap(true), s.Align(s.Center)).Children(func() {
						for _, device := range devices {
							dev := device
							selected := form.serialDevice.Get() == dev
							a.dashboardTagChip(dev, selected, func() { form.serialDevice.Set(dev) })
						}
					})
				})
			})
			ui.Row().Style(s.Gap(12)).Children(func() {
				ui.Column().Style(s.Grow(1)).Children(func() {
					iui.Select(form.serialParity, []string{"none", "even", "odd"},
						iui.SelectOptions{Label: "Parity"}).Style(s.Width(s.Fill))
				})
				ui.Column().Style(s.Grow(1)).Children(func() {
					iui.Select(form.serialFlow, []string{"none", "hardware", "software"},
						iui.SelectOptions{Label: "Flow control"}).Style(s.Width(s.Fill))
				})
				ui.Column().Style(s.Width(90)).Children(func() {
					iui.TextField(form.serialBits, iui.FieldOptions{Label: "Data bits"}).Style(s.Width(s.Fill))
				})
				ui.Column().Style(s.Width(90)).Children(func() {
					iui.TextField(form.serialStop, iui.FieldOptions{Label: "Stop bits"}).Style(s.Width(s.Fill))
				})
			})
		})
		ui.Show(func() bool { return form.connectionType.Get() == string(model.ConnectionMaidCafe) }, func() {
			ui.Text("MaidCafe daemon").Style(iui.EyebrowStyle)
			iui.TextField(form.maidCafeURL, iui.FieldOptions{
				Label: "Daemon endpoint", Placeholder: "http://127.0.0.1:8747 or https://host.example",
			}).Style(s.Width(s.Fill))
			ui.Row().Style(s.Gap(12)).Children(func() {
				ui.Column().Style(s.Grow(1)).Children(func() {
					iui.TextField(form.maidCafeSecret, iui.FieldOptions{
						Label: "Terminal secret", Password: true,
						Placeholder: "Leave blank to keep the stored secret",
					}).Style(s.Width(s.Fill))
				})
				ui.Column().Style(s.Grow(1)).Children(func() {
					iui.TextField(form.maidCafeDaemonID, iui.FieldOptions{Label: "Cloud daemon ID", Placeholder: "UUID for relayed sessions"}).Style(s.Width(s.Fill))
				})
			})
			ui.Row().Style(s.Gap(12), s.Align(s.Center)).Children(func() {
				ui.Column().Style(s.Grow(1)).Children(func() {
					iui.TextField(form.maidCafeUser, iui.FieldOptions{Label: "Run as user", Placeholder: "Daemon account"}).Style(s.Width(s.Fill))
				})
				ui.Switch(form.maidCafeViaCloud, "Relay through MaidCafe cloud")
			})
		})

		ui.Show(func() bool { return form.connectionType.Get() == string(model.ConnectionSSH) }, func() {
			ui.Text("Credential").Style(iui.EyebrowStyle)
			ui.Dynamic(func() {
				creds := a.credentials.Get()
				options := []string{"none", "new"}
				names := map[string]string{"none": "None", "new": "New credential"}
				for _, cred := range creds {
					key := "id:" + strconv.FormatInt(cred.ID, 10)
					options = append(options, key)
					names[key] = cred.Name + " · " + credentialTypeLabel(cred.Type)
				}
				iui.SelectNamed(form.credentialChoice, options, func(key string) string {
					if label, ok := names[key]; ok {
						return label
					}
					return key
				}, iui.SelectOptions{
					Label: "Saved credential",
					Hint:  "Share one saved credential across servers, or create a new one for this server.",
				}).Style(s.Width(s.Fill))
			})
			ui.Show(func() bool { return form.credentialChoice.Get() == "new" }, func() {
				ui.Text("Authentication").Style(iui.EyebrowStyle)
				iui.Select(form.authType, []string{"password", "privateKey", "sshAgent", "none"},
					iui.SelectOptions{Label: "Type"}).Style(s.Width(s.Fill))
				ui.Show(func() bool { return form.authType.Get() == string(model.CredentialPassword) }, func() {
					ui.Row().Style(s.Gap(8), s.Align(s.End)).Children(func() {
						ui.Column().Style(s.Grow(1)).Children(func() {
							iui.TextField(form.password, iui.FieldOptions{Label: "Password", Password: true}).Style(s.Width(s.Fill))
						})
						a.outlinedActionButton("Generate password", iui.AutoFixHighIcon, func() {
							pw, err := generatePassword(20, true, true, true, true)
							if err != nil {
								form.formError.Set(err.Error())
								return
							}
							form.password.Set(pw)
						})
					})
				})
				ui.Show(func() bool { return form.authType.Get() == string(model.CredentialPrivateKey) }, func() {
					ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
						ui.Text("Private key").Style(s.FontSize(iui.FontBodySize), s.TextColor(iui.Dim), s.Grow(1))
						a.outlinedActionButton("Import key file", iui.UploadIcon, func() { a.importServerKeyFile(form) })
					})
					iui.TextArea(form.privateKey, iui.FieldOptions{Label: "Private key", Placeholder: "-----BEGIN OPENSSH PRIVATE KEY-----"}).Style(s.Of(s.Width(s.Fill), s.MinHeight(96)))
					iui.TextField(form.passphrase, iui.FieldOptions{Label: "Key passphrase", Password: true}).Style(s.Width(s.Fill))
				})
				ui.Show(func() bool { return form.authType.Get() == string(model.CredentialAgent) }, func() {
					ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
						ui.Text("SSH agent identity").Style(s.FontSize(iui.FontBodySize), s.TextColor(iui.Dim), s.Grow(1))
						iui.Button("Pick from agent", iui.ButtonOptions{Kind: iui.KindNeutral, OnClick: func() { a.openAgentKeyPicker(form) }})
					})
					ui.DynamicOn(form.agentComment.Get, func(comment string) {
						if strings.TrimSpace(comment) != "" {
							iui.Note(iui.ToneInfo, "Using "+comment)
						}
					})
					iui.TextField(form.agentPublicKey, iui.FieldOptions{Label: "Agent public key (base64 wire blob)"}).Style(s.Width(s.Fill))
					iui.TextField(form.agentComment, iui.FieldOptions{Label: "Agent comment"}).Style(s.Width(s.Fill))
				})
			})
		})
		ui.Show(func() bool { return form.connectionType.Get() == string(model.ConnectionSSH) }, func() {
			ui.Text("Jump host").Style(iui.EyebrowStyle)
			ui.Dynamic(func() {
				servers := a.servers.Get()
				options := []string{"none"}
				names := map[string]string{"none": "No jump host"}
				known := false
				for _, srv := range servers {
					key := strconv.FormatInt(srv.ID, 10)
					if form.id != 0 && srv.ID == form.id {
						continue
					}
					if srv.ConnectionType != model.ConnectionSSH {
						continue
					}
					options = append(options, key)
					names[key] = srv.Name
					if form.jumpHost.Peek() == key {
						known = true
					}
				}
				if current := form.jumpHost.Peek(); current != "none" && current != "" && !known {
					options = append(options, current)
					names[current] = "Missing jump host (#" + current + ")"
				}
				iui.SelectNamed(form.jumpHost, options, func(key string) string {
					if label, ok := names[key]; ok {
						return label
					}
					return key
				}, iui.SelectOptions{
					Label: "Jump host",
					Hint:  "Connect to this server through another saved SSH server.",
				}).Style(s.Width(s.Fill))
			})
		})

		ui.Text("Proxy").Style(iui.EyebrowStyle)
		iui.Select(form.proxyType, []string{"none", "http", "socks5"},
			iui.SelectOptions{Label: "Type"}).Style(s.Width(s.Fill))
		ui.Show(func() bool { return form.proxyType.Get() != string(model.ProxyNone) && form.proxyType.Get() != "" }, func() {
			ui.Row().Style(s.Gap(12)).Children(func() {
				ui.Column().Style(s.Grow(1)).Children(func() {
					iui.TextField(form.proxyHost, iui.FieldOptions{Label: "Proxy host"}).Style(s.Width(s.Fill))
				})
				ui.Column().Style(s.Width(110)).Children(func() {
					iui.TextField(form.proxyPort, iui.FieldOptions{Label: "Port"}).Style(s.Width(s.Fill))
				})
			})
			ui.Row().Style(s.Gap(12)).Children(func() {
				ui.Column().Style(s.Grow(1)).Children(func() {
					iui.TextField(form.proxyUsername, iui.FieldOptions{Label: "Proxy username"}).Style(s.Width(s.Fill))
				})
				ui.Column().Style(s.Grow(1)).Children(func() {
					iui.TextField(form.proxyPassword, iui.FieldOptions{Label: "Proxy password", Password: true}).Style(s.Width(s.Fill))
				})
			})
		})

		ui.Text("Environment and organization").Style(iui.EyebrowStyle)
		iui.TextField(form.tags, iui.FieldOptions{Label: "Tags", Placeholder: "prod, eu-west"}).Style(s.Width(s.Fill))
		iui.TextArea(form.environment, iui.FieldOptions{Label: "Environment", Placeholder: "KUBECONFIG=/etc/kubernetes/admin.conf"}).Style(s.Of(s.Width(s.Fill), s.MinHeight(72)))
		ui.Row().Style(s.Gap(12)).Children(func() {
			ui.Column().Style(s.Grow(1)).Children(func() {
				iui.TextField(form.initialPath, iui.FieldOptions{Label: "Initial directory"}).Style(s.Width(s.Fill))
			})
			ui.Column().Style(s.Grow(1)).Children(func() {
				iui.TextField(form.favorites, iui.FieldOptions{Label: "Favorite directories", Placeholder: "/etc, /var/log"}).Style(s.Width(s.Fill))
			})
		})
		ui.Row().Style(s.Gap(16), s.Align(s.Center)).Children(func() {
			ui.Switch(form.collectStats, "Collect stats")
			ui.Switch(form.collectSystem, "Collect system info")
		})
		ui.Show(func() bool { return form.connectionType.Get() == string(model.ConnectionSSH) }, func() {
			ui.Text("Initial snippets").Style(iui.EyebrowStyle)
			ui.Text("Snippets typed into a new interactive SSH shell after the connection opens.").Style(
				s.FontSize(iui.FontLabelSize), s.TextColor(iui.Faint), s.LineHeight(1.4),
			)
			ui.Dynamic(func() {
				snippets := a.snippets.Get()
				if len(snippets) == 0 {
					ui.Text("No snippets saved yet.").Style(s.FontSize(iui.FontLabelSize), s.TextColor(iui.Faint))
					return
				}
				ui.Column().Style(s.Gap(4), s.Width(s.Fill)).Children(func() {
					for _, snippet := range snippets {
						toggle, ok := form.snippetToggles[snippet.ID]
						if !ok {
							toggle = ui.NewSignal(false)
							form.snippetToggles[snippet.ID] = toggle
						}
						ui.Checkbox(toggle, snippet.Name)
					}
				})
			})
		})

		ui.DynamicOn(form.formError.Get, func(msg string) {
			if msg != "" {
				iui.Note(iui.ToneDanger, msg)
			}
		})
		dialogActions("Cancel", func() {
			a.serverFormOpen.Set(false)
			a.serverForm.Set(nil)
		}, "Save server", iui.TonePrimary, a.saveServerForm, nil)
	})
}

// importDialog renders the connection import flow.
func (a *App) importDialog() {
	appDialog(a.importOpen, iui.DialogOptions{
		Title:     "Import connections",
		MaxWidth:  620,
		MaxHeight: 680,
		OnClose: func() {
			a.importState.Set(nil)
		},
	}, func() {
		ui.DynamicOn(a.importState.Get, func(st *importDialogState) {
			if st == nil {
				return
			}
			ui.Column().Style(s.Gap(12), s.Width(s.Fill)).Children(func() {
				ui.Text(st.sourceLabel).Style(s.FontSize(14), s.FontWeight(s.Semibold), s.TextColor(iui.BaseContent))
				ui.Show(st.needsPass, func() {
					ui.Text("The file holds encrypted secrets. Enter the passphrase used when it was exported.").Style(
						s.FontSize(iui.FontBodySize), s.TextColor(iui.Dim),
					)
					pw := iui.TextField(st.passphrase, iui.FieldOptions{Label: "Passphrase", Password: true})
					pw.Input.OnSubmit(func() { a.submitImportPassphrase() })
					pw.Focus()
					dialogActions("Cancel", func() { a.importOpen.Set(false) }, "Unlock", iui.TonePrimary, a.submitImportPassphrase, nil)
				})
				ui.Show(func() bool { return !st.needsPass.Get() && len(st.candidates.Get()) > 0 }, func() {
					ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
						iui.Button("Select all", iui.ButtonOptions{Kind: iui.KindQuiet, Size: iui.SizeXSmall, OnClick: func() {
							for _, item := range st.candidates.Peek() {
								item.selected.Set(true)
							}
						}})
						iui.Button("Select none", iui.ButtonOptions{Kind: iui.KindQuiet, Size: iui.SizeXSmall, OnClick: func() {
							for _, item := range st.candidates.Peek() {
								item.selected.Set(false)
							}
						}})
						ui.Dynamic(func() {
							selected := 0
							for _, item := range st.candidates.Get() {
								if item.selected.Get() {
									selected++
								}
							}
							ui.Text(fmt.Sprintf("%d of %d selected", selected, len(st.candidates.Get()))).Style(
								s.FontSize(iui.FontLabelSize), s.TextColor(iui.Faint),
							)
						})
					})
					ui.Column().Style(s.Gap(8), s.Width(s.Fill)).Children(func() {
						ui.For(st.candidates, func(c *importCandidateUI) *importCandidateUI { return c }, func(c *importCandidateUI) {
							row := ui.Row().Style(s.Of(
								s.Width(s.Fill), s.Gap(10), s.Align(s.Center), s.Padding(10, 12),
								s.Radius(iui.RadiusMark), s.Background(iui.Raised),
							))
							row.Children(func() {
								ui.Checkbox(c.selected, c.connection.Name)
								ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
									ui.Row().Style(s.Gap(8), s.Wrap(true), s.Align(s.Center)).Children(func() {
										ui.Text(c.connection.Name).Style(
											s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(iui.BaseContent),
										)
										iui.Chip(c.connection.Source)
										if c.existing != nil {
											iui.Chip("already exists")
										}
									})
									ui.Text(candidateSummary(c)).Style(
										s.FontSize(iui.FontLabelSize), s.TextColor(iui.Faint),
										s.NoWrap(true), s.Overflow(s.Clip),
									)
								})
							})
						})
					})
				})
				ui.DynamicOn(st.firstError.Get, func(msg string) {
					if msg != "" {
						iui.Note(iui.ToneWarning, msg)
					}
				})
				ui.Dynamic(func() {
					msg := st.errorMsg.Get()
					if msg != "" && !st.needsPass.Get() {
						iui.Note(iui.ToneDanger, msg)
					}
				})
				ui.Show(func() bool { return st.needsPass.Get() }, func() {
					ui.Dynamic(func() {
						if msg := st.errorMsg.Get(); msg != "" {
							iui.Note(iui.ToneDanger, msg)
						}
					})
				})
				ui.Show(func() bool { return !st.needsPass.Get() && len(st.candidates.Get()) > 0 }, func() {
					dialogActions("Cancel", func() { a.importOpen.Set(false) }, "Import selected", iui.TonePrimary, a.confirmImport, nil)
				})
			})
		})
	})
}

func candidateSummary(c *importCandidateUI) string {
	conn := c.connection
	var parts []string
	if conn.Username != "" {
		parts = append(parts, conn.Username+"@"+conn.Host)
	} else {
		parts = append(parts, conn.Host)
	}
	parts = append(parts, fmt.Sprintf("port %d", conn.Port))
	if len(conn.Tags) > 0 {
		parts = append(parts, "tags: "+strings.Join(conn.Tags, ", "))
	}
	if conn.Credential != nil {
		parts = append(parts, "credential: "+string(conn.Credential.Type))
	}
	return strings.Join(parts, " · ")
}

// exportDialog renders connection export options.
func (a *App) exportDialog() {
	appDialog(a.exportOpen, iui.DialogOptions{
		Title:    "Export connections",
		MaxWidth: 520,
		OnClose:  func() { a.exportState.Set(nil) },
	}, func() {
		ui.DynamicOn(a.exportState.Get, func(st *exportDialogState) {
			if st == nil {
				return
			}
			ui.Column().Style(s.Gap(12), s.Width(s.Fill)).Children(func() {
				iui.Select(st.format, []string{"json-redacted", "json-protected", "csv"},
					iui.SelectOptions{Label: "Format"}).Style(s.Width(s.Fill))
				ui.DynamicOn(st.format.Get, func(format string) {
					switch format {
					case "json-redacted":
						ui.Text("Portable JSON without credentials, proxy passwords or environment variables.").Style(s.FontSize(iui.FontLabelSize), s.TextColor(iui.Faint))
					case "json-protected":
						ui.Text("JSON with credentials, proxy passwords and environment variables in a passphrase-encrypted block.").Style(s.FontSize(iui.FontLabelSize), s.TextColor(iui.Faint))
						iui.TextField(st.passphrase, iui.FieldOptions{Label: "Passphrase", Password: true}).Style(s.Width(s.Fill))
					case "csv":
						ui.Text("A redacted table of name, host, port, username, auth type, tags and connection type.").Style(s.FontSize(iui.FontLabelSize), s.TextColor(iui.Faint))
					}
				})
				ui.DynamicOn(st.errorMsg.Get, func(msg string) {
					if msg != "" {
						iui.Note(iui.ToneDanger, msg)
					}
				})
				dialogActions("Cancel", func() { a.exportOpen.Set(false) }, "Export", iui.TonePrimary, a.confirmExportConnections, nil)
			})
		})
	})
}

// backupDialog renders vault backup export/import.
func (a *App) backupDialog() {
	appDialog(a.backupOpen, iui.DialogOptions{
		Title:    "Vault backup",
		MaxWidth: 520,
		OnClose:  func() { a.backupState.Set(nil) },
	}, func() {
		ui.DynamicOn(a.backupState.Get, func(st *backupDialogState) {
			if st == nil {
				return
			}
			exporting := st.mode.Get() == "export"
			ui.Column().Style(s.Gap(12), s.Width(s.Fill)).Children(func() {
				ui.DynamicOn(st.mode.Get, func(mode string) {
					if mode == "export" {
						ui.Text("Encrypts servers, credentials and snippets into a portable .mkb archive. Vault metadata and workspace state are not included.").Style(
							s.FontSize(iui.FontBodySize), s.TextColor(iui.Dim), s.LineHeight(1.5),
						)
					} else {
						ui.Text("Import \""+st.sourceName+"\" into this vault. Existing servers, credentials and snippets are replaced with the archive's.").Style(
							s.FontSize(iui.FontBodySize), s.TextColor(iui.Dim), s.LineHeight(1.5),
						)
					}
				})
				pw := iui.TextField(st.passphrase, iui.FieldOptions{Label: "Backup passphrase", Password: true})
				pw.Focus()
				pw.Input.OnSubmit(func() {
					if exporting {
						a.confirmBackupExport()
					} else {
						a.confirmBackupImport()
					}
				})
				ui.DynamicOn(st.errorMsg.Get, func(msg string) {
					if msg != "" {
						iui.Note(iui.ToneDanger, msg)
					}
				})
				label := "Import backup"
				action := a.confirmBackupImport
				if exporting {
					label = "Export backup"
					action = a.confirmBackupExport
				}
				dialogActions("Cancel", func() { a.backupOpen.Set(false) }, label, iui.TonePrimary, action, nil)
			})
		})
	})
}

func (a *App) createVaultDialog() {
	appDialog(a.createVaultOpen, iui.DialogOptions{
		Title:    "New vault",
		MaxWidth: 480,
		OnClose: func() {
			a.createVaultError.Set("")
			a.createVaultPass.Set("")
			a.createVaultConfirm.Set("")
		},
	}, func() {
		ui.Column().Style(s.Gap(12), s.Width(s.Fill)).Children(func() {
			ui.Text("A vault is a separate encrypted database of servers, credentials and history. Choose a name and a strong password.").Style(
				s.FontSize(iui.FontBodySize), s.TextColor(iui.Dim), s.LineHeight(1.5),
			)
			iui.TextField(a.createVaultName, iui.FieldOptions{Label: "Vault name"}).Style(s.Width(s.Fill))
			iui.TextField(a.createVaultPass, iui.FieldOptions{Label: "Password", Password: true}).Style(s.Width(s.Fill))
			confirm := iui.TextField(a.createVaultConfirm, iui.FieldOptions{Label: "Confirm password", Password: true})
			confirm.Input.OnSubmit(func() { a.createVaultFromDialog() })
			confirm.Style(s.Width(s.Fill))
			ui.DynamicOn(a.createVaultError.Get, func(msg string) {
				if msg != "" {
					iui.Note(iui.ToneDanger, msg)
				}
			})
			dialogActions("Cancel", func() { a.createVaultOpen.Set(false) }, "Create vault", iui.TonePrimary, a.createVaultFromDialog, nil)
		})
	})
}

func (a *App) changePasswordDialog() {
	appDialog(a.changePassOpen, iui.DialogOptions{
		Title:    "Change vault password",
		MaxWidth: 480,
		OnClose: func() {
			a.changePassError.Set("")
			a.changePassNew.Set("")
			a.changePassConfirm.Set("")
		},
	}, func() {
		ui.Column().Style(s.Gap(12), s.Width(s.Fill)).Children(func() {
			ui.Text("The vault data key is re-wrapped with the new password. Existing credentials and files stay valid.").Style(
				s.FontSize(iui.FontBodySize), s.TextColor(iui.Dim), s.LineHeight(1.5),
			)
			iui.TextField(a.changePassNew, iui.FieldOptions{Label: "New password", Password: true}).Style(s.Width(s.Fill))
			confirm := iui.TextField(a.changePassConfirm, iui.FieldOptions{Label: "Confirm new password", Password: true})
			confirm.Input.OnSubmit(func() { a.changeVaultPassword() })
			confirm.Style(s.Width(s.Fill))
			ui.DynamicOn(a.changePassError.Get, func(msg string) {
				if msg != "" {
					iui.Note(iui.ToneDanger, msg)
				}
			})
			dialogActions("Cancel", func() { a.changePassOpen.Set(false) }, "Change password", iui.TonePrimary, a.changeVaultPassword, nil)
		})
	})
}
