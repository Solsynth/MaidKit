package importx

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"maidkit/internal/model"
	"maidkit/internal/store"
	"maidkit/internal/vault"
)

func newStore(t *testing.T) *store.Store {
	t.Helper()
	v, err := vault.Create(context.Background(), filepath.Join(t.TempDir(), "test.maidkit"), "vault-password")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { v.Close() })
	return store.New(v)
}

func ptr[T any](v T) *T { return &v }

func insertPasswordServer(t *testing.T, s *store.Store) model.Server {
	t.Helper()
	cred := model.NewPasswordCredential("hunter2")
	server, err := s.CreateServer(context.Background(), model.ServerDraft{
		Name:           "prod-db",
		Host:           "10.0.0.1",
		Port:           2222,
		Username:       "root",
		Credential:     &cred,
		CredentialName: "prod-db-cred",
		Proxy: &model.ServerProxy{
			Type: model.ProxyHTTP, Host: "proxy.local", Port: 8080,
			Username: ptr("proxy-user"), Password: ptr("proxy-pass"),
		},
		Environment:    map[string]string{"KUBECONFIG": "/etc/kubernetes/admin.conf"},
		Tags:           []string{"prod", "eu-west"},
		ConnectionType: model.ConnectionSSH,
		CollectStats:   true,
		CollectSystem:  true,
	})
	if err != nil {
		t.Fatal(err)
	}
	return server
}

func TestExportRedactedJSONAndCSV(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	insertPasswordServer(t, s)
	exp := &Exporter{Store: s}

	content, err := exp.ExportJSON(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(content), &doc); err != nil {
		t.Fatal(err)
	}
	if doc["format"] != FormatName || doc["version"] != float64(1) {
		t.Fatalf("header = %v / %v", doc["format"], doc["version"])
	}
	if doc["secrets"] != nil {
		t.Fatal("redacted export must not contain secrets")
	}
	servers := doc["servers"].([]any)
	server := servers[0].(map[string]any)
	if server["name"] != "prod-db" || server["port"] != float64(2222) || server["authType"] != "password" {
		t.Fatalf("server record = %v", server)
	}
	if _, exists := server["credential"]; exists {
		t.Fatal("redacted record must not include credential")
	}
	if _, exists := server["environment"]; exists {
		t.Fatal("redacted record must not include environment")
	}
	proxy := server["proxy"].(map[string]any)
	if proxy["host"] != "proxy.local" || proxy["port"] != float64(8080) {
		t.Fatalf("proxy record = %v", proxy)
	}
	if _, exists := proxy["password"]; exists {
		t.Fatal("proxy password leaked into redacted export")
	}
	creds := doc["savedCredentials"].([]any)
	if len(creds) != 1 || creds[0].(map[string]any)["name"] != "prod-db-cred" {
		t.Fatalf("savedCredentials = %v", creds)
	}
	// Redacted JSON imports back credential-less.
	svc := &Service{Store: s}
	candidates, err := svc.PreviewJSON(ctx, content, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(candidates) != 1 || !candidates[0].IsDuplicate() {
		t.Fatalf("candidates = %+v", candidates)
	}
	conn := candidates[0].Connection
	if conn.Credential != nil || conn.Proxy == nil || conn.Proxy.Password != nil || len(conn.Environment) != 0 {
		t.Fatalf("redacted import = %+v", conn)
	}

	csvText, err := exp.ExportCSV(ctx)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(csvText), "\n")
	if len(lines) != 2 {
		t.Fatalf("CSV = %q", csvText)
	}
	if lines[0] != "name,host,port,username,authType,tags,connectionType" {
		t.Fatalf("CSV header = %q", lines[0])
	}
	if lines[1] != "prod-db,10.0.0.1,2222,root,password,\"prod,eu-west\",ssh" {
		t.Fatalf("CSV row = %q", lines[1])
	}
	csvCandidates, err := svc.PreviewCSV(ctx, csvText)
	if err != nil {
		t.Fatal(err)
	}
	if len(csvCandidates) != 1 || !csvCandidates[0].IsDuplicate() ||
		len(csvCandidates[0].Connection.Tags) != 2 {
		t.Fatalf("CSV candidates = %+v", csvCandidates)
	}
}

func TestProtectedJSONRoundTrip(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	original := insertPasswordServer(t, s)
	keyCred := model.NewKeyCredential("-----BEGIN OPENSSH PRIVATE KEY-----\nabc\n", "key-pass")
	keyServer, err := s.CreateServer(ctx, model.ServerDraft{
		Name: "git-deploy", Host: "git.internal", Username: "deploy",
		Credential: &keyCred, CredentialName: "git-deploy", ConnectionType: model.ConnectionSSH,
	})
	if err != nil {
		t.Fatal(err)
	}
	agentKey := "AAAA"
	agentCred := model.AgentCredential(agentKey, "yubikey")
	agentServer, err := s.CreateServer(ctx, model.ServerDraft{
		Name: "hardware-login", Host: "hw.internal", Username: "deploy",
		Credential: &agentCred, CredentialName: "hardware-login", ConnectionType: model.ConnectionSSH,
	})
	if err != nil {
		t.Fatal(err)
	}
	_ = keyServer
	_ = agentServer

	exp := &Exporter{Store: s}
	export, err := exp.ExportJSON(ctx, ptr("export-pass"))
	if err != nil {
		t.Fatal(err)
	}
	svc := &Service{Store: s}
	if _, err := svc.PreviewJSON(ctx, export, nil); !errors.Is(err, ErrSecretsLocked) {
		t.Fatalf("missing passphrase error = %v", err)
	}
	if _, err := svc.PreviewJSON(ctx, export, ptr("wrong")); !errors.Is(err, ErrSecretsPassphrase) {
		t.Fatalf("wrong passphrase error = %v", err)
	}
	candidates, err := svc.PreviewJSON(ctx, export, ptr("export-pass"))
	if err != nil {
		t.Fatal(err)
	}
	if len(candidates) != 3 {
		t.Fatalf("candidates = %d", len(candidates))
	}
	first := candidates[0].Connection
	if first.Credential == nil || first.Credential.Password == nil || *first.Credential.Password != "hunter2" {
		t.Fatalf("first credential = %+v", first.Credential)
	}
	if first.Proxy == nil || first.Proxy.Password == nil || *first.Proxy.Password != "proxy-pass" {
		t.Fatalf("first proxy = %+v", first.Proxy)
	}
	if first.Environment["KUBECONFIG"] != "/etc/kubernetes/admin.conf" {
		t.Fatalf("environment = %v", first.Environment)
	}
	second := candidates[1].Connection.Credential
	if second == nil || second.Type != model.CredentialPrivateKey || second.KeyPassphrase == nil || *second.KeyPassphrase != "key-pass" {
		t.Fatalf("private key credential = %+v", second)
	}
	third := candidates[2].Connection.Credential
	if third == nil || third.Type != model.CredentialAgent || third.AgentPublicKey == nil || *third.AgentPublicKey != agentKey || third.AgentComment == nil || *third.AgentComment != "yubikey" {
		t.Fatalf("agent credential = %+v", third)
	}

	created, err := svc.Import(ctx, candidates)
	if err != nil {
		t.Fatal(err)
	}
	if created != 3 {
		t.Fatalf("created = %d", created)
	}
	servers, err := s.ListServers(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(servers) != 6 {
		t.Fatalf("server count = %d", len(servers))
	}
	var imported model.Server
	for _, srv := range servers {
		if srv.ID != original.ID && srv.Name == "prod-db" {
			imported = srv
		}
	}
	if imported.ID == 0 {
		t.Fatal("imported server not found")
	}
	if len(imported.Tags) != 2 || imported.Environment["KUBECONFIG"] == "" {
		t.Fatalf("imported server = %+v", imported)
	}
	cred, err := s.CredentialForServer(ctx, imported)
	if err != nil || cred.Password == nil || *cred.Password != "hunter2" {
		t.Fatalf("imported credential = %+v, %v", cred, err)
	}
	proxy, err := s.ProxyForServer(ctx, imported)
	if err != nil || proxy == nil || proxy.Password == nil || *proxy.Password != "proxy-pass" {
		t.Fatalf("imported proxy = %+v, %v", proxy, err)
	}
	// Import history recorded in both stores.
	history, err := s.ListHistory(ctx, string(model.HistoryImport), 10)
	if err != nil || len(history) != 1 || history[0].Success != true {
		t.Fatalf("import history = %+v, %v", history, err)
	}
	imports, err := s.Vault().ImportHistory(ctx)
	if err != nil || len(imports) != 1 || imports[0].ImportedServers != 3 {
		t.Fatalf("vault import history = %+v, %v", imports, err)
	}
}

func TestCSVTagEscapingAndParsing(t *testing.T) {
	rows, err := parseCSV("name,host,port,username,authType,tags,connectionType\n" +
		"box,10.0.0.2,22,root,pw,\"ops\\,prod,eu\\\\west\",ssh\n")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("rows = %d", len(rows))
	}
	tags := splitTags(rows[1][5])
	if len(tags) != 2 || tags[0] != "ops,prod" || tags[1] != `eu\west` {
		t.Fatalf("split tags = %#v", tags)
	}
	// Round-trip through the exporter's escaping.
	joined := escapeTag(tags[0]) + "," + escapeTag(tags[1])
	if got := splitTags(joined); got[0] != tags[0] || got[1] != tags[1] {
		t.Fatalf("round-tripped tags = %#v", got)
	}
	if _, err := parseCSV("a,b\n\"unterminated"); err == nil {
		t.Fatal("unterminated quote should fail")
	}
}

const (
	finalShellNewVector1 = "AQIDBAUGBwhnHHgRpf4t0w=="                     // hunter2
	finalShellNewVector2 = "/iyBAHr/EZvIZqMetqEnN4vUnHn+RBGk"             // P@ss wörd!9
	finalShellClassic1   = "kmqLQBYj0vs="                                 // hunter2
	finalShellClassic2   = "k83h1BscUyg/DxUW2cxV6PTkBVAIcbSZJXQ/3chSK2U=" // correct horse battery staple
)

func TestFinalShellAdapterVectors(t *testing.T) {
	cases := []struct {
		name, encoded, want string
	}{
		{"new1", finalShellNewVector1, "hunter2"},
		{"new2", finalShellNewVector2, "P@ss wörd!9"},
		{"classic1", finalShellClassic1, "hunter2"},
		{"classic2", finalShellClassic2, "correct horse battery staple"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			content, _ := json.Marshal(map[string]any{
				"id": "1", "name": "prod", "host": "10.0.0.1", "port": 22,
				"user_name": "root", "authMode": "password", "password": tc.encoded,
			})
			fs0 := FinalShellAdapter{}
			connections := fs0.Parse(string(content), "")
			if len(connections) != 1 || connections[0].Credential == nil ||
				connections[0].Credential.Password == nil {
				t.Fatalf("connections = %+v", connections)
			}
			if got := *connections[0].Credential.Password; got != tc.want {
				t.Fatalf("password = %q, want %q", got, tc.want)
			}
		})
	}
	// Map-shaped password and plaintext fallback.
	mapJSON := `{"host":"10.0.0.2","port":22,"password":{"encode":"des","secret":"` + finalShellClassic1 + `"}}`
	fs := FinalShellAdapter{}
	if got := *fs.Parse(mapJSON, "")[0].Credential.Password; got != "hunter2" {
		t.Fatalf("map-shaped password = %q", got)
	}
	plainJSON := `{"host":"10.0.0.2","port":22,"user_name":"u","password":"s3cret plain"}`
	if got := *fs.Parse(plainJSON, "")[0].Credential.Password; got != "s3cret plain" {
		t.Fatalf("plaintext password = %q", got)
	}
	// Private key file reading.
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "id_rsa"), []byte("KEY-CONTENT\n"), 0o600)
	keyJSON, _ := json.Marshal(map[string]any{
		"host": "h", "authMode": "privateKey", "privateKey": "id_rsa", "passphrase": "key-pass",
	})
	conn := fs.Parse(string(keyJSON), dir)[0]
	if conn.Credential == nil || conn.Credential.Type != model.CredentialPrivateKey ||
		conn.Credential.PrivateKey == nil || !strings.Contains(*conn.Credential.PrivateKey, "KEY-CONTENT") ||
		conn.Credential.KeyPassphrase == nil || *conn.Credential.KeyPassphrase != "key-pass" {
		t.Fatalf("key credential = %+v", conn.Credential)
	}
	missing := fs.Parse(`{"host":"h","authMode":"privateKey","privateKey":"missing"}`, dir)[0]
	if missing.Credential != nil {
		t.Fatalf("missing key yielded credential: %+v", missing.Credential)
	}
}

func TestOpenSSHConfigAdapter(t *testing.T) {
	dir := t.TempDir()
	keys := filepath.Join(dir, "keys")
	os.MkdirAll(keys, 0o700)
	os.WriteFile(filepath.Join(keys, "prod_key"), []byte("PROD-KEY\n"), 0o600)
	config := `# comment
Host jump
  HostName jump.internal
  User alice
  Port 2222
  IdentityFile ~/.ssh/jump_key

Host prod prod2
  HostName 10.0.0.5
  User root
  IdentityFile keys/prod_key

Host *.example.com
  HostName 10.0.0.9
`
	oa := OpenSSHConfigAdapter{}
	connections := oa.Parse(config, dir)
	if len(connections) != 2 {
		t.Fatalf("connections = %+v", connections)
	}
	jump := connections[0]
	if jump.Name != "jump" || jump.Host != "jump.internal" || jump.Port != 2222 ||
		jump.Username != "alice" || jump.Credential != nil {
		t.Fatalf("jump = %+v", jump)
	}
	prod := connections[1]
	if prod.Name != "prod" || prod.Host != "10.0.0.5" || prod.Port != 22 ||
		prod.Credential == nil || !strings.Contains(*prod.Credential.PrivateKey, "PROD-KEY") {
		t.Fatalf("prod = %+v", prod)
	}

	// Wildcard defaults and tokenized identity paths.
	dir2 := t.TempDir()
	keyDir := filepath.Join(dir2, "keys")
	os.MkdirAll(keyDir, 0o700)
	os.WriteFile(filepath.Join(keyDir, "prod_key"), []byte("DEFAULT-KEY\n"), 0o600)
	defaults := "Host *\n  IdentityFile keys/%h_key\n\nHost prod\n  HostName prod.internal\n  User deploy\n"
	conns := oa.Parse(defaults, dir2)
	if len(conns) != 1 || conns[0].Host != "prod.internal" || conns[0].Username != "deploy" ||
		conns[0].Credential == nil || !strings.Contains(*conns[0].Credential.PrivateKey, "DEFAULT-KEY") {
		t.Fatalf("defaults = %+v", conns)
	}

	// Include directive.
	dir3 := t.TempDir()
	incDir := filepath.Join(dir3, "config.d")
	os.MkdirAll(incDir, 0o700)
	os.WriteFile(filepath.Join(incDir, "work"), []byte("Host work\n  HostName work.internal\n  User builder\n"), 0o600)
	included := oa.Parse("Include config.d/*\nHost *\n  ServerAliveInterval 30\n", dir3)
	if len(included) != 1 || included[0].Name != "work" || included[0].Host != "work.internal" {
		t.Fatalf("included = %+v", included)
	}
	fallback := oa.Parse("Host mybox\n  User admin\n", "")
	if len(fallback) != 1 || fallback[0].Host != "mybox" || fallback[0].Username != "admin" {
		t.Fatalf("fallback = %+v", fallback)
	}
}

func TestOtherAdapters(t *testing.T) {
	xshell := "[CONNECTION]\nHost=192.168.1.2\nPort=2222\n\n[USER_AUTHENTICATION]\nAuthentication=Password\nUserName=root\nPassword=encrypted-blob\n"
	xa := XShellAdapter{}
	conns := xa.Parse(xshell, "")
	if len(conns) != 1 || conns[0].Host != "192.168.1.2" || conns[0].Port != 2222 ||
		conns[0].Username != "root" || conns[0].Credential != nil {
		t.Fatalf("xshell = %+v", conns)
	}
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "id_ed25519"), []byte("ED25519-KEY\n"), 0o600)
	xshellKey := "[CONNECTION]\nHost=git.internal\nPort=22\n[USER_AUTHENTICATION]\nAuthentication=PublicKey\nUserName=deploy\nKeyFilePath=id_ed25519\n"
	conn := xa.Parse(xshellKey, dir)[0]
	if conn.Credential == nil || !strings.Contains(*conn.Credential.PrivateKey, "ED25519-KEY") {
		t.Fatalf("xshell key = %+v", conn.Credential)
	}

	secureCRT := "[Sessions\\db]\nS:\"Hostname\"=db.internal\nD:\"Port\"=00001606\nS:\"Username\"=admin\nS:\"PublicKeyFile\"=\n"
	sca := SecureCRTAdapter{}
	sc := sca.Parse(secureCRT, "")
	if len(sc) != 1 || sc[0].Host != "db.internal" || sc[0].Port != 0x1606 || sc[0].Username != "admin" {
		t.Fatalf("securecrt = %+v", sc)
	}

	moba := `[Bookmarks]
SubRep=
ImgNum=42
Deck=#109#0%192.168.137.40%22%deck%%0%0%%%%%0%0%0%%%-1%0%0%0%%1080%%0%0%1%#MobaFont%10%0%0%-1%15%236,236,236%30,30,30%180,180,192%0%-1%0%%xterm%-1%0%_Std_Colors_0_%80%24%0%1%-1%<none>%%0%0%-1%-1#0# #-1
[Bookmarks_1]
SubRep=Lab
ImgNum=41
Raspi=#109#0%raspi.local%22%pi%%-1%-1%%%%%0%0%0%%%-1%0%0%0%%1080%%0%0%1%#MobaFont%10%0%0%-1%15%236,236,236%30,30,30%180,180,192%0%-1%0%%xterm%-1%0%_Std_Colors_0_%80%24%0%1%-1%<none>%%0%0%-1%-1#0# #-1
RdpBox=#91#4%10.0.0.9%3389%%0%0%0%-1%0%0%0%0%0%0%0%0%0%0%0%0%0%0%0%0%0%0%0%0%0%0%0%0%0%0%0%0%0%0%0%0#MobaFont%10%0%0%-1%15%236,236,236%30,30,30%180,180,192%0%-1%0%%xterm%-1%0%_Std_Colors_0_%80%24%0%1%-1%<none>%%0%0%-1%-1#0# #-1
`
	ma := MobaXtermAdapter{}
	mx := ma.Parse(moba, "")
	if len(mx) != 2 {
		t.Fatalf("mobaxterm = %+v", mx)
	}
	if mx[0].Name != "Deck" || mx[0].Host != "192.168.137.40" || mx[0].Port != 22 ||
		mx[0].Username != "deck" || len(mx[0].Tags) != 0 {
		t.Fatalf("deck = %+v", mx[0])
	}
	if mx[1].Name != "Raspi" || mx[1].Host != "raspi.local" || mx[1].Username != "pi" ||
		len(mx[1].Tags) != 1 || mx[1].Tags[0] != "Lab" {
		t.Fatalf("raspi = %+v", mx[1])
	}

	putty := `Windows Registry Editor Version 5.00

[HKEY_CURRENT_USER\Software\SimonTatham\PuTTY\Sessions\web]
"HostName"="10.0.0.7:2222"
"UserName"="deploy"
"PortNumber"=dword:000008ae
"PublicKeyFile"=""
`
	pa := PuTTYAdapter{}
	pk := pa.Parse(putty, "")
	if len(pk) != 1 || pk[0].Name != "web" || pk[0].Host != "10.0.0.7" ||
		pk[0].Port != 2222 || pk[0].Username != "deploy" || pk[0].Credential != nil {
		t.Fatalf("putty = %+v", pk)
	}
	nested := pa.Parse("[HKEY_CURRENT_USER\\Software\\SimonTatham\\PuTTY\\Sessions\\cloud\\prod]\n\"HostName\"=\"10.0.0.8\"\n\"UserName\"=\"root\"\n", "")
	if len(nested) != 1 || nested[0].Name != "prod" || nested[0].Host != "10.0.0.8" {
		t.Fatalf("putty nested = %+v", nested)
	}
}

func TestDetectionAndRouting(t *testing.T) {
	checks := map[string]string{
		`{"host":"10.0.0.1","port":22,"password":"` + finalShellClassic1 + `"}`: "FinalShell",
		"Host web\n  HostName 10.0.0.1\n":                                       "OpenSSH config",
		"[CONNECTION]\nHost=10.0.0.1\n":                                         "XShell",
		"[Sessions\\x]\nS:\"Hostname\"=10.0.0.1\n":                              "SecureCRT",
		"[Bookmarks]\nSubRep=\n":                                                "MobaXterm",
		"[HKEY_CURRENT_USER\\Software\\SimonTatham\\PuTTY\\Sessions\\x]":        "PuTTY",
	}
	for content, want := range checks {
		adapter := DetectThirdPartyAdapter(content)
		if adapter == nil || adapter.Name() != want {
			t.Fatalf("detect %q = %v, want %s", content, adapter, want)
		}
	}
	if adapter := DetectThirdPartyAdapter("random text"); adapter != nil {
		t.Fatalf("random text detected as %s", adapter.Name())
	}
	if adapter := DetectThirdPartyAdapter("Include ~/.ssh/config.d/*\nHost *\n  IdentityFile ~/.ssh/id_ed25519\n"); adapter == nil || adapter.Name() != "OpenSSH config" {
		t.Fatalf("include config detected as %v", adapter)
	}

	ctx := context.Background()
	s := newStore(t)
	svc := &Service{Store: s}
	candidates, err := svc.PreviewAny(ctx, "Host web\n  HostName 10.0.0.1\n  User root\n", "", nil)
	if err != nil || len(candidates) != 1 || candidates[0].Connection.Source != "OpenSSH config" {
		t.Fatalf("previewAny = %+v, %v", candidates, err)
	}
	if _, err := svc.PreviewAny(ctx, "this is not a connection file", "", nil); !errors.Is(err, ErrUnrecognized) {
		t.Fatalf("unknown content error = %v", err)
	}
	// End-to-end FinalShell import decrypts the credential.
	candidates, err = svc.PreviewThirdParty(ctx, `{"name":"prod","host":"10.0.0.1","port":22,"user_name":"root","authMode":"password","password":"`+finalShellNewVector1+`"}`, "")
	if err != nil {
		t.Fatal(err)
	}
	if created, err := svc.Import(ctx, candidates); err != nil || created != 1 {
		t.Fatalf("import = %d, %v", created, err)
	}
	servers, _ := s.ListServers(ctx)
	if len(servers) != 1 {
		t.Fatalf("servers = %+v", servers)
	}
	cred, err := s.CredentialForServer(ctx, servers[0])
	if err != nil || cred.Password == nil || *cred.Password != "hunter2" {
		t.Fatalf("imported credential = %+v, %v", cred, err)
	}
}

func TestPreviewFilesPromptsOnceAndContinues(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	insertPasswordServer(t, s)
	exp := &Exporter{Store: s}
	protected, err := exp.ExportJSON(ctx, ptr("secret-pass"))
	if err != nil {
		t.Fatal(err)
	}
	svc := &Service{Store: s}
	files := []FileInput{
		{Name: "protected.json", Content: []byte(protected)},
		{Name: "bad.txt", Content: []byte("not a connection file")},
		{Name: "ssh_config", Content: []byte("Host web\n  HostName 10.0.0.1\n")},
	}
	prompts := 0
	result := svc.PreviewFiles(ctx, files, func() (string, bool) {
		prompts++
		return "secret-pass", true
	})
	if prompts != 1 {
		t.Fatalf("passphrase prompts = %d, want 1", prompts)
	}
	if result.Aborted || len(result.Candidates) != 2 || result.FirstError == nil {
		t.Fatalf("result = %+v", result)
	}

	// Cancelling the passphrase aborts the batch.
	aborted := svc.PreviewFiles(ctx, files, func() (string, bool) { return "", false })
	if !aborted.Aborted {
		t.Fatal("cancelled passphrase should abort")
	}
}

func TestPreviewBackupArchiveAsConnections(t *testing.T) {
	ctx := context.Background()
	s := newStore(t)
	insertPasswordServer(t, s)
	svc := &Service{Store: s}

	cred := model.NewPasswordCredential("hunter2")
	payload := map[string]any{
		"version": 3,
		"servers": []any{
			map[string]any{
				"id": 11, "name": "prod", "host": "10.0.0.2", "port": 2200,
				"username": "root", "syncId": "sync-prod", "credentialId": 7,
				"connectionType":            "ssh",
				"environment":               `{"KUBECONFIG":"/tmp/kube"}`,
				"tags":                      `["prod","bak"]`,
				"fileManagementInitialPath": "/srv",
				"fileManagementFavorites":   `["/srv","/etc"]`,
				"proxyType":                 "http", "proxyHost": "proxy.local",
				"proxyPort": 8080, "proxyUsername": "pu", "proxyPassword": "pp",
			},
			map[string]any{
				"id": 12, "name": "console", "host": "/dev/ttyUSB0", "port": 0,
				"username": "", "syncId": "sync-console", "jumpHostServerId": 11,
				"connectionType": "serial",
				"serialConfig":   `{"device":"/dev/ttyUSB0","baudRate":9600,"dataBits":7,"parity":"even","stopBits":2,"flowControl":"hardware"}`,
			},
		},
		"savedCredentials": []any{
			map[string]any{"id": 7, "name": "prod-cred", "credentialType": "password", "credential": cred.Encode()},
		},
		"composeProjectLinks": []any{},
		"deploymentProjects":  []any{},
		"deploymentResources": []any{},
		"scriptSnippets":      []any{},
	}
	clear, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	archive, err := vault.EncryptPortable(string(clear), "backup-pass")
	if err != nil {
		t.Fatal(err)
	}

	if _, err := svc.PreviewAny(ctx, archive, "", nil); !errors.Is(err, ErrSecretsLocked) {
		t.Fatalf("locked archive error = %v", err)
	}
	if _, err := svc.PreviewAny(ctx, archive, "", ptr("wrong")); !errors.Is(err, ErrSecretsPassphrase) {
		t.Fatalf("wrong passphrase error = %v", err)
	}
	candidates, err := svc.PreviewAny(ctx, archive, "", ptr("backup-pass"))
	if err != nil || len(candidates) != 2 {
		t.Fatalf("previewArchive = %+v, %v", candidates, err)
	}

	prod := candidates[0].Connection
	if prod.Name != "prod" || prod.Host != "10.0.0.2" || prod.Port != 2200 || prod.Username != "root" {
		t.Fatalf("prod = %+v", prod)
	}
	if prod.Credential == nil || prod.Credential.Password == nil || *prod.Credential.Password != "hunter2" {
		t.Fatalf("prod credential = %+v", prod.Credential)
	}
	if prod.Proxy == nil || prod.Proxy.Host != "proxy.local" || prod.Proxy.Password == nil || *prod.Proxy.Password != "pp" {
		t.Fatalf("prod proxy = %+v", prod.Proxy)
	}
	if prod.Environment["KUBECONFIG"] != "/tmp/kube" || len(prod.Tags) != 2 {
		t.Fatalf("prod env/tags = %+v / %+v", prod.Environment, prod.Tags)
	}
	if prod.FileManagementInitialPath == nil || *prod.FileManagementInitialPath != "/srv" || len(prod.FileManagementFavorites) != 2 {
		t.Fatalf("prod file management = %v / %+v", prod.FileManagementInitialPath, prod.FileManagementFavorites)
	}
	if prod.Source != "MaidKit backup" || prod.SourceSyncID != "sync-prod" {
		t.Fatalf("prod source = %q / %q", prod.Source, prod.SourceSyncID)
	}

	serial := candidates[1].Connection
	if serial.ConnectionType != model.ConnectionSerial || serial.SerialConfig == nil || serial.SerialConfig.BaudRate != 9600 || serial.SerialConfig.Parity != model.ParityEven {
		t.Fatalf("serial = %+v / %+v", serial, serial.SerialConfig)
	}
	if serial.JumpHostSyncID != "sync-prod" {
		t.Fatalf("serial jump host = %q", serial.JumpHostSyncID)
	}

	// Importing the connection candidate stores the server and its credential.
	created, err := svc.Import(ctx, candidates[:1])
	if err != nil || created != 1 {
		t.Fatalf("import = %d, %v", created, err)
	}
	servers, err := s.ListServers(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var imported model.Server
	for _, server := range servers {
		if server.Name == "prod" {
			imported = server
		}
	}
	if imported.ID == 0 {
		t.Fatalf("imported server missing: %+v", servers)
	}
	got, err := s.CredentialForServer(ctx, imported)
	if err != nil || got.Password == nil || *got.Password != "hunter2" {
		t.Fatalf("imported credential = %+v, %v", got, err)
	}
}
