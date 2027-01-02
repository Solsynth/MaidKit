package app

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"maidkit/internal/settings"

	"src.solsynth.dev/islandui/iuf"
	"src.solsynth.dev/islandui/iuf/blueprints/iui"
	s "src.solsynth.dev/islandui/iuf/style"
	"src.solsynth.dev/islandui/iuf/ui"
)

// backgroundImageFileName is the fixed file name in the app's data directory
// that stores the user's background image, matching Flutter's
// kMaidKitBackgroundImagePath.
const backgroundImageFileName = "maidkit_app_background"

// appearanceWindow is the subset of *iuf.Window the appearance settings use.
// Tests replace currentAppearanceWindow with a fake.
type appearanceWindow interface {
	SetOpacity(float64)
	OnClose(func(*iuf.CloseEvent)) func()
	Hide()
	Show()
	Focus()
}

var currentAppearanceWindow = func() appearanceWindow {
	w := iuf.CurrentWindow()
	if w == nil {
		return nil
	}
	return w
}

var newTray = iuf.NewTray

var openBackgroundImageDialog = func() ([]string, error) {
	return iuf.Dialog.Open(iuf.OpenDialogOptions{
		Title: "Choose background image",
		Filters: []iuf.FileFilter{
			{Name: "Images", Extensions: []string{"png", "jpg", "jpeg", "webp", "gif", "bmp", "svg"}},
			{Name: "All files", Extensions: []string{"*"}},
		},
	})
}

// applyLookAppearance layers the persisted background image state onto the
// Material 3 colours and starts loading the image file when needed. It runs at
// the start of applyLook, before the colours are copied into IUI tokens.
func (a *App) applyLookAppearance(cfg settings.Settings, colors *appColors) {
	ext := a.settingsExtras()
	if ext.bgEnabled.Peek() != cfg.BackgroundImageEnabled {
		ext.bgEnabled.Set(cfg.BackgroundImageEnabled)
	}
	a.ensureBackgroundLoaded()
	if cfg.BackgroundImageEnabled && ext.bgImage.Peek() != nil {
		// Keep the workspace surface translucent while a background image is
		// active so the image shows through behind pages, like Flutter's
		// MaidKitAppBackground. Cards and dialogs keep their opaque plates.
		colors.ContainerLowest = colors.ContainerLowest.Alpha(0.72)
		colors.ContainerLow = colors.ContainerLow.Alpha(0.78)
	}
}

// applyAppearanceRuntime applies the persisted window and scale settings and
// installs the one-time window layers. It runs at the end of applyLook, after
// the Material 3 tokens are rebuilt.
func (a *App) applyAppearanceRuntime(cfg settings.Settings) {
	a.applyUIScale(cfg.UIScale)
	a.applyWindowOpacity(cfg.WindowOpacity)
	a.installWindowBehavior()
	a.installWindowLayers()
}

func (a *App) applyUIScale(scale float64) {
	z := float32(scale)
	if z <= 0 {
		z = 1
	}
	ext := a.settingsExtras()
	if ext.lastZoom == z {
		return
	}
	if a.uiCtx == nil {
		return
	}
	a.uiCtx.SetZoom(z)
	ext.lastZoom = z
}

func (a *App) applyWindowOpacity(opacity float64) {
	if opacity < settings.MinWindowOpacity {
		opacity = settings.MinWindowOpacity
	}
	if opacity > settings.MaxWindowOpacity {
		opacity = settings.MaxWindowOpacity
	}
	ext := a.settingsExtras()
	if ext.lastOpacity == opacity {
		return
	}
	w := currentAppearanceWindow()
	if w == nil {
		return
	}
	w.SetOpacity(opacity)
	ext.lastOpacity = opacity
}

// installWindowBehavior hooks the window close event once so close-to-tray
// can park MaidKit in the tray instead of quitting.
func (a *App) installWindowBehavior() {
	ext := a.settingsExtras()
	if ext.windowOnline {
		return
	}
	w := currentAppearanceWindow()
	if w == nil {
		return
	}
	ext.windowOnline = true
	ext.window = w
	w.OnClose(func(e *iuf.CloseEvent) { a.windowClosing(e) })
}

func (a *App) windowClosing(e *iuf.CloseEvent) {
	if e == nil || e.Quitting || e.DefaultPrevented() {
		return
	}
	if !a.prefs.Snapshot().CloseToTray {
		return
	}
	ext := a.settingsExtras()
	w := ext.window
	if w == nil {
		return
	}
	if err := a.ensureTray(); err != nil {
		a.notify(iui.ToneWarning, "Close to tray is unavailable: "+err.Error())
		return
	}
	e.PreventDefault()
	w.Hide()
}

// ensureTray creates the tray icon once, with Open and Quit actions.
func (a *App) ensureTray() error {
	ext := a.settingsExtras()
	if ext.trayCreated {
		return nil
	}
	w := ext.window
	menu := iuf.NewMenu([]*iuf.MenuItem{
		{ID: "open-maidkit", Label: "Open MaidKit", Click: func(*iuf.MenuItem, *iuf.Window) {
			if w != nil {
				w.Show()
				w.Focus()
			}
		}},
		iuf.Separator(),
		{ID: "quit-maidkit", Label: "Quit MaidKit", Click: func(*iuf.MenuItem, *iuf.Window) {
			iuf.App.Quit()
		}},
	})
	tray, err := newTray(iuf.TrayOptions{
		ID:             "maidkit",
		Icon:           trayIconPNG(),
		IconIsTemplate: true,
		ToolTip:        "MaidKit",
		Menu:           menu,
	})
	if err != nil {
		return err
	}
	ext.tray = tray
	ext.trayCreated = true
	return nil
}

// installWindowLayers adds the workspace background and the settings dialogs
// to the window once, at the root view, so they show regardless of which page
// or tab is open.
func (a *App) installWindowLayers() {
	ext := a.settingsExtras()
	if ext.dialogsOn {
		return
	}
	ext.dialogsOn = true
	a.installBackdrop()
	a.updateDialog()
	a.terminalThemeEditorDialog()
}

func (a *App) installBackdrop() {
	ext := a.settingsExtras()
	if ext.backdropOn {
		return
	}
	ext.backdropOn = true
	ui.Show(func() bool {
		return a.unlocked.Get() && ext.bgEnabled.Get() && ext.bgImage.Get() != nil
	}, func() {
		layer := ui.Box().Style(s.Of(
			s.Position(s.Absolute), s.Insets(0), s.Overflow(s.Clip),
		)).IgnoreInput(true)
		layer.Children(func() {
			ui.Image(func() ui.ImageSource { return ext.bgImage.Get() }).
				Fit(ui.Cover).
				Style(s.Of(s.Width(s.Fill), s.Height(s.Fill), s.Opacity(0.32)))
		})
	})
}

// --- background image file handling ---

func (a *App) backgroundImagePath() string {
	return filepath.Join(a.opts.DataDir, backgroundImageFileName)
}

func (a *App) ensureBackgroundLoaded() {
	ext := a.settingsExtras()
	if ext.bgTried || ext.bgLoading {
		return
	}
	path := a.backgroundImagePath()
	if _, err := os.Stat(path); err != nil {
		ext.bgTried = true
		return
	}
	ext.bgLoading = true
	go func() {
		data, err := os.ReadFile(path)
		var src ui.ImageSource
		if err == nil {
			src, err = ui.DecodeImage(data)
		}
		a.deliverUI(func() {
			ext.bgLoading = false
			ext.bgTried = true
			if err != nil {
				ext.bgErr.Set(err.Error())
				a.bumpTheme()
				return
			}
			ext.bgErr.Set("")
			ext.bgImage.Set(src)
			a.bumpTheme()
		})
	}()
}

func (a *App) chooseBackgroundImage() {
	paths, err := openBackgroundImageDialog()
	if err != nil {
		a.notify(iui.ToneDanger, "Could not open the picker: "+err.Error())
		return
	}
	if len(paths) == 0 {
		return
	}
	_ = a.setBackgroundImageFromPath(paths[0])
}

// setBackgroundImageFromPath validates, copies and enables a background image.
func (a *App) setBackgroundImageFromPath(source string) error {
	data, err := os.ReadFile(source)
	if err != nil {
		a.notify(iui.ToneDanger, "Could not read the image: "+err.Error())
		return err
	}
	src, err := ui.DecodeImage(data)
	if err != nil {
		a.notify(iui.ToneDanger, "Could not decode the image: "+err.Error())
		return err
	}
	if err := os.MkdirAll(a.opts.DataDir, 0o755); err != nil {
		a.notify(iui.ToneDanger, "Could not save the image: "+err.Error())
		return err
	}
	target := a.backgroundImagePath()
	if err := os.WriteFile(target, data, 0o644); err != nil {
		a.notify(iui.ToneDanger, "Could not save the image: "+err.Error())
		return err
	}
	ext := a.settingsExtras()
	ext.bgTried = true
	ext.bgErr.Set("")
	ext.bgImage.Set(src)
	if err := a.prefs.SetBoolean(settings.KeyBackgroundImageEnabled, true); err != nil {
		a.notify(iui.ToneDanger, err.Error())
	}
	ext.bgEnabled.Set(true)
	if sig, ok := a.boolSigs[settings.KeyBackgroundImageEnabled]; ok {
		sig.Set(true)
	}
	a.bumpTheme()
	a.settingChanged()
	a.notify(iui.ToneSuccess, "Background image updated")
	return nil
}

func (a *App) clearBackgroundImage() {
	if err := os.Remove(a.backgroundImagePath()); err != nil && !os.IsNotExist(err) {
		a.notify(iui.ToneDanger, "Could not remove the image: "+err.Error())
		return
	}
	ext := a.settingsExtras()
	ext.bgTried = true
	ext.bgErr.Set("")
	ext.bgImage.Set(nil)
	a.bumpTheme()
	a.settingChanged()
	a.notify(iui.ToneInfo, "Background image cleared")
}

// --- settings page handlers ---

// setAppearanceBool persists an appearance switch and applies it live.
func (a *App) setAppearanceBool(key string, value bool) {
	if err := a.prefs.SetBoolean(key, value); err != nil {
		a.notify(iui.ToneDanger, err.Error())
		return
	}
	if sig, ok := a.boolSigs[key]; ok {
		sig.Set(value)
	}
	ext := a.settingsExtras()
	switch key {
	case settings.KeyBackgroundImageEnabled:
		ext.bgEnabled.Set(value)
		a.bumpTheme()
		a.refreshTerminalChrome()
	case settings.KeyTransparentTerminal:
		a.bumpTheme()
		a.refreshTerminalChrome()
	case settings.KeyCloseToTray:
		if value && ext.windowOnline {
			if err := a.ensureTray(); err != nil {
				a.notify(iui.ToneWarning, "Close to tray is unavailable: "+err.Error())
			}
		}
	}
	a.settingChanged()
}

// refreshTerminalChrome pushes terminal-related appearance changes to open
// terminals.
func (a *App) refreshTerminalChrome() {
	if a.sessions == nil {
		return
	}
	a.deliverUI(func() {
		for _, sess := range a.sessions.Peek() {
			a.applyTerminalTheme(sess)
		}
	})
}

// setAppearanceString persists a string appearance setting and applies it.
func (a *App) setAppearanceString(key, value string) {
	if err := a.prefs.SetString(key, value); err != nil {
		a.notify(iui.ToneDanger, err.Error())
		return
	}
	if key == settings.KeyUIFontFamily {
		a.bumpTheme()
	}
	a.settingChanged()
}

// setAppearanceFloat persists a numeric appearance setting and applies it.
func (a *App) setAppearanceFloat(key, raw string) {
	value, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
	if err != nil {
		return
	}
	if err := a.prefs.SetFloat(key, value); err != nil {
		a.notify(iui.ToneDanger, err.Error())
		return
	}
	cfg := a.prefs.Snapshot()
	switch key {
	case settings.KeyUIScale:
		a.applyUIScale(cfg.UIScale)
	case settings.KeyWindowOpacity:
		a.applyWindowOpacity(cfg.WindowOpacity)
	}
	a.settingChanged()
}

func (a *App) backgroundStatusText() string {
	ext := a.settingsExtras()
	if ext.bgLoading {
		return "Loading background image…"
	}
	if ext.bgErr.Peek() != "" {
		return "Could not load background image: " + ext.bgErr.Peek()
	}
	if ext.bgImage.Peek() != nil {
		return "A background image is set. Toggle it off to show the plain workspace."
	}
	if fs, err := os.Stat(a.backgroundImagePath()); err == nil && !fs.IsDir() {
		return "Background image saved."
	}
	return "No background image selected. Choose a PNG, JPEG, WebP, GIF, BMP or SVG."
}

var (
	uiFontFamiliesOnce sync.Once
	uiFontFamiliesList []string
)

// uiFontFamilyNames lists the interface font families IUF can render: the
// bundled IBM Plex Sans first, then the registered and installed system
// families.
func uiFontFamilyNames() []string {
	uiFontFamiliesOnce.Do(func() {
		names := []string{uiFontSansDefault}
		seen := map[string]bool{uiFontSansDefault: true}
		for _, family := range ui.FontFamilies() {
			name := strings.TrimSpace(family.Name)
			if name == "" || seen[name] {
				continue
			}
			seen[name] = true
			names = append(names, name)
		}
		uiFontFamiliesList = names
	})
	return uiFontFamiliesList
}
