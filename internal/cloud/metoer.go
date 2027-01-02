package cloud

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// DefaultMetoerAPI is the Solar Network notification service.
const DefaultMetoerAPI = "https://api.solian.app"

// MetoerAppID is the app identity used for MaidKit notifications.
const MetoerAppID = "dev.solsynth.maid"

// Notification is one Metoer feed entry.
type Notification struct {
	ID        string
	AccountID string
	Topic     string
	Title     string
	Subtitle  string
	Content   string
	Meta      map[string]any
	ViewedAt  *time.Time
	AppID     string
	CreatedAt time.Time
}

// PushSubscription registers a device with Metoer push.
type PushSubscription struct {
	ID             string
	AccountID      string
	DeviceID       string
	DeviceToken    string
	Provider       int // 0 APNs, 1 FCM
	DeviceName     string
	AppID          string
	IsActivated    bool
	CountDelivered int
	DeletedAt      *time.Time
	LastUsedAt     *time.Time
	CreatedAt      *time.Time
	UpdatedAt      *time.Time
}

// MetoerClient talks to Metoer with a Solarpass account.
type MetoerClient struct {
	APIBase string
	Auth    *AuthClient
	AppID   string
}

// NewMetoerClient returns a Metoer client using auth for bearer requests.
func NewMetoerClient(apiBase string, auth *AuthClient) *MetoerClient {
	apiBase = strings.TrimRight(strings.TrimSpace(apiBase), "/")
	if apiBase == "" {
		apiBase = DefaultMetoerAPI
	}
	return &MetoerClient{APIBase: apiBase, Auth: auth, AppID: MetoerAppID}
}

// ListNotifications returns notifications newest first and the total count
// from X-Total when present.
func (m *MetoerClient) ListNotifications(ctx context.Context, limit, offset int, unmark bool) ([]Notification, int, error) {
	if m.Auth == nil {
		return nil, 0, fmt.Errorf("metoer: not signed in")
	}
	if limit <= 0 {
		limit = 50
	}
	q := url.Values{"app": {m.AppID}, "take": {strconv.Itoa(limit)}, "offset": {strconv.Itoa(offset)}}
	if unmark {
		q.Set("unmark", "true")
	}
	data, _, headers, err := m.Auth.AuthorizedDo(ctx, http.MethodGet,
		m.APIBase+"/metoer/notifications?"+q.Encode(), nil, "")
	if err != nil {
		return nil, 0, err
	}
	var raw any
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, 0, err
	}
	list := decodeList(raw, "data", "notifications")
	out := make([]Notification, 0, len(list))
	for _, item := range list {
		obj, ok := item.(map[string]any)
		if !ok {
			continue
		}
		n := Notification{
			ID:        stringValue(obj, "id"),
			AccountID: stringValue(obj, "account_id"),
			Topic:     stringValue(obj, "topic"),
			Title:     stringValue(obj, "title"),
			Subtitle:  stringValue(obj, "subtitle"),
			Content:   stringValue(obj, "content"),
			ViewedAt:  timePointer(obj, "viewed_at"),
			AppID:     stringValue(obj, "app_id"),
			CreatedAt: timeValue(obj, "created_at"),
		}
		if meta, ok := obj["meta"].(map[string]any); ok {
			n.Meta = meta
		}
		out = append(out, n)
	}
	total := len(out)
	if headers != nil {
		if h := strings.TrimSpace(headers.Get("X-Total")); h != "" {
			if parsed, err := strconv.Atoi(h); err == nil {
				total = parsed
			}
		}
	}
	return out, total, nil
}

// UnreadCount fetches the unread notification count.
func (m *MetoerClient) UnreadCount(ctx context.Context) (int, error) {
	if m.Auth == nil {
		return 0, fmt.Errorf("metoer: not signed in")
	}
	data, _, err := m.Auth.DoAuthorized(ctx, http.MethodGet,
		m.APIBase+"/metoer/notifications/count?app="+url.QueryEscape(m.AppID), nil, "")
	if err != nil {
		return 0, err
	}
	text := strings.TrimSpace(string(data))
	if n, err := strconv.Atoi(text); err == nil {
		return n, nil
	}
	var obj map[string]any
	if err := json.Unmarshal(data, &obj); err != nil {
		return 0, err
	}
	if n, ok := obj["count"].(float64); ok {
		return int(n), nil
	}
	return 0, nil
}

// MarkAllRead marks every notification read.
func (m *MetoerClient) MarkAllRead(ctx context.Context) error {
	if m.Auth == nil {
		return fmt.Errorf("metoer: not signed in")
	}
	_, _, err := m.Auth.DoAuthorized(ctx, http.MethodPost,
		m.APIBase+"/metoer/notifications/all/read?app="+url.QueryEscape(m.AppID), []byte("{}"), "application/json")
	return err
}

// ListSubscriptions lists this account's push registrations.
func (m *MetoerClient) ListSubscriptions(ctx context.Context) ([]PushSubscription, error) {
	if m.Auth == nil {
		return nil, fmt.Errorf("metoer: not signed in")
	}
	data, _, err := m.Auth.DoAuthorized(ctx, http.MethodGet,
		m.APIBase+"/metoer/notifications/subscription?app="+url.QueryEscape(m.AppID), nil, "")
	if err != nil {
		return nil, err
	}
	var raw any
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, err
	}
	list := decodeList(raw, "data", "subscriptions")
	out := make([]PushSubscription, 0, len(list))
	for _, item := range list {
		obj, ok := item.(map[string]any)
		if !ok {
			continue
		}
		sub := PushSubscription{
			ID:             stringValue(obj, "id"),
			AccountID:      stringValue(obj, "account_id"),
			DeviceID:       stringValue(obj, "device_id"),
			DeviceToken:    stringValue(obj, "device_token"),
			DeviceName:     stringValue(obj, "device_name"),
			AppID:          stringValue(obj, "app_id"),
			IsActivated:    boolean(obj, "is_activated", true),
			CountDelivered: integer(obj, "count_delivered"),
			DeletedAt:      timePointer(obj, "deleted_at"),
			LastUsedAt:     timePointer(obj, "last_used_at"),
			CreatedAt:      timePointer(obj, "created_at"),
			UpdatedAt:      timePointer(obj, "updated_at"),
		}
		if n, ok := obj["provider"].(float64); ok {
			sub.Provider = int(n)
		}
		out = append(out, sub)
	}
	return out, nil
}

// RegisterSubscription creates or replaces a push registration.
func (m *MetoerClient) RegisterSubscription(ctx context.Context, sub PushSubscription) error {
	if m.Auth == nil {
		return fmt.Errorf("metoer: not signed in")
	}
	appID := sub.AppID
	if appID == "" {
		appID = m.AppID
	}
	body, _ := json.Marshal(map[string]any{
		"device_id": sub.DeviceID, "device_token": sub.DeviceToken,
		"provider": sub.Provider, "device_name": sub.DeviceName, "app_id": appID,
	})
	_, _, err := m.Auth.DoAuthorized(ctx, http.MethodPut,
		m.APIBase+"/metoer/notifications/subscription", body, "application/json")
	return err
}

// DeleteSubscription removes a push registration.
func (m *MetoerClient) DeleteSubscription(ctx context.Context, id string) error {
	if m.Auth == nil {
		return fmt.Errorf("metoer: not signed in")
	}
	_, _, err := m.Auth.DoAuthorized(ctx, http.MethodDelete,
		m.APIBase+"/metoer/notifications/subscription/"+url.PathEscape(id), nil, "")
	return err
}

func timePointer(obj map[string]any, key string) *time.Time {
	if v, ok := obj[key].(string); ok && strings.TrimSpace(v) != "" {
		if t, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(v)); err == nil {
			u := t.UTC()
			return &u
		}
	}
	return nil
}

func timeValue(obj map[string]any, key string) time.Time {
	if t := timePointer(obj, key); t != nil {
		return *t
	}
	return time.Time{}
}
