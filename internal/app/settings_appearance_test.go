package app

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"maidkit/internal/settings"

	"src.solsynth.dev/islandui/iuf"
	"src.solsynth.dev/islandui/iuf/blueprints/iui"
	"src.solsynth.dev/islandui/iuf/ui"
)

type fakeAppearanceWindow struct {
	opacity float64
	closeFn func(*iuf.CloseEvent)
	hides   int
	shows   int
	focuses int
}

func (f *fakeAppearanceWindow) SetOpacity(v float64) { f.opacity = v }
func (f *fakeAppearanceWindow) OnClose(fn func(*iuf.CloseEvent)) func() {
	f.closeFn = fn
	return func() {}
}
func (f *fakeAppearanceWindow) Hide()  { f.hides++ }
func (f *fakeAppearanceWindow) Show()  { f.shows++ }
func (f *fakeAppearanceWindow) Focus() { f.focuses++ }

func withAppearanceWindow(t *testing.T, w appearanceWindow) {
	t.Helper()
	old := currentAppearanceWindow
	currentAppearanceWindow = func() appearanceWindow { return w }
	t.Cleanup(func() { currentAppearanceWindow = old })
}

func withStubTray(t *testing.T) (*int, *iuf.TrayOptions) {
	t.Helper()
	created := 0
	var opts iuf.TrayOptions
	old := newTray
	newTray = func(o iuf.TrayOptions) (*iuf.Tray, error) {
		created++
		opts = o
		return nil, nil
	}
	t.Cleanup(func() { newTray = old })
	return &created, &opts
}

func appearanceUnlockedApp(t *testing.T, store settings.Store) (*App, *ui.Tester) {
	t.Helper()
	app := New(Options{DataDir: t.TempDir(), Store: store})
	tt := ui.NewTester(app.View, 1200, 800)
	tt.Frame()
	app.gatePassword.Set("pw")
	app.gateConfirm.Set("pw")
	tt.Frame()
	if err := tt.Click("Create vault"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !app.unlocked.Peek() {
		t.Fatalf("vault did not unlock: %q", tt.Texts())
	}
	return app, tt
}

func writeTestPNG(t *testing.T, path string, c color.RGBA) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	for y := range 8 {
		for x := range 8 {
			img.SetRGBA(x, y, c)
		}
	}
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err := png.Encode(file, img); err != nil {
		t.Fatal(err)
	}
}

func pixelAt(img image.Image, x, y int) [4]uint32 {
	r, g, b, a := img.At(x, y).RGBA()
	return [4]uint32{r, g, b, a}
}

func TestAppearanceSettingsApplyToWindowAndTypography(t *testing.T) {
	store := newMemSettings()
	store.values[settings.KeyWindowOpacity] = 0.7
	store.values[settings.KeyUIFontFamily] = "Times New Roman"
	store.values[settings.KeyCloseToTray] = true
	fake := &fakeAppearanceWindow{}
	withAppearanceWindow(t, fake)
	trayCount, trayOpts := withStubTray(t)

	app := New(Options{DataDir: t.TempDir(), Store: store})
	tt := ui.NewTester(app.View, 1200, 800)
	tt.Frame()
	if fake.opacity != 0.7 {
		t.Fatalf("window opacity = %v, want 0.7", fake.opacity)
	}
	if uiFontSans != "Times New Roman" || iui.FontSans != "Times New Roman" {
		t.Fatalf("UI font = %q / %q", uiFontSans, iui.FontSans)
	}
	if *trayCount != 0 {
		t.Fatalf("tray created eagerly: %d", *trayCount)
	}

	// Changing the settings persists them and updates the live window.
	app.setAppearanceFloat(settings.KeyWindowOpacity, "0.55")
	if fake.opacity != 0.55 {
		t.Fatalf("live opacity = %v, want 0.55", fake.opacity)
	}
	app.setAppearanceString(settings.KeyUIFontFamily, "Georgia")
	tt.Frame()
	if uiFontSans != "Georgia" || iui.FontSans != "Georgia" {
		t.Fatalf("updated UI font = %q / %q", uiFontSans, iui.FontSans)
	}
	app.setAppearanceBool(settings.KeyCloseToTray, false)
	reloaded := settings.Load(store).Snapshot()
	if reloaded.WindowOpacity != 0.55 || reloaded.UIFontFamily != "Georgia" || reloaded.CloseToTray {
		t.Fatalf("reloaded settings = opacity %v font %q closeToTray %v",
			reloaded.WindowOpacity, reloaded.UIFontFamily, reloaded.CloseToTray)
	}
	if *trayCount != 0 || trayOpts == nil {
		t.Fatalf("unexpected tray creation: %d", *trayCount)
	}
}

func TestAppearanceUIScaleChangesLayout(t *testing.T) {
	baseStore := newMemSettings()
	base := New(Options{DataDir: t.TempDir(), Store: baseStore})
	baseTT := ui.NewTester(base.View, 1200, 800)
	baseTT.Frame()
	baseRect, ok := baseTT.Find("Create your vault")
	if !ok {
		t.Fatalf("baseline heading missing: %q", baseTT.Texts())
	}

	scaledStore := newMemSettings()
	scaledStore.values[settings.KeyUIScale] = 1.25
	scaled := New(Options{DataDir: t.TempDir(), Store: scaledStore})
	scaledTT := ui.NewTester(scaled.View, 1200, 800)
	scaledTT.Frame()
	scaledRect, ok := scaledTT.Find("Create your vault")
	if !ok {
		t.Fatalf("scaled heading missing: %q", scaledTT.Texts())
	}
	if scaledRect.W <= baseRect.W*1.1 {
		t.Fatalf("UI scale did not zoom content: base %v scaled %v", baseRect, scaledRect)
	}

	// A live change to the setting zooms the current view.
	scaled.setAppearanceFloat(settings.KeyUIScale, "1")
	scaledTT.Frame()
	if rect, ok := scaledTT.Find("Create your vault"); !ok || rect.W >= scaledRect.W {
		t.Fatalf("live UI scale change did not apply: %v %v", rect, ok)
	}
	if got := settings.Load(scaledStore).Snapshot().UIScale; got != 1 {
		t.Fatalf("persisted UI scale = %v", got)
	}
}

func TestCloseToTrayHidesWindowAndCreatesTray(t *testing.T) {
	store := newMemSettings()
	store.values[settings.KeyCloseToTray] = true
	fake := &fakeAppearanceWindow{}
	withAppearanceWindow(t, fake)
	trayCount, trayOpts := withStubTray(t)

	app := New(Options{DataDir: t.TempDir(), Store: store})
	tt := ui.NewTester(app.View, 1000, 700)
	tt.Frame()
	if fake.closeFn == nil {
		t.Fatal("window close handler was not installed")
	}

	event := &iuf.CloseEvent{}
	fake.closeFn(event)
	if !event.DefaultPrevented() {
		t.Fatal("close was not prevented while close-to-tray is on")
	}
	if fake.hides != 1 {
		t.Fatalf("hides = %d, want 1", fake.hides)
	}
	if *trayCount != 1 {
		t.Fatalf("tray creations = %d, want 1", *trayCount)
	}
	if len(trayOpts.Icon) == 0 || trayOpts.Menu == nil || trayOpts.Menu.Items() == nil {
		t.Fatalf("tray options missing icon/menu: %+v", trayOpts)
	}
	if trayOpts.ToolTip != "MaidKit" {
		t.Fatalf("tray tooltip = %q", trayOpts.ToolTip)
	}

	// Quitting always closes the window even when close-to-tray is on.
	quitEvent := &iuf.CloseEvent{Quitting: true}
	fake.closeFn(quitEvent)
	if quitEvent.DefaultPrevented() || fake.hides != 1 {
		t.Fatalf("quit was intercepted: prevented=%v hides=%d", quitEvent.DefaultPrevented(), fake.hides)
	}

	// Turning close-to-tray off lets a normal close through.
	app.setAppearanceBool(settings.KeyCloseToTray, false)
	normal := &iuf.CloseEvent{}
	fake.closeFn(normal)
	if normal.DefaultPrevented() || fake.hides != 1 {
		t.Fatal("close was intercepted after disabling close-to-tray")
	}
	if *trayCount != 1 {
		t.Fatalf("tray recreated: %d", *trayCount)
	}
}

func TestBackgroundImageAppliesAndPersists(t *testing.T) {
	app, tt := appearanceUnlockedApp(t, newMemSettings())
	tt.Advance(200 * time.Millisecond)
	tt.Frame()
	before := tt.Image()

	source := filepath.Join(t.TempDir(), "background.png")
	writeTestPNG(t, source, color.RGBA{R: 255, G: 0, B: 255, A: 255})

	if err := app.setBackgroundImageFromPath(source); err != nil {
		t.Fatalf("set background: %v", err)
	}
	if !app.prefs.Snapshot().BackgroundImageEnabled {
		t.Fatal("background image was not enabled")
	}
	copied, err := os.ReadFile(app.backgroundImagePath())
	if err != nil || len(copied) == 0 {
		t.Fatalf("background image not copied to data dir: %v", err)
	}
	if reloaded := settings.Load(app.opts.Store).Snapshot(); !reloaded.BackgroundImageEnabled {
		t.Fatal("background enabled preference not persisted")
	}
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	tt.Frame()
	after := tt.Image()
	if pixelAt(before, 600, 20) == pixelAt(after, 600, 20) {
		t.Fatalf("background image did not change the rendered surface: %v", pixelAt(after, 600, 20))
	}

	// Turning the switch off restores the plain workspace.
	app.setAppearanceBool(settings.KeyBackgroundImageEnabled, false)
	tt.Advance(300 * time.Millisecond)
	tt.Frame()
	tt.Frame()
	disabled := tt.Image()
	if pixelAt(before, 600, 20) != pixelAt(disabled, 600, 20) {
		t.Fatalf("background image still visible when disabled: before=%v disabled=%v",
			pixelAt(before, 600, 20), pixelAt(disabled, 600, 20))
	}

	app.openAuxPage("settings")
	tt.Frame()
	if !tt.HasText("A background image is set") {
		t.Fatalf("background status not shown: %q", tt.Texts())
	}

	// Clearing removes the stored file.
	app.clearBackgroundImage()
	if _, err := os.Stat(app.backgroundImagePath()); !os.IsNotExist(err) {
		t.Fatalf("background file still present: %v", err)
	}
	if app.settingsExtras().bgImage.Peek() != nil {
		t.Fatal("background image signal not cleared")
	}
}

func TestBackgroundImageRejectsInvalidFiles(t *testing.T) {
	app := New(Options{DataDir: t.TempDir(), Store: newMemSettings()})
	tt := ui.NewTester(app.View, 800, 600)
	tt.Frame()
	bad := filepath.Join(t.TempDir(), "not-an-image.png")
	if err := os.WriteFile(bad, []byte("not an image"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := app.setBackgroundImageFromPath(bad); err == nil {
		t.Fatal("invalid image was accepted")
	}
	if _, err := os.Stat(app.backgroundImagePath()); !os.IsNotExist(err) {
		t.Fatalf("invalid image copied to data dir: %v", err)
	}
}

func TestSettingsAppearanceRendersNewControls(t *testing.T) {
	app, tt := appearanceUnlockedApp(t, newMemSettings())
	app.openAuxPage("settings")
	tt.Frame()
	for _, want := range []string{"Background image", "Background image file", "Choose image", "Window opacity", "Close to tray", "UI font family"} {
		if !tt.HasText(want) {
			t.Fatalf("appearance settings missing %q: %q", want, tt.Texts())
		}
	}
	_ = app
}
