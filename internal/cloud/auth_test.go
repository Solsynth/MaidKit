package cloud

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"src.solsynth.dev/islandui/iuf/oauth"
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

func TestAuthPKCENativeSignInRefreshAndAccount(t *testing.T) {
	var refreshCount atomic.Int32
	var mu sync.Mutex
	var tokenForm url.Values
	var serverURL string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/.well-known/openid-configuration":
			_ = json.NewEncoder(w).Encode(map[string]string{
				"authorization_endpoint": serverURL + "/oauth/authorize",
				"token_endpoint":         serverURL + "/oauth/token",
			})
		case "/oauth/token":
			_ = r.ParseForm()
			form := r.Form.Clone()
			switch form.Get("grant_type") {
			case "authorization_code":
				mu.Lock()
				tokenForm = form
				mu.Unlock()
				if form.Get("code") != "the-code" || form.Get("code_verifier") != "the-verifier" ||
					form.Get("client_id") != MaidKitClientID || form.Get("redirect_uri") == "" {
					http.Error(w, "bad token form", http.StatusBadRequest)
					return
				}
				if form.Has("client_secret") {
					http.Error(w, "public clients keep no secret", http.StatusBadRequest)
					return
				}
				_, _ = w.Write([]byte(`{"access_token":"acc","refresh_token":"ref","expires_in":3600}`))
			case "refresh_token":
				refreshCount.Add(1)
				_, _ = w.Write([]byte(`{"access_token":"acc2","refresh_token":"ref2","expires_in":3600}`))
			default:
				http.Error(w, "bad grant", http.StatusBadRequest)
			}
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
			_, _ = w.Write([]byte(`[{"id":"ws1","slug":"main","name":"Main"}]`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	serverURL = srv.URL

	secrets := &memSecrets{}
	auth := NewAuthClient(srv.URL, secrets)
	var got oauth.Config
	auth.NativeAuthorize = func(ctx context.Context, cfg oauth.Config) (oauth.Code, error) {
		got = cfg
		return oauth.Code{Value: "the-code", Verifier: "the-verifier", RedirectURI: cfg.RedirectURI}, nil
	}
	if err := auth.SignIn(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got.AuthorizationEndpoint != srv.URL+"/oauth/authorize" || got.ClientID != MaidKitClientID ||
		got.RedirectURI != auth.RedirectURI() || len(got.Scopes) != 1 || got.Scopes[0] != "*" {
		t.Fatalf("native config = %+v", got)
	}
	mu.Lock()
	form := tokenForm
	mu.Unlock()
	if form.Get("grant_type") != "authorization_code" || form.Has("client_secret") ||
		form.Get("code_verifier") != "the-verifier" || form.Get("code") != "the-code" {
		t.Fatalf("token form = %v", form)
	}
	if !auth.SignedIn() || auth.Session().RefreshToken != "ref" {
		t.Fatalf("session = %+v", auth.Session())
	}
	// Load from secret store.
	auth2 := NewAuthClient(srv.URL, secrets)
	if err := auth2.LoadSession(); err != nil || !auth2.SignedIn() {
		t.Fatalf("load = %v signed=%v", err, auth2.SignedIn())
	}
	// Force expiry so authorized requests refresh once and retry.
	auth.mu.Lock()
	auth.session.ExpiresAt = time.Now().Add(-time.Second)
	auth.mu.Unlock()
	user, err := auth.CurrentUser(context.Background())
	if err != nil || user.Name != "Alice" || user.Handle != "@alice" || user.AvatarURL != "https://cdn/avatar.png" {
		t.Fatalf("user = %+v err=%v", user, err)
	}
	if refreshCount.Load() != 1 {
		t.Fatalf("refresh count = %d", refreshCount.Load())
	}
	workspaces, err := auth.Workspaces(context.Background())
	if err != nil || len(workspaces) != 1 || workspaces[0].ID != "ws1" {
		t.Fatalf("workspaces = %+v err=%v", workspaces, err)
	}

	// The PKCE request carries S256, state and no client secret.
	pkce, err := oauth.NewPKCE()
	if err != nil {
		t.Fatal(err)
	}
	authURL, err := pkce.AuthorizationURL(oauth.Config{
		AuthorizationEndpoint: srv.URL + "/oauth/authorize",
		ClientID:              MaidKitClientID,
		RedirectURI:           MaidKitOAuthScheme,
		Scopes:                []string{"*"},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"response_type=code", "client_id=maidkit", "code_challenge_method=S256", "state="} {
		if !strings.Contains(authURL, want) {
			t.Errorf("auth url %q missing %q", authURL, want)
		}
	}
	if strings.Contains(authURL, "client_secret") {
		t.Errorf("auth url has a client secret: %q", authURL)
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

func TestPKCEBrowserFallback(t *testing.T) {
	var serverURL string
	var tokenForm url.Values
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/.well-known/openid-configuration":
			_ = json.NewEncoder(w).Encode(map[string]string{
				"authorization_endpoint": serverURL + "/oauth/authorize",
				"token_endpoint":         serverURL + "/oauth/token",
			})
		case "/oauth/token":
			_ = r.ParseForm()
			tokenForm = r.Form.Clone()
			_, _ = w.Write([]byte(`{"access_token":"acc","refresh_token":"ref","expires_in":3600}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	serverURL = srv.URL

	auth := NewAuthClient(srv.URL, &memSecrets{})
	var opened string
	auth.OpenURL = func(u string) error { opened = u; return nil }
	auth.WaitCallback = func(ctx context.Context, redirectURI, state string) (url.Values, error) {
		if redirectURI != auth.RedirectURI() {
			t.Errorf("redirect = %q, want %q", redirectURI, auth.RedirectURI())
		}
		return url.Values{"code": {"code-123"}, "state": {state}}, nil
	}
	if err := auth.SignIn(context.Background()); err != nil {
		t.Fatalf("SignIn: %v", err)
	}
	if opened == "" || !strings.Contains(opened, "code_challenge=") ||
		!strings.Contains(opened, "code_challenge_method=S256") || !strings.Contains(opened, "state=") ||
		strings.Contains(opened, "client_secret") {
		t.Fatalf("authorization url = %q", opened)
	}
	if tokenForm.Get("grant_type") != "authorization_code" || tokenForm.Get("code") != "code-123" ||
		tokenForm.Get("code_verifier") == "" || tokenForm.Has("client_secret") {
		t.Fatalf("token form = %v", tokenForm)
	}
	if sess := auth.Session(); sess == nil || sess.AccessToken != "acc" || sess.RefreshToken != "ref" {
		t.Fatalf("session = %+v", sess)
	}
}

func TestPKCEBrowserRejectsBadState(t *testing.T) {
	var serverURL string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/.well-known/openid-configuration" {
			_ = json.NewEncoder(w).Encode(map[string]string{
				"authorization_endpoint": serverURL + "/oauth/authorize",
				"token_endpoint":         serverURL + "/oauth/token",
			})
			return
		}
		t.Errorf("unexpected request after state mismatch: %s %s", r.Method, r.URL)
		http.NotFound(w, r)
	}))
	defer srv.Close()
	serverURL = srv.URL

	auth := NewAuthClient(srv.URL, &memSecrets{})
	auth.OpenURL = func(string) error { return nil }
	auth.WaitCallback = func(ctx context.Context, redirectURI, state string) (url.Values, error) {
		return url.Values{"code": {"code-123"}, "state": {"wrong-state"}}, nil
	}
	err := auth.SignIn(context.Background())
	if !errors.Is(err, oauth.ErrInvalidRequest) {
		t.Fatalf("SignIn error = %v, want ErrInvalidRequest", err)
	}
	if auth.SignedIn() {
		t.Fatal("bad state should not sign in")
	}
}

func TestPKCEBrowserErrorParam(t *testing.T) {
	var serverURL string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/.well-known/openid-configuration" {
			_ = json.NewEncoder(w).Encode(map[string]string{
				"authorization_endpoint": serverURL + "/oauth/authorize",
				"token_endpoint":         serverURL + "/oauth/token",
			})
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()
	serverURL = srv.URL

	auth := NewAuthClient(srv.URL, &memSecrets{})
	auth.OpenURL = func(string) error { return nil }
	auth.WaitCallback = func(ctx context.Context, redirectURI, state string) (url.Values, error) {
		return url.Values{"error": {"access_denied"}, "error_description": {"The user declined"}, "state": {state}}, nil
	}
	if err := auth.SignIn(context.Background()); err == nil || !strings.Contains(err.Error(), "The user declined") {
		t.Fatalf("SignIn error = %v", err)
	}
}

func TestDeepLinkCallbackFeedsWaitingSignIn(t *testing.T) {
	auth := NewAuthClient("https://api.example.test", &memSecrets{})
	auth.HandleCallbackURL("maidkit://oauth/callback?code=link-code&state=xyz")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	values, err := auth.defaultWaitCallback(ctx, MaidKitOAuthScheme, "xyz")
	if err != nil {
		t.Fatal(err)
	}
	if values.Get("code") != "link-code" || values.Get("state") != "xyz" {
		t.Fatalf("callback values = %v", values)
	}
	// A link of another scheme is ignored.
	auth.HandleCallbackURL("other://oauth/callback?code=nope")
	ctx2, cancel2 := context.WithCancel(context.Background())
	cancel2()
	if _, err := auth.defaultWaitCallback(ctx2, MaidKitOAuthScheme, "xyz"); !errors.Is(err, context.Canceled) {
		t.Fatalf("foreign scheme reached the callback channel: %v", err)
	}
}

func TestPKCENativeCancelAndFailure(t *testing.T) {
	auth := NewAuthClient("https://api.example.test", &memSecrets{})
	auth.HTTP = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.Method == http.MethodGet && r.URL.Path == "/.well-known/openid-configuration" {
			return jsonResponse(http.StatusOK, `{"authorization_endpoint":"https://auth.example.test/authorize","token_endpoint":"https://auth.example.test/token"}`), nil
		}
		t.Errorf("unexpected request: %s %s", r.Method, r.URL)
		return jsonResponse(http.StatusNotFound, `{}`), nil
	})}
	auth.NativeAuthorize = func(ctx context.Context, cfg oauth.Config) (oauth.Code, error) {
		return oauth.Code{}, oauth.ErrCanceled
	}
	if err := auth.SignIn(context.Background()); !errors.Is(err, oauth.ErrCanceled) {
		t.Fatalf("cancel error = %v, want ErrCanceled", err)
	}
	if auth.SignedIn() {
		t.Fatal("canceled sign-in stored a session")
	}
	auth.NativeAuthorize = func(ctx context.Context, cfg oauth.Config) (oauth.Code, error) {
		return oauth.Code{}, oauth.ErrFailed
	}
	if err := auth.SignIn(context.Background()); err == nil || !strings.Contains(err.Error(), "system sign-in session") {
		t.Fatalf("failed native error = %v", err)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func jsonResponse(status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}
