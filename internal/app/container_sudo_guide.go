package app

import (
	"context"
	"regexp"
	"strings"
	"time"

	"maidkit/internal/model"

	"src.solsynth.dev/islandui/iuf/blueprints/iui"
	s "src.solsynth.dev/islandui/iuf/style"
	"src.solsynth.dev/islandui/iuf/ui"
)

// containerSudoersFile is the sudoers drop-in the container grants live in —
// the file the daemon's own deployment documents name.
const containerSudoersFile = "/etc/sudoers.d/maidcafe-containers"

// maidCafeDaemonProcess is the process name of the daemon whose account a
// grant has to name.
const maidCafeDaemonProcess = "maidcafe-daemon"

// containerVerboseFailureLength is how long a failure has to be before a
// snackbar would truncate it, so it opens a readable dialog instead.
const containerVerboseFailureLength = 160

type containerSudoGrantKind int

const (
	containerSudoGrantComposeTool containerSudoGrantKind = iota
	containerSudoGrantRuntimeBinary
)

// containerSudoGrant is a daemon refusal that names the `sudo -n` grant that
// would let the step run.
type containerSudoGrant struct {
	Message        string
	Kind           containerSudoGrantKind
	ExampleAccount string
	RunAs          string
	Commands       string
	Project        string
	Store          string
}

// ruleFor is the sudoers line this grant is, for account.
func (g containerSudoGrant) ruleFor(account string) string {
	return account + " ALL=(" + g.RunAs + ") NOPASSWD: " + g.Commands
}

var (
	containerSudoGrantExamplePattern = regexp.MustCompile("grant it \\(for example `([^`]+)` in a file under /etc/sudoers\\.d/\\)")
	containerSudoGrantSpecPattern    = regexp.MustCompile(`^(\S+)\s+ALL=\(([^)]*)\)\s+NOPASSWD:\s*(.+)$`)
	containerSudoGrantProjectPattern = regexp.MustCompile(`project "([^"]+)"`)
	containerSudoGrantStorePattern   = regexp.MustCompile(`lives in (.+?), and `)
	containerAccountPattern          = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]*$`)
)

// withoutDartPrefix strips the exception prefixes Dart puts on a thrown string,
// which say which language threw and nothing an operator needs.
func withoutDartPrefix(message string) string {
	trimmed := strings.TrimSpace(message)
	for _, prefix := range []string{"Bad state: ", "ArgumentError: ", "UnsupportedError: "} {
		if strings.HasPrefix(trimmed, prefix) {
			return strings.TrimSpace(strings.TrimPrefix(trimmed, prefix))
		}
	}
	return trimmed
}

// parseContainerSudoGrant parses a daemon "grant it" refusal, reporting false
// for any other failure.
func parseContainerSudoGrant(message string) (containerSudoGrant, bool) {
	clean := withoutDartPrefix(message)
	if !strings.Contains(clean, "sudo -n") {
		return containerSudoGrant{}, false
	}
	exampleMatch := containerSudoGrantExamplePattern.FindStringSubmatch(clean)
	if exampleMatch == nil {
		return containerSudoGrant{}, false
	}
	spec := containerSudoGrantSpecPattern.FindStringSubmatch(strings.TrimSpace(exampleMatch[1]))
	if spec == nil {
		return containerSudoGrant{}, false
	}
	grant := containerSudoGrant{
		Message:        clean,
		Kind:           containerSudoGrantRuntimeBinary,
		ExampleAccount: spec[1],
		RunAs:          strings.TrimSpace(spec[2]),
		Commands:       strings.TrimSpace(spec[3]),
	}
	if strings.Contains(clean, "compose tool") {
		grant.Kind = containerSudoGrantComposeTool
	}
	if match := containerSudoGrantProjectPattern.FindStringSubmatch(clean); match != nil {
		grant.Project = match[1]
	}
	if match := containerSudoGrantStorePattern.FindStringSubmatch(clean); match != nil {
		grant.Store = match[1]
	}
	return grant, true
}

// buildContainerSudoGrantScript is the POSIX script that adds the grant's rule
// to file and validates it with visudo. It is safe to run twice and keeps
// existing content, appending the rule only when absent.
func buildContainerSudoGrantScript(grant containerSudoGrant, account, file string) string {
	rule := shellSingleQuote(grant.ruleFor(account))
	return `set -eu
file=` + shellSingleQuote(file) + `
command -v visudo >/dev/null 2>&1 || {
  echo "visudo is required to validate a sudoers rule." >&2
  exit 1
}
tmp=$(mktemp "${TMPDIR:-/tmp}/maidkit-containers.XXXXXX") || exit 1
trap 'rm -f "$tmp"' EXIT
if [ -f "$file" ]; then cat "$file" > "$tmp"; fi
grep -qxF -e ` + rule + ` "$tmp" 2>/dev/null || printf '%s\n' ` + rule + ` >> "$tmp"
visudo -cf "$tmp" >/dev/null 2>&1 || {
  echo "visudo rejected the rule; nothing was installed." >&2
  exit 1
}
install -o root -g root -m 0440 "$tmp" "$file"
echo "Installed the rule in $file"
`
}

// containerSudoGrantCommand is the same script as a command an operator can
// paste, `sudo sh -s` and all.
func containerSudoGrantCommand(grant containerSudoGrant, account, file string) string {
	return "sudo sh -s <<'EOF'\n" + buildContainerSudoGrantScript(grant, account, file) + "EOF\n"
}

// containerProcessAccountScript prints the account the named process runs as
// and exits 3 when no such process answers.
func containerProcessAccountScript(processName string) (string, error) {
	if !containerAccountPattern.MatchString(processName) {
		return "", errInvalidProcessName
	}
	return `name=` + shellSingleQuote(processName) + `
pid=$(ps -eo pid=,comm= 2>/dev/null | awk -v n="$name" '$2 == n { print $1; exit }')
[ -n "$pid" ] || pid=$(ps -eo pid=,args= 2>/dev/null | awk -v n="$name" '$0 ~ ("/" n "( |$)") { print $1; exit }')
[ -n "$pid" ] || exit 3
uid=$(ps -o uid= -p "$pid" 2>/dev/null | tr -d '[:space:]')
[ -n "$uid" ] || exit 3
id -nu "$uid" 2>/dev/null || printf '%s\n' "$uid"
`, nil
}

// parseContainerAccountOutput reads the account probe's output, keeping the
// last non-empty line when it names a valid account.
func parseContainerAccountOutput(output string) string {
	account := ""
	for _, rawLine := range strings.Split(output, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		if containerAccountPattern.MatchString(line) {
			account = line
		}
	}
	return account
}

// containerSudoGuideState backs the sudo guide / failure dialog for one server.
type containerSudoGuideState struct {
	open       *ui.Signal[bool]
	grant      *ui.Signal[*containerSudoGrant]
	message    *ui.Signal[string]
	serverName *ui.Signal[string]
	probing    *ui.Signal[bool]
	account    *ui.Signal[string]
	canInstall *ui.Signal[bool]
	installing *ui.Signal[bool]
	errMsg     *ui.Signal[string]
	onRetry    *ui.Signal[func()]
}

func containerSudoGuideFor(st *serverDetailState) *containerSudoGuideState {
	return st.extraFor("containerSudoGuide", func() any {
		return &containerSudoGuideState{
			open:       ui.NewSignal(false),
			grant:      ui.NewSignal[*containerSudoGrant](nil),
			message:    ui.NewSignal(""),
			serverName: ui.NewSignal(""),
			probing:    ui.NewSignal(false),
			account:    ui.NewSignal(""),
			canInstall: ui.NewSignal(false),
			installing: ui.NewSignal(false),
			errMsg:     ui.NewSignal(""),
			onRetry:    ui.NewSignalFunc[func()](nil, nil),
		}
	}).(*containerSudoGuideState)
}

// openContainerSudoGuide opens the guide for a parsed grant and, when the
// operator asks for it, installs the rule over SSH and retries the step.
func (a *App) openContainerSudoGuide(srv model.Server, st *serverDetailState, grant containerSudoGrant, onRetry func()) {
	g := containerSudoGuideFor(st)
	canInstall := containerSSHFallback(srv)
	g.grant.Set(&grant)
	g.message.Set(grant.Message)
	g.serverName.Set(srv.Name)
	g.errMsg.Set("")
	g.account.Set("")
	g.installing.Set(false)
	g.canInstall.Set(canInstall)
	g.onRetry.Set(onRetry)
	g.open.Set(true)
	if !canInstall {
		g.probing.Set(false)
		return
	}
	g.probing.Set(true)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		script, err := containerProcessAccountScript(maidCafeDaemonProcess)
		account := ""
		if err == nil {
			if out, runErr := a.detailRunCommand(ctx, srv, st, script); runErr == nil {
				account = parseContainerAccountOutput(out)
			}
		}
		a.post(func() {
			g.account.Set(account)
			g.probing.Set(false)
		})
	}()
}

// openContainerFailureDialog shows a long failure with room to read and copy
// it.
func (a *App) openContainerFailureDialog(srv model.Server, st *serverDetailState, message string) {
	g := containerSudoGuideFor(st)
	g.grant.Set(nil)
	g.message.Set(message)
	g.serverName.Set(srv.Name)
	g.probing.Set(false)
	g.account.Set("")
	g.canInstall.Set(false)
	g.installing.Set(false)
	g.errMsg.Set("")
	g.onRetry.Set(nil)
	g.open.Set(true)
}

// reportContainerFailure reports a failed container, compose or image
// operation: a daemon sudo refusal opens the guide, any other long failure
// opens the readable failure dialog, and a short one is a notice.
func (a *App) reportContainerFailure(srv model.Server, st *serverDetailState, title string, err error, onRetry func()) {
	if err == nil {
		return
	}
	message := withoutDartPrefix(err.Error())
	if grant, ok := parseContainerSudoGrant(message); ok {
		a.post(func() { a.openContainerSudoGuide(srv, st, grant, onRetry) })
		return
	}
	if len([]rune(message)) >= containerVerboseFailureLength {
		a.post(func() { a.openContainerFailureDialog(srv, st, message) })
		return
	}
	if strings.TrimSpace(title) == "" {
		a.notify(iui.ToneDanger, message)
		return
	}
	a.notify(iui.ToneDanger, title+": "+message)
}

// installContainerSudoGrant writes the validated rule on the server through
// the privileged SSH path, then closes the guide and retries the refused step.
func (a *App) installContainerSudoGrant(srv model.Server, st *serverDetailState, g *containerSudoGuideState) {
	if g.installing.Peek() || !g.canInstall.Peek() {
		return
	}
	grantPtr := g.grant.Peek()
	if grantPtr == nil {
		return
	}
	grant := *grantPtr
	account := g.account.Peek()
	if account == "" {
		account = grant.ExampleAccount
	}
	script := buildContainerSudoGrantScript(grant, account, containerSudoersFile)
	cmd := containerScopedCommand(srv.Username, "root", script)
	g.installing.Set(true)
	g.errMsg.Set("")
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		_, runErr := a.detailRunCommand(ctx, srv, st, cmd)
		a.post(func() {
			g.installing.Set(false)
			if runErr != nil {
				g.errMsg.Set(runErr.Error())
				a.notify(iui.ToneDanger, "Installing the sudo rule failed: "+runErr.Error())
				return
			}
			a.notify(iui.ToneSuccess, "Installed the rule in "+containerSudoersFile)
			g.open.Set(false)
			if retry := g.onRetry.Peek(); retry != nil {
				retry()
			}
		})
	}()
}

// containerSudoGuideDialog renders the sudo guide and the long-failure dialog
// from the shared per-server state.
func (a *App) containerSudoGuideDialog(srv model.Server, st *serverDetailState) {
	g := containerSudoGuideFor(st)
	p := a.colors
	appDialog(g.open, iui.DialogOptions{
		Title:     "Container sudo grant",
		MaxWidth:  640,
		MaxHeight: 720,
		OnClose:   func() { g.open.Set(false) },
	}, func() {
		ui.Dynamic(func() {
			grantPtr := g.grant.Get()
			message := g.message.Get()
			if grantPtr == nil {
				ui.Column().Style(s.Of(s.Width(s.Fill), s.Gap(10))).Children(func() {
					ui.Text("The operation failed").Style(s.Of(
						s.Font(uiFontSans), s.FontSize(15), s.FontWeight(s.Bold), s.TextColor(p.OnSurface),
					))
					a.containerCodeBlock("Failure message", message, 240)
					row := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(8), s.Justify(s.End), s.Align(s.Center)))
					row.Children(func() {
						iui.Button("Copy message", iui.ButtonOptions{
							Kind: iui.KindQuiet, Size: iui.SizeSmall,
							OnClick: func() {
								a.writeClipboard(message)
								a.notify(iui.ToneSuccess, "Copied to clipboard")
							},
						})
						iui.Button("Close", iui.ButtonOptions{
							Kind: iui.KindPrimary, Size: iui.SizeSmall,
							OnClick: func() { g.open.Set(false) },
						})
					})
				})
				return
			}
			grant := *grantPtr
			account := g.account.Get()
			probing := g.probing.Get()
			canInstall := g.canInstall.Get()
			installing := g.installing.Get()
			errMsg := g.errMsg.Get()
			ruleAccount := account
			if ruleAccount == "" {
				ruleAccount = grant.ExampleAccount
			}
			rule := grant.ruleFor(ruleAccount)
			command := containerSudoGrantCommand(grant, ruleAccount, containerSudoersFile)
			where := []string{}
			if grant.Project != "" {
				where = append(where, grant.Project)
			}
			if grant.Store != "" {
				where = append(where, grant.Store)
			}
			ui.Column().Style(s.Of(s.Width(s.Fill), s.Gap(10))).Children(func() {
				ui.Text("The daemon refused a step because its sudo grant is missing on " + g.serverName.Get() + ".").Style(s.Of(
					s.Font(uiFontSans), s.FontSize(13), s.TextColor(p.OnSurface), s.LineHeight(1.45),
				))
				if len(where) > 0 {
					ui.Text(strings.Join(where, " · ")).Style(s.Of(
						s.Font(uiFontSans), s.FontSize(11), s.TextColor(p.OnSurfaceVariant),
					))
				}
				a.containerCodeBlock("Sudoers rule", rule, 80)
				ui.Text("Only these commands run as " + grant.RunAs + " without a password: " + grant.Commands).Style(s.Of(
					s.Font(uiFontSans), s.FontSize(11), s.TextColor(p.OnSurfaceVariant), s.LineHeight(1.4),
				))
				a.containerCodeBlock("Install script", command, 180)
				accountLine := "Rule account: " + account
				switch {
				case probing:
					accountLine = "Probing the daemon's account…"
				case account == "" && canInstall:
					accountLine = "Could not read the daemon's account; the rule names " + grant.ExampleAccount + "."
				case !canInstall:
					accountLine = "Installing the rule needs an SSH connection; copy the script and run it on the host."
				}
				ui.Text(accountLine).Style(s.Of(
					s.Font(uiFontSans), s.FontSize(11), s.TextColor(p.OnSurfaceVariant),
				))
				if errMsg != "" {
					iui.Note(iui.ToneDanger, errMsg)
				}
				a.containerCodeBlock("Daemon message", message, 140)
				row := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(8), s.Justify(s.End), s.Align(s.Center)))
				row.Children(func() {
					iui.Button("Close", iui.ButtonOptions{
						Kind: iui.KindQuiet, Size: iui.SizeSmall,
						OnClick: func() { g.open.Set(false) },
					})
					iui.Button("Install sudo rule", iui.ButtonOptions{
						Kind: iui.KindPrimary, Size: iui.SizeSmall,
						Disabled: !canInstall || probing || installing,
						OnClick:  func() { a.installContainerSudoGrant(srv, st, g) },
					})
				})
			})
		})
	})
}

// containerCodeBlock renders a labelled, copyable block of shell text.
func (a *App) containerCodeBlock(label, value string, maxHeight float32) {
	p := a.colors
	ui.Column().Style(s.Of(s.Width(s.Fill), s.Gap(4))).Children(func() {
		header := ui.Row().Style(s.Of(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)))
		header.Children(func() {
			ui.Text(label).Style(s.Of(
				s.Grow(1), s.Font(uiFontSans), s.FontSize(11), s.FontWeight(s.Medium),
				s.TextColor(p.OnSurfaceVariant),
			))
			iui.IconButton("Copy "+label, iui.CopyIcon, iui.ButtonOptions{
				Kind: iui.KindQuiet, Size: iui.SizeXSmall,
				OnClick: func() {
					a.writeClipboard(value)
					a.notify(iui.ToneSuccess, "Copied to clipboard")
				},
			})
		})
		height := maxHeight
		if height <= 0 {
			height = 160
		}
		block := ui.Box().Style(s.Of(
			s.Width(s.Fill), s.Height(height), s.Radius(iui.RadiusMark),
			s.Background(p.Container), s.Overflow(s.Clip),
		))
		block.Children(func() {
			iui.ScrollView(iui.ScrollOptions{Color: p.Container}, func() {
				ui.Column().Style(s.Of(s.Width(s.Fill), s.Padding(10))).Children(func() {
					ui.Text(value).Style(s.Of(
						s.Font(uiFontMono), s.FontSize(11), s.TextColor(p.OnSurface), s.LineHeight(1.45),
					))
				})
			})
		})
	})
}

var errInvalidProcessName = containerError("Invalid process name.")
