package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/pkg/sftp"

	"maidkit/internal/settings"
	"maidkit/internal/sshx"

	"src.solsynth.dev/islandui/iuf/blueprints/iui"
	s "src.solsynth.dev/islandui/iuf/style"
	"src.solsynth.dev/islandui/iuf/ui"
)

func (a *App) filesPromptUpload() {
	st := a.fileManager
	if st == nil {
		return
	}
	if st.dir.Peek() == "" {
		st.errorMsg.Set("Open a remote folder before uploading.")
		return
	}
	if st.transferCancel != nil {
		st.transferCancel()
		st.transferCancel = nil
	}
	st.transferKind.Set("upload")
	st.transferSource.Set("")
	st.transferDest.Set("")
	st.transferRemote.Set("")
	st.transferDir.Set(st.dir.Peek())
	conflict := "rename"
	if mode := a.prefs.Snapshot().TransferConflictMode; mode != "" && mode != settings.ConflictAsk {
		conflict = string(mode)
	}
	st.transferConflict.Set(conflict)
	st.transferDone.Set(int64(0))
	st.transferTotal.Set(int64(0))
	st.transferError.Set("")
	st.transferBusy.Set(false)
	st.transferOpen.Set(true)
}

func (a *App) filesPromptDownload(entry sshx.FileEntry) {
	st := a.fileManager
	if st == nil || entry.IsDir {
		return
	}
	dir := st.dir.Peek()
	if dir == "" {
		return
	}
	localName := entry.Name
	dest := localName
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		dest = filepath.Join(home, "Downloads", localName)
	}
	if st.transferCancel != nil {
		st.transferCancel()
		st.transferCancel = nil
	}
	st.transferKind.Set("download")
	st.transferRemote.Set(sshx.JoinPath(dir, entry.Name))
	st.transferDest.Set(dest)
	st.transferSource.Set("")
	st.transferDir.Set(dir)
	st.transferDone.Set(int64(0))
	st.transferTotal.Set(entry.Size)
	st.transferError.Set("")
	st.transferBusy.Set(false)
	st.transferOpen.Set(true)
}

func (a *App) filesCloseTransfer() {
	st := a.fileManager
	if st == nil {
		return
	}
	if st.transferBusy.Peek() {
		if st.transferCancel != nil {
			st.transferCancel()
			st.transferCancel = nil
		}
		st.transferBusy.Set(false)
		st.transferError.Set("Transfer canceled.")
		return
	}
	st.transferOpen.Set(false)
	st.transferError.Set("")
}

func expandLocalPath(raw string) string {
	path := strings.TrimSpace(raw)
	if path == "" {
		return ""
	}
	if path == "~" {
		if home, err := os.UserHomeDir(); err == nil {
			return home
		}
	}
	if strings.HasPrefix(path, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, path[2:])
		}
	}
	return path
}

func (a *App) filesStartTransfer() {
	st := a.fileManager
	if st == nil || st.transferBusy.Peek() {
		return
	}
	srv, ok := a.filesSelectedServer()
	if !ok {
		st.transferError.Set("No SSH server is selected.")
		return
	}
	kind := st.transferKind.Peek()
	st.transferError.Set("")
	st.transferDone.Set(int64(0))
	switch kind {
	case "upload":
		source := expandLocalPath(st.transferSource.Peek())
		if source == "" {
			st.transferError.Set("Enter a local file or folder path to upload.")
			return
		}
		node, err := sshx.DescribeLocalPath(source)
		if err != nil {
			st.transferError.Set(filesError(err))
			return
		}
		dir := st.transferDir.Peek()
		if dir == "" {
			st.transferError.Set("Open a remote folder before uploading.")
			return
		}
		target := sshx.JoinPath(dir, node.Name)
		conflict := sshx.TransferConflictMode(st.transferConflict.Peek())
		if conflict == "" || conflict == sshx.TransferAsk {
			conflict = sshx.TransferRename
		}
		ctx, cancel := context.WithCancel(context.Background())
		st.transferCancel = cancel
		st.transferBusy.Set(true)
		st.transferTotal.Set(node.TotalBytes())
		epoch := st.gen
		go func() {
			var lastPosted int64
			err := st.withClient(srv, func(client *sftp.Client) error {
				return sshx.UploadNodeToSFTP(ctx, client, node, target, sshx.UploadOptions{
					Conflict: conflict,
					OnProgress: func(done int64) {
						if done-lastPosted < sshx.UploadChunkSize && done != node.TotalBytes() {
							return
						}
						lastPosted = done
						a.post(func() { st.transferDone.Set(done) })
					},
				})
			})
			a.post(func() {
				if st.gen != epoch {
					return
				}
				cancel()
				st.transferCancel = nil
				st.transferBusy.Set(false)
				if err != nil {
					if errors.Is(err, context.Canceled) {
						st.transferError.Set("Transfer canceled.")
					} else {
						st.transferError.Set(filesError(err))
					}
					return
				}
				st.transferOpen.Set(false)
				a.notify(iui.ToneSuccess, "Uploaded \""+node.Name+"\"")
				a.filesReloadCurrent()
			})
		}()
	case "download":
		remote := st.transferRemote.Peek()
		dest := expandLocalPath(st.transferDest.Peek())
		if dest == "" {
			st.transferError.Set("Enter a local destination path.")
			return
		}
		ctx, cancel := context.WithCancel(context.Background())
		st.transferCancel = cancel
		st.transferBusy.Set(true)
		epoch := st.gen
		go func() {
			var lastPosted int64
			err := st.withClient(srv, func(client *sftp.Client) error {
				return sshx.DownloadFileTo(ctx, client, remote, dest, func(done int64) {
					if done-lastPosted < sshx.UploadChunkSize && done != st.transferTotal.Peek() {
						return
					}
					lastPosted = done
					a.post(func() { st.transferDone.Set(done) })
				})
			})
			a.post(func() {
				if st.gen != epoch {
					return
				}
				cancel()
				st.transferCancel = nil
				st.transferBusy.Set(false)
				if err != nil {
					if errors.Is(err, context.Canceled) {
						st.transferError.Set("Transfer canceled.")
					} else {
						st.transferError.Set(filesError(err))
					}
					return
				}
				st.transferOpen.Set(false)
				a.notify(iui.ToneSuccess, "Downloaded to "+dest)
			})
		}()
	default:
		st.transferError.Set("Unknown transfer type.")
	}
}

func (a *App) filesTransferDialog(st *filesState) {
	iui.Dialog(st.transferOpen, iui.DialogOptions{
		Title:    "File transfer",
		MaxWidth: 520,
		OnClose:  a.filesCloseTransfer,
	}, func() {
		ui.Column().Style(s.Gap(12), s.Width(s.Fill)).Children(func() {
			ui.DynamicOn(st.transferKind.Get, func(kind string) {
				if kind == "download" {
					ui.Text("Download file").Style(s.FontSize(15), s.FontWeight(s.Bold), s.TextColor(iui.BaseContent))
					a.specRow(iui.DescriptionIcon, "Remote file", st.transferRemote.Peek(), true)
					iui.TextField(st.transferDest, iui.FieldOptions{
						Label: "Local destination", Placeholder: "~/Downloads/file",
					}).Style(s.Width(s.Fill))
					return
				}
				ui.Text("Upload file or folder").Style(s.FontSize(15), s.FontWeight(s.Bold), s.TextColor(iui.BaseContent))
				ui.Text("Into "+st.transferDir.Peek()).Style(
					s.FontSize(11.5), s.TextColor(iui.Faint), s.NoWrap(true), s.MaxLines(1), s.Overflow(s.Clip),
				)
				iui.TextField(st.transferSource, iui.FieldOptions{
					Label: "Local path", Placeholder: "/path/to/file-or-folder",
				}).Style(s.Width(s.Fill))
				iui.SelectNamed(st.transferConflict, []string{"rename", "overwrite"}, func(v string) string {
					switch v {
					case "overwrite":
						return "Overwrite"
					default:
						return "Rename"
					}
				}, iui.SelectOptions{Label: "If the destination exists"}).Style(s.Width(s.Fill))
			})
			ui.Dynamic(func() {
				if !st.transferBusy.Get() {
					return
				}
				done := st.transferDone.Get()
				total := st.transferTotal.Get()
				summary := "Transferring… " + formatFileSize(done)
				if total > 0 {
					summary = "Transferring… " + formatFileSize(done) + " / " + formatFileSize(total)
				}
				ui.Text(summary).Style(s.FontSize(12), s.TextColor(iui.Dim))
				ratio := float32(0)
				if total > 0 {
					ratio = float32(float64(done) / float64(total))
					if ratio > 1 {
						ratio = 1
					}
				}
				bar := ui.Box().Style(s.Of(
					s.Width(s.Fill), s.Height(5), s.Radius(iui.RadiusCapsule),
					s.Background(piOSFill()),
				))
				bar.Children(func() {
					if ratio > 0 {
						ui.Box().Style(s.Of(
							s.Width(s.Percent(ratio*100)), s.Height(5),
							s.Radius(iui.RadiusCapsule), s.Background(iui.Primary),
						))
					}
				})
			})
			ui.DynamicOn(st.transferError.Get, func(msg string) {
				if msg != "" {
					iui.Note(iui.ToneDanger, msg)
				}
			})
			ui.Dynamic(func() {
				if st.transferBusy.Get() {
					dialogActions("Cancel transfer", a.filesCloseTransfer, "Transferring…", iui.ToneNeutral, a.filesCloseTransfer, nil)
					return
				}
				confirm := "Upload now"
				if st.transferKind.Get() == "download" {
					confirm = "Download now"
				}
				dialogActions("Close", a.filesCloseTransfer, confirm, iui.TonePrimary, a.filesStartTransfer, nil)
			})
		})
	})
}

func piOSFill() s.Color { return iui.FieldFill }
