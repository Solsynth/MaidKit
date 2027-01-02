package app

import (
	"fmt"
	"strconv"
	"strings"

	"maidkit/internal/settings"

	"src.solsynth.dev/islandui/iuf/blueprints/iui"
	s "src.solsynth.dev/islandui/iuf/style"
	"src.solsynth.dev/islandui/iuf/ui"
)

// terminalColorSlot is one editable colour of a terminal scheme.
type terminalColorSlot struct {
	key   string
	label string
	get   func(*settings.TerminalColorScheme) uint32
	set   func(*settings.TerminalColorScheme, uint32)
}

var terminalANSINames = [8]string{
	"Black", "Red", "Green", "Yellow", "Blue", "Magenta", "Cyan", "White",
}

func terminalColorSlots() []terminalColorSlot {
	slots := []terminalColorSlot{
		{key: "background", label: "Background",
			get: func(sc *settings.TerminalColorScheme) uint32 { return sc.Background },
			set: func(sc *settings.TerminalColorScheme, v uint32) { sc.Background = v }},
		{key: "foreground", label: "Foreground",
			get: func(sc *settings.TerminalColorScheme) uint32 { return sc.Foreground },
			set: func(sc *settings.TerminalColorScheme, v uint32) { sc.Foreground = v }},
		{key: "cursor", label: "Cursor",
			get: func(sc *settings.TerminalColorScheme) uint32 { return sc.Cursor },
			set: func(sc *settings.TerminalColorScheme, v uint32) { sc.Cursor = v }},
		{key: "selection", label: "Selection",
			get: func(sc *settings.TerminalColorScheme) uint32 { return sc.Selection },
			set: func(sc *settings.TerminalColorScheme, v uint32) { sc.Selection = v }},
	}
	for i := range 8 {
		index := i
		slots = append(slots, terminalColorSlot{
			key:   "ansi" + strconv.Itoa(index),
			label: terminalANSINames[index],
			get:   func(sc *settings.TerminalColorScheme) uint32 { return sc.ANSI[index] },
			set:   func(sc *settings.TerminalColorScheme, v uint32) { sc.ANSI[index] = v },
		})
	}
	for i := range 8 {
		index := i + 8
		slots = append(slots, terminalColorSlot{
			key:   "ansi" + strconv.Itoa(index),
			label: "Bright " + terminalANSINames[i],
			get:   func(sc *settings.TerminalColorScheme) uint32 { return sc.ANSI[index] },
			set:   func(sc *settings.TerminalColorScheme, v uint32) { sc.ANSI[index] = v },
		})
	}
	return slots
}

func terminalColorSlotByKey(key string) (terminalColorSlot, bool) {
	for _, sl := range terminalColorSlots() {
		if sl.key == key {
			return sl, true
		}
	}
	return terminalColorSlot{}, false
}

func hexForARGB(v uint32) string {
	return fmt.Sprintf("#%06X", v&0xFFFFFF)
}

func parseHexUint32(raw string) (uint32, bool) {
	hex := strings.TrimPrefix(strings.TrimSpace(raw), "#")
	if len(hex) != 6 {
		return 0, false
	}
	n, err := strconv.ParseUint(hex, 16, 32)
	if err != nil {
		return 0, false
	}
	return uint32(n), true
}

func sameTerminalPalette(a, b settings.TerminalColorScheme) bool {
	return a.Background == b.Background && a.Foreground == b.Foreground &&
		a.Cursor == b.Cursor && a.Selection == b.Selection && a.ANSI == b.ANSI
}

func terminalPresetFor(scheme settings.TerminalColorScheme) string {
	for _, preset := range settings.Schemes() {
		if sameTerminalPalette(preset, scheme) {
			return preset.ID
		}
	}
	return "custom"
}

func normalizeTerminalSchemeIdentity(scheme *settings.TerminalColorScheme) {
	for _, preset := range settings.Schemes() {
		if sameTerminalPalette(preset, *scheme) {
			scheme.ID = preset.ID
			scheme.Label = preset.Label
			return
		}
	}
	scheme.ID = "custom"
	scheme.Label = "Custom"
}

func (a *App) ensureTerminalThemeFields() map[string]*ui.Signal[string] {
	ed := &a.settingsExtras().themeEdit
	for _, sl := range terminalColorSlots() {
		if ed.fields[sl.key] == nil {
			ed.fields[sl.key] = ui.NewSignal("")
		}
	}
	return ed.fields
}

func (a *App) syncTerminalThemeFields(scheme settings.TerminalColorScheme) {
	fields := a.ensureTerminalThemeFields()
	for _, sl := range terminalColorSlots() {
		fields[sl.key].Set(hexForARGB(sl.get(&scheme)))
	}
}

func (a *App) openTerminalThemeEditor(key string) {
	if key != settings.KeyTerminalLightTheme && key != settings.KeyTerminalDarkTheme {
		return
	}
	ed := &a.settingsExtras().themeEdit
	scheme := a.prefs.ThemeScheme(key)
	if scheme.ID == "" {
		if key == settings.KeyTerminalLightTheme {
			scheme = settings.DefaultLightScheme()
		} else {
			scheme = settings.DefaultDarkScheme()
		}
	}
	ed.key = key
	ed.err.Set("")
	ed.draft.Set(scheme)
	ed.preset.Set(terminalPresetFor(scheme))
	a.syncTerminalThemeFields(scheme)
	ed.open.Set(true)
}

func (a *App) terminalThemePresetSelected(id string) {
	ed := &a.settingsExtras().themeEdit
	if id == "" || id == "custom" {
		return
	}
	for _, preset := range settings.Schemes() {
		if preset.ID == id {
			ed.err.Set("")
			ed.draft.Set(preset)
			ed.preset.Set(preset.ID)
			a.syncTerminalThemeFields(preset)
			return
		}
	}
}

func (a *App) terminalThemeColorEdited(slot, raw string) {
	ed := &a.settingsExtras().themeEdit
	rgb, ok := parseHexUint32(raw)
	if !ok {
		ed.err.Set("Enter a color as #RRGGBB.")
		return
	}
	sl, ok := terminalColorSlotByKey(slot)
	if !ok {
		return
	}
	ed.err.Set("")
	scheme := ed.draft.Peek()
	sl.set(&scheme, 0xFF000000|rgb)
	normalizeTerminalSchemeIdentity(&scheme)
	ed.draft.Set(scheme)
	ed.preset.Set(terminalPresetFor(scheme))
}

func (a *App) saveTerminalThemeEditor() {
	ed := &a.settingsExtras().themeEdit
	if ed.key == "" {
		ed.open.Set(false)
		return
	}
	scheme := ed.draft.Peek()
	normalizeTerminalSchemeIdentity(&scheme)
	if err := a.saveTerminalScheme(ed.key, scheme); err != nil {
		ed.err.Set(err.Error())
		return
	}
	ed.open.Set(false)
}

// saveTerminalScheme persists a custom or preset palette and pushes it to
// every open terminal.
func (a *App) saveTerminalScheme(key string, scheme settings.TerminalColorScheme) error {
	if key != settings.KeyTerminalLightTheme && key != settings.KeyTerminalDarkTheme {
		return settings.ErrUnknownKey
	}
	if err := a.prefs.SetThemeScheme(key, scheme); err != nil {
		a.notify(iui.ToneDanger, err.Error())
		return err
	}
	if sig, ok := a.themeSigs[key]; ok {
		sig.Set(scheme.ID)
	}
	a.deliverUI(func() {
		for _, sess := range a.sessions.Peek() {
			a.applyTerminalTheme(sess)
		}
	})
	a.settingChanged()
	return nil
}

// terminalThemeRow shows a palette preview and opens the editor dialog.
func (a *App) terminalThemeRow(key, title, description string) func() {
	return func() {
		settingRow(title, description, func() {
			ui.Dynamic(func() {
				_ = a.settingsVersion.Get()
				scheme := a.prefs.ThemeScheme(key)
				terminalPalettePreview(scheme, false)
				buttonLabel := "Edit light theme"
				if key == settings.KeyTerminalDarkTheme {
					buttonLabel = "Edit dark theme"
				}
				iui.Button(buttonLabel, iui.ButtonOptions{
					Kind: iui.KindNeutral, Size: iui.SizeSmall,
					OnClick: func() { a.openTerminalThemeEditor(key) },
				})
			})
		})
	}
}

func terminalPalettePreview(scheme settings.TerminalColorScheme, large bool) ui.Element {
	width, height := float32(64), float32(42)
	swatchH := float32(6)
	labelSize := float32(11)
	if large {
		width, height = 150, 92
		swatchH = 12
		labelSize = 17
	}
	box := ui.Column().Style(s.Of(
		s.Width(width), s.Height(height), s.NoShrink(true),
		s.Padding(5), s.Gap(3), s.Radius(radiusSm), s.Overflow(s.Clip),
		s.Background(argb(scheme.Background)),
		s.BorderWidth(1), s.BorderColor(iui.Line),
	))
	box.Children(func() {
		ui.Text("Aa").Style(
			s.FontSize(labelSize), s.FontWeight(s.Semibold),
			s.TextColor(argb(scheme.Foreground)), s.NoWrap(true),
		)
		for row := range 2 {
			colors := ui.Row().Style(s.Of(s.Width(s.Fill), s.Gap(1)))
			colors.Children(func() {
				for col := range 8 {
					ansi := argb(scheme.ANSI[row*8+col])
					ui.Box().Style(s.Of(
						s.Grow(1), s.Height(swatchH), s.Radius(1),
						s.Background(ansi),
					))
				}
			})
		}
	})
	return box
}

func (a *App) terminalThemeEditorDialog() {
	ext := a.settingsExtras()
	ed := &ext.themeEdit
	appDialog(ed.open, iui.DialogOptions{
		Title:     "Terminal theme",
		MaxWidth:  560,
		MaxHeight: 720,
		OnClose:   func() { ed.open.Set(false) },
		Trailing: func() {
			iui.Button("Cancel", iui.ButtonOptions{
				Kind:    iui.KindQuiet,
				Size:    iui.SizeSmall,
				OnClick: func() { ed.open.Set(false) },
			})
			iui.Button("Save theme", iui.ButtonOptions{
				Kind:    iui.KindPrimary,
				Size:    iui.SizeSmall,
				OnClick: a.saveTerminalThemeEditor,
			})
		},
	}, func() {
		title := "Light terminal theme"
		if ed.key == settings.KeyTerminalDarkTheme {
			title = "Dark terminal theme"
		}
		ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
			ui.Text(title).Style(s.FontSize(15), s.FontWeight(s.Bold), s.TextColor(iui.BaseContent))
			presets := settings.Schemes()
			ids := make([]string, 0, len(presets)+1)
			names := make(map[string]string, len(presets)+1)
			for _, scheme := range presets {
				ids = append(ids, scheme.ID)
				names[scheme.ID] = scheme.Label
			}
			ids = append(ids, "custom")
			names["custom"] = "Custom"
			settingRow("Preset", "Start from a preset palette, then adjust any color.",
				func() {
					settingSelect(ed.preset, ids, func(id string) string {
						if label, ok := names[id]; ok {
							return label
						}
						return id
					}, "Terminal theme preset", 200, func() {
						a.terminalThemePresetSelected(ed.preset.Peek())
					})
				})
			ui.Row().Style(s.Width(s.Fill), s.Justify(s.Center)).Children(func() {
				ui.Dynamic(func() {
					terminalPalettePreview(ed.draft.Get(), true)
				})
			})
			ui.Dynamic(func() {
				if msg := ed.err.Get(); msg != "" {
					ui.Text(msg).Style(s.FontSize(12), s.TextColor(iui.Error))
				}
			})
			rows := terminalColorSlots()
			for _, row := range rows[:4] {
				a.terminalThemeColorRow(row)
			}
			ui.Text("Normal").Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(iui.Dim))
			for _, row := range rows[4:12] {
				a.terminalThemeColorRow(row)
			}
			ui.Text("Bright").Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(iui.Dim))
			for _, row := range rows[12:20] {
				a.terminalThemeColorRow(row)
			}
		})
	})
}

func (a *App) terminalThemeColorRow(sl terminalColorSlot) {
	ext := a.settingsExtras()
	ed := &ext.themeEdit
	fields := a.ensureTerminalThemeFields()
	row := ui.Row().Style(s.Of(
		s.Width(s.Fill), s.Gap(10), s.Align(s.Center), s.Padding(2, 0),
	))
	row.Children(func() {
		ui.Box().Style(s.Of(
			s.Width(22), s.Height(22), s.NoShrink(true),
			s.Radius(radiusXS), s.BorderWidth(1), s.BorderColor(iui.Line),
			s.Dynamic(func() s.Attr {
				scheme := ed.draft.Get()
				return s.Background(argb(sl.get(&scheme)))
			}),
		))
		ui.Text(sl.label).Style(
			s.Grow(1), s.MinWidth(0), s.FontSize(13), s.TextColor(iui.BaseContent),
		)
		sig := fields[sl.key]
		field := iui.TextField(sig, iui.FieldOptions{
			Placeholder: "#RRGGBB",
			Size:        iui.FieldXSmall,
		})
		field.Input.Label(sl.label + " hex")
		field.Input.OnChange(func() {
			a.terminalThemeColorEdited(sl.key, sig.Peek())
		})
		field.Input.OnSubmit(func() {
			a.terminalThemeColorEdited(sl.key, sig.Peek())
			scheme := ed.draft.Peek()
			sig.Set(hexForARGB(sl.get(&scheme)))
		})
		field.Style(s.Width(124))
	})
}
