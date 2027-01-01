package settings

import "encoding/json"

// TerminalColorScheme is the renderer-neutral terminal palette stored in the
// Flutter app's terminal_light_theme / terminal_dark_theme preferences. Colors
// are ARGB32 integers.
type TerminalColorScheme struct {
	ID         string     `json:"id"`
	Label      string     `json:"label"`
	Background uint32     `json:"background"`
	Foreground uint32     `json:"foreground"`
	Cursor     uint32     `json:"cursor"`
	Selection  uint32     `json:"selection"`
	ANSI       [16]uint32 `json:"ansi"`
}

// DefaultDarkScheme matches TerminalColorSchemes.defaultScheme.
func DefaultDarkScheme() TerminalColorScheme {
	return TerminalColorScheme{
		ID: "default", Label: "Default",
		Background: 0xFF1E1E1E, Foreground: 0xFFCCCCCC,
		Cursor: 0xFFAEAFAD, Selection: 0xAAAEAFAD,
		ANSI: [16]uint32{
			0xFF000000, 0xFFCD3131, 0xFF0DBC79, 0xFFE5E510,
			0xFF2472C8, 0xFFBC3FBC, 0xFF11A8CD, 0xFFE5E5E5,
			0xFF666666, 0xFFF14C4C, 0xFF23D18B, 0xFFF5F543,
			0xFF3B8EEA, 0xFFD670D6, 0xFF29B8DB, 0xFFFFFFFF,
		},
	}
}

// DefaultLightScheme matches TerminalColorSchemes.defaultLightScheme.
func DefaultLightScheme() TerminalColorScheme {
	return TerminalColorScheme{
		ID: "default-light", Label: "Default Light",
		Background: 0xFFFAFAFA, Foreground: 0xFF24292E,
		Cursor: 0xFF0F766E, Selection: 0xFFB7D8D5,
		ANSI: [16]uint32{
			0xFF24292E, 0xFFC62828, 0xFF2E7D32, 0xFFB8860B,
			0xFF1565C0, 0xFF7B1FA2, 0xFF00838F, 0xFFB0BEC5,
			0xFF90A4AE, 0xFFE53935, 0xFF43A047, 0xFFFBC02D,
			0xFF1E88E5, 0xFF8E24AA, 0xFF00ACC1, 0xFFECEFF1,
		},
	}
}

// CatppuccinMocha matches the Flutter preset of the same id.
func CatppuccinMocha() TerminalColorScheme {
	return TerminalColorScheme{
		ID: "catppuccin-mocha", Label: "Catppuccin Mocha",
		Background: 0xFF1E1E2E, Foreground: 0xFFCDD6F4,
		Cursor: 0xFFF5E0DC, Selection: 0xFF585B70,
		ANSI: [16]uint32{
			0xFF45475A, 0xFFF38BA8, 0xFFA6E3A1, 0xFFF9E2AF,
			0xFF89B4FA, 0xFFF5C2E7, 0xFF94E2D5, 0xFFBAC2DE,
			0xFF585B70, 0xFFF38BA8, 0xFFA6E3A1, 0xFFF9E2AF,
			0xFF89B4FA, 0xFFF5C2E7, 0xFF94E2D5, 0xFFA6ADC8,
		},
	}
}

// CatppuccinLatte matches the Flutter preset of the same id.
func CatppuccinLatte() TerminalColorScheme {
	return TerminalColorScheme{
		ID: "catppuccin-latte", Label: "Catppuccin Latte",
		Background: 0xFFEFF1F5, Foreground: 0xFF4C4F69,
		Cursor: 0xFFDC8A78, Selection: 0xFFBCC0CC,
		ANSI: [16]uint32{
			0xFF5C5F77, 0xFFD20F39, 0xFF40A02B, 0xFFDF8E1D,
			0xFF1E66F5, 0xFFEA76CB, 0xFF179299, 0xFFACB0BE,
			0xFF6C6F85, 0xFFD20F39, 0xFF40A02B, 0xFFDF8E1D,
			0xFF1E66F5, 0xFFEA76CB, 0xFF179299, 0xFFBCC0CC,
		},
	}
}

// Dracula matches the Flutter preset of the same id.
func Dracula() TerminalColorScheme {
	return TerminalColorScheme{
		ID: "dracula", Label: "Dracula",
		Background: 0xFF282A36, Foreground: 0xFFF8F8F2,
		Cursor: 0xFFF8F8F2, Selection: 0xFF44475A,
		ANSI: [16]uint32{
			0xFF21222C, 0xFFFF5555, 0xFF50FA7B, 0xFFF1FA8C,
			0xFFBD93F9, 0xFFFF79C6, 0xFF8BE9FD, 0xFFF8F8F2,
			0xFF6272A4, 0xFFFF6E6E, 0xFF69FF94, 0xFFFFFFA5,
			0xFFD6ACFF, 0xFFFF92DF, 0xFFA4FFFF, 0xFFFFFFFF,
		},
	}
}

// Nord matches the Flutter preset of the same id.
func Nord() TerminalColorScheme {
	return TerminalColorScheme{
		ID: "nord", Label: "Nord",
		Background: 0xFF2E3440, Foreground: 0xFFD8DEE9,
		Cursor: 0xFFD8DEE9, Selection: 0xFF434C5E,
		ANSI: [16]uint32{
			0xFF3B4252, 0xFFBF616A, 0xFFA3BE8C, 0xFFEBCB8B,
			0xFF81A1C1, 0xFFB48EAD, 0xFF88C0D0, 0xFFE5E9F0,
			0xFF4C566A, 0xFFBF616A, 0xFFA3BE8C, 0xFFEBCB8B,
			0xFF81A1C1, 0xFFB48EAD, 0xFF8FBCBB, 0xFFECEFF4,
		},
	}
}

// Schemes lists the selectable presets, dark first.
func Schemes() []TerminalColorScheme {
	return []TerminalColorScheme{
		DefaultDarkScheme(), DefaultLightScheme(), CatppuccinMocha(),
		CatppuccinLatte(), Dracula(), Nord(),
	}
}

// DecodeScheme parses a stored theme JSON string.
func DecodeScheme(raw string) (TerminalColorScheme, bool) {
	var wire struct {
		ID         string   `json:"id"`
		Label      string   `json:"label"`
		Background uint32   `json:"background"`
		Foreground uint32   `json:"foreground"`
		Cursor     uint32   `json:"cursor"`
		Selection  uint32   `json:"selection"`
		ANSI       []uint32 `json:"ansi"`
	}
	if err := json.Unmarshal([]byte(raw), &wire); err != nil || len(wire.ANSI) != 16 {
		return TerminalColorScheme{}, false
	}
	scheme := TerminalColorScheme{
		ID: wire.ID, Label: wire.Label,
		Background: wire.Background, Foreground: wire.Foreground,
		Cursor: wire.Cursor, Selection: wire.Selection,
	}
	copy(scheme.ANSI[:], wire.ANSI)
	if scheme.ID == "" {
		scheme.ID = "custom"
	}
	if scheme.Label == "" {
		scheme.Label = "Custom"
	}
	return scheme, true
}
