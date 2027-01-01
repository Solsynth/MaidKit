package importx

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"maidkit/internal/model"
	"maidkit/internal/vault"
)

func TestBackupRoundTrip(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	original := insertPasswordServer(t, s)
	if _, err := s.CreateSnippet(ctx, model.Snippet{
		Name: "disk", Script: "df -h", Tags: []string{"ops"}, Dangerous: true,
	}); err != nil {
		t.Fatal(err)
	}
	svc := &BackupService{Store: s}
	archive, err := svc.ExportArchive(ctx, "backup-pass")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := vault.DecryptPortable(archive, "wrong"); !errors.Is(err, vault.ErrWrongPassphrase) {
		t.Fatalf("wrong passphrase = %v", err)
	}
	fp1, err := svc.ContentFingerprint(ctx)
	if err != nil {
		t.Fatal(err)
	}
	// Import into a fresh vault.
	s2 := newStore(t)
	svc2 := &BackupService{Store: s2}
	if _, err := svc2.ExportArchive(ctx, "backup-pass"); err != nil {
		t.Fatal(err)
	}
	if err := svc2.ImportArchive(ctx, archive, "backup-pass"); err != nil {
		t.Fatal(err)
	}
	servers, err := s2.ListServers(ctx)
	if err != nil || len(servers) != 1 {
		t.Fatalf("servers = %+v, %v", servers, err)
	}
	imported := servers[0]
	if imported.Name != "prod-db" || imported.Port != 2222 || imported.SyncID != original.SyncID {
		t.Fatalf("imported server = %+v", imported)
	}
	if len(imported.Tags) != 2 || imported.Environment["KUBECONFIG"] == "" {
		t.Fatalf("imported JSON columns = %+v", imported)
	}
	cred, err := s2.CredentialForServer(ctx, imported)
	if err != nil || cred.Password == nil || *cred.Password != "hunter2" {
		t.Fatalf("imported credential = %+v, %v", cred, err)
	}
	proxy, err := s2.ProxyForServer(ctx, imported)
	if err != nil || proxy == nil || proxy.Password == nil || *proxy.Password != "proxy-pass" {
		t.Fatalf("imported proxy = %+v, %v", proxy, err)
	}
	snippets, err := s2.ListSnippets(ctx)
	if err != nil || len(snippets) != 1 || snippets[0].Name != "disk" || !snippets[0].Dangerous {
		t.Fatalf("imported snippets = %+v, %v", snippets, err)
	}
	// Fingerprint is stable given identical content.
	fp2, err := svc2.ContentFingerprint(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if fp1 != fp2 {
		t.Fatalf("fingerprints differ: %s vs %s", fp1, fp2)
	}
	// Backup import history was recorded.
	history, _ := s2.ListHistory(ctx, string(model.HistoryImport), 5)
	if len(history) != 1 || history[0].Title != "Imported backup" {
		t.Fatalf("backup history = %+v", history)
	}
}

func TestImportArchiveRejectsWrongPassphraseAndVersion(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	svc := &BackupService{Store: s}
	if err := svc.ImportArchive(ctx, `{"version":1,"salt":"","ciphertext":"","nonce":""}`, "pw"); err == nil {
		t.Fatal("garbage archive should fail")
	}
	payload, _ := json.Marshal(map[string]any{"version": 2, "servers": []any{}})
	archive, err := vault.EncryptPortable(string(payload), "pw")
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.ImportArchive(ctx, archive, "pw"); !errors.Is(err, ErrBadFormat) {
		t.Fatalf("version 2 error = %v", err)
	}
}

func TestCompareAndMergeArchives(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	svc := &BackupService{Store: s}
	base := `{"version":3,"servers":[],"savedCredentials":[],"composeProjectLinks":[],"deploymentProjects":[],"deploymentResources":[],"scriptSnippets":[]}`
	serverA, _ := json.Marshal(map[string]any{
		"id": 1, "syncId": "local-server", "name": "Local", "updatedAt": "2026-08-08T10:00:00Z",
	})
	serverB, _ := json.Marshal(map[string]any{
		"id": 2, "syncId": "remote-server", "name": "Remote", "updatedAt": "2026-08-08T10:01:00Z",
	})
	withServer := func(server json.RawMessage) string {
		var doc map[string]any
		json.Unmarshal([]byte(base), &doc)
		var srv map[string]any
		json.Unmarshal(server, &srv)
		doc["servers"] = []any{srv}
		data, _ := json.Marshal(doc)
		return string(data)
	}
	localArchive, _ := vault.EncryptPortable(withServer(serverA), "pw")
	remoteArchive, _ := vault.EncryptPortable(withServer(serverB), "pw")
	result, err := svc.CompareAndMergeArchives(ctx, localArchive, remoteArchive, "pw")
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != MergeMerged || result.Archive == "" {
		t.Fatalf("merge result = %+v", result)
	}
	merged, err := vault.DecryptPortable(result.Archive, "pw")
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	json.Unmarshal([]byte(merged), &doc)
	if len(doc["servers"].([]any)) != 2 {
		t.Fatalf("merged servers = %v", doc["servers"])
	}
	// Identical archives report identical.
	identical, err := svc.CompareAndMergeArchives(ctx, localArchive, localArchive, "pw")
	if err != nil || identical.Status != MergeIdentical {
		t.Fatalf("identical = %+v, %v", identical, err)
	}
	// Same identity edited on both sides with equal timestamp conflicts.
	editedLeft := strings.Replace(withServer(serverA), "Local", "Local A", 1)
	editedRight := strings.Replace(withServer(serverA), "Local", "Local B", 1)
	leftArchive, _ := vault.EncryptPortable(editedLeft, "pw")
	rightArchive, _ := vault.EncryptPortable(editedRight, "pw")
	conflict, err := svc.CompareAndMergeArchives(ctx, leftArchive, rightArchive, "pw")
	if err != nil || conflict.Status != MergeConflict {
		t.Fatalf("conflict = %+v, %v", conflict, err)
	}
	// Newer side wins.
	newer := strings.Replace(withServer(serverA), "2026-08-08T10:00:00Z", "2026-08-08T11:00:00Z", 1)
	newerArchive, _ := vault.EncryptPortable(newer, "pw")
	olderArchive, _ := vault.EncryptPortable(strings.Replace(withServer(serverA), "Local", "Old", 1), "pw")
	resolved, err := svc.CompareAndMergeArchives(ctx, olderArchive, newerArchive, "pw")
	if err != nil || resolved.Status != MergeMerged {
		t.Fatalf("newer wins = %+v, %v", resolved, err)
	}
	clear, _ := vault.DecryptPortable(resolved.Archive, "pw")
	if !strings.Contains(clear, `"name":"Local"`) {
		t.Fatalf("newer record did not win: %s", clear)
	}
}
