package app

import (
	"image/color"
	"path/filepath"
	"strconv"
	"testing"

	"maidkit/internal/settings"
)

func TestTerminalThemeEditorEditsAllColorsAndPersists(t *testing.T) {
	app, tt := unlockedApp(t)
	app.openAuxPage("settings")
	app.settingsTab.Set("terminal")
	tt.Frame()
	if !tt.HasText("Light terminal theme") || !tt.HasText("Dark terminal theme") {
		t.Fatalf("terminal theme rows missing: %q", tt.Texts())
	}
	if err := tt.Click("Edit light theme"); err != nil {
		t.Fatalf("open light theme editor: %v", err)
	}
	tt.Frame()
	for _, want := range []string{
		"Terminal theme", "Light terminal theme", "Preset", "Default Light",
		"Background", "Foreground", "Cursor", "Selection",
		"Black", "Red", "Green", "Yellow", "Blue", "Magenta", "Cyan", "White",
		"Bright Black", "Bright White", "Save theme",
	} {
		if !tt.HasText(want) {
			t.Fatalf("theme editor missing %q: %q", want, tt.Texts())
		}
	}

	// Invalid colors are rejected without changing the draft.
	app.terminalThemeColorEdited("background", "nope")
	if app.settingsExtras().themeEdit.err.Peek() == "" {
		t.Fatal("invalid color did not report an error")
	}
	if got := app.settingsExtras().themeEdit.draft.Peek().Background; got == 0xFF112233 {
		t.Fatal("invalid color changed the draft")
	}

	// Edit the background, cursor and ANSI colors, then save.
	app.terminalThemeColorEdited("background", "#112233")
	app.terminalThemeColorEdited("foreground", "#f0f0f0")
	app.terminalThemeColorEdited("cursor", "#00ff00")
	app.terminalThemeColorEdited("selection", "#334455")
	app.terminalThemeColorEdited("ansi0", "#000001")
	app.terminalThemeColorEdited("ansi7", "#070707")
	app.terminalThemeColorEdited("ansi8", "#808080")
	app.terminalThemeColorEdited("ansi15", "#fafafa")
	tt.Frame()
	if err := tt.Click("Save theme"); err != nil {
		t.Fatalf("save theme: %v", err)
	}
	tt.Frame()
	if app.settingsExtras().themeEdit.open.Peek() {
		t.Fatal("theme editor stayed open after saving")
	}

	scheme := app.prefs.Snapshot().TerminalLightTheme
	want := settings.TerminalColorScheme{
		ID: "custom", Label: "Custom",
		Background: 0xFF112233, Foreground: 0xFFF0F0F0,
		Cursor: 0xFF00FF00, Selection: 0xFF334455,
	}
	want.ANSI = settings.DefaultLightScheme().ANSI
	want.ANSI[0] = 0xFF000001
	want.ANSI[7] = 0xFF070707
	want.ANSI[8] = 0xFF808080
	want.ANSI[15] = 0xFFFAFAFA
	if scheme != want {
		t.Fatalf("saved light scheme = %+v\nwant %+v", scheme, want)
	}
	if got := app.prefs.Snapshot().TerminalDarkTheme; got.ID != settings.DefaultDarkScheme().ID {
		t.Fatalf("dark scheme changed: %+v", got)
	}
	reloaded := settings.Load(app.opts.Store).Snapshot().TerminalLightTheme
	if reloaded != want {
		t.Fatalf("persisted custom scheme = %+v", reloaded)
	}
	if app.terminalBackgroundColor() != argb(0xFF112233) {
		t.Fatalf("terminal background not applied: %+v", app.terminalBackgroundColor())
	}
}

func TestTerminalThemePresetSelectionAndCancel(t *testing.T) {
	app, tt := unlockedApp(t)
	app.openAuxPage("settings")
	app.settingsTab.Set("terminal")
	tt.Frame()

	if err := tt.Click("Edit dark theme"); err != nil {
		t.Fatalf("open dark editor: %v", err)
	}
	tt.Frame()
	app.terminalThemePresetSelected("dracula")
	if got := app.settingsExtras().themeEdit.draft.Peek(); got.ID != "dracula" || got.Background != settings.Dracula().Background {
		t.Fatalf("draft after preset = %+v", got)
	}
	if err := tt.Click("Cancel"); err != nil {
		t.Fatalf("cancel editor: %v", err)
	}
	tt.Frame()
	if got := app.prefs.Snapshot().TerminalDarkTheme; got.ID != settings.DefaultDarkScheme().ID {
		t.Fatalf("cancel changed stored theme: %+v", got)
	}

	if err := tt.Click("Edit dark theme"); err != nil {
		t.Fatalf("reopen dark editor: %v", err)
	}
	tt.Frame()
	app.terminalThemePresetSelected("dracula")
	if err := tt.Click("Save theme"); err != nil {
		t.Fatalf("save preset: %v", err)
	}
	tt.Frame()
	if got := app.prefs.Snapshot().TerminalDarkTheme; got != settings.Dracula() {
		t.Fatalf("saved dark preset = %+v", got)
	}
	if reloaded := settings.Load(app.opts.Store).Snapshot().TerminalDarkTheme; reloaded != settings.Dracula() {
		t.Fatalf("persisted dark preset = %+v", reloaded)
	}
}

func TestTerminalThemeEditingPresetBackToExactValuesRestoresPresetID(t *testing.T) {
	app, _ := unlockedApp(t)
	app.openTerminalThemeEditor(settings.KeyTerminalLightTheme)
	dracula := settings.Dracula()
	app.terminalThemeColorEdited("background", hexForARGB(dracula.Background))
	app.terminalThemeColorEdited("foreground", hexForARGB(dracula.Foreground))
	app.terminalThemeColorEdited("cursor", hexForARGB(dracula.Cursor))
	app.terminalThemeColorEdited("selection", hexForARGB(dracula.Selection))
	for i := range 16 {
		app.terminalThemeColorEdited("ansi"+strconv.Itoa(i), hexForARGB(dracula.ANSI[i]))
	}
	if got := app.settingsExtras().themeEdit.draft.Peek(); got.ID != "dracula" || got.Label != dracula.Label {
		t.Fatalf("palette matching Dracula kept identity %q/%q", got.ID, got.Label)
	}
}

func TestTransparentTerminalSoftensBackgroundOverImage(t *testing.T) {
	app, _ := unlockedApp(t)
	cfg := app.prefs.Snapshot()
	opaque := app.terminalSchemeFor(cfg, false)
	if opaque != cfg.TerminalLightTheme {
		t.Fatal("transparent terminal changed palette without a background image")
	}
	source := filepath.Join(t.TempDir(), "bg.png")
	writeTestPNG(t, source, color.RGBA{R: 10, G: 20, B: 30, A: 255})
	if err := app.setBackgroundImageFromPath(source); err != nil {
		t.Fatal(err)
	}
	app.setAppearanceBool(settings.KeyTransparentTerminal, true)
	cfg = app.prefs.Snapshot()
	softened := app.terminalSchemeFor(cfg, false)
	if softened.Background&0x00FFFFFF != cfg.TerminalLightTheme.Background&0x00FFFFFF {
		t.Fatalf("hue changed: %#x -> %#x", cfg.TerminalLightTheme.Background, softened.Background)
	}
	if alpha := softened.Background >> 24; alpha >= 0xFF || alpha < 0x66 {
		t.Fatalf("softened alpha = %#x", alpha)
	}
	dark := app.terminalSchemeFor(cfg, true)
	if dark.Background&0x00FFFFFF != cfg.TerminalDarkTheme.Background&0x00FFFFFF {
		t.Fatalf("dark palette changed hue: %#x", dark.Background)
	}
	app.setAppearanceBool(settings.KeyTransparentTerminal, false)
	if got := app.terminalSchemeFor(app.prefs.Snapshot(), false); got != app.prefs.Snapshot().TerminalLightTheme {
		t.Fatalf("disabling transparency did not restore opaque scheme: %+v", got)
	}
}
