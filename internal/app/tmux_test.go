package app

import (
	"strings"
	"testing"
)

func TestTmuxSessionNameIsShellSafe(t *testing.T) {
	name := tmuxSessionName(42, "s/weird id'")
	if name != "maidkit-42-sweirdid" {
		t.Fatalf("tmux session name = %q", name)
	}
}

func TestTmuxAttachCommand(t *testing.T) {
	cmd := tmuxAttachCommand("maidkit-1-s2", true)
	for _, want := range []string{
		"command -v tmux",
		"has-session -t 'maidkit-1-s2'",
		"tmux -2 new-session -d -s 'maidkit-1-s2'",
		`if [ "$created" = 1 ]`,
		`set-option -s default-terminal "xterm-256color"`,
		`set-option -sa terminal-overrides ",xterm-256color:Tc"`,
		"set-option -t 'maidkit-1-s2' window-size latest",
		"set-option -t 'maidkit-1-s2' status off",
		"set-option -t 'maidkit-1-s2' mouse on",
		"exec tmux -2 attach-session -d -t 'maidkit-1-s2'",
		`exec "${SHELL:-/bin/sh}" -l`,
	} {
		if !strings.Contains(cmd, want) {
			t.Errorf("tmux command missing %q:\n%s", want, cmd)
		}
	}
	if noMouse := tmuxAttachCommand("maidkit-1-s2", false); strings.Contains(noMouse, "mouse on") {
		t.Errorf("mouse option must not be forced when tmux mouse is off:\n%s", noMouse)
	}
}
