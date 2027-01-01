package app

import (
	"testing"

	"maidkit/internal/model"
)

func TestSnippetsPageCRUD(t *testing.T) {
	application, tt := unlockedApp(t)
	application.openAuxPage("snippets")
	tt.Frame()
	if !tt.HasText("No snippets yet") {
		t.Fatalf("snippets empty state missing: %q", tt.Texts())
	}
	if err := tt.Click("Add snippet"); err != nil {
		t.Fatalf("add snippet: %v", err)
	}
	tt.Frame()
	form := application.snippetForm.Peek()
	if form == nil {
		t.Fatal("snippet form missing")
	}
	form.name.Set("Disk check")
	form.script.Set("df -h")
	form.tags.Set("ops, disk")
	form.dangerous.Set(true)
	tt.Frame()
	if err := tt.Click("Save snippet"); err != nil {
		t.Fatalf("save snippet: %v", err)
	}
	tt.Frame()
	snippets := application.snippets.Peek()
	if len(snippets) != 1 || snippets[0].Name != "Disk check" || snippets[0].Script != "df -h" {
		t.Fatalf("snippets = %+v", snippets)
	}
	if len(snippets[0].Tags) != 2 || snippets[0].Tags[0] != "ops" || !snippets[0].Dangerous {
		t.Fatalf("snippet metadata = %+v", snippets[0])
	}
	if !tt.HasText("Disk check") || !tt.HasText("dangerous") {
		t.Fatalf("snippet not rendered: %q", tt.Texts())
	}
	if err := tt.Click("Edit snippet Disk check"); err != nil {
		t.Fatalf("edit snippet: %v", err)
	}
	tt.Frame()
	form = application.snippetForm.Peek()
	if form == nil || form.name.Peek() != "Disk check" {
		t.Fatalf("edit form = %+v", form)
	}
	form.name.Set("Disk usage")
	tt.Frame()
	if err := tt.Click("Save snippet"); err != nil {
		t.Fatalf("save edited snippet: %v", err)
	}
	tt.Frame()
	if got := application.snippets.Peek(); len(got) != 1 || got[0].Name != "Disk usage" {
		t.Fatalf("snippets after edit = %+v", got)
	}
	if err := tt.Click("Delete snippet Disk usage"); err != nil {
		t.Fatalf("delete snippet: %v", err)
	}
	tt.Frame()
	if err := tt.Click("Delete snippet"); err != nil {
		t.Fatalf("confirm delete snippet: %v", err)
	}
	tt.Frame()
	if len(application.snippets.Peek()) != 0 || !tt.HasText("No snippets yet") {
		t.Fatalf("snippet not deleted: %+v", application.snippets.Peek())
	}
	noUntracked(t, tt)
}

func TestCredentialsPageCRUD(t *testing.T) {
	application, tt := unlockedApp(t)
	application.openAuxPage("credentials")
	tt.Frame()
	if !tt.HasText("No saved credentials") {
		t.Fatalf("credentials empty state missing: %q", tt.Texts())
	}
	if err := tt.Click("Add credential"); err != nil {
		t.Fatalf("add credential: %v", err)
	}
	tt.Frame()
	form := application.credentialForm.Peek()
	if form == nil {
		t.Fatal("credential form missing")
	}
	form.name.Set("prod-root")
	form.password.Set("hunter2")
	tt.Frame()
	if err := tt.Click("Save credential"); err != nil {
		t.Fatalf("save credential: %v", err)
	}
	tt.Frame()
	creds := application.credentials.Peek()
	if len(creds) != 1 || creds[0].Name != "prod-root" || creds[0].Type != model.CredentialPassword {
		t.Fatalf("credentials = %+v", creds)
	}
	if !tt.HasText("prod-root") || !tt.HasText("Password") {
		t.Fatalf("credential row missing: %q", tt.Texts())
	}
	// Editing the name with a blank secret keeps the stored password.
	if err := tt.Click("Edit credential prod-root"); err != nil {
		t.Fatalf("edit credential: %v", err)
	}
	tt.Frame()
	form = application.credentialForm.Peek()
	if form == nil || form.name.Peek() != "prod-root" {
		t.Fatalf("edit form = %+v", form)
	}
	form.name.Set("prod-root-renamed")
	tt.Frame()
	if err := tt.Click("Save credential"); err != nil {
		t.Fatalf("save renamed credential: %v", err)
	}
	tt.Frame()
	creds = application.credentials.Peek()
	if len(creds) != 1 || creds[0].Name != "prod-root-renamed" {
		t.Fatalf("credentials after rename = %+v", creds)
	}
	decrypted, err := application.store.DecryptCredential(application.ctx, creds[0])
	if err != nil || decrypted.Password == nil || *decrypted.Password != "hunter2" {
		t.Fatalf("decrypted = %+v err=%v", decrypted, err)
	}
	// A server using the credential shows the usage count.
	credID := creds[0].ID
	if _, err := application.store.CreateServer(application.ctx, model.ServerDraft{
		Name: "web", Host: "10.0.0.5", Port: 22, Username: "root",
		CredentialID: &credID, ConnectionType: model.ConnectionSSH,
	}); err != nil {
		t.Fatal(err)
	}
	application.refreshData()
	tt.Frame()
	if !tt.HasText("1 server") {
		t.Fatalf("usage count missing: %q", tt.Texts())
	}
	if err := tt.Click("Delete credential prod-root-renamed"); err != nil {
		t.Fatalf("delete credential: %v", err)
	}
	tt.Frame()
	if err := tt.Click("Delete credential"); err != nil {
		t.Fatalf("confirm delete credential: %v", err)
	}
	tt.Frame()
	if len(application.credentials.Peek()) != 0 || !tt.HasText("No saved credentials") {
		t.Fatalf("credential not deleted: %+v", application.credentials.Peek())
	}
	noUntracked(t, tt)
}
