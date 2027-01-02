package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"strings"
	"time"

	"github.com/pkg/sftp"

	"maidkit/internal/model"
	"maidkit/internal/sshx"

	"src.solsynth.dev/islandui/iuf/blueprints/iui"
)

// fileClipboardMode is what a paste does with the clipboard's entries.
type fileClipboardMode int

const (
	fileClipboardCopy fileClipboardMode = iota
	fileClipboardCut
)

// fileClipboardEntry is one entry held by the file manager's clipboard: a
// path on a server, browsable by any file manager pane.
type fileClipboardEntry struct {
	ServerID   int64
	ServerName string
	Path       string // absolute remote path
	Name       string
	IsDir      bool
	IsSymlink  bool
	Size       int64
}

// fileClipboard holds cut or copied entries shared by every pane.
type fileClipboard struct {
	Mode    fileClipboardMode
	Entries []fileClipboardEntry
}

// fileDrag is the payload carried when entries are dragged between panes or
// onto a folder row.
type fileDrag struct {
	Clipboard fileClipboard
}

// --- conflict resolution ---

// fileTransferConflictChoice is what a paste or drag does when a destination
// exists, honoring the Ask setting.
type fileTransferConflictChoice int

const (
	conflictOverwrite fileTransferConflictChoice = iota
	conflictKeepBoth
	conflictSkip
)

// errFileSkipped reports a transfer entry the user chose to skip; the task
// settles without failing.
var errFileSkipped = errors.New("file: skipped")

// resolveRemoteDestination decides where name lands inside directory for a
// transfer, honoring the configured transfer conflict mode and asking the
// user when it is Ask. It runs on the main thread when the mode asks, and on
// the transfer goroutine otherwise.
func (a *App) resolveRemoteDestination(client *sftp.Client, dir, name string, ask func() (fileTransferConflictChoice, bool)) (string, error) {
	candidate := sshx.JoinPath(dir, name)
	exists, err := sshx.Exists(client, candidate)
	if err != nil {
		return "", err
	}
	if !exists {
		return candidate, nil
	}
	mode := sshx.TransferConflictMode(a.prefs.Snapshot().TransferConflictMode)
	switch mode {
	case sshx.TransferOverwrite:
		return candidate, nil
	case sshx.TransferAsk:
		if ask == nil {
			return uniqueRemotePath(client, dir, name), nil
		}
		choice, ok := ask()
		if !ok {
			return "", errAskAbandoned
		}
		switch choice {
		case conflictOverwrite:
			return candidate, nil
		case conflictKeepBoth:
			return uniqueRemotePath(client, dir, name), nil
		default:
			return "", errFileSkipped
		}
	default: // rename
		return uniqueRemotePath(client, dir, name), nil
	}
}

// errAskAbandoned reports that the conflict dialog closed without a choice;
// the whole operation settles quietly.
var errAskAbandoned = errors.New("file: conflict dialog dismissed")

// fileTransferAbandoned reports a transfer intentionally left undone because
// the user skipped it or dismissed the conflict dialog; such tasks settle
// without failing.
func fileTransferAbandoned(err error) bool {
	return errors.Is(err, errFileSkipped) || errors.Is(err, errAskAbandoned)
}

// uniqueRemotePath returns directory/name, or directory/"name (n)" with the
// first free n, mirroring Flutter's _uniqueRemotePath.
func uniqueRemotePath(client *sftp.Client, dir, name string) string {
	candidate := sshx.JoinPath(dir, name)
	if exists, err := sshx.Exists(client, candidate); err == nil && !exists {
		return candidate
	}
	dot := strings.LastIndexByte(name, '.')
	hasExtension := dot > 0 && !strings.HasPrefix(name, ".")
	stem, extension := name, ""
	if hasExtension {
		stem, extension = name[:dot], name[dot:]
	}
	for index := 1; ; index++ {
		candidate = sshx.JoinPath(dir, fmt.Sprintf("%s (%d)%s", stem, index, extension))
		if exists, err := sshx.Exists(client, candidate); err == nil && !exists {
			return candidate
		}
	}
}

// removeRemoteTree deletes an existing remote entry so a move or directory
// transfer can replace it. A symlink is removed as a link.
func removeRemoteTree(client *sftp.Client, target string) error {
	info, err := client.Lstat(target)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if !info.IsDir() {
		return client.Remove(target)
	}
	return removeRemoteDir(client, target)
}

// removeRemoteDir deletes a directory and everything under it.
func removeRemoteDir(client *sftp.Client, dir string) error {
	infos, err := client.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, info := range infos {
		child := sshx.JoinPath(dir, info.Name())
		if info.IsDir() {
			if err := removeRemoteDir(client, child); err != nil {
				return err
			}
		} else if err := client.Remove(child); err != nil {
			return err
		}
	}
	return client.RemoveDirectory(dir)
}

// copyRemoteFile streams one remote file onto another connection's path,
// reporting cumulative progress.
func copyRemoteFile(ctx context.Context, src, dst *sftp.Client, from, to string, control *fileTaskControl, report func(int64)) error {
	in, err := src.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	if info, err := in.Stat(); err == nil && info.IsDir() {
		return fmt.Errorf("file: %s is a directory", from)
	}
	if err := mkdirAllRemote(dst, path.Dir(to)); err != nil {
		return err
	}
	out, err := dst.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_TRUNC)
	if err != nil {
		return err
	}
	defer out.Close()
	buf := make([]byte, 256*1024)
	var total int64
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		if control != nil {
			if err := control.WaitIfPaused(); err != nil {
				return err
			}
		}
		n, rerr := in.Read(buf)
		if n > 0 {
			if _, werr := out.Write(buf[:n]); werr != nil {
				return werr
			}
			total += int64(n)
			if report != nil {
				report(total)
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return rerr
		}
	}
	return nil
}

// mkdirAllRemote creates dir and its parents over SFTP.
func mkdirAllRemote(client *sftp.Client, dir string) error {
	if dir == "" || dir == "/" || dir == "." {
		return nil
	}
	if info, err := client.Stat(dir); err == nil {
		if info.IsDir() {
			return nil
		}
		return fmt.Errorf("file: %s exists and is not a directory", dir)
	}
	if err := mkdirAllRemote(client, path.Dir(dir)); err != nil {
		return err
	}
	return client.Mkdir(dir)
}

// copyRemoteTree copies a remote directory onto possibly another connection,
// depth-first, reporting cumulative progress.
func copyRemoteTree(ctx context.Context, src, dst *sftp.Client, from, to string, control *fileTaskControl, report func(int64)) error {
	if err := control.WaitIfPaused(); err != nil {
		return err
	}
	infos, err := src.ReadDir(from)
	if err != nil {
		return err
	}
	if err := mkdirAllRemote(dst, to); err != nil {
		return err
	}
	for _, info := range infos {
		childFrom := sshx.JoinPath(from, info.Name())
		childTo := sshx.JoinPath(to, info.Name())
		if info.IsDir() {
			if err := copyRemoteTree(ctx, src, dst, childFrom, childTo, control, report); err != nil {
				return err
			}
			continue
		}
		if err := control.WaitIfPaused(); err != nil {
			return err
		}
		if err := copyRemoteFile(ctx, src, dst, childFrom, childTo, control, report); err != nil {
			return err
		}
	}
	return nil
}

// shellQuote quotes one argument for a remote shell command.
func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'"
}

// entriesTotalBytes sums the file sizes of entries (directories count as 0).
func entriesTotalBytes(entries []fileClipboardEntry) int64 {
	var sum int64
	for _, e := range entries {
		if !e.IsDir {
			sum += e.Size
		}
	}
	return sum
}

// remoteStatEntry stats one absolute remote path into a clipboard entry.
func remoteStatEntry(client *sftp.Client, serverName, target string) (fileClipboardEntry, error) {
	info, err := client.Lstat(target)
	if err != nil {
		return fileClipboardEntry{}, err
	}
	entry := fileClipboardEntry{
		Path:       target,
		Name:       path.Base(target),
		IsDir:      info.IsDir(),
		IsSymlink:  info.Mode()&os.ModeSymlink != 0,
		Size:       info.Size(),
		ServerName: serverName,
	}
	if entry.IsSymlink {
		if follow, err := client.Stat(target); err == nil {
			entry.IsDir = follow.IsDir()
			entry.Size = follow.Size()
		}
	}
	return entry, nil
}

// remoteRunUtility runs one shell command on the server's directory (the
// archive/extract path, mirroring Flutter's _runRemoteUtility) as a queued
// task, refreshing the listing when it settles.
func (a *App) remoteRunUtility(srv model.Server, directory, title, command string) {
	st := a.fileManager
	if st == nil {
		return
	}
	task := newFileTask(title, -1, false, func(t *fileTask, report func(int64)) error {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		conn, err := st.client(srv)
		if err == nil {
			_, err = sshx.RunInDir(ctx, conn.ssh, directory, command)
		}
		if err == nil {
			a.post(func() {
				a.notify(iui.ToneSuccess, capitalize(title))
				a.filesReloadCurrent()
			})
		}
		return err
	})
	st.tasks.Run(task)
}

// filePasteInto pastes the clipboard into the given pane's directory on the
// pane's server, queueing one task per entry.
func (a *App) filePasteInto(pane *filesPane) {
	st := a.fileManager
	if st == nil || pane == nil {
		return
	}
	clip := st.clipboard
	if clip == nil || len(clip.Entries) == 0 {
		return
	}
	srv, ok := a.serverByID(pane.serverID)
	if !ok {
		a.notify(iui.ToneDanger, "The server of this pane is no longer available.")
		return
	}
	dir := st.paneDir(pane)
	if dir == "" {
		return
	}
	mode := clip.Mode
	entries := clip.Entries
	if mode == fileClipboardCut {
		a.filesClearClipboard()
	}
	for _, entry := range entries {
		if entry.ServerID == srv.ID && entry.IsDir && isSameOrDescendantPath(dir, entry.Path) {
			continue
		}
		a.fileQueueEntryOperation(entry, srv, dir, mode, false)
	}
	a.notify(iui.ToneSuccess, fileQueueSummary(len(entries)))
}

// fileQueueSummary names what was queued.
func fileQueueSummary(n int) string {
	if n == 1 {
		return "1 file operation queued"
	}
	return fmt.Sprintf("%d file operations queued", n)
}

// isSameOrDescendantPath reports whether target is entry or a path under it.
func isSameOrDescendantPath(target, entry string) bool {
	if target == entry {
		return true
	}
	return strings.HasPrefix(target, strings.TrimRight(entry, "/")+"/")
}

// canAcceptDropInto mirrors Flutter's guard: nothing drops onto its own
// source directory, its own parent, or a folder it contains.
func canAcceptDropInto(data fileDrag, targetServerID int64, targetDirectory string) bool {
	if len(data.Clipboard.Entries) == 0 {
		return false
	}
	for _, entry := range data.Clipboard.Entries {
		if entry.ServerID == targetServerID {
			if entry.IsDir && isSameOrDescendantPath(targetDirectory, entry.Path) {
				return false
			}
			if path.Dir(entry.Path) == path.Clean(targetDirectory) {
				return false
			}
		}
	}
	return true
}

// fileDropInto handles a drag released on a pane or a folder row: same-server
// drops move (copy with Alt), cross-server drops stream through the local
// machine.
func (a *App) fileDropInto(data fileDrag, srvID int64, targetDirectory string, forceCopy bool) {
	st := a.fileManager
	if st == nil || !canAcceptDropInto(data, srvID, targetDirectory) {
		return
	}
	srv, ok := a.serverByID(srvID)
	if !ok {
		a.notify(iui.ToneDanger, "The server of this pane is no longer available.")
		return
	}
	for _, entry := range data.Clipboard.Entries {
		if entry.ServerID == srvID {
			mode := fileClipboardCut
			if forceCopy {
				mode = fileClipboardCopy
			}
			a.fileQueueEntryOperation(entry, srv, targetDirectory, mode, false)
			continue
		}
		a.fileQueueServerTransfer(entry, srv, targetDirectory)
	}
	a.notify(iui.ToneSuccess, fileQueueSummary(len(data.Clipboard.Entries)))
}

// fileQueueEntryOperation queues a move (cut) or copy (copy) of one entry to
// dir on srv, with a conflict dialog when the Ask setting asks.
func (a *App) fileQueueEntryOperation(entry fileClipboardEntry, srv model.Server, dir string, mode fileClipboardMode, notify bool) {
	st := a.fileManager
	if st == nil {
		return
	}
	_ = notify
	sameServer := entry.ServerID == srv.ID
	total := int64(-1)
	if !entry.IsDir {
		total = entry.Size
	}
	verb := "Copying"
	if mode == fileClipboardCut {
		verb = "Moving"
	}
	title := fmt.Sprintf("%s %s", verb, entry.Name)
	// resolve runs the conflict dialog (the Ask setting) from the transfer
	// goroutine: the ask callback opens the dialog on the main thread and
	// blocks until the user answers or cancels the task.
	askFor := func(t *fileTask) func() (fileTransferConflictChoice, bool) {
		return func() (fileTransferConflictChoice, bool) {
			return a.fileAskConflict(t, entry.Name)
		}
	}
	var action func(t *fileTask, report func(int64)) error
	switch {
	case sameServer && mode == fileClipboardCut:
		action = func(t *fileTask, report func(int64)) error {
			err := st.withClient(srv, func(client *sftp.Client) error {
				if path.Dir(entry.Path) == path.Clean(dir) {
					return nil
				}
				dest, err := a.resolveRemoteDestination(client, dir, entry.Name, askFor(t))
				if err != nil {
					return err
				}
				if err := removeRemoteTree(client, dest); err != nil {
					return err
				}
				if err := client.Rename(entry.Path, dest); err != nil {
					return err
				}
				a.post(func() { a.filesRefreshAfter(srv.ID, dir) })
				return nil
			})
			if fileTransferAbandoned(err) {
				return nil
			}
			return err
		}
	case sameServer:
		action = func(t *fileTask, report func(int64)) error {
			err := st.withClient(srv, func(client *sftp.Client) error {
				dest, err := a.resolveRemoteDestination(client, dir, entry.Name, askFor(t))
				if err != nil {
					return err
				}
				if err := removeRemoteTree(client, dest); err != nil {
					return err
				}
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				go a.cancelOnTask(t, cancel)
				err = copyRemoteTree(ctx, client, client, entry.Path, dest, t.control, report)
				if err != nil {
					// Leave no half-copied tree behind.
					_ = removeRemoteTree(client, dest)
					return err
				}
				a.post(func() { a.filesRefreshAfter(srv.ID, dir) })
				return nil
			})
			if fileTransferAbandoned(err) {
				return nil
			}
			return err
		}
	default:
		// Cut across servers deletes the source after a successful copy.
		deleteAfter := mode == fileClipboardCut
		action = func(t *fileTask, report func(int64)) error {
			err := a.fileTransferBetweenServers(entry, srv, dir, t, report)
			if fileTransferAbandoned(err) {
				return nil
			}
			if err == nil && deleteAfter {
				if srcSrv, ok := a.serverByID(entry.ServerID); ok {
					if srcErr := st.withClient(srcSrv, func(src *sftp.Client) error {
						if entry.IsDir {
							return removeRemoteDir(src, entry.Path)
						}
						return src.Remove(entry.Path)
					}); srcErr != nil {
						a.post(func() {
							a.notify(iui.ToneDanger, "Copied, but deleting the source failed: "+filesError(srcErr))
						})
					}
				}
			}
			if err == nil {
				a.post(func() { a.filesRefreshAfter(srv.ID, dir) })
			}
			return err
		}
	}
	task := newFileTask(title, total, true, action)
	st.tasks.Run(task)
}

// fileQueueServerTransfer queues a cross-server transfer of entry onto srv.
func (a *App) fileQueueServerTransfer(entry fileClipboardEntry, srv model.Server, dir string) {
	st := a.fileManager
	if st == nil {
		return
	}
	total := int64(-1)
	if !entry.IsDir {
		total = entry.Size
	}
	title := fmt.Sprintf("Transferring %s to %s", entry.Name, srv.Name)
	task := newFileTask(title, total, true, func(t *fileTask, report func(int64)) error {
		err := a.fileTransferBetweenServers(entry, srv, dir, t, report)
		if fileTransferAbandoned(err) {
			return nil
		}
		if err == nil {
			a.post(func() { a.filesRefreshAfter(srv.ID, dir) })
		}
		return err
	})
	st.tasks.Run(task)
}

// fileTransferBetweenServers streams one entry from its own server to dir on
// srv through the local machine, deleting the destination it replaces.
func (a *App) fileTransferBetweenServers(entry fileClipboardEntry, srv model.Server, dir string, t *fileTask, report func(int64)) error {
	st := a.fileManager
	if st == nil {
		return errFilesReset
	}
	srcSrv, ok := a.serverByID(entry.ServerID)
	if !ok {
		return fmt.Errorf("the source server is no longer available")
	}
	epoch := st.gen
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go a.cancelOnTask(t, cancel)
	var lastErr error
	var copied bool
	for attempt := 0; attempt < 2 && !copied; attempt++ {
		err := withClientPair(st, srcSrv, srv, func(src, dst *sftp.Client) error {
			dest, err := a.resolveRemoteDestination(dst, dir, entry.Name, func() (fileTransferConflictChoice, bool) {
				return a.fileAskConflict(t, entry.Name)
			})
			if err != nil {
				return err
			}
			if err := removeRemoteTree(dst, dest); err != nil {
				return err
			}
			if entry.IsDir {
				return copyRemoteTree(ctx, src, dst, entry.Path, dest, t.control, report)
			}
			return copyRemoteFile(ctx, src, dst, entry.Path, dest, t.control, report)
		})
		if err == nil {
			copied = true
			return nil
		}
		if errors.Is(err, errFilesReset) || !filesRetryable(err) {
			return err
		}
		lastErr = err
		if st.gen != epoch {
			return errFilesReset
		}
	}
	return lastErr
}

// withClientPair runs fn with cached SFTP clients of both servers, dialing
// each with withClient's reconnect-and-retry behavior.
func withClientPair(st *filesState, a, b model.Server, fn func(src, dst *sftp.Client) error) error {
	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		ca, err := st.client(a)
		if err != nil {
			return err
		}
		cb, err := st.client(b)
		if err != nil {
			return err
		}
		err = fn(ca.sftp, cb.sftp)
		if err == nil || (!filesRetryable(err) && !isDialError(err)) {
			return err
		}
		lastErr = err
		st.drop(a.ID, ca)
		st.drop(b.ID, cb)
	}
	return lastErr
}

// isDialError reports whether err looks like a failed connection dial rather
// than a remote filesystem result.
func isDialError(err error) bool {
	return err != nil && !filesRetryable(err) && !errors.Is(err, errFilesReset)
}

// fileConflictAnswer is the user's answer to a transfer conflict dialog.
type fileConflictAnswer struct {
	choice   fileTransferConflictChoice
	answered bool
}

// fileAskConflict opens the overwrite dialog on the main thread and blocks
// the caller until the user answers, cancels the task, or two minutes pass.
// The bool reports whether the user answered (false means the dialog closed
// another way and the entry is abandoned).
func (a *App) fileAskConflict(t *fileTask, name string) (fileTransferConflictChoice, bool) {
	st := a.fileManager
	if st == nil {
		return conflictSkip, true
	}
	answer := make(chan fileConflictAnswer, 1)
	a.post(func() {
		// A previous dialog still waiting is abandoned before the new one
		// shows, so only one conflict is ever on screen.
		if previous := st.conflictAnswer; previous != nil && previous != answer {
			select {
			case previous <- fileConflictAnswer{conflictSkip, false}:
			default:
			}
		}
		st.conflictAnswer = answer
		st.conflictAskName.Set(name)
		st.conflictOpen.Set(true)
	})
	select {
	case ans := <-answer:
		return ans.choice, ans.answered
	case <-t.control.Done():
		a.post(func() {
			if st.conflictAnswer == answer {
				st.conflictAnswer = nil
				st.conflictOpen.Set(false)
			}
		})
		return conflictSkip, false
	case <-time.After(2 * time.Minute):
		a.post(func() {
			if st.conflictAnswer == answer {
				st.conflictAnswer = nil
				st.conflictOpen.Set(false)
			}
		})
		return conflictSkip, true
	}
}

// filesAnswerConflict records the conflict dialog's answer and closes it.
func (a *App) filesAnswerConflict(answer fileConflictAnswer) {
	st := a.fileManager
	if st == nil {
		return
	}
	ch := st.conflictAnswer
	st.conflictAnswer = nil
	st.conflictOpen.Set(false)
	if ch != nil {
		select {
		case ch <- answer:
		default:
		}
	}
}

// filesConflictChoiceFromButton maps the dialog's buttons to the answer.
func (a *App) filesConflictChoiceFromButton(choice fileTransferConflictChoice) func() {
	return func() { a.filesAnswerConflict(fileConflictAnswer{choice, true}) }
}

// fileConflictChoiceFromIndex maps the dialog button index to a choice.
func fileConflictChoiceFromIndex(index int) fileConflictAnswer {
	switch index {
	case 0:
		return fileConflictAnswer{conflictOverwrite, true}
	case 1:
		return fileConflictAnswer{conflictKeepBoth, true}
	default:
		return fileConflictAnswer{conflictSkip, true}
	}
}

// cancelOnTask cancels ctx when the task's control is cancelled. It races
// the settle signal so the goroutine never lingers past the task.
func (a *App) cancelOnTask(t *fileTask, cancel context.CancelFunc) {
	settled := make(chan struct{})
	a.post(func() {
		original := t.OnDone
		t.OnDone = func(status fileTaskStatus) {
			select {
			case <-settled:
			default:
				close(settled)
			}
			if original != nil {
				original(status)
			}
		}
	})
	select {
	case <-t.control.Done():
		cancel()
	case <-settled:
	}
}

// fileDeleteEntries deletes clipboard entries (with confirmation already
// given), queued as one task, mirroring Flutter's _deleteEntries.
func (a *App) fileDeleteEntries(entries []fileClipboardEntry) {
	st := a.fileManager
	if st == nil || len(entries) == 0 {
		return
	}
	title := "Deleting"
	if len(entries) == 1 {
		title = "Deleting " + entries[0].Name
	} else {
		title = fmt.Sprintf("Deleting %d items", len(entries))
	}
	task := newFileTask(title, -1, true, func(t *fileTask, report func(int64)) error {
		var lastErr error
		byServer := map[int64][]fileClipboardEntry{}
		for _, entry := range entries {
			if err := t.control.WaitIfPaused(); err != nil {
				return err
			}
			byServer[entry.ServerID] = append(byServer[entry.ServerID], entry)
		}
		for serverID, list := range byServer {
			srv, ok := a.serverByID(serverID)
			if !ok {
				lastErr = fmt.Errorf("a server is no longer available")
				continue
			}
			err := st.withClient(srv, func(client *sftp.Client) error {
				for _, entry := range list {
					if err := t.control.WaitIfPaused(); err != nil {
						return err
					}
					if entry.IsDir && !entry.IsSymlink {
						if err := removeRemoteDir(client, entry.Path); err != nil {
							return err
						}
					} else if err := client.Remove(entry.Path); err != nil {
						return err
					}
				}
				return nil
			})
			if err != nil {
				lastErr = err
			}
		}
		if lastErr == nil {
			a.post(func() {
				a.notify(iui.ToneSuccess, title[:1]+strings.ToLower(title[1:])+" done")
				a.filesReloadCurrent()
			})
		}
		return lastErr
	})
	st.tasks.Run(task)
}

// fileArchiveEntries archives entries into a zip or tar.gz next to them with
// the server's own utilities, mirroring Flutter's _archiveRemoteEntries.
func (a *App) fileArchiveEntries(entries []fileClipboardEntry, format string) {
	st := a.fileManager
	if st == nil || len(entries) == 0 {
		return
	}
	entry := entries[0]
	srv, ok := a.serverByID(entry.ServerID)
	if !ok {
		return
	}
	dir := path.Dir(entry.Path)
	extension := ".tar.gz"
	if format == "zip" {
		extension = ".zip"
	}
	base := "archive" + extension
	if len(entries) == 1 {
		base = entry.Name + extension
	}
	st.withClient(srv, func(client *sftp.Client) error {
		base = path.Base(uniqueRemotePath(client, dir, base))
		return nil
	})
	names := make([]string, len(entries))
	for i, e := range entries {
		names[i] = e.Name
	}
	command := fileArchiveCommand(dir, base, format, names)
	a.remoteRunUtility(srv, dir, "Archiving "+base, command)
}

// fileArchiveCommand builds the remote shell command archiving names in dir.
func fileArchiveCommand(dir, base, format string, names []string) string {
	quoted := make([]string, len(names))
	for i, name := range names {
		quoted[i] = shellQuote(name)
	}
	command := fmt.Sprintf("tar -czf %s -- %s", shellQuote(base), strings.Join(quoted, " "))
	if format == "zip" {
		command = fmt.Sprintf("zip -r -- %s %s", shellQuote(base), strings.Join(quoted, " "))
	}
	return "cd " + shellQuote(dir) + " && " + command
}

// fileExtractArchive extracts a remote zip or tar.gz next to itself.
func (a *App) fileExtractArchive(entry fileClipboardEntry) {
	if !isSupportedArchiveName(entry.Name) {
		return
	}
	srv, ok := a.serverByID(entry.ServerID)
	if !ok {
		return
	}
	dir := path.Dir(entry.Path)
	a.remoteRunUtility(srv, dir, "Extracting "+entry.Name, fileExtractCommand(dir, entry.Name))
}

// fileExtractCommand builds the remote shell command extracting archive in
// dir.
func fileExtractCommand(dir, name string) string {
	lower := strings.ToLower(name)
	command := "tar -xzf " + shellQuote(name)
	if strings.HasSuffix(lower, ".zip") {
		command = "unzip -o -- " + shellQuote(name)
	}
	return "cd " + shellQuote(dir) + " && " + command
}
