package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"

	"maidkit/internal/cloud"
	"maidkit/internal/importx"
	"maidkit/internal/settings"
	"maidkit/internal/store"
	"maidkit/internal/vault"

	"src.solsynth.dev/islandui/iuf"
	"src.solsynth.dev/islandui/iuf/blueprints/iui"
	s "src.solsynth.dev/islandui/iuf/style"
	"src.solsynth.dev/islandui/iuf/ui"
)

// vaultUIState holds the Vaults page's file management dialogs: rename,
// move, delete, external-folder creation and the cloud download onboarding.
// It mirrors the Flutter settings page's vault tiles.
type vaultUIState struct {
	a *App

	renameOpen  *ui.Signal[bool]
	renamePath  *ui.Signal[string]
	renameName  *ui.Signal[string]
	renameError *ui.Signal[string]

	deletePath  *ui.Signal[string]
	deleteLabel *ui.Signal[string]

	createExtOpen   *ui.Signal[bool]
	createExtName   *ui.Signal[string]
	createExtPass   *ui.Signal[string]
	createExtConf   *ui.Signal[string]
	createExtFolder *ui.Signal[string]
	createExtError  *ui.Signal[string]
	createExtBusy   *ui.Signal[bool]

	dlOpen     *ui.Signal[bool]
	dlBusy     *ui.Signal[bool]
	dlError    *ui.Signal[string]
	dlBlobs    *ui.Signal[[]cloud.Blob]
	dlBlob     *ui.Signal[string]
	dlName     *ui.Signal[string]
	dlPass     *ui.Signal[string]
	dlConf     *ui.Signal[string]
	dlBlobInfo *ui.Signal[string]

	// bindings caches each known vault's cloud sync binding, keyed by
	// runtime path, so the vault list reads no secrets per frame.
	bindings *ui.Signal[map[string]*cloud.CloudSyncConfig]

	// pendingCloud is set while the gate is creating a vault for a cloud
	// download; pendingBusy disables the gate form while creating it.
	pendingCloud *ui.Signal[bool]
	pendingBusy  *ui.Signal[bool]

	// Cloud binding dialog for a vault tile.
	bindOpen      *ui.Signal[bool]
	bindPath      *ui.Signal[string]
	bindLabel     *ui.Signal[string]
	bindWorkspace *ui.Signal[string]
	bindBlob      *ui.Signal[string]
	bindDownload  *ui.Signal[bool]
	bindError     *ui.Signal[string]
	bindBusy      *ui.Signal[bool]

	// Connection import into a new vault.
	importOpen       *ui.Signal[bool]
	importName       *ui.Signal[string]
	importPass       *ui.Signal[string]
	importConf       *ui.Signal[string]
	importPassphrase *ui.Signal[string]
	importError      *ui.Signal[string]
	importFiles      []importx.FileInput
}

func newVaultUIState(a *App) *vaultUIState {
	return &vaultUIState{
		a: a,

		renameOpen:  ui.NewSignal(false),
		renamePath:  ui.NewSignal(""),
		renameName:  ui.NewSignal(""),
		renameError: ui.NewSignal(""),

		deletePath:  ui.NewSignal(""),
		deleteLabel: ui.NewSignal(""),

		createExtOpen:   ui.NewSignal(false),
		createExtName:   ui.NewSignal(""),
		createExtPass:   ui.NewSignal(""),
		createExtConf:   ui.NewSignal(""),
		createExtFolder: ui.NewSignal(""),
		createExtError:  ui.NewSignal(""),
		createExtBusy:   ui.NewSignal(false),

		dlOpen:     ui.NewSignal(false),
		dlBusy:     ui.NewSignal(false),
		dlError:    ui.NewSignal(""),
		dlBlobs:    ui.NewSignalFunc[[]cloud.Blob](nil, nil),
		dlBlob:     ui.NewSignal(""),
		dlName:     ui.NewSignal(""),
		dlPass:     ui.NewSignal(""),
		dlConf:     ui.NewSignal(""),
		dlBlobInfo: ui.NewSignal(""),

		bindings: ui.NewSignalFunc[map[string]*cloud.CloudSyncConfig](nil, nil),

		pendingCloud: ui.NewSignal(false),
		pendingBusy:  ui.NewSignal(false),

		bindOpen:      ui.NewSignal(false),
		bindPath:      ui.NewSignal(""),
		bindLabel:     ui.NewSignal(""),
		bindWorkspace: ui.NewSignal(""),
		bindBlob:      ui.NewSignal(""),
		bindDownload:  ui.NewSignal(false),
		bindError:     ui.NewSignal(""),
		bindBusy:      ui.NewSignal(false),

		importOpen:       ui.NewSignal(false),
		importName:       ui.NewSignal("Imported Vault"),
		importPass:       ui.NewSignal(""),
		importConf:       ui.NewSignal(""),
		importPassphrase: ui.NewSignal(""),
		importError:      ui.NewSignal(""),
	}
}

// loadVaultBindings refreshes the cached cloud sync bindings of every known
// vault. Missing bindings simply leave entries out.
func (v *vaultUIState) loadVaultBindings() {
	out := map[string]*cloud.CloudSyncConfig{}
	for _, entry := range v.a.knownVaults() {
		cfg, err := cloud.LoadCloudSyncConfig(v.a.cloud.secrets, entry.path)
		if err == nil && cfg != nil {
			out[entry.path] = cfg
		}
	}
	prev := v.bindings.Peek()
	if vaultBindingsEqual(prev, out) {
		return
	}
	v.bindings.Set(out)
}

func vaultBindingsEqual(a, b map[string]*cloud.CloudSyncConfig) bool {
	if len(a) != len(b) {
		return false
	}
	for k, av := range a {
		bv, ok := b[k]
		if !ok || av == nil || bv == nil {
			if ok && av == nil && bv == nil {
				continue
			}
			return false
		}
		if !cloudSyncConfigEqual(av, bv) {
			return false
		}
	}
	return true
}

func cloudSyncConfigEqual(a, b *cloud.CloudSyncConfig) bool {
	if a.WorkspaceID != b.WorkspaceID || a.WorkspaceName != b.WorkspaceName ||
		a.WorkspaceSlug != b.WorkspaceSlug || a.BlobID != b.BlobID ||
		a.Revision != b.Revision || a.PendingDownload != b.PendingDownload ||
		a.LastContentFingerprint != b.LastContentFingerprint {
		return false
	}
	if a.LastSyncedAt == nil || b.LastSyncedAt == nil {
		return a.LastSyncedAt == nil && b.LastSyncedAt == nil
	}
	return a.LastSyncedAt.Equal(*b.LastSyncedAt)
}

func (v *vaultUIState) bindingFor(path string) *cloud.CloudSyncConfig {
	return v.bindings.Peek()[path]
}

// --- rename ---

func (v *vaultUIState) openRename(path string) {
	label := v.labelFor(path)
	if label == "" {
		return
	}
	v.renamePath.Set(path)
	v.renameName.Set(label)
	v.renameError.Set("")
	v.renameOpen.Set(true)
}

func (v *vaultUIState) labelFor(path string) string {
	persisted := v.a.files.PersistedPath(path)
	if label := v.a.prefs.Snapshot().VaultLabels[persisted]; label != "" {
		return label
	}
	return strings.TrimSuffix(filepath.Base(path), ".maidkit")
}

func (v *vaultUIState) submitRename() {
	path := v.renamePath.Peek()
	name := strings.TrimSpace(v.renameName.Peek())
	if path == "" || name == "" {
		v.renameError.Set("Enter a vault name.")
		return
	}
	if err := v.a.renameVault(path, name); err != nil {
		v.renameError.Set(err.Error())
		return
	}
	v.renameOpen.Set(false)
	v.a.notify(iui.ToneSuccess, "Vault renamed to \""+name+"\"")
}

// renameVault sets the display label of the vault at path.
func (a *App) renameVault(path, name string) error {
	path = vault.NormalizePath(path)
	persisted := a.files.PersistedPath(path)
	if persisted == "" {
		return errors.New("vault path is unknown")
	}
	labels := a.prefs.Snapshot().VaultLabels
	if labels == nil {
		labels = map[string]string{}
	}
	labels[persisted] = name
	if err := a.prefs.SetVaultLabels(labels); err != nil {
		return err
	}
	if a.vaultPath != "" && vault.SamePath(path, a.vaultPath) {
		a.updateVaultLabel()
	}
	a.settingChanged()
	return nil
}

// --- delete ---

func (v *vaultUIState) requestDelete(path string) {
	if path == "" || (v.a.vaultPath != "" && vault.SamePath(path, v.a.vaultPath)) {
		return
	}
	label := v.labelFor(path)
	v.deletePath.Set(path)
	v.deleteLabel.Set(label)
	v.a.openConfirm("Delete vault?", "\""+label+"\" and its file on disk are removed for good. This cannot be undone; export a backup first if you still need the data.", "Delete vault", iui.ToneDanger, func() {
		v.a.confirmOpen.Set(false)
		if err := v.a.deleteVault(path); err != nil {
			v.a.notify(iui.ToneDanger, "Could not delete vault: "+err.Error())
			return
		}
		v.a.notify(iui.ToneInfo, "Deleted vault \""+label+"\"")
	})
}

// deleteVault removes the vault file, its stored keys and every preference
// entry. The active vault cannot be deleted; lock or switch first.
func (a *App) deleteVault(path string) error {
	path = vault.NormalizePath(path)
	if path == "" {
		return errors.New("vault path is unknown")
	}
	if a.vaultPath != "" && vault.SamePath(path, a.vaultPath) {
		return errors.New("lock the vault before deleting it")
	}
	if a.cloud != nil && a.cloud.secrets != nil {
		_ = cloud.SaveCloudSyncConfig(a.cloud.secrets, path, nil)
	}
	_ = a.biometricSecretStore().Delete(a.biometricKeyForVault(path))

	persisted := a.files.PersistedPath(path)
	labels := a.prefs.Snapshot().VaultLabels
	if _, ok := labels[persisted]; ok {
		delete(labels, persisted)
		_ = a.prefs.SetVaultLabels(labels)
	}
	files := a.prefs.Snapshot().VaultFiles
	kept := make([]string, 0, len(files))
	changed := false
	for _, f := range files {
		if resolved := a.files.ResolvePersistedPath(f); resolved != "" && vault.SamePath(resolved, path) {
			changed = true
			continue
		}
		kept = append(kept, f)
	}
	if changed {
		_ = a.prefs.SetVaultFiles(kept)
	}
	if a.vaultUI != nil {
		a.vaultUI.loadVaultBindings()
	}
	a.settingChanged()

	for _, target := range []string{path, path + "-wal", path + "-shm"} {
		if err := os.Remove(target); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

// --- move ---

// moveVaultPath moves the vault file at path into dir, relocating the stored
// data key and the cloud sync binding with it. The active vault must be
// locked first; moving a live SQLite file would corrupt it.
func (a *App) moveVaultPath(path, dir string) (string, error) {
	path = vault.NormalizePath(path)
	dir = strings.TrimSpace(dir)
	if path == "" || dir == "" {
		return "", errors.New("choose a vault and a destination folder")
	}
	wasCurrent := a.vaultPath != "" && vault.SamePath(path, a.vaultPath)
	if wasCurrent && a.unlocked.Peek() {
		return "", errors.New("lock the vault before moving it")
	}
	info, err := os.Stat(dir)
	if err != nil {
		return "", fmt.Errorf("destination folder: %w", err)
	}
	if !info.IsDir() {
		return "", errors.New("destination is not a folder")
	}
	target := vault.NormalizePath(filepath.Join(dir, filepath.Base(path)))
	if vault.SamePath(target, path) {
		return "", errors.New("the vault is already in that folder")
	}
	if _, err := os.Stat(target); err == nil {
		return "", errors.New("a file with the same name already exists there")
	}
	if wasCurrent {
		// Close the SQLite handle before the file moves, then reopen the
		// moved vault locked at its new path.
		a.closeActiveVault()
	}
	for _, suffix := range []string{"", "-wal", "-shm"} {
		if err := moveFileSync(path+suffix, target+suffix); err != nil {
			if wasCurrent {
				_ = a.openVault(path, false)
			}
			return "", err
		}
	}
	if a.cloud != nil && a.cloud.secrets != nil {
		if cfg, err := cloud.LoadCloudSyncConfig(a.cloud.secrets, path); err == nil && cfg != nil {
			if err := cloud.SaveCloudSyncConfig(a.cloud.secrets, target, cfg); err == nil {
				_ = cloud.SaveCloudSyncConfig(a.cloud.secrets, path, nil)
			}
		}
	}
	// Relocate the biometric unlock key: copy the stored data key to the
	// new vault identity, then drop the old one.
	oldKey, newKey := a.biometricKeyForVault(path), a.biometricKeyForVault(target)
	if raw, err := a.biometricSecretStore().Get(oldKey); err == nil && len(raw) > 0 {
		if err := a.biometricSecretStore().Set(newKey, raw); err == nil {
			_ = a.biometricSecretStore().Delete(oldKey)
		}
	}
	oldPersisted := a.files.PersistedPath(path)
	newPersisted := a.files.PersistedPath(target)
	labels := a.prefs.Snapshot().VaultLabels
	if label, ok := labels[oldPersisted]; ok {
		delete(labels, oldPersisted)
		labels[newPersisted] = label
		_ = a.prefs.SetVaultLabels(labels)
	}
	files := a.prefs.Snapshot().VaultFiles
	kept := make([]string, 0, len(files)+1)
	for _, f := range files {
		if resolved := a.files.ResolvePersistedPath(f); resolved != "" && vault.SamePath(resolved, path) {
			continue
		}
		kept = append(kept, f)
	}
	kept = append(kept, newPersisted)
	_ = a.prefs.SetVaultFiles(kept)
	if wasCurrent {
		a.vaultPath = ""
		if err := a.openVault(target, false); err != nil {
			a.gateError.Set(err.Error())
		}
	}
	if a.vaultUI != nil {
		a.vaultUI.loadVaultBindings()
	}
	a.settingChanged()
	return target, nil
}

func moveFileSync(from, to string) error {
	if _, err := os.Stat(from); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err := os.Rename(from, to); err == nil {
		return nil
	}
	data, err := os.ReadFile(from)
	if err != nil {
		return err
	}
	if err := os.WriteFile(to, data, 0o600); err != nil {
		return err
	}
	return os.Remove(from)
}

// chooseVaultFolder opens a directory picker; it returns "" when cancelled
// or when no window runtime exists.
func (a *App) chooseVaultFolder(title string) string {
	dirs, err := iuf.Dialog.Open(iuf.OpenDialogOptions{
		Title:             title,
		Directory:         true,
		CreateDirectories: true,
	})
	if err != nil {
		a.notify(iui.ToneDanger, "Could not open the folder picker: "+err.Error())
		return ""
	}
	if len(dirs) == 0 {
		return ""
	}
	return dirs[0]
}

// --- external folder creation ---

func (v *vaultUIState) openCreateExternal() {
	v.createExtName.Set("New Vault")
	v.createExtPass.Set("")
	v.createExtConf.Set("")
	v.createExtError.Set("")
	v.createExtBusy.Set(false)
	v.createExtOpen.Set(true)
}

func (v *vaultUIState) pickCreateFolder() {
	dir := v.a.chooseVaultFolder("Choose a vault folder")
	if dir != "" {
		v.createExtFolder.Set(dir)
	}
}

func (v *vaultUIState) submitCreateExternal() {
	name := strings.TrimSpace(v.createExtName.Peek())
	dir := strings.TrimSpace(v.createExtFolder.Peek())
	password := v.createExtPass.Peek()
	switch {
	case name == "":
		v.createExtError.Set("Enter a vault name.")
		return
	case dir == "":
		v.createExtError.Set("Choose a folder for the vault file.")
		return
	case password == "":
		v.createExtError.Set("Enter a password. A vault without a password cannot protect your keys.")
		return
	case v.createExtConf.Peek() != password:
		v.createExtError.Set("The passwords do not match.")
		return
	}
	v.createExtBusy.Set(true)
	v.createExtError.Set("")
	path, err := v.a.createVaultInFolder(name, dir, password)
	v.createExtBusy.Set(false)
	if err != nil {
		v.createExtError.Set(err.Error())
		return
	}
	v.createExtOpen.Set(false)
	v.a.notify(iui.ToneSuccess, "Vault \""+name+"\" created in "+filepath.Base(dir))
	_ = path
}

// createVaultInFolder creates a vault file in dir (external storage),
// selects and unlocks it. It is the Go port of the Flutter external vault
// onboarding.
func (a *App) createVaultInFolder(name, dir, password string) (string, error) {
	path, err := a.files.CreatePath(a.ctx, name, dir)
	if err != nil {
		return "", err
	}
	v, err := vault.Create(a.ctx, path, password)
	if err != nil {
		return "", err
	}
	_ = v.Close()
	if err := a.validateVaultFile(path); err != nil {
		_ = os.Remove(path)
		return "", err
	}
	a.rememberVaultPath(path)
	labels := a.prefs.Snapshot().VaultLabels
	if labels == nil {
		labels = map[string]string{}
	}
	labels[a.files.PersistedPath(path)] = name
	_ = a.prefs.SetVaultLabels(labels)
	a.settingChanged()
	return path, nil
}

// --- cloud download onboarding ---

func (v *vaultUIState) openCloudDownload() {
	c := v.a.cloud
	if c == nil {
		return
	}
	if !c.signedIn.Peek() {
		v.a.notify(iui.ToneInfo, "Sign in with Solarpass to download a cloud vault.")
		c.openSignIn()
		return
	}
	v.dlError.Set("")
	v.dlBusy.Set(false)
	v.dlBlobs.Set(nil)
	v.dlBlob.Set("")
	v.dlBlobInfo.Set("")
	v.dlName.Set("")
	v.dlPass.Set("")
	v.dlConf.Set("")
	if id := c.workspaceID.Peek(); id != "" {
		v.dlName.Set(c.workspaceName(id))
	}
	v.dlOpen.Set(true)
}

func (v *vaultUIState) loadDownloadBlobs() {
	c := v.a.cloud
	ws := strings.TrimSpace(c.workspaceID.Peek())
	if ws == "" {
		v.dlError.Set("Choose a workspace first.")
		return
	}
	v.dlError.Set("")
	v.dlBusy.Set(true)
	v.dlBlobs.Set(nil)
	go func() {
		ctx, cancel := c.context()
		defer cancel()
		blobs, err := c.flywheel.ListBlobs(ctx, ws)
		v.a.post(func() {
			v.dlBusy.Set(false)
			if err != nil {
				v.dlError.Set(err.Error())
				return
			}
			v.dlBlobs.Set(blobs)
		})
	}()
}

func (v *vaultUIState) chooseDownloadBlob(id string) {
	v.dlBlob.Set(id)
	info := ""
	for _, blob := range v.dlBlobs.Peek() {
		if blob.ID == id {
			info = fmt.Sprintf("Revision %d", blob.CurrentRevision)
			break
		}
	}
	v.dlBlobInfo.Set(info)
}

func (v *vaultUIState) submitCloudDownload() {
	c := v.a.cloud
	name := strings.TrimSpace(v.dlName.Peek())
	ws := strings.TrimSpace(c.workspaceID.Peek())
	blob := strings.TrimSpace(v.dlBlob.Peek())
	if ws == "" {
		v.dlError.Set("Choose a workspace.")
		return
	}
	if blob == "" {
		v.dlError.Set("Choose a cloud vault to download.")
		return
	}
	if name == "" {
		v.dlError.Set("Enter a vault name.")
		return
	}
	v.dlBusy.Set(true)
	v.dlError.Set("")
	path, err := v.a.prepareCloudVaultDownload(ws, blob, name)
	if err != nil {
		v.dlBusy.Set(false)
		v.dlError.Set(err.Error())
		return
	}
	v.dlBusy.Set(false)
	v.dlOpen.Set(false)
	_ = path
}

// prepareCloudVaultDownload picks a fresh local vault path, stores the
// pending-download binding and switches the gate to it. The gate then asks
// for the cloud vault's password, creates the local file and pulls the
// remote archive — the same flow as the Flutter download onboarding.
func (a *App) prepareCloudVaultDownload(workspaceID, blobID, name string) (string, error) {
	c := a.cloud
	path, err := a.files.CreatePath(a.ctx, name, "")
	if err != nil {
		return "", err
	}
	cfg := &cloud.CloudSyncConfig{
		WorkspaceID: workspaceID, BlobID: blobID, PendingDownload: true,
	}
	for _, w := range c.workspaces.Peek() {
		if w.ID == workspaceID {
			cfg.WorkspaceName = w.Name
			cfg.WorkspaceSlug = w.Slug
			break
		}
	}
	if err := cloud.SaveCloudSyncConfig(c.secrets, path, cfg); err != nil {
		return "", err
	}
	labels := a.prefs.Snapshot().VaultLabels
	if labels == nil {
		labels = map[string]string{}
	}
	labels[a.files.PersistedPath(path)] = name
	_ = a.prefs.SetVaultLabels(labels)
	a.selectPendingCloudVault(path)
	return path, nil
}

// selectPendingCloudVault switches the locked gate to a vault path whose
// file has not been created yet: the gate renders the download form.
func (a *App) selectPendingCloudVault(path string) {
	a.closeActiveVault()
	a.vaultPath = path
	a.hasVault.Set(true)
	a.unlocked.Set(false)
	a.gatePassword.Set("")
	a.gateConfirm.Set("")
	a.gateName.Set(a.vaultUI.labelFor(path))
	a.gateError.Set("")
	a.updateVaultLabel()
	a.rememberVaultPath(path)
	a.localMCP.refresh()
	a.refreshBiometricState()
	a.vaultUI.pendingCloud.Set(true)
	a.settingChanged()
}

// closeActiveVault tears down the current vault session without touching the
// vault file, as switching vaults needs.
func (a *App) closeActiveVault() {
	a.resetAgent()
	a.resetFiles()
	a.authChallengeCancel()
	a.closeAllSessions()
	a.resetWorkspace()
	a.closeAllMetrics()
	if a.cloud != nil {
		a.cloud.onLock()
	}
	if a.tailscale != nil {
		a.tailscale.onLock()
	}
	if a.vault != nil {
		_ = a.vault.Close()
		a.vault = nil
	}
	a.store = nil
	a.exporter = nil
	a.importer = nil
	a.backup = nil
	a.clearData()
}

// cancelPendingCloudVault leaves the pending download state and clears its
// binding and preference entry.
func (a *App) cancelPendingCloudVault() {
	if a.vaultUI == nil || !a.vaultUI.pendingCloud.Peek() {
		return
	}
	path := a.vaultPath
	if path != "" {
		if a.cloud != nil && a.cloud.secrets != nil {
			_ = cloud.SaveCloudSyncConfig(a.cloud.secrets, path, nil)
		}
		persisted := a.files.PersistedPath(path)
		labels := a.prefs.Snapshot().VaultLabels
		if _, ok := labels[persisted]; ok {
			delete(labels, persisted)
			_ = a.prefs.SetVaultLabels(labels)
		}
		files := a.prefs.Snapshot().VaultFiles
		kept := make([]string, 0, len(files))
		for _, f := range files {
			if resolved := a.files.ResolvePersistedPath(f); resolved != "" && vault.SamePath(resolved, path) {
				continue
			}
			kept = append(kept, f)
		}
		_ = a.prefs.SetVaultFiles(kept)
		if a.prefs.Snapshot().ActiveVaultFile != "" &&
			vault.SamePath(a.files.ResolvePersistedPath(a.prefs.Snapshot().ActiveVaultFile), path) {
			_ = a.prefs.SetString(settings.KeyActiveVaultFile, "")
		}
	}
	a.vaultUI.pendingCloud.Set(false)
	a.vaultPath = ""
	a.hasVault.Set(false)
	a.gateError.Set("")
	a.gatePassword.Set("")
	a.gateConfirm.Set("")
	a.updateVaultLabel()
	a.settingChanged()
}

// confirmPendingCloudDownload creates the pending vault file with password
// and downloads the bound remote archive. The remote archive's own password
// is the same one: a mismatch discards the new file and re-renders the gate.
func (a *App) confirmPendingCloudDownload() {
	if a.cloud == nil || a.vaultUI == nil || !a.vaultUI.pendingCloud.Peek() {
		return
	}
	password := a.gatePassword.Peek()
	if password == "" {
		a.gateError.Set("Enter the cloud vault's password.")
		return
	}
	if a.gateConfirm.Peek() != password {
		a.gateError.Set("The passwords do not match.")
		return
	}
	if a.vaultUI.pendingBusy.Peek() {
		return
	}
	path := a.vaultPath
	if path == "" {
		a.gateError.Set("Choose a cloud vault to download.")
		return
	}
	a.gateError.Set("")
	a.vaultUI.pendingBusy.Set(true)
	v, err := vault.Create(a.ctx, path, password)
	if err != nil {
		a.vaultUI.pendingBusy.Set(false)
		a.gateError.Set(err.Error())
		return
	}
	_ = v.Close()
	if err := a.openVault(path, false); err != nil {
		_ = os.Remove(path)
		a.vaultUI.pendingBusy.Set(false)
		a.gateError.Set(err.Error())
		return
	}
	if err := a.vault.Unlock(a.ctx, password); err != nil {
		_ = os.Remove(path)
		a.vaultUI.pendingBusy.Set(false)
		a.gateError.Set(err.Error())
		return
	}
	a.cloud.downloadPendingVault(password)
}

// downloadPendingVault pulls the pending remote archive into the freshly
// created vault, then completes the unlock. Failures remove the new file so
// a wrong password never leaves an empty vault behind.
func (c *cloudState) downloadPendingVault(password string) {
	path := c.app.vaultPath
	c.syncBusy.Set(true)
	c.syncError.Set("")
	go func() {
		ctx, cancel := context.WithTimeout(c.app.ctx, 60*time.Second)
		defer cancel()
		service := &cloud.SyncService{Auth: c.auth, Flywheel: c.flywheel, Secrets: c.secrets, Now: c.app.now}
		result, err := service.Sync(ctx, c.app.backup, cloud.SyncOptions{
			VaultKey: path, Password: password, ConflictResolution: cloud.ConflictDownloadRemote,
		})
		c.app.post(func() {
			c.syncBusy.Set(false)
			if err != nil {
				c.discardNewVault(path)
				return
			}
			c.loadSyncConfig()
			if c.vaultUI != nil {
				c.vaultUI.pendingCloud.Set(false)
				c.vaultUI.pendingBusy.Set(false)
				c.vaultUI.loadVaultBindings()
			}
			c.app.afterUnlock()
			label := syncActionLabel(result)
			c.syncAction.Set(label)
			c.app.notify(iui.ToneSuccess, "Cloud sync: "+label)
			if result.Action == "downloaded" {
				c.app.refreshData()
			}
		})
	}()
}

// discardNewVault removes a pending-download vault file and every preference
// entry for it, leaving the gate ready for another attempt.
func (c *cloudState) discardNewVault(path string) {
	if c.secrets != nil {
		_ = cloud.SaveCloudSyncConfig(c.secrets, path, nil)
	}
	_ = c.app.biometricSecretStore().Delete(c.app.biometricKeyForVault(path))
	for _, target := range []string{path, path + "-wal", path + "-shm"} {
		_ = os.Remove(target)
	}
	persisted := c.app.files.PersistedPath(path)
	labels := c.app.prefs.Snapshot().VaultLabels
	if _, ok := labels[persisted]; ok {
		delete(labels, persisted)
		_ = c.app.prefs.SetVaultLabels(labels)
	}
	files := c.app.prefs.Snapshot().VaultFiles
	kept := make([]string, 0, len(files))
	for _, f := range files {
		if resolved := c.app.files.ResolvePersistedPath(f); resolved != "" && vault.SamePath(resolved, path) {
			continue
		}
		kept = append(kept, f)
	}
	_ = c.app.prefs.SetVaultFiles(kept)
	if active := c.app.prefs.Snapshot().ActiveVaultFile; active != "" &&
		vault.SamePath(c.app.files.ResolvePersistedPath(active), path) {
		_ = c.app.prefs.SetString(settings.KeyActiveVaultFile, "")
	}
	if c.app.vault != nil {
		_ = c.app.vault.Close()
		c.app.vault = nil
	}
	c.app.store = nil
	c.app.exporter = nil
	c.app.importer = nil
	c.app.backup = nil
	c.app.vaultPath = ""
	c.app.unlocked.Set(false)
	c.app.clearData()
	c.app.hasVault.Set(false)
	c.app.gatePassword.Set("")
	c.app.gateConfirm.Set("")
	c.app.gateError.Set("That password does not match the cloud vault. Try again.")
	if c.vaultUI != nil {
		c.vaultUI.pendingBusy.Set(false)
		c.vaultUI.pendingCloud.Set(false)
		c.vaultUI.loadVaultBindings()
	}
	c.syncCfg.Set(nil)
	c.syncBusy.Set(false)
}

// --- dialogs ---

func (a *App) vaultManagementDialogs() {
	v := a.vaultUI
	if v == nil {
		return
	}
	v.renameDialog()
	v.createExternalDialog()
	v.cloudDownloadDialog()
	v.bindVaultDialog()
	v.importVaultDialog()
}

func (a *App) fileExists(path string) bool {
	if path == "" {
		return false
	}
	_, err := os.Stat(path)
	return err == nil
}

// moveVaultDialog moves the active vault: it locks first, then picks a
// destination folder.
func (a *App) moveVaultDialog() {
	if a.vaultPath == "" {
		return
	}
	a.moveVaultPathDialog(a.vaultPath, a.vaultLabel.Peek())
}

func (a *App) moveVaultPathDialog(path, label string) {
	if label == "" {
		label = a.vaultUI.labelFor(path)
	}
	if a.vaultPath != "" && vault.SamePath(path, a.vaultPath) && a.unlocked.Peek() {
		a.openConfirm("Lock and move vault?", "\""+label+"\" is locked first, then you choose its new folder. The vault stays available from the list.", "Lock and move", iui.ToneNeutral, func() {
			a.confirmOpen.Set(false)
			a.Lock()
			a.promptMoveVault(path, label)
		})
		return
	}
	a.promptMoveVault(path, label)
}

// promptMoveVault asks for a destination folder and moves the vault file.
func (a *App) promptMoveVault(path, label string) {
	dir := a.chooseVaultFolder("Move vault \"" + label + "\"")
	if dir == "" {
		return
	}
	if _, err := a.moveVaultPath(path, dir); err != nil {
		a.notify(iui.ToneDanger, "Could not move vault: "+err.Error())
		return
	}
	a.notify(iui.ToneSuccess, "Vault \""+label+"\" moved")
}

// openBindVaultDialog edits a vault's cloud sync binding without opening it.
func (a *App) openBindVaultDialog(path, label string) {
	v := a.vaultUI
	if v == nil || path == "" || a.cloud == nil {
		return
	}
	if a.cloud.auth == nil || !a.cloud.auth.SignedIn() {
		a.notify(iui.ToneInfo, "Sign in with Solarpass to bind a vault to cloud sync.")
		a.cloud.openSignIn()
		return
	}
	v.bindPath.Set(path)
	v.bindLabel.Set(label)
	v.bindWorkspace.Set(a.cloud.workspaceID.Peek())
	v.bindError.Set("")
	v.bindBusy.Set(false)
	cfg, _ := cloud.LoadCloudSyncConfig(a.cloud.secrets, path)
	if cfg != nil {
		v.bindWorkspace.Set(cfg.WorkspaceID)
		v.bindBlob.Set(cfg.BlobID)
		v.bindDownload.Set(cfg.PendingDownload)
	} else {
		v.bindBlob.Set("")
		v.bindDownload.Set(false)
	}
	v.bindOpen.Set(true)
}

func (v *vaultUIState) newBindBlob() {
	v.bindBlob.Set(uuid.NewString())
	v.bindDownload.Set(false)
}

func (v *vaultUIState) submitBindVault() {
	path := v.bindPath.Peek()
	ws := strings.TrimSpace(v.bindWorkspace.Peek())
	blob := strings.TrimSpace(v.bindBlob.Peek())
	switch {
	case path == "":
		v.bindError.Set("Choose a vault.")
		return
	case ws == "":
		v.bindError.Set("Choose a workspace.")
		return
	case blob == "":
		v.bindError.Set("Pick a new blob or enter an existing cloud vault id.")
		return
	}
	c := v.a.cloud
	cfg := &cloud.CloudSyncConfig{WorkspaceID: ws, BlobID: blob, PendingDownload: v.bindDownload.Peek()}
	for _, w := range c.workspaces.Peek() {
		if w.ID == ws {
			cfg.WorkspaceName = w.Name
			cfg.WorkspaceSlug = w.Slug
			break
		}
	}
	if err := cloud.SaveCloudSyncConfig(c.secrets, path, cfg); err != nil {
		v.bindError.Set(err.Error())
		return
	}
	if v.a.vaultPath != "" && vault.SamePath(path, v.a.vaultPath) {
		c.loadSyncConfig()
	}
	v.loadVaultBindings()
	v.bindOpen.Set(false)
	v.a.notify(iui.ToneSuccess, "Cloud sync bound for \""+v.bindLabel.Peek()+"\"")
}

// importConnectionsIntoNewVault picks connection files and opens the new
// vault form; the candidates are imported once the vault exists.
func (a *App) importConnectionsIntoNewVault() {
	paths, err := iuf.Dialog.Open(iuf.OpenDialogOptions{
		Title:    "Import connections into a new vault",
		Multiple: true,
		Filters: []iuf.FileFilter{
			{Name: "Connection files", Extensions: []string{"json", "csv", "mkb", "xsh", "ini", "mxtsessions", "reg", "config", "txt"}},
			{Name: "All files", Extensions: []string{"*"}},
		},
	})
	if err != nil {
		a.notify(iui.ToneDanger, "Could not open the picker: "+err.Error())
		return
	}
	if len(paths) == 0 {
		return
	}
	files := make([]importx.FileInput, 0, len(paths))
	for _, p := range paths {
		info, statErr := os.Stat(p)
		if statErr != nil || info.IsDir() {
			continue
		}
		files = append(files, importx.FileInput{Name: filepath.Base(p), Path: p})
	}
	if len(files) == 0 {
		return
	}
	a.startImportIntoNewVault(files)
}

func (a *App) startImportIntoNewVault(files []importx.FileInput) {
	v := a.vaultUI
	v.importFiles = files
	v.importName.Set("Imported Vault")
	v.importPass.Set("")
	v.importConf.Set("")
	v.importPassphrase.Set("")
	v.importError.Set("")
	v.importOpen.Set(true)
}

// previewConnectionsForNewVault parses the picked files against a scratch
// store, so a locked current vault never blocks onboarding a new one.
func (a *App) previewConnectionsForNewVault(files []importx.FileInput, passphrase string) importx.PreviewFilesResult {
	service := a.importer
	var scratchPath string
	if a.store == nil {
		dir, err := os.MkdirTemp("", "maidkit-import-preview")
		if err == nil {
			scratchPath = filepath.Join(dir, "preview.maidkit")
			if v, err := vault.Create(a.ctx, scratchPath, "preview"); err == nil {
				service = &importx.Service{Store: store.New(v)}
				defer func() {
					_ = v.Close()
					_ = os.RemoveAll(dir)
				}()
			}
		}
	}
	if service == nil {
		return importx.PreviewFilesResult{FirstError: errors.New("preview unavailable")}
	}
	var pass *string
	if passphrase != "" {
		pass = &passphrase
	}
	return service.PreviewFiles(a.ctx, files, func() (string, bool) {
		if pass != nil {
			return *pass, true
		}
		return "", true
	})
}

func (v *vaultUIState) submitImportIntoNewVault() {
	name := strings.TrimSpace(v.importName.Peek())
	password := v.importPass.Peek()
	switch {
	case name == "":
		v.importError.Set("Enter a vault name.")
		return
	case password == "":
		v.importError.Set("Enter a password. A vault without a password cannot protect your keys.")
		return
	case v.importConf.Peek() != password:
		v.importError.Set("The passwords do not match.")
		return
	}
	preview := v.a.previewConnectionsForNewVault(v.importFiles, v.importPassphrase.Peek())
	if preview.FirstError != nil && len(preview.Candidates) == 0 {
		if isPassphraseError(preview.FirstError) {
			v.importError.Set("This export contains encrypted secrets. Enter its passphrase.")
		} else {
			v.importError.Set(friendlyError(preview.FirstError))
		}
		return
	}
	if len(preview.Candidates) == 0 {
		v.importError.Set("No connections were found in the selected files.")
		return
	}
	if err := v.a.createVault(name, password); err != nil {
		v.importError.Set(err.Error())
		return
	}
	selected := make([]importx.Candidate, 0, len(preview.Candidates))
	for _, c := range preview.Candidates {
		selected = append(selected, c)
	}
	created, err := v.a.importer.Import(v.a.ctx, selected)
	if err != nil {
		v.importError.Set(friendlyError(err))
		return
	}
	if created == 0 {
		v.importError.Set("No connections were imported.")
		return
	}
	v.a.refreshData()
	v.importOpen.Set(false)
	v.a.notify(iui.ToneSuccess, fmt.Sprintf("Created vault \""+name+"\" with %d connection%s", created, plural(created)))
}

func (v *vaultUIState) renameDialog() {
	appDialog(v.renameOpen, iui.DialogOptions{
		Title: "Rename vault", MaxWidth: 440,
		OnClose: func() { v.renameOpen.Set(false) },
	}, func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
			iui.TextField(v.renameName, iui.FieldOptions{Label: "Vault name"}).Style(s.Width(s.Fill))
			ui.Dynamic(func() {
				if msg := v.renameError.Get(); msg != "" {
					iui.Note(iui.ToneDanger, msg)
				}
				dialogActions("Cancel", func() { v.renameOpen.Set(false) }, "Save name", iui.ToneNeutral, v.submitRename, nil)
			})
		})
	})
}

func (v *vaultUIState) createExternalDialog() {
	appDialog(v.createExtOpen, iui.DialogOptions{
		Title: "New vault in a folder", MaxWidth: 520,
		OnClose: func() { v.createExtOpen.Set(false) },
	}, func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
			iui.TextField(v.createExtName, iui.FieldOptions{Label: "Vault name"}).Style(s.Width(s.Fill))
			ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true), s.Width(s.Fill)).Children(func() {
				iui.Button("Choose folder…", iui.ButtonOptions{Kind: iui.KindNeutral, OnClick: v.pickCreateFolder})
				ui.Dynamic(func() {
					if dir := v.createExtFolder.Get(); dir != "" {
						ui.Text(dir).Style(iui.MonoStyle, s.FontSize(11), s.TextColor(iui.Faint), s.Grow(1), s.MinWidth(0), s.NoWrap(true), s.Overflow(s.Clip))
					}
				})
			})
			ui.Text("The vault file lives outside MaidKit's data folder, so synced or external storage can carry it.").Style(
				s.FontSize(iui.FontLabelSize), s.TextColor(iui.Faint), s.LineHeight(1.5),
			)
			iui.TextField(v.createExtPass, iui.FieldOptions{Label: "Password", Password: true}).Style(s.Width(s.Fill))
			iui.TextField(v.createExtConf, iui.FieldOptions{Label: "Confirm password", Password: true}).Style(s.Width(s.Fill))
			ui.Dynamic(func() {
				if msg := v.createExtError.Get(); msg != "" {
					iui.Note(iui.ToneDanger, msg)
				}
				disabled := v.createExtBusy.Get()
				if disabled {
					ui.Text("Creating vault…").Style(s.FontSize(12), s.TextColor(iui.Dim))
				}
				dialogActions("Cancel", func() { v.createExtOpen.Set(false) }, "Create vault", iui.TonePrimary, v.submitCreateExternal, func() bool { return disabled })
			})
		})
	})
}

func (v *vaultUIState) cloudDownloadDialog() {
	c := v.a.cloud
	if c == nil {
		return
	}
	appDialog(v.dlOpen, iui.DialogOptions{
		Title: "Download a cloud vault", MaxWidth: 560, MaxHeight: 640,
		OnClose: func() { v.dlOpen.Set(false) },
	}, func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
			ui.Text("Pick a workspace vault to download. MaidKit creates the local vault file after you enter the cloud vault's password on the gate.").Style(
				s.FontSize(iui.FontLabelSize), s.TextColor(iui.Dim), s.LineHeight(1.5),
			)
			ui.Dynamic(func() {
				workspaces := c.workspaces.Get()
				if len(workspaces) > 0 {
					ids := make([]string, 0, len(workspaces))
					names := map[string]string{}
					for _, ws := range workspaces {
						ids = append(ids, ws.ID)
						label := ws.Name
						if label == "" {
							label = ws.Slug
						}
						names[ws.ID] = label
					}
					sel := iui.SelectNamed(c.workspaceID, ids, func(id string) string {
						if name, ok := names[id]; ok {
							return name
						}
						return id
					}, iui.SelectOptions{Label: "Workspace"})
					sel.Style(s.Width(s.Fill))
				} else {
					ui.Text("No workspaces available.").Style(s.FontSize(12.5), s.TextColor(iui.Faint))
				}
			})
			ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
				iui.Button("List cloud vaults", iui.ButtonOptions{Kind: iui.KindQuiet, OnClick: v.loadDownloadBlobs})
				ui.Dynamic(func() {
					if info := v.dlBlobInfo.Get(); info != "" {
						iui.Chip(info)
					}
				})
			})
			ui.Dynamic(func() {
				blobs := v.dlBlobs.Get()
				if v.dlBusy.Get() && len(blobs) == 0 {
					ui.Text("Loading cloud vaults…").Style(s.FontSize(12), s.TextColor(iui.Dim))
					return
				}
				if len(blobs) == 0 {
					ui.Text("No cloud vaults listed yet.").Style(s.FontSize(12), s.TextColor(iui.Faint))
					return
				}
				ids := make([]string, 0, len(blobs))
				names := map[string]string{}
				for _, blob := range blobs {
					ids = append(ids, blob.ID)
					names[blob.ID] = fmt.Sprintf("%s · rev %d", blob.ID, blob.CurrentRevision)
				}
				sel := iui.SelectNamed(v.dlBlob, ids, func(id string) string {
					if name, ok := names[id]; ok {
						return name
					}
					return id
				}, iui.SelectOptions{Label: "Cloud vault"})
				sel.Style(s.Width(s.Fill))
				sel.OnChange(func() { v.chooseDownloadBlob(v.dlBlob.Peek()) })
			})
			iui.TextField(v.dlName, iui.FieldOptions{Label: "Vault name"}).Style(s.Width(s.Fill))
			ui.Text("MaidKit asks for the cloud vault's password on the vault gate next.").Style(
				s.FontSize(iui.FontLabelSize), s.TextColor(iui.Faint),
			)
			ui.Dynamic(func() {
				if msg := v.dlError.Get(); msg != "" {
					iui.Note(iui.ToneDanger, msg)
				}
				disabled := v.dlBusy.Get()
				if disabled {
					ui.Text("Preparing the vault…").Style(s.FontSize(12), s.TextColor(iui.Dim))
				}
				dialogActions("Cancel", func() { v.dlOpen.Set(false) }, "Download vault", iui.TonePrimary, v.submitCloudDownload, func() bool { return disabled })
			})
		})
	})
}

func (v *vaultUIState) bindVaultDialog() {
	appDialog(v.bindOpen, iui.DialogOptions{
		Title: "Cloud sync binding", MaxWidth: 500,
		OnClose: func() { v.bindOpen.Set(false) },
	}, func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
			ui.Dynamic(func() {
				label := v.bindLabel.Get()
				if label != "" {
					ui.Text("Vault: "+label).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(iui.BaseContent))
				}
			})
			ui.Dynamic(func() {
				workspaces := v.a.cloud.workspaces.Get()
				if len(workspaces) > 0 {
					ids := make([]string, 0, len(workspaces))
					names := map[string]string{}
					for _, ws := range workspaces {
						ids = append(ids, ws.ID)
						label := ws.Name
						if label == "" {
							label = ws.Slug
						}
						names[ws.ID] = label
					}
					sel := iui.SelectNamed(v.bindWorkspace, ids, func(id string) string {
						if name, ok := names[id]; ok {
							return name
						}
						return id
					}, iui.SelectOptions{Label: "Workspace"})
					sel.Style(s.Width(s.Fill))
				} else {
					iui.TextField(v.bindWorkspace, iui.FieldOptions{Label: "Workspace ID"}).Style(s.Width(s.Fill))
				}
			})
			iui.TextField(v.bindBlob, iui.FieldOptions{
				Label: "Cloud vault blob ID", Placeholder: "Blank to create a new cloud vault",
			}).Style(s.Width(s.Fill))
			ui.Row().Style(s.Gap(8), s.Wrap(true), s.Align(s.Center)).Children(func() {
				iui.Button("Create new blob", iui.ButtonOptions{Kind: iui.KindQuiet, OnClick: v.newBindBlob})
				ui.Dynamic(func() {
					sw := iui.Switch(v.bindDownload, iui.SwitchOptions{Label: "Download remote vault on first sync"})
					ui.Text("Download remote vault on first sync").Style(s.FontSize(12), s.TextColor(iui.Dim))
					_ = sw
				})
			})
			ui.Dynamic(func() {
				if msg := v.bindError.Get(); msg != "" {
					iui.Note(iui.ToneDanger, msg)
				}
				if v.bindDownload.Get() {
					iui.Note(iui.ToneInfo, "The next sync replaces this vault's local data with the cloud copy. Only use this for a cloud vault you have not edited here.")
				}
				dialogActions("Cancel", func() { v.bindOpen.Set(false) }, "Save binding", iui.TonePrimary, v.submitBindVault, func() bool { return v.bindBusy.Get() })
			})
		})
	})
}

func (v *vaultUIState) importVaultDialog() {
	appDialog(v.importOpen, iui.DialogOptions{
		Title: "Import connections into a new vault", MaxWidth: 520,
		OnClose: func() { v.importOpen.Set(false) },
	}, func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
			ui.Text("MaidKit creates a new encrypted vault and imports the picked connection files into it. The current vault stays untouched.").Style(
				s.FontSize(iui.FontLabelSize), s.TextColor(iui.Dim), s.LineHeight(1.5),
			)
			iui.TextField(v.importName, iui.FieldOptions{Label: "Vault name"}).Style(s.Width(s.Fill))
			iui.TextField(v.importPass, iui.FieldOptions{Label: "Password", Password: true}).Style(s.Width(s.Fill))
			iui.TextField(v.importConf, iui.FieldOptions{Label: "Confirm password", Password: true}).Style(s.Width(s.Fill))
			iui.TextField(v.importPassphrase, iui.FieldOptions{
				Label: "Export passphrase (if protected)", Placeholder: "Optional", Password: true,
			}).Style(s.Width(s.Fill))
			ui.Dynamic(func() {
				if msg := v.importError.Get(); msg != "" {
					iui.Note(iui.ToneDanger, msg)
				}
				dialogActions("Cancel", func() { v.importOpen.Set(false) }, "Create and import", iui.TonePrimary, v.submitImportIntoNewVault, nil)
			})
		})
	})
}
