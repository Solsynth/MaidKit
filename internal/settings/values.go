package settings

// BoolValue reads a boolean setting's current snapshot value.
func (m *Manager) BoolValue(key string) bool { return getBool(&m.settings, key) }

// StringValue reads a string or enum setting's current snapshot value.
func (m *Manager) StringValue(key string) string {
	s := &m.settings
	switch key {
	case KeyThemeMode:
		return string(s.ThemeMode)
	case KeyTransferConflictMode:
		return string(s.TransferConflictMode)
	case KeyAgentRunPolicy:
		return string(s.AgentRunPolicy)
	case KeyLocalMCPReviewMode:
		return string(s.LocalMCPReviewMode)
	case KeyShortcutMode:
		return string(s.ShortcutMode)
	case KeyAgentReasoning:
		return s.AgentReasoning
	case KeyUIFontFamily:
		return s.UIFontFamily
	case KeyTerminalFontFamily:
		return s.TerminalFontFamily
	case KeyAgentPersonality:
		return s.AgentPersonality
	case KeyAgentPersonalityAgent:
		return s.AgentPersonalityAgent
	case KeyUpdateChannel:
		return s.UpdateChannel
	case KeyMaidCafeCloudURL:
		return s.MaidCafeCloudURL
	case KeyMaidCafeWorkspaceID:
		return s.MaidCafeWorkspaceID
	case KeyActiveVaultFile:
		return s.ActiveVaultFile
	}
	return ""
}

// IntValue reads a numeric setting's current snapshot value.
func (m *Manager) IntValue(key string) int {
	s := &m.settings
	switch key {
	case KeyBackgroundMetricsInterval:
		return s.BackgroundMetricsInterval
	case KeyFocusedDetailInterval:
		return s.FocusedDetailInterval
	case KeyLocalMCPPort:
		return s.LocalMCPPort
	}
	return 0
}

// FloatValue reads a float setting's current snapshot value.
func (m *Manager) FloatValue(key string) float64 {
	switch key {
	case KeyUIScale:
		return m.settings.UIScale
	case KeyWindowOpacity:
		return m.settings.WindowOpacity
	}
	return 0
}

// ThemeScheme reads a stored terminal theme preference.
func (m *Manager) ThemeScheme(key string) TerminalColorScheme {
	if key == KeyTerminalLightTheme {
		return m.settings.TerminalLightTheme
	}
	return m.settings.TerminalDarkTheme
}
