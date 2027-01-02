package maidcafe

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// ConnectivityStatus is the outcome of one connectivity check step.
type ConnectivityStatus string

const (
	ConnectivityOK      ConnectivityStatus = "ok"
	ConnectivityFailed  ConnectivityStatus = "failed"
	ConnectivitySkipped ConnectivityStatus = "skipped"
)

// ConnectivityStep is one line of a connectivity report.
type ConnectivityStep struct {
	Title  string
	Status ConnectivityStatus
	Detail string
}

// ExposureInfo describes where a daemon endpoint binds and whether another
// host can dial it.
type ExposureInfo struct {
	Host      string
	Port      int
	Scheme    string
	Loopback  bool
	LocalBind bool
}

// Public reports whether the endpoint names a concrete non-local address.
func (e ExposureInfo) Public() bool { return e.Host != "" && !e.LocalBind }

// Address returns host:port (or host when no port is known).
func (e ExposureInfo) Address() string {
	if e.Port > 0 {
		return net.JoinHostPort(e.Host, fmt.Sprintf("%d", e.Port))
	}
	return e.Host
}

// Label renders the loopback/public exposure shown in reports.
func (e ExposureInfo) Label() string {
	if e.Host == "" {
		return "Not configured"
	}
	switch {
	case e.Loopback:
		return "Loopback (" + e.Address() + ")"
	case e.LocalBind:
		return "Local bind (" + e.Address() + ")"
	default:
		return "Public (" + e.Address() + ")"
	}
}

// IsLoopbackHost reports whether host names this machine's loopback interface.
func IsLoopbackHost(host string) bool {
	h := strings.ToLower(strings.TrimSpace(strings.Trim(host, "[]")))
	if h == "localhost" {
		return true
	}
	if ip := net.ParseIP(h); ip != nil {
		return ip.IsLoopback()
	}
	return false
}

// IsLocalBindHost reports whether host is loopback or a wildcard bind that no
// remote client can dial directly.
func IsLocalBindHost(host string) bool {
	h := strings.ToLower(strings.TrimSpace(strings.Trim(host, "[]")))
	switch h {
	case "localhost", "0.0.0.0", "::":
		return true
	}
	if ip := net.ParseIP(h); ip != nil {
		return ip.IsLoopback() || ip.IsUnspecified()
	}
	return false
}

// NormalizeDaemonURL validates and normalizes a daemon endpoint URL. Only
// http(s) URLs without credentials, queries or fragments are accepted, and a
// non-loopback host must use HTTPS.
func NormalizeDaemonURL(raw string) (string, error) {
	normalized, parsed, err := normalizeHTTPURL(raw)
	if err != nil {
		return "", err
	}
	if parsed.Scheme == "http" && !IsLoopbackHost(parsed.Hostname()) {
		return "", fmt.Errorf("non-loopback MaidCafe daemon targets must use HTTPS")
	}
	return normalized, nil
}

// NormalizeCloudURL validates and normalizes a MaidCafe cloud URL, requiring
// HTTPS for every non-loopback host.
func NormalizeCloudURL(raw string) (string, error) {
	normalized, parsed, err := normalizeHTTPURL(raw)
	if err != nil {
		return "", err
	}
	if parsed.Scheme == "http" && !IsLoopbackHost(parsed.Hostname()) {
		return "", fmt.Errorf("MaidCafe cloud hosts must use HTTPS")
	}
	return normalized, nil
}

func normalizeHTTPURL(raw string) (string, *url.URL, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil, fmt.Errorf("MaidCafe URL must not be empty")
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Hostname() == "" {
		return "", nil, fmt.Errorf("MaidCafe URL must be an absolute HTTP(S) URL")
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", nil, fmt.Errorf("MaidCafe URL must be an absolute HTTP(S) URL")
	}
	if parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", nil, fmt.Errorf("MaidCafe URL must not carry credentials, query parameters or fragments")
	}
	parsed.Scheme = scheme
	normalized := strings.TrimRight(parsed.String(), "/")
	return normalized, parsed, nil
}

// ExposureForURL extracts the host, port and loopback/public exposure of an
// endpoint URL.
func ExposureForURL(raw string) ExposureInfo {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ExposureInfo{}
	}
	u, err := url.Parse(trimmed)
	if err != nil || u.Hostname() == "" {
		return ExposureInfo{}
	}
	port := 0
	if p := u.Port(); p != "" {
		if n, err := strconv.Atoi(p); err == nil {
			port = n
		}
	}
	if port == 0 {
		switch strings.ToLower(u.Scheme) {
		case "https", "wss":
			port = 443
		case "http", "ws":
			port = 80
		}
	}
	host := u.Hostname()
	return ExposureInfo{
		Host:      host,
		Port:      port,
		Scheme:    strings.ToLower(u.Scheme),
		Loopback:  IsLoopbackHost(host),
		LocalBind: IsLocalBindHost(host),
	}
}

// ConnectivityOptions configures CheckConnectivity.
type ConnectivityOptions struct {
	DirectURL       string
	Secret          string
	TerminalSecret  string
	RelayURL        string
	RelaySecret     string
	RelayConfigured bool
	TerminalEnabled *bool
	CheckTerminal   bool
	HTTPClient      *http.Client
}

// ConnectivityReport is the outcome of checking one route.
type ConnectivityReport struct {
	Relay      bool
	Configured bool
	Route      string
	Exposure   ExposureInfo
	Steps      []ConnectivityStep
}

// Failed reports whether any step failed.
func (r ConnectivityReport) Failed() bool {
	for _, step := range r.Steps {
		if step.Status == ConnectivityFailed {
			return true
		}
	}
	return false
}

// OK reports whether the route is configured and every step passed.
func (r ConnectivityReport) OK() bool {
	return r.Configured && !r.Failed()
}

// CheckConnectivity probes the direct daemon route and the cloud relay route.
func CheckConnectivity(ctx context.Context, opts ConnectivityOptions) []ConnectivityReport {
	termSecret := opts.TerminalSecret
	if strings.TrimSpace(termSecret) == "" {
		termSecret = opts.Secret
	}
	reports := []ConnectivityReport{runConnectivityRoute(ctx, false, opts.DirectURL, opts.Secret, termSecret, opts.TerminalEnabled, opts.CheckTerminal, opts.HTTPClient)}
	relayURL := opts.RelayURL
	if !opts.RelayConfigured && strings.TrimSpace(relayURL) == "" {
		relayURL = ""
	}
	reports = append(reports, runConnectivityRoute(ctx, true, relayURL, opts.RelaySecret, opts.RelaySecret, nil, opts.CheckTerminal, opts.HTTPClient))
	return reports
}

func runConnectivityRoute(ctx context.Context, relay bool, rawURL, secret, terminalSecret string, terminalEnabled *bool, checkTerminal bool, httpClient *http.Client) ConnectivityReport {
	rep := ConnectivityReport{Relay: relay}
	add := func(title string, status ConnectivityStatus, detail string) {
		rep.Steps = append(rep.Steps, ConnectivityStep{Title: title, Status: status, Detail: detail})
	}
	if strings.TrimSpace(rawURL) == "" {
		detail := "No direct MaidCafe endpoint is configured"
		if relay {
			detail = "No MaidCafe cloud relay is configured"
		}
		add("Route", ConnectivitySkipped, detail)
		return rep
	}
	normalized, err := NormalizeDaemonURL(rawURL)
	if err != nil {
		add("Route", ConnectivityFailed, err.Error())
		return rep
	}
	rep.Configured = true
	rep.Route = normalized
	rep.Exposure = ExposureForURL(normalized)
	add("Route", ConnectivityOK, normalized+" · "+rep.Exposure.Label())

	if terminalEnabled != nil && !relay {
		if *terminalEnabled {
			add("Terminal endpoint", ConnectivityOK, "Terminal endpoint is enabled")
		} else {
			add("Terminal endpoint", ConnectivityFailed, "Terminal endpoint is disabled in the daemon config")
		}
	}

	health, err := probeRouteHealth(ctx, normalized, secret, httpClient)
	if err != nil {
		add("Reachability", ConnectivityFailed, err.Error())
		return rep
	}
	var parts []string
	for _, key := range []string{"mode", "id", "version", "status"} {
		if s, ok := health[key].(string); ok && strings.TrimSpace(s) != "" {
			parts = append(parts, strings.TrimSpace(s))
		}
	}
	detail := "Healthy"
	if len(parts) > 0 {
		detail = strings.Join(parts, " · ")
	}
	add("Reachability", ConnectivityOK, detail)

	if !checkTerminal {
		return rep
	}
	handshakeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	conn, err := DialTerminal(handshakeCtx, TerminalTarget{BaseURL: normalized, Secret: terminalSecret}, 80, 24, terminalSecret)
	if err != nil {
		add("Terminal handshake", ConnectivityFailed, err.Error())
		return rep
	}
	_ = conn.Close()
	add("Terminal handshake", ConnectivityOK, "Terminal handshake accepted")
	return rep
}

func probeRouteHealth(ctx context.Context, baseURL, secret string, httpClient *http.Client) (map[string]any, error) {
	client := httpClient
	if client == nil {
		client = &http.Client{Timeout: 4 * time.Second}
	}
	probeCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(probeCtx, http.MethodGet, baseURL+"/health", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	if strings.TrimSpace(secret) != "" {
		req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(secret))
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		message := strings.TrimSpace(string(body))
		if message != "" {
			return nil, fmt.Errorf("HTTP %d: %s", resp.StatusCode, message)
		}
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	var health map[string]any
	if len(body) == 0 {
		return map[string]any{}, nil
	}
	if err := json.Unmarshal(body, &health); err != nil {
		return nil, fmt.Errorf("invalid health response: %w", err)
	}
	return health, nil
}
