package store

import (
	"context"
	"testing"

	"maidkit/internal/model"
)

func TestPortForwardConfigCRUD(t *testing.T) {
	ctx := context.Background()
	s, _ := newTestStore(t)
	srv, err := s.CreateServer(ctx, model.ServerDraft{
		Name: "web", Host: "10.0.0.1", Port: 22, Username: "root",
		ConnectionType: model.ConnectionSSH,
	})
	if err != nil {
		t.Fatal(err)
	}
	saved, err := s.SavePortForwardConfig(ctx, model.PortForwardConfig{
		ServerID: srv.ID, Direction: model.ForwardLocal, Kind: model.ForwardTCP,
		BindHost: "127.0.0.1", BindPort: 8080, TargetHost: "127.0.0.1", TargetPort: 80,
	})
	if err != nil {
		t.Fatal(err)
	}
	if saved.ID == 0 || saved.AutoStart {
		t.Fatalf("saved = %+v", saved)
	}
	// Saving the same endpoints updates auto-start instead of duplicating.
	again, err := s.SavePortForwardConfig(ctx, model.PortForwardConfig{
		ServerID: srv.ID, Direction: model.ForwardLocal, Kind: model.ForwardTCP,
		BindHost: "127.0.0.1", BindPort: 8080, TargetHost: "127.0.0.1", TargetPort: 80,
		AutoStart: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if again.ID != saved.ID || !again.AutoStart {
		t.Fatalf("upsert = %+v", again)
	}
	// auto-start can only be turned on by saving, not off.
	again2, err := s.SavePortForwardConfig(ctx, model.PortForwardConfig{
		ServerID: srv.ID, Direction: model.ForwardLocal, Kind: model.ForwardTCP,
		BindHost: "127.0.0.1", BindPort: 8080, TargetHost: "127.0.0.1", TargetPort: 80,
	})
	if err != nil || !again2.AutoStart {
		t.Fatalf("autoStart cleared: %+v %v", again2, err)
	}
	if _, err := s.SavePortForwardConfig(ctx, model.PortForwardConfig{
		ServerID: srv.ID, Kind: model.ForwardSOCKS5, BindHost: "127.0.0.1", BindPort: 1080,
	}); err != nil {
		t.Fatal(err)
	}
	list, err := s.ListPortForwardConfigs(ctx, srv.ID)
	if err != nil || len(list) != 2 {
		t.Fatalf("list = %+v err=%v", list, err)
	}
	auto, err := s.ListAutoStartPortForwardConfigs(ctx)
	if err != nil || len(auto) != 1 || auto[0].ID != saved.ID {
		t.Fatalf("auto list = %+v err=%v", auto, err)
	}
	if err := s.SetPortForwardConfigAutoStart(ctx, saved.ID, false); err != nil {
		t.Fatal(err)
	}
	auto, _ = s.ListAutoStartPortForwardConfigs(ctx)
	if len(auto) != 0 {
		t.Fatalf("auto list after off = %+v", auto)
	}
	if err := s.DeletePortForwardConfig(ctx, saved.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.DeletePortForwardConfig(ctx, saved.ID); err != ErrNotFound {
		t.Fatalf("delete missing = %v", err)
	}
	list, _ = s.ListPortForwardConfigs(ctx, srv.ID)
	if len(list) != 1 {
		t.Fatalf("remaining = %+v", list)
	}
}
