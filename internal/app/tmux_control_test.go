package app

import (
	"bufio"
	"bytes"
	"net"
	"reflect"
	"strings"
	"testing"
	"time"
)

func nextTmuxTestEvent(t *testing.T, c *tmuxControlClient, skipBlocks bool) tmuxEvent {
	t.Helper()
	deadline := time.After(2 * time.Second)
	for {
		select {
		case ev := <-c.tmuxEvents():
			if skipBlocks && ev.kind == tmuxEventBlock {
				continue
			}
			return ev
		case <-deadline:
			t.Fatal("timed out waiting for tmux event")
		}
	}
}

func TestTmuxControlClientDefersAndCorrelatesCommands(t *testing.T) {
	client, server := net.Pipe()
	defer client.Close()
	defer server.Close()
	c := newTmuxControlClient(client, client, false)
	defer c.dispose()

	type result struct {
		block tmuxBlock
		err   error
	}
	done := make(chan result, 1)
	go func() {
		block, err := c.command("display-message -p hi")
		done <- result{block: block, err: err}
	}()

	// Commands issued before tmux's greeting must wait for the DCS intro.
	_ = server.SetReadDeadline(time.Now().Add(60 * time.Millisecond))
	reader := bufio.NewReader(server)
	if _, err := reader.ReadString('\n'); err == nil {
		t.Fatal("command was written before tmux control greeting")
	}
	_ = server.SetReadDeadline(time.Time{})

	_, _ = server.Write([]byte("\x1bP1000p%begin 0 0 0\r\n%end 0 0 0\r\n"))
	line, err := reader.ReadString('\n')
	if err != nil {
		t.Fatalf("read deferred command: %v", err)
	}
	if strings.TrimSpace(line) != "display-message -p hi" {
		t.Fatalf("deferred command = %q", strings.TrimSpace(line))
	}
	_, _ = server.Write([]byte("%begin 0 1 0\r\nhello\r\nsecond\r\n%end 0 1 0\r\n"))
	select {
	case got := <-done:
		if got.err != nil {
			t.Fatalf("command error: %v", got.err)
		}
		if got.block.err || !reflect.DeepEqual(got.block.lines, []string{"hello", "second"}) {
			t.Fatalf("block = %+v", got.block)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("command timed out")
	}

	// send-keys encodes bytes as hex and chunks them.
	go c.sendKeys("%7", []byte{0x1b, '[', 'A', 0x0d})
	line, err = reader.ReadString('\n')
	if err != nil {
		t.Fatalf("read send-keys: %v", err)
	}
	want := "send-keys -H -t %7 1B 5B 41 0D"
	if strings.TrimSpace(line) != want {
		t.Fatalf("send-keys = %q, want %q", strings.TrimSpace(line), want)
	}
	_, _ = server.Write([]byte("%begin 0 2 0\r\n%end 0 2 0\r\n"))

	go c.resizeClient(101, 33)
	line, err = reader.ReadString('\n')
	if err != nil {
		t.Fatalf("read resize-client: %v", err)
	}
	if strings.TrimSpace(line) != "refresh-client -C 101x33" {
		t.Fatalf("resize command = %q", strings.TrimSpace(line))
	}
	_, _ = server.Write([]byte("%begin 0 3 0\r\n%end 0 3 0\r\n"))

	// One %output line carries a UTF-8 glyph and octal/backslash escapes.
	_, _ = server.Write([]byte("%output %1 hi\\040there\\033[31m\\303\\251\\\\!\\015\\012\r\n"))
	ev := nextTmuxTestEvent(t, c, true)
	wantBytes := append([]byte("hi there\x1b[31m"), []byte("é")...)
	wantBytes = append(wantBytes, '\\', '!', '\r', '\n')
	if ev.kind != tmuxEventOutput || ev.paneID != "%1" || !bytes.Equal(ev.output, wantBytes) {
		t.Fatalf("output event = %+v wanted %q", ev, wantBytes)
	}

	// %extended-output strips its metadata up to ": ".
	_, _ = server.Write([]byte("%extended-output %2 0 12 : ext\\012\r\n"))
	ev = nextTmuxTestEvent(t, c, true)
	if ev.kind != tmuxEventOutput || ev.paneID != "%2" || string(ev.output) != "ext\n" {
		t.Fatalf("extended output event = %+v", ev)
	}

	// A JSON layout containing spaces is framed by balanced braces.
	layout := `{"V":2,"L":{"t":"p","I":"%1","w":80,"h":24}}`
	_, _ = server.Write([]byte("%layout-change @1 " + layout + " extra\r\n"))
	ev = nextTmuxTestEvent(t, c, true)
	if ev.kind != tmuxEventLayout || ev.windowID != "@1" || ev.layout != layout {
		t.Fatalf("layout event = %+v", ev)
	}

	_, _ = server.Write([]byte("%window-renamed @1 build shell\r\n%window-pane-changed @1 %4\r\n%session-window-changed $0 @1\r\n"))
	if ev = nextTmuxTestEvent(t, c, true); ev.kind != tmuxEventWindowRenamed || ev.windowID != "@1" || ev.name != "build shell" {
		t.Fatalf("rename event = %+v", ev)
	}
	if ev = nextTmuxTestEvent(t, c, true); ev.kind != tmuxEventWindowPaneChanged || ev.windowID != "@1" || ev.paneID != "%4" {
		t.Fatalf("pane changed event = %+v", ev)
	}
	if ev = nextTmuxTestEvent(t, c, true); ev.kind != tmuxEventSessionWindowChanged || ev.sessionID != "$0" || ev.windowID != "@1" {
		t.Fatalf("session window event = %+v", ev)
	}

	// %exit means tmux ended the session, not a transport loss.
	_, _ = server.Write([]byte("%exit server exited\r\n"))
	ev = nextTmuxTestEvent(t, c, true)
	if ev.kind != tmuxEventExit || ev.transportLost || ev.reason != "server exited" {
		t.Fatalf("exit event = %+v", ev)
	}

	// Closing the socket without %exit is a transport loss; a fresh client
	// reports the same distinction.
	client2, server2 := net.Pipe()
	c2 := newTmuxControlClient(client2, client2, false)
	go func() {
		_, _ = server2.Write([]byte("\x1bP1000p%begin 0 0 0\r\n%end 0 0 0\r\n"))
		time.Sleep(20 * time.Millisecond)
		_ = server2.Close()
	}()
	ev = nextTmuxTestEvent(t, c2, true)
	if ev.kind != tmuxEventExit || !ev.transportLost {
		t.Fatalf("transport loss exit = %+v", ev)
	}
	_ = client2.Close()
	c2.dispose()
}
