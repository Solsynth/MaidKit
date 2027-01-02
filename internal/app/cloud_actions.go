package app

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"maidkit/internal/cloud"
	"maidkit/internal/maidcafe"

	"src.solsynth.dev/islandui/iuf/blueprints/iui"
	"src.solsynth.dev/islandui/iuf/ui"
)

// nativeOpParamField is one parameter a native daemon operation asks for
// before it runs, mirroring the Flutter native operation dialog.
type nativeOpParamField struct {
	key   string
	label string
}

// nativeOpParamFields lists the parameters a native operation slug requires,
// in prompt order.
func nativeOpParamFields(slug string) []nativeOpParamField {
	switch {
	case strings.HasPrefix(slug, "container."):
		return []nativeOpParamField{{key: "id", label: "Container ID"}}
	case slug == "process.kill":
		return []nativeOpParamField{{key: "pid", label: "Process ID"}}
	case strings.HasPrefix(slug, "systemd."):
		return []nativeOpParamField{{key: "unit", label: "Systemd unit"}}
	case strings.HasPrefix(slug, "compose."):
		return []nativeOpParamField{
			{key: "project", label: "Compose project"},
			{key: "directory", label: "Compose directory"},
		}
	default:
		return nil
	}
}

// cloudActionDialogState is the parameter dialog for a native operation.
type cloudActionDialogState struct {
	daemonID string
	name     string
	title    string
	fields   []nativeOpParamField
	values   map[string]*ui.Signal[string]
	error    *ui.Signal[string]
	busy     *ui.Signal[bool]
}

// nativeOpLabel is a native operation's human name, in plain language
// rather than its RPC slug.
func nativeOpLabel(action cloud.Action) string {
	if label := nativeOpName(action.Name); label != "" {
		return label
	}
	if action.DisplayName != "" {
		return action.DisplayName
	}
	return action.Name
}

func nativeOpName(name string) string {
	switch name {
	case "container.start":
		return "Start container"
	case "container.stop":
		return "Stop container"
	case "container.restart":
		return "Restart container"
	case "container.pause":
		return "Pause container"
	case "container.unpause":
		return "Resume container"
	case "container.kill":
		return "Kill container"
	case "container.remove":
		return "Remove container"
	case "container.pull":
		return "Pull container image"
	case "compose.up":
		return "Start compose project"
	case "compose.stop":
		return "Stop compose project"
	case "compose.restart":
		return "Restart compose project"
	case "compose.pull":
		return "Pull compose project images"
	case "compose.recreate":
		return "Recreate compose project"
	case "process.kill":
		return "Kill process"
	}
	if strings.HasPrefix(name, "systemd.") {
		verb := strings.TrimPrefix(name, "systemd.")
		if verb != "" {
			return "Systemd " + verb
		}
	}
	return ""
}

// nativeOpGroup classifies a native operation for the grouped list.
func nativeOpGroup(name string) string {
	switch {
	case strings.HasPrefix(name, "compose."):
		return "compose"
	case strings.HasPrefix(name, "container."):
		return "containers"
	case strings.HasPrefix(name, "systemd.") || name == "process.kill":
		return "services"
	default:
		return "other"
	}
}

// confirmRunAction asks for parameters first when the operation needs them,
// otherwise asks the shared run confirmation.
func (c *cloudState) confirmRunAction(daemonID, name string) {
	if fields := nativeOpParamFields(name); len(fields) > 0 {
		c.openActionDialog(daemonID, name, name, fields)
		return
	}
	c.openConfirmAction(daemonID, name)
}

func (c *cloudState) openConfirmAction(daemonID, name string) {
	c.app.openConfirm("Run action \""+name+"\"?", "The cloud relays this action to the daemon. The request is signed with the daemon's stored cloud secret when one is available.", "Run action", iui.ToneNeutral, func() {
		c.app.confirmOpen.Set(false)
		c.runAction(daemonID, name)
	})
}

func (c *cloudState) openActionDialog(daemonID, name, title string, fields []nativeOpParamField) {
	if len(fields) == 0 {
		c.openConfirmAction(daemonID, name)
		return
	}
	if title == "" || title == name {
		title = nativeOpName(name)
		if title == "" {
			title = name
		}
	}
	state := &cloudActionDialogState{
		daemonID: daemonID,
		name:     name,
		title:    title,
		fields:   fields,
		values:   make(map[string]*ui.Signal[string], len(fields)),
		error:    ui.NewSignal(""),
		busy:     ui.NewSignal(false),
	}
	for _, f := range fields {
		state.values[f.key] = ui.NewSignal("")
	}
	c.actionDialog.Set(state)
}

func (c *cloudState) closeActionDialog() {
	c.actionDialog.Set(nil)
}

func (c *cloudState) submitActionDialog() {
	state := c.actionDialog.Peek()
	if state == nil || state.busy.Peek() {
		return
	}
	body := map[string]any{}
	for _, f := range state.fields {
		value := strings.TrimSpace(state.values[f.key].Peek())
		if value == "" {
			state.error.Set(f.label + " is required.")
			return
		}
		body[f.key] = value
	}
	state.error.Set("")
	state.busy.Set(true)
	c.runActionBody(state.daemonID, state.name, body)
}

// runAction invokes an action with an empty body.
func (c *cloudState) runAction(daemonID, name string) {
	c.runActionBody(daemonID, name, nil)
}

func (c *cloudState) runActionBody(daemonID, name string, fields map[string]any) {
	c.actionBusy.Set(name)
	c.actionResult.Set(nil)
	c.actionError.Set("")
	bodyBytes := []byte("{}")
	if len(fields) > 0 {
		if data, err := json.Marshal(fields); err == nil {
			bodyBytes = data
		}
	}
	go func() {
		ctx, cancel := context.WithTimeout(c.app.ctx, 60*time.Second)
		defer cancel()
		client, err := c.app.cloudClient(ctx)
		if err != nil {
			c.app.post(func() {
				c.actionBusy.Set("")
				c.actionError.Set(err.Error())
				c.closeActionDialogWithError(err.Error())
			})
			return
		}
		signature := ""
		if secret := strings.TrimSpace(c.daemonSecret(daemonID)); secret != "" {
			signature = maidcafe.Signature(secret, bodyBytes)
		}
		requestID, err := client.InvokeWebhook(ctx, daemonID, name, bodyBytes, signature)
		var result cloud.WebhookResult
		if err == nil {
			result, err = client.WaitWebhook(ctx, daemonID, requestID, 2*time.Second)
		}
		c.app.post(func() {
			c.actionBusy.Set("")
			if err != nil {
				c.actionError.Set(err.Error())
				c.closeActionDialogWithError(err.Error())
				return
			}
			c.actionResult.Set(&result)
			c.actionDialog.Set(nil)
		})
	}()
}

func (c *cloudState) closeActionDialogWithError(message string) {
	if state := c.actionDialog.Peek(); state != nil {
		state.busy.Set(false)
		state.error.Set(message)
	}
}

// openRequestNotification asks for the title and body of a test/manual
// notification delivered through the daemon.
func (c *cloudState) openRequestNotification(daemonID string) {
	c.notifyDaemon.Set(daemonID)
	c.notifyTitle.Set("")
	c.notifyBody.Set("")
	c.notifyErr.Set("")
	c.notifyBusy.Set(false)
	c.notifyDialog.Set(true)
}

func (c *cloudState) closeRequestNotification() {
	c.notifyDialog.Set(false)
}

func (c *cloudState) submitRequestNotification() {
	if c.notifyBusy.Peek() {
		return
	}
	daemonID := c.notifyDaemon.Peek()
	title := strings.TrimSpace(c.notifyTitle.Peek())
	body := strings.TrimSpace(c.notifyBody.Peek())
	if title == "" {
		c.notifyErr.Set("Enter a notification title.")
		return
	}
	c.notifyErr.Set("")
	c.notifyBusy.Set(true)
	go func() {
		ctx, cancel := c.context()
		defer cancel()
		client, err := c.app.cloudClient(ctx)
		if err == nil {
			err = client.RequestPushNotification(ctx, daemonID, title, body, "")
		}
		c.app.post(func() {
			c.notifyBusy.Set(false)
			if err != nil {
				c.notifyErr.Set(err.Error())
				return
			}
			c.notifyDialog.Set(false)
			c.app.notify(iui.ToneSuccess, "Notification requested")
		})
	}()
}
