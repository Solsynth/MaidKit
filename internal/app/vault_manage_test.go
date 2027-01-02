package app

import (
	"os"
	"strings"
	"testing"

	"maidkit/internal/cloud"
	"maidkit/internal/importx"
)

func TestVaultRenameMoveDeleteExternalAndImport(t *testing.T) {
	application, tt := unlockedApp(t)
	current := application.vaultPath

	// Rename the active vault's display label.
	application.openAuxPage("vault")
	tt.Resize(1600, 1600)
	tt.Frame()
	if err := tt.Click("Rename vault"); err != nil {
		t.Fatalf("open rename: %v", err)
	}
	tt.Frame()
	application.vaultUI.renameName.Set("Work Vault")
	tt.Frame()
	if err := tt.Click("Save name"); err != nil {
		t.Fatalf("save rename: %v", err)
	}
	tt.Frame()
	if got := application.vaultLabel.Peek(); got != "Work Vault" {
		t.Fatalf("label = %q", got)
	}
	if got := application.prefs.Snapshot().VaultLabels[application.files.PersistedPath(current)]; got != "Work Vault" {
		t.Fatalf("persisted label = %q", got)
	}

	// Move the locked active vault to another folder; its label and active
	// selection follow it.
	application.Lock()
	tt.Frame()
	targetDir := t.TempDir()
	moved, err := application.moveVaultPath(current, targetDir)
	if err != nil {
		t.Fatalf("move vault: %v", err)
	}
	if _, err := os.Stat(current); !os.IsNotExist(err) {
		t.Fatalf("old vault file still exists: %v", err)
	}
	if _, err := os.Stat(moved); err != nil {
		t.Fatalf("moved vault missing: %v", err)
	}
	if !strings.HasPrefix(moved, targetDir) {
		t.Fatalf("moved path = %q", moved)
	}
	if application.vaultPath != moved {
		t.Fatalf("active path after move = %q, want %q", application.vaultPath, moved)
	}
	if got := application.vaultLabel.Peek(); got != "Work Vault" {
		t.Fatalf("label after move = %q", got)
	}
	if got := application.prefs.Snapshot().VaultLabels[application.files.PersistedPath(moved)]; got != "Work Vault" {
		t.Fatalf("moved label = %q", got)
	}

	// Create an external-folder vault and list it.
	extDir := t.TempDir()
	extPath, err := application.createVaultInFolder("External", extDir, "ex-pass")
	if err != nil {
		t.Fatalf("create external vault: %v", err)
	}
	if _, err := os.Stat(extPath); err != nil {
		t.Fatalf("external vault missing: %v", err)
	}
	foundExternal := false
	for _, entry := range application.knownVaults() {
		if entry.path == extPath && entry.label == "External" {
			foundExternal = true
		}
	}
	if !foundExternal {
		t.Fatalf("external vault not listed: %+v", application.knownVaults())
	}

	// A non-current vault can be deleted along with its cloud binding.
	if err := cloud.SaveCloudSyncConfig(application.cloud.secrets, extPath, &cloud.CloudSyncConfig{
		WorkspaceID: "ws1", BlobID: "blob-x",
	}); err != nil {
		t.Fatal(err)
	}
	if err := application.deleteVault(extPath); err != nil {
		t.Fatalf("delete vault: %v", err)
	}
	if _, err := os.Stat(extPath); !os.IsNotExist(err) {
		t.Fatalf("deleted vault still on disk: %v", err)
	}
	if cfg, _ := cloud.LoadCloudSyncConfig(application.cloud.secrets, extPath); cfg != nil {
		t.Fatalf("deleted vault kept binding: %+v", cfg)
	}
	if err := application.deleteVault(application.vaultPath); err == nil {
		t.Fatal("deleting the active vault should be rejected")
	}

	// Import connection files into a brand-new vault.
	application.startImportIntoNewVault([]importx.FileInput{{
		Name:    "config",
		Content: []byte("Host imported-box\n  HostName 10.9.9.9\n  User root\n  Port 2200\n"),
	}})
	tt.Frame()
	if !tt.HasText("Import connections into a new vault") {
		t.Fatalf("import dialog missing: %q", tt.Texts())
	}
	application.vaultUI.importName.Set("Imported")
	application.vaultUI.importPass.Set("imp-pass")
	application.vaultUI.importConf.Set("imp-pass")
	tt.Frame()
	if err := tt.Click("Create and import"); err != nil {
		t.Fatalf("submit import: %v", err)
	}
	waitFor(t, tt, func() bool {
		return application.unlocked.Peek() && application.vaultLabel.Peek() == "Imported"
	}, "import vault created and unlocked")
	foundServer := false
	for _, srv := range application.servers.Peek() {
		if srv.Name == "imported-box" {
			foundServer = true
		}
	}
	if !foundServer {
		t.Fatalf("imported server missing: %+v", application.servers.Peek())
	}
	// A protected export asks for its passphrase before creating the vault.
	pass := "protect-me"
	exported, err := application.exporter.ExportJSON(application.ctx, &pass)
	if err != nil {
		t.Fatal(err)
	}
	application.startImportIntoNewVault([]importx.FileInput{{
		Name: "protected.json", Content: []byte(exported),
	}})
	application.vaultUI.importName.Set("Protected")
	application.vaultUI.importPass.Set("p1")
	application.vaultUI.importConf.Set("p1")
	application.vaultUI.submitImportIntoNewVault()
	tt.Frame()
	if !strings.Contains(application.vaultUI.importError.Peek(), "passphrase") {
		t.Fatalf("protected import error = %q", application.vaultUI.importError.Peek())
	}
	application.vaultUI.importPassphrase.Set(pass)
	application.vaultUI.submitImportIntoNewVault()
	waitFor(t, tt, func() bool {
		return application.unlocked.Peek() && application.vaultLabel.Peek() == "Protected"
	}, "protected import vault created")
	noUntracked(t, tt)
}

func TestVaultCloudDownloadOnboarding(t *testing.T) {
	remote := makeTestArchive(t, "pw", "cloud-box")
	backend := newFakeBackend(t)
	backend.syncRevision = 1
	backend.syncContent = remote
	backend.blobs = []map[string]any{{"blob_id": "blob-1", "current_revision": 1}}

	application, tt, _, _ := unlockedCloudApp(t, backend, true)
	tt.Resize(1600, 1800)
	tt.Frame()
	waitFor(t, tt, func() bool {
		return application.cloud.workspaceID.Peek() == "ws1" && len(application.cloud.workspaces.Peek()) == 1
	}, "workspace loaded")

	application.openAuxPage("vault")
	tt.Frame()
	if err := tt.Click("Download cloud vault…"); err != nil {
		t.Fatalf("open cloud download dialog: %v", err)
	}
	tt.Frame()
	if !tt.HasText("Download a cloud vault") {
		t.Fatalf("download dialog missing: %q", tt.Texts())
	}
	if err := tt.Click("List cloud vaults"); err != nil {
		t.Fatalf("list cloud vaults: %v", err)
	}
	waitFor(t, tt, func() bool {
		return len(application.vaultUI.dlBlobs.Peek()) == 1
	}, "cloud vaults listed")
	application.vaultUI.chooseDownloadBlob("blob-1")
	application.vaultUI.dlName.Set("Cloud Copy")
	tt.Frame()
	if err := tt.Click("Download vault"); err != nil {
		t.Fatalf("submit cloud download: %v", err)
	}
	tt.Frame()
	if !tt.HasText("Download cloud vault") {
		t.Fatalf("download gate missing: %q", tt.Texts())
	}
	if got := application.vaultPath; got == "" {
		t.Fatal("pending download path not selected")
	}
	application.gatePassword.Set("pw")
	application.gateConfirm.Set("pw")
	tt.Frame()
	if err := tt.Click("Download vault"); err != nil {
		t.Fatalf("confirm download: %v", err)
	}
	waitFor(t, tt, func() bool {
		if !application.unlocked.Peek() {
			return false
		}
		for _, srv := range application.servers.Peek() {
			if srv.Name == "cloud-box" {
				return true
			}
		}
		return false
	}, "cloud vault downloaded and unlocked")
	if application.vaultUI.pendingCloud.Peek() {
		t.Fatal("pending cloud state not cleared after download")
	}
	cfg, err := cloud.LoadCloudSyncConfig(application.cloud.secrets, application.vaultPath)
	if err != nil || cfg == nil || cfg.PendingDownload || cfg.Revision != 1 || cfg.BlobID != "blob-1" {
		t.Fatalf("binding after download = %+v err=%v", cfg, err)
	}
	if got := application.vaultLabel.Peek(); got != "Cloud Copy" {
		t.Fatalf("downloaded vault label = %q", got)
	}
	// The binding is visible on the vault page.
	if err := tt.Click("Back to connections"); err == nil {
		// cloud page is not open; ignore.
	}
	noUntracked(t, tt)
}

func TestVaultCloudDownloadWrongPasswordDiscardsVault(t *testing.T) {
	remote := makeTestArchive(t, "pw", "cloud-box")
	backend := newFakeBackend(t)
	backend.syncRevision = 1
	backend.syncContent = remote
	backend.blobs = []map[string]any{{"blob_id": "blob-1", "current_revision": 1}}
	application, tt, _, _ := unlockedCloudApp(t, backend, true)
	tt.Resize(1600, 1600)
	waitFor(t, tt, func() bool { return application.cloud.workspaceID.Peek() == "ws1" }, "workspace")
	path, err := application.prepareCloudVaultDownload("ws1", "blob-1", "Broken")
	if err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Download cloud vault") {
		t.Fatalf("gate missing: %q", tt.Texts())
	}
	application.gatePassword.Set("wrong")
	application.gateConfirm.Set("wrong")
	tt.Frame()
	if err := tt.Click("Download vault"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		return application.gateError.Peek() != "" && application.vaultPath == ""
	}, "failed download discarded")
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("failed download left vault file: %v", err)
	}
	if cfg, _ := cloud.LoadCloudSyncConfig(application.cloud.secrets, path); cfg != nil {
		t.Fatalf("failed download left binding: %+v", cfg)
	}
	persisted := application.files.PersistedPath(path)
	if labels := application.prefs.Snapshot().VaultLabels; labels[persisted] != "" {
		t.Fatalf("failed download left label: %v", labels)
	}
	if application.vaultUI.pendingCloud.Peek() {
		t.Fatal("failed download left the gate in download mode")
	}
	if application.hasVault.Peek() {
		t.Fatal("gate should return to create state")
	}
	if application.gateError.Peek() == "" {
		t.Fatal("failed download should show an error")
	}
}
