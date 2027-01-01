package agent

import (
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

// Caps mirrored from lib/agent/agent_attachment.dart.
const (
	// MaxAttachmentChars is how much of a text file rides with a turn.
	MaxAttachmentChars = 12000
	// MaxAttachmentReadBytes is the largest text file read into an attachment.
	MaxAttachmentReadBytes = 4 * 1024 * 1024
	// MaxAttachmentImageBytes is the largest image sent to the model.
	MaxAttachmentImageBytes = 2 * 1024 * 1024
	// PasteTextAttachmentChars is the paste length that becomes an attachment.
	PasteTextAttachmentChars = 1000
	// AttachmentTruncatedMarker marks a truncated text attachment.
	AttachmentTruncatedMarker = "\n[attachment truncated]"
)

// AgentAttachment is one file riding with a user turn.
type AgentAttachment struct {
	Name     string `json:"name"`
	Content  string `json:"content,omitempty"`
	Bytes    []byte `json:"-"`
	ByteSize int    `json:"byteSize,omitempty"`
	IsImage  bool   `json:"isImage,omitempty"`
	Error    string `json:"-"`
}

// NewTextAttachment builds a pasted-text attachment with no file behind it.
func NewTextAttachment(name, text string) AgentAttachment {
	return AgentAttachment{Name: name, Content: text}
}

// IsSendable reports whether the attachment can ride a turn.
func (a AgentAttachment) IsSendable() bool {
	return a.Error == "" && a.Content != ""
}

// CharacterCount is the length of the attachment content in characters.
func (a AgentAttachment) CharacterCount() int {
	return len([]rune(a.Content))
}

// CopyWith returns a copy with the content replaced.
func (a AgentAttachment) CopyWith(content string) AgentAttachment {
	a.Content = content
	return a
}

// ReadAttachment reads one picked file into an attachment. Failures come back
// as an attachment carrying Error, never a panic; the size is checked before
// a file is read so an oversized file is refused without loading it whole.
func ReadAttachment(name, path string, data ...[]byte) AgentAttachment {
	contentType := ImageContentTypeFor(name)
	isImage := contentType != ""
	limit := MaxAttachmentReadBytes
	if isImage {
		limit = MaxAttachmentImageBytes
	}
	tooLarge := func(size int) AgentAttachment {
		return AgentAttachment{
			Name: name, ByteSize: size, IsImage: isImage,
			Error: fmt.Sprintf("%s is larger than the %s attachment limit", name, FormatAttachmentBytes(limit)),
		}
	}
	var bytes []byte
	hasBytes := len(data) > 0 && data[0] != nil
	if hasBytes {
		bytes = data[0]
	} else {
		if path == "" {
			return AgentAttachment{
				Name: name, IsImage: isImage,
				Error: fmt.Sprintf("Could not read %s: the picked file has no path", name),
			}
		}
		info, err := os.Stat(path)
		if err != nil {
			return AgentAttachment{
				Name: name, IsImage: isImage,
				Error: fmt.Sprintf("Could not read %s: %v", name, err),
			}
		}
		if info.Size() > int64(limit) {
			return tooLarge(int(info.Size()))
		}
		bytes, err = os.ReadFile(path)
		if err != nil {
			return AgentAttachment{
				Name: name, IsImage: isImage,
				Error: fmt.Sprintf("Could not read %s: %v", name, err),
			}
		}
	}
	if len(bytes) > limit {
		return tooLarge(len(bytes))
	}
	if isImage {
		return AgentAttachment{
			Name:     name,
			Content:  "data:" + contentType + ";base64," + base64.StdEncoding.EncodeToString(bytes),
			Bytes:    bytes,
			ByteSize: len(bytes),
			IsImage:  true,
		}
	}
	if !utf8.Valid(bytes) {
		return AgentAttachment{
			Name: name, ByteSize: len(bytes),
			Error: fmt.Sprintf("%s is not a UTF-8 text file", name),
		}
	}
	text := string(bytes)
	runes := []rune(text)
	if len(runes) > MaxAttachmentChars {
		text = string(runes[:MaxAttachmentChars]) + AttachmentTruncatedMarker
	}
	return AgentAttachment{Name: name, Content: text, ByteSize: len(bytes)}
}

// ImageContentTypeFor returns the MIME type an image file is sent as, or ""
// when the name does not look like an image the app sends.
func ImageContentTypeFor(name string) string {
	index := strings.LastIndex(name, ".")
	if index < 0 {
		return ""
	}
	switch strings.ToLower(name[index+1:]) {
	case "png":
		return "image/png"
	case "jpg", "jpeg":
		return "image/jpeg"
	case "gif":
		return "image/gif"
	case "webp":
		return "image/webp"
	case "avif":
		return "image/avif"
	case "bmp":
		return "image/bmp"
	case "tif", "tiff":
		return "image/tiff"
	}
	return ""
}

// FormatAttachmentBytes formats a byte count as 812 B, 12.3 kB, 4.5 MB.
func FormatAttachmentBytes(bytes int) string {
	if bytes < 1000 {
		return fmt.Sprintf("%d B", bytes)
	}
	if bytes < 1000000 {
		return formatScaledSpace(float64(bytes)/1000, "kB")
	}
	return formatScaledSpace(float64(bytes)/1000000, "MB")
}

// FormatAttachmentCharacters formats a text attachment length as 812, 12.3k.
func FormatAttachmentCharacters(characters int) string {
	if characters < 1000 {
		return fmt.Sprintf("%d", characters)
	}
	return formatScaledSpace(float64(characters)/1000, "k")
}

// UserContent builds the user message content for one turn. A plain string is
// returned while nothing is attached or pictured; the OpenAI multimodal part
// list appears once there is an image to send. The text part is dropped when
// the message is nothing but attachments.
func UserContent(text string, attachments []AgentAttachment, mentions ...[]AgentMention) any {
	var mentionList []AgentMention
	if len(mentions) > 0 {
		mentionList = mentions[0]
	}
	var sendable []AgentAttachment
	for _, attachment := range attachments {
		if attachment.IsSendable() {
			sendable = append(sendable, attachment)
		}
	}
	var body strings.Builder
	body.WriteString(strings.TrimSpace(text))
	references := MentionReferenceBlock(mentionList)
	if references != "" {
		if body.Len() > 0 {
			body.WriteString("\n\n")
		}
		body.WriteString(references)
	}
	for _, attachment := range sendable {
		if attachment.IsImage {
			continue
		}
		if body.Len() > 0 {
			body.WriteString("\n\n")
		}
		body.WriteString("--- Attached file: " + attachment.Name + " ---\n")
		body.WriteString(attachment.Content)
		body.WriteString("\n--- End of " + attachment.Name + " ---")
	}
	var images []string
	for _, attachment := range sendable {
		if attachment.IsImage {
			images = append(images, attachment.Content)
		}
	}
	if len(images) == 0 {
		return body.String()
	}
	var parts []map[string]any
	if body.Len() > 0 {
		parts = append(parts, map[string]any{"type": "text", "text": body.String()})
	}
	for _, url := range images {
		parts = append(parts, map[string]any{
			"type":      "image_url",
			"image_url": map[string]any{"url": url},
		})
	}
	return parts
}

// AttachmentName returns the base name of a path for a picked file.
func AttachmentName(path string) string {
	return filepath.Base(path)
}
