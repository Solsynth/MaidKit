package app

import (
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"maidkit/internal/model"
)

func TestServerEditorSharesCredentialJumpHostAndInitialSnippets(t *testing.T) {
	application, tt := unlockedApp(t)
	shared, err := application.store.CreateCredential(application.ctx, "shared-pass", model.NewPasswordCredential("shared-secret"))
	if err != nil {
		t.Fatal(err)
	}
	bastion, err := application.store.CreateServer(application.ctx, model.ServerDraft{
		Name: "bastion", Host: "10.0.0.9", Port: 22, Username: "root",
		CredentialID: &shared.ID, ConnectionType: model.ConnectionSSH,
	})
	if err != nil {
		t.Fatal(err)
	}
	snippet, err := application.store.CreateSnippet(application.ctx, model.Snippet{
		Name: "Boot banner", Script: "echo boot",
	})
	if err != nil {
		t.Fatal(err)
	}
	application.refreshData()
	tt.Frame()

	if err := tt.Click("Session actions"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Add server"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	form := application.serverForm.Peek()
	if form == nil {
		t.Fatal("server form missing")
	}
	form.name.Set("app")
	form.host.Set("10.0.0.2")
	form.username.Set("root")
	form.credentialChoice.Set(fmt.Sprintf("id:%d", shared.ID))
	form.jumpHost.Set(strconv.FormatInt(bastion.ID, 10))
	toggle := form.snippetToggles[snippet.ID]
	if toggle == nil {
		t.Fatal("initial snippet toggle missing")
	}
	toggle.Set(true)
	tt.Frame()
	for _, want := range []string{"Saved credential", "Jump host", "Initial snippets", "Boot banner", "bastion"} {
		if !tt.HasText(want) {
			t.Fatalf("editor missing %q: %q", want, tt.Texts())
		}
	}
	application.saveServerForm()
	tt.Frame()
	servers := application.servers.Peek()
	var app model.Server
	for _, srv := range servers {
		if srv.Name == "app" {
			app = srv
		}
	}
	if app.ID == 0 {
		t.Fatalf("app server not saved: %+v", servers)
	}
	if app.CredentialID == nil || *app.CredentialID != shared.ID {
		t.Fatalf("server did not share credential: %+v", app.CredentialID)
	}
	if app.JumpHostServerID == nil || *app.JumpHostServerID != bastion.ID {
		t.Fatalf("jump host = %v want %d", app.JumpHostServerID, bastion.ID)
	}
	if len(app.InitialSnippets) != 1 || app.InitialSnippets[0] != snippet.ID {
		t.Fatalf("initial snippets = %+v", app.InitialSnippets)
	}
	creds := application.credentials.Peek()
	if len(creds) != 1 {
		t.Fatalf("sharing should not create another credential: %+v", creds)
	}
	got, err := application.store.CredentialForServer(application.ctx, app)
	if err != nil || got.Password == nil || *got.Password != "shared-secret" {
		t.Fatalf("credential = %+v err=%v", got, err)
	}

	// Editing reopens the saved choices; clearing then creating a fresh
	// credential both persist.
	application.openServerEditor(&app)
	tt.Frame()
	edit := application.serverForm.Peek()
	if edit.credentialChoice.Peek() != fmt.Sprintf("id:%d", shared.ID) {
		t.Fatalf("reopened credential choice = %q", edit.credentialChoice.Peek())
	}
	if edit.jumpHost.Peek() != strconv.FormatInt(bastion.ID, 10) {
		t.Fatalf("reopened jump host = %q", edit.jumpHost.Peek())
	}
	if !edit.snippetToggles[snippet.ID].Peek() {
		t.Fatal("reopened snippet toggle should be selected")
	}
	edit.credentialChoice.Set("none")
	application.saveServerForm()
	tt.Frame()
	updated, _ := application.serverByID(app.ID)
	if updated.CredentialID != nil {
		t.Fatalf("credential should be cleared: %v", *updated.CredentialID)
	}
	application.openServerEditor(&updated)
	tt.Frame()
	edit = application.serverForm.Peek()
	edit.credentialChoice.Set("new")
	edit.password.Set("fresh-secret")
	application.saveServerForm()
	tt.Frame()
	updated, _ = application.serverByID(app.ID)
	if updated.CredentialID == nil || *updated.CredentialID == shared.ID {
		t.Fatalf("new credential not linked: %+v", updated.CredentialID)
	}
	fresh, err := application.store.CredentialForServer(application.ctx, updated)
	if err != nil || fresh.Password == nil || *fresh.Password != "fresh-secret" {
		t.Fatalf("fresh credential = %+v err=%v", fresh, err)
	}
	noUntracked(t, tt)
}

func TestServerEditorRejectsJumpHostCycle(t *testing.T) {
	application, tt := unlockedApp(t)
	base, err := application.store.CreateServer(application.ctx, model.ServerDraft{
		Name: "base", Host: "10.0.0.1", Port: 22, Username: "root",
		ConnectionType: model.ConnectionSSH,
	})
	if err != nil {
		t.Fatal(err)
	}
	hop, err := application.store.CreateServer(application.ctx, model.ServerDraft{
		Name: "hop", Host: "10.0.0.2", Port: 22, Username: "root",
		JumpHostID: &base.ID, ConnectionType: model.ConnectionSSH,
	})
	if err != nil {
		t.Fatal(err)
	}
	application.refreshData()
	tt.Frame()
	application.openServerEditor(&base)
	tt.Frame()
	form := application.serverForm.Peek()
	form.jumpHost.Set(strconv.FormatInt(hop.ID, 10))
	tt.Frame()
	if !tt.HasText("hop") {
		t.Fatalf("jump host option missing: %q", tt.Texts())
	}
	application.saveServerForm()
	tt.Frame()
	if !strings.Contains(strings.ToLower(form.formError.Peek()), "loop") {
		t.Fatalf("cycle error missing: %q", form.formError.Peek())
	}
	reloaded, _ := application.serverByID(base.ID)
	if reloaded.JumpHostServerID != nil {
		t.Fatalf("cycle should not be saved: %v", *reloaded.JumpHostServerID)
	}
	noUntracked(t, tt)
}

func TestServerEditorSerialDeviceScan(t *testing.T) {
	previous := serialDeviceLister
	serialDeviceLister = func() ([]string, error) {
		return []string{"/dev/cu.usbmodem1", "/dev/cu.usbserial2"}, nil
	}
	t.Cleanup(func() { serialDeviceLister = previous })

	application, tt := unlockedApp(t)
	if err := tt.Click("Session actions"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Add server"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	form := application.serverForm.Peek()
	if form == nil {
		t.Fatal("server form missing")
	}
	form.connectionType.Set("serial")
	tt.Frame()
	deadline := time.Now().Add(3 * time.Second)
	for {
		tt.Frame()
		if len(form.serialDevices.Peek()) == 2 && !form.serialScanBusy.Peek() {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("serial scan did not finish; devices=%v err=%q", form.serialDevices.Peek(), form.serialScanError.Peek())
		}
		time.Sleep(5 * time.Millisecond)
	}
	if form.serialDevice.Peek() != "/dev/cu.usbmodem1" {
		t.Fatalf("auto-selected device = %q", form.serialDevice.Peek())
	}
	if !tt.HasText("Detected serial devices") || !tt.HasText("/dev/cu.usbserial2") {
		t.Fatalf("detected devices not rendered: %q", tt.Texts())
	}
	// The scan button refreshes an emptied selection.
	form.serialDevices.Set(nil)
	form.serialDevice.Set("")
	tt.Frame()
	if err := tt.Click("Scan serial devices"); err != nil {
		t.Fatal(err)
	}
	deadline = time.Now().Add(3 * time.Second)
	for {
		tt.Frame()
		if len(form.serialDevices.Peek()) == 2 && !form.serialScanBusy.Peek() {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("rescan did not finish; devices=%v", form.serialDevices.Peek())
		}
		time.Sleep(5 * time.Millisecond)
	}
	if form.serialDevice.Peek() != "/dev/cu.usbmodem1" {
		t.Fatalf("rescan auto-select = %q", form.serialDevice.Peek())
	}
	form.name.Set("console")
	tt.Frame()
	application.saveServerForm()
	tt.Frame()
	servers := application.servers.Peek()
	if len(servers) != 1 || servers[0].ConnectionType != model.ConnectionSerial || servers[0].Serial == nil || servers[0].Serial.Device != "/dev/cu.usbmodem1" {
		t.Fatalf("serial server = %+v", servers)
	}
	noUntracked(t, tt)
}
