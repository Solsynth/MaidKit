package app

import (
	"io"
	"net"
	"strings"
	"sync"
	"testing"

	"maidkit/internal/model"
)

func TestSerialConsoleSessionOpensAndCloses(t *testing.T) {
	application, tt := unlockedApp(t)
	cfg := model.DefaultSerialConfig()
	cfg.Device = "/dev/tty.fake"
	cfg.BaudRate = 9600
	srv, err := application.store.CreateServer(application.ctx, model.ServerDraft{
		Name: "console", Host: cfg.Device, ConnectionType: model.ConnectionSerial,
		Serial: &cfg,
	})
	if err != nil {
		t.Fatal(err)
	}
	application.refreshData()
	appSide, termSide := net.Pipe()
	defer termSide.Close()
	var mu sync.Mutex
	var opened model.SerialConfig
	closed := false
	application.serialOpener = func(got model.SerialConfig) (io.ReadWriteCloser, error) {
		mu.Lock()
		opened = got
		mu.Unlock()
		return &trackedPipe{Conn: appSide, onClose: func() {
			mu.Lock()
			closed = true
			mu.Unlock()
		}}, nil
	}

	application.connectServer(srv)
	tt.Frame()
	waitFor(t, tt, func() bool {
		sess := application.sessionByID(application.activeSession.Peek())
		return sess != nil && sess.ready.Peek()
	}, "serial session ready")
	sess := application.sessionByID(application.activeSession.Peek())
	if sess == nil || sess.serial == nil {
		t.Fatalf("serial session missing port: %+v", sess)
	}
	mu.Lock()
	if opened.Device != "/dev/tty.fake" || opened.BaudRate != 9600 {
		t.Fatalf("opened config = %+v", opened)
	}
	mu.Unlock()

	// Bytes from the device reach the terminal screen.
	_, _ = termSide.Write([]byte("boot ok\r\n"))
	waitFor(t, tt, func() bool {
		return sess.term != nil && strings.Contains(sess.term.Text(), "boot ok")
	}, "serial output")

	application.closeSession(sess.ID)
	tt.Frame()
	mu.Lock()
	gotClosed := closed
	mu.Unlock()
	if !gotClosed {
		t.Fatal("closing the session did not close the serial port")
	}
}

func TestSerialConsoleOpenerFailureShowsError(t *testing.T) {
	application, tt := unlockedApp(t)
	cfg := model.DefaultSerialConfig()
	cfg.Device = "/dev/tty.missing"
	srv, err := application.store.CreateServer(application.ctx, model.ServerDraft{
		Name: "console", Host: cfg.Device, ConnectionType: model.ConnectionSerial,
		Serial: &cfg,
	})
	if err != nil {
		t.Fatal(err)
	}
	application.refreshData()
	application.serialOpener = func(model.SerialConfig) (io.ReadWriteCloser, error) {
		return nil, io.ErrUnexpectedEOF
	}
	application.connectServer(srv)
	tt.Frame()
	waitFor(t, tt, func() bool {
		sess := application.sessionByID(application.activeSession.Peek())
		return sess != nil && sess.status.Peek() == "failed"
	}, "serial failure")
	if !tt.HasText("Could not open the terminal") {
		t.Fatalf("failure UI missing: %q", tt.Texts())
	}
}

type trackedPipe struct {
	net.Conn
	once    sync.Once
	onClose func()
}

func (p *trackedPipe) Close() error {
	p.once.Do(p.onClose)
	return p.Conn.Close()
}
