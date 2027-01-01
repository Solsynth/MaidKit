package app

import (
	"context"
	"time"

	"maidkit/internal/update"

	"src.solsynth.dev/islandui/iuf/blueprints/iui"
)

// CurrentVersion is the native app version compared against releases.
const CurrentVersion = "5.0.0"

// newUpdateService builds the distribution client; tests replace it.
var newUpdateService = func(channel string) *update.Service {
	return update.NewService(update.DefaultAPIBaseURL, update.DefaultProductID, channel)
}

// checkForUpdates queries the configured channel and reports the result as a
// notice. It runs off the main thread and posts the outcome back.
func (a *App) checkForUpdates() {
	cfg := a.prefs.Snapshot()
	if !cfg.UpdateChecksEnabled {
		a.notify(iui.ToneWarning, "Update checks are disabled in Settings › About.")
		return
	}
	channel := cfg.UpdateChannel
	if channel == "" {
		channel = update.DefaultChannel
	}
	service := newUpdateService(channel)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		defer cancel()
		rel, err := service.FetchLatestRelease(ctx, update.CurrentPlatform(), update.CurrentArchitecture())
		if err != nil {
			a.notify(iui.ToneDanger, "Could not check for updates: "+err.Error())
			return
		}
		if rel == nil || rel.Version == "" || !update.IsNewer(CurrentVersion, rel.Version) {
			a.notify(iui.ToneSuccess, "MaidKit "+CurrentVersion+" is up to date.")
			return
		}
		message := "Update available: " + rel.Name + " (" + rel.Version + ")"
		if art := rel.ArtifactFor(update.CurrentPlatform(), update.CurrentArchitecture()); art != nil && art.DownloadURL != "" {
			message += " — " + art.DownloadURL
		}
		a.notify(iui.ToneInfo, message)
	}()
}
