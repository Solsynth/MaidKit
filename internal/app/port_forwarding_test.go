package app

import (
	"testing"

	"maidkit/internal/model"
	"maidkit/internal/settings"
)

func TestForwardingTabFormPresetsAndActiveRows(t *testing.T) {
	application, tt := unlockedApp(t)
	if err := application.prefs.SetBoolean(settings.KeyServerMetricsEnabled, false); err != nil {
		t.Fatal(err)
	}
	srv := addDetailTestServer(t, application)
	application.openServerDetail(srv)
	tt.Frame()
	if err := tt.Click("Forwarding"); err != nil {
		t.Fatal(err)
	}
	st := application.detailStateFor(srv.ID)
	waitFor(t, tt, func() bool { return st.tab.Peek() == "forwarding" }, "forwarding tab")
	fs := application.forwardingState(st)

	// Invalid port is rejected inline before touching a connection.
	fs.bindPort.Set("nope")
	if err := tt.Click("Start"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Enter a valid bind port (1–65535).") {
		t.Fatalf("validation missing: %q", tt.Texts())
	}

	// Saved presets load and can be deleted from the tab.
	cfg, err := application.store.SavePortForwardConfig(application.ctx, model.PortForwardConfig{
		ServerID: srv.ID, Direction: model.ForwardLocal, Kind: model.ForwardTCP,
		BindHost: "127.0.0.1", BindPort: 8080, TargetHost: "127.0.0.1", TargetPort: 80,
		AutoStart: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	application.loadServerForwardConfigs(srv, st)
	waitFor(t, tt, func() bool { return len(fs.configs.Peek()) == 1 }, "presets loaded")
	tt.Frame()
	if !tt.HasText("Local · 127.0.0.1:8080 → 127.0.0.1:80") || !tt.HasText("Starts automatically on connect") {
		t.Fatalf("preset row missing: %q", tt.Texts())
	}
	if err := tt.Click("Delete preset"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return len(fs.configs.Peek()) == 0 }, "preset deleted")
	if list, _ := application.store.ListPortForwardConfigs(application.ctx, srv.ID); len(list) != 0 {
		t.Fatalf("store presets = %+v", list)
	}
	_ = cfg

	// Active rows render SOCKS5 and local/remote summaries and can be stopped.
	m := application.metricFor(srv.ID)
	m.forwards.Set([]portForwardItem{
		{ID: "fwd-1", BindAddr: "127.0.0.1:1080", Kind: model.ForwardSOCKS5, Label: "SOCKS5 proxy", Direction: model.ForwardLocal},
		{ID: "fwd-2", BindAddr: "127.0.0.1:9000", TargetAddr: "127.0.0.1:5432", Kind: model.ForwardTCP, Label: "Local forward", Direction: model.ForwardLocal},
	})
	tt.Frame()
	if !tt.HasText("socks5://127.0.0.1:1080") || !tt.HasText("127.0.0.1:9000  →  127.0.0.1:5432") {
		t.Fatalf("active rows missing: %q", tt.Texts())
	}
	if err := tt.Click("Stop forward"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(m.forwards.Peek()) != 1 {
		t.Fatalf("forwards after stop = %+v", m.forwards.Peek())
	}
}
