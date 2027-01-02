package app

import "maidkit/internal/settings"

// terminalSchemeFor returns the effective palette for a terminal. When the
// transparent-terminal preference is on and a background image is visible,
// the background color keeps its hue but becomes translucent so the workspace
// background shows through.
func (a *App) terminalSchemeFor(cfg settings.Settings, dark bool) settings.TerminalColorScheme {
	scheme := cfg.TerminalLightTheme
	if dark {
		scheme = cfg.TerminalDarkTheme
	}
	if !cfg.TransparentTerminal || !cfg.BackgroundImageEnabled {
		return scheme
	}
	if a.settingsExtras().bgImage.Peek() == nil {
		return scheme
	}
	alpha := (scheme.Background >> 24) & 0xFF
	if alpha == 0 {
		alpha = 0xFF
	}
	softened := uint32(float64(alpha) * 0.6)
	if softened < 0x66 {
		softened = 0x66
	}
	scheme.Background = (scheme.Background & 0x00FFFFFF) | softened<<24
	return scheme
}
