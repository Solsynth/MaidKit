package app

import (
	"context"
	"strings"
	"time"

	"maidkit/internal/settings"
	"maidkit/internal/update"

	"src.solsynth.dev/islandui/iuf/blueprints/iui"
	s "src.solsynth.dev/islandui/iuf/style"
	"src.solsynth.dev/islandui/iuf/ui"
)

// CurrentVersion is the native app version compared against releases.
const CurrentVersion = "5.0.0"

// newUpdateService builds the distribution client; tests replace it.
var newUpdateService = func(channel string) *update.Service {
	return update.NewService(update.DefaultAPIBaseURL, update.DefaultProductID, channel)
}

// updateTarget returns the distribution platform and architecture this build
// installs for; tests replace it to exercise other platforms' install flows.
var updateTarget = func() (string, string) {
	return update.CurrentPlatform(), update.CurrentArchitecture()
}

func (a *App) updateChannel() string {
	channel := strings.TrimSpace(a.prefs.Snapshot().UpdateChannel)
	if channel == "" {
		channel = update.DefaultChannel
	}
	return channel
}

func releaseDisplayName(rel *update.Release) string {
	if rel == nil {
		return ""
	}
	if name := strings.TrimSpace(rel.Name); name != "" {
		return name
	}
	if tag := strings.TrimSpace(rel.TagName); tag != "" {
		return tag
	}
	return strings.TrimSpace(rel.Version)
}

// CheckForUpdatesOnStartup performs the quiet startup update check. It only
// runs when update checks are enabled; a newer release opens the update dialog,
// while errors and up-to-date results stay silent. Hook this from App.New (in
// its own goroutine) or after the window opens.
func (a *App) CheckForUpdatesOnStartup() {
	if !a.prefs.Snapshot().UpdateChecksEnabled {
		return
	}
	channel := a.updateChannel()
	ext := a.settingsExtras()
	go func() {
		ctx, cancel := context.WithTimeout(a.ctx, 12*time.Second)
		defer cancel()
		rel, err := newUpdateService(channel).FetchLatestRelease(ctx, update.CurrentPlatform(), update.CurrentArchitecture())
		if err != nil {
			return
		}
		a.deliverUI(func() {
			ext.update.checking.Set(false)
			if rel == nil || rel.Version == "" || !update.IsNewer(CurrentVersion, rel.Version) {
				ext.update.release.Set(nil)
				ext.update.status.Set("latest")
				ext.update.message.Set("MaidKit " + CurrentVersion + " is up to date.")
				ext.update.latestKey = "enabled:" + channel
				return
			}
			ext.update.release.Set(rel)
			ext.update.status.Set("update")
			ext.update.message.Set("")
			ext.update.latestKey = "enabled:" + channel
			ext.update.open.Set(true)
		})
	}()
}

// checkForUpdates queries the configured channel, opens the update dialog
// when a newer release exists, and reports the outcome as a notice.
func (a *App) checkForUpdates() {
	ext := a.settingsExtras()
	if ext.update.checking.Peek() {
		return
	}
	channel := a.updateChannel()
	ext.update.checking.Set(true)
	ext.update.status.Set("")
	ext.update.message.Set("")
	go func() {
		ctx, cancel := context.WithTimeout(a.ctx, 12*time.Second)
		defer cancel()
		rel, err := newUpdateService(channel).FetchLatestRelease(ctx, update.CurrentPlatform(), update.CurrentArchitecture())
		a.deliverUI(func() {
			ext.update.checking.Set(false)
			ext.update.latestKey = "enabled:" + channel
			if err != nil {
				ext.update.status.Set("error")
				ext.update.message.Set("Could not check for updates: " + err.Error())
				a.notify(iui.ToneDanger, "Could not check for updates: "+err.Error())
				return
			}
			if rel == nil || rel.Version == "" || !update.IsNewer(CurrentVersion, rel.Version) {
				ext.update.release.Set(nil)
				ext.update.status.Set("latest")
				ext.update.message.Set("MaidKit " + CurrentVersion + " is up to date.")
				a.notify(iui.ToneSuccess, "MaidKit "+CurrentVersion+" is up to date.")
				return
			}
			ext.update.release.Set(rel)
			ext.update.status.Set("update")
			ext.update.message.Set("")
			a.notify(iui.ToneInfo, "Update available: "+releaseDisplayName(rel))
			ext.update.open.Set(true)
		})
	}()
}

// refreshUpdateInfo loads the channel list and the latest release for the
// About tab's inline summary. It never opens a dialog.
func (a *App) refreshUpdateInfo() {
	ext := a.settingsExtras()
	a.refreshUpdateChannels()
	channel := a.updateChannel()
	if !a.prefs.Snapshot().UpdateChecksEnabled {
		ext.update.latestKey = "disabled:" + channel
		ext.update.release.Set(nil)
		ext.update.checking.Set(false)
		ext.update.status.Set("")
		ext.update.message.Set("")
		return
	}
	key := "enabled:" + channel
	if ext.update.latestKey == key {
		return
	}
	ext.update.latestKey = key
	ext.update.checking.Set(true)
	ext.update.message.Set("")
	go func() {
		ctx, cancel := context.WithTimeout(a.ctx, 12*time.Second)
		defer cancel()
		rel, err := newUpdateService(channel).FetchLatestRelease(ctx, update.CurrentPlatform(), update.CurrentArchitecture())
		a.deliverUI(func() {
			if ext.update.latestKey != key {
				return // superseded by a channel or preference change
			}
			ext.update.checking.Set(false)
			if err != nil {
				ext.update.status.Set("error")
				ext.update.message.Set("Could not check for updates: " + err.Error())
				return
			}
			if rel == nil || rel.Version == "" || !update.IsNewer(CurrentVersion, rel.Version) {
				ext.update.release.Set(nil)
				ext.update.status.Set("latest")
				ext.update.message.Set("MaidKit " + CurrentVersion + " is up to date.")
				return
			}
			ext.update.release.Set(rel)
			ext.update.status.Set("update")
			ext.update.message.Set("")
		})
	}()
}

// refreshUpdateChannels fetches the product's release channels once.
func (a *App) refreshUpdateChannels() {
	ext := a.settingsExtras()
	if ext.update.channelsLoading || ext.update.channelsLoaded {
		return
	}
	ext.update.channelsLoading = true
	channel := a.updateChannel()
	go func() {
		ctx, cancel := context.WithTimeout(a.ctx, 12*time.Second)
		defer cancel()
		channels, err := newUpdateService(channel).FetchChannels(ctx)
		a.deliverUI(func() {
			ext.update.channelsLoading = false
			ext.update.channelsLoaded = true
			if err != nil {
				return
			}
			ext.update.channels.Set(channels)
		})
	}()
}

func (a *App) updateChannelLabel(name string) string {
	ext := a.settingsExtras()
	for _, ch := range ext.update.channels.Peek() {
		if ch.Name == name || ch.ID == name {
			if strings.TrimSpace(ch.Label) != "" {
				return ch.Label
			}
			if strings.TrimSpace(ch.Name) != "" {
				return ch.Name
			}
		}
	}
	if name == update.DefaultChannel {
		return "Stable"
	}
	return name
}

func (a *App) setUpdateEnabled(value bool) {
	if err := a.prefs.SetBoolean(settings.KeyUpdateChecksEnabled, value); err != nil {
		a.notify(iui.ToneDanger, err.Error())
		return
	}
	if sig, ok := a.boolSigs[settings.KeyUpdateChecksEnabled]; ok {
		sig.Set(value)
	}
	ext := a.settingsExtras()
	ext.update.latestKey = ""
	ext.update.release.Set(nil)
	ext.update.status.Set("")
	ext.update.message.Set("")
	a.settingChanged()
	if value {
		a.refreshUpdateInfo()
	} else {
		ext.update.checking.Set(false)
	}
}

func (a *App) setUpdateChannel(value string) {
	if err := a.prefs.SetString(settings.KeyUpdateChannel, value); err != nil {
		a.notify(iui.ToneDanger, err.Error())
		return
	}
	normalized := a.updateChannel()
	if sig, ok := a.stringSigs[settings.KeyUpdateChannel]; ok {
		sig.Set(normalized)
	}
	ext := a.settingsExtras()
	ext.update.latestKey = ""
	ext.update.release.Set(nil)
	ext.update.status.Set("")
	ext.update.message.Set("")
	a.settingChanged()
	a.refreshUpdateInfo()
}

// updateSettingsPanel renders the About tab's update section.
func (a *App) updateSettingsPanel() {
	settingsRowsPanel(iui.SyncIcon, "Updates", "Check for new releases and choose which channel to follow.",
		a.updateChecksRow(),
		a.updateChannelRow(),
		a.updateLatestRow(),
		a.updateCheckNowRow(),
	)
}

func (a *App) updateChecksRow() func() {
	return func() {
		settingRow("Check for updates", "Look for new releases when the app starts.", func() {
			sig := a.boolSignal(settings.KeyUpdateChecksEnabled)
			sw := ui.Switch(sig, "")
			sw.Label("Check for updates")
			sw.OnChange(func() { a.setUpdateEnabled(sig.Peek()) })
		})
	}
}

func (a *App) updateChannelRow() func() {
	return func() {
		ext := a.settingsExtras()
		ui.Dynamic(func() {
			_ = ext.update.channels.Get()
			sig := a.stringSignal(settings.KeyUpdateChannel)
			settingRow("Update channel", "Which release channel to follow.", func() {
				options := func() []string {
					out := []string{update.DefaultChannel}
					seen := map[string]bool{update.DefaultChannel: true}
					for _, ch := range ext.update.channels.Peek() {
						name := ch.Name
						if name == "" {
							name = ch.ID
						}
						if name != "" && !seen[name] {
							seen[name] = true
							out = append(out, name)
						}
					}
					if current := a.updateChannel(); !seen[current] {
						out = append(out, current)
					}
					return out
				}
				label := func(name string) string {
					for _, ch := range ext.update.channels.Get() {
						if ch.Name == name || ch.ID == name {
							if strings.TrimSpace(ch.Label) != "" {
								return ch.Label
							}
							if strings.TrimSpace(ch.Name) != "" {
								return ch.Name
							}
						}
					}
					if name == update.DefaultChannel {
						return "Stable"
					}
					return name
				}
				settingSelectDynamic(sig, options, label, "Update channel", 200, func() {
					a.setUpdateChannel(sig.Peek())
				})
			})
		})
	}
}

func (a *App) updateLatestRow() func() {
	return func() {
		ext := a.settingsExtras()
		ui.Dynamic(func() {
			enabled := a.boolSignal(settings.KeyUpdateChecksEnabled).Get()
			channel := a.stringSignal(settings.KeyUpdateChannel).Get()
			_ = ext.update.channels.Get()
			checking := ext.update.checking.Get()
			rel := ext.update.release.Get()
			status := ext.update.status.Get()
			message := ext.update.message.Get()
			channelLabel := a.updateChannelLabel(channel)
			description := "No release information is available."
			hasRelease := rel != nil
			switch {
			case !enabled:
				description = "Update checks are disabled. Turn them on to see the latest release."
			case checking:
				description = "Checking the " + channelLabel + " channel…"
			case hasRelease:
				description = releaseDisplayName(rel) + " on " + channelLabel
			case status == "error":
				description = message
			case status == "latest":
				description = "MaidKit " + CurrentVersion + " is up to date on " + channelLabel + "."
			}
			settingRow("Latest release", description, func() {
				if hasRelease {
					a.outlinedActionButton("Release notes", iui.DescriptionIcon, func() {
						ext.update.open.Set(true)
					})
				} else if checking {
					ui.Text("Checking…").Style(s.FontSize(12.5), s.TextColor(iui.Dim))
				}
			})
		})
	}
}

func (a *App) updateCheckNowRow() func() {
	return func() {
		ext := a.settingsExtras()
		ui.Dynamic(func() {
			checking := ext.update.checking.Get()
			settingRow("Manual update check", "Query the "+a.updateChannelLabel(a.updateChannel())+" channel for a newer release.", func() {
				if checking {
					ui.Text("Checking…").Style(s.FontSize(12.5), s.TextColor(iui.Dim))
					return
				}
				a.outlinedActionButton("Check now", iui.SyncIcon, a.checkForUpdates)
			})
		})
	}
}
