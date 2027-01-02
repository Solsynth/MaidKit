package app

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"maidkit/internal/model"
	"maidkit/internal/settings"
)

// fakeTmuxServer is a scripted tmux -CC peer on the far end of a net.Pipe.
type fakeTmuxServer struct {
	t       *testing.T
	client  net.Conn
	server  net.Conn
	writeMu sync.Mutex

	mu           sync.Mutex
	commands     []string
	nextBlock    int
	windows      []string
	layouts      map[string]string
	alternate    map[string]string
	seeds        map[string]string
	activeWindow string
	closed       bool
}

func newFakeTmuxServer(t *testing.T, layout string) *fakeTmuxServer {
	t.Helper()
	client, server := net.Pipe()
	f := &fakeTmuxServer{
		t:            t,
		client:       client,
		server:       server,
		windows:      []string{"@1\t0\tmain\t1"},
		layouts:      map[string]string{"@1": layout},
		alternate:    map[string]string{},
		seeds:        map[string]string{},
		activeWindow: "@1",
	}
	go f.run()
	return f
}

func (f *fakeTmuxServer) run() {
	defer f.server.Close()
	f.writeRaw([]byte("\x1bP1000p%begin 0 0 0\r\n%end 0 0 0\r\n"))
	scanner := bufio.NewScanner(f.server)
	for scanner.Scan() {
		line := scanner.Text()
		f.mu.Lock()
		f.commands = append(f.commands, line)
		f.nextBlock++
		number := f.nextBlock
		lines := f.responseLinesLocked(line)
		f.mu.Unlock()
		var b strings.Builder
		fmt.Fprintf(&b, "%%begin 0 %d 0\r\n", number)
		for _, responseLine := range lines {
			b.WriteString(responseLine)
			b.WriteString("\r\n")
		}
		fmt.Fprintf(&b, "%%end 0 %d 0\r\n", number)
		f.writeRaw([]byte(b.String()))
	}
	f.mu.Lock()
	f.closed = true
	f.mu.Unlock()
}

func (f *fakeTmuxServer) responseLinesLocked(command string) []string {
	switch {
	case strings.HasPrefix(command, "list-windows"):
		return append([]string(nil), f.windows...)
	case strings.Contains(command, "#{window_layout}"):
		target := commandTarget(command)
		if layout, ok := f.layouts[target]; ok {
			return []string{layout}
		}
		return []string{""}
	case strings.Contains(command, "#{alternate_on}"):
		target := commandTarget(command)
		if value, ok := f.alternate[target]; ok {
			return []string{value}
		}
		return []string{"0"}
	case strings.HasPrefix(command, "capture-pane"):
		target := commandTarget(command)
		if seed, ok := f.seeds[target]; ok {
			return strings.Split(seed, "\n")
		}
		return nil
	case strings.HasPrefix(command, "show-options -gv mouse"):
		return []string{"off"}
	default:
		return nil
	}
}

// commandTarget extracts the pane or window after -t in a control command.
func commandTarget(command string) string {
	fields := strings.Fields(command)
	for i := 0; i+1 < len(fields); i++ {
		if fields[i] == "-t" {
			return strings.Trim(fields[i+1], `"'`)
		}
	}
	return ""
}

func (f *fakeTmuxServer) writeRaw(data []byte) {
	f.writeMu.Lock()
	defer f.writeMu.Unlock()
	_, _ = f.server.Write(data)
}

func (f *fakeTmuxServer) notify(line string) {
	f.writeRaw([]byte(line + "\r\n"))
}

func (f *fakeTmuxServer) close() {
	f.mu.Lock()
	if f.closed {
		f.mu.Unlock()
		return
	}
	f.closed = true
	f.mu.Unlock()
	_ = f.client.Close()
	_ = f.server.Close()
}

func (f *fakeTmuxServer) closeServer() {
	_ = f.server.Close()
}

func (f *fakeTmuxServer) setLayout(window, layout string) {
	f.mu.Lock()
	f.layouts[window] = layout
	f.mu.Unlock()
}

func (f *fakeTmuxServer) setActiveWindow(active string, windows []string) {
	f.mu.Lock()
	f.activeWindow = active
	f.windows = append([]string(nil), windows...)
	f.mu.Unlock()
}

func (f *fakeTmuxServer) hasCommand(substr string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, command := range f.commands {
		if strings.Contains(command, substr) {
			return true
		}
	}
	return false
}

func (f *fakeTmuxServer) commandsSnapshot() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.commands...)
}

func tmuxTestServer(t *testing.T, application *App) model.Server {
	t.Helper()
	srv, err := application.store.CreateServer(application.ctx, model.ServerDraft{
		Name: "prod", Host: "10.0.0.5", Username: "root", ConnectionType: model.ConnectionSSH,
	})
	if err != nil {
		t.Fatal(err)
	}
	application.refreshData()
	return srv
}

func useFakeTmuxServer(application *App, fake *fakeTmuxServer) {
	application.tmuxTransportOpener = func(context.Context, model.Server, string) (io.ReadWriteCloser, func(), error) {
		return fake.client, fake.close, nil
	}
}

func tmuxTestBinding(application *App, serverID int64, name string) *tmuxBinding {
	return application.tmuxBindingForSession(serverID, name)
}

func tmuxTestTab(application *App, binding *tmuxBinding) *workspaceTab {
	if binding == nil {
		return nil
	}
	return application.workspaceTabByID(binding.tabID)
}

func tmuxTestPaneSession(application *App, binding *tmuxBinding, paneID string) *session {
	tab := tmuxTestTab(application, binding)
	if tab == nil {
		return nil
	}
	data := tab.dataPeek()
	if data == nil || data.Panes[paneID] == nil || data.Panes[paneID].Content == nil {
		return nil
	}
	return application.sessionByID(data.Panes[paneID].Content.SessionID)
}

const (
	tmuxTestLayoutTwo   = `{"V":2,"L":{"t":"h","w":80,"h":24,"c":[{"t":"p","I":"%1","w":40,"h":24},{"t":"p","I":"%2","w":40,"h":24}]}}`
	tmuxTestLayoutThree = `{"V":2,"L":{"t":"h","w":120,"h":24,"c":[{"t":"p","I":"%1","w":40,"h":24},{"t":"p","I":"%3","w":40,"h":24},{"t":"p","I":"%2","w":40,"h":24}]}}`
)

func waitTmuxBinding(t *testing.T, application *App, tt interface{ Frame() }, serverID int64, name string, cond func(*tmuxBinding) bool, what string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		if binding := tmuxTestBinding(application, serverID, name); binding != nil && cond(binding) {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func TestTmuxBindingMirrorsLayoutOutputInputAndGestures(t *testing.T) {
	application, tt := unlockedApp(t)
	defer application.closeAllSessions()
	srv := tmuxTestServer(t, application)

	fake := newFakeTmuxServer(t, tmuxTestLayoutTwo)
	fake.alternate["%2"] = "1"
	fake.seeds["%1"] = "seed-one\nseed-two"
	useFakeTmuxServer(application, fake)
	defer fake.close()

	if !application.attachTmuxSession(srv, "work") {
		t.Fatal("attachTmuxSession returned false")
	}
	tt.Frame()
	waitTmuxBinding(t, application, tt, srv.ID, "work", func(binding *tmuxBinding) bool {
		tab := tmuxTestTab(application, binding)
		if tab == nil {
			return false
		}
		data := tab.dataPeek()
		if data == nil || len(data.Panes) != 2 {
			return false
		}
		s1 := tmuxTestPaneSession(application, binding, "%1")
		s2 := tmuxTestPaneSession(application, binding, "%2")
		return s1 != nil && s2 != nil && s1.ready.Peek() && s2.ready.Peek() && s1.term != nil && s2.term != nil
	}, "mirrored two-pane layout")

	binding := tmuxTestBinding(application, srv.ID, "work")
	tab := tmuxTestTab(application, binding)
	data := tab.dataPeek()
	if data.Layout == nil || data.Layout.axis != axisHorizontal || len(data.Layout.paneIDs()) != 2 {
		t.Fatalf("projected layout = %+v", data.Layout)
	}
	if got := data.Layout.paneIDs(); got[0] != "%1" || got[1] != "%2" {
		t.Fatalf("layout pane order = %v", got)
	}
	if len(application.sessions.Peek()) != 2 {
		t.Fatalf("sessions = %d, want 2", len(application.sessions.Peek()))
	}
	if !fake.hasCommand("display-message -p -t @1 '#{window_layout}'") {
		t.Fatalf("layout pull missing: %v", fake.commandsSnapshot())
	}
	if !fake.hasCommand("capture-pane -p -e -t %1 -S -500") {
		t.Fatalf("scrollback capture missing: %v", fake.commandsSnapshot())
	}
	if fake.hasCommand("capture-pane -p -e -t %2") {
		t.Fatalf("alternate-screen pane was captured: %v", fake.commandsSnapshot())
	}
	sess1 := tmuxTestPaneSession(application, binding, "%1")
	waitFor(t, tt, func() bool {
		return sess1.term != nil && strings.Contains(sess1.term.Text(), "seed-one")
	}, "seeded scrollback")

	// %output routes to the addressed pane only.
	fake.notify(`%output %1 LIVE-ONE\015\012`)
	waitFor(t, tt, func() bool {
		return strings.Contains(sess1.term.Text(), "LIVE-ONE")
	}, "pane output")
	sess2 := tmuxTestPaneSession(application, binding, "%2")
	if sess2 == nil || strings.Contains(sess2.term.Text(), "LIVE-ONE") {
		t.Fatalf("output leaked to other pane: %v", sess2)
	}

	// Typing goes to tmux as send-keys -H.
	sess1.term.Send([]byte("echo hi\r"))
	waitFor(t, tt, func() bool {
		return fake.hasCommand("send-keys -H -t %1 65 63 68 6F 20 68 69 0D")
	}, "send-keys hex input")

	// Pane viewports compose back into one client extent.
	binding.reportPaneSize("%1", 30, 20)
	binding.reportPaneSize("%2", 40, 25)
	waitFor(t, tt, func() bool {
		return fake.hasCommand("refresh-client -C 71x25")
	}, "composed client extent")

	// Split is a tmux command; the new pane appears only from %layout-change.
	application.workspaceSplitPane(tab.ID, "%1", axisHorizontal)
	waitFor(t, tt, func() bool {
		return fake.hasCommand(`split-window -t %1 -h -c "#{pane_current_path}"`)
	}, "tmux split command")
	fake.setLayout("@1", tmuxTestLayoutThree)
	fake.notify("%layout-change @1 " + tmuxTestLayoutThree)
	waitFor(t, tt, func() bool {
		tab := tmuxTestTab(application, binding)
		if tab == nil {
			return false
		}
		data := tab.dataPeek()
		if data == nil || len(data.Panes) != 3 {
			return false
		}
		s3 := tmuxTestPaneSession(application, binding, "%3")
		return s3 != nil && s3.ready.Peek()
	}, "split pane projection")

	// Closing a pane asks tmux to kill it; the layout event removes it.
	application.workspaceClosePane(tab.ID, "%3", false)
	waitFor(t, tt, func() bool {
		return fake.hasCommand("kill-pane -t %3")
	}, "kill-pane command")
	fake.setLayout("@1", tmuxTestLayoutTwo)
	fake.notify("%layout-change @1 " + tmuxTestLayoutTwo)
	waitFor(t, tt, func() bool {
		tab := tmuxTestTab(application, binding)
		if tab == nil || tab.dataPeek().Panes["%3"] != nil {
			return false
		}
		return application.sessionByID("tmux-"+binding.tabID+"-3") == nil
	}, "closed pane removal")

	// Focus events follow tmux and focus clicks tell tmux the active pane.
	fake.notify("%window-pane-changed @1 %2")
	waitFor(t, tt, func() bool {
		tab := tmuxTestTab(application, binding)
		return tab != nil && tab.focusedPaneID() == "%2"
	}, "tmux focus projection")
	application.workspaceFocusPane(tab.ID, "%1")
	waitFor(t, tt, func() bool {
		return fake.hasCommand("select-pane -t %1")
	}, "select-pane command")

	// Divider drag turns into resize-pane relative to the split region.
	binding.reportPaneSize("%1", 40, 24)
	binding.reportPaneSize("%2", 50, 24)
	splitID := tab.dataPeek().Layout.splitID
	if splitID == "" {
		t.Fatal("projected layout has no split id")
	}
	binding.applySplitRatio(splitID, 0.5)
	waitFor(t, tt, func() bool {
		return fake.hasCommand("resize-pane -t %1 -x 45")
	}, "resize-pane command")

	// A window change follows the newly active window's layout.
	const layoutWindow2 = `{"V":2,"L":{"t":"p","I":"%9","w":80,"h":24}}`
	fake.setLayout("@2", layoutWindow2)
	fake.setActiveWindow("@2", []string{"@1\t0\tmain\t0", "@2\t1\tbuild\t1"})
	fake.notify("%window-add @2")
	fake.notify("%session-window-changed $0 @2")
	waitFor(t, tt, func() bool {
		tab := tmuxTestTab(application, binding)
		if tab == nil {
			return false
		}
		data := tab.dataPeek()
		if data == nil || len(data.Panes) != 1 || data.Panes["%9"] == nil {
			return false
		}
		s9 := tmuxTestPaneSession(application, binding, "%9")
		return s9 != nil && s9.ready.Peek()
	}, "window switch projection")
	if application.sessionByID("tmux-"+binding.tabID+"-1") != nil {
		t.Fatal("old window pane session survived window switch")
	}
}

func TestTmuxBindingTransportLossKeepsTabAndReattaches(t *testing.T) {
	application, tt := unlockedApp(t)
	defer application.closeAllSessions()
	srv := tmuxTestServer(t, application)

	fake := newFakeTmuxServer(t, tmuxTestLayoutTwo)
	useFakeTmuxServer(application, fake)
	if !application.attachTmuxSession(srv, "work") {
		t.Fatal("attachTmuxSession returned false")
	}
	tt.Frame()
	waitTmuxBinding(t, application, tt, srv.ID, "work", func(binding *tmuxBinding) bool {
		tab := tmuxTestTab(application, binding)
		return tab != nil && tab.dataPeek() != nil && len(tab.dataPeek().Panes) == 2
	}, "initial layout")
	binding := tmuxTestBinding(application, srv.ID, "work")
	sess1 := tmuxTestPaneSession(application, binding, "%1")
	if sess1 == nil || sess1.term == nil {
		t.Fatal("pane session missing")
	}

	// Dropping the channel without %exit keeps the tab and scrollback; the
	// session is still running on the host.
	fake.closeServer()
	waitFor(t, tt, func() bool {
		return binding.isTransportLost() && strings.Contains(sess1.term.Text(), "still running on the host")
	}, "transport loss marker")
	tab := tmuxTestTab(application, binding)
	if tab == nil || len(tab.dataPeek().Panes) != 2 {
		t.Fatalf("transport loss removed panes: %+v", tab)
	}

	// Reattaching reuses the same tab and pane emulators.
	fake2 := newFakeTmuxServer(t, tmuxTestLayoutTwo)
	defer fake2.close()
	useFakeTmuxServer(application, fake2)
	if !application.attachTmuxSession(srv, "work") {
		t.Fatal("reattach returned false")
	}
	tt.Frame()
	waitFor(t, tt, func() bool {
		return !binding.isTransportLost() && binding.currentControl() != nil
	}, "reattached control client")
	if got := tmuxTestPaneSession(application, binding, "%1"); got != sess1 {
		t.Fatalf("reattach replaced pane session: got %p want %p", got, sess1)
	}
	if len(application.sessions.Peek()) != 2 {
		t.Fatalf("reattach changed session count: %d", len(application.sessions.Peek()))
	}
}

func TestTmuxBindingExitRemovesTab(t *testing.T) {
	application, tt := unlockedApp(t)
	defer application.closeAllSessions()
	srv := tmuxTestServer(t, application)

	fake := newFakeTmuxServer(t, tmuxTestLayoutTwo)
	useFakeTmuxServer(application, fake)
	defer fake.close()
	if !application.attachTmuxSession(srv, "work") {
		t.Fatal("attachTmuxSession returned false")
	}
	tt.Frame()
	waitTmuxBinding(t, application, tt, srv.ID, "work", func(binding *tmuxBinding) bool {
		tab := tmuxTestTab(application, binding)
		return tab != nil && tab.dataPeek() != nil && len(tab.dataPeek().Panes) == 2
	}, "initial layout")
	binding := tmuxTestBinding(application, srv.ID, "work")
	tabID := binding.tabID

	fake.notify("%exit session finished")
	waitFor(t, tt, func() bool {
		return tmuxTestBinding(application, srv.ID, "work") == nil &&
			application.workspaceTabByID(tabID) == nil &&
			len(application.sessions.Peek()) == 0
	}, "tmux exit tab removal")
}

func TestTmuxBindingCloseTabDetachesOrKills(t *testing.T) {
	application, tt := unlockedApp(t)
	defer application.closeAllSessions()
	srv := tmuxTestServer(t, application)
	fake := newFakeTmuxServer(t, tmuxTestLayoutTwo)
	useFakeTmuxServer(application, fake)
	defer fake.close()
	if !application.attachTmuxSession(srv, "work") {
		t.Fatal("attachTmuxSession returned false")
	}
	tt.Frame()
	waitTmuxBinding(t, application, tt, srv.ID, "work", func(binding *tmuxBinding) bool {
		tab := tmuxTestTab(application, binding)
		return tab != nil && tab.dataPeek() != nil && len(tab.dataPeek().Panes) == 2
	}, "initial layout")
	binding := tmuxTestBinding(application, srv.ID, "work")
	application.workspaceCloseTab(binding.tabID, false)
	tt.Frame()
	waitFor(t, tt, func() bool {
		return fake.hasCommand("detach-client") && tmuxTestTab(application, binding) == nil
	}, "detach on close")

	// With detach-on-close off, closing asks tmux to kill the session.
	if err := application.prefs.SetBoolean(settings.KeyTmuxDetachOnClose, false); err != nil {
		t.Fatal(err)
	}
	fake2 := newFakeTmuxServer(t, tmuxTestLayoutTwo)
	useFakeTmuxServer(application, fake2)
	defer fake2.close()
	if !application.attachTmuxSession(srv, "killme") {
		t.Fatal("attach second session returned false")
	}
	tt.Frame()
	waitTmuxBinding(t, application, tt, srv.ID, "killme", func(binding *tmuxBinding) bool {
		tab := tmuxTestTab(application, binding)
		return tab != nil && tab.dataPeek() != nil && len(tab.dataPeek().Panes) == 2
	}, "second layout")
	second := tmuxTestBinding(application, srv.ID, "killme")
	application.workspaceCloseTab(second.tabID, false)
	tt.Frame()
	waitFor(t, tt, func() bool {
		return fake2.hasCommand("kill-session -t 'killme'") && tmuxTestTab(application, second) == nil
	}, "kill on close")
}

func TestTmuxBindingRestoresIntoExistingTab(t *testing.T) {
	application, tt := unlockedApp(t)
	defer application.closeAllSessions()
	srv := tmuxTestServer(t, application)
	fake := newFakeTmuxServer(t, tmuxTestLayoutTwo)
	useFakeTmuxServer(application, fake)
	defer fake.close()

	// A saved workspace tab whose panes were two mirrored tmux panes.
	twoPane := layoutSplit("split-0", axisHorizontal, 0.5, layoutLeaf("%1"), layoutLeaf("%2"))
	tabID := "tmux-saved"
	serverID := srv.ID
	payload, err := json.Marshal(workspaceSnapshot{
		Version:       2,
		SelectedTabID: tabID,
		Tabs: []workspaceTabSnapshot{
			dashboardTabSnapshot(),
			{
				ID:            tabID,
				Layout:        layoutToJSON(twoPane),
				FocusedPaneID: "%1",
				Panes: map[string]*workspaceContentSnapshot{
					"%1": {ID: "%1", Kind: string(contentTerminal), ServerID: &serverID, Tmux: "restored"},
					"%2": {ID: "%2", Kind: string(contentTerminal), ServerID: &serverID, Tmux: "restored"},
				},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := application.store.SaveWorkspaceSnapshot(application.ctx, string(payload)); err != nil {
		t.Fatal(err)
	}
	if !application.restoreWorkspace() {
		t.Fatal("restoreWorkspace returned false")
	}
	tt.Frame()
	waitFor(t, tt, func() bool {
		binding := application.tmuxBindingForSession(srv.ID, "restored")
		if binding == nil {
			return false
		}
		tab := application.workspaceTabByID(tabID)
		if tab == nil || tab.dataPeek() == nil || len(tab.dataPeek().Panes) != 2 {
			return false
		}
		s1 := tmuxTestPaneSession(application, binding, "%1")
		s2 := tmuxTestPaneSession(application, binding, "%2")
		return s1 != nil && s2 != nil && s1.ready.Peek() && s2.ready.Peek()
	}, "restored tmux binding")
	binding := application.tmuxBindingForSession(srv.ID, "restored")
	if binding.tabID != tabID {
		t.Fatalf("restored binding tab = %q, want %q", binding.tabID, tabID)
	}
	if names := application.tmuxOpenSessionNames(srv.ID); len(names) != 1 || names[0] != "restored" {
		t.Fatalf("open tmux names = %v", names)
	}
}

func TestTmuxBindingPreservesExtraNonTmuxPane(t *testing.T) {
	application, tt := unlockedApp(t)
	defer application.closeAllSessions()
	srv := tmuxTestServer(t, application)
	fake := newFakeTmuxServer(t, tmuxTestLayoutTwo)
	useFakeTmuxServer(application, fake)
	defer fake.close()
	if !application.attachTmuxSession(srv, "work") {
		t.Fatal("attachTmuxSession returned false")
	}
	tt.Frame()
	waitTmuxBinding(t, application, tt, srv.ID, "work", func(binding *tmuxBinding) bool {
		tab := tmuxTestTab(application, binding)
		return tab != nil && tab.dataPeek() != nil && len(tab.dataPeek().Panes) == 2
	}, "initial layout")
	binding := tmuxTestBinding(application, srv.ID, "work")
	tab := tmuxTestTab(application, binding)

	// Add a non-tmux pane beside the mirrored window, as a restored layout or
	// launcher pick can.
	extraID := "extra-settings"
	extra := &workspaceContent{Kind: contentSettings}
	data := tab.dataPeek()
	next := data.clone()
	next.Panes[extraID] = &workspacePane{ID: extraID, Content: extra}
	next.Layout = attachBeside(data.Layout, layoutLeaf(extraID), "tmux-extras-work", 0.65)
	tab.data.Set(next)
	tab.focused.Set(extraID)
	application.finishWorkspaceMutation(true)

	// A tmux layout change must keep the extra pane and its content.
	fake.notify("%layout-change @1 " + tmuxTestLayoutTwo)
	tt.Frame()
	waitFor(t, tt, func() bool {
		current := tab.dataPeek()
		if current == nil || len(current.Panes) != 3 {
			return false
		}
		pane := current.Panes[extraID]
		return pane != nil && pane.Content == extra && current.Layout.containsPane(extraID) &&
			current.Layout.containsPane("%1") && current.Layout.containsPane("%2")
	}, "extra pane preserved across tmux layout")
	if got := tab.focusedPaneID(); got != extraID {
		t.Fatalf("extra pane focus = %q, want %q", got, extraID)
	}
}
