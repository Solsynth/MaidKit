package tailscale

import (
	"net/netip"
	"testing"

	"tailscale.com/ipn/ipnstate"
	"tailscale.com/types/key"
)

func TestIsTailnetAddress(t *testing.T) {
	yes := []string{"100.64.0.1", "100.127.255.254", "fd7a:115c:a1e0::1", "host.tail1234.ts.net", "host.tail1234.ts.net."}
	for _, h := range yes {
		if !IsTailnetAddress(h) {
			t.Errorf("expected tailnet address %q", h)
		}
	}
	no := []string{"", "10.0.0.1", "100.63.255.255", "100.128.0.1", "fd7a:115c:a1e1::1", "example.com", "ts.net"}
	for _, h := range no {
		if IsTailnetAddress(h) {
			t.Errorf("did not expect tailnet address %q", h)
		}
	}
}

func TestStatusMappingAndParsing(t *testing.T) {
	cases := map[string]State{
		"Running":          StateConnected,
		"Starting":         StateConnecting,
		"NoState":          StateConnecting,
		"NeedsLogin":       StateNeedsLogin,
		"NeedsMachineAuth": StateNeedsApproval,
		"Stopped":          StateNotConnected,
	}
	for in, want := range cases {
		if got := MapBackendState(in); got != want {
			t.Errorf("state %q = %q, want %q", in, got, want)
		}
	}
	var zero key.NodePublic
	raw := &ipnstate.Status{
		BackendState: "Running",
		TailscaleIPs: []netip.Addr{netip.MustParseAddr("100.64.0.2"), netip.MustParseAddr("fd7a:115c:a1e0::2")},
		Health:       []string{"warning one"},
		Peer: map[key.NodePublic]*ipnstate.PeerStatus{
			zero: {
				ID:           "node-1",
				HostName:     "nas",
				DNSName:      "nas.tail.ts.net.",
				OS:           "linux",
				TailscaleIPs: []netip.Addr{netip.MustParseAddr("100.64.0.3")},
				Online:       true,
			},
		},
	}
	st := ParseStatus(raw)
	if st.State != StateConnected || st.IPv4 != "100.64.0.2" || st.IPv6 != "fd7a:115c:a1e0::2" {
		t.Fatalf("status = %+v", st)
	}
	if st.Error != "warning one" || len(st.Nodes) != 1 || st.Nodes[0].DNSName != "nas.tail.ts.net" || !st.Nodes[0].Online {
		t.Fatalf("nodes = %+v", st)
	}
	if empty := ParseStatus(nil); empty.State != StateNotConnected {
		t.Fatalf("nil status = %+v", empty)
	}
}
