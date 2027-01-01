package model

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// DeploymentResourceKind names the categories that can be assembled into a
// deployment project. The string values match the Flutter app's resource
// `kind` column, so vaults and TOML catalogs stay portable.
type DeploymentResourceKind string

const (
	DeploymentResourceServer         DeploymentResourceKind = "server"
	DeploymentResourceServerFolder   DeploymentResourceKind = "serverFolder"
	DeploymentResourceContainer      DeploymentResourceKind = "container"
	DeploymentResourceCompose        DeploymentResourceKind = "compose"
	DeploymentResourceWebServer      DeploymentResourceKind = "webServer"
	DeploymentResourceFirewallRule   DeploymentResourceKind = "firewallRule"
	DeploymentResourceSystemdService DeploymentResourceKind = "systemdService"
	DeploymentResourceDatabase       DeploymentResourceKind = "database"
	DeploymentResourceOther          DeploymentResourceKind = "other"
)

// DeploymentResourceKinds is the canonical display/filter order, matching
// Flutter's DeploymentResourceKind.values.
var DeploymentResourceKinds = []DeploymentResourceKind{
	DeploymentResourceServer,
	DeploymentResourceServerFolder,
	DeploymentResourceContainer,
	DeploymentResourceCompose,
	DeploymentResourceWebServer,
	DeploymentResourceFirewallRule,
	DeploymentResourceSystemdService,
	DeploymentResourceDatabase,
	DeploymentResourceOther,
}

// DeploymentResourceKindFromID maps a stored kind to a known category.
// Unknown kinds are preserved in the database and catalog but display as
// other, so newer catalogs still open safely.
func DeploymentResourceKindFromID(id string) DeploymentResourceKind {
	switch DeploymentResourceKind(id) {
	case DeploymentResourceServer,
		DeploymentResourceServerFolder,
		DeploymentResourceContainer,
		DeploymentResourceCompose,
		DeploymentResourceWebServer,
		DeploymentResourceFirewallRule,
		DeploymentResourceSystemdService,
		DeploymentResourceDatabase,
		DeploymentResourceOther:
		return DeploymentResourceKind(id)
	}
	return DeploymentResourceOther
}

// Label is the short English label used by chips and resource rows.
func (k DeploymentResourceKind) Label() string {
	switch k {
	case DeploymentResourceServer:
		return "Server"
	case DeploymentResourceServerFolder:
		return "Folder"
	case DeploymentResourceCompose:
		return "Compose"
	case DeploymentResourceContainer:
		return "Container"
	case DeploymentResourceWebServer:
		return "Web server"
	case DeploymentResourceFirewallRule:
		return "Firewall"
	case DeploymentResourceSystemdService:
		return "Systemd"
	case DeploymentResourceDatabase:
		return "Database"
	default:
		return "Other"
	}
}

// DeploymentProject is a named bundle of deployment resources.
type DeploymentProject struct {
	ID          int64
	Name        string
	Description string
	CreatedAt   time.Time
	UpdatedAt   time.Time
	Resources   []DeploymentResource
}

// DeploymentResource is one deployable or supporting item belonging to a
// project. Configuration holds only non-secret, portable metadata.
type DeploymentResource struct {
	ID            int64
	ProjectID     int64
	Kind          string
	Name          string
	ServerID      *int64
	Configuration map[string]any
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// KindValue returns the display category for this resource.
func (r DeploymentResource) KindValue() DeploymentResourceKind {
	return DeploymentResourceKindFromID(r.Kind)
}

// ConfigurationSummary is the compact one-line summary shown on resource
// rows. It mirrors Flutter's deploymentResourceConfigSummary: the first three
// relevant configuration fields joined with " · ".
func (r DeploymentResource) ConfigurationSummary() string {
	return DeploymentConfigSummary(r.Configuration)
}

// DeploymentConfigSummary builds the portable one-line configuration summary.
func DeploymentConfigSummary(config map[string]any) string {
	type field struct {
		key   string
		label string
	}
	order := []field{
		{"path", ""},
		{"container", ""},
		{"compose_project", "project"},
		{"directory", ""},
		{"runtime", ""},
		{"scope", ""},
		{"unit", ""},
		{"rule", ""},
		{"service_unit", ""},
		{"config_path", ""},
		{"adapter_id", "adapter"},
		{"owner", ""},
		{"name", ""},
		{"workflow", ""},
	}
	parts := make([]string, 0, 3)
	for _, f := range order {
		if len(parts) == 3 {
			break
		}
		value, ok := config[f.key]
		if !ok || value == nil {
			continue
		}
		text := strings.TrimSpace(configValueText(value))
		if text == "" {
			continue
		}
		if f.label != "" {
			text = f.label + ": " + text
		}
		parts = append(parts, text)
	}
	return strings.Join(parts, " · ")
}

func configValueText(value any) string {
	switch v := value.(type) {
	case string:
		return v
	case json.Number:
		return v.String()
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case float32:
		return strconv.FormatFloat(float64(v), 'f', -1, 32)
	case int:
		return strconv.Itoa(v)
	case int64:
		return strconv.FormatInt(v, 10)
	case bool:
		if v {
			return "true"
		}
		return "false"
	default:
		return fmt.Sprint(v)
	}
}

// EncodeDeploymentConfig serializes a resource configuration map for the
// Drift-compatible `configuration` column.
func EncodeDeploymentConfig(config map[string]any) string {
	if len(config) == 0 {
		return "{}"
	}
	data, err := json.Marshal(config)
	if err != nil {
		return "{}"
	}
	return string(data)
}

// DecodeDeploymentConfig parses a stored configuration JSON object. Invalid
// or non-object values degrade to an empty map, matching Flutter's
// `_configuration` helper.
func DecodeDeploymentConfig(raw string) map[string]any {
	out := map[string]any{}
	if strings.TrimSpace(raw) == "" {
		return out
	}
	var value any
	if err := json.Unmarshal([]byte(raw), &value); err != nil {
		return out
	}
	if m, ok := value.(map[string]any); ok {
		return m
	}
	return out
}
