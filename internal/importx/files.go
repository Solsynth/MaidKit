package importx

import (
	"os"
	"path/filepath"
	"strings"
)

func readFile(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

func dirName(path string) string {
	return filepath.Dir(path)
}

// readKeyFile reads a private-key file, returning nil when the path is empty,
// unreadable, or points at an empty file.
func readKeyFile(path, baseDir, host, user string) *string {
	resolved, ok := resolvePath(path, baseDir, host, user)
	if !ok {
		return nil
	}
	data, err := os.ReadFile(resolved)
	if err != nil {
		return nil
	}
	content := string(data)
	if strings.TrimSpace(content) == "" {
		return nil
	}
	return &content
}

// resolvePath expands ~/, %d, %h and %r, resolves relative paths against
// baseDir, and rejects Windows drive paths and unknown % tokens. It mirrors
// the Flutter adapter's resolution.
func resolvePath(path, baseDir, host, user string) (string, bool) {
	expanded := strings.TrimSpace(path)
	if expanded == "" {
		return "", false
	}
	if len(expanded) >= 2 && expanded[1] == ':' && ((expanded[0] >= 'a' && expanded[0] <= 'z') || (expanded[0] >= 'A' && expanded[0] <= 'Z')) {
		return "", false
	}
	home, _ := os.UserHomeDir()
	var out strings.Builder
	for i := 0; i < len(expanded); i++ {
		if expanded[i] != '%' {
			out.WriteByte(expanded[i])
			continue
		}
		if i+1 >= len(expanded) {
			return "", false
		}
		switch expanded[i+1] {
		case 'd':
			if home == "" {
				return "", false
			}
			out.WriteString(home)
			i++
		case 'h':
			out.WriteString(host)
			i++
		case 'r':
			out.WriteString(user)
			i++
		case '%':
			out.WriteByte('%')
			i++
		default:
			return "", false
		}
	}
	expanded = out.String()
	if expanded == "~" || strings.HasPrefix(expanded, "~/") {
		if home == "" {
			return "", false
		}
		expanded = filepath.Join(home, strings.TrimPrefix(expanded, "~/"))
	} else if !filepath.IsAbs(expanded) {
		if baseDir == "" {
			return "", false
		}
		expanded = filepath.Join(baseDir, expanded)
	}
	return expanded, true
}
