package app

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/pkg/sftp"

	"maidkit/internal/model"
	"maidkit/internal/sshx"
)

// fileExternalSync is one remote file mirrored to a local temporary copy and
// watched while an external desktop editor works on it.
type fileExternalSync struct {
	mu         sync.Mutex
	localPath  string
	mirrorDir  string
	lastSynced string
	suppress   string
	pending    string
	hasPending bool
	stopped    bool
	stopCh     chan struct{}
}

// externalSession returns ed's active mirror session, if any.
func (ed *fileEditor) externalSession() *fileExternalSync {
	if ed == nil {
		return nil
	}
	ed.extMu.Lock()
	defer ed.extMu.Unlock()
	return ed.external
}

// filesOpenExternalEntry opens a remote file in its editor tab and mirrors
// it to a temp copy for the system's external editor.
func (a *App) filesOpenExternalEntry(srv model.Server, dir string, entry sshx.FileEntry) {
	if entry.IsDir {
		return
	}
	full := sshx.JoinPath(dir, entry.Name)
	a.filesOpenFileWithMode(srv, full, entry.Name, true)
}

// fileExternalOpen mirrors ed's file locally and launches the external editor
// without blocking the UI thread on the editor process.
func (a *App) fileExternalOpen(ed *fileEditor) {
	st := a.fileManager
	if st == nil || ed == nil || ed.loading.Peek() || ed.saving.Peek() {
		return
	}
	kind := ed.viewKind()
	if kind == fileViewBinary || kind == fileViewImage {
		ed.errorMsg.Set("Binary files can't be opened in an external text editor.")
		return
	}
	if existing := ed.externalSession(); existing != nil {
		existing.mu.Lock()
		stopped := existing.stopped
		local := existing.localPath
		existing.mu.Unlock()
		if !stopped {
			if err := a.fileExternalLaunch(local); err != nil {
				ed.errorMsg.Set("Could not open external editor: " + err.Error())
			}
			return
		}
	}
	content := ed.content.Peek()
	if len(content) > sshx.MaxEditableTextBytes {
		ed.errorMsg.Set("The file is too large to mirror for an external editor.")
		return
	}
	sum := sha256.Sum256([]byte(fmt.Sprintf("%d::%s", ed.server.ID, ed.path)))
	mirrorDir := filepath.Join(os.TempDir(), "maidkit_external",
		fmt.Sprintf("%d_%s", ed.server.ID, hex.EncodeToString(sum[:])[:12]))
	if err := os.MkdirAll(mirrorDir, 0o700); err != nil {
		ed.errorMsg.Set("Could not create local mirror: " + err.Error())
		return
	}
	localName := fileExternalSafeName(ed.name)
	localPath := filepath.Join(mirrorDir, localName)
	if err := os.WriteFile(localPath, []byte(content), 0o600); err != nil {
		ed.errorMsg.Set("Could not write local mirror: " + err.Error())
		return
	}
	sess := &fileExternalSync{
		localPath:  localPath,
		mirrorDir:  mirrorDir,
		lastSynced: content,
		stopCh:     make(chan struct{}),
	}
	ed.extMu.Lock()
	ed.external = sess
	ed.extMu.Unlock()
	ed.externalConflict.Set("")
	ed.externalStatus.Set("Watching for external edits")
	if err := a.fileExternalLaunch(localPath); err != nil {
		a.fileExternalStop(ed)
		ed.errorMsg.Set("Could not open external editor: " + err.Error())
		return
	}
	epoch := st.gen
	go a.fileExternalWatch(ed, sess, epoch)
}

// fileExternalSafeName keeps a file's base name safe for a temp path.
func fileExternalSafeName(name string) string {
	base := path.Base(strings.TrimSpace(name))
	if base == "" || base == "." || base == "/" {
		return "file"
	}
	return strings.Map(func(r rune) rune {
		switch r {
		case '/', '\\', 0:
			return '_'
		}
		return r
	}, base)
}

// fileExternalLaunch starts the configured external editor for localPath and
// returns at once; the process is reaped in the background.
func (a *App) fileExternalLaunch(localPath string) error {
	name, args, err := fileExternalEditorCommand(localPath)
	if err != nil {
		return err
	}
	cmd := exec.Command(name, args...)
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

// fileExternalEditorCommand picks the external editor from the environment,
// falling back to the platform's default file opener.
func fileExternalEditorCommand(localPath string) (string, []string, error) {
	override := strings.TrimSpace(os.Getenv("MAIDKIT_EXTERNAL_EDITOR"))
	if override == "" {
		override = strings.TrimSpace(os.Getenv("VISUAL"))
	}
	if override == "" {
		override = strings.TrimSpace(os.Getenv("EDITOR"))
	}
	if override != "" {
		parts, err := fileSplitCommandLine(override)
		if err != nil || len(parts) == 0 {
			return "", nil, fmt.Errorf("external editor command is empty")
		}
		return parts[0], append(parts[1:], localPath), nil
	}
	switch runtime.GOOS {
	case "darwin":
		return "open", []string{"-t", localPath}, nil
	case "windows":
		return "cmd", []string{"/c", "start", "", localPath}, nil
	default:
		return "xdg-open", []string{localPath}, nil
	}
}

// fileSplitCommandLine splits a shell-like command string on spaces, honoring
// single and double quotes and backslash escapes.
func fileSplitCommandLine(raw string) ([]string, error) {
	var out []string
	var cur strings.Builder
	quote := rune(0)
	escaped := false
	flush := func() {
		if cur.Len() > 0 {
			out = append(out, cur.String())
			cur.Reset()
		}
	}
	for _, r := range raw {
		switch {
		case escaped:
			cur.WriteRune(r)
			escaped = false
		case r == '\\' && quote != '\'':
			escaped = true
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				cur.WriteRune(r)
			}
		case r == '\'' || r == '"':
			quote = r
		case r == ' ' || r == '\t':
			flush()
		default:
			cur.WriteRune(r)
		}
	}
	if quote != 0 {
		return nil, fmt.Errorf("unterminated quote")
	}
	flush()
	return out, nil
}

// fileExternalWatch polls the local mirror for external editor saves.
func (a *App) fileExternalWatch(ed *fileEditor, sess *fileExternalSync, epoch int) {
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-sess.stopCh:
			return
		case <-ticker.C:
			st := a.fileManager
			if st == nil || st.gen != epoch {
				return
			}
			sess.mu.Lock()
			stopped := sess.stopped
			local := sess.localPath
			sess.mu.Unlock()
			if stopped {
				return
			}
			raw, err := os.ReadFile(local)
			if err != nil {
				continue
			}
			text := string(raw)
			sess.mu.Lock()
			if sess.suppress != "" {
				if text == sess.suppress {
					sess.mu.Unlock()
					continue
				}
				sess.suppress = ""
			}
			same := text == sess.lastSynced
			if same && !sess.hasPending {
				sess.mu.Unlock()
				continue
			}
			if sess.hasPending {
				if text != sess.pending {
					sess.pending = text
				}
				sess.mu.Unlock()
				continue
			}
			sess.lastSynced = text
			sess.mu.Unlock()
			captured := text
			a.post(func() { a.fileExternalApply(ed, sess, captured, epoch) })
		}
	}
}

// fileExternalApply handles a changed local mirror on the main thread: it
// updates the in-app editor and remote file, or raises a conflict when the
// in-app buffer has unsaved edits.
func (a *App) fileExternalApply(ed *fileEditor, sess *fileExternalSync, text string, epoch int) {
	st := a.fileManager
	if st == nil || st.gen != epoch || ed.externalSession() != sess {
		return
	}
	if ed.dirty.Peek() && ed.content.Peek() != ed.original {
		sess.mu.Lock()
		sess.pending = text
		sess.hasPending = true
		sess.mu.Unlock()
		ed.externalConflict.Set("External editor saved changes while you have unsaved edits in MaidKit.")
		ed.externalStatus.Set("Conflict")
		return
	}
	ed.content.Set(text)
	ed.original = text
	ed.syncDirty()
	ed.externalConflict.Set("")
	ed.externalStatus.Set("Syncing to remote…")
	a.fileExternalWriteRemote(ed, sess, text, epoch)
}

// fileExternalWriteRemote writes external edits back over SFTP.
func (a *App) fileExternalWriteRemote(ed *fileEditor, sess *fileExternalSync, text string, epoch int) {
	st := a.fileManager
	if st == nil || ed == nil {
		return
	}
	go func() {
		err := st.withClient(ed.server, func(client *sftp.Client) error {
			return sshx.WriteFile(client, ed.path, []byte(text))
		})
		a.post(func() {
			if st.gen != epoch || ed.externalSession() != sess {
				return
			}
			if err != nil {
				if !isFilesResetError(err) {
					ed.externalStatus.Set("Sync failed: " + filesError(err))
				}
				return
			}
			ed.externalStatus.Set("Synced")
			if st.dir.Peek() == ed.dir {
				a.filesReloadCurrent()
			}
		})
	}()
}

// isFilesResetError reports a vault reset rather than a remote filesystem
// error.
func isFilesResetError(err error) bool {
	return errors.Is(err, errFilesReset)
}

// fileExternalReload replaces the in-app buffer with the pending external
// version and syncs it to the remote.
func (a *App) fileExternalReload(ed *fileEditor) {
	sess := ed.externalSession()
	if ed == nil || sess == nil {
		return
	}
	sess.mu.Lock()
	if !sess.hasPending {
		sess.mu.Unlock()
		return
	}
	text := sess.pending
	sess.pending = ""
	sess.hasPending = false
	sess.mu.Unlock()
	ed.content.Set(text)
	ed.original = text
	ed.syncDirty()
	ed.externalConflict.Set("")
	ed.externalStatus.Set("Syncing to remote…")
	st := a.fileManager
	epoch := 0
	if st != nil {
		epoch = st.gen
	}
	a.fileExternalWriteRemote(ed, sess, text, epoch)
}

// fileExternalKeepMine discards the pending external version, rewrites the
// local mirror from MaidKit's buffer and saves it to the remote.
func (a *App) fileExternalKeepMine(ed *fileEditor) {
	sess := ed.externalSession()
	if ed == nil || sess == nil {
		return
	}
	current := ed.content.Peek()
	sess.mu.Lock()
	local := sess.localPath
	if sess.pending != "" {
		sess.suppress = sess.pending
	}
	sess.pending = ""
	sess.hasPending = false
	sess.lastSynced = current
	sess.mu.Unlock()
	_ = os.WriteFile(local, []byte(current), 0o600)
	ed.externalConflict.Set("")
	a.filesSaveSpecificEditor(ed)
}

// fileExternalSyncFromInApp mirrors an in-app save to the local copy without
// echoing it back as an external change.
func (a *App) fileExternalSyncFromInApp(ed *fileEditor, content string) {
	sess := ed.externalSession()
	if sess == nil {
		return
	}
	sess.mu.Lock()
	if sess.stopped {
		sess.mu.Unlock()
		return
	}
	local := sess.localPath
	sess.lastSynced = content
	sess.mu.Unlock()
	go func() { _ = os.WriteFile(local, []byte(content), 0o600) }()
}

// fileExternalStop stops watching ed's mirror and removes its temporary
// folder.
func (a *App) fileExternalStop(ed *fileEditor) {
	if ed == nil {
		return
	}
	ed.extMu.Lock()
	sess := ed.external
	ed.external = nil
	ed.extMu.Unlock()
	if sess == nil {
		return
	}
	sess.mu.Lock()
	if !sess.stopped {
		sess.stopped = true
		close(sess.stopCh)
	}
	dir := sess.mirrorDir
	sess.mu.Unlock()
	if dir != "" {
		_ = os.RemoveAll(dir)
	}
	ed.externalStatus.Set("")
	ed.externalConflict.Set("")
}
