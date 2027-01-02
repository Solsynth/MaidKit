package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/pkg/sftp"

	"maidkit/internal/model"
	"maidkit/internal/sshx"

	"src.solsynth.dev/islandui/iuf/blueprints/iui"
	"src.solsynth.dev/islandui/iuf/ui"
	"src.solsynth.dev/islandui/iuf/ui/editor"
)

// slicesEqualStrings compares two string slices by value.
func slicesEqualStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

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

// fileEditor is the tabbed text editor's model for one file.
type fileEditor struct {
	id       string
	server   model.Server
	dir      string
	path     string
	name     string
	exists   bool // false for a new file created from the prompt
	original string
	// content drives the editor's buffer and the save path; the buffer
	// (buf) and editor state (st) exist once the first frame mounts them.
	content     *ui.Signal[string]
	buf         *editor.Buffer
	st          *editor.State
	bufText     string
	dirty       *ui.Signal[bool]
	loading     *ui.Signal[bool]
	saving      *ui.Signal[bool]
	errorMsg    *ui.Signal[string]
	lineNumbers *ui.Signal[bool]
	wordWrap    *ui.Signal[bool]
	saveStatus  *ui.Signal[string]
	// View options: code/split/preview, font zoom, outline.
	viewSegment *ui.Signal[int] // 0 code · 1 split · 2 preview
	splitRatio  *ui.Signal[float32]
	fontSize    *ui.Signal[float32]
	showOutline *ui.Signal[bool]
	// Bytes-backed previews: images and binaries load once into
	// previewBytesCache (nil until fetched, sentinel empty on error).
	previewBytesCache []byte
	previewZoom       *ui.Signal[float32]
	// kindOverride marks an extensionless file detected as binary when it
	// was opened, so it previews as binary instead of text.
	kindOverride *fileViewKind
	// External editor mirror sync: the active session and its UI status.
	extMu            sync.Mutex
	external         *fileExternalSync
	externalStatus   *ui.Signal[string]
	externalConflict *ui.Signal[string]
}

func newFileEditor(srv model.Server, dir, fullPath, name string, exists bool) *fileEditor {
	ed := &fileEditor{
		id:          fmt.Sprintf("%d:%s", srv.ID, fullPath),
		server:      srv,
		dir:         dir,
		path:        fullPath,
		name:        name,
		exists:      exists,
		content:     ui.NewSignal(""),
		dirty:       ui.NewSignal(false),
		loading:     ui.NewSignal(exists),
		saving:      ui.NewSignal(false),
		errorMsg:    ui.NewSignal(""),
		lineNumbers: ui.NewSignal(true),
		wordWrap:    ui.NewSignal(false),
		saveStatus:  ui.NewSignal("Saved"),
		viewSegment: ui.NewSignal(0),
		splitRatio:  ui.NewSignal(float32(50)),
		fontSize:    ui.NewSignal(float32(editorDefaultFontSize)),
		showOutline: ui.NewSignal(false),
		previewZoom: ui.NewSignal(float32(1)),

		externalStatus:   ui.NewSignal(""),
		externalConflict: ui.NewSignal(""),
	}
	if exists {
		ed.saveStatus.Set("Loading…")
	} else {
		ed.saveStatus.Set("New file")
	}
	return ed
}

// previewBytes returns the raw bytes backing an image or binary preview,
// fetching them over SFTP once and caching the result.
func (ed *fileEditor) previewBytes() ([]byte, error) {
	if ed.previewBytesCache != nil {
		return ed.previewBytesCache, nil
	}
	st := a2files(ed)
	if st == nil {
		return nil, errFilesReset
	}
	var data []byte
	err := st.withClient(ed.server, func(client *sftp.Client) error {
		in, err := client.Open(ed.path)
		if err != nil {
			return err
		}
		defer in.Close()
		if info, err := in.Stat(); err == nil && info.Size() > fileMaxPreviewBytes {
			return errFileTooLargePreview
		}
		const chunk = 256 * 1024
		buf := make([]byte, 0, chunk)
		tmp := make([]byte, chunk)
		for {
			n, rerr := in.Read(tmp)
			if n > 0 {
				buf = append(buf, tmp[:n]...)
			}
			if rerr == io.EOF {
				break
			}
			if rerr != nil {
				return rerr
			}
			if len(buf) > fileMaxPreviewBytes {
				return errFileTooLargePreview
			}
		}
		data = buf
		return nil
	})
	if err != nil {
		return nil, err
	}
	ed.previewBytesCache = data
	return data, nil
}

// errFileTooLargePreview reports a preview file over the in-app limit.
var errFileTooLargePreview = errors.New("file: too large to preview")

// a2files returns the app's file manager state for the editor's server.
func a2files(ed *fileEditor) *filesState {
	// fileEditor keeps no app pointer; the caller (filePreviewView) passes
	// through the package-level app set at view build. Look it up through
	// the editor's registry in filesState.
	return currentFilesState(ed)
}

// viewKind classifies the file for preview and editing, honoring a binary
// detection made when the file was opened.
func (ed *fileEditor) viewKind() fileViewKind {
	if ed != nil && ed.kindOverride != nil {
		return *ed.kindOverride
	}
	if ed == nil {
		return fileViewCode
	}
	return classifyFileViewKind(ed.name)
}

func (e *fileEditor) syncDirty() {
	isDirty := e.content.Peek() != e.original || !e.exists
	e.dirty.Set(isDirty)
	if e.saving.Peek() {
		e.saveStatus.Set("Saving…")
	} else if e.loading.Peek() {
		e.saveStatus.Set("Loading…")
	} else if isDirty {
		e.saveStatus.Set("Unsaved changes")
	} else {
		e.saveStatus.Set("Saved")
	}
}

// editorsByApp maps every filesState to the App that owns it, so editors can
// reach the shared SFTP connection cache without an App pointer of their own.
var (
	editorsMu       sync.Mutex
	editorsByEditor = map[string]*filesState{}
)

// registerEditorForState records which state owns an editor id.
func registerEditorForState(st *filesState, ed *fileEditor) {
	editorsMu.Lock()
	editorsByEditor[ed.id] = st
	editorsMu.Unlock()
}

// currentFilesState finds the state owning ed, for preview fetches.
func currentFilesState(ed *fileEditor) *filesState {
	editorsMu.Lock()
	defer editorsMu.Unlock()
	return editorsByEditor[ed.id]
}

// filesState holds the File manager workspace tab's state: the selected
// server, browsed directory, reusable SFTP connections per server, tabbed
// editors and prompt dialogs. Signal writes happen on the main thread; network
// work runs in goroutines and posts its results back.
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

	// Browser navigation, filter, sort and menu state.
	back        []string
	forward     []string
	canBack     *ui.Signal[bool]
	canForward  *ui.Signal[bool]
	showHidden  *ui.Signal[bool]
	filterOpen  *ui.Signal[bool]
	filterQuery *ui.Signal[string]
	sortField   *ui.Signal[string] // name | size | modified
	sortAsc     *ui.Signal[bool]
	pathEditing *ui.Signal[bool]
	menuOpen    *ui.Signal[bool]

	listSeq int

	editors    map[string]*fileEditor
	editorOpen *ui.Signal[bool]
	editor     *ui.Signal[*fileEditor]

	promptOpen    *ui.Signal[bool]
	promptTitle   *ui.Signal[string]
	promptConfirm *ui.Signal[string]
	promptValue   *ui.Signal[string]
	promptError   *ui.Signal[string]
	promptAction  func(name string)

	// tasks is the file operations' background queue: uploads, downloads,
	// copies, moves and server-to-server transfers run one at a time with
	// pause/resume/retry/cancel controls.
	tasks fileTaskQueue

	// Multi-select of the primary pane's entries, by absolute path.
	selected  map[string]bool
	anchorIdx int
	selRev    *ui.Signal[int]
	clipOpen  *ui.Signal[bool]
	clipboard *fileClipboard
	favOpen   *ui.Signal[bool]
	favorites *ui.Signal[[]string]
	favServer int64 // server the favorites belong to

	// Transfer conflict dialog (the Ask setting): the transfer goroutine
	// blocks on conflictAnswer while the dialog is open.
	conflictOpen    *ui.Signal[bool]
	conflictAskName *ui.Signal[string]
	conflictAnswer  chan fileConflictAnswer

	// Secondary (split) file manager pane: a second server's browser.
	splitMu        sync.Mutex
	splitDirs      map[string]string
	splitServerIDs map[string]int64
	splitSeq       int
	splitServer    *ui.Signal[string]
	splitDir       *ui.Signal[string]
	splitEntries   *ui.Signal[[]sshx.FileEntry]
	splitLoading   *ui.Signal[bool]
	splitError     *ui.Signal[string]
	splitSel       map[string]bool
	splitAnchorIdx int
	splitRatio     *ui.Signal[float32]
	splitPickOpen  *ui.Signal[bool]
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

		canBack:     ui.NewSignal(false),
		canForward:  ui.NewSignal(false),
		showHidden:  ui.NewSignal(false),
		filterOpen:  ui.NewSignal(false),
		filterQuery: ui.NewSignal(""),
		sortField:   ui.NewSignal("name"),
		sortAsc:     ui.NewSignal(true),
		pathEditing: ui.NewSignal(false),
		menuOpen:    ui.NewSignal(false),

		editors:    map[string]*fileEditor{},
		editorOpen: ui.NewSignal(false),
		editor:     ui.NewSignal[*fileEditor](nil),

		promptOpen:    ui.NewSignal(false),
		promptTitle:   ui.NewSignal(""),
		promptConfirm: ui.NewSignal("OK"),
		promptValue:   ui.NewSignal(""),
		promptError:   ui.NewSignal(""),

		selected:  map[string]bool{},
		selRev:    ui.NewSignal(0),
		clipOpen:  ui.NewSignal(false),
		favOpen:   ui.NewSignal(false),
		favorites: ui.NewSignalFunc[[]string](nil, slicesEqualStrings),

		conflictOpen:    ui.NewSignal(false),
		conflictAskName: ui.NewSignal(""),

		splitMu:        sync.Mutex{},
		splitDirs:      map[string]string{},
		splitServerIDs: map[string]int64{},
		splitServer:    ui.NewSignal(""),
		splitDir:       ui.NewSignal(""),
		splitEntries:   ui.NewSignalFunc[[]sshx.FileEntry](nil, nil),
		splitLoading:   ui.NewSignal(false),
		splitError:     ui.NewSignal(""),
		splitSel:       map[string]bool{},
		splitAnchorIdx: -1,
		splitRatio:     ui.NewSignal(float32(50)),
		splitPickOpen:  ui.NewSignal(false),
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
	st.back = nil
	st.forward = nil
	st.canBack.Set(false)
	st.canForward.Set(false)
	st.filterOpen.Set(false)
	st.filterQuery.Set("")
	st.pathEditing.Set(false)
	st.menuOpen.Set(false)
	for _, ed := range st.editors {
		a.fileExternalStop(ed)
	}
	st.editors = map[string]*fileEditor{}
	st.editorOpen.Set(false)
	st.editor.Set(nil)
	st.promptOpen.Set(false)
	st.promptValue.Set("")
	st.promptError.Set("")
	st.promptAction = nil
	st.selected = map[string]bool{}
	st.anchorIdx = -1
	st.selRev.Set(st.selRev.Peek() + 1)
	st.clipboard = nil
	st.clipOpen.Set(false)
	st.favOpen.Set(false)
	st.favorites.Set(nil)
	st.favServer = 0
	st.conflictOpen.Set(false)
	st.conflictAskName.Set("")
	if st.conflictAnswer != nil {
		select {
		case st.conflictAnswer <- fileConflictAnswer{conflictSkip, false}:
		default:
		}
		st.conflictAnswer = nil
	}
	st.splitMu.Lock()
	st.splitDirs = map[string]string{}
	st.splitServerIDs = map[string]int64{}
	st.splitSel = map[string]bool{}
	st.splitMu.Unlock()
	st.splitAnchorIdx = -1
	st.splitSeq++
	st.splitServer.Set("")
	st.splitDir.Set("")
	st.splitEntries.Set(nil)
	st.splitLoading.Set(false)
	st.splitError.Set("")
	st.splitPickOpen.Set(false)
	st.splitRatio.Set(float32(50))
	for _, t := range st.tasks.snapshot() {
		st.tasks.Cancel(t)
	}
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
	a.filesSyncFavorites()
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
	a.filesSyncFavorites()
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
		st.selected = map[string]bool{}
		st.anchorIdx = -1
		st.selRev.Set(st.selRev.Peek() + 1)
	}
	a.filesSyncFavorites()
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
	st.selected = map[string]bool{}
	st.anchorIdx = -1
	st.selRev.Set(st.selRev.Peek() + 1)
	srv, ok := a.filesSelectedServer()
	if !ok {
		st.listSeq++
		st.loading.Set(false)
		return
	}
	a.filesSyncFavorites()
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
		errors.Is(err, sshx.ErrBinaryFile) || errors.Is(err, errFileSkipped) ||
		errors.Is(err, errAskAbandoned) || errors.Is(err, errFileTaskCanceled) ||
		errors.Is(err, context.Canceled) {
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
	a.filesLoadDirMode(server, base, input, true)
}

func (a *App) filesLoadDirMode(server model.Server, base, input string, recordHistory bool) {
	st := a.fileManager
	if st == nil {
		return
	}
	prevDir := st.dir.Peek()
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
			if recordHistory && prevDir != "" && prevDir != resolved {
				st.back = append(st.back, prevDir)
				st.forward = nil
				st.canBack.Set(len(st.back) > 0)
				st.canForward.Set(false)
			}
			if prevDir != resolved {
				st.selected = map[string]bool{}
				st.anchorIdx = -1
				st.selRev.Set(st.selRev.Peek() + 1)
			}
			st.dir.Set(resolved)
			st.path.Set(resolved)
			st.entries.Set(entries)
		})
	}()
}

// filesBack navigates to the previous directory in history.
func (a *App) filesBack() {
	st := a.fileManager
	srv, ok := a.filesSelectedServer()
	if !ok || st == nil || len(st.back) == 0 {
		return
	}
	target := st.back[len(st.back)-1]
	st.back = st.back[:len(st.back)-1]
	if cur := st.dir.Peek(); cur != "" && cur != target {
		st.forward = append(st.forward, cur)
	}
	st.canBack.Set(len(st.back) > 0)
	st.canForward.Set(len(st.forward) > 0)
	a.filesLoadDirMode(srv, "", target, false)
}

// filesForward navigates to the next directory in history.
func (a *App) filesForward() {
	st := a.fileManager
	srv, ok := a.filesSelectedServer()
	if !ok || st == nil || len(st.forward) == 0 {
		return
	}
	target := st.forward[len(st.forward)-1]
	st.forward = st.forward[:len(st.forward)-1]
	if cur := st.dir.Peek(); cur != "" && cur != target {
		st.back = append(st.back, cur)
	}
	st.canBack.Set(len(st.back) > 0)
	st.canForward.Set(len(st.forward) > 0)
	a.filesLoadDirMode(srv, "", target, false)
}

// filesToggleHidden toggles display of dotfiles in the directory listing.
func (a *App) filesToggleHidden() {
	st := a.fileManager
	if st == nil {
		return
	}
	st.showHidden.Set(!st.showHidden.Peek())
}

// filesToggleSort sorts by field, flipping direction when already active.
func (a *App) filesToggleSort(field string) {
	st := a.fileManager
	if st == nil {
		return
	}
	if st.sortField.Peek() == field {
		st.sortAsc.Set(!st.sortAsc.Peek())
		return
	}
	st.sortField.Set(field)
	st.sortAsc.Set(true)
}

// filesVisibleEntries filters hidden/query entries and sorts directories first.
func (a *App) filesVisibleEntries() (visible []sshx.FileEntry, hiddenCount int) {
	st := a.fileManager
	if st == nil {
		return nil, 0
	}
	all := st.entries.Get()
	showHidden := st.showHidden.Get()
	query := strings.ToLower(strings.TrimSpace(st.filterQuery.Get()))
	field := st.sortField.Get()
	asc := st.sortAsc.Get()

	visible = make([]sshx.FileEntry, 0, len(all))
	for _, e := range all {
		if strings.HasPrefix(e.Name, ".") {
			hiddenCount++
			if !showHidden {
				continue
			}
		}
		if query != "" && !strings.Contains(strings.ToLower(e.Name), query) {
			continue
		}
		visible = append(visible, e)
	}
	sort.SliceStable(visible, func(i, j int) bool {
		aDir, bDir := visible[i].IsDir, visible[j].IsDir
		if aDir != bDir {
			return aDir
		}
		var cmp int
		switch field {
		case "size":
			switch {
			case visible[i].Size < visible[j].Size:
				cmp = -1
			case visible[i].Size > visible[j].Size:
				cmp = 1
			}
		case "modified":
			switch {
			case visible[i].Modified.Before(visible[j].Modified):
				cmp = -1
			case visible[i].Modified.After(visible[j].Modified):
				cmp = 1
			}
		default:
			cmp = strings.Compare(strings.ToLower(visible[i].Name), strings.ToLower(visible[j].Name))
		}
		if cmp == 0 {
			cmp = strings.Compare(strings.ToLower(visible[i].Name), strings.ToLower(visible[j].Name))
		}
		if asc {
			return cmp < 0
		}
		return cmp > 0
	})
	return visible, hiddenCount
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

func (a *App) openFileEditorTab(ed *fileEditor) string {
	st := a.fileManager
	if st == nil || ed == nil {
		return ""
	}
	if st.editors == nil {
		st.editors = map[string]*fileEditor{}
	}
	st.editors[ed.id] = ed
	st.editor.Set(ed)
	st.editorOpen.Set(true)

	// Reuse an existing workspace tab for the same server + path.
	for _, tab := range a.workspaceTabs.Peek() {
		data := tab.dataPeek()
		if data == nil {
			continue
		}
		for paneID, pane := range data.Panes {
			if pane != nil && pane.Content != nil &&
				pane.Content.Kind == contentFileEditor &&
				pane.Content.ServerID != nil && *pane.Content.ServerID == ed.server.ID &&
				pane.Content.Path == ed.path {
				tab.focused.Set(paneID)
				a.workspaceSelectTab(tab.ID)
				return tab.ID
			}
		}
	}

	srvID := ed.server.ID
	content := &workspaceContent{
		Kind:     contentFileEditor,
		ServerID: &srvID,
		Path:     ed.path,
		FileName: ed.name,
		Title:    ed.name,
		IsRemote: true,
	}
	tabID := "editor-" + strconv.FormatInt(ed.server.ID, 10) + "-" + strconv.Itoa(len(st.editors))
	for a.workspaceTabByID(tabID) != nil {
		tabID += "x"
	}
	tab := newWorkspaceTab(tabID, "main", content)
	tabs := append(append([]*workspaceTab{}, a.workspaceTabs.Peek()...), tab)
	a.workspaceTabs.Set(tabs)
	a.workspaceSelected.Set(tabID)
	a.finishWorkspaceMutation(true)
	return tabID
}

func (a *App) fileEditorByContent(content *workspaceContent) *fileEditor {
	st := a.fileManager
	if st == nil || content == nil || content.ServerID == nil {
		return nil
	}
	key := fmt.Sprintf("%d:%s", *content.ServerID, content.Path)
	return st.editors[key]
}

func (a *App) releaseFileEditor(content *workspaceContent) {
	st := a.fileManager
	if st == nil || content == nil || content.ServerID == nil {
		return
	}
	key := fmt.Sprintf("%d:%s", *content.ServerID, content.Path)
	ed := st.editors[key]
	a.fileExternalStop(ed)
	delete(st.editors, key)
	if st.editor.Peek() == ed {
		var next *fileEditor
		for _, remaining := range st.editors {
			next = remaining
			break
		}
		st.editor.Set(next)
		st.editorOpen.Set(next != nil)
	}
}

func (a *App) filesOpenFile(entry sshx.FileEntry) {
	st := a.fileManager
	srv, ok := a.filesSelectedServer()
	if !ok || st == nil {
		return
	}
	full := sshx.JoinPath(st.dir.Peek(), entry.Name)
	a.filesOpenFileWithMode(srv, full, entry.Name, false)
}

// filesOpenFileWithMode opens full in an editor tab, optionally launching
// the external editor once the content is loaded.
func (a *App) filesOpenFileWithMode(srv model.Server, full, name string, external bool) {
	st := a.fileManager
	if st == nil {
		return
	}
	key := fmt.Sprintf("%d:%s", srv.ID, full)
	if existing, ok := st.editors[key]; ok {
		a.openFileEditorTab(existing)
		if external {
			a.fileExternalOpen(existing)
		}
		return
	}
	ed := newFileEditor(srv, path.Dir(full), full, name, true)
	kind := classifyFileViewKind(name)
	if kind == fileViewImage || kind == fileViewBinary {
		registerEditorForState(st, ed)
		ed.loading.Set(false)
		ed.syncDirty()
		a.openFileEditorTab(ed)
		if external {
			a.fileExternalOpen(ed)
		}
		return
	}
	registerEditorForState(st, ed)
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
			if st.gen != epoch {
				return
			}
			ed.loading.Set(false)
			if err != nil {
				if errors.Is(err, sshx.ErrBinaryFile) {
					binary := fileViewBinary
					ed.kindOverride = &binary
					ed.loading.Set(false)
					ed.original = ""
					ed.content.Set("")
					ed.syncDirty()
					a.openFileEditorTab(ed)
					return
				}
				if st.editor.Peek() == ed {
					st.editorOpen.Set(false)
					st.editor.Set(nil)
				}
				msg := filesOpenMessage(ed.name, err)
				st.errorMsg.Set(msg)
				a.notify(iui.ToneDanger, msg)
				return
			}
			ed.original = text
			ed.content.Set(text)
			ed.syncDirty()
			a.openFileEditorTab(ed)
			if external {
				a.fileExternalOpen(ed)
			}
		})
	}()
}

func (a *App) filesReloadEditor(ed *fileEditor) {
	st := a.fileManager
	if st == nil || ed == nil || !ed.exists || ed.loading.Peek() || ed.saving.Peek() {
		return
	}
	ed.errorMsg.Set("")
	ed.loading.Set(true)
	ed.saveStatus.Set("Loading…")
	epoch := st.gen
	go func() {
		var text string
		err := st.withClient(ed.server, func(client *sftp.Client) error {
			data, err := sshx.ReadTextFile(client, ed.path, sshx.MaxEditableTextBytes)
			if err != nil {
				return err
			}
			text = data
			return nil
		})
		a.post(func() {
			if st.gen != epoch {
				return
			}
			ed.loading.Set(false)
			if err != nil {
				if !errors.Is(err, errFilesReset) {
					ed.errorMsg.Set(filesOpenMessage(ed.name, err))
				}
				ed.syncDirty()
				return
			}
			ed.original = text
			ed.content.Set(text)
			ed.syncDirty()
		})
	}()
}

func (a *App) filesCloseEditor() {
	st := a.fileManager
	if st == nil {
		return
	}
	ed := st.editor.Peek()
	if ed == nil {
		st.editorOpen.Set(false)
		return
	}
	for _, tab := range a.workspaceTabs.Peek() {
		data := tab.dataPeek()
		if data == nil {
			continue
		}
		for _, pane := range data.Panes {
			if pane != nil && pane.Content != nil &&
				pane.Content.Kind == contentFileEditor &&
				pane.Content.ServerID != nil && *pane.Content.ServerID == ed.server.ID &&
				pane.Content.Path == ed.path {
				a.workspaceCloseTab(tab.ID, false)
				return
			}
		}
	}
	a.fileExternalStop(ed)
	delete(st.editors, ed.id)
	st.editorOpen.Set(false)
	st.editor.Set(nil)
}

func (a *App) filesSaveEditor() {
	st := a.fileManager
	if st == nil {
		return
	}
	a.filesSaveSpecificEditor(st.editor.Peek())
}

func (a *App) filesSaveSpecificEditor(ed *fileEditor) {
	st := a.fileManager
	if st == nil || ed == nil || ed.loading.Peek() || ed.saving.Peek() {
		return
	}
	content := ed.content.Peek()
	if len(content) > sshx.MaxEditableTextBytes {
		ed.errorMsg.Set(fmt.Sprintf("The file is larger than %s and can't be saved from the text editor.", formatFileSize(sshx.MaxEditableTextBytes)))
		return
	}
	ed.errorMsg.Set("")
	ed.saving.Set(true)
	ed.saveStatus.Set("Saving…")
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
			if st.gen != epoch {
				return
			}
			ed.saving.Set(false)
			if err != nil {
				if errors.Is(err, errFilesReset) {
					return
				}
				ed.errorMsg.Set(filesError(err))
				ed.syncDirty()
				return
			}
			ed.exists = true
			ed.original = content
			ed.syncDirty()
			a.fileExternalSyncFromInApp(ed, content)
			a.notify(iui.ToneSuccess, "Saved "+ed.name)
			if st.dir.Peek() == ed.dir {
				a.filesReloadCurrent()
			}
		})
	}()
}

// fileEditorLanguage returns a short display label for the editor status bar.
func fileEditorLanguage(name string) string {
	ext := strings.ToLower(path.Ext(name))
	switch ext {
	case ".yaml", ".yml":
		return "YAML"
	case ".json":
		return "JSON"
	case ".go":
		return "Go"
	case ".sh", ".bash", ".zsh":
		return "Shell"
	case ".md", ".markdown":
		return "Markdown"
	case ".py":
		return "Python"
	case ".js", ".mjs", ".cjs":
		return "JavaScript"
	case ".ts", ".tsx":
		return "TypeScript"
	case ".toml":
		return "TOML"
	case ".xml", ".svg":
		return "XML"
	case ".ini", ".conf", ".cfg", ".env":
		return "Config"
	case ".sql":
		return "SQL"
	case ".html", ".htm":
		return "HTML"
	case ".css", ".scss":
		return "CSS"
	case ".rs":
		return "Rust"
	case ".txt":
		return "Text"
	default:
		return "Plain Text"
	}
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
	ed := newFileEditor(srv, dir, sshx.JoinPath(dir, name), name, false)
	registerEditorForState(st, ed)
	ed.dirty.Set(true)
	a.openFileEditorTab(ed)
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
	srv, ok := a.filesSelectedServer()
	if st == nil || !ok {
		return
	}
	a.filesPromptRenameTarget(srv, st.dir.Peek(), entry)
}

// filesPromptRenameTarget asks for a new name for entry on srv in dir.
func (a *App) filesPromptRenameTarget(srv model.Server, dir string, entry sshx.FileEntry) {
	st := a.fileManager
	if st == nil || dir == "" {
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
		a.filesRenameOn(srv, from, sshx.JoinPath(dir, name))
	}
	st.promptOpen.Set(true)
}

func (a *App) filesRename(oldPath, newPath string) {
	srv, ok := a.filesSelectedServer()
	if !ok || a.fileManager == nil {
		return
	}
	a.filesRenameOn(srv, oldPath, newPath)
}

// filesRenameOn renames oldPath to newPath on srv.
func (a *App) filesRenameOn(srv model.Server, oldPath, newPath string) {
	st := a.fileManager
	if st == nil {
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
			a.filesRefreshAfter(srv.ID, path.Dir(newPath))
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
