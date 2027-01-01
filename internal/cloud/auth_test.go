package cloud

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type memSecrets struct {
	mu   sync.Mutex
	data map[string][]byte
}

func (m *memSecrets) Get(key string) ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]byte(nil), m.data[key]...), nil
}
func (m *memSecrets) Set(key string, value []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.data == nil {
		m.data = map[string][]byte{}
	}
	m.data[key] = append([]byte(nil), value...)
	return nil
}
func (m *memSecrets) Delete(key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.data, key)
	return nil
}

func TestAuthDiscoveryDeviceFlowAndRefresh(t *testing.T) {
	var refreshCount atomic.Int32
	var mu sync.Mutex
	var serverURL string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/.well-known/openid-configuration":
			_ = json.NewEncoder(w).Encode(map[string]string{
				"authorization_endpoint":        serverURL + "/oauth/authorize",
				"token_endpoint":                serverURL + "/oauth/token",
				"device_authorization_endpoint": serverURL + "/oauth/device",
			})
		case "/oauth/device":
			_ = r.ParseForm()
			if r.Form.Get("client_id") != MaidKitClientID {
				http.Error(w, "bad client", http.StatusBadRequest)
				return
			}
			_, _ = w.Write([]byte(`{"device_code":"dev","user_code":"ABCD-EFGH","verification_uri":"https://verify.example","verification_uri_complete":"https://verify.example/?code=ABCD-EFGH","expires_in":600,"interval":1}`))
		case "/oauth/token":
			_ = r.ParseForm()
			if r.Form.Get("grant_type") == "urn:ietf:params:oauth:grant-type:device_code" {
				mu.Lock()
				mu.Unlock()
				if calls := refreshCount.Load(); calls == 0 {
					w.WriteHeader(http.StatusBadRequest)
					_, _ = w.Write([]byte(`{"error":"authorization_pending"}`))
					return
				}
				_, _ = w.Write([]byte(`{"access_token":"acc","refresh_token":"ref","expires_in":3600}`))
				return
			}
			if r.Form.Get("grant_type") == "refresh_token" {
				refreshCount.Add(1)
				_, _ = w.Write([]byte(`{"access_token":"acc2","refresh_token":"ref2","expires_in":3600}`))
				return
			}
			http.Error(w, "bad grant", http.StatusBadRequest)
		case "/stargate/accounts/me":
			if r.Header.Get("Authorization") != "Bearer acc2" {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"error":"expired"}`))
				return
			}
			_, _ = w.Write([]byte(`{"name":"alice","nick":"Alice","profile":{"picture":{"storage_url":"https://cdn/avatar.png"}}}`))
		case "/valve/workspaces":
			if r.Header.Get("Authorization") != "Bearer acc2" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_, _ = w.Write([]byte(`{"data":[{"id":"ws1","slug":"main","name":"Main"}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	serverURL = srv.URL

	secrets := &memSecrets{}
	auth := NewAuthClient(srv.URL, secrets)
	flow, err := auth.BeginDeviceFlow(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if flow.UserCode != "ABCD-EFGH" || flow.VerificationURIComplete == "" || flow.Interval != time.Second {
		t.Fatalf("flow = %+v", flow)
	}
	if _, err := flow.Poll(context.Background()); err != ErrAuthorizationPending {
		t.Fatalf("first poll = %v", err)
	}
	refreshCount.Store(1)
	session, err := flow.Poll(context.Background())
	if err != nil || session.AccessToken != "acc" {
		t.Fatalf("poll = %+v err=%v", session, err)
	}
	if !auth.SignedIn() || auth.Session().RefreshToken != "ref" {
		t.Fatalf("session = %+v", auth.Session())
	}
	// Load from secret store.
	auth2 := NewAuthClient(srv.URL, secrets)
	if err := auth2.LoadSession(); err != nil || !auth2.SignedIn() {
		t.Fatalf("load = %v signed=%v", err, auth2.SignedIn())
	}
	// Force expiry so authorized request refreshes once and retries, sharing one refresh.
	auth.mu.Lock()
	auth.session.ExpiresAt = time.Now().Add(-time.Second)
	auth.mu.Unlock()
	user, err := auth.CurrentUser(context.Background())
	if err != nil || user.Name != "Alice" || user.Handle != "@alice" || user.AvatarURL != "https://cdn/avatar.png" {
		t.Fatalf("user = %+v err=%v", user, err)
	}
	if refreshCount.Load() != 2 {
		t.Fatalf("refresh count = %d", refreshCount.Load())
	}
	workspaces, err := auth.Workspaces(context.Background())
	if err != nil || len(workspaces) != 1 || workspaces[0].ID != "ws1" {
		t.Fatalf("workspaces = %+v err=%v", workspaces, err)
	}

	// Authorization URL carries PKCE + state.
	verifier, challenge, err := GeneratePKCE()
	if err != nil || verifier == "" || challenge == "" {
		t.Fatalf("pkce = %q %q %v", verifier, challenge, err)
	}
	cfg, _ := auth.Discovery(context.Background())
	url := auth.AuthorizationURL(cfg, MaidKitRedirectURI, "st", challenge)
	for _, want := range []string{"response_type=code", "client_id=maidkit", "code_challenge_method=S256", "state=st"} {
		if !strings.Contains(url, want) {
			t.Errorf("auth url %q missing %q", url, want)
		}
	}

	// Invalid refresh drops the session.
	auth.mu.Lock()
	auth.session.RefreshToken = "bad"
	auth.session.ExpiresAt = time.Now().Add(-time.Second)
	auth.mu.Unlock()
	srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/.well-known/openid-configuration" {
			_ = json.NewEncoder(w).Encode(map[string]string{"authorization_endpoint": serverURL + "/oauth/authorize", "token_endpoint": serverURL + "/oauth/token"})
			return
		}
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"invalid_grant"}`))
	})
	if _, err := auth.AccessToken(context.Background()); err == nil {
		t.Fatal("expected refresh rejection")
	}
	if auth.SignedIn() {
		t.Fatal("session should be cleared after rejected refresh")
	}
}

func TestDeviceFlowErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == ".well-known/openid-configuration" || r.URL.Path == "/.well-known/openid-configuration" {
			_ = json.NewEncoder(w).Encode(map[string]string{
				"authorization_endpoint": "https://x/auth", "token_endpoint": "https://x/token", "device_authorization_endpoint": "https://x/device",
			})
			return
		}
	}))
	defer srv.Close()
	srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/.well-known/openid-configuration":
			_ = json.NewEncoder(w).Encode(map[string]string{
				"authorization_endpoint": srv.URL + "/oauth/authorize", "token_endpoint": srv.URL + "/oauth/token", "device_authorization_endpoint": srv.URL + "/oauth/device",
			})
		case "/oauth/device":
			_, _ = w.Write([]byte(`{"device_code":"dev","user_code":"CODE","verification_uri":"https://verify","expires_in":600,"interval":1}`))
		case "/oauth/token":
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":"access_denied"}`))
		}
	})
	auth := NewAuthClient(srv.URL, &memSecrets{})
	flow, err := auth.BeginDeviceFlow(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := flow.Poll(context.Background()); err != ErrAccessDenied {
		t.Fatalf("poll = %v", err)
	}
	if auth.SignedIn() {
		t.Fatal("should stay signed out")
	}
}
