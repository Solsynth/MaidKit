package maidcafe

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// StreamEventType enumerates the MaidCafe daemon SSE event names.
type StreamEventType string

const (
	StreamEventHello           StreamEventType = "hello"
	StreamEventMetric          StreamEventType = "metric"
	StreamEventContainers      StreamEventType = "containers"
	StreamEventImages          StreamEventType = "images"
	StreamEventProcesses       StreamEventType = "processes"
	StreamEventSystemd         StreamEventType = "systemd"
	StreamEventRuntimes        StreamEventType = "runtimes"
	StreamEventDatabaseMetrics StreamEventType = "databaseMetrics"
	StreamEventLogs            StreamEventType = "logs"
)

// StreamEvent is one decoded SSE frame from GET /api/v1/stream.
type StreamEvent struct {
	Type StreamEventType
	Data map[string]any
	Raw  string
}

// ParseSSEFrames reads text/event-stream frames from r until EOF or ctx ends,
// delivering each decoded event to emit.
func ParseSSEFrames(ctx context.Context, r io.Reader, emit func(StreamEvent)) error {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 64<<10), 8<<20)
	var eventName string
	var dataLines []string
	flush := func() {
		if len(dataLines) == 0 && eventName == "" {
			return
		}
		raw := strings.Join(dataLines, "\n")
		ev := StreamEvent{
			Type: StreamEventType(strings.TrimSpace(eventName)),
			Raw:  raw,
		}
		if raw != "" {
			var obj map[string]any
			if json.Unmarshal([]byte(raw), &obj) == nil {
				ev.Data = obj
				if ev.Type == "" {
					if t, ok := obj["type"].(string); ok {
						ev.Type = StreamEventType(strings.TrimSpace(t))
					}
				}
			}
		}
		if ev.Type == "" {
			ev.Type = StreamEventMetric
		}
		eventName = ""
		dataLines = nil
		if emit != nil {
			emit(ev)
		}
	}
	for scanner.Scan() {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}
		line := strings.TrimSuffix(scanner.Text(), "\r")
		if line == "" {
			flush()
			continue
		}
		if strings.HasPrefix(line, ":") {
			continue
		}
		field, val, hasColon := strings.Cut(line, ":")
		if hasColon && strings.HasPrefix(val, " ") {
			val = val[1:]
		}
		switch field {
		case "event":
			eventName = val
		case "data":
			dataLines = append(dataLines, val)
		}
	}
	flush()
	if err := scanner.Err(); err != nil {
		return err
	}
	return nil
}

// StreamEvents opens GET /api/v1/stream with optional event filtering and
// processesLimit, calling emit for each frame until ctx is cancelled or the
// daemon closes the stream. Uses a 10-second header timeout only.
func (c *Client) StreamEvents(ctx context.Context, events []StreamEventType, processesLimit int, emit func(StreamEvent)) error {
	if c == nil || c.http == nil {
		return errors.New("maidcafe: client is not open")
	}
	path := "/api/v1/stream"
	var filtered []string
	for _, ev := range events {
		if ev != "" && ev != StreamEventHello {
			filtered = append(filtered, string(ev))
		}
	}
	if len(filtered) > 0 {
		q := url.Values{
			"events":         {strings.Join(filtered, ",")},
			"processesLimit": {strconv.Itoa(processesLimit)},
		}
		path += "?" + q.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "text/event-stream")
	if strings.TrimSpace(c.Secret) != "" {
		req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(c.Secret))
	}
	// Copy transport settings without the client's overall request timeout so
	// a healthy long-lived SSE stream never gets killed after 8 seconds.
	streamClient := &http.Client{
		Transport: c.http.Transport,
	}
	headerCtx, cancelHeader := context.WithTimeout(ctx, 10*time.Second)
	defer cancelHeader()
	// Use a dedicated done channel only for the header phase.
	type result struct {
		resp *http.Response
		err  error
	}
	ch := make(chan result, 1)
	go func() {
		resp, err := streamClient.Do(req)
		ch <- result{resp: resp, err: err}
	}()
	var resp *http.Response
	select {
	case <-headerCtx.Done():
		return headerCtx.Err()
	case res := <-ch:
		if res.err != nil {
			return res.err
		}
		resp = res.resp
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized {
		return ErrUnauthorized
	}
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("maidcafe: stream request failed (%d)", resp.StatusCode)
	}
	return ParseSSEFrames(ctx, resp.Body, emit)
}
