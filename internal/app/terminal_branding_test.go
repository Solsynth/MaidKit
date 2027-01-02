package app

import (
	"strings"
	"testing"
)

func TestTerminalBrandingDialectsAndCommands(t *testing.T) {
	cases := map[string]string{
		"/bin/bash":            shellDialectPOSIX,
		"/usr/bin/zsh":         shellDialectPOSIX,
		"/usr/bin/fish":        shellDialectFish,
		`C:\Windows\cmd.exe`:   shellDialectCmd,
		"/usr/bin/tcsh":        shellDialectCSH,
		"/opt/homebrew/bin/nu": shellDialectNushell,
		"/usr/bin/pwsh":        shellDialectPowershell,
		"/bin/powershell.exe":  shellDialectPowershell,
	}
	for path, want := range cases {
		if got := detectRemoteShellDialect(path); got != want {
			t.Errorf("dialect(%q) = %q, want %q", path, got, want)
		}
	}
	// Commands match Flutter's terminal_branding.dart byte for byte.
	commands := map[string]string{
		shellDialectPOSIX:      "export TERM_PROGRAM=MaidKit; unset SSH_CONNECTION SSH_TTY\n",
		shellDialectFish:       "set -gx TERM_PROGRAM MaidKit; set -e SSH_CONNECTION SSH_TTY\n",
		shellDialectCSH:        "setenv TERM_PROGRAM MaidKit; unsetenv SSH_CONNECTION SSH_TTY\n",
		shellDialectNushell:    "$env.TERM_PROGRAM = 'MaidKit'; hide-env SSH_CONNECTION; hide-env SSH_TTY\n",
		shellDialectPowershell: "$env:TERM_PROGRAM = 'MaidKit'; Remove-Item Env:SSH_CONNECTION,Env:SSH_TTY -ErrorAction SilentlyContinue\n",
		shellDialectCmd:        "set \"TERM_PROGRAM=MaidKit\" & set \"SSH_CONNECTION=\" & set \"SSH_TTY=\"\n",
	}
	for dialect, want := range commands {
		if got := terminalBrandingCommand(dialect); got != want {
			t.Errorf("%s command = %q, want %q", dialect, got, want)
		}
	}
	if got := terminalBrandingCommand("unknown"); !strings.Contains(got, "export TERM_PROGRAM=MaidKit") || !strings.Contains(got, "unset SSH_CONNECTION SSH_TTY") {
		t.Errorf("posix fallback command = %q", got)
	}
}

func TestParseRemoteShellProbe(t *testing.T) {
	cases := []struct {
		name   string
		output string
		want   string
	}{
		{"passwd posix", "/bin/bash\n---\n/bin/bash\n---\n\n---\n%COMSPEC%", shellDialectPOSIX},
		{"passwd fish", "/usr/bin/fish\n---\n\n---\n\n---\n%COMSPEC%", shellDialectFish},
		{"shell var fallback", "\n---\n/bin/zsh\n---\n\n---\n%COMSPEC%", shellDialectPOSIX},
		{"powershell", "\n---\n\n---\n5.1.19041.1\n---\n%COMSPEC%", shellDialectPowershell},
		{"cmd", "\n---\n\n---\n\n---\nC:\\Windows\\system32\\cmd.exe", shellDialectCmd},
		{"default", "", shellDialectPOSIX},
	}
	for _, tc := range cases {
		if got := parseRemoteShellProbe(tc.output); got != tc.want {
			t.Errorf("%s = %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestKeywordHighlightsMatchFlutterRules(t *testing.T) {
	text := "Permission denied: cannot connect to 10.0.0.5 https://example.com/enabled ok"
	rules := keywordHighlights()
	if len(rules) != 5 {
		t.Fatalf("rules = %d", len(rules))
	}
	counts := []int{0, 0, 0, 0, 0}
	for i, rule := range rules {
		counts[i] = len(rule.Pattern.FindAllStringIndex(text, -1))
	}
	want := []int{1, 1, 2, 1, 1}
	for i := range counts {
		if counts[i] != want[i] {
			t.Errorf("rule %d matches = %d, want %d", i, counts[i], want[i])
		}
	}
}
