package cloud

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestNormalizeBaseURL(t *testing.T) {
	got, err := NormalizeBaseURL("https://mkc.example/")
	if err != nil || got != "https://mkc.example" {
		t.Fatalf("normalized = %q err=%v", got, err)
	}
	if got, err := NormalizeBaseURL("http://127.0.0.1:8747"); err != nil || got != "http://127.0.0.1:8747" {
		t.Fatalf("loopback = %q err=%v", got, err)
	}
	for _, bad := range []string{"", "ftp://x", "http://remote.example", "https://user:pw@x", "https://x/?q=1", "https://x/#f"} {
		if _, err := NormalizeBaseURL(bad); err == nil {
			t.Errorf("expected error for %q", bad)
		}
	}
}

func TestCloudDaemonQuotaTicketEndpoints(t *testing.T) {
	requests := make(chan string, 20)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			http.Error(w, `{"error":"unauthorized"}`, http.StatusUnauthorized)
			return
		}
		requests <- r.Method + " " + r.URL.RequestURI()
		switch {
		case r.Method == "GET" && r.URL.Path == "/api/daemons":
			_, _ = w.Write([]byte(`[{"id":"d1","name":"prod","enabled":true,"terminal_relay_enabled":true,"last_seen_at":"2026-01-01T00:00:00Z"}]`))
		case r.Method == "POST" && r.URL.Path == "/api/daemons":
			_, _ = w.Write([]byte(`{"daemon":{"id":"d2","name":"new","secret":"one-time"}}`))
		case r.Method == "POST" && r.URL.Path == "/api/daemons/d1/terminal":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["tmux"] != "work" || body["user"] != "alice" {
				http.Error(w, `{"error":"bad body"}`, http.StatusBadRequest)
				return
			}
			_, _ = w.Write([]byte(`{"session_id":"s1","ticket":"t1","expires_at":"2026-01-01T01:00:00Z","daemon_id":"d1"}`))
		case r.URL.Path == "/api/workspaces/ws/quota":
			_, _ = w.Write([]byte(`{"workspace_id":"ws","quotas":{"max_daemons":5,"polling_interval_seconds":60,"metrics_retention_days":14}}`))
		case r.URL.Path == "/api/daemons/d1/metrics":
			_, _ = w.Write([]byte(`[{"id":"m1","daemon_id":"d1","cpu_percent":12.5,"webhook_executions":7,"webhook_failures":1}]`))
		case r.URL.Path == "/api/daemons/d1/health":
			_, _ = w.Write([]byte(`{"daemon_id":"d1","score":87,"status":"degraded","evaluated_at":"2026-01-01T00:00:00Z","stale":false}`))
		case r.URL.Path == "/api/notification-topics":
			_, _ = w.Write([]byte(`[{"topic":"alarm","description":"Alarms"}]`))
		case r.URL.Path == "/api/notification-preferences" && r.Method == "GET":
			if r.URL.Query().Get("workspace_id") != "ws" || r.URL.Query().Get("daemon_id") != "d1" {
				http.Error(w, `{"error":"missing query"}`, http.StatusBadRequest)
				return
			}
			_, _ = w.Write([]byte(`[{"id":"p1","workspace_id":"ws","daemon_id":"d1","topic":"alarm","preference":2}]`))
		case r.URL.Path == "/api/daemons/d1/notification-preferences/alarm" && r.Method == "PUT":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["workspace_id"] != "ws" || body["preference"].(float64) != 2 {
				http.Error(w, `{"error":"missing workspace_id"}`, http.StatusBadRequest)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		case r.URL.Path == "/api/daemons/d1/notification-preferences/alarm" && r.Method == "DELETE":
			if r.URL.Query().Get("workspace_id") != "ws" {
				http.Error(w, `{"error":"missing workspace_id"}`, http.StatusBadRequest)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		case r.URL.Path == "/api/daemons/d1/push-notification" && r.Method == "POST":
			w.WriteHeader(http.StatusNoContent)
		case r.URL.Path == "/api/daemons/d1/actions":
			_, _ = w.Write([]byte(`["restart","rotate",{"name":"backup","display_name":"Run Backup","enabled":false,"timeout":"30s","user":"root"}]`))
		case r.URL.Path == "/api/daemons/d1/logs":
			if r.URL.Query().Get("limit") != "10" || r.URL.Query().Get("container_id") != "web" {
				http.Error(w, `{"error":"bad query"}`, http.StatusBadRequest)
				return
			}
			_, _ = w.Write([]byte(`{"logs":[{"id":"l1","daemon_id":"d1","container_id":"web","timestamp":"2026-01-01T00:00:00Z","line":"started"}]}`))
		case r.URL.Path == "/api/daemons/d1/containers":
			_, _ = w.Write([]byte(`{"containers":[{"daemon_id":"d1","container_id":"web","name":"web","image":"nginx","state":"running","compose_project":"shop"}]}`))
		case r.URL.Path == "/api/credentials" && r.Method == "GET":
			_, _ = w.Write([]byte(`[{"id":"c1","label":"ci","daemon_ids":["d1"],"action_names":["restart"]}]`))
		case r.URL.Path == "/api/credentials" && r.Method == "POST":
			_, _ = w.Write([]byte(`{"credential":{"id":"c1","label":"ci","daemon_ids":["d1"],"action_names":["restart"]},"token":"tok-once"}`))
		case r.URL.Path == "/api/daemons/d1/webhook-requests" && r.Method == "POST":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["name"] != "restart" || body["signature"] != "sig" {
				http.Error(w, `{"error":"bad relay"}`, http.StatusBadRequest)
				return
			}
			_, _ = w.Write([]byte(`{"id":"req1"}`))
		case r.URL.Path == "/api/daemons/d1/webhook-requests/req1":
			_, _ = w.Write([]byte(`{"id":"req1","status":"done","result_code":0,"result_body":"` + base64.StdEncoding.EncodeToString([]byte("ok")) + `"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	client, err := NewClient(srv.URL, "tok")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	daemons, err := client.ListDaemons(ctx, "")
	if err != nil || len(daemons) != 1 || daemons[0].ID != "d1" || !daemons[0].TerminalRelayEnabled || daemons[0].LastSeenAt == nil {
		t.Fatalf("daemons = %+v err=%v", daemons, err)
	}
	created, err := client.CreateDaemon(ctx, "ws", "new")
	if err != nil || created.Secret != "one-time" {
		t.Fatalf("created = %+v err=%v", created, err)
	}
	ticket, err := client.CreateTerminalTicket(ctx, "d1", TerminalTicketRequest{User: "alice", Tmux: "work", Cols: 120, Rows: 36})
	if err != nil || ticket.SessionID != "s1" || ticket.Ticket != "t1" || ticket.DaemonID != "d1" || ticket.ExpiresAt.IsZero() {
		t.Fatalf("ticket = %+v err=%v", ticket, err)
	}
	quota, err := client.Quota(ctx, "ws")
	if err != nil || quota.MaxDaemons != 5 || quota.PollingIntervalSeconds != 60 || quota.MetricsRetentionDays != 14 {
		t.Fatalf("quota = %+v err=%v", quota, err)
	}
	metrics, err := client.Metrics(ctx, "d1", 10, "")
	if err != nil || len(metrics) != 1 || metrics[0].WebhookExecutions != 7 || metrics[0].WebhookFailures != 1 {
		t.Fatalf("metrics = %+v err=%v", metrics, err)
	}
	if _, err := client.Metrics(ctx, "d1", 101, ""); err == nil {
		t.Fatal("expected error for metrics limit > 100")
	}
	health, err := client.DaemonHealth(ctx, "d1")
	if err != nil || !health.HasScore || health.Score != 87 || health.Status != "degraded" || health.Stale {
		t.Fatalf("health = %+v err=%v", health, err)
	}
	topics, err := client.NotificationTopics(ctx, "ws")
	if err != nil || len(topics) != 1 || topics[0].Topic != "alarm" || topics[0].Label != "Alarms" {
		t.Fatalf("topics = %+v err=%v", topics, err)
	}
	prefs, err := client.NotificationPreferences(ctx, "ws", "d1")
	if err != nil || len(prefs) != 1 || prefs[0].ID != "p1" || prefs[0].WorkspaceID != "ws" {
		t.Fatalf("prefs = %+v err=%v", prefs, err)
	}
	if err := client.SetNotificationPreference(ctx, "ws", "d1", "alarm", 2); err != nil {
		t.Fatal(err)
	}
	if err := client.ResetNotificationPreference(ctx, "ws", "d1", "alarm"); err != nil {
		t.Fatal(err)
	}
	if err := client.RequestPushNotification(ctx, "d1", "Test", "Hello", "info"); err != nil {
		t.Fatal(err)
	}
	actions, err := client.Actions(ctx, "d1")
	if err != nil || len(actions) != 3 || actions[2].Name != "backup" || actions[2].DisplayName != "Run Backup" || actions[2].Enabled || actions[2].Timeout != "30s" || actions[2].User != "root" {
		t.Fatalf("actions = %+v err=%v", actions, err)
	}
	creds, err := client.ListCredentials(ctx)
	if err != nil || len(creds) != 1 || creds[0].Label != "ci" {
		t.Fatalf("creds = %+v err=%v", creds, err)
	}
	logs, err := client.Logs(ctx, "d1", 10, "", "web")
	if err != nil || len(logs) != 1 || logs[0].Line != "started" {
		t.Fatalf("logs = %+v err=%v", logs, err)
	}
	containers, err := client.Containers(ctx, "d1", 0, "", "", "")
	if err != nil || len(containers) != 1 || containers[0].ComposeProject != "shop" {
		t.Fatalf("containers = %+v err=%v", containers, err)
	}
	cred, err := client.CreateCredential(ctx, "ci", []string{"d1"}, nil, []string{"restart"})
	if err != nil || cred.Token != "tok-once" || cred.Label != "ci" {
		t.Fatalf("cred = %+v err=%v", cred, err)
	}
	reqID, err := client.InvokeWebhook(ctx, "d1", "restart", []byte(`{"x":1}`), "sig")
	if err != nil || reqID != "req1" {
		t.Fatalf("reqID = %q err=%v", reqID, err)
	}
	res, err := client.WaitWebhook(ctx, "d1", "req1", time.Millisecond)
	if err != nil || res.Status != "done" || res.ResultBody != "ok" {
		t.Fatalf("result = %+v err=%v", res, err)
	}
	var seen []string
	for len(requests) > 0 {
		seen = append(seen, <-requests)
	}
	if len(seen) < 10 {
		t.Fatalf("expected request log, got %v", seen)
	}
}

func TestCloudErrorAndNoAuth(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"error":"workspace not found"}`))
	}))
	defer srv.Close()
	client, _ := NewClient(srv.URL, "tok")
	_, err := client.ListDaemons(context.Background(), "ws")
	if err == nil || !strings.Contains(err.Error(), "workspace not found") {
		t.Fatalf("error = %v", err)
	}
}
