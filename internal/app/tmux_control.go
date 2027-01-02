package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

// tmuxEventKind identifies one notification from a tmux -CC client.
type tmuxEventKind int

const (
	tmuxEventOutput tmuxEventKind = iota
	tmuxEventLayout
	tmuxEventWindowAdd
	tmuxEventWindowClose
	tmuxEventWindowRenamed
	tmuxEventWindowPaneChanged
	tmuxEventSessionChanged
	tmuxEventSessionWindowChanged
	tmuxEventExit
	tmuxEventBlock
)

// tmuxEvent is one tmux control-mode notification or completed command block.
type tmuxEvent struct {
	kind tmuxEventKind

	paneID string
	output []byte

	windowID string
	layout   string
	name     string

	sessionID string
	reason    string

	transportLost bool
	block         tmuxBlock
}

// tmuxBlock is one command answer: its lines and whether tmux reported an error.
type tmuxBlock struct {
	number int
	lines  []string
	err    bool
}

// tmuxControlError is returned when the control client cannot be used.
var errTmuxControlClosed = errors.New("tmux control client closed")

var (
	tmuxNewSessionReply = regexp.MustCompile(`^maidkit-new-session:(\$\d+)(?::(\S*))?$`)
	tmuxVersionPattern  = regexp.MustCompile(`^(\d+)\.(\d+)`)
)

const (
	tmuxDCSIntro             = "\x1bP1000p"
	tmuxSendKeysChunkBytes   = 256
	tmuxNewSessionFormat     = "maidkit-new-session:#{session_id}:#{version}"
	tmuxDefaultCommandTimout = 10 * time.Second
)

// tmuxNewSessionNotice carries the -P reply of a newly created session so
// mouse tracking can be applied once the client is ready.
type tmuxNewSessionNotice struct {
	sessionID string
	version   string
}

// tmuxControlClient speaks the tmux -CC control-mode protocol over a stream.
// It parses notifications, correlates command blocks, decodes %output escapes
// and withholds commands until tmux has greeted the client.
type tmuxControlClient struct {
	r io.Reader
	w io.Writer

	mu              sync.Mutex
	completions     map[int]chan tmuxBlock
	queue           []int
	pending         []byte
	nextBlock       int
	openBlock       int
	blockLines      []string
	framingStripped bool
	ready           bool
	deferred        []string
	attachBlock     bool
	closed          bool
	doneClosed      bool
	sawExit         bool
	emittedExit     bool
	lastReason      string
	enableMouse     bool

	events    chan tmuxEvent
	done      chan struct{}
	outNotify chan struct{}
}

// newTmuxControlClient starts consuming r and writing control commands to w.
func newTmuxControlClient(r io.Reader, w io.Writer, enableMouse bool) *tmuxControlClient {
	c := &tmuxControlClient{
		r:           r,
		w:           w,
		completions: map[int]chan tmuxBlock{},
		nextBlock:   1,
		enableMouse: enableMouse,
		events:      make(chan tmuxEvent, 1024),
		done:        make(chan struct{}),
		outNotify:   make(chan struct{}, 1),
	}
	go c.readLoop()
	go c.writeLoop()
	return c
}

// writeLoop drains queued commands to the transport outside the state lock.
// Holding the lock across a blocking Write would deadlock with the reader
// whenever the transport is full in both directions.
func (c *tmuxControlClient) writeLoop() {
	for {
		c.mu.Lock()
		if len(c.deferred) > 0 && c.ready && !c.closed {
			payload := []byte(strings.Join(c.deferred, "\n") + "\n")
			c.deferred = nil
			c.mu.Unlock()
			if c.w != nil {
				if _, err := c.w.Write(payload); err != nil {
					c.finishTransport()
					return
				}
			}
			continue
		}
		c.mu.Unlock()
		select {
		case <-c.outNotify:
		case <-c.done:
			return
		}
	}
}

// tmuxEvents returns the notification stream.
func (c *tmuxControlClient) tmuxEvents() <-chan tmuxEvent { return c.events }

// closed reports whether the control client has finished.
func (c *tmuxControlClient) closedCh() <-chan struct{} { return c.done }

// readLoop reads bytes, extracts control lines and emits events.
func (c *tmuxControlClient) readLoop() {
	buf := make([]byte, 4096)
	for {
		n, err := c.r.Read(buf)
		if n > 0 {
			c.mu.Lock()
			c.pending = append(c.pending, buf[:n]...)
			events, notices := c.drainLocked()
			closed := c.closed
			c.mu.Unlock()
			for _, ev := range events {
				c.emit(ev)
			}
			for _, notice := range notices {
				go c.enableMouseInNewSession(notice.sessionID, notice.version)
			}
			if closed {
				return
			}
		}
		if err != nil {
			c.finishTransport()
			return
		}
	}
}

func (c *tmuxControlClient) emit(ev tmuxEvent) {
	select {
	case c.events <- ev:
	case <-c.done:
	}
}

func (c *tmuxControlClient) sendExit(reason string, transportLost bool) {
	select {
	case c.events <- tmuxEvent{kind: tmuxEventExit, reason: reason, transportLost: transportLost}:
	case <-c.done:
	}
}

// finishTransport handles the stream ending without (or after) tmux's %exit.
func (c *tmuxControlClient) finishTransport() {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	c.closed = true
	emitExit := !c.emittedExit
	reason := c.lastReason
	c.emittedExit = true
	c.deferred = nil
	c.queue = nil
	c.completions = map[int]chan tmuxBlock{}
	closeDone := !c.doneClosed
	c.doneClosed = true
	c.mu.Unlock()
	if emitExit {
		// %exit means tmux really ended the session; a bare close leaves it
		// running on the host, so the binding must keep the tab.
		c.sendExit(reason, !c.sawExit)
	}
	if closeDone {
		close(c.done)
	}
}

// dispose stops the client without claiming tmux ended the session. The
// caller closes the transport, which unblocks the reader goroutine.
func (c *tmuxControlClient) dispose() {
	c.mu.Lock()
	if !c.closed {
		c.closed = true
		c.deferred = nil
		c.queue = nil
		c.completions = map[int]chan tmuxBlock{}
	}
	closeDone := !c.doneClosed
	c.doneClosed = true
	c.mu.Unlock()
	if closeDone {
		close(c.done)
	}
}

// drainLocked consumes complete lines from pending and returns parsed events.
func (c *tmuxControlClient) drainLocked() ([]tmuxEvent, []tmuxNewSessionNotice) {
	var events []tmuxEvent
	var notices []tmuxNewSessionNotice
	for len(c.pending) > 0 {
		if len(c.pending) >= 2 && c.pending[0] == 0x1b && c.pending[1] == '\\' {
			c.pending = c.pending[2:]
			continue
		}
		if len(c.pending) == 1 && c.pending[0] == 0x1b {
			break
		}
		index := bytes.IndexByte(c.pending, '\n')
		if index < 0 {
			break
		}
		lineBytes := c.pending[:index]
		c.pending = c.pending[index+1:]
		line := strings.TrimSuffix(string(lineBytes), "\r")
		evs, notice := c.handleLineLocked(line)
		events = append(events, evs...)
		if notice != nil {
			notices = append(notices, *notice)
		}
	}
	return events, notices
}

func (c *tmuxControlClient) handleLineLocked(line string) ([]tmuxEvent, *tmuxNewSessionNotice) {
	text := line
	if !c.framingStripped {
		if intro := strings.Index(text, tmuxDCSIntro); intro >= 0 {
			text = text[intro+len(tmuxDCSIntro):]
			c.framingStripped = true
			c.attachBlock = true
			c.markReadyLocked()
		} else if strings.HasPrefix(text, "%") {
			// Some transports hand over raw control output without the DCS
			// intro. The first notification proves control mode is live.
			c.framingStripped = true
			c.markReadyLocked()
		} else {
			// Login banner or shell preamble before tmux's DCS greeting.
			return nil, nil
		}
	}
	if !strings.HasPrefix(text, "%") {
		if c.openBlock != 0 {
			c.blockLines = append(c.blockLines, text)
		}
		return nil, nil
	}
	c.markReadyLocked()
	return c.parseNotificationLocked(text)
}

func (c *tmuxControlClient) markReadyLocked() {
	if c.ready || c.closed {
		return
	}
	c.ready = true
	c.wakeWriterLocked()
}

func (c *tmuxControlClient) wakeWriterLocked() {
	select {
	case c.outNotify <- struct{}{}:
	default:
	}
}

func (c *tmuxControlClient) sendLocked(line string) {
	if c.closed {
		return
	}
	c.deferred = append(c.deferred, line)
	if c.ready {
		c.wakeWriterLocked()
	}
}

func (c *tmuxControlClient) parseNotificationLocked(line string) ([]tmuxEvent, *tmuxNewSessionNotice) {
	space := strings.IndexByte(line, ' ')
	name, rest := line, ""
	if space >= 0 {
		name, rest = line[:space], line[space+1:]
	}
	switch name {
	case "%begin":
		fields := strings.Fields(rest)
		if len(fields) < 2 {
			return nil, nil
		}
		number, err := strconv.Atoi(fields[1])
		if err != nil {
			return nil, nil
		}
		c.openBlock = number
		c.blockLines = nil
		return nil, nil
	case "%end", "%error":
		fields := strings.Fields(rest)
		if len(fields) < 2 {
			return nil, nil
		}
		reported, err := strconv.Atoi(fields[1])
		if err != nil {
			return nil, nil
		}
		wasAttach := c.attachBlock
		c.attachBlock = false
		lines := append([]string(nil), c.blockLines...)
		c.blockLines = nil
		c.openBlock = 0
		if wasAttach {
			c.markReadyLocked()
			if name == "%end" && len(lines) == 1 && c.enableMouse {
				if match := tmuxNewSessionReply.FindStringSubmatch(strings.TrimSpace(lines[0])); match != nil {
					return nil, &tmuxNewSessionNotice{sessionID: match[1], version: match[2]}
				}
			}
			return nil, nil
		}
		number := reported
		if _, ok := c.completions[reported]; !ok && len(c.queue) > 0 {
			// tmux answers commands in order; a mismatched counter still
			// belongs to the oldest command in flight.
			number = c.queue[0]
		}
		ch, ok := c.completions[number]
		if ok {
			delete(c.completions, number)
		}
		for i, queued := range c.queue {
			if queued == number {
				c.queue = append(c.queue[:i], c.queue[i+1:]...)
				break
			}
		}
		block := tmuxBlock{number: number, lines: lines, err: name == "%error"}
		if ok && ch != nil {
			select {
			case ch <- block:
			default:
			}
		}
		return []tmuxEvent{{kind: tmuxEventBlock, block: block}}, nil
	case "%output":
		paneID, payload, ok := strings.Cut(rest, " ")
		if !ok {
			return nil, nil
		}
		return []tmuxEvent{{kind: tmuxEventOutput, paneID: paneID, output: decodeTmuxEscapes(payload)}}, nil
	case "%extended-output":
		paneID, payload, ok := strings.Cut(rest, " ")
		if !ok {
			return nil, nil
		}
		if colon := strings.Index(payload, ": "); colon >= 0 {
			payload = payload[colon+2:]
		} else {
			payload = ""
		}
		return []tmuxEvent{{kind: tmuxEventOutput, paneID: paneID, output: decodeTmuxEscapes(payload)}}, nil
	case "%layout-change":
		windowID, layout, ok := parseTmuxLayoutChange(rest)
		if !ok {
			return nil, nil
		}
		return []tmuxEvent{{kind: tmuxEventLayout, windowID: windowID, layout: layout}}, nil
	case "%window-add":
		return []tmuxEvent{{kind: tmuxEventWindowAdd, windowID: strings.TrimSpace(rest)}}, nil
	case "%window-close":
		return []tmuxEvent{{kind: tmuxEventWindowClose, windowID: strings.TrimSpace(rest)}}, nil
	case "%window-renamed":
		windowID, windowName, ok := strings.Cut(rest, " ")
		if !ok {
			return []tmuxEvent{{kind: tmuxEventWindowRenamed, windowID: strings.TrimSpace(rest)}}, nil
		}
		return []tmuxEvent{{kind: tmuxEventWindowRenamed, windowID: windowID, name: windowName}}, nil
	case "%window-pane-changed":
		fields := strings.Fields(rest)
		if len(fields) < 2 {
			return nil, nil
		}
		return []tmuxEvent{{kind: tmuxEventWindowPaneChanged, windowID: fields[0], paneID: fields[1]}}, nil
	case "%session-changed":
		// tmux sends %session-changed $id name; the name is what the user sees.
		name := strings.TrimSpace(rest)
		if split := strings.IndexByte(rest, ' '); split >= 0 {
			name = rest[split+1:]
		}
		return []tmuxEvent{{kind: tmuxEventSessionChanged, name: name}}, nil
	case "%session-window-changed":
		fields := strings.Fields(rest)
		if len(fields) < 2 {
			return nil, nil
		}
		return []tmuxEvent{{kind: tmuxEventSessionWindowChanged, sessionID: fields[0], windowID: fields[1]}}, nil
	case "%exit":
		reason := strings.TrimSpace(rest)
		c.lastReason = reason
		c.sawExit = true
		c.emittedExit = true
		return []tmuxEvent{{kind: tmuxEventExit, reason: reason, transportLost: false}}, nil
	}
	return nil, nil
}

func parseTmuxLayoutChange(rest string) (string, string, bool) {
	space := strings.IndexByte(rest, ' ')
	windowID := strings.TrimSpace(rest)
	if space < 0 {
		return "", "", false
	}
	windowID = rest[:space]
	remainder := strings.TrimLeft(rest[space+1:], " \t")
	if remainder == "" {
		return "", "", false
	}
	if !strings.HasPrefix(remainder, "{") {
		end := strings.IndexByte(remainder, ' ')
		layout := remainder
		if end >= 0 {
			layout = remainder[:end]
		}
		return windowID, layout, true
	}
	depth, inString, end := 0, false, -1
	for i := 0; i < len(remainder); i++ {
		ch := remainder[i]
		if inString {
			if ch == '\\' {
				i++
				continue
			}
			if ch == '"' {
				inString = false
			}
			continue
		}
		switch ch {
		case '"':
			inString = true
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				end = i
			}
		}
		if end >= 0 {
			break
		}
	}
	if end < 0 {
		return "", "", false
	}
	return windowID, remainder[:end+1], true
}

// decodeTmuxEscapes turns tmux's octal and backslash escapes into raw bytes.
// Non-ASCII UTF-8 bytes in the line are already the bytes the emulator wants.
func decodeTmuxEscapes(value string) []byte {
	out := make([]byte, 0, len(value))
	for i := 0; i < len(value); i++ {
		ch := value[i]
		if ch != '\\' {
			out = append(out, ch)
			continue
		}
		if i+1 >= len(value) {
			out = append(out, ch)
			continue
		}
		next := value[i+1]
		if next == '\\' {
			out = append(out, '\\')
			i++
			continue
		}
		if next >= '0' && next <= '7' && i+3 < len(value) {
			octal := value[i+1 : i+4]
			if decoded, err := strconv.ParseUint(octal, 8, 8); err == nil {
				out = append(out, byte(decoded))
				i += 3
				continue
			}
		}
		out = append(out, ch)
	}
	return out
}

// command runs one command and waits for its block.
func (c *tmuxControlClient) command(line string) (tmuxBlock, error) {
	ctx, cancel := context.WithTimeout(context.Background(), tmuxDefaultCommandTimout)
	defer cancel()
	return c.commandCtx(ctx, line)
}

// commandCtx runs one control command, honoring ctx while waiting for its block.
func (c *tmuxControlClient) commandCtx(ctx context.Context, line string) (tmuxBlock, error) {
	if strings.ContainsAny(line, "\r\n") {
		return tmuxBlock{}, fmt.Errorf("tmux command must be one line")
	}
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return tmuxBlock{}, errTmuxControlClosed
	}
	number := c.nextBlock
	c.nextBlock++
	ch := make(chan tmuxBlock, 1)
	c.completions[number] = ch
	c.queue = append(c.queue, number)
	c.sendLocked(line)
	c.mu.Unlock()
	select {
	case block := <-ch:
		return block, nil
	case <-c.done:
		return tmuxBlock{}, errTmuxControlClosed
	case <-ctx.Done():
		return tmuxBlock{}, ctx.Err()
	}
}

// sendCommand queues one command without waiting for its block. The block is
// still accounted for so later completions stay correlated.
func (c *tmuxControlClient) sendCommand(line string) {
	if strings.ContainsAny(line, "\r\n") {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return
	}
	number := c.nextBlock
	c.nextBlock++
	c.completions[number] = make(chan tmuxBlock, 1)
	c.queue = append(c.queue, number)
	c.sendLocked(line)
}

// sendKeys sends bytes to a tmux pane as hex-encoded keystrokes.
func (c *tmuxControlClient) sendKeys(paneID string, data []byte) {
	if len(data) == 0 {
		return
	}
	for start := 0; start < len(data); start += tmuxSendKeysChunkBytes {
		end := start + tmuxSendKeysChunkBytes
		if end > len(data) {
			end = len(data)
		}
		chunk := data[start:end]
		var b strings.Builder
		b.WriteString("send-keys -H -t ")
		b.WriteString(paneID)
		for _, value := range chunk {
			fmt.Fprintf(&b, " %02X", value)
		}
		c.sendCommand(b.String())
	}
}

// resizeClient reports the client extent tmux uses to size its windows.
func (c *tmuxControlClient) resizeClient(cols, rows int) {
	if cols <= 0 || rows <= 0 {
		return
	}
	c.sendCommand(fmt.Sprintf("refresh-client -C %dx%d", cols, rows))
}

// detach detaches this control client, leaving the session running.
func (c *tmuxControlClient) detach(ctx context.Context) error {
	_, err := c.commandCtx(ctx, "detach-client")
	return err
}

func tmuxMouseOnByDefault(version string) bool {
	match := tmuxVersionPattern.FindStringSubmatch(version)
	if match == nil {
		return false
	}
	major, _ := strconv.Atoi(match[1])
	minor, _ := strconv.Atoi(match[2])
	return major > 3 || (major == 3 && minor >= 8)
}

func (c *tmuxControlClient) enableMouseInNewSession(sessionID, version string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	block, err := c.commandCtx(ctx, "show-options -gv mouse")
	if err != nil || block.err {
		return
	}
	value := ""
	if len(block.lines) == 1 {
		value = strings.TrimSpace(block.lines[0])
	}
	if value == "on" || (value == "off" && tmuxMouseOnByDefault(version)) {
		return
	}
	c.sendCommand("set-option -oq -t '" + sessionID + "' mouse on")
}
