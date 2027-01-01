package model

import "testing"

func TestPortForwardConfigNormalize(t *testing.T) {
	cfg := PortForwardConfig{
		Direction: ForwardLocal, Kind: ForwardTCP,
		BindHost: " 127.0.0.1 ", BindPort: 8080, TargetHost: " db.internal ", TargetPort: 5432,
	}
	if err := cfg.Normalize(); err != nil {
		t.Fatal(err)
	}
	if cfg.BindHost != "127.0.0.1" || cfg.TargetHost != "db.internal" {
		t.Fatalf("normalized = %+v", cfg)
	}
	if cfg.Label() != "Local" {
		t.Fatalf("label = %q", cfg.Label())
	}
	if cfg.Summary() != "127.0.0.1:8080 → db.internal:5432" {
		t.Fatalf("summary = %q", cfg.Summary())
	}

	socks := PortForwardConfig{Kind: ForwardSOCKS5, BindHost: "127.0.0.1", BindPort: 1080, Direction: ForwardRemote, TargetHost: "x", TargetPort: 1}
	if err := socks.Normalize(); err == nil {
		t.Fatal("remote SOCKS5 should be rejected")
	}
	env := PortForwardConfig{Kind: ForwardSOCKS5, BindHost: "127.0.0.1", BindPort: 1080}
	if err := env.Normalize(); err != nil {
		t.Fatal(err)
	}
	if env.TargetHost != "" || env.TargetPort != 0 || env.Summary() != "socks5://127.0.0.1:1080" {
		t.Fatalf("socks normalized = %+v", env)
	}
	if err := (&PortForwardConfig{Kind: ForwardTCP, BindHost: "127.0.0.1", BindPort: 8080}).Normalize(); err == nil {
		t.Fatal("missing target should fail")
	}
}

var _ = testing.Short
