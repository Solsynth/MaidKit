package sshx

import (
	"context"
	"net"
	"testing"
	"time"

	"maidkit/internal/model"
)

func TestDialerCustomDial(t *testing.T) {
	srv := startTestSSHServer(t, func(user, password string) bool {
		return user == "tester" && password == "secret"
	})
	server := model.Server{Name: "tailnet-box", Host: "box.tailnet.ts.net", Port: 2222, Username: "tester"}
	pw := "secret"
	cred := model.ServerCredential{Type: model.CredentialPassword, Password: &pw}
	var made int32
	dialer := &Dialer{
		Credential: func(context.Context, model.Server) (model.ServerCredential, error) { return cred, nil },
		Timeout:    5 * time.Second,
		BaseDial: func(ctx context.Context, network, addr string) (net.Conn, error) {
			made++
			if network != "tcp" || addr != "box.tailnet.ts.net:2222" {
				t.Errorf("custom dial called with %s %s", network, addr)
			}
			return (&net.Dialer{}).DialContext(ctx, "tcp", srv.addr)
		},
	}
	conn, err := dialer.Dial(context.Background(), server, func(string, string) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if made == 0 {
		t.Fatal("custom dial was not used")
	}
}
