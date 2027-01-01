package sshx

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/pkg/sftp"
)

// UploadChunkSize is the chunk size used for in-memory uploads and download
// progress reporting, matching the Flutter transfer layer.
const UploadChunkSize = 256 * 1024

// TransferConflictMode is what a transfer does when the destination exists.
type TransferConflictMode string

const (
	TransferRename    TransferConflictMode = "rename"
	TransferOverwrite TransferConflictMode = "overwrite"
	TransferAsk       TransferConflictMode = "ask"
)

// UploadNode describes one local file or directory selected for upload. A
// directory's length is 0; TotalBytes sums its subtree.
type UploadNode struct {
	Name     string
	IsDir    bool
	Path     string
	Length   int64
	Children []*UploadNode
}

// TotalBytes returns the byte size of the whole subtree.
func (n *UploadNode) TotalBytes() int64 {
	if n == nil {
		return 0
	}
	if !n.IsDir {
		return n.Length
	}
	var sum int64
	for _, child := range n.Children {
		sum += child.TotalBytes()
	}
	return sum
}

// DescribeLocalPath walks a local path into an UploadNode. Symlinks are
// skipped so a dropped folder cannot traverse outside itself or form a cycle.
func DescribeLocalPath(localPath string) (*UploadNode, error) {
	info, err := os.Lstat(localPath)
	if err != nil {
		return nil, err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("upload: refusing symbolic link %s", localPath)
	}
	name := filepath.Base(localPath)
	if !info.IsDir() {
		return &UploadNode{Name: name, Path: localPath, Length: info.Size()}, nil
	}
	children, err := describeLocalDirectory(localPath)
	if err != nil {
		return nil, err
	}
	return &UploadNode{Name: name, IsDir: true, Children: children}, nil
}

func describeLocalDirectory(dir string) ([]*UploadNode, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	children := make([]*UploadNode, 0, len(entries))
	for _, entry := range entries {
		full := filepath.Join(dir, entry.Name())
		info, err := os.Lstat(full)
		if err != nil {
			return nil, err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			continue
		}
		if info.IsDir() {
			sub, err := describeLocalDirectory(full)
			if err != nil {
				return nil, err
			}
			children = append(children, &UploadNode{Name: entry.Name(), IsDir: true, Path: full, Children: sub})
		} else if info.Mode().IsRegular() {
			children = append(children, &UploadNode{Name: entry.Name(), Path: full, Length: info.Size()})
		}
	}
	return children, nil
}

// UploadOptions configures UploadNodeToSFTP.
type UploadOptions struct {
	Conflict     TransferConflictMode
	OnProgress   func(bytes int64)
	StallTimeout time.Duration
}

// ErrTransferStalled reports that an SFTP transfer produced no data within
// the stall timeout.
var ErrTransferStalled = errors.New("sftp: transfer stalled")

// UploadNodeToSFTP writes node to remotePath depth-first, creating directories
// and reporting progress. Directories replace an existing directory at the
// destination (matching the Flutter upload tree).
func UploadNodeToSFTP(ctx context.Context, client *sftp.Client, node *UploadNode, remotePath string, opts UploadOptions) error {
	if node == nil {
		return errors.New("upload: nil node")
	}
	if opts.Conflict == "" {
		opts.Conflict = TransferRename
	}
	var written int64
	return uploadNode(ctx, client, node, remotePath, opts, &written)
}

func uploadNode(ctx context.Context, client *sftp.Client, node *UploadNode, remotePath string, opts UploadOptions, written *int64) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !node.IsDir {
		dest := remotePath
		exists, err := Exists(client, dest)
		if err != nil {
			return err
		}
		if exists {
			switch opts.Conflict {
			case TransferAsk:
				return fmt.Errorf("upload: destination exists: %s", dest)
			case TransferRename:
				dest = uniqueRemotePath(client, dest)
			case TransferOverwrite:
				if err := removeAny(client, dest); err != nil {
					return err
				}
			}
		}
		return uploadFile(ctx, client, node, dest, opts, written)
	}
	if _, err := client.Stat(remotePath); err == nil {
		if err := removeTree(client, remotePath); err != nil {
			return err
		}
	}
	if err := client.Mkdir(remotePath); err != nil {
		// Some servers report an existing directory; verify instead.
		if info, serr := client.Stat(remotePath); serr != nil || !info.IsDir() {
			return err
		}
	}
	for _, child := range node.Children {
		if err := uploadNode(ctx, client, child, JoinPath(remotePath, child.Name), opts, written); err != nil {
			return err
		}
	}
	return nil
}

func uploadFile(ctx context.Context, client *sftp.Client, node *UploadNode, dest string, opts UploadOptions, written *int64) error {
	src, err := os.Open(node.Path)
	if err != nil {
		return err
	}
	defer src.Close()
	dst, err := client.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_TRUNC)
	if err != nil {
		return err
	}
	buf := make([]byte, UploadChunkSize)
	for {
		if err := ctx.Err(); err != nil {
			_ = dst.Close()
			return err
		}
		n, rerr := src.Read(buf)
		if n > 0 {
			if _, werr := dst.Write(buf[:n]); werr != nil {
				_ = dst.Close()
				return werr
			}
			*written += int64(n)
			if opts.OnProgress != nil {
				opts.OnProgress(*written)
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			_ = dst.Close()
			return rerr
		}
	}
	return dst.Close()
}

func removeAny(client *sftp.Client, name string) error {
	info, err := client.Lstat(name)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if info.IsDir() {
		return removeTree(client, name)
	}
	return client.Remove(name)
}

func removeTree(client *sftp.Client, dir string) error {
	entries, err := client.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		full := JoinPath(dir, entry.Name())
		if entry.IsDir() {
			if err := removeTree(client, full); err != nil {
				return err
			}
			continue
		}
		if err := client.Remove(full); err != nil {
			return err
		}
	}
	return client.RemoveDirectory(dir)
}

func uniqueRemotePath(client *sftp.Client, remotePath string) string {
	dir := path.Dir(remotePath)
	base := path.Base(remotePath)
	ext := path.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	for i := 1; i < 1000; i++ {
		candidate := JoinPath(dir, fmt.Sprintf("%s (%d)%s", stem, i, ext))
		if exists, err := Exists(client, candidate); err == nil && !exists {
			return candidate
		}
	}
	return remotePath
}

// DownloadFileTo copies a remote file to a local path with 256 KiB progress
// reporting and context cancellation.
func DownloadFileTo(ctx context.Context, client *sftp.Client, remotePath, localPath string, onProgress func(int64)) error {
	src, err := client.Open(remotePath)
	if err != nil {
		return err
	}
	defer src.Close()
	if dir := filepath.Dir(localPath); dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	dst, err := os.Create(localPath)
	if err != nil {
		return err
	}
	buf := make([]byte, UploadChunkSize)
	var total int64
	for {
		if err := ctx.Err(); err != nil {
			_ = dst.Close()
			_ = os.Remove(localPath)
			return err
		}
		n, rerr := src.Read(buf)
		if n > 0 {
			if _, werr := dst.Write(buf[:n]); werr != nil {
				_ = dst.Close()
				return werr
			}
			total += int64(n)
			if onProgress != nil {
				onProgress(total)
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			_ = dst.Close()
			return rerr
		}
	}
	return dst.Close()
}

// DownloadFileBytes reads a remote file fully (bounded to maxBytes when > 0)
// for opening externally or previewing.
func DownloadFileBytes(ctx context.Context, client *sftp.Client, remotePath string, maxBytes int64) ([]byte, error) {
	src, err := client.Open(remotePath)
	if err != nil {
		return nil, err
	}
	defer src.Close()
	var data []byte
	buf := make([]byte, UploadChunkSize)
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		n, rerr := src.Read(buf)
		if n > 0 {
			data = append(data, buf[:n]...)
			if maxBytes > 0 && int64(len(data)) > maxBytes {
				return nil, ErrFileTooLarge
			}
		}
		if rerr == io.EOF {
			return data, nil
		}
		if rerr != nil {
			return nil, rerr
		}
	}
}
