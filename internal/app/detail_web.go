package app

import (
	"context"
	"encoding/base64"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"maidkit/internal/model"

	"src.solsynth.dev/islandui/iuf/blueprints/iui"
	s "src.solsynth.dev/islandui/iuf/style"
	"src.solsynth.dev/islandui/iuf/ui"
)

// webServerMaxEditableBytes matches the application's file editor cap.
const webServerMaxEditableBytes = 1024 * 1024

// detailRCMarker lets a captured shell snippet report its exit code while the
// outer command exits zero, so stdout/stderr survive a failed remote command.
const detailRCMarker = "--MAIDKIT-RC--"

// detailCaptureCommand wraps inner in a shell snippet that merges stderr into
// stdout and appends a machine-readable exit-code marker.
func detailCaptureCommand(inner string) string {
	script := inner + " 2>&1; __mk_rc=$?; printf '\\n" + detailRCMarker + "%d\\n' \"$__mk_rc\"; exit 0"
	return "sh -c " + shellSingleQuote(script)
}

// splitDetailCaptureOutput strips the trailing RC marker from captured output.
func splitDetailCaptureOutput(raw string) (string, int) {
	idx := strings.LastIndex(raw, detailRCMarker)
	if idx < 0 {
		return strings.TrimRight(raw, "\r\n"), 1
	}
	before := raw[:idx]
	if strings.HasSuffix(before, "\n") {
		before = before[:len(before)-1]
	}
	rest := raw[idx+len(detailRCMarker):]
	if nl := strings.IndexByte(rest, '\n'); nl >= 0 {
		rest = rest[:nl]
	}
	rc, err := strconv.Atoi(strings.TrimSpace(rest))
	if err != nil {
		rc = 1
	}
	return before, rc
}

// detailRunCaptured runs a remote command and returns its combined output and
// exit code even when the command fails.
func (a *App) detailRunCaptured(ctx context.Context, srv model.Server, st *serverDetailState, inner string) (string, int, error) {
	raw, err := a.detailRunCommand(ctx, srv, st, detailCaptureCommand(inner))
	if err != nil {
		return strings.TrimRight(raw, "\r\n"), 1, err
	}
	out, rc := splitDetailCaptureOutput(raw)
	return out, rc, nil
}

// --- Web server models and parsers ---

type webServerSite struct {
	ID          string
	Name        string
	Path        string
	Enabled     bool
	ServerNames []string
	Listen      []string
	Kind        string // site | include | main
	Upstream    string
	HTTPS       bool
}

func (s webServerSite) displayNames() string {
	if len(s.ServerNames) > 0 {
		return strings.Join(s.ServerNames, " ")
	}
	if len(s.Listen) > 0 {
		return strings.Join(s.Listen, " ")
	}
	return s.Name
}

// primaryHost is the first hostname the site answers on, for opening it in a
// browser, mirroring Flutter's WebServerSite.primaryHost.
func (s webServerSite) primaryHost() string {
	for _, name := range s.ServerNames {
		if strings.Contains(name, "{") {
			continue
		}
		host := name
		lower := strings.ToLower(host)
		if strings.HasPrefix(lower, "http://") {
			host = host[len("http://"):]
		} else if strings.HasPrefix(lower, "https://") {
			host = host[len("https://"):]
		}
		if idx := strings.IndexByte(host, ','); idx >= 0 {
			host = host[:idx]
		}
		host = strings.TrimSpace(host)
		if host == "" || strings.HasPrefix(host, ":") {
			continue
		}
		if strings.Contains(host, ".") || strings.Contains(host, ":") {
			return host
		}
	}
	return ""
}

// siteURL builds the browser URL for a site, or "" when it has no hostname.
func (s webServerSite) siteURL() string {
	host := s.primaryHost()
	if host == "" {
		return ""
	}
	scheme := "http"
	if s.HTTPS {
		scheme = "https"
	}
	return scheme + "://" + host
}

type webServerStatus struct {
	AdapterID     string
	Label         string
	Installed     bool
	BinaryPath    string
	Version       string
	ServiceUnit   string
	Running       bool
	Enabled       bool
	ConfigPath    string
	ConfigValid   *bool
	ConfigMessage string
	Sites         []webServerSite
	Error         string
}

type webServerDetection struct {
	AdapterID string
	Label     string
	Installed bool
	Version   string
	Running   bool
}

type webServerAction string

const (
	webActionStart   webServerAction = "start"
	webActionStop    webServerAction = "stop"
	webActionRestart webServerAction = "restart"
	webActionReload  webServerAction = "reload"
	webActionEnable  webServerAction = "enable"
	webActionDisable webServerAction = "disable"
)

func (a webServerAction) systemctlVerb() string { return string(a) }

func (a webServerAction) label() string {
	switch a {
	case webActionStart:
		return "Start"
	case webActionStop:
		return "Stop"
	case webActionRestart:
		return "Restart"
	case webActionReload:
		return "Reload"
	case webActionEnable:
		return "Enable"
	default:
		return "Disable"
	}
}

func (a webServerAction) isDestructive() bool {
	return a == webActionStop || a == webActionDisable
}

type webServerApplyMode int

const (
	webApplySaveOnly webServerApplyMode = iota
	webApplySaveAndValidate
	webApplySaveValidateReload
)

type webServerTaskStep struct {
	ID      string
	Label   string
	Success bool
	Detail  string
}

type webServerTaskResult struct {
	Success bool
	Title   string
	Summary string
	Steps   []webServerTaskStep
	Detail  string
}

func (r webServerTaskResult) failedStep() *webServerTaskStep {
	for i := range r.Steps {
		if !r.Steps[i].Success {
			return &r.Steps[i]
		}
	}
	return nil
}

type webServerAdapter struct {
	ID          string
	Label       string
	BinaryName  string
	ServiceUnit string
}

var builtInWebServerAdapters = []webServerAdapter{
	{ID: "nginx", Label: "Nginx", BinaryName: "nginx", ServiceUnit: "nginx.service"},
	{ID: "caddy", Label: "Caddy", BinaryName: "caddy", ServiceUnit: "caddy.service"},
}

func webAdapterByID(id string) *webServerAdapter {
	for i := range builtInWebServerAdapters {
		if builtInWebServerAdapters[i].ID == id {
			return &builtInWebServerAdapters[i]
		}
	}
	return nil
}

var (
	webSafeConfigPathPattern = regexp.MustCompile(`^/[A-Za-z0-9_./@+-]+$`)
	nginxVersionPattern      = regexp.MustCompile(`nginx/([\d.]+)`)
	caddyVersionPattern      = regexp.MustCompile(`v?(\d+\.\d+\.\d+)`)
	nginxConfPathPattern     = regexp.MustCompile(`--conf-path=([^\s]+)`)
	caddyConfigArgPattern    = regexp.MustCompile(`--config[=\s]+(\S+)`)
	reverseProxyPattern      = regexp.MustCompile(`^reverse_proxy\s+(?:@\S+\s+)?(\S+)`)
	caddyHostLikePattern     = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
)

// isSafeWebConfigPath reports whether path is an absolute config path with no
// shell metacharacters or parent traversal.
func isSafeWebConfigPath(path string) bool {
	if !strings.HasPrefix(path, "/") || strings.Contains(path, "..") {
		return false
	}
	return webSafeConfigPathPattern.MatchString(path)
}

// parseWebProbeLines parses simple key=value probe blocks.
func parseWebProbeLines(text string) map[string]string {
	out := map[string]string{}
	for _, raw := range strings.Split(text, "\n") {
		line := strings.TrimRight(raw, "\r")
		eq := strings.IndexByte(line, '=')
		if eq <= 0 {
			continue
		}
		key := strings.TrimSpace(line[:eq])
		val := strings.TrimSpace(line[eq+1:])
		if key != "" {
			out[key] = val
		}
	}
	return out
}

// summarizeWebCommandOutput picks the most meaningful line from tool output.
func summarizeWebCommandOutput(text string, maxLen int) string {
	if maxLen <= 0 {
		maxLen = 160
	}
	var lines []string
	for _, raw := range strings.Split(text, "\n") {
		if line := strings.TrimSpace(raw); line != "" {
			lines = append(lines, line)
		}
	}
	if len(lines) == 0 {
		return ""
	}
	truncate := func(v string) string {
		if len(v) <= maxLen {
			return v
		}
		if maxLen <= 1 {
			return v[:maxLen]
		}
		return v[:maxLen-1] + "…"
	}
	for i := len(lines) - 1; i >= 0; i-- {
		lower := strings.ToLower(lines[i])
		if strings.Contains(lower, "error") || strings.Contains(lower, "failed") ||
			strings.Contains(lower, "emerg") || strings.Contains(lower, "invalid") {
			return truncate(lines[i])
		}
	}
	for i := len(lines) - 1; i >= 0; i-- {
		lower := strings.ToLower(lines[i])
		if strings.Contains(lower, "successful") || strings.Contains(lower, "syntax is ok") ||
			strings.Contains(lower, "test is successful") || strings.Contains(lower, "valid configuration") {
			return truncate(lines[i])
		}
	}
	return truncate(lines[len(lines)-1])
}

func parseWebServerVersion(adapterID, output string) string {
	text := strings.TrimSpace(output)
	if text == "" {
		return ""
	}
	if adapterID == "nginx" {
		if m := nginxVersionPattern.FindStringSubmatch(text); len(m) == 2 {
			return m[1]
		}
		return strings.TrimSpace(strings.TrimPrefix(text, "nginx version:"))
	}
	if m := caddyVersionPattern.FindStringSubmatch(text); len(m) == 2 {
		return m[1]
	}
	return strings.Fields(text)[0]
}

func splitWebTokens(raw string) []string {
	var out []string
	for _, part := range strings.Fields(raw) {
		if part != "" && part != ";" {
			out = append(out, part)
		}
	}
	return out
}

// parseNginxSiteListing parses the tab-separated FILE listing produced by the
// nginx site probe script.
func parseNginxSiteListing(text string) []webServerSite {
	var sites []webServerSite
	seen := map[string]bool{}
	for _, raw := range strings.Split(text, "\n") {
		line := strings.TrimRight(raw, "\r")
		if !strings.HasPrefix(line, "FILE\t") {
			continue
		}
		parts := strings.Split(line, "\t")
		if len(parts) < 3 {
			continue
		}
		name := strings.TrimSpace(parts[1])
		path := strings.TrimSpace(parts[2])
		if name == "" || path == "" || !isSafeWebConfigPath(path) {
			continue
		}
		if seen[path] {
			continue
		}
		seen[path] = true
		enabled := len(parts) < 4 || strings.ToLower(strings.TrimSpace(parts[3])) != "no"
		var serverNames, listen []string
		if len(parts) > 4 {
			serverNames = splitWebTokens(parts[4])
		}
		if len(parts) > 5 {
			listen = splitWebTokens(parts[5])
		}
		upstream := ""
		if len(parts) > 6 {
			upstream = strings.TrimSpace(parts[6])
		}
		https := len(parts) > 7 && strings.ToLower(strings.TrimSpace(parts[7])) == "yes"
		sites = append(sites, webServerSite{
			ID:          path,
			Name:        name,
			Path:        path,
			Enabled:     enabled,
			ServerNames: serverNames,
			Listen:      listen,
			Kind:        "site",
			Upstream:    upstream,
			HTTPS:       https,
		})
	}
	sort.SliceStable(sites, func(i, j int) bool {
		return strings.ToLower(sites[i].Name) < strings.ToLower(sites[j].Name)
	})
	return sites
}

type caddySiteBlock struct {
	Address  string
	Upstream string
}

// parseCaddyfileSiteAddresses extracts top-level site addresses.
func parseCaddyfileSiteAddresses(content string) []string {
	blocks := parseCaddyfileSiteBlocks(content)
	out := make([]string, 0, len(blocks))
	for _, b := range blocks {
		out = append(out, b.Address)
	}
	return out
}

func caddySiteUsesHTTPS(address string) bool {
	value := strings.ToLower(strings.TrimSpace(address))
	if strings.HasPrefix(value, "http://") {
		return false
	}
	if strings.HasPrefix(value, "https://") {
		return true
	}
	if strings.HasPrefix(value, ":") {
		return false
	}
	return strings.Contains(value, ".")
}

func reverseProxyTarget(line string) string {
	m := reverseProxyPattern.FindStringSubmatch(line)
	if len(m) < 2 {
		return ""
	}
	target := strings.TrimSpace(m[1])
	if target == "" || strings.HasPrefix(target, "{") {
		return ""
	}
	return target
}

var caddyDirectiveNames = map[string]bool{
	"import": true, "email": true, "debug": true, "order": true,
	"storage": true, "servers": true, "acme_ca": true, "acme_dns": true,
	"on_demand_tls": true, "local_certs": true, "auto_https": true,
	"default_sni": true, "grace_period": true, "log": true, "admin": true,
}

func looksLikeCaddySiteAddress(text string) bool {
	fields := strings.Fields(text)
	if len(fields) == 0 {
		return false
	}
	if caddyDirectiveNames[strings.ToLower(fields[0])] {
		return false
	}
	return strings.Contains(text, ".") || strings.Contains(text, ":") ||
		strings.Contains(text, "/") || strings.Contains(text, "*") ||
		caddyHostLikePattern.MatchString(text)
}

// parseCaddyfileSiteBlocks extracts top-level site blocks with their first
// reverse_proxy target, mirroring the Flutter adapter.
func parseCaddyfileSiteBlocks(content string) []caddySiteBlock {
	var blocks []caddySiteBlock
	seen := map[string]bool{}
	depth := 0
	siteDepth := -1
	var siteAddresses []string
	proxyBlockDepth := -1
	upstream := ""

	for _, raw := range strings.Split(content, "\n") {
		line := strings.TrimSpace(raw)
		open := strings.Count(raw, "{")
		closeCount := strings.Count(raw, "}")
		nextDepth := depth + open - closeCount
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "//") {
			if nextDepth < 0 {
				nextDepth = 0
			}
			depth = nextDepth
			continue
		}
		if siteDepth >= 0 {
			if proxyBlockDepth >= 0 && nextDepth >= proxyBlockDepth && nextDepth > siteDepth {
				if upstream == "" && strings.HasPrefix(line, "to ") {
					fields := strings.Fields(line)
					if len(fields) > 0 {
						upstream = fields[len(fields)-1]
					}
				}
			} else if upstream == "" && nextDepth > siteDepth {
				if target := reverseProxyTarget(line); target != "" {
					upstream = target
				} else if strings.HasSuffix(line, "{") && strings.HasPrefix(line, "reverse_proxy") {
					proxyBlockDepth = nextDepth
				}
			}
			if nextDepth < proxyBlockDepth {
				proxyBlockDepth = -1
			}
			if nextDepth <= siteDepth {
				for _, address := range siteAddresses {
					blocks = append(blocks, caddySiteBlock{Address: address, Upstream: upstream})
				}
				siteDepth = -1
				siteAddresses = nil
				proxyBlockDepth = -1
				upstream = ""
			}
			if nextDepth < 0 {
				nextDepth = 0
			}
			depth = nextDepth
			continue
		}
		if depth != 0 {
			if nextDepth < 0 {
				nextDepth = 0
			}
			depth = nextDepth
			continue
		}
		if line == "{" || strings.HasPrefix(line, "{") {
			if nextDepth < 0 {
				nextDepth = 0
			}
			depth = nextDepth
			continue
		}
		if strings.HasPrefix(line, "(") {
			if nextDepth < 0 {
				nextDepth = 0
			}
			depth = nextDepth
			continue
		}
		siteLine := line
		if idx := strings.IndexByte(line, '{'); idx >= 0 {
			siteLine = strings.TrimSpace(line[:idx])
		}
		if siteLine != "" && looksLikeCaddySiteAddress(siteLine) {
			var addresses []string
			for _, part := range strings.Split(siteLine, ",") {
				address := strings.TrimSpace(part)
				if address != "" && !seen[address] {
					seen[address] = true
					addresses = append(addresses, address)
				}
			}
			if len(addresses) > 0 {
				if nextDepth > 0 {
					siteDepth = depth
					siteAddresses = addresses
					upstream = ""
				} else {
					for _, address := range addresses {
						blocks = append(blocks, caddySiteBlock{Address: address})
					}
				}
			}
		}
		if nextDepth < 0 {
			nextDepth = 0
		}
		depth = nextDepth
	}
	for _, address := range siteAddresses {
		blocks = append(blocks, caddySiteBlock{Address: address, Upstream: upstream})
	}
	return blocks
}

// --- Web server tab state ---

type webServerTabState struct {
	loading       *ui.Signal[bool]
	error         *ui.Signal[string]
	detections    *ui.Signal[[]webServerDetection]
	adapterID     *ui.Signal[string]
	statusLoading *ui.Signal[bool]
	statusError   *ui.Signal[string]
	status        *ui.Signal[*webServerStatus]
	busy          *ui.Signal[bool]
	lastResult    *ui.Signal[*webServerTaskResult]

	logsOpen    *ui.Signal[bool]
	logsLoading *ui.Signal[bool]
	logsText    *ui.Signal[string]
	logsError   *ui.Signal[string]

	editorOpen    *ui.Signal[bool]
	editorName    *ui.Signal[string]
	editorPath    *ui.Signal[string]
	editorSiteID  *ui.Signal[string]
	editorContent *ui.Signal[string]
	editorSaved   *ui.Signal[string]
	editorLoading *ui.Signal[bool]
	editorSaving  *ui.Signal[bool]
	editorError   *ui.Signal[string]
	editorResult  *ui.Signal[*webServerTaskResult]
}

func newWebServerTabState() *webServerTabState {
	return &webServerTabState{
		loading:       ui.NewSignal(false),
		error:         ui.NewSignal(""),
		detections:    ui.NewSignalFunc[[]webServerDetection](nil, nil),
		adapterID:     ui.NewSignal(""),
		statusLoading: ui.NewSignal(false),
		statusError:   ui.NewSignal(""),
		status:        ui.NewSignal[*webServerStatus](nil),
		busy:          ui.NewSignal(false),
		lastResult:    ui.NewSignal[*webServerTaskResult](nil),
		logsOpen:      ui.NewSignal(false),
		logsLoading:   ui.NewSignal(false),
		logsText:      ui.NewSignal(""),
		logsError:     ui.NewSignal(""),
		editorOpen:    ui.NewSignal(false),
		editorName:    ui.NewSignal(""),
		editorPath:    ui.NewSignal(""),
		editorSiteID:  ui.NewSignal(""),
		editorContent: ui.NewSignal(""),
		editorSaved:   ui.NewSignal(""),
		editorLoading: ui.NewSignal(false),
		editorSaving:  ui.NewSignal(false),
		editorError:   ui.NewSignal(""),
		editorResult:  ui.NewSignal[*webServerTaskResult](nil),
	}
}

func webStateFor(st *serverDetailState) *webServerTabState {
	return st.extraFor("web", func() any { return newWebServerTabState() }).(*webServerTabState)
}

// --- Web server SSH operations ---

func (a *App) detectWebServers(ctx context.Context, srv model.Server, st *serverDetailState) ([]webServerDetection, error) {
	out := make([]webServerDetection, 0, len(builtInWebServerAdapters))
	for _, adapter := range builtInWebServerAdapters {
		ad := adapter
		pathOut, rc, err := a.detailRunCaptured(ctx, srv, st, "command -v "+ad.BinaryName)
		if err != nil {
			return nil, err
		}
		det := webServerDetection{
			AdapterID: ad.ID,
			Label:     ad.Label,
			Installed: rc == 0 && strings.TrimSpace(pathOut) != "",
		}
		if det.Installed {
			versionCmd := "nginx -v 2>&1"
			if ad.ID == "caddy" {
				versionCmd = "caddy version 2>&1"
			}
			if verOut, _, verErr := a.detailRunCaptured(ctx, srv, st, versionCmd); verErr == nil {
				det.Version = parseWebServerVersion(ad.ID, verOut)
			}
			activeCmd := "systemctl is-active " + shellSingleQuote(ad.ServiceUnit) + " 2>/dev/null || true"
			if activeOut, _, actErr := a.detailRunCaptured(ctx, srv, st, activeCmd); actErr == nil {
				det.Running = strings.ToLower(strings.TrimSpace(activeOut)) == "active"
			}
		}
		out = append(out, det)
	}
	return out, nil
}

func (a *App) resolveWebConfigPath(ctx context.Context, srv model.Server, st *serverDetailState, adapter webServerAdapter) (string, error) {
	if adapter.ID == "nginx" {
		if out, _, err := a.detailRunCaptured(ctx, srv, st, "nginx -V 2>&1"); err != nil {
			return "", err
		} else if m := nginxConfPathPattern.FindStringSubmatch(out); len(m) == 2 {
			if path := strings.TrimSpace(m[1]); isSafeWebConfigPath(path) {
				return path, nil
			}
		}
		for _, candidate := range []string{
			"/etc/nginx/nginx.conf",
			"/usr/local/etc/nginx/nginx.conf",
			"/usr/local/nginx/conf/nginx.conf",
		} {
			out, _, err := a.detailRunCaptured(ctx, srv, st, "test -f "+shellSingleQuote(candidate)+" && echo yes || true")
			if err != nil {
				return "", err
			}
			if strings.TrimSpace(out) == "yes" {
				return candidate, nil
			}
		}
		return "/etc/nginx/nginx.conf", nil
	}

	unitCmd := "systemctl show caddy.service -p ExecStart -p FragmentPath --value 2>/dev/null || true"
	if out, _, err := a.detailRunCaptured(ctx, srv, st, unitCmd); err != nil {
		return "", err
	} else if m := caddyConfigArgPattern.FindStringSubmatch(out); len(m) == 2 {
		if path := strings.ReplaceAll(m[1], "\"", ""); isSafeWebConfigPath(path) {
			return path, nil
		}
	}
	for _, candidate := range []string{
		"/etc/caddy/Caddyfile",
		"/etc/caddy/caddy.conf",
		"/usr/local/etc/caddy/Caddyfile",
		"/opt/caddy/Caddyfile",
	} {
		out, _, err := a.detailRunCaptured(ctx, srv, st, "test -f "+shellSingleQuote(candidate)+" && echo yes || true")
		if err != nil {
			return "", err
		}
		if strings.TrimSpace(out) == "yes" {
			return candidate, nil
		}
	}
	return "", nil
}

func (a *App) checkWebConfig(ctx context.Context, srv model.Server, st *serverDetailState, adapter webServerAdapter, configPath string) (string, int, error) {
	prefix := rootCommandPrefix(srv.Username)
	if adapter.ID == "nginx" {
		cmd := "nginx -t"
		if configPath != "" && isSafeWebConfigPath(configPath) {
			cmd += " -c " + shellSingleQuote(configPath)
		}
		return a.detailRunCaptured(ctx, srv, st, prefix+cmd)
	}
	if configPath == "" {
		return "No Caddyfile found.", 1, nil
	}
	return a.detailRunCaptured(ctx, srv, st, prefix+"caddy validate --config "+shellSingleQuote(configPath))
}

const nginxSiteListingScript = `sh -c '
dirs=""
for d in /etc/nginx/sites-enabled /etc/nginx/conf.d /usr/local/etc/nginx/sites-enabled /usr/local/etc/nginx/conf.d; do
  if [ -d "$d" ]; then dirs="$dirs $d"; fi
done
if [ -z "$dirs" ]; then
  echo "--NONE--"
  exit 0
fi
for d in $dirs; do
  for f in "$d"/*; do
    [ -e "$f" ] || continue
    [ -f "$f" ] || [ -L "$f" ] || continue
    case "$f" in
      *.bak|*.old|*.rpmnew|*.dpkg-*|*.swp|*~) continue ;;
    esac
    real=$(readlink -f "$f" 2>/dev/null || echo "$f")
    names=$(grep -E "^[[:space:]]*server_name[[:space:]]" "$f" 2>/dev/null | head -n 8 | sed -E "s/^[[:space:]]*server_name[[:space:]]+//; s/;[[:space:]]*$//" | tr "\n" " " | sed "s/[[:space:]]\+/ /g")
    listens=$(grep -E "^[[:space:]]*listen[[:space:]]" "$f" 2>/dev/null | head -n 8 | sed -E "s/^[[:space:]]*listen[[:space:]]+//; s/;[[:space:]]*$//" | tr "\n" " " | sed "s/[[:space:]]\+/ /g")
    upstream=$(grep -E "^[[:space:]]*proxy_pass[[:space:]]" "$f" 2>/dev/null | head -n 1 | sed -E "s/^[[:space:]]*proxy_pass[[:space:]]+//; s/;[[:space:]]*$//" | tr -d "\\r\\n")
    tls=no
    case "$listens" in *ssl*) tls=yes ;; esac
    base=$(basename "$f")
    enabled=yes
    printf "FILE\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n" "$base" "$real" "$enabled" "$names" "$listens" "$upstream" "$tls"
  done
done
'`

func (a *App) readWebFile(ctx context.Context, srv model.Server, st *serverDetailState, path string) (string, error) {
	if !isSafeWebConfigPath(path) {
		return "", fmt.Errorf("unsafe config path")
	}
	out, rc, err := a.detailRunCaptured(ctx, srv, st, rootCommandPrefix(srv.Username)+"cat "+shellSingleQuote(path))
	if err != nil {
		return "", err
	}
	if rc != 0 {
		msg := strings.TrimSpace(out)
		if msg == "" {
			msg = "Could not read " + path + "."
		}
		return "", fmt.Errorf("%s", msg)
	}
	return out, nil
}

func (a *App) writeWebFile(ctx context.Context, srv model.Server, st *serverDetailState, path, content string) error {
	if !isSafeWebConfigPath(path) {
		return fmt.Errorf("unsafe config path")
	}
	if len([]byte(content)) > webServerMaxEditableBytes {
		return fmt.Errorf("Config is larger than 1 MB and cannot be saved from the editor.")
	}
	encoded := base64.StdEncoding.EncodeToString([]byte(content))
	// Decode into a temporary file first so a decode failure can never feed an
	// empty stream into tee and truncate the live config.
	cmd := `tmp=$(mktemp) && printf '%s' ` + shellSingleQuote(encoded) +
		` | base64 -d > "$tmp" && ` + rootCommandPrefix(srv.Username) + "tee " + shellSingleQuote(path) +
		` < "$tmp" > /dev/null; __mk_write=$?; rm -f "$tmp"; test $__mk_write -eq 0`
	out, rc, err := a.detailRunCaptured(ctx, srv, st, cmd)
	if err != nil {
		return err
	}
	if rc != 0 {
		msg := strings.TrimSpace(out)
		if msg == "" {
			msg = "Could not write " + path + "."
		}
		return fmt.Errorf("%s", msg)
	}
	return nil
}

func webBasename(path string) string {
	idx := strings.LastIndex(path, "/")
	if idx < 0 {
		return path
	}
	return path[idx+1:]
}

func (a *App) listWebSites(ctx context.Context, srv model.Server, st *serverDetailState, adapter webServerAdapter, configPath string) ([]webServerSite, error) {
	if adapter.ID == "nginx" {
		out, _, err := a.detailRunCaptured(ctx, srv, st, rootCommandPrefix(srv.Username)+nginxSiteListingScript)
		if err != nil {
			return nil, err
		}
		if strings.Contains(out, "--NONE--") || strings.TrimSpace(out) == "" {
			if configPath != "" {
				return []webServerSite{{ID: configPath, Name: "nginx.conf", Path: configPath, Kind: "main"}}, nil
			}
			return nil, nil
		}
		return parseNginxSiteListing(out), nil
	}
	if configPath == "" {
		return nil, nil
	}
	content, err := a.readWebFile(ctx, srv, st, configPath)
	if err != nil {
		return []webServerSite{{ID: configPath, Name: webBasename(configPath), Path: configPath, Kind: "main"}}, nil
	}
	blocks := parseCaddyfileSiteBlocks(content)
	if len(blocks) == 0 {
		return []webServerSite{{ID: configPath, Name: webBasename(configPath), Path: configPath, Kind: "main"}}, nil
	}
	sites := make([]webServerSite, 0, len(blocks))
	for _, block := range blocks {
		sites = append(sites, webServerSite{
			ID:          configPath,
			Name:        block.Address,
			Path:        configPath,
			ServerNames: []string{block.Address},
			Kind:        "site",
			Upstream:    block.Upstream,
			HTTPS:       caddySiteUsesHTTPS(block.Address),
		})
	}
	return sites, nil
}

func (a *App) loadWebAdapterStatus(ctx context.Context, srv model.Server, st *serverDetailState, adapter webServerAdapter) (webServerStatus, error) {
	status := webServerStatus{
		AdapterID:   adapter.ID,
		Label:       adapter.Label,
		ServiceUnit: adapter.ServiceUnit,
	}
	pathOut, rc, err := a.detailRunCaptured(ctx, srv, st, "command -v "+adapter.BinaryName)
	if err != nil {
		return status, err
	}
	binaryPath := strings.TrimSpace(pathOut)
	if rc != 0 || binaryPath == "" {
		status.Error = adapter.BinaryName + " was not found on PATH."
		return status, nil
	}
	status.Installed = true
	status.BinaryPath = binaryPath

	versionCmd := "nginx -v 2>&1"
	if adapter.ID == "caddy" {
		versionCmd = "caddy version 2>&1"
	}
	if verOut, _, err := a.detailRunCaptured(ctx, srv, st, versionCmd); err != nil {
		return status, err
	} else {
		status.Version = parseWebServerVersion(adapter.ID, verOut)
	}

	activeOut, _, err := a.detailRunCaptured(ctx, srv, st, "systemctl is-active "+shellSingleQuote(adapter.ServiceUnit)+" 2>/dev/null || true")
	if err != nil {
		return status, err
	}
	status.Running = strings.ToLower(strings.TrimSpace(activeOut)) == "active"

	enabledOut, _, err := a.detailRunCaptured(ctx, srv, st, "systemctl is-enabled "+shellSingleQuote(adapter.ServiceUnit)+" 2>/dev/null || true")
	if err != nil {
		return status, err
	}
	enabledText := strings.ToLower(strings.TrimSpace(enabledOut))
	status.Enabled = enabledText == "enabled" || enabledText == "enabled-runtime"

	configPath, err := a.resolveWebConfigPath(ctx, srv, st, adapter)
	if err != nil {
		return status, err
	}
	status.ConfigPath = configPath

	validateOut, validateRC, err := a.checkWebConfig(ctx, srv, st, adapter, configPath)
	if err != nil {
		return status, err
	}
	valid, msg := interpretWebConfigCheck(adapter, configPath, validateOut, validateRC)
	status.ConfigValid = valid
	status.ConfigMessage = msg

	sites, err := a.listWebSites(ctx, srv, st, adapter, configPath)
	if err != nil {
		return status, err
	}
	status.Sites = sites
	return status, nil
}

func boolPtr(v bool) *bool { return &v }

func interpretWebConfigCheck(adapter webServerAdapter, configPath, output string, rc int) (*bool, string) {
	text := strings.TrimSpace(output)
	if adapter.ID == "caddy" && configPath == "" {
		return nil, "No Caddyfile found."
	}
	if text == "" && rc != 0 {
		return nil, "Could not validate configuration."
	}
	if rc == 0 {
		return boolPtr(true), text
	}
	return boolPtr(false), text
}

func (a *App) webConfigPathFor(ctx context.Context, srv model.Server, st *serverDetailState, adapter webServerAdapter, siteID string) (string, error) {
	if adapter.ID == "nginx" {
		if siteID != "" {
			if !isSafeWebConfigPath(siteID) {
				return "", fmt.Errorf("unsafe config path")
			}
			return siteID, nil
		}
		path, err := a.resolveWebConfigPath(ctx, srv, st, adapter)
		if err != nil {
			return "", err
		}
		if path == "" {
			return "", fmt.Errorf("Could not determine the nginx configuration path.")
		}
		return path, nil
	}
	path := siteID
	if path == "" {
		var err error
		path, err = a.resolveWebConfigPath(ctx, srv, st, adapter)
		if err != nil {
			return "", err
		}
	}
	if path == "" {
		return "", fmt.Errorf("Could not locate a Caddyfile on this host.")
	}
	if !isSafeWebConfigPath(path) {
		return "", fmt.Errorf("unsafe config path")
	}
	return path, nil
}

func (a *App) readWebConfigContent(ctx context.Context, srv model.Server, st *serverDetailState, adapter *webServerAdapter, siteID string) (string, error) {
	if adapter == nil {
		return "", fmt.Errorf("unknown web server")
	}
	path, err := a.webConfigPathFor(ctx, srv, st, *adapter, siteID)
	if err != nil {
		return "", err
	}
	text, err := a.readWebFile(ctx, srv, st, path)
	if err != nil {
		return "", err
	}
	if len([]byte(text)) > webServerMaxEditableBytes {
		return "", fmt.Errorf("Config is larger than 1 MB and cannot be opened in the editor.")
	}
	return text, nil
}

func (a *App) runWebServiceAction(ctx context.Context, srv model.Server, st *serverDetailState, adapter webServerAdapter, status *webServerStatus, action webServerAction) (string, error) {
	prefix := rootCommandPrefix(srv.Username)
	if adapter.ID == "caddy" && action == webActionReload {
		configPath := ""
		if status != nil {
			configPath = status.ConfigPath
		}
		if configPath == "" || !isSafeWebConfigPath(configPath) {
			if path, err := a.resolveWebConfigPath(ctx, srv, st, adapter); err == nil {
				configPath = path
			}
		}
		if configPath != "" && isSafeWebConfigPath(configPath) {
			out, rc, err := a.detailRunCaptured(ctx, srv, st, prefix+"caddy reload --config "+shellSingleQuote(configPath))
			if err != nil {
				return out, err
			}
			if rc == 0 {
				return out, nil
			}
		}
	}
	out, rc, err := a.detailRunCaptured(ctx, srv, st, prefix+"systemctl "+action.systemctlVerb()+" "+shellSingleQuote(adapter.ServiceUnit))
	if err != nil {
		return out, err
	}
	if rc != 0 {
		text := strings.TrimSpace(out)
		if text == "" {
			text = fmt.Sprintf("systemctl %s %s failed (exit %d).", action.systemctlVerb(), adapter.ServiceUnit, rc)
		}
		return out, fmt.Errorf("%s", text)
	}
	return out, nil
}

func (a *App) executeWebAction(ctx context.Context, srv model.Server, st *serverDetailState, adapter webServerAdapter, status *webServerStatus, action webServerAction) webServerTaskResult {
	title := action.label() + " " + adapter.Label
	var steps []webServerTaskStep

	if action == webActionReload {
		configPath := ""
		if status != nil {
			configPath = status.ConfigPath
		}
		if configPath == "" {
			configPath, _ = a.resolveWebConfigPath(ctx, srv, st, adapter)
		}
		out, rc, err := a.checkWebConfig(ctx, srv, st, adapter, configPath)
		detail := ""
		ok := err == nil && rc == 0
		if err != nil {
			detail = summarizeWebCommandOutput(err.Error(), 0)
		} else if !ok {
			detail = summarizeWebCommandOutput(out, 0)
		} else if summary := summarizeWebCommandOutput(out, 0); summary != "" {
			detail = summary
		} else {
			detail = "Configuration syntax is valid."
		}
		if !ok {
			if detail == "" && err != nil {
				detail = err.Error()
			}
			if detail == "" {
				detail = "Configuration check failed."
			}
			steps = append(steps, webServerTaskStep{ID: "validate", Label: "Config check", Success: false, Detail: detail})
			return webServerTaskResult{
				Success: false, Title: title,
				Summary: "Config check failed: " + detail,
				Steps:   steps, Detail: out,
			}
		}
		steps = append(steps, webServerTaskStep{ID: "validate", Label: "Config check", Success: true, Detail: detail})
	}

	actionOut, actionErr := a.runWebServiceAction(ctx, srv, st, adapter, status, action)
	if actionErr != nil {
		detail := summarizeWebCommandOutput(actionErr.Error(), 0)
		if detail == "" {
			detail = actionErr.Error()
		}
		steps = append(steps, webServerTaskStep{ID: string(action), Label: action.label(), Success: false, Detail: detail})
		return webServerTaskResult{
			Success: false, Title: title,
			Summary: "Failed to " + action.systemctlVerb() + " " + adapter.Label + ": " + detail,
			Steps:   steps, Detail: actionOut,
		}
	}
	steps = append(steps, webServerTaskStep{
		ID: string(action), Label: action.label(), Success: true,
		Detail: adapter.Label + " " + action.systemctlVerb() + " completed.",
	})

	if action == webActionStart || action == webActionStop || action == webActionRestart || action == webActionReload {
		activeOut, _, activeErr := a.detailRunCaptured(ctx, srv, st, "systemctl is-active "+shellSingleQuote(adapter.ServiceUnit)+" 2>/dev/null || true")
		running := activeErr == nil && strings.ToLower(strings.TrimSpace(activeOut)) == "active"
		expected := action != webActionStop
		ok := running == expected
		stateDetail := adapter.ServiceUnit + " is " + strings.TrimSpace(activeOut) + "."
		if running {
			stateDetail = adapter.ServiceUnit + " is active."
		} else if strings.TrimSpace(activeOut) == "" {
			stateDetail = adapter.ServiceUnit + " is inactive."
		}
		steps = append(steps, webServerTaskStep{ID: "verify", Label: "Service state", Success: ok, Detail: stateDetail})
		if !ok {
			summary := adapter.Label + " did not become active after " + action.systemctlVerb() + "."
			if !expected {
				summary = adapter.Label + " is still active after stop."
			}
			return webServerTaskResult{Success: false, Title: title, Summary: summary, Steps: steps, Detail: activeOut}
		}
	}

	summary := ""
	switch action {
	case webActionStart:
		summary = adapter.Label + " started and is running."
	case webActionStop:
		summary = adapter.Label + " stopped."
	case webActionRestart:
		summary = adapter.Label + " restarted and is running."
	case webActionReload:
		summary = adapter.Label + " config reloaded successfully."
	case webActionEnable:
		summary = adapter.Label + " enabled on boot."
	case webActionDisable:
		summary = adapter.Label + " disabled on boot."
	}
	return webServerTaskResult{Success: true, Title: title, Summary: summary, Steps: steps, Detail: actionOut}
}

func (a *App) executeWebValidate(ctx context.Context, srv model.Server, st *serverDetailState, adapter webServerAdapter, status *webServerStatus) webServerTaskResult {
	title := "Validate " + adapter.Label
	configPath := ""
	if status != nil {
		configPath = status.ConfigPath
	}
	if configPath == "" {
		configPath, _ = a.resolveWebConfigPath(ctx, srv, st, adapter)
	}
	if adapter.ID == "caddy" && configPath == "" {
		return webServerTaskResult{
			Success: false, Title: title,
			Summary: "Could not locate a Caddyfile on this host.",
			Steps:   []webServerTaskStep{{ID: "validate", Label: "Config check", Success: false, Detail: "Could not locate a Caddyfile on this host."}},
		}
	}
	out, rc, err := a.checkWebConfig(ctx, srv, st, adapter, configPath)
	if err != nil {
		detail := summarizeWebCommandOutput(err.Error(), 0)
		if detail == "" {
			detail = err.Error()
		}
		return webServerTaskResult{
			Success: false, Title: title, Summary: detail,
			Steps: []webServerTaskStep{{ID: "validate", Label: "Config check", Success: false, Detail: detail}},
		}
	}
	text := strings.TrimSpace(out)
	if rc == 0 {
		summary := summarizeWebCommandOutput(text, 0)
		if summary == "" {
			summary = adapter.Label + " configuration is valid."
		}
		detail := summary
		if text == "" {
			detail = "Configuration syntax is valid."
		}
		return webServerTaskResult{
			Success: true, Title: title, Summary: summary,
			Steps:  []webServerTaskStep{{ID: "validate", Label: "Config check", Success: true, Detail: detail}},
			Detail: text,
		}
	}
	detail := summarizeWebCommandOutput(text, 0)
	if detail == "" {
		detail = adapter.Label + " configuration is invalid."
	}
	return webServerTaskResult{
		Success: false, Title: title, Summary: detail,
		Steps:  []webServerTaskStep{{ID: "validate", Label: "Config check", Success: false, Detail: detail}},
		Detail: text,
	}
}

func (a *App) executeWebApply(ctx context.Context, srv model.Server, st *serverDetailState, adapter webServerAdapter, content string, mode webServerApplyMode, siteID string) webServerTaskResult {
	title := "Save " + adapter.Label + " config"
	switch mode {
	case webApplySaveAndValidate:
		title = "Save & check " + adapter.Label
	case webApplySaveValidateReload:
		title = "Save, check & reload " + adapter.Label
	}
	var steps []webServerTaskStep

	path, err := a.webConfigPathFor(ctx, srv, st, adapter, siteID)
	if err != nil {
		detail := summarizeWebCommandOutput(err.Error(), 0)
		if detail == "" {
			detail = err.Error()
		}
		steps = append(steps, webServerTaskStep{ID: "save", Label: "Save", Success: false, Detail: detail})
		return webServerTaskResult{
			Success: false, Title: title,
			Summary: "Failed to write config: " + detail,
			Steps:   steps,
		}
	}
	if writeErr := a.writeWebFile(ctx, srv, st, path, content); writeErr != nil {
		detail := summarizeWebCommandOutput(writeErr.Error(), 0)
		if detail == "" {
			detail = writeErr.Error()
		}
		steps = append(steps, webServerTaskStep{ID: "save", Label: "Save", Success: false, Detail: detail})
		return webServerTaskResult{
			Success: false, Title: title,
			Summary: "Failed to write config: " + detail,
			Steps:   steps,
		}
	}
	steps = append(steps, webServerTaskStep{ID: "save", Label: "Save", Success: true, Detail: "Config written to disk."})
	if mode == webApplySaveOnly {
		return webServerTaskResult{Success: true, Title: title, Summary: adapter.Label + " config saved.", Steps: steps}
	}

	configPath, _ := a.resolveWebConfigPath(ctx, srv, st, adapter)
	if adapter.ID == "caddy" && configPath == "" {
		configPath = path
	}
	validateOut, validateRC, validateErr := a.checkWebConfig(ctx, srv, st, adapter, configPath)
	if validateErr != nil || validateRC != 0 {
		detail := summarizeWebCommandOutput(validateOut, 0)
		if validateErr != nil {
			detail = summarizeWebCommandOutput(validateErr.Error(), 0)
		}
		if detail == "" {
			detail = "Configuration check failed."
		}
		steps = append(steps, webServerTaskStep{ID: "validate", Label: "Config check", Success: false, Detail: detail})
		summary := "Config saved but check failed. Service was not reloaded."
		if detail != "Configuration check failed." {
			summary = "Config saved but check failed: " + detail
		}
		return webServerTaskResult{Success: false, Title: title, Summary: summary, Steps: steps, Detail: validateOut}
	}
	summaryText := summarizeWebCommandOutput(validateOut, 0)
	validateDetail := "Configuration syntax is valid."
	if summaryText != "" {
		validateDetail = summaryText
	}
	steps = append(steps, webServerTaskStep{ID: "validate", Label: "Config check", Success: true, Detail: validateDetail})
	if mode == webApplySaveAndValidate {
		return webServerTaskResult{
			Success: true, Title: title,
			Summary: adapter.Label + " config saved and validated.",
			Steps:   steps, Detail: validateOut,
		}
	}

	status := &webServerStatus{AdapterID: adapter.ID, Label: adapter.Label, ServiceUnit: adapter.ServiceUnit, ConfigPath: configPath}
	reloadOut, reloadErr := a.runWebServiceAction(ctx, srv, st, adapter, status, webActionReload)
	if reloadErr != nil {
		detail := summarizeWebCommandOutput(reloadErr.Error(), 0)
		if detail == "" {
			detail = reloadErr.Error()
		}
		steps = append(steps, webServerTaskStep{ID: "reload", Label: "Reload", Success: false, Detail: detail})
		return webServerTaskResult{
			Success: false, Title: title,
			Summary: "Config valid but reload failed: " + detail,
			Steps:   steps, Detail: reloadOut,
		}
	}
	steps = append(steps, webServerTaskStep{ID: "reload", Label: "Reload", Success: true, Detail: adapter.Label + " reloaded."})
	activeOut, _, activeErr := a.detailRunCaptured(ctx, srv, st, "systemctl is-active "+shellSingleQuote(adapter.ServiceUnit)+" 2>/dev/null || true")
	running := activeErr == nil && strings.ToLower(strings.TrimSpace(activeOut)) == "active"
	verifyDetail := adapter.ServiceUnit + " is not active after reload."
	if running {
		verifyDetail = adapter.ServiceUnit + " is active."
	}
	steps = append(steps, webServerTaskStep{ID: "verify", Label: "Service state", Success: running, Detail: verifyDetail})
	if !running {
		return webServerTaskResult{
			Success: false, Title: title,
			Summary: "Config saved and valid, but " + adapter.Label + " is not active after reload.",
			Steps:   steps, Detail: activeOut,
		}
	}
	return webServerTaskResult{
		Success: true, Title: title,
		Summary: adapter.Label + " config saved, validated, and reloaded.",
		Steps:   steps,
	}
}

func (a *App) readWebLogs(ctx context.Context, srv model.Server, st *serverDetailState, adapter webServerAdapter) (string, error) {
	prefix := rootCommandPrefix(srv.Username)
	out, rc, err := a.detailRunCaptured(ctx, srv, st, prefix+"journalctl -u "+shellSingleQuote(adapter.ServiceUnit)+" -n 200 --no-pager -o short-iso")
	if err != nil {
		return "", err
	}
	if rc == 0 {
		text := strings.TrimSpace(out)
		if text == "" {
			return "No journal entries for " + adapter.ServiceUnit + ".", nil
		}
		return text, nil
	}
	if adapter.ID == "nginx" {
		fallback := `sh -c 'for f in /var/log/nginx/error.log /var/log/nginx/access.log; do if [ -f "$f" ]; then echo "===== $f ====="; tail -n 200 "$f"; echo; fi; done'`
		out2, rc2, err2 := a.detailRunCaptured(ctx, srv, st, prefix+fallback)
		if err2 != nil {
			return "", err2
		}
		if rc2 == 0 {
			text2 := strings.TrimSpace(out2)
			if text2 == "" {
				return "No nginx log files found.", nil
			}
			return text2, nil
		}
		msg := strings.TrimSpace(out2)
		if msg == "" {
			msg = "Could not read nginx logs."
		}
		return "", fmt.Errorf("%s", msg)
	}
	msg := strings.TrimSpace(out)
	if msg == "" {
		msg = "Could not read journal for " + adapter.ServiceUnit + "."
	}
	return "", fmt.Errorf("%s", msg)
}

// --- Web server load and action orchestration ---

func (a *App) loadServerWebServers(srv model.Server, st *serverDetailState) {
	ws := webStateFor(st)
	if ws.loading.Peek() {
		return
	}
	ws.loading.Set(true)
	ws.error.Set("")
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		detections, err := a.detectWebServers(ctx, srv, st)
		if err != nil {
			a.post(func() {
				ws.loading.Set(false)
				ws.error.Set(err.Error())
			})
			return
		}
		a.post(func() {
			ws.loading.Set(false)
			ws.detections.Set(detections)
			current := ws.adapterID.Peek()
			preferred := ""
			for _, d := range detections {
				if d.Installed && d.AdapterID == current {
					preferred = current
					break
				}
			}
			if preferred == "" {
				for _, d := range detections {
					if d.Installed {
						preferred = d.AdapterID
						break
					}
				}
			}
			if preferred != ws.adapterID.Peek() {
				ws.adapterID.Set(preferred)
				ws.status.Set(nil)
				ws.lastResult.Set(nil)
			}
			if preferred != "" {
				a.loadWebStatus(srv, st)
			}
		})
	}()
}

func (a *App) loadWebStatus(srv model.Server, st *serverDetailState) {
	ws := webStateFor(st)
	if ws.statusLoading.Peek() {
		return
	}
	adapterID := ws.adapterID.Peek()
	if adapterID == "" {
		ws.status.Set(nil)
		return
	}
	adapter := webAdapterByID(adapterID)
	if adapter == nil {
		ws.statusError.Set("Unknown web server: " + adapterID)
		return
	}
	ws.statusLoading.Set(true)
	ws.statusError.Set("")
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		status, err := a.loadWebAdapterStatus(ctx, srv, st, *adapter)
		a.post(func() {
			ws.statusLoading.Set(false)
			if err != nil {
				ws.statusError.Set(err.Error())
				return
			}
			ws.status.Set(&status)
		})
	}()
}

func (a *App) webAdapterSelected(srv model.Server, st *serverDetailState) {
	ws := webStateFor(st)
	ws.status.Set(nil)
	ws.statusError.Set("")
	ws.lastResult.Set(nil)
	a.loadWebStatus(srv, st)
}

func (a *App) requestWebAction(srv model.Server, st *serverDetailState, action webServerAction) {
	ws := webStateFor(st)
	if ws.busy.Peek() {
		return
	}
	adapterID := ws.adapterID.Peek()
	adapter := webAdapterByID(adapterID)
	status := ws.status.Peek()
	if adapter == nil || status == nil {
		return
	}
	run := func() {
		if ws.busy.Peek() {
			return
		}
		ws.busy.Set(true)
		ws.lastResult.Set(nil)
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
			defer cancel()
			result := a.executeWebAction(ctx, srv, st, *adapter, status, action)
			a.post(func() {
				ws.busy.Set(false)
				ws.lastResult.Set(&result)
				if result.Success {
					a.notify(iui.ToneSuccess, result.Summary)
				} else {
					a.notify(iui.ToneDanger, result.Summary)
				}
				a.loadWebStatus(srv, st)
			})
		}()
	}
	if action == webActionStart {
		run()
		return
	}
	body := fmt.Sprintf("Run %s %s on this host.", action.label(), adapter.Label)
	if action.isDestructive() {
		body = fmt.Sprintf("Run %s %s on this host. The service will stop serving traffic until it is started again.", action.label(), adapter.Label)
	}
	tone := iui.ToneNeutral
	if action.isDestructive() {
		tone = iui.ToneDanger
	}
	a.openConfirm(action.label()+" "+adapter.Label+"?", body, action.label()+" "+adapter.Label, tone, func() {
		a.confirmOpen.Set(false)
		run()
	})
}

func (a *App) requestWebValidate(srv model.Server, st *serverDetailState) {
	ws := webStateFor(st)
	if ws.busy.Peek() {
		return
	}
	adapterID := ws.adapterID.Peek()
	adapter := webAdapterByID(adapterID)
	status := ws.status.Peek()
	if adapter == nil || status == nil {
		return
	}
	ws.busy.Set(true)
	ws.lastResult.Set(nil)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		result := a.executeWebValidate(ctx, srv, st, *adapter, status)
		a.post(func() {
			ws.busy.Set(false)
			ws.lastResult.Set(&result)
			if result.Success {
				a.notify(iui.ToneSuccess, result.Summary)
			} else {
				a.notify(iui.ToneDanger, result.Summary)
			}
		})
	}()
}

func (a *App) openWebLogs(srv model.Server, st *serverDetailState) {
	ws := webStateFor(st)
	adapterID := ws.adapterID.Peek()
	adapter := webAdapterByID(adapterID)
	if adapter == nil {
		return
	}
	ws.logsOpen.Set(true)
	ws.logsLoading.Set(true)
	ws.logsText.Set("")
	ws.logsError.Set("")
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		text, err := a.readWebLogs(ctx, srv, st, *adapter)
		a.post(func() {
			ws.logsLoading.Set(false)
			if err != nil {
				ws.logsError.Set(err.Error())
				return
			}
			ws.logsText.Set(text)
		})
	}()
}

// openWebSite opens one site in the system browser, the check a reader runs
// after editing a route.
func (a *App) openWebSite(site webServerSite) {
	url := site.siteURL()
	if url == "" {
		return
	}
	a.openExternalURL(url)
}

func (a *App) confirmWebEditorDiscard(ws *webServerTabState) {
	a.openConfirm("Discard unsaved changes?", "Close the editor without saving your changes to this configuration?", "Discard", iui.ToneDanger, func() {
		a.confirmOpen.Set(false)
		ws.editorOpen.Set(false)
	})
}

func (a *App) closeWebEditor(ws *webServerTabState) {
	if ws.editorSaving.Peek() {
		return
	}
	if ws.editorContent.Peek() != ws.editorSaved.Peek() {
		a.confirmWebEditorDiscard(ws)
		return
	}
	ws.editorOpen.Set(false)
}

func (a *App) openWebEditor(srv model.Server, st *serverDetailState, siteID, name, path string) {
	ws := webStateFor(st)
	adapterID := ws.adapterID.Peek()
	if webAdapterByID(adapterID) == nil {
		return
	}
	if path != "" && !isSafeWebConfigPath(path) {
		a.notify(iui.ToneDanger, "Unsafe config path")
		return
	}
	ws.editorOpen.Set(true)
	ws.editorName.Set(name)
	ws.editorPath.Set(path)
	ws.editorSiteID.Set(siteID)
	ws.editorContent.Set("")
	ws.editorSaved.Set("")
	ws.editorError.Set("")
	ws.editorResult.Set(nil)
	ws.editorLoading.Set(true)
	ws.editorSaving.Set(false)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		adapter := webAdapterByID(adapterID)
		text, err := a.readWebConfigContent(ctx, srv, st, adapter, siteID)
		a.post(func() {
			ws.editorLoading.Set(false)
			if err != nil {
				ws.editorError.Set(err.Error())
				return
			}
			ws.editorContent.Set(text)
			ws.editorSaved.Set(text)
		})
	}()
}

func (a *App) applyWebEditor(srv model.Server, st *serverDetailState, mode webServerApplyMode) {
	ws := webStateFor(st)
	if ws.editorLoading.Peek() || ws.editorSaving.Peek() {
		return
	}
	content := ws.editorContent.Peek()
	if mode == webApplySaveOnly && content == ws.editorSaved.Peek() {
		return
	}
	adapter := webAdapterByID(ws.adapterID.Peek())
	if adapter == nil {
		return
	}
	siteID := ws.editorSiteID.Peek()
	ws.editorSaving.Set(true)
	ws.editorError.Set("")
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		result := a.executeWebApply(ctx, srv, st, *adapter, content, mode, siteID)
		a.post(func() {
			ws.editorSaving.Set(false)
			ws.editorResult.Set(&result)
			if result.Success {
				for _, step := range result.Steps {
					if step.ID == "save" && step.Success {
						ws.editorSaved.Set(content)
						break
					}
				}
				a.notify(iui.ToneSuccess, result.Summary)
				a.loadWebStatus(srv, st)
			} else {
				a.notify(iui.ToneDanger, result.Summary)
			}
		})
	}()
}

// --- Web server UI ---

func (a *App) webResultBanner(result *webServerTaskResult, onDismiss func()) {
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
	col := ui.Column().Style(s.Of(
		s.Width(s.Fill), s.Padding(10, 12), s.Gap(4),
		s.Radius(iui.RadiusControl), s.Background(bg),
	))
	col.Children(func() {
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
				if len(result.Steps) > 0 {
					steps := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(8), s.Wrap(true), s.Align(s.Center)))
					steps.Children(func() {
						for _, step := range result.Steps {
							step := step
							label := "✓ " + step.Label
							if !step.Success {
								label = "✗ " + step.Label
							}
							ui.Text(label).Style(s.Of(
								s.Font(uiFontSans), s.FontSize(11), s.FontWeight(s.Medium), s.TextColor(fg),
							))
						}
					})
				}
				if result.Detail != "" && !result.Success {
					ui.Text(result.Detail).Style(s.Of(
						s.Font(uiFontMono), s.FontSize(11), s.TextColor(fg), s.LineHeight(1.35), s.MaxLines(4),
					))
				}
			})
			if onDismiss != nil {
				iui.IconButton("Dismiss result", iui.CloseIcon, iui.ButtonOptions{
					Kind: iui.KindQuiet, Size: iui.SizeXSmall, OnClick: onDismiss,
				})
			}
		})
	})
}

func (a *App) webLogsDialog(ws *webServerTabState) {
	p := a.colors
	appDialog(ws.logsOpen, iui.DialogOptions{
		Title:     "Web server logs",
		MaxWidth:  900,
		MaxHeight: 720,
		OnClose:   func() { ws.logsOpen.Set(false) },
	}, func() {
		ui.Dynamic(func() {
			loading := ws.logsLoading.Get()
			errMsg := ws.logsError.Get()
			text := ws.logsText.Get()
			col := ui.Column().Style(s.Of(s.Width(s.Fill), s.Gap(10)))
			col.Children(func() {
				switch {
				case loading:
					ui.Row().Style(s.Of(s.Gap(8), s.Align(s.Center))).Children(func() {
						a.appSpinner(16)
						ui.Text("Loading logs…").Style(s.FontSize(12.5), s.TextColor(p.OnSurfaceVariant))
					})
				case errMsg != "":
					iui.Note(iui.ToneDanger, errMsg)
				default:
					ui.Text(text).Style(s.Of(
						s.Font(uiFontMono), s.FontSize(11.5), s.TextColor(p.OnSurface),
						s.LineHeight(1.45),
					))
				}
				footer := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(8), s.Justify(s.End), s.Align(s.Center)))
				footer.Children(func() {
					iui.Button("Close", iui.ButtonOptions{
						Kind: iui.KindQuiet, Size: iui.SizeSmall,
						OnClick: func() { ws.logsOpen.Set(false) },
					})
					iui.Button("Copy", iui.ButtonOptions{
						Kind:     iui.KindOutline,
						Size:     iui.SizeSmall,
						Disabled: loading || errMsg != "" || text == "",
						OnClick: func() {
							a.writeClipboard(text)
							a.notify(iui.ToneSuccess, "Copied to clipboard")
						},
					})
				})
			})
		})
	})
}

func (a *App) webEditorDialog(srv model.Server, st *serverDetailState, ws *webServerTabState) {
	p := a.colors
	appDialog(ws.editorOpen, iui.DialogOptions{
		Title:     "Edit web server config",
		MaxWidth:  960,
		MaxHeight: 760,
		OnClose: func() {
			if ws.editorSaving.Peek() {
				ws.editorOpen.Set(true)
				return
			}
			if !ws.editorLoading.Peek() && ws.editorContent.Peek() != ws.editorSaved.Peek() {
				// The dialog dismiss already set open false; keep editing and
				// ask before dropping unsaved changes.
				ws.editorOpen.Set(true)
				a.confirmWebEditorDiscard(ws)
				return
			}
			ws.editorOpen.Set(false)
		},
	}, func() {
		ui.Dynamic(func() {
			name := ws.editorName.Get()
			path := ws.editorPath.Get()
			loading := ws.editorLoading.Get()
			saving := ws.editorSaving.Get()
			errMsg := ws.editorError.Get()
			content := ws.editorContent.Get()
			saved := ws.editorSaved.Get()
			dirty := content != saved
			result := ws.editorResult.Get()
			col := ui.Column().Style(s.Of(s.Width(s.Fill), s.Gap(10)))
			col.Children(func() {
				ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(8), s.Align(s.Center))).Children(func() {
					ui.Text(name).Style(s.Of(
						s.Font(uiFontSans), s.FontSize(14), s.FontWeight(s.Bold), s.TextColor(p.OnSurface), s.NoShrink(true),
					))
					ui.Text(path).Style(s.Of(
						s.Grow(1), s.MinWidth(0), s.Font(uiFontMono), s.FontSize(11.5),
						s.TextColor(p.OnSurfaceVariant), s.NoWrap(true), s.Overflow(s.Clip),
					))
				})
				if loading {
					ui.Row().Style(s.Of(s.Gap(8), s.Align(s.Center), s.Padding(16))).Children(func() {
						a.appSpinner(16)
						ui.Text("Loading configuration…").Style(s.FontSize(12.5), s.TextColor(p.OnSurfaceVariant))
					})
				} else {
					iui.TextArea(ws.editorContent, iui.FieldOptions{
						Label:       "Configuration",
						Placeholder: "# web server configuration",
					}).Style(s.Of(s.Width(s.Fill), s.MinHeight(360)))
				}
				if errMsg != "" {
					iui.Note(iui.ToneDanger, errMsg)
				}
				if result != nil {
					a.webResultBanner(result, func() { ws.editorResult.Set(nil) })
				}
				footer := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.Wrap(true)))
				footer.Children(func() {
					status := "No unsaved changes"
					if loading {
						status = "Loading…"
					} else if saving {
						status = "Saving…"
					} else if dirty {
						status = "Unsaved changes"
					}
					ui.Text(status).Style(s.Of(
						s.Grow(1), s.Font(uiFontSans), s.FontSize(11.5), s.TextColor(p.OnSurfaceVariant),
					))
					iui.Button("Close", iui.ButtonOptions{
						Kind: iui.KindQuiet, Size: iui.SizeSmall, Disabled: saving,
						OnClick: func() { a.closeWebEditor(ws) },
					})
					iui.Button("Save", iui.ButtonOptions{
						Kind: iui.KindOutline, Size: iui.SizeSmall, Disabled: loading || saving || !dirty,
						OnClick: func() { a.applyWebEditor(srv, st, webApplySaveOnly) },
					})
					iui.Button("Save & check", iui.ButtonOptions{
						Kind: iui.KindOutline, Size: iui.SizeSmall, Disabled: loading || saving,
						OnClick: func() { a.applyWebEditor(srv, st, webApplySaveAndValidate) },
					})
					iui.Button("Save, check & reload", iui.ButtonOptions{
						Kind: iui.KindPrimary, Size: iui.SizeSmall, Disabled: loading || saving,
						OnClick: func() { a.applyWebEditor(srv, st, webApplySaveValidateReload) },
					})
				})
			})
		})
	})
}

func (a *App) webServerHeader(srv model.Server, st *serverDetailState, ws *webServerTabState) {
	p := a.colors
	ui.Dynamic(func() {
		detections := ws.detections.Get()
		status := ws.status.Get()
		statusLoading := ws.statusLoading.Get()
		statusError := ws.statusError.Get()
		busy := ws.busy.Get()
		loading := ws.loading.Get()

		var installedIDs []string
		labels := map[string]string{}
		for _, d := range detections {
			if d.Installed {
				installedIDs = append(installedIDs, d.AdapterID)
				label := d.Label
				if d.Version != "" {
					label += " " + d.Version
				}
				labels[d.AdapterID] = label
			}
		}

		hdr := ui.Column().Style(s.Of(s.Width(s.Fill), s.Padding(12, 16, 10, 16), s.Gap(8), s.NoShrink(true)))
		hdr.Children(func() {
			row := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.Wrap(true)))
			row.Children(func() {
				iui.GlobeIcon.Element(18).Style(s.TextColor(p.Primary), s.NoShrink(true))
				if len(installedIDs) > 1 {
					iui.SelectNamed(ws.adapterID, installedIDs, func(id string) string {
						if label := labels[id]; label != "" {
							return label
						}
						return id
					}, iui.SelectOptions{Label: "Web server", Size: iui.FieldSmall}).
						Style(s.Width(200), s.NoShrink(true)).
						OnChange(func() { a.webAdapterSelected(srv, st) })
				} else if status != nil {
					label := status.Label
					if status.Version != "" {
						label += " " + status.Version
					}
					ui.Text(label).Style(s.Of(
						s.Font(uiFontSans), s.FontSize(14), s.FontWeight(s.Semibold), s.TextColor(p.OnSurface),
					))
				} else {
					ui.Text("Web servers").Style(s.Of(
						s.Font(uiFontSans), s.FontSize(14), s.FontWeight(s.Semibold), s.TextColor(p.OnSurface),
					))
				}
				if status != nil && status.Installed {
					if status.Running {
						iui.Chip("active")
					} else {
						iui.Chip("stopped")
					}
					if status.ConfigValid != nil {
						label := "config invalid"
						if *status.ConfigValid {
							label = "config valid"
						}
						iui.Chip(label)
					}
				}
				ui.Box().Style(s.Grow(1))
				if busy || statusLoading || loading {
					a.appSpinner(16)
				}
				iui.IconButton("Refresh web servers", iui.RefreshIcon, iui.ButtonOptions{
					Kind: iui.KindQuiet, Size: iui.SizeSmall,
					Disabled: loading || busy,
					OnClick:  func() { a.loadServerWebServers(srv, st) },
				})
			})
			if status != nil && status.ConfigPath != "" {
				ui.Text(status.ConfigPath).Style(s.Of(
					s.Font(uiFontMono), s.FontSize(11), s.TextColor(p.OnSurfaceVariant),
					s.NoWrap(true), s.Overflow(s.Clip),
				))
			}
			if statusError != "" {
				iui.Note(iui.ToneDanger, statusError)
			}
			if status != nil && status.Installed {
				actions := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(6), s.Wrap(true), s.Align(s.Center)))
				actions.Children(func() {
					disabled := busy || statusLoading
					iui.Button("Edit config", iui.ButtonOptions{
						Kind: iui.KindOutline, Size: iui.SizeSmall, Disabled: disabled,
						OnClick: func() {
							path := status.ConfigPath
							name := status.Label
							if path != "" {
								name = webBasename(path)
							}
							a.openWebEditor(srv, st, "", name, path)
						},
					})
					iui.Button("Logs", iui.ButtonOptions{
						Kind: iui.KindOutline, Size: iui.SizeSmall, Disabled: disabled,
						OnClick: func() { a.openWebLogs(srv, st) },
					})
					iui.Button("Validate", iui.ButtonOptions{
						Kind: iui.KindQuiet, Size: iui.SizeSmall, Disabled: disabled,
						OnClick: func() { a.requestWebValidate(srv, st) },
					})
					if !status.Running {
						iui.Button("Start", iui.ButtonOptions{
							Kind: iui.KindPrimary, Size: iui.SizeSmall, Disabled: disabled,
							OnClick: func() { a.requestWebAction(srv, st, webActionStart) },
						})
					} else {
						iui.Button("Reload", iui.ButtonOptions{
							Kind: iui.KindOutline, Size: iui.SizeSmall, Disabled: disabled,
							OnClick: func() { a.requestWebAction(srv, st, webActionReload) },
						})
					}
					if status.Running {
						iui.Button("Stop", iui.ButtonOptions{
							Kind: iui.KindDanger, Size: iui.SizeSmall, Disabled: disabled,
							OnClick: func() { a.requestWebAction(srv, st, webActionStop) },
						})
					}
					iui.Button("Restart", iui.ButtonOptions{
						Kind: iui.KindQuiet, Size: iui.SizeSmall, Disabled: disabled,
						OnClick: func() { a.requestWebAction(srv, st, webActionRestart) },
					})
					if status.Enabled {
						iui.Button("Disable", iui.ButtonOptions{
							Kind: iui.KindQuiet, Size: iui.SizeSmall, Disabled: disabled,
							OnClick: func() { a.requestWebAction(srv, st, webActionDisable) },
						})
					} else {
						iui.Button("Enable", iui.ButtonOptions{
							Kind: iui.KindQuiet, Size: iui.SizeSmall, Disabled: disabled,
							OnClick: func() { a.requestWebAction(srv, st, webActionEnable) },
						})
					}
				})
			}
		})
	})
}

func (a *App) detailWebServerTab(srv model.Server, st *serverDetailState) {
	p := a.colors
	ws := webStateFor(st)
	root := ui.Column().Style(s.Of(
		tabBodyMotion, s.Enter(s.Opacity(0), s.Y(4)), s.Exit(s.Opacity(0)),
		s.Width(s.Fill), s.Height(s.Fill), s.MinHeight(0),
	))
	root.Children(func() {
		a.webServerHeader(srv, st, ws)
		iui.ScrollView(iui.ScrollOptions{Color: p.Container}, func() {
			ui.Dynamic(func() {
				loading := ws.loading.Get()
				errMsg := ws.error.Get()
				detections := ws.detections.Get()
				status := ws.status.Get()
				statusLoading := ws.statusLoading.Get()
				statusErr := ws.statusError.Get()
				result := ws.lastResult.Get()

				wrap := ui.Column().Style(s.Of(s.Width(s.Fill), s.Padding(0, 16, 16, 16), s.Gap(10)))
				wrap.Children(func() {
					if result != nil {
						a.webResultBanner(result, func() { ws.lastResult.Set(nil) })
					}
					if loading && len(detections) == 0 && status == nil {
						ui.Row().Style(s.Of(s.Padding(24), s.Justify(s.Center), s.Align(s.Center), s.Gap(8))).Children(func() {
							a.appSpinner(18)
							ui.Text("Detecting web servers…").Style(s.FontSize(13), s.TextColor(p.OnSurfaceVariant))
						})
						return
					}
					if errMsg != "" && len(detections) == 0 {
						iui.EmptyState(iui.EmptyStateOptions{
							Icon:  iui.GlobeIcon,
							Title: "Web servers unavailable",
							Body:  errMsg,
							Action: func() {
								a.tonalButton("Retry", iui.RefreshIcon, func() { a.loadServerWebServers(srv, st) })
							},
						})
						return
					}
					installed := 0
					for _, d := range detections {
						if d.Installed {
							installed++
						}
					}
					if !loading && len(detections) > 0 && installed == 0 {
						iui.EmptyState(iui.EmptyStateOptions{
							Icon:  iui.GlobeIcon,
							Title: "No web servers found",
							Body:  "Install nginx or caddy on this host to manage sites and configuration here.",
							Action: func() {
								a.tonalButton("Refresh", iui.RefreshIcon, func() { a.loadServerWebServers(srv, st) })
							},
						})
						return
					}
					if errMsg != "" {
						iui.Note(iui.ToneDanger, errMsg)
					}
					if statusErr != "" {
						iui.Note(iui.ToneDanger, statusErr)
					}
					if status == nil {
						if statusLoading {
							ui.Row().Style(s.Of(s.Padding(24), s.Justify(s.Center), s.Align(s.Center), s.Gap(8))).Children(func() {
								a.appSpinner(18)
								ui.Text("Loading web server status…").Style(s.FontSize(13), s.TextColor(p.OnSurfaceVariant))
							})
						} else {
							iui.EmptyState(iui.EmptyStateOptions{
								Icon:  iui.GlobeIcon,
								Title: "Web server status not loaded",
								Body:  "Detect and read the web server configuration from this host.",
								Action: func() {
									a.tonalButton("Load status", iui.RefreshIcon, func() { a.loadWebStatus(srv, st) })
								},
							})
						}
						return
					}
					if !status.Installed {
						body := status.Error
						if body == "" {
							body = status.Label + " was not found on PATH."
						}
						iui.EmptyState(iui.EmptyStateOptions{
							Icon:  iui.GlobeIcon,
							Title: status.Label + " not installed",
							Body:  body,
							Action: func() {
								a.tonalButton("Refresh", iui.RefreshIcon, func() { a.loadServerWebServers(srv, st) })
							},
						})
						return
					}
					if status.Error != "" {
						iui.Note(iui.ToneDanger, status.Error)
					}
					if status.ConfigMessage != "" && status.ConfigValid != nil && !*status.ConfigValid {
						iui.Note(iui.ToneDanger, status.ConfigMessage)
					}
					if statusLoading {
						ui.Row().Style(s.Of(s.Gap(8), s.Align(s.Center))).Children(func() {
							a.appSpinner(14)
							ui.Text("Refreshing status…").Style(s.FontSize(12), s.TextColor(p.OnSurfaceVariant))
						})
					}
					if len(status.Sites) == 0 {
						iui.EmptyState(iui.EmptyStateOptions{
							Icon:  iui.GlobeIcon,
							Title: "No sites found for " + status.Label,
							Body:  "Open the main configuration file to add a site block.",
							Action: func() {
								a.tonalButton("Edit config", iui.EditIcon, func() {
									path := status.ConfigPath
									name := status.Label
									if path != "" {
										name = webBasename(path)
									}
									a.openWebEditor(srv, st, "", name, path)
								})
							},
						})
						return
					}

					ui.Text("Sites (" + strconv.Itoa(len(status.Sites)) + ")").Style(s.Of(
						s.Font(uiFontSans), s.FontSize(12), s.FontWeight(s.Semibold),
						s.TextColor(p.OnSurfaceVariant), s.Padding(4, 4),
					))
					for _, site := range status.Sites {
						site := site
						row := ui.Row().Style(s.Of(
							s.Width(s.Fill), s.Padding(8, 10), s.Gap(10), s.Align(s.Center),
							s.Radius(iui.RadiusMark),
							s.Hover(s.Background(p.ContainerHigh.Alpha(0.6))),
						))
						row.Children(func() {
							iconColor := p.Primary
							if !site.Enabled {
								iconColor = p.OnSurfaceVariant
							}
							iui.GlobeIcon.Element(16).Style(s.TextColor(iconColor), s.NoShrink(true))
							info := ui.Column().Style(s.Of(s.Grow(1), s.MinWidth(0), s.Gap(2)))
							info.Children(func() {
								top := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.Wrap(true)))
								top.Children(func() {
									ui.Text(site.Name).Style(s.Of(
										s.Font(uiFontMono), s.FontSize(13), s.FontWeight(s.Medium),
										s.TextColor(p.OnSurface), s.NoWrap(true), s.Overflow(s.Clip),
									))
									if site.Kind != "main" {
										if site.HTTPS {
											ui.Text("TLS").Style(s.Of(
												s.Font(uiFontSans), s.FontSize(10.5), s.FontWeight(s.Semibold),
												s.TextColor(p.Primary),
											))
										} else {
											ui.Text("Plain HTTP").Style(s.Of(
												s.Font(uiFontSans), s.FontSize(10.5), s.FontWeight(s.Semibold),
												s.TextColor(p.Tertiary),
											))
										}
									}
									if !site.Enabled {
										ui.Text("disabled").Style(s.Of(
											s.Font(uiFontSans), s.FontSize(10.5), s.TextColor(p.OnSurfaceVariant),
										))
									}
								})
								meta := site.displayNames()
								if site.Upstream != "" {
									meta += "  →  " + site.Upstream
								}
								if meta != "" && meta != site.Name {
									ui.Text(meta).Style(s.Of(
										s.Font(uiFontSans), s.FontSize(12), s.TextColor(p.OnSurfaceVariant),
										s.NoWrap(true), s.Overflow(s.Clip),
									))
								}
								if site.Path != "" {
									ui.Text(site.Path).Style(s.Of(
										s.Font(uiFontMono), s.FontSize(11), s.TextColor(p.OnSurfaceVariant),
										s.NoWrap(true), s.Overflow(s.Clip),
									))
								}
							})
							if site.siteURL() != "" {
								iui.IconButton("Open "+site.Name, iui.ExternalIcon, iui.ButtonOptions{
									Kind: iui.KindQuiet, Size: iui.SizeSmall,
									OnClick: func() { a.openWebSite(site) },
								})
							}
							iui.IconButton("Edit "+site.Name, iui.EditIcon, iui.ButtonOptions{
								Kind: iui.KindQuiet, Size: iui.SizeSmall,
								OnClick: func() {
									a.openWebEditor(srv, st, site.Path, site.Name, site.Path)
								},
							})
						})
					}
				})
			})
		})
	})
	a.webLogsDialog(ws)
	a.webEditorDialog(srv, st, ws)
}
