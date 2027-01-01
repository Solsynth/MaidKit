package agent

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadAttachmentTextAndTruncation(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "app.log")
	if err := os.WriteFile(path, []byte("line one\nline two"), 0o600); err != nil {
		t.Fatal(err)
	}
	attachment := ReadAttachment("app.log", path, nil)
	if attachment.Name != "app.log" || attachment.Content != "line one\nline two" ||
		attachment.IsImage || attachment.Error != "" || !attachment.IsSendable() ||
		attachment.CharacterCount() != 17 {
		t.Fatalf("attachment = %+v", attachment)
	}

	huge := strings.Repeat("x", MaxAttachmentChars+500)
	hugePath := filepath.Join(dir, "huge.log")
	if err := os.WriteFile(hugePath, []byte(huge), 0o600); err != nil {
		t.Fatal(err)
	}
	truncated := ReadAttachment("huge.log", hugePath, nil)
	if !strings.HasSuffix(truncated.Content, AttachmentTruncatedMarker) ||
		len([]rune(truncated.Content)) != MaxAttachmentChars+len([]rune(AttachmentTruncatedMarker)) {
		t.Fatalf("truncated length = %d", len([]rune(truncated.Content)))
	}
}

func TestReadAttachmentErrorsAndImage(t *testing.T) {
	bad := ReadAttachment("blob.bin", "", []byte{0xff, 0xfe, 0x00, 0x01})
	if bad.Error == "" || bad.Content != "" || bad.IsSendable() {
		t.Fatalf("binary attachment = %+v", bad)
	}
	oversized := ReadAttachment("big.log", "", make([]byte, MaxAttachmentReadBytes+1))
	if oversized.Error == "" || oversized.Content != "" {
		t.Fatalf("oversized text = %+v", oversized)
	}
	imageBytes := []byte("png bytes")
	image := ReadAttachment("shot.png", "", imageBytes)
	if !image.IsImage || image.Error != "" ||
		image.Content != "data:image/png;base64,"+base64.StdEncoding.EncodeToString(imageBytes) ||
		string(image.Bytes) != string(imageBytes) || image.ByteSize != len(imageBytes) ||
		!image.IsSendable() {
		t.Fatalf("image = %+v", image)
	}
	bigImage := ReadAttachment("shot.png", "", make([]byte, MaxAttachmentImageBytes+1))
	if bigImage.Error == "" || bigImage.Content != "" || bigImage.IsSendable() {
		t.Fatalf("big image = %+v", bigImage)
	}
	missing := ReadAttachment("x.txt", "", nil)
	if missing.Error == "" || missing.IsSendable() {
		t.Fatalf("missing path = %+v", missing)
	}
	dir := t.TempDir()
	bigPath := filepath.Join(dir, "big.log")
	if f, err := os.Create(bigPath); err != nil {
		t.Fatal(err)
	} else {
		_ = f.Truncate(MaxAttachmentReadBytes + 1)
		_ = f.Close()
	}
	fromDisk := ReadAttachment("big.log", bigPath, nil)
	if fromDisk.Error == "" || fromDisk.Content != "" {
		t.Fatalf("big file on disk = %+v", fromDisk)
	}
}

func TestImageContentTypeAndFormats(t *testing.T) {
	for name, want := range map[string]string{
		"a.PNG": "image/png", "a.jpeg": "image/jpeg", "a.jpg": "image/jpeg",
		"a.gif": "image/gif", "a.webp": "image/webp", "a.avif": "image/avif",
		"a.bmp": "image/bmp", "a.tif": "image/tiff", "a.tiff": "image/tiff",
	} {
		if got := ImageContentTypeFor(name); got != want {
			t.Errorf("ImageContentTypeFor(%q) = %q, want %q", name, got, want)
		}
	}
	if ImageContentTypeFor("a.log") != "" || ImageContentTypeFor("noextension") != "" {
		t.Fatal("non-image names should have no content type")
	}
	if got := FormatAttachmentBytes(812); got != "812 B" {
		t.Errorf("bytes 812 = %q", got)
	}
	if got := FormatAttachmentBytes(12345); got != "12.3 kB" {
		t.Errorf("bytes 12345 = %q", got)
	}
	if got := FormatAttachmentBytes(4500000); got != "4.5 MB" {
		t.Errorf("bytes 4500000 = %q", got)
	}
	if got := FormatAttachmentCharacters(812); got != "812" {
		t.Errorf("chars 812 = %q", got)
	}
	if got := FormatAttachmentCharacters(12345); got != "12.3 k" {
		t.Errorf("chars 12345 = %q", got)
	}
}

func TestUserContentShapes(t *testing.T) {
	textAtt := AgentAttachment{Name: "app.log", Content: "boom"}
	imageAtt := AgentAttachment{Name: "shot.png", Content: "data:image/png;base64,cG5n", IsImage: true}
	failed := AgentAttachment{Name: "blob.bin", Error: "unreadable"}

	if got := UserContent("hello", nil); got != "hello" {
		t.Fatalf("plain = %#v", got)
	}
	body, ok := UserContent("look", []AgentAttachment{textAtt}).(string)
	if !ok {
		t.Fatal("text-only turn should be a string")
	}
	if !strings.HasPrefix(body, "look") ||
		!strings.Contains(body, "--- Attached file: app.log ---\nboom") ||
		!strings.Contains(body, "--- End of app.log ---") {
		t.Fatalf("body = %q", body)
	}
	parts, ok := UserContent("look", []AgentAttachment{textAtt, imageAtt}).([]map[string]any)
	if !ok || len(parts) != 2 {
		t.Fatalf("parts = %#v", parts)
	}
	if parts[0]["type"] != "text" || !strings.Contains(parts[0]["text"].(string), "boom") {
		t.Fatalf("text part = %#v", parts[0])
	}
	urlMap, _ := parts[1]["image_url"].(map[string]any)
	if parts[1]["type"] != "image_url" || urlMap["url"] != "data:image/png;base64,cG5n" {
		t.Fatalf("image part = %#v", parts[1])
	}
	withFailed, ok := UserContent("look", []AgentAttachment{failed, imageAtt}).([]map[string]any)
	if !ok || len(withFailed) != 2 {
		t.Fatalf("failed image parts = %#v", withFailed)
	}
	textPart := withFailed[0]["text"].(string)
	if strings.Contains(textPart, "blob.bin") {
		t.Fatalf("failed attachment leaked into content: %q", textPart)
	}
	onlyImage, ok := UserContent("", []AgentAttachment{imageAtt}).([]map[string]any)
	if !ok || len(onlyImage) != 1 || onlyImage[0]["type"] != "image_url" {
		t.Fatalf("attachment-only parts = %#v", onlyImage)
	}
	mention := AgentMention{Kind: MentionServer, ID: 3, Name: "web", Detail: "root@10.0.0.3"}
	referenced, ok := UserContent("restart nginx on @web", nil, []AgentMention{mention}).(string)
	if !ok || !strings.HasPrefix(referenced, "restart nginx on @web") ||
		!strings.Contains(referenced, "--- Referenced resources") ||
		!strings.Contains(referenced, "- server #3: web (root@10.0.0.3)") {
		t.Fatalf("referenced = %q", referenced)
	}
}

func TestConversationStoreAttachmentsAndMentions(t *testing.T) {
	store := NewConversationStore(filepath.Join(t.TempDir(), "agent_conversations"))
	id, err := store.Save(ConversationDraft{
		Title: "With files",
		Messages: []ConversationMessage{
			{
				Role: "user", Text: "why is this failing",
				Attachments: []AgentAttachment{
					{Name: "app.log", Content: "line one\nline two"},
					{Name: "shot.png", Content: "data:image/png;base64,cG5n", ByteSize: 4, IsImage: true},
				},
				Mentions: []AgentMention{
					{Kind: MentionServer, ID: 3, Name: "web", Detail: "root@10.0.0.3"},
					{Kind: MentionSkill, ID: 8, Name: "nginx"},
				},
			},
			{Role: "assistant", Text: "Because of X."},
		},
	}, 0)
	if err != nil || id != 1 {
		t.Fatalf("id=%d err=%v", id, err)
	}
	loaded, err := store.Load(id)
	if err != nil || loaded == nil {
		t.Fatalf("load err=%v", err)
	}
	attachments := loaded.Messages[0].Attachments
	if len(attachments) != 2 || attachments[0].Name != "app.log" ||
		attachments[0].Content != "line one\nline two" || attachments[0].IsImage ||
		attachments[1].Name != "shot.png" || !attachments[1].IsImage ||
		attachments[1].ByteSize != 4 || attachments[1].Content != "data:image/png;base64,cG5n" {
		t.Fatalf("attachments = %+v", attachments)
	}
	mentions := loaded.Messages[0].Mentions
	if len(mentions) != 2 || mentions[0].Kind != MentionServer || mentions[0].ID != 3 ||
		mentions[0].Detail != "root@10.0.0.3" || mentions[1].Kind != MentionSkill ||
		mentions[1].Name != "nginx" {
		t.Fatalf("mentions = %+v", mentions)
	}
	if len(loaded.Messages[1].Attachments) != 0 || len(loaded.Messages[1].Mentions) != 0 {
		t.Fatalf("second message carried attachments/mentions: %+v", loaded.Messages[1])
	}
	raw, err := os.ReadFile(filepath.Join(store.Dir, "1.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"attachments"`) || !strings.Contains(string(raw), `"mentions"`) {
		t.Fatalf("jsonl = %q", string(raw))
	}
}
