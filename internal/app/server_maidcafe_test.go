package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"maidkit/internal/model"

	"src.solsynth.dev/islandui/iuf/ui"
)

func startMaidCafeHealthServer(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/health" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status": "ok", "mode": "test", "version": "1.2.3", "id": "daemon-test",
		})
	}))
	t.Cleanup(srv.Close)
	return srv
}

func menuItemEnabled(tt *ui.Tester, label string) (bool, bool) {
	menu := tt.SystemMenu()
	if menu == nil {
		return false, false
	}
	for _, item := range menu.Items {
		if item.Label == label {
			return item.Enabled, true
		}
	}
	return false, false
}

func TestServerCardContextMaidCafeActions(t *testing.T) {
	application, tt := unlockedApp(t)
	daemonURL := startMaidCafeHealthServer(t).URL
	daemonID := "11111111-2222-3333-4444-555555555555"
	if _, err := application.store.CreateServer(application.ctx, model.ServerDraft{
		Name: "plain-host", Host: "10.0.0.1", Port: 22, Username: "root",
		ConnectionType: model.ConnectionSSH,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := application.store.CreateServer(application.ctx, model.ServerDraft{
		Name: "cafe-host", Host: "10.0.0.2", Port: 22, Username: "root",
		ConnectionType:      model.ConnectionMaidCafe,
		MaidCafeTerminalURL: daemonURL, MaidCafeDaemonID: daemonID,
	}); err != nil {
		t.Fatal(err)
	}
	application.refreshData()
	tt.Frame()

	if err := tt.RightClick("plain-host"); err != nil {
		t.Fatalf("right click plain-host: %v", err)
	}
	menu := tt.Menu()
	for _, want := range []string{"Open via MaidCafe daemon", "Open via MaidCafe relay", "Check MaidCafe", "Edit server", "Delete server"} {
		if !contains(menu, want) {
			t.Fatalf("context menu missing %q: %v", want, menu)
		}
	}
	for _, item := range []string{"Open via MaidCafe daemon", "Open via MaidCafe relay"} {
		enabled, ok := menuItemEnabled(tt, item)
		if !ok || enabled {
			t.Fatalf("%q should be disabled for a plain SSH host: ok=%v enabled=%v", item, ok, enabled)
		}
	}
	tt.CloseMenu()
	tt.Frame()

	if err := tt.RightClick("cafe-host"); err != nil {
		t.Fatalf("right click cafe-host: %v", err)
	}
	for _, item := range []string{"Open via MaidCafe daemon", "Open via MaidCafe relay", "Check MaidCafe"} {
		enabled, ok := menuItemEnabled(tt, item)
		if !ok || !enabled {
			t.Fatalf("%q should be enabled for a routed host: ok=%v enabled=%v", item, ok, enabled)
		}
	}
	tt.CloseMenu()
	tt.Frame()
	noUntracked(t, tt)
}

func TestServerCardCheckMaidCafeShowsConnectivityReport(t *testing.T) {
	application, tt := unlockedApp(t)
	daemonURL := startMaidCafeHealthServer(t).URL
	if _, err := application.store.CreateServer(application.ctx, model.ServerDraft{
		Name: "cafe-host", Host: "10.0.0.2", Port: 22, Username: "root",
		ConnectionType:      model.ConnectionMaidCafe,
		MaidCafeTerminalURL: daemonURL,
	}); err != nil {
		t.Fatal(err)
	}
	application.refreshData()
	tt.Frame()
	if err := tt.RightClick("cafe-host"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("Check MaidCafe"); err != nil {
		t.Fatal(err)
	}
	st := application.maidcafeCheckDialogState()
	if !st.open.Peek() {
		t.Fatal("connectivity dialog did not open")
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		tt.Frame()
		if !st.busy.Peek() && len(st.reports.Peek()) > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("connectivity check did not finish; busy=%v reports=%+v", st.busy.Peek(), st.reports.Peek())
		}
		time.Sleep(10 * time.Millisecond)
	}
	reports := st.reports.Peek()
	if len(reports) != 2 || !reports[0].Configured || !reports[1].Relay {
		t.Fatalf("reports = %+v", reports)
	}
	foundReachable := false
	for _, step := range reports[0].Steps {
		if step.Title == "Reachability" && step.Status == "ok" {
			foundReachable = true
		}
	}
	if !foundReachable {
		t.Fatalf("direct reachability step missing: %+v", reports[0].Steps)
	}
	tt.Frame()
	for _, want := range []string{"MaidCafe connectivity", "Daemon route", "Reachability", "Cloud relay route"} {
		if !tt.HasText(want) {
			t.Fatalf("report dialog missing %q: %q", want, tt.Texts())
		}
	}
	if err := tt.Click("Close"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if st.open.Peek() {
		t.Fatal("connectivity dialog should close")
	}
	noUntracked(t, tt)
}

func TestServerCardOpenViaMaidCafeDaemonAndRelay(t *testing.T) {
	application, tt := unlockedApp(t)
	daemonURL := startMaidCafeHealthServer(t).URL
	daemonID := "11111111-2222-3333-4444-555555555555"
	srv, err := application.store.CreateServer(application.ctx, model.ServerDraft{
		Name: "cafe-host", Host: "10.0.0.2", Port: 22, Username: "root",
		ConnectionType:      model.ConnectionMaidCafe,
		MaidCafeTerminalURL: daemonURL,
		MaidCafeDaemonID:    daemonID,
	})
	if err != nil {
		t.Fatal(err)
	}
	if relay := maidcafeRouteServer(srv, true); !relay.MaidCafeTerminalViaCloud {
		t.Fatal("relay route copy should enable cloud transport")
	}
	if direct := maidcafeRouteServer(srv, false); direct.MaidCafeTerminalViaCloud {
		t.Fatal("daemon route copy should disable cloud transport")
	}
	application.refreshData()
	tt.Frame()

	// Relay without a Solarpass session fails on the cloud sign-in guard.
	if err := tt.RightClick("cafe-host"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("Open via MaidCafe relay"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	var relaySession *session
	for {
		tt.Frame()
		for _, sess := range application.sessions.Peek() {
			if sess.ServerID != nil && *sess.ServerID == srv.ID && sess.status.Peek() == "failed" {
				relaySession = sess
			}
		}
		if relaySession != nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("relay terminal did not fail as expected; sessions=%d", len(application.sessions.Peek()))
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !strings.Contains(relaySession.detail.Peek(), "Solarpass sign-in") {
		t.Fatalf("relay failure detail = %q", relaySession.detail.Peek())
	}
	application.closeAllSessions()
	tt.Frame()

	// Daemon route dials the configured daemon endpoint (and fails at the
	// terminal handshake against the plain HTTP test server).
	if err := tt.RightClick("cafe-host"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("Open via MaidCafe daemon"); err != nil {
		t.Fatal(err)
	}
	deadline = time.Now().Add(5 * time.Second)
	var daemonSession *session
	for {
		tt.Frame()
		for _, sess := range application.sessions.Peek() {
			if sess.ServerID != nil && *sess.ServerID == srv.ID && sess.status.Peek() == "failed" {
				daemonSession = sess
			}
		}
		if daemonSession != nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("daemon terminal did not fail as expected")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if daemonSession.detail.Peek() == "" {
		t.Fatal("daemon route failure has no detail")
	}
	noUntracked(t, tt)
}

func contains(items []string, want string) bool {
	for _, item := range items {
		if item == want {
			return true
		}
	}
	return false
}
