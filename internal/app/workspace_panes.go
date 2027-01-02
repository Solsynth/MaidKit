package app

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"maidkit/internal/model"

	"src.solsynth.dev/islandui/iuf/blueprints/iui"
	"src.solsynth.dev/islandui/iuf/plugins/terminal"
	s "src.solsynth.dev/islandui/iuf/style"
	"src.solsynth.dev/islandui/iuf/ui"
)

// workspaceContentKind names what one pane mounts.
type workspaceContentKind string

const (
	contentDashboard      workspaceContentKind = "dashboard"
	contentTerminal       workspaceContentKind = "terminal"
	contentServerDetail   workspaceContentKind = "serverDetail"
	contentFileManagement workspaceContentKind = "fileManagement"
	contentFileEditor     workspaceContentKind = "fileEditor"
	contentAgent          workspaceContentKind = "agent"
	contentSettings       workspaceContentKind = "settings"
	contentHistory        workspaceContentKind = "history"
	contentVault          workspaceContentKind = "vault"
	contentSnippets       workspaceContentKind = "snippets"
	contentCredentials    workspaceContentKind = "credentials"
	contentAssets         workspaceContentKind = "assets"
	contentMaidCafeCloud  workspaceContentKind = "maidcafe-cloud"
)

// workspaceContent is what a pane shows. A terminal keeps its live session
// id at runtime; a snapshot stores how to reconnect it (server, local, tmux)
// instead.
type workspaceContent struct {
	Kind workspaceContentKind

	ServerID *int64
	Local    bool
	Title    string
	Tmux     string

	Path       string
	FileName   string
	IsRemote   bool
	InitialTab int

	// SessionID binds a terminal pane to its live session. It is runtime
	// state and never serialized.
	SessionID string
}

// workspacePane is one viewport of a workspace tab. An empty pane shows the
// pane launcher.
type workspacePane struct {
	ID      string
	Content *workspaceContent
}

// workspaceTabData is the structural state of a tab: its panes and layout.
// Replacing the pointer wakes the tab's view; focus changes use the tab's
// separate focused signal so typing in a pane never remounts it.
type workspaceTabData struct {
	Panes  map[string]*workspacePane
	Layout *layoutNode
}

func (d *workspaceTabData) clone() *workspaceTabData {
	if d == nil {
		return &workspaceTabData{Panes: map[string]*workspacePane{}}
	}
	panes := make(map[string]*workspacePane, len(d.Panes))
	for id, pane := range d.Panes {
		if pane == nil {
			panes[id] = nil
			continue
		}
		copyPane := *pane
		panes[id] = &copyPane
	}
	return &workspaceTabData{Panes: panes, Layout: d.Layout}
}

// workspaceTab is one entry of the workspace tab bar: a document with its
// own pane layout and a focused pane.
type workspaceTab struct {
	ID      string
	data    *ui.Signal[*workspaceTabData]
	focused *ui.Signal[string]
	ratios  map[string]*ui.Signal[float32]
}

func newWorkspaceTab(id, paneID string, content *workspaceContent) *workspaceTab {
	return &workspaceTab{
		ID: id,
		data: ui.NewSignal(&workspaceTabData{
			Panes:  map[string]*workspacePane{paneID: {ID: paneID, Content: content}},
			Layout: layoutLeaf(paneID),
		}),
		focused: ui.NewSignal(paneID),
		ratios:  map[string]*ui.Signal[float32]{},
	}
}

func (t *workspaceTab) ratioSignal(splitID string, ratio float64) *ui.Signal[float32] {
	if t.ratios == nil {
		t.ratios = map[string]*ui.Signal[float32]{}
	}
	if sig, ok := t.ratios[splitID]; ok {
		return sig
	}
	sig := ui.NewSignal(float32(clampSplitRatio(ratio) * 100))
	t.ratios[splitID] = sig
	return sig
}

func (t *workspaceTab) ratioFor(splitID string) *ui.Signal[float32] {
	if t.ratios == nil {
		return nil
	}
	return t.ratios[splitID]
}

func (t *workspaceTab) dataPeek() *workspaceTabData {
	if t == nil || t.data == nil {
		return nil
	}
	return t.data.Peek()
}

func (t *workspaceTab) focusedPaneID() string {
	if t == nil || t.focused == nil {
		return ""
	}
	return t.focused.Peek()
}

func (t *workspaceTab) paneOrder() []string {
	data := t.dataPeek()
	if data == nil || data.Layout == nil {
		return nil
	}
	return data.Layout.paneIDs()
}

func (t *workspaceTab) hasTerminal() bool {
	data := t.dataPeek()
	if data == nil {
		return false
	}
	for _, pane := range data.Panes {
		if pane != nil && pane.Content != nil && pane.Content.Kind == contentTerminal {
			return true
		}
	}
	return false
}

func (t *workspaceTab) hasSplits() bool {
	data := t.dataPeek()
	return data != nil && data.Layout != nil && data.Layout.isSplit()
}

func (t *workspaceTab) primaryContent() *workspaceContent {
	data := t.dataPeek()
	if data == nil {
		return nil
	}
	if pane := data.Panes[t.focusedPaneID()]; pane != nil && pane.Content != nil {
		return pane.Content
	}
	for _, id := range data.Layout.paneIDs() {
		if pane := data.Panes[id]; pane != nil && pane.Content != nil {
			return pane.Content
		}
	}
	for _, pane := range data.Panes {
		if pane != nil && pane.Content != nil {
			return pane.Content
		}
	}
	return nil
}

// paneRef names one pane in the workspace.
type paneRef struct {
	TabID  string
	PaneID string
}

func workspaceTabsEqual(a, b []*workspaceTab) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// --- lookup and mutation helpers ---

func (a *App) workspaceTabByID(id string) *workspaceTab {
	if a.workspaceTabs == nil {
		return nil
	}
	for _, tab := range a.workspaceTabs.Peek() {
		if tab != nil && tab.ID == id {
			return tab
		}
	}
	return nil
}

func (a *App) workspaceSelectedTab() *workspaceTab {
	if a.workspaceSelected == nil {
		return nil
	}
	if tab := a.workspaceTabByID(a.workspaceSelected.Peek()); tab != nil {
		return tab
	}
	tabs := a.workspaceTabs.Peek()
	if len(tabs) > 0 {
		return tabs[0]
	}
	return nil
}

func (a *App) workspacePristineDefault() bool {
	tabs := a.workspaceTabs.Peek()
	if len(tabs) != 1 || tabs[0] == nil || tabs[0].ID != "dashboard" {
		return false
	}
	data := tabs[0].dataPeek()
	if data == nil || len(data.Panes) != 1 || data.Layout == nil || !data.Layout.leaf || data.Layout.paneID != "main" {
		return false
	}
	pane := data.Panes["main"]
	return pane != nil && pane.Content != nil && pane.Content.Kind == contentDashboard
}

func (a *App) workspacePaneForSession(sessionID string) (string, string, bool) {
	if sessionID == "" || a.workspaceTabs == nil {
		return "", "", false
	}
	for _, tab := range a.workspaceTabs.Peek() {
		data := tab.dataPeek()
		if data == nil {
			continue
		}
		for id, pane := range data.Panes {
			if pane != nil && pane.Content != nil && pane.Content.Kind == contentTerminal && pane.Content.SessionID == sessionID {
				return tab.ID, id, true
			}
		}
	}
	return "", "", false
}

func (a *App) workspaceTabOwningKind(kind workspaceContentKind) *workspaceTab {
	for _, tab := range a.workspaceTabs.Peek() {
		data := tab.dataPeek()
		if data == nil {
			continue
		}
		for _, pane := range data.Panes {
			if pane != nil && pane.Content != nil && pane.Content.Kind == kind {
				return tab
			}
		}
	}
	return nil
}

func (a *App) workspaceTabOwningServer(kind workspaceContentKind, serverID int64) *workspaceTab {
	for _, tab := range a.workspaceTabs.Peek() {
		data := tab.dataPeek()
		if data == nil {
			continue
		}
		for _, pane := range data.Panes {
			if pane == nil || pane.Content == nil || pane.Content.Kind != kind {
				continue
			}
			if pane.Content.ServerID != nil && *pane.Content.ServerID == serverID {
				return tab
			}
		}
	}
	return nil
}

func (a *App) workspaceSelectTab(id string) bool {
	if a.workspaceTabByID(id) == nil {
		return false
	}
	if a.workspaceSelected.Peek() == id {
		a.syncWorkspaceLegacy()
		return true
	}
	a.workspaceSelected.Set(id)
	a.finishWorkspaceMutation(true)
	return true
}

func (a *App) workspaceFocusPane(tabID, paneID string) bool {
	tab := a.workspaceTabByID(tabID)
	data := tab.dataPeek()
	if tab == nil || data == nil || data.Panes[paneID] == nil {
		return false
	}
	if pane := data.Panes[paneID]; pane != nil && pane.Content != nil && pane.Content.Kind == contentTerminal {
		if sess := a.sessionByID(pane.Content.SessionID); sess != nil && sess.tmuxBinding != nil && !sess.tmuxBinding.isDestroyed() {
			sess.tmuxBinding.selectPane(sess.tmuxPaneID)
		}
	}
	changed := false
	if tab.focusedPaneID() != paneID {
		tab.focused.Set(paneID)
		changed = true
	}
	if a.workspaceSelected.Peek() != tabID {
		a.workspaceSelected.Set(tabID)
		changed = true
	}
	if changed {
		a.finishWorkspaceMutation(true)
	} else {
		a.syncWorkspaceLegacy()
	}
	return true
}

func (a *App) workspaceSelectTabAt(position int) {
	tabs := a.workspaceTabs.Peek()
	if position < 1 || position > len(tabs) {
		return
	}
	a.workspaceSelectTab(tabs[position-1].ID)
}

// workspaceMoveTab moves the tab at fromIndex so it sits before toIndex,
// mirroring Flutter's TerminalTabsNotifier.moveTab: toIndex is the insertion
// point in the list before the move, so moving a tab onto its own next slot is
// a no-op and the persisted order is what the tab bar shows next launch.
func (a *App) workspaceMoveTab(fromIndex, toIndex int) {
	tabs := a.workspaceTabs.Peek()
	if fromIndex < 0 || fromIndex >= len(tabs) {
		return
	}
	if toIndex < 0 || toIndex > len(tabs) {
		return
	}
	if fromIndex == toIndex || fromIndex+1 == toIndex {
		return
	}
	next := slices.Clone(tabs)
	moved := next[fromIndex]
	next = append(next[:fromIndex], next[fromIndex+1:]...)
	insert := toIndex
	if toIndex > fromIndex {
		insert--
	}
	next = slices.Insert(next, insert, moved)
	a.workspaceTabs.Set(next)
	a.finishWorkspaceMutation(true)
}

// workspaceMoveTabBefore drags the tab fromID so it sits where beforeID is,
// moving before it when dragged left and after it when dragged right, which
// is what dropping a tab onto another tab reads as.
func (a *App) workspaceMoveTabBefore(fromID, beforeID string) {
	if fromID == beforeID {
		return
	}
	tabs := a.workspaceTabs.Peek()
	fromIndex, beforeIndex := -1, -1
	for i, tab := range tabs {
		switch tab.ID {
		case fromID:
			fromIndex = i
		case beforeID:
			beforeIndex = i
		}
	}
	if fromIndex < 0 || beforeIndex < 0 {
		return
	}
	target := beforeIndex
	if fromIndex < beforeIndex {
		target = beforeIndex + 1
	}
	a.workspaceMoveTab(fromIndex, target)
}

// workspaceReorderTabBy moves a tab one slot in direction (-1 left, +1 right),
// for the tab chip's context menu where dragging is awkward.
func (a *App) workspaceReorderTabBy(tabID string, direction int) {
	tabs := a.workspaceTabs.Peek()
	index := -1
	for i, tab := range tabs {
		if tab.ID == tabID {
			index = i
			break
		}
	}
	if index < 0 {
		return
	}
	target := index + direction
	if target < 0 || target >= len(tabs) {
		return
	}
	if direction < 0 {
		a.workspaceMoveTab(index, target)
	} else {
		a.workspaceMoveTab(index, target+1)
	}
}

func (a *App) workspaceCycleTab(step int) {
	tabs := a.workspaceTabs.Peek()
	if len(tabs) < 2 || step == 0 {
		return
	}
	current := -1
	selected := a.workspaceSelected.Peek()
	for i, tab := range tabs {
		if tab.ID == selected {
			current = i
			break
		}
	}
	if current < 0 {
		a.workspaceSelectTab(tabs[0].ID)
		return
	}
	next := (current + step) % len(tabs)
	if next < 0 {
		next += len(tabs)
	}
	a.workspaceSelectTab(tabs[next].ID)
}

func (a *App) workspaceOpenEmptyTab() paneRef {
	tabID := "tab-" + uuid.NewString()[:8]
	paneID := "pane-" + uuid.NewString()[:8]
	tab := newWorkspaceTab(tabID, paneID, nil)
	tabs := append(slices.Clone(a.workspaceTabs.Peek()), tab)
	a.workspaceTabs.Set(tabs)
	a.workspaceSelected.Set(tab.ID)
	a.finishWorkspaceMutation(true)
	return paneRef{TabID: tabID, PaneID: paneID}
}

func (a *App) workspaceSplitSelectedTab(axis splitAxis) {
	tab := a.workspaceSelectedTab()
	if tab == nil {
		a.workspaceOpenEmptyTab()
		return
	}
	paneID := tab.focusedPaneID()
	data := tab.dataPeek()
	if data == nil || data.Panes[paneID] == nil {
		order := tab.paneOrder()
		if len(order) == 0 {
			return
		}
		paneID = order[0]
	}
	a.workspaceSplitPane(tab.ID, paneID, axis)
}

func (a *App) workspaceSplitPane(tabID, paneID string, axis splitAxis) {
	tab := a.workspaceTabByID(tabID)
	if tab == nil || tab.ID == "dashboard" {
		return
	}
	data := tab.dataPeek()
	if data == nil || data.Panes[paneID] == nil {
		return
	}
	// A tmux pane splits on the host; the new leaf arrives through
	// %layout-change rather than being created optimistically here.
	if pane := data.Panes[paneID]; pane != nil && pane.Content != nil && pane.Content.Kind == contentTerminal {
		if sess := a.sessionByID(pane.Content.SessionID); sess != nil && sess.tmuxBinding != nil && !sess.tmuxBinding.isDestroyed() {
			if sess.tmuxBinding.isTransportLost() {
				a.notify(iui.ToneWarning, "tmux session \""+sess.tmuxBinding.sessionName+"\" is disconnected; reattach it before splitting panes.")
				return
			}
			sess.tmuxBinding.splitPane(sess.tmuxPaneID, axis)
			return
		}
	}
	newPaneID := "pane-" + uuid.NewString()[:8]
	splitID := "split-" + uuid.NewString()[:8]
	next := data.clone()
	next.Panes[newPaneID] = &workspacePane{ID: newPaneID}
	next.Layout = splitPane(next.Layout, paneID, newPaneID, axis, splitID, 0.5)
	tab.data.Set(next)
	tab.focused.Set(newPaneID)
	a.workspaceSelected.Set(tab.ID)
	a.finishWorkspaceMutation(true)
}

func (a *App) workspaceSwapPanes(tabID, fromPaneID, toPaneID string) {
	tab := a.workspaceTabByID(tabID)
	if tab == nil || fromPaneID == toPaneID {
		return
	}
	data := tab.dataPeek()
	if data == nil || data.Panes[fromPaneID] == nil || data.Panes[toPaneID] == nil {
		return
	}
	layout := swapPaneSlots(data.Layout, fromPaneID, toPaneID)
	next := data.clone()
	next.Layout = layout
	tab.data.Set(next)
	a.finishWorkspaceMutation(true)
}

func (a *App) workspaceSwapPaneWithNext(tabID, paneID string) {
	tab := a.workspaceTabByID(tabID)
	if tab == nil {
		return
	}
	order := tab.paneOrder()
	if len(order) < 2 {
		return
	}
	focused := tab.focusedPaneID()
	target := ""
	if focused != paneID && slices.Contains(order, focused) {
		target = focused
	} else {
		for i, id := range order {
			if id == paneID {
				target = order[(i+1)%len(order)]
				break
			}
		}
	}
	if target == "" || target == paneID {
		return
	}
	a.workspaceSwapPanes(tabID, paneID, target)
}

// workspaceSplitRatioChanged writes a divider drag into the tab's layout and
// snapshot without waking the structural view, so dragging never remounts
// the panes it is resizing.
func (a *App) workspaceSplitRatioChanged(tab *workspaceTab, splitID string, ratio float64) {
	if tab == nil {
		return
	}
	data := tab.dataPeek()
	if data == nil {
		return
	}
	clamped := clampSplitRatio(ratio)
	if current, ok := layoutSplitRatio(data.Layout, splitID); ok && math.Abs(current-clamped) < 1e-4 {
		return
	}
	if binding := a.tmuxBindingForTab(tab.ID); binding != nil && binding.hasSplit(splitID) {
		binding.applySplitRatio(splitID, clamped)
	}
	nextLayout := applySplitRatio(data.Layout, splitID, clamped)
	if nextLayout == nil {
		return
	}
	data.Layout = nextLayout
	a.saveWorkspace()
}

func (a *App) workspaceSetSplitRatio(tabID, splitID string, ratio float64) {
	tab := a.workspaceTabByID(tabID)
	if tab == nil {
		return
	}
	clamped := clampSplitRatio(ratio)
	data := tab.dataPeek()
	if data == nil {
		return
	}
	if binding := a.tmuxBindingForTab(tab.ID); binding != nil && binding.hasSplit(splitID) {
		binding.applySplitRatio(splitID, clamped)
	}
	data.Layout = applySplitRatio(data.Layout, splitID, clamped)
	if sig := tab.ratioFor(splitID); sig != nil {
		percent := float32(clamped * 100)
		if sig.Peek() != percent {
			sig.Set(percent)
		}
	}
	a.saveWorkspace()
}

// --- mounting content into panes ---

func terminalContentForSession(sess *session) *workspaceContent {
	if sess == nil {
		return nil
	}
	content := &workspaceContent{
		Kind:      contentTerminal,
		Local:     sess.Local,
		Title:     sess.title.Peek(),
		Tmux:      sess.tmuxName,
		SessionID: sess.ID,
	}
	if sess.ServerID != nil {
		id := *sess.ServerID
		content.ServerID = &id
	}
	if sess.Local {
		content.Title = "Local shell"
	}
	if content.Title == "" {
		content.Title = sess.ServerName
	}
	return content
}

func (a *App) workspaceMountPaneContent(tabID, paneID string, content *workspaceContent) bool {
	tab := a.workspaceTabByID(tabID)
	if tab == nil {
		return false
	}
	data := tab.dataPeek()
	if data == nil || data.Panes[paneID] == nil {
		return false
	}
	next := data.clone()
	next.Panes[paneID] = &workspacePane{ID: paneID, Content: content}
	tab.data.Set(next)
	tab.focused.Set(paneID)
	a.workspaceSelected.Set(tab.ID)
	a.finishWorkspaceMutation(true)
	return true
}

func (a *App) workspaceMountKind(tabID, paneID string, kind workspaceContentKind) {
	a.workspaceMountPaneContent(tabID, paneID, &workspaceContent{Kind: kind})
}

func (a *App) workspaceMountFiles(tabID, paneID string, srv *model.Server) {
	content := &workspaceContent{Kind: contentFileManagement}
	if srv != nil {
		id := srv.ID
		content.ServerID = &id
	}
	if a.workspaceMountPaneContent(tabID, paneID, content) && srv != nil {
		a.prepareFilesForServer(*srv)
	}
}

func (a *App) prepareFilesForServer(srv model.Server) {
	a.syncFilesServers()
	st := a.fileManager
	if st == nil {
		return
	}
	st.serverSel.Set(strconv.FormatInt(srv.ID, 10))
	st.dir.Set("")
	st.path.Set("")
	st.entries.Set(nil)
	st.errorMsg.Set("")
	initial := a.filesInitialPath(srv)
	a.filesLoadDir(srv, "", initial)
}

func (a *App) workspaceMountServerDetail(tabID, paneID string, srv model.Server) {
	id := srv.ID
	content := &workspaceContent{Kind: contentServerDetail, ServerID: &id}
	if a.workspaceMountPaneContent(tabID, paneID, content) {
		a.startDetailMetrics(srv)
	}
}

func (a *App) startDetailMetrics(srv model.Server) {
	if !a.prefs.Snapshot().ServerMetricsEnabled {
		return
	}
	m := a.metricFor(srv.ID)
	if m.status.Peek() == "disconnected" || m.status.Peek() == "" {
		if srv.MaidCafeDirectEndpoint() != "" {
			a.pollDirectMaidCafe(srv)
		} else if srv.ConnectionType == model.ConnectionSSH {
			a.connectMetrics(srv)
		}
	}
}

// workspaceOpenServerDetail opens or selects the tab holding a server detail
// page.
func (a *App) workspaceOpenServerDetail(serverID int64) {
	if tab := a.workspaceTabOwningServer(contentServerDetail, serverID); tab != nil {
		for _, paneID := range tab.paneOrder() {
			data := tab.dataPeek()
			pane := data.Panes[paneID]
			if pane != nil && pane.Content != nil && pane.Content.Kind == contentServerDetail &&
				pane.Content.ServerID != nil && *pane.Content.ServerID == serverID {
				a.workspaceFocusPane(tab.ID, paneID)
				return
			}
		}
		a.workspaceSelectTab(tab.ID)
		return
	}
	id := serverID
	content := &workspaceContent{Kind: contentServerDetail, ServerID: &id}
	tabID := fmt.Sprintf("detail-%d", serverID)
	tab := newWorkspaceTab(tabID, "main", content)
	tabs := append(slices.Clone(a.workspaceTabs.Peek()), tab)
	a.workspaceTabs.Set(tabs)
	a.workspaceSelected.Set(tab.ID)
	a.finishWorkspaceMutation(true)
}

func (a *App) workspaceCloseServerDetail(serverID int64) {
	for {
		tab := a.workspaceTabOwningServer(contentServerDetail, serverID)
		if tab == nil {
			break
		}
		a.workspaceRemoveTab(tab.ID)
	}
	a.finishWorkspaceMutation(true)
}

func auxKeyForKind(kind workspaceContentKind) (string, bool) {
	switch kind {
	case contentFileManagement:
		return "files", true
	case contentAgent:
		return "agent", true
	case contentSettings:
		return "settings", true
	case contentHistory:
		return "history", true
	case contentVault:
		return "vault", true
	case contentSnippets:
		return "snippets", true
	case contentCredentials:
		return "credentials", true
	case contentAssets:
		return "assets", true
	case contentMaidCafeCloud:
		return "maidcafe-cloud", true
	}
	return "", false
}

func kindForAuxKey(key string) (workspaceContentKind, bool) {
	switch key {
	case "files":
		return contentFileManagement, true
	case "agent":
		return contentAgent, true
	case "settings":
		return contentSettings, true
	case "history":
		return contentHistory, true
	case "vault":
		return contentVault, true
	case "snippets":
		return contentSnippets, true
	case "credentials":
		return contentCredentials, true
	case "assets":
		return contentAssets, true
	case "maidcafe-cloud":
		return contentMaidCafeCloud, true
	}
	return "", false
}

func isAuxPageKey(key string) bool {
	_, ok := kindForAuxKey(key)
	return ok
}

func (a *App) workspaceOpenAux(key string) {
	kind, ok := kindForAuxKey(key)
	if !ok {
		return
	}
	if tab := a.workspaceTabOwningKind(kind); tab != nil {
		a.workspaceSelectTab(tab.ID)
		return
	}
	tab := newWorkspaceTab(key, "main", &workspaceContent{Kind: kind})
	tabs := append(slices.Clone(a.workspaceTabs.Peek()), tab)
	a.workspaceTabs.Set(tabs)
	a.workspaceSelected.Set(tab.ID)
	a.finishWorkspaceMutation(true)
}

func (a *App) workspaceOpenBlankTerminal() {
	if tab := a.workspaceTabByID("terminal"); tab != nil {
		a.workspaceSelectTab(tab.ID)
		return
	}
	content := &workspaceContent{Kind: contentTerminal}
	tab := newWorkspaceTab("terminal", "main", content)
	tabs := append(slices.Clone(a.workspaceTabs.Peek()), tab)
	a.workspaceTabs.Set(tabs)
	a.workspaceSelected.Set(tab.ID)
	a.finishWorkspaceMutation(true)
}

// --- closing panes and tabs ---

func sessionRunning(sess *session) bool {
	if sess == nil || sess.term == nil {
		return false
	}
	return sess.term.ShellStatus().Phase == terminal.ShellRunning
}

func (a *App) workspaceTabNeedsCloseConfirm(tab *workspaceTab) bool {
	if tab == nil {
		return false
	}
	data := tab.dataPeek()
	if data == nil {
		return false
	}
	for _, pane := range data.Panes {
		if pane == nil || pane.Content == nil {
			continue
		}
		switch pane.Content.Kind {
		case contentTerminal:
			if sessionRunning(a.sessionByID(pane.Content.SessionID)) {
				return true
			}
		case contentAgent:
			if a.agent != nil && a.agent.working.Peek() {
				return true
			}
		case contentFileEditor:
			if ed := a.fileEditorByContent(pane.Content); ed != nil && ed.dirty.Peek() {
				return true
			}
		}
	}
	return false
}

func (a *App) workspaceConfirmClose(title, body string, action func()) {
	a.openConfirm(title, body, "Close", iui.ToneDanger, func() {
		a.confirmOpen.Set(false)
		action()
	})
}

// workspaceCloseConfirmTab asks before abandoning a tab's in-flight work.
// tmux tabs name the session and say whether closing detaches or kills it.
func (a *App) workspaceCloseConfirmTab(tab *workspaceTab, name, tabID string) {
	binding := a.tmuxBindingForTab(tabID)
	if binding == nil {
		a.workspaceConfirmClose(
			"Close tab?",
			fmt.Sprintf("\"%s\" still has work running or replying. Closing the tab ends it.", name),
			func() { a.workspaceCloseTab(tabID, false) },
		)
		return
	}
	if a.prefs.Snapshot().TmuxDetachOnClose {
		a.workspaceConfirmClose(
			"Close tmux terminal?",
			fmt.Sprintf("tmux session \"%s\" keeps running on the host; closing this tab detaches it.", binding.sessionName),
			func() { a.closeTmuxTabByUser(tabID) },
		)
		return
	}
	a.workspaceConfirmClose(
		"Close tmux terminal?",
		fmt.Sprintf("Closing this tab kills tmux session \"%s\" and every process in it.", binding.sessionName),
		func() { a.closeTmuxTabByUser(tabID) },
	)
}

func (a *App) workspaceCloseTab(tabID string, guarded bool) {
	if tabID == "dashboard" {
		return
	}
	tab := a.workspaceTabByID(tabID)
	if tab == nil {
		return
	}
	if guarded && a.workspaceTabNeedsCloseConfirm(tab) {
		name := tab.ID
		if content := tab.primaryContent(); content != nil && content.Title != "" {
			name = content.Title
		}
		a.workspaceCloseConfirmTab(tab, name, tabID)
		return
	}
	if a.tmuxBindingForTab(tabID) != nil {
		a.closeTmuxTabByUser(tabID)
		return
	}
	// Tear down every terminal session the tab owns, then drop whatever
	// panes remain.
	var sessionIDs []string
	var editorContents []*workspaceContent
	data := tab.dataPeek()
	if data != nil {
		for _, pane := range data.Panes {
			if pane == nil || pane.Content == nil {
				continue
			}
			if pane.Content.Kind == contentTerminal && pane.Content.SessionID != "" {
				sessionIDs = append(sessionIDs, pane.Content.SessionID)
			}
			if pane.Content.Kind == contentFileEditor {
				editorContents = append(editorContents, pane.Content)
			}
		}
	}
	for _, id := range sessionIDs {
		a.closeSession(id)
	}
	for _, content := range editorContents {
		a.releaseFileEditor(content)
	}
	if a.workspaceTabByID(tabID) != nil {
		a.workspaceRemoveTab(tabID)
		a.finishWorkspaceMutation(true)
	}
}

func (a *App) workspaceRemoveTab(tabID string) bool {
	if tabID == "dashboard" {
		return false
	}
	tabs := a.workspaceTabs.Peek()
	idx := -1
	for i, tab := range tabs {
		if tab.ID == tabID {
			idx = i
			break
		}
	}
	if idx < 0 {
		return false
	}
	next := append(slices.Clone(tabs[:idx]), tabs[idx+1:]...)
	a.workspaceTabs.Set(next)
	if a.workspaceSelected.Peek() == tabID {
		switch {
		case idx < len(next):
			a.workspaceSelected.Set(next[idx].ID)
		case len(next) > 0:
			a.workspaceSelected.Set(next[len(next)-1].ID)
		default:
			a.workspaceSelected.Set("")
		}
	}
	return true
}

func (a *App) workspaceClosePane(tabID, paneID string, guarded bool) {
	if tabID == "dashboard" {
		return
	}
	tab := a.workspaceTabByID(tabID)
	if tab == nil {
		return
	}
	data := tab.dataPeek()
	if data == nil {
		return
	}
	pane := data.Panes[paneID]
	if pane == nil {
		return
	}
	if pane.Content != nil {
		switch pane.Content.Kind {
		case contentTerminal:
			sess := a.sessionByID(pane.Content.SessionID)
			if sess != nil {
				if guarded && sessionRunning(sess) {
					name := sess.ServerName
					if title := sess.title.Peek(); title != "" {
						name = title
					}
					a.workspaceConfirmClose(
						"Close running terminal?",
						fmt.Sprintf("\"%s\" is still running a command. Closing the pane ends the session.", name),
						func() { a.closeSession(sess.ID) },
					)
					return
				}
				a.closeSession(sess.ID)
				return
			}
		case contentAgent:
			if guarded && a.agent != nil && a.agent.working.Peek() {
				a.workspaceConfirmClose(
					"Close working chat?",
					"The agent is still replying. Closing the pane stops the reply.",
					func() { a.workspaceClosePane(tabID, paneID, false) },
				)
				return
			}
		}
	}
	if len(data.Panes) == 1 {
		a.workspaceCloseTab(tabID, guarded)
		return
	}
	layout := removePaneFromLayout(data.Layout, paneID)
	if layout == nil {
		a.workspaceRemoveTab(tabID)
		a.finishWorkspaceMutation(true)
		return
	}
	next := data.clone()
	delete(next.Panes, paneID)
	next.Layout = layout
	oldFocus := tab.focusedPaneID()
	tab.data.Set(next)
	if oldFocus == paneID {
		fallback := fallbackPaneAfterRemove(data.Layout, paneID, layout.paneIDs())
		if fallback == "" {
			fallback = layout.paneIDs()[0]
		}
		tab.focused.Set(fallback)
	}
	a.finishWorkspaceMutation(true)
}

func (a *App) workspaceCloseFocusedPane(guarded bool) {
	tab := a.workspaceSelectedTab()
	if tab == nil || tab.ID == "dashboard" {
		return
	}
	paneID := tab.focusedPaneID()
	data := tab.dataPeek()
	if data == nil {
		return
	}
	if data.Panes[paneID] == nil {
		order := tab.paneOrder()
		if len(order) == 0 {
			return
		}
		paneID = order[0]
		tab.focused.Set(paneID)
	}
	a.workspaceClosePane(tab.ID, paneID, guarded)
}

func (a *App) removeSessionPanes(sessionID string) {
	if sessionID == "" || a.workspaceTabs == nil {
		return
	}
	tabs := a.workspaceTabs.Peek()
	var nextTabs []*workspaceTab
	changed := false
	selectedID := a.workspaceSelected.Peek()
	removedSelectedIdx := -1
	for idx, tab := range tabs {
		data := tab.dataPeek()
		if data == nil {
			nextTabs = append(nextTabs, tab)
			continue
		}
		var matching []string
		for id, pane := range data.Panes {
			if pane != nil && pane.Content != nil && pane.Content.Kind == contentTerminal &&
				pane.Content.SessionID == sessionID {
				matching = append(matching, id)
			}
		}
		if len(matching) == 0 {
			nextTabs = append(nextTabs, tab)
			continue
		}
		changed = true
		if len(matching) >= len(data.Panes) {
			if tab.ID == selectedID {
				removedSelectedIdx = idx
			}
			continue
		}
		nextData := data.clone()
		layout := data.Layout
		for _, id := range matching {
			delete(nextData.Panes, id)
			layout = removePaneFromLayout(layout, id)
		}
		if layout == nil {
			if tab.ID == selectedID {
				removedSelectedIdx = idx
			}
			continue
		}
		nextData.Layout = layout
		oldFocus := tab.focusedPaneID()
		tab.data.Set(nextData)
		if slices.Contains(matching, oldFocus) {
			fallback := fallbackPaneAfterRemove(data.Layout, oldFocus, layout.paneIDs())
			if fallback == "" && len(layout.paneIDs()) > 0 {
				fallback = layout.paneIDs()[0]
			}
			if fallback != "" {
				tab.focused.Set(fallback)
			}
		}
		nextTabs = append(nextTabs, tab)
	}
	if !changed {
		return
	}
	a.workspaceTabs.Set(nextTabs)
	if removedSelectedIdx >= 0 {
		fallback := ""
		switch {
		case removedSelectedIdx < len(nextTabs):
			fallback = nextTabs[removedSelectedIdx].ID
		case len(nextTabs) > 0:
			fallback = nextTabs[len(nextTabs)-1].ID
		}
		if fallback == "" {
			fallback = "dashboard"
		}
		a.workspaceSelected.Set(fallback)
	}
}

func (a *App) removeAllTerminalPanes() {
	if a.workspaceTabs == nil {
		return
	}
	tabs := a.workspaceTabs.Peek()
	var nextTabs []*workspaceTab
	selectedID := a.workspaceSelected.Peek()
	selectedGone := false
	for _, tab := range tabs {
		data := tab.dataPeek()
		if data == nil {
			nextTabs = append(nextTabs, tab)
			continue
		}
		matching := map[string]bool{}
		for id, pane := range data.Panes {
			if pane != nil && pane.Content != nil && pane.Content.Kind == contentTerminal {
				matching[id] = true
			}
		}
		if len(matching) == 0 {
			nextTabs = append(nextTabs, tab)
			continue
		}
		if len(matching) >= len(data.Panes) {
			if tab.ID == selectedID {
				selectedGone = true
			}
			continue
		}
		nextData := data.clone()
		layout := detachPanes(data.Layout, matching)
		for id := range matching {
			delete(nextData.Panes, id)
		}
		if layout == nil {
			if tab.ID == selectedID {
				selectedGone = true
			}
			continue
		}
		nextData.Layout = layout
		tab.data.Set(nextData)
		if matching[tab.focusedPaneID()] {
			fallback := layout.paneIDs()
			if len(fallback) > 0 {
				tab.focused.Set(fallback[0])
			}
		}
		nextTabs = append(nextTabs, tab)
	}
	a.workspaceTabs.Set(nextTabs)
	if selectedGone || a.workspaceTabByID(selectedID) == nil {
		fallback := "dashboard"
		if a.workspaceTabByID(fallback) == nil && len(nextTabs) > 0 {
			fallback = nextTabs[0].ID
		}
		a.workspaceSelected.Set(fallback)
	}
}

// --- legacy signal synchronization ---

func pageKeyForContent(content *workspaceContent) string {
	if content == nil {
		return "dashboard"
	}
	switch content.Kind {
	case contentDashboard:
		return "dashboard"
	case contentTerminal:
		return "terminal"
	case contentServerDetail:
		return "detail"
	case contentFileManagement:
		return "files"
	default:
		return string(content.Kind)
	}
}

func pageKeyForTab(tab *workspaceTab) string {
	if tab == nil {
		return "dashboard"
	}
	data := tab.dataPeek()
	if data == nil {
		return "dashboard"
	}
	if pane := data.Panes[tab.focusedPaneID()]; pane != nil && pane.Content != nil {
		return pageKeyForContent(pane.Content)
	}
	for _, id := range data.Layout.paneIDs() {
		if pane := data.Panes[id]; pane != nil && pane.Content != nil {
			return pageKeyForContent(pane.Content)
		}
	}
	return "dashboard"
}

func (a *App) setPageKey(key string) {
	if a.page == nil || a.page.Peek() == key {
		return
	}
	a.pageGuard = true
	a.page.Set(key)
	a.pageGuard = false
}

func (a *App) syncWorkspaceLegacy() {
	if a.workspaceTabs == nil {
		return
	}
	tabs := a.workspaceTabs.Peek()
	selected := a.workspaceSelectedTab()

	var detailIDs []int64
	var auxKeys []string
	seenDetails := map[int64]bool{}
	seenAux := map[string]bool{}
	for _, tab := range tabs {
		data := tab.dataPeek()
		if data == nil {
			continue
		}
		for _, paneID := range data.Layout.paneIDs() {
			pane := data.Panes[paneID]
			if pane == nil || pane.Content == nil {
				continue
			}
			content := pane.Content
			if content.Kind == contentServerDetail && content.ServerID != nil && !seenDetails[*content.ServerID] {
				seenDetails[*content.ServerID] = true
				detailIDs = append(detailIDs, *content.ServerID)
			}
			if key, ok := auxKeyForKind(content.Kind); ok && !seenAux[key] {
				seenAux[key] = true
				auxKeys = append(auxKeys, key)
			}
		}
	}
	if a.detailTabs != nil {
		a.detailTabs.Set(detailIDs)
	}
	if a.auxTabs != nil {
		a.auxTabs.Set(auxKeys)
	}

	// Active detail server follows the focused detail pane when there is
	// one; otherwise it stays on a still-open detail tab set.
	if selected != nil {
		data := selected.dataPeek()
		if pane := data.Panes[selected.focusedPaneID()]; pane != nil && pane.Content != nil &&
			pane.Content.Kind == contentServerDetail && pane.Content.ServerID != nil {
			a.activeDetailServer.Set(*pane.Content.ServerID)
		}
	}
	if a.activeDetailServer != nil {
		active := a.activeDetailServer.Peek()
		if active != 0 && !seenDetails[active] {
			if len(detailIDs) > 0 {
				a.activeDetailServer.Set(detailIDs[0])
			} else {
				a.activeDetailServer.Set(0)
			}
		} else if active == 0 && len(detailIDs) > 0 {
			if selected != nil && selected.primaryContent() != nil &&
				selected.primaryContent().Kind == contentServerDetail && selected.primaryContent().ServerID != nil {
				a.activeDetailServer.Set(*selected.primaryContent().ServerID)
			}
		}
	}

	// Active session follows the focused terminal pane.
	if selected != nil {
		data := selected.dataPeek()
		if pane := data.Panes[selected.focusedPaneID()]; pane != nil && pane.Content != nil &&
			pane.Content.Kind == contentTerminal && pane.Content.SessionID != "" {
			if a.activeSession.Peek() != pane.Content.SessionID {
				a.activeSession.Set(pane.Content.SessionID)
			}
		}
	}
	if a.activeSession != nil {
		active := a.activeSession.Peek()
		if active != "" && a.sessionByID(active) == nil {
			sessions := a.sessions.Peek()
			if len(sessions) > 0 {
				a.activeSession.Set(sessions[0].ID)
			} else {
				a.activeSession.Set("")
			}
		}
	}

	a.setPageKey(pageKeyForTab(selected))
}

func (a *App) finishWorkspaceMutation(save bool) {
	a.syncWorkspaceLegacy()
	if save {
		a.saveWorkspace()
		a.refreshRestoreOffer()
	}
}

// applyLegacyPage maps a write to the legacy page signal onto the workspace.
// It runs from the View's watcher; internal workspace writes set pageGuard so
// they never loop back here.
func (a *App) applyLegacyPage(page string) {
	if a.workspaceTabs == nil {
		return
	}
	switch page {
	case "", "dashboard", "servers":
		if a.workspaceTabByID("dashboard") == nil {
			a.resetWorkspace()
			return
		}
		a.workspaceSelectTab("dashboard")
	case "terminal":
		if sess := a.sessionByID(a.activeSession.Peek()); sess != nil {
			if tabID, _, ok := a.workspacePaneForSession(sess.ID); ok {
				a.workspaceSelectTab(tabID)
				return
			}
		}
		for _, tab := range a.workspaceTabs.Peek() {
			if tab.hasTerminal() {
				a.workspaceSelectTab(tab.ID)
				return
			}
		}
		a.workspaceOpenBlankTerminal()
	case "detail":
		if serverID := a.activeDetailServer.Peek(); serverID != 0 {
			a.workspaceOpenServerDetail(serverID)
			return
		}
		if tabs := a.detailTabs.Peek(); len(tabs) > 0 {
			a.workspaceOpenServerDetail(tabs[0])
			return
		}
		if a.workspaceTabByID("dashboard") != nil {
			a.workspaceSelectTab("dashboard")
		}
	case "files":
		a.workspaceOpenAux("files")
	case "fileEditor":
		// Editor tabs are opened and selected directly; never bounce back to
		// the dashboard when the legacy page watcher observes "fileEditor".
		return
	default:
		if isAuxPageKey(page) {
			a.workspaceOpenAux(page)
			return
		}
		if a.workspaceTabByID("dashboard") != nil {
			a.workspaceSelectTab("dashboard")
		}
	}
}

// resetWorkspace returns the workspace to its pristine single dashboard
// tab. It is called when the vault locks or switches.
func (a *App) resetWorkspace() {
	if a.workspaceTabs == nil || a.workspaceSelected == nil {
		return
	}
	dash := newWorkspaceTab("dashboard", "main", &workspaceContent{Kind: contentDashboard})
	a.workspaceTabs.Set([]*workspaceTab{dash})
	a.workspaceSelected.Set(dash.ID)
	if a.paneLaunchers != nil {
		a.paneLaunchers = map[string]*paneLauncherState{}
	}
	if a.assetsTabs != nil {
		a.assetsTabs = map[*workspaceContent]*ui.Signal[string]{}
	}
	a.syncWorkspaceLegacy()
}

// --- rendering the workspace ---

func (a *App) workspaceTabsView() {
	ui.For(a.workspaceTabs, func(tab *workspaceTab) string { return tab.ID }, func(tab *workspaceTab) {
		t := tab
		pageBox := ui.Box().Style(s.Of(
			tabBodyMotion, s.Enter(s.Opacity(0), s.Y(4)), s.Exit(s.Opacity(0)),
			s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), s.MinHeight(0),
		)).Hidden(func() bool { return a.workspaceSelected.Get() != t.ID })
		pageBox.Children(func() {
			a.workspaceTabContentView(t)
		})
	})
}

func (a *App) workspaceTabContentView(tab *workspaceTab) {
	ui.Dynamic(func() {
		data := tab.data.Get()
		if data == nil || data.Layout == nil {
			return
		}
		multi := len(data.Panes) > 1
		ui.Box().Style(s.Of(
			paneFloatMotion,
			s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), s.MinHeight(0),
			s.Dynamic(func() s.Attr {
				if multi || (a.sidebar != nil && a.sidebar.visible.Get()) {
					return s.Padding(0, 8, 8, 8)
				}
				return s.Padding(0)
			}),
		)).Children(func() {
			a.workspaceLayoutView(tab, data.Layout)
		})
	})
}

func (a *App) workspaceLayoutView(tab *workspaceTab, node *layoutNode) {
	if node == nil {
		return
	}
	if node.leaf {
		a.workspacePaneSheet(tab, node.paneID)
		return
	}
	sig := tab.ratioSignal(node.splitID, node.ratio)
	var split *ui.SplitElement
	if node.axis == axisVertical {
		split = ui.SplitVerticalPercent(sig,
			func() { a.workspaceLayoutView(tab, node.first) },
			func() { a.workspaceLayoutView(tab, node.second) },
		)
	} else {
		split = ui.SplitPercent(sig,
			func() { a.workspaceLayoutView(tab, node.first) },
			func() { a.workspaceLayoutView(tab, node.second) },
		)
	}
	split.Gap(8).Handle(12).
		LimitsFunc(func(room float32) ui.SplitLimits {
			return ui.SplitLimits{FirstMin: room * 0.15, SecondMin: room * 0.15}
		}).
		Label("Resize panes")
	split.Style(s.Of(s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), s.MinHeight(0)))
	ui.Watch(func() float32 { return sig.Get() }, func(v, _ float32) {
		ratio := clampSplitRatio(float64(v) / 100)
		a.workspaceSplitRatioChanged(tab, node.splitID, ratio)
	})
}

func (a *App) workspacePaneSheet(tab *workspaceTab, paneID string) {
	p := a.colors
	data := tab.dataPeek()
	if data == nil {
		return
	}
	pane := data.Panes[paneID]
	multi := len(data.Panes) > 1
	isTerminal := pane != nil && pane.Content != nil && pane.Content.Kind == contentTerminal &&
		pane.Content.SessionID != "" && a.sessionByID(pane.Content.SessionID) != nil
	focused := func() bool {
		return tab.focused.Get() == paneID && a.workspaceSelected.Get() == tab.ID
	}
	sheet := ui.Column().Style(s.Of(
		paneFloatMotion,
		s.Grow(1), s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), s.MinHeight(0),
		s.Background(p.ContainerLow), s.Overflow(s.Clip),
		s.Dynamic(func() s.Attr {
			if multi || (a.sidebar != nil && a.sidebar.visible.Get()) {
				return s.Of(
					s.Radius(radiusLg),
				)
			}
			return s.Of(s.Radius(0), s.BorderWidth(0))
		}),
	))
	sheet.OnPointer(func(ev ui.PointerEvent) {
		if ev.Kind == ui.PointerPress && ev.Button == 0 && !focused() {
			a.workspaceFocusPane(tab.ID, paneID)
		}
	})
	if multi {
		// Dropping a dragged pane onto a sibling swaps their slots, matching
		// Flutter's pane drag handle: the handle carries the pane, the drop
		// exchanges the leaves so each pane keeps its content.
		sheet.OnDrop(func(fromPaneID string, _ ui.Point) {
			if fromPaneID != "" && fromPaneID != paneID {
				a.workspaceSwapPanes(tab.ID, fromPaneID, paneID)
			}
		})
	}
	sheet.Children(func() {
		if multi && !isTerminal {
			a.workspacePaneHeader(tab, paneID)
		}
		body := ui.Box().Style(s.Of(
			s.Grow(1), s.Width(s.Fill), s.MinWidth(0), s.MinHeight(0),
		))
		body.Children(func() {
			if pane == nil || pane.Content == nil {
				a.paneLauncher(tab, paneID)
				return
			}
			a.workspacePaneContent(tab, paneID, pane.Content, multi)
		})
		// Unfocused pane dimming overlay (matching Flutter's MaidKitPanel idle
		// brightness): darkens slightly without blocking pointer events.
		if multi {
			dimColor := s.RGBA(0, 0, 0, 0.16)
			if a.dark.Get() {
				dimColor = s.RGBA(0, 0, 0, 0.30)
			}
			ui.Box().Style(s.Of(
				dimOverlayMotion,
				s.Position(s.Absolute), s.Top(0), s.Left(0), s.Right(0), s.Bottom(0),
				s.Radius(radiusLg), s.ZIndex(5),
				s.Dynamic(func() s.Attr {
					if focused() {
						return s.Background(s.Transparent)
					}
					return s.Background(dimColor)
				}),
			)).PassThrough(true)
		}
	})
}

// workspacePaneHeader is the minimal top grab bar for non-terminal split panes,
// matching Flutter's _PaneDragHandle: transparent, no bottom rule, centered
// pill grab bar, and quiet swap/close actions on the trailing edge.
func (a *App) workspacePaneHeader(tab *workspaceTab, paneID string) {
	p := a.colors
	focused := func() bool {
		return tab.focused.Get() == paneID && a.workspaceSelected.Get() == tab.ID
	}
	row := ui.Row().Style(s.Of(
		s.Width(s.Fill), s.Height(24), s.NoShrink(true), s.Padding(0, 6),
		s.Gap(2), s.Align(s.Center), s.Background(s.Transparent),
	))
	row.Children(func() {
		// Balance spacer so the pill bar stays visually centered.
		ui.Box().Style(s.Of(s.Width(44), s.NoShrink(true)))
		handle := ui.Row().Style(s.Of(
			s.Grow(1), s.MinWidth(0), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center),
		))
		handle.Label("Pane handle")
		handle.Drag(paneID)
		handle.OnClick(func() { a.workspaceFocusPane(tab.ID, paneID) })
		handle.OnPointer(func(ev ui.PointerEvent) {
			if ev.Kind != ui.PointerPress {
				return
			}
			if ev.Button == 2 {
				a.workspaceClosePane(tab.ID, paneID, true)
				return
			}
			if ev.Button == 0 {
				a.workspaceFocusPane(tab.ID, paneID)
			}
		})
		handle.ContextMenu(func(menu *ui.Menu) {
			menu.Item("Split right").OnClick(func() {
				a.workspaceSplitPane(tab.ID, paneID, axisHorizontal)
			})
			menu.Item("Split down").OnClick(func() {
				a.workspaceSplitPane(tab.ID, paneID, axisVertical)
			})
			menu.Item("Swap pane").OnClick(func() {
				a.workspaceSwapPaneWithNext(tab.ID, paneID)
			})
			menu.Separator()
			menu.Item("Close pane").Danger().OnClick(func() {
				a.workspaceClosePane(tab.ID, paneID, true)
			})
		})
		handle.Children(func() {
			ui.Box().Style(s.Of(
				controlMotion,
				s.Width(28), s.Height(3), s.Radius(radiusPill), s.NoShrink(true),
				s.Dynamic(func() s.Attr {
					if focused() {
						return s.Background(p.Outline.Alpha(0.6))
					}
					return s.Background(p.Outline.Alpha(0.35))
				}),
			))
		})
		iui.IconButton("Swap pane", iui.SwapHorizIcon, iui.ButtonOptions{
			Kind: iui.KindQuiet, Size: iui.SizeXSmall,
			OnClick: func() { a.workspaceSwapPaneWithNext(tab.ID, paneID) },
		})
		iui.IconButton("Close pane", iui.CloseIcon, iui.ButtonOptions{
			Kind: iui.KindQuiet, Size: iui.SizeXSmall,
			OnClick: func() { a.workspaceClosePane(tab.ID, paneID, true) },
		})
	})
}

func (a *App) workspacePaneContent(tab *workspaceTab, paneID string, content *workspaceContent, multi bool) {
	if content == nil {
		a.paneLauncher(tab, paneID)
		return
	}
	switch content.Kind {
	case contentDashboard:
		a.dashboardPage()
	case contentTerminal:
		if content.SessionID == "" {
			a.terminalEmptyState()
			return
		}
		sess := a.sessionByID(content.SessionID)
		if sess == nil {
			a.paneLauncher(tab, paneID)
			return
		}
		focus := a.workspaceSelected.Peek() == tab.ID && tab.focusedPaneID() == paneID
		a.sessionPaneInWorkspace(sess, tab, paneID, focus, multi)
		// A kept-alive terminal keeps its view while its tab is hidden;
		// coming back to the tab (or focusing its pane) gives it the
		// keyboard again without remounting the shell.
		ui.Watch(func() bool {
			return a.workspaceSelected.Get() == tab.ID && tab.focused.Get() == paneID
		}, func(active, _ bool) {
			if active && sess.view.Valid() {
				sess.view.Focus()
			}
		})
	case contentServerDetail:
		if content.ServerID == nil {
			a.paneLauncher(tab, paneID)
			return
		}
		a.serverDetailPaneView(*content.ServerID, multi)
	case contentFileManagement:
		a.filesPage()
	case contentFileEditor:
		a.fileEditorPaneView(content)
	case contentAgent:
		a.agentPage()
	case contentSettings:
		a.settingsPage()
	case contentHistory:
		a.historyPage()
	case contentVault:
		a.vaultPage()
	case contentSnippets:
		a.snippetsPage()
	case contentCredentials:
		a.credentialsPage()
	case contentAssets:
		a.assetsPage(content)
	case contentMaidCafeCloud:
		a.maidcafeCloudPage()
	default:
		a.paneLauncher(tab, paneID)
	}
}

// serverDetailWideBreakpoint matches Flutter's ServerDetailPage: below 900
// DIPs the overview stacks above the inspector.
const serverDetailWideBreakpoint float32 = 900

// serverDetailPaneView renders one server detail page bound to serverID, so
// a split pane can show a detail page without relying on the global active
// detail tab.
func (a *App) serverDetailPaneView(serverID int64, split bool) {
	p := a.colors
	c := ui.Current()
	ui.Dynamic(func() {
		_ = a.servers.Get()
		srv, ok := a.serverByID(serverID)
		if !ok {
			ui.Box().Style(s.Of(
				s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center),
			)).Children(func() {
				iui.EmptyState(iui.EmptyStateOptions{
					Icon:  iui.DnsIcon,
					Title: "Server not found",
					Body:  "This server may have been deleted.",
					Action: func() {
						a.tonalButton("Back to dashboard", iui.ArrowBackIcon, func() {
							a.page.Set("dashboard")
						})
					},
				})
			})
			return
		}
		m := a.metricFor(srv.ID)
		st := a.detailStateFor(srv.ID)

		inspector := func() {
			rightCard := ui.Column().Style(s.Of(
				s.Grow(1), s.MinWidth(0), s.Height(s.Fill), s.MinHeight(0),
				s.Radius(radiusLg), s.Overflow(s.Clip), s.Background(p.Container),
			))
			rightCard.Children(func() {
				a.detailTabStrip(srv, m, st)
				body := ui.Box().Style(s.Of(
					s.Grow(1), s.MinHeight(0), s.Width(s.Fill), s.MinWidth(0),
				))
				body.Children(func() {
					ui.DynamicOn(st.tab.Get, func(tab string) {
						switch tab {
						case "processes":
							a.detailProcessesTab(srv, m, st)
						case "runtimes":
							a.detailRuntimeTab(srv, m, st)
						case "systemd":
							a.detailSystemdTab(srv, st)
						case "web":
							a.detailWebServerTab(srv, st)
						case "databases":
							a.detailDatabaseTab(srv, m, st)
						case "containers":
							a.detailContainersTab(srv, m, st)
						case "images":
							a.detailImagesTab(srv, m, st)
						case "crontab":
							a.detailCrontabTab(srv, st)
						case "packages":
							a.detailPackagesTab(srv, m, st)
						case "firewall":
							a.detailFirewallTab(srv, st)
						case "forwarding":
							a.detailForwardingTab(srv, m, st)
						case "maidcafe":
							a.detailMaidCafeTab(srv, m, st)
						default:
							a.detailActivityTab(srv, m)
						}
					})
				})
			})
		}

		// Responsive layout matching Flutter's ServerDetailPage width < 900
		// layout: below the breakpoint stack Overview above Inspector so the
		// inspector gets the full pane width instead of a narrow column.
		host := ui.Box().Style(s.Of(
			s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), s.MinHeight(0),
		))
		width := host.Size()
		host.Children(func() {
			ui.DynamicOn(func() bool {
				w := width.Get().Width
				if w <= 0 {
					if split {
						return false
					}
					w = c.Size().Get().Width
				}
				return w >= serverDetailWideBreakpoint
			}, func(wide bool) {
				if !wide {
					iui.ScrollView(iui.ScrollOptions{Color: p.ContainerLow}, func() {
						ui.Column().Style(s.Of(
							s.Width(s.Fill), s.MinWidth(0), s.Padding(16), s.Gap(16),
							s.Background(p.ContainerLow),
						)).Children(func() {
							a.detailOverviewPanel(srv, m)
							ui.Box().Style(s.Of(s.Width(s.Fill), s.Height(560), s.MinWidth(0))).Children(inspector)
						})
					})
					return
				}

				root := ui.Row().Style(s.Of(
					s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), s.MinHeight(0),
					s.Padding(16, 24), s.Gap(16), s.Align(s.Stretch),
					s.Background(p.ContainerLow),
				))
				root.Children(func() {
					leftCol := ui.Column().Style(s.Of(
						s.Width(360), s.NoShrink(true), s.Height(s.Fill), s.MinHeight(0),
					))
					leftCol.Children(func() {
						iui.ScrollView(iui.ScrollOptions{Color: p.ContainerLow}, func() {
							a.detailOverviewPanel(srv, m)
						})
					})
					inspector()
				})
			})
		})
	})
}

// --- tab bar chips ---

func (a *App) workspaceTabDisplay(tab *workspaceTab) (string, iui.Icon) {
	content := tab.primaryContent()
	if content == nil {
		return "New tab", iui.AddIcon
	}
	switch content.Kind {
	case contentDashboard:
		return "Dashboard", iui.DashboardCustomizeIcon
	case contentTerminal:
		if content.SessionID != "" {
			if sess := a.sessionByID(content.SessionID); sess != nil {
				title := sess.title.Peek()
				if title == "" {
					title = sess.ServerName
				}
				if title == "" {
					title = "Terminal"
				}
				return title, iui.TerminalIcon
			}
		}
		if content.Title != "" {
			return content.Title, iui.TerminalIcon
		}
		return "Terminal", iui.TerminalIcon
	case contentServerDetail:
		if content.ServerID != nil {
			if srv, ok := a.serverByID(*content.ServerID); ok {
				return srv.Name, iui.DnsIcon
			}
		}
		return "Server", iui.DnsIcon
	case contentFileManagement:
		if a.fileManager != nil {
			if srv, ok := a.filesSelectedServer(); ok && srv.Name != "" {
				return "Files · " + srv.Name, iui.FolderIcon
			}
		}
		return "File manager", iui.FolderIcon
	case contentFileEditor:
		name := content.FileName
		if name == "" {
			name = "File"
		}
		if ed := a.fileEditorByContent(content); ed != nil {
			if ed.dirty.Peek() {
				name = "• " + name
			}
			if ed.server.Name != "" {
				return name + " · " + ed.server.Name, iui.DescriptionIcon
			}
		} else if content.ServerID != nil {
			if srv, ok := a.serverByID(*content.ServerID); ok && srv.Name != "" {
				return name + " · " + srv.Name, iui.DescriptionIcon
			}
		}
		return name, iui.DescriptionIcon
	case contentAgent:
		return "Agent", iui.SmartToyIcon
	case contentSettings:
		return "Settings", iui.SlidersIcon
	case contentHistory:
		return "History", iui.HistoryIcon
	case contentVault:
		return "Vault", iui.LockIcon
	case contentSnippets:
		return "Snippets", iui.MenuBookIcon
	case contentCredentials:
		return "Credentials", iui.KeyIcon
	case contentAssets:
		return "Assets", iui.CategoryIcon
	case contentMaidCafeCloud:
		return "MaidCafe Cloud", iui.CloudIcon
	default:
		label, icon := auxTabInfo(string(content.Kind))
		return label, icon
	}
}

func (a *App) workspaceTabChip(tab *workspaceTab) {
	p := a.colors
	label, _ := a.workspaceTabDisplay(tab)
	active := func() bool {
		return a.workspaceSelected.Get() == tab.ID
	}
	padRight := float32(10)
	if tab.ID != "dashboard" {
		padRight = 4
	}
	chip := ui.ButtonBase().Label(label).Style(s.Of(
		tabMotion,
		s.Enter(s.Opacity(0), s.Scale(0.92), s.Y(-2)),
		s.Exit(s.Opacity(0), s.Scale(0.92)),
		s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(6),
		s.Height(32), s.NoShrink(true), s.Padding(0, padRight, 0, 10), s.Radius(radiusSm),
		s.Font(uiFontSans), s.FontSize(13), s.LineHeight(1.2),
		s.Dynamic(func() s.Attr {
			if active() {
				return s.Of(
					s.Background(p.ContainerLow), s.TextColor(p.OnSurface),
					s.FontWeight(s.Semibold),
				)
			}
			return s.Of(
				s.Background(s.Transparent), s.TextColor(p.OnSurfaceVariant),
				s.FontWeight(s.Medium),
				s.Hover(s.Background(p.ContainerLow.Alpha(0.65)), s.TextColor(p.OnSurface)),
			)
		}),
	))
	chip.OnClick(func() { a.workspaceSelectTab(tab.ID) })
	chip.OnPointer(func(ev ui.PointerEvent) {
		if ev.Kind == ui.PointerPress && ev.Button == 2 && tab.ID != "dashboard" {
			a.workspaceCloseTab(tab.ID, true)
		}
	})
	// Dragging a tab onto another reorders the strip; the dashboard floor keeps
	// its first slot so it never becomes a drop target.
	chip.Drag(tab.ID)
	if tab.ID != "dashboard" {
		chip.OnDrop(func(fromTabID string, _ ui.Point) {
			if fromTabID != "" && fromTabID != tab.ID {
				a.workspaceMoveTabBefore(fromTabID, tab.ID)
			}
		})
	}
	chip.ContextMenu(func(menu *ui.Menu) {
		if tab.ID != "dashboard" {
			menu.Item("Move tab left").OnClick(func() { a.workspaceReorderTabBy(tab.ID, -1) })
			menu.Item("Move tab right").OnClick(func() { a.workspaceReorderTabBy(tab.ID, 1) })
			menu.Separator()
		}
		canSplit := tab.ID != "dashboard"
		menu.Item("Split right").Disabled(!canSplit).OnClick(func() {
			a.workspaceSelectTab(tab.ID)
			a.workspaceSplitSelectedTab(axisHorizontal)
		})
		menu.Item("Split down").Disabled(!canSplit).OnClick(func() {
			a.workspaceSelectTab(tab.ID)
			a.workspaceSplitSelectedTab(axisVertical)
		})
		if tab.ID != "dashboard" {
			menu.Separator()
			menu.Item("Close tab").Danger().OnClick(func() { a.workspaceCloseTab(tab.ID, true) })
		}
	})
	chip.Children(func() {
		ui.Dynamic(func() {
			data := tab.data.Get()
			_ = tab.focused.Get()
			title, icon := a.workspaceTabDisplay(tab)
			if content := tab.primaryContent(); content != nil && content.Kind == contentTerminal && content.SessionID != "" {
				if sess := a.sessionByID(content.SessionID); sess != nil {
					live := sess.title.Get()
					if live != "" {
						title = live
					}
				}
			}
			icon.Element(16).Style(s.Dynamic(func() s.Attr {
				if active() {
					return s.Of(s.TextColor(p.Primary))
				}
				return s.Of(s.TextColor(p.OnSurfaceVariant))
			}))
			ui.Text(title).Style(s.NoWrap(true), s.MaxLines(1), s.Overflow(s.Clip))
			if data != nil && len(data.Panes) > 1 {
				ui.Text(fmt.Sprintf("%d panes", len(data.Panes))).Style(
					s.FontSize(11), s.TextColor(p.Outline), s.NoShrink(true),
				)
			}
		})
		if tab.ID != "dashboard" {
			iui.IconButton("Close "+label, iui.CloseIcon, iui.ButtonOptions{
				Kind: iui.KindQuiet, Size: iui.SizeXSmall,
				OnClick: func() { a.workspaceCloseTab(tab.ID, true) },
			})
		}
	})
}

// --- pane launcher ---

type workspaceAction struct {
	Label   string
	Hint    string
	Icon    iui.Icon
	Aliases []string
	Run     func()
}

func (e workspaceAction) matches(query string) bool {
	if query == "" {
		return true
	}
	if strings.Contains(strings.ToLower(e.Label), query) {
		return true
	}
	if e.Hint != "" && strings.Contains(strings.ToLower(e.Hint), query) {
		return true
	}
	for _, alias := range e.Aliases {
		if strings.Contains(strings.ToLower(alias), query) {
			return true
		}
	}
	return false
}

type paneLauncherState struct {
	query         *ui.Signal[string]
	highlight     *ui.Signal[int]
	lastQuery     string
	entries       []workspaceAction
	pointerActive bool
}

func (a *App) paneLauncherFor(tabID, paneID string) *paneLauncherState {
	if a.paneLaunchers == nil {
		a.paneLaunchers = map[string]*paneLauncherState{}
	}
	key := tabID + "\x00" + paneID
	if st, ok := a.paneLaunchers[key]; ok {
		return st
	}
	st := &paneLauncherState{
		query:     ui.NewSignal(""),
		highlight: ui.NewSignal(0),
	}
	a.paneLaunchers[key] = st
	return st
}

func (a *App) paneLauncherEntries(tab *workspaceTab, paneID, query string) []workspaceAction {
	terminalOnly := tab != nil && tab.hasTerminal()
	q := strings.ToLower(strings.TrimSpace(query))
	var out []workspaceAction
	add := func(entry workspaceAction) {
		if entry.Run != nil && entry.matches(q) {
			out = append(out, entry)
		}
	}
	add(workspaceAction{
		Label:   "Local shell",
		Hint:    "Local",
		Icon:    iui.TerminalIcon,
		Aliases: []string{"local", "shell", "terminal", "sh"},
		Run:     func() { a.openLocalTerminalIn(tab.ID, paneID) },
	})
	for _, srv := range a.servers.Get() {
		s := srv
		hint := s.AddressLabel(false)
		aliasBase := []string{s.Name, string(s.ConnectionType), "terminal", "ssh"}
		switch s.ConnectionType {
		case model.ConnectionSerial:
			aliasBase = append(aliasBase, "serial", "console")
		case model.ConnectionMaidCafe:
			aliasBase = append(aliasBase, "maidcafe", "daemon")
		}
		label := terminalActionLabel(s)
		add(workspaceAction{
			Label:   label,
			Hint:    hint,
			Icon:    iui.TerminalIcon,
			Aliases: aliasBase,
			Run:     func() { a.connectServerInPane(tab.ID, paneID, s) },
		})
		if a.filesServerEligible(s) {
			fileSrv := s
			add(workspaceAction{
				Label:   "File manager \u00b7 " + s.Name,
				Hint:    hint,
				Icon:    iui.FolderIcon,
				Aliases: []string{s.Name, "files", "sftp", "file"},
				Run:     func() { a.workspaceMountFiles(tab.ID, paneID, &fileSrv) },
			})
		}
		detailSrv := s
		add(workspaceAction{
			Label:   "Server detail \u00b7 " + s.Name,
			Hint:    hint,
			Icon:    iui.DnsIcon,
			Aliases: []string{s.Name, "detail", "server", "overview"},
			Run:     func() { a.workspaceMountServerDetail(tab.ID, paneID, detailSrv) },
		})
	}
	if terminalOnly {
		return out
	}
	destinations := []struct {
		label   string
		hint    string
		icon    iui.Icon
		aliases []string
		run     func()
	}{
		{"Dashboard", "Servers", iui.DashboardCustomizeIcon, []string{"servers", "home"}, func() {
			a.workspaceMountKind(tab.ID, paneID, contentDashboard)
		}},
		{"File manager", "SFTP browser", iui.FolderIcon, []string{"files", "sftp"}, func() {
			a.workspaceMountFiles(tab.ID, paneID, nil)
		}},
		{"Assets", "Connections, credentials & snippets", iui.CategoryIcon, []string{"assets", "connections", "library", "resources"}, func() {
			a.workspaceMountKind(tab.ID, paneID, contentAssets)
		}},
		{"Snippets", "Scripts", iui.MenuBookIcon, []string{"scripts", "assets"}, func() {
			a.workspaceMountKind(tab.ID, paneID, contentSnippets)
		}},
		{"Credentials", "Saved logins", iui.KeyIcon, []string{"assets", "keys"}, func() {
			a.workspaceMountKind(tab.ID, paneID, contentCredentials)
		}},
		{"Agent chat", "Assistant", iui.SmartToyIcon, []string{"agent", "chat", "ai"}, func() {
			a.workspaceMountKind(tab.ID, paneID, contentAgent)
		}},
		{"MaidCafe Cloud", "Cloud console", iui.CloudIcon, []string{"cloud", "daemons", "relay"}, func() {
			a.workspaceMountKind(tab.ID, paneID, contentMaidCafeCloud)
		}},
		{"History", "Activity", iui.HistoryIcon, []string{"activity"}, func() {
			a.workspaceMountKind(tab.ID, paneID, contentHistory)
		}},
		{"Vault", "Encryption", iui.LockIcon, []string{"vaults"}, func() {
			a.workspaceMountKind(tab.ID, paneID, contentVault)
		}},
		{"Settings", "Preferences", iui.SlidersIcon, []string{"preferences", "appearance"}, func() {
			a.workspaceMountKind(tab.ID, paneID, contentSettings)
		}},
	}
	for _, dest := range destinations {
		d := dest
		add(workspaceAction{
			Label:   d.label,
			Hint:    d.hint,
			Icon:    d.icon,
			Aliases: d.aliases,
			Run:     d.run,
		})
	}
	return out
}

func terminalActionLabel(srv model.Server) string {
	switch srv.ConnectionType {
	case model.ConnectionSerial:
		return "Serial terminal \u00b7 " + srv.Name
	case model.ConnectionMaidCafe:
		return "MaidCafe terminal \u00b7 " + srv.Name
	default:
		return "SSH terminal \u00b7 " + srv.Name
	}
}

func (a *App) filesServerEligible(srv model.Server) bool {
	return srv.ConnectionType == "" || srv.ConnectionType == model.ConnectionSSH
}

func (a *App) openLocalTerminalIn(tabID, paneID string) {
	a.withPaneTarget(&paneRef{TabID: tabID, PaneID: paneID}, a.openLocalTerminal)
}

func (a *App) connectServerInPane(tabID, paneID string, srv model.Server) {
	a.withPaneTarget(&paneRef{TabID: tabID, PaneID: paneID}, func() {
		a.connectServer(srv)
	})
}

func (a *App) paneLauncher(tab *workspaceTab, paneID string) {
	p := a.colors
	st := a.paneLauncherFor(tab.ID, paneID)
	outer := ui.Row().Style(s.Of(
		s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(0), s.MinHeight(0),
		s.Background(p.ContainerLowest), s.Padding(24), s.Gap(16),
		s.Align(s.Stretch), s.Justify(s.Center),
	)).OnPointer(func(ui.PointerEvent) { st.pointerActive = true })
	outer.Children(func() {
		inner := ui.Column().Style(s.Of(
			s.Width(560), s.MaxWidth(s.Fill), s.Height(s.Fill), s.MinHeight(0), s.MinWidth(0), s.Gap(8),
		))
		inner.Children(func() {
			ui.Text("What goes in this pane?").Style(
				s.Font(uiFontSans), s.FontSize(15), s.FontWeight(s.Semibold), s.TextColor(p.OnSurface),
			)
			field := iui.TextField(st.query, iui.FieldOptions{
				Label: "Search actions", Placeholder: "Search actions or a server", Size: iui.FieldSmall,
			})
			field.Input.OnTextKey(func(k ui.TextKey) bool {
				switch k.Key {
				case ui.KeyDown:
					entries := a.paneLauncherEntries(tab, paneID, st.query.Peek())
					if len(entries) > 0 {
						st.highlight.Set((st.highlight.Peek() + 1) % len(entries))
					}
					return true
				case ui.KeyUp:
					entries := a.paneLauncherEntries(tab, paneID, st.query.Peek())
					if len(entries) > 0 {
						h := st.highlight.Peek() - 1
						if h < 0 {
							h = len(entries) - 1
						}
						st.highlight.Set(h)
					}
					return true
				case ui.KeyEnter:
					entries := a.paneLauncherEntries(tab, paneID, st.query.Peek())
					if len(entries) > 0 {
						h := st.highlight.Peek()
						if h < 0 || h >= len(entries) {
							h = 0
						}
						if entries[h].Run != nil {
							entries[h].Run()
						}
					}
					return true
				}
				return false
			})
			if a.workspaceSelected.Peek() == tab.ID && tab.focusedPaneID() == paneID {
				field.Focus()
			}
			ui.Watch(func() string { return st.query.Get() }, func(q, _ string) {
				if q != st.lastQuery {
					st.lastQuery = q
					st.highlight.Set(0)
				}
			})
			iui.ScrollView(iui.ScrollOptions{Color: p.ContainerLowest}, func() {
				ui.Dynamic(func() {
					entries := a.paneLauncherEntries(tab, paneID, st.query.Get())
					st.entries = entries
					if len(entries) == 0 {
						ui.Column().Style(s.Of(
							s.Width(s.Fill), s.Padding(16), s.Align(s.Center),
						)).Children(func() {
							ui.Text("No matching actions").Style(s.FontSize(13), s.TextColor(p.OnSurfaceVariant))
						})
						return
					}
					for index, entry := range entries {
						i := index
						item := entry
						row := ui.ButtonBase().Label(item.Label).Style(s.Of(
							s.Width(s.Fill), s.Height(38), s.NoShrink(true), s.Padding(8, 10),
							s.Gap(10), s.Direction(s.Horizontal), s.Align(s.Center),
							s.Radius(radiusMd), s.Font(uiFontSans), s.TextColor(p.OnSurface),
							s.Dynamic(func() s.Attr {
								if st.highlight.Get() == i {
									return s.Of(s.Background(p.ContainerHigh))
								}
								return s.Of(s.Background(s.Transparent), s.Hover(s.Background(p.ContainerLow)))
							}),
						))
						row.OnClick(func() {
							if item.Run != nil {
								item.Run()
							}
						})
						row.OnHover(func(in bool) {
							if in && st.pointerActive && st.highlight.Peek() != i {
								st.highlight.Set(i)
							}
						})
						row.Children(func() {
							item.Icon.Element(16).Style(s.TextColor(p.OnSurfaceVariant), s.NoShrink(true))
							ui.Text(item.Label).Style(
								s.Grow(1), s.MinWidth(0), s.FontSize(13), s.FontWeight(s.Medium),
								s.TextColor(p.OnSurface), s.NoWrap(true), s.MaxLines(1), s.Overflow(s.Clip),
							)
							if item.Hint != "" {
								ui.Text(item.Hint).Style(
									s.FontSize(11.5), s.TextColor(p.Outline), s.NoShrink(true),
								)
							}
						})
					}
				})
			})
		})
	})
}

// openLocalTerminalHere fills the focused empty terminal pane when there is
// one, else opens a new terminal tab.
func (a *App) openLocalTerminalHere() {
	tab := a.workspaceSelectedTab()
	if tab != nil {
		paneID := tab.focusedPaneID()
		data := tab.dataPeek()
		if data != nil {
			if pane := data.Panes[paneID]; pane != nil && pane.Content != nil &&
				pane.Content.Kind == contentTerminal && pane.Content.SessionID == "" {
				a.openLocalTerminalIn(tab.ID, paneID)
				return
			}
		}
	}
	a.openLocalTerminal()
}

func (a *App) selectDashboardTab() {
	if a.workspaceTabByID("dashboard") == nil {
		a.resetWorkspace()
		return
	}
	a.workspaceSelectTab("dashboard")
}
