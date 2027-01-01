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
// terminal. Mouse reporting is enabled only on sessions this command creates.
func tmuxAttachCommand(name string, mouse bool) string {
	quoted := "'" + strings.ReplaceAll(name, "'", `'\''`) + "'"
	var b strings.Builder
	b.WriteString("if command -v tmux >/dev/null 2>&1; then ")
	b.WriteString("created=0; ")
	b.WriteString("if ! tmux has-session -t ")
	b.WriteString(quoted)
	b.WriteString(" 2>/dev/null; then ")
	b.WriteString("tmux new-session -d -s ")
	b.WriteString(quoted)
	b.WriteString(" >/dev/null 2>&1 && created=1; ")
	b.WriteString("fi; ")
	if mouse {
		b.WriteString(`if [ "$created" = 1 ]; then tmux set-option -t `)
		b.WriteString(quoted)
		b.WriteString(" mouse on >/dev/null 2>&1; fi; ")
	}
	b.WriteString("exec tmux attach-session -t ")
	b.WriteString(quoted)
	b.WriteString(`; else exec "${SHELL:-/bin/sh}" -l; fi`)
	return b.String()
}
