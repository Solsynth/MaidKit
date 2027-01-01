package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFileManagerUploadDownloadAndConflict(t *testing.T) {
	root := t.TempDir()
	srv := startTestSFTP(t, root)
	application, tt := unlockedApp(t)
	addFileTestServer(t, application, srv)
	openFilesTabThroughUI(t, tt)
	waitFilesIdle(t, tt, application, func() bool {
		return application.fileManager.dir.Peek() != ""
	}, "file manager ready")

	srcDir := t.TempDir()
	src := filepath.Join(srcDir, "hello.txt")
	if err := os.WriteFile(src, []byte("uploaded-body"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Upload"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	st := application.fileManager
	if !st.transferOpen.Peek() || st.transferKind.Peek() != "upload" {
		t.Fatalf("upload dialog not open: %+v", st.transferOpen.Peek())
	}
	st.transferSource.Set(src)
	tt.Frame()
	if err := tt.Click("Upload now"); err != nil {
		t.Fatal(err)
	}
	waitFiles(t, tt, application, func() bool { return !st.transferOpen.Peek() && !st.transferBusy.Peek() }, "upload complete")
	data, err := os.ReadFile(filepath.Join(root, "hello.txt"))
	if err != nil || string(data) != "uploaded-body" {
		t.Fatalf("uploaded = %q err=%v", data, err)
	}
	waitFilesIdle(t, tt, application, func() bool { return hasEntry(st.entries.Peek(), "hello.txt") }, "listing after upload")

	// Upload again with the default rename conflict mode.
	if err := tt.Click("Upload"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	st.transferSource.Set(src)
	st.transferConflict.Set("rename")
	tt.Frame()
	if err := tt.Click("Upload now"); err != nil {
		t.Fatal(err)
	}
	waitFiles(t, tt, application, func() bool { return !st.transferOpen.Peek() && !st.transferBusy.Peek() }, "renamed upload")
	if _, err := os.Stat(filepath.Join(root, "hello (1).txt")); err != nil {
		t.Fatalf("renamed file missing: %v", err)
	}
	waitFilesIdle(t, tt, application, func() bool { return hasEntry(st.entries.Peek(), "hello (1).txt") }, "listing after renamed upload")

	// Download the file to a local destination.
	if err := tt.Click("Download hello (1).txt"); err != nil {
		t.Fatalf("click download: %v", err)
	}
	tt.Frame()
	if st.transferKind.Peek() != "download" || !strings.HasSuffix(st.transferRemote.Peek(), "hello (1).txt") {
		t.Fatalf("download dialog = kind %q remote %q", st.transferKind.Peek(), st.transferRemote.Peek())
	}
	dest := filepath.Join(t.TempDir(), "downloaded.txt")
	st.transferDest.Set(dest)
	tt.Frame()
	if err := tt.Click("Download now"); err != nil {
		t.Fatal(err)
	}
	waitFiles(t, tt, application, func() bool { return !st.transferOpen.Peek() && !st.transferBusy.Peek() }, "download complete")
	got, err := os.ReadFile(dest)
	if err != nil || string(got) != "uploaded-body" {
		t.Fatalf("downloaded = %q err=%v", got, err)
	}
}
