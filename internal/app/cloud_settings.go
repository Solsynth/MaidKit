package app

import (
	"fmt"
	"strconv"
	"strings"

	"maidkit/internal/cloud"
	"maidkit/internal/settings"

	"src.solsynth.dev/islandui/iuf/blueprints/iui"
	s "src.solsynth.dev/islandui/iuf/style"
	"src.solsynth.dev/islandui/iuf/ui"
)

// cloudSettingsSolar renders the Solar Network settings section: account,
// cloud endpoints, health, cloud summary, push status and notification prefs.
func (a *App) cloudSettingsSolar() {
	a.cloudSolarAccountPanel()
	settingsRowsPanel(iui.CloudIcon, "Solar Network", "Cloud endpoints used by the optional MaidCafe daemon and Metoer feed.",
		a.cloudURLSettingRow(),
		a.cloudWorkspaceSettingRow(),
	)
	a.cloudSolarSummaryPanel()
	a.cloudSolarBillingPanel()
	a.cloudSolarPushPanel()
	a.cloudSolarTopicsPanel()
}

func (a *App) cloudSolarAccountPanel() {
	p := a.colors
	settingsPanel(iui.AccountCircleIcon, "Solarpass account", "Sign in with Solarpass to use MaidCafe Cloud, notification preferences and cloud sync.", func() {
		ui.Dynamic(func() {
			if !a.cloud.signedIn.Get() {
				row := ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Align(s.Center), s.Wrap(true))
				row.Children(func() {
					iui.UserAvatar("?", nil, iui.AvatarOptions{Size: iui.AvatarMd})
					col := ui.Column().Style(s.Grow(1), s.MinWidth(140), s.Gap(2))
					col.Children(func() {
						ui.Text("Not signed in").Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(iui.BaseContent))
						ui.Text("Connect your Solarpass account to sync secrets and cloud features.").Style(s.FontSize(11.5), s.TextColor(iui.Dim))
					})
					iui.ButtonPrimary("Sign in with Solarpass", iui.ButtonOptions{OnClick: a.cloud.openSignIn})
				})
				return
			}
			user := a.cloud.user.Get()
			row := ui.Row().Style(s.Of(
				s.Width(s.Fill), s.Gap(12), s.Align(s.Center), s.Wrap(true),
				s.Padding(10, 12), s.Radius(radiusMd), s.Background(p.ContainerLowest),
			))
			row.Children(func() {
				iui.UserAvatar(user.Name, nil, iui.AvatarOptions{Size: iui.AvatarLg})
				col := ui.Column().Style(s.Grow(1), s.MinWidth(140), s.Gap(2))
				col.Children(func() {
					name := user.Name
					if name == "" {
						name = "Solarpass account"
					}
					ui.Text(name).Style(s.FontSize(14), s.FontWeight(s.Semibold), s.TextColor(iui.BaseContent))
					handle := user.Handle
					if handle == "" {
						handle = "Signed in"
					}
					ui.Text(handle).Style(s.FontSize(12), s.TextColor(iui.Dim))
				})
				ui.Row().Style(s.Gap(8), s.Wrap(true), s.Align(s.Center)).Children(func() {
					iui.Button("Account details", iui.ButtonOptions{Kind: iui.KindQuiet, OnClick: func() { a.cloud.accountDialogOpen.Set(true) }})
					iui.Button("Sign out", iui.ButtonOptions{Kind: iui.KindQuiet, OnClick: func() {
						a.openConfirm("Sign out of Solar Network?", "Signed-in cloud features, notifications and sync stop until you sign in again. The vault and its data stay on this device.", "Sign out", iui.ToneDanger, func() {
							a.confirmOpen.Set(false)
							a.cloud.signOut()
						})
					}})
				})
			})
		})
	})
}

// applyCloudURLSetting validates and persists the MaidCafe cloud URL.
func (a *App) applyCloudURLSetting(raw string) bool {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		a.cloud.urlError.Set("Enter the MaidCafe cloud URL.")
		return false
	}
	normalized, err := cloud.NormalizeBaseURL(raw)
	if err != nil {
		a.cloud.urlError.Set(err.Error())
		return false
	}
	a.cloud.urlError.Set("")
	a.setStringSetting(settings.KeyMaidCafeCloudURL, normalized)
	if a.cloud != nil {
		a.cloud.pushStatus.Set("unknown")
		if a.cloud.auth.SignedIn() {
			a.cloud.subscribePush(false)
		}
	}
	return true
}

func (a *App) cloudURLSettingRow() func() {
	return func() {
		settingRow("MaidCafe cloud URL", "Absolute HTTPS URL of the cloud service (HTTPS required except loopback).", func() {
			sig := a.stringSignal(settings.KeyMaidCafeCloudURL)
			field := iui.TextField(sig, iui.FieldOptions{
				Placeholder: "https://mkc.solsynth.dev",
				Size:        iui.FieldXSmall,
			})
			field.Input.Label("MaidCafe cloud URL")
			apply := func() {
				raw := strings.TrimSpace(sig.Peek())
				if a.applyCloudURLSetting(raw) {
					if normalized := strings.TrimSpace(a.prefs.StringValue(settings.KeyMaidCafeCloudURL)); normalized != raw {
						sig.Set(normalized)
					}
				}
			}
			field.Input.OnChange(apply)
			field.Input.OnSubmit(apply)
			field.Style(s.Width(240))
			ui.Column().Style(s.Gap(4), s.Align(s.End)).Children(func() {
				ui.Dynamic(func() {
					if msg := a.cloud.urlError.Get(); msg != "" {
						ui.Text(msg).Style(s.FontSize(11), s.TextColor(iui.Error))
					}
				})
			})
		})
	}
}

// cloudWorkspaceSettingRow picks the account's cloud workspace from the list
// fetched over the Solar Network Valve API.
func (a *App) cloudWorkspaceSettingRow() func() {
	return func() {
		settingRow("Cloud workspace", "Workspace this account uses for MaidCafe, notifications and cloud sync.", func() {
			ui.Dynamic(func() {
				c := a.cloud
				if !c.signedIn.Get() {
					iui.Button("Sign in", iui.ButtonOptions{Kind: iui.KindQuiet, OnClick: c.openSignIn})
					return
				}
				workspaces := c.workspaces.Get()
				if len(workspaces) == 0 {
					if msg := c.errorMsg.Get(); msg != "" {
						ui.Text(msg).Style(s.FontSize(11), s.TextColor(iui.Error))
					} else {
						ui.Text("Loading workspaces…").Style(s.FontSize(12), s.TextColor(iui.Dim))
					}
					iui.IconButton("Refresh workspaces", iui.RefreshIcon, iui.ButtonOptions{
						Kind: iui.KindQuiet, Size: iui.SizeXSmall,
						OnClick: c.refreshAccount,
					})
					return
				}
				ids := make([]string, 0, len(workspaces))
				names := make(map[string]string, len(workspaces))
				for _, ws := range workspaces {
					ids = append(ids, ws.ID)
					label := ws.Name
					if label == "" {
						label = ws.Slug
					}
					names[ws.ID] = label
				}
				settingSelect(c.workspaceID, ids, func(id string) string {
					if name, ok := names[id]; ok {
						return name
					}
					return id
				}, "Workspace", 220, func() {
					c.workspaceChanged()
				})
				iui.IconButton("Refresh workspaces", iui.RefreshIcon, iui.ButtonOptions{
					Kind: iui.KindQuiet, Size: iui.SizeXSmall,
					OnClick: c.refreshAccount,
				})
			})
		})
	}
}

func (a *App) cloudSolarSummaryPanel() {
	settingsPanel(iui.CloudIcon, "MaidCafe Cloud", "Workspace daemons, relayed terminals and cloud credentials.", func() {
		ui.Dynamic(func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
				if a.cloud.signedIn.Get() {
					ws := a.cloud.workspaceID.Get()
					wsLabel := ws
					if wsLabel == "" {
						wsLabel = "No workspace selected"
					} else {
						wsLabel = a.cloud.workspaceName(ws) + " (" + ws + ")"
					}
					daemons := len(a.cloud.daemons.Get())
					ui.Text("Workspace: "+wsLabel).Style(s.FontSize(12.5), s.TextColor(iui.BaseContent))
					ui.Text(fmt.Sprintf("%d registered daemon%s", daemons, plural(daemons))).Style(s.FontSize(12), s.TextColor(iui.Dim))
					q := a.cloud.quota.Get()
					quota := "Quota unlimited"
					if q.MaxDaemons > 0 {
						quota = fmt.Sprintf("Daemons %d / %d", daemons, q.MaxDaemons)
					}
					if q.PollingIntervalSeconds > 0 {
						quota += fmt.Sprintf(" · polling %d s", q.PollingIntervalSeconds)
					}
					if q.MetricsRetentionDays > 0 {
						quota += fmt.Sprintf(" · retention %d days", q.MetricsRetentionDays)
					}
					ui.Text(quota).Style(s.FontSize(11.5), s.TextColor(iui.Faint))
				} else {
					ui.Text("Sign in to manage MaidCafe Cloud workspaces and daemons.").Style(s.FontSize(12.5), s.TextColor(iui.Dim))
				}
				ui.Row().Style(s.Gap(8), s.Wrap(true), s.Align(s.Center)).Children(func() {
					iui.Button("Open MaidCafe Cloud", iui.ButtonOptions{Kind: iui.KindNeutral, OnClick: func() {
						a.openAuxPage("maidcafe-cloud")
					}})
					iui.Button("Check cloud health", iui.ButtonOptions{Kind: iui.KindQuiet, OnClick: a.cloud.checkCloudHealth})
				})
				if a.cloud.healthBusy.Get() {
					ui.Text("Checking cloud health…").Style(s.FontSize(12), s.TextColor(iui.Dim))
				}
				if msg := a.cloud.healthStatus.Get(); msg != "" {
					iui.Note(iui.ToneSuccess, msg)
				}
				if msg := a.cloud.healthError.Get(); msg != "" {
					iui.Note(iui.ToneDanger, msg)
				}
			})
		})
	})
}

func (a *App) cloudSolarPushPanel() {
	c := a.cloud
	settingsPanel(iui.NotificationsIcon, "Push notifications", "Registration of this device with Metoer, and the subscriptions registered to your account.", func() {
		ui.Dynamic(func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
				if !c.signedIn.Get() {
					iui.Note(iui.ToneInfo, "Sign in with Solarpass to register for push notifications.")
					return
				}
				if !c.pushAllowed() {
					iui.Note(iui.ToneInfo, "Push notifications are unavailable for self-hosted MaidCafe clouds. Notifications still appear in the workspace bell menu.")
				}
				status := c.pushStatus.Get()
				ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Wrap(true), s.Align(s.Center)).Children(func() {
					iui.Chip(pushStatusLabel(status))
					ui.Text("In-app notifications are always fetched from Metoer while signed in.").Style(s.FontSize(11.5), s.TextColor(iui.Faint), s.Grow(1), s.MinWidth(160))
				})
				if msg := c.pushError.Get(); msg != "" {
					iui.Note(iui.ToneDanger, msg)
				}
				ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Wrap(true), s.Align(s.Center)).Children(func() {
					if status == "registered" || status == "failed" || status == "waitingForToken" || status == "unknown" {
						label := "Register for push notifications"
						if status == "registered" || status == "failed" || status == "waitingForToken" {
							label = "Retry push registration"
						}
						iui.Button(label, iui.ButtonOptions{
							Kind: iui.KindNeutral, Disabled: c.pushBusy.Get(),
							OnClick: func() { c.subscribePush(true) },
						})
					}
					iui.Button("Push subscriptions", iui.ButtonOptions{
						Kind: iui.KindQuiet, OnClick: c.openPushSubscriptions,
					})
				})
			})
		})
	})
}

func preferenceLabel(pref int) string {
	switch pref {
	case 1:
		return "Silent"
	case 2:
		return "Reject"
	default:
		return "Normal"
	}
}

func preferenceName(raw string) string {
	n, err := strconv.Atoi(raw)
	if err != nil {
		return raw
	}
	return preferenceLabel(n)
}

func (a *App) cloudSolarTopicsPanel() {
	settingsPanel(iui.NotificationsIcon, "Notification topics & preferences", "Per-topic delivery for this workspace: Normal delivers, Silent suppresses sound, Reject drops.", func() {
		ui.Dynamic(func() {
			if !a.cloud.signedIn.Get() {
				iui.Note(iui.ToneInfo, "Sign in with Solarpass to manage notification topics and preferences.")
				return
			}
			ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Wrap(true), s.Align(s.Center)).Children(func() {
					iui.Button("Per-daemon overrides & batch reset", iui.ButtonOptions{
						Kind: iui.KindNeutral, Size: iui.SizeSmall,
						OnClick: a.cloud.openNotificationScopes,
					})
					ui.Text("Workspace defaults; daemons can override each topic.").Style(s.FontSize(11.5), s.TextColor(iui.Faint), s.Grow(1), s.MinWidth(160))
				})
				if a.cloud.solarBusy.Get() {
					ui.Text("Loading notification settings…").Style(s.FontSize(12), s.TextColor(iui.Dim))
				}
				if msg := a.cloud.solarError.Get(); msg != "" {
					iui.Note(iui.ToneDanger, msg)
					iui.Button("Retry notification settings", iui.ButtonOptions{Kind: iui.KindQuiet, Size: iui.SizeSmall, OnClick: a.cloud.refreshNotificationSettings})
				}
				topics := a.cloud.topics.Get()
				_ = a.cloud.prefs.Get()
				if len(topics) == 0 && !a.cloud.solarBusy.Get() {
					ui.Text("No notification topics available.").Style(s.FontSize(12), s.TextColor(iui.Faint))
					return
				}
				for _, topic := range topics {
					topic := topic
					label := topic.Label
					if label == "" {
						label = topic.Topic
					}
					current, _ := a.cloud.preferenceForScope(topic.Topic, "")
					row := ui.Row().Style(s.Of(
						s.Width(s.Fill), s.Padding(8, 10), s.Gap(10), s.Align(s.Center), s.Wrap(true),
						s.Radius(radiusMd), s.Background(iui.Base100),
					))
					row.Children(func() {
						ui.Column().Style(s.Grow(1), s.MinWidth(140), s.Gap(2)).Children(func() {
							ui.Text(label).Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(iui.BaseContent))
							ui.Text(topic.Topic+" · "+preferenceLabel(current)).Style(s.FontSize(11.5), s.TextColor(iui.Faint))
						})
						selSig := ui.NewSignal(strconv.Itoa(current))
						settingSelect(selSig, []string{"0", "1", "2"}, preferenceName, label+" preference", 130, func() {
							n, err := strconv.Atoi(selSig.Peek())
							if err != nil {
								return
							}
							a.cloud.setTopicPreference(topic.Topic, n)
						})
						iui.IconButton("Reset "+topic.Topic+" preference", iui.ResetIcon, iui.ButtonOptions{
							Kind: iui.KindQuiet, Size: iui.SizeXSmall,
							OnClick: func() { a.cloud.resetTopicPreference(topic.Topic) },
						})
					})
				}
			})
		})
	})
}

// --- cloud sync settings card ---

func (a *App) cloudSyncCard() {
	settingsPanel(iui.CloudSyncIcon, "Cloud sync", "Sync this vault to a Flywheel blob so other devices can pick up changes.", func() {
		ui.Dynamic(func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
				if a.vaultPath == "" || a.cloud == nil {
					ui.Text("Unlock a vault to configure cloud sync.").Style(s.FontSize(12.5), s.TextColor(iui.Dim))
					return
				}
				cfg := a.cloud.syncCfg.Get()
				if cfg != nil {
					a.cloudSyncStatus(cfg)
				} else {
					a.cloudSyncBindForm()
				}
				if a.cloud.syncBusy.Get() {
					ui.Text("Syncing with cloud…").Style(s.FontSize(12), s.TextColor(iui.Dim))
				}
				if msg := a.cloud.syncAction.Get(); msg != "" {
					iui.Note(iui.ToneSuccess, msg)
				}
				if msg := a.cloud.syncError.Get(); msg != "" {
					iui.Note(iui.ToneDanger, msg)
				}
			})
		})
	})
}

func (a *App) cloudSyncStatus(cfg *cloud.CloudSyncConfig) {
	row := ui.Column().Style(s.Of(
		s.Width(s.Fill), s.Padding(12, 14), s.Gap(6),
		s.Radius(radiusMd), s.Background(iui.Base100),
	))
	row.Children(func() {
		workspace := cfg.WorkspaceName
		if workspace == "" {
			workspace = cfg.WorkspaceID
		}
		ui.Text("Workspace: "+workspace).Style(s.FontSize(12.5), s.TextColor(iui.BaseContent))
		ui.Text("Blob: "+cfg.BlobID).Style(iui.MonoStyle, s.FontSize(11.5), s.TextColor(iui.Dim))
		rev := cfg.Revision
		last := "never"
		if cfg.LastSyncedAt != nil {
			last = relativeTime(*cfg.LastSyncedAt, a.now())
		}
		ui.Text(a.cloud.autoSyncStatusLabel()).Style(s.FontSize(11.5), s.TextColor(iui.Faint))
		fingerprint := cfg.LastContentFingerprint
		if fingerprint == "" {
			fingerprint = "—"
		} else if len(fingerprint) > 16 {
			fingerprint = fingerprint[:16]
		}
		ui.Text(fmt.Sprintf("Revision %d · Last synced %s", rev, last)).Style(s.FontSize(12), s.TextColor(iui.Dim))
		ui.Text("Fingerprint "+fingerprint).Style(s.FontSize(11.5), s.TextColor(iui.Faint))
		if cfg.PendingDownload {
			iui.Note(iui.ToneInfo, "Remote vault is pending download. Run Sync now to pull it.")
		}
		ui.Row().Style(s.Gap(8), s.Wrap(true), s.Align(s.Center)).Children(func() {
			iui.ButtonPrimary("Sync now", iui.ButtonOptions{
				Disabled: a.cloud.syncBusy.Get(),
				OnClick:  a.cloud.syncNow,
			})
			iui.Button("Disable sync", iui.ButtonOptions{Kind: iui.KindQuiet, OnClick: a.cloud.disableSyncBinding})
		})
	})
}

func (a *App) cloudSyncBindForm() {
	ui.Text("Bind this vault to a cloud workspace").Style(s.FontSize(12.5), s.FontWeight(s.Medium), s.TextColor(iui.BaseContent))
	ui.Dynamic(func() {
		workspaces := a.cloud.workspaces.Get()
		if len(workspaces) > 0 {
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
			sel := iui.SelectNamed(a.cloud.syncBindWorkspace, ids, func(id string) string {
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
	ui.Dynamic(func() {
		blobs := a.cloud.syncBlobs.Get()
		if len(blobs) > 0 {
			ids := make([]string, 0, len(blobs))
			names := map[string]string{}
			for _, blob := range blobs {
				ids = append(ids, blob.ID)
				names[blob.ID] = fmt.Sprintf("%s · rev %d", blob.ID, blob.CurrentRevision)
			}
			sel := iui.SelectNamed(a.cloud.syncBindBlob, ids, func(id string) string {
				if name, ok := names[id]; ok {
					return name
				}
				return id
			}, iui.SelectOptions{Label: "Cloud blob"})
			sel.Style(s.Width(s.Fill))
			sel.OnChange(func() { a.cloud.chooseSyncBlob(a.cloud.syncBindBlob.Peek()) })
		}
		field := iui.TextField(a.cloud.syncBindBlob, iui.FieldOptions{
			Label: "Blob ID", Placeholder: "Select a blob or create a new one",
		})
		field.Style(s.Width(s.Fill))
		field.Input.OnChange(func() {
			a.cloud.chooseSyncBlob(strings.TrimSpace(a.cloud.syncBindBlob.Peek()))
		})
	})
	ui.Row().Style(s.Gap(8), s.Wrap(true), s.Align(s.Center)).Children(func() {
		iui.Button("Load blobs", iui.ButtonOptions{Kind: iui.KindQuiet, OnClick: a.cloud.loadSyncBlobs})
		iui.Button("Create new blob", iui.ButtonOptions{Kind: iui.KindQuiet, OnClick: a.cloud.bindNewBlob})
		iui.ButtonPrimary("Enable cloud sync", iui.ButtonOptions{
			Disabled: a.cloud.syncBusy.Get(),
			OnClick:  a.cloud.enableSyncBinding,
		})
	})
	if a.cloud.syncBlobNew.Get() {
		ui.Text("A new blob ID will be created on the first sync.").Style(s.FontSize(11.5), s.TextColor(iui.Faint))
	}
}
