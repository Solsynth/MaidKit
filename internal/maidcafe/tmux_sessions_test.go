package maidcafe

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestParseTmuxSessionRows(t *testing.T) {
	out := "maidkit-web\t2\t1700000000\t1\r\n" +
		"broken row without tabs\n" +
		"build\t1\t1700000100\t0\n" +
		"nope\tx\ty\tz\n" +
		"\n"
	rows := ParseTmuxSessionRows(out)
	if len(rows) != 2 {
		t.Fatalf("rows = %+v", rows)
	}
	if rows[0].Name != "maidkit-web" || rows[0].Windows != 2 || rows[0].Created != 1700000000 || rows[0].Attached != 1 {
		t.Fatalf("first row = %+v", rows[0])
	}
	if rows[1].Name != "build" || rows[1].Attached != 0 {
		t.Fatalf("second row = %+v", rows[1])
	}
}

func TestClientTmuxSessionsAndKill(t *testing.T) {
	var killed string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/health":
			_, _ = w.Write([]byte(`{"ok":true}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/terminal/sessions":
			if got := r.URL.Query().Get("user"); got != "deploy" {
				t.Errorf("user query = %q", got)
			}
			_, _ = w.Write([]byte(`{"ok":true,"tmux":true,"sessions":[{"name":"maidkit-web","windows":2,"created":1700000000,"attached":1},{"name":"build","windows":1,"created":1700000100,"attached":0}]}`))
		case r.Method == http.MethodDelete && r.URL.Path == "/api/v1/terminal/sessions/build":
			killed = r.URL.Query().Get("user")
			_, _ = w.Write([]byte(`{"ok":true}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	client, err := OpenDirect(context.Background(), srv.URL, "secret")
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	sessions, err := client.TmuxSessions(context.Background(), "deploy")
	if err != nil {
		t.Fatal(err)
	}
	if len(sessions) != 2 || sessions[0].Name != "maidkit-web" || sessions[0].Attached != 1 || sessions[1].Windows != 1 {
		t.Fatalf("sessions = %+v", sessions)
	}
	if err := client.KillTmuxSession(context.Background(), "build", "deploy"); err != nil {
		t.Fatal(err)
	}
	if killed != "deploy" {
		t.Fatalf("kill user = %q", killed)
	}
	if err := client.KillTmuxSession(context.Background(), "  ", ""); err == nil {
		t.Fatal("blank session name should fail")
	}
}
