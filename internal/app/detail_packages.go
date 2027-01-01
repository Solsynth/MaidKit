package app

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"maidkit/internal/maidcafe"
	"maidkit/internal/model"

	"src.solsynth.dev/islandui/iuf/blueprints/iui"
	s "src.solsynth.dev/islandui/iuf/style"
	"src.solsynth.dev/islandui/iuf/ui"
)

var packageManagerOrder = []string{"apt", "dnf", "yum", "pacman", "zypper", "apk", "xbps", "brew"}

var packageManagerLabels = map[string]string{
	"apt":    "APT",
	"dnf":    "DNF",
	"yum":    "YUM",
	"pacman": "Pacman",
	"zypper": "Zypper",
	"apk":    "APK",
	"xbps":   "XBPS",
	"brew":   "Homebrew",
}

func packageManagerLabel(id string) string {
	if label := packageManagerLabels[id]; label != "" {
		return label
	}
	return id
}

func packageManagerRequiresElevation(id string) bool { return id != "brew" }

func packageManagerExecutable(manager string) string {
	switch manager {
	case "apt":
		return "apt-get"
	case "apk":
		return "apk"
	case "xbps":
		return "xbps-install"
	default:
		return manager
	}
}

var packageNamePattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9+_.:@/-]*$`)

func safePackageName(value string) bool {
	return packageNamePattern.MatchString(value)
}

type packageManagerStatus struct {
	Available []string
	Manager   string
	Installed *int
	Outdated  []string
}

func (s packageManagerStatus) preferred() string {
	if s.Manager != "" {
		return s.Manager
	}
	if len(s.Available) > 0 {
		return s.Available[0]
	}
	return ""
}

type packageSearchResult struct {
	Name        string
	Version     string
	Description string
	Installed   bool
}

type packageAction string

const (
	packageActionRefresh packageAction = "refresh"
	packageActionUpgrade packageAction = "upgrade"
	packageActionInstall packageAction = "install"
	packageActionRemove  packageAction = "remove"
)

func (a packageAction) label() string {
	switch a {
	case packageActionRefresh:
		return "Refresh indexes"
	case packageActionUpgrade:
		return "Upgrade packages"
	case packageActionInstall:
		return "Install"
	default:
		return "Remove"
	}
}

func (a packageAction) isDestructive() bool { return a == packageActionRemove }

type packageActionResult struct {
	Title   string
	Summary string
	Success bool
	Command string
	Output  string
}

// --- Package command builders and parsers ---

func packageOutdatedCommand(manager string) string {
	switch manager {
	case "apt":
		return "apt list --upgradable 2>/dev/null | sed '1d' | cut -d/ -f1"
	case "dnf":
		return "dnf -q check-update 2>/dev/null | awk 'NF >= 3 {print $1}'"
	case "yum":
		return "yum -q check-update 2>/dev/null | awk 'NF >= 3 {print $1}'"
	case "pacman":
		return "pacman -Qu 2>/dev/null | awk '{print $1}'"
	case "zypper":
		return "zypper --non-interactive list-updates 2>/dev/null | awk '/^v / {print $3}'"
	case "apk":
		return `apk version -l "<" 2>/dev/null | cut -d" " -f1`
	case "xbps":
		return "xbps-install -Mun 2>/dev/null | awk '{print $1}'"
	case "brew":
		return "HOMEBREW_NO_AUTO_UPDATE=1 brew outdated --formula"
	default:
		return "true"
	}
}

func installedPackageCountCommand(manager string) string {
	switch manager {
	case "apt":
		return `dpkg-query -W -f='${binary:Package}\n' | wc -l`
	case "dnf", "yum", "zypper":
		return "rpm -qa | wc -l"
	case "pacman":
		return "pacman -Qq | wc -l"
	case "apk":
		return "apk info | wc -l"
	case "xbps":
		return "xbps-query -l | wc -l"
	case "brew":
		return "HOMEBREW_NO_AUTO_UPDATE=1 brew list --formula | wc -l"
	default:
		return "true"
	}
}

func packageInstallationStatusCommand(manager string, names []string) string {
	var quoted []string
	for _, name := range names {
		if safePackageName(name) {
			quoted = append(quoted, shellSingleQuote(name))
		}
	}
	var check string
	switch manager {
	case "apt":
		check = "dpkg-query -W -f='${db:Status-Status}' $package 2>/dev/null | grep -qx installed"
	case "dnf", "yum", "zypper":
		check = "rpm -q $package >/dev/null 2>&1"
	case "pacman":
		check = "pacman -Q $package >/dev/null 2>&1"
	case "apk":
		check = "apk info -e $package >/dev/null 2>&1"
	case "xbps":
		check = "xbps-query -p pkgver $package >/dev/null 2>&1"
	default:
		check = `HOMEBREW_NO_AUTO_UPDATE=1 brew list --formula "$package" >/dev/null 2>&1`
	}
	return "for package in " + strings.Join(quoted, " ") + "; do if " + check +
		`; then printf "%s\t1\n" "$package"; else printf "%s\t0\n" "$package"; fi; done`
}

func packageSearchCommand(manager, query string) string {
	pattern := query + "*"
	switch manager {
	case "apt":
		return "apt-cache search --names-only '^" + query + "' | head -n 80"
	case "dnf":
		return "dnf -q search " + pattern + " 2>/dev/null | head -n 80"
	case "yum":
		return "yum -q search " + pattern + " 2>/dev/null | head -n 80"
	case "pacman":
		return "pacman -Ss ^" + query + " 2>/dev/null | head -n 160"
	case "zypper":
		return "zypper --non-interactive search " + pattern + " 2>/dev/null | head -n 80"
	case "apk":
		return "apk search -v " + pattern + " 2>/dev/null | head -n 80"
	case "xbps":
		return "xbps-query -Rs " + query + " 2>/dev/null | head -n 80"
	case "brew":
		return "HOMEBREW_NO_AUTO_UPDATE=1 brew search --formula " + shellSingleQuote(pattern) + " | head -n 80"
	default:
		return "true"
	}
}

func packageActionCommand(manager string, action packageAction, packageName string) string {
	name := packageName
	exe := packageManagerExecutable(manager)
	switch manager {
	case "apt":
		switch action {
		case packageActionRefresh:
			return "apt-get update"
		case packageActionUpgrade:
			return "env DEBIAN_FRONTEND=noninteractive apt-get -y upgrade"
		case packageActionInstall:
			return "env DEBIAN_FRONTEND=noninteractive apt-get -y install " + name
		default:
			return "env DEBIAN_FRONTEND=noninteractive apt-get -y remove " + name
		}
	case "dnf", "yum":
		switch action {
		case packageActionRefresh:
			return exe + " makecache"
		case packageActionUpgrade:
			return exe + " -y upgrade"
		case packageActionInstall:
			return exe + " -y install " + name
		default:
			return exe + " -y remove " + name
		}
	case "pacman":
		switch action {
		case packageActionRefresh:
			return "pacman -Sy"
		case packageActionUpgrade:
			return "pacman --noconfirm -Syu"
		case packageActionInstall:
			return "pacman --noconfirm -S " + name
		default:
			return "pacman --noconfirm -R " + name
		}
	case "zypper":
		switch action {
		case packageActionRefresh:
			return "zypper --non-interactive refresh"
		case packageActionUpgrade:
			return "zypper --non-interactive update"
		case packageActionInstall:
			return "zypper --non-interactive install " + name
		default:
			return "zypper --non-interactive remove " + name
		}
	case "apk":
		switch action {
		case packageActionRefresh:
			return "apk update"
		case packageActionUpgrade:
			return "apk upgrade"
		case packageActionInstall:
			return "apk add " + name
		default:
			return "apk del " + name
		}
	case "xbps":
		switch action {
		case packageActionRefresh:
			return "xbps-install -S"
		case packageActionUpgrade:
			return "xbps-install -yu"
		case packageActionInstall:
			return "xbps-install -y " + name
		default:
			return "xbps-remove -y " + name
		}
	default:
		switch action {
		case packageActionRefresh:
			return "brew update"
		case packageActionUpgrade:
			return "HOMEBREW_NO_AUTO_UPDATE=1 brew upgrade"
		case packageActionInstall:
			return "HOMEBREW_NO_AUTO_UPDATE=1 brew install " + name
		default:
			return "HOMEBREW_NO_AUTO_UPDATE=1 brew uninstall " + name
		}
	}
}

func parsePackageNames(output string) []string {
	seen := map[string]bool{}
	var out []string
	for _, raw := range strings.Split(output, "\n") {
		fields := strings.Fields(raw)
		if len(fields) == 0 {
			continue
		}
		name := fields[0]
		if !safePackageName(name) || seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, name)
		if len(out) >= 80 {
			break
		}
	}
	return out
}

func parsePackageSearch(output string) []packageSearchResult {
	var out []packageSearchResult
	for _, raw := range strings.Split(output, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "Last metadata") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		name := strings.Split(fields[0], "/")[0]
		if !safePackageName(name) {
			continue
		}
		result := packageSearchResult{Name: name}
		if len(fields) > 1 {
			result.Version = fields[1]
		}
		if len(fields) > 2 {
			result.Description = strings.Join(fields[2:], " ")
		}
		out = append(out, result)
		if len(out) >= 80 {
			break
		}
	}
	return out
}

func parseInstalledPackageNames(output string) map[string]bool {
	installed := map[string]bool{}
	for _, raw := range strings.Split(output, "\n") {
		fields := strings.Split(raw, "\t")
		if len(fields) != 2 || strings.TrimSpace(fields[1]) != "1" {
			continue
		}
		name := strings.TrimSpace(fields[0])
		if safePackageName(name) {
			installed[name] = true
		}
	}
	return installed
}

// --- Package tab state ---

type packagesTabState struct {
	loading     *ui.Signal[bool]
	error       *ui.Signal[string]
	status      *ui.Signal[*packageManagerStatus]
	manager     *ui.Signal[string]
	source      *ui.Signal[string]
	query       *ui.Signal[string]
	searching   *ui.Signal[bool]
	searchError *ui.Signal[string]
	results     *ui.Signal[[]packageSearchResult]
	busy        *ui.Signal[bool]
	result      *ui.Signal[*packageActionResult]
}

func newPackagesTabState() *packagesTabState {
	return &packagesTabState{
		loading:     ui.NewSignal(false),
		error:       ui.NewSignal(""),
		status:      ui.NewSignal[*packageManagerStatus](nil),
		manager:     ui.NewSignal(""),
		source:      ui.NewSignal("SSH"),
		query:       ui.NewSignal(""),
		searching:   ui.NewSignal(false),
		searchError: ui.NewSignal(""),
		results:     ui.NewSignalFunc[[]packageSearchResult](nil, nil),
		busy:        ui.NewSignal(false),
		result:      ui.NewSignal[*packageActionResult](nil),
	}
}

func packagesStateFor(st *serverDetailState) *packagesTabState {
	return st.extraFor("packages", func() any { return newPackagesTabState() }).(*packagesTabState)
}

// --- Package SSH operations ---

func (a *App) detectPackageStatus(ctx context.Context, srv model.Server, st *serverDetailState, preferred string) (packageManagerStatus, error) {
	var available []string
	for _, manager := range packageManagerOrder {
		out, rc, err := a.detailRunCaptured(ctx, srv, st, "command -v "+packageManagerExecutable(manager))
		if err != nil {
			return packageManagerStatus{}, err
		}
		if rc == 0 && strings.TrimSpace(out) != "" {
			available = append(available, manager)
		}
	}
	status := packageManagerStatus{Available: available}
	if len(available) == 0 {
		return status, nil
	}
	chosen := available[0]
	for _, manager := range available {
		if manager == preferred {
			chosen = preferred
			break
		}
	}
	status.Manager = chosen

	countOut, _, err := a.detailRunCaptured(ctx, srv, st, installedPackageCountCommand(chosen))
	if err != nil {
		return status, err
	}
	if n, err := strconv.Atoi(strings.TrimSpace(countOut)); err == nil {
		status.Installed = &n
	}
	updatesOut, _, err := a.detailRunCaptured(ctx, srv, st, packageOutdatedCommand(chosen))
	if err != nil {
		return status, err
	}
	status.Outdated = parsePackageNames(updatesOut)
	return status, nil
}

func (a *App) searchPackagesFor(ctx context.Context, srv model.Server, st *serverDetailState, manager, query string) ([]packageSearchResult, error) {
	out, rc, err := a.detailRunCaptured(ctx, srv, st, packageSearchCommand(manager, query))
	if err != nil {
		return nil, err
	}
	if rc != 0 && strings.TrimSpace(out) == "" {
		return nil, fmt.Errorf("Package search failed with exit code %d.", rc)
	}
	results := parsePackageSearch(out)
	if len(results) == 0 {
		return results, nil
	}
	names := make([]string, 0, len(results))
	for _, result := range results {
		names = append(names, result.Name)
	}
	statusOut, _, statusErr := a.detailRunCaptured(ctx, srv, st, packageInstallationStatusCommand(manager, names))
	if statusErr != nil {
		return nil, statusErr
	}
	installed := parseInstalledPackageNames(statusOut)
	for i := range results {
		results[i].Installed = installed[results[i].Name]
	}
	return results, nil
}

func (a *App) loadServerPackages(srv model.Server, m *serverMetric, st *serverDetailState) {
	ps := packagesStateFor(st)
	if ps.loading.Peek() {
		return
	}
	ps.loading.Set(true)
	ps.error.Set("")
	preferred := ps.manager.Peek()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		status, err := a.detectPackageStatus(ctx, srv, st, preferred)
		a.post(func() {
			ps.loading.Set(false)
			if err != nil {
				ps.error.Set(err.Error())
				return
			}
			ps.status.Set(&status)
			if status.Manager != "" {
				ps.manager.Set(status.Manager)
			}
			if m != nil && m.getDaemon() != nil {
				ps.source.Set("MaidCafe daemon")
			} else {
				ps.source.Set("SSH")
			}
		})
	}()
}

func (a *App) triggerPackageSearch(srv model.Server, st *serverDetailState) {
	ps := packagesStateFor(st)
	query := strings.TrimSpace(ps.query.Peek())
	manager := ps.manager.Peek()
	if query == "" || manager == "" {
		ps.results.Set(nil)
		ps.searchError.Set("")
		return
	}
	if !safePackageName(query) {
		ps.searchError.Set("Use a package name or prefix.")
		return
	}
	if ps.searching.Peek() {
		return
	}
	ps.searching.Set(true)
	ps.searchError.Set("")
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		results, err := a.searchPackagesFor(ctx, srv, st, manager, query)
		a.post(func() {
			ps.searching.Set(false)
			if err != nil {
				ps.searchError.Set(err.Error())
				return
			}
			ps.results.Set(results)
		})
	}()
}

func (a *App) requestPackageAction(srv model.Server, m *serverMetric, st *serverDetailState, action packageAction, packageName string) {
	ps := packagesStateFor(st)
	manager := ps.manager.Peek()
	if manager == "" || ps.busy.Peek() {
		return
	}
	name := strings.TrimSpace(packageName)
	if (action == packageActionInstall || action == packageActionRemove) && !safePackageName(name) {
		a.notify(iui.ToneDanger, "Invalid package name.")
		return
	}
	run := func() {
		a.runPackageAction(srv, m, st, manager, action, name)
	}
	if action == packageActionRefresh {
		run()
		return
	}
	managerLabel := packageManagerLabel(manager)
	var title, body, confirmLabel string
	tone := iui.ToneNeutral
	switch action {
	case packageActionUpgrade:
		title = "Upgrade all packages?"
		body = "Upgrade all available packages on this host using " + managerLabel + "."
		confirmLabel = "Upgrade packages"
	case packageActionInstall:
		title = "Install " + name + "?"
		body = "Install " + name + " on this host using " + managerLabel + "."
		confirmLabel = "Install"
	case packageActionRemove:
		title = "Remove " + name + "?"
		body = "Remove " + name + " from this host using " + managerLabel + ". This cannot be undone."
		confirmLabel = "Remove"
		tone = iui.ToneDanger
	}
	a.openConfirm(title, body, confirmLabel, tone, func() {
		a.confirmOpen.Set(false)
		run()
	})
}

func (a *App) runPackageAction(srv model.Server, m *serverMetric, st *serverDetailState, manager string, action packageAction, packageName string) {
	ps := packagesStateFor(st)
	if ps.busy.Peek() {
		return
	}
	ps.busy.Set(true)
	ps.result.Set(nil)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
		defer cancel()
		result := a.executePackageAction(ctx, srv, m, st, manager, action, packageName)
		a.post(func() {
			ps.busy.Set(false)
			ps.result.Set(&result)
			if result.Success {
				a.notify(iui.ToneSuccess, result.Summary)
				a.loadServerPackages(srv, m, st)
			} else {
				a.notify(iui.ToneDanger, result.Summary)
			}
		})
	}()
}

func truncatePackageOutput(text string) string {
	text = strings.TrimRight(text, "\r\n")
	const maxLen = 4000
	if len(text) <= maxLen {
		return text
	}
	return text[:maxLen] + "\n… output truncated"
}

func (a *App) executePackageAction(ctx context.Context, srv model.Server, m *serverMetric, st *serverDetailState, manager string, action packageAction, packageName string) packageActionResult {
	title := action.label()
	if packageName != "" {
		title += " " + packageName
	}
	fail := func(summary, command, output string) packageActionResult {
		return packageActionResult{Title: title, Summary: summary, Success: false, Command: command, Output: truncatePackageOutput(output)}
	}
	ok := func(summary, command, output string) packageActionResult {
		return packageActionResult{Title: title, Summary: summary, Success: true, Command: command, Output: truncatePackageOutput(output)}
	}

	wireName := ""
	if action == packageActionInstall || action == packageActionRemove {
		wireName = packageName
	}
	if m != nil {
		if mc := m.getDaemon(); mc != nil {
			op, err := mc.PackageAction(ctx, string(action), wireName)
			if err == nil {
				output := strings.TrimSpace(op.Stdout)
				if stderr := strings.TrimSpace(op.Stderr); stderr != "" {
					if output != "" {
						output += "\n"
					}
					output += stderr
				}
				if op.OK {
					return ok(action.label()+" completed.", "MaidCafe daemon: "+string(action), output)
				}
				return fail(action.label()+" failed: "+op.EnsureSuccess().Error(), "MaidCafe daemon: "+string(action), output)
			}
			if !maidcafe.IsRouteMissing(err) && !errors.Is(err, maidcafe.ErrRouteMissing) {
				return fail(action.label()+" failed: "+err.Error(), "MaidCafe daemon: "+string(action), "")
			}
			// Daemon older than /api/v1/packages: fall back to SSH.
		}
	}

	display := packageActionCommand(manager, action, packageName)
	prefix := ""
	if packageManagerRequiresElevation(manager) {
		prefix = rootCommandPrefix(srv.Username)
	}
	command := prefix + display
	output, rc, err := a.detailRunCaptured(ctx, srv, st, command)
	if err != nil {
		return fail(action.label()+" failed: "+err.Error(), command, output)
	}
	if rc != 0 {
		detail := strings.TrimSpace(output)
		if detail == "" {
			detail = fmt.Sprintf("The command exited with code %d.", rc)
		} else {
			detail = summarizeWebCommandOutput(output, 0)
		}
		return fail(action.label()+" failed: "+detail, command, output)
	}
	return ok(action.label()+" completed.", command, output)
}

// --- Package UI ---

func (a *App) packageResultBanner(result *packageActionResult, onDismiss func()) {
	if result == nil {
		return
	}
	p := a.colors
	bg := p.SecondaryContainer
	fg := p.OnSecondaryContainer
	icon := iui.CheckCircleIcon
	title := "Succeeded"
	if !result.Success {
		bg = p.ErrorContainer
		fg = p.OnErrorContainer
		icon = iui.ErrorIcon
		title = "Failed"
	}
	card := ui.Column().Style(s.Of(
		s.Width(s.Fill), s.Padding(10, 12), s.Gap(6),
		s.Radius(iui.RadiusControl), s.Background(bg),
	))
	card.Children(func() {
		row := ui.Row().Style(s.Of(s.Width(s.Fill), s.Align(s.Start), s.Gap(8)))
		row.Children(func() {
			icon.Element(16).Style(s.TextColor(fg), s.NoShrink(true))
			body := ui.Column().Style(s.Of(s.Grow(1), s.MinWidth(0), s.Gap(2)))
			body.Children(func() {
				ui.Text(title + ": " + result.Title).Style(s.Of(
					s.Font(uiFontSans), s.FontSize(12.5), s.FontWeight(s.Semibold), s.TextColor(fg),
				))
				ui.Text(result.Summary).Style(s.Of(
					s.Font(uiFontSans), s.FontSize(12), s.TextColor(fg), s.LineHeight(1.4),
				))
			})
			if onDismiss != nil {
				iui.IconButton("Dismiss result", iui.CloseIcon, iui.ButtonOptions{
					Kind: iui.KindQuiet, Size: iui.SizeXSmall, OnClick: onDismiss,
				})
			}
		})
		if result.Command != "" {
			ui.Text("$ " + result.Command).Style(s.Of(
				s.Font(uiFontMono), s.FontSize(11), s.TextColor(fg), s.NoWrap(true), s.Overflow(s.Clip),
			))
		}
		if strings.TrimSpace(result.Output) != "" {
			panel := ui.Column().Style(s.Of(
				s.Width(s.Fill), s.Padding(8, 10), s.Gap(2),
				s.Radius(iui.RadiusMark), s.Background(p.Container.Alpha(0.75)),
			))
			panel.Children(func() {
				ui.Text(result.Output).Style(s.Of(
					s.Font(uiFontMono), s.FontSize(11), s.TextColor(p.OnSurface), s.LineHeight(1.4),
				))
			})
		}
	})
}

func (a *App) packagesHeader(srv model.Server, m *serverMetric, st *serverDetailState, ps *packagesTabState) {
	p := a.colors
	ui.Dynamic(func() {
		status := ps.status.Get()
		source := ps.source.Get()
		loading := ps.loading.Get()
		busy := ps.busy.Get()
		if status == nil {
			return
		}
		col := ui.Column().Style(s.Of(s.Width(s.Fill), s.Padding(12, 16, 10, 16), s.Gap(8), s.NoShrink(true)))
		col.Children(func() {
			top := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.Wrap(true)))
			top.Children(func() {
				iui.InboxIcon.Element(18).Style(s.TextColor(p.Primary), s.NoShrink(true))
				if len(status.Available) > 1 {
					iui.SelectNamed(ps.manager, status.Available, packageManagerLabel,
						iui.SelectOptions{Label: "Package manager", Size: iui.FieldSmall}).
						Style(s.Width(200), s.NoShrink(true)).
						OnChange(func() {
							ps.results.Set(nil)
							ps.searchError.Set("")
							a.loadServerPackages(srv, m, st)
						})
				} else {
					ui.Text(packageManagerLabel(status.Manager)).Style(s.Of(
						s.Font(uiFontSans), s.FontSize(14), s.FontWeight(s.Semibold), s.TextColor(p.OnSurface),
					))
				}
				if source != "" {
					ui.Text(source).Style(s.Of(
						s.Font(uiFontSans), s.FontSize(11), s.FontWeight(s.Medium), s.TextColor(p.OnSurfaceVariant),
					))
				}
				ui.Box().Style(s.Grow(1))
				if loading {
					ui.Spinner().Style(s.Width(16), s.Height(16), s.TextColor(p.Primary), s.NoShrink(true))
				}
				iui.Button("Refresh indexes", iui.ButtonOptions{
					Kind: iui.KindQuiet, Size: iui.SizeSmall, Disabled: busy,
					OnClick: func() { a.requestPackageAction(srv, m, st, packageActionRefresh, "") },
				})
				iui.IconButton("Refresh packages", iui.RefreshIcon, iui.ButtonOptions{
					Kind: iui.KindQuiet, Size: iui.SizeSmall, Disabled: loading,
					OnClick: func() { a.loadServerPackages(srv, m, st) },
				})
				if len(status.Outdated) > 0 {
					iui.Button("Upgrade all", iui.ButtonOptions{
						Kind: iui.KindOutline, Size: iui.SizeSmall, Disabled: busy,
						OnClick: func() { a.requestPackageAction(srv, m, st, packageActionUpgrade, "") },
					})
				}
			})
			metrics := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(24), s.Align(s.Center)))
			metrics.Children(func() {
				installed := "—"
				if status.Installed != nil {
					installed = strconv.Itoa(*status.Installed)
				}
				metric := func(value, label string) {
					col := ui.Column().Style(s.Of(s.Gap(1)))
					col.Children(func() {
						ui.Text(value).Style(s.Of(
							s.Font(uiFontSans), s.FontSize(16), s.FontWeight(s.Semibold), s.TextColor(p.OnSurface),
						))
						ui.Text(label).Style(s.Of(
							s.Font(uiFontSans), s.FontSize(11), s.TextColor(p.OnSurfaceVariant),
						))
					})
				}
				metric(installed, "Installed packages")
				metric(strconv.Itoa(len(status.Outdated)), "Updates available")
			})
			searchRow := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)))
			searchRow.Children(func() {
				field := iui.SearchField(ps.query, iui.SearchOptions{
					Placeholder: "Find a package by name or prefix",
					Size:        iui.SizeSmall,
				})
				field.Style(s.Grow(1), s.MinWidth(0))
				field.Input.OnSubmit(func() { a.triggerPackageSearch(srv, st) })
				iui.IconButton("Search packages", iui.SearchIcon, iui.ButtonOptions{
					Kind: iui.KindPrimary, Size: iui.SizeSmall,
					OnClick: func() { a.triggerPackageSearch(srv, st) },
				})
			})
		})
	})
}

func (a *App) detailPackagesTab(srv model.Server, m *serverMetric, st *serverDetailState) {
	p := a.colors
	ps := packagesStateFor(st)
	root := ui.Column().Style(s.Of(s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0)))
	root.Children(func() {
		a.packagesHeader(srv, m, st, ps)
		iui.ScrollView(iui.ScrollOptions{Color: p.Container}, func() {
			ui.Dynamic(func() {
				loading := ps.loading.Get()
				errMsg := ps.error.Get()
				status := ps.status.Get()
				query := strings.TrimSpace(ps.query.Get())
				searching := ps.searching.Get()
				searchErr := ps.searchError.Get()
				results := ps.results.Get()
				result := ps.result.Get()
				busy := ps.busy.Get()

				wrap := ui.Column().Style(s.Of(s.Width(s.Fill), s.Padding(0, 16, 16, 16), s.Gap(8)))
				wrap.Children(func() {
					if result != nil {
						a.packageResultBanner(result, func() { ps.result.Set(nil) })
					}
					if loading && status == nil {
						ui.Row().Style(s.Of(s.Padding(24), s.Justify(s.Center), s.Align(s.Center), s.Gap(8))).Children(func() {
							ui.Spinner().Style(s.Width(18), s.Height(18), s.TextColor(p.Primary))
							ui.Text("Inspecting package managers…").Style(s.FontSize(13), s.TextColor(p.OnSurfaceVariant))
						})
						return
					}
					if errMsg != "" && status == nil {
						iui.EmptyState(iui.EmptyStateOptions{
							Icon:  iui.InboxIcon,
							Title: "Packages unavailable",
							Body:  errMsg,
							Action: func() {
								a.tonalButton("Retry", iui.RefreshIcon, func() { a.loadServerPackages(srv, m, st) })
							},
						})
						return
					}
					if status == nil {
						iui.EmptyState(iui.EmptyStateOptions{
							Icon:  iui.InboxIcon,
							Title: "Packages not loaded",
							Body:  "Detect supported package managers on this host.",
							Action: func() {
								a.tonalButton("Load packages", iui.RefreshIcon, func() { a.loadServerPackages(srv, m, st) })
							},
						})
						return
					}
					if len(status.Available) == 0 {
						iui.EmptyState(iui.EmptyStateOptions{
							Icon:  iui.InboxIcon,
							Title: "No supported package manager found",
							Body:  "None of apt, dnf, yum, pacman, zypper, apk, xbps or Homebrew was found on PATH.",
							Action: func() {
								a.tonalButton("Refresh", iui.RefreshIcon, func() { a.loadServerPackages(srv, m, st) })
							},
						})
						return
					}
					if errMsg != "" {
						iui.Note(iui.ToneDanger, errMsg)
					}
					if busy {
						ui.Row().Style(s.Of(s.Gap(8), s.Align(s.Center))).Children(func() {
							ui.Spinner().Style(s.Width(14), s.Height(14), s.TextColor(p.Primary))
							ui.Text("Running package action…").Style(s.FontSize(12), s.TextColor(p.OnSurfaceVariant))
						})
					}
					switch {
					case searching:
						ui.Row().Style(s.Of(s.Padding(24), s.Justify(s.Center), s.Align(s.Center), s.Gap(8))).Children(func() {
							ui.Spinner().Style(s.Width(18), s.Height(18), s.TextColor(p.Primary))
							ui.Text("Searching packages…").Style(s.FontSize(13), s.TextColor(p.OnSurfaceVariant))
						})
					case searchErr != "":
						iui.EmptyState(iui.EmptyStateOptions{
							Icon:  iui.ErrorIcon,
							Title: "Search failed",
							Body:  searchErr,
							Action: func() {
								a.tonalButton("Retry", iui.RefreshIcon, func() { a.triggerPackageSearch(srv, st) })
							},
						})
					case len(results) > 0:
						ui.Text("Results (" + strconv.Itoa(len(results)) + ")").Style(s.Of(
							s.Font(uiFontSans), s.FontSize(12), s.FontWeight(s.Semibold),
							s.TextColor(p.OnSurfaceVariant), s.Padding(4, 4),
						))
						for _, item := range results {
							item := item
							row := ui.Row().Style(s.Of(
								s.Width(s.Fill), s.Padding(8, 10), s.Gap(10), s.Align(s.Center),
								s.Radius(iui.RadiusMark),
								s.Hover(s.Background(p.ContainerHigh.Alpha(0.6))),
							))
							row.Children(func() {
								icon := iui.InboxIcon
								iconColor := p.OnSurfaceVariant
								if item.Installed {
									icon = iui.CheckCircleIcon
									iconColor = p.Primary
								}
								icon.Element(16).Style(s.TextColor(iconColor), s.NoShrink(true))
								info := ui.Column().Style(s.Of(s.Grow(1), s.MinWidth(0), s.Gap(2)))
								info.Children(func() {
									top := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.Wrap(true)))
									top.Children(func() {
										ui.Text(item.Name).Style(s.Of(
											s.Font(uiFontMono), s.FontSize(13), s.FontWeight(s.Medium),
											s.TextColor(p.OnSurface), s.NoWrap(true), s.Overflow(s.Clip),
										))
										if item.Version != "" {
											ui.Text(item.Version).Style(s.Of(
												s.Font(uiFontMono), s.FontSize(11), s.TextColor(p.OnSurfaceVariant),
											))
										}
										if item.Installed {
											iui.Chip("installed")
										}
									})
									if item.Description != "" {
										ui.Text(item.Description).Style(s.Of(
											s.Font(uiFontSans), s.FontSize(12), s.TextColor(p.OnSurfaceVariant),
											s.NoWrap(true), s.Overflow(s.Clip),
										))
									}
								})
								if item.Installed {
									iui.IconButton("Remove "+item.Name, iui.DeleteIcon, iui.ButtonOptions{
										Kind: iui.KindQuiet, Size: iui.SizeSmall,
										OnClick: func() {
											a.requestPackageAction(srv, m, st, packageActionRemove, item.Name)
										},
									})
								} else {
									iui.IconButton("Install "+item.Name, iui.AddIcon, iui.ButtonOptions{
										Kind: iui.KindQuiet, Size: iui.SizeSmall,
										OnClick: func() {
											a.requestPackageAction(srv, m, st, packageActionInstall, item.Name)
										},
									})
								}
							})
						}
					case query != "":
						iui.EmptyState(iui.EmptyStateOptions{
							Icon:  iui.SearchOffIcon,
							Title: "No matching packages",
							Body:  "No package matches \"" + query + "\".",
						})
					case len(status.Outdated) > 0:
						ui.Text("Updates available (" + strconv.Itoa(len(status.Outdated)) + ")").Style(s.Of(
							s.Font(uiFontSans), s.FontSize(12), s.FontWeight(s.Semibold),
							s.TextColor(p.OnSurfaceVariant), s.Padding(4, 4),
						))
						for _, name := range status.Outdated {
							name := name
							row := ui.Row().Style(s.Of(
								s.Width(s.Fill), s.Padding(8, 10), s.Gap(10), s.Align(s.Center),
								s.Radius(iui.RadiusMark),
								s.Hover(s.Background(p.ContainerHigh.Alpha(0.6))),
							))
							row.Children(func() {
								iui.RefreshIcon.Element(16).Style(s.TextColor(p.OnSurfaceVariant), s.NoShrink(true))
								info := ui.Column().Style(s.Of(s.Grow(1), s.MinWidth(0), s.Gap(2)))
								info.Children(func() {
									ui.Text(name).Style(s.Of(
										s.Font(uiFontMono), s.FontSize(13), s.TextColor(p.OnSurface),
										s.NoWrap(true), s.Overflow(s.Clip),
									))
									ui.Text("Update available").Style(s.Of(
										s.Font(uiFontSans), s.FontSize(11), s.TextColor(p.OnSurfaceVariant),
									))
								})
							})
						}
					default:
						iui.EmptyState(iui.EmptyStateOptions{
							Icon:  iui.CheckCircleIcon,
							Title: "Up to date",
							Body:  "No package updates were reported for " + packageManagerLabel(status.Manager) + ".",
							Action: func() {
								a.tonalButton("Refresh", iui.RefreshIcon, func() { a.loadServerPackages(srv, m, st) })
							},
						})
					}
				})
			})
		})
	})
}
