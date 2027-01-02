package app

import (
	"context"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
	"time"

	"maidkit/internal/maidcafe"
	"maidkit/internal/model"
	"maidkit/internal/settings"
	"maidkit/internal/sshx"

	"github.com/google/uuid"

	"src.solsynth.dev/islandui/iuf/blueprints/iui"
	"src.solsynth.dev/islandui/iuf/plugins/terminal"
	s "src.solsynth.dev/islandui/iuf/style"
	"src.solsynth.dev/islandui/iuf/ui"
)

// session is one mounted terminal: a local shell or an SSH shell.
type session struct {
	ID         string
	title      *ui.Signal[string]
	ServerID   *int64
	ServerName string
	Local      bool

	status       *ui.Signal[string] // connecting | connected | closed | failed
	detail       *ui.Signal[string]
	ready        *ui.Signal[bool]
	findOpen     *ui.Signal[bool]
	findQuery    *ui.Signal[string]
	searchStatus *ui.Signal[terminal.SearchStatus]

	term        *terminal.Terminal
	conn        *sshx.Conn
	shell       *sshx.Shell
	serial      io.ReadWriteCloser
	daemonConn  *maidcafe.TerminalConn
	credPwd     string       // account password, for sudo autofill
	tmuxName    string       // tmux session backing this SSH terminal, when enabled
	tmuxBinding *tmuxBinding // control-mode mirror owning this pane, if any
	tmuxPaneID  string       // tmux pane id (%N) for a mirrored pane
	dir         string       // working directory the shell reported (OSC 7)

	// restoreDir and restoreHistory seed a terminal restored from a saved
	// workspace snapshot: the first command it runs and the scrollback drawn
	// above its first prompt. Runtime only; never serialized on the session.
	restoreDir     string
	restoreHistory string

	// view is the terminal plugin's live element, kept so returning to a
	// kept-alive tab can give its terminal the keyboard again.
	view ui.Element
}

func newSession(id, title string) *session {
	return &session{
		ID:           id,
		title:        ui.NewSignal(title),
		status:       ui.NewSignal("connecting"),
		detail:       ui.NewSignal("Connecting…"),
		ready:        ui.NewSignal(false),
		findOpen:     ui.NewSignal(false),
		findQuery:    ui.NewSignal(""),
		searchStatus: ui.NewSignal(terminal.SearchStatus{}),
	}
}

func sessionsEqual(a, b []*session) bool {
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

// withPaneTarget runs fn with the next opened terminal mounting into the
// named pane instead of opening a workspace tab of its own.
func (a *App) withPaneTarget(target *paneRef, fn func()) {
	prev := a.paneTarget
	a.paneTarget = target
	defer func() { a.paneTarget = prev }()
	fn()
}

func (a *App) addSession(sess *session) {
	next := append(slices.Clone(a.sessions.Peek()), sess)
	a.sessions.Set(next)
	a.activeSession.Set(sess.ID)
	target := a.paneTarget
	a.paneTarget = nil
	content := terminalContentForSession(sess)
	mounted := false
	if target != nil {
		if tab := a.workspaceTabByID(target.TabID); tab != nil {
			if data := tab.dataPeek(); data != nil && data.Panes[target.PaneID] != nil {
				nextData := data.clone()
				nextData.Panes[target.PaneID] = &workspacePane{ID: target.PaneID, Content: content}
				tab.data.Set(nextData)
				tab.focused.Set(target.PaneID)
				a.workspaceSelected.Set(tab.ID)
				mounted = true
			}
		}
	}
	if !mounted {
		tabID := "tab-" + sess.ID
		if a.workspaceTabByID(tabID) != nil {
			tabID = "tab-" + uuid.NewString()[:8]
		}
		tab := newWorkspaceTab(tabID, "main", content)
		tabs := append(slices.Clone(a.workspaceTabs.Peek()), tab)
		a.workspaceTabs.Set(tabs)
		a.workspaceSelected.Set(tab.ID)
	}
	a.syncWorkspaceLegacy()
	a.activeSession.Set(sess.ID)
	a.setPageKey("terminal")
	a.saveWorkspace()
	a.refreshRestoreOffer()
}

func (a *App) sessionByID(id string) *session {
	for _, sess := range a.sessions.Peek() {
		if sess.ID == id {
			return sess
		}
	}
	return nil
}

func (a *App) closeSession(id string) {
	sessions := a.sessions.Peek()
	idx := -1
	for i, sess := range sessions {
		if sess.ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		return
	}
	sess := sessions[idx]
	if sess.tmuxBinding != nil && !sess.tmuxBinding.isDestroyed() {
		a.requestCloseTmuxPane(sess.tmuxBinding, sess.tmuxPaneID, false)
		return
	}
	if sess.tmuxName != "" && !a.prefs.Snapshot().TmuxDetachOnClose && sess.conn != nil {
		killCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_, _ = sess.conn.Run(killCtx, "tmux kill-session -t "+sess.tmuxName)
		cancel()
	}
	if sess.term != nil {
		_ = sess.term.Close()
	}
	if sess.shell != nil {
		_ = sess.shell.Close()
	}
	if sess.serial != nil {
		_ = sess.serial.Close()
	}
	if sess.daemonConn != nil {
		_ = sess.daemonConn.Close()
	}
	if sess.conn != nil {
		_ = sess.conn.Close()
	}
	next := append(slices.Clone(sessions[:idx]), sessions[idx+1:]...)
	a.sessions.Set(next)
	wasActive := a.activeSession.Peek() == id
	if wasActive {
		switch {
		case len(next) == 0:
			a.activeSession.Set("")
		case idx < len(next):
			a.activeSession.Set(next[idx].ID)
		default:
			a.activeSession.Set(next[len(next)-1].ID)
		}
	}
	a.removeSessionPanes(id)
	a.syncWorkspaceLegacy()
	a.saveWorkspace()
	a.refreshRestoreOffer()
}

func (a *App) closeAllSessions() {
	a.shutdownAllTmuxBindings()
	for _, sess := range a.sessions.Peek() {
		if sess.term != nil {
			_ = sess.term.Close()
		}
		if sess.shell != nil {
			_ = sess.shell.Close()
		}
		if sess.serial != nil {
			_ = sess.serial.Close()
		}
		if sess.daemonConn != nil {
			_ = sess.daemonConn.Close()
		}
		if sess.conn != nil {
			_ = sess.conn.Close()
		}
	}
	a.sessions.Set(nil)
	a.activeSession.Set("")
	a.removeAllTerminalPanes()
	a.syncWorkspaceLegacy()
	a.refreshRestoreOffer()
}

// openLocalTerminal opens a local shell tab.
func (a *App) openLocalTerminal() {
	a.openLocalTerminalWith("", "")
}

// openLocalTerminalWith opens a local shell tab seeded with a restored working
// directory and scrollback from a saved workspace snapshot.
func (a *App) openLocalTerminalWith(dir, history string) {
	sess := newSession(a.newSessionID(), "Local shell")
	sess.Local = true
	sess.ServerName = "Local"
	sess.restoreDir = dir
	sess.restoreHistory = history
	a.addSession(sess)
	a.startLocal(sess)
}

func (a *App) startLocal(sess *session) {
	opts := a.terminalOptions(sess, nil)
	opts.ShellIntegration = true
	if dir := strings.TrimSpace(sess.restoreDir); dir != "" {
		opts.Dir = dir
	}
	term, err := terminal.New(opts)
	if err != nil {
		a.failSession(sess, err)
		return
	}
	a.finishSessionSetup(sess, term, nil, nil)
	a.applyRestoreSeed(sess, term)
}

// applyRestoreSeed replays a restored terminal's saved scrollback above the
// fresh screen, then forgets it so a later reconnect does not double it. A
// tmux terminal keeps its own scrollback on the host and skips this.
func (a *App) applyRestoreSeed(sess *session, term *terminal.Terminal) {
	if sess == nil || term == nil || sess.restoreHistory == "" || sess.tmuxName != "" {
		return
	}
	_, _ = term.PrependHistory([]byte(sess.restoreHistory))
	sess.restoreHistory = ""
}

// currentDir returns the terminal's working directory, preferring the live
// terminal's OSC 7 report over the last callback.
func (sess *session) currentDir() string {
	if sess == nil {
		return ""
	}
	if sess.term != nil {
		if dir := sess.term.Dir(); dir != "" {
			return dir
		}
	}
	return sess.dir
}

// maxRestoredHistoryBytes bounds the scrollback one terminal contributes to a
// workspace snapshot, keeping the saved payload small.
const maxRestoredHistoryBytes = 256 * 1024

// captureHistory returns the terminal's scrollback as VT sequences for a
// workspace snapshot. tmux sessions persist their own scrollback on the host.
func (sess *session) captureHistory() string {
	if sess == nil || sess.term == nil || sess.tmuxName != "" {
		return ""
	}
	h := sess.term.History()
	if len(h) == 0 {
		return ""
	}
	if len(h) > maxRestoredHistoryBytes {
		h = h[len(h)-maxRestoredHistoryBytes:]
	}
	return string(h)
}

// connectServer opens a terminal tab and dials the server off the main thread.
func (a *App) connectServer(server model.Server) {
	a.connectServerWithTmux(server, "")
}

// connectServerWithTmux opens a server terminal, mirroring the named tmux
// session through control mode when one is active (or when tmux is enabled for
// a new SSH terminal). A failed control attach falls back to the plain shell.
func (a *App) connectServerWithTmux(server model.Server, tmuxName string) {
	if server.ConnectionType == model.ConnectionSerial {
		a.connectSerial(server)
		return
	}
	tmuxName = strings.TrimSpace(tmuxName)
	if server.ConnectionType == model.ConnectionMaidCafe {
		if tmuxName != "" {
			fallback := func(error) { a.connectMaidCafeTmux(server, tmuxName) }
			a.openTmuxSession(server, tmuxName, nil, fallback)
			return
		}
		a.connectMaidCafeTerminal(server)
		return
	}
	cfg := a.prefs.Snapshot()
	if tmuxName != "" || cfg.TmuxEnabled {
		name := tmuxName
		if name == "" {
			name = tmuxSessionName(server.ID, a.newSessionID())
		}
		fallback := func(error) { a.connectPlainSSHTerminal(server, name) }
		a.openTmuxSession(server, name, nil, fallback)
		return
	}
	a.connectPlainSSHTerminal(server, "")
}

// connectPlainSSHTerminal opens a plain SSH terminal, or the legacy tmux
// attach command when a tmux name is present (the fallback path for hosts
// where control mode could not be established).
func (a *App) connectPlainSSHTerminal(server model.Server, tmuxName string) {
	a.closeFindForServer(server.ID)
	sess := newSession(a.newSessionID(), server.Name)
	id := server.ID
	sess.ServerID = &id
	sess.ServerName = server.Name
	cfg := a.prefs.Snapshot()
	if tmuxName == "" && cfg.TmuxEnabled && server.ConnectionType == model.ConnectionSSH {
		tmuxName = tmuxSessionName(server.ID, sess.ID)
	}
	if tmuxName != "" {
		sess.tmuxName = tmuxName
	}
	a.addSession(sess)

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		conn, err := a.dialer().connect(ctx, server)
		if err != nil {
			a.post(func() {
				a.failSession(sess, err)
				_, _ = a.store.AddHistory(a.ctx, model.HistoryEntry{
					Kind: model.HistoryConnection, ServerID: &server.ID,
					ServerName: server.Name, Title: "Connection failed",
					Detail: err.Error(), Success: false,
				})
				a.post(func() { a.refreshHistory() })
			})
			return
		}
		env := map[string]string{
			"COLORTERM": "truecolor",
		}
		for k, v := range server.Environment {
			env[k] = v
		}
		var shell *sshx.Shell
		if sess.tmuxName != "" {
			shell, err = conn.OpenShellCommand(ctx, 120, 36, env,
				tmuxAttachCommand(sess.tmuxName, cfg.TmuxMouse))
		} else {
			shell, err = conn.OpenShell(ctx, 120, 36, env)
		}
		if err != nil {
			conn.Close()
			a.post(func() {
				a.failSession(sess, err)
				_, _ = a.store.AddHistory(a.ctx, model.HistoryEntry{
					Kind: model.HistoryConnection, ServerID: &server.ID,
					ServerName: server.Name, Title: "Connection failed",
					Detail: err.Error(), Success: false,
				})
				a.post(func() { a.refreshHistory() })
			})
			return
		}
		cred, _ := a.store.CredentialForServer(a.ctx, server)
		password := ""
		if cred.Type == model.CredentialPassword && cred.Password != nil {
			password = *cred.Password
		}
		brandCommand := ""
		if a.prefs.Snapshot().BrandingEnvironment && sess.tmuxName == "" {
			probeCtx, probeCancel := context.WithTimeout(ctx, 2*time.Second)
			probeOut, _ := conn.Run(probeCtx, remoteShellProbe)
			probeCancel()
			brandCommand = terminalBrandingCommand(parseRemoteShellProbe(probeOut))
		}
		a.post(func() {
			if a.sessionByID(sess.ID) == nil {
				// Closed while connecting.
				shell.Close()
				conn.Close()
				return
			}
			sess.credPwd = password
			opts := a.terminalOptions(sess, shell)
			term, err := terminal.New(opts)
			if err != nil {
				shell.Close()
				conn.Close()
				a.failSession(sess, err)
				return
			}
			a.finishSessionSetup(sess, term, shell, conn)
			a.applyRestoreSeed(sess, term)
			a.writeSessionStartup(sess, server, brandCommand)
			if dir := strings.TrimSpace(sess.restoreDir); dir != "" && sess.tmuxName == "" {
				_, _ = shell.Write([]byte("cd " + shellSingleQuote(dir) + "\n"))
			}
			_ = a.store.MarkConnected(a.ctx, server.ID)
			_, _ = a.store.AddHistory(a.ctx, model.HistoryEntry{
				Kind: model.HistoryConnection, ServerID: &server.ID,
				ServerName: server.Name, Title: "Connected",
				Detail: server.AddressLabel(false), Success: true,
			})
			a.post(func() { a.refreshHistory() })
		})
	}()
}

func (a *App) closeFindForServer(id int64) {}

// connectSerial opens a serial console terminal for a serial server row.
func (a *App) connectSerial(server model.Server) {
	sess := newSession(a.newSessionID(), server.Name)
	id := server.ID
	sess.ServerID = &id
	sess.ServerName = server.Name
	a.addSession(sess)
	cfg := model.DefaultSerialConfig()
	if server.Serial != nil {
		cfg = *server.Serial
	}
	go func() {
		opener := a.serialOpener
		if opener == nil {
			a.post(func() { a.failSession(sess, fmt.Errorf("serial support is unavailable")) })
			return
		}
		port, err := opener(cfg)
		if err != nil {
			a.post(func() { a.failSession(sess, err) })
			return
		}
		a.post(func() {
			if a.sessionByID(sess.ID) == nil {
				_ = port.Close()
				return
			}
			sess.serial = port
			opts := a.terminalOptions(sess, port)
			term, err := terminal.New(opts)
			if err != nil {
				_ = port.Close()
				a.failSession(sess, err)
				return
			}
			a.finishSessionSetup(sess, term, nil, nil)
			a.applyRestoreSeed(sess, term)
			_ = a.store.MarkConnected(a.ctx, server.ID)
			_, _ = a.store.AddHistory(a.ctx, model.HistoryEntry{
				Kind: model.HistoryConnection, ServerID: &server.ID,
				ServerName: server.Name, Title: "Connected",
				Detail: cfg.Device, Success: true,
			})
			a.post(func() { a.refreshHistory() })
		})
	}()
}

func (a *App) finishSessionSetup(sess *session, term *terminal.Terminal, shell *sshx.Shell, conn *sshx.Conn) {
	sess.term = term
	sess.shell = shell
	sess.conn = conn
	sess.status.Set("connected")
	sess.detail.Set("")
	sess.ready.Set(true)
	sess.findOpen.Set(false)
	a.applyTerminalTheme(sess)
}

func (a *App) failSession(sess *session, err error) {
	sess.status.Set("failed")
	sess.detail.Set(err.Error())
	sess.ready.Set(false)
}

func (a *App) refreshHistory() {
	if a.store == nil {
		return
	}
	if history, err := a.store.ListHistory(a.ctx, "", 200); err == nil {
		a.history.Set(history)
	}
	if commands, err := a.store.ListCommands(a.ctx, nil, 200); err == nil {
		a.commands.Set(commands)
	}
	if imports, err := a.store.Vault().ImportHistory(a.ctx); err == nil {
		a.imports.Set(imports)
	}
}

// terminalOptions builds IUF terminal options from settings and callbacks.
func (a *App) terminalOptions(sess *session, conn io.ReadWriteCloser) terminal.Options {
	cfg := a.prefs.Snapshot()
	opts := terminal.Options{
		Scrollback: 10 * 1024 * 1024,
		NoBlink:    !cfg.CursorAnimationEnabled,
		Padding:    terminal.Padding{X: 14, Y: 10},
		Font: terminal.Font{
			Family: cfg.TerminalFontFamily,
			Size:   13,
		},
		Theme:     themeFromSettings(a.terminalSchemeFor(cfg, false)),
		DarkTheme: themeFromSettings(a.terminalSchemeFor(cfg, true)),
		Keybinds:  a.terminalKeybinds(cfg),
		OnTitle: func(title string) {
			title = strings.TrimSpace(title)
			if title == "" {
				return
			}
			a.post(func() {
				if sess.title.Peek() == title {
					return
				}
				sess.title.Set(title)
			})
		},
		OnExit: func(code int) {
			a.post(func() {
				if sess.status.Peek() == "failed" {
					return
				}
				sess.status.Set("closed")
				if code == 0 {
					sess.detail.Set("Session ended")
				} else {
					sess.detail.Set(fmt.Sprintf("Exited with code %d", code))
				}
			})
		},
		OnBell: func() {},
		OnDirChange: func(dir string) {
			sess.dir = dir
		},
		OnSearch: func(st terminal.SearchStatus) {
			sess.searchStatus.Set(st)
		},
		// OnCommand runs on the main thread, as the key is handled.
		OnCommand: func(command string) {
			command = strings.TrimSpace(command)
			if a.store == nil || command == "" || !a.unlocked.Peek() {
				return
			}
			if err := a.store.AddCommand(a.ctx, sess.ServerID, command); err != nil {
				return
			}
			if commands, err := a.store.ListCommands(a.ctx, nil, 200); err == nil {
				a.commands.Set(commands)
			}
		},
	}
	if conn != nil {
		opts.Conn = conn
	}
	if cfg.CursorAnimationEnabled {
		opts.CursorPainter = terminal.GlideCursor(90 * time.Millisecond)
	}
	if cfg.SelectToCopy {
		opts.CopyOnSelect = terminal.CopyOnSelectClipboard
	}
	if cfg.KeywordHighlight {
		opts.Highlights = keywordHighlights()
	}
	opts.OnKey = func(mods ui.Modifiers, key ui.Key) bool {
		a.focusPaneOfSession(sess.ID)
		if a.workspaceShortcutChord(mods, key) {
			return true
		}
		if cfg.SudoAutofill && sess.credPwd != "" && key == ui.KeyEnter && mods == 0 {
			if term := sess.term; term != nil && sudoPromptArmed(term.Text()) {
				term.Send([]byte(sess.credPwd + "\r"))
				return true
			}
		}
		return false
	}
	return opts
}

// terminalKeybinds moves copy/paste/select-all to Ctrl+Shift chords when the
// shortcut mode asks for it.
func (a *App) terminalKeybinds(cfg settings.Settings) []terminal.Keybind {
	var binds []terminal.Keybind
	if cfg.ShortcutMode == settings.ShortcutShifted {
		shift := ui.Ctrl | ui.Shift
		binds = append(binds,
			terminal.Keybind{Mods: shift, Key: ui.KeyC, Action: terminal.ActionCopy},
			terminal.Keybind{Mods: shift, Key: ui.KeyV, Action: terminal.ActionPaste},
			terminal.Keybind{Mods: shift, Key: ui.KeyA, Action: terminal.ActionSelectAll},
		)
	}
	if !cfg.ShiftInsertPaste {
		binds = append(binds, terminal.Keybind{Mods: ui.Shift, Key: ui.KeyInsert, Action: terminal.ActionNone})
	}
	return binds
}

// applyTerminalTheme pushes the current palette to a live terminal.
func (a *App) applyTerminalTheme(sess *session) {
	if sess.term == nil {
		return
	}
	cfg := a.prefs.Snapshot()
	sess.term.SetTheme(themeFromSettings(a.terminalSchemeFor(cfg, false)), themeFromSettings(a.terminalSchemeFor(cfg, true)))
	if cfg.KeywordHighlight {
		sess.term.SetHighlights(keywordHighlights())
	} else {
		sess.term.SetHighlights(nil)
	}
	sess.term.SetCopyOnSelect(func() terminal.CopyOnSelect {
		if cfg.SelectToCopy {
			return terminal.CopyOnSelectClipboard
		}
		return terminal.CopyOnSelectNone
	}())
	sess.term.SetFont(terminal.Font{Family: cfg.TerminalFontFamily, Size: 13})
	sess.term.SetKeybinds(a.terminalKeybinds(cfg))
	if cfg.CursorAnimationEnabled {
		sess.term.SetCursorPainter(terminal.GlideCursor(90 * time.Millisecond))
	} else {
		sess.term.SetCursorPainter(nil)
	}
}

// themeFromSettings converts a stored ARGB scheme to a terminal.Theme.
func themeFromSettings(sc settings.TerminalColorScheme) *terminal.Theme {
	t := &terminal.Theme{
		Foreground: argb(sc.Foreground),
		Background: argb(sc.Background),
		Cursor:     argb(sc.Cursor),
		Selection:  argb(sc.Selection),
	}
	for i := 0; i < 16; i++ {
		t.Palette[i] = argb(sc.ANSI[i])
	}
	return t
}

func argb(v uint32) s.Color {
	a := uint8(v >> 24)
	r := uint8(v >> 16)
	g := uint8(v >> 8)
	b := uint8(v)
	if a == 0xFF {
		return s.RGB(r, g, b)
	}
	return s.RGBA(r, g, b, float32(a)/255)
}

// keywordRules mirrors Flutter's terminal_keyword_highlight.dart: MobaXterm
// style word-anchored tints for errors, warnings, successes, URLs and IPs.
var keywordRules = []struct {
	pattern *regexp.Regexp
	color   uint32
}{
	{regexp.MustCompile(`(?i)\b(error|failed?|failure|denied|refused|invalid|corrupt|permission denied|segment fault|does not exist|bad|wrong)\b`), 0x44FF5252},
	{regexp.MustCompile(`(?i)\b(warn|warning|cannot|unexpected|timeout|out of memory|low disk|discarded|not found)\b`), 0x44FFD740},
	{regexp.MustCompile(`(?i)\b(success|succeeded|ok|pass|accepted|connected|enabled)\b`), 0x4425C26E},
	{regexp.MustCompile(`(?i)\bhttps?://[^\s<>)\]}]+`), 0x444DFFFF},
	{regexp.MustCompile(`(?i)\b(?:(?:25[0-5]|2[0-4]\d|1?\d?\d)\.){3}(?:25[0-5]|2[0-4]\d|1?\d?\d)\b|\b(?:[A-Fa-f0-9]{1,4}:){2,7}[A-Fa-f0-9]{1,4}\b`), 0x44E040FB},
}

func keywordHighlights() []terminal.HighlightRule {
	rules := make([]terminal.HighlightRule, 0, len(keywordRules))
	for _, rule := range keywordRules {
		rules = append(rules, terminal.HighlightRule{Pattern: rule.pattern, Color: argb(rule.color)})
	}
	return rules
}

// sudoPromptArmed reports whether the terminal's visible text ends in a
// password prompt for sudo.
func sudoPromptArmed(text string) bool {
	lines := strings.Split(text, "\n")
	if len(lines) == 0 {
		return false
	}
	last := strings.TrimRight(lines[len(lines)-1], " \t")
	if i := strings.LastIndex(last, "\r"); i >= 0 {
		last = last[i+1:]
	}
	last = strings.TrimSpace(last)
	if !strings.HasSuffix(last, ":") && !strings.HasSuffix(last, "：") {
		return false
	}
	if last == "" || strings.Contains(last, "sudo …") {
		return false
	}
	lower := strings.ToLower(last)
	return strings.Contains(lower, "password for") || strings.Contains(lower, "sudo: authenticate") ||
		strings.Contains(last, "的密码") || strings.Contains(last, "密码") || strings.Contains(last, "密碼")
}

func (a *App) bumpSessions() {
	// Re-set the slice to wake rows reading titles while keeping identities.
	list := a.sessions.Peek()
	a.sessions.Set(slices.Clone(list))
}

// setSessionFind toggles the find bar for the active session.
func (a *App) setSessionFind(id string, open bool) {
	sess := a.sessionByID(id)
	if sess == nil {
		return
	}
	sess.findOpen.Set(open)
	if !open {
		sess.findQuery.Set("")
		if sess.term != nil {
			sess.term.EndSearch()
		}
		sess.searchStatus.Set(terminal.SearchStatus{})
	}
}

func (a *App) runSessionSearch(sess *session) {
	if sess == nil || sess.term == nil {
		return
	}
	sess.term.Search(sess.findQuery.Peek())
}

func (a *App) nextSessionSearch(sess *session, back bool) {
	if sess == nil || sess.term == nil {
		return
	}
	if back {
		sess.term.SearchPrevious()
	} else {
		sess.term.SearchNext()
	}
}

// openServerCommandTerminal opens a terminal tab that runs one command on srv
// through its SSH connection instead of an interactive login shell. It is the
// shared entry point for container exec/attach and other server commands that
// need a real PTY; the command runs under the remote login shell, so callers
// compose any sudo elevation into the script itself.
func (a *App) openServerCommandTerminal(srv model.Server, title, command string) {
	command = strings.TrimSpace(command)
	if command == "" {
		return
	}
	if srv.ConnectionType != model.ConnectionSSH {
		a.notify(iui.ToneDanger, "A terminal session needs an SSH connection.")
		return
	}
	if strings.TrimSpace(title) == "" {
		title = srv.Name
	}
	sess := newSession(a.newSessionID(), title)
	id := srv.ID
	sess.ServerID = &id
	sess.ServerName = srv.Name
	a.addSession(sess)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		conn, err := a.dialer().connect(ctx, srv)
		if err != nil {
			a.post(func() { a.failSession(sess, err) })
			return
		}
		env := map[string]string{"COLORTERM": "truecolor"}
		for k, v := range srv.Environment {
			env[k] = v
		}
		shell, err := conn.OpenShellCommand(ctx, 120, 36, env, command)
		if err != nil {
			conn.Close()
			a.post(func() { a.failSession(sess, err) })
			return
		}
		password := ""
		if a.store != nil {
			if cred, err := a.store.CredentialForServer(a.ctx, srv); err == nil &&
				cred.Type == model.CredentialPassword && cred.Password != nil {
				password = *cred.Password
			}
		}
		a.post(func() {
			if a.sessionByID(sess.ID) == nil {
				_ = shell.Close()
				_ = conn.Close()
				return
			}
			sess.credPwd = password
			opts := a.terminalOptions(sess, shell)
			term, err := terminal.New(opts)
			if err != nil {
				_ = shell.Close()
				_ = conn.Close()
				a.failSession(sess, err)
				return
			}
			a.finishSessionSetup(sess, term, shell, conn)
		})
	}()
}
