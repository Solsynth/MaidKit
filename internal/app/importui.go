package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"maidkit/internal/importx"
	"maidkit/internal/model"

	"src.solsynth.dev/islandui/iuf"
	"src.solsynth.dev/islandui/iuf/blueprints/iui"
	"src.solsynth.dev/islandui/iuf/ui"
)

type importCandidateUI struct {
	connection importx.ImportedConnection
	existing   *model.Server
	selected   *ui.Signal[bool]
}

type importDialogState struct {
	files       []importx.FileInput
	needsPass   *ui.Signal[bool]
	passphrase  *ui.Signal[string]
	candidates  *ui.Signal[[]*importCandidateUI]
	errorMsg    *ui.Signal[string]
	firstError  *ui.Signal[string]
	sourceLabel string
}

type exportDialogState struct {
	format     *ui.Signal[string] // json-redacted | json-protected | csv
	passphrase *ui.Signal[string]
	errorMsg   *ui.Signal[string]
}

type backupDialogState struct {
	mode       *ui.Signal[string] // export | import
	passphrase *ui.Signal[string]
	sourcePath string
	sourceName string
	errorMsg   *ui.Signal[string]
}

// importConnections picks files and opens the import review dialog.
func (a *App) importConnections() {
	if a.store == nil {
		return
	}
	paths, err := iuf.Dialog.Open(iuf.OpenDialogOptions{
		Title:    "Import connections",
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
	a.beginImport(files)
}

func (a *App) beginImport(files []importx.FileInput) {
	state := &importDialogState{
		files:       files,
		needsPass:   ui.NewSignal(false),
		passphrase:  ui.NewSignal(""),
		candidates:  ui.NewSignalFunc[[]*importCandidateUI](nil, nil),
		errorMsg:    ui.NewSignal(""),
		firstError:  ui.NewSignal(""),
		sourceLabel: fileLabel(files),
	}
	a.importState.Set(state)
	a.importOpen.Set(true)
	// Try parsing without a passphrase first.
	result := a.importer.PreviewFiles(a.ctx, files, nil)
	a.applyImportPreview(state, result)
}

func fileLabel(files []importx.FileInput) string {
	if len(files) == 1 {
		return files[0].Name
	}
	return fmt.Sprintf("%d files", len(files))
}

func (a *App) applyImportPreview(state *importDialogState, result importx.PreviewFilesResult) {
	if result.Aborted {
		state.errorMsg.Set("Import cancelled.")
		return
	}
	if result.FirstError != nil && len(result.Candidates) == 0 {
		if isPassphraseError(result.FirstError) {
			state.needsPass.Set(true)
			state.errorMsg.Set("This export contains encrypted secrets. Enter its passphrase.")
			return
		}
		state.errorMsg.Set(friendlyError(result.FirstError))
		return
	}
	items := make([]*importCandidateUI, 0, len(result.Candidates))
	for _, c := range result.Candidates {
		item := &importCandidateUI{
			connection: c.Connection,
			existing:   c.Existing,
			selected:   ui.NewSignal(c.Existing == nil),
		}
		items = append(items, item)
	}
	state.candidates.Set(items)
	state.needsPass.Set(false)
	if result.FirstError != nil {
		state.firstError.Set(friendlyError(result.FirstError))
	} else {
		state.firstError.Set("")
	}
	if len(items) == 0 {
		state.errorMsg.Set("No connections were found in the selected files.")
	} else {
		state.errorMsg.Set("")
	}
}

func isPassphraseError(err error) bool {
	return err == importx.ErrSecretsLocked || err == importx.ErrSecretsPassphrase ||
		strings.Contains(err.Error(), "passphrase") || strings.Contains(err.Error(), "encrypted secrets")
}

func (a *App) submitImportPassphrase() {
	state := a.importState.Peek()
	if state == nil {
		return
	}
	pass := state.passphrase.Peek()
	result := a.importer.PreviewFiles(a.ctx, state.files, func() (string, bool) {
		return pass, true
	})
	if result.FirstError != nil && len(result.Candidates) == 0 && isPassphraseError(result.FirstError) {
		state.errorMsg.Set("The passphrase is incorrect.")
		return
	}
	a.applyImportPreview(state, result)
}

func (a *App) confirmImport() {
	state := a.importState.Peek()
	if state == nil {
		return
	}
	items := state.candidates.Peek()
	selected := make([]importx.Candidate, 0, len(items))
	for _, item := range items {
		if item.selected.Peek() {
			selected = append(selected, importx.Candidate{
				Connection: item.connection,
				Existing:   item.existing,
			})
		}
	}
	if len(selected) == 0 {
		state.errorMsg.Set("Select at least one connection to import.")
		return
	}
	created, err := a.importer.Import(a.ctx, selected)
	if err != nil {
		state.errorMsg.Set(friendlyError(err))
		return
	}
	a.importOpen.Set(false)
	a.importState.Set(nil)
	a.refreshData()
	a.notify(iui.ToneSuccess, fmt.Sprintf("Imported %d connection%s", created, plural(created)))
}

// --- export connections ---

func (a *App) openExportDialog() {
	if a.store == nil {
		return
	}
	a.exportState.Set(&exportDialogState{
		format:     ui.NewSignal("json-redacted"),
		passphrase: ui.NewSignal(""),
		errorMsg:   ui.NewSignal(""),
	})
	a.exportOpen.Set(true)
}

func (a *App) confirmExportConnections() {
	state := a.exportState.Peek()
	if state == nil {
		return
	}
	format := state.format.Peek()
	var content string
	var ext string
	var err error
	passphrase := state.passphrase.Peek()
	if format == "json-protected" && passphrase == "" {
		state.errorMsg.Set("Enter a passphrase to protect the exported secrets.")
		return
	}
	switch format {
	case "csv":
		content, err = a.exporter.ExportCSV(a.ctx)
		ext = "csv"
	case "json-protected":
		content, err = a.exporter.ExportJSON(a.ctx, &passphrase)
		ext = "json"
	default:
		content, err = a.exporter.ExportJSON(a.ctx, nil)
		ext = "json"
	}
	if err != nil {
		state.errorMsg.Set(friendlyError(err))
		return
	}
	stamp := a.now().UTC().Format("20060102-150405")
	name := fmt.Sprintf("maidkit-connections-%s.%s", stamp, ext)
	path, err := iuf.Dialog.Save(iuf.SaveDialogOptions{
		Title:       "Export connections",
		DefaultPath: name,
		Filters:     []iuf.FileFilter{{Name: strings.ToUpper(ext), Extensions: []string{ext}}},
	})
	if err != nil {
		state.errorMsg.Set(err.Error())
		return
	}
	if path == "" {
		return
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		state.errorMsg.Set(friendlyError(err))
		return
	}
	_, _ = a.store.AddHistory(a.ctx, model.HistoryEntry{
		Kind: model.HistoryExport, Title: "Exported connections",
		Detail: fmt.Sprintf("%s (%s)", filepath.Base(path), format), Success: true,
	})
	a.refreshData()
	a.exportOpen.Set(false)
	a.exportState.Set(nil)
	a.notify(iui.ToneSuccess, "Connections exported to "+filepath.Base(path))
}

// --- backup (.mkb) ---

func (a *App) openBackupExport() {
	if a.store == nil {
		return
	}
	a.backupState.Set(&backupDialogState{
		mode:       ui.NewSignal("export"),
		passphrase: ui.NewSignal(""),
		errorMsg:   ui.NewSignal(""),
	})
	a.backupOpen.Set(true)
}

func (a *App) confirmBackupExport() {
	state := a.backupState.Peek()
	if state == nil {
		return
	}
	password := state.passphrase.Peek()
	if password == "" {
		state.errorMsg.Set("Enter a passphrase to encrypt the backup.")
		return
	}
	archive, err := a.backup.ExportArchive(a.ctx, password)
	if err != nil {
		state.errorMsg.Set(friendlyError(err))
		return
	}
	stamp := a.now().UTC().Format("20060102-150405")
	name := fmt.Sprintf("maidkit-backup-%s.mkb", stamp)
	path, err := iuf.Dialog.Save(iuf.SaveDialogOptions{
		Title:       "Export vault backup",
		DefaultPath: name,
		Filters:     []iuf.FileFilter{{Name: "MaidKit backup", Extensions: []string{"mkb"}}},
	})
	if err != nil {
		state.errorMsg.Set(err.Error())
		return
	}
	if path == "" {
		return
	}
	if err := os.WriteFile(path, []byte(archive), 0o600); err != nil {
		state.errorMsg.Set(friendlyError(err))
		return
	}
	_, _ = a.store.AddHistory(a.ctx, model.HistoryEntry{
		Kind: model.HistoryExport, Title: "Exported vault backup",
		Detail: filepath.Base(path), Success: true,
	})
	a.refreshData()
	a.backupOpen.Set(false)
	a.backupState.Set(nil)
	a.notify(iui.ToneSuccess, "Backup saved to "+filepath.Base(path))
}

func (a *App) importBackup() {
	if a.store == nil {
		return
	}
	paths, err := iuf.Dialog.Open(iuf.OpenDialogOptions{
		Title: "Import vault backup",
		Filters: []iuf.FileFilter{
			{Name: "MaidKit backup", Extensions: []string{"mkb"}},
			{Name: "All files", Extensions: []string{"*"}},
		},
	})
	if err != nil {
		a.notify(iui.ToneDanger, err.Error())
		return
	}
	if len(paths) == 0 {
		return
	}
	a.backupState.Set(&backupDialogState{
		mode:       ui.NewSignal("import"),
		passphrase: ui.NewSignal(""),
		sourcePath: paths[0],
		sourceName: filepath.Base(paths[0]),
		errorMsg:   ui.NewSignal(""),
	})
	a.backupOpen.Set(true)
}

func (a *App) confirmBackupImport() {
	state := a.backupState.Peek()
	if state == nil {
		return
	}
	password := state.passphrase.Peek()
	if password == "" {
		state.errorMsg.Set("Enter the backup's passphrase.")
		return
	}
	data, err := os.ReadFile(state.sourcePath)
	if err != nil {
		state.errorMsg.Set(err.Error())
		return
	}
	if err := a.backup.ImportArchive(a.ctx, string(data), password); err != nil {
		if err == importx.ErrSecretsPassphrase {
			state.errorMsg.Set("The passphrase is incorrect.")
		} else {
			state.errorMsg.Set(friendlyError(err))
		}
		return
	}
	a.backupOpen.Set(false)
	a.backupState.Set(nil)
	a.refreshData()
	a.notify(iui.ToneSuccess, "Backup imported")
}

// --- vault file import ---

func (a *App) importVaultFile() {
	paths, err := iuf.Dialog.Open(iuf.OpenDialogOptions{
		Title: "Import vault file",
		Filters: []iuf.FileFilter{
			{Name: "MaidKit vault", Extensions: []string{"maidkit", "sqlite", "db"}},
			{Name: "All files", Extensions: []string{"*"}},
		},
	})
	if err != nil {
		a.notify(iui.ToneDanger, err.Error())
		return
	}
	if len(paths) == 0 {
		return
	}
	a.importVaultPath(paths[0])
}

func (a *App) importVaultPath(source string) {
	target, err := a.files.ImportFile(a.ctx, source)
	if err != nil {
		a.notify(iui.ToneDanger, "Could not import the vault: "+err.Error())
		return
	}
	if err := a.validateVaultFile(target); err != nil {
		a.notify(iui.ToneDanger, "Not a MaidKit vault: "+err.Error())
		return
	}
	a.closeAllSessions()
	a.unlocked.Set(false)
	a.clearData()
	a.pendingImport = source
	if err := a.openVault(target, false); err != nil {
		a.pendingImport = ""
		a.notify(iui.ToneDanger, "Not a MaidKit vault: "+err.Error())
		return
	}
	if a.createVaultOpen.Peek() {
		a.createVaultOpen.Set(false)
	}
	a.notify(iui.ToneInfo, "Vault imported. Unlock it with its password.")
}

// createVaultFromDialog creates a vault from the Vaults page dialog.
func (a *App) createVaultFromDialog() {
	name := strings.TrimSpace(a.createVaultName.Peek())
	password := a.createVaultPass.Peek()
	confirm := a.createVaultConfirm.Peek()
	switch {
	case name == "":
		a.createVaultError.Set("Enter a vault name.")
		return
	case password == "":
		a.createVaultError.Set("Enter a password.")
		return
	case password != confirm:
		a.createVaultError.Set("The passwords do not match.")
		return
	}
	if err := a.createVault(name, password); err != nil {
		a.createVaultError.Set(err.Error())
		return
	}
	a.createVaultError.Set("")
	a.createVaultPass.Set("")
	a.createVaultConfirm.Set("")
	a.createVaultOpen.Set(false)
	a.notify(iui.ToneSuccess, "Vault \""+name+"\" created")
}

func (a *App) changeVaultPassword() {
	if a.vault == nil || !a.vault.IsUnlocked() {
		return
	}
	password := a.changePassNew.Peek()
	if password == "" {
		a.changePassError.Set("Enter a new password.")
		return
	}
	if password != a.changePassConfirm.Peek() {
		a.changePassError.Set("The passwords do not match.")
		return
	}
	if err := a.vault.ChangePassword(a.ctx, password); err != nil {
		a.changePassError.Set(friendlyError(err))
		return
	}
	_, _ = a.store.AddHistory(a.ctx, model.HistoryEntry{
		Kind: model.HistoryVault, Title: "Changed vault password",
		Detail: "Vault key re-wrapped", Success: true,
	})
	a.refreshData()
	a.changePassOpen.Set(false)
	a.changePassNew.Set("")
	a.changePassConfirm.Set("")
	a.changePassError.Set("")
	a.notify(iui.ToneSuccess, "Vault password changed")
}

func (a *App) clearHistory() {
	if a.store == nil {
		return
	}
	_ = a.store.ClearHistory(a.ctx, "")
	a.refreshData()
	a.notify(iui.ToneNeutral, "Activity history cleared")
}

func (a *App) clearCommands() {
	if a.store == nil {
		return
	}
	_ = a.store.ClearCommands(a.ctx, nil)
	a.refreshData()
	a.notify(iui.ToneNeutral, "Command history cleared")
}

func (a *App) clearImportHistory() {
	if a.store == nil {
		return
	}
	_ = a.store.Vault().DeleteImportHistory(a.ctx)
	a.refreshData()
	a.notify(iui.ToneNeutral, "Import history cleared")
}
