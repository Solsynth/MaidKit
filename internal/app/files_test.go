package app

import (
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"

	"maidkit/internal/model"
	"maidkit/internal/sshx"

	"src.solsynth.dev/islandui/iuf/ui"
)

func doubleClickFileRow(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	if err := tt.RightClick(label); err != nil {
		t.Fatalf("open file row menu %q: %v", label, err)
	}
	tt.Frame()
	if err := tt.ChooseMenuItem("Open"); err != nil {
		t.Fatalf("open file row %q: %v (menu %v)", label, err, tt.Menu())
	}
	tt.Frame()
}

// testSFTP is an in-process SSH server that serves one SFTP subsystem rooted
// at a local directory. It accepts password auth so the app's normal dialer
// and trust-on-first-use host-key pinning path can be exercised.
type testSFTP struct {
	root     string
	host     string
	port     int
	ln       net.Listener
	mu       sync.Mutex
	accepts  int
	conns    map[net.Conn]struct{}
	sshConns map[*ssh.ServerConn]struct{}
}

func startTestSFTP(t *testing.T, root string) *testSFTP {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	hostKey, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	config := &ssh.ServerConfig{
		PasswordCallback: func(meta ssh.ConnMetadata, password []byte) (*ssh.Permissions, error) {
			if meta.User() == "tester" && string(password) == "secret" {
				return nil, nil
			}
			return nil, errors.New("denied")
		},
	}
	config.AddHostKey(hostKey)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	host, portText, err := net.SplitHostPort(ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(portText)
	if err != nil {
		t.Fatal(err)
	}
	srv := &testSFTP{
		root:     root,
		host:     host,
		port:     port,
		ln:       ln,
		conns:    map[net.Conn]struct{}{},
		sshConns: map[*ssh.ServerConn]struct{}{},
	}
	t.Cleanup(func() {
		_ = ln.Close()
		srv.closeAll()
	})
	go func() {
		for {
			nc, err := ln.Accept()
			if err != nil {
				return
			}
			srv.mu.Lock()
			srv.accepts++
			srv.conns[nc] = struct{}{}
			srv.mu.Unlock()
			go srv.handle(nc, config)
		}
	}()
	return srv
}

func (s *testSFTP) handle(nc net.Conn, config *ssh.ServerConfig) {
	defer func() {
		_ = nc.Close()
		s.mu.Lock()
		delete(s.conns, nc)
		s.mu.Unlock()
	}()
	sconn, chans, reqs, err := ssh.NewServerConn(nc, config)
	if err != nil {
		return
	}
	s.mu.Lock()
	s.sshConns[sconn] = struct{}{}
	s.mu.Unlock()
	defer func() {
		_ = sconn.Close()
		s.mu.Lock()
		delete(s.sshConns, sconn)
		s.mu.Unlock()
	}()
	go ssh.DiscardRequests(reqs)
	for newChan := range chans {
		if newChan.ChannelType() != "session" {
			_ = newChan.Reject(ssh.UnknownChannelType, "unknown channel type")
			continue
		}
		ch, requests, err := newChan.Accept()
		if err != nil {
			continue
		}
		go s.handleSession(ch, requests)
	}
}

func (s *testSFTP) handleSession(ch ssh.Channel, requests <-chan *ssh.Request) {
	defer ch.Close()
	for req := range requests {
		if req.Type != "subsystem" {
			_ = req.Reply(false, nil)
			continue
		}
		var payload struct{ Name string }
		if err := ssh.Unmarshal(req.Payload, &payload); err != nil || payload.Name != "sftp" {
			_ = req.Reply(false, nil)
			continue
		}
		_ = req.Reply(true, nil)
		server, err := sftp.NewServer(ch, sftp.WithServerWorkingDirectory(s.root))
		if err != nil {
			return
		}
		_ = server.Serve()
		return
	}
}

func (s *testSFTP) acceptCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.accepts
}

func (s *testSFTP) activeCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.conns)
}

func (s *testSFTP) closeAll() {
	s.mu.Lock()
	conns := make([]net.Conn, 0, len(s.conns))
	for c := range s.conns {
		conns = append(conns, c)
	}
	s.mu.Unlock()
	for _, c := range conns {
		_ = c.Close()
	}
}

func addFileTestServer(t *testing.T, application *App, srv *testSFTP) model.Server {
	t.Helper()
	cred := model.NewPasswordCredential("secret")
	server, err := application.store.CreateServer(application.ctx, model.ServerDraft{
		Name: "files-box", Host: srv.host, Port: srv.port, Username: "tester",
		Credential: &cred, ConnectionType: model.ConnectionSSH,
	})
	if err != nil {
		t.Fatal(err)
	}
	application.refreshData()
	return server
}

func openFilesTabThroughUI(t *testing.T, tt interface {
	Click(string) error
	Frame()
}) {
	t.Helper()
	if err := tt.Click("Session actions"); err != nil {
		t.Fatalf("session actions: %v", err)
	}
	tt.Frame()
	if err := tt.Click("File manager"); err != nil {
		t.Fatalf("file manager: %v", err)
	}
	tt.Frame()
}

func filesConnCount(st *filesState) int {
	st.mu.Lock()
	defer st.mu.Unlock()
	return len(st.conns)
}

func waitFilesIdle(t *testing.T, tt interface {
	Frame()
	Texts() []string
}, application *App, cond func() bool, what string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		if !application.fileManager.loading.Peek() && cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s; entries = %+v texts = %q", what, application.fileManager.entries.Peek(), tt.Texts())
}

func waitFiles(t *testing.T, tt interface {
	Frame()
	Texts() []string
}, application *App, cond func() bool, what string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s; texts = %q", what, tt.Texts())
}

func entryNames(entries []sshx.FileEntry) []string {
	out := make([]string, 0, len(entries))
	for _, e := range entries {
		out = append(out, e.Name)
	}
	return out
}

func hasEntry(entries []sshx.FileEntry, name string) bool {
	for _, e := range entries {
		if e.Name == name {
			return true
		}
	}
	return false
}

func TestFilesBrowseEditSaveCreateRenameDelete(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "docs", "guide.md"), []byte("guide\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "notes.txt"), []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	srv := startTestSFTP(t, root)
	application, tt := unlockedApp(t)
	addFileTestServer(t, application, srv)
	openFilesTabThroughUI(t, tt)

	waitFilesIdle(t, tt, application, func() bool {
		return len(application.fileManager.entries.Peek()) == 2
	}, "initial listing")
	if got := entryNames(application.fileManager.entries.Peek()); len(got) != 2 || got[0] != "docs" || got[1] != "notes.txt" {
		t.Fatalf("initial entries = %v", got)
	}
	if !tt.HasText("docs") || !tt.HasText("notes.txt") {
		t.Fatalf("listing not shown: %q", tt.Texts())
	}
	noUntracked(t, tt)

	// Navigate into the folder and back up again.
	doubleClickFileRow(t, tt, "docs")
	waitFilesIdle(t, tt, application, func() bool {
		return application.fileManager.dir.Peek() == filepath.Join(filepath.Clean(root), "docs") &&
			hasEntry(application.fileManager.entries.Peek(), "guide.md")
	}, "docs listing")
	if !tt.HasText("guide.md") {
		t.Fatalf("docs listing missing guide.md: %q", tt.Texts())
	}
	if err := tt.Click("Up"); err != nil {
		t.Fatalf("go up: %v", err)
	}
	waitFilesIdle(t, tt, application, func() bool {
		return application.fileManager.dir.Peek() == filepath.Clean(root) &&
			hasEntry(application.fileManager.entries.Peek(), "notes.txt")
	}, "parent listing")
	noUntracked(t, tt)

	// Open a text file, edit it, and save it over SFTP.
	doubleClickFileRow(t, tt, "notes.txt")
	waitFiles(t, tt, application, func() bool {
		ed := application.fileManager.editor.Peek()
		return application.fileManager.editorOpen.Peek() && ed != nil && !ed.loading.Peek()
	}, "editor open")
	ed := application.fileManager.editor.Peek()
	if ed.content.Peek() != "hello\n" {
		t.Fatalf("editor content = %q", ed.content.Peek())
	}
	ed.content.Set("updated\n")
	tt.Frame()
	if err := tt.Click("Save file"); err != nil {
		t.Fatalf("save file: %v", err)
	}
	waitFiles(t, tt, application, func() bool {
		return !ed.saving.Peek() && !ed.dirty.Peek() && !application.fileManager.loading.Peek()
	}, "editor saved in place")
	waitFilesIdle(t, tt, application, func() bool { return true }, "settled listing")
	data, err := os.ReadFile(filepath.Join(root, "notes.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "updated\n" {
		t.Fatalf("saved content = %q", data)
	}
	noUntracked(t, tt)

	// Switch back to the file manager tab.
	if err := tt.Click("Files · files-box"); err != nil {
		t.Fatalf("switch back to files tab: %v", err)
	}
	tt.Frame()

	// New folder through the More actions menu and prompt dialog.
	if err := tt.Click("More actions"); err != nil {
		t.Fatalf("more actions: %v", err)
	}
	tt.Frame()
	if err := tt.Click("New folder"); err != nil {
		t.Fatalf("new folder: %v", err)
	}
	tt.Frame()
	application.fileManager.promptValue.Set("logs")
	tt.Frame()
	if err := tt.Click("Create"); err != nil {
		t.Fatalf("create folder: %v", err)
	}
	waitFilesIdle(t, tt, application, func() bool {
		return hasEntry(application.fileManager.entries.Peek(), "logs")
	}, "new folder listed")
	if info, err := os.Stat(filepath.Join(root, "logs")); err != nil || !info.IsDir() {
		t.Fatalf("logs folder not created: %v", err)
	}

	// New file: prompt for a name, edit in its own tab, save in place.
	if err := tt.Click("More actions"); err != nil {
		t.Fatalf("more actions: %v", err)
	}
	tt.Frame()
	if err := tt.Click("New file"); err != nil {
		t.Fatalf("new file: %v", err)
	}
	tt.Frame()
	application.fileManager.promptValue.Set("made.txt")
	tt.Frame()
	if err := tt.Click("Create"); err != nil {
		t.Fatalf("create file: %v", err)
	}
	tt.Frame()
	ed = application.fileManager.editor.Peek()
	if ed == nil || ed.loading.Peek() || ed.path != filepath.Join(filepath.Clean(root), "made.txt") {
		t.Fatalf("new file editor = %+v", ed)
	}
	ed.content.Set("created\n")
	tt.Frame()
	if err := tt.Click("Save file"); err != nil {
		t.Fatalf("save new file: %v", err)
	}
	waitFilesIdle(t, tt, application, func() bool {
		return !ed.saving.Peek() && !ed.dirty.Peek() &&
			hasEntry(application.fileManager.entries.Peek(), "made.txt")
	}, "new file saved")
	data, err = os.ReadFile(filepath.Join(root, "made.txt"))
	if err != nil || string(data) != "created\n" {
		t.Fatalf("made.txt = %q, %v", data, err)
	}

	// Switch back to the file manager tab to rename made.txt.
	if err := tt.Click("Files · files-box"); err != nil {
		t.Fatalf("switch back to files tab: %v", err)
	}
	tt.Frame()

	// Rename it.
	if err := tt.Click("Rename made.txt"); err != nil {
		t.Fatalf("rename made.txt: %v", err)
	}
	tt.Frame()
	application.fileManager.promptValue.Set("renamed.txt")
	tt.Frame()
	if err := tt.Click("Rename"); err != nil {
		t.Fatalf("confirm rename: %v", err)
	}
	waitFilesIdle(t, tt, application, func() bool {
		return hasEntry(application.fileManager.entries.Peek(), "renamed.txt")
	}, "renamed file listed")
	if _, err := os.Stat(filepath.Join(root, "made.txt")); !os.IsNotExist(err) {
		t.Fatalf("old name still exists: %v", err)
	}
	if data, err := os.ReadFile(filepath.Join(root, "renamed.txt")); err != nil || string(data) != "created\n" {
		t.Fatalf("renamed.txt = %q, %v", data, err)
	}

	// Delete with the shared confirm dialog.
	if err := tt.Click("Delete renamed.txt"); err != nil {
		t.Fatalf("delete renamed.txt: %v", err)
	}
	tt.Frame()
	if !application.confirmOpen.Peek() {
		t.Fatal("delete confirm dialog did not open")
	}
	if err := tt.Click("Delete"); err != nil {
		t.Fatalf("confirm delete: %v", err)
	}
	waitFilesIdle(t, tt, application, func() bool {
		return !hasEntry(application.fileManager.entries.Peek(), "renamed.txt")
	}, "file removed from listing")
	if _, err := os.Stat(filepath.Join(root, "renamed.txt")); !os.IsNotExist(err) {
		t.Fatalf("deleted file still exists: %v", err)
	}
	noUntracked(t, tt)
}

func TestFilesRejectsBinaryAndOversize(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "binary.dat"), []byte("abc\x00def"), 0o644); err != nil {
		t.Fatal(err)
	}
	large := make([]byte, 512*1024+1)
	for i := range large {
		large[i] = 'a'
	}
	if err := os.WriteFile(filepath.Join(root, "huge.txt"), large, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "small.txt"), []byte("ok\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	srv := startTestSFTP(t, root)
	application, tt := unlockedApp(t)
	addFileTestServer(t, application, srv)
	openFilesTabThroughUI(t, tt)
	waitFilesIdle(t, tt, application, func() bool {
		return len(application.fileManager.entries.Peek()) == 3
	}, "listing")

	doubleClickFileRow(t, tt, "binary.dat")
	waitFiles(t, tt, application, func() bool {
		ed := application.fileManager.editor.Peek()
		return application.fileManager.editorOpen.Peek() && ed != nil && !ed.loading.Peek()
	}, "binary preview opens")
	if ed := application.fileManager.editor.Peek(); ed == nil || ed.viewKind() != fileViewBinary {
		t.Fatalf("binary preview kind = %+v", ed)
	}
	if err := tt.Click("Close binary.dat · files-box"); err != nil {
		t.Fatalf("close binary preview tab: %v", err)
	}
	tt.Frame()
	if application.fileManager.editorOpen.Peek() {
		t.Fatal("binary preview tab did not close")
	}

	doubleClickFileRow(t, tt, "huge.txt")
	waitFiles(t, tt, application, func() bool {
		return strings.Contains(application.fileManager.errorMsg.Peek(), "512")
	}, "size rejection")
	if !tt.HasText("512") {
		t.Fatalf("size message not shown: %q", tt.Texts())
	}

	// A small text file still opens, and Cancel closes without saving.
	doubleClickFileRow(t, tt, "small.txt")
	waitFiles(t, tt, application, func() bool {
		ed := application.fileManager.editor.Peek()
		return application.fileManager.editorOpen.Peek() && ed != nil && !ed.loading.Peek()
	}, "small editor open")
	if got := application.fileManager.editor.Peek().content.Peek(); got != "ok\n" {
		t.Fatalf("small content = %q", got)
	}
	application.fileManager.editor.Peek().content.Set("changed\n")
	tt.Frame()
	if err := tt.Click("Close small.txt · files-box"); err != nil {
		t.Fatalf("close editor tab: %v", err)
	}
	tt.Frame()
	if !application.confirmOpen.Peek() {
		t.Fatal("closing dirty editor tab should ask for confirmation")
	}
	if action := application.confirmAction.Peek(); action != nil {
		action()
	}
	tt.Frame()
	if application.fileManager.editorOpen.Peek() {
		t.Fatal("closing editor tab did not close the editor")
	}
	noUntracked(t, tt)
}

func TestFilesReusesReconnectsAndResetsOnLock(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "notes.txt"), []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	srv := startTestSFTP(t, root)
	application, tt := unlockedApp(t)
	addFileTestServer(t, application, srv)
	openFilesTabThroughUI(t, tt)
	waitFilesIdle(t, tt, application, func() bool {
		return hasEntry(application.fileManager.entries.Peek(), "notes.txt")
	}, "initial listing")
	if n := srv.acceptCount(); n != 1 {
		t.Fatalf("accepts after first listing = %d, want 1", n)
	}

	// Refresh reuses the cached connection.
	if err := tt.Click("Refresh"); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	waitFilesIdle(t, tt, application, func() bool {
		return hasEntry(application.fileManager.entries.Peek(), "notes.txt")
	}, "refreshed listing")
	if n := srv.acceptCount(); n != 1 {
		t.Fatalf("accepts after refresh = %d, want 1 (reused)", n)
	}

	// Drop the server-side connection: the next refresh reconnects and retries.
	srv.closeAll()
	waitFiles(t, tt, application, func() bool { return srv.activeCount() == 0 }, "server connections closed")
	if err := tt.Click("Refresh"); err != nil {
		t.Fatalf("refresh after drop: %v", err)
	}
	waitFilesIdle(t, tt, application, func() bool {
		return hasEntry(application.fileManager.entries.Peek(), "notes.txt")
	}, "reconnected listing")
	if n := srv.acceptCount(); n < 2 {
		t.Fatalf("accepts after reconnect = %d, want at least 2", n)
	}
	if msg := application.fileManager.errorMsg.Peek(); msg != "" {
		t.Fatalf("unexpected error after reconnect: %q", msg)
	}

	// Locking the vault closes the cached connection and clears the state.
	application.Lock()
	tt.Frame()
	if got := filesConnCount(application.fileManager); got != 0 {
		t.Fatalf("connections after lock = %d", got)
	}
	if application.fileManager.serverSel.Peek() != "" || application.fileManager.dir.Peek() != "" ||
		len(application.fileManager.entries.Peek()) != 0 || application.fileManager.editorOpen.Peek() {
		t.Fatalf("file manager state survived lock: sel=%q dir=%q entries=%d",
			application.fileManager.serverSel.Peek(), application.fileManager.dir.Peek(),
			len(application.fileManager.entries.Peek()))
	}
	waitFiles(t, tt, application, func() bool { return srv.activeCount() == 0 }, "connection closed on lock")

	// Unlock and browse again to prove the reset state reconnects cleanly.
	application.gatePassword.Set("pw")
	tt.Frame()
	if err := tt.Click("Unlock"); err != nil {
		t.Fatalf("unlock: %v", err)
	}
	tt.Frame()
	openFilesTabThroughUI(t, tt)
	waitFilesIdle(t, tt, application, func() bool {
		return hasEntry(application.fileManager.entries.Peek(), "notes.txt")
	}, "listing after unlock")
	if n := srv.acceptCount(); n < 3 {
		t.Fatalf("accepts after unlock = %d, want at least 3", n)
	}
	noUntracked(t, tt)
}
