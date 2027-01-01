package app

import (
	"encoding/json"
	"strings"

	"maidkit/internal/model"
)

type workspaceSnapshot struct {
	Version  int               `json:"version"`
	Sessions []sessionSnapshot `json:"sessions"`
	Active   string            `json:"activeSession,omitempty"`
}

type sessionSnapshot struct {
	Local    bool   `json:"local,omitempty"`
	ServerID *int64 `json:"serverId,omitempty"`
	Title    string `json:"title,omitempty"`
	Tmux     string `json:"tmux,omitempty"`
}

// saveWorkspace persists the open terminal tabs so a later launch can reopen
// them when restore_workspace_on_startup is enabled.
func (a *App) saveWorkspace() {
	if a.store == nil || !a.unlocked.Peek() {
		return
	}
	list := a.sessions.Peek()
	snapshot := workspaceSnapshot{Version: 1, Active: a.activeSession.Peek()}
	for _, sess := range list {
		item := sessionSnapshot{Local: sess.Local, Title: sess.title.Peek(), Tmux: sess.tmuxName}
		if sess.ServerID != nil {
			id := *sess.ServerID
			item.ServerID = &id
		}
		snapshot.Sessions = append(snapshot.Sessions, item)
	}
	data, err := json.Marshal(snapshot)
	if err != nil {
		return
	}
	_ = a.store.SaveWorkspaceSnapshot(a.ctx, string(data))
}

// restoreWorkspace reopens the tabs saved by saveWorkspace.
func (a *App) restoreWorkspace() bool {
	if a.store == nil {
		return false
	}
	snap, err := a.store.LoadWorkspaceSnapshot(a.ctx)
	if err != nil || strings.TrimSpace(snap.Payload) == "" {
		return false
	}
	var parsed workspaceSnapshot
	if err := json.Unmarshal([]byte(snap.Payload), &parsed); err != nil || len(parsed.Sessions) == 0 {
		return false
	}
	restored := false
	for _, item := range parsed.Sessions {
		if item.Local {
			a.openLocalTerminal()
			restored = true
			continue
		}
		if item.ServerID == nil {
			continue
		}
		if server, ok := a.serverByID(*item.ServerID); ok {
			a.connectServerWithTmux(server, item.Tmux)
			restored = true
		}
	}
	if parsed.Active != "" {
		if a.sessionByID(parsed.Active) != nil {
			a.activeSession.Set(parsed.Active)
		}
	}
	if restored {
		a.page.Set("terminal")
	}
	a.refreshRestoreOffer()
	return restored
}

// reconnectPreviouslyConnected connects the servers this device has
// connected to before, implementing connect_on_startup without dialing every
// never-used entry. Connections collect statistics; they do not open terminal
// tabs.
func (a *App) reconnectPreviouslyConnected(servers []model.Server) {
	if !a.prefs.Snapshot().ServerMetricsEnabled {
		return
	}
	for _, server := range servers {
		if server.LastConnectedAt != nil && server.ConnectionType == model.ConnectionSSH {
			a.connectMetrics(server)
		}
	}
}

// refreshRestoreOffer shows the dashboard's restore-workspace card when a
// non-empty saved snapshot exists, no terminal is open, and the user has not
// dismissed that snapshot.
func (a *App) refreshRestoreOffer() {
	if a.store == nil || !a.unlocked.Peek() || len(a.sessions.Peek()) > 0 {
		a.restoreOffer.Set(0)
		return
	}
	snap, err := a.store.LoadWorkspaceSnapshot(a.ctx)
	if err != nil || strings.TrimSpace(snap.Payload) == "" || snap.UpdatedAt.IsZero() {
		a.restoreOffer.Set(0)
		return
	}
	var parsed workspaceSnapshot
	if err := json.Unmarshal([]byte(snap.Payload), &parsed); err != nil || len(parsed.Sessions) == 0 {
		a.restoreOffer.Set(0)
		return
	}
	ms := snap.UpdatedAt.UnixMilli()
	if a.prefs.DismissedSnapshotAt() == ms {
		a.restoreOffer.Set(0)
		return
	}
	a.restoreOffer.Set(ms)
}

// dismissRestoreOffer hides the restore card for the snapshot currently
// saved, keeping it hidden across launches until the workspace changes.
func (a *App) dismissRestoreOffer() {
	ms := a.restoreOffer.Peek()
	if ms <= 0 {
		return
	}
	_ = a.prefs.SetDismissedSnapshotAt(&ms)
	a.restoreOffer.Set(0)
}

// restoreFromOffer runs the restore action and hides the card.
func (a *App) restoreFromOffer() {
	a.actionsOpen.Set(false)
	if a.restoreWorkspace() {
		a.restoreOffer.Set(0)
	}
}
