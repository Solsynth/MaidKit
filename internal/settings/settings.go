// Package settings holds MaidKit's user-visible preferences. Keys and
// defaults follow the Flutter app so both implementations agree on what every
// switch means. A Manager loads values from a Store (IUF preferences by
// default), normalizes them, and persists changes under the same keys.
package settings

import (
	"encoding/json"
	"errors"
	"math"
	"strings"
)

// Store is the key-value backend (plugins/preferences in the app).
type Store interface {
	Get(key string, v any) bool
	Set(key string, v any) error
	Delete(key string) error
}

// Preferences keys, matching lib/servers/*preferences.dart.
const (
	KeySeedColor                 = "app_theme_seed_color"
	KeyThemeMode                 = "app_theme_mode"
	KeyCompactDashboard          = "app_dashboard_compact_view"
	KeyUIScale                   = "app_ui_scale"
	KeyUIFontFamily              = "app_ui_font_family"
	KeyBackgroundImageEnabled    = "maidkit_background_image_enabled"
	KeyTransparentTerminal       = "maidkit_transparent_terminal"
	KeyWindowOpacity             = "maidkit_window_opacity"
	KeyCloseToTray               = "maidkit_close_to_tray"
	KeyCursorAnimation           = "cursor_animation_enabled"
	KeyBrandingEnvironment       = "terminal_branding_environment_enabled"
	KeyTerminalFontFamily        = "terminal_font_family"
	KeyTerminalLightTheme        = "terminal_light_theme"
	KeyTerminalDarkTheme         = "terminal_dark_theme"
	KeySelectToCopy              = "terminal_select_to_copy_enabled"
	KeyShiftInsertPaste          = "terminal_shift_insert_paste_enabled"
	KeyShortcutMode              = "terminal_shortcut_mode"
	KeyKeywordHighlight          = "terminal_keyword_highlight_enabled"
	KeySudoAutofill              = "terminal_sudo_autofill_enabled"
	KeyTmuxEnabled               = "tmux_enabled"
	KeyTmuxDetachOnClose         = "tmux_detach_on_close"
	KeyTmuxMouse                 = "tmux_mouse_enabled"
	KeyConnectOnStartup          = "connect_on_startup"
	KeyRestoreWorkspaceOnStartup = "restore_workspace_on_startup"
	KeyDismissedSnapshotAt       = "dismissed_workspace_snapshot_at"
	KeyHideServerAddresses       = "hide_server_addresses"
	KeyServerMetricsEnabled      = "server_metrics_enabled"
	KeyBackgroundMetricsInterval = "background_metrics_refresh_interval_seconds"
	KeyFocusedDetailInterval     = "focused_detail_refresh_interval_seconds"
	KeyTransferConflictMode      = "transfer_conflict_mode"
	KeyAgentRunPolicy            = "agent_run_policy"
	KeyAgentSecretRedaction      = "agent_secret_redaction_enabled"
	KeyAgentPersonality          = "agent_personality"
	KeyAgentPersonalityAgent     = "agent_personality_agent"
	KeyAgentReasoning            = "agent_reasoning"
	KeyLocalMCPEnabled           = "local_mcp_server_enabled"
	KeyLocalMCPPort              = "local_mcp_server_port"
	KeyLocalMCPReviewMode        = "local_mcp_review_mode"
	KeyUpdateChecksEnabled       = "maidkit_update_checks_enabled"
	KeyUpdateChannel             = "maidkit_update_channel"
	KeyMaidCafeCloudURL          = "maidcafe_cloud_url"
	KeyMaidCafeWorkspaceID       = "maidcafe_cloud_workspace_id"
	KeyVaultFiles                = "vault_files"
	KeyActiveVaultFile           = "active_vault_file"
	KeyVaultLabels               = "vault_labels"
)

// ThemeMode picks the window appearance.
type ThemeMode string

const (
	ThemeSystem ThemeMode = "system"
	ThemeLight  ThemeMode = "light"
	ThemeDark   ThemeMode = "dark"
)

// ShortcutMode selects plain terminal copy/paste chords or Ctrl+Shift ones.
type ShortcutMode string

const (
	ShortcutPlain   ShortcutMode = "plain"
	ShortcutShifted ShortcutMode = "shifted"
)

// TransferConflictMode is what file transfers do when a destination exists.
type TransferConflictMode string

const (
	ConflictRename    TransferConflictMode = "rename"
	ConflictOverwrite TransferConflictMode = "overwrite"
	ConflictAsk       TransferConflictMode = "ask"
)

// AgentRunPolicy controls whether agent commands run automatically.
type AgentRunPolicy string

const (
	RunAlwaysAsk     AgentRunPolicy = "alwaysAsk"
	RunAutoReview    AgentRunPolicy = "autoReview"
	RunAlwaysApprove AgentRunPolicy = "alwaysApprove"
)

// LocalMCPReviewMode controls the local MCP server's review prompts.
type LocalMCPReviewMode string

const (
	MCPAlwaysAsk     LocalMCPReviewMode = "alwaysAsk"
	MCPAutoReview    LocalMCPReviewMode = "autoReview"
	MCPAlwaysApprove LocalMCPReviewMode = "alwaysApprove"
)

// Defaults reported by the Flutter app.
const (
	DefaultSeedColor          uint32 = 0xFF0F766E
	DefaultUIFontFamily              = "IBM Plex Sans"
	DefaultUIScale                   = 1.0
	MinUIScale                       = 0.75
	MaxUIScale                       = 2.0
	DefaultTerminalFontFamily        = "IBM Plex Mono"
	DefaultWindowOpacity             = 1.0
	MinWindowOpacity                 = 0.4
	MaxWindowOpacity                 = 1.0
	DefaultBackgroundInterval        = 30
	DefaultFocusedInterval           = 3
	DefaultLocalMCPPort              = 8746
	DefaultMaidCafeCloudURL          = "https://mkc.solsynth.dev"
	DefaultUpdateChannel             = "stable"
	DefaultAgentReasoning            = "modelDefault"
)

// Settings is a normalized snapshot of every user-visible preference.
type Settings struct {
	SeedColor              uint32
	ThemeMode              ThemeMode
	CompactDashboard       bool
	UIScale                float64
	UIFontFamily           string
	BackgroundImageEnabled bool
	TransparentTerminal    bool
	WindowOpacity          float64
	CloseToTray            bool

	CursorAnimationEnabled bool
	BrandingEnvironment    bool
	TerminalFontFamily     string
	TerminalLightTheme     TerminalColorScheme
	TerminalDarkTheme      TerminalColorScheme
	SelectToCopy           bool
	ShiftInsertPaste       bool
	ShortcutMode           ShortcutMode
	KeywordHighlight       bool
	SudoAutofill           bool
	TmuxEnabled            bool
	TmuxDetachOnClose      bool
	TmuxMouse              bool

	ConnectOnStartup          bool
	RestoreWorkspaceOnStartup bool
	HideServerAddresses       bool
	ServerMetricsEnabled      bool
	BackgroundMetricsInterval int
	FocusedDetailInterval     int
	TransferConflictMode      TransferConflictMode

	AgentRunPolicy        AgentRunPolicy
	AgentSecretRedaction  bool
	AgentPersonality      string
	AgentPersonalityAgent string
	AgentReasoning        string
	LocalMCPEnabled       bool
	LocalMCPPort          int
	LocalMCPReviewMode    LocalMCPReviewMode

	UpdateChecksEnabled bool
	UpdateChannel       string

	MaidCafeCloudURL    string
	MaidCafeWorkspaceID string

	VaultFiles      []string
	ActiveVaultFile string
	VaultLabels     map[string]string
}

// Defaults returns the settings a fresh install has.
func Defaults() Settings {
	return Settings{
		SeedColor:                 DefaultSeedColor,
		ThemeMode:                 ThemeSystem,
		UIScale:                   DefaultUIScale,
		UIFontFamily:              DefaultUIFontFamily,
		BackgroundImageEnabled:    true,
		WindowOpacity:             DefaultWindowOpacity,
		CursorAnimationEnabled:    true,
		BrandingEnvironment:       true,
		TerminalFontFamily:        DefaultTerminalFontFamily,
		TerminalLightTheme:        DefaultLightScheme(),
		TerminalDarkTheme:         DefaultDarkScheme(),
		ShiftInsertPaste:          true,
		ShortcutMode:              ShortcutPlain,
		KeywordHighlight:          true,
		SudoAutofill:              true,
		TmuxEnabled:               true,
		TmuxDetachOnClose:         true,
		TmuxMouse:                 true,
		ConnectOnStartup:          true,
		RestoreWorkspaceOnStartup: false,
		ServerMetricsEnabled:      true,
		BackgroundMetricsInterval: DefaultBackgroundInterval,
		FocusedDetailInterval:     DefaultFocusedInterval,
		TransferConflictMode:      ConflictRename,
		AgentRunPolicy:            RunAlwaysAsk,
		AgentSecretRedaction:      true,
		AgentPersonalityAgent:     "server-maid",
		AgentReasoning:            DefaultAgentReasoning,
		LocalMCPEnabled:           false,
		LocalMCPPort:              DefaultLocalMCPPort,
		LocalMCPReviewMode:        MCPAlwaysAsk,
		UpdateChecksEnabled:       true,
		UpdateChannel:             DefaultUpdateChannel,
		MaidCafeCloudURL:          DefaultMaidCafeCloudURL,
		VaultLabels:               map[string]string{},
	}
}

// Manager owns the loaded settings and writes changes through Store.
type Manager struct {
	store    Store
	settings Settings
}

// Load reads every known key from store, applying defaults, clamping and
// enum normalization.
func Load(store Store) *Manager {
	s := Defaults()
	get := func(key string, dst any) bool { return store.Get(key, dst) }

	var str string
	var b bool
	var f float64
	var n int
	var u uint32
	var u32s []uint32

	if get(KeySeedColor, &u) {
		s.SeedColor = u
	}
	if get(KeyThemeMode, &str) {
		s.ThemeMode = normalizeThemeMode(str)
	}
	if get(KeyCompactDashboard, &b) {
		s.CompactDashboard = b
	}
	if get(KeyUIScale, &f) {
		s.UIScale = clampScale(f)
	}
	if get(KeyUIFontFamily, &str) {
		s.UIFontFamily = sanitizeFont(str, DefaultUIFontFamily)
	}
	if get(KeyBackgroundImageEnabled, &b) {
		s.BackgroundImageEnabled = b
	}
	if get(KeyTransparentTerminal, &b) {
		s.TransparentTerminal = b
	}
	if get(KeyWindowOpacity, &f) {
		s.WindowOpacity = clampOpacity(f)
	}
	if get(KeyCloseToTray, &b) {
		s.CloseToTray = b
	}
	if get(KeyCursorAnimation, &b) {
		s.CursorAnimationEnabled = b
	}
	if get(KeyBrandingEnvironment, &b) {
		s.BrandingEnvironment = b
	}
	if get(KeyTerminalFontFamily, &str) {
		s.TerminalFontFamily = sanitizeFont(str, DefaultTerminalFontFamily)
	}
	if get(KeyTerminalLightTheme, &str) {
		if scheme, ok := DecodeScheme(str); ok {
			s.TerminalLightTheme = scheme
		}
	}
	if get(KeyTerminalDarkTheme, &str) {
		if scheme, ok := DecodeScheme(str); ok {
			s.TerminalDarkTheme = scheme
		}
	}
	_ = u32s
	if get(KeySelectToCopy, &b) {
		s.SelectToCopy = b
	}
	if get(KeyShiftInsertPaste, &b) {
		s.ShiftInsertPaste = b
	}
	if get(KeyShortcutMode, &str) {
		s.ShortcutMode = normalizeShortcutMode(str)
	}
	if get(KeyKeywordHighlight, &b) {
		s.KeywordHighlight = b
	}
	if get(KeySudoAutofill, &b) {
		s.SudoAutofill = b
	}
	if get(KeyTmuxEnabled, &b) {
		s.TmuxEnabled = b
	}
	if get(KeyTmuxDetachOnClose, &b) {
		s.TmuxDetachOnClose = b
	}
	if get(KeyTmuxMouse, &b) {
		s.TmuxMouse = b
	}
	if get(KeyConnectOnStartup, &b) {
		s.ConnectOnStartup = b
	}
	if get(KeyRestoreWorkspaceOnStartup, &b) {
		s.RestoreWorkspaceOnStartup = b
	}
	if get(KeyHideServerAddresses, &b) {
		s.HideServerAddresses = b
	}
	if get(KeyServerMetricsEnabled, &b) {
		s.ServerMetricsEnabled = b
	}
	if get(KeyBackgroundMetricsInterval, &n) {
		s.BackgroundMetricsInterval = n
	}
	if get(KeyFocusedDetailInterval, &n) {
		s.FocusedDetailInterval = n
	}
	if get(KeyTransferConflictMode, &str) {
		s.TransferConflictMode = normalizeConflictMode(str)
	}
	if get(KeyAgentRunPolicy, &str) {
		s.AgentRunPolicy = normalizeRunPolicy(str)
	}
	if get(KeyAgentSecretRedaction, &b) {
		s.AgentSecretRedaction = b
	}
	if get(KeyAgentPersonality, &str) {
		s.AgentPersonality = strings.TrimSpace(str)
	}
	if get(KeyAgentPersonalityAgent, &str) {
		if v := strings.TrimSpace(str); v != "" {
			s.AgentPersonalityAgent = v
		}
	}
	if get(KeyAgentReasoning, &str) {
		s.AgentReasoning = normalizeReasoning(str)
	}
	if get(KeyLocalMCPEnabled, &b) {
		s.LocalMCPEnabled = b
	}
	if get(KeyLocalMCPPort, &n) {
		s.LocalMCPPort = n
	}
	if get(KeyLocalMCPReviewMode, &str) {
		s.LocalMCPReviewMode = normalizeMCPReview(str)
	}
	if get(KeyUpdateChecksEnabled, &b) {
		s.UpdateChecksEnabled = b
	}
	if get(KeyUpdateChannel, &str) {
		if v := strings.TrimSpace(str); v != "" {
			s.UpdateChannel = v
		}
	}
	if get(KeyMaidCafeCloudURL, &str) {
		if v := strings.TrimSpace(str); v != "" {
			s.MaidCafeCloudURL = v
		}
	}
	if get(KeyMaidCafeWorkspaceID, &str) {
		s.MaidCafeWorkspaceID = strings.TrimSpace(str)
	}
	if get(KeyVaultFiles, &s.VaultFiles) {
		s.VaultFiles = cleanList(s.VaultFiles)
	}
	if get(KeyActiveVaultFile, &str) {
		s.ActiveVaultFile = strings.TrimSpace(str)
	}
	if get(KeyVaultLabels, &s.VaultLabels) {
		if s.VaultLabels == nil {
			s.VaultLabels = map[string]string{}
		}
	}
	return &Manager{store: store, settings: s}
}

// Snapshot returns a copy of the current settings.
func (m *Manager) Snapshot() Settings { return m.settings }

// GetBoolean reads a boolean setting by key.
func (m *Manager) GetBoolean(key string) bool { return getBool(&m.settings, key) }

// SetBoolean updates a boolean setting by key and persists it.
func (m *Manager) SetBoolean(key string, value bool) error {
	if !setBool(&m.settings, key, value) {
		return ErrUnknownKey
	}
	return m.store.Set(key, value)
}

// SetString updates a string setting by key, normalizes it, and persists it.
func (m *Manager) SetString(key, value string) error {
	saved, err := applyString(&m.settings, key, value)
	if err != nil {
		return err
	}
	if saved == nil {
		return m.store.Delete(key)
	}
	return m.store.Set(key, *saved)
}

// SetInt updates an integer setting by key and persists it.
func (m *Manager) SetInt(key string, value int) error {
	normalized, ok := normalizeInt(&m.settings, key, value)
	if !ok {
		return ErrUnknownKey
	}
	return m.store.Set(key, normalized)
}

// SetFloat updates a float setting by key and persists it.
func (m *Manager) SetFloat(key string, value float64) error {
	normalized, ok := normalizeFloat(&m.settings, key, value)
	if !ok {
		return ErrUnknownKey
	}
	return m.store.Set(key, normalized)
}

// SetThemeScheme updates a terminal color scheme preference.
func (m *Manager) SetThemeScheme(key string, scheme TerminalColorScheme) error {
	switch key {
	case KeyTerminalLightTheme:
		m.settings.TerminalLightTheme = scheme
	case KeyTerminalDarkTheme:
		m.settings.TerminalDarkTheme = scheme
	default:
		return ErrUnknownKey
	}
	return m.store.Set(key, EncodeScheme(scheme))
}

// SetDismissedSnapshotAt persists the workspace snapshot timestamp the user
// dismissed, or deletes it when nil.
func (m *Manager) SetDismissedSnapshotAt(ms *int64) error {
	if ms == nil {
		return m.store.Delete(KeyDismissedSnapshotAt)
	}
	return m.store.Set(KeyDismissedSnapshotAt, *ms)
}

// DismissedSnapshotAt returns the dismissed workspace snapshot timestamp in
// Unix milliseconds, or 0 when none was dismissed.
func (m *Manager) DismissedSnapshotAt() int64 {
	var ms int64
	m.store.Get(KeyDismissedSnapshotAt, &ms)
	return ms
}

// ErrUnknownKey is returned for a key the manager does not own.
var ErrUnknownKey = errors.New("settings: unknown key")

const errInvalidValueText = "settings: invalid value"

var ErrInvalidValue = errors.New(errInvalidValueText)

func getBool(s *Settings, key string) bool {
	switch key {
	case KeyCompactDashboard:
		return s.CompactDashboard
	case KeyBackgroundImageEnabled:
		return s.BackgroundImageEnabled
	case KeyTransparentTerminal:
		return s.TransparentTerminal
	case KeyCloseToTray:
		return s.CloseToTray
	case KeyCursorAnimation:
		return s.CursorAnimationEnabled
	case KeyBrandingEnvironment:
		return s.BrandingEnvironment
	case KeySelectToCopy:
		return s.SelectToCopy
	case KeyShiftInsertPaste:
		return s.ShiftInsertPaste
	case KeyKeywordHighlight:
		return s.KeywordHighlight
	case KeySudoAutofill:
		return s.SudoAutofill
	case KeyTmuxEnabled:
		return s.TmuxEnabled
	case KeyTmuxDetachOnClose:
		return s.TmuxDetachOnClose
	case KeyTmuxMouse:
		return s.TmuxMouse
	case KeyConnectOnStartup:
		return s.ConnectOnStartup
	case KeyRestoreWorkspaceOnStartup:
		return s.RestoreWorkspaceOnStartup
	case KeyHideServerAddresses:
		return s.HideServerAddresses
	case KeyServerMetricsEnabled:
		return s.ServerMetricsEnabled
	case KeyAgentSecretRedaction:
		return s.AgentSecretRedaction
	case KeyLocalMCPEnabled:
		return s.LocalMCPEnabled
	case KeyUpdateChecksEnabled:
		return s.UpdateChecksEnabled
	}
	return false
}

func setBool(s *Settings, key string, v bool) bool {
	switch key {
	case KeyCompactDashboard:
		s.CompactDashboard = v
	case KeyBackgroundImageEnabled:
		s.BackgroundImageEnabled = v
	case KeyTransparentTerminal:
		s.TransparentTerminal = v
	case KeyCloseToTray:
		s.CloseToTray = v
	case KeyCursorAnimation:
		s.CursorAnimationEnabled = v
	case KeyBrandingEnvironment:
		s.BrandingEnvironment = v
	case KeySelectToCopy:
		s.SelectToCopy = v
	case KeyShiftInsertPaste:
		s.ShiftInsertPaste = v
	case KeyKeywordHighlight:
		s.KeywordHighlight = v
	case KeySudoAutofill:
		s.SudoAutofill = v
	case KeyTmuxEnabled:
		s.TmuxEnabled = v
	case KeyTmuxDetachOnClose:
		s.TmuxDetachOnClose = v
	case KeyTmuxMouse:
		s.TmuxMouse = v
	case KeyConnectOnStartup:
		s.ConnectOnStartup = v
	case KeyRestoreWorkspaceOnStartup:
		s.RestoreWorkspaceOnStartup = v
	case KeyHideServerAddresses:
		s.HideServerAddresses = v
	case KeyServerMetricsEnabled:
		s.ServerMetricsEnabled = v
	case KeyAgentSecretRedaction:
		s.AgentSecretRedaction = v
	case KeyLocalMCPEnabled:
		s.LocalMCPEnabled = v
	case KeyUpdateChecksEnabled:
		s.UpdateChecksEnabled = v
	default:
		return false
	}
	return true
}

func applyString(s *Settings, key, value string) (*string, error) {
	switch key {
	case KeyThemeMode:
		v := normalizeThemeMode(value)
		s.ThemeMode = v
		out := string(v)
		return &out, nil
	case KeyTransferConflictMode:
		v := normalizeConflictMode(value)
		s.TransferConflictMode = v
		out := string(v)
		return &out, nil
	case KeyAgentRunPolicy:
		v := normalizeRunPolicy(value)
		s.AgentRunPolicy = v
		out := string(v)
		return &out, nil
	case KeyLocalMCPReviewMode:
		v := normalizeMCPReview(value)
		s.LocalMCPReviewMode = v
		out := string(v)
		return &out, nil
	case KeyShortcutMode:
		v := normalizeShortcutMode(value)
		s.ShortcutMode = v
		out := string(v)
		return &out, nil
	case KeyAgentReasoning:
		v := normalizeReasoning(value)
		s.AgentReasoning = v
		return &v, nil
	case KeyUIFontFamily:
		v := sanitizeFont(value, DefaultUIFontFamily)
		s.UIFontFamily = v
		return &v, nil
	case KeyTerminalFontFamily:
		v := sanitizeFont(value, DefaultTerminalFontFamily)
		s.TerminalFontFamily = v
		return &v, nil
	case KeyAgentPersonality:
		v := strings.TrimSpace(value)
		s.AgentPersonality = v
		if v == "" {
			return nil, nil
		}
		return &v, nil
	case KeyAgentPersonalityAgent:
		v := strings.TrimSpace(value)
		if v == "" {
			v = "server-maid"
		}
		s.AgentPersonalityAgent = v
		return &v, nil
	case KeyUpdateChannel:
		v := strings.TrimSpace(value)
		if v == "" {
			v = DefaultUpdateChannel
		}
		s.UpdateChannel = v
		return &v, nil
	case KeyMaidCafeCloudURL:
		v := strings.TrimSpace(value)
		if v == "" {
			v = DefaultMaidCafeCloudURL
		}
		s.MaidCafeCloudURL = v
		return &v, nil
	case KeyMaidCafeWorkspaceID:
		v := strings.TrimSpace(value)
		s.MaidCafeWorkspaceID = v
		if v == "" {
			return nil, nil
		}
		return &v, nil
	case KeyActiveVaultFile:
		v := strings.TrimSpace(value)
		s.ActiveVaultFile = v
		if v == "" {
			return nil, nil
		}
		return &v, nil
	}
	return nil, ErrUnknownKey
}

func normalizeInt(s *Settings, key string, value int) (int, bool) {
	switch key {
	case KeyBackgroundMetricsInterval:
		if value <= 0 {
			value = DefaultBackgroundInterval
		}
		s.BackgroundMetricsInterval = value
	case KeyFocusedDetailInterval:
		if value <= 0 {
			value = DefaultFocusedInterval
		}
		s.FocusedDetailInterval = value
	case KeyLocalMCPPort:
		if value < 1 || value > 65535 {
			value = DefaultLocalMCPPort
		}
		s.LocalMCPPort = value
	case KeyMaidCafeWorkspaceID:
		// workspace id is a string; keep the switch exhaustive for clarity
		return 0, false
	default:
		return 0, false
	}
	return value, true
}

func normalizeFloat(s *Settings, key string, value float64) (float64, bool) {
	switch key {
	case KeyUIScale:
		value = clampScale(value)
		s.UIScale = value
	case KeyWindowOpacity:
		value = clampOpacity(value)
		s.WindowOpacity = value
	case KeySeedColor:
		u := uint32(value)
		s.SeedColor = u
		return float64(u), true
	default:
		return 0, false
	}
	return value, true
}

// SetThemeMode persists the appearance mode.
func (m *Manager) SetThemeMode(mode ThemeMode) error {
	if err := m.SetString(KeyThemeMode, string(mode)); err != nil {
		return err
	}
	// Encode the canonical value.
	m.settings.ThemeMode = normalizeThemeMode(string(mode))
	return m.store.Set(KeyThemeMode, string(m.settings.ThemeMode))
}

// SetSeedColor persists the seed color.
func (m *Manager) SetSeedColor(c uint32) error {
	m.settings.SeedColor = c
	return m.store.Set(KeySeedColor, c)
}

// SetVaultFiles persists the known vault paths.
func (m *Manager) SetVaultFiles(files []string) error {
	clean := cleanList(files)
	m.settings.VaultFiles = clean
	if len(clean) == 0 {
		return m.store.Delete(KeyVaultFiles)
	}
	return m.store.Set(KeyVaultFiles, clean)
}

// SetVaultLabels persists the display labels for vault paths.
func (m *Manager) SetVaultLabels(labels map[string]string) error {
	if labels == nil {
		labels = map[string]string{}
	}
	m.settings.VaultLabels = labels
	return m.store.Set(KeyVaultLabels, labels)
}

func normalizeThemeMode(v string) ThemeMode {
	switch ThemeMode(strings.ToLower(strings.TrimSpace(v))) {
	case ThemeLight:
		return ThemeLight
	case ThemeDark:
		return ThemeDark
	default:
		return ThemeSystem
	}
}

func normalizeShortcutMode(v string) ShortcutMode {
	if ShortcutMode(strings.ToLower(strings.TrimSpace(v))) == ShortcutShifted {
		return ShortcutShifted
	}
	return ShortcutPlain
}

func normalizeConflictMode(v string) TransferConflictMode {
	switch TransferConflictMode(strings.ToLower(strings.TrimSpace(v))) {
	case ConflictOverwrite:
		return ConflictOverwrite
	case ConflictAsk:
		return ConflictAsk
	default:
		return ConflictRename
	}
}

func normalizeRunPolicy(v string) AgentRunPolicy {
	switch AgentRunPolicy(strings.TrimSpace(v)) {
	case RunAutoReview:
		return RunAutoReview
	case RunAlwaysApprove:
		return RunAlwaysApprove
	default:
		return RunAlwaysAsk
	}
}

func normalizeMCPReview(v string) LocalMCPReviewMode {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "autoreview", "auto_review":
		return MCPAutoReview
	case "alwaysapprove", "always_approve":
		return MCPAlwaysApprove
	default:
		return MCPAlwaysAsk
	}
}

func normalizeReasoning(v string) string {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "low":
		return "low"
	case "medium":
		return "medium"
	case "high":
		return "high"
	default:
		return DefaultAgentReasoning
	}
}

func clampScale(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) || v == 0 {
		return DefaultUIScale
	}
	return math.Min(MaxUIScale, math.Max(MinUIScale, v))
}

func clampOpacity(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) || v == 0 {
		return DefaultWindowOpacity
	}
	return math.Min(MaxWindowOpacity, math.Max(MinWindowOpacity, v))
}

func sanitizeFont(v, fallback string) string {
	if v = strings.TrimSpace(v); v != "" {
		return v
	}
	return fallback
}

func cleanList(values []string) []string {
	out := make([]string, 0, len(values))
	for _, v := range values {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	return out
}

// EncodeScheme serializes a terminal color scheme in the stored JSON shape.
func EncodeScheme(s TerminalColorScheme) string {
	data, _ := json.Marshal(s)
	return string(data)
}
