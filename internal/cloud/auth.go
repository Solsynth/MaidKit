package cloud

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"runtime"
	"strings"
	"sync"
	"time"

	"src.solsynth.dev/islandui/iuf"
	"src.solsynth.dev/islandui/iuf/oauth"
)

const (
	DefaultSolarpassAPI = "https://api.solian.app"
	MaidKitAppID        = "dev.solsynth.maidkit"
	MaidKitClientID     = "maidkit"
	MaidKitCallbackPort = 42871
	MaidKitRedirectURI  = "http://127.0.0.1:42871/oauth/callback"
	MaidKitOAuthScheme  = "maidkit://oauth/callback"
	DefaultScope        = "*"
	SessionSecretKey    = "maidkit_solar_network_oauth_session"
)

// SecretStore keeps OAuth sessions in the OS credential store.
type SecretStore interface {
	Get(key string) ([]byte, error)
	Set(key string, value []byte) error
	Delete(key string) error
}

// Session is an OAuth session with Solarpass.
type Session struct {
	AccessToken  string    `json:"access_token"`
	RefreshToken string    `json:"refresh_token"`
	ExpiresAt    time.Time `json:"expires_at"`
}

// OIDCConfig is the discovered Solarpass OpenID configuration.
type OIDCConfig struct {
	AuthorizationEndpoint string `json:"authorization_endpoint"`
	TokenEndpoint         string `json:"token_endpoint"`
	EndSessionEndpoint    string `json:"end_session_endpoint"`
}

// AuthClient holds Solarpass authentication state and refreshes tokens
// single-flight.
type AuthClient struct {
	APIBase  string
	ClientID string
	Scope    string
	HTTP     *http.Client
	Secrets  SecretStore
	Now      func() time.Time

	// OpenURL opens a browser at a URL. Nil uses IUF's external opener.
	OpenURL func(url string) error
	// WaitCallback waits for the OAuth callback after the browser is opened.
	// Nil uses the default: a loopback HTTP listener for http redirect URIs,
	// or the deep-link channel for scheme callbacks. When nil on macOS and
	// iOS, the native ASWebAuthenticationSession flow is tried first.
	WaitCallback func(ctx context.Context, redirectURI, state string) (url.Values, error)
	// NativeAuthorize runs the system authentication session for the browser
	// step of Authorization Code + PKCE. Nil uses IUF's native oauth module
	// (ASWebAuthenticationSession) on macOS and iOS when it is available;
	// other platforms and non-native builds keep the browser/deep-link flow.
	NativeAuthorize func(ctx context.Context, cfg oauth.Config) (oauth.Code, error)
	// LoopbackPort overrides 42871 in tests.
	LoopbackPort int

	mu      sync.Mutex
	session *Session
	oidc    *OIDCConfig

	cbMu sync.Mutex
	cbCh chan *url.URL
}

// NewAuthClient builds an AuthClient; APIBase empty uses the default host.
func NewAuthClient(apiBase string, secrets SecretStore) *AuthClient {
	apiBase = strings.TrimRight(strings.TrimSpace(apiBase), "/")
	if apiBase == "" {
		apiBase = DefaultSolarpassAPI
	}
	return &AuthClient{
		APIBase: apiBase, ClientID: MaidKitClientID, Scope: DefaultScope,
		HTTP: &http.Client{Timeout: 15 * time.Second}, Secrets: secrets, Now: time.Now,
		cbCh: make(chan *url.URL, 4),
	}
}

func (a *AuthClient) clock() time.Time {
	if a.Now != nil {
		return a.Now()
	}
	return time.Now()
}

func (a *AuthClient) httpClient() *http.Client {
	if a.HTTP != nil {
		return a.HTTP
	}
	return http.DefaultClient
}

// Session returns a copy of the current session, or nil when signed out.
func (a *AuthClient) Session() *Session {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.session == nil {
		return nil
	}
	cp := *a.session
	return &cp
}

// SignedIn reports whether a session is stored.
func (a *AuthClient) SignedIn() bool { return a.Session() != nil }

// LoadSession restores a session from the secret store.
func (a *AuthClient) LoadSession() error {
	if a.Secrets == nil {
		return nil
	}
	data, err := a.Secrets.Get(SessionSecretKey)
	if err != nil || len(data) == 0 {
		return nil
	}
	var s Session
	if json.Unmarshal(data, &s) != nil || s.AccessToken == "" {
		return nil
	}
	a.mu.Lock()
	a.session = &s
	a.mu.Unlock()
	return nil
}

func (a *AuthClient) saveSessionLocked(s *Session) error {
	a.session = s
	if s == nil {
		if a.Secrets != nil {
			return a.Secrets.Delete(SessionSecretKey)
		}
		return nil
	}
	if a.Secrets == nil {
		return nil
	}
	data, err := json.Marshal(s)
	if err != nil {
		return err
	}
	return a.Secrets.Set(SessionSecretKey, data)
}

// SignOut drops the local session.
func (a *AuthClient) SignOut() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.saveSessionLocked(nil)
}

// Discovery fetches and caches the OIDC discovery document.
func (a *AuthClient) Discovery(ctx context.Context) (*OIDCConfig, error) {
	a.mu.Lock()
	if a.oidc != nil {
		cfg := *a.oidc
		a.mu.Unlock()
		return &cfg, nil
	}
	a.mu.Unlock()
	resp, err := a.httpClient().Get(strings.TrimRight(a.APIBase, "/") + "/.well-known/openid-configuration")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("solarpass: discovery HTTP %d", resp.StatusCode)
	}
	var cfg OIDCConfig
	if err := json.NewDecoder(resp.Body).Decode(&cfg); err != nil {
		return nil, err
	}
	if cfg.TokenEndpoint == "" {
		return nil, errors.New("solarpass: discovery missing token endpoint")
	}
	a.mu.Lock()
	a.oidc = &cfg
	a.mu.Unlock()
	return &cfg, nil
}

// RedirectURI is the callback the signed-in platform uses: the custom
// maidkit:// scheme on Apple platforms (where the system sheet intercepts it)
// and a loopback listener on Linux and Windows.
func (a *AuthClient) RedirectURI() string {
	switch runtime.GOOS {
	case "linux", "windows":
		port := a.LoopbackPort
		if port <= 0 {
			port = MaidKitCallbackPort
		}
		return fmt.Sprintf("http://127.0.0.1:%d/oauth/callback", port)
	default:
		return MaidKitOAuthScheme
	}
}

// HandleCallbackURL feeds a maidkit://oauth/callback deep link from the app's
// open-URL handler to a waiting sign-in.
func (a *AuthClient) HandleCallbackURL(raw string) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || !strings.EqualFold(u.Scheme, "maidkit") {
		return
	}
	a.cbMu.Lock()
	ch := a.cbCh
	a.cbMu.Unlock()
	if ch == nil {
		return
	}
	select {
	case ch <- u:
	default:
	}
}

// SignIn runs Authorization Code + PKCE and stores the session. On macOS and
// iOS it presents the authorization page in ASWebAuthenticationSession through
// IUF's native oauth module; elsewhere it opens the browser and waits on the
// loopback listener or deep link.
func (a *AuthClient) SignIn(ctx context.Context) error {
	cfg, err := a.Discovery(ctx)
	if err != nil {
		return err
	}
	code, err := a.authorizeCode(ctx, cfg)
	if err != nil {
		return err
	}
	_, err = a.ExchangeCode(ctx, code.Value, code.RedirectURI, code.Verifier)
	return err
}

func (a *AuthClient) authorizeCode(ctx context.Context, cfg *OIDCConfig) (oauth.Code, error) {
	request := oauth.Config{
		AuthorizationEndpoint: cfg.AuthorizationEndpoint,
		ClientID:              a.ClientID,
		RedirectURI:           a.RedirectURI(),
		Scopes:                []string{a.Scope},
	}
	// Native first on macOS and iOS: ASWebAuthenticationSession presents the
	// authorization page in the system browser sheet and hands back the
	// callback URL directly. Public clients use PKCE; no client secret exists.
	if a.WaitCallback == nil {
		authorize := a.NativeAuthorize
		if authorize == nil && oauth.Available() == nil {
			authorize = oauth.AuthorizeCode
		}
		if authorize != nil {
			code, err := authorize(ctx, request)
			if err != nil {
				if errors.Is(err, oauth.ErrFailed) {
					return oauth.Code{}, errors.New("Could not start the system sign-in session.")
				}
				return oauth.Code{}, err
			}
			return code, nil
		}
	}
	pkce, err := oauth.NewPKCE()
	if err != nil {
		return oauth.Code{}, err
	}
	authURL, err := pkce.AuthorizationURL(request)
	if err != nil {
		return oauth.Code{}, err
	}
	wait := a.WaitCallback
	if wait == nil {
		wait = a.defaultWaitCallback
	}
	waitCtx, cancelWait := context.WithCancel(ctx)
	defer cancelWait()
	// Start waiting before opening the browser so a fast callback is never
	// missed.
	resultCh := make(chan struct {
		values url.Values
		err    error
	}, 1)
	go func() {
		v, err := wait(waitCtx, request.RedirectURI, pkce.State)
		resultCh <- struct {
			values url.Values
			err    error
		}{v, err}
	}()
	if err := a.openBrowser(authURL); err != nil {
		cancelWait()
		return oauth.Code{}, fmt.Errorf("Could not open the browser for sign-in: %w", err)
	}
	res := <-resultCh
	if res.err != nil {
		return oauth.Code{}, res.err
	}
	values := res.values
	if values.Get("state") != pkce.State {
		return oauth.Code{}, fmt.Errorf("%w: OAuth state verification failed", oauth.ErrInvalidRequest)
	}
	if e := values.Get("error"); e != "" {
		if d := values.Get("error_description"); d != "" {
			return oauth.Code{}, errors.New(d)
		}
		return oauth.Code{}, errors.New(e)
	}
	code := values.Get("code")
	if code == "" {
		return oauth.Code{}, fmt.Errorf("%w: OAuth did not return an authorization code", oauth.ErrFailed)
	}
	return oauth.Code{Value: code, Verifier: pkce.Verifier, RedirectURI: request.RedirectURI}, nil
}

func (a *AuthClient) openBrowser(u string) error {
	if a.OpenURL != nil {
		return a.OpenURL(u)
	}
	return iuf.Shell.OpenExternal(u)
}

func (a *AuthClient) defaultWaitCallback(ctx context.Context, redirectURI, state string) (url.Values, error) {
	if strings.HasPrefix(redirectURI, "maidkit://") {
		for {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case u := <-a.cbCh:
				if u == nil {
					continue
				}
				return u.Query(), nil
			}
		}
	}
	u, err := url.Parse(redirectURI)
	if err != nil {
		return nil, err
	}
	srv := &http.Server{Addr: u.Host}
	values := make(chan url.Values, 1)
	mux := http.NewServeMux()
	mux.HandleFunc(u.Path, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		select {
		case values <- q:
		default:
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, "<!doctype html><html><body style=\"font-family:sans-serif;text-align:center;padding:48px\"><h2>MaidKit</h2><p>You can close this window and return to the app.</p></body></html>")
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		go func() {
			time.Sleep(200 * time.Millisecond)
			_ = srv.Shutdown(context.Background())
		}()
	})
	errCh := make(chan error, 1)
	go func() {
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()
	select {
	case <-ctx.Done():
		_ = srv.Shutdown(context.Background())
		return nil, ctx.Err()
	case err := <-errCh:
		return nil, err
	case v := <-values:
		return v, nil
	}
}

// ExchangeCode exchanges an authorization code for a session.
func (a *AuthClient) ExchangeCode(ctx context.Context, code, redirectURI, verifier string) (*Session, error) {
	cfg, err := a.Discovery(ctx)
	if err != nil {
		return nil, err
	}
	form := url.Values{
		"grant_type":    {"authorization_code"},
		"client_id":     {a.ClientID},
		"code":          {code},
		"redirect_uri":  {redirectURI},
		"code_verifier": {verifier},
	}
	return a.tokenRequest(ctx, cfg.TokenEndpoint, form)
}

func (a *AuthClient) tokenRequest(ctx context.Context, endpoint string, form url.Values) (*Session, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	resp, err := a.httpClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("solarpass: token HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	session, err := parseTokenResponse(body, a.clock())
	if err != nil {
		return nil, err
	}
	a.mu.Lock()
	err = a.saveSessionLocked(session)
	a.mu.Unlock()
	if err != nil {
		return nil, err
	}
	return session, nil
}

func parseTokenResponse(body []byte, now time.Time) (*Session, error) {
	var raw struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		ExpiresIn    int64  `json:"expires_in"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, err
	}
	if raw.AccessToken == "" {
		return nil, errors.New("solarpass: token response has no access token")
	}
	s := &Session{AccessToken: raw.AccessToken, RefreshToken: raw.RefreshToken}
	if raw.ExpiresIn > 0 {
		s.ExpiresAt = now.Add(time.Duration(raw.ExpiresIn) * time.Second).UTC()
	}
	return s, nil
}

// Refresh refreshes the session single-flight.
func (a *AuthClient) Refresh(ctx context.Context) (*Session, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.session == nil {
		return nil, errors.New("solarpass: not signed in")
	}
	if a.session.RefreshToken == "" {
		_ = a.saveSessionLocked(nil)
		return nil, errors.New("solarpass: session cannot be refreshed")
	}
	cfg, err := a.discoveryUnlocked(ctx)
	if err != nil {
		return nil, err
	}
	form := url.Values{
		"grant_type":    {"refresh_token"},
		"refresh_token": {a.session.RefreshToken},
		"client_id":     {a.ClientID},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, cfg.TokenEndpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	resp, err := a.httpClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode == http.StatusBadRequest || resp.StatusCode == http.StatusUnauthorized {
		_ = a.saveSessionLocked(nil)
		return nil, errors.New("solarpass: refresh rejected")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("solarpass: refresh HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	session, err := parseTokenResponse(body, a.clock())
	if err != nil {
		return nil, err
	}
	if session.RefreshToken == "" && a.session != nil {
		session.RefreshToken = a.session.RefreshToken
	}
	if err := a.saveSessionLocked(session); err != nil {
		return nil, err
	}
	return session, nil
}

// discoveryUnlocked resolves discovery while a.mu is held. Caller must not
// call Discovery (which locks a.mu).
func (a *AuthClient) discoveryUnlocked(ctx context.Context) (*OIDCConfig, error) {
	if a.oidc != nil {
		return a.oidc, nil
	}
	resp, err := a.httpClient().Get(strings.TrimRight(a.APIBase, "/") + "/.well-known/openid-configuration")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("solarpass: discovery HTTP %d", resp.StatusCode)
	}
	var cfg OIDCConfig
	if err := json.NewDecoder(resp.Body).Decode(&cfg); err != nil {
		return nil, err
	}
	a.oidc = &cfg
	return a.oidc, nil
}

// AccessToken returns a valid access token, refreshing within 30 seconds of
// expiry.
func (a *AuthClient) AccessToken(ctx context.Context) (string, error) {
	a.mu.Lock()
	s := a.session
	var needs bool
	if s != nil {
		needs = s.ExpiresAt.IsZero() || a.clock().Add(30*time.Second).After(s.ExpiresAt)
	}
	a.mu.Unlock()
	if s == nil {
		return "", errors.New("solarpass: not signed in")
	}
	if !needs {
		return s.AccessToken, nil
	}
	refreshed, err := a.Refresh(ctx)
	if err != nil {
		return "", err
	}
	return refreshed.AccessToken, nil
}

// DoAuthorized sends a request with the bearer token, refreshing once on 401.
func (a *AuthClient) DoAuthorized(ctx context.Context, method, rawURL string, body []byte, contentType string) ([]byte, int, error) {
	data, status, _, err := a.AuthorizedDo(ctx, method, rawURL, body, contentType)
	return data, status, err
}

// AuthorizedDo sends a request with the bearer token, refreshing once on 401,
// and returns the response headers too.
func (a *AuthClient) AuthorizedDo(ctx context.Context, method, rawURL string, body []byte, contentType string) ([]byte, int, http.Header, error) {
	token, err := a.AccessToken(ctx)
	if err != nil {
		return nil, 0, nil, err
	}
	data, status, headers, err := a.authorizedRequest(ctx, method, rawURL, body, contentType, token)
	if err != nil {
		return data, status, headers, err
	}
	if status != http.StatusUnauthorized {
		return data, status, headers, nil
	}
	refreshed, err := a.Refresh(ctx)
	if err != nil {
		return nil, status, headers, err
	}
	return a.authorizedRequest(ctx, method, rawURL, body, contentType, refreshed.AccessToken)
}

func (a *AuthClient) authorizedRequest(ctx context.Context, method, rawURL string, body []byte, contentType, token string) ([]byte, int, http.Header, error) {
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, rawURL, reader)
	if err != nil {
		return nil, 0, nil, err
	}
	req.Header.Set("Accept", "application/json")
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := a.httpClient().Do(req)
	if err != nil {
		return nil, 0, nil, err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return data, resp.StatusCode, resp.Header, fmt.Errorf("solarpass: HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(data)))
	}
	return data, resp.StatusCode, resp.Header, nil
}

// User is the signed-in Solarpass account.
type User struct {
	Name      string
	Handle    string
	AvatarURL string
}

// CurrentUser fetches the signed-in account profile.
func (a *AuthClient) CurrentUser(ctx context.Context) (User, error) {
	data, _, err := a.DoAuthorized(ctx, http.MethodGet, strings.TrimRight(a.APIBase, "/")+"/stargate/accounts/me", nil, "")
	if err != nil {
		return User{}, err
	}
	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		return User{}, err
	}
	handle := stringValue(raw, "name")
	if handle != "" && !strings.HasPrefix(handle, "@") {
		handle = "@" + handle
	}
	name := stringValue(raw, "nick")
	if name == "" {
		name = handle
	}
	avatar := ""
	if profile, ok := raw["profile"].(map[string]any); ok {
		if pic, ok := profile["picture"].(map[string]any); ok {
			avatar = stringValue(pic, "storage_url")
			if avatar == "" {
				if id := stringValue(pic, "id"); id != "" {
					avatar = "/drive/files/" + id
				}
			}
		}
	}
	return User{Name: name, Handle: handle, AvatarURL: avatar}, nil
}

// Workspace is one Solarpass/Flywheel workspace.
type Workspace struct {
	ID   string
	Slug string
	Name string
}

// Workspaces lists the account's workspaces. Valve returns a bare JSON array
// of workspace objects.
func (a *AuthClient) Workspaces(ctx context.Context) ([]Workspace, error) {
	data, _, err := a.DoAuthorized(ctx, http.MethodGet, strings.TrimRight(a.APIBase, "/")+"/valve/workspaces", nil, "")
	if err != nil {
		return nil, err
	}
	var list []map[string]any
	if err := json.Unmarshal(data, &list); err != nil {
		return nil, err
	}
	out := make([]Workspace, 0, len(list))
	for _, obj := range list {
		id := stringValue(obj, "id")
		if id == "" {
			continue
		}
		name := stringValue(obj, "name")
		slug := stringValue(obj, "slug")
		if name == "" {
			name = slug
		}
		out = append(out, Workspace{ID: id, Slug: slug, Name: name})
	}
	return out, nil
}

func stringValue(obj map[string]any, key string) string {
	if v, ok := obj[key].(string); ok {
		return strings.TrimSpace(v)
	}
	return ""
}
