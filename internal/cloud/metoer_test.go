package cloud

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestMetoerClientRequests(t *testing.T) {
	var paths []string
	var authHeaders []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.Method+" "+r.URL.RequestURI())
		authHeaders = append(authHeaders, r.Header.Get("Authorization"))
		switch r.URL.Path {
		case "/metoer/notifications":
			if r.URL.Query().Get("app") != MetoerAppID || r.URL.Query().Get("take") != "20" || r.URL.Query().Get("unmark") != "true" {
				http.Error(w, "bad query", http.StatusBadRequest)
				return
			}
			w.Header().Set("X-Total", "42")
			_, _ = w.Write([]byte(`[{"id":"n1","account_id":"a1","topic":"daemon.disconnected","title":"Daemon went offline","subtitle":"prod","content":"Body","meta":{"action_uri":"https://example/x"},"viewed_at":null,"created_at":"2026-01-01T00:00:00Z"}]`))
		case "/metoer/notifications/count":
			_, _ = w.Write([]byte(`9`))
		case "/metoer/notifications/all/read":
			_, _ = w.Write([]byte(`{}`))
		case "/metoer/notifications/subscription":
			if r.Method == "GET" {
				_, _ = w.Write([]byte(`[{"id":"s1","account_id":"a1","device_id":"dev","device_token":"tok","provider":1,"device_name":"Laptop","is_activated":true,"count_delivered":3,"created_at":"2026-01-01T00:00:00Z"}]`))
				return
			}
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["device_id"] != "dev" || body["provider"].(float64) != 1 || body["app_id"] != MetoerAppID {
				http.Error(w, "bad sub", http.StatusBadRequest)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		case "/metoer/notifications/subscription/s1":
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	secrets := &memSecrets{}
	auth := NewAuthClient(srv.URL, secrets)
	auth.mu.Lock()
	auth.session = &Session{AccessToken: "acc", ExpiresAt: time.Now().Add(time.Hour)}
	auth.mu.Unlock()
	client := NewMetoerClient(srv.URL, auth)
	items, total, err := client.ListNotifications(context.Background(), 20, 0, true)
	if err != nil {
		t.Fatal(err)
	}
	if total != 42 || len(items) != 1 || items[0].Topic != "daemon.disconnected" || items[0].Meta["action_uri"] != "https://example/x" {
		t.Fatalf("items = %+v total=%d", items, total)
	}
	count, err := client.UnreadCount(context.Background())
	if err != nil || count != 9 {
		t.Fatalf("count = %d err=%v", count, err)
	}
	if err := client.MarkAllRead(context.Background()); err != nil {
		t.Fatal(err)
	}
	subs, err := client.ListSubscriptions(context.Background())
	if err != nil || len(subs) != 1 || subs[0].Provider != 1 || subs[0].DeviceName != "Laptop" {
		t.Fatalf("subs = %+v err=%v", subs, err)
	}
	if err := client.RegisterSubscription(context.Background(), PushSubscription{DeviceID: "dev", DeviceToken: "tok", Provider: 1, DeviceName: "Laptop"}); err != nil {
		t.Fatal(err)
	}
	if err := client.DeleteSubscription(context.Background(), "s1"); err != nil {
		t.Fatal(err)
	}
	if len(paths) < 5 || authHeaders[0] != "Bearer acc" {
		t.Fatalf("paths=%v auth=%v", paths, authHeaders)
	}
	for _, p := range paths {
		if !strings.Contains(p, "/metoer/") {
			t.Fatalf("unexpected path %q", p)
		}
	}
}
