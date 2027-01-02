package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// structuredKind names the format of a structured document, mirroring
// Flutter's StructuredDocumentKind.
type structuredKind string

const (
	structuredJSON structuredKind = "json"
	structuredYAML structuredKind = "yaml"
	structuredTOML structuredKind = "toml"
)

// structuredIssue is one lint diagnostic with a zero-based line.
type structuredIssue struct {
	Line    int
	Message string
}

var structuredExtKinds = map[string]structuredKind{
	"json": structuredJSON, "jsonc": structuredJSON,
	"yaml": structuredYAML, "yml": structuredYAML,
	"toml": structuredTOML,
}

// structuredKindForFileName detects JSON, YAML or TOML from an extension.
func structuredKindForFileName(name string) structuredKind {
	return structuredExtKinds[fileExtensionOf(name)]
}

// formatStructuredDocument formats text for kind, erroring on invalid input.
// JSON keeps the original tokens (a decode/encode round-trip would lose
// duplicate keys); YAML and TOML re-serialize parsed values.
func formatStructuredDocument(text string, kind structuredKind) (string, error) {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return text, nil
	}
	switch kind {
	case structuredJSON:
		return formatJSONDocument(text)
	case structuredYAML:
		return formatYAMLDocument(text)
	default:
		return formatTOMLDocument(text)
	}
}

// lintStructuredDocument returns parse diagnostics for text; empty when the
// document is valid.
func lintStructuredDocument(text string, kind structuredKind) []structuredIssue {
	if strings.TrimSpace(text) == "" {
		return nil
	}
	switch kind {
	case structuredJSON:
		return lintJSONDocument(text)
	case structuredYAML:
		return lintYAMLDocument(text)
	default:
		return lintTOMLDocument(text)
	}
}

// --- JSON ---

func lintJSONDocument(text string) []structuredIssue {
	var v any
	d := json.NewDecoder(strings.NewReader(text))
	if derr := d.Decode(&v); derr != nil {
		var syn *json.SyntaxError
		if errors.As(derr, &syn) {
			return []structuredIssue{{Line: lineFromByteOffset(text, int(syn.Offset)), Message: syn.Error()}}
		}
		return []structuredIssue{{Line: 0, Message: derr.Error()}}
	}
	return nil
}

// jsonToken splits valid JSON into its original syntax tokens.
func jsonToken(text string) []string {
	var tokens []string
	i := 0
	isJSONSpace := func(b byte) bool { return b == ' ' || b == '\t' || b == '\n' || b == '\r' }
	structural := "{}[],:"
	for i < len(text) {
		if isJSONSpace(text[i]) {
			i++
			continue
		}
		if text[i] == '"' {
			start := i
			i++
			for i < len(text) {
				c := text[i]
				i++
				if c == '\\' {
					i++
					continue
				}
				if c == '"' {
					break
				}
			}
			tokens = append(tokens, text[start:min(i, len(text))])
			continue
		}
		if strings.IndexByte(structural, text[i]) >= 0 {
			tokens = append(tokens, text[i:i+1])
			i++
			continue
		}
		start := i
		for i < len(text) {
			c := text[i]
			if isJSONSpace(c) || strings.IndexByte(structural, c) >= 0 {
				break
			}
			i++
		}
		tokens = append(tokens, text[start:min(i, len(text))])
	}
	return tokens
}

func formatJSONDocument(text string) (string, error) {
	var decoded any
	dec := json.NewDecoder(strings.NewReader(text))
	dec.UseNumber()
	if err := dec.Decode(&decoded); err != nil {
		var syn *json.SyntaxError
		if errors.As(err, &syn) {
			return "", fmt.Errorf("line %d: %s", lineFromByteOffset(text, int(syn.Offset))+1, syn.Error())
		}
		return "", err
	}
	tokens := jsonToken(text)
	var b strings.Builder
	indent := 0
	writeIndent := func(n int) {
		for range n {
			b.WriteString("  ")
		}
	}
	for i, token := range tokens {
		var previous, next string
		if i > 0 {
			previous = tokens[i-1]
		}
		if i+1 < len(tokens) {
			next = tokens[i+1]
		}
		switch token {
		case "{", "[":
			b.WriteString(token)
			indent++
			if next != "}" && next != "]" {
				b.WriteString("\n")
				writeIndent(indent)
			}
		case "}", "]":
			indent--
			if previous != "{" && previous != "[" {
				b.WriteString("\n")
				writeIndent(indent)
			}
			b.WriteString(token)
		case ",":
			b.WriteString(",\n")
			writeIndent(indent)
		case ":":
			b.WriteString(": ")
		default:
			b.WriteString(token)
		}
	}
	return strings.TrimRight(b.String(), "\n") + "\n", nil
}

// --- YAML ---

func lintYAMLDocument(text string) []structuredIssue {
	var v any
	if err := yaml.Unmarshal([]byte(text), &v); err != nil {
		line := 0
		var yamlErr *yaml.TypeError
		if !errors.As(err, &yamlErr) {
			line = yamlErrorLine(err.Error())
		}
		return []structuredIssue{{Line: line, Message: err.Error()}}
	}
	return nil
}

// yamlErrorLine extracts "line N:" from yaml.v3 parse errors.
func yamlErrorLine(message string) int {
	m := yamlLineRe.FindStringSubmatch(message)
	if m == nil {
		return 0
	}
	n, err := strconv.Atoi(m[1])
	if err != nil || n <= 0 {
		return 0
	}
	return n - 1
}

var yamlLineRe = regexp.MustCompile(`line (\d+):`)

func formatYAMLDocument(text string) (string, error) {
	var node yaml.Node
	if err := yaml.Unmarshal([]byte(text), &node); err != nil {
		return "", fmt.Errorf("line %d: %s", yamlErrorLine(err.Error())+1, err.Error())
	}
	var out strings.Builder
	for i := range node.Content {
		if i > 0 {
			out.WriteString("\n")
		}
		var buf strings.Builder
		if err := writeYAMLNode(&buf, node.Content[i], 0); err != nil {
			return "", err
		}
		out.WriteString(strings.TrimRight(buf.String(), "\n"))
	}
	result := out.String()
	if strings.TrimSpace(result) == "" {
		return "\n", nil
	}
	if !strings.HasSuffix(result, "\n") {
		result += "\n"
	}
	return result, nil
}

// writeYAMLNode serializes one document node with two-space indentation,
// preserving comments.
func writeYAMLNode(b *strings.Builder, node *yaml.Node, indent int) error {
	pad := strings.Repeat("  ", indent)
	switch node.Kind {
	case yaml.DocumentNode:
		for i := range node.Content {
			if err := writeYAMLNode(b, node.Content[i], indent); err != nil {
				return err
			}
		}
	case yaml.MappingNode:
		for i := range node.Content {
			key := node.Content[i]
			val := node.Content[i+1]
			if key.HeadComment != "" {
				b.WriteString(padComments(key.HeadComment, pad))
			}
			b.WriteString(pad)
			b.WriteString(yamlNodeValue(key))
			b.WriteString(":")
			switch val.Kind {
			case yaml.MappingNode:
				if len(val.Content) == 0 {
					b.WriteString(" {}\n")
				} else {
					b.WriteString("\n")
					if err := writeYAMLNode(b, val, indent+1); err != nil {
						return err
					}
				}
			case yaml.SequenceNode:
				if len(val.Content) == 0 {
					b.WriteString(" []\n")
				} else {
					b.WriteString("\n")
					if err := writeYAMLNode(b, val, indent); err != nil {
						return err
					}
				}
			default:
				if val.LineComment != "" {
					b.WriteString(" ")
					b.WriteString(val.LineComment)
				}
				b.WriteString(" ")
				b.WriteString(yamlNodeValue(val))
				b.WriteString("\n")
			}
			if i+2 < len(node.Content) && key.FootComment != "" {
				b.WriteString(padComments(key.FootComment, pad))
			}
		}
	case yaml.SequenceNode:
		for i := range node.Content {
			item := node.Content[i]
			b.WriteString(pad)
			b.WriteString("- ")
			switch item.Kind {
			case yaml.MappingNode, yaml.SequenceNode:
				b.WriteString("\n")
				if err := writeYAMLNode(b, item, indent+1); err != nil {
					return err
				}
			default:
				b.WriteString(yamlNodeValue(item))
				b.WriteString("\n")
			}
		}
	default:
		b.WriteString(pad)
		b.WriteString(yamlNodeValue(node))
		b.WriteString("\n")
	}
	return nil
}

func padComments(comment, pad string) string {
	var out strings.Builder
	for _, line := range strings.Split(comment, "\n") {
		if line == "" {
			continue
		}
		out.WriteString(pad)
		out.WriteString(line)
		out.WriteString("\n")
	}
	return out.String()
}

// yamlNodeValue renders a scalar node's text, quoting keys that need it.
func yamlNodeValue(node *yaml.Node) string {
	if node.Tag == "!!null" && node.Value == "" {
		return "null"
	}
	if needsYAMLQuotes(node.Value) {
		encoded, _ := json.Marshal(node.Value)
		return string(encoded)
	}
	return node.Value
}

var (
	yamlQuoteLeadRe  = regexp.MustCompile(`^\s|\s$`)
	yamlQuoteMetaRe  = regexp.MustCompile(`[:#\[\]{},&*?|>!%@` + "`" + `]`)
	yamlBoolLikeRe   = regexp.MustCompile(`^(true|false|null|yes|no|on|off)$`)
	yamlNumberMaxLen = 64
)

func needsYAMLQuotes(value string) bool {
	if value == "" {
		return true
	}
	if yamlQuoteLeadRe.MatchString(value) {
		return true
	}
	if yamlQuoteMetaRe.MatchString(value) {
		return true
	}
	if yamlBoolLikeRe.MatchString(strings.ToLower(value)) {
		return true
	}
	if len(value) <= yamlNumberMaxLen {
		if _, err := strconv.ParseFloat(value, 64); err == nil {
			return true
		}
	}
	return false
}

// --- TOML (comment-preserving normalizer, mirroring the Flutter
// formatter's behavior for files with comments) ---

func lintTOMLDocument(text string) []structuredIssue {
	if err := lintTOMLText(text); err != "" {
		return []structuredIssue{{Line: lintTOMLLine(err), Message: err}}
	}
	return nil
}

func formatTOMLDocument(text string) (string, error) {
	if err := lintTOMLText(text); err != "" {
		return "", fmt.Errorf("%s", err)
	}
	if tomlHasComments(text) {
		return formatTOMLPreservingComments(text), nil
	}
	return formatTOMLPreservingComments(text), nil
}

var (
	tomlArrayHeaderRe = regexp.MustCompile(`^\s*\[\[([^\]]+)\]\]\s*(#.*)?$`)
	tomlTableHeaderRe = regexp.MustCompile(`^\s*\[([^\[\]]+)\]\s*(#.*)?$`)
	tomlLintLineRe    = regexp.MustCompile(`(?i)line (\d+)`)
)

// lintTOMLText performs a structural pass over a TOML document: balanced
// tables, key = value lines and closed multiline strings. It returns an
// error message with "line N" when a line cannot parse.
func lintTOMLText(text string) string {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	inMultiDouble, inMultiSingle := false, false
	for i, line := range lines {
		if inMultiDouble || inMultiSingle {
			if inMultiDouble && togglesTripleQuote(line, `"""`) {
				inMultiDouble = false
			} else if inMultiSingle && togglesTripleQuote(line, "'''") {
				inMultiSingle = false
			}
			continue
		}
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if tomlArrayHeaderRe.MatchString(trimmed) || tomlTableHeaderRe.MatchString(trimmed) {
			continue
		}
		eq := findTopLevelEquals(trimmed)
		if eq <= 0 {
			return fmt.Sprintf("line %d: expected key = value", i+1)
		}
		if togglesTripleQuote(trimmed, `"""`) {
			inMultiDouble = !inMultiDouble
		} else if togglesTripleQuote(trimmed, "'''") {
			inMultiSingle = !inMultiSingle
		}
	}
	if inMultiDouble || inMultiSingle {
		return "unterminated multiline string"
	}
	return ""
}

// lintTOMLLine extracts the line number a lintTOMLText error names.
func lintTOMLLine(message string) int {
	m := tomlLintLineRe.FindStringSubmatch(message)
	if m == nil {
		return 0
	}
	n, err := strconv.Atoi(m[1])
	if err != nil || n <= 0 {
		return 0
	}
	return n - 1
}

func tomlHasComments(text string) bool {
	inSingle, inDouble := false, false
	for i := 0; i < len(text); i++ {
		ch := text[i]
		if ch == '\n' {
			inSingle, inDouble = false, false
			continue
		}
		if inDouble {
			if ch == '\\' {
				i++
			} else if ch == '"' {
				inDouble = false
			}
			continue
		}
		if inSingle {
			if ch == '\'' {
				inSingle = false
			}
			continue
		}
		switch ch {
		case '"':
			inDouble = true
		case '\'':
			inSingle = true
		case '#':
			return true
		}
	}
	return false
}

// formatTOMLPreservingComments trims trailing whitespace, normalizes table
// headers and key spacing, and collapses blank lines while keeping every
// comment and multiline string intact.
func formatTOMLPreservingComments(text string) string {
	rawLines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	var out []string
	inMultiDouble, inMultiSingle := false, false
	consecutiveBlanks := 0
	for _, rawLine := range rawLines {
		if inMultiDouble || inMultiSingle {
			out = append(out, rawLine)
			if inMultiDouble && togglesTripleQuote(rawLine, `"""`) {
				inMultiDouble = false
			} else if inMultiSingle && togglesTripleQuote(rawLine, "'''") {
				inMultiSingle = false
			}
			consecutiveBlanks = 0
			continue
		}
		trimmedRight := strings.TrimRight(rawLine, " \t")
		trimmed := strings.TrimSpace(trimmedRight)
		if trimmed == "" {
			if len(out) > 0 && consecutiveBlanks == 0 {
				out = append(out, "")
				consecutiveBlanks++
			}
			continue
		}
		consecutiveBlanks = 0
		if strings.HasPrefix(trimmed, "#") {
			out = append(out, trimmedRight)
			continue
		}
		if m := tomlArrayHeaderRe.FindStringSubmatch(trimmedRight); m != nil {
			name, comment := strings.TrimSpace(m[1]), m[2]
			if len(out) > 0 && out[len(out)-1] != "" && !strings.HasPrefix(strings.TrimLeft(out[len(out)-1], " \t"), "#") {
				out = append(out, "")
			}
			if comment == "" {
				out = append(out, "[["+name+"]]"+inlineTomlComment(trimmedRight, name))
			} else {
				out = append(out, "[["+name+"]] "+comment)
			}
			continue
		}
		if m := tomlTableHeaderRe.FindStringSubmatch(trimmedRight); m != nil {
			name, comment := strings.TrimSpace(m[1]), m[2]
			if len(out) > 0 && out[len(out)-1] != "" && !strings.HasPrefix(strings.TrimLeft(out[len(out)-1], " \t"), "#") {
				out = append(out, "")
			}
			if comment == "" {
				out = append(out, "["+name+"]"+inlineTomlComment(trimmedRight, name))
			} else {
				out = append(out, "["+name+"] "+comment)
			}
			continue
		}
		if eq := findTopLevelEquals(trimmedRight); eq > 0 {
			trimmedRight = strings.TrimRight(trimmedRight[:eq], " \t") + " = " + strings.TrimLeft(trimmedRight[eq+1:], " \t")
		}
		out = append(out, trimmedRight)
		if togglesTripleQuote(trimmedRight, `"""`) {
			inMultiDouble = !inMultiDouble
		} else if togglesTripleQuote(trimmedRight, "'''") {
			inMultiSingle = !inMultiSingle
		}
	}
	for len(out) > 0 && out[len(out)-1] == "" {
		out = out[:len(out)-1]
	}
	return strings.Join(out, "\n") + "\n"
}

// inlineTomlComment keeps a trailing comment of a table header when the
// header pattern could not separate it (no space before '#').
func inlineTomlComment(line, name string) string {
	after := strings.TrimPrefix(line, "["+name+"]")
	after = strings.TrimPrefix(after, "[["+name+"]] ")
	if idx := strings.Index(after, " #"); idx >= 0 {
		return after[idx:]
	}
	if strings.HasSuffix(after, "#") {
		return " #" + strings.TrimLeft(strings.TrimSuffix(after, "#"), " ")
	}
	return ""
}

// findTopLevelEquals finds the first = outside quotes, brackets and
// comments, or -1.
func findTopLevelEquals(line string) int {
	inSingle, inDouble := false, false
	depth := 0
	for i := 0; i < len(line); i++ {
		ch := line[i]
		if inDouble {
			if ch == '\\' {
				i++
			} else if ch == '"' {
				inDouble = false
			}
			continue
		}
		if inSingle {
			if ch == '\'' {
				inSingle = false
			}
			continue
		}
		switch ch {
		case '#':
			return -1
		case '"':
			inDouble = true
		case '\'':
			inSingle = true
		case '[', '{':
			depth++
		case ']', '}':
			depth--
		case '=':
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

// togglesTripleQuote counts the delimiter's occurrences and reports whether
// there are an odd number of them.
func togglesTripleQuote(line, delimiter string) bool {
	count := 0
	for index := 0; ; {
		found := strings.Index(line[index:], delimiter)
		if found == -1 {
			break
		}
		count++
		index += found + len(delimiter)
	}
	return count%2 == 1
}

// lineFromByteOffset returns the zero-based line containing byte offset.
func lineFromByteOffset(text string, offset int) int {
	if offset <= 0 {
		return 0
	}
	if offset > len(text) {
		offset = len(text)
	}
	line := 0
	for i := range offset {
		if text[i] == '\n' {
			line++
		}
	}
	return line
}
