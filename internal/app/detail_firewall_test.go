package app

import "testing"

const ufwFixtureProbe = `--BACKEND--
ufw
--UFW-NUMBERED--
Status: active
     To                         Action      From
     --                         ------      ----
[ 1] 22/tcp                     ALLOW IN    Anywhere
[ 2] 80/tcp                     DENY IN     Anywhere
[ 3] 443/tcp                    ALLOW IN    Anywhere (v6)
--RC--0
--UFW-VERBOSE--
Status: active
Logging: on (low)
Default: deny (incoming), allow (outgoing), disabled (routed)
New profiles: skip
--RC--0
`

func TestParseFirewallProbeUFW(t *testing.T) {
	status := parseFirewallProbeOutput(ufwFixtureProbe)
	if status.Backend != firewallUFW || !status.Active {
		t.Fatalf("unexpected status: %+v", status)
	}
	if len(status.Rules) != 3 {
		t.Fatalf("expected 3 rules, got %+v", status.Rules)
	}
	if status.Rules[0].ID != "1" || status.Rules[0].Display != "22/tcp                     ALLOW IN    Anywhere" {
		t.Fatalf("rule 1 = %+v", status.Rules[0])
	}
	if status.Rules[0].Action == nil || *status.Rules[0].Action != firewallAllow {
		t.Fatalf("rule 1 action = %v", status.Rules[0].Action)
	}
	if status.Rules[1].Action == nil || *status.Rules[1].Action != firewallDeny {
		t.Fatalf("rule 2 action = %v", status.Rules[1].Action)
	}
	if status.DefaultIncoming != "deny" || status.DefaultOutgoing != "allow" {
		t.Fatalf("defaults = %q/%q", status.DefaultIncoming, status.DefaultOutgoing)
	}
	if status.Error != "" {
		t.Fatalf("unexpected error: %q", status.Error)
	}
}

func TestParseFirewallUfwVerboseFallback(t *testing.T) {
	const numbered = `Status: active
`
	const verbose = `Status: active
Default: deny (incoming), allow (outgoing)
To                         Action      From
--                         ------      ----
22/tcp                     ALLOW IN    Anywhere
80/tcp                     DENY IN     Anywhere
`
	status := parseUfwStatus(numbered, 0, verbose)
	if len(status.Rules) != 2 {
		t.Fatalf("expected 2 verbose rules, got %+v", status.Rules)
	}
	first := status.Rules[0]
	if first.ID != "1" || first.Port != "22/tcp" || first.Action == nil || *first.Action != firewallAllow {
		t.Fatalf("first verbose rule = %+v", first)
	}
	if !status.Active {
		t.Fatalf("expected active status: %+v", status)
	}
}

func TestParseFirewallUfwFailure(t *testing.T) {
	const denied = "sudo: a password is required\n"
	status := parseUfwStatus(denied, 1, denied)
	if status.Backend != firewallUFW || status.Active {
		t.Fatalf("unexpected status: %+v", status)
	}
	if status.Error == "" {
		t.Fatal("expected sudo failure to surface as error")
	}
}

func TestParseFirewallProbeFirewalld(t *testing.T) {
	const out = `--BACKEND--
firewalld
--STATE--
running
--RC--0
--LIST--
public (active)
  target: default
  interfaces: eth0
  services: ssh https
  ports: 8080/tcp 5353/udp
--RC--0
`
	status := parseFirewallProbeOutput(out)
	if status.Backend != firewallFirewalld || !status.Active {
		t.Fatalf("unexpected status: %+v", status)
	}
	if len(status.Zones) != 1 || status.Zones[0] != "public" {
		t.Fatalf("zones = %v", status.Zones)
	}
	if len(status.Rules) != 4 {
		t.Fatalf("expected 4 rules, got %+v", status.Rules)
	}
	ids := map[string]bool{}
	for _, rule := range status.Rules {
		ids[rule.ID] = true
		if rule.Action == nil || *rule.Action != firewallAllow {
			t.Fatalf("rule action = %+v", rule)
		}
	}
	if !ids["8080/tcp"] || !ids["service:ssh"] || !ids["service:https"] {
		t.Fatalf("rules missing entries: %+v", status.Rules)
	}

	const stopped = `--BACKEND--
firewalld
--STATE--
not running
--RC--252
--LIST--
FirewallD is not running
--RC--252
`
	down := parseFirewallProbeOutput(stopped)
	if down.Backend != firewallFirewalld || down.Active {
		t.Fatalf("expected inactive firewalld: %+v", down)
	}
	if down.Error == "" {
		t.Fatal("expected error when state command failed")
	}
}

func TestParseFirewallProbeNftables(t *testing.T) {
	const out = `--BACKEND--
nftables
--RULESET--
table inet filter {
	chain input {
		type filter hook input priority 0; policy accept;
		tcp dport 22 accept
		ip saddr 10.0.0.0/8 drop
	}
}
--RC--0
`
	status := parseFirewallProbeOutput(out)
	if status.Backend != firewallNftables || !status.Active {
		t.Fatalf("unexpected status: %+v", status)
	}
	if len(status.Rules) != 3 {
		t.Fatalf("expected 3 nft rules, got %+v", status.Rules)
	}
	if status.Rules[1].Action == nil || *status.Rules[1].Action != firewallAllow {
		t.Fatalf("nft allow rule = %+v", status.Rules[1])
	}
	if status.Rules[2].Action == nil || *status.Rules[2].Action != firewallDeny {
		t.Fatalf("nft drop rule = %+v", status.Rules[2])
	}
}

func TestParseFirewallProbeIptables(t *testing.T) {
	const out = `--BACKEND--
iptables
--RULES--
Chain INPUT (policy ACCEPT 0 packets, 0 bytes)
num   pkts bytes target     prot opt in     out     source               destination
1        0     0 ACCEPT     tcp  --  *      *       0.0.0.0/0            0.0.0.0/0            tcp dpt:22
2        0     0 DROP       all  --  *      *       10.0.0.5             0.0.0.0/0
--RC--0
`
	status := parseFirewallProbeOutput(out)
	if status.Backend != firewallIptables || !status.Active {
		t.Fatalf("unexpected status: %+v", status)
	}
	if len(status.Rules) != 2 {
		t.Fatalf("expected 2 iptables rules, got %+v", status.Rules)
	}
	if status.Rules[0].ID != "1" || status.Rules[0].Action == nil || *status.Rules[0].Action != firewallAllow {
		t.Fatalf("iptables rule 1 = %+v", status.Rules[0])
	}
	if status.Rules[1].ID != "2" || status.Rules[1].Action == nil || *status.Rules[1].Action != firewallDeny {
		t.Fatalf("iptables rule 2 = %+v", status.Rules[1])
	}
}

func TestParseFirewallProbeNone(t *testing.T) {
	status := parseFirewallProbeOutput("--NOFIREWALL--\n")
	if status.Backend != firewallNone || status.Active {
		t.Fatalf("unexpected status: %+v", status)
	}
	if status.Error == "" {
		t.Fatal("expected graceful no-tool message")
	}
	if status.Backend.supportsRuleEditing() {
		t.Fatal("none backend must not support editing")
	}
	if !firewallUFW.supportsRuleEditing() || !firewallFirewalld.supportsRuleEditing() {
		t.Fatal("ufw and firewalld should support editing")
	}
	if firewallNftables.supportsRuleEditing() || firewallIptables.supportsRuleEditing() {
		t.Fatal("nftables and iptables should be read-only")
	}
}

func TestFirewallToggleCommand(t *testing.T) {
	cmd, err := firewallToggleCommand("root", firewallUFW, true)
	if err != nil || cmd != "ufw --force enable" {
		t.Fatalf("ufw enable = %q, %v", cmd, err)
	}
	cmd, err = firewallToggleCommand("ubuntu", firewallUFW, false)
	if err != nil || cmd != "sudo -n ufw disable" {
		t.Fatalf("ufw disable = %q, %v", cmd, err)
	}
	cmd, err = firewallToggleCommand("ubuntu", firewallFirewalld, true)
	if err != nil || cmd != "sudo -n systemctl start firewalld" {
		t.Fatalf("firewalld start = %q, %v", cmd, err)
	}
	cmd, err = firewallToggleCommand("root", firewallFirewalld, false)
	if err != nil || cmd != "systemctl stop firewalld" {
		t.Fatalf("firewalld stop = %q, %v", cmd, err)
	}
	if _, err := firewallToggleCommand("root", firewallNftables, true); err == nil {
		t.Fatal("expected error for nftables toggle")
	}
}
