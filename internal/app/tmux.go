package app

import (
	"fmt"
	"regexp"
	"strings"
)

var tmuxNameUnsafe = regexp.MustCompile(`[^a-zA-Z0-9_-]+`)

// tmuxSessionName returns a per-server terminal's tmux session name. tmux
// keeps session names stable across reconnects and workspace restores.
func tmuxSessionName(serverID int64, sessionID string) string {
	clean := tmuxNameUnsafe.ReplaceAllString(sessionID, "")
	if clean == "" {
		clean = "term"
	}
	return fmt.Sprintf("maidkit-%d-%s", serverID, clean)
}

// tmuxAttachCommand builds the remote shell command that attaches to a tmux
// session, creating it first when missing. Without tmux on the host the
// command falls back to the login shell, so an old server still opens a
// terminal. Sessions enable 256-color and truecolor passthrough, size windows
// to the latest attached client (detaching stale clients on attach), hide the
// default tmux status bar so MaidKit's own status bar owns the bottom edge,
// and enable mouse reporting when requested.
func tmuxAttachCommand(name string, mouse bool) string {
	quoted := "'" + strings.ReplaceAll(name, "'", `'\''`) + "'"
	var b strings.Builder
	b.WriteString("if command -v tmux >/dev/null 2>&1; then ")
	b.WriteString("created=0; ")
	b.WriteString("if ! tmux has-session -t ")
	b.WriteString(quoted)
	b.WriteString(" 2>/dev/null; then ")
	b.WriteString("tmux -2 new-session -d -s ")
	b.WriteString(quoted)
	b.WriteString(" >/dev/null 2>&1 && created=1; ")
	b.WriteString("fi; ")
	b.WriteString(`tmux set-option -s default-terminal "xterm-256color" >/dev/null 2>&1; `)
	b.WriteString(`tmux set-option -sa terminal-overrides ",xterm-256color:Tc" >/dev/null 2>&1; `)
	b.WriteString("tmux set-option -t ")
	b.WriteString(quoted)
	b.WriteString(" window-size latest >/dev/null 2>&1; ")
	b.WriteString("tmux set-option -t ")
	b.WriteString(quoted)
	b.WriteString(" status off >/dev/null 2>&1; ")
	if mouse {
		b.WriteString(`if [ "$created" = 1 ]; then tmux set-option -t `)
		b.WriteString(quoted)
		b.WriteString(" mouse on >/dev/null 2>&1; fi; ")
	}
	b.WriteString("exec tmux -2 attach-session -d -t ")
	b.WriteString(quoted)
	b.WriteString(`; else exec "${SHELL:-/bin/sh}" -l; fi`)
	return b.String()
}
