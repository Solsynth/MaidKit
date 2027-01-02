package app

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"maidkit/internal/model"

	"src.solsynth.dev/islandui/iuf/blueprints/iui"
	s "src.solsynth.dev/islandui/iuf/style"
	"src.solsynth.dev/islandui/iuf/ui"
)

// firewallBackend mirrors Flutter's FirewallBackend.
type firewallBackend int

const (
	firewallUFW firewallBackend = iota
	firewallFirewalld
	firewallNftables
	firewallIptables
	firewallNone
)

func (b firewallBackend) label() string {
	switch b {
	case firewallUFW:
		return "UFW"
	case firewallFirewalld:
		return "firewalld"
	case firewallNftables:
		return "nftables"
	case firewallIptables:
		return "iptables"
	default:
		return "None"
	}
}

func (b firewallBackend) supportsRuleEditing() bool {
	return b == firewallUFW || b == firewallFirewalld
}

// firewallAction mirrors Flutter's FirewallAction.
type firewallAction int

const (
	firewallAllow firewallAction = iota
	firewallDeny
	firewallReject
	firewallDrop
)

func (a firewallAction) label() string {
	switch a {
	case firewallAllow:
		return "ALLOW"
	case firewallDeny:
		return "DENY"
	case firewallReject:
		return "REJECT"
	default:
		return "DROP"
	}
}

// firewallRule mirrors Flutter's FirewallRule.
type firewallRule struct {
	ID          string
	Display     string
	Action      *firewallAction
	Direction   string
	Port        string
	Protocol    string
	Source      string
	Destination string
	Enabled     bool
	Zone        string
}

// firewallStatus mirrors Flutter's FirewallStatus.
type firewallStatus struct {
	Backend         firewallBackend
	Active          bool
	Rules           []firewallRule
	DefaultIncoming string
	DefaultOutgoing string
	Zones           []string
	Error           string
	RawStatus       string
}

// firewallProbeScript detects the host firewall in one exec, preferring the
// friendliest management CLIs first (UFW, firewalld, nftables, iptables). Each
// read is followed by its own exit code marker so a failed sudo or unreadable
// status is surfaced instead of silently looking inactive.
const firewallProbeScript = `sh -c '
P=""
if [ "$(id -u)" -ne 0 ]; then P="sudo -n "; fi
if command -v ufw >/dev/null 2>&1; then
  echo --BACKEND--; echo "ufw"
  echo --UFW-NUMBERED--
  $P ufw status numbered 2>&1; echo "--RC--$?"
  echo --UFW-VERBOSE--
  $P ufw status verbose 2>&1; echo "--RC--$?"
elif command -v firewall-cmd >/dev/null 2>&1; then
  echo --BACKEND--; echo "firewalld"
  echo --STATE--
  $P firewall-cmd --state 2>&1; echo "--RC--$?"
  echo --LIST--
  $P firewall-cmd --list-all 2>&1; echo "--RC--$?"
elif command -v nft >/dev/null 2>&1; then
  echo --BACKEND--; echo "nftables"
  echo --RULESET--
  $P nft list ruleset 2>&1; echo "--RC--$?"
elif command -v iptables >/dev/null 2>&1; then
  echo --BACKEND--; echo "iptables"
  echo --RULES--
  $P iptables -L -n -v --line-numbers 2>&1; echo "--RC--$?"
else
  echo --NOFIREWALL--
fi
'`

var (
	ufwNumberedPattern   = regexp.MustCompile(`^\s*\[\s*(\d+)\s*\]\s+(.+)$`)
	ufwANSIPattern       = regexp.MustCompile(`\x1b\[[0-9;]*[A-Za-z]`)
	ufwDefaultPattern    = regexp.MustCompile(`(?i)Default:\s*(\w+)\s*\(incoming\),\s*(\w+)\s*\(outgoing\)`)
	ufwColumnSplit       = regexp.MustCompile(`\s{2,}`)
	firewalldZonePattern = regexp.MustCompile(`(?m)^(\S+)\s*\(active\)`)
	firewalldPortPattern = regexp.MustCompile(`(?m)ports:\s*(.*)$`)
	firewalldSvcPattern  = regexp.MustCompile(`(?m)services:\s*(.*)$`)
	iptablesRulePattern  = regexp.MustCompile(`^(\d+)\s+(.+)$`)
)

type probeSection struct {
	body string
	rc   int
}

var firewallProbeMarkers = map[string]bool{
	"BACKEND": true, "NOFIREWALL": true,
	"UFW-NUMBERED": true, "UFW-VERBOSE": true,
	"STATE": true, "LIST": true, "RULESET": true, "RULES": true,
}

// splitProbeSections splits the firewall probe script's marker-delimited
// output into named sections with the exit code of each read.
func splitProbeSections(out string) map[string]*probeSection {
	sections := map[string]*probeSection{}
	cur := ""
	for _, raw := range strings.Split(out, "\n") {
		line := strings.TrimRight(raw, "\r")
		if strings.HasPrefix(line, "--RC--") {
			if sec := sections[cur]; sec != nil {
				if n, err := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(line, "--RC--"))); err == nil {
					sec.rc = n
				}
			}
			continue
		}
		if strings.HasPrefix(line, "--") && strings.HasSuffix(line, "--") && len(line) > 4 {
			name := strings.Trim(line, "-")
			if firewallProbeMarkers[name] {
				if sections[name] == nil {
					sections[name] = &probeSection{}
				}
				cur = name
				continue
			}
		}
		if sec := sections[cur]; sec != nil {
			sec.body += line + "\n"
		}
	}
	return sections
}

func commandErrorFromOutput(text string, rc int) string {
	if message := strings.TrimSpace(text); message != "" {
		return message
	}
	return fmt.Sprintf("The command exited with code %d.", rc)
}

func guessFirewallAction(text string) *firewallAction {
	lower := strings.ToLower(text)
	if strings.Contains(lower, "allow") || strings.Contains(lower, "accept") {
		return new(firewallAllow)
	}
	if strings.Contains(lower, "deny") || strings.Contains(lower, "drop") {
		return new(firewallDeny)
	}
	if strings.Contains(lower, "reject") {
		return new(firewallReject)
	}
	return nil
}

func parseUfwNumberedRules(text string) []firewallRule {
	var rules []firewallRule
	for _, raw := range strings.Split(text, "\n") {
		line := strings.TrimRight(raw, "\r")
		match := ufwNumberedPattern.FindStringSubmatch(line)
		if match == nil {
			continue
		}
		body := strings.TrimSpace(ufwANSIPattern.ReplaceAllString(match[2], ""))
		rules = append(rules, firewallRule{
			ID:      match[1],
			Display: body,
			Action:  guessFirewallAction(body),
			Enabled: true,
		})
	}
	return rules
}

func parseUfwVerboseRules(statusSource string) []firewallRule {
	var rules []firewallRule
	inRules := false
	index := 1
	for _, raw := range strings.Split(statusSource, "\n") {
		trimmed := strings.TrimRight(raw, " \t\r")
		lower := strings.ToLower(trimmed)
		if strings.HasPrefix(lower, "to ") && strings.Contains(lower, "action") {
			inRules = true
			continue
		}
		if !inRules {
			continue
		}
		if strings.TrimSpace(trimmed) == "" || strings.HasPrefix(trimmed, "--") {
			continue
		}
		fields := ufwColumnSplit.Split(trimmed, -1)
		port := ""
		if len(fields) > 0 {
			port = strings.TrimSpace(fields[0])
		}
		display := strings.TrimSpace(trimmed)
		rules = append(rules, firewallRule{
			ID:      strconv.Itoa(index),
			Display: display,
			Action:  guessFirewallAction(display),
			Port:    port,
			Enabled: true,
		})
		index++
	}
	return rules
}

// parseUfwStatus mirrors Flutter's UFW parser: numbered rules when present,
// otherwise the verbose table rows.
func parseUfwStatus(numbered string, numberedRC int, verbose string) firewallStatus {
	text := numbered
	if numberedRC != 0 && strings.TrimSpace(text) == "" {
		return firewallStatus{
			Backend: firewallUFW,
			Active:  false,
			Error:   commandErrorFromOutput(text, numberedRC),
		}
	}
	statusSource := verbose
	if strings.TrimSpace(statusSource) == "" {
		statusSource = text
	}
	lower := strings.ToLower(statusSource)
	active := strings.Contains(lower, "status: active")
	var defaultIncoming, defaultOutgoing string
	if match := ufwDefaultPattern.FindStringSubmatch(statusSource); match != nil {
		defaultIncoming, defaultOutgoing = match[1], match[2]
	}

	rules := parseUfwNumberedRules(text)
	if len(rules) == 0 {
		rules = parseUfwVerboseRules(statusSource)
	}
	errMsg := ""
	if numberedRC != 0 && !active {
		errMsg = commandErrorFromOutput(text, numberedRC)
	}
	return firewallStatus{
		Backend:         firewallUFW,
		Active:          active,
		Rules:           rules,
		DefaultIncoming: defaultIncoming,
		DefaultOutgoing: defaultOutgoing,
		RawStatus:       statusSource,
		Error:           errMsg,
	}
}

func parseFirewalldStatus(state string, stateRC int, list string) firewallStatus {
	active := strings.EqualFold(strings.TrimSpace(state), "running")
	text := list
	var rules []firewallRule
	var zones []string
	if match := firewalldZonePattern.FindStringSubmatch(text); match != nil {
		zones = append(zones, match[1])
	}
	if match := firewalldPortPattern.FindStringSubmatch(text); match != nil {
		for _, port := range strings.Fields(match[1]) {
			if port == "" {
				continue
			}
			rules = append(rules, firewallRule{
				ID:      port,
				Display: "ALLOW " + port,
				Action:  new(firewallAllow),
				Port:    port,
				Enabled: true,
			})
		}
	}
	if match := firewalldSvcPattern.FindStringSubmatch(text); match != nil {
		for _, service := range strings.Fields(match[1]) {
			if service == "" {
				continue
			}
			rules = append(rules, firewallRule{
				ID:      "service:" + service,
				Display: "ALLOW service " + service,
				Action:  new(firewallAllow),
				Port:    service,
				Enabled: true,
			})
		}
	}
	errMsg := ""
	if !active && stateRC != 0 {
		errMsg = commandErrorFromOutput(state, stateRC)
	}
	return firewallStatus{
		Backend:   firewallFirewalld,
		Active:    active,
		Rules:     rules,
		Zones:     zones,
		RawStatus: text,
		Error:     errMsg,
	}
}

func parseNftStatus(ruleset string, rc int) firewallStatus {
	text := ruleset
	if rc != 0 && strings.TrimSpace(text) == "" {
		return firewallStatus{
			Backend: firewallNftables,
			Active:  false,
			Error:   commandErrorFromOutput(text, rc),
		}
	}
	var rules []firewallRule
	index := 1
	for _, raw := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			continue
		}
		if strings.HasPrefix(trimmed, "table ") ||
			strings.HasPrefix(trimmed, "chain ") ||
			trimmed == "{" || trimmed == "}" {
			continue
		}
		rules = append(rules, firewallRule{
			ID:      strconv.Itoa(index),
			Display: trimmed,
			Action:  guessFirewallAction(trimmed),
			Enabled: true,
		})
		index++
		if len(rules) >= 200 {
			break
		}
	}
	return firewallStatus{
		Backend:   firewallNftables,
		Active:    strings.TrimSpace(text) != "",
		Rules:     rules,
		RawStatus: text,
	}
}

func parseIptablesStatus(rulesText string, rc int) firewallStatus {
	text := rulesText
	if rc != 0 && strings.TrimSpace(text) == "" {
		return firewallStatus{
			Backend: firewallIptables,
			Active:  false,
			Error:   commandErrorFromOutput(text, rc),
		}
	}
	var rules []firewallRule
	for _, raw := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" ||
			strings.HasPrefix(trimmed, "Chain ") ||
			strings.HasPrefix(trimmed, "num ") ||
			strings.HasPrefix(trimmed, "target ") {
			continue
		}
		match := iptablesRulePattern.FindStringSubmatch(trimmed)
		if match == nil {
			continue
		}
		display := strings.TrimSpace(match[2])
		rules = append(rules, firewallRule{
			ID:      match[1],
			Display: display,
			Action:  guessFirewallAction(display),
			Enabled: true,
		})
		if len(rules) >= 200 {
			break
		}
	}
	return firewallStatus{
		Backend:   firewallIptables,
		Active:    len(rules) > 0 || strings.Contains(text, "Chain"),
		Rules:     rules,
		RawStatus: text,
	}
}

// parseFirewallProbeOutput reads the marker-delimited firewall probe output
// into the detected backend's status model.
func parseFirewallProbeOutput(out string) firewallStatus {
	sections := splitProbeSections(out)
	if _, ok := sections["NOFIREWALL"]; ok {
		return firewallStatus{
			Backend: firewallNone,
			Error:   "No supported firewall tool was found (ufw, firewalld, nft, iptables).",
		}
	}
	backend := ""
	if sec := sections["BACKEND"]; sec != nil {
		backend = strings.TrimSpace(sec.body)
	}
	section := func(name string) (string, int) {
		if sec := sections[name]; sec != nil {
			return sec.body, sec.rc
		}
		return "", 0
	}
	switch backend {
	case "ufw":
		numbered, numberedRC := section("UFW-NUMBERED")
		verbose, _ := section("UFW-VERBOSE")
		return parseUfwStatus(numbered, numberedRC, verbose)
	case "firewalld":
		state, stateRC := section("STATE")
		list, _ := section("LIST")
		return parseFirewalldStatus(state, stateRC, list)
	case "nftables":
		ruleset, rc := section("RULESET")
		return parseNftStatus(ruleset, rc)
	case "iptables":
		rules, rc := section("RULES")
		return parseIptablesStatus(rules, rc)
	default:
		return firewallStatus{
			Backend: firewallNone,
			Error:   "No supported firewall tool was found (ufw, firewalld, nft, iptables).",
		}
	}
}

// firewallToggleCommand builds the enable/disable command for editable
// backends.
func firewallToggleCommand(username string, backend firewallBackend, enable bool) (string, error) {
	var base string
	switch backend {
	case firewallUFW:
		if enable {
			base = "ufw --force enable"
		} else {
			base = "ufw disable"
		}
	case firewallFirewalld:
		if enable {
			base = "systemctl start firewalld"
		} else {
			base = "systemctl stop firewalld"
		}
	default:
		return "", fmt.Errorf("enabling or disabling is only supported for UFW and firewalld")
	}
	return rootCommandPrefix(username) + base, nil
}

// firewallRuleDraft is the user's pending allow/deny/reject rule.
type firewallRuleDraft struct {
	Action   firewallAction
	Port     string
	Protocol string
	Source   string
}

var (
	firewallPortNumberPattern  = regexp.MustCompile(`^[0-9]{1,5}(:[0-9]{1,5})?$`)
	firewallPortServicePattern = regexp.MustCompile(`^[a-zA-Z0-9/_-]+$`)
	firewallRuleIDPattern      = regexp.MustCompile(`^[A-Za-z0-9_./:@-]+$`)
	firewallNumericIDPattern   = regexp.MustCompile(`^[0-9]+$`)
)

// validateFirewallRuleDraft mirrors Flutter's addFirewallRule checks.
func validateFirewallRuleDraft(draft firewallRuleDraft) (firewallRuleDraft, error) {
	port := strings.TrimSpace(draft.Port)
	if port == "" {
		return draft, fmt.Errorf("Port is required.")
	}
	if !firewallPortNumberPattern.MatchString(port) && !firewallPortServicePattern.MatchString(port) {
		return draft, fmt.Errorf("Invalid port or service name.")
	}
	protocol := strings.ToLower(strings.TrimSpace(draft.Protocol))
	switch protocol {
	case "", "tcp", "udp", "any":
	default:
		return draft, fmt.Errorf("Use tcp, udp, or any.")
	}
	source := strings.TrimSpace(draft.Source)
	if strings.ContainsAny(source, "\r\n") {
		return draft, fmt.Errorf("Source cannot contain line breaks.")
	}
	switch draft.Action {
	case firewallAllow, firewallDeny, firewallReject, firewallDrop:
	default:
		return draft, fmt.Errorf("Unsupported firewall action.")
	}
	return firewallRuleDraft{
		Action:   draft.Action,
		Port:     port,
		Protocol: protocol,
		Source:   source,
	}, nil
}

func ufwAddAction(action firewallAction) string {
	switch action {
	case firewallAllow:
		return "allow"
	case firewallDeny:
		return "deny"
	case firewallReject:
		return "reject"
	default:
		return "deny"
	}
}

// firewallAddRuleCommand builds the add-rule command for editable backends,
// mirroring Flutter's _ufwAddCommand and _firewalldAddCommand.
func firewallAddRuleCommand(username string, backend firewallBackend, draft firewallRuleDraft) (string, error) {
	draft, err := validateFirewallRuleDraft(draft)
	if err != nil {
		return "", err
	}
	prefix := rootCommandPrefix(username)
	switch backend {
	case firewallUFW:
		action := ufwAddAction(draft.Action)
		if draft.Source != "" {
			portPart := draft.Port
			if draft.Protocol != "" && draft.Protocol != "any" {
				portPart = draft.Port + " proto " + draft.Protocol
			}
			return prefix + "ufw " + action + " from " + shellSingleQuote(draft.Source) + " to any port " + portPart, nil
		}
		target := draft.Port
		if draft.Protocol != "" && draft.Protocol != "any" {
			target = draft.Port + "/" + draft.Protocol
		}
		return prefix + "ufw " + action + " " + target, nil
	case firewallFirewalld:
		proto := draft.Protocol
		if proto == "" || proto == "any" {
			proto = "tcp"
		}
		portSpec := draft.Port
		if !strings.Contains(portSpec, "/") {
			portSpec = portSpec + "/" + proto
		}
		return prefix + `sh -c "firewall-cmd --permanent --add-port=` + portSpec + ` && firewall-cmd --reload"`, nil
	default:
		return "", fmt.Errorf("Adding rules is only supported for UFW and firewalld.")
	}
}

// firewallDeleteRuleCommand builds the delete-rule command for editable
// backends, mirroring Flutter's deleteFirewallRule.
func firewallDeleteRuleCommand(username string, backend firewallBackend, rule firewallRule) (string, error) {
	prefix := rootCommandPrefix(username)
	switch backend {
	case firewallUFW:
		id := strings.TrimSpace(rule.ID)
		if firewallNumericIDPattern.MatchString(id) {
			return prefix + "ufw --force delete " + id, nil
		}
		display := strings.TrimSpace(rule.Display)
		if display == "" {
			return "", fmt.Errorf("rule has no display text to delete")
		}
		return prefix + "ufw delete " + shellSingleQuote(display), nil
	case firewallFirewalld:
		id := strings.TrimSpace(rule.ID)
		if id == "" {
			return "", fmt.Errorf("rule has no identifier")
		}
		if strings.HasPrefix(id, "service:") {
			service := strings.TrimPrefix(id, "service:")
			if service == "" || !firewallRuleIDPattern.MatchString(service) {
				return "", fmt.Errorf("invalid firewall rule identifier: %q", rule.ID)
			}
			return prefix + `sh -c "firewall-cmd --permanent --remove-service=` + service + ` && firewall-cmd --reload"`, nil
		}
		if !firewallRuleIDPattern.MatchString(id) {
			return "", fmt.Errorf("invalid firewall rule identifier: %q", rule.ID)
		}
		return prefix + `sh -c "firewall-cmd --permanent --remove-port=` + id + ` && firewall-cmd --reload"`, nil
	default:
		return "", fmt.Errorf("Deleting rules is only supported for UFW and firewalld.")
	}
}

// loadServerFirewall detects and reads the host firewall over SSH.
func (a *App) loadServerFirewall(srv model.Server, st *serverDetailState) {
	if st.fwLoading.Peek() {
		return
	}
	st.fwLoading.Set(true)
	st.fwError.Set("")
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		defer cancel()
		out, err := a.detailRunCommand(ctx, srv, st, firewallProbeScript)
		a.post(func() {
			st.fwLoading.Set(false)
			if err != nil {
				st.fwError.Set(err.Error())
				return
			}
			status := parseFirewallProbeOutput(out)
			st.fwStatus.Set(&status)
		})
	}()
}

// requestFirewallToggle confirms before enabling or disabling the firewall.
func (a *App) requestFirewallToggle(srv model.Server, st *serverDetailState, enable bool) {
	status := st.fwStatus.Peek()
	if status == nil || !status.Backend.supportsRuleEditing() || st.fwBusy.Peek() {
		return
	}
	cmd, err := firewallToggleCommand(srv.Username, status.Backend, enable)
	if err != nil {
		a.notify(iui.ToneDanger, err.Error())
		return
	}
	backendLabel := status.Backend.label()
	title := "Disable firewall?"
	body := fmt.Sprintf("Turn off %s on this host. Existing rules are kept but no longer enforced.", backendLabel)
	label := "Disable firewall"
	tone := iui.ToneDanger
	if enable {
		title = "Enable firewall?"
		body = fmt.Sprintf("Turn on %s on this host and enforce its configured rules.", backendLabel)
		label = "Enable firewall"
		tone = iui.ToneNeutral
	}
	a.openConfirm(title, body, label, tone, func() {
		a.confirmOpen.Set(false)
		a.runFirewallToggle(srv, st, cmd, enable)
	})
}

func (a *App) runFirewallToggle(srv model.Server, st *serverDetailState, cmd string, enable bool) {
	success := "Firewall disabled"
	if enable {
		success = "Firewall enabled"
	}
	a.runFirewallCommand(srv, st, cmd, success)
}

// runFirewallCommand runs one mutating firewall command, then refreshes the
// firewall status.
func (a *App) runFirewallCommand(srv model.Server, st *serverDetailState, cmd, success string) {
	if st.fwBusy.Peek() {
		return
	}
	st.fwBusy.Set(true)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		out, rc, runErr := a.detailRunCaptured(ctx, srv, st, cmd)
		a.post(func() {
			st.fwBusy.Set(false)
			if runErr != nil {
				a.notify(iui.ToneDanger, fmt.Sprintf("Firewall update failed: %v", runErr))
				return
			}
			if rc != 0 {
				msg := strings.TrimSpace(out)
				if msg == "" {
					msg = fmt.Sprintf("command exited with code %d", rc)
				}
				a.notify(iui.ToneDanger, "Firewall update failed: "+msg)
				return
			}
			a.notify(iui.ToneSuccess, success)
			a.loadServerFirewall(srv, st)
		})
	}()
}

// requestFirewallDeleteRule confirms deleting a rule before running the
// backend delete command.
func (a *App) requestFirewallDeleteRule(srv model.Server, st *serverDetailState, rule firewallRule) {
	status := st.fwStatus.Peek()
	if status == nil || !status.Backend.supportsRuleEditing() || st.fwBusy.Peek() {
		return
	}
	cmd, err := firewallDeleteRuleCommand(srv.Username, status.Backend, rule)
	if err != nil {
		a.notify(iui.ToneDanger, err.Error())
		return
	}
	a.openConfirm("Delete firewall rule?", rule.Display, "Delete", iui.ToneDanger, func() {
		a.confirmOpen.Set(false)
		a.runFirewallCommand(srv, st, cmd, "Firewall rule deleted")
	})
}

func firewallActionIcon(action *firewallAction) (iui.Icon, bool) {
	if action == nil {
		return iui.InfoIcon, false
	}
	switch *action {
	case firewallAllow:
		return iui.CheckCircleIcon, true
	case firewallReject:
		return iui.CancelIcon, false
	default:
		return iui.BlockIcon, false
	}
}

func (a *App) detailFirewallTab(srv model.Server, st *serverDetailState) {
	p := a.colors
	fs := firewallStateFor(st)
	iui.ScrollView(iui.ScrollOptions{Color: p.Container}, func() {
		ui.Dynamic(func() {
			loading := st.fwLoading.Get()
			errMsg := st.fwError.Get()
			busy := st.fwBusy.Get()
			status := st.fwStatus.Get()

			wrap := ui.Column().Style(s.Of(
				tabBodyMotion, s.Enter(s.Opacity(0), s.Y(4)), s.Exit(s.Opacity(0)),
				s.Width(s.Fill), s.Padding(16), s.Gap(12),
			))
			wrap.Children(func() {
				if loading && status == nil {
					ui.Row().Style(s.Of(s.Padding(24), s.Justify(s.Center), s.Align(s.Center), s.Gap(8))).Children(func() {
						a.appSpinner(18)
						ui.Text("Detecting firewall…").Style(s.FontSize(13), s.TextColor(p.OnSurfaceVariant))
					})
					return
				}
				if errMsg != "" && status == nil {
					iui.EmptyState(iui.EmptyStateOptions{
						Icon:  iui.SecurityIcon,
						Title: "Firewall unavailable",
						Body:  errMsg,
						Action: func() {
							a.tonalButton("Retry", iui.RefreshIcon, func() { a.loadServerFirewall(srv, st) })
						},
					})
					return
				}
				if status == nil {
					iui.EmptyState(iui.EmptyStateOptions{
						Icon:  iui.SecurityIcon,
						Title: "Firewall not checked",
						Body:  "Detect UFW, firewalld, nftables or iptables on this host over SSH.",
						Action: func() {
							a.tonalButton("Detect firewall", iui.RefreshIcon, func() { a.loadServerFirewall(srv, st) })
						},
					})
					return
				}

				// Header: backend, active chip, toggle (when editable), refresh.
				hdr := ui.Row().Style(s.Of(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)))
				hdr.Children(func() {
					iconColor := p.OnSurfaceVariant
					if status.Active {
						iconColor = p.Primary
					}
					iui.SecurityIcon.Element(18).Style(s.TextColor(iconColor), s.NoShrink(true))
					ui.Text(status.Backend.label()).Style(s.Of(
						s.Font(uiFontSans), s.FontSize(14), s.FontWeight(s.Semibold), s.TextColor(p.OnSurface),
					))
					if status.Active {
						iui.Chip("active")
					} else {
						iui.Chip("inactive")
					}
					ui.Box().Style(s.Grow(1))
					if busy {
						a.appSpinner(16)
					}
					if status.Backend.supportsRuleEditing() {
						label := "Enable " + status.Backend.label()
						if status.Active {
							label = "Disable " + status.Backend.label()
						}
						enable := !status.Active
						iui.Button(label, iui.ButtonOptions{
							Kind: iui.KindQuiet, Size: iui.SizeSmall,
							Disabled: busy || loading,
							OnClick:  func() { a.requestFirewallToggle(srv, st, enable) },
						})
						iui.IconButton("Add firewall rule", iui.AddIcon, iui.ButtonOptions{
							Kind: iui.KindQuiet, Size: iui.SizeSmall,
							Disabled: busy || loading || !status.Active,
							OnClick:  func() { a.openFirewallAddRule(st) },
						})
					}
					iui.IconButton("Refresh firewall", iui.RefreshIcon, iui.ButtonOptions{
						Kind: iui.KindQuiet, Size: iui.SizeSmall,
						Disabled: busy || loading,
						OnClick:  func() { a.loadServerFirewall(srv, st) },
					})
				})

				// Defaults + zones summary line.
				var details []string
				if status.DefaultIncoming != "" {
					details = append(details, "Default incoming: "+status.DefaultIncoming)
				}
				if status.DefaultOutgoing != "" {
					details = append(details, "Default outgoing: "+status.DefaultOutgoing)
				}
				if len(status.Zones) > 0 {
					details = append(details, "Zones: "+strings.Join(status.Zones, ", "))
				}
				if len(details) > 0 {
					ui.Text(strings.Join(details, " · ")).Style(s.Of(
						s.Font(uiFontSans), s.FontSize(11), s.TextColor(p.OnSurfaceVariant),
					))
				}
				if status.Backend != firewallNone && !status.Backend.supportsRuleEditing() {
					ui.Text("Read-only view. Enabling, disabling and rule edits are only supported for UFW and firewalld.").Style(s.Of(
						s.Font(uiFontSans), s.FontSize(11), s.TextColor(p.OnSurfaceVariant),
					))
				}
				if errMsg != "" {
					iui.Note(iui.ToneDanger, errMsg)
				}
				if status.Error != "" && status.Backend != firewallNone && status.Error != errMsg {
					iui.Note(iui.ToneDanger, status.Error)
				}

				if status.Backend == firewallNone {
					body := status.Error
					if body == "" {
						body = "No supported firewall tool was found (ufw, firewalld, nft, iptables)."
					}
					iui.EmptyState(iui.EmptyStateOptions{
						Icon:  iui.SecurityIcon,
						Title: "No supported firewall found",
						Body:  body,
						Action: func() {
							a.tonalButton("Refresh", iui.RefreshIcon, func() { a.loadServerFirewall(srv, st) })
						},
					})
					return
				}
				if len(status.Rules) == 0 {
					title := "No firewall rules"
					body := status.Backend.label() + " reported no rules."
					if !status.Active {
						title = status.Backend.label() + " is inactive"
						body = "Enable the firewall or check its configuration on the host."
					}
					actionLabel := "Refresh"
					actionIcon := iui.RefreshIcon
					actionFn := func() { a.loadServerFirewall(srv, st) }
					if status.Backend.supportsRuleEditing() && status.Active && !busy {
						actionLabel = "Add rule"
						actionIcon = iui.AddIcon
						actionFn = func() { a.openFirewallAddRule(st) }
					}
					iui.EmptyState(iui.EmptyStateOptions{
						Icon:  iui.SecurityIcon,
						Title: title,
						Body:  body,
						Action: func() {
							a.tonalButton(actionLabel, actionIcon, actionFn)
						},
					})
					return
				}

				for _, rule := range status.Rules {
					rule := rule
					row := ui.Row().Style(s.Of(
						s.Width(s.Fill), s.Padding(8, 10), s.Gap(10), s.Align(s.Center),
						s.Radius(iui.RadiusMark),
						s.Hover(s.Background(p.ContainerHigh.Alpha(0.6))),
					))
					row.Children(func() {
						icon, allowed := firewallActionIcon(rule.Action)
						iconColor := p.Error
						if allowed {
							iconColor = p.Primary
						} else if rule.Action == nil {
							iconColor = p.OnSurfaceVariant
						}
						icon.Element(16).Style(s.TextColor(iconColor), s.NoShrink(true))
						info := ui.Column().Style(s.Of(s.Grow(1), s.MinWidth(0), s.Gap(2)))
						info.Children(func() {
							ui.Text(rule.Display).Style(s.Of(
								s.Font(uiFontMono), s.FontSize(13), s.TextColor(p.OnSurface),
								s.MaxLines(2),
							))
							if rule.Action != nil {
								ui.Text(rule.Action.label()).Style(s.Of(
									s.Font(uiFontSans), s.FontSize(11), s.TextColor(p.OnSurfaceVariant),
								))
							}
						})
						ui.Text("#" + rule.ID).Style(s.Of(
							s.Font(uiFontMono), s.FontSize(11), s.TextColor(p.OnSurfaceVariant), s.NoShrink(true),
						))
						if status.Backend.supportsRuleEditing() && !busy {
							iui.IconButton("Delete rule "+rule.ID, iui.DeleteIcon, iui.ButtonOptions{
								Kind: iui.KindQuiet, Size: iui.SizeSmall,
								OnClick: func() { a.requestFirewallDeleteRule(srv, st, rule) },
							})
						}
					})
				}
			})
		})
	})
	a.firewallAddRuleDialog(srv, st, fs)
}
