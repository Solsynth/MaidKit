package app

import (
	"fmt"

	"src.solsynth.dev/islandui/iuf/blueprints/iui"
	s "src.solsynth.dev/islandui/iuf/style"
	"src.solsynth.dev/islandui/iuf/ui"
)

// cloudCenterDialogs presents the dialogs opened from the Solar and MaidCafe
// Cloud pages: push subscriptions, notification preference scopes, native
// operation parameters and manual notification requests.
func (a *App) cloudCenterDialogs() {
	c := a.cloud
	if c == nil {
		return
	}
	a.pushDialogs()
	a.notificationPreferenceDialogs()
	a.cloudActionDialogs()
	a.cloudAccountDialog()
}

func (a *App) pushDialogs() {
	c := a.cloud
	appDialog(c.pushListOpen, iui.DialogOptions{
		Title: "Push subscriptions", MaxWidth: 560, MaxHeight: 640,
		OnClose: func() { c.pushListOpen.Set(false) },
	}, func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Wrap(true), s.Align(s.Center)).Children(func() {
				iui.Button("Refresh subscriptions", iui.ButtonOptions{Kind: iui.KindQuiet, Size: iui.SizeSmall, OnClick: c.loadPushSubscriptions})
				iui.Button("Register this device", iui.ButtonOptions{Kind: iui.KindQuiet, Size: iui.SizeSmall, OnClick: func() { c.subscribePush(true) }})
				iui.Button("Close", iui.ButtonOptions{Kind: iui.KindQuiet, Size: iui.SizeSmall, OnClick: func() { c.pushListOpen.Set(false) }})
			})
			ui.Dynamic(func() {
				if msg := c.pushListErr.Get(); msg != "" {
					iui.Note(iui.ToneDanger, msg)
				}
				if c.pushListBusy.Get() {
					ui.Text("Loading push subscriptions…").Style(s.FontSize(12), s.TextColor(iui.Dim))
					return
				}
				items := c.pushSubs.Get()
				if len(items) == 0 {
					iui.EmptyState(iui.EmptyStateOptions{
						Icon:  iui.NotificationsIcon,
						Title: "No push subscriptions",
						Body:  "Register this device to receive MaidCafe notifications when the app is closed.",
					})
					return
				}
				ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
					for _, sub := range items {
						sub := sub
						row := ui.ButtonBase().Label(pushProviderLabel(sub.Provider))
						row.Style(s.Of(
							s.Width(s.Fill), s.Padding(10, 12), s.Gap(6),
							s.Radius(iui.RadiusControl), s.Background(iui.CardBg),
							s.Hover(s.Background(iui.CardBgHover)),
							s.TextColor(iui.BaseContent),
						))
						row.OnClick(func() { c.openPushSubscription(sub) })
						row.Children(func() {
							ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
								ui.Text(pushProviderLabel(sub.Provider)).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(iui.BaseContent))
								if sub.IsActivated {
									iui.Chip("Active")
								} else {
									iui.Chip("Inactive")
								}
							})
							meta := sub.DeviceName
							if meta == "" {
								meta = sub.DeviceID
							} else if sub.DeviceID != "" {
								meta += " · " + sub.DeviceID
							}
							if meta != "" {
								ui.Text(meta).Style(s.FontSize(11.5), s.TextColor(iui.Dim))
							}
						})
					}
				})
			})
		})
	})

	appDialog(c.pushSubOpen, iui.DialogOptions{
		Title: "Push subscription", MaxWidth: 480,
		OnClose: func() { c.pushSubOpen.Set(false) },
	}, func() {
		ui.Dynamic(func() {
			id := c.pushSubID.Get()
			var found *cloudPushSubscriptionView
			for _, sub := range c.pushSubs.Get() {
				if sub.ID == id {
					found = &cloudPushSubscriptionView{
						provider: sub.Provider, deviceID: sub.DeviceID,
						deviceName: sub.DeviceName, active: sub.IsActivated,
					}
					break
				}
			}
			ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
				ui.Text(c.pushSubLabel.Get()).Style(s.FontSize(14), s.FontWeight(s.Semibold), s.TextColor(iui.BaseContent))
				if found != nil {
					if found.deviceName != "" {
						ui.Text(found.deviceName).Style(s.FontSize(12.5), s.TextColor(iui.Dim))
					}
					if found.deviceID != "" {
						ui.Text(found.deviceID).Style(iui.MonoStyle, s.FontSize(11), s.TextColor(iui.Faint))
					}
					if found.active {
						iui.Note(iui.ToneSuccess, "Active: Metoer delivers pushes to this device")
					} else {
						iui.Note(iui.ToneWarning, "Inactive: this subscription is not receiving pushes")
					}
				}
				ui.Row().Style(s.Gap(8), s.Wrap(true), s.Justify(s.End), s.Align(s.Center)).Children(func() {
					iui.Button("Close", iui.ButtonOptions{Kind: iui.KindQuiet, OnClick: func() { c.pushSubOpen.Set(false) }})
					iui.Button("Delete subscription", iui.ButtonOptions{
						Kind: iui.KindDanger, Disabled: c.pushSubBusy.Get(),
						OnClick: func() {
							c.app.openConfirm("Delete push subscription?", "This device stops receiving MaidCafe push notifications until it registers again.", "Delete", iui.ToneDanger, func() {
								c.app.confirmOpen.Set(false)
								c.deletePushSubscription()
							})
						},
					})
				})
			})
		})
	})
}

type cloudPushSubscriptionView struct {
	provider   int
	deviceID   string
	deviceName string
	active     bool
}

func (a *App) notificationPreferenceDialogs() {
	c := a.cloud

	appDialog(c.prefScopeOpen, iui.DialogOptions{
		Title: "Notification preferences", MaxWidth: 560, MaxHeight: 640,
		OnClose: func() { c.prefScopeOpen.Set(false) },
	}, func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
			ui.Text("Choose a scope. Workspace defaults apply everywhere; a daemon override replaces the default only for that daemon.").Style(
				s.FontSize(iui.FontLabelSize), s.TextColor(iui.Dim), s.LineHeight(1.5),
			)
			ui.Dynamic(func() {
				if msg := c.solarError.Get(); msg != "" {
					iui.Note(iui.ToneDanger, msg)
					iui.Button("Retry notification settings", iui.ButtonOptions{Kind: iui.KindQuiet, Size: iui.SizeSmall, OnClick: c.refreshNotificationSettings})
				}
				if c.solarBusy.Get() {
					ui.Text("Loading notification settings…").Style(s.FontSize(12), s.TextColor(iui.Dim))
				}
				ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
					c.scopeRow("", "All daemons", "Workspace default for every daemon")
					for _, d := range c.daemons.Get() {
						d := d
						subtitle := "Daemon override"
						if n := c.daemonOverrideCount(d.ID); n > 0 {
							subtitle = pluralCount(n, "override")
						}
						c.scopeRow(d.ID, d.Name, subtitle)
					}
				})
				ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.PaddingTop(4)).Children(func() {
					iui.Button("Close", iui.ButtonOptions{Kind: iui.KindQuiet, OnClick: func() { c.prefScopeOpen.Set(false) }})
				})
			})
		})
	})

	appDialog(c.prefTopicsOpen, iui.DialogOptions{
		Title: "Notification topics", MaxWidth: 580, MaxHeight: 680,
		OnClose: func() { c.prefTopicsOpen.Set(false) },
	}, func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
			daemonID := c.prefDaemon.Peek()
			scopeTitle := c.prefTopicLabel.Peek()
			if scopeTitle == "" {
				scopeTitle = preferenceScopeLabel(daemonID)
			}
			ui.Text(scopeTitle).Style(s.FontSize(15), s.FontWeight(s.Semibold), s.TextColor(iui.BaseContent))
			ui.Text(preferenceScopeLabel(daemonID)).Style(s.FontSize(11.5), s.TextColor(iui.Faint))
			if daemonID != "" {
				iui.Button("Apply to all topics…", iui.ButtonOptions{Kind: iui.KindNeutral, Size: iui.SizeSmall, OnClick: c.openBatchPreferences})
			}
			ui.Dynamic(func() {
				topics := c.topics.Get()
				if c.solarBusy.Get() && len(topics) == 0 {
					ui.Text("Loading topics…").Style(s.FontSize(12), s.TextColor(iui.Dim))
					return
				}
				if len(topics) == 0 {
					iui.EmptyState(iui.EmptyStateOptions{
						Icon:  iui.NotificationsIcon,
						Title: "No notification topics",
						Body:  "This workspace has no notification topics to configure.",
					})
					return
				}
				ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
					for _, topic := range topics {
						topic := topic
						label := topic.Label
						if label == "" {
							label = topic.Topic
						}
						effective := c.effectivePreference(topic.Topic, daemonID)
						override, hasOverride := c.preferenceForScope(topic.Topic, daemonID)
						status := preferenceLabel(effective)
						if daemonID != "" {
							if hasOverride {
								status = "Override: " + preferenceLabel(override)
							} else {
								status = "Inherited: " + preferenceLabel(effective)
							}
						}
						row := ui.ButtonBase().Label(label)
						row.Style(s.Of(
							s.Width(s.Fill), s.Padding(10, 12), s.Gap(4),
							s.Radius(iui.RadiusControl), s.Background(iui.CardBg),
							s.Hover(s.Background(iui.CardBgHover)),
							s.TextColor(iui.BaseContent),
						))
						row.OnClick(func() { c.openTopicPreference(topic.Topic, label) })
						row.Children(func() {
							ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
								ui.Text(label).Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(iui.BaseContent))
								iui.Chip(status)
							})
							ui.Text(topic.Topic).Style(iui.MonoStyle, s.FontSize(10.5), s.TextColor(iui.Faint))
						})
					}
				})
			})
			ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.PaddingTop(4)).Children(func() {
				iui.Button("Back to scopes", iui.ButtonOptions{Kind: iui.KindQuiet, OnClick: func() {
					c.prefTopicsOpen.Set(false)
					c.prefScopeOpen.Set(true)
				}})
				iui.Button("Close", iui.ButtonOptions{Kind: iui.KindQuiet, OnClick: func() { c.prefTopicsOpen.Set(false) }})
			})
		})
	})

	appDialog(c.prefTopicOpen, iui.DialogOptions{
		Title: "Topic preference", MaxWidth: 480,
		OnClose: func() { c.prefTopicOpen.Set(false) },
	}, func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
			ui.Dynamic(func() {
				ui.Text(c.prefTopicLabel.Get()).Style(s.FontSize(15), s.FontWeight(s.Semibold), s.TextColor(iui.BaseContent))
				ui.Text(c.prefTopic.Get()).Style(iui.MonoStyle, s.FontSize(11), s.TextColor(iui.Faint))
			})
			for _, pref := range []int{0, 1, 2} {
				pref := pref
				row := ui.ButtonBase().Label(preferenceLabel(pref))
				row.Style(s.Of(
					s.Width(s.Fill), s.Padding(10, 12), s.Gap(4),
					s.Radius(iui.RadiusControl), s.Background(iui.CardBg),
					s.Hover(s.Background(iui.CardBgHover)),
					s.TextColor(iui.BaseContent),
				))
				row.OnClick(func() { c.chooseTopicPreference(pref) })
				row.Children(func() {
					ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
						ui.Text(preferenceLabel(pref)).Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(iui.BaseContent))
						ui.Dynamic(func() {
							if c.prefCurrent.Get() == pref {
								iui.Chip("current")
							}
						})
					})
					ui.Text(preferenceDescription(pref)).Style(s.FontSize(11.5), s.TextColor(iui.Dim))
				})
			}
			ui.Dynamic(func() {
				daemonID := c.prefDaemon.Get()
				_, hasOverride := c.preferenceForScope(c.prefTopic.Get(), daemonID)
				if daemonID != "" || hasOverride {
					label := "Reset to default"
					if daemonID == "" {
						label = "Clear preference"
					}
					iui.Button(label, iui.ButtonOptions{Kind: iui.KindQuiet, OnClick: c.resetTopicPreferenceChoice})
				}
				ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.PaddingTop(4)).Children(func() {
					iui.Button("Cancel", iui.ButtonOptions{Kind: iui.KindQuiet, OnClick: func() { c.prefTopicOpen.Set(false) }})
				})
			})
		})
	})

	appDialog(c.prefBatchOpen, iui.DialogOptions{
		Title: "Apply to all topics", MaxWidth: 480,
		OnClose: func() { c.prefBatchOpen.Set(false) },
	}, func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
			daemonID := c.prefDaemon.Peek()
			ui.Text(c.daemonName(daemonID)).Style(s.FontSize(15), s.FontWeight(s.Semibold), s.TextColor(iui.BaseContent))
			ui.Text("Set one override for every topic on this daemon, or reset all overrides so it follows the workspace defaults again.").Style(
				s.FontSize(iui.FontLabelSize), s.TextColor(iui.Dim), s.LineHeight(1.5),
			)
			for _, pref := range []int{0, 1, 2} {
				pref := pref
				row := ui.ButtonBase().Label(preferenceLabel(pref))
				row.Style(s.Of(
					s.Width(s.Fill), s.Padding(10, 12), s.Gap(4),
					s.Radius(iui.RadiusControl), s.Background(iui.CardBg),
					s.Hover(s.Background(iui.CardBgHover)),
					s.TextColor(iui.BaseContent),
				))
				row.OnClick(func() { c.applyBatchPreference(pref) })
				row.Children(func() {
					ui.Text(preferenceLabel(pref)).Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(iui.BaseContent))
					ui.Text(preferenceDescription(pref)).Style(s.FontSize(11.5), s.TextColor(iui.Dim))
				})
			}
			iui.Button("Reset all overrides", iui.ButtonOptions{Kind: iui.KindDanger, OnClick: c.resetBatchPreferences})
			ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.PaddingTop(4)).Children(func() {
				iui.Button("Cancel", iui.ButtonOptions{Kind: iui.KindQuiet, OnClick: func() { c.prefBatchOpen.Set(false) }})
			})
		})
	})
}

// scopeRow renders one scope chooser row inside the scopes dialog.
func (c *cloudState) scopeRow(daemonID, title, subtitle string) {
	row := ui.ButtonBase().Label(title)
	row.Style(s.Of(
		s.Width(s.Fill), s.Padding(10, 12), s.Gap(4),
		s.Radius(iui.RadiusControl), s.Background(iui.CardBg),
		s.Hover(s.Background(iui.CardBgHover)),
		s.TextColor(iui.BaseContent),
	))
	row.OnClick(func() { c.openScopeTopics(daemonID, title) })
	row.Children(func() {
		ui.Text(title).Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(iui.BaseContent))
		if subtitle != "" {
			ui.Text(subtitle).Style(s.FontSize(11.5), s.TextColor(iui.Dim))
		}
	})
}

func pluralCount(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

func appDialogFor[T comparable](item *ui.Signal[T], o iui.DialogOptions, body func(T)) {
	iui.DialogFor(item, o, func(v T) {
		ui.Column().Style(s.Of(
			s.Width(s.Fill),
			s.Padding(4, 20, 20, 20),
		)).Children(func() { body(v) })
	})
}

func (a *App) cloudActionDialogs() {
	c := a.cloud
	appDialogFor(c.actionDialog, iui.DialogOptions{
		Title: "Action parameters", MaxWidth: 460,
	}, func(state *cloudActionDialogState) {
		ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
			ui.Text(state.title).Style(s.FontSize(15), s.FontWeight(s.Bold), s.TextColor(iui.BaseContent))
			ui.Text(state.name).Style(iui.MonoStyle, s.FontSize(11), s.TextColor(iui.Faint))
			for _, f := range state.fields {
				iui.TextField(state.values[f.key], iui.FieldOptions{Label: f.label}).Style(s.Width(s.Fill))
			}
			ui.Dynamic(func() {
				if msg := state.error.Get(); msg != "" {
					iui.Note(iui.ToneDanger, msg)
				}
				ui.Row().Style(s.Gap(8), s.Wrap(true), s.Justify(s.End), s.Align(s.Center)).Children(func() {
					iui.Button("Cancel", iui.ButtonOptions{Kind: iui.KindQuiet, OnClick: c.closeActionDialog})
					iui.ButtonPrimary("Run action", iui.ButtonOptions{Disabled: state.busy.Get(), OnClick: c.submitActionDialog})
				})
			})
		})
	})

	appDialog(c.notifyDialog, iui.DialogOptions{
		Title: "Request notification", MaxWidth: 520,
		OnClose: func() { c.notifyDialog.Set(false) },
	}, func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
			ui.Text("The daemon sends a test notification through the MaidCafe cloud.").Style(s.FontSize(iui.FontLabelSize), s.TextColor(iui.Dim), s.LineHeight(1.5))
			iui.TextField(c.notifyTitle, iui.FieldOptions{Label: "Notification title"}).Style(s.Width(s.Fill))
			iui.TextField(c.notifyBody, iui.FieldOptions{Label: "Notification body"}).Style(s.Width(s.Fill))
			ui.Dynamic(func() {
				if msg := c.notifyErr.Get(); msg != "" {
					iui.Note(iui.ToneDanger, msg)
				}
				ui.Row().Style(s.Gap(8), s.Wrap(true), s.Justify(s.End), s.Align(s.Center)).Children(func() {
					iui.Button("Cancel", iui.ButtonOptions{Kind: iui.KindQuiet, OnClick: func() { c.notifyDialog.Set(false) }})
					iui.ButtonPrimary("Send notification", iui.ButtonOptions{Disabled: c.notifyBusy.Get(), OnClick: c.submitRequestNotification})
				})
			})
		})
	})
}
