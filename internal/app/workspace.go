package app

import (
	"encoding/json"
	"fmt"
	"strings"

	"maidkit/internal/model"

	"src.solsynth.dev/islandui/iuf/ui"
)

// workspaceSnapshotVersion is the saved workspace schema version. Version 2
// stores one layout and pane map per tab; version 1 stored a flat list of
// terminal sessions and is migrated on load.
const workspaceSnapshotVersion = 2

type workspaceSnapshot struct {
	Version       int                    `json:"version"`
	Tabs          []workspaceTabSnapshot `json:"tabs"`
	SelectedTabID string                 `json:"selectedTabId,omitempty"`
}

type workspaceTabSnapshot struct {
	ID            string                               `json:"id"`
	Layout        *layoutJSON                          `json:"layout"`
	FocusedPaneID string                               `json:"focusedPaneId"`
	Panes         map[string]*workspaceContentSnapshot `json:"panes"`
}

type workspaceContentSnapshot struct {
	ID         string `json:"id,omitempty"`
	Kind       string `json:"kind"`
	ServerID   *int64 `json:"serverId,omitempty"`
	Local      bool   `json:"local,omitempty"`
	Title      string `json:"title,omitempty"`
	Tmux       string `json:"tmux,omitempty"`
	Path       string `json:"path,omitempty"`
	FileName   string `json:"fileName,omitempty"`
	IsRemote   bool   `json:"isRemote,omitempty"`
	InitialTab int    `json:"initialTab,omitempty"`

	// Cwd is the working directory the terminal's shell last reported (OSC 7)
	// and History its scrollback as VT sequences. Both are optional so older
	// snapshots without them still load; tmux terminals restore from the host.
	Cwd     string `json:"cwd,omitempty"`
	History string `json:"history,omitempty"`
}

// legacyWorkspaceSnapshot is the version 1 shape: a flat list of open
// terminal sessions and the active session id.
type legacyWorkspaceSnapshot struct {
	Version  int                     `json:"version"`
	Sessions []legacySessionSnapshot `json:"sessions"`
	Active   string                  `json:"activeSession,omitempty"`
}

type legacySessionSnapshot struct {
	Local    bool   `json:"local,omitempty"`
	ServerID *int64 `json:"serverId,omitempty"`
	Title    string `json:"title,omitempty"`
	Tmux     string `json:"tmux,omitempty"`
}

type pendingRestore struct {
	tabID   string
	paneID  string
	content *workspaceContentSnapshot
}

func dashboardTabSnapshot() workspaceTabSnapshot {
	paneID := "main"
	return workspaceTabSnapshot{
		ID:            "dashboard",
		Layout:        layoutToJSON(layoutLeaf(paneID)),
		FocusedPaneID: paneID,
		Panes: map[string]*workspaceContentSnapshot{
			paneID: {ID: paneID, Kind: string(contentDashboard)},
		},
	}
}

func cloneInt64Ptr(v *int64) *int64 {
	if v == nil {
		return nil
	}
	id := *v
	return &id
}

// decodeWorkspaceSnapshot parses either the current version 2 shape or a
// version 1 legacy save, migrating the legacy shape to tabs.
func decodeWorkspaceSnapshot(payload string) (*workspaceSnapshot, error) {
	trimmed := strings.TrimSpace(payload)
	if trimmed == "" {
		return nil, fmt.Errorf("empty workspace snapshot")
	}
	var header struct {
		Version int `json:"version"`
	}
	if err := json.Unmarshal([]byte(trimmed), &header); err != nil {
		return nil, err
	}
	if header.Version > workspaceSnapshotVersion {
		return nil, fmt.Errorf("unsupported workspace snapshot version %d", header.Version)
	}
	if header.Version < 2 {
		var legacy legacyWorkspaceSnapshot
		if err := json.Unmarshal([]byte(trimmed), &legacy); err != nil {
			return nil, err
		}
		return migrateLegacyWorkspace(legacy), nil
	}
	var snap workspaceSnapshot
	if err := json.Unmarshal([]byte(trimmed), &snap); err != nil {
		return nil, err
	}
	snap.Version = workspaceSnapshotVersion
	if snap.Tabs == nil {
		snap.Tabs = []workspaceTabSnapshot{}
	}
	return &snap, nil
}

// migrateLegacyWorkspace turns version 1's flat session list into one
// single-pane workspace tab per terminal, keeping the dashboard as the floor.
func migrateLegacyWorkspace(legacy legacyWorkspaceSnapshot) *workspaceSnapshot {
	snap := &workspaceSnapshot{Version: workspaceSnapshotVersion}
	if len(legacy.Sessions) == 0 {
		return snap
	}
	snap.Tabs = append(snap.Tabs, dashboardTabSnapshot())
	var lastTabID string
	for i, item := range legacy.Sessions {
		tabID := fmt.Sprintf("legacy-session-%d", i+1)
		paneID := "main"
		content := &workspaceContentSnapshot{
			ID:       tabID,
			Kind:     string(contentTerminal),
			ServerID: cloneInt64Ptr(item.ServerID),
			Local:    item.Local,
			Title:    item.Title,
			Tmux:     item.Tmux,
		}
		snap.Tabs = append(snap.Tabs, workspaceTabSnapshot{
			ID:            tabID,
			Layout:        layoutToJSON(layoutLeaf(paneID)),
			FocusedPaneID: paneID,
			Panes:         map[string]*workspaceContentSnapshot{paneID: content},
		})
		lastTabID = tabID
	}
	// Version 1's activeSession held a runtime session id that was never
	// saved, so reopen on the last restored terminal instead.
	snap.SelectedTabID = lastTabID
	return snap
}

// workspaceSnapshotHasContent reports whether a saved snapshot holds
// anything worth offering to restore: the pristine single dashboard does
// not count.
func workspaceSnapshotHasContent(snap *workspaceSnapshot) bool {
	if snap == nil {
		return false
	}
	for _, tab := range snap.Tabs {
		if tab.ID != "dashboard" {
			return true
		}
		if tab.Layout != nil && tab.Layout.Type == "split" {
			return true
		}
		if len(tab.Panes) > 1 {
			return true
		}
		for _, content := range tab.Panes {
			if content != nil && content.Kind != string(contentDashboard) {
				return true
			}
		}
	}
	return false
}

// captureWorkspaceSnapshot builds the version 2 snapshot of the current
// workspace.
func (a *App) captureWorkspaceSnapshot() *workspaceSnapshot {
	if a.workspaceTabs == nil {
		return &workspaceSnapshot{Version: workspaceSnapshotVersion}
	}
	snap := &workspaceSnapshot{
		Version:       workspaceSnapshotVersion,
		SelectedTabID: a.workspaceSelected.Peek(),
		Tabs:          []workspaceTabSnapshot{},
	}
	for _, tab := range a.workspaceTabs.Peek() {
		if tab == nil {
			continue
		}
		data := tab.dataPeek()
		if data == nil {
			continue
		}
		item := workspaceTabSnapshot{
			ID:            tab.ID,
			Layout:        layoutToJSON(data.Layout),
			FocusedPaneID: tab.focusedPaneID(),
			Panes:         map[string]*workspaceContentSnapshot{},
		}
		if data.Layout != nil {
			for _, paneID := range data.Layout.paneIDs() {
				pane := data.Panes[paneID]
				if pane == nil || pane.Content == nil {
					item.Panes[paneID] = nil
					continue
				}
				c := pane.Content
				content := &workspaceContentSnapshot{
					ID:         paneID,
					Kind:       string(c.Kind),
					ServerID:   cloneInt64Ptr(c.ServerID),
					Local:      c.Local,
					Title:      c.Title,
					Tmux:       c.Tmux,
					Path:       c.Path,
					FileName:   c.FileName,
					IsRemote:   c.IsRemote,
					InitialTab: c.InitialTab,
				}
				if c.Kind == contentTerminal {
					if sess := a.sessionByID(c.SessionID); sess != nil {
						if title := sess.title.Peek(); title != "" {
							content.Title = title
						}
						content.Tmux = sess.tmuxName
						content.Local = sess.Local
						if sess.ServerID != nil {
							content.ServerID = cloneInt64Ptr(sess.ServerID)
						}
						content.Cwd = sess.currentDir()
						content.History = sess.captureHistory()
					}
				}
				item.Panes[paneID] = content
			}
		}
		snap.Tabs = append(snap.Tabs, item)
	}
	return snap
}

// saveWorkspace persists the workspace tabs and layouts so a later launch
// can reopen them when restore_workspace_on_startup is enabled.
func (a *App) saveWorkspace() {
	if a.store == nil || !a.unlocked.Peek() || a.workspaceTabs == nil {
		return
	}
	snap := a.captureWorkspaceSnapshot()
	data, err := json.Marshal(snap)
	if err != nil {
		return
	}
	_ = a.store.SaveWorkspaceSnapshot(a.ctx, string(data))
}

func (a *App) resolveRestoredContent(tabID, paneID string, spec *workspaceContentSnapshot) (*workspaceContent, *pendingRestore) {
	if spec == nil {
		return nil, nil
	}
	kind := workspaceContentKind(spec.Kind)
	switch kind {
	case contentDashboard:
		return &workspaceContent{Kind: contentDashboard}, nil
	case contentTerminal:
		if spec.Local {
			return nil, &pendingRestore{tabID: tabID, paneID: paneID, content: spec}
		}
		if spec.ServerID == nil {
			return nil, nil
		}
		if _, ok := a.serverByID(*spec.ServerID); !ok {
			return nil, nil
		}
		return nil, &pendingRestore{tabID: tabID, paneID: paneID, content: spec}
	case contentServerDetail:
		if spec.ServerID == nil {
			return nil, nil
		}
		if _, ok := a.serverByID(*spec.ServerID); !ok {
			return nil, nil
		}
		return &workspaceContent{Kind: contentServerDetail, ServerID: cloneInt64Ptr(spec.ServerID)}, nil
	case contentFileManagement:
		if spec.ServerID == nil {
			return nil, nil
		}
		if _, ok := a.serverByID(*spec.ServerID); !ok {
			return nil, nil
		}
		return &workspaceContent{
			Kind:     contentFileManagement,
			ServerID: cloneInt64Ptr(spec.ServerID),
			Path:     spec.Path,
		}, nil
	case contentAssets:
		return &workspaceContent{Kind: contentAssets, InitialTab: spec.InitialTab}, nil
	case contentAgent, contentSettings, contentHistory, contentVault, contentSnippets, contentCredentials, contentMaidCafeCloud:
		return &workspaceContent{Kind: kind}, nil
	case contentFileEditor:
		// The native file editor is a dialog rather than a pane destination;
		// a saved editor pane opens empty.
		return nil, nil
	default:
		return nil, nil
	}
}

// restoreWorkspace reopens the tabs and panes saved by saveWorkspace. Content
// whose server vanished is dropped to an empty pane so the split survives.
func (a *App) restoreWorkspace() bool {
	if a.store == nil || a.workspaceTabs == nil {
		return false
	}
	stored, err := a.store.LoadWorkspaceSnapshot(a.ctx)
	if err != nil || strings.TrimSpace(stored.Payload) == "" {
		return false
	}
	snap, err := decodeWorkspaceSnapshot(stored.Payload)
	if err != nil || !workspaceSnapshotHasContent(snap) {
		a.refreshRestoreOffer()
		return false
	}
	var tabs []*workspaceTab
	var pending []pendingRestore
	seenTabIDs := map[string]bool{}
	claimedTmux := map[string]bool{}
	for _, spec := range snap.Tabs {
		if spec.ID == "" || seenTabIDs[spec.ID] {
			continue
		}
		layout := layoutFromJSON(spec.Layout)
		if layout == nil {
			continue
		}
		paneIDs := layout.paneIDs()
		if len(paneIDs) == 0 {
			continue
		}
		panes := map[string]*workspacePane{}
		for _, paneID := range paneIDs {
			panes[paneID] = &workspacePane{ID: paneID}
			contentSpec := spec.Panes[paneID]
			if contentSpec == nil {
				continue
			}
			content, terminalPending := a.resolveRestoredContent(spec.ID, paneID, contentSpec)
			if terminalPending != nil {
				if contentSpec.Tmux != "" && contentSpec.ServerID != nil {
					key := fmt.Sprintf("%s:%d:%s", spec.ID, *contentSpec.ServerID, contentSpec.Tmux)
					if claimedTmux[key] {
						continue
					}
					claimedTmux[key] = true
				}
				pending = append(pending, *terminalPending)
				continue
			}
			if content != nil {
				panes[paneID] = &workspacePane{ID: paneID, Content: content}
			}
		}
		focused := spec.FocusedPaneID
		if _, ok := panes[focused]; !ok || !layout.containsPane(focused) {
			focused = paneIDs[0]
		}
		tab := &workspaceTab{
			ID:      spec.ID,
			data:    ui.NewSignal(&workspaceTabData{Panes: panes, Layout: layout}),
			focused: ui.NewSignal(focused),
			ratios:  map[string]*ui.Signal[float32]{},
		}
		tabs = append(tabs, tab)
		seenTabIDs[tab.ID] = true
	}
	if !seenTabIDs["dashboard"] {
		dash := newWorkspaceTab("dashboard", "main", &workspaceContent{Kind: contentDashboard})
		tabs = append([]*workspaceTab{dash}, tabs...)
		seenTabIDs["dashboard"] = true
	}
	if len(tabs) == 0 {
		a.refreshRestoreOffer()
		return false
	}
	selected := snap.SelectedTabID
	selectedFound := false
	for _, tab := range tabs {
		if tab.ID == selected {
			selectedFound = true
			break
		}
	}
	if !selectedFound {
		selected = tabs[0].ID
		for _, tab := range tabs {
			if tab.ID != "dashboard" {
				selected = tab.ID
				break
			}
		}
	}
	savedFocused := ""
	for _, tab := range tabs {
		if tab.ID == selected {
			savedFocused = tab.focusedPaneID()
			break
		}
	}
	a.workspaceTabs.Set(tabs)
	a.workspaceSelected.Set(selected)
	a.applyRestoredFilesState(tabs)

	opened := 0
	for _, item := range pending {
		item := item
		target := &paneRef{TabID: item.tabID, PaneID: item.paneID}
		if item.content.Local {
			a.withPaneTarget(target, func() {
				a.openLocalTerminalWith(item.content.Cwd, item.content.History)
			})
			opened++
			continue
		}
		if item.content.ServerID == nil {
			continue
		}
		server, ok := a.serverByID(*item.content.ServerID)
		if !ok {
			continue
		}
		tmux := item.content.Tmux
		cwd, history := item.content.Cwd, item.content.History
		if tmux != "" && server.ConnectionType != model.ConnectionSerial {
			fallback := func(error) {
				a.withPaneTarget(target, func() {
					if server.ConnectionType == model.ConnectionMaidCafe {
						a.connectMaidCafeTmux(server, tmux)
					} else {
						a.connectPlainSSHTerminal(server, tmux)
					}
					if sess := a.sessionByID(a.activeSession.Peek()); sess != nil {
						sess.restoreDir = cwd
						sess.restoreHistory = history
					}
				})
			}
			a.openTmuxSession(server, tmux, target, fallback)
			opened++
			continue
		}
		a.withPaneTarget(target, func() {
			a.connectServerWithTmux(server, tmux)
			if sess := a.sessionByID(a.activeSession.Peek()); sess != nil {
				sess.restoreDir = cwd
				sess.restoreHistory = history
			}
		})
		opened++
	}
	if a.workspaceTabByID(selected) != nil {
		a.workspaceSelected.Set(selected)
		if tab := a.workspaceTabByID(selected); tab != nil && savedFocused != "" {
			if data := tab.dataPeek(); data != nil && data.Panes[savedFocused] != nil {
				tab.focused.Set(savedFocused)
			}
		}
	}
	a.finishWorkspaceMutation(true)
	restored := opened > 0
	if !restored {
		for _, tab := range tabs {
			if tab.ID != "dashboard" {
				restored = true
				break
			}
		}
	}
	return restored
}

// applyRestoredFilesState points the shared file manager at the first
// restored file-management pane's server and path; its remote listing is
// fetched when the user opens or refreshes it.
func (a *App) applyRestoredFilesState(tabs []*workspaceTab) {
	if a.fileManager == nil {
		return
	}
	for _, tab := range tabs {
		data := tab.dataPeek()
		if data == nil {
			continue
		}
		for _, pane := range data.Panes {
			if pane == nil || pane.Content == nil || pane.Content.Kind != contentFileManagement || pane.Content.ServerID == nil {
				continue
			}
			srv, ok := a.serverByID(*pane.Content.ServerID)
			if !ok {
				continue
			}
			a.syncFilesServers()
			st := a.fileManager
			st.serverSel.Set(fmt.Sprintf("%d", srv.ID))
			if pane.Content.Path != "" {
				st.path.Set(pane.Content.Path)
			}
			return
		}
	}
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
// non-empty saved snapshot exists, the workspace is pristine, and the user
// has not dismissed that snapshot.
func (a *App) refreshRestoreOffer() {
	if a.store == nil || !a.unlocked.Peek() || a.workspaceTabs == nil || !a.workspacePristineDefault() {
		a.restoreOffer.Set(0)
		return
	}
	snap, err := a.store.LoadWorkspaceSnapshot(a.ctx)
	if err != nil || strings.TrimSpace(snap.Payload) == "" || snap.UpdatedAt.IsZero() {
		a.restoreOffer.Set(0)
		return
	}
	parsed, err := decodeWorkspaceSnapshot(snap.Payload)
	if err != nil || !workspaceSnapshotHasContent(parsed) {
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
