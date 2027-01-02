package app

import (
	"context"
	"slices"
	"sync"
	"sync/atomic"

	"maidkit/internal/settings"
	"maidkit/internal/update"

	"src.solsynth.dev/islandui/iuf"
	"src.solsynth.dev/islandui/iuf/ui"
)

// personalityAgent is one agent discovered from a PersonalityCore service.
type personalityAgent struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
}

// updateInstallPhase tracks one background update install.
type updateInstallPhase string

const (
	updateInstallIdle        updateInstallPhase = ""
	updateInstallDownloading updateInstallPhase = "downloading"
	updateInstallReady       updateInstallPhase = "ready"
	updateInstallInstalling  updateInstallPhase = "installing"
	updateInstallDone        updateInstallPhase = "done"
	updateInstallFailed      updateInstallPhase = "failed"
	updateInstallCancelled   updateInstallPhase = "cancelled"
)

// updateState is the settings/update UI state kept per App.
type updateState struct {
	open     *ui.Signal[bool]
	release  *ui.Signal[*update.Release]
	channels *ui.Signal[[]update.Channel]

	checking *ui.Signal[bool]
	status   *ui.Signal[string] // "", "update", "latest", "error"
	message  *ui.Signal[string]

	channelsLoading bool
	channelsLoaded  bool
	latestKey       string

	installPhase    *ui.Signal[string]
	installReceived *ui.Signal[int64]
	installTotal    *ui.Signal[int64]
	installError    *ui.Signal[string]
	installMsg      *ui.Signal[string]
	installCancel   context.CancelFunc
	installArtifact update.Artifact
	installFile     string
	buildingFile    bool
	installing      bool
}

// terminalThemeEditor holds the draft a terminal theme dialog edits.
type terminalThemeEditor struct {
	open   *ui.Signal[bool]
	key    string
	draft  *ui.Signal[settings.TerminalColorScheme]
	preset *ui.Signal[string]
	err    *ui.Signal[string]
	fields map[string]*ui.Signal[string]
}

// personalityState caches agents discovered from PersonalityCore.
type personalityState struct {
	agents  *ui.Signal[[]personalityAgent]
	loading *ui.Signal[bool]
	err     *ui.Signal[string]
	loaded  bool
}

// settingsExtras holds the per-App state the settings, appearance, terminal
// theme and update surfaces need. The App struct is shared with other
// features, so this state lives beside it keyed by the App pointer instead of
// widening App with fields only these pages use.
type settingsExtras struct {
	// Appearance.
	bgImage      *ui.Signal[ui.ImageSource]
	bgEnabled    *ui.Signal[bool]
	bgErr        *ui.Signal[string]
	bgLoading    bool
	bgTried      bool
	lastZoom     float32
	lastOpacity  float64
	window       appearanceWindow
	windowOnline bool
	backdropOn   bool
	dialogsOn    bool
	tray         *iuf.Tray
	trayCreated  bool

	update      updateState
	themeEdit   terminalThemeEditor
	personality personalityState

	// uiReady reports that the window's view has been built, so background
	// work may post onto the UI loop. Work that finishes earlier waits in
	// pending until applyLook flushes it on the main thread.
	uiReady   atomic.Bool
	pendingMu sync.Mutex
	pending   []func()
}

// deliverUI runs fn on the UI thread: immediately through the view's post
// queue once the view exists, or during the view's first applyLook before it
// does. Signal writes from background workers always go through here so they
// never touch a signal from an arbitrary goroutine.
func (a *App) deliverUI(fn func()) {
	ext := a.settingsExtras()
	if ext.uiReady.Load() {
		a.uiCtx.Post(fn)
		return
	}
	ext.pendingMu.Lock()
	if ext.uiReady.Load() {
		ext.pendingMu.Unlock()
		a.uiCtx.Post(fn)
		return
	}
	ext.pending = append(ext.pending, fn)
	ext.pendingMu.Unlock()
}

func (a *App) markUIReady() {
	ext := a.settingsExtras()
	ext.pendingMu.Lock()
	ext.uiReady.Store(true)
	pending := ext.pending
	ext.pending = nil
	ext.pendingMu.Unlock()
	for _, fn := range pending {
		fn()
	}
}

var settingsExtrasRegistry = struct {
	sync.Mutex
	byApp map[*App]*settingsExtras
}{byApp: map[*App]*settingsExtras{}}

// settingsExtras returns the state attached to a, creating it on first use.
func (a *App) settingsExtras() *settingsExtras {
	settingsExtrasRegistry.Lock()
	defer settingsExtrasRegistry.Unlock()
	if ext, ok := settingsExtrasRegistry.byApp[a]; ok {
		return ext
	}
	ext := newSettingsExtras(a)
	settingsExtrasRegistry.byApp[a] = ext
	return ext
}

func newSettingsExtras(a *App) *settingsExtras {
	cfg := a.prefs.Snapshot()
	return &settingsExtras{
		bgImage:     ui.NewSignal[ui.ImageSource](nil),
		bgEnabled:   ui.NewSignal(cfg.BackgroundImageEnabled),
		bgErr:       ui.NewSignal(""),
		lastOpacity: -1,
		update: updateState{
			open:            ui.NewSignal(false),
			release:         ui.NewSignal[*update.Release](nil),
			channels:        ui.NewSignalFunc[[]update.Channel](nil, slices.Equal),
			checking:        ui.NewSignal(false),
			status:          ui.NewSignal(""),
			message:         ui.NewSignal(""),
			installPhase:    ui.NewSignal(""),
			installReceived: ui.NewSignal(int64(0)),
			installTotal:    ui.NewSignal(int64(0)),
			installError:    ui.NewSignal(""),
			installMsg:      ui.NewSignal(""),
		},
		themeEdit: terminalThemeEditor{
			open:   ui.NewSignal(false),
			draft:  ui.NewSignal(settings.TerminalColorScheme{}),
			preset: ui.NewSignal(""),
			err:    ui.NewSignal(""),
			fields: map[string]*ui.Signal[string]{},
		},
		personality: personalityState{
			agents:  ui.NewSignalFunc[[]personalityAgent](nil, slices.Equal),
			loading: ui.NewSignal(false),
			err:     ui.NewSignal(""),
		},
	}
}
