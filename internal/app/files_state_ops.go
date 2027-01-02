package app

import (
	"fmt"
	"path"

	"maidkit/internal/model"
	"maidkit/internal/sshx"

	"src.solsynth.dev/islandui/iuf/blueprints/iui"
)

// --- selection ---

// filesEntryPath returns the absolute path of an entry in dir.
func filesEntryPath(dir string, entry sshx.FileEntry) string {
	return sshx.JoinPath(dir, entry.Name)
}

// filesSelect selects an entry, honoring the multi-select and range-select
// modifiers the caller decoded: plain replaces the selection, toggle flips
// the entry, and range extends from the anchor.
func (a *App) filesSelect(dir string, entries []sshx.FileEntry, index int, toggle, rng bool) {
	st := a.fileManager
	if st == nil || index < 0 || index >= len(entries) {
		return
	}
	if rng && st.anchorIdx >= 0 && st.anchorIdx < len(entries) {
		lo, hi := st.anchorIdx, index
		if lo > hi {
			lo, hi = hi, lo
		}
		st.selected = map[string]bool{}
		for i := lo; i <= hi; i++ {
			st.selected[filesEntryPath(dir, entries[i])] = true
		}
		st.selRev.Set(st.selRev.Peek() + 1)
		return
	}
	if toggle {
		p := filesEntryPath(dir, entries[index])
		if st.selected[p] {
			delete(st.selected, p)
		} else {
			st.selected[p] = true
		}
		st.anchorIdx = index
		st.selRev.Set(st.selRev.Peek() + 1)
		return
	}
	st.selected = map[string]bool{filesEntryPath(dir, entries[index]): true}
	st.anchorIdx = index
	st.selRev.Set(st.selRev.Peek() + 1)
}

// filesSelectAll selects every visible entry.
func (a *App) filesSelectAll() {
	st := a.fileManager
	if st == nil {
		return
	}
	visible, _ := a.filesVisibleEntries()
	dir := st.dir.Peek()
	st.selected = map[string]bool{}
	for _, e := range visible {
		st.selected[filesEntryPath(dir, e)] = true
	}
	st.selRev.Set(st.selRev.Peek() + 1)
}

// filesClearSelection forgets the selection.
func (a *App) filesClearSelection() {
	st := a.fileManager
	if st == nil {
		return
	}
	st.selected = map[string]bool{}
	st.anchorIdx = -1
	st.selRev.Set(st.selRev.Peek() + 1)
}

// filesSelectedEntries returns the clipboard entries of the primary pane's
// selection, mirroring Flutter's _entriesForSelection.
func (a *App) filesSelectedEntries() []fileClipboardEntry {
	st := a.fileManager
	if st == nil || len(st.selected) == 0 {
		return nil
	}
	srv, ok := a.filesSelectedServer()
	if !ok {
		return nil
	}
	dir := st.dir.Peek()
	entries := st.entries.Peek()
	var out []fileClipboardEntry
	for _, e := range entries {
		p := filesEntryPath(dir, e)
		if !st.selected[p] {
			continue
		}
		out = append(out, fileClipboardEntry{
			ServerID:   srv.ID,
			ServerName: srv.Name,
			Path:       p,
			Name:       e.Name,
			IsDir:      e.IsDir,
			IsSymlink:  e.IsSymlink,
			Size:       e.Size,
		})
	}
	return out
}

// filesSelectedCount reports how many entries are selected.
func (a *App) filesSelectedCount() int {
	st := a.fileManager
	if st == nil {
		return 0
	}
	return len(st.selected)
}

// --- clipboard (cut/copy/paste) ---

// filesSetClipboard copies or cuts the selection into the shared clipboard.
func (a *App) filesSetClipboard(mode fileClipboardMode) {
	a.filesSetClipboardEntries(mode, a.filesSelectedEntries())
}

// filesSetClipboardEntries copies or cuts explicit entries into the shared
// clipboard, used by both file manager panes.
func (a *App) filesSetClipboardEntries(mode fileClipboardMode, entries []fileClipboardEntry) {
	st := a.fileManager
	if st == nil || len(entries) == 0 {
		return
	}
	st.clipboard = &fileClipboard{Mode: mode, Entries: entries}
	st.clipOpen.Set(true)
	st.selRev.Set(st.selRev.Peek() + 1)
	label := entries[0].Name
	if len(entries) > 1 {
		label = fmt.Sprintf("%d items", len(entries))
	}
	if mode == fileClipboardCopy {
		a.notify(iui.ToneSuccess, "Copied "+label)
	} else {
		a.notify(iui.ToneSuccess, "Cut "+label)
	}
}

// filesClearClipboard empties the clipboard.
func (a *App) filesClearClipboard() {
	st := a.fileManager
	if st == nil {
		return
	}
	st.clipboard = nil
	st.clipOpen.Set(false)
	st.selRev.Set(st.selRev.Peek() + 1)
}

// filesPasteInto pastes the clipboard into the primary pane's directory.
func (a *App) filesPasteInto() {
	st := a.fileManager
	if st == nil {
		return
	}
	a.filePasteInto(a.filesPrimaryPane())
}

// filesCutPaths returns the paths currently held as a cut on serverID, for
// dimming the rows in the listing.
func (st *filesState) cutPaths(serverID int64) map[string]bool {
	if st == nil || st.clipboard == nil || st.clipboard.Mode != fileClipboardCut {
		return nil
	}
	out := make(map[string]bool, len(st.clipboard.Entries))
	for _, e := range st.clipboard.Entries {
		if e.ServerID == serverID {
			out[e.Path] = true
		}
	}
	return out
}

// --- favorites ---

// filesSyncFavorites loads the selected server's favorite directories from
// the vault. Called on the main thread when the server selection changes.
func (a *App) filesSyncFavorites() {
	st := a.fileManager
	if st == nil {
		return
	}
	srv, ok := a.filesSelectedServer()
	if !ok {
		if st.favServer != 0 {
			st.favServer = 0
			st.favorites.Set(nil)
		}
		return
	}
	if srv.ID != st.favServer {
		st.favServer = srv.ID
		st.favorites.Set(append([]string(nil), srv.FileManagementFavorites...))
	}
}

// filesToggleFavorite adds or removes the current directory in the server's
// favorites, persisting through the store.
func (a *App) filesToggleFavorite() {
	st := a.fileManager
	if st == nil {
		return
	}
	srv, ok := a.filesSelectedServer()
	if !ok {
		return
	}
	dir := st.dir.Peek()
	if dir == "" {
		return
	}
	next := append([]string(nil), st.favorites.Peek()...)
	found := false
	for i, f := range next {
		if f == dir {
			next = append(next[:i], next[i+1:]...)
			found = true
			break
		}
	}
	if !found {
		next = append(next, dir)
	}
	draft := model.DraftFromServer(srv, srv.CredentialID)
	draft.FileManagementFavorites = next
	draft.CredentialID = srv.CredentialID
	draft.Credential = nil
	draft.Proxy = nil
	if _, err := a.store.UpdateServer(a.ctx, srv.ID, draft); err != nil {
		a.notify(iui.ToneDanger, "Could not save favorite: "+filesError(err))
		return
	}
	st.favServer = 0 // re-read on next sync
	st.favorites.Set(next)
	a.refreshData()
	a.filesSyncFavorites()
}

// filesRemoveFavorite removes target from the selected server's favorites.
func (a *App) filesRemoveFavorite(target string) {
	st := a.fileManager
	if st == nil {
		return
	}
	srv, ok := a.filesSelectedServer()
	if !ok {
		return
	}
	current := st.favorites.Peek()
	next := make([]string, 0, len(current))
	found := false
	for _, fav := range current {
		if fav == target {
			found = true
			continue
		}
		next = append(next, fav)
	}
	if !found {
		return
	}
	draft := model.DraftFromServer(srv, srv.CredentialID)
	draft.FileManagementFavorites = next
	draft.CredentialID = srv.CredentialID
	draft.Credential = nil
	draft.Proxy = nil
	if _, err := a.store.UpdateServer(a.ctx, srv.ID, draft); err != nil {
		a.notify(iui.ToneDanger, "Could not save favorite: "+filesError(err))
		return
	}
	st.favServer = 0
	st.favorites.Set(next)
	a.refreshData()
	a.filesSyncFavorites()
}

// filesNavigateFavorite navigates the primary pane to a favorite path.
func (a *App) filesNavigateFavorite(target string) {
	st := a.fileManager
	srv, ok := a.filesSelectedServer()
	if st == nil || !ok || target == "" {
		return
	}
	a.filesLoadDir(srv, st.dir.Peek(), target)
}

// filesFavoriteLabel is the short label of a favorite path chip.
func filesFavoriteLabel(p string) string {
	if p == "/" {
		return "/"
	}
	return path.Base(p)
}

// --- archive/extract entry points ---

// filesArchiveSelectionAsZip archives the selection as a zip archive next to
// the first selected entry.
func (a *App) filesArchiveSelectionAsZip() {
	st := a.fileManager
	if st == nil {
		return
	}
	entries := a.filesSelectedEntries()
	if len(entries) == 0 {
		return
	}
	a.fileArchiveEntries(entries, "zip")
}

// filesArchiveSelectionAsTarGz archives the selection as a tar.gz archive.
func (a *App) filesArchiveSelectionAsTarGz() {
	st := a.fileManager
	if st == nil {
		return
	}
	entries := a.filesSelectedEntries()
	if len(entries) == 0 {
		return
	}
	a.fileArchiveEntries(entries, "targz")
}

// filesExtractEntry extracts one supported archive in its directory.
func (a *App) filesExtractEntry(entry fileClipboardEntry) {
	a.fileExtractArchive(entry)
}

// filesDeleteSelection deletes the selected entries with confirmation.
func (a *App) filesDeleteSelection() {
	st := a.fileManager
	if st == nil {
		return
	}
	entries := a.filesSelectedEntries()
	if len(entries) == 0 {
		return
	}
	label := entries[0].Name
	body := "This file will be permanently removed."
	if len(entries) > 1 {
		label = fileQueueSummary(len(entries))
		body = "The selected files and folders will be permanently removed."
	} else if entries[0].IsDir {
		body = "This folder and its contents will be permanently removed."
	}
	a.openConfirm("Delete "+label+"?", body, "Delete", iui.ToneDanger, func() {
		a.confirmOpen.Set(false)
		a.fileDeleteEntries(entries)
	})
}

// filesDownloadSelection queues downloads of the selected entries to local
// paths the user picks with the native save dialogs.
func (a *App) filesDownloadSelection() {
	a.filesDownloadEntries(a.filesSelectedEntries())
}

// filesDownloadEntries downloads one entry to a chosen file path, or several
// entries into a chosen folder.
func (a *App) filesDownloadEntries(entries []fileClipboardEntry) {
	if len(entries) == 0 {
		return
	}
	if len(entries) == 1 {
		dest, err := filePickSavePath(entries[0].Name)
		if err != nil || dest == "" {
			return
		}
		a.fileQueueDownloadAs(entries[0], dest)
		return
	}
	dest, err := filePickDirectory("Choose where to save the downloads")
	if err != nil || dest == "" {
		return
	}
	for _, entry := range entries {
		a.fileQueueDownload(entry, dest)
	}
	a.notify(iui.ToneSuccess, fileQueueSummary(len(entries)))
}

// filesDeleteEntriesConfirm asks for confirmation, then deletes entries.
func (a *App) filesDeleteEntriesConfirm(entries []fileClipboardEntry) {
	if len(entries) == 0 {
		return
	}
	label := entries[0].Name
	body := "This file will be permanently removed."
	if len(entries) > 1 {
		label = fmt.Sprintf("%d items", len(entries))
		body = "The selected files and folders will be permanently removed."
	} else if entries[0].IsDir {
		body = "This folder and its contents will be permanently removed."
	}
	a.openConfirm("Delete "+label+"?", body, "Delete", iui.ToneDanger, func() {
		a.confirmOpen.Set(false)
		a.fileDeleteEntries(entries)
	})
}

// filesClipboardEntryFor builds a clipboard entry from a listing row.
func filesClipboardEntryFor(srv model.Server, dir string, entry sshx.FileEntry) fileClipboardEntry {
	return fileClipboardEntry{
		ServerID:   srv.ID,
		ServerName: srv.Name,
		Path:       filesEntryPath(dir, entry),
		Name:       entry.Name,
		IsDir:      entry.IsDir,
		IsSymlink:  entry.IsSymlink,
		Size:       entry.Size,
	}
}

// filesDragPayload returns the drag payload for a row, dragging the whole
// selection when the row is part of it.
func (a *App) filesDragPayload(srv model.Server, dir string, entries []sshx.FileEntry, selected map[string]bool, entry sshx.FileEntry) fileDrag {
	var items []fileClipboardEntry
	if selected[filesEntryPath(dir, entry)] {
		for _, e := range entries {
			if selected[filesEntryPath(dir, e)] {
				items = append(items, filesClipboardEntryFor(srv, dir, e))
			}
		}
	}
	if len(items) == 0 {
		items = []fileClipboardEntry{filesClipboardEntryFor(srv, dir, entry)}
	}
	return fileDrag{Clipboard: fileClipboard{Mode: fileClipboardCopy, Entries: items}}
}

// filesSplitSelect selects an entry in the second pane, honoring toggle
// and range modifiers.
func (a *App) filesSplitSelect(dir string, entries []sshx.FileEntry, index int, toggle, rng bool) {
	st := a.fileManager
	if st == nil || index < 0 || index >= len(entries) {
		return
	}
	if rng && st.splitAnchorIdx >= 0 && st.splitAnchorIdx < len(entries) {
		lo, hi := st.splitAnchorIdx, index
		if lo > hi {
			lo, hi = hi, lo
		}
		st.splitSel = map[string]bool{}
		for i := lo; i <= hi; i++ {
			st.splitSel[filesEntryPath(dir, entries[i])] = true
		}
		st.selRev.Set(st.selRev.Peek() + 1)
		return
	}
	p := filesEntryPath(dir, entries[index])
	if toggle {
		if st.splitSel[p] {
			delete(st.splitSel, p)
		} else {
			st.splitSel[p] = true
		}
	} else {
		st.splitSel = map[string]bool{p: true}
	}
	st.splitAnchorIdx = index
	st.selRev.Set(st.selRev.Peek() + 1)
}

// filesSplitSelectAll selects every visible entry in the second pane.
func (a *App) filesSplitSelectAll() {
	st := a.fileManager
	if st == nil {
		return
	}
	if _, ok := a.filesSplitServer(); !ok {
		return
	}
	dir := st.splitDir.Peek()
	st.splitSel = map[string]bool{}
	for _, e := range filesSortedEntries(st.splitEntries.Peek(), st.showHidden.Peek(), "", st.sortField.Peek(), st.sortAsc.Peek()) {
		st.splitSel[filesEntryPath(dir, e)] = true
	}
	st.selRev.Set(st.selRev.Peek() + 1)
}

// filesSplitClearSelection forgets the second pane's selection.
func (a *App) filesSplitClearSelection() {
	st := a.fileManager
	if st == nil {
		return
	}
	st.splitSel = map[string]bool{}
	st.splitAnchorIdx = -1
	st.selRev.Set(st.selRev.Peek() + 1)
}

// filesSplitSelectedEntries returns the second pane's selected rows.
func (a *App) filesSplitSelectedEntries() []fileClipboardEntry {
	st := a.fileManager
	if st == nil || len(st.splitSel) == 0 {
		return nil
	}
	srv, ok := a.filesSplitServer()
	if !ok {
		return nil
	}
	dir := st.splitDir.Peek()
	var out []fileClipboardEntry
	for _, e := range st.splitEntries.Peek() {
		if st.splitSel[filesEntryPath(dir, e)] {
			out = append(out, filesClipboardEntryFor(srv, dir, e))
		}
	}
	return out
}
