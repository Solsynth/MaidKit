package app

import (
	"testing"

	"maidkit/internal/model"
	"maidkit/internal/settings"
)

func TestOpenAndCloseDetailTab(t *testing.T) {
	a := New(Options{DataDir: t.TempDir(), Store: newMemSettings()})
	if err := a.createVault("test", "secret-pass"); err != nil {
		t.Fatal(err)
	}
	srv, err := a.store.CreateServer(a.ctx, model.ServerDraft{
		Name: "prod-1", Host: "10.0.0.1", Port: 22, Username: "ubuntu",
		ConnectionType: model.ConnectionSSH,
		CollectStats:   false,
	})
	if err != nil {
		t.Fatal(err)
	}
	a.refreshData()

	a.openServerDetail(srv)
	if got := a.page.Peek(); got != "detail" {
		t.Fatalf("expected page=detail, got %q", got)
	}
	if got := a.activeDetailServer.Peek(); got != srv.ID {
		t.Fatalf("expected activeDetailServer=%d, got %d", srv.ID, got)
	}
	if tabs := a.detailTabs.Peek(); len(tabs) != 1 || tabs[0] != srv.ID {
		t.Fatalf("unexpected detailTabs: %v", tabs)
	}

	// Opening again does not duplicate the tab.
	a.openServerDetail(srv)
	if tabs := a.detailTabs.Peek(); len(tabs) != 1 {
		t.Fatalf("expected 1 tab, got %v", tabs)
	}

	a.closeDetailTab(srv.ID)
	if got := a.page.Peek(); got != "dashboard" {
		t.Fatalf("expected page=dashboard after closing last detail tab, got %q", got)
	}
	if tabs := a.detailTabs.Peek(); len(tabs) != 0 {
		t.Fatalf("expected empty detailTabs, got %v", tabs)
	}
}

func TestServerDetailLayoutStacksWhenNarrow(t *testing.T) {
	application, tt := unlockedApp(t)
	if err := application.prefs.SetBoolean(settings.KeyServerMetricsEnabled, false); err != nil {
		t.Fatal(err)
	}
	srv := addDetailTestServer(t, application)
	application.openServerDetail(srv)
	waitFor(t, tt, func() bool {
		_, ok := tt.Find("Overview")
		return ok
	}, "server overview")

	overview, _ := tt.Find("Overview")
	activity, ok := tt.Find("Activity")
	if !ok {
		t.Fatalf("missing inspector tabs: %q", tt.Texts())
	}
	if activity.X <= overview.X+200 {
		t.Fatalf("wide layout should place inspector beside overview: overview=%+v activity=%+v", overview, activity)
	}

	tt.Resize(700, 1200)
	waitFor(t, tt, func() bool {
		overview, _ = tt.Find("Overview")
		activity, ok = tt.Find("Activity")
		return ok && activity.Y > overview.Y+100
	}, "stacked server detail layout")
	if activity.X >= overview.X+100 {
		t.Fatalf("narrow layout should place inspector below overview: overview=%+v activity=%+v", overview, activity)
	}

	tt.Resize(1200, 1200)
	waitFor(t, tt, func() bool {
		overview, _ = tt.Find("Overview")
		activity, ok = tt.Find("Activity")
		return ok && activity.X > overview.X+200
	}, "wide server detail layout after resize")

	application.workspaceSplitSelectedTab(axisHorizontal)
	waitFor(t, tt, func() bool {
		overview, _ = tt.Find("Overview")
		activity, ok = tt.Find("Activity")
		return ok && activity.Y > overview.Y+100
	}, "narrow split-pane server detail layout")
	noUntracked(t, tt)
}

func TestParseServerMetricsFull(t *testing.T) {
	sample := `0.76 0.55 0.42 1/120 4321
---
MemTotal:        7864320 kB
MemAvailable:    4613734 kB
SwapTotal:       2097152 kB
SwapFree:        2024448 kB
---
5414400.00 100000.00
---
Linux 6.8.0-147-generic x86_64
---
Ubuntu 24.04.5 LTS
---
2
---
cpu  1000 100 300 8000 600 0 0 0 0 0
---
Filesystem 1024-blocks Used Available Capacity Mounted on
/dev/vda1 82418073 18769510 63648563 23% /
---
Inter-|   Receive |  Transmit
  lo: 1000 10 0 0 0 0 0 0 1000 10 0 0 0 0 0 0
eth0: 500000 100 0 0 0 0 0 0 250000 80 0 0 0 0 0 0`

	stats, system, cpuIdle, cpuTotal := parseServerMetricsFull(sample)
	if stats == nil {
		t.Fatal("expected non-nil stats")
	}
	if stats.CPUCount != 2 {
		t.Fatalf("expected 2 CPUs, got %d", stats.CPUCount)
	}
	if stats.DiskTotalKB != 82418073 || stats.DiskAvailableKB != 63648563 {
		t.Fatalf("unexpected disk: total=%d avail=%d", stats.DiskTotalKB, stats.DiskAvailableKB)
	}
	if stats.NetRxBytes != 500000 || stats.NetTxBytes != 250000 {
		t.Fatalf("unexpected net: rx=%d tx=%d", stats.NetRxBytes, stats.NetTxBytes)
	}
	if cpuIdle != 8600 || cpuTotal != 10000 {
		t.Fatalf("unexpected cpu counters: idle=%d total=%d", cpuIdle, cpuTotal)
	}
	if system != "Ubuntu 24.04.5 LTS · 6.8.0-147-generic" {
		t.Fatalf("unexpected system: %q", system)
	}
}
