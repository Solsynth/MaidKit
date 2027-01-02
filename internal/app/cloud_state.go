package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"time"

	"github.com/google/uuid"

	"maidkit/internal/cloud"
	"maidkit/internal/settings"

	"src.solsynth.dev/islandui/iuf/blueprints/iui"
	iufsecrets "src.solsynth.dev/islandui/iuf/secrets"
	"src.solsynth.dev/islandui/iuf/ui"
)

const (
	cloudPageRefreshInterval = 60 * time.Second
	daemonSecretKeyPrefix    = "maidcafe_cloud_secret_"
)

// iufCloudSecrets adapts IUF's OS credential store to cloud.SecretStore.
type iufCloudSecrets struct{}

func (iufCloudSecrets) Get(key string) ([]byte, error) { return iufsecrets.Secrets.Get(key) }

func (iufCloudSecrets) Set(key string, value []byte) error { return iufsecrets.Secrets.Set(key, value) }

func (iufCloudSecrets) Delete(key string) error { return iufsecrets.Secrets.Delete(key) }

// cloudState holds the app's Solarpass session, MaidCafe cloud console data,
// Metoer feed, notification preferences and Flywheel cloud-sync state.
// Signals are written on the main thread only.
type cloudState struct {
	app      *App
	secrets  cloud.SecretStore
	auth     *cloud.AuthClient
	metoer   *cloud.MetoerClient
	flywheel *cloud.FlywheelClient
	// personalityAPI is the PersonalityCore base URL for billing/agents.
	personalityAPI string

	signedIn    *ui.Signal[bool]
	user        *ui.Signal[cloud.User]
	workspaces  *ui.Signal[[]cloud.Workspace]
	workspaceID *ui.Signal[string]

	daemons     *ui.Signal[[]cloud.Daemon]
	quota       *ui.Signal[cloud.Quota]
	metrics     *ui.Signal[map[string]cloud.Metric]
	health      *ui.Signal[map[string]cloud.HealthReport]
	credentials *ui.Signal[[]cloud.Credential]
	actions     *ui.Signal[[]cloud.Action]
	logs        *ui.Signal[[]cloud.LogEntry]
	containers  *ui.Signal[[]cloud.ContainerRecord]

	notifications *ui.Signal[[]cloud.Notification]
	unread        *ui.Signal[int]
	notifOpen     *ui.Signal[bool]
	notifBusy     *ui.Signal[bool]
	notifError    *ui.Signal[string]

	busy     *ui.Signal[bool]
	errorMsg *ui.Signal[string]

	// Cloud page navigation.
	tab          *ui.Signal[string]
	detailDaemon *ui.Signal[string]
	detailTab    *ui.Signal[string]
	detailBusy   *ui.Signal[bool]
	detailError  *ui.Signal[string]

	actionBusy   *ui.Signal[string]
	actionResult *ui.Signal[*cloud.WebhookResult]
	actionError  *ui.Signal[string]

	// Solarpass device-code sign-in.
	signInOpen           *ui.Signal[bool]
	deviceState          *ui.Signal[string]
	deviceUserCode       *ui.Signal[string]
	deviceVerifyURI      *ui.Signal[string]
	deviceVerifyComplete *ui.Signal[string]
	deviceError          *ui.Signal[string]
	deviceCancel         context.CancelFunc

	// One-time secret dialog (daemon registration, rotation, credential token).
	secretOpen    *ui.Signal[bool]
	secretTitle   *ui.Signal[string]
	secretValue   *ui.Signal[string]
	secretSnippet *ui.Signal[string]
	secretHint    *ui.Signal[string]

	// Daemon register / rename dialogs.
	registerOpen        *ui.Signal[bool]
	registerWorkspaceID *ui.Signal[string]
	registerName        *ui.Signal[string]
	registerError       *ui.Signal[string]
	registerBusy        *ui.Signal[bool]

	renameOpen  *ui.Signal[bool]
	renameID    *ui.Signal[string]
	renameName  *ui.Signal[string]
	renameError *ui.Signal[string]

	// Cloud credential form.
	credOpen    *ui.Signal[bool]
	credLabel   *ui.Signal[string]
	credDaemons *ui.Signal[string]
	credHosts   *ui.Signal[string]
	credActions *ui.Signal[string]
	credError   *ui.Signal[string]
	credBusy    *ui.Signal[bool]

	// Solar Network settings.
	topics       *ui.Signal[[]cloud.NotificationTopic]
	prefs        *ui.Signal[[]cloud.NotificationPreference]
	solarBusy    *ui.Signal[bool]
	solarError   *ui.Signal[string]
	healthBusy   *ui.Signal[bool]
	healthStatus *ui.Signal[string]
	healthError  *ui.Signal[string]
	urlError     *ui.Signal[string]
	workspaceErr *ui.Signal[string]

	// Cloud sync settings.
	syncCfg           *ui.Signal[*cloud.CloudSyncConfig]
	syncBlobs         *ui.Signal[[]cloud.Blob]
	syncBusy          *ui.Signal[bool]
	syncError         *ui.Signal[string]
	syncAction        *ui.Signal[string]
	syncBindWorkspace *ui.Signal[string]
	syncBindBlob      *ui.Signal[string]
	syncBlobNew       *ui.Signal[bool]
	syncConflict      *ui.Signal[bool]

	pageTimer func()

	// Background vault sync state (the Flutter vault gate's auto-sync).
	autoSyncTimer    func()
	autoSyncInFlight atomic.Bool
	autoSyncAt       *ui.Signal[time.Time]
	autoSyncResult   *ui.Signal[string]

	// Vault file management dialogs and bindings.
	vaultUI *vaultUIState

	// Notification feed pagination/marking.
	notifMarking *ui.Signal[bool]
	notifTotal   *ui.Signal[int]

	// Push notification registration and subscriptions.
	pushStatus   *ui.Signal[string]
	pushBusy     *ui.Signal[bool]
	pushError    *ui.Signal[string]
	pushSubs     *ui.Signal[[]cloud.PushSubscription]
	pushListOpen *ui.Signal[bool]
	pushListBusy *ui.Signal[bool]
	pushListErr  *ui.Signal[string]
	pushSubOpen  *ui.Signal[bool]
	pushSubID    *ui.Signal[string]
	pushSubLabel *ui.Signal[string]
	pushSubBusy  *ui.Signal[bool]
	pushProvider func(ctx context.Context) (token string, provider int, deviceName string, err error)
	pushAllowFn  func() bool

	// Notification preference dialogs: workspace default and per-daemon
	// overrides, topics and batch reset.
	prefScopeOpen   *ui.Signal[bool]
	prefScopeDaemon *ui.Signal[string]
	prefTopicsOpen  *ui.Signal[bool]
	prefTopicOpen   *ui.Signal[bool]
	prefTopic       *ui.Signal[string]
	prefTopicLabel  *ui.Signal[string]
	prefCurrent     *ui.Signal[int]
	prefBatchOpen   *ui.Signal[bool]
	prefBusy        *ui.Signal[bool]
	prefDaemon      *ui.Signal[string] // active scope for prefTopics/prefBatch
	daemonPrefs     *ui.Signal[[]cloud.NotificationPreference]

	// Solar billing, account details and personality agents.
	billing           *ui.Signal[*billingPolicy]
	billingBusy       *ui.Signal[bool]
	billingError      *ui.Signal[string]
	billingSettleBusy *ui.Signal[bool]
	accountDialogOpen *ui.Signal[bool]

	// Cloud daemon detail metric history and action dialogs.
	metricHistory *ui.Signal[map[string][]cloud.Metric]
	showHistory   *ui.Signal[map[string]bool]
	actionDialog  *ui.Signal[*cloudActionDialogState]
	notifyDialog  *ui.Signal[bool]
	notifyDaemon  *ui.Signal[string]
	notifyTitle   *ui.Signal[string]
	notifyBody    *ui.Signal[string]
	notifyErr     *ui.Signal[string]
	notifyBusy    *ui.Signal[bool]

	enabledSigs map[string]*ui.Signal[bool]
	relaySigs   map[string]*ui.Signal[bool]
}

func newCloudState(a *App, opts Options) *cloudState {
	secrets := opts.Secrets
	if secrets == nil {
		secrets = iufCloudSecrets{}
	}
	auth := cloud.NewAuthClient(opts.SolarpassAPI, secrets)
	if opts.CloudHTTP != nil {
		auth.HTTP = opts.CloudHTTP
	}
	metoerAPI := opts.MetoerAPI
	if metoerAPI == "" && opts.SolarpassAPI != "" {
		metoerAPI = opts.SolarpassAPI
	}
	metoer := cloud.NewMetoerClient(metoerAPI, auth)
	flywheel := cloud.NewFlywheelClient(auth)
	personalityAPI := strings.TrimRight(strings.TrimSpace(opts.PersonalityAPI), "/")
	if personalityAPI == "" {
		if base := strings.TrimRight(strings.TrimSpace(opts.SolarpassAPI), "/"); base != "" {
			personalityAPI = base + "/personality"
		} else {
			personalityAPI = defaultPersonalityBaseURL
		}
	}
	st := &cloudState{
		app:            a,
		secrets:        secrets,
		auth:           auth,
		metoer:         metoer,
		flywheel:       flywheel,
		personalityAPI: personalityAPI,

		signedIn:    ui.NewSignal(false),
		user:        ui.NewSignal(cloud.User{}),
		workspaces:  ui.NewSignalFunc[[]cloud.Workspace](nil, nil),
		workspaceID: ui.NewSignal(""),

		daemons:     ui.NewSignalFunc[[]cloud.Daemon](nil, nil),
		quota:       ui.NewSignal(cloud.Quota{}),
		metrics:     ui.NewSignalFunc[map[string]cloud.Metric](nil, nil),
		health:      ui.NewSignalFunc[map[string]cloud.HealthReport](nil, nil),
		credentials: ui.NewSignalFunc[[]cloud.Credential](nil, nil),
		actions:     ui.NewSignalFunc[[]cloud.Action](nil, nil),
		logs:        ui.NewSignalFunc[[]cloud.LogEntry](nil, nil),
		containers:  ui.NewSignalFunc[[]cloud.ContainerRecord](nil, nil),

		notifications: ui.NewSignalFunc[[]cloud.Notification](nil, nil),
		unread:        ui.NewSignal(0),
		notifOpen:     ui.NewSignal(false),
		notifBusy:     ui.NewSignal(false),
		notifError:    ui.NewSignal(""),

		busy:     ui.NewSignal(false),
		errorMsg: ui.NewSignal(""),

		tab:          ui.NewSignal("connections"),
		detailDaemon: ui.NewSignal(""),
		detailTab:    ui.NewSignal("containers"),
		detailBusy:   ui.NewSignal(false),
		detailError:  ui.NewSignal(""),

		actionBusy:   ui.NewSignal(""),
		actionResult: ui.NewSignal[*cloud.WebhookResult](nil),
		actionError:  ui.NewSignal(""),

		signInOpen:           ui.NewSignal(false),
		deviceState:          ui.NewSignal("idle"),
		deviceUserCode:       ui.NewSignal(""),
		deviceVerifyURI:      ui.NewSignal(""),
		deviceVerifyComplete: ui.NewSignal(""),
		deviceError:          ui.NewSignal(""),

		secretOpen:    ui.NewSignal(false),
		secretTitle:   ui.NewSignal(""),
		secretValue:   ui.NewSignal(""),
		secretSnippet: ui.NewSignal(""),
		secretHint:    ui.NewSignal(""),

		registerOpen:        ui.NewSignal(false),
		registerWorkspaceID: ui.NewSignal(""),
		registerName:        ui.NewSignal(""),
		registerError:       ui.NewSignal(""),
		registerBusy:        ui.NewSignal(false),

		renameOpen:  ui.NewSignal(false),
		renameID:    ui.NewSignal(""),
		renameName:  ui.NewSignal(""),
		renameError: ui.NewSignal(""),

		credOpen:    ui.NewSignal(false),
		credLabel:   ui.NewSignal(""),
		credDaemons: ui.NewSignal(""),
		credHosts:   ui.NewSignal(""),
		credActions: ui.NewSignal(""),
		credError:   ui.NewSignal(""),
		credBusy:    ui.NewSignal(false),

		topics:       ui.NewSignalFunc[[]cloud.NotificationTopic](nil, nil),
		prefs:        ui.NewSignalFunc[[]cloud.NotificationPreference](nil, nil),
		solarBusy:    ui.NewSignal(false),
		solarError:   ui.NewSignal(""),
		healthBusy:   ui.NewSignal(false),
		healthStatus: ui.NewSignal(""),
		healthError:  ui.NewSignal(""),
		urlError:     ui.NewSignal(""),
		workspaceErr: ui.NewSignal(""),

		syncCfg:           ui.NewSignal[*cloud.CloudSyncConfig](nil),
		syncBlobs:         ui.NewSignalFunc[[]cloud.Blob](nil, nil),
		syncBusy:          ui.NewSignal(false),
		syncError:         ui.NewSignal(""),
		syncAction:        ui.NewSignal(""),
		syncBindWorkspace: ui.NewSignal(""),
		syncBindBlob:      ui.NewSignal(""),
		syncBlobNew:       ui.NewSignal(false),
		syncConflict:      ui.NewSignal(false),

		autoSyncAt:     ui.NewSignal(time.Time{}),
		autoSyncResult: ui.NewSignal(""),

		notifMarking: ui.NewSignal(false),
		notifTotal:   ui.NewSignal(0),

		pushStatus:   ui.NewSignal("unknown"),
		pushBusy:     ui.NewSignal(false),
		pushError:    ui.NewSignal(""),
		pushSubs:     ui.NewSignalFunc[[]cloud.PushSubscription](nil, nil),
		pushListOpen: ui.NewSignal(false),
		pushListBusy: ui.NewSignal(false),
		pushListErr:  ui.NewSignal(""),
		pushSubOpen:  ui.NewSignal(false),
		pushSubID:    ui.NewSignal(""),
		pushSubLabel: ui.NewSignal(""),
		pushSubBusy:  ui.NewSignal(false),

		prefScopeOpen:   ui.NewSignal(false),
		prefScopeDaemon: ui.NewSignal(""),
		prefTopicsOpen:  ui.NewSignal(false),
		prefTopicOpen:   ui.NewSignal(false),
		prefTopic:       ui.NewSignal(""),
		prefTopicLabel:  ui.NewSignal(""),
		prefCurrent:     ui.NewSignal(0),
		prefBatchOpen:   ui.NewSignal(false),
		prefBusy:        ui.NewSignal(false),
		prefDaemon:      ui.NewSignal(""),
		daemonPrefs:     ui.NewSignalFunc[[]cloud.NotificationPreference](nil, nil),

		billing:           ui.NewSignal[*billingPolicy](nil),
		billingBusy:       ui.NewSignal(false),
		billingError:      ui.NewSignal(""),
		billingSettleBusy: ui.NewSignal(false),
		accountDialogOpen: ui.NewSignal(false),

		metricHistory: ui.NewSignalFunc[map[string][]cloud.Metric](nil, nil),
		showHistory:   ui.NewSignalFunc[map[string]bool](nil, nil),
		actionDialog:  ui.NewSignal[*cloudActionDialogState](nil),
		notifyDialog:  ui.NewSignal(false),
		notifyDaemon:  ui.NewSignal(""),
		notifyTitle:   ui.NewSignal(""),
		notifyBody:    ui.NewSignal(""),
		notifyErr:     ui.NewSignal(""),
		notifyBusy:    ui.NewSignal(false),

		enabledSigs: map[string]*ui.Signal[bool]{},
		relaySigs:   map[string]*ui.Signal[bool]{},
	}
	st.vaultUI = newVaultUIState(a)
	st.pushProvider = defaultPushProvider
	_ = auth.LoadSession()
	st.signedIn.Set(auth.SignedIn())
	return st
}

// --- lifecycle ---

func (c *cloudState) onUnlock() {
	_ = c.auth.LoadSession()
	c.startAutoSync()
	if !c.auth.SignedIn() {
		c.signedIn.Set(false)
		c.clearVolatile()
		return
	}
	c.signedIn.Set(true)
	c.loadSyncConfig()
	c.refreshAccount()
	c.refreshNotificationsCount()
	c.app.ensurePersonalityProvider()
	c.refreshBilling()
	c.subscribePush(false)
}

func (c *cloudState) onLock() {
	if c.deviceCancel != nil {
		c.deviceCancel()
		c.deviceCancel = nil
	}
	c.stopPageTimer()
	c.stopAutoSyncTimer()
	c.clearVolatile()
	c.signedIn.Set(false)
}

func (c *cloudState) clearVolatile() {
	c.user.Set(cloud.User{})
	c.workspaces.Set(nil)
	c.workspaceID.Set("")
	c.daemons.Set(nil)
	c.quota.Set(cloud.Quota{})
	c.metrics.Set(nil)
	c.health.Set(nil)
	c.credentials.Set(nil)
	c.actions.Set(nil)
	c.logs.Set(nil)
	c.containers.Set(nil)
	c.notifications.Set(nil)
	c.unread.Set(0)
	c.notifOpen.Set(false)
	c.notifBusy.Set(false)
	c.notifError.Set("")
	c.busy.Set(false)
	c.errorMsg.Set("")
	c.detailDaemon.Set("")
	c.detailTab.Set("containers")
	c.detailBusy.Set(false)
	c.detailError.Set("")
	c.actionBusy.Set("")
	c.actionResult.Set(nil)
	c.actionError.Set("")
	c.signInOpen.Set(false)
	c.deviceState.Set("idle")
	c.deviceUserCode.Set("")
	c.deviceVerifyURI.Set("")
	c.deviceVerifyComplete.Set("")
	c.deviceError.Set("")
	c.secretOpen.Set(false)
	c.registerOpen.Set(false)
	c.renameOpen.Set(false)
	c.credOpen.Set(false)
	c.syncCfg.Set(nil)
	c.syncBlobs.Set(nil)
	c.syncBusy.Set(false)
	c.syncError.Set("")
	c.syncAction.Set("")
	c.syncBindWorkspace.Set("")
	c.syncBindBlob.Set("")
	c.syncBlobNew.Set(false)
	c.syncConflict.Set(false)
	c.topics.Set(nil)
	c.prefs.Set(nil)
	c.solarBusy.Set(false)
	c.solarError.Set("")
	c.healthBusy.Set(false)
	c.healthStatus.Set("")
	c.healthError.Set("")
	c.enabledSigs = map[string]*ui.Signal[bool]{}
	c.relaySigs = map[string]*ui.Signal[bool]{}

	c.notifMarking.Set(false)
	c.notifTotal.Set(0)
	c.pushStatus.Set("unknown")
	c.pushBusy.Set(false)
	c.pushError.Set("")
	c.pushSubs.Set(nil)
	c.pushListOpen.Set(false)
	c.pushSubListClose()
	c.prefScopeOpen.Set(false)
	c.prefTopicsOpen.Set(false)
	c.prefTopicOpen.Set(false)
	c.prefBatchOpen.Set(false)
	c.pushSubOpen.Set(false)
	c.pushListErr.Set("")
	c.pushSubBusy.Set(false)
	c.prefBusy.Set(false)
	c.prefDaemon.Set("")
	c.daemonPrefs.Set(nil)
	c.billing.Set(nil)
	c.billingBusy.Set(false)
	c.billingError.Set("")
	c.billingSettleBusy.Set(false)
	c.accountDialogOpen.Set(false)
	c.metricHistory.Set(nil)
	c.showHistory.Set(nil)
	c.actionDialog.Set(nil)
	c.notifyDialog.Set(false)
	c.notifyBusy.Set(false)
	c.notifyErr.Set("")
	c.autoSyncAt.Set(time.Time{})
	c.autoSyncResult.Set("")
}

func (c *cloudState) stopPageTimer() {
	if c.pageTimer != nil {
		c.pageTimer()
		c.pageTimer = nil
	}
}

// context returns a bounded context for one cloud operation.
func (c *cloudState) context() (context.Context, context.CancelFunc) {
	return context.WithTimeout(c.app.ctx, 20*time.Second)
}

// --- client helpers ---

func (a *App) cloudBaseURL() string {
	raw := strings.TrimSpace(a.prefs.StringValue(settings.KeyMaidCafeCloudURL))
	if raw == "" {
		raw = settings.DefaultMaidCafeCloudURL
	}
	return raw
}

func (a *App) cloudClientWithToken(token string) (*cloud.Client, error) {
	cl, err := cloud.NewClient(a.cloudBaseURL(), token)
	if err != nil {
		return nil, err
	}
	if a.opts.CloudHTTP != nil {
		cl.HTTP = a.opts.CloudHTTP
	}
	return cl, nil
}

func (a *App) cloudClient(ctx context.Context) (*cloud.Client, error) {
	if a.cloud == nil {
		return nil, errors.New("MaidCafe cloud is not configured")
	}
	token, err := a.cloud.auth.AccessToken(ctx)
	if err != nil {
		return nil, err
	}
	return a.cloudClientWithToken(token)
}

func (a *App) cloudClientAnon() (*cloud.Client, error) {
	token := ""
	if a.cloud != nil && a.cloud.auth.SignedIn() {
		if t, err := a.cloud.auth.AccessToken(a.ctx); err == nil {
			token = t
		}
	}
	return a.cloudClientWithToken(token)
}

// --- account & workspace ---

func (c *cloudState) refreshAccount() {
	if !c.auth.SignedIn() {
		return
	}
	go func() {
		ctx, cancel := c.context()
		defer cancel()
		user, userErr := c.auth.CurrentUser(ctx)
		workspaces, wsErr := c.auth.Workspaces(ctx)
		c.app.post(func() {
			if userErr == nil {
				c.user.Set(user)
			}
			if wsErr == nil {
				c.workspaces.Set(workspaces)
			} else if c.errorMsg.Peek() == "" {
				c.errorMsg.Set(wsErr.Error())
			}
			selected := c.workspaceID.Peek()
			if selected == "" {
				selected = strings.TrimSpace(c.app.prefs.StringValue(settings.KeyMaidCafeWorkspaceID))
			}
			pick := ""
			for _, ws := range workspaces {
				if ws.ID == selected {
					pick = selected
					break
				}
			}
			if pick == "" && len(workspaces) > 0 {
				pick = workspaces[0].ID
			}
			if pick != "" && pick != c.workspaceID.Peek() {
				c.workspaceID.Set(pick)
				_ = c.app.prefs.SetString(settings.KeyMaidCafeWorkspaceID, pick)
			}
			c.refreshCloudData()
			c.refreshNotificationSettings()
		})
	}()
}

func (c *cloudState) workspaceChanged() {
	id := strings.TrimSpace(c.workspaceID.Peek())
	if id != "" {
		_ = c.app.prefs.SetString(settings.KeyMaidCafeWorkspaceID, id)
	}
	c.refreshCloudData()
	c.refreshNotificationSettings()
}

func (c *cloudState) workspaceName(id string) string {
	for _, ws := range c.workspaces.Peek() {
		if ws.ID == id {
			if ws.Name != "" {
				return ws.Name
			}
			return ws.Slug
		}
	}
	return id
}

// --- cloud console data ---

func (c *cloudState) refreshCloudData() {
	if !c.auth.SignedIn() {
		return
	}
	ws := c.workspaceID.Peek()
	c.busy.Set(true)
	c.errorMsg.Set("")
	go func() {
		ctx, cancel := c.context()
		defer cancel()
		client, err := c.app.cloudClient(ctx)
		if err != nil {
			c.app.post(func() {
				c.busy.Set(false)
				c.errorMsg.Set(err.Error())
			})
			return
		}
		quota, quotaErr := client.Quota(ctx, ws)
		daemons, daemonErr := client.ListDaemons(ctx, ws)
		creds, credErr := client.ListCredentials(ctx)
		metrics := map[string]cloud.Metric{}
		history := map[string][]cloud.Metric{}
		health := map[string]cloud.HealthReport{}
		for _, d := range daemons {
			if list, err := client.Metrics(ctx, d.ID, 40, ""); err == nil && len(list) > 0 {
				metrics[d.ID] = list[0]
				history[d.ID] = list
			}
			if report, err := client.DaemonHealth(ctx, d.ID); err == nil {
				health[d.ID] = report
			}
		}
		c.app.post(func() {
			c.busy.Set(false)
			if quotaErr == nil {
				c.quota.Set(quota)
			}
			if daemonErr == nil {
				c.daemons.Set(daemons)
			}
			if credErr == nil {
				c.credentials.Set(creds)
			}
			c.metrics.Set(metrics)
			c.metricHistory.Set(history)
			c.health.Set(health)
			switch {
			case daemonErr != nil:
				c.errorMsg.Set(daemonErr.Error())
			case quotaErr != nil:
				c.errorMsg.Set(quotaErr.Error())
			}
		})
	}()
}

func (c *cloudState) refreshNotificationsCount() {
	if !c.auth.SignedIn() {
		return
	}
	go func() {
		ctx, cancel := c.context()
		defer cancel()
		count, err := c.metoer.UnreadCount(ctx)
		if err != nil {
			return
		}
		c.app.post(func() { c.unread.Set(count) })
	}()
}

// --- notifications ---

func (c *cloudState) openNotifications() {
	c.notifOpen.Set(true)
	c.notifError.Set("")
	if !c.auth.SignedIn() {
		c.notifBusy.Set(false)
		return
	}
	c.loadNotifications()
}

func (c *cloudState) loadNotifications() {
	if !c.auth.SignedIn() {
		return
	}
	c.notifBusy.Set(true)
	c.notifError.Set("")
	go func() {
		ctx, cancel := c.context()
		defer cancel()
		list, total, err := c.metoer.ListNotifications(ctx, 50, 0, false)
		count, countErr := c.metoer.UnreadCount(ctx)
		c.app.post(func() {
			c.notifBusy.Set(false)
			if err != nil {
				c.notifError.Set(err.Error())
				return
			}
			c.notifications.Set(list)
			c.notifTotal.Set(total)
			if countErr == nil {
				c.unread.Set(count)
			}
		})
	}()
}

func (c *cloudState) markAllNotificationsRead() {
	if !c.auth.SignedIn() || c.notifMarking.Peek() {
		return
	}
	c.notifMarking.Set(true)
	go func() {
		ctx, cancel := c.context()
		defer cancel()
		if err := c.metoer.MarkAllRead(ctx); err != nil {
			c.app.post(func() {
				c.notifMarking.Set(false)
				c.notifError.Set(err.Error())
			})
			return
		}
		list, total, err := c.metoer.ListNotifications(ctx, 50, 0, false)
		count, countErr := c.metoer.UnreadCount(ctx)
		c.app.post(func() {
			c.notifMarking.Set(false)
			if err != nil {
				c.notifError.Set(err.Error())
				return
			}
			c.notifications.Set(list)
			c.notifTotal.Set(total)
			if countErr == nil {
				c.unread.Set(count)
			} else {
				c.unread.Set(0)
			}
		})
	}()
}

// --- cloud page timer ---

func (c *cloudState) ensurePageTimer() {
	if c.pageTimer != nil || c.app.uiCtx == nil {
		return
	}
	var cancel func()
	cancel = c.app.uiCtx.After(cloudPageRefreshInterval, func() {
		if c.pageTimer == nil {
			return
		}
		c.pageTimer = nil
		if !c.app.unlocked.Peek() || !c.hasPage() {
			return
		}
		c.refreshCloudData()
		c.refreshNotificationsCount()
		c.ensurePageTimer()
	})
	c.pageTimer = cancel
}

func (c *cloudState) hasPage() bool {
	for _, tab := range c.app.workspaceTabs.Peek() {
		data := tab.dataPeek()
		if data == nil {
			continue
		}
		for _, pane := range data.Panes {
			if pane != nil && pane.Content != nil && pane.Content.Kind == contentMaidCafeCloud {
				return true
			}
		}
	}
	return false
}

// --- Solarpass device flow ---

func (c *cloudState) openSignIn() {
	c.signInOpen.Set(true)
	state := c.deviceState.Peek()
	if state == "starting" || state == "pending" {
		return
	}
	c.startDeviceFlow()
}

func (c *cloudState) startDeviceFlow() {
	if c.deviceCancel != nil {
		c.deviceCancel()
		c.deviceCancel = nil
	}
	c.deviceState.Set("starting")
	c.deviceUserCode.Set("")
	c.deviceVerifyURI.Set("")
	c.deviceVerifyComplete.Set("")
	c.deviceError.Set("")
	ctx, cancel := context.WithCancel(c.app.ctx)
	c.deviceCancel = cancel
	go func() {
		flow, err := c.auth.BeginDeviceFlow(ctx)
		if err != nil {
			c.app.post(func() {
				if ctx.Err() != nil {
					return
				}
				c.deviceState.Set("failed")
				c.deviceError.Set(err.Error())
			})
			return
		}
		c.app.post(func() {
			if ctx.Err() != nil {
				return
			}
			c.deviceState.Set("pending")
			c.deviceUserCode.Set(flow.UserCode)
			c.deviceVerifyURI.Set(flow.VerificationURI)
			c.deviceVerifyComplete.Set(flow.VerificationURIComplete)
			go c.pollDeviceFlow(ctx, flow)
		})
	}()
}

func (c *cloudState) pollDeviceFlow(ctx context.Context, flow *cloud.DeviceAuthorization) {
	interval := flow.Interval
	if interval <= 0 {
		interval = 5 * time.Second
	}
	for {
		timer := time.NewTimer(interval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		_, err := flow.Poll(ctx)
		if err == nil {
			c.app.post(func() {
				if ctx.Err() != nil {
					return
				}
				c.finishSignIn()
			})
			return
		}
		if ctx.Err() != nil {
			return
		}
		if errors.Is(err, cloud.ErrSlowDown) {
			interval += 5 * time.Second
			continue
		}
		if errors.Is(err, cloud.ErrAuthorizationPending) {
			continue
		}
		message := err.Error()
		if errors.Is(err, cloud.ErrExpiredToken) {
			message = "The sign-in code expired. Start sign-in again."
		}
		if errors.Is(err, cloud.ErrAccessDenied) {
			message = "Sign-in was denied."
		}
		c.app.post(func() {
			if ctx.Err() != nil {
				return
			}
			c.deviceState.Set("failed")
			c.deviceError.Set(message)
		})
		return
	}
}

func (c *cloudState) finishSignIn() {
	c.deviceCancel = nil
	c.deviceState.Set("success")
	c.deviceError.Set("")
	c.signInOpen.Set(false)
	c.signedIn.Set(true)
	c.app.notify(iui.ToneSuccess, "Signed in to Solar Network")
	c.refreshAccount()
	c.refreshNotificationsCount()
	c.app.ensurePersonalityProvider()
}

// closeSignInDialog hides the dialog while leaving an in-flight device flow
// polling until it succeeds or is cancelled.
func (c *cloudState) closeSignInDialog() {
	c.signInOpen.Set(false)
}

func (c *cloudState) cancelSignIn() {
	if c.deviceCancel != nil {
		c.deviceCancel()
		c.deviceCancel = nil
	}
	c.deviceState.Set("idle")
	c.deviceUserCode.Set("")
	c.deviceVerifyURI.Set("")
	c.deviceVerifyComplete.Set("")
	c.deviceError.Set("")
	c.signInOpen.Set(false)
}

func (c *cloudState) signOut() {
	if c.deviceCancel != nil {
		c.deviceCancel()
		c.deviceCancel = nil
	}
	if err := c.auth.SignOut(); err != nil {
		c.app.notify(iui.ToneDanger, "Sign out failed: "+err.Error())
		return
	}
	c.closeOtherDialogs()
	c.clearVolatile()
	c.signedIn.Set(false)
	c.app.notify(iui.ToneInfo, "Signed out of Solar Network")
}

func (c *cloudState) closeOtherDialogs() {
	c.secretOpen.Set(false)
	c.registerOpen.Set(false)
	c.renameOpen.Set(false)
	c.credOpen.Set(false)
	c.syncConflict.Set(false)
}

// --- one-time secret dialog ---

func (c *cloudState) showSecret(title, value, snippet, hint string) {
	c.secretTitle.Set(title)
	c.secretValue.Set(value)
	c.secretSnippet.Set(snippet)
	c.secretHint.Set(hint)
	c.secretOpen.Set(true)
}

// --- daemon operations ---

func daemonSecretKey(id string) string { return daemonSecretKeyPrefix + id }

func (c *cloudState) storeDaemonSecret(id, secret string) error {
	if strings.TrimSpace(secret) == "" || strings.TrimSpace(id) == "" {
		return nil
	}
	return c.secrets.Set(daemonSecretKey(id), []byte(secret))
}

func (c *cloudState) daemonSecret(id string) string {
	data, err := c.secrets.Get(daemonSecretKey(id))
	if err != nil || len(data) == 0 {
		return ""
	}
	return string(data)
}

func daemonConfigSnippet(baseURL, daemonID, secret string) string {
	return fmt.Sprintf("[daemon]\ncloud_url = %q\ncloud_secret = %q\ndaemon_id = %q\n",
		strings.TrimRight(baseURL, "/"), secret, daemonID)
}

func manualRegistrationSnippet(baseURL string) string {
	return fmt.Sprintf("[daemon]\ncloud_url = %q\ncloud_secret = \"<daemon cloud secret>\"\ndaemon_id = \"<daemon id>\"\n",
		strings.TrimRight(baseURL, "/"))
}

func (c *cloudState) openRegisterDaemon() {
	c.registerWorkspaceID.Set(c.workspaceID.Peek())
	c.registerName.Set("")
	c.registerError.Set("")
	c.registerBusy.Set(false)
	c.registerOpen.Set(true)
}

func (c *cloudState) submitRegisterDaemon() {
	name := strings.TrimSpace(c.registerName.Peek())
	workspaceID := strings.TrimSpace(c.registerWorkspaceID.Peek())
	if workspaceID == "" {
		c.registerError.Set("Choose a workspace for the daemon.")
		return
	}
	if name == "" {
		c.registerError.Set("Enter a daemon name.")
		return
	}
	c.registerBusy.Set(true)
	c.registerError.Set("")
	go func() {
		ctx, cancel := c.context()
		defer cancel()
		client, err := c.app.cloudClient(ctx)
		var daemon cloud.Daemon
		if err == nil {
			daemon, err = client.CreateDaemon(ctx, workspaceID, name)
		}
		if err != nil {
			c.app.post(func() {
				c.registerBusy.Set(false)
				c.registerError.Set(err.Error())
			})
			return
		}
		secretErr := c.storeDaemonSecret(daemon.ID, daemon.Secret)
		snippet := daemonConfigSnippet(client.BaseURL, daemon.ID, daemon.Secret)
		c.app.post(func() {
			c.registerBusy.Set(false)
			c.registerOpen.Set(false)
			if secretErr != nil {
				c.app.notify(iui.ToneDanger, "Could not store daemon secret: "+secretErr.Error())
			}
			c.showSecret("Daemon registered", "", snippet, "Copy this secret now; it is only shown once.")
			c.refreshCloudData()
		})
	}()
}

func (c *cloudState) openRenameDaemon(d cloud.Daemon) {
	c.renameID.Set(d.ID)
	c.renameName.Set(d.Name)
	c.renameError.Set("")
	c.renameOpen.Set(true)
}

func (c *cloudState) submitRenameDaemon() {
	id := c.renameID.Peek()
	name := strings.TrimSpace(c.renameName.Peek())
	if name == "" {
		c.renameError.Set("Enter a daemon name.")
		return
	}
	go func() {
		ctx, cancel := c.context()
		defer cancel()
		client, err := c.app.cloudClient(ctx)
		if err == nil {
			_, err = client.UpdateDaemon(ctx, id, map[string]any{"name": name})
		}
		c.app.post(func() {
			if err != nil {
				c.renameError.Set(err.Error())
				return
			}
			c.renameOpen.Set(false)
			c.app.notify(iui.ToneSuccess, "Daemon renamed to \""+name+"\"")
			c.refreshCloudData()
		})
	}()
}

func (c *cloudState) updateDaemon(id string, fields map[string]any, message string) {
	go func() {
		ctx, cancel := c.context()
		defer cancel()
		client, err := c.app.cloudClient(ctx)
		if err == nil {
			_, err = client.UpdateDaemon(ctx, id, fields)
		}
		c.app.post(func() {
			if err != nil {
				c.app.notify(iui.ToneDanger, err.Error())
				c.refreshCloudData()
				return
			}
			c.app.notify(iui.ToneSuccess, message)
			c.refreshCloudData()
		})
	}()
}

func (c *cloudState) setDaemonEnabled(d cloud.Daemon, enabled bool) {
	message := "Daemon \"" + d.Name + "\" enabled"
	if !enabled {
		message = "Daemon \"" + d.Name + "\" disabled"
	}
	c.updateDaemon(d.ID, map[string]any{"enabled": enabled}, message)
}

func (c *cloudState) setDaemonRelay(d cloud.Daemon, enabled bool) {
	message := "Terminal relay enabled for \"" + d.Name + "\""
	if !enabled {
		message = "Terminal relay disabled for \"" + d.Name + "\""
	}
	c.updateDaemon(d.ID, map[string]any{"terminal_relay_enabled": enabled}, message)
}

func (c *cloudState) confirmRotateDaemon(d cloud.Daemon) {
	target := d
	c.app.openConfirm("Rotate daemon secret?", "\""+target.Name+"\" gets a new cloud secret. Reconfigure the daemon with it; the old secret stops working.", "Rotate secret", iui.ToneDanger, func() {
		c.app.confirmOpen.Set(false)
		c.rotateDaemon(target)
	})
}

func (c *cloudState) rotateDaemon(d cloud.Daemon) {
	go func() {
		ctx, cancel := c.context()
		defer cancel()
		client, err := c.app.cloudClient(ctx)
		secret := ""
		if err == nil {
			secret, err = client.RotateSecret(ctx, d.ID)
		}
		if err == nil {
			err = c.storeDaemonSecret(d.ID, secret)
		}
		if err != nil {
			c.app.post(func() {
				c.app.notify(iui.ToneDanger, "Could not rotate secret: "+err.Error())
			})
			return
		}
		snippet := daemonConfigSnippet(client.BaseURL, d.ID, secret)
		c.app.post(func() {
			c.showSecret("Secret rotated", "", snippet, "Update the daemon configuration with the new secret.")
			c.app.notify(iui.ToneSuccess, "Rotated secret for \""+d.Name+"\"")
			c.refreshCloudData()
		})
	}()
}

func (c *cloudState) confirmDeleteDaemon(d cloud.Daemon) {
	target := d
	c.app.openConfirm("Delete daemon?", "\""+target.Name+"\" will be removed from the workspace. The daemon stops reporting until registered again.", "Delete daemon", iui.ToneDanger, func() {
		c.app.confirmOpen.Set(false)
		go func() {
			ctx, cancel := c.context()
			defer cancel()
			client, err := c.app.cloudClient(ctx)
			if err == nil {
				err = client.DeleteDaemon(ctx, target.ID)
			}
			if err == nil {
				_ = c.secrets.Delete(daemonSecretKey(target.ID))
			}
			c.app.post(func() {
				if err != nil {
					c.app.notify(iui.ToneDanger, err.Error())
					return
				}
				if c.detailDaemon.Peek() == target.ID {
					c.detailDaemon.Set("")
				}
				c.app.notify(iui.ToneSuccess, "Deleted daemon \""+target.Name+"\"")
				c.refreshCloudData()
			})
		}()
	})
}

// --- daemon detail ---

func (c *cloudState) openDaemonDetail(d cloud.Daemon) {
	c.detailDaemon.Set(d.ID)
	c.detailTab.Set("containers")
	c.actionBusy.Set("")
	c.actionResult.Set(nil)
	c.actionError.Set("")
	c.loadDaemonDetail()
}

func (c *cloudState) closeDaemonDetail() {
	c.detailDaemon.Set("")
	c.detailError.Set("")
	c.detailBusy.Set(false)
	c.actionResult.Set(nil)
	c.actionError.Set("")
	c.actionBusy.Set("")
}

func (c *cloudState) loadDaemonDetail() {
	id := c.detailDaemon.Peek()
	if id == "" {
		return
	}
	tab := c.detailTab.Peek()
	c.detailBusy.Set(true)
	c.detailError.Set("")
	go func() {
		ctx, cancel := c.context()
		defer cancel()
		client, err := c.app.cloudClient(ctx)
		if err != nil {
			c.app.post(func() {
				c.detailBusy.Set(false)
				c.detailError.Set(err.Error())
			})
			return
		}
		switch tab {
		case "logs":
			logs, err := client.Logs(ctx, id, 200, "", "")
			c.app.post(func() {
				c.detailBusy.Set(false)
				if err != nil {
					c.detailError.Set(err.Error())
					return
				}
				c.logs.Set(logs)
			})
		case "actions", "operations":
			actions, err := client.Actions(ctx, id)
			c.app.post(func() {
				c.detailBusy.Set(false)
				if err != nil {
					c.detailError.Set(err.Error())
					return
				}
				c.actions.Set(actions)
			})
		default:
			containers, err := client.Containers(ctx, id, 200, "", "", "")
			c.app.post(func() {
				c.detailBusy.Set(false)
				if err != nil {
					c.detailError.Set(err.Error())
					return
				}
				c.containers.Set(containers)
			})
		}
	}()
}

// confirmRunAction and runAction live in cloud_actions.go, alongside the
// native operation parameter dialog they share.

// --- credentials ---

func (c *cloudState) openCredentialForm() {
	c.credLabel.Set("")
	c.credDaemons.Set("")
	c.credHosts.Set("")
	c.credActions.Set("")
	c.credError.Set("")
	c.credBusy.Set(false)
	c.credOpen.Set(true)
}

func splitCSV(raw string) []string {
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		if v := strings.TrimSpace(part); v != "" {
			out = append(out, v)
		}
	}
	return out
}

func (c *cloudState) submitCredential() {
	label := strings.TrimSpace(c.credLabel.Peek())
	if label == "" {
		c.credError.Set("Enter a credential label.")
		return
	}
	daemons := splitCSV(c.credDaemons.Peek())
	hosts := splitCSV(c.credHosts.Peek())
	actions := splitCSV(c.credActions.Peek())
	c.credBusy.Set(true)
	c.credError.Set("")
	go func() {
		ctx, cancel := c.context()
		defer cancel()
		client, err := c.app.cloudClient(ctx)
		var cred cloud.Credential
		if err == nil {
			cred, err = client.CreateCredential(ctx, label, daemons, hosts, actions)
		}
		if err != nil {
			c.app.post(func() {
				c.credBusy.Set(false)
				c.credError.Set(err.Error())
			})
			return
		}
		curl := credentialCurlSnippet(client.BaseURL, cred.Token)
		c.app.post(func() {
			c.credBusy.Set(false)
			c.credOpen.Set(false)
			c.showSecret("Credential created", cred.Token, curl, "Copy this token now; it is only shown once.")
			c.refreshCloudData()
		})
	}()
}

func credentialCurlSnippet(baseURL, token string) string {
	return fmt.Sprintf("curl -H \"Authorization: Bearer %s\" \\\n  %s/api/credentials",
		token, strings.TrimRight(baseURL, "/"))
}

func (c *cloudState) confirmDeleteCredential(cred cloud.Credential) {
	target := cred
	c.app.openConfirm("Delete credential?", "\""+target.Label+"\" will stop working for CI and API calls immediately.", "Delete credential", iui.ToneDanger, func() {
		c.app.confirmOpen.Set(false)
		go func() {
			ctx, cancel := c.context()
			defer cancel()
			client, err := c.app.cloudClient(ctx)
			if err == nil {
				err = client.DeleteCredential(ctx, target.ID)
			}
			c.app.post(func() {
				if err != nil {
					c.app.notify(iui.ToneDanger, err.Error())
					return
				}
				c.app.notify(iui.ToneSuccess, "Deleted credential \""+target.Label+"\"")
				c.refreshCloudData()
			})
		}()
	})
}

// --- Solar Network notification settings & health ---

func (c *cloudState) checkCloudHealth() {
	c.healthBusy.Set(true)
	c.healthStatus.Set("")
	c.healthError.Set("")
	go func() {
		ctx, cancel := c.context()
		defer cancel()
		client, err := c.app.cloudClientAnon()
		var health map[string]any
		if err == nil {
			health, err = client.Health(ctx)
		}
		c.app.post(func() {
			c.healthBusy.Set(false)
			if err != nil {
				c.healthError.Set(err.Error())
				return
			}
			status := "Cloud reachable"
			if v, ok := health["status"].(string); ok && strings.TrimSpace(v) != "" {
				status = "Cloud reachable · " + strings.TrimSpace(v)
			}
			c.healthStatus.Set(status)
		})
	}()
}

func (c *cloudState) refreshNotificationSettings() {
	if !c.auth.SignedIn() {
		return
	}
	ws := c.workspaceID.Peek()
	c.solarBusy.Set(true)
	c.solarError.Set("")
	go func() {
		ctx, cancel := c.context()
		defer cancel()
		client, err := c.app.cloudClient(ctx)
		if err != nil {
			c.app.post(func() {
				c.solarBusy.Set(false)
				c.solarError.Set(err.Error())
			})
			return
		}
		topics, topicErr := client.NotificationTopics(ctx, ws)
		prefs, prefErr := client.NotificationPreferences(ctx, ws, "")
		c.app.post(func() {
			c.solarBusy.Set(false)
			if topicErr == nil {
				c.topics.Set(topics)
			}
			if prefErr == nil {
				c.prefs.Set(prefs)
			}
			switch {
			case topicErr != nil:
				c.solarError.Set(topicErr.Error())
			case prefErr != nil:
				c.solarError.Set(prefErr.Error())
			}
		})
	}()
}

// preferenceFor returns the workspace default preference for topic. It is
// kept for callers that only need the workspace scope; per-daemon overrides
// use preferenceForScope.
func (c *cloudState) preferenceFor(topic string) int {
	pref, _ := c.preferenceForScope(topic, "")
	return pref
}

// preferenceForScope returns the stored preference for topic in daemonID's
// scope. An empty daemonID is the workspace default; ok reports whether an
// explicit preference exists (false means inherit/normal).
func (c *cloudState) preferenceForScope(topic, daemonID string) (int, bool) {
	for _, p := range c.prefs.Peek() {
		if p.Topic == topic && p.DaemonID == daemonID {
			return p.Preference, true
		}
	}
	return 0, false
}

// effectivePreference resolves a daemon override against the workspace
// default, matching the Flutter scope sheet's inheritance rules.
func (c *cloudState) effectivePreference(topic, daemonID string) int {
	if daemonID != "" {
		if pref, ok := c.preferenceForScope(topic, daemonID); ok {
			return pref
		}
	}
	if pref, ok := c.preferenceForScope(topic, ""); ok {
		return pref
	}
	return 0
}

// setTopicPreference sets a workspace-default topic preference.
func (c *cloudState) setTopicPreference(topic string, pref int) {
	c.setScopedPreference("", topic, pref)
}

// resetTopicPreference clears a workspace-default topic preference.
func (c *cloudState) resetTopicPreference(topic string) {
	c.resetScopedPreference("", topic)
}

func (c *cloudState) setScopedPreference(daemonID, topic string, pref int) {
	if !c.auth.SignedIn() {
		return
	}
	ws := c.workspaceID.Peek()
	go func() {
		ctx, cancel := c.context()
		defer cancel()
		client, err := c.app.cloudClient(ctx)
		if err == nil {
			err = client.SetNotificationPreference(ctx, ws, daemonID, topic, pref)
		}
		c.app.post(func() {
			if err != nil {
				c.solarError.Set(err.Error())
				c.app.notify(iui.ToneDanger, err.Error())
				return
			}
			if daemonID == "" {
				c.app.notify(iui.ToneSuccess, "Updated notification preference for "+topic)
			} else {
				c.app.notify(iui.ToneSuccess, "Updated daemon notification override for "+topic)
			}
			c.refreshNotificationSettings()
		})
	}()
}

func (c *cloudState) resetScopedPreference(daemonID, topic string) {
	if !c.auth.SignedIn() {
		return
	}
	ws := c.workspaceID.Peek()
	go func() {
		ctx, cancel := c.context()
		defer cancel()
		client, err := c.app.cloudClient(ctx)
		if err == nil {
			err = client.ResetNotificationPreference(ctx, ws, daemonID, topic)
		}
		c.app.post(func() {
			if err != nil {
				c.solarError.Set(err.Error())
				c.app.notify(iui.ToneDanger, err.Error())
				return
			}
			if daemonID == "" {
				c.app.notify(iui.ToneSuccess, "Reset notification preference for "+topic)
			} else {
				c.app.notify(iui.ToneSuccess, "Reset daemon override for "+topic)
			}
			c.refreshNotificationSettings()
		})
	}()
}

// setAllDaemonPreferences sets every topic's override for one daemon.
func (c *cloudState) setAllDaemonPreferences(daemonID string, pref int) {
	if !c.auth.SignedIn() || daemonID == "" {
		return
	}
	ws := c.workspaceID.Peek()
	go func() {
		ctx, cancel := c.context()
		defer cancel()
		client, err := c.app.cloudClient(ctx)
		if err == nil {
			err = client.SetAllDaemonNotificationPreferences(ctx, ws, daemonID, pref)
		}
		c.app.post(func() {
			if err != nil {
				c.solarError.Set(err.Error())
				c.app.notify(iui.ToneDanger, err.Error())
				return
			}
			c.app.notify(iui.ToneSuccess, "Applied "+preferenceLabel(pref)+" to every topic")
			c.refreshNotificationSettings()
		})
	}()
}

// resetAllDaemonPreferences clears every override for one daemon, so it
// falls back to the workspace defaults.
func (c *cloudState) resetAllDaemonPreferences(daemonID string) {
	if !c.auth.SignedIn() || daemonID == "" {
		return
	}
	ws := c.workspaceID.Peek()
	go func() {
		ctx, cancel := c.context()
		defer cancel()
		client, err := c.app.cloudClient(ctx)
		if err == nil {
			err = client.ResetAllDaemonNotificationPreferences(ctx, ws, daemonID)
		}
		c.app.post(func() {
			if err != nil {
				c.solarError.Set(err.Error())
				c.app.notify(iui.ToneDanger, err.Error())
				return
			}
			c.app.notify(iui.ToneSuccess, "Reset every daemon override")
			c.refreshNotificationSettings()
		})
	}()
}

// --- cloud sync ---

func (c *cloudState) loadSyncConfig() {
	c.syncError.Set("")
	if c.app.vaultPath == "" {
		c.syncCfg.Set(nil)
		return
	}
	cfg, err := cloud.LoadCloudSyncConfig(c.secrets, c.app.vaultPath)
	if err != nil {
		c.syncError.Set(err.Error())
		return
	}
	c.syncCfg.Set(cfg)
	if cfg != nil {
		c.syncBindWorkspace.Set(cfg.WorkspaceID)
		c.syncBindBlob.Set(cfg.BlobID)
		c.syncBlobNew.Set(false)
	} else {
		c.syncBindWorkspace.Set(c.workspaceID.Peek())
		c.syncBindBlob.Set("")
		c.syncBlobNew.Set(false)
	}
	c.syncBlobs.Set(nil)
	if c.vaultUI != nil {
		c.vaultUI.loadVaultBindings()
	}
}

func (c *cloudState) loadSyncBlobs() {
	ws := strings.TrimSpace(c.syncBindWorkspace.Peek())
	if ws == "" {
		c.syncError.Set("Choose a workspace first.")
		return
	}
	if !c.auth.SignedIn() {
		c.syncError.Set("Sign in with Solarpass to list cloud vaults.")
		return
	}
	c.syncError.Set("")
	c.syncBlobs.Set(nil)
	go func() {
		ctx, cancel := c.context()
		defer cancel()
		blobs, err := c.flywheel.ListBlobs(ctx, ws)
		c.app.post(func() {
			if err != nil {
				c.syncError.Set(err.Error())
				return
			}
			c.syncBlobs.Set(blobs)
		})
	}()
}

func (c *cloudState) bindNewBlob() {
	c.syncBindBlob.Set(uuid.NewString())
	c.syncBlobNew.Set(true)
	c.syncError.Set("")
}

func (c *cloudState) chooseSyncBlob(id string) {
	c.syncBindBlob.Set(id)
	c.syncBlobNew.Set(false)
}

func (c *cloudState) enableSyncBinding() {
	ws := strings.TrimSpace(c.syncBindWorkspace.Peek())
	blob := strings.TrimSpace(c.syncBindBlob.Peek())
	if ws == "" {
		c.syncError.Set("Choose a workspace for cloud sync.")
		return
	}
	if blob == "" {
		c.syncError.Set("Choose an existing blob or create a new one.")
		return
	}
	cfg := &cloud.CloudSyncConfig{
		WorkspaceID: ws, BlobID: blob, PendingDownload: !c.syncBlobNew.Peek(),
	}
	for _, w := range c.workspaces.Peek() {
		if w.ID == ws {
			cfg.WorkspaceName = w.Name
			cfg.WorkspaceSlug = w.Slug
			break
		}
	}
	if err := cloud.SaveCloudSyncConfig(c.secrets, c.app.vaultPath, cfg); err != nil {
		c.syncError.Set(err.Error())
		return
	}
	c.syncCfg.Set(cfg)
	c.syncError.Set("")
	c.syncAction.Set("")
	c.app.notify(iui.ToneSuccess, "Cloud sync enabled for this vault")
}

func (c *cloudState) disableSyncBinding() {
	if err := cloud.SaveCloudSyncConfig(c.secrets, c.app.vaultPath, nil); err != nil {
		c.syncError.Set(err.Error())
		return
	}
	c.syncCfg.Set(nil)
	c.syncBindWorkspace.Set(c.workspaceID.Peek())
	c.syncBindBlob.Set("")
	c.syncBlobNew.Set(false)
	c.syncError.Set("")
	c.syncAction.Set("")
	c.app.notify(iui.ToneInfo, "Cloud sync disabled for this vault")
}

func (c *cloudState) syncNow() {
	c.runSync(cloud.ConflictNone)
}

func (c *cloudState) resolveSyncConflict(resolution cloud.ConflictResolution) {
	c.syncConflict.Set(false)
	c.runSync(resolution)
}

func (c *cloudState) runSync(resolution cloud.ConflictResolution) {
	if !c.auth.SignedIn() {
		c.syncError.Set("Sign in with Solarpass to sync this vault.")
		c.app.notify(iui.ToneDanger, "Sign in with Solarpass to sync this vault.")
		return
	}
	if c.app.vault == nil || c.app.backup == nil {
		c.syncError.Set("Unlock a vault before syncing.")
		return
	}
	if c.syncCfg.Peek() == nil {
		c.syncError.Set("Enable cloud sync for this vault first.")
		return
	}
	passphrase, err := c.app.vault.SyncPassphrase(c.app.ctx)
	if err != nil {
		c.syncError.Set(err.Error())
		return
	}
	vaultKey := c.app.vaultPath
	vault := c.app
	c.syncBusy.Set(true)
	c.syncError.Set("")
	c.syncAction.Set("")
	go func() {
		ctx, cancel := context.WithTimeout(vault.ctx, 60*time.Second)
		defer cancel()
		service := &cloud.SyncService{Auth: c.auth, Flywheel: c.flywheel, Secrets: c.secrets, Now: vault.now}
		result, syncErr := service.Sync(ctx, vault.backup, cloud.SyncOptions{
			VaultKey: vaultKey, Password: passphrase, ConflictResolution: resolution,
		})
		c.app.post(func() {
			c.syncBusy.Set(false)
			if syncErr != nil {
				c.syncError.Set(syncErr.Error())
				c.app.notify(iui.ToneDanger, "Cloud sync failed: "+syncErr.Error())
				return
			}
			if result.RequiresConflictChoice {
				c.syncConflict.Set(true)
				return
			}
			c.loadSyncConfig()
			label := syncActionLabel(result)
			c.syncAction.Set(label)
			if result.Action == "downloaded" || result.Action == "merged" {
				c.app.refreshData()
			}
			c.app.notify(iui.ToneSuccess, "Cloud sync: "+label)
		})
	}()
}

func syncActionLabel(result cloud.SyncResult) string {
	label := result.Action
	switch result.Action {
	case "uploaded":
		label = "Uploaded local vault"
	case "downloaded":
		label = "Downloaded remote vault"
	case "merged":
		label = "Merged remote changes"
	case "identical":
		label = "Already up to date"
	}
	if result.Revision > 0 {
		label += fmt.Sprintf(" (revision %d)", result.Revision)
	}
	return label
}

func (c *cloudState) daemonSwitchSignals(d cloud.Daemon) (*ui.Signal[bool], *ui.Signal[bool]) {
	if c.enabledSigs == nil {
		c.enabledSigs = map[string]*ui.Signal[bool]{}
	}
	if c.relaySigs == nil {
		c.relaySigs = map[string]*ui.Signal[bool]{}
	}
	enabled := c.enabledSigs[d.ID]
	if enabled == nil {
		enabled = ui.NewSignal(d.Enabled)
		c.enabledSigs[d.ID] = enabled
	} else if enabled.Peek() != d.Enabled {
		enabled.Set(d.Enabled)
	}
	relay := c.relaySigs[d.ID]
	if relay == nil {
		relay = ui.NewSignal(d.TerminalRelayEnabled)
		c.relaySigs[d.ID] = relay
	} else if relay.Peek() != d.TerminalRelayEnabled {
		relay.Set(d.TerminalRelayEnabled)
	}
	return enabled, relay
}

// --- helpers ---

func validNotificationActionURL(meta map[string]any) string {
	if meta == nil {
		return ""
	}
	for _, key := range []string{"action_uri", "actionUri", "uri", "url", "link"} {
		if v, ok := meta[key].(string); ok {
			v = strings.TrimSpace(v)
			lower := strings.ToLower(v)
			if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
				return v
			}
		}
	}
	return ""
}

func relativeTime(t, now time.Time) string {
	if t.IsZero() {
		return ""
	}
	d := now.Sub(t)
	if d < 0 {
		d = -d
		if d < time.Minute {
			return "in a moment"
		}
		if d < time.Hour {
			return fmt.Sprintf("in %dm", int(d/time.Minute))
		}
		if d < 24*time.Hour {
			return fmt.Sprintf("in %dh", int(d/time.Hour))
		}
		return fmt.Sprintf("in %dd", int(d/(24*time.Hour)))
	}
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d/time.Minute))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh ago", int(d/time.Hour))
	case d < 30*24*time.Hour:
		return fmt.Sprintf("%dd ago", int(d/(24*time.Hour)))
	default:
		return t.Format("Jan 2")
	}
}

func daemonOnline(d cloud.Daemon) bool {
	if d.LastSeenAt == nil {
		return false
	}
	if d.DisconnectedAt == nil {
		return true
	}
	return d.LastSeenAt.After(*d.DisconnectedAt)
}

func formatMetricSummary(m cloud.Metric) string {
	parts := []string{
		fmt.Sprintf("CPU %.0f%%", m.CPUPercent),
		fmt.Sprintf("Mem %.0f%%", m.MemoryUsedPct),
	}
	if m.DiskTotalKB > 0 {
		used := m.DiskTotalKB - m.DiskAvailableKB
		pct := float64(used) / float64(m.DiskTotalKB) * 100
		parts = append(parts, fmt.Sprintf("Disk %.0f%%", pct))
	}
	parts = append(parts, fmt.Sprintf("Load %.2f", m.Load1))
	return strings.Join(parts, " · ")
}
