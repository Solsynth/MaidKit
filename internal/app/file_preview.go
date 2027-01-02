package app

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

// File preview limits, matching lib/servers/file_preview_kind.dart.
const (
	// fileMaxPreviewBytes bounds image and binary previews read whole.
	fileMaxPreviewBytes = 25 * 1024 * 1024
	// fileMaxHexBytes bounds the read-only hex inspector for binary files.
	fileMaxHexBytes = 64 * 1024
)

// fileViewKind is how the file editor presents a file, mirroring Flutter's
// FileViewKind.
type fileViewKind int

const (
	fileViewCode fileViewKind = iota
	fileViewMarkdown
	fileViewSVG
	fileViewImage
	fileViewCSV
	fileViewBinary
)

var (
	rasterImageExtensions = map[string]bool{
		"png": true, "jpg": true, "jpeg": true, "gif": true, "webp": true,
		"bmp": true, "ico": true, "wbmp": true,
	}
	markdownExtensions    = map[string]bool{"md": true, "markdown": true, "mdx": true}
	csvExtensions         = map[string]bool{"csv": true, "tsv": true}
	knownBinaryExtensions = map[string]bool{
		"pdf": true, "zip": true, "tar": true, "gz": true, "tgz": true,
		"bz2": true, "xz": true, "7z": true, "rar": true, "zst": true,
		"exe": true, "dll": true, "so": true, "dylib": true, "bin": true,
		"wasm": true, "o": true, "a": true, "class": true, "jar": true,
		"pyc": true, "pyo": true, "sqlite": true, "sqlite3": true, "db": true,
		"ttf": true, "otf": true, "woff": true, "woff2": true,
		"mp3": true, "wav": true, "ogg": true, "flac": true, "aac": true,
		"m4a": true, "mp4": true, "mov": true, "mkv": true, "avi": true,
		"webm": true, "doc": true, "docx": true, "xls": true, "xlsx": true,
		"ppt": true, "pptx": true,
	}
	archiveFileExtensions = map[string]bool{
		"zip": true, "tar": true, "gz": true, "tgz": true, "bz2": true,
		"xz": true, "7z": true, "rar": true, "zst": true,
	}
)

func fileExtensionOf(fileName string) string {
	base := fileName
	if slash := strings.LastIndexByte(base, '/'); slash >= 0 {
		base = base[slash+1:]
	}
	dot := strings.LastIndexByte(base, '.')
	if dot <= 0 || dot == len(base)-1 {
		return ""
	}
	return strings.ToLower(base[dot+1:])
}

// classifyFileViewKind classifies a file by its name into a view kind.
func classifyFileViewKind(fileName string) fileViewKind {
	ext := fileExtensionOf(fileName)
	switch {
	case rasterImageExtensions[ext]:
		return fileViewImage
	case ext == "svg":
		return fileViewSVG
	case markdownExtensions[ext]:
		return fileViewMarkdown
	case csvExtensions[ext]:
		return fileViewCSV
	case knownBinaryExtensions[ext]:
		return fileViewBinary
	}
	return fileViewCode
}

// isSupportedArchiveName reports whether the file manager can extract the
// archive with a remote shell utility.
func isSupportedArchiveName(fileName string) bool {
	lower := strings.ToLower(fileName)
	return strings.HasSuffix(lower, ".zip") || strings.HasSuffix(lower, ".tar.gz") ||
		strings.HasSuffix(lower, ".tgz")
}

// looksBinaryBytes mirrors Flutter's heuristic: a NUL byte, or more than a
// tenth of control characters other than tab, CR, LF and FF.
func looksBinaryBytes(data []byte) bool {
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
	return suspicious*10 > len(sample)
}

// docOutlineItem is one navigation entry in the editor's outline sidebar.
type docOutlineItem struct {
	Label  string
	Line   int // zero-based
	Depth  int
	Detail string
}

var (
	outlineArrayTableRe = regexp.MustCompile(`^\s*\[\[([^\]]+)\]\]\s*(?:#.*)?$`)
	outlineTableRe      = regexp.MustCompile(`^\s*\[([^\[\]]+)\]\s*(?:#.*)?$`)
	outlineSectionRe    = regexp.MustCompile(`^\s*\[([^\]]+)\]\s*(?:[#;].*)?$`)
	outlineHeadingRe    = regexp.MustCompile(`^(#{1,6})\s+(.+?)\s*#*$`)
	outlineYAMLKeyRe    = regexp.MustCompile(`^(  )?([A-Za-z0-9_.\-/"]+):\s*(?:[#].*)?$`)
	outlineYAMLInlineRe = regexp.MustCompile(`^([A-Za-z0-9_.\-/"]+):\s+\S`)
	outlineJSONKeyRe    = regexp.MustCompile(`^(\s{1,4})"([^"]+)"\s*:`)
	outlineConfBlockRe  = regexp.MustCompile(`^(\s*)(server|http|events|upstream|location|stream|mail)\b([^{#]*)\{`)
)

// extractDocumentOutline extracts navigable sections, headings and keys for
// TOML, INI, Markdown, YAML, JSON and Nginx/Caddy configs, mirroring
// file_preview_kind.dart.
func extractDocumentOutline(text, fileName string) []docOutlineItem {
	if strings.TrimSpace(text) == "" {
		return nil
	}
	ext := fileExtensionOf(fileName)
	lines := strings.Split(text, "\n")
	switch {
	case ext == "toml":
		return outlineToml(lines)
	case ext == "ini" || ext == "cfg" || ext == "service" || ext == "timer" ||
		ext == "socket" || ext == "mount" || ext == "unit":
		return outlineINI(lines)
	case markdownExtensions[ext]:
		return outlineMarkdown(lines)
	case ext == "yaml" || ext == "yml":
		return outlineYAML(lines)
	case ext == "json" || ext == "jsonc":
		return outlineJSON(lines)
	case ext == "conf" || strings.Contains(strings.ToLower(fileName), "nginx"):
		return outlineConf(lines)
	}
	return nil
}

func outlineDottedDepth(name string) int {
	depth, inQuote := 0, byte(0)
	for i := range len(name) {
		ch := name[i]
		switch {
		case inQuote != 0:
			if ch == inQuote && (i == 0 || name[i-1] != '\\') {
				inQuote = 0
			}
		case ch == '"' || ch == '\'':
			inQuote = ch
		case ch == '.':
			depth++
		}
	}
	if depth > 4 {
		depth = 4
	}
	return depth
}

func outlineToml(lines []string) []docOutlineItem {
	var items []docOutlineItem
	for i, line := range lines {
		if m := outlineArrayTableRe.FindStringSubmatch(line); m != nil {
			name := strings.TrimSpace(m[1])
			items = append(items, docOutlineItem{Label: name, Line: i, Depth: outlineDottedDepth(name), Detail: "[[ ]]"})
			continue
		}
		if m := outlineTableRe.FindStringSubmatch(line); m != nil {
			name := strings.TrimSpace(m[1])
			items = append(items, docOutlineItem{Label: name, Line: i, Depth: outlineDottedDepth(name), Detail: "[ ]"})
		}
	}
	return items
}

func outlineINI(lines []string) []docOutlineItem {
	var items []docOutlineItem
	for i, line := range lines {
		if m := outlineSectionRe.FindStringSubmatch(line); m != nil {
			items = append(items, docOutlineItem{Label: strings.TrimSpace(m[1]), Line: i})
		}
	}
	return items
}

func outlineMarkdown(lines []string) []docOutlineItem {
	var items []docOutlineItem
	inFence := false
	for i, line := range lines {
		trimmed := strings.TrimLeft(line, " \t")
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			inFence = !inFence
			continue
		}
		if inFence {
			continue
		}
		if m := outlineHeadingRe.FindStringSubmatch(trimmed); m != nil {
			level := utf8.RuneCountInString(m[1])
			depth := level - 1
			if depth > 4 {
				depth = 4
			}
			items = append(items, docOutlineItem{
				Label: strings.TrimSpace(m[2]), Line: i, Depth: depth,
				Detail: "H" + m[1],
			})
		}
	}
	return items
}

func outlineYAML(lines []string) []docOutlineItem {
	var items []docOutlineItem
	for i, line := range lines {
		if strings.HasPrefix(strings.TrimLeft(line, " \t"), "#") {
			continue
		}
		if m := outlineYAMLKeyRe.FindStringSubmatch(line); m != nil {
			depth := 0
			if m[1] != "" {
				depth = 1
			}
			items = append(items, docOutlineItem{Label: m[2], Line: i, Depth: depth})
			continue
		}
		if m := outlineYAMLInlineRe.FindStringSubmatch(line); m != nil {
			items = append(items, docOutlineItem{Label: m[1], Line: i})
		}
	}
	return items
}

func outlineJSON(lines []string) []docOutlineItem {
	var items []docOutlineItem
	for i, line := range lines {
		if m := outlineJSONKeyRe.FindStringSubmatch(line); m != nil {
			depth := 0
			if len(m[1]) > 2 {
				depth = 1
			}
			items = append(items, docOutlineItem{Label: m[2], Line: i, Depth: depth})
		}
	}
	return items
}

func outlineConf(lines []string) []docOutlineItem {
	var items []docOutlineItem
	for i, line := range lines {
		if m := outlineConfBlockRe.FindStringSubmatch(line); m != nil {
			indent := len(m[1])
			depth := 0
			switch {
			case indent >= 4:
				depth = 2
			case indent >= 2:
				depth = 1
			}
			label := strings.TrimSpace(m[3])
			if label == "" {
				label = m[2]
			} else {
				label = m[2] + " " + label
			}
			items = append(items, docOutlineItem{Label: label, Line: i, Depth: depth})
		}
	}
	return items
}

// hexDumpLine is one 16-byte line of a hex + ASCII dump.
type hexDumpLine struct {
	Offset string
	Hex    string
	ASCII  string
}

// formatHexDump formats up to maxBytes of data into 16-byte dump rows.
func formatHexDump(data []byte, maxBytes int) []hexDumpLine {
	if maxBytes <= 0 || maxBytes > len(data) {
		maxBytes = len(data)
	}
	var lines []hexDumpLine
	for offset := 0; offset < maxBytes; offset += 16 {
		end := offset + 16
		if end > maxBytes {
			end = maxBytes
		}
		var hexBuf, asciiBuf strings.Builder
		for i := offset; i < offset+16; i++ {
			if i == offset+8 {
				hexBuf.WriteByte(' ')
			}
			if i < end {
				b := data[i]
				const digits = "0123456789abcdef"
				hexBuf.WriteByte(digits[b>>4])
				hexBuf.WriteByte(digits[b&0x0f])
				hexBuf.WriteByte(' ')
				if b >= 0x20 && b <= 0x7E {
					asciiBuf.WriteByte(b)
				} else {
					asciiBuf.WriteByte('.')
				}
			} else {
				hexBuf.WriteString("   ")
				asciiBuf.WriteByte(' ')
			}
		}
		lines = append(lines, hexDumpLine{
			Offset: strings.ToUpper(padLeft(offset, 8, '0')),
			Hex:    trimRightSpace(hexBuf.String()),
			ASCII:  trimRightSpace(asciiBuf.String()),
		})
	}
	return lines
}

func padLeft(v, width int, fill byte) string {
	raw := []byte{}
	if v == 0 {
		raw = append(raw, '0')
	}
	for v > 0 {
		raw = append(raw, byte('0'+v%10))
		v /= 10
	}
	for len(raw) < width {
		raw = append(raw, fill)
	}
	for i, j := 0, len(raw)-1; i < j; i, j = i+1, j-1 {
		raw[i], raw[j] = raw[j], raw[i]
	}
	return string(raw)
}

func trimRightSpace(s string) string {
	return strings.TrimRight(s, " \t")
}

// parseDelimitedTable parses RFC-4180-style CSV or TSV into rows of cells,
// mirroring file_preview_kind.dart.
func parseDelimitedTable(text string, delimiter rune, maxRows int) [][]string {
	if strings.TrimSpace(text) == "" {
		return nil
	}
	var rows [][]string
	var row []string
	var cell strings.Builder
	inQuotes := false
	runes := []rune(text)
	i := 0
	flush := func() {
		if len(row) > 0 || strings.Contains(strings.Join(row, ""), "") {
			// Any non-empty cell or more than one column.
		}
		if anyNonEmpty(row) || len(row) > 1 {
			rows = append(rows, row)
		}
		row = nil
	}
	for i < len(runes) && len(rows) < maxRows {
		ch := runes[i]
		switch {
		case inQuotes:
			if ch == '"' {
				if i+1 < len(runes) && runes[i+1] == '"' {
					cell.WriteRune('"')
					i += 2
				} else {
					inQuotes = false
					i++
				}
			} else {
				cell.WriteRune(ch)
				i++
			}
		case ch == '"' && cell.Len() == 0:
			inQuotes = true
			i++
		case ch == delimiter:
			row = append(row, cell.String())
			cell.Reset()
			i++
		case ch == '\r' || ch == '\n':
			row = append(row, cell.String())
			cell.Reset()
			flush()
			if ch == '\r' && i+1 < len(runes) && runes[i+1] == '\n' {
				i += 2
			} else {
				i++
			}
		default:
			cell.WriteRune(ch)
			i++
		}
	}
	if (cell.Len() > 0 || len(row) > 0) && len(rows) < maxRows {
		row = append(row, cell.String())
		flush()
	}
	return rows
}

func anyNonEmpty(row []string) bool {
	for _, c := range row {
		if c != "" {
			return true
		}
	}
	return false
}

// fileViewKindLabel names a view kind for the editor status bar.
func fileViewKindLabel(kind fileViewKind) string {
	switch kind {
	case fileViewMarkdown:
		return "Markdown"
	case fileViewSVG:
		return "SVG"
	case fileViewImage:
		return "Image"
	case fileViewCSV:
		return "Table"
	case fileViewBinary:
		return "Binary"
	default:
		return ""
	}
}
