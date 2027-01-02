package maidcafe

import (
	"encoding/base64"
	"fmt"
	"strings"
)

// PackageGrant describes a host-wide package-manager grant in /etc/maidkit/priv.toml.
type PackageGrant struct {
	Manager string
	Verbs   []string
}

// Valid reports whether the grant names a manager and at least one verb.
func (g PackageGrant) Valid() bool {
	return strings.TrimSpace(g.Manager) != "" && len(g.Verbs) > 0
}

// FirewallGrant describes a host-wide firewall grant in /etc/maidkit/priv.toml.
type FirewallGrant struct {
	Backend string
	Verbs   []string
}

// Valid reports whether the grant names a backend and at least one verb.
func (g FirewallGrant) Valid() bool {
	return strings.TrimSpace(g.Backend) != "" && len(g.Verbs) > 0
}

// PrivTOML renders /etc/maidkit/priv.toml from privileged file roots and
// optional host-wide package/firewall grants.
func PrivTOML(roots []FileRoot, packages *PackageGrant, firewall *FirewallGrant) string {
	var b strings.Builder
	for _, root := range roots {
		root = root.Normalized()
		if !root.Privileged || !root.Valid() {
			continue
		}
		if b.Len() > 0 {
			b.WriteString("\n")
		}
		b.WriteString("[[fs.roots]]\n")
		b.WriteString("path = " + TomlString(root.Path) + "\n")
		b.WriteString("profile = " + TomlString(root.Profile) + "\n")
		if len(root.Modes) > 0 {
			b.WriteString("modes = " + TomlStringList(root.Modes) + "\n")
		}
	}
	if packages != nil && packages.Valid() {
		if b.Len() > 0 {
			b.WriteString("\n")
		}
		b.WriteString("[packages]\n")
		b.WriteString("manager = " + TomlString(strings.TrimSpace(packages.Manager)) + "\n")
		b.WriteString("verbs = " + TomlStringList(packages.Verbs) + "\n")
	}
	if firewall != nil && firewall.Valid() {
		if b.Len() > 0 {
			b.WriteString("\n")
		}
		b.WriteString("[firewall]\n")
		b.WriteString("backend = " + TomlString(strings.TrimSpace(firewall.Backend)) + "\n")
		b.WriteString("verbs = " + TomlStringList(firewall.Verbs) + "\n")
	}
	return b.String()
}

// BuildPrivScript emits the POSIX sh snippet that installs/reconciles
// /etc/maidkit/priv.toml and /etc/sudoers.d/maidkit-priv (validated with
// visudo -cf), or removes both when no privileged roots or grants remain.
// Passing roots == nil && packages == nil && firewall == nil leaves existing
// grants untouched.
func BuildPrivScript(roots []FileRoot, stdio bool, helperBase64 string, packages *PackageGrant, firewall *FirewallGrant) (string, error) {
	if packages != nil && !packages.Valid() {
		return "", fmt.Errorf("package grant must name a manager and at least one verb")
	}
	if firewall != nil && !firewall.Valid() {
		return "", fmt.Errorf("firewall grant must name a backend and at least one verb")
	}
	var privileged []FileRoot
	for _, r := range roots {
		r = r.Normalized()
		if r.Privileged && r.Valid() {
			privileged = append(privileged, r)
		}
	}
	const helperPath = "/usr/local/libexec/maidkit-priv"
	const configPath = "/etc/maidkit/priv.toml"
	installHelper := ""
	if strings.TrimSpace(helperBase64) != "" {
		installHelper = InstallBase64Snippet(helperBase64, helperPath, "root", "root", "0755") + "\n"
	}
	if roots == nil && packages == nil && firewall == nil {
		if installHelper == "" {
			return "", nil
		}
		return "install -d -o root -g root -m 0755 /usr/local/libexec\n" + installHelper, nil
	}
	if len(privileged) == 0 && packages == nil && firewall == nil {
		return "rm -f /etc/sudoers.d/maidkit-priv\nrm -f " + configPath + "\n", nil
	}
	ruleUserExpr := `"maidcafe"`
	if stdio {
		ruleUserExpr = `"${SUDO_USER:-$(id -un)}"`
	}
	encodedToml := base64.StdEncoding.EncodeToString([]byte(PrivTOML(roots, packages, firewall)))
	missingKind := "roots"
	if len(privileged) == 0 {
		missingKind = "operations"
	}
	return `command -v visudo >/dev/null 2>&1 || {
  echo "Privileged operations require visudo (sudo) on the host." >&2
  exit 1
}
install -d -o root -g root -m 0755 /usr/local/libexec /etc/maidkit
` + installHelper + `if [ ! -x ` + helperPath + ` ]; then
  echo "The privileged helper is not installed at ` + helperPath + `." >&2
  echo "Reinstall the daemon bundle to get maidkit-priv, or declare no privileged ` + missingKind + `." >&2
  exit 1
fi
` + InstallBase64Snippet(encodedToml, configPath, "root", "root", "0644") + `
` + helperPath + ` --config ` + configPath + ` fs profiles >/dev/null || {
  echo "The privileged helper rejected the generated grant file." >&2
  exit 1
}
rule_user=` + ruleUserExpr + `
sudoers_tmp="$(mktemp "${TMPDIR:-/tmp}/maidkit-priv.XXXXXX")"
"` + helperPath + `" sudoers "$rule_user" > "$sudoers_tmp"
visudo -cf "$sudoers_tmp" >/dev/null 2>&1 || {
  echo "MaidCafe rejected the privileged helper's sudoers rule; no changes were made." >&2
  rm -f "$sudoers_tmp"
  exit 1
}
install -o root -g root -m 0440 "$sudoers_tmp" /etc/sudoers.d/maidkit-priv
rm -f "$sudoers_tmp"
`, nil
}
