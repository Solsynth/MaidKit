package app

import (
	"errors"
	"sort"
	"strconv"
	"strings"

	"github.com/pkg/sftp"

	"maidkit/internal/model"
	"maidkit/internal/sshx"
)

// filesPane identifies one file manager browser: the tab's primary pane
// follows the selected server, and split file manager panes carry their own
// server and directory.
type filesPane struct {
	// id is "main" for the primary browser, "pane-<serverID>" for a split
	// file manager pane.
	id string
	// serverID is the server this pane browses; 0 follows the tab's
	// server selection.
	serverID int64
}

// filesPrimaryPane returns the tab's main browser.
func (a *App) filesPrimaryPane() *filesPane {
	id := int64(0)
	if srv, ok := a.filesSelectedServer(); ok {
		id = srv.ID
	}
	return &filesPane{id: "main", serverID: id}
}

// paneDir returns the directory the pane browses: the primary pane drives the
// shared listing state, a split pane keeps its own directory.
func (st *filesState) paneDir(pane *filesPane) string {
	if st == nil || pane == nil {
		return ""
	}
	if pane.id == "main" {
		return st.dir.Peek()
	}
	st.splitMu.Lock()
	defer st.splitMu.Unlock()
	return st.splitDirs[pane.id]
}

// paneSetDir records a split pane's directory.
func (st *filesState) paneSetDir(paneID, dir string) {
	st.splitMu.Lock()
	st.splitDirs[paneID] = dir
	st.splitMu.Unlock()
}

// paneServer returns the server a pane browses, if it still exists.
func (a *App) paneServer(pane *filesPane) (model.Server, bool) {
	if pane == nil {
		return model.Server{}, false
	}
	if pane.serverID > 0 {
		return a.serverByID(pane.serverID)
	}
	return a.filesSelectedServer()
}

// filesPaneForServer builds the pane identity of a split file manager pane
// browsing serverID.
func filesPaneForServer(serverID int64) *filesPane {
	return &filesPane{id: "pane-" + strconv.FormatInt(serverID, 10), serverID: serverID}
}

// filesSplitServer returns the server the open second pane browses.
func (a *App) filesSplitServer() (model.Server, bool) {
	st := a.fileManager
	if st == nil {
		return model.Server{}, false
	}
	raw := st.splitServer.Peek()
	if raw == "" {
		return model.Server{}, false
	}
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return model.Server{}, false
	}
	return a.serverByID(id)
}

// filesSplitPane returns the open second pane, or nil when closed.
func (a *App) filesSplitPane() *filesPane {
	srv, ok := a.filesSplitServer()
	if !ok {
		return nil
	}
	return filesPaneForServer(srv.ID)
}

// filesOpenSplit opens the second pane on srv and loads its initial folder.
func (a *App) filesOpenSplit(srv model.Server) {
	st := a.fileManager
	if st == nil {
		return
	}
	id := strconv.FormatInt(srv.ID, 10)
	st.splitMu.Lock()
	st.splitDirs = map[string]string{}
	st.splitServerIDs = map[string]int64{}
	pane := filesPaneForServer(srv.ID)
	st.splitServerIDs[pane.id] = srv.ID
	st.splitMu.Unlock()
	st.splitSel = map[string]bool{}
	st.splitAnchorIdx = -1
	st.splitError.Set("")
	st.splitDir.Set("")
	st.splitEntries.Set(nil)
	st.splitServer.Set(id)
	st.selRev.Set(st.selRev.Peek() + 1)
	a.filesLoadPaneDir(pane, "", a.filesInitialPath(srv))
}

// filesCloseSplit closes the second pane and forgets its listing.
func (a *App) filesCloseSplit() {
	st := a.fileManager
	if st == nil {
		return
	}
	st.splitSeq++
	st.splitServer.Set("")
	st.splitDir.Set("")
	st.splitEntries.Set(nil)
	st.splitLoading.Set(false)
	st.splitError.Set("")
	st.splitSel = map[string]bool{}
	st.splitAnchorIdx = -1
	st.splitMu.Lock()
	st.splitDirs = map[string]string{}
	st.splitServerIDs = map[string]int64{}
	st.splitMu.Unlock()
	st.selRev.Set(st.selRev.Peek() + 1)
}

// filesSplitGo navigates the second pane to the path typed in its path bar.
func (a *App) filesSplitGo() {
	st := a.fileManager
	pane := a.filesSplitPane()
	if st == nil || pane == nil {
		return
	}
	a.filesLoadPaneDir(pane, st.splitDir.Peek(), st.splitDir.Peek())
}

// filesSplitUp navigates the second pane to its parent folder.
func (a *App) filesSplitUp() {
	st := a.fileManager
	pane := a.filesSplitPane()
	if st == nil || pane == nil {
		return
	}
	dir := st.splitDir.Peek()
	if dir == "" {
		return
	}
	a.filesLoadPaneDir(pane, "", sshx.ParentPath(dir))
}

// filesSplitRefresh reloads the second pane's current folder.
func (a *App) filesSplitRefresh() {
	st := a.fileManager
	pane := a.filesSplitPane()
	if st == nil || pane == nil {
		return
	}
	srv, ok := a.filesSplitServer()
	if !ok {
		return
	}
	dir := st.splitDir.Peek()
	if dir == "" {
		dir = a.filesInitialPath(srv)
	}
	a.filesLoadPaneDir(pane, "", dir)
}

// filesLoadPaneDir loads dir into the pane's browser. The primary pane drives
// the shared listing state; a split pane refreshes its own entry list.
func (a *App) filesLoadPaneDir(pane *filesPane, base, input string) {
	st := a.fileManager
	if st == nil || pane == nil {
		return
	}
	srv, ok := a.paneServer(pane)
	if !ok {
		return
	}
	if pane.id == "main" {
		a.filesLoadDir(srv, base, input)
		return
	}
	st.splitSeq++
	seq := st.splitSeq
	epoch := st.gen
	st.splitLoading.Set(true)
	st.splitError.Set("")
	go func() {
		var entries []sshx.FileEntry
		var resolved string
		err := st.withClient(srv, func(client *sftp.Client) error {
			dir, err := sshx.ResolveDir(client, base, input)
			if err != nil {
				return err
			}
			list, err := sshx.ListDir(client, dir)
			if err != nil {
				return err
			}
			resolved, entries = dir, list
			return nil
		})
		a.post(func() {
			if st.gen != epoch || st.splitSeq != seq {
				return
			}
			st.splitLoading.Set(false)
			if err != nil {
				if errors.Is(err, errFilesReset) {
					return
				}
				st.splitError.Set(filesError(err))
				return
			}
			st.splitMu.Lock()
			st.splitServerIDs[pane.id] = srv.ID
			st.splitMu.Unlock()
			st.paneSetDir(pane.id, resolved)
			st.splitDir.Set(resolved)
			st.splitEntries.Set(entries)
			st.splitSel = map[string]bool{}
			st.splitAnchorIdx = -1
			st.selRev.Set(st.selRev.Peek() + 1)
		})
	}()
}

// filesRefreshAfter refreshes the browser that shows dir on serverID: the
// primary pane when it matches, or the split pane browsing that directory.
func (a *App) filesRefreshAfter(serverID int64, dir string) {
	st := a.fileManager
	if st == nil {
		return
	}
	if srv, ok := a.filesSelectedServer(); ok && srv.ID == serverID && st.dir.Peek() == dir {
		a.filesReloadCurrent()
		return
	}
	st.splitMu.Lock()
	paneID := ""
	for id, d := range st.splitDirs {
		if d == dir && st.splitServerIDs[id] == serverID {
			paneID = id
			break
		}
	}
	st.splitMu.Unlock()
	if paneID != "" {
		a.filesLoadPaneDir(filesPaneForServer(serverID), "", dir)
	}
}

// filesSortedEntries filters hidden entries and query and sorts directories
// first, mirroring filesVisibleEntries for the second pane.
func filesSortedEntries(all []sshx.FileEntry, showHidden bool, query, field string, asc bool) []sshx.FileEntry {
	query = strings.ToLower(strings.TrimSpace(query))
	visible := make([]sshx.FileEntry, 0, len(all))
	for _, e := range all {
		if strings.HasPrefix(e.Name, ".") && !showHidden {
			continue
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
	return visible
}
