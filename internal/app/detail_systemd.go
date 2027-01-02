package app

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"maidkit/internal/model"

	"src.solsynth.dev/islandui/iuf/blueprints/iui"
	s "src.solsynth.dev/islandui/iuf/style"
	"src.solsynth.dev/islandui/iuf/ui"
)

// systemdUnit mirrors Flutter's SystemdUnit model: one host-level service unit.
type systemdUnit struct {
	Name          string
	LoadState     string
	ActiveState   string
	SubState      string
	Description   string
	UnitFileState string
}

func (u systemdUnit) isActive() bool { return strings.ToLower(u.ActiveState) == "active" }
func (u systemdUnit) isFailed() bool { return strings.ToLower(u.ActiveState) == "failed" }
func (u systemdUnit) isInactive() bool {
	state := strings.ToLower(u.ActiveState)
	return state == "inactive" || state == "failed" || state == "dead"
}
func (u systemdUnit) isEnabled() bool {
	state := strings.ToLower(u.UnitFileState)
	return state == "enabled" || state == "enabled-runtime"
}
func (u systemdUnit) isDisabled() bool {
	state := strings.ToLower(u.UnitFileState)
	return state == "disabled" || state == "disabled-runtime"
}
func (u systemdUnit) canEnable() bool  { return u.isDisabled() }
func (u systemdUnit) canDisable() bool { return u.isEnabled() }

// statusLabel is the short chip label: failed, running, inactive, …
func (u systemdUnit) statusLabel() string {
	if u.isFailed() {
		return "failed"
	}
	if u.isActive() {
		if sub := strings.TrimSpace(u.SubState); sub != "" {
			return sub
		}
		return "active"
	}
	if active := strings.TrimSpace(u.ActiveState); active != "" {
		return active
	}
	return "unknown"
}

func (u systemdUnit) enablementLabel() string {
	if state := strings.TrimSpace(u.UnitFileState); state != "" {
		return state
	}
	return "—"
}

// systemdSnapshot is the result of probing systemd on a host.
type systemdSnapshot struct {
	Available bool
	Units     []systemdUnit
	Error     string
}

func (snap systemdSnapshot) activeCount() int {
	n := 0
	for _, u := range snap.Units {
		if u.isActive() {
			n++
		}
	}
	return n
}

func (snap systemdSnapshot) failedCount() int {
	n := 0
	for _, u := range snap.Units {
		if u.isFailed() {
			n++
		}
	}
	return n
}

// systemdProbeScript mirrors Flutter's SSH probe: unprivileged list calls so
// key-only sessions without passwordless sudo can still browse.
const systemdProbeScript = `sh -c 'if ! command -v systemctl >/dev/null 2>&1; then echo --NOSYSTEMD--; exit 0; fi; echo --UNITS--; systemctl list-units --type=service --all --no-pager --plain --no-legend 2>/dev/null || true; echo --FILES--; systemctl list-unit-files --type=service --no-pager --plain --no-legend 2>/dev/null || true'`

var (
	systemdUnitNamePattern = regexp.MustCompile(`^[A-Za-z0-9:._@\\-]+\.service$`)
	systemdGlyphPattern    = regexp.MustCompile(`^[●○*]+\s*`)
	systemdListUnitPattern = regexp.MustCompile(`^(\S+\.service)\s+(\S+)\s+(\S+)\s+(\S+)\s*(.*)$`)
)

var criticalSystemdUnits = map[string]bool{
	"sshd.service":             true,
	"ssh.service":              true,
	"networkmanager.service":   true,
	"networking.service":       true,
	"systemd-networkd.service": true,
	"systemd-resolved.service": true,
	"dbus.service":             true,
	"dbus-broker.service":      true,
	"firewalld.service":        true,
	"ufw.service":              true,
	"nftables.service":         true,
}

func isValidSystemdUnitName(name string) bool {
	return systemdUnitNamePattern.MatchString(strings.TrimSpace(name))
}

// isCriticalSystemdUnit reports units that stopping/disabling can strand
// remote access or networking.
func isCriticalSystemdUnit(name string) bool {
	base := strings.ToLower(strings.TrimSpace(name))
	if criticalSystemdUnits[base] {
		return true
	}
	return strings.HasPrefix(base, "sshd@") || strings.HasPrefix(base, "ssh@")
}

// normalizeSystemdUnitName adds `.service` when no unit type is present.
func normalizeSystemdUnitName(raw string) string {
	name := strings.TrimSpace(raw)
	if name == "" || strings.Contains(name, ".") {
		return name
	}
	return name + ".service"
}

// parseSystemdListUnits parses
// `systemctl list-units --type=service --all --plain --no-legend`.
func parseSystemdListUnits(output string) map[string]systemdUnit {
	result := map[string]systemdUnit{}
	for _, rawLine := range strings.Split(output, "\n") {
		line := strings.TrimRight(rawLine, " \t\r")
		if line == "" {
			continue
		}
		// Leading ● / ○ glyphs on some versions.
		line = strings.TrimLeft(systemdGlyphPattern.ReplaceAllString(line, ""), " \t")
		if strings.HasPrefix(line, "UNIT ") || strings.HasPrefix(line, "LOAD ") {
			continue
		}
		match := systemdListUnitPattern.FindStringSubmatch(line)
		if match == nil {
			continue
		}
		name := match[1]
		if !isValidSystemdUnitName(name) {
			continue
		}
		result[name] = systemdUnit{
			Name:        name,
			LoadState:   match[2],
			ActiveState: match[3],
			SubState:    match[4],
			Description: strings.TrimSpace(match[5]),
		}
	}
	return result
}

// parseSystemdListUnitFiles parses
// `systemctl list-unit-files --type=service --plain --no-legend`.
func parseSystemdListUnitFiles(output string) map[string]string {
	result := map[string]string{}
	for _, rawLine := range strings.Split(output, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "UNIT FILE") || strings.HasPrefix(line, "STATE ") {
			continue
		}
		parts := strings.Fields(line)
		if len(parts) < 2 {
			continue
		}
		name := parts[0]
		if !strings.HasSuffix(name, ".service") || !isValidSystemdUnitName(name) {
			continue
		}
		result[name] = parts[1]
	}
	return result
}

func systemdUnitRank(u systemdUnit) int {
	if u.isFailed() {
		return 0
	}
	if u.isActive() {
		return 1
	}
	return 2
}

// mergeSystemdListings merges list-units and list-unit-files into a sorted
// unit list: failed first, then active, then name.
func mergeSystemdListings(listUnitsOutput, listUnitFilesOutput string) []systemdUnit {
	units := parseSystemdListUnits(listUnitsOutput)
	files := parseSystemdListUnitFiles(listUnitFilesOutput)

	// Include enabled-but-inactive units that only appear in unit-files.
	for name, state := range files {
		if existing, ok := units[name]; ok {
			existing.UnitFileState = state
			units[name] = existing
		} else {
			units[name] = systemdUnit{
				Name:          name,
				LoadState:     "not-found",
				ActiveState:   "inactive",
				SubState:      "dead",
				UnitFileState: state,
			}
		}
	}

	list := make([]systemdUnit, 0, len(units))
	for _, u := range units {
		list = append(list, u)
	}
	sort.SliceStable(list, func(i, j int) bool {
		ri, rj := systemdUnitRank(list[i]), systemdUnitRank(list[j])
		if ri != rj {
			return ri < rj
		}
		return strings.ToLower(list[i].Name) < strings.ToLower(list[j].Name)
	})
	return list
}

// parseSystemdProbeOutput reads the sectioned systemd probe script output.
func parseSystemdProbeOutput(stdout string) systemdSnapshot {
	if strings.Contains(stdout, "--NOSYSTEMD--") {
		return systemdSnapshot{
			Available: false,
			Error:     "systemctl was not found on this host (systemd may be absent).",
		}
	}
	section := func(name string) string {
		marker := "--" + name + "--"
		start := strings.Index(stdout, marker)
		if start < 0 {
			return ""
		}
		body := stdout[start+len(marker):]
		if next := strings.Index(body, "\n--"); next >= 0 {
			body = body[:next]
		}
		return strings.TrimSpace(body)
	}
	units := mergeSystemdListings(section("UNITS"), section("FILES"))
	return systemdSnapshot{Available: true, Units: units}
}

// shellSingleQuote quotes a value as one POSIX shell word.
func shellSingleQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'"
}

// detailRunCommand runs one remote command for a detail tab, preferring the
// live metrics SSH connection and otherwise dialing on demand.
func (a *App) detailRunCommand(ctx context.Context, srv model.Server, st *serverDetailState, cmd string) (string, error) {
	if st != nil && st.exec != nil {
		return st.exec(ctx, srv, cmd)
	}
	if m := a.metricFor(srv.ID); m.getConn() != nil {
		return m.getConn().Run(ctx, cmd)
	}
	conn, err := a.dialer().connect(ctx, srv)
	if err != nil {
		return "", err
	}
	defer conn.Close()
	return conn.Run(ctx, cmd)
}

func rootCommandPrefix(username string) string {
	if strings.TrimSpace(username) == "root" {
		return ""
	}
	return "sudo -n "
}

// systemdActionCommand builds the systemctl command for a validated unit.
func systemdActionCommand(username, action, unit string) (string, error) {
	name := normalizeSystemdUnitName(unit)
	if !isValidSystemdUnitName(name) {
		return "", fmt.Errorf("invalid systemd unit name: %q", unit)
	}
	switch action {
	case "start", "stop", "restart", "reload", "enable", "disable":
	default:
		return "", fmt.Errorf("unsupported systemd action: %q", action)
	}
	return rootCommandPrefix(username) + "systemctl " + action + " " + shellSingleQuote(name), nil
}

func systemdPastLabel(action string) string {
	switch action {
	case "start":
		return "Started"
	case "stop":
		return "Stopped"
	case "restart":
		return "Restarted"
	case "reload":
		return "Reloaded"
	case "enable":
		return "Enabled"
	case "disable":
		return "Disabled"
	default:
		return capitalize(action)
	}
}

func systemdActionDestructive(action string) bool {
	return action == "stop" || action == "disable"
}

// systemdConfirmMessage mirrors Flutter's per-action confirmation copy.
func systemdConfirmMessage(unit systemdUnit, action string, critical bool) string {
	var base string
	switch action {
	case "start":
		base = fmt.Sprintf("Start %s on this host?", unit.Name)
	case "stop":
		base = fmt.Sprintf("Stop %s on this host? Active connections handled by it will be dropped.", unit.Name)
	case "restart":
		base = fmt.Sprintf("Restart %s on this host? Connections may drop while it restarts.", unit.Name)
	case "reload":
		base = fmt.Sprintf("Reload %s on this host?", unit.Name)
	case "enable":
		base = fmt.Sprintf("Enable %s to start automatically on boot?", unit.Name)
	case "disable":
		base = fmt.Sprintf("Disable %s from starting automatically on boot?", unit.Name)
	default:
		base = fmt.Sprintf("Run systemctl %s on %s from this server.", action, unit.Name)
	}
	if critical && (action == "stop" || action == "restart" || action == "disable") {
		base += " This unit is critical for remote access or networking; stopping or disabling it may lock you out."
	}
	return base
}

// systemdUnitStatusCommand builds the status read command for a unit.
func systemdUnitStatusCommand(username, unit string) (string, error) {
	name := normalizeSystemdUnitName(unit)
	if !isValidSystemdUnitName(name) {
		return "", fmt.Errorf("invalid systemd unit name: %q", unit)
	}
	return rootCommandPrefix(username) + "systemctl status " + shellSingleQuote(name) + " --no-pager -l -n 30", nil
}

// systemdUnitLogsCommand builds the journal read command for a unit.
func systemdUnitLogsCommand(username, unit string, lines int) (string, error) {
	name := normalizeSystemdUnitName(unit)
	if !isValidSystemdUnitName(name) {
		return "", fmt.Errorf("invalid systemd unit name: %q", unit)
	}
	if lines <= 0 {
		lines = 200
	}
	return rootCommandPrefix(username) + fmt.Sprintf("journalctl -u %s -n %d --no-pager -o short-iso", shellSingleQuote(name), lines), nil
}

// loadServerSystemd probes systemd over SSH and parses the unit list.
func (a *App) loadServerSystemd(srv model.Server, st *serverDetailState) {
	if st.svcLoading.Peek() {
		return
	}
	st.svcLoading.Set(true)
	st.svcError.Set("")
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		defer cancel()
		out, err := a.detailRunCommand(ctx, srv, st, systemdProbeScript)
		a.post(func() {
			st.svcLoading.Set(false)
			if err != nil {
				st.svcError.Set(err.Error())
				return
			}
			snap := parseSystemdProbeOutput(out)
			st.svcSnapshot.Set(&snap)
		})
	}()
}

// requestSystemdAction confirms destructive, restart, enable and critical-unit
// actions before running the systemctl verb and refreshing the unit list.
func (a *App) requestSystemdAction(srv model.Server, st *serverDetailState, unit systemdUnit, action string) {
	critical := isCriticalSystemdUnit(unit.Name)
	destructive := systemdActionDestructive(action)
	needsConfirm := destructive || action == "restart" || action == "enable" || critical
	if !needsConfirm {
		a.runSystemdAction(srv, st, unit, action)
		return
	}
	title := fmt.Sprintf("%s %s?", capitalize(action), unit.Name)
	body := systemdConfirmMessage(unit, action, critical)
	tone := iui.ToneNeutral
	if destructive || action == "restart" {
		tone = iui.ToneDanger
	}
	a.openConfirm(title, body, capitalize(action)+" service", tone, func() {
		a.confirmOpen.Set(false)
		a.runSystemdAction(srv, st, unit, action)
	})
}

func (a *App) runSystemdAction(srv model.Server, st *serverDetailState, unit systemdUnit, action string) {
	if st.svcBusy.Peek() != "" {
		return
	}
	cmd, err := systemdActionCommand(srv.Username, action, unit.Name)
	if err != nil {
		a.notify(iui.ToneDanger, err.Error())
		return
	}
	st.svcBusy.Set(unit.Name)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		_, runErr := a.detailRunCommand(ctx, srv, st, cmd)
		a.post(func() {
			st.svcBusy.Set("")
			if runErr != nil {
				a.notify(iui.ToneDanger, fmt.Sprintf("%s %s failed: %v", capitalize(action), unit.Name, runErr))
				return
			}
			a.notify(iui.ToneSuccess, fmt.Sprintf("%s %s", systemdPastLabel(action), unit.Name))
			a.loadServerSystemd(srv, st)
		})
	}()
}

func (a *App) detailSystemdTab(srv model.Server, st *serverDetailState) {
	p := a.colors
	ss := systemdStateFor(st)
	col := ui.Column().Style(s.Of(
		tabBodyMotion, s.Enter(s.Opacity(0), s.Y(4)), s.Exit(s.Opacity(0)),
		s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0),
	))
	col.Children(func() {
		// Toolbar: filter + refresh.
		bar := ui.Row().Style(s.Of(s.Width(s.Fill), s.Padding(12, 16), s.Gap(8), s.Align(s.Center), s.NoShrink(true)))
		bar.Children(func() {
			iui.SearchField(st.svcQuery, iui.SearchOptions{
				Placeholder: "Filter services by name or description",
				Size:        iui.SizeSmall,
			}).Style(s.Grow(1), s.MinWidth(0))
			ui.Dynamic(func() {
				if st.svcBusy.Get() != "" {
					a.appSpinner(16)
				}
			})
			ui.Dynamic(func() {
				iui.IconButton("Refresh services", iui.RefreshIcon, iui.ButtonOptions{
					Kind: iui.KindQuiet, Size: iui.SizeSmall,
					Disabled: st.svcLoading.Get(),
					OnClick:  func() { a.loadServerSystemd(srv, st) },
				})
			})
		})

		iui.ScrollView(iui.ScrollOptions{Color: p.Container}, func() {
			ui.Dynamic(func() {
				loading := st.svcLoading.Get()
				errMsg := st.svcError.Get()
				snap := st.svcSnapshot.Get()
				query := strings.ToLower(strings.TrimSpace(st.svcQuery.Get()))
				busyUnit := st.svcBusy.Get()
				filter := ss.filter.Get()

				wrap := ui.Column().Style(s.Of(s.Width(s.Fill), s.Padding(0, 16, 16, 16), s.Gap(4)))
				wrap.Children(func() {
					if loading && snap == nil {
						ui.Row().Style(s.Of(s.Padding(24), s.Justify(s.Center), s.Align(s.Center), s.Gap(8))).Children(func() {
							a.appSpinner(18)
							ui.Text("Loading services…").Style(s.FontSize(13), s.TextColor(p.OnSurfaceVariant))
						})
						return
					}
					if errMsg != "" && snap == nil {
						iui.EmptyState(iui.EmptyStateOptions{
							Icon:  iui.SettingsIcon,
							Title: "Services unavailable",
							Body:  errMsg,
							Action: func() {
								a.tonalButton("Retry", iui.RefreshIcon, func() { a.loadServerSystemd(srv, st) })
							},
						})
						return
					}
					if snap == nil {
						iui.EmptyState(iui.EmptyStateOptions{
							Icon:  iui.SettingsIcon,
							Title: "Services not loaded",
							Body:  "Load the systemd service units reported by this host.",
							Action: func() {
								a.tonalButton("Load services", iui.RefreshIcon, func() { a.loadServerSystemd(srv, st) })
							},
						})
						return
					}
					if !snap.Available {
						body := snap.Error
						if body == "" {
							body = "systemctl is not available on this host."
						}
						iui.EmptyState(iui.EmptyStateOptions{
							Icon:  iui.SettingsIcon,
							Title: "systemd services unavailable",
							Body:  body,
							Action: func() {
								a.tonalButton("Refresh", iui.RefreshIcon, func() { a.loadServerSystemd(srv, st) })
							},
						})
						return
					}

					if errMsg != "" {
						iui.Note(iui.ToneDanger, errMsg)
					}
					if len(snap.Units) == 0 {
						iui.EmptyState(iui.EmptyStateOptions{
							Icon:  iui.SettingsIcon,
							Title: "No systemd services found",
							Body:  "This host did not report any service units.",
							Action: func() {
								a.tonalButton("Refresh", iui.RefreshIcon, func() { a.loadServerSystemd(srv, st) })
							},
						})
						return
					}

					// Summary line: counts + name/description filter.
					ui.Text(fmt.Sprintf("%d active · %d failed · %d total", snap.activeCount(), snap.failedCount(), len(snap.Units))).Style(s.Of(
						s.Font(uiFontSans), s.FontSize(12), s.TextColor(p.OnSurfaceVariant), s.Padding(4, 6),
					))

					// Filter chips: All / Active / Failed / Inactive, with counts.
					chips := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(6), s.Wrap(true), s.Align(s.Center), s.Padding(0, 6)))
					chips.Children(func() {
						filters := systemdFilterLabels(*snap)
						for _, f := range filters {
							f := f
							selected := filter == f.ID
							if filter == "" && f.ID == systemdFilterAll {
								selected = true
							}
							a.runtimeToggleChip(f.Label, selected, func() {
								ss.filter.Set(f.ID)
							})
						}
					})

					shown := 0
					for _, u := range snap.Units {
						u := u
						if !systemdUnitMatchesFilter(u, filter) {
							continue
						}
						if query != "" {
							hay := strings.ToLower(u.Name + " " + u.Description)
							if !strings.Contains(hay, query) {
								continue
							}
						}
						shown++
						row := ui.Row().Style(s.Of(
							s.Width(s.Fill), s.Padding(8, 10), s.Gap(10), s.Align(s.Center),
							s.Radius(iui.RadiusMark),
							s.Hover(s.Background(p.ContainerHigh.Alpha(0.6))),
						))
						row.Children(func() {
							statusIcon := iui.SettingsIcon
							statusColor := p.OnSurfaceVariant
							if u.isFailed() {
								statusIcon = iui.ErrorIcon
								statusColor = p.Error
							} else if u.isActive() {
								statusIcon = iui.CheckCircleIcon
								statusColor = p.Primary
							}
							statusIcon.Element(16).Style(s.TextColor(statusColor), s.NoShrink(true))
							info := ui.Column().Style(s.Of(s.Grow(1), s.MinWidth(0), s.Gap(2)))
							info.Children(func() {
								ui.Text(u.Name).Style(s.Of(
									s.Font(uiFontMono), s.FontSize(13), s.TextColor(p.OnSurface),
									s.NoWrap(true), s.Overflow(s.Clip),
								))
								meta := u.statusLabel() + " · " + u.enablementLabel()
								if u.Description != "" {
									meta += " · " + u.Description
								}
								ui.Text(meta).Style(s.Of(
									s.Font(uiFontSans), s.FontSize(12), s.TextColor(p.OnSurfaceVariant),
									s.NoWrap(true), s.Overflow(s.Clip),
								))
							})
							switch {
							case busyUnit == u.Name:
								a.appSpinner(16)
							case busyUnit != "":
								// Another unit action is in flight.
							default:
								if !u.isActive() {
									iui.IconButton("Start "+u.Name, iui.PlayCircleIcon, iui.ButtonOptions{
										Kind: iui.KindQuiet, Size: iui.SizeSmall,
										OnClick: func() { a.requestSystemdAction(srv, st, u, "start") },
									})
								} else {
									iui.IconButton("Stop "+u.Name, iui.StopIcon, iui.ButtonOptions{
										Kind: iui.KindQuiet, Size: iui.SizeSmall,
										OnClick: func() { a.requestSystemdAction(srv, st, u, "stop") },
									})
									iui.IconButton("Restart "+u.Name, iui.ResetIcon, iui.ButtonOptions{
										Kind: iui.KindQuiet, Size: iui.SizeSmall,
										OnClick: func() { a.requestSystemdAction(srv, st, u, "restart") },
									})
									iui.IconButton("Reload "+u.Name, iui.SyncIcon, iui.ButtonOptions{
										Kind: iui.KindQuiet, Size: iui.SizeSmall,
										OnClick: func() { a.requestSystemdAction(srv, st, u, "reload") },
									})
								}
								if u.canEnable() {
									iui.IconButton("Enable "+u.Name, iui.CheckCircleIcon, iui.ButtonOptions{
										Kind: iui.KindQuiet, Size: iui.SizeSmall,
										OnClick: func() { a.requestSystemdAction(srv, st, u, "enable") },
									})
								}
								if u.canDisable() {
									iui.IconButton("Disable "+u.Name, iui.CancelIcon, iui.ButtonOptions{
										Kind: iui.KindQuiet, Size: iui.SizeSmall,
										OnClick: func() { a.requestSystemdAction(srv, st, u, "disable") },
									})
								}
								iui.IconButton("Status "+u.Name, iui.InfoIcon, iui.ButtonOptions{
									Kind: iui.KindQuiet, Size: iui.SizeSmall,
									OnClick: func() { a.openSystemdUnitSheet(srv, st, u, systemdSheetStatus) },
								})
								iui.IconButton("Logs "+u.Name, iui.TerminalIcon, iui.ButtonOptions{
									Kind: iui.KindQuiet, Size: iui.SizeSmall,
									OnClick: func() { a.openSystemdUnitSheet(srv, st, u, systemdSheetLogs) },
								})
							}
						})
					}
					if shown == 0 {
						iui.EmptyState(iui.EmptyStateOptions{
							Icon:  iui.SearchOffIcon,
							Title: "No matching services",
							Body:  "No service unit matches the current filter.",
						})
					}
				})
			})
		})
	})
	a.systemdUnitDialog(srv, st, ss)
}
