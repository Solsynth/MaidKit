// Package model holds MaidKit's domain types: servers, credentials, proxies,
// serial settings, history entries and snippets. It has no storage or UI
// dependencies.
package model

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"
)

// CredentialType names how a connection authenticates. Values match the
// Flutter app's stored JSON.
type CredentialType string

const (
	CredentialPassword   CredentialType = "password"
	CredentialPrivateKey CredentialType = "privateKey"
	CredentialAgent      CredentialType = "sshAgent"
	CredentialNone       CredentialType = "none"
)

// ServerCredential is the decrypted credential payload. Its JSON encoding is
// byte-compatible with MaidKit's stored `server-credential` context value.
type ServerCredential struct {
	Type           CredentialType `json:"type"`
	Password       *string        `json:"password"`
	PrivateKey     *string        `json:"privateKey"`
	KeyPassphrase  *string        `json:"keyPassphrase"`
	AgentPublicKey *string        `json:"agentPublicKey,omitempty"`
	AgentComment   *string        `json:"agentComment,omitempty"`
}

// NewPasswordCredential builds a password credential.
func NewPasswordCredential(password string) ServerCredential {
	return ServerCredential{Type: CredentialPassword, Password: &password}
}

// NewKeyCredential builds a private-key credential with an optional
// passphrase.
func NewKeyCredential(privateKey, passphrase string) ServerCredential {
	c := ServerCredential{Type: CredentialPrivateKey, PrivateKey: &privateKey}
	if passphrase != "" {
		c.KeyPassphrase = &passphrase
	}
	return c
}

// AgentCredential builds an ssh-agent credential referencing a public key.
func AgentCredential(publicKey, comment string) ServerCredential {
	c := ServerCredential{Type: CredentialAgent, AgentPublicKey: &publicKey}
	if comment != "" {
		c.AgentComment = &comment
	}
	return c
}

// NoneCredential is a server without a credential.
func NoneCredential() ServerCredential {
	return ServerCredential{Type: CredentialNone}
}

// Encode returns the JSON string stored encrypted in the vault.
func (c ServerCredential) Encode() string {
	data, _ := json.Marshal(c)
	return string(data)
}

// DecodeCredential parses the stored JSON. An unknown type degrades to none,
// keeping a synced server usable across app versions.
func DecodeCredential(value string) ServerCredential {
	var raw struct {
		Type           string  `json:"type"`
		Password       *string `json:"password"`
		PrivateKey     *string `json:"privateKey"`
		KeyPassphrase  *string `json:"keyPassphrase"`
		AgentPublicKey *string `json:"agentPublicKey"`
		AgentComment   *string `json:"agentComment"`
	}
	if err := json.Unmarshal([]byte(value), &raw); err != nil {
		return NoneCredential()
	}
	c := ServerCredential{
		Type:           CredentialType(raw.Type),
		Password:       raw.Password,
		PrivateKey:     raw.PrivateKey,
		KeyPassphrase:  raw.KeyPassphrase,
		AgentPublicKey: raw.AgentPublicKey,
		AgentComment:   raw.AgentComment,
	}
	switch c.Type {
	case CredentialPassword:
		if c.Password == nil {
			return NoneCredential()
		}
	case CredentialPrivateKey:
		if c.PrivateKey == nil {
			return NoneCredential()
		}
		c.AgentPublicKey, c.AgentComment = nil, nil
	case CredentialAgent:
		if c.AgentPublicKey == nil {
			return NoneCredential()
		}
		c.Password, c.PrivateKey, c.KeyPassphrase = nil, nil, nil
	case CredentialNone:
		return NoneCredential()
	default:
		return NoneCredential()
	}
	return c
}

// Validate checks that the credential carries what its type needs.
func (c ServerCredential) Validate() error {
	switch c.Type {
	case CredentialPassword:
		if c.Password == nil || *c.Password == "" {
			return errors.New("password credential needs a password")
		}
	case CredentialPrivateKey:
		if c.PrivateKey == nil || strings.TrimSpace(*c.PrivateKey) == "" {
			return errors.New("private-key credential needs a key")
		}
	case CredentialAgent:
		if c.AgentPublicKey == nil || *c.AgentPublicKey == "" {
			return errors.New("ssh-agent credential needs a public key")
		}
	case CredentialNone:
	default:
		return fmt.Errorf("unknown credential type %q", c.Type)
	}
	return nil
}

// ProxyType is the proxy protocol a server dials through.
type ProxyType string

const (
	ProxyNone   ProxyType = "none"
	ProxyHTTP   ProxyType = "http"
	ProxySOCKS5 ProxyType = "socks5"
)

// ServerProxy configures an HTTP CONNECT or SOCKS5 proxy. Password is only
// present on in-memory drafts and decrypted values; storage keeps it sealed.
type ServerProxy struct {
	Type     ProxyType `json:"type"`
	Host     string    `json:"host"`
	Port     int       `json:"port"`
	Username *string   `json:"username,omitempty"`
	Password *string   `json:"password,omitempty"`
}

// SerialParity and SerialFlowControl match the stored serial configuration.
type SerialParity string

const (
	ParityNone SerialParity = "none"
	ParityEven SerialParity = "even"
	ParityOdd  SerialParity = "odd"
)

type SerialFlowControl string

const (
	FlowNone     SerialFlowControl = "none"
	FlowHardware SerialFlowControl = "hardware"
	FlowSoftware SerialFlowControl = "software"
)

// SerialConfig is the JSON stored in servers.serial_config.
type SerialConfig struct {
	Device      string            `json:"device"`
	BaudRate    int               `json:"baudRate"`
	DataBits    int               `json:"dataBits"`
	Parity      SerialParity      `json:"parity"`
	StopBits    int               `json:"stopBits"`
	FlowControl SerialFlowControl `json:"flowControl"`
}

// DefaultSerialConfig returns the defaults used by imported serial rows.
func DefaultSerialConfig() SerialConfig {
	return SerialConfig{
		BaudRate:    115200,
		DataBits:    8,
		Parity:      ParityNone,
		StopBits:    1,
		FlowControl: FlowNone,
	}
}

// ConnectionType selects the transport a server row uses.
type ConnectionType string

const (
	ConnectionSSH      ConnectionType = "ssh"
	ConnectionSerial   ConnectionType = "serial"
	ConnectionMaidCafe ConnectionType = "maidcafe"
)

// Server is one saved connection.
type Server struct {
	ID              int64
	Name            string
	Host            string
	Port            int
	Username        string
	LastConnectedAt *time.Time
	SyncID          string
	CreatedAt       *time.Time
	UpdatedAt       *time.Time
	DeletedAt       *time.Time

	CredentialID *int64
	// Legacy inline credential columns, still present in older vaults.
	CredentialType                  *string
	EncryptedCredential             *string
	CredentialNonce                 *string
	HostKeyAlgorithm                *string
	HostKeyFingerprint              *string
	CollectStats                    bool
	CollectSystemInfo               bool
	Proxy                           *ServerProxy
	EncryptedProxyPassword          *string
	ProxyPasswordNonce              *string
	JumpHostServerID                *int64
	Environment                     map[string]string
	InitialSnippets                 []int64
	Tags                            []string
	ConnectionType                  ConnectionType
	Serial                          *SerialConfig
	MaidCafeDaemonURL               *string
	MaidCafeTerminalURL             *string
	MaidCafeDaemonID                *string
	MaidCafeTerminalViaCloud        bool
	MaidCafeTerminalPort            *int64
	MaidCafeTerminalEnabled         *bool
	MaidCafeTerminalUser            *string
	MaidCafeTerminalUsers           []string
	EncryptedMaidCafeMetricsSecret  *string
	MaidCafeMetricsSecretNonce      *string
	EncryptedMaidCafeTerminalSecret *string
	MaidCafeTerminalSecretNonce     *string
	SortOrder                       *int64
	FileManagementInitialPath       *string
	FileManagementFavorites         []string
}

// AddressLabel renders the server address for lists, hiding it when asked.
func (s Server) AddressLabel(hide bool) string {
	if s.ConnectionType == ConnectionSerial {
		if s.Serial != nil && s.Serial.Device != "" {
			return s.Serial.Device
		}
		return s.Host
	}
	if hide {
		return s.Username
	}
	if s.ConnectionType == ConnectionMaidCafe {
		if s.MaidCafeTerminalURL != nil && *s.MaidCafeTerminalURL != "" {
			return *s.MaidCafeTerminalURL
		}
		return s.Host
	}
	addr := net.JoinHostPort(s.Host, strconv.Itoa(s.Port))
	if s.Username != "" {
		return s.Username + "@" + addr
	}
	return addr
}

// ServerDraft is the editable shape of a server. A nil Password on Proxy
// while editing keeps the stored proxy password; ClearProxyPassword drops it.
type ServerDraft struct {
	Name         string
	Host         string
	Port         int
	Username     string
	Credential   *ServerCredential
	CredentialID *int64
	// ClearCredential removes a server's linked credential on update.
	ClearCredential bool
	CredentialName  string
	CollectStats    bool
	CollectSystem   bool
	Proxy           *ServerProxy
	JumpHostID      *int64
	Environment     map[string]string
	InitialSnippets []int64
	Tags            []string
	ConnectionType  ConnectionType
	Serial          *SerialConfig

	FileManagementInitialPath *string
	FileManagementFavorites   []string
	SortOrder                 *int64

	// MaidCafe daemon connection fields. TerminalSecret is only present on
	// drafts; storage keeps it encrypted.
	MaidCafeTerminalURL         string
	MaidCafeDaemonID            string
	MaidCafeTerminalViaCloud    bool
	MaidCafeTerminalUser        string
	MaidCafeTerminalSecret      string
	ClearMaidCafeTerminalSecret bool
}

// DraftFromServer converts a stored server into a draft for editing.
func DraftFromServer(s Server, credentialID *int64) ServerDraft {
	return ServerDraft{
		Name:                      s.Name,
		Host:                      s.Host,
		Port:                      s.Port,
		Username:                  s.Username,
		CredentialID:              credentialID,
		CollectStats:              s.CollectStats,
		CollectSystem:             s.CollectSystemInfo,
		Proxy:                     s.Proxy,
		JumpHostID:                s.JumpHostServerID,
		Environment:               CloneMap(s.Environment),
		InitialSnippets:           append([]int64(nil), s.InitialSnippets...),
		Tags:                      append([]string(nil), s.Tags...),
		ConnectionType:            s.ConnectionType,
		Serial:                    s.Serial,
		FileManagementInitialPath: s.FileManagementInitialPath,
		FileManagementFavorites:   append([]string(nil), s.FileManagementFavorites...),
		SortOrder:                 s.SortOrder,
		MaidCafeTerminalURL:       stringValuePtr(s.MaidCafeTerminalURL),
		MaidCafeDaemonID:          stringValuePtr(s.MaidCafeDaemonID),
		MaidCafeTerminalViaCloud:  s.MaidCafeTerminalViaCloud,
		MaidCafeTerminalUser:      stringValuePtr(s.MaidCafeTerminalUser),
	}
}

func stringValuePtr(v *string) string {
	if v == nil {
		return ""
	}
	return *v
}

// Normalize trims and validates a draft with the same rules as the Flutter
// editor, returning an error a form can show.
func (d *ServerDraft) Normalize() error {
	d.Name = strings.TrimSpace(d.Name)
	d.Host = strings.TrimSpace(d.Host)
	d.Username = strings.TrimSpace(d.Username)
	if d.Name == "" {
		return errors.New("name is required")
	}
	if d.ConnectionType == "" {
		d.ConnectionType = ConnectionSSH
	}
	switch d.ConnectionType {
	case ConnectionSSH:
		if d.Host == "" {
			return errors.New("host is required")
		}
		if d.Username == "" {
			return errors.New("username is required")
		}
	case ConnectionMaidCafe:
		d.MaidCafeTerminalURL = strings.TrimSpace(d.MaidCafeTerminalURL)
		if d.Host == "" && d.MaidCafeTerminalURL == "" {
			return errors.New("host or MaidCafe URL is required")
		}
		d.MaidCafeDaemonID = strings.TrimSpace(d.MaidCafeDaemonID)
		d.MaidCafeTerminalUser = strings.TrimSpace(d.MaidCafeTerminalUser)
		d.MaidCafeTerminalSecret = strings.TrimSpace(d.MaidCafeTerminalSecret)
	case ConnectionSerial:
		if d.Serial == nil {
			return errors.New("serial configuration is required")
		}
		d.Serial.Device = strings.TrimSpace(d.Serial.Device)
		if d.Serial.Device == "" {
			return errors.New("serial device is required")
		}
	default:
		return fmt.Errorf("unknown connection type %q", d.ConnectionType)
	}
	if d.ConnectionType != ConnectionSerial {
		if d.Port == 0 {
			d.Port = 22
		}
		if d.Port < 1 || d.Port > 65535 {
			return errors.New("port must be between 1 and 65535")
		}
	}
	if d.Proxy != nil && d.Proxy.Type != "" && d.Proxy.Type != ProxyNone {
		d.Proxy.Host = strings.TrimSpace(d.Proxy.Host)
		if d.Proxy.Host == "" {
			return errors.New("proxy host is required")
		}
		if d.Proxy.Port == 0 {
			d.Proxy.Port = 1080
		}
		if d.Proxy.Port < 1 || d.Proxy.Port > 65535 {
			return errors.New("proxy port must be between 1 and 65535")
		}
		if d.Proxy.Username != nil {
			trimmed := strings.TrimSpace(*d.Proxy.Username)
			if trimmed == "" {
				d.Proxy.Username = nil
			} else {
				d.Proxy.Username = &trimmed
			}
		}
	} else {
		d.Proxy = nil
	}
	if d.Credential != nil {
		if err := d.Credential.Validate(); err != nil {
			return err
		}
	}
	if d.ConnectionType != ConnectionSSH {
		d.JumpHostID = nil
	}
	d.Tags = CleanStringList(d.Tags)
	if d.FileManagementInitialPath != nil {
		trimmed := strings.TrimSpace(*d.FileManagementInitialPath)
		if trimmed == "" {
			d.FileManagementInitialPath = nil
		} else {
			d.FileManagementInitialPath = &trimmed
		}
	}
	d.FileManagementFavorites = CleanStringList(d.FileManagementFavorites)
	d.Environment = cleanEnvironment(d.Environment)
	return nil
}

// MaidCafeURL is kept for drafts that carry a daemon endpoint (not exposed in
// the current editor); imported/legacy rows can hold one.
func (d ServerDraft) MaidCafeURL() string { return "" }

// Credential is one saved credential row.
type Credential struct {
	ID      int64
	Name    string
	Type    CredentialType
	Sealed  any // vault.Sealed; kept as any to avoid a package cycle in JSON paths
	Created time.Time
	Updated time.Time
	// EncryptedCredential and CredentialNonce are the stored column values.
	EncryptedCredential string
	CredentialNonce     string
}

// HistoryKind names what a history row records.
type HistoryKind string

const (
	HistoryConnection HistoryKind = "connection"
	HistoryImport     HistoryKind = "import"
	HistoryExport     HistoryKind = "export"
	HistoryVault      HistoryKind = "vault"
	HistorySettings   HistoryKind = "settings"
	HistoryServer     HistoryKind = "server"
	HistoryCommand    HistoryKind = "command"
)

// HistoryEntry is one row of the activity history.
type HistoryEntry struct {
	ID         int64       `json:"id"`
	Kind       HistoryKind `json:"kind"`
	ServerID   *int64      `json:"serverId,omitempty"`
	ServerName string      `json:"serverName"`
	Title      string      `json:"title"`
	Detail     string      `json:"detail"`
	Success    bool        `json:"success"`
	CreatedAt  time.Time   `json:"createdAt"`
}

// Snippet is a reusable script stored in script_snippets.
type Snippet struct {
	ID                       int64
	Name                     string
	Script                   string
	Tags                     []string
	ExcludedFromAutocomplete bool
	Dangerous                bool
	LastServerIDs            []int64
	CreatedAt                time.Time
	UpdatedAt                time.Time
}

// --- JSON column helpers, matching server_models.dart ---

// EncodeStringList stores a list as JSON, or NULL when empty.
func EncodeStringList(values []string) *string {
	clean := CleanStringList(values)
	if len(clean) == 0 {
		return nil
	}
	data, _ := json.Marshal(clean)
	s := string(data)
	return &s
}

// DecodeStringList reads a JSON string list, tolerating NULL, empty and
// malformed values by returning an empty list.
func DecodeStringList(value *string) []string {
	if value == nil || strings.TrimSpace(*value) == "" {
		return nil
	}
	var raw []any
	if err := json.Unmarshal([]byte(*value), &raw); err != nil {
		return nil
	}
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		if s, ok := item.(string); ok && s != "" {
			out = append(out, s)
		}
	}
	return out
}

// CleanStringList trims and drops empty entries, keeping order.
func CleanStringList(values []string) []string {
	out := make([]string, 0, len(values))
	for _, v := range values {
		v = strings.TrimSpace(v)
		if v != "" {
			out = append(out, v)
		}
	}
	return out
}

// EncodeIntList stores an int list as JSON, or NULL when empty.
func EncodeIntList(values []int64) *string {
	clean := make([]int64, 0, len(values))
	for _, v := range values {
		if v != 0 {
			clean = append(clean, v)
		}
	}
	if len(clean) == 0 {
		return nil
	}
	data, _ := json.Marshal(clean)
	s := string(data)
	return &s
}

// DecodeIntList reads a JSON int list, tolerating NULL and malformed data.
func DecodeIntList(value *string) []int64 {
	if value == nil || strings.TrimSpace(*value) == "" {
		return nil
	}
	var raw []any
	if err := json.Unmarshal([]byte(*value), &raw); err != nil {
		return nil
	}
	out := make([]int64, 0, len(raw))
	for _, item := range raw {
		if f, ok := item.(float64); ok {
			out = append(out, int64(f))
		}
	}
	return out
}

// EncodeEnvironment stores a variable map as JSON, or NULL when empty.
func EncodeEnvironment(values map[string]string) *string {
	clean := cleanEnvironment(values)
	if len(clean) == 0 {
		return nil
	}
	data, _ := json.Marshal(clean)
	s := string(data)
	return &s
}

// DecodeEnvironment reads a JSON string map, tolerating NULL and bad data.
func DecodeEnvironment(value *string) map[string]string {
	if value == nil || strings.TrimSpace(*value) == "" {
		return nil
	}
	var raw map[string]any
	if err := json.Unmarshal([]byte(*value), &raw); err != nil {
		return nil
	}
	out := make(map[string]string, len(raw))
	for k, v := range raw {
		k = strings.TrimSpace(k)
		if k == "" {
			continue
		}
		out[k] = fmt.Sprint(v)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// EncodeProxy encodes a serial configuration as JSON, or NULL when absent.
func EncodeSerialConfig(c *SerialConfig) *string {
	if c == nil {
		return nil
	}
	data, _ := json.Marshal(c)
	s := string(data)
	return &s
}

// DecodeSerialConfig reads a serial configuration, filling missing fields with
// defaults and normalizing unknown enum names.
func DecodeSerialConfig(value *string) *SerialConfig {
	if value == nil || strings.TrimSpace(*value) == "" {
		return nil
	}
	c := DefaultSerialConfig()
	if err := json.Unmarshal([]byte(*value), &c); err != nil {
		return nil
	}
	if c.BaudRate == 0 {
		c.BaudRate = 115200
	}
	if c.DataBits == 0 {
		c.DataBits = 8
	}
	if c.StopBits == 0 {
		c.StopBits = 1
	}
	switch c.Parity {
	case ParityNone, ParityEven, ParityOdd:
	default:
		c.Parity = ParityNone
	}
	switch c.FlowControl {
	case FlowNone, FlowHardware, FlowSoftware:
	default:
		c.FlowControl = FlowNone
	}
	return &c
}

// EncodeSerial is an alias kept readably separate from proxy encoding.
func EncodeSerial(c *SerialConfig) *string { return EncodeSerialConfig(c) }

// NormalizeProxyType folds an unknown proxy type to none.
func NormalizeProxyType(value string) ProxyType {
	switch ProxyType(strings.ToLower(strings.TrimSpace(value))) {
	case ProxyHTTP:
		return ProxyHTTP
	case ProxySOCKS5:
		return ProxySOCKS5
	default:
		return ProxyNone
	}
}

// NormalizeCredentialType folds an unknown credential type to none.
func NormalizeCredentialType(value string) CredentialType {
	switch CredentialType(strings.TrimSpace(value)) {
	case CredentialPassword:
		return CredentialPassword
	case CredentialPrivateKey:
		return CredentialPrivateKey
	case CredentialAgent:
		return CredentialAgent
	default:
		return CredentialNone
	}
}

func cleanEnvironment(values map[string]string) map[string]string {
	if len(values) == 0 {
		return nil
	}
	out := make(map[string]string, len(values))
	for k, v := range values {
		k = strings.TrimSpace(k)
		if k == "" {
			continue
		}
		out[k] = v
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// CloneMap copies a string map.
func CloneMap(src map[string]string) map[string]string {
	if len(src) == 0 {
		return nil
	}
	out := make(map[string]string, len(src))
	for k, v := range src {
		out[k] = v
	}
	return out
}
