package app

import (
	"os"
	"path/filepath"
	"testing"

	"maidkit/internal/settings"
	"maidkit/internal/sshx"
)

func TestFileManagerUploadDownloadAndConflict(t *testing.T) {
	root := t.TempDir()
	srv := startTestSFTP(t, root)
	application, tt := unlockedApp(t)
	srvModel := addFileTestServer(t, application, srv)
	openFilesTabThroughUI(t, tt)
	waitFilesIdle(t, tt, application, func() bool {
		return application.fileManager.dir.Peek() != ""
	}, "file manager ready")
	st := application.fileManager

	srcDir := t.TempDir()
	src := filepath.Join(srcDir, "hello.txt")
	if err := os.WriteFile(src, []byte("uploaded-body"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Upload into the browsed directory through the queue.
	application.filesUploadPathsTo(srvModel, []string{src}, root)
	waitFiles(t, tt, application, func() bool {
		_, err := os.Stat(filepath.Join(root, "hello.txt"))
		return err == nil && !st.tasks.busy()
	}, "upload complete")
	data, err := os.ReadFile(filepath.Join(root, "hello.txt"))
	if err != nil || string(data) != "uploaded-body" {
		t.Fatalf("uploaded = %q err=%v", data, err)
	}
	waitFilesIdle(t, tt, application, func() bool { return hasEntry(st.entries.Peek(), "hello.txt") }, "listing after upload")

	// The default conflict mode renames the new copy.
	application.filesUploadPathsTo(srvModel, []string{src}, root)
	waitFiles(t, tt, application, func() bool {
		_, err := os.Stat(filepath.Join(root, "hello (1).txt"))
		return err == nil && !st.tasks.busy()
	}, "renamed upload")
	waitFilesIdle(t, tt, application, func() bool { return hasEntry(st.entries.Peek(), "hello (1).txt") }, "listing after renamed upload")

	// Ask mode opens the conflict dialog and applies the chosen overwrite.
	if err := application.prefs.SetString(settings.KeyTransferConflictMode, string(settings.ConflictAsk)); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(src, []byte("updated-body"), 0o644); err != nil {
		t.Fatal(err)
	}
	application.filesUploadPathsTo(srvModel, []string{src}, root)
	waitFiles(t, tt, application, func() bool { return st.conflictOpen.Peek() }, "conflict dialog")
	if !tt.HasText("File already exists") {
		t.Fatalf("conflict dialog text missing: %q", tt.Texts())
	}
	if err := tt.Click("Overwrite"); err != nil {
		t.Fatalf("overwrite conflict: %v", err)
	}
	waitFiles(t, tt, application, func() bool {
		data, readErr := os.ReadFile(filepath.Join(root, "hello.txt"))
		return readErr == nil && string(data) == "updated-body" && !st.tasks.busy()
	}, "overwritten upload")

	// Download the renamed copy to a specific local path.
	dest := filepath.Join(t.TempDir(), "downloaded.txt")
	entry := filesClipboardEntryFor(srvModel, root, sshx.FileEntry{Name: "hello (1).txt", Size: int64(len("uploaded-body"))})
	application.fileQueueDownloadAs(entry, dest)
	waitFiles(t, tt, application, func() bool {
		_, err := os.Stat(dest)
		return err == nil && !st.tasks.busy()
	}, "download complete")
	got, err := os.ReadFile(dest)
	if err != nil || string(got) != "uploaded-body" {
		t.Fatalf("downloaded = %q err=%v", got, err)
	}
}
