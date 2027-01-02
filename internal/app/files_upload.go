package app

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/pkg/sftp"

	"maidkit/internal/model"
	"maidkit/internal/sshx"

	"src.solsynth.dev/islandui/iuf"
	"src.solsynth.dev/islandui/iuf/blueprints/iui"
)

// --- native file pickers ---

// filePickPaths shows the native open dialog and returns the chosen paths,
// or nil when the user cancels.
func filePickPaths(title string, multiple bool) ([]string, error) {
	paths, err := iuf.Dialog.Open(iuf.OpenDialogOptions{
		Title:    title,
		Multiple: multiple,
	})
	if err != nil {
		return nil, err
	}
	return paths, nil
}

// filePickDirectory shows the native directory picker.
func filePickDirectory(title string) (string, error) {
	paths, err := iuf.Dialog.Open(iuf.OpenDialogOptions{
		Title:     title,
		Directory: true,
	})
	if err != nil {
		return "", err
	}
	if len(paths) == 0 {
		return "", nil
	}
	return paths[0], nil
}

// filePickSavePath shows the native save dialog for a download's target file.
func filePickSavePath(name string) (string, error) {
	return iuf.Dialog.Save(iuf.SaveDialogOptions{
		Title:       "Save " + name,
		DefaultPath: name,
	})
}

// --- UI entry points for upload with the native picker ---

// filesPromptUploadPicker opens the native file picker and queues the chosen
// files and folders as uploads into the current directory.
func (a *App) filesPromptUploadPicker() {
	st := a.fileManager
	if st == nil {
		return
	}
	dir := st.dir.Peek()
	if dir == "" {
		st.errorMsg.Set("Open a remote folder before uploading.")
		return
	}
	paths, err := filePickPaths("Choose files and folders to upload", true)
	if err != nil || len(paths) == 0 {
		return
	}
	a.filesUploadPaths(paths, dir)
}

// filesUploadPaths describes each local path and queues it as an upload task
// for the selected server.
func (a *App) filesUploadPaths(paths []string, remoteDir string) {
	srv, ok := a.filesSelectedServer()
	if !ok {
		a.notify(iui.ToneDanger, "No SSH server is selected.")
		return
	}
	a.filesUploadPathsTo(srv, paths, remoteDir)
}

// filesUploadPathsTo queues local paths as uploads into remoteDir on srv.
func (a *App) filesUploadPathsTo(srv model.Server, paths []string, remoteDir string) {
	for _, p := range paths {
		node, err := sshx.DescribeLocalPath(p)
		if err != nil {
			a.notify(iui.ToneDanger, filesError(err))
			continue
		}
		a.fileQueueUpload(srv, node, remoteDir)
	}
}

// fileQueueUpload queues uploading one local node into remoteDir, honoring
// the configured transfer conflict mode.
func (a *App) fileQueueUpload(srv model.Server, node *sshx.UploadNode, remoteDir string) {
	st := a.fileManager
	if st == nil {
		return
	}
	total := node.TotalBytes()
	task := newFileTask("Uploading "+node.Name, total, true, func(t *fileTask, report func(int64)) error {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		go a.cancelOnTask(t, cancel)
		err := st.withClient(srv, func(client *sftp.Client) error {
			target, err := a.resolveRemoteDestination(client, remoteDir, node.Name, func() (fileTransferConflictChoice, bool) {
				return a.fileAskConflict(t, node.Name)
			})
			if err != nil {
				return err
			}
			if err := removeRemoteTree(client, target); err != nil {
				return err
			}
			return sshx.UploadNodeToSFTP(ctx, client, node, target, sshx.UploadOptions{
				Conflict:   sshx.TransferOverwrite,
				OnProgress: report,
			})
		})
		if fileTransferAbandoned(err) {
			return nil
		}
		if err == nil {
			a.post(func() {
				a.notify(iui.ToneSuccess, "Uploaded "+node.Name)
				a.filesRefreshAfter(srv.ID, remoteDir)
			})
		}
		return err
	})
	st.tasks.Run(task)
}

// fileQueueDownload queues downloading one clipboard entry into destDir. A
// file downloads to destDir/name; a folder streams its tree into
// destDir/name/ with progress over the whole subtree.
func (a *App) fileQueueDownload(entry fileClipboardEntry, destDir string) {
	a.fileQueueDownloadAs(entry, filepath.Join(destDir, entry.Name))
}

// fileQueueDownloadAs queues downloading one clipboard entry to a specific
// local path, as the native save dialog chooses.
func (a *App) fileQueueDownloadAs(entry fileClipboardEntry, localPath string) {
	st := a.fileManager
	if st == nil || localPath == "" {
		return
	}
	srv, ok := a.serverByID(entry.ServerID)
	if !ok {
		a.notify(iui.ToneDanger, "The server of this download is no longer available.")
		return
	}
	total := int64(-1)
	if !entry.IsDir {
		total = entry.Size
	}
	task := newFileTask("Downloading "+entry.Name, total, true, func(t *fileTask, report func(int64)) error {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		go a.cancelOnTask(t, cancel)
		err := st.withClient(srv, func(client *sftp.Client) error {
			if entry.IsDir {
				return downloadRemoteTree(ctx, client, entry.Path, localPath, t.control, report)
			}
			return downloadRemoteFile(ctx, client, entry.Path, localPath, t.control, report)
		})
		if err == nil {
			a.post(func() { a.notify(iui.ToneSuccess, "Downloaded to "+localPath) })
		}
		return err
	})
	st.tasks.Run(task)
}

// downloadRemoteFile streams one remote file to a local path.
func downloadRemoteFile(ctx context.Context, client *sftp.Client, remotePath, localPath string, control *fileTaskControl, report func(int64)) error {
	if dir := filepath.Dir(localPath); dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	in, err := client.Open(remotePath)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(localPath)
	if err != nil {
		return err
	}
	buf := make([]byte, 256*1024)
	var total int64
	for {
		if err := ctx.Err(); err != nil {
			_ = out.Close()
			_ = os.Remove(localPath)
			return err
		}
		if control != nil {
			if err := control.WaitIfPaused(); err != nil {
				_ = out.Close()
				_ = os.Remove(localPath)
				return err
			}
		}
		n, rerr := in.Read(buf)
		if n > 0 {
			if _, werr := out.Write(buf[:n]); werr != nil {
				_ = out.Close()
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
			_ = out.Close()
			return rerr
		}
	}
	return out.Close()
}

// downloadRemoteTree streams a remote directory into a local directory,
// depth-first.
func downloadRemoteTree(ctx context.Context, client *sftp.Client, remotePath, localPath string, control *fileTaskControl, report func(int64)) error {
	if err := control.WaitIfPaused(); err != nil {
		return err
	}
	if err := os.MkdirAll(localPath, 0o755); err != nil {
		return err
	}
	infos, err := client.ReadDir(remotePath)
	if err != nil {
		return err
	}
	for _, info := range infos {
		childRemote := sshx.JoinPath(remotePath, info.Name())
		childLocal := filepath.Join(localPath, info.Name())
		if info.IsDir() {
			if err := downloadRemoteTree(ctx, client, childRemote, childLocal, control, report); err != nil {
				return err
			}
			continue
		}
		if err := control.WaitIfPaused(); err != nil {
			return err
		}
		if err := downloadRemoteFile(ctx, client, childRemote, childLocal, control, report); err != nil {
			return err
		}
	}
	return nil
}

// --- drag and drop upload ---

// filesHandleFileDrop uploads files dragged from the operating system into
// the pane's directory, mirroring Flutter's _uploadDroppedFiles with the Ask
// conflict mode.
func (a *App) filesHandleFileDrop(paths []string) {
	st := a.fileManager
	if st == nil || len(paths) == 0 {
		return
	}
	dir := st.dir.Peek()
	if dir == "" {
		a.notify(iui.ToneDanger, "Open a remote folder before dropping files.")
		return
	}
	a.filesUploadPaths(paths, dir)
}

// filesHandleFileDropInto uploads files dropped on a pane or folder row.
func (a *App) filesHandleFileDropInto(srv model.Server, dir string, paths []string) {
	if len(paths) == 0 || dir == "" {
		return
	}
	a.filesUploadPathsTo(srv, paths, dir)
}

// fileQueueSummaryShort counts items for a drop toast.
func fileQueueSummaryShort(n int) string {
	if n == 1 {
		return "1 item"
	}
	return fmt.Sprintf("%d items", n)
}
