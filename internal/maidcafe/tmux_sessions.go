package maidcafe

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"
)

// TmuxSession is one tmux session running on a daemon host, detached from any
// MaidKit pane. It mirrors the daemon's /api/v1/terminal/sessions rows and the
// output of `tmux list-sessions` over SSH, which ask tmux for the same fields.
type TmuxSession struct {
	Name     string
	Windows  int
	Created  int64 // unix seconds
	Attached int   // how many clients are attached right now; zero means background
}

// TmuxSessions lists the tmux sessions the daemon host runs. A daemon without
// the route, or one whose tmux is absent (HTTP 501), returns
// ErrRouteMissing so callers can report "tmux unavailable" as a normal state
// instead of a failure.
func (c *Client) TmuxSessions(ctx context.Context, user string) ([]TmuxSession, error) {
	path := "/api/v1/terminal/sessions"
	if strings.TrimSpace(user) != "" {
		path += "?user=" + user
	}
	var out struct {
		OK       bool              `json:"ok"`
		Tmux     bool              `json:"tmux"`
		Sessions []jsonTmuxSession `json:"sessions"`
	}
	if err := c.doJSON(ctx, http.MethodGet, path, nil, c.Secret, "", &out); err != nil {
		return nil, err
	}
	sessions := make([]TmuxSession, 0, len(out.Sessions))
	for _, row := range out.Sessions {
		if row.Name == "" {
			continue
		}
		sessions = append(sessions, TmuxSession{
			Name:     row.Name,
			Windows:  row.Windows,
			Created:  row.Created,
			Attached: row.Attached,
		})
	}
	return sessions, nil
}

// KillTmuxSession ends one tmux session by name, every process in it.
func (c *Client) KillTmuxSession(ctx context.Context, name, user string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return fmt.Errorf("maidcafe: tmux session name is required")
	}
	path := "/api/v1/terminal/sessions/" + name
	if strings.TrimSpace(user) != "" {
		path += "?user=" + user
	}
	return c.doJSON(ctx, http.MethodDelete, path, nil, c.Secret, "", nil)
}

// jsonTmuxSession is the wire shape of one listing row.
type jsonTmuxSession struct {
	Name     string `json:"name"`
	Windows  int    `json:"windows"`
	Created  int64  `json:"created"`
	Attached int    `json:"attached"`
}

// ParseTmuxSessionRows parses `session_name\twindows\tcreated\tattached`
// rows, the format both transports ask tmux for. A row that does not parse is
// skipped rather than failing the listing.
func ParseTmuxSessionRows(output string) []TmuxSession {
	var sessions []TmuxSession
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		fields := strings.Split(line, "\t")
		if len(fields) < 4 {
			continue
		}
		windows, errW := strconv.Atoi(strings.TrimSpace(fields[1]))
		created, errC := strconv.ParseInt(strings.TrimSpace(fields[2]), 10, 64)
		attached, errA := strconv.Atoi(strings.TrimSpace(fields[3]))
		if errW != nil || errC != nil || errA != nil {
			continue
		}
		sessions = append(sessions, TmuxSession{
			Name:     strings.TrimSpace(fields[0]),
			Windows:  windows,
			Created:  created,
			Attached: attached,
		})
	}
	return sessions
}
