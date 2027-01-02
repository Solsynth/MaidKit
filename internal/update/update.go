// Package update checks MaidKit's release feed on Solsynth Distribution.
package update

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"runtime"
	"strings"
	"time"
)

const (
	DefaultAPIBaseURL = "https://dx.solsynth.dev/api"
	DefaultProductID  = "ba8fa0fa-e0af-4c33-871f-25090e13dd3a"
	DefaultChannel    = "stable"
)

// Artifact is one downloadable build of a release.
type Artifact struct {
	Platform     string
	Architecture string
	FileName     string
	DownloadURL  string
	Size         int64
}

// Release is one product release from the distribution service.
type Release struct {
	Version   string
	TagName   string
	Name      string
	Body      string
	HTMLURL   string
	CreatedAt time.Time
	Artifacts []Artifact
}

// ArtifactFor returns the download matching platform and architecture.
func (r Release) ArtifactFor(platform, architecture string) *Artifact {
	for i := range r.Artifacts {
		a := &r.Artifacts[i]
		if strings.EqualFold(a.Platform, platform) && strings.EqualFold(a.Architecture, architecture) {
			return a
		}
	}
	return nil
}

// Channel is one release channel the product offers.
type Channel struct {
	ID     string
	Name   string
	Label  string
	Latest *Release
}

// Service queries one distribution product.
type Service struct {
	BaseURL   string
	ProductID string
	Channel   string
	HTTP      *http.Client
}

// NewService returns a service with the shipped defaults.
func NewService(baseURL, productID, channel string) *Service {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if baseURL == "" {
		baseURL = DefaultAPIBaseURL
	}
	if strings.TrimSpace(productID) == "" {
		productID = DefaultProductID
	}
	if strings.TrimSpace(channel) == "" {
		channel = DefaultChannel
	}
	return &Service{
		BaseURL: baseURL, ProductID: productID, Channel: channel,
		HTTP: &http.Client{Timeout: 10 * time.Second},
	}
}

// CurrentPlatform returns the distribution platform name for this build.
func CurrentPlatform() string {
	switch runtime.GOOS {
	case "darwin":
		return "macos"
	default:
		return runtime.GOOS
	}
}

// CurrentArchitecture returns the distribution architecture name.
func CurrentArchitecture() string { return runtime.GOARCH }

// ReleaseListURL builds the exact release listing URL used by the app.
func (s *Service) ReleaseListURL(platform, architecture string) string {
	if strings.TrimSpace(platform) == "" {
		platform = CurrentPlatform()
	}
	if strings.TrimSpace(architecture) == "" {
		architecture = CurrentArchitecture()
	}
	q := "channel=" + url.QueryEscape(s.channel()) +
		"&platform=" + url.QueryEscape(platform) +
		"&architecture=" + url.QueryEscape(architecture) +
		"&limit=1&offset=0"
	return s.base() + "/products/" + url.PathEscape(s.ProductID) + "/releases?" + q
}

func (s *Service) base() string {
	if strings.TrimSpace(s.BaseURL) == "" {
		return DefaultAPIBaseURL
	}
	return strings.TrimRight(strings.TrimSpace(s.BaseURL), "/")
}

func (s *Service) channel() string {
	if strings.TrimSpace(s.Channel) == "" {
		return DefaultChannel
	}
	return strings.TrimSpace(s.Channel)
}

// FetchLatestRelease returns the newest release, or nil when the feed has no
// usable release.
func (s *Service) FetchLatestRelease(ctx context.Context, platform, architecture string) (*Release, error) {
	data, err := s.get(ctx, s.ReleaseListURL(platform, architecture))
	if err != nil {
		return nil, err
	}
	list, _ := data["data"].([]any)
	for _, item := range list {
		obj, ok := item.(map[string]any)
		if !ok {
			continue
		}
		rel := parseRelease(obj)
		if rel.Version == "" && rel.TagName == "" {
			continue
		}
		return &rel, nil
	}
	return nil, nil
}

// FetchChannels lists the product's release channels.
func (s *Service) FetchChannels(ctx context.Context) ([]Channel, error) {
	data, err := s.get(ctx, s.base()+"/products/"+url.PathEscape(s.ProductID)+"/channels")
	if err != nil {
		return nil, err
	}
	list, _ := data["data"].([]any)
	out := make([]Channel, 0, len(list))
	for _, item := range list {
		obj, ok := item.(map[string]any)
		if !ok {
			continue
		}
		name := stringField(obj, "name", "id", "slug")
		if name == "" {
			continue
		}
		label := stringField(obj, "label", "display_name", "title")
		if label == "" {
			label = name
		}
		ch := Channel{ID: stringField(obj, "id"), Name: name, Label: label}
		if latest, ok := obj["latest"].(map[string]any); ok {
			rel := parseRelease(latest)
			if rel.Version != "" || rel.TagName != "" {
				ch.Latest = &rel
			}
		}
		out = append(out, ch)
	}
	return out, nil
}

// IsNewer reports whether candidate is a newer version than current by the
// numeric dotted version (build metadata after + ignored).
func IsNewer(current, candidate string) bool {
	cur := parseVersion(current)
	next := parseVersion(candidate)
	for i := 0; i < len(cur) || i < len(next); i++ {
		var a, b int
		if i < len(cur) {
			a = cur[i]
		}
		if i < len(next) {
			b = next[i]
		}
		if b > a {
			return true
		}
		if b < a {
			return false
		}
	}
	return false
}

func parseVersion(v string) []int {
	v = strings.TrimSpace(strings.TrimPrefix(v, "v"))
	if i := strings.IndexAny(v, "+-"); i >= 0 {
		v = v[:i]
	}
	var out []int
	for _, part := range strings.Split(v, ".") {
		n := 0
		started := false
		for _, r := range part {
			if r < '0' || r > '9' {
				break
			}
			started = true
			n = n*10 + int(r-'0')
		}
		if !started {
			break
		}
		out = append(out, n)
	}
	return out
}

func parseRelease(obj map[string]any) Release {
	rel := Release{
		Version: stringField(obj, "version", "tag_name", "tagName"),
		TagName: stringField(obj, "tag_name", "tagName", "version"),
		Name:    stringField(obj, "title", "name"),
		Body:    stringField(obj, "release_notes", "releaseNotes", "body"),
		HTMLURL: stringField(obj, "html_url", "htmlUrl"),
	}
	if rel.Name == "" {
		rel.Name = rel.TagName
	}
	if ts := stringField(obj, "created_at", "createdAt"); ts != "" {
		if t, err := time.Parse(time.RFC3339Nano, ts); err == nil {
			rel.CreatedAt = t.UTC()
		}
	}
	arts, _ := obj["artifacts"].([]any)
	for _, item := range arts {
		a, ok := item.(map[string]any)
		if !ok {
			continue
		}
		art := Artifact{
			Platform:     stringField(a, "platform", "os"),
			Architecture: stringField(a, "architecture", "arch"),
			FileName:     stringField(a, "file_name", "fileName", "name"),
			DownloadURL:  stringField(a, "download_url", "downloadUrl", "url"),
		}
		if n, ok := a["size"].(float64); ok {
			art.Size = int64(n)
		}
		rel.Artifacts = append(rel.Artifacts, art)
	}
	return rel
}

func (s *Service) get(ctx context.Context, rawURL string) (map[string]any, error) {
	client := s.HTTP
	if client == nil {
		client = http.DefaultClient
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("update: HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var out map[string]any
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("update: decode: %w", err)
	}
	return out, nil
}

func stringField(obj map[string]any, names ...string) string {
	for _, name := range names {
		if v, ok := obj[name].(string); ok && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
