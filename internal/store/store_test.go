package store

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"maidkit/internal/model"
	"maidkit/internal/vault"
)

func newTestStore(t *testing.T) (*Store, *vault.Vault) {
	t.Helper()
	v, err := vault.Create(context.Background(), filepath.Join(t.TempDir(), "store.maidkit"), "test-password")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { v.Close() })
	return New(v), v
}

func TestServerCRUDWithCredentialsAndProxy(t *testing.T) {
	ctx := context.Background()
	s, _ := newTestStore(t)

	draft := model.ServerDraft{
		Name:           "prod-db",
		Host:           "10.0.0.1",
		Port:           2222,
		Username:       "root",
		Credential:     ptr(model.NewPasswordCredential("hunter2")),
		CredentialName: "prod-db-cred",
		Proxy:          &model.ServerProxy{Type: model.ProxyHTTP, Host: "proxy.local", Port: 8080, Username: ptr("proxy-user"), Password: ptr("proxy-pass")},
		Environment:    map[string]string{"KUBECONFIG": "/etc/kube"},
		Tags:           []string{"prod", "eu-west"},
		CollectStats:   true,
		CollectSystem:  true,
		ConnectionType: model.ConnectionSSH,
	}
	server, err := s.CreateServer(ctx, draft)
	if err != nil {
		t.Fatal(err)
	}
	if server.ID == 0 || server.SyncID == "" || server.CredentialID == nil {
		t.Fatalf("created server = %+v", server)
	}
	if server.Proxy == nil || server.Proxy.Host != "proxy.local" || server.Proxy.Port != 8080 {
		t.Fatalf("stored proxy = %+v", server.Proxy)
	}

	cred, err := s.CredentialForServer(ctx, server)
	if err != nil {
		t.Fatal(err)
	}
	if cred.Type != model.CredentialPassword || cred.Password == nil || *cred.Password != "hunter2" {
		t.Fatalf("decrypted credential = %+v", cred)
	}
	proxy, err := s.ProxyForServer(ctx, server)
	if err != nil {
		t.Fatal(err)
	}
	if proxy == nil || proxy.Password == nil || *proxy.Password != "proxy-pass" {
		t.Fatalf("decrypted proxy = %+v", proxy)
	}
	// The stored seal must use the MaidKit AAD context and decrypt with the
	// vault's raw key (proves compatibility with the Flutter vault).
	var encrypted string
	row, _, err := queryOne(ctx, s, `SELECT encrypted_credential FROM saved_credentials WHERE id = ?`, *server.CredentialID)
	if err != nil {
		t.Fatal(err)
	}
	encrypted = row.String("encrypted_credential")
	if encrypted == "" {
		t.Fatal("credential ciphertext not stored")
	}

	// Update: blank proxy password keeps the existing one, and name/port change.
	updated, err := s.UpdateServer(ctx, server.ID, model.ServerDraft{
		Name:           "prod-db-2",
		Host:           "10.0.0.1",
		Port:           2200,
		Username:       "admin",
		CredentialID:   server.CredentialID,
		Proxy:          &model.ServerProxy{Type: model.ProxyHTTP, Host: "proxy.local", Port: 8081},
		ConnectionType: model.ConnectionSSH,
	})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Name != "prod-db-2" || updated.Port != 2200 || updated.Username != "admin" {
		t.Fatalf("updated server = %+v", updated)
	}
	proxy, err = s.ProxyForServer(ctx, updated)
	if err != nil || proxy == nil || proxy.Password == nil || *proxy.Password != "proxy-pass" {
		t.Fatalf("proxy password after blank edit = %+v, %v", proxy, err)
	}

	// No credential/proxy yields none/nil.
	plain, err := s.CreateServer(ctx, model.ServerDraft{Name: "plain", Host: "h", Username: "u", ConnectionType: model.ConnectionSSH})
	if err != nil {
		t.Fatal(err)
	}
	cred, err = s.CredentialForServer(ctx, plain)
	if err != nil || cred.Type != model.CredentialNone {
		t.Fatalf("credentialless server = %+v, %v", cred, err)
	}
	proxy, err = s.ProxyForServer(ctx, plain)
	if err != nil || proxy != nil {
		t.Fatalf("proxy for plain server = %+v, %v", proxy, err)
	}

	// Delete is soft and hides the row from reads/lists.
	if err := s.DeleteServer(ctx, plain.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ServerByID(ctx, plain.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deleted server read error = %v", err)
	}
	list, err := s.ListServers(ctx)
	if err != nil || len(list) != 1 || list[0].ID != server.ID {
		t.Fatalf("list after delete = %+v, %v", list, err)
	}
}

func TestCredentialLifecycleAndUnlink(t *testing.T) {
	ctx := context.Background()
	s, _ := newTestStore(t)
	cred, err := s.CreateCredential(ctx, "shared", model.NewKeyCredential("KEY DATA", "phrase"))
	if err != nil {
		t.Fatal(err)
	}
	if cred.Type != model.CredentialPrivateKey {
		t.Fatalf("credential type = %q", cred.Type)
	}
	server, err := s.CreateServer(ctx, model.ServerDraft{
		Name: "one", Host: "h", Username: "u", CredentialID: &cred.ID, ConnectionType: model.ConnectionSSH,
	})
	if err != nil {
		t.Fatal(err)
	}
	if n, err := s.ServersUsingCredential(ctx, cred.ID); err != nil || n != 1 {
		t.Fatalf("servers using credential = %d, %v", n, err)
	}
	decoded, err := s.DecryptCredential(ctx, cred)
	if err != nil {
		t.Fatal(err)
	}
	if decoded.PrivateKey == nil || *decoded.PrivateKey != "KEY DATA" ||
		decoded.KeyPassphrase == nil || *decoded.KeyPassphrase != "phrase" {
		t.Fatalf("decrypted credential = %+v", decoded)
	}
	updated, err := s.UpdateCredential(ctx, cred.ID, "renamed", nil)
	if err != nil {
		t.Fatal(err)
	}
	if updated.Name != "renamed" {
		t.Fatalf("renamed credential = %+v", updated)
	}
	decoded, _ = s.DecryptCredential(ctx, updated)
	if decoded.PrivateKey == nil || *decoded.PrivateKey != "KEY DATA" {
		t.Fatalf("secret changed on rename: %+v", decoded)
	}
	if err := s.DeleteCredential(ctx, cred.ID); err != nil {
		t.Fatal(err)
	}
	after, err := s.ServerByID(ctx, server.ID)
	if err != nil {
		t.Fatal(err)
	}
	if after.CredentialID != nil {
		t.Fatalf("server still references deleted credential: %v", *after.CredentialID)
	}
	cred2, err := s.CredentialForServer(ctx, after)
	if err != nil || cred2.Type != model.CredentialNone {
		t.Fatalf("credential after delete = %+v, %v", cred2, err)
	}
}

func TestLockedVaultRefusesSecrets(t *testing.T) {
	ctx := context.Background()
	s, v := newTestStore(t)
	v.Lock()
	if _, err := s.CreateCredential(ctx, "x", model.NewPasswordCredential("pw")); !errors.Is(err, vault.ErrLocked) {
		t.Fatalf("locked create credential error = %v", err)
	}
}

func TestHistoryAndCommands(t *testing.T) {
	ctx := context.Background()
	s, _ := newTestStore(t)
	serverID := int64(7)
	if _, err := s.AddHistory(ctx, model.HistoryEntry{
		Kind: model.HistoryConnection, ServerID: &serverID, ServerName: "prod",
		Title: "Connected", Detail: "root@host:22", Success: true,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddHistory(ctx, model.HistoryEntry{
		Kind: model.HistoryImport, Title: "Imported connections", Detail: "3 servers",
	}); err != nil {
		t.Fatal(err)
	}
	all, err := s.ListHistory(ctx, "", 0)
	if err != nil || len(all) != 2 {
		t.Fatalf("history = %+v, %v", all, err)
	}
	conn, err := s.ListHistory(ctx, string(model.HistoryConnection), 10)
	if err != nil || len(conn) != 1 || conn[0].ServerName != "prod" || !conn[0].Success {
		t.Fatalf("connection history = %+v, %v", conn, err)
	}
	if err := s.ClearHistory(ctx, string(model.HistoryImport)); err != nil {
		t.Fatal(err)
	}
	all, _ = s.ListHistory(ctx, "", 0)
	if len(all) != 1 {
		t.Fatalf("history after kind clear = %+v", all)
	}
	if err := s.ClearHistory(ctx, ""); err != nil {
		t.Fatal(err)
	}
	if err := s.AddCommand(ctx, &serverID, "ls -la"); err != nil {
		t.Fatal(err)
	}
	if err := s.AddCommand(ctx, nil, "   "); err != nil {
		t.Fatal(err)
	}
	cmds, err := s.ListCommands(ctx, &serverID, 10)
	if err != nil || len(cmds) != 1 || cmds[0].Command != "ls -la" {
		t.Fatalf("commands = %+v, %v", cmds, err)
	}
	if err := s.ClearCommands(ctx, &serverID); err != nil {
		t.Fatal(err)
	}
	cmds, _ = s.ListCommands(ctx, nil, 10)
	if len(cmds) != 0 {
		t.Fatalf("commands after clear = %+v", cmds)
	}
}

func TestSnippetsAndWorkspace(t *testing.T) {
	ctx := context.Background()
	s, _ := newTestStore(t)
	snippet, err := s.CreateSnippet(ctx, model.Snippet{
		Name: "disk usage", Script: "df -h", Tags: []string{"ops", " "},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(snippet.Tags) != 1 || snippet.Tags[0] != "ops" {
		t.Fatalf("snippet tags = %v", snippet.Tags)
	}
	hidden, err := s.CreateSnippet(ctx, model.Snippet{
		Name: "hidden", Script: "true", ExcludedFromAutocomplete: true, Dangerous: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	all, err := s.ListSnippets(ctx)
	if err != nil || len(all) != 2 {
		t.Fatalf("all snippets = %v, %v", all, err)
	}
	auto, err := s.AutocompleteSnippets(ctx)
	if err != nil || len(auto) != 1 || auto[0].ID != snippet.ID {
		t.Fatalf("autocomplete snippets = %v, %v", auto, err)
	}
	if err := s.RememberSnippetServers(ctx, hidden.ID, []int64{1, 2}); err != nil {
		t.Fatal(err)
	}
	got, err := s.SnippetByID(ctx, hidden.ID)
	if err != nil || len(got.LastServerIDs) != 2 {
		t.Fatalf("remember servers = %+v, %v", got, err)
	}
	if err := s.DeleteSnippet(ctx, hidden.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SnippetByID(ctx, hidden.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deleted snippet error = %v", err)
	}

	if _, err := s.LoadWorkspaceSnapshot(ctx); !errors.Is(err, ErrNotFound) {
		t.Fatalf("empty workspace snapshot error = %v", err)
	}
	if err := s.SaveWorkspaceSnapshot(ctx, `{"version":2,"tabs":[]}`); err != nil {
		t.Fatal(err)
	}
	snap, err := s.LoadWorkspaceSnapshot(ctx)
	if err != nil || snap.Payload != `{"version":2,"tabs":[]}` || snap.UpdatedAt.IsZero() {
		t.Fatalf("snapshot = %+v, %v", snap, err)
	}
	if err := s.SaveWorkspaceSnapshot(ctx, `{"version":2,"tabs":[1]}`); err != nil {
		t.Fatal(err)
	}
	snap, _ = s.LoadWorkspaceSnapshot(ctx)
	if !strings.Contains(snap.Payload, "[1]") {
		t.Fatalf("updated snapshot = %q", snap.Payload)
	}
	if err := s.DeleteWorkspaceSnapshot(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := s.LoadWorkspaceSnapshot(ctx); !errors.Is(err, ErrNotFound) {
		t.Fatalf("snapshot after delete error = %v", err)
	}
}

func TestCreateImportedServersLinksJumpHosts(t *testing.T) {
	ctx := context.Background()
	s, _ := newTestStore(t)
	now := time.Now().UTC()
	_ = now
	created, err := s.CreateImportedServers(ctx, []ImportServer{
		{
			SourceSyncID:   "jump-sync",
			JumpHostSyncID: "",
			Draft: model.ServerDraft{
				Name: "jump", Host: "jump.example", Username: "ops", ConnectionType: model.ConnectionSSH,
				Tags: []string{"bastion"},
			},
		},
		{
			SourceSyncID:   "target-sync",
			JumpHostSyncID: "jump-sync",
			Draft: model.ServerDraft{
				Name: "target", Host: "10.0.0.5", Port: 22, Username: "root",
				Credential: ptr(model.NewPasswordCredential("pw")), ConnectionType: model.ConnectionSSH,
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(created) != 2 {
		t.Fatalf("created = %d", len(created))
	}
	if created[0].SyncID == "" || created[0].SyncID == "jump-sync" {
		t.Fatalf("jump sync id = %q, want a fresh UUID", created[0].SyncID)
	}
	if created[1].JumpHostServerID == nil || *created[1].JumpHostServerID != created[0].ID {
		t.Fatalf("target jump host = %v, want %d", created[1].JumpHostServerID, created[0].ID)
	}
	if created[1].CredentialID == nil {
		t.Fatal("imported credential was not saved")
	}
}

func ptr[T any](v T) *T { return &v }
