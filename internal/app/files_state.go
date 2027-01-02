package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/pkg/sftp"

	"maidkit/internal/model"
	"maidkit/internal/sshx"

	"src.solsynth.dev/islandui/iuf/blueprints/iui"
	"src.solsynth.dev/islandui/iuf/ui"
)

// errFilesReset reports an SFTP operation abandoned because the vault locked
// or switched while it was in flight.
var errFilesReset = errors.New("files: connection reset")

// fileConn is one cached SFTP connection to a server, shared by the file
// manager's listing, editor and file operations.
type fileConn struct {
	ssh  *sshx.Conn
	sftp *sftp.Client
	once sync.Once
}

func (c *fileConn) close() {
	c.once.Do(func() {
		if c.sftp != nil {
			_ = c.sftp.Close()
		}
		if c.ssh != nil {
			_ = c.ssh.Close()
		}
	})
}

// fileEditor is the text editor dialog's model for one file.
type fileEditor struct {
	server   model.Server
	dir      string
	path     string
	name     string
	exists   bool // false for a new file created from the dialog
	content  *ui.Signal[string]
	loading  *ui.Signal[bool]
	saving   *ui.Signal[bool]
	errorMsg *ui.Signal[string]
}

// filesState holds the File manager workspace tab's state: the selected
// server, browsed directory, reusable SFTP connections per server, editor and
// prompt dialogs. Signal writes happen on the main thread; network work runs
// in goroutines and posts its results back.
type filesState struct {
	a *App

	mu    sync.Mutex
	gen   int
	conns map[int64]*fileConn

	serverSel *ui.Signal[string]
	path      *ui.Signal[string]
	dir       *ui.Signal[string]
	entries   *ui.Signal[[]sshx.FileEntry]
	loading   *ui.Signal[bool]
	errorMsg  *ui.Signal[string]

	listSeq int

	editorOpen *ui.Signal[bool]
	editor     *ui.Signal[*fileEditor]

	promptOpen    *ui.Signal[bool]
	promptTitle   *ui.Signal[string]
	promptConfirm *ui.Signal[string]
	promptValue   *ui.Signal[string]
	promptError   *ui.Signal[string]
	promptAction  func(name string)

	transferOpen     *ui.Signal[bool]
	transferKind     *ui.Signal[string] // upload | download
	transferSource   *ui.Signal[string]
	transferDest     *ui.Signal[string]
	transferConflict *ui.Signal[string]
	transferRemote   *ui.Signal[string]
	transferDir      *ui.Signal[string]
	transferBusy     *ui.Signal[bool]
	transferDone     *ui.Signal[int64]
	transferTotal    *ui.Signal[int64]
	transferError    *ui.Signal[string]
	transferCancel   context.CancelFunc
}

func newFilesState(a *App) *filesState {
	return &filesState{
		a:     a,
		conns: map[int64]*fileConn{},

		serverSel: ui.NewSignal(""),
		path:      ui.NewSignal(""),
		dir:       ui.NewSignal(""),
		entries:   ui.NewSignalFunc[[]sshx.FileEntry](nil, nil),
		loading:   ui.NewSignal(false),
		errorMsg:  ui.NewSignal(""),

		editorOpen: ui.NewSignal(false),
		editor:     ui.NewSignal[*fileEditor](nil),

		promptOpen:    ui.NewSignal(false),
		promptTitle:   ui.NewSignal(""),
		promptConfirm: ui.NewSignal("OK"),
		promptValue:   ui.NewSignal(""),
		promptError:   ui.NewSignal(""),

		transferOpen:     ui.NewSignal(false),
		transferKind:     ui.NewSignal("upload"),
		transferSource:   ui.NewSignal(""),
		transferDest:     ui.NewSignal(""),
		transferConflict: ui.NewSignal("rename"),
		transferRemote:   ui.NewSignal(""),
		transferDir:      ui.NewSignal(""),
		transferBusy:     ui.NewSignal(false),
		transferDone:     ui.NewSignal(int64(0)),
		transferTotal:    ui.NewSignal(int64(0)),
		transferError:    ui.NewSignal(""),
	}
}

// --- app-level wiring ---

// resetFiles closes every SFTP connection and forgets the File manager's
// transient state. It runs when the vault locks or switches.
func (a *App) resetFiles() {
	st := a.fileManager
	if st == nil {
		return
	}
	st.mu.Lock()
	st.gen++
	conns := st.conns
	st.conns = map[int64]*fileConn{}
	st.mu.Unlock()
	for _, c := range conns {
		c.close()
	}
	st.listSeq++
	st.serverSel.Set("")
	st.path.Set("")
	st.dir.Set("")
	st.entries.Set(nil)
	st.loading.Set(false)
	st.errorMsg.Set("")
	st.editorOpen.Set(false)
	st.editor.Set(nil)
	st.promptOpen.Set(false)
	st.promptValue.Set("")
	st.promptError.Set("")
	st.promptAction = nil
	if st.transferCancel != nil {
		st.transferCancel()
		st.transferCancel = nil
	}
	st.transferOpen.Set(false)
	st.transferBusy.Set(false)
	st.transferError.Set("")
	st.transferDone.Set(int64(0))
	st.transferTotal.Set(int64(0))
}

// filesServers returns the servers the SFTP file manager can browse.
func (a *App) filesServers(servers []model.Server) []model.Server {
	out := make([]model.Server, 0, len(servers))
	for _, srv := range servers {
		if srv.ConnectionType == "" || srv.ConnectionType == model.ConnectionSSH {
			out = append(out, srv)
		}
	}
	return out
}

// syncFilesServers keeps the server selector pointing at an existing SSH
// server. Call it on the main thread after a server list refresh.
func (a *App) syncFilesServers() {
	st := a.fileManager
	if st == nil {
		return
	}
	servers := a.filesServers(a.servers.Peek())
	sel := st.serverSel.Peek()
	for _, srv := range servers {
		if strconv.FormatInt(srv.ID, 10) == sel {
			return
		}
	}
	st.listSeq++
	st.loading.Set(false)
	if len(servers) == 0 {
		st.serverSel.Set("")
		st.path.Set("")
		st.dir.Set("")
		st.entries.Set(nil)
		return
	}
	st.serverSel.Set(strconv.FormatInt(servers[0].ID, 10))
	st.path.Set("")
	st.dir.Set("")
	st.entries.Set(nil)
	st.errorMsg.Set("")
}

// openFilesTab opens the File manager workspace tab and loads the selected
// server's starting directory when nothing is loaded yet.
func (a *App) openFilesTab() {
	a.openAuxPage("files")
	a.syncFilesServers()
	st := a.fileManager
	if st == nil {
		return
	}
	srv, ok := a.filesSelectedServer()
	if !ok {
		return
	}
	if st.dir.Peek() != "" || st.loading.Peek() {
		return
	}
	a.filesLoadInitial(srv)
}

// openFilesForServer opens the File manager workspace tab focused on srv.
func (a *App) openFilesForServer(srv model.Server) {
	a.openAuxPage("files")
	a.syncFilesServers()
	st := a.fileManager
	if st == nil {
		return
	}
	want := strconv.FormatInt(srv.ID, 10)
	if st.serverSel.Peek() != want {
		st.serverSel.Set(want)
		st.dir.Set("")
		st.entries.Set(nil)
		st.errorMsg.Set("")
	}
	if st.dir.Peek() == "" && !st.loading.Peek() {
		a.filesLoadInitial(srv)
	}
}

func (a *App) filesSelectedServer() (model.Server, bool) {
	st := a.fileManager
	if st == nil {
		return model.Server{}, false
	}
	id, err := strconv.ParseInt(st.serverSel.Peek(), 10, 64)
	if err != nil {
		return model.Server{}, false
	}
	return a.serverByID(id)
}

func (a *App) filesInitialPath(srv model.Server) string {
	if srv.FileManagementInitialPath != nil {
		return strings.TrimSpace(*srv.FileManagementInitialPath)
	}
	return ""
}

func (a *App) filesLoadInitial(srv model.Server) {
	a.filesLoadDir(srv, "", a.filesInitialPath(srv))
}

// filesServerChanged runs when the server selector changes.
func (a *App) filesServerChanged() {
	st := a.fileManager
	if st == nil {
		return
	}
	st.dir.Set("")
	st.path.Set("")
	st.entries.Set(nil)
	st.errorMsg.Set("")
	srv, ok := a.filesSelectedServer()
	if !ok {
		st.listSeq++
		st.loading.Set(false)
		return
	}
	a.filesLoadInitial(srv)
}

// --- SFTP connection reuse ---

func (st *filesState) client(server model.Server) (*fileConn, error) {
	st.mu.Lock()
	if c := st.conns[server.ID]; c != nil {
		st.mu.Unlock()
		return c, nil
	}
	gen := st.gen
	st.mu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	conn, err := st.a.dialer().connect(ctx, server)
	if err != nil {
		return nil, err
	}
	client, err := sshx.OpenSFTP(conn)
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	fresh := &fileConn{ssh: conn, sftp: client}

	st.mu.Lock()
	defer st.mu.Unlock()
	if st.gen != gen {
		fresh.close()
		return nil, errFilesReset
	}
	if existing := st.conns[server.ID]; existing != nil {
		fresh.close()
		return existing, nil
	}
	if st.conns == nil {
		st.conns = map[int64]*fileConn{}
	}
	st.conns[server.ID] = fresh
	return fresh, nil
}

func (st *filesState) drop(id int64, c *fileConn) {
	st.mu.Lock()
	if st.conns[id] == c {
		delete(st.conns, id)
	}
	st.mu.Unlock()
	c.close()
}

// withClient runs fn on the cached SFTP client for server. When the cached
// connection has gone away it is dropped, dialed again and fn retried once;
// remote filesystem errors (missing, permission, exists) are returned as is.
func (st *filesState) withClient(server model.Server, fn func(*sftp.Client) error) error {
	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		c, err := st.client(server)
		if err != nil {
			return err
		}
		err = fn(c.sftp)
		if err == nil || !filesRetryable(err) {
			return err
		}
		lastErr = err
		st.drop(server.ID, c)
	}
	return lastErr
}

// filesRetryable reports whether err looks like a broken SFTP connection
// rather than a remote filesystem result.
func filesRetryable(err error) bool {
	if err == nil || errors.Is(err, errFilesReset) {
		return false
	}
	if errors.Is(err, os.ErrNotExist) || errors.Is(err, os.ErrPermission) ||
		errors.Is(err, os.ErrExist) || errors.Is(err, sshx.ErrFileTooLarge) ||
		errors.Is(err, sshx.ErrBinaryFile) {
		return false
	}
	var status *sftp.StatusError
	if errors.As(err, &status) {
		return false
	}
	return true
}

func filesError(err error) string {
	if err == nil {
		return ""
	}
	switch {
	case errors.Is(err, sshx.ErrFileTooLarge):
		return fmt.Sprintf("That file is larger than %s and can't be opened in the text editor.", formatFileSize(sshx.MaxEditableTextBytes))
	case errors.Is(err, sshx.ErrBinaryFile):
		return "That file looks binary and can't be edited as text."
	case errors.Is(err, os.ErrNotExist):
		return "No such file or directory."
	case errors.Is(err, os.ErrPermission):
		return "Permission denied."
	case errors.Is(err, os.ErrExist):
		return "Something with that name already exists."
	default:
		return capitalize(err.Error())
	}
}

func filesOpenMessage(name string, err error) string {
	switch {
	case errors.Is(err, sshx.ErrBinaryFile):
		return fmt.Sprintf("\"%s\" is a binary file and can't be opened in the text editor.", name)
	case errors.Is(err, sshx.ErrFileTooLarge):
		return fmt.Sprintf("\"%s\" is larger than %s and can't be opened in the text editor.", name, formatFileSize(sshx.MaxEditableTextBytes))
	default:
		return capitalize(filesError(err))
	}
}

// --- directory listing ---

func (a *App) filesLoadDir(server model.Server, base, input string) {
	st := a.fileManager
	if st == nil {
		return
	}
	st.listSeq++
	seq := st.listSeq
	epoch := st.gen
	st.loading.Set(true)
	st.errorMsg.Set("")
	go func() {
		var entries []sshx.FileEntry
		var resolved string
		err := st.withClient(server, func(client *sftp.Client) error {
			dir, err := sshx.ResolveDir(client, base, input)
			if err != nil {
				return err
			}
			list, err := sshx.ListDir(client, dir)
			if err != nil {
				return err
			}
			resolved = dir
			entries = list
			return nil
		})
		a.post(func() {
			if st.gen != epoch || st.listSeq != seq {
				return
			}
			st.loading.Set(false)
			if err != nil {
				if errors.Is(err, errFilesReset) {
					return
				}
				st.errorMsg.Set(filesError(err))
				return
			}
			st.dir.Set(resolved)
			st.path.Set(resolved)
			st.entries.Set(entries)
		})
	}()
}

// filesGo navigates to the path typed in the path field.
func (a *App) filesGo() {
	st := a.fileManager
	srv, ok := a.filesSelectedServer()
	if !ok || st == nil {
		return
	}
	a.filesLoadDir(srv, st.dir.Peek(), st.path.Peek())
}

// filesUp navigates to the parent directory.
func (a *App) filesUp() {
	st := a.fileManager
	srv, ok := a.filesSelectedServer()
	if !ok || st == nil {
		return
	}
	dir := st.dir.Peek()
	if dir == "" {
		return
	}
	a.filesLoadDir(srv, "", sshx.ParentPath(dir))
}

// filesRefresh reloads the current directory.
func (a *App) filesRefresh() {
	st := a.fileManager
	srv, ok := a.filesSelectedServer()
	if !ok || st == nil {
		return
	}
	if dir := st.dir.Peek(); dir != "" {
		a.filesLoadDir(srv, dir, dir)
		return
	}
	a.filesLoadInitial(srv)
}

func (a *App) filesReloadCurrent() {
	st := a.fileManager
	if st == nil {
		return
	}
	srv, ok := a.filesSelectedServer()
	if !ok {
		return
	}
	if dir := st.dir.Peek(); dir != "" {
		a.filesLoadDir(srv, dir, dir)
		return
	}
	a.filesLoadInitial(srv)
}

// filesEntryClicked navigates into a folder or opens a file in the editor.
func (a *App) filesEntryClicked(entry sshx.FileEntry) {
	st := a.fileManager
	if st == nil {
		return
	}
	if entry.IsDir {
		srv, ok := a.filesSelectedServer()
		if !ok {
			return
		}
		a.filesLoadDir(srv, st.dir.Peek(), entry.Name)
		return
	}
	a.filesOpenFile(entry)
}

// --- editor ---

func (a *App) filesOpenFile(entry sshx.FileEntry) {
	st := a.fileManager
	srv, ok := a.filesSelectedServer()
	if !ok || st == nil {
		return
	}
	full := sshx.JoinPath(st.dir.Peek(), entry.Name)
	ed := &fileEditor{
		server:   srv,
		dir:      st.dir.Peek(),
		path:     full,
		name:     entry.Name,
		exists:   true,
		content:  ui.NewSignal(""),
		loading:  ui.NewSignal(true),
		saving:   ui.NewSignal(false),
		errorMsg: ui.NewSignal(""),
	}
	st.editor.Set(ed)
	st.editorOpen.Set(true)
	epoch := st.gen
	go func() {
		var text string
		err := st.withClient(srv, func(client *sftp.Client) error {
			data, err := sshx.ReadTextFile(client, full, sshx.MaxEditableTextBytes)
			if err != nil {
				return err
			}
			text = data
			return nil
		})
		a.post(func() {
			if st.gen != epoch || st.editor.Peek() != ed {
				return
			}
			ed.loading.Set(false)
			if err != nil {
				st.editorOpen.Set(false)
				st.editor.Set(nil)
				msg := filesOpenMessage(ed.name, err)
				st.errorMsg.Set(msg)
				a.notify(iui.ToneDanger, msg)
				return
			}
			ed.content.Set(text)
		})
	}()
}

func (a *App) filesCloseEditor() {
	st := a.fileManager
	if st == nil {
		return
	}
	st.editorOpen.Set(false)
	st.editor.Set(nil)
}

func (a *App) filesSaveEditor() {
	st := a.fileManager
	if st == nil {
		return
	}
	ed := st.editor.Peek()
	if ed == nil || ed.loading.Peek() || ed.saving.Peek() {
		return
	}
	content := ed.content.Peek()
	if len(content) > sshx.MaxEditableTextBytes {
		ed.errorMsg.Set(fmt.Sprintf("The file is larger than %s and can't be saved from the text editor.", formatFileSize(sshx.MaxEditableTextBytes)))
		return
	}
	ed.errorMsg.Set("")
	ed.saving.Set(true)
	epoch := st.gen
	go func() {
		err := st.withClient(ed.server, func(client *sftp.Client) error {
			if !ed.exists {
				exists, err := sshx.Exists(client, ed.path)
				if err != nil {
					return err
				}
				if exists {
					return os.ErrExist
				}
			}
			return sshx.WriteFile(client, ed.path, []byte(content))
		})
		a.post(func() {
			if st.gen != epoch || st.editor.Peek() != ed {
				return
			}
			ed.saving.Set(false)
			if err != nil {
				if errors.Is(err, errFilesReset) {
					return
				}
				ed.errorMsg.Set(filesError(err))
				return
			}
			ed.exists = true
			st.editorOpen.Set(false)
			st.editor.Set(nil)
			a.notify(iui.ToneSuccess, "Saved "+ed.name)
			a.filesReloadCurrent()
		})
	}()
}

// --- name prompt (new file, new folder, rename) ---

func invalidFileName(name string) string {
	if name == "" {
		return "Enter a name."
	}
	if name == "." || name == ".." {
		return "That name is reserved."
	}
	if strings.ContainsAny(name, "/\\\x00") {
		return "Names can't contain slashes."
	}
	return ""
}

func (a *App) filesPromptNewFile() {
	st := a.fileManager
	if st == nil {
		return
	}
	if _, ok := a.filesSelectedServer(); !ok {
		return
	}
	if st.dir.Peek() == "" {
		return
	}
	st.promptTitle.Set("New file")
	st.promptConfirm.Set("Create")
	st.promptValue.Set("")
	st.promptError.Set("")
	st.promptAction = func(name string) { a.filesOpenNew(name) }
	st.promptOpen.Set(true)
}

func (a *App) filesOpenNew(name string) {
	st := a.fileManager
	srv, ok := a.filesSelectedServer()
	if !ok || st == nil {
		return
	}
	dir := st.dir.Peek()
	if dir == "" {
		st.errorMsg.Set("Open a directory first.")
		return
	}
	ed := &fileEditor{
		server:   srv,
		dir:      dir,
		path:     sshx.JoinPath(dir, name),
		name:     name,
		exists:   false,
		content:  ui.NewSignal(""),
		loading:  ui.NewSignal(false),
		saving:   ui.NewSignal(false),
		errorMsg: ui.NewSignal(""),
	}
	st.editor.Set(ed)
	st.editorOpen.Set(true)
}

func (a *App) filesPromptNewFolder() {
	st := a.fileManager
	if st == nil {
		return
	}
	if _, ok := a.filesSelectedServer(); !ok {
		return
	}
	if st.dir.Peek() == "" {
		return
	}
	st.promptTitle.Set("New folder")
	st.promptConfirm.Set("Create")
	st.promptValue.Set("")
	st.promptError.Set("")
	st.promptAction = func(name string) { a.filesCreateFolder(name) }
	st.promptOpen.Set(true)
}

func (a *App) filesCreateFolder(name string) {
	st := a.fileManager
	srv, ok := a.filesSelectedServer()
	if !ok || st == nil {
		return
	}
	dir := st.dir.Peek()
	if dir == "" {
		return
	}
	full := sshx.JoinPath(dir, name)
	epoch := st.gen
	go func() {
		err := st.withClient(srv, func(client *sftp.Client) error {
			exists, err := sshx.Exists(client, full)
			if err != nil {
				return err
			}
			if exists {
				return os.ErrExist
			}
			return sshx.Mkdir(client, full)
		})
		a.post(func() {
			if st.gen != epoch {
				return
			}
			if err != nil {
				if errors.Is(err, errFilesReset) {
					return
				}
				msg := filesError(err)
				st.errorMsg.Set(msg)
				a.notify(iui.ToneDanger, msg)
				return
			}
			a.notify(iui.ToneSuccess, "Created folder "+name)
			a.filesReloadCurrent()
		})
	}()
}

func (a *App) filesPromptRename(entry sshx.FileEntry) {
	st := a.fileManager
	if st == nil {
		return
	}
	if _, ok := a.filesSelectedServer(); !ok {
		return
	}
	dir := st.dir.Peek()
	if dir == "" {
		return
	}
	title := "Rename file"
	if entry.IsDir {
		title = "Rename folder"
	}
	from := sshx.JoinPath(dir, entry.Name)
	st.promptTitle.Set(title)
	st.promptConfirm.Set("Rename")
	st.promptValue.Set(entry.Name)
	st.promptError.Set("")
	st.promptAction = func(name string) {
		if name == entry.Name {
			return
		}
		a.filesRename(from, sshx.JoinPath(dir, name))
	}
	st.promptOpen.Set(true)
}

func (a *App) filesRename(oldPath, newPath string) {
	st := a.fileManager
	srv, ok := a.filesSelectedServer()
	if !ok || st == nil {
		return
	}
	epoch := st.gen
	go func() {
		err := st.withClient(srv, func(client *sftp.Client) error {
			exists, err := sshx.Exists(client, newPath)
			if err != nil {
				return err
			}
			if exists {
				return os.ErrExist
			}
			return sshx.Rename(client, oldPath, newPath)
		})
		a.post(func() {
			if st.gen != epoch {
				return
			}
			if err != nil {
				if errors.Is(err, errFilesReset) {
					return
				}
				msg := filesError(err)
				st.errorMsg.Set(msg)
				a.notify(iui.ToneDanger, msg)
				return
			}
			a.notify(iui.ToneSuccess, "Renamed to "+path.Base(newPath))
			a.filesReloadCurrent()
		})
	}()
}

func (a *App) filesConfirmPrompt() {
	st := a.fileManager
	if st == nil {
		return
	}
	name := strings.TrimSpace(st.promptValue.Peek())
	if msg := invalidFileName(name); msg != "" {
		st.promptError.Set(msg)
		return
	}
	action := st.promptAction
	st.promptOpen.Set(false)
	st.promptAction = nil
	st.promptError.Set("")
	if action != nil {
		action(name)
	}
}

func (a *App) filesClosePrompt() {
	st := a.fileManager
	if st == nil {
		return
	}
	st.promptOpen.Set(false)
	st.promptAction = nil
	st.promptError.Set("")
}

// --- delete ---

func (a *App) filesDelete(entry sshx.FileEntry) {
	st := a.fileManager
	srv, ok := a.filesSelectedServer()
	if !ok || st == nil {
		return
	}
	full := sshx.JoinPath(st.dir.Peek(), entry.Name)
	title := "Delete file?"
	body := fmt.Sprintf("\"%s\" will be permanently removed from %s.", entry.Name, srv.Name)
	if entry.IsDir {
		title = "Delete folder?"
		body = fmt.Sprintf("\"%s\" and its contents will be permanently removed from %s.", entry.Name, srv.Name)
	}
	a.openConfirm(title, body, "Delete", iui.ToneDanger, func() {
		a.confirmOpen.Set(false)
		epoch := st.gen
		go func() {
			err := st.withClient(srv, func(client *sftp.Client) error {
				return sshx.Remove(client, full)
			})
			a.post(func() {
				if st.gen != epoch {
					return
				}
				if err != nil {
					if errors.Is(err, errFilesReset) {
						return
					}
					msg := filesError(err)
					st.errorMsg.Set(msg)
					a.notify(iui.ToneDanger, msg)
					return
				}
				a.notify(iui.ToneSuccess, "Deleted "+entry.Name)
				a.filesReloadCurrent()
			})
		}()
	})
}
