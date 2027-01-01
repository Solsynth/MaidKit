package sshx

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"maidkit/internal/model"
)

func TestForwardLocal(t *testing.T) {
	// Target HTTP server reachable through the SSH server's direct-tcpip channel.
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, "hello-from-maidcafe")
	}))
	defer backend.Close()
	targetAddr := backend.Listener.Addr().String()

	sshSrv := startTestSSHServer(t, func(user, password string) bool {
		return user == "alice" && password == "secret"
	})
	host, portStr, _ := net.SplitHostPort(sshSrv.addr)
	port, _ := strconv.Atoi(portStr)

	dialer := &Dialer{
		Credential: func(ctx context.Context, s model.Server) (model.ServerCredential, error) {
			return model.NewPasswordCredential("secret"), nil
		},
		Timeout: 5 * time.Second,
	}
	conn, err := dialer.Dial(context.Background(), model.Server{
		Host:           host,
		Port:           port,
		Username:       "alice",
		ConnectionType: model.ConnectionSSH,
	}, nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()

	fwd, err := conn.ForwardLocal("127.0.0.1:0", targetAddr)
	if err != nil {
		t.Fatalf("ForwardLocal: %v", err)
	}
	defer fwd.Close()
	if fwd.Port() <= 0 {
		t.Fatalf("expected positive local port, got %d", fwd.Port())
	}

	resp, err := http.Get("http://" + fwd.Addr() + "/health")
	if err != nil {
		t.Fatalf("GET through forward: %v", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if string(body) != "hello-from-maidcafe" {
		t.Fatalf("unexpected body: %q", string(body))
	}
}
