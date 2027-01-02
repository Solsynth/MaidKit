// Package cloud speaks to the MaidCafe cloud service and its workspace APIs.
package cloud

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// DefaultCloudURL is the hosted MaidCafe cloud.
const DefaultCloudURL = "https://mkc.solsynth.dev"

// Client calls the MaidCafe cloud with a Solarpass bearer token.
type Client struct {
	BaseURL string
	Token   string
	HTTP    *http.Client
}

// NormalizeBaseURL validates and normalizes a MaidCafe cloud or daemon URL:
// absolute http(s), no userinfo/query/fragment, HTTPS required outside
// loopback.
func NormalizeBaseURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", errors.New("URL is required")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("invalid URL: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", errors.New("URL must use http or https")
	}
	if u.Hostname() == "" {
		return "", errors.New("URL needs a host")
	}
	if u.User != nil {
		return "", errors.New("URL must not contain credentials")
	}
	if u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New("URL must not contain a query or fragment")
	}
	if u.Scheme == "http" && !isLoopbackHost(u.Hostname()) {
		return "", errors.New("HTTPS is required for non-loopback addresses")
	}
	u.Path = strings.TrimRight(u.Path, "/")
	return u.String(), nil
}

func isLoopbackHost(host string) bool {
	h := strings.ToLower(strings.Trim(host, "[]"))
	if h == "localhost" {
		return true
	}
	if ip := net.ParseIP(h); ip != nil {
		return ip.IsLoopback()
	}
	return false
}

// NewClient returns a cloud client; baseURL empty uses the default cloud.
func NewClient(baseURL, token string) (*Client, error) {
	if strings.TrimSpace(baseURL) == "" {
		baseURL = DefaultCloudURL
	}
	normalized, err := NormalizeBaseURL(baseURL)
	if err != nil {
		return nil, err
	}
	return &Client{
		BaseURL: normalized,
		Token:   strings.TrimSpace(token),
		HTTP:    &http.Client{Timeout: 15 * time.Second},
	}, nil
}

// Error is a cloud API error carrying the HTTP status and server message.
type Error struct {
	Status  int
	Message string
}

func (e *Error) Error() string {
	if e.Message != "" {
		return e.Message
	}
	return fmt.Sprintf("MaidCafe cloud request failed (%d)", e.Status)
}

// Daemon is a daemon record registered with the cloud.
type Daemon struct {
	ID                   string
	Name                 string
	Enabled              bool
	HostID               string
	LastSeenAt           *time.Time
	DisconnectedAt       *time.Time
	TerminalRelayEnabled bool
	Secret               string
	CreatedAt            time.Time
	UpdatedAt            time.Time
}

// Quota is a workspace's MaidCafe quota; zero fields mean no configured limit.
type Quota struct {
	WorkspaceID            string
	MaxDaemons             int
	PollingIntervalSeconds int
	MetricsRetentionDays   int
}

// TerminalTicket authorizes one cloud-relayed terminal socket.
type TerminalTicket struct {
	SessionID string
	Ticket    string
	ExpiresAt time.Time
	DaemonID  string
}

// Credential is a CI/API credential scoped to daemons/hosts/actions.
type Credential struct {
	ID          string
	Label       string
	DaemonIDs   []string
	HostIDs     []string
	ActionNames []string
	CreatedAt   *time.Time
	LastUsedAt  *time.Time
	Token       string
}

// Metric is one historical metric row for a daemon.
type Metric struct {
	ID                string
	DaemonID          string
	SentAt            *time.Time
	ReceivedAt        *time.Time
	UptimeSeconds     int64
	ProcessMemory     int64
	CPUPercent        float64
	CPUCount          int
	Load1             float64
	Load5             float64
	Load15            float64
	MemoryUsedPct     float64
	MemoryUsedBytes   int64
	MemoryTotal       int64
	SwapTotalKB       int64
	SwapFreeKB        int64
	DiskTotalKB       int64
	DiskAvailableKB   int64
	NetRxBytes        int64
	NetTxBytes        int64
	WebhookExecutions int
	WebhookFailures   int
}

// HealthReport is the cloud's daemon health evaluation.
type HealthReport struct {
	DaemonID    string
	Score       int
	Status      string
	EvaluatedAt *time.Time
	ReceivedAt  *time.Time
	Stale       bool
	HasScore    bool
}

// NotificationTopic is one notification topic the workspace can mute.
type NotificationTopic struct {
	Topic string
	Label string
}

// NotificationPreference is 0 normal, 1 silent, 2 reject.
type NotificationPreference struct {
	ID          string
	AccountID   string
	WorkspaceID string
	Topic       string
	DaemonID    string
	Preference  int
	CreatedAt   *time.Time
	UpdatedAt   *time.Time
}

// LogEntry is one uploaded container log line.
type LogEntry struct {
	ID          string
	DaemonID    string
	ContainerID string
	Timestamp   *time.Time
	ReceivedAt  *time.Time
	Line        string
}

// ContainerRecord is one container snapshot uploaded to the cloud.
type ContainerRecord struct {
	DaemonID       string
	ContainerID    string
	Name           string
	Image          string
	State          string
	Status         string
	ComposeProject string
	FirstSeenAt    *time.Time
	LastSeenAt     *time.Time
}

// Action is one action script exposed by a daemon.
type Action struct {
	Name            string
	DisplayName     string
	Description     string
	Enabled         bool
	NotifyOnSuccess bool
	NotifyOnFailure bool
	Timeout         string
	CWD             string
	User            string
	UpdatedAt       *time.Time
}

// WebhookResult is the result of an action invocation through the cloud relay.
type WebhookResult struct {
	ID         string
	Status     string
	ResultCode int
	ResultBody string
	ResultErr  string
}

// Health checks cloud liveness.
func (c *Client) Health(ctx context.Context) (map[string]any, error) {
	var out map[string]any
	if err := c.do(ctx, http.MethodGet, "/health", nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// CreateDaemon registers a daemon in a workspace; the returned Secret is
// one-time.
func (c *Client) CreateDaemon(ctx context.Context, workspaceID, name string) (Daemon, error) {
	var raw map[string]any
	if err := c.do(ctx, http.MethodPost, "/api/daemons", map[string]any{
		"workspace_id": workspaceID, "name": name,
	}, &raw); err != nil {
		return Daemon{}, err
	}
	return ParseDaemon(mapAt(raw, "daemon", raw)), nil
}

func mapAt(m map[string]any, key string, fallback map[string]any) map[string]any {
	if v, ok := m[key].(map[string]any); ok {
		return v
	}
	return fallback
}

// ParseDaemon decodes one daemon JSON object.
func ParseDaemon(obj map[string]any) Daemon {
	d := Daemon{
		ID:                   str(obj, "id"),
		Name:                 str(obj, "name"),
		Enabled:              boolean(obj, "enabled", true),
		HostID:               str(obj, "host_id"),
		LastSeenAt:           timePtr(obj, "last_seen_at"),
		DisconnectedAt:       timePtr(obj, "disconnected_at"),
		TerminalRelayEnabled: boolean(obj, "terminal_relay_enabled", false),
		Secret:               str(obj, "secret"),
		CreatedAt:            timeVal(obj, "created_at"),
		UpdatedAt:            timeVal(obj, "updated_at"),
	}
	return d
}

// ListDaemons lists a workspace's registered daemons.
func (c *Client) ListDaemons(ctx context.Context, workspaceID string) ([]Daemon, error) {
	path := "/api/daemons"
	if workspaceID != "" {
		path += "?workspace_id=" + url.QueryEscape(workspaceID)
	}
	var raw any
	if err := c.do(ctx, http.MethodGet, path, nil, &raw); err != nil {
		return nil, err
	}
	list := decodeList(raw, "data", "daemons")
	out := make([]Daemon, 0, len(list))
	for _, item := range list {
		if obj, ok := item.(map[string]any); ok {
			out = append(out, ParseDaemon(obj))
		}
	}
	return out, nil
}

func decodeList(raw any, keys ...string) []any {
	if raw == nil {
		return nil
	}
	if list, ok := raw.([]any); ok {
		return list
	}
	if obj, ok := raw.(map[string]any); ok {
		for _, k := range keys {
			if list, ok := obj[k].([]any); ok {
				return list
			}
		}
	}
	return nil
}

// GetDaemon fetches one daemon record.
func (c *Client) GetDaemon(ctx context.Context, id string) (Daemon, error) {
	var raw map[string]any
	if err := c.do(ctx, http.MethodGet, "/api/daemons/"+url.PathEscape(id), nil, &raw); err != nil {
		return Daemon{}, err
	}
	return ParseDaemon(mapAt(raw, "daemon", raw)), nil
}

// UpdateDaemon patches fields (name, enabled, terminal_relay_enabled).
func (c *Client) UpdateDaemon(ctx context.Context, id string, fields map[string]any) (Daemon, error) {
	var raw map[string]any
	if err := c.do(ctx, http.MethodPatch, "/api/daemons/"+url.PathEscape(id), fields, &raw); err != nil {
		return Daemon{}, err
	}
	return ParseDaemon(mapAt(raw, "daemon", raw)), nil
}

// DeleteDaemon removes a daemon registration.
func (c *Client) DeleteDaemon(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, "/api/daemons/"+url.PathEscape(id), nil, nil)
}

// RotateSecret rotates the daemon's cloud secret and returns the new value.
func (c *Client) RotateSecret(ctx context.Context, id string) (string, error) {
	var raw map[string]any
	if err := c.do(ctx, http.MethodPost, "/api/daemons/"+url.PathEscape(id)+"/rotate-secret", map[string]any{}, &raw); err != nil {
		return "", err
	}
	return str(raw, "secret"), nil
}

// TerminalTicketRequest is the body for POST /api/daemons/:id/terminal.
type TerminalTicketRequest struct {
	Shell string
	User  string
	Tmux  string
	Cols  int
	Rows  int
}

// CreateTerminalTicket mints a one-time cloud relay ticket.
func (c *Client) CreateTerminalTicket(ctx context.Context, daemonID string, req TerminalTicketRequest) (TerminalTicket, error) {
	body := map[string]any{}
	if req.Shell != "" {
		body["shell"] = req.Shell
	}
	if req.User != "" {
		body["user"] = req.User
	}
	if req.Tmux != "" {
		body["tmux"] = req.Tmux
	}
	if req.Cols > 0 {
		body["cols"] = req.Cols
	}
	if req.Rows > 0 {
		body["rows"] = req.Rows
	}
	var raw map[string]any
	if err := c.do(ctx, http.MethodPost, "/api/daemons/"+url.PathEscape(daemonID)+"/terminal", body, &raw); err != nil {
		return TerminalTicket{}, err
	}
	return TerminalTicket{
		SessionID: str(raw, "session_id"),
		Ticket:    str(raw, "ticket"),
		ExpiresAt: timeVal(raw, "expires_at"),
		DaemonID:  str(raw, "daemon_id"),
	}, nil
}

// Quota fetches a workspace's MaidCafe quota; a missing/zero quota returns a
// zero Quota.
func (c *Client) Quota(ctx context.Context, workspaceID string) (Quota, error) {
	var raw map[string]any
	if err := c.do(ctx, http.MethodGet, "/api/workspaces/"+url.PathEscape(workspaceID)+"/quota", nil, &raw); err != nil {
		return Quota{}, err
	}
	q := Quota{WorkspaceID: str(raw, "workspace_id")}
	quotas, _ := raw["quotas"].(map[string]any)
	if quotas != nil {
		q.MaxDaemons = integer(quotas, "max_daemons")
		q.PollingIntervalSeconds = integer(quotas, "polling_interval_seconds")
		q.MetricsRetentionDays = integer(quotas, "metrics_retention_days")
	}
	return q, nil
}

// Metrics fetches daemon metric history.
func (c *Client) Metrics(ctx context.Context, daemonID string, limit int, before string) ([]Metric, error) {
	if limit != 0 && (limit < 1 || limit > 100) {
		return nil, errors.New("maidcafe cloud: metrics limit must be between 1 and 100")
	}
	path := "/api/daemons/" + url.PathEscape(daemonID) + "/metrics"
	q := url.Values{}
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	if before != "" {
		q.Set("before", before)
	}
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	var raw any
	if err := c.do(ctx, http.MethodGet, path, nil, &raw); err != nil {
		return nil, err
	}
	list := decodeList(raw, "data", "metrics")
	out := make([]Metric, 0, len(list))
	for _, item := range list {
		obj, ok := item.(map[string]any)
		if !ok {
			continue
		}
		m := Metric{
			ID:                str(obj, "id"),
			DaemonID:          str(obj, "daemon_id"),
			SentAt:            timePtr(obj, "sent_at"),
			ReceivedAt:        timePtr(obj, "received_at"),
			UptimeSeconds:     int64(integer(obj, "uptime_seconds")),
			ProcessMemory:     int64(integer64(obj, "process_memory_bytes")),
			CPUPercent:        floatValue(obj, "cpu_percent"),
			CPUCount:          integer(obj, "cpu_count"),
			Load1:             floatValue(obj, "load1"),
			Load5:             floatValue(obj, "load5"),
			Load15:            floatValue(obj, "load15"),
			MemoryUsedPct:     floatValue(obj, "memory_used_percent"),
			MemoryUsedBytes:   integer64(obj, "memory_used_bytes"),
			MemoryTotal:       integer64(obj, "memory_total_bytes"),
			SwapTotalKB:       integer64(obj, "swap_total_kb"),
			SwapFreeKB:        integer64(obj, "swap_free_kb"),
			DiskTotalKB:       integer64(obj, "disk_total_kb"),
			DiskAvailableKB:   integer64(obj, "disk_available_kb"),
			NetRxBytes:        integer64(obj, "net_rx_bytes"),
			NetTxBytes:        integer64(obj, "net_tx_bytes"),
			WebhookExecutions: integer(obj, "webhook_executions"),
			WebhookFailures:   integer(obj, "webhook_failures"),
		}
		out = append(out, m)
	}
	return out, nil
}

// DaemonHealth fetches the cloud's latest health evaluation for a daemon.
func (c *Client) DaemonHealth(ctx context.Context, daemonID string) (HealthReport, error) {
	var raw map[string]any
	if err := c.do(ctx, http.MethodGet, "/api/daemons/"+url.PathEscape(daemonID)+"/health", nil, &raw); err != nil {
		return HealthReport{}, err
	}
	_, hasScore := raw["score"]
	return HealthReport{
		DaemonID:    str(raw, "daemon_id"),
		Score:       integer(raw, "score"),
		Status:      str(raw, "status"),
		EvaluatedAt: timePtr(raw, "evaluated_at"),
		ReceivedAt:  timePtr(raw, "received_at"),
		Stale:       boolean(raw, "stale", false),
		HasScore:    hasScore && raw["score"] != nil,
	}, nil
}

// NotificationTopics lists topics available to the workspace.
func (c *Client) NotificationTopics(ctx context.Context, workspaceID string) ([]NotificationTopic, error) {
	path := "/api/notification-topics"
	if workspaceID != "" {
		path += "?workspace_id=" + url.QueryEscape(workspaceID)
	}
	var raw any
	if err := c.do(ctx, http.MethodGet, path, nil, &raw); err != nil {
		return nil, err
	}
	list := decodeList(raw, "data", "topics")
	out := make([]NotificationTopic, 0, len(list))
	for _, item := range list {
		obj, ok := item.(map[string]any)
		if !ok {
			continue
		}
		topic := str(obj, "topic")
		if topic == "" {
			topic = str(obj, "name")
		}
		if topic == "" {
			continue
		}
		label := str(obj, "description")
		if label == "" {
			label = str(obj, "label")
		}
		if label == "" {
			label = str(obj, "title")
		}
		out = append(out, NotificationTopic{Topic: topic, Label: label})
	}
	return out, nil
}

// NotificationPreferences lists workspace or daemon preferences.
// Matches Dart: GET /api/notification-preferences?workspace_id=<ws>&daemon_id=<id>.
func (c *Client) NotificationPreferences(ctx context.Context, workspaceID, daemonID string) ([]NotificationPreference, error) {
	path := "/api/notification-preferences"
	q := url.Values{}
	if workspaceID != "" {
		q.Set("workspace_id", workspaceID)
	}
	if daemonID != "" {
		q.Set("daemon_id", daemonID)
	}
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	var raw any
	if err := c.do(ctx, http.MethodGet, path, nil, &raw); err != nil {
		return nil, err
	}
	list := decodeList(raw, "data", "preferences")
	out := make([]NotificationPreference, 0, len(list))
	for _, item := range list {
		obj, ok := item.(map[string]any)
		if !ok {
			continue
		}
		out = append(out, NotificationPreference{
			ID:          str(obj, "id"),
			AccountID:   str(obj, "account_id"),
			WorkspaceID: str(obj, "workspace_id"),
			Topic:       str(obj, "topic"),
			DaemonID:    str(obj, "daemon_id"),
			Preference:  integer(obj, "preference"),
			CreatedAt:   timePtr(obj, "created_at"),
			UpdatedAt:   timePtr(obj, "updated_at"),
		})
	}
	return out, nil
}

// SetNotificationPreference sets one topic preference.
func (c *Client) SetNotificationPreference(ctx context.Context, workspaceID, daemonID, topic string, preference int) error {
	var path string
	body := map[string]any{"preference": preference}
	if workspaceID != "" {
		body["workspace_id"] = workspaceID
	}
	if daemonID != "" {
		path = "/api/daemons/" + url.PathEscape(daemonID) + "/notification-preferences/" + url.PathEscape(topic)
	} else {
		path = "/api/notification-preferences/" + url.PathEscape(topic)
		if workspaceID != "" {
			path += "?workspace_id=" + url.QueryEscape(workspaceID)
		}
	}
	return c.do(ctx, http.MethodPut, path, body, nil)
}

// ResetNotificationPreference clears one topic preference.
func (c *Client) ResetNotificationPreference(ctx context.Context, workspaceID, daemonID, topic string) error {
	var path string
	if daemonID != "" {
		path = "/api/daemons/" + url.PathEscape(daemonID) + "/notification-preferences/" + url.PathEscape(topic)
	} else {
		path = "/api/notification-preferences/" + url.PathEscape(topic)
	}
	if workspaceID != "" {
		path += "?workspace_id=" + url.QueryEscape(workspaceID)
	}
	return c.do(ctx, http.MethodDelete, path, nil, nil)
}

// SetAllDaemonNotificationPreferences sets every topic preference for a daemon.
func (c *Client) SetAllDaemonNotificationPreferences(ctx context.Context, workspaceID, daemonID string, preference int) error {
	body := map[string]any{"preference": preference}
	if workspaceID != "" {
		body["workspace_id"] = workspaceID
	}
	return c.do(ctx, http.MethodPut, "/api/daemons/"+url.PathEscape(daemonID)+"/notification-preferences", body, nil)
}

// ResetAllDaemonNotificationPreferences clears all topic overrides for a daemon.
func (c *Client) ResetAllDaemonNotificationPreferences(ctx context.Context, workspaceID, daemonID string) error {
	path := "/api/daemons/" + url.PathEscape(daemonID) + "/notification-preferences"
	if workspaceID != "" {
		path += "?workspace_id=" + url.QueryEscape(workspaceID)
	}
	return c.do(ctx, http.MethodDelete, path, nil, nil)
}

// RequestPushNotification asks a daemon to deliver a test/manual notification.
func (c *Client) RequestPushNotification(ctx context.Context, daemonID, title, message, level string) error {
	body := map[string]any{"title": title}
	if message != "" {
		body["message"] = message
	}
	if level != "" {
		body["level"] = level
	}
	return c.do(ctx, http.MethodPost, "/api/daemons/"+url.PathEscape(daemonID)+"/push-notification", body, nil)
}

// CreateCredential creates a scoped CI credential; Token is returned once.
func (c *Client) CreateCredential(ctx context.Context, label string, daemonIDs, hostIDs, actionNames []string) (Credential, error) {
	var raw map[string]any
	if err := c.do(ctx, http.MethodPost, "/api/credentials", map[string]any{
		"label": label, "daemon_ids": daemonIDs, "host_ids": hostIDs, "action_names": actionNames,
	}, &raw); err != nil {
		return Credential{}, err
	}
	obj := mapAt(raw, "credential", raw)
	cred := parseCredential(obj)
	if cred.Token == "" {
		cred.Token = str(raw, "token")
	}
	return cred, nil
}

func parseCredential(obj map[string]any) Credential {
	return Credential{
		ID:          str(obj, "id"),
		Label:       str(obj, "label"),
		DaemonIDs:   stringList(obj["daemon_ids"]),
		HostIDs:     stringList(obj["host_ids"]),
		ActionNames: stringList(obj["action_names"]),
		CreatedAt:   timePtr(obj, "created_at"),
		LastUsedAt:  timePtr(obj, "last_used_at"),
		Token:       str(obj, "token"),
	}
}

// ListCredentials lists the workspace's CI credentials.
func (c *Client) ListCredentials(ctx context.Context) ([]Credential, error) {
	var raw any
	if err := c.do(ctx, http.MethodGet, "/api/credentials", nil, &raw); err != nil {
		return nil, err
	}
	list := decodeList(raw, "data", "credentials")
	out := make([]Credential, 0, len(list))
	for _, item := range list {
		if obj, ok := item.(map[string]any); ok {
			out = append(out, parseCredential(obj))
		}
	}
	return out, nil
}

// DeleteCredential removes a CI credential.
func (c *Client) DeleteCredential(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, "/api/credentials/"+url.PathEscape(id), nil, nil)
}

// Logs fetches uploaded container log lines.
func (c *Client) Logs(ctx context.Context, daemonID string, limit int, before, containerID string) ([]LogEntry, error) {
	path := "/api/daemons/" + url.PathEscape(daemonID) + "/logs"
	q := url.Values{}
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	if before != "" {
		q.Set("before", before)
	}
	if containerID != "" {
		q.Set("container_id", containerID)
	}
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	var raw map[string]any
	if err := c.do(ctx, http.MethodGet, path, nil, &raw); err != nil {
		return nil, err
	}
	list, _ := raw["logs"].([]any)
	out := make([]LogEntry, 0, len(list))
	for _, item := range list {
		obj, ok := item.(map[string]any)
		if !ok {
			continue
		}
		out = append(out, LogEntry{
			ID:          str(obj, "id"),
			DaemonID:    str(obj, "daemon_id"),
			ContainerID: str(obj, "container_id"),
			Timestamp:   timePtr(obj, "timestamp"),
			ReceivedAt:  timePtr(obj, "received_at"),
			Line:        str(obj, "line"),
		})
	}
	return out, nil
}

// Containers fetches uploaded container snapshots.
func (c *Client) Containers(ctx context.Context, daemonID string, limit int, before, compose, state string) ([]ContainerRecord, error) {
	path := "/api/daemons/" + url.PathEscape(daemonID) + "/containers"
	q := url.Values{}
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	if before != "" {
		q.Set("before", before)
	}
	if compose != "" {
		q.Set("compose", compose)
	}
	if state != "" {
		q.Set("state", state)
	}
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	var raw map[string]any
	if err := c.do(ctx, http.MethodGet, path, nil, &raw); err != nil {
		return nil, err
	}
	list, _ := raw["containers"].([]any)
	out := make([]ContainerRecord, 0, len(list))
	for _, item := range list {
		obj, ok := item.(map[string]any)
		if !ok {
			continue
		}
		out = append(out, ContainerRecord{
			DaemonID:       str(obj, "daemon_id"),
			ContainerID:    str(obj, "container_id"),
			Name:           str(obj, "name"),
			Image:          str(obj, "image"),
			State:          str(obj, "state"),
			Status:         str(obj, "status"),
			ComposeProject: str(obj, "compose_project"),
			FirstSeenAt:    timePtr(obj, "first_seen_at"),
			LastSeenAt:     timePtr(obj, "last_seen_at"),
		})
	}
	return out, nil
}

// Actions lists a daemon's action scripts through the cloud.
func (c *Client) Actions(ctx context.Context, daemonID string) ([]Action, error) {
	var raw any
	if err := c.do(ctx, http.MethodGet, "/api/daemons/"+url.PathEscape(daemonID)+"/actions", nil, &raw); err != nil {
		return nil, err
	}
	list := decodeList(raw, "actions", "data")
	out := make([]Action, 0, len(list))
	for _, item := range list {
		switch v := item.(type) {
		case string:
			out = append(out, Action{Name: v, Enabled: true})
		case map[string]any:
			name := str(v, "name")
			if name != "" {
				out = append(out, Action{
					Name:            name,
					DisplayName:     str(v, "display_name"),
					Description:     str(v, "description"),
					Enabled:         boolean(v, "enabled", true),
					NotifyOnSuccess: boolean(v, "notify_on_success", false),
					NotifyOnFailure: boolean(v, "notify_on_failure", false),
					Timeout:         str(v, "timeout"),
					CWD:             str(v, "cwd"),
					User:            str(v, "user"),
					UpdatedAt:       timePtr(v, "updated_at"),
				})
			}
		}
	}
	return out, nil
}

// InvokeWebhook enqueues an action through the cloud relay. body is raw
// parameter bytes and signature is the HMAC hex over them.
func (c *Client) InvokeWebhook(ctx context.Context, daemonID, name string, body []byte, signature string) (string, error) {
	var raw map[string]any
	if err := c.do(ctx, http.MethodPost, "/api/daemons/"+url.PathEscape(daemonID)+"/webhook-requests", map[string]any{
		"name": name, "body": base64.StdEncoding.EncodeToString(body), "signature": signature,
	}, &raw); err != nil {
		return "", err
	}
	return str(raw, "id"), nil
}

// WebhookRequest polls one enqueued action request.
func (c *Client) WebhookRequest(ctx context.Context, daemonID, requestID string) (WebhookResult, error) {
	var raw map[string]any
	if err := c.do(ctx, http.MethodGet, "/api/daemons/"+url.PathEscape(daemonID)+"/webhook-requests/"+url.PathEscape(requestID), nil, &raw); err != nil {
		return WebhookResult{}, err
	}
	obj := mapAt(raw, "request", raw)
	res := WebhookResult{
		ID:         str(obj, "id"),
		Status:     str(obj, "status"),
		ResultCode: integer(obj, "result_code"),
		ResultErr:  str(obj, "result_error"),
	}
	if encoded := str(obj, "result_body"); encoded != "" {
		if decoded, err := base64.StdEncoding.DecodeString(encoded); err == nil {
			res.ResultBody = string(decoded)
		} else {
			res.ResultBody = encoded
		}
	}
	return res, nil
}

// WaitWebhook polls until the relayed action finishes or the context ends.
// If ctx has no deadline, a 5-minute default timeout is applied.
func (c *Client) WaitWebhook(ctx context.Context, daemonID, requestID string, interval time.Duration) (WebhookResult, error) {
	if interval <= 0 {
		interval = 5 * time.Second
	}
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 5*time.Minute)
		defer cancel()
	}
	for {
		res, err := c.WebhookRequest(ctx, daemonID, requestID)
		if err != nil {
			return WebhookResult{}, err
		}
		if res.Status == "done" || res.Status == "failed" || res.Status == "error" {
			return res, nil
		}
		select {
		case <-ctx.Done():
			return res, ctx.Err()
		case <-time.After(interval):
		}
	}
}

func (c *Client) do(ctx context.Context, method, path string, body any, out any) error {
	if c == nil {
		return errors.New("maidcafe cloud: client is nil")
	}
	var payload []byte
	if body != nil {
		var err error
		payload, err = json.Marshal(body)
		if err != nil {
			return err
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+path, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	resp, err := c.client().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		message := ""
		var obj map[string]any
		if json.Unmarshal(data, &obj) == nil {
			message = str(obj, "error")
		}
		if message == "" {
			message = strings.TrimSpace(string(data))
		}
		return &Error{Status: resp.StatusCode, Message: message}
	}
	if out == nil || len(bytes.TrimSpace(data)) == 0 {
		return nil
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("maidcafe cloud: decode %s: %w", path, err)
	}
	return nil
}

func (c *Client) client() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return http.DefaultClient
}

func str(obj map[string]any, key string) string {
	if v, ok := obj[key].(string); ok {
		return strings.TrimSpace(v)
	}
	return ""
}

func boolean(obj map[string]any, key string, fallback bool) bool {
	if v, ok := obj[key].(bool); ok {
		return v
	}
	return fallback
}

func integer(obj map[string]any, key string) int {
	switch v := obj[key].(type) {
	case float64:
		return int(v)
	case int:
		return v
	case int64:
		return int(v)
	case string:
		n, _ := strconv.Atoi(strings.TrimSpace(v))
		return n
	}
	return 0
}

func integer64(obj map[string]any, key string) int64 {
	switch v := obj[key].(type) {
	case float64:
		return int64(v)
	case int64:
		return v
	case string:
		n, _ := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
		return n
	}
	return 0
}

func floatValue(obj map[string]any, key string) float64 {
	switch v := obj[key].(type) {
	case float64:
		return v
	case string:
		f, _ := strconv.ParseFloat(strings.TrimSpace(v), 64)
		return f
	}
	return 0
}

func timeVal(obj map[string]any, key string) time.Time {
	if t := timePtr(obj, key); t != nil {
		return *t
	}
	return time.Time{}
}

func timePtr(obj map[string]any, key string) *time.Time {
	if v, ok := obj[key].(string); ok && strings.TrimSpace(v) != "" {
		if t, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(v)); err == nil {
			u := t.UTC()
			return &u
		}
	}
	return nil
}

func stringList(v any) []string {
	list, ok := v.([]any)
	if !ok {
		if direct, ok := v.([]string); ok {
			return append([]string(nil), direct...)
		}
		return nil
	}
	out := make([]string, 0, len(list))
	for _, item := range list {
		if s, ok := item.(string); ok && strings.TrimSpace(s) != "" {
			out = append(out, strings.TrimSpace(s))
		}
	}
	return out
}
