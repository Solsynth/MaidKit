package app

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"maidkit/internal/cloud"
	"maidkit/internal/importx"
	"maidkit/internal/maidcafe"
	"maidkit/internal/model"
	"maidkit/internal/settings"
	"maidkit/internal/store"
	"maidkit/internal/vault"

	"src.solsynth.dev/islandui/iuf/oauth"
	"src.solsynth.dev/islandui/iuf/ui"
)

type memCloudSecrets struct {
	mu   sync.Mutex
	data map[string][]byte
}

func newMemCloudSecrets() *memCloudSecrets {
	return &memCloudSecrets{data: map[string][]byte{}}
}

func (m *memCloudSecrets) Get(key string) ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	v, ok := m.data[key]
	if !ok {
		return nil, fmt.Errorf("secret %q not found", key)
	}
	return append([]byte(nil), v...), nil
}

func (m *memCloudSecrets) Set(key string, value []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.data[key] = append([]byte(nil), value...)
	return nil
}

func (m *memCloudSecrets) Delete(key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.data, key)
	return nil
}

func (m *memCloudSecrets) has(key string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, ok := m.data[key]
	return ok
}

type fakeRequest struct {
	Method string
	Path   string
	Query  string
	Body   string
	Auth   string
	Sig    string
}

type fakeBackend struct {
	mu   sync.Mutex
	srv  *httptest.Server
	URL  string
	reqs []fakeRequest

	tokenCalls int

	metoerUnread  int
	metoerError   bool
	markedRead    bool
	notifications []map[string]any
	workspaces    []map[string]any

	daemons     []map[string]any
	actions     []map[string]any
	credentials []map[string]any
	topics      []map[string]any
	prefs       []map[string]any

	lastWebhookName string
	lastWebhookSig  string
	lastWebhookBody string
	lastPatch       map[string]any

	blobs        []map[string]any
	syncRevision int
	syncContent  string
	syncUploads  int

	pushSubs        []map[string]any
	pushRequests    []map[string]any
	lastNotifyTitle string
	lastNotifyBody  string

	rotationCount int
	terminalReq   map[string]any
}

func newFakeBackend(t *testing.T) *fakeBackend {
	t.Helper()
	b := &fakeBackend{
		daemons: []map[string]any{
			{
				"id": "d1", "name": "edge-1", "enabled": true,
				"terminal_relay_enabled": true, "host_id": "h1",
				"last_seen_at": "2027-01-01T10:00:00Z",
			},
		},
		credentials: []map[string]any{},
		topics: []map[string]any{
			{"topic": "alarm", "label": "Alarms"},
			{"topic": "deploy", "label": "Deployments"},
		},
		prefs: []map[string]any{
			{"topic": "alarm", "preference": 1},
		},
		metoerUnread: 3,
		notifications: []map[string]any{
			{
				"id": "n1", "topic": "alarm", "title": "CPU alarm",
				"subtitle": "edge-1", "content": "CPU usage above threshold",
				"created_at": "2027-01-01T09:59:00Z",
				"meta":       map[string]any{"action_uri": "https://example.com/alerts/1"},
			},
		},
		blobs: []map[string]any{
			{"blob_id": "blob-1", "current_revision": 1},
		},
		workspaces: []map[string]any{
			{"id": "ws1", "slug": "main", "name": "Main"},
		},
	}
	b.srv = httptest.NewServer(http.HandlerFunc(b.handle))
	b.URL = b.srv.URL
	t.Cleanup(b.srv.Close)
	return b
}

func writeFakeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if v != nil {
		_ = json.NewEncoder(w).Encode(v)
	}
}

func (b *fakeBackend) begin(r *http.Request) []byte {
	data, _ := io.ReadAll(r.Body)
	b.mu.Lock()
	b.reqs = append(b.reqs, fakeRequest{
		Method: r.Method, Path: r.URL.Path, Query: r.URL.RawQuery,
		Body: string(data), Auth: r.Header.Get("Authorization"),
		Sig: r.Header.Get("X-MaidCafe-Signature"),
	})
	b.mu.Unlock()
	return data
}

func (b *fakeBackend) requestsMatching(method, pathContains string) []fakeRequest {
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []fakeRequest
	for _, req := range b.reqs {
		if req.Method == method && strings.Contains(req.Path, pathContains) {
			out = append(out, req)
		}
	}
	return out
}

func (b *fakeBackend) handle(w http.ResponseWriter, r *http.Request) {
	data := b.begin(r)
	path := r.URL.Path
	switch {
	case path == "/.well-known/openid-configuration":
		writeFakeJSON(w, 200, map[string]string{
			"authorization_endpoint": b.URL + "/oauth/authorize",
			"token_endpoint":         b.URL + "/oauth/token",
		})
	case path == "/oauth/token" && r.Method == http.MethodPost:
		form, _ := url.ParseQuery(string(data))
		switch form.Get("grant_type") {
		case "refresh_token":
			b.mu.Lock()
			b.tokenCalls++
			b.mu.Unlock()
		case "authorization_code":
		default:
			writeFakeJSON(w, http.StatusBadRequest, map[string]string{"error": "unsupported_grant_type"})
			return
		}
		writeFakeJSON(w, 200, map[string]any{"access_token": "acc", "refresh_token": "ref", "expires_in": 3600})
	case path == "/stargate/accounts/me":
		writeFakeJSON(w, 200, map[string]any{
			"name": "alice", "nick": "Alice",
			"profile": map[string]any{"picture": map[string]any{"storage_url": "https://cdn.example/avatar.png"}},
		})
	case path == "/valve/workspaces":
		b.mu.Lock()
		list := append([]map[string]any(nil), b.workspaces...)
		b.mu.Unlock()
		writeFakeJSON(w, 200, list)
	case path == "/metoer/notifications/count":
		b.mu.Lock()
		errFlag, marked, unread := b.metoerError, b.markedRead, b.metoerUnread
		b.mu.Unlock()
		if errFlag {
			http.Error(w, `{"error":"metoer down"}`, http.StatusInternalServerError)
			return
		}
		if marked {
			unread = 0
		}
		_, _ = w.Write([]byte(strconv.Itoa(unread)))
	case path == "/metoer/notifications" && r.Method == http.MethodGet:
		b.mu.Lock()
		errFlag := b.metoerError
		list := make([]map[string]any, 0, len(b.notifications))
		for _, n := range b.notifications {
			cp := map[string]any{}
			for k, v := range n {
				cp[k] = v
			}
			if b.markedRead {
				cp["viewed_at"] = "2027-01-01T10:05:00Z"
			}
			list = append(list, cp)
		}
		b.mu.Unlock()
		if errFlag {
			http.Error(w, `{"error":"metoer down"}`, http.StatusInternalServerError)
			return
		}
		w.Header().Set("X-Total", strconv.Itoa(len(list)))
		writeFakeJSON(w, 200, map[string]any{"data": list})
	case path == "/metoer/notifications/all/read" && r.Method == http.MethodPost:
		b.mu.Lock()
		b.markedRead = true
		b.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	case path == "/health":
		writeFakeJSON(w, 200, map[string]any{"status": "ok"})
	case path == "/personality/billing/me" && r.Method == http.MethodGet:
		writeFakeJSON(w, 200, map[string]any{
			"blacklisted": false,
			"usage": map[string]any{
				"hourly_usage": map[string]any{
					"golds":  map[string]any{"used": 12, "max": 100},
					"points": map[string]any{"used": 3, "max": 50},
				},
				"daily_usage": map[string]any{
					"golds":  map[string]any{"used": 40, "max": 500},
					"points": map[string]any{"used": 9},
				},
			},
		})
	case path == "/personality/billing/me/settle" && r.Method == http.MethodPost:
		w.WriteHeader(http.StatusNoContent)
	case path == "/metoer/notifications/subscription" && r.Method == http.MethodGet:
		b.mu.Lock()
		list := make([]map[string]any, 0, len(b.pushSubs))
		for _, sub := range b.pushSubs {
			list = append(list, cloneMap(sub))
		}
		b.mu.Unlock()
		writeFakeJSON(w, 200, map[string]any{"data": list})
	case path == "/metoer/notifications/subscription" && r.Method == http.MethodPut:
		var body map[string]any
		_ = json.Unmarshal(data, &body)
		b.mu.Lock()
		b.pushRequests = append(b.pushRequests, body)
		sub := map[string]any{
			"id": "sub-1", "device_id": body["device_id"], "device_token": body["device_token"],
			"provider": body["provider"], "device_name": body["device_name"],
			"is_activated": true,
		}
		b.pushSubs = append([]map[string]any{}, sub)
		b.mu.Unlock()
		writeFakeJSON(w, 200, map[string]any{"subscription": sub})
	case strings.HasPrefix(path, "/metoer/notifications/subscription/") && r.Method == http.MethodDelete:
		id := strings.TrimPrefix(path, "/metoer/notifications/subscription/")
		b.mu.Lock()
		out := b.pushSubs[:0]
		for _, sub := range b.pushSubs {
			if sub["id"] != id {
				out = append(out, sub)
			}
		}
		b.pushSubs = out
		b.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	case strings.HasPrefix(path, "/api/workspaces/") && strings.HasSuffix(path, "/quota"):
		writeFakeJSON(w, 200, map[string]any{
			"workspace_id": "ws1",
			"quotas": map[string]any{
				"max_daemons": 5, "polling_interval_seconds": 60, "metrics_retention_days": 14,
			},
		})
	case strings.HasPrefix(path, "/api/notification-topics") && r.Method == http.MethodGet:
		b.mu.Lock()
		list := append([]map[string]any(nil), b.topics...)
		b.mu.Unlock()
		writeFakeJSON(w, 200, map[string]any{"data": list})
	case strings.HasPrefix(path, "/api/notification-preferences"):
		b.handleNotificationPrefs(w, r, data)
	case path == "/api/daemons" && r.Method == http.MethodGet:
		b.mu.Lock()
		list := make([]map[string]any, 0, len(b.daemons))
		for _, d := range b.daemons {
			list = append(list, cloneMap(d))
		}
		b.mu.Unlock()
		writeFakeJSON(w, 200, map[string]any{"data": list})
	case path == "/api/daemons" && r.Method == http.MethodPost:
		var body map[string]any
		_ = json.Unmarshal(data, &body)
		b.mu.Lock()
		id := fmt.Sprintf("d%d", len(b.daemons)+1)
		d := map[string]any{
			"id": id, "name": body["name"], "enabled": true,
			"terminal_relay_enabled": false, "secret": "one-time-secret",
		}
		b.daemons = append(b.daemons, d)
		b.mu.Unlock()
		writeFakeJSON(w, 200, map[string]any{"daemon": d})
	case strings.HasPrefix(path, "/api/daemons/"):
		b.handleDaemonRoute(w, r, path, data)
	case path == "/api/credentials" && r.Method == http.MethodGet:
		b.mu.Lock()
		list := make([]map[string]any, 0, len(b.credentials))
		for _, c := range b.credentials {
			list = append(list, cloneMap(c))
		}
		b.mu.Unlock()
		writeFakeJSON(w, 200, map[string]any{"data": list})
	case path == "/api/credentials" && r.Method == http.MethodPost:
		var body map[string]any
		_ = json.Unmarshal(data, &body)
		cred := map[string]any{
			"id": "c1", "label": body["label"],
			"daemon_ids": body["daemon_ids"], "host_ids": body["host_ids"],
			"action_names": body["action_names"],
		}
		b.mu.Lock()
		b.credentials = append([]map[string]any{}, map[string]any{
			"id": "c1", "label": body["label"],
			"daemon_ids": body["daemon_ids"], "host_ids": body["host_ids"],
			"action_names": body["action_names"],
		})
		b.mu.Unlock()
		writeFakeJSON(w, 200, map[string]any{"credential": cred, "token": "tok-once"})
	case strings.HasPrefix(path, "/api/credentials/") && r.Method == http.MethodDelete:
		id := strings.TrimPrefix(path, "/api/credentials/")
		b.mu.Lock()
		out := b.credentials[:0]
		for _, c := range b.credentials {
			if c["id"] != id {
				out = append(out, c)
			}
		}
		b.credentials = out
		b.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	case strings.HasPrefix(path, "/flywheel/"):
		b.handleFlywheel(w, r, path, data)
	default:
		http.NotFound(w, r)
	}
}

func cloneMap(in map[string]any) map[string]any {
	out := make(map[string]any, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func (b *fakeBackend) handleNotificationPrefs(w http.ResponseWriter, r *http.Request, data []byte) {
	if r.URL.Path == "/api/notification-preferences" && r.Method == http.MethodGet {
		b.mu.Lock()
		list := make([]map[string]any, 0, len(b.prefs))
		for _, p := range b.prefs {
			list = append(list, cloneMap(p))
		}
		b.mu.Unlock()
		writeFakeJSON(w, 200, map[string]any{"data": list})
		return
	}
	topic := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
	switch r.Method {
	case http.MethodPut:
		var body map[string]any
		_ = json.Unmarshal(data, &body)
		b.mu.Lock()
		updated := false
		for _, p := range b.prefs {
			if p["topic"] == topic && (p["daemon_id"] == nil || fmt.Sprint(p["daemon_id"]) == "") {
				p["preference"] = body["preference"]
				updated = true
			}
		}
		if !updated {
			b.prefs = append(b.prefs, map[string]any{"topic": topic, "preference": body["preference"]})
		}
		b.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	case http.MethodDelete:
		b.mu.Lock()
		out := b.prefs[:0]
		for _, p := range b.prefs {
			if !(p["topic"] == topic && (p["daemon_id"] == nil || fmt.Sprint(p["daemon_id"]) == "")) {
				out = append(out, p)
			}
		}
		b.prefs = out
		b.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	default:
		http.NotFound(w, r)
	}
}

func (b *fakeBackend) handleDaemonRoute(w http.ResponseWriter, r *http.Request, path string, data []byte) {
	rest := strings.TrimPrefix(path, "/api/daemons/")
	parts := strings.Split(rest, "/")
	id := parts[0]
	if len(parts) == 1 {
		switch r.Method {
		case http.MethodGet:
			b.mu.Lock()
			for _, d := range b.daemons {
				if d["id"] == id {
					cp := cloneMap(d)
					b.mu.Unlock()
					writeFakeJSON(w, 200, map[string]any{"daemon": cp})
					return
				}
			}
			b.mu.Unlock()
			http.NotFound(w, r)
		case http.MethodPatch:
			var patch map[string]any
			_ = json.Unmarshal(data, &patch)
			b.mu.Lock()
			b.lastPatch = patch
			for _, d := range b.daemons {
				if d["id"] == id {
					for k, v := range patch {
						d[k] = v
					}
					cp := cloneMap(d)
					b.mu.Unlock()
					writeFakeJSON(w, 200, map[string]any{"daemon": cp})
					return
				}
			}
			b.mu.Unlock()
			http.NotFound(w, r)
		case http.MethodDelete:
			b.mu.Lock()
			out := b.daemons[:0]
			for _, d := range b.daemons {
				if d["id"] != id {
					out = append(out, d)
				}
			}
			b.daemons = out
			b.mu.Unlock()
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
		return
	}
	if len(parts) == 2 && parts[1] == "rotate-secret" && r.Method == http.MethodPost {
		b.mu.Lock()
		b.rotationCount++
		b.mu.Unlock()
		writeFakeJSON(w, 200, map[string]any{"secret": "new-secret"})
		return
	}
	if len(parts) == 2 && parts[1] == "terminal" && r.Method == http.MethodPost {
		var body map[string]any
		_ = json.Unmarshal(data, &body)
		b.mu.Lock()
		b.terminalReq = body
		b.mu.Unlock()
		writeFakeJSON(w, 200, map[string]any{
			"session_id": "sess1", "ticket": "tick1",
			"expires_at": "2027-01-01T11:00:00Z", "daemon_id": id,
		})
		return
	}
	if len(parts) == 2 && parts[1] == "metrics" && r.Method == http.MethodGet {
		writeFakeJSON(w, 200, map[string]any{"data": []any{
			map[string]any{
				"id": "m2", "daemon_id": id, "sent_at": "2027-01-01T10:00:00Z",
				"cpu_percent": 12.5, "memory_used_percent": 42,
				"disk_total_kb": 1000, "disk_available_kb": 700,
				"load1": 0.5, "cpu_count": 4, "memory_used_bytes": 4200, "memory_total_bytes": 10000,
			},
			map[string]any{
				"id": "m1", "daemon_id": id, "sent_at": "2027-01-01T09:59:00Z",
				"cpu_percent": 35, "memory_used_percent": 55,
				"disk_total_kb": 1000, "disk_available_kb": 700,
				"load1": 1.5, "cpu_count": 4, "memory_used_bytes": 5500, "memory_total_bytes": 10000,
			},
		}})
		return
	}
	if len(parts) == 2 && parts[1] == "push-notification" && r.Method == http.MethodPost {
		var body map[string]any
		_ = json.Unmarshal(data, &body)
		b.mu.Lock()
		b.lastNotifyTitle, _ = body["title"].(string)
		b.lastNotifyBody, _ = body["message"].(string)
		b.mu.Unlock()
		writeFakeJSON(w, 200, map[string]any{"status": "queued"})
		return
	}
	if len(parts) >= 2 && parts[1] == "notification-preferences" {
		daemonID := id
		switch {
		case len(parts) == 2 && r.Method == http.MethodPut:
			var body map[string]any
			_ = json.Unmarshal(data, &body)
			b.mu.Lock()
			out := b.prefs[:0]
			for _, p := range b.prefs {
				if fmt.Sprint(p["daemon_id"]) != daemonID {
					out = append(out, p)
				}
			}
			for _, topic := range b.topics {
				out = append(out, map[string]any{
					"topic": topic["topic"], "preference": body["preference"], "daemon_id": daemonID,
				})
			}
			b.prefs = out
			b.mu.Unlock()
		case len(parts) == 2 && r.Method == http.MethodDelete:
			b.mu.Lock()
			out := b.prefs[:0]
			for _, p := range b.prefs {
				if fmt.Sprint(p["daemon_id"]) != daemonID {
					out = append(out, p)
				}
			}
			b.prefs = out
			b.mu.Unlock()
		case len(parts) == 3 && r.Method == http.MethodPut:
			topic := parts[2]
			var body map[string]any
			_ = json.Unmarshal(data, &body)
			b.mu.Lock()
			updated := false
			for _, p := range b.prefs {
				if p["topic"] == topic && fmt.Sprint(p["daemon_id"]) == daemonID {
					p["preference"] = body["preference"]
					updated = true
				}
			}
			if !updated {
				b.prefs = append(b.prefs, map[string]any{
					"topic": topic, "preference": body["preference"], "daemon_id": daemonID,
				})
			}
			b.mu.Unlock()
		case len(parts) == 3 && r.Method == http.MethodDelete:
			topic := parts[2]
			b.mu.Lock()
			out := b.prefs[:0]
			for _, p := range b.prefs {
				if !(p["topic"] == topic && fmt.Sprint(p["daemon_id"]) == daemonID) {
					out = append(out, p)
				}
			}
			b.prefs = out
			b.mu.Unlock()
		default:
			http.NotFound(w, r)
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if len(parts) == 2 && parts[1] == "health" && r.Method == http.MethodGet {
		writeFakeJSON(w, 200, map[string]any{
			"daemon_id": id, "score": 92, "status": "ok",
			"evaluated_at": "2027-01-01T10:00:00Z",
		})
		return
	}
	if len(parts) == 2 && parts[1] == "containers" && r.Method == http.MethodGet {
		writeFakeJSON(w, 200, map[string]any{"containers": []any{
			map[string]any{
				"daemon_id": id, "container_id": "c-web", "name": "web",
				"image": "nginx:latest", "state": "running", "status": "Up 2 hours",
				"compose_project": "shop",
			},
		}})
		return
	}
	if len(parts) == 2 && parts[1] == "logs" && r.Method == http.MethodGet {
		writeFakeJSON(w, 200, map[string]any{"logs": []any{
			map[string]any{
				"id": "l1", "daemon_id": id, "container_id": "web",
				"timestamp": "2027-01-01T10:00:00Z", "line": "worker started",
			},
		}})
		return
	}
	if len(parts) == 2 && parts[1] == "actions" && r.Method == http.MethodGet {
		b.mu.Lock()
		actions := b.actions
		if len(actions) == 0 {
			actions = []map[string]any{
				{"name": "restart", "description": "Restart web"},
				{"name": "backup", "description": "Back up data"},
			}
		}
		list := make([]map[string]any, 0, len(actions))
		for _, act := range actions {
			list = append(list, cloneMap(act))
		}
		b.mu.Unlock()
		writeFakeJSON(w, 200, map[string]any{"actions": list})
		return
	}
	if len(parts) >= 2 && parts[1] == "webhook-requests" {
		switch {
		case len(parts) == 2 && r.Method == http.MethodPost:
			var body map[string]any
			_ = json.Unmarshal(data, &body)
			b.mu.Lock()
			b.lastWebhookName = fmt.Sprint(body["name"])
			b.lastWebhookSig = fmt.Sprint(body["signature"])
			b.lastWebhookBody = fmt.Sprint(body["body"])
			b.mu.Unlock()
			writeFakeJSON(w, 200, map[string]any{"id": "req1"})
		case len(parts) == 3 && r.Method == http.MethodGet:
			writeFakeJSON(w, 200, map[string]any{
				"id": "req1", "status": "done", "result_code": 0,
				"result_body": base64.StdEncoding.EncodeToString([]byte("action ok")),
			})
		default:
			http.NotFound(w, r)
		}
		return
	}
	http.NotFound(w, r)
}

func (b *fakeBackend) handleFlywheel(w http.ResponseWriter, r *http.Request, path string, data []byte) {
	const base = "/flywheel/workspaces/ws1/apps/dev.solsynth.maidkit/blobs"
	if !strings.HasPrefix(path, base) {
		http.NotFound(w, r)
		return
	}
	rest := strings.TrimPrefix(path, base)
	if rest == "" || rest == "/" {
		b.mu.Lock()
		list := make([]map[string]any, 0, len(b.blobs))
		for _, blob := range b.blobs {
			list = append(list, cloneMap(blob))
		}
		b.mu.Unlock()
		writeFakeJSON(w, 200, map[string]any{"data": list})
		return
	}
	parts := strings.Split(strings.TrimPrefix(rest, "/"), "/")
	if len(parts) == 2 && parts[1] == "content" && r.Method == http.MethodGet {
		b.mu.Lock()
		rev, content := b.syncRevision, b.syncContent
		b.mu.Unlock()
		if rev == 0 {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(content))
		return
	}
	if len(parts) == 1 {
		switch r.Method {
		case http.MethodGet:
			b.mu.Lock()
			rev := b.syncRevision
			b.mu.Unlock()
			if rev == 0 {
				http.NotFound(w, r)
				return
			}
			writeFakeJSON(w, 200, map[string]any{"current_revision": rev})
		case http.MethodPut:
			r.Body = io.NopCloser(bytes.NewReader(data))
			reader, err := r.MultipartReader()
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			expected := -1
			content := ""
			for {
				part, err := reader.NextPart()
				if err == io.EOF {
					break
				}
				if err != nil {
					http.Error(w, err.Error(), http.StatusBadRequest)
					return
				}
				partData, _ := io.ReadAll(part)
				switch part.FormName() {
				case "ExpectedRevision":
					expected, _ = strconv.Atoi(string(partData))
				case "File":
					content = string(partData)
				}
			}
			b.mu.Lock()
			if expected != b.syncRevision {
				b.mu.Unlock()
				w.WriteHeader(http.StatusConflict)
				_, _ = w.Write([]byte(`{"error":"conflict"}`))
				return
			}
			b.syncRevision++
			b.syncContent = content
			b.syncUploads++
			rev := b.syncRevision
			b.mu.Unlock()
			writeFakeJSON(w, 200, map[string]any{"revision": rev})
		default:
			http.NotFound(w, r)
		}
		return
	}
	http.NotFound(w, r)
}

func seedCloudSession(t *testing.T, secrets cloud.SecretStore) {
	t.Helper()
	data, err := json.Marshal(cloud.Session{
		AccessToken: "acc", RefreshToken: "ref",
		ExpiresAt: time.Now().Add(time.Hour),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := secrets.Set(cloud.SessionSecretKey, data); err != nil {
		t.Fatal(err)
	}
}

// unlockedCloudApp builds an app wired to the fake backend. signedIn seeds a
// Solarpass session before the vault is created.
func unlockedCloudApp(t *testing.T, backend *fakeBackend, signedIn bool) (*App, *ui.Tester, *memCloudSecrets, *memSettings) {
	t.Helper()
	secrets := newMemCloudSecrets()
	if signedIn && backend != nil {
		seedCloudSession(t, secrets)
	}
	store := newMemSettings()
	if backend != nil {
		store.values[settings.KeyMaidCafeCloudURL] = backend.URL
	}
	opts := Options{
		DataDir: t.TempDir(), Store: store, Secrets: secrets,
	}
	if backend != nil {
		opts.SolarpassAPI = backend.URL
		opts.MetoerAPI = backend.URL
	}
	application := New(opts)
	tt := ui.NewTester(application.View, 1200, 800)
	tt.Frame()
	application.gatePassword.Set("pw")
	application.gateConfirm.Set("pw")
	tt.Frame()
	if err := tt.Click("Create vault"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !application.unlocked.Peek() {
		t.Fatalf("vault did not unlock: %q", tt.Texts())
	}
	return application, tt, secrets, store
}

// makeTestArchive exports a password-encrypted backup archive containing one
// server from a throwaway vault.
func makeTestArchive(t *testing.T, password, serverName string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "remote.maidkit")
	v, err := vault.Create(context.Background(), path, password)
	if err != nil {
		t.Fatal(err)
	}
	defer v.Close()
	st := store.New(v)
	cred := model.NewPasswordCredential("pw")
	if _, err := st.CreateServer(context.Background(), model.ServerDraft{
		Name: serverName, Host: "10.0.0.9", Port: 22, Username: "root",
		Credential: &cred, ConnectionType: model.ConnectionSSH,
	}); err != nil {
		t.Fatal(err)
	}
	archive, err := (&importx.BackupService{Store: st}).ExportArchive(context.Background(), password)
	if err != nil {
		t.Fatal(err)
	}
	return archive
}

func makeConflictArchive(t *testing.T, application *App, password, newName string) string {
	t.Helper()
	localArchive, err := application.backup.ExportArchive(application.ctx, password)
	if err != nil {
		t.Fatal(err)
	}
	clear, err := vault.DecryptPortable(localArchive, password)
	if err != nil {
		t.Fatal(err)
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(clear), &payload); err != nil {
		t.Fatal(err)
	}
	servers, _ := payload["servers"].([]any)
	if len(servers) == 0 {
		t.Fatal("no servers in local archive")
	}
	record, _ := servers[0].(map[string]any)
	record["name"] = newName
	data, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	archive, err := vault.EncryptPortable(string(data), password)
	if err != nil {
		t.Fatal(err)
	}
	return archive
}

func TestCloudPageConnectionsRegisterRotateActionsCredentials(t *testing.T) {
	backend := newFakeBackend(t)
	application, tt, secrets, _ := unlockedCloudApp(t, backend, true)
	tt.Resize(1600, 1600)
	tt.Frame()

	// Open the MaidCafe Cloud workspace destination.
	application.openAuxPage("maidcafe-cloud")
	tt.Frame()
	if !tt.HasText("MaidCafe Cloud") {
		t.Fatalf("cloud page missing: %q", tt.Texts())
	}
	waitFor(t, tt, func() bool {
		return tt.HasText("edge-1") && tt.HasText("Online") && tt.HasText("Enabled")
	}, "workspace daemon listed")

	// Quota card, metrics summary and health score.
	waitFor(t, tt, func() bool {
		return tt.HasText("Daemons 1 / 5") && tt.HasText("Polling interval 60 s") &&
			tt.HasText("Metrics retention 14 days") && tt.HasText("CPU 12% · Mem 42% · Disk 30% · Load 0.50") &&
			tt.HasText("Health 92 · ok")
	}, "quota, metrics and health")

	// Register a daemon: one-time snippet and secret stored locally.
	if err := tt.Click("Register daemon"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Register daemon") {
		t.Fatalf("register dialog missing: %q", tt.Texts())
	}
	application.cloud.registerName.Set("new-edge")
	tt.Frame()
	if err := tt.Click("Create daemon"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		return tt.HasText("Daemon registered") && strings.Contains(strings.Join(tt.Texts(), "\n"), "cloud_secret = \"one-time-secret\"") &&
			strings.Contains(strings.Join(tt.Texts(), "\n"), "daemon_id = \"d2\"")
	}, "registered daemon snippet")
	if got, err := secrets.Get("maidcafe_cloud_secret_d2"); err != nil || string(got) != "one-time-secret" {
		t.Fatalf("stored daemon secret = %q err=%v", got, err)
	}
	if err := tt.Click("Close"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	// Rotate secret via confirmation and snippet dialog.
	if err := tt.Click("Rotate secret edge-1"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Rotate daemon secret?") {
		t.Fatalf("rotate confirm missing: %q", tt.Texts())
	}
	if err := tt.Click("Rotate secret"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		return tt.HasText("Secret rotated") && strings.Contains(strings.Join(tt.Texts(), "\n"), "cloud_secret = \"new-secret\"")
	}, "rotated secret snippet")
	if got, err := secrets.Get("maidcafe_cloud_secret_d1"); err != nil || string(got) != "new-secret" {
		t.Fatalf("rotated stored secret = %q err=%v", got, err)
	}
	if err := tt.Click("Close"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	// Rename daemon through dialog.
	if err := tt.Click("Rename edge-1"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	application.cloud.renameName.Set("edge-renamed")
	tt.Frame()
	if err := tt.Click("Save name"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		for _, d := range application.cloud.daemons.Peek() {
			if d.ID == "d1" && d.Name == "edge-renamed" {
				return true
			}
		}
		return false
	}, "renamed daemon")

	// Delete daemon asks for confirmation (cancel here).
	if err := tt.Click("Delete daemon edge-renamed"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Delete daemon?") {
		t.Fatalf("delete confirm missing: %q", tt.Texts())
	}
	if err := tt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	// Daemon detail: containers, logs, actions and relayed action invocation.
	tt.Resize(1600, 2000)
	tt.Frame()
	if err := tt.Click("edge-renamed"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		return tt.HasText("Back to connections") && tt.HasText("web") && tt.HasText("nginx:latest") && tt.HasText("shop")
	}, "daemon containers detail")
	if err := tt.Click("Logs"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return tt.HasText("worker started") }, "daemon logs detail")
	if err := tt.Click("Actions"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return tt.HasText("Restart web") && tt.HasText("Back up data") }, "daemon actions detail")
	if err := tt.Click("Run restart"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Run action \"restart\"?") {
		t.Fatalf("action confirm missing: %q", tt.Texts())
	}
	if err := tt.Click("Run action"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		return tt.HasText("Action result · done") && tt.HasText("Exit code 0") && tt.HasText("action ok")
	}, "action result")
	backend.mu.Lock()
	sig := backend.lastWebhookSig
	name := backend.lastWebhookName
	body := backend.lastWebhookBody
	backend.mu.Unlock()
	if name != "restart" || body != base64.StdEncoding.EncodeToString([]byte("{}")) {
		t.Fatalf("webhook name=%q body=%q", name, body)
	}
	if sig != maidcafe.Signature("new-secret", []byte("{}")) {
		t.Fatalf("webhook signature = %q", sig)
	}
	if err := tt.Click("Back to connections"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	// Credentials tab: create shows one-time token and curl snippet, delete
	// asks for confirmation.
	if err := tt.Click("Credentials"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("New credential"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	application.cloud.credLabel.Set("ci-runner")
	application.cloud.credDaemons.Set("d1, d2")
	application.cloud.credActions.Set("restart")
	tt.Frame()
	if err := tt.Click("Create credential"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		texts := strings.Join(tt.Texts(), "\n")
		return tt.HasText("Credential created") && textsContains(texts, "tok-once") &&
			textsContains(texts, "curl -H \"Authorization: Bearer tok-once\"")
	}, "credential token and curl snippet")
	if err := tt.Click("Copy token"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tt.Clipboard() != "tok-once" {
		t.Fatalf("clipboard = %q", tt.Clipboard())
	}
	if err := tt.Click("Close"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return tt.HasText("ci-runner") }, "credential listed")
	if err := tt.Click("Delete credential ci-runner"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Delete credential?") {
		t.Fatalf("credential delete confirm missing: %q", tt.Texts())
	}
	if err := tt.Click("Delete credential"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		return len(backend.requestsMatching(http.MethodDelete, "/api/credentials")) >= 1 &&
			len(application.cloud.credentials.Peek()) == 0
	}, "credential deleted")
	if !tt.HasText("No credentials yet") {
		t.Fatalf("empty credentials state missing: %q", tt.Texts())
	}
	noUntracked(t, tt)
}

func textsContains(haystack, needle string) bool { return strings.Contains(haystack, needle) }

func TestMaidCafeCloudLauncherDestination(t *testing.T) {
	application, tt, _, _ := unlockedCloudApp(t, nil, false)
	defer application.closeAllSessions()
	label, icon := auxTabInfo("maidcafe-cloud")
	if label != "MaidCafe Cloud" || icon.Empty() {
		t.Fatalf("auxTabInfo = %q %v", label, icon)
	}
	tt.Key(ui.Cmd, ui.KeyT)
	tt.Frame()
	if !tt.HasText("MaidCafe Cloud") {
		t.Fatalf("launcher missing MaidCafe Cloud: %q", tt.Texts())
	}
	if err := tt.Click("MaidCafe Cloud"); err != nil {
		t.Fatalf("click launcher entry: %v", err)
	}
	tt.Frame()
	tab := application.workspaceSelectedTab()
	if tab == nil {
		t.Fatal("no selected tab")
	}
	pane := tab.dataPeek().Panes[tab.focusedPaneID()]
	if pane == nil || pane.Content == nil || pane.Content.Kind != contentMaidCafeCloud {
		t.Fatalf("launcher mounted %+v", pane)
	}
}

func TestCloudPageSignedOut(s *testing.T) {
	backend := newFakeBackend(s)
	application, tt, _, _ := unlockedCloudApp(s, backend, false)
	application.openAuxPage("maidcafe-cloud")
	tt.Frame()
	if !tt.HasText("Sign in to MaidCafe Cloud") || !tt.HasText("Sign in with Solarpass") {
		s.Fatalf("signed-out cloud page missing CTA: %q", tt.Texts())
	}
	// The workspace bell shows a sign-in hint when signed out.
	if err := tt.Click("Notifications · sign in to view"); err != nil {
		s.Fatalf("open notifications signed out: %v", err)
	}
	tt.Frame()
	if !tt.HasText("Sign in with Solarpass to receive Metoer notifications") {
		s.Fatalf("signed-out notification hint missing: %q", tt.Texts())
	}
	if got := len(backend.requestsMatching(http.MethodGet, "/metoer/")); got != 0 {
		s.Fatalf("signed-out app fetched Metoer %d times", got)
	}
	noUntracked(s, tt)
}

func TestNativeSignInGateCardSignsIn(t *testing.T) {
	backend := newFakeBackend(t)
	application, tt, secrets, _ := unlockedCloudApp(t, backend, false)
	application.openAuxPage("maidcafe-cloud")
	tt.Frame()
	if err := tt.Click("Sign in with Solarpass"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("MaidKit") ||
		!tt.HasText("Sign in with Solarpass to connect MaidCafe Cloud, notifications and vault sync.") ||
		!tt.HasText("Your SSH vault stays on this device.") ||
		!tt.HasText("Continue with Solar Network") || !tt.HasText("Not now") {
		t.Fatalf("sign-in card missing copy: %q", tt.Texts())
	}

	var gotCfg oauth.Config
	application.cloud.auth.NativeAuthorize = func(ctx context.Context, cfg oauth.Config) (oauth.Code, error) {
		gotCfg = cfg
		return oauth.Code{Value: "auth-code", Verifier: "pkce-verifier", RedirectURI: cfg.RedirectURI}, nil
	}
	if err := tt.Click("Continue with Solar Network"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		return application.cloud.signedIn.Peek() && application.cloud.user.Peek().Name == "Alice"
	}, "native sign-in completion")
	if gotCfg.AuthorizationEndpoint != backend.URL+"/oauth/authorize" ||
		gotCfg.ClientID != cloud.MaidKitClientID || gotCfg.RedirectURI != application.cloud.auth.RedirectURI() ||
		len(gotCfg.Scopes) != 1 || gotCfg.Scopes[0] != "*" {
		t.Fatalf("native config = %+v", gotCfg)
	}
	if !secrets.has(cloud.SessionSecretKey) {
		t.Fatal("session was not stored in the secret store")
	}
	posts := backend.requestsMatching(http.MethodPost, "/oauth/token")
	if len(posts) != 1 {
		t.Fatalf("token exchanges = %d, want 1", len(posts))
	}
	form, err := url.ParseQuery(posts[0].Body)
	if err != nil {
		t.Fatal(err)
	}
	if form.Get("grant_type") != "authorization_code" || form.Get("code") != "auth-code" ||
		form.Get("code_verifier") != "pkce-verifier" || form.Get("client_id") != cloud.MaidKitClientID ||
		form.Get("redirect_uri") != application.cloud.auth.RedirectURI() || form.Has("client_secret") {
		t.Fatalf("token form = %v", form)
	}
	waitFor(t, tt, func() bool { return len(application.cloud.workspaces.Peek()) == 1 }, "workspaces loaded")
	if !tt.HasText("Alice") || !tt.HasText("@alice") {
		t.Fatalf("signed-in page missing account: %q", tt.Texts())
	}
}

func TestSignInCancelRetryAndDialogClose(t *testing.T) {
	backend := newFakeBackend(t)
	application, tt, secrets, _ := unlockedCloudApp(t, backend, false)
	application.openAuxPage("maidcafe-cloud")
	tt.Frame()
	if err := tt.Click("Sign in with Solarpass"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	// Dismissing the system sign-in sheet leaves the card open with no error.
	application.cloud.auth.NativeAuthorize = func(ctx context.Context, cfg oauth.Config) (oauth.Code, error) {
		return oauth.Code{}, oauth.ErrCanceled
	}
	if err := tt.Click("Continue with Solar Network"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return !application.cloud.signInBusy.Peek() }, "sheet dismissal settles")
	if !application.cloud.signInOpen.Peek() || application.cloud.signInError.Peek() != "" {
		t.Fatalf("after dismissal open=%v error=%q", application.cloud.signInOpen.Peek(), application.cloud.signInError.Peek())
	}
	if secrets.has(cloud.SessionSecretKey) {
		t.Fatal("dismissed sign-in stored a session")
	}

	// A failure lands inline above the button; the button retries.
	application.cloud.auth.NativeAuthorize = func(ctx context.Context, cfg oauth.Config) (oauth.Code, error) {
		return oauth.Code{}, fmt.Errorf("Solarpass is unavailable")
	}
	if err := tt.Click("Continue with Solar Network"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return tt.HasText("Solarpass is unavailable") }, "sign-in error card")
	if application.cloud.signedIn.Peek() {
		t.Fatal("failed sign-in should stay signed out")
	}

	// Cancelling an in-flight sign-in cancels the flow and closes the dialog.
	started := make(chan struct{})
	application.cloud.auth.NativeAuthorize = func(ctx context.Context, cfg oauth.Config) (oauth.Code, error) {
		close(started)
		<-ctx.Done()
		return oauth.Code{}, ctx.Err()
	}
	if err := tt.Click("Continue with Solar Network"); err != nil {
		t.Fatal(err)
	}
	<-started
	tt.Frame()
	if !tt.HasText("Signing in…") {
		t.Fatalf("busy label missing: %q", tt.Texts())
	}
	if err := tt.Click("Cancel sign-in"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if application.cloud.signInOpen.Peek() || application.cloud.signInBusy.Peek() || application.cloud.signInError.Peek() != "" {
		t.Fatalf("after cancel open=%v busy=%v error=%q",
			application.cloud.signInOpen.Peek(), application.cloud.signInBusy.Peek(), application.cloud.signInError.Peek())
	}

	// Closing the dialog while signing in leaves the flow to finish.
	application.cloud.openSignIn()
	tt.Frame()
	started2 := make(chan struct{})
	release := make(chan struct{})
	application.cloud.auth.NativeAuthorize = func(ctx context.Context, cfg oauth.Config) (oauth.Code, error) {
		close(started2)
		select {
		case <-release:
			return oauth.Code{Value: "auth-code", Verifier: "v", RedirectURI: cfg.RedirectURI}, nil
		case <-ctx.Done():
			return oauth.Code{}, ctx.Err()
		}
	}
	if err := tt.Click("Continue with Solar Network"); err != nil {
		t.Fatal(err)
	}
	<-started2
	tt.Frame()
	application.cloud.closeSignInDialog()
	tt.Frame()
	close(release)
	waitFor(t, tt, func() bool {
		return application.cloud.signedIn.Peek() && application.cloud.user.Peek().Name == "Alice"
	}, "sign-in completion after closing dialog")
	if !secrets.has(cloud.SessionSecretKey) {
		t.Fatal("session was not stored in the secret store")
	}
}

func TestNotificationsBellFeedAndActionURI(t *testing.T) {
	backend := newFakeBackend(t)
	backend.metoerUnread = 120
	application, tt, _, _ := unlockedCloudApp(t, backend, true)
	waitFor(t, tt, func() bool { return application.cloud.unread.Peek() == 120 }, "unread count")
	if !tt.HasText("99+") {
		t.Fatalf("badge missing: %q", tt.Texts())
	}
	if err := tt.Click("Notifications"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		return tt.HasText("CPU alarm") && tt.HasText("edge-1") && tt.HasText("CPU usage above threshold")
	}, "notification feed")
	if err := tt.Click("CPU alarm"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := tt.OpenedURLs(); len(got) != 1 || got[0] != "https://example.com/alerts/1" {
		t.Fatalf("opened URLs = %q", got)
	}
	if err := tt.Click("Mark all read"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		return application.cloud.unread.Peek() == 0 && len(backend.requestsMatching(http.MethodPost, "/metoer/notifications/all/read")) == 1
	}, "mark all read")
	if tt.HasText("99+") {
		t.Fatalf("badge should be gone after mark all read: %q", tt.Texts())
	}

	// Error state with retry.
	backend.mu.Lock()
	backend.metoerError = true
	backend.mu.Unlock()
	if err := tt.Click("Refresh notifications"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return tt.HasText("Retry notifications") }, "notification retry")
	backend.mu.Lock()
	backend.metoerError = false
	backend.mu.Unlock()
	if err := tt.Click("Retry notifications"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return tt.HasText("CPU alarm") }, "feed after retry")
	noUntracked(t, tt)
}

func TestSettingsSolarAccountHealthAndPreferences(t *testing.T) {
	backend := newFakeBackend(t)
	backend.workspaces = []map[string]any{
		{"id": "ws1", "slug": "main", "name": "Main"},
		{"id": "ws2", "slug": "team", "name": "Team"},
	}
	application, tt, secrets, store := unlockedCloudApp(t, backend, true)
	tt.Resize(1600, 1600)
	tt.Frame()
	application.openAuxPage("settings")
	application.settingsTab.Set("solar")
	tt.Frame()
	waitFor(t, tt, func() bool {
		return tt.HasText("Alice") && tt.HasText("@alice") && tt.HasText("Alarms") && tt.HasText("alarm · Silent") &&
			len(application.cloud.workspaces.Peek()) == 2
	}, "solar account and topics")
	if !tt.HasText("Push notifications are unavailable for self-hosted MaidCafe clouds") {
		t.Fatalf("push unavailable note missing: %q", tt.Texts())
	}

	// Cloud URL validation and persistence.
	if application.applyCloudURLSetting("http://remote.example") {
		t.Fatal("non-loopback http cloud URL should be rejected")
	}
	if application.cloud.urlError.Peek() == "" {
		t.Fatal("expected URL validation error")
	}
	if application.applyCloudURLSetting(backend.URL+"/") == false {
		t.Fatalf("valid URL rejected: %s", application.cloud.urlError.Peek())
	}
	if got := store.values[settings.KeyMaidCafeCloudURL]; got != backend.URL {
		t.Fatalf("stored cloud URL = %v", got)
	}
	// Workspaces come from the Valve API and the settings selector persists the pick.
	if len(backend.requestsMatching(http.MethodGet, "/valve/workspaces")) == 0 {
		t.Fatal("workspaces were not fetched over the API")
	}
	if got := store.values[settings.KeyMaidCafeWorkspaceID]; got != "ws1" {
		t.Fatalf("stored workspace id = %v", got)
	}
	if err := tt.Click("Workspace"); err != nil {
		t.Fatalf("open workspace selector: %v", err)
	}
	tt.Frame()
	if err := tt.Click("Team"); err != nil {
		t.Fatalf("choose workspace: %v", err)
	}
	waitFor(t, tt, func() bool {
		return application.cloud.workspaceID.Peek() == "ws2" &&
			store.values[settings.KeyMaidCafeWorkspaceID] == "ws2"
	}, "workspace selection persisted")

	// Check cloud health.
	tt.Frame()
	if err := tt.Click("Check cloud health"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		return tt.HasText("Cloud reachable · ok") && len(backend.requestsMatching(http.MethodGet, "/health")) >= 1
	}, "cloud health")

	// Change topic preference and reset it.
	application.cloud.setTopicPreference("alarm", 2)
	waitFor(t, tt, func() bool {
		return len(backend.requestsMatching(http.MethodPut, "/api/notification-preferences/alarm")) == 1
	}, "preference update")
	waitFor(t, tt, func() bool { return tt.HasText("alarm · Reject") }, "preference reflected")
	tt.Scroll(ui.Point{X: 800, Y: 800}, 0, 900)
	tt.Frame()
	if err := tt.Click("Reset alarm preference"); err != nil {
		t.Fatal(err)
	}
	tt.Scroll(ui.Point{X: 800, Y: 800}, 0, -900)
	tt.Frame()
	waitFor(t, tt, func() bool {
		return len(backend.requestsMatching(http.MethodDelete, "/api/notification-preferences/alarm")) == 1 &&
			tt.HasText("alarm · Normal")
	}, "preference reset")

	// Open MaidCafe Cloud button navigates to the cloud tab.
	if err := tt.Click("Open MaidCafe Cloud"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	selected := application.workspaceSelectedTab()
	if selected == nil || selected.ID != "maidcafe-cloud" {
		t.Fatalf("selected tab = %+v", selected)
	}
	// Sign out clears the session and volatile cloud state.
	application.cloud.signOut()
	tt.Frame()
	if application.cloud.signedIn.Peek() || secrets.has(cloud.SessionSecretKey) ||
		len(application.cloud.daemons.Peek()) != 0 {
		t.Fatalf("sign out did not clear state: signedIn=%v session=%v daemons=%d",
			application.cloud.signedIn.Peek(), secrets.has(cloud.SessionSecretKey),
			len(application.cloud.daemons.Peek()))
	}
	noUntracked(t, tt)
}

func TestCloudSyncBindingAndConflictResolution(t *testing.T) {
	remoteArchive := makeTestArchive(t, "pw", "remote-box")
	backend := newFakeBackend(t)
	backend.syncRevision = 1
	backend.syncContent = remoteArchive
	backend.blobs = []map[string]any{{"blob_id": "blob-1", "current_revision": 1}}

	application, tt, _, _ := unlockedCloudApp(t, backend, true)
	// Give the local vault a server so a later conflict has two sides.
	cred := model.NewPasswordCredential("pw")
	if _, err := application.store.CreateServer(application.ctx, model.ServerDraft{
		Name: "local-box", Host: "10.0.0.1", Port: 22, Username: "root",
		Credential: &cred, ConnectionType: model.ConnectionSSH,
	}); err != nil {
		t.Fatal(err)
	}
	application.refreshData()
	tt.Resize(1600, 1800)
	tt.Frame()
	application.openAuxPage("settings")
	application.settingsTab.Set("storage")
	application.cloud.loadSyncConfig()
	tt.Frame()
	if !tt.HasText("Cloud sync") || !tt.HasText("Bind this vault to a cloud workspace") {
		t.Fatalf("cloud sync card missing: %q", tt.Texts())
	}
	// List blobs from Flywheel and attach existing blob with pending download.
	if err := tt.Click("Load blobs"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		return len(application.cloud.syncBlobs.Peek()) == 1 && application.cloud.syncBlobs.Peek()[0].ID == "blob-1"
	}, "blobs listed")
	application.cloud.syncBindWorkspace.Set("ws1")
	application.cloud.chooseSyncBlob("blob-1")
	tt.Frame()
	if err := tt.Click("Enable cloud sync"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	cfg, err := cloud.LoadCloudSyncConfig(application.cloud.secrets, application.vaultPath)
	if err != nil || cfg == nil || cfg.BlobID != "blob-1" || !cfg.PendingDownload {
		t.Fatalf("cloud sync config = %+v err=%v", cfg, err)
	}
	if !tt.HasText("Sync now") || !tt.HasText("Cloud sync enabled") {
		t.Fatalf("bound card missing: %q", tt.Texts())
	}
	// Sync now downloads the pending remote vault.
	if err := tt.Click("Sync now"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		return tt.HasText("Downloaded remote vault") || tt.HasText("Cloud sync: Downloaded remote vault")
	}, "pending download sync")
	names := map[string]bool{}
	for _, srv := range application.servers.Peek() {
		names[srv.Name] = true
	}
	if !names["remote-box"] {
		t.Fatalf("remote archive not imported: %+v", names)
	}
	cfg, _ = cloud.LoadCloudSyncConfig(application.cloud.secrets, application.vaultPath)
	if cfg == nil || cfg.Revision != 1 || cfg.PendingDownload {
		t.Fatalf("config after download = %+v", cfg)
	}

	// Force a conflict: remote revision 3 holds the same server record with
	// the same timestamp but a different name.
	remote2 := makeConflictArchive(t, application, "pw", "remote-wins")
	backend.mu.Lock()
	backend.syncRevision = 3
	backend.syncContent = remote2
	backend.mu.Unlock()
	cfg, _ = cloud.LoadCloudSyncConfig(application.cloud.secrets, application.vaultPath)
	cfg.Revision = 1
	if err := cloud.SaveCloudSyncConfig(application.cloud.secrets, application.vaultPath, cfg); err != nil {
		t.Fatal(err)
	}
	application.cloud.loadSyncConfig()
	tt.Frame()
	if err := tt.Click("Sync now"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return tt.HasText("Cloud sync conflict") }, "conflict dialog")
	if err := tt.Click("Download remote"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		return application.cloud.syncAction.Peek() != "" &&
			len(backend.requestsMatching(http.MethodGet, "/blobs/blob-1/content")) >= 2
	}, "conflict resolved by downloading remote")
	names = map[string]bool{}
	for _, srv := range application.servers.Peek() {
		names[srv.Name] = true
	}
	if !names["remote-wins"] {
		t.Fatalf("remote conflict archive not imported: %+v", names)
	}

	// Second conflict resolved by overwriting remote with local data.
	remote3 := makeConflictArchive(t, application, "pw", "remote-loses")
	backend.mu.Lock()
	backend.syncRevision = 5
	backend.syncContent = remote3
	backend.mu.Unlock()
	cfg, _ = cloud.LoadCloudSyncConfig(application.cloud.secrets, application.vaultPath)
	cfg.Revision = 1
	if err := cloud.SaveCloudSyncConfig(application.cloud.secrets, application.vaultPath, cfg); err != nil {
		t.Fatal(err)
	}
	application.cloud.loadSyncConfig()
	tt.Frame()
	if err := tt.Click("Sync now"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return tt.HasText("Cloud sync conflict") }, "second conflict dialog")
	beforeUploads := backend.syncUploads
	if err := tt.Click("Overwrite remote"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		return backend.syncUploads == beforeUploads+1 && application.cloud.syncAction.Peek() != ""
	}, "conflict resolved by overwriting remote")
	if application.cloud.syncAction.Peek() == "" || strings.Contains(application.cloud.syncAction.Peek(), "Downloaded") {
		t.Fatalf("overwrite action = %q", application.cloud.syncAction.Peek())
	}
	backend.mu.Lock()
	uploaded := backend.syncContent
	backend.mu.Unlock()
	if strings.Contains(uploaded, "remote-loses") {
		t.Fatal("overwrite upload kept remote name")
	}
	noUntracked(t, tt)
}

func TestCloudRelayedTerminalAndErrors(t *testing.T) {
	backend := newFakeBackend(t)
	// Upgrade the fake server for WebSocket relay handshakes at the same path.
	token := maidcafe.TerminalToken("sess1.tick1")
	upgrader := websocketUpgrader(token)
	baseHandler := backend.srv.Config.Handler
	relay := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/daemons/d1/terminal" && r.Method == http.MethodGet {
			if r.Header.Get("Upgrade") == "" {
				baseHandler.ServeHTTP(w, r)
				return
			}
			upgrader(w, r)
			return
		}
		baseHandler.ServeHTTP(w, r)
	}))
	defer relay.Close()
	backend.URL = relay.URL

	application, tt, _, store := unlockedCloudApp(t, backend, false)
	// Point the app at the relay server now (the app was built on the base
	// URL, which the multiplexer above wraps).
	store.values[settings.KeyMaidCafeCloudURL] = relay.URL
	application.setStringSetting(settings.KeyMaidCafeCloudURL, relay.URL)
	// Signed out relay fails with a descriptive error.
	srv, err := application.store.CreateServer(application.ctx, model.ServerDraft{
		Name: "relay-box", Host: "127.0.0.1", Port: 8747, Username: "daemon",
		ConnectionType:           model.ConnectionMaidCafe,
		MaidCafeTerminalViaCloud: true,
		MaidCafeDaemonID:         "d1",
		MaidCafeTerminalUser:     "alice",
	})
	if err != nil {
		t.Fatal(err)
	}
	application.refreshData()
	if _, _, err := application.maidcafeTargetFor(srv); err == nil || !strings.Contains(err.Error(), "Solarpass") {
		t.Fatalf("signed-out relay error = %v", err)
	}
	// Missing daemon id also fails descriptively.
	missing, err := application.store.CreateServer(application.ctx, model.ServerDraft{
		Name: "relay-missing", Host: "127.0.0.1", Port: 8747, Username: "daemon",
		ConnectionType: model.ConnectionMaidCafe, MaidCafeTerminalViaCloud: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := application.maidcafeTargetFor(missing); err == nil || !strings.Contains(err.Error(), "daemon ID") {
		t.Fatalf("missing daemon id error = %v", err)
	}

	// Sign in and connect through the relay.
	seedCloudSession(t, application.cloud.secrets)
	application.cloud.onUnlock()
	tt.Frame()
	target, probe, err := application.maidcafeTargetFor(srv)
	if err != nil {
		t.Fatal(err)
	}
	if !target.IsRelayed() || target.DaemonID != "d1" || target.SessionID != "sess1" ||
		target.Ticket != "tick1" || target.BaseURL != relay.URL || probe != "" {
		t.Fatalf("relayed target = %+v probe=%q", target, probe)
	}
	backend.mu.Lock()
	req := backend.terminalReq
	backend.mu.Unlock()
	if req["user"] != "alice" || req["cols"] != float64(120) || req["rows"] != float64(36) {
		t.Fatalf("ticket request body = %+v", req)
	}

	application.connectServer(srv)
	tt.Resize(1600, 1600)
	tt.Frame()
	waitFor(t, tt, func() bool {
		sess := application.sessionByID(application.activeSession.Peek())
		return sess != nil && sess.ready.Peek()
	}, "relayed terminal ready")
	sess := application.sessionByID(application.activeSession.Peek())
	if sess == nil || sess.daemonConn == nil {
		t.Fatalf("relayed session = %+v", sess)
	}
	waitFor(t, tt, func() bool {
		return sess.term != nil && strings.Contains(sess.term.Text(), "relayed-banner")
	}, "relayed terminal output")
	application.closeSession(sess.ID)
	tt.Frame()
}

func TestCloudLockClearsVolatileKeepsSession(t *testing.T) {
	backend := newFakeBackend(t)
	application, tt, secrets, _ := unlockedCloudApp(t, backend, true)
	waitFor(t, tt, func() bool {
		return len(application.cloud.daemons.Peek()) == 1 && application.cloud.user.Peek().Name == "Alice"
	}, "cloud data loaded")
	application.Lock()
	tt.Frame()
	if application.cloud.signedIn.Peek() || len(application.cloud.daemons.Peek()) != 0 ||
		application.cloud.user.Peek().Name != "" || application.cloud.unread.Peek() != 0 {
		t.Fatalf("cloud volatile state not cleared on lock: daemons=%d user=%+v",
			len(application.cloud.daemons.Peek()), application.cloud.user.Peek())
	}
	if !secrets.has(cloud.SessionSecretKey) {
		t.Fatal("device session should stay in the secret store after lock")
	}
}

func TestCloudSyncEnableNewBlobUpload(t *testing.T) {
	backend := newFakeBackend(t)
	backend.blobs = nil
	backend.syncRevision = 0
	application, tt, _, _ := unlockedCloudApp(t, backend, true)
	tt.Resize(1600, 1800)
	tt.Frame()
	application.openAuxPage("settings")
	application.settingsTab.Set("storage")
	application.cloud.loadSyncConfig()
	tt.Frame()
	application.cloud.syncBindWorkspace.Set("ws1")
	application.cloud.bindNewBlob()
	tt.Frame()
	if application.cloud.syncBindBlob.Peek() == "" {
		t.Fatal("new blob id not generated")
	}
	if err := tt.Click("Enable cloud sync"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	cfg, _ := cloud.LoadCloudSyncConfig(application.cloud.secrets, application.vaultPath)
	if cfg == nil || cfg.PendingDownload {
		t.Fatalf("new blob binding = %+v", cfg)
	}
	if err := tt.Click("Sync now"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		return backend.syncUploads == 1 && tt.HasText("Cloud sync: Uploaded local vault (revision 1)")
	}, "new blob upload")
	// Disable clears the binding from the secret store.
	if err := tt.Click("Disable sync"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	cfg, _ = cloud.LoadCloudSyncConfig(application.cloud.secrets, application.vaultPath)
	if cfg != nil {
		t.Fatalf("config after disable = %+v", cfg)
	}
}

func websocketUpgrader(token string) func(http.ResponseWriter, *http.Request) {
	upgrader := websocket.Upgrader{Subprotocols: []string{token}}
	return func(w http.ResponseWriter, r *http.Request) {
		ws, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer ws.Close()
		_ = ws.WriteMessage(websocket.TextMessage, []byte(`{"type":"hello","version":"v1"}`))
		_ = ws.WriteMessage(websocket.BinaryMessage, []byte("relayed-banner\r\n"))
		for {
			if _, _, err := ws.ReadMessage(); err != nil {
				return
			}
		}
	}
}
