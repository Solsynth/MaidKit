package app

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"maidkit/internal/agent"
	"maidkit/internal/model"
	"maidkit/internal/settings"

	"src.solsynth.dev/islandui/iuf/ui"
)

func TestAgentComposerAttachmentsPasteAndEdit(t *testing.T) {
	application, tt := unlockedApp(t)
	addAgentTestServer(t, application)
	server, _ := fakeAgentServer(t, "", "done")
	createAgentTestProvider(t, application, tt, server.URL)
	st := application.agent

	// Attach a text file through the path dialog.
	dir := t.TempDir()
	textPath := filepath.Join(dir, "app.log")
	if err := os.WriteFile(textPath, []byte("boom"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Attach files"); err != nil {
		t.Fatalf("open attach dialog: %v", err)
	}
	tt.Frame()
	st.attachPath.Set(textPath)
	tt.Frame()
	if err := tt.Click("Attach"); err != nil {
		t.Fatalf("attach file: %v", err)
	}
	tt.Frame()
	if len(st.attachments.Peek()) != 1 {
		t.Fatalf("attachments = %+v", st.attachments.Peek())
	}
	att := st.attachments.Peek()[0]
	if att.Name != "app.log" || att.Content != "boom" || att.Error != "" {
		t.Fatalf("attachment = %+v", att)
	}
	if !tt.HasText("app.log") || !tt.HasText("4 characters") {
		t.Fatalf("attachment strip missing labels: %q", tt.Texts())
	}
	// Edit its text.
	if err := tt.Click("Edit attachment app.log"); err != nil {
		t.Fatalf("edit attachment: %v", err)
	}
	tt.Frame()
	st.editAttachText.Set("boom updated")
	tt.Frame()
	if err := tt.Click("Save"); err != nil {
		t.Fatalf("save attachment: %v", err)
	}
	tt.Frame()
	if got := st.attachments.Peek()[0].Content; got != "boom updated" {
		t.Fatalf("edited content = %q", got)
	}
	// Remove it.
	if err := tt.Click("Remove attachment app.log"); err != nil {
		t.Fatalf("remove attachment: %v", err)
	}
	tt.Frame()
	if len(st.attachments.Peek()) != 0 {
		t.Fatalf("attachment not removed: %+v", st.attachments.Peek())
	}

	// An image becomes a data URL attachment.
	imagePath := filepath.Join(dir, "shot.png")
	if err := os.WriteFile(imagePath, []byte("png bytes"), 0o600); err != nil {
		t.Fatal(err)
	}
	st.openAttachDialog()
	tt.Frame()
	st.attachPath.Set(imagePath)
	tt.Frame()
	if err := tt.Click("Attach"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	image := st.attachments.Peek()[0]
	if !image.IsImage || !strings.HasPrefix(image.Content, "data:image/png;base64,") {
		t.Fatalf("image attachment = %+v", image)
	}
	if !tt.HasText("shot.png") || !tt.HasText("9 B") {
		t.Fatalf("image tile labels missing: %q", tt.Texts())
	}
	st.removeAttachment(0)
	tt.Frame()

	// A file that cannot be read blocks sending until removed.
	missingPath := filepath.Join(dir, "missing.log")
	st.openAttachDialog()
	tt.Frame()
	st.attachPath.Set(missingPath)
	tt.Frame()
	if err := tt.Click("Attach"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if st.attachments.Peek()[0].Error == "" {
		t.Fatal("missing file should carry an error")
	}
	st.draft.Set("hi")
	tt.Frame()
	if st.canSubmit() {
		t.Fatal("an unreadable attachment must block sending")
	}
	_ = tt.Click("Send")
	tt.Frame()
	if len(st.messages.Peek()) != 0 {
		t.Fatalf("send went through with a failed attachment: %d messages", len(st.messages.Peek()))
	}
	st.removeAttachment(0)
	tt.Frame()
	if !st.canSubmit() {
		t.Fatal("send should be available after removing the failed attachment")
	}
	st.draft.Set("")
	tt.Frame()

	// A long paste leaves the field and becomes a text attachment.
	if err := tt.Focus("Message the agent"); err != nil {
		t.Fatalf("focus composer: %v", err)
	}
	tt.Type("keep this")
	tt.Frame()
	block := strings.Repeat("log line\n", 150)
	if len([]rune(block)) < agent.PasteTextAttachmentChars {
		t.Fatal("test block too short")
	}
	tt.SetClipboard(block)
	tt.Command("paste")
	tt.Frame()
	if st.draft.Peek() != "keep this" {
		t.Fatalf("draft after long paste = %q", st.draft.Peek())
	}
	if len(st.attachments.Peek()) != 1 || st.attachments.Peek()[0].Name != "Pasted text" ||
		st.attachments.Peek()[0].Content != block {
		t.Fatalf("pasted attachment = %+v", st.attachments.Peek())
	}
	noUntracked(t, tt)
}

func TestAgentComposerMentionPickerAndReference(t *testing.T) {
	application, tt := unlockedApp(t)
	addAgentTestServer(t, application)
	if _, err := application.store.CreateSnippet(application.ctx, model.Snippet{Name: "disk", Script: "df -h"}); err != nil {
		t.Fatal(err)
	}
	if _, err := application.store.CreateAgentSkill(application.ctx, "Docker", "Containers", "run docker ps", true); err != nil {
		t.Fatal(err)
	}
	application.refreshData()
	server, requests := fakeAgentServer(t, "", "mentions done")
	createAgentTestProvider(t, application, tt, server.URL)
	st := application.agent

	if err := tt.Focus("Message the agent"); err != nil {
		t.Fatalf("focus composer: %v", err)
	}
	tt.Type("@")
	tt.Frame()
	if !tt.HasText("prod") || !tt.HasText("disk") || !tt.HasText("Docker") {
		t.Fatalf("mention menu missing candidates: %q", tt.Texts())
	}
	tt.Type("pr")
	tt.Frame()
	if !tt.HasText("prod") || tt.HasExactText("disk") || tt.HasExactText("Docker") {
		t.Fatalf("mention query did not narrow: %q", tt.Texts())
	}
	// Down/Up move the highlight, Enter takes the lit resource.
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	tt.Key(0, ui.KeyUp)
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if st.draft.Peek() != "@prod " {
		t.Fatalf("draft after mention pick = %q", st.draft.Peek())
	}
	mentions := st.mentions.Peek()
	if len(mentions) != 1 || mentions[0].Kind != agent.MentionServer ||
		mentions[0].ID != 1 || mentions[0].Detail != "root@10.0.0.7" {
		t.Fatalf("mentions = %+v", mentions)
	}
	if !tt.HasText("@prod") {
		t.Fatalf("mention chip missing: %q", tt.Texts())
	}
	// Escape closes the menu without touching the token.
	tt.Type("@")
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if !strings.HasSuffix(st.draft.Peek(), "@") {
		t.Fatalf("escape changed draft: %q", st.draft.Peek())
	}
	// Continue the sentence and send; the request carries the reference line.
	tt.Type("restart")
	tt.Frame()
	if err := tt.Click("Send"); err != nil {
		t.Fatalf("send: %v", err)
	}
	waitFor(t, tt, func() bool { return tt.HasText("mentions done") }, "mention reply")
	if len(*requests) != 1 {
		t.Fatalf("requests = %d", len(*requests))
	}
	messages := (*requests)[0]["messages"].([]any)
	content := messages[len(messages)-1].(map[string]any)["content"].(string)
	if !strings.Contains(content, "--- Referenced resources") ||
		!strings.Contains(content, "- server #1: prod (root@10.0.0.7)") {
		t.Fatalf("request content = %q", content)
	}
	if len(st.mentions.Peek()) != 0 {
		t.Fatalf("mentions survived send: %+v", st.mentions.Peek())
	}

	// A deleted token prunes the mention chip.
	st.addMention(agent.AgentMention{Kind: agent.MentionSnippet, ID: 1, Name: "disk"})
	st.draft.Set("no token here")
	st.pruneMentions()
	if len(st.mentions.Peek()) != 0 {
		t.Fatalf("stale mention survived: %+v", st.mentions.Peek())
	}
	noUntracked(t, tt)
}

func TestAgentComposerContextMeterReportedUsage(t *testing.T) {
	application, tt := unlockedApp(t)
	addAgentTestServer(t, application)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(data, &body)
		if stream, _ := body["stream"].(bool); !stream {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"choices":[{"message":{"content":""}}]}`)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"hello back\"}}]}\n\n")
		fmt.Fprint(w, "data: {\"usage\":{\"prompt_tokens\":900,\"completion_tokens\":100,\"total_tokens\":1000}}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer server.Close()
	createAgentTestProvider(t, application, tt, server.URL)
	st := application.agent
	st.model.Set("gpt-4o-mini")
	st.draft.Set("check the server")
	tt.Frame()
	if !tt.HasText("/ 128k") || !tt.HasText("%") {
		t.Fatalf("context meter missing window/percent: %q", tt.Texts())
	}
	if err := tt.Click("Send"); err != nil {
		t.Fatalf("send: %v", err)
	}
	waitFor(t, tt, func() bool {
		return !st.working.Peek() && tt.HasText("hello back") && st.meter.Peek().Runs == 1
	}, "usage turn")
	tt.Frame()
	meter := st.meter.Peek()
	if meter.TotalTokens != 1000 || meter.PeakTokens != 900 || meter.Runs != 1 || meter.EstimatedTotals {
		t.Fatalf("meter = %+v", meter)
	}
	if !tt.HasText("1k spent") || !tt.HasText("1 run") || !tt.HasText("reported") {
		t.Fatalf("reported meter label missing: %q", tt.Texts())
	}
	noUntracked(t, tt)
}

func TestAgentComposerQueueSteerDrainsAfterCancel(t *testing.T) {
	application, tt := unlockedApp(t)
	addAgentTestServer(t, application)
	var mu sync.Mutex
	chatRequests := 0
	firstStarted := make(chan struct{})
	var once sync.Once
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(data, &body)
		if stream, _ := body["stream"].(bool); !stream {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"choices":[{"message":{"content":""}}]}`)
			return
		}
		mu.Lock()
		chatRequests++
		n := chatRequests
		mu.Unlock()
		if n == 1 {
			once.Do(func() { close(firstStarted) })
			<-r.Context().Done()
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"second reply\"}}]}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer server.Close()
	createAgentTestProvider(t, application, tt, server.URL)
	st := application.agent

	st.draft.Set("first prompt")
	tt.Frame()
	if err := tt.Click("Send"); err != nil {
		t.Fatalf("send first: %v", err)
	}
	select {
	case <-firstStarted:
	case <-time.After(3 * time.Second):
		t.Fatal("first request did not start")
	}
	waitFor(t, tt, func() bool { return st.working.Peek() }, "first working")

	st.draft.Set("queued prompt")
	tt.Frame()
	if err := tt.Click("Queue message"); err != nil {
		t.Fatalf("queue: %v", err)
	}
	tt.Frame()
	if len(st.queue.Peek()) != 1 || st.queue.Peek()[0].Text != "queued prompt" {
		t.Fatalf("queue = %+v", st.queue.Peek())
	}
	if !tt.HasText("Queued") || !tt.HasText("Steer") || !tt.HasText("Remove") {
		t.Fatalf("queue controls missing: %q", tt.Texts())
	}
	// Steering cancels the active turn and starts the queued prompt next.
	if err := tt.Click("Steer"); err != nil {
		t.Fatalf("steer: %v", err)
	}
	waitFor(t, tt, func() bool {
		return !st.working.Peek() && len(st.queue.Peek()) == 0 && tt.HasText("second reply")
	}, "steered turn")
	tt.Frame()
	if !tt.HasText("Interrupted.") || !tt.HasText("second reply") {
		t.Fatalf("steer transcript = %q", tt.Texts())
	}
	mu.Lock()
	count := chatRequests
	mu.Unlock()
	if count != 2 {
		t.Fatalf("chat requests = %d, want 2", count)
	}
	// A queued prompt can be removed before it runs.
	st.working.Set(true)
	tt.Frame()
	st.queue.Set([]*queuedPrompt{{ID: 99, Text: "drop me"}})
	tt.Frame()
	if err := tt.Click("Remove"); err != nil {
		t.Fatalf("remove queued: %v", err)
	}
	tt.Frame()
	if len(st.queue.Peek()) != 0 {
		t.Fatalf("queued prompt not removed: %+v", st.queue.Peek())
	}
	st.working.Set(false)
	noUntracked(t, tt)
}

func TestAgentConversationTitleGeneratedAndSaved(t *testing.T) {
	application, tt := unlockedApp(t)
	addAgentTestServer(t, application)
	var titleMu sync.Mutex
	var titleBodies []map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(data, &body)
		if stream, _ := body["stream"].(bool); !stream {
			titleMu.Lock()
			titleBodies = append(titleBodies, body)
			titleMu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"choices":[{"message":{"content":"Title: **Fix Nginx SSL**"}}]}`)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"answer\"}}]}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer server.Close()
	createAgentTestProvider(t, application, tt, server.URL)
	st := application.agent
	st.draft.Set("fix nginx tls")
	tt.Frame()
	if err := tt.Click("Send"); err != nil {
		t.Fatalf("send: %v", err)
	}
	waitFor(t, tt, func() bool { return tt.HasText("answer") && st.generatedTitle == "Fix Nginx SSL" }, "generated title")
	tt.Frame()
	titleMu.Lock()
	if len(titleBodies) != 1 {
		titleMu.Unlock()
		t.Fatalf("title requests = %d", len(titleBodies))
	}
	body := titleBodies[0]
	titleMu.Unlock()
	if body["stream"] != false || body["max_tokens"] != float64(48) || body["temperature"] != 0.2 {
		t.Fatalf("title request body = %+v", body)
	}
	if _, ok := body["tools"]; ok {
		t.Fatal("title request carried tools")
	}
	// The saved conversation header now carries the generated title.
	if len(st.history.Peek()) == 0 || st.history.Peek()[0].Title != "Fix Nginx SSL" {
		t.Fatalf("history = %+v", st.history.Peek())
	}
	raw, err := os.ReadFile(filepath.Join(agentConversationsDir(application.opts.DataDir), "1.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"title":"Fix Nginx SSL"`) {
		t.Fatalf("conversation header not updated: %q", string(raw))
	}
	noUntracked(t, tt)
}

func TestAgentCommandSavedPasswordGating(t *testing.T) {
	application, _ := unlockedApp(t)
	addAgentTestServer(t, application)
	application.refreshData()
	servers := application.servers.Peek()
	if len(servers) == 0 {
		t.Fatal("missing test server")
	}
	passwordServer := servers[0]
	proposal := &agent.Proposal{
		Kind:      agent.ActionCommand,
		Arguments: map[string]any{"server_id": float64(passwordServer.ID), "command": "sudo true"},
	}
	if got := application.agent.commandSavedPassword(proposal); got != "pw" {
		t.Fatalf("password credential result = %q", got)
	}
	application.setBoolSetting(settings.KeySudoAutofill, false)
	if got := application.agent.commandSavedPassword(proposal); got != "" {
		t.Fatalf("disabled autofill returned %q", got)
	}
	application.setBoolSetting(settings.KeySudoAutofill, true)

	keyCred := model.NewKeyCredential("private-key", "")
	keyServer, err := application.store.CreateServer(application.ctx, model.ServerDraft{
		Name: "keyed", Host: "10.0.0.8", Port: 22, Username: "root",
		Credential: &keyCred, ConnectionType: model.ConnectionSSH,
	})
	if err != nil {
		t.Fatal(err)
	}
	keyProposal := &agent.Proposal{
		Kind:      agent.ActionCommand,
		Arguments: map[string]any{"server_id": float64(keyServer.ID), "command": "sudo true"},
	}
	if got := application.agent.commandSavedPassword(keyProposal); got != "" {
		t.Fatalf("key credential leaked %q", got)
	}
}

func TestAgentConnectionPromptPasswordButtonIsExplicit(t *testing.T) {
	application, tt := unlockedApp(t)
	addAgentTestServer(t, application)
	fake, _ := fakeAgentServer(t, "", "done")
	createAgentTestProvider(t, application, tt, fake.URL)
	st := application.agent

	var sent []string
	stopped := false
	session := agent.NewExecutionSession(func(line string) { sent = append(sent, line) }, func() { stopped = true })
	st.cmdMu.Lock()
	st.cmdSession = session
	st.cmdPassword = "secret-pass"
	st.cmdMu.Unlock()
	card := st.appendToolMessage("Run command:\n", "sudo true")
	card.interactive = true
	card.hasSavedPassword = true
	card.prompting.Set(true)
	card.live.Set(true)
	st.cmdMu.Lock()
	st.cmdCard = card
	st.cmdMu.Unlock()
	st.tickTranscript()
	tt.Frame()
	if len(sent) != 0 {
		t.Fatalf("credentials sent automatically: %v", sent)
	}
	if !tt.HasText("Send saved password") {
		t.Fatalf("explicit password button missing: %q", tt.Texts())
	}
	if err := tt.Click("Send saved password"); err != nil {
		t.Fatalf("click send saved password: %v", err)
	}
	tt.Frame()
	if len(sent) != 1 || sent[0] != "secret-pass" {
		t.Fatalf("sent = %v", sent)
	}
	if tt.HasText("Send saved password") {
		t.Fatalf("password button should hide after sending: %q", tt.Texts())
	}
	// Typed input reaches the live stdin.
	card.input.Set("y")
	tt.Frame()
	if err := tt.Click("Send input"); err != nil {
		t.Fatalf("send input: %v", err)
	}
	tt.Frame()
	if len(sent) != 2 || sent[1] != "y" {
		t.Fatalf("typed input = %v", sent)
	}
	if err := tt.Click("Stop command"); err != nil {
		t.Fatalf("stop command: %v", err)
	}
	tt.Frame()
	if !stopped {
		t.Fatal("Stop command did not terminate the session")
	}
	card.live.Set(false)
	tt.Frame()
}
