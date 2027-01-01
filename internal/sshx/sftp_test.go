package sshx

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"testing"

	"github.com/pkg/sftp"
)

func newPipeSFTPClient(t *testing.T, root string) *sftp.Client {
	t.Helper()
	cr, cw := net.Pipe()
	srv, err := sftp.NewServer(cw, sftp.WithServerWorkingDirectory(root))
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = srv.Serve() }()
	client, err := sftp.NewClientPipe(cr, cr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = client.Close()
		_ = cr.Close()
		_ = srv.Close()
	})
	return client
}

func TestJoinPathParentPathAndResolveDir(t *testing.T) {
	cases := []struct{ dir, name, want string }{
		{"/home/me", "docs", "/home/me/docs"},
		{"/home/me/", "notes.txt", "/home/me/notes.txt"},
		{"", "a.txt", "a.txt"},
		{"/home/me", "/etc/hosts", "/etc/hosts"},
		{"/home/me", "../root", "/home/root"},
	}
	for _, tc := range cases {
		if got := JoinPath(tc.dir, tc.name); got != tc.want {
			t.Errorf("JoinPath(%q, %q) = %q, want %q", tc.dir, tc.name, got, tc.want)
		}
	}
	parents := map[string]string{
		"/home/me": "/home",
		"/a":       "/",
		"/":        "/",
		"":         "",
	}
	for dir, want := range parents {
		if got := ParentPath(dir); got != want {
			t.Errorf("ParentPath(%q) = %q, want %q", dir, got, want)
		}
	}
}

func TestLooksBinary(t *testing.T) {
	if LooksBinary(nil) {
		t.Fatal("empty data should not look binary")
	}
	if LooksBinary([]byte("hello\tworld\r\n")) {
		t.Fatal("plain text should not look binary")
	}
	if !LooksBinary([]byte("abc\x00def")) {
		t.Fatal("NUL byte should look binary")
	}
	controls := []byte{0x01, 0x02, 0x03, 0x04, 'a', 'b', 'c', 'd', 'e', 'f'}
	if !LooksBinary(controls) {
		t.Fatal("many control bytes should look binary")
	}
}

func TestListDirSortsAndResolvesSymlinks(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "zdir"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "b.txt"), []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "A.txt"), []byte("hi"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("docs", filepath.Join(root, "linkdir")); err != nil {
		t.Fatal(err)
	}
	client := newPipeSFTPClient(t, root)
	home, err := HomeDir(client)
	if err != nil {
		t.Fatal(err)
	}
	if home != filepath.Clean(root) {
		t.Fatalf("HomeDir = %q, want %q", home, filepath.Clean(root))
	}
	entries, err := ListDir(client, home)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name)
	}
	want := []string{"docs", "linkdir", "zdir", "A.txt", "b.txt"}
	if len(names) != len(want) {
		t.Fatalf("names = %v, want %v", names, want)
	}
	for i := range want {
		if names[i] != want[i] {
			t.Fatalf("names = %v, want %v", names, want)
		}
	}
	byName := map[string]FileEntry{}
	for _, e := range entries {
		byName[e.Name] = e
	}
	if e := byName["docs"]; !e.IsDir || e.IsSymlink {
		t.Fatalf("docs entry = %+v", e)
	}
	if e := byName["linkdir"]; !e.IsDir || !e.IsSymlink {
		t.Fatalf("linkdir entry = %+v", e)
	}
	if e := byName["b.txt"]; e.IsDir || e.IsSymlink || e.Size != 5 {
		t.Fatalf("b.txt entry = %+v", e)
	}
}

func TestReadWriteTextAndRejections(t *testing.T) {
	root := t.TempDir()
	client := newPipeSFTPClient(t, root)

	note := filepath.Join(root, "note.txt")
	if err := WriteFile(client, note, []byte("hello\n")); err != nil {
		t.Fatal(err)
	}
	got, err := ReadTextFile(client, note, 0)
	if err != nil {
		t.Fatal(err)
	}
	if got != "hello\n" {
		t.Fatalf("ReadTextFile = %q", got)
	}
	if _, err := ReadTextFile(client, note, 4); !errors.Is(err, ErrFileTooLarge) {
		t.Fatalf("small limit error = %v", err)
	}

	binaryPath := filepath.Join(root, "data.bin")
	if err := WriteFile(client, binaryPath, []byte("abc\x00def")); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadTextFile(client, binaryPath, 0); !errors.Is(err, ErrBinaryFile) {
		t.Fatalf("binary error = %v", err)
	}

	invalidPath := filepath.Join(root, "bad.txt")
	if err := WriteFile(client, invalidPath, []byte{0xff, 0xfe, 0xfd}); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadTextFile(client, invalidPath, 0); !errors.Is(err, ErrBinaryFile) {
		t.Fatalf("invalid UTF-8 error = %v", err)
	}

	largePath := filepath.Join(root, "large.txt")
	large := make([]byte, MaxEditableTextBytes+1)
	for i := range large {
		large[i] = 'a'
	}
	if err := WriteFile(client, largePath, large); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadTextFile(client, largePath, 0); !errors.Is(err, ErrFileTooLarge) {
		t.Fatalf("large file error = %v", err)
	}
}

func TestMkdirRenameRemoveAndResolve(t *testing.T) {
	root := t.TempDir()
	client := newPipeSFTPClient(t, root)

	home, err := HomeDir(client)
	if err != nil {
		t.Fatal(err)
	}
	resolved, err := ResolveDir(client, home, "sub")
	if err != nil {
		t.Fatal(err)
	}
	if resolved != JoinPath(home, "sub") {
		t.Fatalf("ResolveDir relative = %q", resolved)
	}
	if resolved, err := ResolveDir(client, home, "/etc"); err != nil || resolved != "/etc" {
		t.Fatalf("ResolveDir absolute = %q, %v", resolved, err)
	}
	fromEmpty, err := ResolveDir(client, "", "")
	if err != nil || fromEmpty != home {
		t.Fatalf("ResolveDir home = %q, %v", fromEmpty, err)
	}

	dir := filepath.Join(root, "docs")
	if err := Mkdir(client, dir); err != nil {
		t.Fatal(err)
	}
	ok, err := Exists(client, dir)
	if err != nil || !ok {
		t.Fatalf("Exists(%q) = %v, %v", dir, ok, err)
	}
	renamed := filepath.Join(root, "moved")
	if err := Rename(client, dir, renamed); err != nil {
		t.Fatal(err)
	}
	if ok, _ := Exists(client, dir); ok {
		t.Fatal("old directory still exists after rename")
	}
	if ok, _ := Exists(client, renamed); !ok {
		t.Fatal("renamed directory missing")
	}
	info, err := Stat(client, renamed)
	if err != nil || !info.IsDir {
		t.Fatalf("Stat(dir) = %+v, %v", info, err)
	}
	if err := Remove(client, renamed); err != nil {
		t.Fatal(err)
	}
	if ok, _ := Exists(client, renamed); ok {
		t.Fatal("directory still exists after remove")
	}

	file := filepath.Join(root, "f.txt")
	if err := WriteFile(client, file, []byte("x")); err != nil {
		t.Fatal(err)
	}
	if err := Remove(client, file); err != nil {
		t.Fatal(err)
	}
	if ok, _ := Exists(client, file); ok {
		t.Fatal("file still exists after remove")
	}
}
