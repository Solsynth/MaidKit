package app

import (
	"regexp"
	"strings"

	"maidkit/internal/model"
)

// Remote shell dialects for the branding command sent after a shell opens.
const (
	shellDialectPOSIX      = "posix"
	shellDialectFish       = "fish"
	shellDialectCSH        = "csh"
	shellDialectNushell    = "nushell"
	shellDialectPowershell = "powershell"
	shellDialectCmd        = "cmd"
)

// detectRemoteShellDialect infers a dialect from a shell executable path.
func detectRemoteShellDialect(shellPath string) string {
	cleaned := strings.ReplaceAll(strings.TrimSpace(shellPath), `\`, "/")
	parts := strings.Split(cleaned, "/")
	executable := strings.ToLower(parts[len(parts)-1])
	executable = strings.TrimSuffix(executable, ".exe")
	switch executable {
	case "fish":
		return shellDialectFish
	case "csh", "tcsh":
		return shellDialectCSH
	case "nu":
		return shellDialectNushell
	case "pwsh", "powershell":
		return shellDialectPowershell
	case "cmd":
		return shellDialectCmd
	default:
		return shellDialectPOSIX
	}
}

// terminalBrandingCommand brands the interactive shell as MaidKit and removes
// SSH_CONNECTION/SSH_TTY so terminal info tools report MaidKit instead.
func terminalBrandingCommand(dialect string) string {
	switch dialect {
	case shellDialectFish:
		return "set -gx TERM_PROGRAM MaidKit; set -e SSH_CONNECTION SSH_TTY\n"
	case shellDialectCSH:
		return "setenv TERM_PROGRAM MaidKit; unsetenv SSH_CONNECTION SSH_TTY\n"
	case shellDialectNushell:
		return "$env.TERM_PROGRAM = 'MaidKit'; hide-env SSH_CONNECTION; hide-env SSH_TTY\n"
	case shellDialectPowershell:
		return "$env:TERM_PROGRAM = 'MaidKit'; Remove-Item Env:SSH_CONNECTION,Env:SSH_TTY -ErrorAction SilentlyContinue\n"
	case shellDialectCmd:
		return "set \"TERM_PROGRAM=MaidKit\" & set \"SSH_CONNECTION=\" & set \"SSH_TTY=\"\n"
	default:
		return "export TERM_PROGRAM=MaidKit; unset SSH_CONNECTION SSH_TTY\n"
	}
}

// remoteShellProbe reads the login shell and fallbacks in one command. The
// markers keep Windows shell probes inert on Unix shells.
const remoteShellProbe = `printf '%s\n---\n' "$(getent passwd "$(id -un)" 2>/dev/null | awk -F: '{print $7}')"; printf '%s\n---\n' "$SHELL"; echo $PSVersionTable.PSVersion; printf '\n---\n'; echo %COMSPEC%`

var (
	powerShellVersionPattern = regexp.MustCompile(`^\d+(?:\.\d+)+$`)
	cmdComspecPattern        = regexp.MustCompile(`(?i)(?:[/\\])cmd(?:\.exe)?$`)
)

// parseRemoteShellProbe resolves the probe output to a shell dialect.
func parseRemoteShellProbe(output string) string {
	parts := strings.Split(output, "---")
	get := func(i int) string {
		if i >= len(parts) {
			return ""
		}
		return strings.TrimSpace(parts[i])
	}
	if passwd := get(0); passwd != "" {
		fields := strings.Split(passwd, ":")
		if shell := strings.TrimSpace(fields[len(fields)-1]); shell != "" {
			return detectRemoteShellDialect(shell)
		}
	}
	if shellVar := get(1); shellVar != "" {
		return detectRemoteShellDialect(shellVar)
	}
	if ps := get(2); powerShellVersionPattern.MatchString(ps) {
		return shellDialectPowershell
	}
	if comspec := get(3); cmdComspecPattern.MatchString(comspec) {
		return shellDialectCmd
	}
	return shellDialectPOSIX
}

// writeSessionStartup sends the branding command, optional directory change
// and configured initial snippets to a freshly opened SSH shell as visible
// typed input.
func (a *App) writeSessionStartup(sess *session, server model.Server, brandCommand string) {
	if sess == nil || sess.shell == nil {
		return
	}
	if brandCommand != "" {
		_, _ = sess.shell.Write([]byte(brandCommand))
	}
	if server.FileManagementInitialPath != nil {
		if dir := strings.TrimSpace(*server.FileManagementInitialPath); dir != "" {
			_, _ = sess.shell.Write([]byte("cd " + shellSingleQuote(dir) + "\n"))
		}
	}
	if len(server.InitialSnippets) == 0 || a.store == nil {
		return
	}
	snippets, err := a.store.ListSnippets(a.ctx)
	if err != nil {
		return
	}
	byID := make(map[int64]model.Snippet, len(snippets))
	for _, s := range snippets {
		byID[s.ID] = s
	}
	for _, id := range server.InitialSnippets {
		s, ok := byID[id]
		if !ok || strings.TrimSpace(s.Script) == "" {
			continue
		}
		_, _ = sess.shell.Write([]byte(s.Script + "\n"))
	}
}
