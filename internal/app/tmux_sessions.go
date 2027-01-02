package app

import (
	"context"
	"fmt"
	"strings"
	"time"

	"maidkit/internal/maidcafe"
	"maidkit/internal/model"
	"maidkit/internal/sshx"

	"src.solsynth.dev/islandui/iuf/plugins/terminal"
)

// --- session listing and choice, mirroring lib/servers/tmux_sessions.dart ---
// tmuxUnsafeFold folds characters tmux session names reject into dashes.
func tmuxUnsafeFold(name string) string {
	var b strings.Builder
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_', r == '-':
			b.WriteRune(r)
		default:
			b.WriteByte('-')
		}
	}
	return b.String()
}

// defaultTmuxSessionName folds a server's name into the alphabet tmux accepts
// ([A-Za-z0-9_-]), bounded like Flutter's version. A name that folds away
// entirely falls back to the server id, which is always a valid body.
func defaultTmuxSessionName(server model.Server) string {
	folded := tmuxUnsafeFold(server.Name)
	folded = strings.TrimLeft(folded, "-_")
	folded = strings.TrimRight(folded, "-_")
	if len(folded) > 32 {
		folded = folded[:32]
	}
	folded = strings.Trim(folded, "-")
	if folded == "" {
		return fmt.Sprintf("maidkit-%d", server.ID)
	}
	return "maidkit-" + folded
}

// tmuxSessionCandidateNames lists the sessions a picker offers, given the
// host's listing. Every session the host reports is offered, MaidKit's own
// included; one this client already mounts as a tab but the listing has not
// caught up with is offered too, so opening another terminal while a tmux tab
// is on screen still asks instead of silently joining that session.
func tmuxSessionCandidateNames(sessions []maidcafe.TmuxSession, openSessions []string) []string {
	listed := make(map[string]bool, len(sessions))
	out := make([]string, 0, len(sessions)+len(openSessions))
	for _, session := range sessions {
		if session.Name == "" || listed[session.Name] {
			continue
		}
		listed[session.Name] = true
		out = append(out, session.Name)
	}
	seenOpen := make(map[string]bool, len(openSessions))
	for _, name := range openSessions {
		if name == "" || listed[name] || seenOpen[name] {
			continue
		}
		seenOpen[name] = true
		out = append(out, name)
	}
	return out
}

// nextTmuxSessionName picks the session name a new terminal should use, given
// what the host runs.
//
// A detached session is resumed under its own name: that is the whole point
// of tmux surviving the tab. An attached one is already on someone's screen,
// so attaching a second client would share one pane size and one scrollback;
// a free numbered name is minted instead. inUse names sessions that are taken
// even when tmux reports them detached. base is returned untouched when it is
// not in use, so the common case never renames anything.
func nextTmuxSessionName(base string, existing []maidcafe.TmuxSession, inUse []string) string {
	byName := make(map[string]maidcafe.TmuxSession, len(existing))
	for _, session := range existing {
		byName[session.Name] = session
	}
	inUseSet := make(map[string]bool, len(inUse))
	for _, name := range inUse {
		inUseSet[name] = true
	}
	current, ok := byName[base]
	if !ok || (current.Attached == 0 && !inUseSet[base]) {
		return base
	}
	for suffix := 2; ; suffix++ {
		candidate := fmt.Sprintf("%s-%d", base, suffix)
		if _, taken := byName[candidate]; taken || inUseSet[candidate] {
			continue
		}
		return candidate
	}
}

// openTmuxSessionsFor lists the tmux sessions a server's host runs.
//
// A MaidCafe row asks its daemon over HTTP; every other row asks tmux over
// the server's metrics connection (starting one when needed) with the same
// list format. A serial row has no tmux at all, so it reports the empty
// listing. A host without tmux answers the empty listing with
// tmuxInstalled false, which callers report as a normal state, not an error.
type tmuxSessionListing struct {
	sessions      []maidcafe.TmuxSession
	tmuxInstalled bool
}

// existingMaidCafeClient returns the server's live MaidCafe daemon client
// without dialing one, or nil.
func (a *App) existingMaidCafeClient(server model.Server) *maidcafe.Client {
	m := a.metricFor(server.ID)
	if m == nil {
		return nil
	}
	return m.getDaemon()
}

// metricsConnFor returns the server's live SSH metrics connection, or nil.
func (a *App) metricsConnFor(serverID int64) *sshx.Conn {
	m := a.metricFor(serverID)
	if m == nil {
		return nil
	}
	return m.getConn()
}

// maidCafeTerminalUser reads the server's configured terminal user.
func (a *App) maidCafeTerminalUser(server model.Server) string {
	if server.MaidCafeTerminalUser != nil {
		return strings.TrimSpace(*server.MaidCafeTerminalUser)
	}
	return ""
}

func (a *App) listTmuxSessions(server model.Server) tmuxSessionListing {
	if server.ConnectionType == model.ConnectionSerial {
		return tmuxSessionListing{}
	}
	if mc := a.existingMaidCafeClient(server); mc != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		sessions, err := mc.TmuxSessions(ctx, a.maidCafeTerminalUser(server))
		if err == nil {
			return tmuxSessionListing{sessions: sessions, tmuxInstalled: true}
		}
		return tmuxSessionListing{}
	}
	conn := a.metricsConnFor(server.ID)
	if conn == nil {
		return tmuxSessionListing{}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	out, err := conn.Run(ctx, "tmux list-sessions -F "+
		"'#{session_name}\\t#{session_windows}\\t#{session_created}\\t#{session_attached}'")
	if err != nil {
		return tmuxSessionListing{sessions: nil, tmuxInstalled: true}
	}
	rows := maidcafe.ParseTmuxSessionRows(out)
	if len(rows) == 0 && strings.TrimSpace(out) == "" {
		// tmux answered nothing: either no sessions or no tmux. Distinguish
		// the two the way the daemon route does, by asking tmux itself.
		probeCtx, probeCancel := context.WithTimeout(context.Background(), 5*time.Second)
		_, probeErr := conn.Run(probeCtx, "command -v tmux")
		probeCancel()
		return tmuxSessionListing{tmuxInstalled: probeErr == nil}
	}
	return tmuxSessionListing{sessions: rows, tmuxInstalled: true}
}

// killTmuxSessionNamed ends one tmux session on the server's host, every
// process in it. MaidCafe rows go through their daemon's route; every other
// row kills over the SSH connection.
func (a *App) killTmuxSessionNamed(server model.Server, name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return fmt.Errorf("tmux session name is required")
	}
	if mc := a.existingMaidCafeClient(server); mc != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return mc.KillTmuxSession(ctx, name, a.maidCafeTerminalUser(server))
	}
	conn := a.metricsConnFor(server.ID)
	if conn == nil {
		return fmt.Errorf("connect to the server over SSH before managing its tmux sessions")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	quoted := "'" + strings.ReplaceAll(name, "'", `'\''`) + "'"
	_, err := conn.Run(ctx, "tmux kill-session -t "+quoted)
	return err
}

// liveTmuxPane finds the pane already mirroring a tmux session.
func (a *App) liveTmuxPane(serverID int64, name string) (string, string, bool) {
	for _, sess := range a.sessions.Peek() {
		if sess.tmuxName != name || sess.ServerID == nil || *sess.ServerID != serverID {
			continue
		}
		if tabID, paneID, ok := a.workspacePaneForSession(sess.ID); ok {
			return tabID, paneID, true
		}
	}
	return "", "", false
}

// tmuxOpenSessionNames lists the tmux session names this client already
// mounts as tabs for a server.
func (a *App) tmuxOpenSessionNames(serverID int64) []string {
	var names []string
	seen := map[string]bool{}
	for _, sess := range a.sessions.Peek() {
		if sess.tmuxName == "" || sess.ServerID == nil || *sess.ServerID != serverID || seen[sess.tmuxName] {
			continue
		}
		seen[sess.tmuxName] = true
		names = append(names, sess.tmuxName)
	}
	return names
}

// connectMaidCafeTmux opens a MaidCafe pty terminal whose shell reattaches
// the named tmux session before handing the terminal over.
func (a *App) connectMaidCafeTmux(server model.Server, tmuxName string) {
	sess := newSession(a.newSessionID(), server.Name)
	id := server.ID
	sess.ServerID = &id
	sess.ServerName = server.Name
	sess.tmuxName = tmuxName
	a.addSession(sess)
	go func() {
		target, secret, err := a.maidcafeTargetFor(server)
		if err != nil {
			a.post(func() { a.failSession(sess, err) })
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		conn, err := maidcafe.DialTerminal(ctx, target, maidcafeTerminalInitialColumns, maidcafeTerminalInitialRows, secret)
		if err != nil {
			a.post(func() { a.failSession(sess, err) })
			return
		}
		a.post(func() {
			if a.sessionByID(sess.ID) == nil {
				_ = conn.Close()
				return
			}
			sess.daemonConn = conn
			opts := a.terminalOptions(sess, conn)
			term, err := terminal.New(opts)
			if err != nil {
				_ = conn.Close()
				a.failSession(sess, err)
				return
			}
			a.finishSessionSetup(sess, term, nil, nil)
			_, _ = conn.Write([]byte(tmuxAttachCommand(tmuxName, a.prefs.Snapshot().TmuxMouse)))
		})
	}()
}
