package app

import (
	"maidkit/internal/model"
	"maidkit/internal/sshx"

	"src.solsynth.dev/islandui/iuf/blueprints/iui"
	s "src.solsynth.dev/islandui/iuf/style"
)

// filesPromptUpload opens the native picker and queues the chosen files and
// folders as upload tasks.
func (a *App) filesPromptUpload() {
	a.filesPromptUploadPicker()
}

// filesPromptUploadFolder opens the native folder picker and queues the
// chosen directory as an upload task.
func (a *App) filesPromptUploadFolder() {
	st := a.fileManager
	if st == nil {
		return
	}
	dir := st.dir.Peek()
	if dir == "" {
		st.errorMsg.Set("Open a remote folder before uploading.")
		return
	}
	folder, err := filePickDirectory("Choose a folder to upload")
	if err != nil || folder == "" {
		return
	}
	a.filesUploadPaths([]string{folder}, dir)
}

// filesPromptDownload asks for a local save path and queues one download.
func (a *App) filesPromptDownload(entry sshx.FileEntry) {
	st := a.fileManager
	srv, ok := a.filesSelectedServer()
	if st == nil || !ok {
		return
	}
	a.filesPromptDownloadOn(srv, st.dir.Peek(), entry)
}

// filesPromptDownloadOn asks for a local save path for one entry on srv.
func (a *App) filesPromptDownloadOn(srv model.Server, dir string, entry sshx.FileEntry) {
	if entry.IsDir {
		return
	}
	dest, err := filePickSavePath(entry.Name)
	if err != nil || dest == "" {
		return
	}
	clip := filesClipboardEntryFor(srv, dir, entry)
	a.fileQueueDownloadAs(clip, dest)
}

// filesDownloadEntry queues downloading one clipboard entry to a local path.
func (a *App) filesDownloadEntry(entry fileClipboardEntry, dest string) {
	if dest == "" {
		return
	}
	a.fileQueueDownloadAs(entry, dest)
}

// piOSFill is the subtle fill used by progress bars in the task list.
func piOSFill() s.Color { return iui.FieldFill }
