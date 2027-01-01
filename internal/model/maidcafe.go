package model

import (
	"net"
	"net/url"
	"strconv"
	"strings"
)

// ServerHealthStatus is the MaidCafe daemon's scored health band.
type ServerHealthStatus string

const (
	HealthHealthy  ServerHealthStatus = "healthy"
	HealthDegraded ServerHealthStatus = "degraded"
	HealthCritical ServerHealthStatus = "critical"
)

// ServerHealth is the daemon's weighted host health score (0..100) and band.
type ServerHealth struct {
	Score  int
	Status ServerHealthStatus
}

// ParseServerHealth validates a wire score (0..100) and band name. Returns nil
// when either half is missing, unknown, or out of range.
func ParseServerHealth(score *int, status string) *ServerHealth {
	if score == nil || *score < 0 || *score > 100 {
		return nil
	}
	var band ServerHealthStatus
	switch strings.ToLower(strings.TrimSpace(status)) {
	case string(HealthHealthy):
		band = HealthHealthy
	case string(HealthDegraded):
		band = HealthDegraded
	case string(HealthCritical):
		band = HealthCritical
	default:
		return nil
	}
	return &ServerHealth{Score: *score, Status: band}
}

// DiskUsage describes one mounted filesystem's capacity.
type DiskUsage struct {
	Mount       string
	Filesystem  string
	TotalKB     int64
	AvailableKB int64
}

// UsedKB returns TotalKB - AvailableKB, clamped at 0.
func (d DiskUsage) UsedKB() int64 {
	if d.TotalKB <= 0 || d.AvailableKB < 0 {
		return 0
	}
	if d.AvailableKB >= d.TotalKB {
		return 0
	}
	return d.TotalKB - d.AvailableKB
}

// MaidCafeEndpointOverride returns the stored MaidCafe terminal URL when it
// points at a non-loopback host (e.g. an HTTPS reverse proxy). Loopback
// addresses belong to the local SSH forward route and return "".
func (s Server) MaidCafeEndpointOverride() string {
	if s.MaidCafeTerminalURL == nil {
		return ""
	}
	raw := strings.TrimSpace(*s.MaidCafeTerminalURL)
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" {
		return ""
	}
	if isLoopbackHost(u.Hostname()) {
		return ""
	}
	return strings.TrimRight(raw, "/")
}

// MaidCafeDirectEndpoint returns the MaidCafe URL this client can dial
// directly without an SSH forward, or "" when an SSH forward is required.
// For ConnectionMaidCafe rows (which have no SSH transport), even a loopback
// URL is returned as-is.
func (s Server) MaidCafeDirectEndpoint() string {
	if s.ConnectionType == ConnectionMaidCafe {
		if s.MaidCafeTerminalURL == nil {
			return ""
		}
		raw := strings.TrimSpace(*s.MaidCafeTerminalURL)
		if raw == "" {
			return ""
		}
		u, err := url.Parse(raw)
		if err != nil || u.Hostname() == "" {
			return ""
		}
		return strings.TrimRight(raw, "/")
	}
	return s.MaidCafeEndpointOverride()
}

// MaidCafeForwardPort returns the daemon port already known for this server
// (from MaidCafeTerminalPort or a port embedded in MaidCafeTerminalURL), or 0
// when no port has been learned yet.
func (s Server) MaidCafeForwardPort() int {
	if s.MaidCafeTerminalPort != nil && *s.MaidCafeTerminalPort > 0 && *s.MaidCafeTerminalPort <= 65535 {
		return int(*s.MaidCafeTerminalPort)
	}
	for _, ptr := range []*string{s.MaidCafeTerminalURL, s.MaidCafeDaemonURL} {
		if ptr == nil {
			continue
		}
		raw := strings.TrimSpace(*ptr)
		if raw == "" {
			continue
		}
		u, err := url.Parse(raw)
		if err != nil {
			continue
		}
		if p := u.Port(); p != "" {
			if n, err := strconv.Atoi(p); err == nil && n > 0 && n <= 65535 {
				return n
			}
		}
	}
	return 0
}

func isLoopbackHost(host string) bool {
	h := strings.ToLower(strings.TrimSpace(strings.Trim(host, "[]")))
	if h == "localhost" {
		return true
	}
	if ip := net.ParseIP(h); ip != nil {
		return ip.IsLoopback()
	}
	return false
}
