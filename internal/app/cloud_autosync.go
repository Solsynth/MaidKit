package app

import (
	"context"
	"time"

	"maidkit/internal/cloud"
)

// cloudAutoSyncInterval is how often a bound vault syncs in the background,
// matching the Flutter vault gate's five-minute timer.
const cloudAutoSyncInterval = 5 * time.Minute

// startAutoSync launches the background cloud sync: a timer while a vault is
// unlocked and an immediate pass when the window regains focus. The Flutter
// app runs this from VaultGate; the native port runs it from the vault
// lifecycle.
func (c *cloudState) startAutoSync() {
	ctx := c.app.uiCtx
	if ctx == nil {
		return
	}
	c.stopAutoSyncTimer()
	var cancel func()
	cancel = ctx.After(cloudAutoSyncInterval, func() {
		if c.autoSyncTimer == nil {
			return
		}
		c.autoSyncTimer = nil
		if c.app.unlocked.Peek() {
			c.autoSync()
		}
		c.startAutoSync()
	})
	c.autoSyncTimer = cancel
}

func (c *cloudState) stopAutoSyncTimer() {
	if c.autoSyncTimer != nil {
		c.autoSyncTimer()
		c.autoSyncTimer = nil
	}
}

// onAppFocus runs when the window becomes active again: the Flutter app
// syncs on resume, so a laptop waking or a window refocus picks up remote
// changes immediately.
func (c *cloudState) onAppFocus() {
	if !c.app.unlocked.Peek() {
		return
	}
	c.autoSync()
}

// autoSync runs one best-effort background sync: it silently skips when the
// vault is not bound to a cloud workspace, in flight, or its password is not
// stored; failures stay quiet because manual sync remains available.
func (c *cloudState) autoSync() {
	if c.autoSyncInFlight.Load() || !c.auth.SignedIn() {
		return
	}
	if c.syncCfg.Peek() == nil {
		return
	}
	if c.app.vault == nil || c.app.backup == nil {
		return
	}
	passphrase, err := c.app.vault.SyncPassphrase(c.app.ctx)
	if err != nil || passphrase == "" {
		return
	}
	c.runAutoSync(passphrase)
}

// runAutoSync performs the background sync without touching the manual
// sync's status fields. Conflicts are left to the manual flow; auto-sync
// never overwrites either side.
func (c *cloudState) runAutoSync(passphrase string) {
	if !c.autoSyncInFlight.CompareAndSwap(false, true) {
		return
	}
	now := c.app.now()
	c.autoSyncAt.Set(now)
	c.autoSyncResult.Set("")
	vaultApp := c.app
	vaultKey := c.app.vaultPath
	go func() {
		ctx, cancel := context.WithTimeout(vaultApp.ctx, 60*time.Second)
		defer cancel()
		service := &cloud.SyncService{Auth: c.auth, Flywheel: c.flywheel, Secrets: c.secrets, Now: vaultApp.now}
		result, err := service.Sync(ctx, vaultApp.backup, cloud.SyncOptions{
			VaultKey: vaultKey, Password: passphrase,
		})
		c.app.post(func() {
			c.autoSyncInFlight.Store(false)
			if err != nil {
				return
			}
			if result.RequiresConflictChoice {
				c.autoSyncResult.Set("Conflict needs a manual sync")
				return
			}
			c.loadSyncConfig()
			c.autoSyncAt.Set(vaultApp.now())
			c.autoSyncResult.Set(syncActionLabel(result))
			if result.Action == "downloaded" || result.Action == "merged" {
				vaultApp.refreshData()
			}
		})
	}()
}

// autoSyncStatusLabel is the settings card's one-line background activity
// readout.
func (c *cloudState) autoSyncStatusLabel() string {
	if c.autoSyncInFlight.Load() {
		return "Auto-sync running…"
	}
	at := c.autoSyncAt.Peek()
	if at.IsZero() {
		return "Auto-sync every 5 minutes"
	}
	last := c.autoSyncResult.Peek()
	label := "Last auto-sync " + relativeTime(at, c.app.now())
	if last != "" {
		label += " · " + last
	}
	return label
}
