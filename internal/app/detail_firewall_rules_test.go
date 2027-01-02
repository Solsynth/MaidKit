package app

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"maidkit/internal/model"
	"maidkit/internal/settings"
)

func TestFirewallAddRuleCommand(t *testing.T) {
	cases := []struct {
		name    string
		user    string
		backend firewallBackend
		draft   firewallRuleDraft
		want    string
	}{
		{"ufw allow port", "ubuntu", firewallUFW, firewallRuleDraft{Action: firewallAllow, Port: "443", Protocol: "tcp"}, "sudo -n ufw allow 443/tcp"},
		{"ufw allow any", "root", firewallUFW, firewallRuleDraft{Action: firewallAllow, Port: "53", Protocol: "any"}, "ufw allow 53"},
		{"ufw allow proto udp", "root", firewallUFW, firewallRuleDraft{Action: firewallAllow, Port: "53", Protocol: "udp"}, "ufw allow 53/udp"},
		{"ufw deny with source", "ubuntu", firewallUFW, firewallRuleDraft{Action: firewallDeny, Port: "22", Protocol: "tcp", Source: "10.0.0.0/8"}, "sudo -n ufw deny from '10.0.0.0/8' to any port 22 proto tcp"},
		{"ufw reject service", "root", firewallUFW, firewallRuleDraft{Action: firewallReject, Port: "smtp", Protocol: "any"}, "ufw reject smtp"},
		{"ufw drop maps deny", "root", firewallUFW, firewallRuleDraft{Action: firewallDrop, Port: "80", Protocol: "tcp"}, "ufw deny 80/tcp"},
		{"firewalld port", "ubuntu", firewallFirewalld, firewallRuleDraft{Action: firewallAllow, Port: "8080", Protocol: "tcp"}, `sudo -n sh -c "firewall-cmd --permanent --add-port=8080/tcp && firewall-cmd --reload"`},
		{"firewalld any defaults tcp", "root", firewallFirewalld, firewallRuleDraft{Action: firewallDeny, Port: "8080", Protocol: "any"}, `sh -c "firewall-cmd --permanent --add-port=8080/tcp && firewall-cmd --reload"`},
		{"firewalld keeps slash", "root", firewallFirewalld, firewallRuleDraft{Action: firewallAllow, Port: "5353/udp", Protocol: "udp"}, `sh -c "firewall-cmd --permanent --add-port=5353/udp && firewall-cmd --reload"`},
	}
	for _, tc := range cases {
		cmd, err := firewallAddRuleCommand(tc.user, tc.backend, tc.draft)
		if err != nil || cmd != tc.want {
			t.Errorf("%s: got %q, %v; want %q", tc.name, cmd, err, tc.want)
		}
	}

	bad := []firewallRuleDraft{
		{Action: firewallAllow, Port: "", Protocol: "tcp"},
		{Action: firewallAllow, Port: "80;rm -rf /", Protocol: "tcp"},
		{Action: firewallAllow, Port: "80", Protocol: "icmp"},
		{Action: firewallAllow, Port: "80", Protocol: "tcp", Source: "10.0.0.1\nrm"},
	}
	for _, draft := range bad {
		if _, err := firewallAddRuleCommand("root", firewallUFW, draft); err == nil {
			t.Errorf("expected validation error for %+v", draft)
		}
	}
	if _, err := firewallAddRuleCommand("root", firewallNftables, firewallRuleDraft{Action: firewallAllow, Port: "80", Protocol: "tcp"}); err == nil {
		t.Fatal("expected read-only backend error")
	}
}

func TestFirewallDeleteRuleCommand(t *testing.T) {
	cases := []struct {
		user    string
		backend firewallBackend
		rule    firewallRule
		want    string
	}{
		{"ubuntu", firewallUFW, firewallRule{ID: "2", Display: "80/tcp DENY IN Anywhere"}, "sudo -n ufw --force delete 2"},
		{"root", firewallUFW, firewallRule{ID: "custom", Display: "80/tcp DENY IN Anywhere"}, "ufw delete '80/tcp DENY IN Anywhere'"},
		{"root", firewallFirewalld, firewallRule{ID: "8080/tcp", Display: "ALLOW 8080/tcp"}, `sh -c "firewall-cmd --permanent --remove-port=8080/tcp && firewall-cmd --reload"`},
		{"ubuntu", firewallFirewalld, firewallRule{ID: "service:https", Display: "ALLOW service https"}, `sudo -n sh -c "firewall-cmd --permanent --remove-service=https && firewall-cmd --reload"`},
	}
	for _, tc := range cases {
		cmd, err := firewallDeleteRuleCommand(tc.user, tc.backend, tc.rule)
		if err != nil || cmd != tc.want {
			t.Errorf("delete %s %+v = %q, %v; want %q", tc.backend.label(), tc.rule, cmd, err, tc.want)
		}
	}
	if _, err := firewallDeleteRuleCommand("root", firewallUFW, firewallRule{ID: "custom", Display: ""}); err == nil {
		t.Fatal("expected empty display error for unnamed ufw rule")
	}
	if _, err := firewallDeleteRuleCommand("root", firewallFirewalld, firewallRule{ID: "80/tcp;rm -rf /"}); err == nil {
		t.Fatal("expected invalid firewalld id error")
	}
	if _, err := firewallDeleteRuleCommand("root", firewallIptables, firewallRule{ID: "1"}); err == nil {
		t.Fatal("expected read-only backend error")
	}
}

func TestDetailFirewallRuleLifecycle(t *testing.T) {
	application, tt := unlockedApp(t)
	tt.Resize(1800, 1300)
	tt.Frame()
	if err := application.prefs.SetBoolean(settings.KeyServerMetricsEnabled, false); err != nil {
		t.Fatal(err)
	}
	srv := addDetailTestServer(t, application)
	application.openServerDetail(srv)
	tt.Frame()
	st := application.detailStateFor(srv.ID)
	fs := firewallStateFor(st)
	calls := &detailCalls{}
	st.exec = func(ctx context.Context, s model.Server, cmd string) (string, error) {
		calls.add(cmd)
		switch {
		case strings.Contains(cmd, "ufw status numbered"):
			return ufwFixtureProbe, nil
		case strings.Contains(cmd, "ufw status verbose"):
			return ufwFixtureProbe, nil
		case strings.Contains(cmd, "ufw allow 443/tcp") || strings.Contains(cmd, "ufw --force delete 1") ||
			strings.Contains(cmd, "ufw --force enable") || strings.Contains(cmd, "ufw disable"):
			return detailTestCapture("", 0), nil
		case strings.Contains(cmd, "ufw allow 22"):
			return detailTestCapture("", 0), nil
		default:
			return "", fmt.Errorf("unexpected command: %s", cmd)
		}
	}

	clickDetailTab(t, tt, "Firewall")
	waitFor(t, tt, func() bool { return tt.HasText("22/tcp") && tt.HasText("Add firewall rule") }, "firewall rules loaded")

	// Add rule dialog validation: empty port is rejected.
	if err := tt.Click("Add firewall rule"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return fs.addOpen.Peek() }, "firewall add dialog")
	if err := tt.Click("Add rule"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return tt.HasText("Port is required.") }, "firewall port validation")

	// Fill a valid rule and submit; the add command runs and status reloads.
	fs.addPort.Set("443")
	tt.Frame()
	if err := tt.Click("Add rule"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		return calls.countContaining("sudo -n ufw allow 443/tcp") == 1 &&
			!fs.addOpen.Peek() && !st.fwLoading.Peek()
	}, "firewall add rule")

	// Delete a rule after confirmation.
	if err := tt.Click("Delete rule 1"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return tt.HasText("Delete firewall rule?") }, "firewall delete confirm")
	if err := tt.Click("Delete"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		return calls.countContaining("sudo -n ufw --force delete 1") == 1 &&
			calls.countContaining("ufw status numbered") >= 3 && !st.fwLoading.Peek()
	}, "firewall delete rule")

	// Disable firewall asks for confirmation, then disables and refreshes.
	if err := tt.Click("Disable UFW"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return tt.HasText("Disable firewall?") }, "firewall disable confirm")
	if err := tt.Click("Disable firewall"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return calls.countContaining("sudo -n ufw disable") == 1 }, "firewall disable")
	noUntracked(t, tt)
}
