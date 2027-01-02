package maidcafe

import (
	"context"
	"encoding/base64"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"maidkit/internal/update"
)

// MaidCafe distribution metadata: the Solsynth Distribution / Express product
// that publishes platform bundles of the daemon.
const (
	MaidCafeProductID       = "36221713-7909-4132-bfca-d800bd69fdc2"
	MaidCafeDistributionAPI = "https://dx.solsynth.dev/api"
)

// Detection output markers printed by the detect script.
const detectScript = `set +e
for path in \
  /usr/local/bin/maidcafe-daemon \
  /etc/maidcafe \
  /etc/systemd/system/maidcafe-daemon.service
do
  if [ -e "$path" ]; then
    printf 'path:%s\n' "$path"
  fi
done
if [ -f /etc/maidcafe/maidkit-managed ]; then
  printf '%s\n' 'managed'
fi
if command -v systemctl >/dev/null 2>&1 &&
   systemctl is-active --quiet maidcafe-daemon
then
  printf '%s\n' 'service:maidcafe-daemon(active)'
fi
if command -v pgrep >/dev/null 2>&1; then
  for pid in $(pgrep -x maidcafe-daemon 2>/dev/null); do
    printf 'process:maidcafe-daemon(%s)\n' "$pid"
  done
fi`

// BuildDetectScript returns the shell probe that lists MaidCafe artifacts,
// services and processes already present on a host.
func BuildDetectScript() string { return detectScript }

// InstallDetection is the parsed result of BuildDetectScript.
type InstallDetection struct {
	Paths         []string
	Managed       bool
	ServiceActive bool
	Processes     []int
}

// Present reports whether anything MaidCafe-related was found.
func (d InstallDetection) Present() bool {
	return len(d.Paths) > 0 || d.Managed || d.ServiceActive || len(d.Processes) > 0
}

// ParseInstallDetection parses the detect script's output lines.
func ParseInstallDetection(output string) InstallDetection {
	var out InstallDetection
	for _, raw := range strings.Split(strings.ReplaceAll(output, "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		if line == "managed" {
			out.Managed = true
			continue
		}
		kind, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		value = strings.TrimSpace(value)
		switch kind {
		case "path":
			if value != "" {
				out.Paths = append(out.Paths, value)
			}
		case "service":
			if strings.HasPrefix(value, "maidcafe-daemon") {
				out.ServiceActive = strings.Contains(value, "active")
			}
		case "process":
			if start := strings.Index(value, "("); start >= 0 {
				if end := strings.Index(value[start+1:], ")"); end >= 0 {
					if pid, err := strconv.Atoi(value[start+1 : start+1+end]); err == nil {
						out.Processes = append(out.Processes, pid)
					}
				}
			}
		}
	}
	return out
}

// PrivConfig is the daemon's [daemon.priv] routing section.
type PrivConfig struct {
	Helper   string
	Systemd  bool
	Packages bool
	Firewall bool
}

// InstallOptions configures BuildInstallScript and its base config.
type InstallOptions struct {
	DaemonID          string
	CloudURL          string
	CloudSecret       string
	ArtifactURL       string
	Version           string
	Transport         string
	ListenHost        string
	Port              int
	APISecret         string
	MetricsInterval   string
	LogsInterval      string
	RequestTimeout    string
	ScriptTimeout     string
	SlowOpTimeout     string
	MaxBodyBytes      int
	MaxConcurrentRuns int
	FileRoots         []FileRoot
	Priv              *PrivConfig
	UpdateOnly        bool
}

// DefaultInstallOptions returns the daemon's default install settings.
func DefaultInstallOptions() InstallOptions {
	cfg := DefaultDaemonConfig()
	return InstallOptions{
		Transport:         cfg.Transport,
		ListenHost:        cfg.ListenHost,
		Port:              cfg.Port,
		MetricsInterval:   cfg.MetricsInterval,
		LogsInterval:      cfg.LogsInterval,
		RequestTimeout:    cfg.RequestTimeout,
		ScriptTimeout:     cfg.ScriptTimeout,
		SlowOpTimeout:     cfg.SlowOpTimeout,
		MaxBodyBytes:      cfg.MaxBodyBytes,
		MaxConcurrentRuns: cfg.MaxConcurrentRuns,
	}
}

func (o InstallOptions) normalized() InstallOptions {
	def := DefaultInstallOptions()
	if strings.TrimSpace(o.Transport) == "" {
		o.Transport = def.Transport
	}
	o.Transport = strings.ToLower(strings.TrimSpace(o.Transport))
	if strings.TrimSpace(o.ListenHost) == "" {
		o.ListenHost = def.ListenHost
	}
	if o.Port == 0 {
		o.Port = def.Port
	}
	if strings.TrimSpace(o.MetricsInterval) == "" {
		o.MetricsInterval = def.MetricsInterval
	}
	if strings.TrimSpace(o.LogsInterval) == "" {
		o.LogsInterval = def.LogsInterval
	}
	if strings.TrimSpace(o.RequestTimeout) == "" {
		o.RequestTimeout = def.RequestTimeout
	}
	if strings.TrimSpace(o.ScriptTimeout) == "" {
		o.ScriptTimeout = def.ScriptTimeout
	}
	if strings.TrimSpace(o.SlowOpTimeout) == "" {
		o.SlowOpTimeout = def.SlowOpTimeout
	}
	if o.MaxBodyBytes == 0 {
		o.MaxBodyBytes = def.MaxBodyBytes
	}
	if o.MaxConcurrentRuns == 0 {
		o.MaxConcurrentRuns = def.MaxConcurrentRuns
	}
	return o
}

// BaseConfigTOML renders the fresh daemon configuration an installer writes.
func BaseConfigTOML(opts InstallOptions) string {
	opts = opts.normalized()
	var b strings.Builder
	b.WriteString("[daemon]\n")
	if strings.TrimSpace(opts.DaemonID) != "" {
		b.WriteString("id = " + TomlString(opts.DaemonID) + "\n")
	}
	if strings.TrimSpace(opts.Version) != "" {
		b.WriteString("version = " + TomlString(opts.Version) + "\n")
	}
	b.WriteString("transport = " + TomlString(opts.Transport) + "\n")
	if opts.Transport != "stdio" {
		b.WriteString("listen = " + TomlString(fmt.Sprintf("%s:%d", opts.ListenHost, opts.Port)) + "\n")
	}
	if strings.TrimSpace(opts.APISecret) != "" {
		b.WriteString("metricsSecret = " + TomlString(opts.APISecret) + "\n")
	}
	b.WriteString("cloudUrl = " + TomlString(opts.CloudURL) + "\n")
	b.WriteString("cloudSecret = " + TomlString(opts.CloudSecret) + "\n")
	b.WriteString("metricsInterval = " + TomlString(opts.MetricsInterval) + "\n")
	b.WriteString("logsInterval = " + TomlString(opts.LogsInterval) + "\n")
	b.WriteString("requestTimeout = " + TomlString(opts.RequestTimeout) + "\n")
	b.WriteString("scriptTimeout = " + TomlString(opts.ScriptTimeout) + "\n")
	b.WriteString("slowOpTimeout = " + TomlString(opts.SlowOpTimeout) + "\n")
	b.WriteString(fmt.Sprintf("maxBodyBytes = %d\n", opts.MaxBodyBytes))
	b.WriteString(fmt.Sprintf("maxConcurrentRuns = %d\n", opts.MaxConcurrentRuns))
	b.WriteString("actionsDir = " + TomlString("/etc/maidcafe/actions") + "\n")
	if len(opts.FileRoots) > 0 {
		b.WriteString("\n[daemon.files]\n")
		b.WriteString("enabled = true\n")
		b.WriteString("allowWrite = true\n")
		for _, root := range opts.FileRoots {
			root = root.Normalized()
			b.WriteString("\n[[daemon.files.roots]]\n")
			b.WriteString("path = " + TomlString(root.Path) + "\n")
			if root.Privileged {
				b.WriteString("privileged = true\n")
				if strings.TrimSpace(root.Profile) != "" {
					b.WriteString("profile = " + TomlString(root.Profile) + "\n")
				}
				if len(root.Modes) > 0 {
					b.WriteString("modes = " + TomlStringList(root.Modes) + "\n")
				}
			}
		}
	}
	if opts.Priv != nil {
		b.WriteString("\n[daemon.priv]\n")
		if strings.TrimSpace(opts.Priv.Helper) != "" {
			b.WriteString("helper = " + TomlString(opts.Priv.Helper) + "\n")
		}
		b.WriteString(fmt.Sprintf("systemd = %t\n", opts.Priv.Systemd))
		b.WriteString(fmt.Sprintf("packages = %t\n", opts.Priv.Packages))
		b.WriteString(fmt.Sprintf("firewall = %t\n", opts.Priv.Firewall))
	}
	return b.String()
}

func systemdUnitText(hasRunAsUsers bool) string {
	nnp := ""
	if !hasRunAsUsers {
		nnp = "NoNewPrivileges=true\n"
	}
	return `[Unit]
Description=MaidCafe daemon
After=network-online.target

[Service]
User=maidcafe
Group=maidcafe
ExecStart=/usr/local/bin/maidcafe-daemon --config /etc/maidcafe/config.toml
ExecReload=/bin/kill -HUP $MAINPID
Restart=on-failure
RuntimeDirectory=maidcafe
RuntimeDirectoryMode=0750
RuntimeDirectoryPreserve=yes
` + nnp + `ReadWritePaths=/etc/maidcafe
PrivateTmp=true

[Install]
WantedBy=multi-user.target
`
}

// operatorAccessScript grants the SSH login operator group/ACL access to the
// daemon config and Unix socket when available.
func operatorAccessScript() string {
	return `if [ -n "${SUDO_USER:-}" ] && [ "$SUDO_USER" != "root" ] && id "$SUDO_USER" >/dev/null 2>&1; then
  usermod -aG maidcafe "$SUDO_USER" 2>/dev/null || true
  if command -v setfacl >/dev/null 2>&1; then
    [ -e /etc/maidcafe/config.toml ] && setfacl -m "u:${SUDO_USER}:rw" /etc/maidcafe/config.toml 2>/dev/null || true
    [ -d /run/maidcafe ] && setfacl -m "u:${SUDO_USER}:rx" -d -m "u:${SUDO_USER}:rw" /run/maidcafe 2>/dev/null || true
    [ -S /run/maidcafe/daemon.sock ] && setfacl -m "u:${SUDO_USER}:rw" /run/maidcafe/daemon.sock 2>/dev/null || true
  fi
fi
`
}

// BuildInstallScript builds the privileged shell script that installs or
// updates the MaidCafe daemon bundle. The artifact URL is base64-embedded so
// it never appears as a shell argument or in the visible script.
func BuildInstallScript(opts InstallOptions) (string, error) {
	opts = opts.normalized()
	if strings.TrimSpace(opts.ArtifactURL) == "" {
		return "", fmt.Errorf("artifact URL is required")
	}
	if opts.Transport != "http" && opts.Transport != "stdio" {
		return "", fmt.Errorf("transport must be http or stdio")
	}
	if opts.Transport != "stdio" {
		if !configListenHostExpr.MatchString(opts.ListenHost) {
			return "", fmt.Errorf("listen host contains invalid characters")
		}
		if opts.Port < 1024 || opts.Port > 65535 {
			return "", fmt.Errorf("port must be between 1024 and 65535")
		}
	}
	if opts.MaxBodyBytes <= 0 || opts.MaxConcurrentRuns <= 0 {
		return "", fmt.Errorf("limits must be positive")
	}
	for _, root := range opts.FileRoots {
		if !root.Valid() {
			return "", fmt.Errorf("file root %q needs an absolute path, and a privileged one needs a profile and permitted modes", root.Path)
		}
	}
	if strings.TrimSpace(opts.APISecret) == "" {
		secret, err := GenerateSecret()
		if err != nil {
			return "", err
		}
		opts.APISecret = secret
	}
	stdio := opts.Transport == "stdio"
	healthHost := opts.ListenHost
	if healthHost == "0.0.0.0" || healthHost == "::" || healthHost == "[::]" {
		healthHost = "127.0.0.1"
	}
	healthURL := fmt.Sprintf("http://%s:%d/health", healthHost, opts.Port)
	encodedArtifactURL := base64.StdEncoding.EncodeToString([]byte(opts.ArtifactURL))
	binaryInstall := `work_dir="$(mktemp -d "${TMPDIR:-/tmp}/maidcafe-install.XXXXXX")"
trap 'rm -rf "$work_dir"' EXIT

printf '%s' '` + encodedArtifactURL + `' | base64 -d > "$work_dir/artifact.url"
mkdir -p "$work_dir/extracted"
curl --fail --location --retry 3 --silent --show-error "$(cat "$work_dir/artifact.url")" \
  --output "$work_dir/maidcafe-daemon.tar"
tar -xf "$work_dir/maidcafe-daemon.tar" -C "$work_dir/extracted"
daemon_binary="$(find "$work_dir/extracted" -type f -name maidcafe-daemon -print -quit)"
test -n "$daemon_binary"

install -o root -g root -m 0755 "$daemon_binary" /usr/local/bin/maidcafe-daemon

mcc_binary="$(find "$work_dir/extracted" -type f -name mcc -print -quit)"
if [ -n "$mcc_binary" ]; then
  install -o root -g root -m 0755 "$mcc_binary" /usr/local/bin/mcc
fi

helper_binary="$(find "$work_dir/extracted" -type f -name maidkit-priv -print -quit)"
if [ -n "$helper_binary" ]; then
  install -d -o root -g root -m 0755 /usr/local/libexec
  install -o root -g root -m 0755 "$helper_binary" /usr/local/libexec/maidkit-priv
fi
`
	restartHealth := ""
	if !stdio {
		restartHealth = `systemctl restart maidcafe-daemon
metricsSecret="$(awk -F'"' '/metricsSecret[[:space:]]*=/ {print $2; exit}' /etc/maidcafe/config.toml)"
i=0
while [ "$i" -lt 10 ]; do
  if curl --fail --silent --max-time 2 \
    -H "Authorization: Bearer $metricsSecret" ` + healthURL + ` >/dev/null
  then
    break
  fi
  i=$((i + 1))
  sleep 1
done
if ! curl --fail --silent --show-error --max-time 2 \
  -H "Authorization: Bearer $metricsSecret" ` + healthURL + ` >/dev/null
then
  echo "MaidCafe daemon did not become healthy." >&2
  systemctl status maidcafe-daemon --no-pager || true
  journalctl -u maidcafe-daemon -n 50 --no-pager || true
  exit 1
fi
`
	}
	versionBump := ""
	if v := strings.TrimSpace(opts.Version); v != "" {
		tomlVersion := TomlString(v)
		sedVersion := strings.NewReplacer(`\`, `\\`, `&`, `\&`, `|`, `\|`).Replace(tomlVersion)
		encodedVersion := base64.StdEncoding.EncodeToString([]byte(sedVersion))
		versionBump = `new_version="$(printf '%s' '` + encodedVersion + `' | base64 -d)"
if [ -n "$new_version" ]; then
  version_re='^version[[:space:]]*='
  if grep -q "$version_re" /etc/maidcafe/config.toml; then
    sed -i "s|$version_re.*|version = $new_version|" /etc/maidcafe/config.toml
  else
    printf '\nversion = %s\n' "$new_version" >> /etc/maidcafe/config.toml
  fi
fi
`
	}
	systemctlCheck := ""
	if !stdio {
		systemctlCheck = `command -v systemctl >/dev/null 2>&1 || {
  echo "MaidCafe daemon installation requires systemd." >&2
  exit 1
}
`
	}
	if opts.UpdateOnly {
		return "set -eu\n" + systemctlCheck + binaryInstall + versionBump + restartHealth + operatorAccessScript(), nil
	}
	userInstall := ""
	if !stdio {
		userInstall = `getent group maidcafe >/dev/null 2>&1 || groupadd --system maidcafe
if ! id maidcafe >/dev/null 2>&1; then
  useradd --system --home /var/lib/maidcafe --create-home --gid maidcafe maidcafe
fi
`
	}
	encodedConfig := base64.StdEncoding.EncodeToString([]byte(BaseConfigTOML(opts)))
	configPath := "/etc/maidcafe/config.toml"
	configInstall := "install -o root -g maidcafe -m 0660"
	if stdio {
		configPath = "/etc/maidcafe/config.stdio.toml"
		configInstall = "install -o root -g root -m 0644"
	}
	serviceInstall := ""
	if !stdio {
		hasRunAs := opts.Priv != nil && (opts.Priv.Systemd || opts.Priv.Packages || opts.Priv.Firewall)
		serviceInstall = `cat > "$work_dir/maidcafe-daemon.service" <<'EOF'
` + systemdUnitText(hasRunAs) + `EOF
install -o root -g root -m 0644 "$work_dir/maidcafe-daemon.service" /etc/systemd/system/maidcafe-daemon.service
systemctl daemon-reload
systemctl enable maidcafe-daemon
` + restartHealth + operatorAccessScript()
	}
	preserveBlocks := ""
	if !stdio {
		preserveBlocks = `if [ -f ` + configPath + ` ]; then
  awk '
    /^\[(daemon\.(files|priv|terminal|terminal\.relay|agent|autoUpdate|modules|compose))\]/ { keep=1; print ""; print; next }
    /^\[\[daemon\.files\.roots\]\]/ { keep=1; print ""; print; next }
    /^\[/ { keep=0 }
    keep { print }
  ' ` + configPath + ` >> "$work_dir/config.toml"
fi
`
	}
	privScript := ""
	if opts.FileRoots != nil {
		var perr error
		privScript, perr = BuildPrivScript(opts.FileRoots, stdio, "", nil, nil)
		if perr != nil {
			return "", perr
		}
	}
	return "set -eu\n" + systemctlCheck + userInstall + binaryInstall + privScript +
		`install -d -o root -g root -m 0755 /etc/maidcafe
printf '%s\n' 'maidkit' > "$work_dir/maidkit-managed"
install -o root -g root -m 0644 "$work_dir/maidkit-managed" /etc/maidcafe/maidkit-managed
printf '%s' '` + encodedConfig + `' | base64 -d > "$work_dir/config.toml"
` + preserveBlocks + configInstall + ` "$work_dir/config.toml" ` + configPath + `
if [ ! -f /etc/maidcafe/host-id ]; then
  host_id="$(cat /proc/sys/kernel/random/uuid 2>/dev/null || printf '%s-%s' "$(date +%s)" "$$")"
  printf '%s\n' "$host_id" > /etc/maidcafe/host-id
  chmod 0644 /etc/maidcafe/host-id
fi
` + serviceInstall, nil
}

// BuildUninstallScript builds the guarded cleanup script for a MaidKit-managed
// MaidCafe installation. It refuses unless the ownership marker says maidkit
// and refuses to remove the binary while the daemon still runs.
func BuildUninstallScript(removeUser bool) string {
	userCleanup := ""
	if removeUser {
		userCleanup = `if id maidcafe >/dev/null 2>&1 && command -v userdel >/dev/null 2>&1; then
  userdel --remove maidcafe 2>/dev/null || userdel maidcafe 2>/dev/null || true
fi
`
	}
	return `set -eu
managed_marker=/etc/maidcafe/maidkit-managed
if [ ! -f "$managed_marker" ] ||
   [ "$(cat "$managed_marker" 2>/dev/null)" != "maidkit" ]; then
  echo "Refusing to remove an installation that MaidKit does not own." >&2
  exit 1
fi

if command -v systemctl >/dev/null 2>&1; then
  systemctl disable --now maidcafe-daemon 2>/dev/null || true
  rm -f /etc/systemd/system/maidcafe-daemon.service
  systemctl daemon-reload 2>/dev/null || true
fi

if command -v pgrep >/dev/null 2>&1 && pgrep -x maidcafe-daemon >/dev/null 2>&1; then
  echo "MaidCafe daemon is still running; refusing to remove its binary." >&2
  exit 1
fi

rm -f /etc/sudoers.d/maidcafe-actions
rm -f /etc/sudoers.d/maidcafe-agent
rm -f /etc/sudoers.d/maidkit-priv
rm -f /usr/local/libexec/maidkit-priv
rm -rf /etc/maidkit
rm -f /usr/local/bin/maidcafe-daemon
rm -rf /etc/maidcafe
` + userCleanup
}

// DistributionTarget is the normalized platform/architecture pair used by
// Solsynth Express artifact names.
type DistributionTarget struct {
	Platform     string
	Architecture string
}

func (t DistributionTarget) String() string { return t.Platform + "/" + t.Architecture }

// DistributionArtifact is one published MaidCafe daemon bundle.
type DistributionArtifact struct {
	DownloadURL string
	Version     string
}

// PlatformForUname maps `uname -s` output to the distribution platform name.
func PlatformForUname(uname string) string {
	switch strings.ToLower(strings.TrimSpace(uname)) {
	case "linux":
		return "linux"
	case "darwin":
		return "macos"
	case "windows", "mingw", "msys", "cygwin":
		return "windows"
	default:
		value := strings.ToLower(strings.TrimSpace(uname))
		if strings.HasPrefix(value, "mingw") || strings.HasPrefix(value, "msys") || strings.HasPrefix(value, "cygwin") {
			return "windows"
		}
		return value
	}
}

// ArchitectureForUname maps `uname -m` output to the distribution arch name.
func ArchitectureForUname(machine string) string {
	switch strings.ToLower(strings.TrimSpace(machine)) {
	case "x86_64", "amd64", "x64":
		return "amd64"
	case "aarch64", "arm64", "armv8l", "armv8b":
		return "arm64"
	case "armv7l", "armv7", "armhf":
		return "armv7"
	case "i386", "i486", "i586", "i686", "x86":
		return "x86"
	default:
		return strings.ToLower(strings.TrimSpace(machine))
	}
}

// TargetProbeScript prints the remote host's OS and CPU machine name.
func TargetProbeScript() string {
	return `printf 'MAIDKIT_OS=%s\n' "$(uname -s 2>/dev/null)"
printf 'MAIDKIT_ARCH=%s\n' "$(uname -m 2>/dev/null)"`
}

var targetLinePattern = regexp.MustCompile(`^MAIDKIT_(OS|ARCH)=(.*)$`)

// ParseDistributionTarget parses TargetProbeScript's output.
func ParseDistributionTarget(output string) (DistributionTarget, error) {
	var osName, archName string
	for _, raw := range strings.Split(strings.ReplaceAll(output, "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		if m := targetLinePattern.FindStringSubmatch(line); m != nil {
			switch m[1] {
			case "OS":
				osName = strings.TrimSpace(m[2])
			case "ARCH":
				archName = strings.TrimSpace(m[2])
			}
		}
	}
	if osName == "" || archName == "" {
		return DistributionTarget{}, fmt.Errorf("could not determine the remote host platform and architecture (uname returned: %s)", strings.TrimSpace(output))
	}
	return DistributionTarget{
		Platform:     PlatformForUname(osName),
		Architecture: ArchitectureForUname(archName),
	}, nil
}

// FetchDistributionArtifact resolves the latest published MaidCafe bundle for
// platform/architecture through the Distribution API. An empty channel picks
// the first published channel that carries a matching artifact, mirroring the
// Flutter app's automatic preset so the user never has to supply a URL.
func FetchDistributionArtifact(ctx context.Context, apiBase, productID, channel, platform, architecture string) (*DistributionArtifact, error) {
	if strings.TrimSpace(apiBase) == "" {
		apiBase = MaidCafeDistributionAPI
	}
	if strings.TrimSpace(productID) == "" {
		productID = MaidCafeProductID
	}
	svc := update.NewService(apiBase, productID, "")
	channels, err := svc.FetchChannels(ctx)
	if err != nil {
		return nil, fmt.Errorf("MaidCafe channel lookup failed: %w", err)
	}
	if len(channels) == 0 {
		return nil, fmt.Errorf("MaidCafe has no published distribution channels")
	}
	requested := strings.TrimSpace(channel)
	selected := -1
	if requested != "" {
		for i, ch := range channels {
			if ch.Name == requested || (ch.ID != "" && ch.ID == requested) {
				selected = i
				break
			}
		}
		if selected < 0 {
			names := make([]string, 0, len(channels))
			for _, ch := range channels {
				names = append(names, ch.Name)
			}
			return nil, fmt.Errorf("MaidCafe distribution channel %q is unavailable (available: %s)", requested, strings.Join(names, ", "))
		}
	}

	if selected >= 0 {
		return artifactFromChannel(ctx, apiBase, productID, channels[selected], platform, architecture)
	}
	for _, ch := range channels {
		if ch.Latest != nil && ch.Latest.ArtifactFor(platform, architecture) != nil {
			return artifactFromChannel(ctx, apiBase, productID, ch, platform, architecture)
		}
	}
	// Channels without an inline latest release still resolve through the
	// release listing endpoint.
	for _, ch := range channels {
		if ch.Latest != nil {
			continue
		}
		art, err := artifactFromChannel(ctx, apiBase, productID, ch, platform, architecture)
		if err == nil {
			return art, nil
		}
	}
	return nil, fmt.Errorf("MaidCafe is not available on %s %s yet (no distribution channel publishes a matching artifact)", platform, architecture)
}

func artifactFromChannel(ctx context.Context, apiBase, productID string, channel update.Channel, platform, architecture string) (*DistributionArtifact, error) {
	if channel.Latest != nil {
		if art := channel.Latest.ArtifactFor(platform, architecture); art != nil && strings.TrimSpace(art.DownloadURL) != "" {
			version := strings.TrimSpace(channel.Latest.Version)
			if version == "" {
				version = strings.TrimSpace(channel.Latest.TagName)
			}
			return &DistributionArtifact{DownloadURL: art.DownloadURL, Version: version}, nil
		}
	}
	svc := update.NewService(apiBase, productID, channel.Name)
	rel, err := svc.FetchLatestRelease(ctx, platform, architecture)
	if err != nil {
		return nil, fmt.Errorf("MaidCafe release lookup failed on channel %q: %w", channel.Name, err)
	}
	if rel == nil {
		return nil, fmt.Errorf("no MaidCafe release is published on channel %q for %s/%s", channel.Name, platform, architecture)
	}
	art := rel.ArtifactFor(platform, architecture)
	if art == nil || strings.TrimSpace(art.DownloadURL) == "" {
		return nil, fmt.Errorf("MaidCafe is not available on %s %s yet (no matching artifact on channel %q)", platform, architecture, channel.Name)
	}
	version := strings.TrimSpace(rel.Version)
	if version == "" {
		version = strings.TrimSpace(rel.TagName)
	}
	return &DistributionArtifact{DownloadURL: art.DownloadURL, Version: version}, nil
}
