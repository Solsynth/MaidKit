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
		item := sessionSnapshot{Local: sess.Local, Title: sess.title.Peek()}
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
			a.connectServer(server)
			restored = true
		}
	}
	if parsed.Active != "" {
		if a.sessionByID(parsed.Active) != nil {
			a.activeSession.Set(parsed.Active)
		}
	}
	return restored
}

// reconnectPreviouslyConnected opens sessions for servers this device has
// connected to before, implementing connect_on_startup without dialing every
// never-used entry.
func (a *App) reconnectPreviouslyConnected(servers []model.Server) {
	for _, server := range servers {
		if server.LastConnectedAt != nil && server.ConnectionType == model.ConnectionSSH {
			a.connectServer(server)
		}
	}
}
