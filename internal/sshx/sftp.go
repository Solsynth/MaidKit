package sshx

import (
	"errors"
	"io"
	"os"
	"path"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/pkg/sftp"
)

// MaxEditableTextBytes bounds the files the text editor will open. Larger
// files would be slow to load over SFTP and awkward to edit in a plain field.
const MaxEditableTextBytes = 512 * 1024

// ErrFileTooLarge reports a file over the text editor's read limit.
var ErrFileTooLarge = errors.New("sftp: file is too large to open as text")

// ErrBinaryFile reports a file that does not look like UTF-8 text.
var ErrBinaryFile = errors.New("sftp: file looks binary")

// FileEntry is one entry of an SFTP directory listing.
type FileEntry struct {
	Name      string
	Size      int64
	Modified  time.Time
	Mode      os.FileMode
	IsDir     bool
	IsSymlink bool
}

// OpenSFTP opens an SFTP client on an authenticated SSH connection.
func OpenSFTP(conn *Conn) (*sftp.Client, error) {
	if conn == nil || conn.Client == nil {
		return nil, errors.New("sftp: no SSH connection")
	}
	client, err := sftp.NewClient(conn.Client)
	if err != nil {
		return nil, err
	}
	return client, nil
}

// HomeDir resolves the session's starting directory (the account's home on
// OpenSSH). It falls back to the filesystem root if the server reports none.
func HomeDir(client *sftp.Client) (string, error) {
	dir, err := client.Getwd()
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(dir) == "" {
		return "/", nil
	}
	return path.Clean(dir), nil
}

// JoinPath joins a directory and an entry name. An absolute name is cleaned
// and returned as is.
func JoinPath(dir, name string) string {
	if strings.HasPrefix(name, "/") {
		return path.Clean(name)
	}
	if dir == "" {
		return path.Clean(name)
	}
	return path.Clean(path.Join(dir, name))
}

// ParentPath returns the parent directory of an absolute path, staying at the
// filesystem root.
func ParentPath(dir string) string {
	dir = strings.TrimSpace(dir)
	if dir == "" || dir == "/" || dir == "." {
		return dir
	}
	parent := path.Dir(dir)
	if parent == "" || parent == "." {
		return "/"
	}
	return parent
}

// ResolveDir turns input into an absolute directory path. A relative input is
// resolved against base, and an empty input resolves base, or the session home
// when base is empty too.
func ResolveDir(client *sftp.Client, base, input string) (string, error) {
	input = strings.TrimSpace(input)
	if input == "" {
		if base = strings.TrimSpace(base); base != "" {
			input = base
		} else {
			return HomeDir(client)
		}
	}
	if strings.HasPrefix(input, "/") {
		return path.Clean(input), nil
	}
	base = strings.TrimSpace(base)
	if !strings.HasPrefix(base, "/") {
		home, err := HomeDir(client)
		if err != nil {
			return "", err
		}
		base = home
	}
	return path.Clean(path.Join(base, input)), nil
}

// ListDir lists one directory, directories first and names sorted
// case-insensitively within each group. Symlinks are followed for their
// directory flag, size and modification time while keeping IsSymlink set.
func ListDir(client *sftp.Client, dir string) ([]FileEntry, error) {
	infos, err := client.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	entries := make([]FileEntry, 0, len(infos))
	for _, info := range infos {
		entry := FileEntry{
			Name:      info.Name(),
			Size:      info.Size(),
			Modified:  info.ModTime(),
			Mode:      info.Mode(),
			IsDir:     info.IsDir(),
			IsSymlink: info.Mode()&os.ModeSymlink != 0,
		}
		if entry.IsSymlink {
			if target, err := client.Stat(JoinPath(dir, info.Name())); err == nil {
				entry.IsDir = target.IsDir()
				entry.Size = target.Size()
				entry.Modified = target.ModTime()
				entry.Mode = target.Mode() | os.ModeSymlink
			}
		}
		entries = append(entries, entry)
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].IsDir != entries[j].IsDir {
			return entries[i].IsDir
		}
		li, lj := strings.ToLower(entries[i].Name), strings.ToLower(entries[j].Name)
		if li != lj {
			return li < lj
		}
		return entries[i].Name < entries[j].Name
	})
	return entries, nil
}

// Stat returns the attributes of path, following symlinks.
func Stat(client *sftp.Client, name string) (FileEntry, error) {
	info, err := client.Stat(name)
	if err != nil {
		return FileEntry{}, err
	}
	return FileEntry{
		Name:      info.Name(),
		Size:      info.Size(),
		Modified:  info.ModTime(),
		Mode:      info.Mode(),
		IsDir:     info.IsDir(),
		IsSymlink: info.Mode()&os.ModeSymlink != 0,
	}, nil
}

// Exists reports whether path exists, without following a final symlink.
func Exists(client *sftp.Client, name string) (bool, error) {
	_, err := client.Lstat(name)
	if err == nil {
		return true, nil
	}
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	return false, err
}

// LooksBinary reports whether data looks like binary rather than text: it
// contains a NUL byte or more than 10% control bytes in its first 8 KiB.
func LooksBinary(data []byte) bool {
	if len(data) == 0 {
		return false
	}
	sample := data
	if len(sample) > 8192 {
		sample = sample[:8192]
	}
	suspicious := 0
	for _, b := range sample {
		if b == 0 {
			return true
		}
		if b < 0x09 || (b > 0x0D && b < 0x20) {
			suspicious++
		}
	}
	return float64(suspicious)/float64(len(sample)) > 0.1
}

// ReadTextFile reads a UTF-8 text file up to limit bytes (MaxEditableTextBytes
// when limit is zero). It rejects files over the limit with ErrFileTooLarge and
// non-text files with ErrBinaryFile.
func ReadTextFile(client *sftp.Client, name string, limit int) (string, error) {
	if limit <= 0 {
		limit = MaxEditableTextBytes
	}
	info, err := client.Stat(name)
	if err != nil {
		return "", err
	}
	if info.IsDir() {
		return "", errors.New("sftp: path is a directory")
	}
	if info.Size() > int64(limit) {
		return "", ErrFileTooLarge
	}
	file, err := client.Open(name)
	if err != nil {
		return "", err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, int64(limit)+1))
	if err != nil {
		return "", err
	}
	if len(data) > limit {
		return "", ErrFileTooLarge
	}
	if LooksBinary(data) || !utf8.Valid(data) {
		return "", ErrBinaryFile
	}
	return string(data), nil
}

// WriteFile replaces name with data, creating it when absent.
func WriteFile(client *sftp.Client, name string, data []byte) error {
	file, err := client.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_TRUNC)
	if err != nil {
		return err
	}
	if _, err := file.Write(data); err != nil {
		_ = file.Close()
		return err
	}
	return file.Close()
}

// Mkdir creates one directory.
func Mkdir(client *sftp.Client, name string) error {
	return client.Mkdir(name)
}

// Rename moves or renames a path, failing when the destination exists.
func Rename(client *sftp.Client, oldName, newName string) error {
	return client.Rename(oldName, newName)
}

// Remove deletes a file, symlink or empty directory.
func Remove(client *sftp.Client, name string) error {
	info, err := client.Lstat(name)
	if err != nil {
		return err
	}
	if info.IsDir() {
		return client.RemoveDirectory(name)
	}
	return client.Remove(name)
}
