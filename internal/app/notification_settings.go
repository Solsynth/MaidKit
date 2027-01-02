package app

import (
	"strings"

	"src.solsynth.dev/islandui/iuf/blueprints/iui"
)

// preferenceDescription is the one-line explanation shown for each
// notification preference level, mirroring the Flutter preference sheet.
func preferenceDescription(pref int) string {
	switch pref {
	case 1:
		return "Delivered without sound or banner"
	case 2:
		return "Dropped; never delivered or listed"
	default:
		return "Delivered normally"
	}
}

func preferenceScopeLabel(daemonID string) string {
	if daemonID == "" {
		return "All daemons (workspace default)"
	}
	return "Daemon override"
}

// openNotificationScopes opens the scope chooser: the workspace default plus
// one override scope per registered daemon.
func (c *cloudState) openNotificationScopes() {
	if !c.auth.SignedIn() {
		c.app.notify(iui.ToneInfo, "Sign in with Solarpass to manage notification preferences.")
		return
	}
	c.prefScopeOpen.Set(true)
	c.refreshNotificationSettings()
	if len(c.daemons.Peek()) == 0 {
		c.refreshCloudData()
	}
}

func (c *cloudState) closeNotificationScopes() {
	c.prefScopeOpen.Set(false)
}

func (c *cloudState) openScopeTopics(daemonID, title string) {
	c.prefDaemon.Set(daemonID)
	c.prefScopeDaemon.Set(daemonID)
	c.prefScopeOpen.Set(false)
	c.prefTopicsOpen.Set(true)
	c.refreshNotificationSettings()
	if title == "" {
		title = preferenceScopeLabel(daemonID)
	}
	c.prefTopicLabel.Set(title)
}

func (c *cloudState) closeScopeTopics() {
	c.prefTopicsOpen.Set(false)
}

func (c *cloudState) openTopicPreference(topic, label string) {
	c.prefTopic.Set(topic)
	if label == "" {
		label = topic
	}
	c.prefTopicLabel.Set(label)
	daemonID := c.prefDaemon.Peek()
	c.prefCurrent.Set(c.effectivePreference(topic, daemonID))
	c.prefTopicsOpen.Set(false)
	c.prefTopicOpen.Set(true)
}

func (c *cloudState) closeTopicPreference() {
	c.prefTopicOpen.Set(false)
}

func (c *cloudState) chooseTopicPreference(pref int) {
	daemonID := c.prefDaemon.Peek()
	topic := c.prefTopic.Peek()
	if topic == "" {
		return
	}
	c.prefTopicOpen.Set(false)
	c.prefTopicsOpen.Set(true)
	c.setScopedPreference(daemonID, topic, pref)
}

func (c *cloudState) resetTopicPreferenceChoice() {
	daemonID := c.prefDaemon.Peek()
	topic := c.prefTopic.Peek()
	if topic == "" {
		return
	}
	c.prefTopicOpen.Set(false)
	c.prefTopicsOpen.Set(true)
	c.resetScopedPreference(daemonID, topic)
}

func (c *cloudState) openBatchPreferences() {
	if c.prefDaemon.Peek() == "" {
		return
	}
	c.prefTopicsOpen.Set(false)
	c.prefBatchOpen.Set(true)
}

func (c *cloudState) closeBatchPreferences() {
	c.prefBatchOpen.Set(false)
}

func (c *cloudState) applyBatchPreference(pref int) {
	daemonID := c.prefDaemon.Peek()
	if daemonID == "" {
		return
	}
	c.prefBatchOpen.Set(false)
	c.prefTopicsOpen.Set(true)
	c.setAllDaemonPreferences(daemonID, pref)
}

func (c *cloudState) resetBatchPreferences() {
	daemonID := c.prefDaemon.Peek()
	if daemonID == "" {
		return
	}
	c.prefBatchOpen.Set(false)
	c.prefTopicsOpen.Set(true)
	c.resetAllDaemonPreferences(daemonID)
}

// daemonOverrideCount counts the topics with an explicit override for one
// daemon, shown beside each daemon in the scope chooser.
func (c *cloudState) daemonOverrideCount(daemonID string) int {
	n := 0
	for _, p := range c.prefs.Peek() {
		if p.DaemonID == daemonID && p.DaemonID != "" {
			n++
		}
	}
	return n
}

func (c *cloudState) daemonName(id string) string {
	for _, d := range c.daemons.Peek() {
		if d.ID == id && strings.TrimSpace(d.Name) != "" {
			return d.Name
		}
	}
	return id
}
