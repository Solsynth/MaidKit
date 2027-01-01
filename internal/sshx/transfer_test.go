package sshx

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestDescribeLocalPathSkipsSymlinks(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "nested"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "nested", "b.txt"), []byte("world!"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "a.txt"), filepath.Join(root, "link.txt")); err != nil {
		t.Fatal(err)
	}
	node, err := DescribeLocalPath(root)
	if err != nil {
		t.Fatal(err)
	}
	if !node.IsDir || node.TotalBytes() != 11 {
		t.Fatalf("node = %+v total=%d", node, node.TotalBytes())
	}
	var names []string
	for _, child := range node.Children {
		names = append(names, child.Name)
	}
	for _, name := range names {
		if name == "link.txt" {
			t.Fatalf("symlink uploaded: %v", names)
		}
	}
	if len(names) != 2 {
		t.Fatalf("children = %v", names)
	}
	file, err := DescribeLocalPath(filepath.Join(root, "a.txt"))
	if err != nil || file.IsDir || file.Length != 5 || file.TotalBytes() != 5 {
		t.Fatalf("file = %+v err=%v", file, err)
	}
}

func TestUploadTreeConflictAndDownload(t *testing.T) {
	root := t.TempDir()
	client := newPipeSFTPClient(t, root)
	src := t.TempDir()
	if err := os.MkdirAll(filepath.Join(src, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "docs", "readme.md"), []byte("tree"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "note.txt"), []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	node, err := DescribeLocalPath(src)
	if err != nil {
		t.Fatal(err)
	}
	remoteDir := filepath.Join(root, "uploaded")
	var progress []int64
	err = UploadNodeToSFTP(context.Background(), client, node, remoteDir, UploadOptions{
		Conflict: TransferOverwrite,
		OnProgress: func(n int64) {
			progress = append(progress, n)
		},
	})
	if err != nil {
		t.Fatalf("upload: %v", err)
	}
	if len(progress) == 0 || progress[len(progress)-1] != node.TotalBytes() {
		t.Fatalf("progress = %v total=%d", progress, node.TotalBytes())
	}
	got, err := ReadTextFile(client, JoinPath(remoteDir, "docs/readme.md"), 0)
	if err != nil || got != "tree" {
		t.Fatalf("readme = %q err=%v", got, err)
	}

	// Uploading the file again with rename conflict picks a unique name.
	fileNode, err := DescribeLocalPath(filepath.Join(src, "note.txt"))
	if err != nil {
		t.Fatal(err)
	}
	existing := filepath.Join(remoteDir, "note.txt")
	if err := UploadNodeToSFTP(context.Background(), client, fileNode, existing, UploadOptions{Conflict: TransferRename}); err != nil {
		t.Fatal(err)
	}
	if exists, _ := Exists(client, filepath.Join(remoteDir, "note (1).txt")); !exists {
		t.Fatal("renamed upload missing")
	}
	// Ask mode refuses to overwrite.
	if err := UploadNodeToSFTP(context.Background(), client, fileNode, existing, UploadOptions{Conflict: TransferAsk}); err == nil {
		t.Fatal("ask mode should report conflict")
	}

	// Download to a local directory.
	out := filepath.Join(t.TempDir(), "out", "note.txt")
	var downProgress int64
	if err := DownloadFileTo(context.Background(), client, existing, out, func(n int64) { downProgress = n }); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(out)
	if err != nil || string(data) != "hello" || downProgress != 5 {
		t.Fatalf("downloaded = %q progress=%d err=%v", data, downProgress, err)
	}
	bytes, err := DownloadFileBytes(context.Background(), client, existing, 0)
	if err != nil || string(bytes) != "hello" {
		t.Fatalf("bytes = %q err=%v", bytes, err)
	}
	if _, err := DownloadFileBytes(context.Background(), client, existing, 2); !errors.Is(err, ErrFileTooLarge) {
		t.Fatalf("limit err = %v", err)
	}
}
