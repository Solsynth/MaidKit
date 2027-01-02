package app

import (
	"context"
	"errors"
	"net/url"
	"os"
	"runtime"
	"strings"

	"github.com/google/uuid"

	"maidkit/internal/cloud"

	"src.solsynth.dev/islandui/iuf"
	iui "src.solsynth.dev/islandui/iuf/blueprints/iui"
	iufpush "src.solsynth.dev/islandui/iuf/plugins/push"
)

const pushDeviceIDSecretKey = "maidkit_push_device_id"

var errPushUnsupported = errors.New("push notifications are not supported on this platform")

// defaultPushProvider asks IUF's native push plugin for a device token.
// Mobile builds with APNs/FCM registered answer with the token; desktop
// builds report the plugin unavailable.
func defaultPushProvider(ctx context.Context) (string, int, string, error) {
	if !iuf.Native("push").Available() {
		return "", 0, "", errPushUnsupported
	}
	token, err := iufpush.Register(ctx)
	if err != nil {
		if errors.Is(err, errPushUnsupported) || strings.Contains(strings.ToLower(err.Error()), "unsupported") {
			return "", 0, "", errPushUnsupported
		}
		return "", 0, "", err
	}
	provider := 0 // APNs
	if runtime.GOOS == "android" {
		provider = 1 // FCM
	}
	name, _ := os.Hostname()
	if strings.TrimSpace(name) == "" {
		name = "MaidKit device"
	}
	return strings.TrimSpace(token), provider, strings.TrimSpace(name), nil
}

// maidCafeCloudSupportsPush mirrors Flutter's maidCafeCloudSupportsPush:
// only Solsynth-hosted clouds publish daemon notifications to the Ring.
func maidCafeCloudSupportsPush(cloudURL string) bool {
	u, err := url.Parse(strings.TrimSpace(cloudURL))
	if err != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if host == "" {
		return false
	}
	return host == "solsynth.dev" || strings.HasSuffix(host, ".solsynth.dev") ||
		host == "solian.app" || strings.HasSuffix(host, ".solian.app")
}

func (c *cloudState) pushAllowed() bool {
	if c.pushAllowFn != nil {
		return c.pushAllowFn()
	}
	return maidCafeCloudSupportsPush(c.app.cloudBaseURL())
}

func pushProviderLabel(provider int) string {
	switch provider {
	case 0:
		return "Apple Push (APNs)"
	case 1:
		return "Firebase Cloud Messaging"
	default:
		return "Push notification provider"
	}
}

func pushStatusLabel(status string) string {
	switch status {
	case "registered":
		return "Registered for push notifications"
	case "registering":
		return "Registering for push notifications…"
	case "waitingForToken":
		return "Waiting for a device push token"
	case "notSignedIn":
		return "Sign in with Solarpass to register for push"
	case "unavailable":
		return "Push notifications are unavailable for self-hosted MaidCafe clouds"
	case "unsupported":
		return "Push registration is unavailable on this desktop build"
	case "failed":
		return "Push registration failed"
	default:
		return "Push notifications not registered"
	}
}

// subscribePush registers this device with Metoer so MaidCafe daemons can
// deliver push notifications. force repeats the platform-token registration
// after a successful attempt, as the Retry button does.
func (c *cloudState) subscribePush(force bool) {
	if !c.auth.SignedIn() {
		c.pushStatus.Set("notSignedIn")
		return
	}
	if !c.pushAllowed() {
		c.pushStatus.Set("unavailable")
		return
	}
	if c.pushBusy.Peek() {
		return
	}
	if !force && c.pushStatus.Peek() == "registered" {
		return
	}
	if c.pushProvider == nil {
		c.pushProvider = defaultPushProvider
	}
	c.pushBusy.Set(true)
	c.pushStatus.Set("registering")
	c.pushError.Set("")
	go func() {
		ctx, cancel := c.context()
		defer cancel()
		token, provider, deviceName, err := c.pushProvider(ctx)
		if err != nil {
			c.app.post(func() {
				c.pushBusy.Set(false)
				if errors.Is(err, errPushUnsupported) {
					c.pushStatus.Set("unsupported")
					return
				}
				c.pushStatus.Set("failed")
				c.pushError.Set(err.Error())
			})
			return
		}
		token = strings.TrimSpace(token)
		if token == "" {
			c.app.post(func() {
				c.pushBusy.Set(false)
				c.pushStatus.Set("waitingForToken")
			})
			return
		}
		deviceID := c.pushDeviceID()
		err = c.metoer.RegisterSubscription(ctx, cloud.PushSubscription{
			DeviceID: deviceID, DeviceToken: token, Provider: provider, DeviceName: deviceName,
		})
		c.app.post(func() {
			c.pushBusy.Set(false)
			if err != nil {
				c.pushStatus.Set("failed")
				c.pushError.Set(err.Error())
				return
			}
			c.pushStatus.Set("registered")
			c.pushError.Set("")
			if c.pushListOpen.Peek() {
				c.loadPushSubscriptions()
			}
		})
	}()
}

// pushDeviceID returns this install's stable Metoer device id, generating
// and persisting one on first use.
func (c *cloudState) pushDeviceID() string {
	if c.secrets != nil {
		if raw, err := c.secrets.Get(pushDeviceIDSecretKey); err == nil {
			if id := strings.TrimSpace(string(raw)); id != "" {
				return id
			}
		}
	}
	id := uuid.NewString()
	if c.secrets != nil {
		_ = c.secrets.Set(pushDeviceIDSecretKey, []byte(id))
	}
	return id
}

func (c *cloudState) openPushSubscriptions() {
	if !c.auth.SignedIn() {
		c.pushListErr.Set("Sign in with Solarpass to list push subscriptions.")
		c.pushListOpen.Set(true)
		return
	}
	c.pushListErr.Set("")
	c.pushListOpen.Set(true)
	c.loadPushSubscriptions()
}

func (c *cloudState) loadPushSubscriptions() {
	if !c.auth.SignedIn() {
		c.pushListErr.Set("Sign in with Solarpass to list push subscriptions.")
		return
	}
	c.pushListBusy.Set(true)
	c.pushListErr.Set("")
	go func() {
		ctx, cancel := c.context()
		defer cancel()
		list, err := c.metoer.ListSubscriptions(ctx)
		c.app.post(func() {
			c.pushListBusy.Set(false)
			if err != nil {
				c.pushListErr.Set(err.Error())
				return
			}
			c.pushSubs.Set(list)
		})
	}()
}

func (c *cloudState) openPushSubscription(sub cloud.PushSubscription) {
	c.pushSubID.Set(sub.ID)
	label := pushProviderLabel(sub.Provider)
	if sub.DeviceName != "" {
		label = sub.DeviceName + " · " + label
	}
	c.pushSubLabel.Set(label)
	c.pushSubBusy.Set(false)
	c.pushSubOpen.Set(true)
}

func (c *cloudState) deletePushSubscription() {
	id := strings.TrimSpace(c.pushSubID.Peek())
	if id == "" || c.pushSubBusy.Peek() {
		return
	}
	c.pushSubBusy.Set(true)
	go func() {
		ctx, cancel := c.context()
		defer cancel()
		err := c.metoer.DeleteSubscription(ctx, id)
		c.app.post(func() {
			c.pushSubBusy.Set(false)
			if err != nil {
				c.pushListErr.Set(err.Error())
				c.app.notify(iui.ToneDanger, err.Error())
				return
			}
			c.pushSubOpen.Set(false)
			c.app.notify(iui.ToneSuccess, "Push subscription deleted")
			c.loadPushSubscriptions()
		})
	}()
}

// pushSubListClose closes the subscription detail dialog with the list.
func (c *cloudState) pushSubListClose() {
	c.pushSubOpen.Set(false)
}
