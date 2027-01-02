package app

import (
	"context"
	"fmt"
	"io"
	"math"
	"slices"
	"strings"
	"sync"
	"time"

	"maidkit/internal/maidcafe"
	"maidkit/internal/model"

	"github.com/google/uuid"
	"src.solsynth.dev/islandui/iuf/blueprints/iui"
	"src.solsynth.dev/islandui/iuf/plugins/terminal"
)

const tmuxHistorySeedLines = 500

// tmuxWindowInfo is one window in a mirrored tmux session.
type tmuxWindowInfo struct {
	index  int
	name   string
	active bool
}

// tmuxBinding owns one tmux -CC client and projects its active window into one
// workspace tab. tmux is the authority for panes and layout: local structural
// gestures become tmux commands and the resulting %layout-change re-tiles the
// workspace.
type tmuxBinding struct {
	app         *App
	server      model.Server
	serverID    int64
	serverName  string
	sessionName string
	tabID       string

	mu                 sync.Mutex
	refreshMu          sync.Mutex
	reattaching        bool
	control            *tmuxControlClient
	controlGen         int
	closeTransportFn   func()
	transportClosed    bool
	transportLost      bool
	disposed           bool
	destroyed          bool
	initialized        bool
	windowID           string
	windows            []tmuxWindowInfo
	focusedPaneID      string
	projected          *layoutNode
	clientCols         int
	clientRows         int
	pendingAttachPaint bool
	panes              map[string]*tmuxPaneAttachment
}

// tmuxPaneAttachment is one mirrored tmux pane: its Go terminal session and
// the byte bridge to the control client.
type tmuxPaneAttachment struct {
	paneID string
	sess   *session
	conn   *tmuxPaneConn

	mu        sync.Mutex
	seeded    bool
	sawOutput bool
	cols      int
	rows      int
}

// tmuxPaneConn is the terminal plugin Conn for one mirrored tmux pane. Read
// receives bytes routed by %output, Write sends keystrokes via send-keys -H,
// and Resize contributes the pane's viewport to the composed client extent.
type tmuxPaneConn struct {
	binding *tmuxBinding
	paneID  string

	mu      sync.Mutex
	cond    *sync.Cond
	pending []byte
	closed  bool
}

func newTmuxPaneConn(binding *tmuxBinding, paneID string) *tmuxPaneConn {
	c := &tmuxPaneConn{binding: binding, paneID: paneID}
	c.cond = sync.NewCond(&c.mu)
	return c
}

func (c *tmuxPaneConn) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for len(c.pending) == 0 && !c.closed {
		c.cond.Wait()
	}
	if len(c.pending) == 0 {
		return 0, io.EOF
	}
	n := copy(p, c.pending)
	c.pending = c.pending[n:]
	return n, nil
}

func (c *tmuxPaneConn) Write(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	c.mu.Lock()
	closed := c.closed
	c.mu.Unlock()
	if closed {
		return 0, io.ErrClosedPipe
	}
	c.binding.sendKeys(c.paneID, p)
	return len(p), nil
}

func (c *tmuxPaneConn) Resize(cols, rows int) error {
	if cols <= 0 || rows <= 0 {
		return nil
	}
	c.binding.reportPaneSize(c.paneID, cols, rows)
	return nil
}

func (c *tmuxPaneConn) Close() error {
	c.mu.Lock()
	if !c.closed {
		c.closed = true
		c.pending = nil
		c.cond.Broadcast()
	}
	c.mu.Unlock()
	return nil
}

func (c *tmuxPaneConn) deliver(data []byte) {
	if len(data) == 0 {
		return
	}
	c.mu.Lock()
	if !c.closed {
		c.pending = append(c.pending, data...)
		c.cond.Signal()
	}
	c.mu.Unlock()
}

// --- binding registry and lifecycle helpers ---

func (a *App) tmuxBindingForTab(tabID string) *tmuxBinding {
	if a.tmuxBindings == nil {
		return nil
	}
	return a.tmuxBindings[tabID]
}

func (a *App) tmuxBindingForSession(serverID int64, name string) *tmuxBinding {
	for _, binding := range a.tmuxBindings {
		if binding != nil && binding.serverID == serverID && binding.sessionName == name {
			return binding
		}
	}
	return nil
}

// openTmuxSession starts control-mode mirroring for sessionName. When anchor
// names an existing restored pane, the mirrored panes replace the restored
// placeholders in that tab; otherwise a fresh tab is opened. On failure the
// placeholder tab is rolled back and fallback (if set) runs on the UI thread.
func (a *App) openTmuxSession(server model.Server, sessionName string, anchor *paneRef, fallback func(error)) bool {
	sessionName = strings.TrimSpace(sessionName)
	if sessionName == "" {
		return false
	}
	if existing := a.tmuxBindingForSession(server.ID, sessionName); existing != nil {
		if existing.isTransportLost() {
			a.reattachTmux(existing)
			return true
		}
		if tab := a.workspaceTabByID(existing.tabID); tab != nil {
			if data := tab.dataPeek(); data != nil {
				focus := tab.focusedPaneID()
				if data.Panes[focus] != nil {
					a.workspaceFocusPane(tab.ID, focus)
				} else {
					a.workspaceSelectTab(tab.ID)
				}
			}
			return true
		}
	}
	if a.tmuxBindings == nil {
		a.tmuxBindings = map[string]*tmuxBinding{}
	}
	tabID := ""
	placeholderID := ""
	createdTab := false
	if anchor != nil {
		if tab := a.workspaceTabByID(anchor.TabID); tab != nil {
			if data := tab.dataPeek(); data != nil && data.Panes[anchor.PaneID] != nil {
				tabID = anchor.TabID
				placeholderID = anchor.PaneID
			}
		}
	}
	if tabID == "" {
		tabID = "tmux-" + uuid.NewString()[:8]
		placeholderID = "loading-" + uuid.NewString()[:8]
		tab := newWorkspaceTab(tabID, placeholderID, nil)
		tabs := append(slices.Clone(a.workspaceTabs.Peek()), tab)
		a.workspaceTabs.Set(tabs)
		a.workspaceSelected.Set(tab.ID)
		a.finishWorkspaceMutation(true)
		createdTab = true
	}
	binding := &tmuxBinding{
		app:         a,
		server:      server,
		serverID:    server.ID,
		serverName:  server.Name,
		sessionName: sessionName,
		tabID:       tabID,
		panes:       map[string]*tmuxPaneAttachment{},
	}
	a.tmuxBindings[tabID] = binding
	go binding.connectAndInitialize(createdTab, fallback)
	return true
}

// attachTmuxSession mounts the named tmux session as a mirrored workspace tab.
// An already-mounted live session is focused instead of attaching a second
// client; a dropped client is reattached in place.
func (a *App) attachTmuxSession(server model.Server, name string) bool {
	if existing := a.tmuxBindingForSession(server.ID, name); existing != nil {
		if existing.isTransportLost() {
			a.reattachTmux(existing)
			return true
		}
		if tab := a.workspaceTabByID(existing.tabID); tab != nil {
			if data := tab.dataPeek(); data != nil {
				if focus := tab.focusedPaneID(); data.Panes[focus] != nil {
					a.workspaceFocusPane(tab.ID, focus)
				} else {
					a.workspaceSelectTab(tab.ID)
				}
			}
			return true
		}
	}
	if tabID, paneID, ok := a.liveTmuxPane(server.ID, name); ok {
		a.workspaceFocusPane(tabID, paneID)
		return true
	}
	fallback := func(error) { a.fallbackPlainTmux(server, name, nil) }
	a.openTmuxSession(server, name, nil, fallback)
	return true
}

// fallbackPlainTmux opens the old plain tmux attach when control mode cannot
// be established (missing tmux, very old build, daemon refusing -CC).
func (a *App) fallbackPlainTmux(server model.Server, name string, target *paneRef) {
	open := func() {
		if server.ConnectionType == model.ConnectionMaidCafe {
			a.connectMaidCafeTmux(server, name)
			return
		}
		a.connectPlainSSHTerminal(server, name)
	}
	if target != nil {
		a.withPaneTarget(target, open)
	} else {
		open()
	}
}

func (b *tmuxBinding) connectAndInitialize(createdTab bool, fallback func(error)) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	rw, closeFn, err := b.app.openTmuxControlTransport(ctx, b.server, b.sessionName)
	if err != nil {
		b.app.runOnUI(func() { b.app.failTmuxAttach(b, err, createdTab, fallback) })
		return
	}
	enableMouse := b.app.prefs.Snapshot().TmuxMouse
	control := newTmuxControlClient(rw, rw, enableMouse)
	gen := b.attachControl(control, closeFn)
	go b.consumeControl(control, gen)
	if err := b.initialize(ctx); err != nil {
		b.app.runOnUI(func() { b.app.failTmuxAttach(b, err, createdTab, fallback) })
		return
	}
	if conn, ok := rw.(*maidcafe.TerminalConn); ok {
		attached, _ := conn.Hello()["tmux"].(string)
		if attached != b.sessionName {
			err := fmt.Errorf("MaidCafe daemon attached tmux session %q instead of %q", attached, b.sessionName)
			b.app.runOnUI(func() { b.app.failTmuxAttach(b, err, createdTab, fallback) })
			return
		}
	}
	b.app.runOnUI(func() {
		if b.isDestroyed() {
			return
		}
		b.mu.Lock()
		for _, attachment := range b.panes {
			if attachment.sess != nil {
				attachment.sess.status.Set("connected")
				attachment.sess.detail.Set("")
			}
		}
		b.mu.Unlock()
		_ = b.app.store.MarkConnected(b.app.ctx, b.server.ID)
		_, _ = b.app.store.AddHistory(b.app.ctx, model.HistoryEntry{
			Kind: model.HistoryConnection, ServerID: &b.server.ID,
			ServerName: b.serverName, Title: "Connected",
			Detail: "tmux " + b.sessionName, Success: true,
		})
		b.app.refreshHistory()
	})
}

func (a *App) failTmuxAttach(b *tmuxBinding, err error, createdTab bool, fallback func(error)) {
	if b == nil {
		return
	}
	b.mu.Lock()
	already := b.destroyed
	control := b.control
	b.mu.Unlock()
	if already {
		return
	}
	a.removeTmuxTabContent(b, createdTab)
	b.closeTransportOnce()
	if control != nil {
		control.dispose()
	}
	if fallback != nil {
		fallback(err)
	}
}

func (a *App) reattachTmux(b *tmuxBinding) {
	if b == nil || b.isDestroyed() {
		return
	}
	b.mu.Lock()
	if b.reattaching {
		b.mu.Unlock()
		return
	}
	b.reattaching = true
	b.mu.Unlock()
	go func() {
		defer func() {
			b.mu.Lock()
			b.reattaching = false
			b.mu.Unlock()
		}()
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		rw, closeFn, err := a.openTmuxControlTransport(ctx, b.server, b.sessionName)
		if err != nil {
			a.runOnUI(func() {
				b.mu.Lock()
				b.transportLost = true
				b.mu.Unlock()
				a.notify(iui.ToneDanger, "Could not reattach tmux session \""+b.sessionName+"\": "+err.Error())
			})
			return
		}
		control := newTmuxControlClient(rw, rw, a.prefs.Snapshot().TmuxMouse)
		gen := b.attachControl(control, closeFn)
		go b.consumeControl(control, gen)
		if err := b.initialize(ctx); err != nil {
			a.runOnUI(func() {
				b.mu.Lock()
				b.transportLost = true
				if b.control == control {
					b.control = nil
				}
				b.mu.Unlock()
				control.dispose()
				b.closeTransportOnce()
				a.notify(iui.ToneDanger, "Could not reattach tmux session \""+b.sessionName+"\": "+err.Error())
			})
		}
	}()
}

func (b *tmuxBinding) attachControl(control *tmuxControlClient, closeFn func()) int {
	b.mu.Lock()
	old := b.control
	b.control = control
	b.closeTransportFn = closeFn
	b.transportClosed = false
	b.transportLost = false
	b.initialized = false
	b.controlGen++
	gen := b.controlGen
	b.mu.Unlock()
	if old != nil && old != control {
		old.dispose()
	}
	return gen
}

func (b *tmuxBinding) currentControl() *tmuxControlClient {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.disposed || b.destroyed || b.transportLost {
		return nil
	}
	return b.control
}

func (b *tmuxBinding) isCurrentControl(c *tmuxControlClient, gen int) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return !b.disposed && !b.destroyed && b.control == c && b.controlGen == gen
}

func (b *tmuxBinding) isTransportLost() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.transportLost
}

func (b *tmuxBinding) isDestroyed() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.destroyed
}

func (b *tmuxBinding) isDisposed() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.disposed || b.destroyed
}

func (b *tmuxBinding) closeTransportOnce() {
	b.mu.Lock()
	if b.transportClosed {
		b.mu.Unlock()
		return
	}
	b.transportClosed = true
	fn := b.closeTransportFn
	b.closeTransportFn = nil
	b.mu.Unlock()
	if fn != nil {
		fn()
	}
}

func (b *tmuxBinding) runUI(fn func()) {
	b.app.runOnUI(fn)
}

func (a *App) runOnUI(fn func()) {
	if a.uiCtx == nil {
		fn()
		return
	}
	done := make(chan struct{})
	a.uiCtx.Post(func() {
		defer close(done)
		fn()
	})
	<-done
}

// openTmuxControlTransport opens the control-mode transport for a tmux session.
// SSH runs tmux -CC new-session -A -P -F ... -s <name> on an allocated pty;
// MaidCafe daemons run it when the terminal target carries a tmux name.
func (a *App) openTmuxControlTransport(ctx context.Context, server model.Server, sessionName string) (io.ReadWriteCloser, func(), error) {
	if a.tmuxTransportOpener != nil {
		return a.tmuxTransportOpener(ctx, server, sessionName)
	}
	if server.ConnectionType == model.ConnectionMaidCafe {
		target, secret, err := a.maidcafeTargetForTmux(server, sessionName)
		if err != nil {
			return nil, nil, err
		}
		dialCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		conn, err := maidcafe.DialTerminal(dialCtx, target, maidcafeTerminalInitialColumns, maidcafeTerminalInitialRows, secret)
		if err != nil {
			return nil, nil, err
		}
		var once sync.Once
		closeFn := func() { once.Do(func() { _ = conn.Close() }) }
		return conn, closeFn, nil
	}
	if server.ConnectionType != model.ConnectionSSH {
		return nil, nil, fmt.Errorf("tmux control mode requires an SSH or MaidCafe server")
	}
	dialCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	conn, err := a.dialer().connect(dialCtx, server)
	if err != nil {
		return nil, nil, err
	}
	env := map[string]string{"COLORTERM": "truecolor"}
	for key, value := range server.Environment {
		env[key] = value
	}
	command := "exec tmux -CC new-session -A -P -F " + tmuxShellQuote(tmuxNewSessionFormat) +
		" -s " + tmuxShellQuote(sessionName)
	shell, err := conn.OpenShellCommand(dialCtx, 120, 36, env, command)
	if err != nil {
		_ = conn.Close()
		return nil, nil, err
	}
	var once sync.Once
	closeFn := func() {
		once.Do(func() {
			_ = shell.Close()
			_ = conn.Close()
		})
	}
	return shell, closeFn, nil
}

func tmuxShellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'"
}

// --- event consumption and initialization ---

func (b *tmuxBinding) consumeControl(control *tmuxControlClient, gen int) {
	events := control.tmuxEvents()
	done := control.closedCh()
	for {
		select {
		case ev := <-events:
			if !b.isCurrentControl(control, gen) {
				return
			}
			b.handleControlEvent(control, gen, ev)
		case <-done:
			for {
				select {
				case ev := <-events:
					if b.isCurrentControl(control, gen) {
						b.handleControlEvent(control, gen, ev)
					}
				default:
					return
				}
			}
		}
	}
}

func (b *tmuxBinding) handleControlEvent(control *tmuxControlClient, gen int, ev tmuxEvent) {
	switch ev.kind {
	case tmuxEventBlock:
		return
	case tmuxEventOutput:
		b.deliverOutput(ev.paneID, ev.output)
	case tmuxEventLayout:
		b.mu.Lock()
		current := b.control == control && b.controlGen == gen && b.windowID != "" && ev.windowID != b.windowID
		b.mu.Unlock()
		if current {
			return
		}
		layout := tmuxLayoutToLayout(ev.layout, ev.windowID)
		if layout == nil {
			return
		}
		b.mu.Lock()
		if b.control != control || b.controlGen != gen || b.disposed || b.destroyed {
			b.mu.Unlock()
			return
		}
		b.projected = layout
		b.mu.Unlock()
		b.runUI(func() { b.app.projectTmuxLayoutOnUI(b, layout) })
		b.recomposeClientSize()
	default:
		b.runUI(func() { b.applyEvent(ev) })
	}
}

func (b *tmuxBinding) initialize(ctx context.Context) error {
	b.mu.Lock()
	b.pendingAttachPaint = true
	b.mu.Unlock()
	control := b.currentControl()
	if control == nil {
		return fmt.Errorf("tmux control transport is closed")
	}
	// Older tmux refuses new-layouts; format 1 is parsed either way.
	_, _ = control.commandCtx(ctx, "refresh-client -f new-layouts")
	b.refreshMu.Lock()
	err := b.refreshWindows(ctx)
	if err == nil {
		err = b.refreshLayout(ctx)
	}
	b.refreshMu.Unlock()
	if err != nil {
		return err
	}
	b.mu.Lock()
	projected := b.projected
	b.mu.Unlock()
	if projected == nil {
		return fmt.Errorf("tmux did not report a layout for this session")
	}
	b.seedPaneHistories(ctx)
	b.recomposeClientSize()
	b.mu.Lock()
	if b.control == control && !b.destroyed {
		b.initialized = true
	}
	b.mu.Unlock()
	return nil
}

func (b *tmuxBinding) refreshWindows(ctx context.Context) error {
	control := b.currentControl()
	if control == nil {
		return errTmuxControlClosed
	}
	block, err := control.commandCtx(ctx, "list-windows -F '#{window_id}\t#{window_index}\t#{window_name}\t#{window_active}'")
	if err != nil {
		return err
	}
	if block.err {
		return fmt.Errorf("tmux list-windows failed: %s", strings.Join(block.lines, " "))
	}
	listed := make([]tmuxWindowInfo, 0, len(block.lines))
	active := ""
	for _, line := range block.lines {
		fields := strings.Split(line, "\t")
		if len(fields) < 4 {
			continue
		}
		index := 0
		if _, err := fmt.Sscanf(strings.TrimSpace(fields[1]), "%d", &index); err != nil {
			continue
		}
		isActive := strings.TrimSpace(fields[3]) == "1"
		listed = append(listed, tmuxWindowInfo{index: index, name: strings.TrimSpace(fields[2]), active: isActive})
		if isActive {
			active = strings.TrimSpace(fields[0])
		}
	}
	if active == "" {
		return nil
	}
	b.mu.Lock()
	b.windows = listed
	if active != b.windowID {
		b.windowID = active
		b.focusedPaneID = ""
	}
	b.mu.Unlock()
	return nil
}

func (b *tmuxBinding) refreshLayout(ctx context.Context) error {
	b.mu.Lock()
	control := b.control
	windowID := b.windowID
	b.mu.Unlock()
	if control == nil || windowID == "" {
		return nil
	}
	block, err := control.commandCtx(ctx, fmt.Sprintf("display-message -p -t %s '#{window_layout}'", windowID))
	if err != nil {
		return err
	}
	if block.err || len(block.lines) == 0 {
		return nil
	}
	layoutJSON := strings.TrimSpace(block.lines[0])
	if layoutJSON == "" {
		return nil
	}
	layout := tmuxLayoutToLayout(layoutJSON, windowID)
	if layout == nil {
		return nil
	}
	b.mu.Lock()
	if b.control != control {
		b.mu.Unlock()
		return nil
	}
	b.projected = layout
	b.mu.Unlock()
	b.runUI(func() { b.app.projectTmuxLayoutOnUI(b, layout) })
	b.recomposeClientSize()
	return nil
}

func (b *tmuxBinding) refreshWindowState() {
	b.refreshMu.Lock()
	defer b.refreshMu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := b.refreshWindows(ctx); err != nil {
		return
	}
	_ = b.refreshLayout(ctx)
}

func (b *tmuxBinding) seedPaneHistories(ctx context.Context) {
	b.mu.Lock()
	var paneIDs []string
	if b.projected != nil {
		paneIDs = b.projected.paneIDs()
	}
	b.mu.Unlock()
	for _, paneID := range paneIDs {
		if b.isDisposed() || ctx.Err() != nil {
			return
		}
		attachment := b.attachmentFor(paneID)
		if attachment == nil {
			continue
		}
		attachment.mu.Lock()
		if attachment.seeded || attachment.sawOutput {
			attachment.seeded = true
			attachment.mu.Unlock()
			continue
		}
		attachment.mu.Unlock()
		control := b.currentControl()
		if control == nil {
			return
		}
		flags, err := control.commandCtx(ctx, fmt.Sprintf("display-message -p -t %s \"#{alternate_on}\"", paneID))
		if err != nil {
			return
		}
		if flags.err || len(flags.lines) == 0 {
			continue
		}
		alternate := strings.TrimSpace(flags.lines[0])
		if alternate == "" {
			continue
		}
		if alternate == "1" {
			attachment.mu.Lock()
			attachment.seeded = true
			attachment.mu.Unlock()
			continue
		}
		block, err := control.commandCtx(ctx, fmt.Sprintf("capture-pane -p -e -t %s -S -%d", paneID, tmuxHistorySeedLines))
		if err != nil {
			return
		}
		if block.err {
			continue
		}
		attachment.mu.Lock()
		attachment.seeded = true
		sawOutput := attachment.sawOutput
		attachment.mu.Unlock()
		if sawOutput {
			continue
		}
		lines := append([]string(nil), block.lines...)
		for len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) == "" {
			lines = lines[:len(lines)-1]
		}
		if len(lines) == 0 {
			continue
		}
		attachment.mu.Lock()
		sawOutput = attachment.sawOutput
		term := attachment.sess.term
		attachment.mu.Unlock()
		if sawOutput || term == nil {
			continue
		}
		// A captured line is a screen row, not a paragraph: each starts at
		// column zero so replay does not stair-step through the pane.
		term.Feed([]byte(strings.Join(lines, "\r\n")))
	}
}

// --- pane creation, output routing, workspace projection ---

func (b *tmuxBinding) attachmentFor(paneID string) *tmuxPaneAttachment {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.panes[paneID]
}

func (b *tmuxBinding) createPaneSession(paneID string) *tmuxPaneAttachment {
	b.mu.Lock()
	if existing := b.panes[paneID]; existing != nil {
		b.mu.Unlock()
		return existing
	}
	b.mu.Unlock()
	sessionID := "tmux-" + b.tabID + "-" + strings.TrimPrefix(paneID, "%")
	if b.app.sessionByID(sessionID) != nil {
		sessionID = b.app.newSessionID()
	}
	sess := newSession(sessionID, b.sessionName)
	serverID := b.serverID
	sess.ServerID = &serverID
	sess.ServerName = b.serverName
	sess.tmuxName = b.sessionName
	sess.tmuxBinding = b
	sess.tmuxPaneID = paneID
	conn := newTmuxPaneConn(b, paneID)
	attachment := &tmuxPaneAttachment{paneID: paneID, sess: sess, conn: conn}
	opts := b.app.terminalOptions(sess, conn)
	term, err := terminal.New(opts)
	if err != nil {
		b.app.failSession(sess, err)
	} else {
		b.app.finishSessionSetup(sess, term, nil, nil)
	}
	b.mu.Lock()
	// Another event may have created the same pane while the terminal loaded.
	if existing := b.panes[paneID]; existing != nil {
		b.mu.Unlock()
		conn.Close()
		if term != nil {
			_ = term.Close()
		}
		return existing
	}
	b.panes[paneID] = attachment
	b.mu.Unlock()
	b.app.appendSessionRecord(sess)
	return attachment
}

func (b *tmuxBinding) takeAttachmentsNotIn(keep map[string]bool) []*tmuxPaneAttachment {
	b.mu.Lock()
	defer b.mu.Unlock()
	var removed []*tmuxPaneAttachment
	for paneID, attachment := range b.panes {
		if keep[paneID] {
			continue
		}
		removed = append(removed, attachment)
		delete(b.panes, paneID)
	}
	return removed
}

func (a *App) appendSessionRecord(sess *session) {
	if sess == nil {
		return
	}
	next := append(slices.Clone(a.sessions.Peek()), sess)
	a.sessions.Set(next)
	if a.activeSession.Peek() == "" {
		a.activeSession.Set(sess.ID)
	}
}

func (a *App) removeSessionRecords(ids map[string]bool) {
	if len(ids) == 0 || a.sessions == nil {
		return
	}
	sessions := a.sessions.Peek()
	next := make([]*session, 0, len(sessions))
	removedActive := false
	for _, sess := range sessions {
		if sess != nil && ids[sess.ID] {
			if a.activeSession.Peek() == sess.ID {
				removedActive = true
			}
			continue
		}
		next = append(next, sess)
	}
	if len(next) == len(sessions) {
		return
	}
	a.sessions.Set(next)
	if removedActive {
		switch {
		case len(next) > 0:
			a.activeSession.Set(next[len(next)-1].ID)
		default:
			a.activeSession.Set("")
		}
	}
}

func (a *App) projectTmuxLayoutOnUI(b *tmuxBinding, layout *layoutNode) {
	if b == nil || layout == nil || b.isDestroyed() {
		return
	}
	tab := a.workspaceTabByID(b.tabID)
	if tab == nil {
		return
	}
	data := tab.dataPeek()
	if data == nil {
		return
	}
	existing := data.Panes
	paneIDs := layout.paneIDs()
	if len(paneIDs) == 0 {
		return
	}
	newSet := make(map[string]bool, len(paneIDs))
	for _, paneID := range paneIDs {
		newSet[paneID] = true
	}
	merged := make(map[string]*workspacePane, len(paneIDs))
	for _, paneID := range paneIDs {
		if pane := existing[paneID]; pane != nil && pane.Content != nil && pane.Content.Kind == contentTerminal {
			if sess := a.sessionByID(pane.Content.SessionID); sess != nil &&
				sess.tmuxBinding == b && sess.tmuxPaneID == paneID {
				if b.attachmentFor(paneID) != nil {
					merged[paneID] = &workspacePane{ID: paneID, Content: pane.Content}
					continue
				}
			}
		}
		attachment := b.createPaneSession(paneID)
		if attachment == nil {
			continue
		}
		content := terminalContentForSession(attachment.sess)
		content.Tmux = b.sessionName
		merged[paneID] = &workspacePane{ID: paneID, Content: content}
	}
	// Release attachments and sessions for tmux panes that are no longer in
	// the active window's layout; preserve non-tmux extra panes.
	removedAttachments := b.takeAttachmentsNotIn(newSet)
	goneSessions := map[string]bool{}
	for _, attachment := range removedAttachments {
		goneSessions[attachment.sess.ID] = true
		closeTmuxAttachment(attachment)
	}
	extra := map[string]*workspacePane{}
	for paneID, pane := range existing {
		if newSet[paneID] || pane == nil {
			continue
		}
		if pane.Content == nil {
			// Placeholder from attach/restore, not user content.
			continue
		}
		if pane.Content.Kind == contentTerminal {
			sess := a.sessionByID(pane.Content.SessionID)
			if (sess != nil && sess.tmuxBinding == b) || pane.Content.Tmux == b.sessionName {
				if sess != nil {
					goneSessions[sess.ID] = true
					if sess.term != nil {
						_ = sess.term.Close()
					}
				}
				continue
			}
		}
		extra[paneID] = pane
	}
	mergedLayout := layout
	if len(extra) > 0 {
		removeFromLayout := map[string]bool{}
		for paneID := range existing {
			if extra[paneID] == nil {
				removeFromLayout[paneID] = true
			}
		}
		detached := detachPanes(existingLayout(data), removeFromLayout)
		if detached != nil {
			mergedLayout = attachBeside(layout, detached, "tmux-extras-"+b.sessionName, 0.65)
		}
	}
	for paneID, pane := range extra {
		merged[paneID] = pane
	}
	focus := tab.focusedPaneID()
	if merged[focus] == nil {
		b.mu.Lock()
		tmuxFocus := b.focusedPaneID
		b.mu.Unlock()
		if tmuxFocus != "" && merged[tmuxFocus] != nil {
			focus = tmuxFocus
		} else if len(paneIDs) > 0 {
			focus = paneIDs[0]
		}
	}
	next := data.clone()
	next.Panes = merged
	next.Layout = mergedLayout
	tab.data.Set(next)
	tab.focused.Set(focus)
	a.removeSessionRecords(goneSessions)
	a.finishWorkspaceMutation(true)
}

func existingLayout(data *workspaceTabData) *layoutNode {
	if data == nil {
		return nil
	}
	return data.Layout
}

func closeTmuxAttachment(attachment *tmuxPaneAttachment) {
	if attachment == nil {
		return
	}
	attachment.conn.Close()
	if attachment.sess != nil && attachment.sess.term != nil {
		_ = attachment.sess.term.Close()
	}
}

// deliverOutput routes one %output payload to the pane's emulator.
func (b *tmuxBinding) deliverOutput(paneID string, data []byte) {
	attachment := b.attachmentFor(paneID)
	if attachment == nil || len(data) == 0 {
		return
	}
	attachment.mu.Lock()
	attachment.sawOutput = true
	attachment.mu.Unlock()
	attachment.conn.deliver(data)
}

// sendKeys writes terminal input for a pane through send-keys -H.
func (b *tmuxBinding) sendKeys(paneID string, data []byte) {
	control := b.currentControl()
	if control == nil {
		return
	}
	control.sendKeys(paneID, data)
}

// --- resize composition ---

func (b *tmuxBinding) reportPaneSize(paneID string, cols, rows int) {
	if cols <= 0 || rows <= 0 {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.disposed || b.destroyed {
		return
	}
	attachment := b.panes[paneID]
	if attachment == nil {
		return
	}
	attachment.mu.Lock()
	if attachment.cols == cols && attachment.rows == rows {
		attachment.mu.Unlock()
		return
	}
	attachment.cols = cols
	attachment.rows = rows
	attachment.mu.Unlock()
	b.recomposeClientSizeLocked()
}

func (b *tmuxBinding) recomposeClientSize() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.recomposeClientSizeLocked()
}

func (b *tmuxBinding) recomposeClientSizeLocked() {
	if b.disposed || b.destroyed || b.projected == nil {
		return
	}
	cols, rows, ok := b.composeSizeLocked(b.projected)
	if !ok || cols <= 0 || rows <= 0 {
		return
	}
	firstPaint := b.pendingAttachPaint
	if !firstPaint && cols == b.clientCols && rows == b.clientRows {
		return
	}
	b.clientCols = cols
	b.clientRows = rows
	control := b.control
	if control == nil || b.transportLost {
		return
	}
	if firstPaint {
		b.pendingAttachPaint = false
		// tmux repaints an attached client only when its extent changes. One
		// row off and back forces a full repaint even when the session already
		// has the same size, so reattaching does not open on a blank screen.
		if rows > 1 {
			control.resizeClient(cols, rows-1)
		}
	}
	control.resizeClient(cols, rows)
}

func (b *tmuxBinding) composeSizeLocked(node *layoutNode) (int, int, bool) {
	if node == nil {
		return 0, 0, false
	}
	if node.leaf {
		attachment := b.panes[node.paneID]
		if attachment == nil {
			return 0, 0, false
		}
		attachment.mu.Lock()
		cols, rows := attachment.cols, attachment.rows
		attachment.mu.Unlock()
		if cols <= 0 || rows <= 0 {
			return 0, 0, false
		}
		return cols, rows, true
	}
	firstCols, firstRows, ok := b.composeSizeLocked(node.first)
	if !ok {
		return 0, 0, false
	}
	secondCols, secondRows, ok := b.composeSizeLocked(node.second)
	if !ok {
		return 0, 0, false
	}
	if node.axis == axisHorizontal {
		cols := firstCols + secondCols + 1
		rows := firstRows
		if secondRows > rows {
			rows = secondRows
		}
		return cols, rows, true
	}
	cols := firstCols
	if secondCols > cols {
		cols = secondCols
	}
	return cols, firstRows + secondRows + 1, true
}

// --- tmux structural gestures ---

func (b *tmuxBinding) splitPane(paneID string, axis splitAxis) {
	control := b.currentControl()
	if control == nil {
		return
	}
	target := strings.TrimSpace(paneID)
	if target == "" {
		b.mu.Lock()
		target = b.focusedPaneID
		if target == "" && b.projected != nil {
			if ids := b.projected.paneIDs(); len(ids) > 0 {
				target = ids[0]
			}
		}
		b.mu.Unlock()
	}
	if target == "" {
		return
	}
	flag := "-h"
	if axis == axisVertical {
		flag = "-v"
	}
	control.sendCommand(fmt.Sprintf("split-window -t %s %s -c \"#{pane_current_path}\"", target, flag))
}

func (b *tmuxBinding) selectPane(paneID string) {
	if paneID == "" {
		return
	}
	b.mu.Lock()
	if b.focusedPaneID == paneID {
		b.mu.Unlock()
		return
	}
	b.focusedPaneID = paneID
	control := b.control
	lost := b.transportLost
	disposed := b.disposed || b.destroyed
	b.mu.Unlock()
	if control == nil || lost || disposed {
		return
	}
	control.sendCommand("select-pane -t " + paneID)
}

func (b *tmuxBinding) closePane(paneID string) {
	control := b.currentControl()
	if control == nil || paneID == "" {
		return
	}
	control.sendCommand("kill-pane -t " + paneID)
}

func (b *tmuxBinding) hasSplit(splitID string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return tmuxFindSplit(b.projected, splitID) != nil
}

func (b *tmuxBinding) applySplitRatio(splitID string, ratio float64) {
	b.mu.Lock()
	layout := b.projected
	control := b.control
	cols, rows := b.clientCols, b.clientRows
	disposed := b.disposed || b.destroyed || b.transportLost
	b.mu.Unlock()
	if layout == nil || control == nil || disposed {
		return
	}
	split := tmuxFindSplit(layout, splitID)
	if split == nil || split.leaf || split.first == nil {
		return
	}
	targets := split.first.paneIDs()
	if len(targets) == 0 {
		return
	}
	target := targets[len(targets)-1]
	horizontal := split.axis == axisHorizontal
	total := rows
	if horizontal {
		total = cols
	}
	if total <= 0 {
		return
	}
	start, extent, ok := tmuxSplitRegion(layout, splitID, 0, total, horizontal)
	if !ok || extent <= 1 {
		return
	}
	boundary := int(math.Round(float64(start) + ratio*float64(extent-1)))
	width := boundary - start
	if width < 1 {
		width = 1
	}
	if width > 1<<20 {
		width = 1 << 20
	}
	flag := "-y"
	if horizontal {
		flag = "-x"
	}
	control.sendCommand(fmt.Sprintf("resize-pane -t %s %s %d", target, flag, width))
}

func tmuxFindSplit(node *layoutNode, splitID string) *layoutNode {
	if node == nil || node.leaf {
		return nil
	}
	if node.splitID == splitID {
		return node
	}
	if found := tmuxFindSplit(node.first, splitID); found != nil {
		return found
	}
	return tmuxFindSplit(node.second, splitID)
}

func tmuxSplitRegion(node *layoutNode, splitID string, start, extent int, horizontal bool) (int, int, bool) {
	if node == nil || node.leaf {
		return 0, 0, false
	}
	if node.splitID == splitID {
		return start, extent, true
	}
	available := extent - 1
	if available <= 0 {
		return 0, 0, false
	}
	firstExtent := int(math.Round(float64(available) * node.ratio))
	if firstExtent < 1 {
		firstExtent = 1
	}
	if firstExtent > available {
		firstExtent = available
	}
	sameAxis := (node.axis == axisHorizontal) == horizontal
	if !sameAxis {
		if s, e, ok := tmuxSplitRegion(node.first, splitID, start, extent, horizontal); ok {
			return s, e, true
		}
		return tmuxSplitRegion(node.second, splitID, start, extent, horizontal)
	}
	if s, e, ok := tmuxSplitRegion(node.first, splitID, start, firstExtent, horizontal); ok {
		return s, e, true
	}
	return tmuxSplitRegion(node.second, splitID, start+firstExtent+1, available-firstExtent, horizontal)
}

// --- event application on the UI thread ---

func (b *tmuxBinding) applyEvent(ev tmuxEvent) {
	if b.isDestroyed() {
		return
	}
	switch ev.kind {
	case tmuxEventWindowPaneChanged:
		b.mu.Lock()
		match := b.windowID == "" || ev.windowID == b.windowID
		if match {
			b.focusedPaneID = ev.paneID
		}
		b.mu.Unlock()
		if !match {
			return
		}
		tab := b.app.workspaceTabByID(b.tabID)
		if tab == nil {
			return
		}
		if data := tab.dataPeek(); data != nil && data.Panes[ev.paneID] != nil {
			if tab.focusedPaneID() != ev.paneID {
				tab.focused.Set(ev.paneID)
			}
		}
	case tmuxEventSessionWindowChanged, tmuxEventWindowAdd, tmuxEventWindowClose, tmuxEventWindowRenamed:
		go b.refreshWindowState()
	case tmuxEventSessionChanged:
		// The client stays attached to its own session; tmux only reports the
		// session's display name here.
	case tmuxEventExit:
		b.handleExit(ev)
	}
}

func (b *tmuxBinding) handleExit(ev tmuxEvent) {
	app := b.app
	b.mu.Lock()
	initialized := b.initialized
	b.initialized = false
	b.mu.Unlock()
	if !initialized {
		// A drop during attach/reattach is reported by the attach failure
		// path (which rolls back or falls back); it is not a session loss.
		b.closeTransportOnce()
		b.mu.Lock()
		if b.control != nil {
			b.control.dispose()
			b.control = nil
		}
		b.mu.Unlock()
		return
	}
	if ev.transportLost {
		b.closeTransportOnce()
		b.mu.Lock()
		b.transportLost = true
		if b.control != nil {
			b.control.dispose()
		}
		b.control = nil
		attachments := make([]*tmuxPaneAttachment, 0, len(b.panes))
		for _, attachment := range b.panes {
			attachments = append(attachments, attachment)
		}
		b.mu.Unlock()
		notice := "\r\n[tmux session \"" + b.sessionName + "\" disconnected; it is still running on the host]\r\n"
		for _, attachment := range attachments {
			if attachment.sess == nil {
				continue
			}
			if attachment.sess.term != nil {
				attachment.sess.term.Feed([]byte(notice))
			}
			attachment.sess.status.Set("closed")
			attachment.sess.detail.Set("tmux connection lost")
		}
		app.notify(iui.ToneWarning, "tmux session \""+b.sessionName+"\" lost its connection; it is still running on the host.")
		return
	}
	b.mu.Lock()
	control := b.control
	b.mu.Unlock()
	removed := app.removeTmuxTabContent(b, true)
	b.closeTransportOnce()
	if control != nil {
		control.dispose()
	}
	if removed {
		message := "tmux session \"" + b.sessionName + "\" ended"
		if reason := strings.TrimSpace(ev.reason); reason != "" {
			message += ": " + reason
		}
		app.notify(iui.ToneInfo, message)
	}
}

// --- teardown ---

// removeTmuxTabContent drops the binding's UI state, pane sessions and tab.
// When removeTab is false (a failed restore into an existing tab), the tab and
// its placeholders stay for the plain-terminal fallback.
func (a *App) removeTmuxTabContent(b *tmuxBinding, removeTab bool) bool {
	if b == nil {
		return false
	}
	b.mu.Lock()
	if b.destroyed {
		b.mu.Unlock()
		return false
	}
	b.destroyed = true
	tabID := b.tabID
	attachments := make([]*tmuxPaneAttachment, 0, len(b.panes))
	for _, attachment := range b.panes {
		attachments = append(attachments, attachment)
	}
	b.panes = map[string]*tmuxPaneAttachment{}
	b.mu.Unlock()
	if a.tmuxBindings != nil {
		delete(a.tmuxBindings, tabID)
	}
	gone := make(map[string]bool, len(attachments))
	for _, attachment := range attachments {
		if attachment.sess != nil {
			gone[attachment.sess.ID] = true
		}
		closeTmuxAttachment(attachment)
	}
	a.removeSessionRecords(gone)
	if removeTab {
		if a.workspaceTabByID(tabID) != nil {
			a.workspaceRemoveTab(tabID)
			a.finishWorkspaceMutation(true)
			return true
		}
	}
	a.syncWorkspaceLegacy()
	return true
}

// closeTmuxTabByUser closes a tmux tab through the normal tab-close path,
// detaching or killing the session according to the setting.
func (a *App) closeTmuxTabByUser(tabID string) {
	b := a.tmuxBindingForTab(tabID)
	if b == nil {
		return
	}
	b.mu.Lock()
	if b.destroyed {
		b.mu.Unlock()
		return
	}
	control := b.control
	lost := b.transportLost
	b.mu.Unlock()
	kill := !a.prefs.Snapshot().TmuxDetachOnClose
	a.removeTmuxTabContent(b, true)
	go func() {
		if control != nil && !lost {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			line := "detach-client"
			if kill {
				line = "kill-session -t " + tmuxShellQuote(b.sessionName)
			}
			_, _ = control.commandCtx(ctx, line)
			cancel()
		}
		b.closeTransportOnce()
		if control != nil {
			control.dispose()
		}
	}()
}

// requestCloseTmuxPane is called when the terminal's own close button or
// closeSession targets a tmux pane. A tab with only that pane closes the
// whole binding (detach or kill); a pane in a split asks tmux to kill it.
func (a *App) requestCloseTmuxPane(b *tmuxBinding, paneID string, guarded bool) {
	if b == nil || b.isDestroyed() {
		return
	}
	tab := a.workspaceTabByID(b.tabID)
	if tab == nil {
		return
	}
	data := tab.dataPeek()
	if data == nil {
		return
	}
	if len(data.Panes) <= 1 {
		a.closeTmuxTabByUser(tab.ID)
		return
	}
	if b.isTransportLost() {
		a.notify(iui.ToneWarning, "tmux session \""+b.sessionName+"\" is disconnected; reattach it before changing panes.")
		return
	}
	b.closePane(paneID)
}

// shutdownAllTmuxBindings closes every control transport without sending
// detach or kill, leaving host sessions running while the app tears down.
func (a *App) shutdownAllTmuxBindings() {
	if len(a.tmuxBindings) == 0 {
		return
	}
	bindings := make([]*tmuxBinding, 0, len(a.tmuxBindings))
	for _, binding := range a.tmuxBindings {
		bindings = append(bindings, binding)
	}
	for _, binding := range bindings {
		binding.mu.Lock()
		control := binding.control
		binding.mu.Unlock()
		a.removeTmuxTabContent(binding, true)
		binding.closeTransportOnce()
		if control != nil {
			control.dispose()
		}
	}
}
