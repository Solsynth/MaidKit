package cloud

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const (
	DefaultSolarpassAPI = "https://api.solian.app"
	MaidKitAppID        = "dev.solsynth.maidkit"
	MaidKitClientID     = "maidkit"
	MaidKitRedirectURI  = "http://127.0.0.1:42871/oauth/callback"
	MaidKitOAuthScheme  = "maidkit://oauth/callback"
	DefaultScope        = "openid profile offline_access"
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
	AuthorizationEndpoint       string `json:"authorization_endpoint"`
	TokenEndpoint               string `json:"token_endpoint"`
	DeviceAuthorizationEndpoint string `json:"device_authorization_endpoint"`
	EndSessionEndpoint          string `json:"end_session_endpoint"`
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

	mu      sync.Mutex
	session *Session
	oidc    *OIDCConfig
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

// GeneratePKCE returns a verifier and its S256 challenge.
func GeneratePKCE() (verifier, challenge string, err error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", "", err
	}
	verifier = base64.RawURLEncoding.EncodeToString(buf)
	sum := sha256.Sum256([]byte(verifier))
	challenge = base64.RawURLEncoding.EncodeToString(sum[:])
	return verifier, challenge, nil
}

// AuthorizationURL builds the browser authorization URL for PKCE.
func (a *AuthClient) AuthorizationURL(cfg *OIDCConfig, redirectURI, state, challenge string) string {
	u, _ := url.Parse(cfg.AuthorizationEndpoint)
	q := u.Query()
	q.Set("response_type", "code")
	q.Set("client_id", a.ClientID)
	q.Set("redirect_uri", redirectURI)
	q.Set("scope", a.Scope)
	q.Set("state", state)
	q.Set("code_challenge", challenge)
	q.Set("code_challenge_method", "S256")
	u.RawQuery = q.Encode()
	return u.String()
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

// DeviceAuthorization is one RFC 8628 device authorization response.
type DeviceAuthorization struct {
	DeviceCode              string
	UserCode                string
	VerificationURI         string
	VerificationURIComplete string
	Interval                time.Duration
	ExpiresIn               time.Duration
	TokenEndpoint           string
	client                  *AuthClient
}

// Device errors.
var (
	ErrAuthorizationPending = errors.New("authorization pending")
	ErrSlowDown             = errors.New("slow down")
	ErrExpiredToken         = errors.New("expired token")
	ErrAccessDenied         = errors.New("access denied")
)

// BeginDeviceFlow starts the RFC 8628 device authorization flow.
func (a *AuthClient) BeginDeviceFlow(ctx context.Context) (*DeviceAuthorization, error) {
	cfg, err := a.Discovery(ctx)
	if err != nil {
		return nil, err
	}
	if cfg.DeviceAuthorizationEndpoint == "" {
		return nil, errors.New("solarpass: device authorization is not available")
	}
	form := url.Values{"client_id": {a.ClientID}, "scope": {a.Scope}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, cfg.DeviceAuthorizationEndpoint, strings.NewReader(form.Encode()))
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
		return nil, fmt.Errorf("solarpass: device authorization HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var raw struct {
		DeviceCode              string `json:"device_code"`
		UserCode                string `json:"user_code"`
		VerificationURI         string `json:"verification_uri"`
		VerificationURIComplete string `json:"verification_uri_complete"`
		ExpiresIn               int    `json:"expires_in"`
		Interval                int    `json:"interval"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, err
	}
	interval := time.Duration(raw.Interval) * time.Second
	if interval <= 0 {
		interval = 5 * time.Second
	}
	return &DeviceAuthorization{
		DeviceCode: raw.DeviceCode, UserCode: raw.UserCode,
		VerificationURI: raw.VerificationURI, VerificationURIComplete: raw.VerificationURIComplete,
		Interval: interval, ExpiresIn: time.Duration(raw.ExpiresIn) * time.Second,
		TokenEndpoint: cfg.TokenEndpoint, client: a,
	}, nil
}

// Poll attempts one token exchange for the device flow.
func (d *DeviceAuthorization) Poll(ctx context.Context) (*Session, error) {
	form := url.Values{
		"grant_type":  {"urn:ietf:params:oauth:grant-type:device_code"},
		"device_code": {d.DeviceCode},
		"client_id":   {d.client.ClientID},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, d.TokenEndpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	resp, err := d.client.httpClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode == http.StatusBadRequest {
		var oauthErr struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(body, &oauthErr)
		switch oauthErr.Error {
		case "authorization_pending":
			return nil, ErrAuthorizationPending
		case "slow_down":
			return nil, ErrSlowDown
		case "expired_token":
			return nil, ErrExpiredToken
		case "access_denied":
			return nil, ErrAccessDenied
		}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("solarpass: token HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	session, err := parseTokenResponse(body, d.client.clock())
	if err != nil {
		return nil, err
	}
	d.client.mu.Lock()
	err = d.client.saveSessionLocked(session)
	d.client.mu.Unlock()
	if err != nil {
		return nil, err
	}
	return session, nil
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

// Workspaces lists the account's workspaces.
func (a *AuthClient) Workspaces(ctx context.Context) ([]Workspace, error) {
	data, _, err := a.DoAuthorized(ctx, http.MethodGet, strings.TrimRight(a.APIBase, "/")+"/valve/workspaces", nil, "")
	if err != nil {
		return nil, err
	}
	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, err
	}
	list, _ := raw["data"].([]any)
	if list == nil {
		list, _ = raw["workspaces"].([]any)
	}
	out := make([]Workspace, 0, len(list))
	for _, item := range list {
		obj, ok := item.(map[string]any)
		if !ok {
			continue
		}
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
