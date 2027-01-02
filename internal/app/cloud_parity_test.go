package app

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"maidkit/internal/cloud"
	"maidkit/internal/model"
)

func TestSolarBillingAccountAndSettlement(t *testing.T) {
	backend := newFakeBackend(t)
	application, tt, _, _ := unlockedCloudApp(t, backend, true)
	tt.Resize(1600, 1800)
	tt.Frame()
	waitFor(t, tt, func() bool {
		return application.cloud.billing.Peek() != nil
	}, "billing loaded")

	application.openAuxPage("settings")
	application.settingsTab.Set("solar")
	tt.Frame()
	waitFor(t, tt, func() bool {
		return tt.HasText("Hourly golds") && tt.HasText("12 / 100") &&
			tt.HasText("Daily bits") && tt.HasText("9")
	}, "billing usage in solar settings")
	if err := tt.Click("Settle now"); err != nil {
		t.Fatalf("settle billing: %v", err)
	}
	waitFor(t, tt, func() bool {
		return len(backend.requestsMatching(http.MethodPost, "/personality/billing/me/settle")) >= 1
	}, "billing settle request")

	if err := tt.Click("Account details"); err != nil {
		t.Fatalf("open account details: %v", err)
	}
	tt.Frame()
	if !tt.HasText("Solarpass account") || !tt.HasText("Workspaces") || !tt.HasText("Main (ws1)") {
		t.Fatalf("account dialog missing details: %q", tt.Texts())
	}
	if err := tt.Click("Close"); err != nil {
		t.Fatalf("close account dialog: %v", err)
	}
	tt.Frame()
	noUntracked(t, tt)
}

func TestParseBillingPolicyBlacklistedAndMissingMax(t *testing.T) {
	policy, err := parseBillingPolicy([]byte(`{
		"blacklisted": true,
		"usage": {"hourly_usage": {"golds": {"used": 1.5, "max": 2}}, "daily_usage": {}}
	}`))
	if err != nil {
		t.Fatal(err)
	}
	if !policy.Blacklisted {
		t.Fatal("blacklisted flag lost")
	}
	if policy.HourlyGolds.Used != 1.5 || policy.HourlyGolds.Max == nil || *policy.HourlyGolds.Max != 2 {
		t.Fatalf("hourly golds = %+v", policy.HourlyGolds)
	}
	if policy.DailyBits.Max != nil || policy.DailyBits.Used != 0 {
		t.Fatalf("missing daily bits = %+v", policy.DailyBits)
	}
	if got := billingErrorMessage([]byte(`{"error":{"message":"quota exceeded"}}`), 403); got != "quota exceeded" {
		t.Fatalf("billing error = %q", got)
	}
}

func TestPushRegistrationSubscriptionsAndNotificationScopes(t *testing.T) {
	backend := newFakeBackend(t)
	application, tt, secrets, _ := unlockedCloudApp(t, backend, true)
	tt.Resize(1600, 1800)
	tt.Frame()
	cloudState := application.cloud
	cloudState.pushAllowFn = func() bool { return true }
	cloudState.pushProvider = func(ctx context.Context) (string, int, string, error) {
		return "tok-abc", 0, "My Mac", nil
	}
	cloudState.subscribePush(true)
	waitFor(t, tt, func() bool {
		return cloudState.pushStatus.Peek() == "registered"
	}, "push registration")
	backend.mu.Lock()
	if len(backend.pushRequests) != 1 {
		backend.mu.Unlock()
		t.Fatalf("push register requests = %d", len(backend.pushRequests))
	}
	req := backend.pushRequests[0]
	backend.mu.Unlock()
	if req["device_token"] != "tok-abc" || req["device_name"] != "My Mac" || req["provider"] != float64(0) {
		t.Fatalf("push request = %+v", req)
	}
	if deviceID, _ := req["device_id"].(string); deviceID == "" {
		t.Fatal("push request missing device_id")
	}
	if !secrets.has(pushDeviceIDSecretKey) {
		t.Fatal("push device id was not persisted")
	}

	// Settings solar push panel shows status and lists subscriptions.
	application.openAuxPage("settings")
	application.settingsTab.Set("solar")
	tt.Frame()
	waitFor(t, tt, func() bool {
		return tt.HasText("Registered for push notifications")
	}, "push status panel")
	if err := tt.Click("Push subscriptions"); err != nil {
		t.Fatalf("open push subscriptions: %v", err)
	}
	waitFor(t, tt, func() bool {
		return len(cloudState.pushSubs.Peek()) == 1 && tt.HasText("Apple Push (APNs)") && tt.HasText("My Mac")
	}, "push subscription list")
	cloudState.openPushSubscription(cloudState.pushSubs.Peek()[0])
	tt.Frame()
	if !tt.HasText("Active: Metoer delivers pushes to this device") {
		t.Fatalf("subscription detail missing: %q", tt.Texts())
	}
	if err := tt.Click("Delete subscription"); err != nil {
		t.Fatalf("delete subscription: %v", err)
	}
	tt.Frame()
	if !tt.HasText("Delete push subscription?") {
		t.Fatalf("delete confirm missing: %q", tt.Texts())
	}
	if err := tt.Click("Delete"); err != nil {
		t.Fatalf("confirm delete subscription: %v", err)
	}
	waitFor(t, tt, func() bool {
		backend.mu.Lock()
		defer backend.mu.Unlock()
		return len(backend.pushSubs) == 0
	}, "push subscription deleted")
	if err := tt.Click("Close"); err != nil {
		t.Fatalf("close push list: %v", err)
	}
	tt.Frame()

	// Open notification scopes, pick the daemon override, set a topic to
	// Reject, then batch apply Silent and reset all overrides.
	waitFor(t, tt, func() bool {
		return len(cloudState.daemons.Peek()) == 1
	}, "daemon loaded")
	if err := tt.Click("Per-daemon overrides & batch reset"); err != nil {
		t.Fatalf("open notification scopes: %v", err)
	}
	tt.Frame()
	waitFor(t, tt, func() bool {
		return tt.HasText("All daemons") && tt.HasText("edge-1")
	}, "scopes dialog")
	if err := tt.Click("edge-1"); err != nil {
		t.Fatalf("choose daemon scope: %v", err)
	}
	waitFor(t, tt, func() bool {
		return tt.HasText("Alarms") && tt.HasText("Deployments")
	}, "topics dialog")
	if err := tt.Click("Alarms"); err != nil {
		t.Fatalf("open topic preference: %v", err)
	}
	tt.Frame()
	if err := tt.Click("Reject"); err != nil {
		t.Fatalf("choose reject: %v", err)
	}
	waitFor(t, tt, func() bool {
		pref, ok := cloudState.preferenceForScope("alarm", "d1")
		return ok && pref == 2 &&
			len(backend.requestsMatching(http.MethodPut, "/api/daemons/d1/notification-preferences/alarm")) == 1
	}, "daemon topic override")
	waitFor(t, tt, func() bool {
		return tt.HasText("Override: Reject")
	}, "override shown in topics")
	if err := tt.Click("Apply to all topics…"); err != nil {
		t.Fatalf("open batch preferences: %v", err)
	}
	tt.Frame()
	if err := tt.Click("Silent"); err != nil {
		t.Fatalf("apply silent batch: %v", err)
	}
	waitFor(t, tt, func() bool {
		pref, ok := cloudState.preferenceForScope("deploy", "d1")
		return ok && pref == 1 &&
			len(backend.requestsMatching(http.MethodPut, "/api/daemons/d1/notification-preferences")) >= 1
	}, "batch apply silent")
	if err := tt.Click("Apply to all topics…"); err != nil {
		t.Fatalf("reopen batch preferences: %v", err)
	}
	tt.Frame()
	if err := tt.Click("Reset all overrides"); err != nil {
		t.Fatalf("reset batch overrides: %v", err)
	}
	waitFor(t, tt, func() bool {
		return cloudState.daemonOverrideCount("d1") == 0 &&
			len(backend.requestsMatching(http.MethodDelete, "/api/daemons/d1/notification-preferences")) >= 1
	}, "batch reset")
	noUntracked(t, tt)
}

func TestCloudConsoleHistoryParametersAndNotification(t *testing.T) {
	backend := newFakeBackend(t)
	backend.actions = []map[string]any{
		{"name": "restart", "description": "Restart web"},
		{"name": "backup", "description": "Back up data"},
		{"name": "container.restart", "enabled": true},
		{"name": "container.kill", "enabled": true},
	}
	application, tt, _, _ := unlockedCloudApp(t, backend, true)
	tt.Resize(1600, 2000)
	tt.Frame()
	application.openAuxPage("maidcafe-cloud")
	waitFor(t, tt, func() bool {
		return tt.HasText("edge-1") && len(application.cloud.metricHistory.Peek()["d1"]) == 2
	}, "metric history loaded")
	if err := tt.Click("Show history"); err != nil {
		t.Fatalf("show history: %v", err)
	}
	tt.Frame()
	if !application.cloud.showHistory.Peek()["d1"] {
		t.Fatal("history not expanded")
	}
	if !tt.HasText("Hide history") {
		t.Fatalf("hide history control missing: %q", tt.Texts())
	}
	if err := tt.Click("Hide history"); err != nil {
		t.Fatalf("hide history: %v", err)
	}
	tt.Frame()
	if application.cloud.showHistory.Peek()["d1"] {
		t.Fatal("history not collapsed")
	}

	// Daemon detail: native operation parameter dialog sends JSON fields.
	if err := tt.Click("edge-1"); err != nil {
		t.Fatalf("open daemon detail: %v", err)
	}
	waitFor(t, tt, func() bool {
		return tt.HasText("Back to connections") && tt.HasText("web")
	}, "daemon detail")
	if err := tt.Click("Operations"); err != nil {
		t.Fatalf("open operations: %v", err)
	}
	waitFor(t, tt, func() bool {
		return tt.HasText("Restart container") && tt.HasText("Kill container")
	}, "native operations listed")
	if err := tt.Click("Run container.restart"); err != nil {
		t.Fatalf("open action params: %v", err)
	}
	tt.Frame()
	state := application.cloud.actionDialog.Peek()
	if state == nil {
		t.Fatal("action parameter dialog not opened")
	}
	if _, ok := state.values["id"]; !ok {
		t.Fatalf("container op params = %+v", state.fields)
	}
	state.values["id"].Set("c-web")
	tt.Frame()
	if err := tt.Click("Run action"); err != nil {
		t.Fatalf("submit action params: %v", err)
	}
	waitFor(t, tt, func() bool {
		backend.mu.Lock()
		defer backend.mu.Unlock()
		return backend.lastWebhookName == "container.restart" && backend.lastWebhookBody != ""
	}, "action webhook with params")
	backend.mu.Lock()
	body := backend.lastWebhookBody
	name := backend.lastWebhookName
	backend.mu.Unlock()
	if name != "container.restart" {
		t.Fatalf("webhook name = %q", name)
	}
	decoded, err := base64.StdEncoding.DecodeString(body)
	if err != nil {
		t.Fatalf("webhook body base64: %v", err)
	}
	var fields map[string]any
	if err := json.Unmarshal(decoded, &fields); err != nil || fields["id"] != "c-web" {
		t.Fatalf("webhook body = %q (%v)", decoded, err)
	}
	waitFor(t, tt, func() bool {
		return tt.HasText("Action result · done")
	}, "action result")

	// Request a manual notification through the daemon.
	if err := tt.Click("Actions"); err != nil {
		t.Fatalf("open actions: %v", err)
	}
	waitFor(t, tt, func() bool { return tt.HasText("Back up data") }, "actions listed")
	if err := tt.Click("Request notification"); err != nil {
		t.Fatalf("open request notification: %v", err)
	}
	tt.Frame()
	application.cloud.notifyTitle.Set("Build done")
	application.cloud.notifyBody.Set("All jobs finished")
	tt.Frame()
	if err := tt.Click("Send notification"); err != nil {
		t.Fatalf("submit notification request: %v", err)
	}
	waitFor(t, tt, func() bool {
		backend.mu.Lock()
		ok := backend.lastNotifyTitle == "Build done" && backend.lastNotifyBody == "All jobs finished"
		backend.mu.Unlock()
		return ok && len(backend.requestsMatching(http.MethodPost, "/api/daemons/d1/push-notification")) >= 1
	}, "notification requested")
	noUntracked(t, tt)
}

func TestNotificationFeedParityHumanizedTopic(t *testing.T) {
	backend := newFakeBackend(t)
	backend.notifications = append(backend.notifications, map[string]any{
		"id": "n2", "topic": "daemon.alarm.disk_used_percent", "title": "",
		"content": "Disk nearly full", "created_at": "2027-01-01T09:58:00Z",
	})
	application, tt, _, _ := unlockedCloudApp(t, backend, true)
	tt.Resize(1200, 1200)
	waitFor(t, tt, func() bool { return application.cloud.unread.Peek() == 3 }, "unread count")
	if err := tt.Click("Notifications"); err != nil {
		t.Fatalf("open notifications: %v", err)
	}
	waitFor(t, tt, func() bool {
		return tt.HasText("Daemon Alarm Disk Used Percent") && tt.HasText("Disk nearly full") &&
			tt.HasText("CPU alarm")
	}, "notification feed parity")
	if got := humanizeNotificationTopic("daemon.alarm.disk_used_percent"); got != "Daemon Alarm Disk Used Percent" {
		t.Fatalf("humanized topic = %q", got)
	}
	if notificationTopicIcon("daemon.disconnected").Empty() {
		t.Fatal("disconnect icon empty")
	}
	noUntracked(t, tt)
}

func TestVaultCloudBindingDialog(t *testing.T) {
	backend := newFakeBackend(t)
	application, tt, _, _ := unlockedCloudApp(t, backend, true)
	tt.Resize(1600, 1600)
	tt.Frame()
	waitFor(t, tt, func() bool { return len(application.cloud.workspaces.Peek()) == 1 }, "workspaces")
	extDir := t.TempDir()
	extPath, err := application.createVaultInFolder("Bound", extDir, "pw")
	if err != nil {
		t.Fatal(err)
	}
	application.openBindVaultDialog(extPath, "Bound")
	tt.Frame()
	if !tt.HasText("Cloud sync binding") {
		t.Fatalf("binding dialog missing: %q", tt.Texts())
	}
	application.vaultUI.bindWorkspace.Set("ws1")
	application.vaultUI.bindBlob.Set("blob-bound")
	tt.Frame()
	if err := tt.Click("Save binding"); err != nil {
		t.Fatalf("save binding: %v", err)
	}
	waitFor(t, tt, func() bool {
		cfg, err := cloud.LoadCloudSyncConfig(application.cloud.secrets, extPath)
		return err == nil && cfg != nil && cfg.WorkspaceID == "ws1" && cfg.BlobID == "blob-bound" &&
			!cfg.PendingDownload
	}, "vault binding stored")
	if got := application.vaultUI.bindings.Peek()[extPath]; got == nil || got.BlobID != "blob-bound" {
		t.Fatalf("cached binding = %+v", got)
	}
	noUntracked(t, tt)
}

func TestCloudAutoSyncOnFocus(t *testing.T) {
	remote := makeTestArchive(t, "pw", "remote-box")
	backend := newFakeBackend(t)
	backend.syncRevision = 1
	backend.syncContent = remote
	backend.blobs = []map[string]any{{"blob_id": "blob-1", "current_revision": 1}}
	application, tt, _, _ := unlockedCloudApp(t, backend, true)
	tt.Resize(1600, 1800)
	tt.Frame()
	// Bind existing blob, then resolve the pending download manually so the
	// vault revision matches the remote.
	tt.Frame()
	application.openAuxPage("settings")
	application.settingsTab.Set("storage")
	tt.Frame()
	application.cloud.syncBindWorkspace.Set("ws1")
	application.cloud.chooseSyncBlob("blob-1")
	application.cloud.enableSyncBinding()
	tt.Frame()
	if err := tt.Click("Sync now"); err != nil {
		t.Fatalf("manual sync: %v", err)
	}
	waitFor(t, tt, func() bool {
		cfg := application.cloud.syncCfg.Peek()
		return cfg != nil && cfg.Revision == 1 && !cfg.PendingDownload
	}, "pending download applied")

	// A local change followed by a focus event runs the background sync
	// without touching manual sync status.
	cred := model.NewPasswordCredential("pw")
	if _, err := application.store.CreateServer(application.ctx, model.ServerDraft{
		Name: "auto-sync-box", Host: "10.0.0.4", Port: 22, Username: "root",
		Credential: &cred, ConnectionType: model.ConnectionSSH,
	}); err != nil {
		t.Fatal(err)
	}
	application.refreshData()
	manualStatus := application.cloud.syncAction.Peek()
	before := backend.syncUploads
	application.cloud.onAppFocus()
	waitFor(t, tt, func() bool {
		backend.mu.Lock()
		uploads := backend.syncUploads
		backend.mu.Unlock()
		return uploads == before+1 && application.cloud.autoSyncResult.Peek() != ""
	}, "auto-sync upload on focus")
	if got := application.cloud.syncAction.Peek(); got != manualStatus {
		t.Fatalf("auto-sync changed manual status: %q -> %q", manualStatus, got)
	}
	if got := application.cloud.autoSyncResult.Peek(); !strings.Contains(got, "Uploaded local vault") {
		t.Fatalf("auto-sync result = %q", got)
	}
	noUntracked(t, tt)
}
