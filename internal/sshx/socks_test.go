package sshx

import (
	"context"
	"encoding/binary"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"maidkit/internal/model"
)

func TestForwardLocalSocks5(t *testing.T) {
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "via-socks")
	}))
	defer backend.Close()
	targetAddr := backend.Listener.Addr().String()
	targetHost, targetPortStr, _ := net.SplitHostPort(targetAddr)
	targetPort, _ := strconv.Atoi(targetPortStr)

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
		Host: host, Port: port, Username: "alice", ConnectionType: model.ConnectionSSH,
	}, nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()

	fwd, err := conn.ForwardLocalSocks5("127.0.0.1:0")
	if err != nil {
		t.Fatalf("ForwardLocalSocks5: %v", err)
	}
	defer fwd.Close()
	if fwd.Port() <= 0 {
		t.Fatalf("port = %d", fwd.Port())
	}

	client, err := net.DialTimeout("tcp", fwd.Addr(), 3*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	_ = client.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := client.Write([]byte{5, 1, 0}); err != nil {
		t.Fatal(err)
	}
	auth := make([]byte, 2)
	if _, err := io.ReadFull(client, auth); err != nil || auth[0] != 5 || auth[1] != 0 {
		t.Fatalf("auth reply = %v err=%v", auth, err)
	}
	req := []byte{5, 1, 0, 3, byte(len(targetHost))}
	req = append(req, targetHost...)
	req = append(req, byte(targetPort>>8), byte(targetPort))
	if _, err := client.Write(req); err != nil {
		t.Fatal(err)
	}
	reply := make([]byte, 10)
	if _, err := io.ReadFull(client, reply); err != nil || reply[1] != 0 {
		t.Fatalf("connect reply = %v err=%v", reply, err)
	}
	httpReq := "GET / HTTP/1.1\r\nHost: " + targetHost + "\r\nConnection: close\r\n\r\n"
	if _, err := client.Write([]byte(httpReq)); err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(client)
	if err != nil {
		t.Fatal(err)
	}
	if !containsBytes(body, []byte("via-socks")) {
		t.Fatalf("response = %q", string(body))
	}
	_ = binary.BigEndian
}

func containsBytes(hay, needle []byte) bool {
	for i := 0; i+len(needle) <= len(hay); i++ {
		ok := true
		for j := range needle {
			if hay[i+j] != needle[j] {
				ok = false
				break
			}
		}
		if ok {
			return true
		}
	}
	return false
}
