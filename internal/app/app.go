// Package app is MaidKit's native UI built on IUF and the IslandUI
// blueprint. It owns the window shell, vault gate, server dashboard, terminal
// workspace, history and settings pages.
package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"maidkit/assets"
	"maidkit/internal/agent"
	"maidkit/internal/cloud"
	"maidkit/internal/importx"
	"maidkit/internal/model"
	"maidkit/internal/serial"
	"maidkit/internal/settings"
	"maidkit/internal/store"
	"maidkit/internal/vault"

	"src.solsynth.dev/islandui/iuf"
	"src.solsynth.dev/islandui/iuf/blueprints/iui"
	"src.solsynth.dev/islandui/iuf/plugins/biometrics"
	"src.solsynth.dev/islandui/iuf/ui"
)

// Options configure an App.
type Options struct {
	// DataDir holds MaidKit's data: the vaults folder and any backup cache.
	DataDir string
	// Store persists settings; nil uses the IUF preferences plugin.
	Store settings.Store
	// Now is the clock (tests inject one).
	Now func() time.Time
	// Secrets overrides the system credential store (tests inject one).
	Secrets cloud.SecretStore
	// SolarpassAPI overrides the Solarpass API base URL (tests inject one).
	SolarpassAPI string
	// MetoerAPI overrides the Metoer API base URL (tests inject one).
	MetoerAPI string
	// CloudHTTP overrides the HTTP client used by cloud requests (tests).
	CloudHTTP *http.Client
	// PersonalityAPI overrides the PersonalityCore API base URL (tests).
	PersonalityAPI string
	// Tailscale opens the embedded Tailscale service; nil uses tsnet
	// (tests inject an in-memory fake).
	Tailscale func() (TailscaleService, error)
	// BiometricsAvailable and BiometricsAuth override IUF's biometrics plugin
	// in tests.
	BiometricsAvailable func(context.Context) (biometrics.Kind, error)
	BiometricsAuth      func(context.Context, string) error
}

// App is the window's model: vault session, data lists, navigation and UI
// state. Signals are written on the main thread; background work posts back
// with post.
type App struct {
	opts  Options
	ctx   context.Context
	files vault.FileStore

	prefs *settings.Manager
	now   func() time.Time

	vault         *vault.Vault
	store         *store.Store
	vaultPath     string // canonical runtime path
	exporter      *importx.Exporter
	importer      *importx.Service
	backup        *importx.BackupService
	pendingImport string // source path of a just-imported vault

	// Navigation and shell.
	uiCtx           *ui.Context
	page            *ui.Signal[string]
	dark            *ui.Signal[bool]
	themeVersion    *ui.Signal[int]
	settingsVersion *ui.Signal[int]
	colors          appColors

	// Vault gate state.
	hasVault           *ui.Signal[bool]
	unlocked           *ui.Signal[bool]
	vaultLabel         *ui.Signal[string]
	gatePassword       *ui.Signal[string]
	gateName           *ui.Signal[string]
	gateConfirm        *ui.Signal[string]
	gateError          *ui.Signal[string]
	biometricKind      *ui.Signal[biometrics.Kind]
	biometricAvailable *ui.Signal[bool]
	biometricEnabled   *ui.Signal[bool]
	biometricBusy      *ui.Signal[bool]

	// Data lists.
	servers     *ui.Signal[[]model.Server]
	credentials *ui.Signal[[]model.Credential]
	history     *ui.Signal[[]model.HistoryEntry]
	commands    *ui.Signal[[]store.CommandEntry]
	imports     *ui.Signal[[]vault.ImportRecord]
	snippets    *ui.Signal[[]model.Snippet]
	notices     *ui.Signal[[]iui.Notice]
	noticeSeq   int

	// Local MCP server lifecycle and settings-page state.
	localMCP *localMCP

	// Agent workspace data and state.
	agentProviders  *ui.Signal[[]model.AgentProvider]
	agentSkills     *ui.Signal[[]model.AgentSkill]
	agentMCPServers *ui.Signal[[]model.MCPServer]
	agent           *agentState
	agentClient     *agent.Client

	// File manager workspace state and cached SFTP connections.
	fileManager *filesState

	// serialOpener opens a serial device for a terminal; tests inject a pipe.
	serialOpener func(model.SerialConfig) (io.ReadWriteCloser, error)

	// Cloud / running tasks overlay triggers.
	tasksOpen *ui.Signal[bool]

	// authChallenge holds a pending keyboard-interactive SSH prompt.
	authChallenge *authChallengeState

	// Settings control signals, lazily created.
	boolSigs   map[string]*ui.Signal[bool]
	stringSigs map[string]*ui.Signal[string]
	intSigs    map[string]*ui.Signal[string]
	floatSigs  map[string]*ui.Signal[string]
	themeSigs  map[string]*ui.Signal[string]

	// Page-local UI state.
	serverQuery  *ui.Signal[string]
	historyTab   *ui.Signal[string]
	settingsTab  *ui.Signal[string]
	vaultTab     *ui.Signal[string]
	auxTabs      *ui.Signal[[]string]
	actionsOpen  *ui.Signal[bool]
	searchOpen   *ui.Signal[bool]
	selectedTags *ui.Signal[[]string]
	arranging    *ui.Signal[bool]
	restoreOffer *ui.Signal[int64]

	// Dialogs.
	serverFormOpen *ui.Signal[bool]
	serverForm     *ui.Signal[*serverForm]
	confirmOpen    *ui.Signal[bool]
	confirmServer  *ui.Signal[*model.Server]
	confirmTitle   *ui.Signal[string]
	confirmBody    *ui.Signal[string]
	confirmAction  *ui.Signal[func()]
	confirmLabel   *ui.Signal[string]
	confirmTone    *ui.Signal[iui.Tone]

	createVaultOpen    *ui.Signal[bool]
	createVaultName    *ui.Signal[string]
	createVaultPass    *ui.Signal[string]
	createVaultConfirm *ui.Signal[string]
	createVaultError   *ui.Signal[string]

	changePassOpen    *ui.Signal[bool]
	changePassNew     *ui.Signal[string]
	changePassConfirm *ui.Signal[string]
	changePassError   *ui.Signal[string]

	importOpen  *ui.Signal[bool]
	importState *ui.Signal[*importDialogState]

	exportOpen  *ui.Signal[bool]
	exportState *ui.Signal[*exportDialogState]

	backupOpen  *ui.Signal[bool]
	backupState *ui.Signal[*backupDialogState]

	snippetFormOpen    *ui.Signal[bool]
	snippetForm        *ui.Signal[*snippetForm]
	credentialFormOpen *ui.Signal[bool]
	credentialForm     *ui.Signal[*credentialForm]

	// Terminal workspace.
	sessions      *ui.Signal[[]*session]
	activeSession *ui.Signal[string]
	sessionSeq    int

	// Pane/tab workspace model. Tabs own their pane layout; the legacy
	// session/detail/aux signals above stay synchronized for existing pages.
	workspaceTabs       *ui.Signal[[]*workspaceTab]
	workspaceSelected   *ui.Signal[string]
	paneLaunchers       map[string]*paneLauncherState
	paneTarget          *paneRef
	sidebar             *workspaceSidebarState
	pageGuard           bool
	assetsTabs          map[*workspaceContent]*ui.Signal[string]
	tmuxBindings        map[string]*tmuxBinding
	tmuxTransportOpener func(context.Context, model.Server, string) (io.ReadWriteCloser, func(), error)

	// Server detail workspace tabs.
	detailTabs         *ui.Signal[[]int64]
	activeDetailServer *ui.Signal[int64]
	detailTab          map[int64]*ui.Signal[string]
	detailStates       map[int64]*serverDetailState

	// Server card metrics connections.
	metrics map[int64]*serverMetric

	// Solarpass session, MaidCafe Cloud console, Metoer feed and cloud sync.
	cloud    *cloudState
	vaultUI  *vaultUIState
	focusOff func()

	// Embedded Tailscale node lifecycle, settings state and SSH transport.
	tailscale *tailscaleState
}

// New constructs the app and boots its vault if one is remembered.
func New(opts Options) *App {
	assets.RegisterFonts()
	if opts.DataDir == "" {
		opts.DataDir = defaultDataDir()
	}
	if opts.Store == nil {
		opts.Store = preferencesStore{}
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	vaultDir := filepath.Join(opts.DataDir, "vaults")
	_ = os.MkdirAll(vaultDir, 0o700)
	a := &App{
		opts:  opts,
		ctx:   context.Background(),
		files: vault.FileStore{ManagedDir: vaultDir},
		prefs: settings.Load(opts.Store),
		now:   opts.Now,

		page:            ui.NewSignal("dashboard"),
		dark:            ui.NewSignal(false),
		themeVersion:    ui.NewSignal(0),
		settingsVersion: ui.NewSignal(0),

		hasVault:           ui.NewSignal(false),
		unlocked:           ui.NewSignal(false),
		vaultLabel:         ui.NewSignal(""),
		gatePassword:       ui.NewSignal(""),
		gateName:           ui.NewSignal("Primary Vault"),
		gateConfirm:        ui.NewSignal(""),
		gateError:          ui.NewSignal(""),
		biometricKind:      ui.NewSignal(biometrics.None),
		biometricAvailable: ui.NewSignal(false),
		biometricEnabled:   ui.NewSignal(false),
		biometricBusy:      ui.NewSignal(false),

		servers:     ui.NewSignalFunc[[]model.Server](nil, nil),
		credentials: ui.NewSignalFunc[[]model.Credential](nil, nil),
		history:     ui.NewSignalFunc[[]model.HistoryEntry](nil, nil),
		commands:    ui.NewSignalFunc[[]store.CommandEntry](nil, nil),
		imports:     ui.NewSignalFunc[[]vault.ImportRecord](nil, nil),
		snippets:    ui.NewSignalFunc[[]model.Snippet](nil, nil),
		notices:     ui.NewSignalFunc[[]iui.Notice](nil, slices.Equal),

		tasksOpen: ui.NewSignal(false),
		sidebar:   newWorkspaceSidebarState(),

		agentProviders:  ui.NewSignalFunc[[]model.AgentProvider](nil, nil),
		agentSkills:     ui.NewSignalFunc[[]model.AgentSkill](nil, nil),
		agentMCPServers: ui.NewSignalFunc[[]model.MCPServer](nil, nil),
		agentClient:     agent.NewClient(),

		boolSigs:   map[string]*ui.Signal[bool]{},
		stringSigs: map[string]*ui.Signal[string]{},
		intSigs:    map[string]*ui.Signal[string]{},
		floatSigs:  map[string]*ui.Signal[string]{},
		themeSigs:  map[string]*ui.Signal[string]{},

		serverQuery:  ui.NewSignal(""),
		historyTab:   ui.NewSignal("activity"),
		settingsTab:  ui.NewSignal("appearance"),
		vaultTab:     ui.NewSignal("vault"),
		auxTabs:      ui.NewSignalFunc[[]string](nil, slices.Equal),
		actionsOpen:  ui.NewSignal(false),
		searchOpen:   ui.NewSignal(false),
		selectedTags: ui.NewSignalFunc[[]string](nil, slices.Equal),
		arranging:    ui.NewSignal(false),
		restoreOffer: ui.NewSignal(int64(0)),

		serverFormOpen: ui.NewSignal(false),
		serverForm:     ui.NewSignal[*serverForm](nil),
		confirmOpen:    ui.NewSignal(false),
		confirmServer:  ui.NewSignal[*model.Server](nil),
		confirmTitle:   ui.NewSignal(""),
		confirmBody:    ui.NewSignal(""),
		confirmAction:  ui.NewSignalFunc[func()](nil, nil),
		confirmLabel:   ui.NewSignal("Delete"),
		confirmTone:    ui.NewSignal(iui.ToneDanger),

		createVaultOpen:    ui.NewSignal(false),
		createVaultName:    ui.NewSignal("New Vault"),
		createVaultPass:    ui.NewSignal(""),
		createVaultConfirm: ui.NewSignal(""),
		createVaultError:   ui.NewSignal(""),

		changePassOpen:    ui.NewSignal(false),
		changePassNew:     ui.NewSignal(""),
		changePassConfirm: ui.NewSignal(""),
		changePassError:   ui.NewSignal(""),

		importOpen:  ui.NewSignal(false),
		importState: ui.NewSignal[*importDialogState](nil),
		exportOpen:  ui.NewSignal(false),
		exportState: ui.NewSignal[*exportDialogState](nil),
		backupOpen:  ui.NewSignal(false),
		backupState: ui.NewSignal[*backupDialogState](nil),

		snippetFormOpen:    ui.NewSignal(false),
		snippetForm:        ui.NewSignal[*snippetForm](nil),
		credentialFormOpen: ui.NewSignal(false),
		credentialForm:     ui.NewSignal[*credentialForm](nil),

		sessions:      ui.NewSignalFunc[[]*session](nil, sessionsEqual),
		activeSession: ui.NewSignal(""),

		workspaceTabs:     ui.NewSignalFunc[[]*workspaceTab]([]*workspaceTab{newWorkspaceTab("dashboard", "main", &workspaceContent{Kind: contentDashboard})}, workspaceTabsEqual),
		workspaceSelected: ui.NewSignal("dashboard"),
		paneLaunchers:     map[string]*paneLauncherState{},
		assetsTabs:        map[*workspaceContent]*ui.Signal[string]{},

		detailTabs:         ui.NewSignalFunc[[]int64](nil, slices.Equal),
		activeDetailServer: ui.NewSignal(int64(0)),
		detailTab:          map[int64]*ui.Signal[string]{},
		detailStates:       map[int64]*serverDetailState{},

		metrics: map[int64]*serverMetric{},
	}
	a.localMCP = newLocalMCP(a)
	a.agent = newAgentState(a)
	a.fileManager = newFilesState(a)
	a.cloud = newCloudState(a, opts)
	a.vaultUI = a.cloud.vaultUI
	a.focusOff = iuf.App.OnDidBecomeActive(func() {
		if a.cloud != nil {
			a.cloud.onAppFocus()
		}
	})
	a.authChallenge = newAuthChallengeState()
	a.tailscale = newTailscaleState(a, opts)
	a.serialOpener = func(cfg model.SerialConfig) (io.ReadWriteCloser, error) {
		return serial.Open(cfg)
	}
	// Start in the saved theme mode.
	if a.prefs.Snapshot().ThemeMode == settings.ThemeDark {
		a.dark.Set(true)
	}
	a.bootVault()
	a.CheckForUpdatesOnStartup()
	return a
}

func defaultDataDir() string {
	if dir, err := os.UserConfigDir(); err == nil {
		return filepath.Join(dir, "MaidKit")
	}
	return filepath.Join(os.TempDir(), "MaidKit")
}

// preferencesStore adapts IUF's preferences plugin to settings.Store. It is
// set by main so tests without an IUF runtime use their own store.
type preferencesStore struct{}

// bootVault opens the remembered active vault (or the only managed vault)
// without unlocking it, and tries an empty password.
func (a *App) bootVault() {
	persisted := a.prefs.Snapshot().ActiveVaultFile
	path := a.files.ResolvePersistedPath(persisted)
	if path == "" {
		if managed, err := a.files.ListManaged(); err == nil && len(managed) > 0 {
			// Prefer the first known vault from the saved list that exists.
			for _, ref := range a.prefs.Snapshot().VaultFiles {
				if resolved := a.files.ResolvePersistedPath(ref); resolved != "" {
					path = resolved
					break
				}
			}
			if path == "" {
				path = managed[0]
			}
		}
	}
	if path == "" {
		return
	}
	if err := a.openVault(path, true); err != nil {
		a.gateError.Set(err.Error())
	}
}

// openVault opens path, marks it active, and optionally tries a blank password.
func (a *App) openVault(path string, tryBlank bool) error {
	if a.vault != nil {
		a.resetAgent()
		a.resetFiles()
		a.authChallengeCancel()
		a.closeAllSessions()
		a.resetWorkspace()
		a.closeAllMetrics()
		if a.tailscale != nil {
			a.tailscale.onLock()
		}
		_ = a.vault.Close()
		a.vault = nil
	}
	v, err := vault.Open(a.ctx, path)
	if err != nil {
		return fmt.Errorf("open vault: %w", err)
	}
	exists, err := v.HasVault(a.ctx)
	if err != nil {
		v.Close()
		return err
	}
	if !exists {
		v.Close()
		return vault.ErrNoVault
	}
	a.vault = v
	a.store = store.New(v)
	a.exporter = &importx.Exporter{Store: a.store}
	a.importer = &importx.Service{Store: a.store}
	a.backup = &importx.BackupService{Store: a.store}
	a.vaultPath = path
	a.hasVault.Set(true)
	a.unlocked.Set(false)
	if a.vaultUI != nil {
		a.vaultUI.pendingCloud.Set(false)
		a.vaultUI.pendingBusy.Set(false)
	}
	a.localMCP.refresh()
	a.updateVaultLabel()
	a.rememberVaultPath(path)
	a.refreshBiometricState()
	if tryBlank {
		if err := a.vault.Unlock(a.ctx, ""); err == nil {
			a.afterUnlock()
			return nil
		}
	}
	return nil
}

// validateVaultFile checks that path opens and holds a vault before the
// current vault is replaced.
func (a *App) validateVaultFile(path string) error {
	v, err := vault.Open(a.ctx, path)
	if err != nil {
		return err
	}
	defer v.Close()
	ok, err := v.HasVault(a.ctx)
	if err != nil {
		return err
	}
	if !ok {
		return vault.ErrNoVault
	}
	return nil
}

func (a *App) rememberVaultPath(path string) {
	persisted := a.files.PersistedPath(path)
	settingsPath := persisted
	_ = a.prefs.SetString(settings.KeyActiveVaultFile, settingsPath)
	files := a.prefs.Snapshot().VaultFiles
	found := false
	for _, f := range files {
		if f == persisted {
			found = true
			break
		}
	}
	if !found {
		files = append(files, persisted)
		_ = a.prefs.SetVaultFiles(files)
	}
}

func (a *App) updateVaultLabel() {
	if a.vaultPath == "" {
		a.vaultLabel.Set("")
		return
	}
	persisted := a.files.PersistedPath(a.vaultPath)
	labels := a.prefs.Snapshot().VaultLabels
	if label := labels[persisted]; label != "" {
		a.vaultLabel.Set(label)
		return
	}
	base := filepath.Base(a.vaultPath)
	a.vaultLabel.Set(strings.TrimSuffix(base, ".maidkit"))
}

// afterUnlock runs on the main thread after a password unlock succeeds.
func (a *App) afterUnlock() {
	a.hasVault.Set(true)
	a.unlocked.Set(true)
	a.gateError.Set("")
	a.gatePassword.Set("")
	a.refreshData()
	a.localMCP.refresh()
	if a.prefs.Snapshot().RestoreWorkspaceOnStartup {
		a.restoreWorkspace()
	} else if a.prefs.Snapshot().ConnectOnStartup {
		a.reconnectPreviouslyConnected(a.servers.Peek())
	}
	a.startDirectMaidCafePolls(a.servers.Peek())
	if a.cloud != nil {
		a.cloud.onUnlock()
	}
	if a.tailscale != nil {
		a.tailscale.onUnlock()
	}
	if source := a.pendingImport; source != "" {
		a.pendingImport = ""
		servers, _ := a.store.ListServers(a.ctx)
		_, _ = a.store.AddHistory(a.ctx, model.HistoryEntry{
			Kind: model.HistoryImport, Title: "Imported vault",
			Detail:  fmt.Sprintf("Opened %s with %d server%s", filepath.Base(source), len(servers), plural(len(servers))),
			Success: true,
		})
		creds, _ := a.store.ListCredentials(a.ctx)
		_, _ = a.store.Vault().RecordImport(a.ctx, vault.ImportRecord{
			Source:             filepath.Base(source),
			Format:             "vault",
			Summary:            fmt.Sprintf("Imported vault with %d servers", len(servers)),
			ImportedServers:    len(servers),
			ImportedCredential: len(creds),
		})
		a.refreshData()
	}
	a.refreshRestoreOffer()
}

// Unlock tries the gate password.
func (a *App) Unlock() {
	password := a.gatePassword.Peek()
	if a.vault == nil {
		if a.hasVault.Peek() {
			a.gateError.Set("The vault file is no longer open. Reopen it from Vaults.")
		} else {
			a.CreateVaultFromGate()
		}
		return
	}
	if err := a.vault.Unlock(a.ctx, password); err != nil {
		if errors.Is(err, vault.ErrWrongPassphrase) {
			a.gateError.Set("Incorrect password.")
		} else {
			a.gateError.Set(err.Error())
		}
		return
	}
	a.afterUnlock()
}

// CreateVaultFromGate creates the first (or another) vault from the gate form.
func (a *App) CreateVaultFromGate() {
	name := strings.TrimSpace(a.gateName.Peek())
	password := a.gatePassword.Peek()
	if name == "" {
		a.gateError.Set("Enter a vault name.")
		return
	}
	if password == "" {
		a.gateError.Set("Enter a password. A vault without a password cannot protect your keys.")
		return
	}
	if confirm := a.gateConfirm.Peek(); confirm != password {
		a.gateError.Set("The passwords do not match.")
		return
	}
	if err := a.createVault(name, password); err != nil {
		a.gateError.Set(err.Error())
		return
	}
	a.notify(iui.ToneSuccess, "Vault \""+name+"\" created")
}

func (a *App) createVault(name, password string) error {
	path, err := a.files.CreatePath(a.ctx, name, "")
	if err != nil {
		return err
	}
	v, err := vault.Create(a.ctx, path, password)
	if err != nil {
		return err
	}
	_ = v.Close()
	if err := a.openVault(path, false); err != nil {
		return err
	}
	if err := a.vault.Unlock(a.ctx, password); err != nil {
		return err
	}
	_, _ = a.store.AddHistory(a.ctx, model.HistoryEntry{
		Kind: model.HistoryVault, Title: "Created vault", Detail: name, Success: true,
	})
	labels := a.prefs.Snapshot().VaultLabels
	if labels == nil {
		labels = map[string]string{}
	}
	labels[a.files.PersistedPath(path)] = name
	_ = a.prefs.SetVaultLabels(labels)
	_ = a.prefs.SetString(settings.KeyActiveVaultFile, a.files.PersistedPath(path))
	a.updateVaultLabel()
	a.afterUnlock()
	return nil
}

// Lock closes sessions and forgets the vault data key.
func (a *App) Lock() {
	if a.cloud != nil {
		a.cloud.onLock()
	}
	if a.tailscale != nil {
		a.tailscale.onLock()
	}
	a.resetAgent()
	a.resetFiles()
	a.authChallengeCancel()
	a.closeAllSessions()
	a.resetWorkspace()
	a.closeAllMetrics()
	if a.vault != nil {
		a.vault.Lock()
	}
	a.unlocked.Set(false)
	a.localMCP.refresh()
	a.serverFormOpen.Set(false)
	a.importOpen.Set(false)
	a.exportOpen.Set(false)
	a.backupOpen.Set(false)
	a.actionsOpen.Set(false)
	a.gatePassword.Set("")
	a.gateError.Set("")
	a.page.Set("dashboard")
	a.auxTabs.Set(nil)
	a.detailTabs.Set(nil)
	a.activeDetailServer.Set(0)
	a.restoreOffer.Set(0)
	a.clearData()
}

func (a *App) clearData() {
	a.servers.Set(nil)
	a.credentials.Set(nil)
	a.history.Set(nil)
	a.commands.Set(nil)
	a.imports.Set(nil)
	a.snippets.Set(nil)
}

// refreshData reloads every list from the unlocked vault.
func (a *App) refreshData() {
	if a.store == nil {
		return
	}
	servers, err := a.store.ListServers(a.ctx)
	if err != nil {
		a.notify(iui.ToneDanger, "Could not load servers: "+err.Error())
		return
	}
	creds, _ := a.store.ListCredentials(a.ctx)
	history, _ := a.store.ListHistory(a.ctx, "", 200)
	commands, _ := a.store.ListCommands(a.ctx, nil, 200)
	imports, _ := a.store.Vault().ImportHistory(a.ctx)
	snippets, _ := a.store.ListSnippets(a.ctx)
	a.servers.Set(servers)
	a.credentials.Set(creds)
	a.history.Set(history)
	a.commands.Set(commands)
	a.imports.Set(imports)
	a.snippets.Set(snippets)
	a.syncFilesServers()
	a.refreshAgent()
	a.refreshRestoreOffer()
}

// post runs fn on the main thread, or directly when no window context exists.
func (a *App) post(fn func()) {
	if a.uiCtx != nil {
		a.uiCtx.Post(fn)
		return
	}
	fn()
}

// notify pushes a status notice.
func (a *App) notify(tone iui.Tone, message string) {
	a.post(func() {
		a.noticeSeq++
		next := append(slices.Clone(a.notices.Peek()), iui.Notice{
			ID: fmt.Sprintf("notice-%d", a.noticeSeq), Message: message, Tone: tone,
		})
		if len(next) > 3 {
			next = next[len(next)-3:]
		}
		a.notices.Set(next)
	})
}

func (a *App) dismissNotice(id string) {
	items := a.notices.Peek()
	out := make([]iui.Notice, 0, len(items))
	for _, it := range items {
		if it.ID != id {
			out = append(out, it)
		}
	}
	a.notices.Set(out)
}

// --- settings signal helpers ---

func (a *App) boolSignal(key string) *ui.Signal[bool] {
	if s, ok := a.boolSigs[key]; ok {
		return s
	}
	s := ui.NewSignal(a.prefs.BoolValue(key))
	a.boolSigs[key] = s
	return s
}

func (a *App) stringSignal(key string) *ui.Signal[string] {
	if s, ok := a.stringSigs[key]; ok {
		return s
	}
	s := ui.NewSignal(a.prefs.StringValue(key))
	a.stringSigs[key] = s
	return s
}

func (a *App) intSignal(key string) *ui.Signal[string] {
	if s, ok := a.intSigs[key]; ok {
		return s
	}
	s := ui.NewSignal(fmt.Sprint(a.prefs.IntValue(key)))
	a.intSigs[key] = s
	return s
}

func (a *App) floatSignal(key string) *ui.Signal[string] {
	if s, ok := a.floatSigs[key]; ok {
		return s
	}
	s := ui.NewSignal(trimFloat(a.prefs.FloatValue(key)))
	a.floatSigs[key] = s
	return s
}

func (a *App) themeSignal(key string) *ui.Signal[string] {
	if s, ok := a.themeSigs[key]; ok {
		return s
	}
	s := ui.NewSignal(a.prefs.ThemeScheme(key).ID)
	a.themeSigs[key] = s
	return s
}

func trimFloat(v float64) string {
	s := fmt.Sprintf("%.2f", v)
	s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	if s == "" {
		return "0"
	}
	return s
}

func (a *App) settingChanged() {
	a.settingsVersion.Set(a.settingsVersion.Peek() + 1)
}

func (a *App) setBoolSetting(key string, value bool) {
	if err := a.prefs.SetBoolean(key, value); err != nil {
		a.notify(iui.ToneDanger, err.Error())
	}
	if s, ok := a.boolSigs[key]; ok && s.Peek() != value {
		s.Set(value)
	}
	if key == settings.KeyServerMetricsEnabled && !value {
		a.closeAllMetrics()
	}
	if isTerminalSetting(key) {
		a.post(func() {
			for _, sess := range a.sessions.Peek() {
				a.applyTerminalTheme(sess)
			}
		})
	}
	a.localMCP.settingChanged(key)
	a.settingChanged()
}

func isTerminalSetting(key string) bool {
	switch key {
	case settings.KeySelectToCopy, settings.KeyKeywordHighlight, settings.KeyShiftInsertPaste,
		settings.KeyShortcutMode, settings.KeyTerminalFontFamily, settings.KeyTerminalLightTheme,
		settings.KeyTerminalDarkTheme, settings.KeySudoAutofill, settings.KeyCursorAnimation:
		return true
	}
	return false
}

func (a *App) setStringSetting(key, value string) {
	if err := a.prefs.SetString(key, value); err != nil {
		a.notify(iui.ToneDanger, err.Error())
	}
	if key == settings.KeyThemeMode {
		a.applyThemeMode(value)
	}
	a.settingChanged()
}

func (a *App) setIntSetting(key, raw string) {
	var n int
	if _, err := fmt.Sscanf(raw, "%d", &n); err != nil {
		return
	}
	if err := a.prefs.SetInt(key, n); err != nil {
		a.notify(iui.ToneDanger, err.Error())
	}
	a.localMCP.settingChanged(key)
	a.settingChanged()
}

func (a *App) setFloatSetting(key, raw string) {
	var f float64
	if _, err := fmt.Sscanf(raw, "%f", &f); err != nil {
		return
	}
	if err := a.prefs.SetFloat(key, f); err != nil {
		a.notify(iui.ToneDanger, err.Error())
	}
	a.settingChanged()
}

func (a *App) setThemeSetting(key, schemeID string) {
	var scheme settings.TerminalColorScheme
	for _, s := range settings.Schemes() {
		if s.ID == schemeID {
			scheme = s
			break
		}
	}
	if scheme.ID == "" {
		return
	}
	if err := a.prefs.SetThemeScheme(key, scheme); err != nil {
		a.notify(iui.ToneDanger, err.Error())
	}
	// Apply to live terminals.
	a.post(func() {
		for _, sess := range a.sessions.Peek() {
			a.applyTerminalTheme(sess)
		}
	})
	a.settingChanged()
}

func (a *App) applyThemeMode(mode string) {
	switch settings.ThemeMode(mode) {
	case settings.ThemeDark:
		a.dark.Set(true)
	case settings.ThemeLight:
		a.dark.Set(false)
	case settings.ThemeSystem:
		a.dark.Set(false)
	}
	a.bumpTheme()
}

// bumpTheme asks the view to rebuild with the current seed colour and
// appearance.
func (a *App) bumpTheme() {
	a.themeVersion.Set(a.themeVersion.Peek() + 1)
}

func (a *App) toggleTheme() {
	if a.dark.Peek() {
		if s, ok := a.stringSigs[settings.KeyThemeMode]; ok {
			s.Set(string(settings.ThemeLight))
		}
		a.setStringSetting(settings.KeyThemeMode, string(settings.ThemeLight))
	} else {
		if s, ok := a.stringSigs[settings.KeyThemeMode]; ok {
			s.Set(string(settings.ThemeDark))
		}
		a.setStringSetting(settings.KeyThemeMode, string(settings.ThemeDark))
	}
}

// serverByID returns a loaded server.
func (a *App) serverByID(id int64) (model.Server, bool) {
	for _, s := range a.servers.Peek() {
		if s.ID == id {
			return s, true
		}
	}
	return model.Server{}, false
}

// NewSessionID returns a unique id for a terminal session.
func (a *App) newSessionID() string {
	a.sessionSeq++
	return fmt.Sprintf("session-%d-%s", a.sessionSeq, uuid.NewString()[:8])
}

// ServerDialer builds the SSH dialer backed by this app's vault.
func (a *App) dialer() *sshDialer {
	return &sshDialer{a: a}
}
