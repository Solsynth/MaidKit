package app

import (
	"context"
	"fmt"
	"strings"
	"time"

	"maidkit/internal/maidcafe"
	"maidkit/internal/model"

	"src.solsynth.dev/islandui/iuf/blueprints/iui"
	"src.solsynth.dev/islandui/iuf/ui"
)

// containerTaskPollInterval is how often daemon task routes are polled. Tests
// shorten it.
var containerTaskPollInterval = 500 * time.Millisecond

type containerTabState struct {
	loading  *ui.Signal[bool]
	loaded   *ui.Signal[bool]
	errMsg   *ui.Signal[string]
	source   *ui.Signal[string]
	busy     *ui.Signal[string]
	busyText *ui.Signal[string]
	envs     *ui.Signal[[]containerEnvironment]
	stacks   *ui.Signal[*maidcafe.ComposeStacksSnapshot]
	updates  *ui.Signal[*maidcafe.ContainerUpdates]

	// detail drills the tab into one container or compose project; nil shows
	// the list.
	detail *ui.Signal[*containerDetailViewState]

	// Compose scan dialog state.
	scanOpen  *ui.Signal[bool]
	scanPath  *ui.Signal[string]
	scanDepth *ui.Signal[string]
	scanBusy  *ui.Signal[bool]
	scanErr   *ui.Signal[string]
}

func containerStateFor(st *serverDetailState) *containerTabState {
	return st.extraFor("containers", func() any {
		return &containerTabState{
			loading:   ui.NewSignal(false),
			loaded:    ui.NewSignal(false),
			errMsg:    ui.NewSignal(""),
			source:    ui.NewSignal(""),
			busy:      ui.NewSignal(""),
			busyText:  ui.NewSignal(""),
			envs:      ui.NewSignalFunc[[]containerEnvironment](nil, nil),
			stacks:    ui.NewSignal[*maidcafe.ComposeStacksSnapshot](nil),
			updates:   ui.NewSignal[*maidcafe.ContainerUpdates](nil),
			detail:    ui.NewSignal[*containerDetailViewState](nil),
			scanOpen:  ui.NewSignal(false),
			scanPath:  ui.NewSignal(""),
			scanDepth: ui.NewSignal(""),
			scanBusy:  ui.NewSignal(false),
			scanErr:   ui.NewSignal(""),
		}
	}).(*containerTabState)
}

// loadServerContainers lists containers and (when the daemon answers) managed
// compose stacks and update statuses. Daemon first, SSH fallback.
func (a *App) loadServerContainers(srv model.Server, m *serverMetric, st *serverDetailState) {
	db := containerStateFor(st)
	if db.loading.Peek() {
		return
	}
	db.loading.Set(true)
	db.errMsg.Set("")
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		var envs []containerEnvironment
		var source string
		var stacks *maidcafe.ComposeStacksSnapshot
		var updates *maidcafe.ContainerUpdates
		var runErr error

		if m != nil {
			if daemon := m.getDaemon(); daemon != nil {
				if snap, err := daemon.Containers(ctx); err == nil && snap.HasRuntimes() {
					envs = containerEnvironmentsFromSnapshot(snap)
					source = "MaidCafe"
					if s, err := daemon.ComposeStacks(ctx); err == nil {
						stacks = &s
					}
					if u, err := daemon.ContainerUpdates(ctx); err == nil {
						updates = &u
					}
				}
			}
		}
		if source == "" {
			sshEnvs, err := a.sshListContainers(ctx, srv, st)
			if err != nil {
				runErr = err
			} else {
				envs = sshEnvs
				source = "SSH"
			}
		}
		a.post(func() {
			db.loading.Set(false)
			db.loaded.Set(true)
			if runErr != nil {
				db.errMsg.Set(runErr.Error())
				return
			}
			db.source.Set(source)
			db.envs.Set(envs)
			db.stacks.Set(stacks)
			db.updates.Set(updates)
		})
	}()
}

func (a *App) sshListContainers(ctx context.Context, srv model.Server, st *serverDetailState) ([]containerEnvironment, error) {
	var envs []containerEnvironment
	var firstErr error
	for _, runtime := range []string{"docker", "podman"} {
		probeCmd := containerScopedCommand(srv.Username, "user", containerRuntimeProbeScript(runtime))
		out, err := a.detailRunCommand(ctx, srv, st, probeCmd)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		if !containerRuntimeAvailableOutput(out) {
			continue
		}
		scopes := []string{"user", "root"}
		if strings.TrimSpace(srv.Username) == "root" {
			scopes = []string{"root"}
		}
		for _, scope := range scopes {
			env := containerEnvironment{Runtime: runtime, Scope: scope, Available: true}
			cmd := containerScopedCommand(srv.Username, scope, containerListScript(runtime))
			out, err := a.detailRunCommand(ctx, srv, st, cmd)
			if err != nil {
				env.Available = false
				env.Error = err.Error()
			} else {
				env.Containers = parseContainerLines(out)
			}
			envs = append(envs, env)
		}
	}
	if len(envs) == 0 && firstErr != nil {
		return nil, firstErr
	}
	return deduplicateContainerEnvironments(envs), nil
}

func containerActionKey(env containerEnvironment, c maidcafe.Container) string {
	return env.Runtime + ":" + env.Scope + ":" + c.ID
}

func containerNeedsConfirm(action string) bool {
	switch action {
	case "stop", "restart", "kill", "remove":
		return true
	}
	return false
}

func (a *App) requestContainerAction(srv model.Server, m *serverMetric, st *serverDetailState, env containerEnvironment, c maidcafe.Container, action string) {
	a.requestContainerActionWithDone(srv, m, st, env, c, action, nil)
}

// requestContainerActionWithDone runs the shared confirm-then-act flow and
// calls done on success, which compose detail uses to refresh its services.
func (a *App) requestContainerActionWithDone(srv model.Server, m *serverMetric, st *serverDetailState, env containerEnvironment, c maidcafe.Container, action string, done func()) {
	if !isValidContainerID(c.ID) {
		a.notify(iui.ToneDanger, "Invalid container ID.")
		return
	}
	if !containerNeedsConfirm(action) {
		a.runContainerActionWithDone(srv, m, st, env, c, action, done)
		return
	}
	running := isContainerRunning(c.State)
	forceRemove := action == "remove" && running
	verb := containerActionLabel(action)
	title := fmt.Sprintf("%s %s?", verb, c.Name)
	if action == "remove" && forceRemove {
		title = fmt.Sprintf("Force delete %s?", c.Name)
	}
	body := fmt.Sprintf("%s container %s (%s).", verb, c.Name, c.Image)
	label := verb + " container"
	tone := iui.ToneNeutral
	if action == "kill" || action == "remove" {
		tone = iui.ToneDanger
	}
	if action == "remove" && forceRemove {
		body = fmt.Sprintf("Container %s is %s. Force delete removes it with SIGKILL.", c.Name, c.State)
	}
	a.openConfirm(title, body, label, tone, func() {
		a.confirmOpen.Set(false)
		a.runContainerActionWithDone(srv, m, st, env, c, action, done)
	})
}

func (a *App) runContainerAction(srv model.Server, m *serverMetric, st *serverDetailState, env containerEnvironment, c maidcafe.Container, action string) {
	a.runContainerActionWithDone(srv, m, st, env, c, action, nil)
}

func (a *App) runContainerActionWithDone(srv model.Server, m *serverMetric, st *serverDetailState, env containerEnvironment, c maidcafe.Container, action string, done func()) {
	db := containerStateFor(st)
	key := containerActionKey(env, c)
	if db.busy.Peek() != "" {
		return
	}
	forceRemove := action == "remove" && isContainerRunning(c.State)
	db.busy.Set(key)
	db.busyText.Set(containerActionLabel(action) + " " + c.Name + "…")
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
		defer cancel()
		var runErr error
		if db.source.Peek() == "MaidCafe" && m != nil && m.getDaemon() != nil {
			runErr = a.runDaemonContainerVerb(ctx, m.getDaemon(), db, c, action, forceRemove)
		} else {
			cmd, err := containerActionCommand(srv.Username, env.Runtime, env.Scope, c.ID, action, forceRemove)
			if err != nil {
				runErr = err
			} else {
				_, runErr = a.detailRunCommand(ctx, srv, st, cmd)
			}
		}
		a.post(func() {
			db.busy.Set("")
			db.busyText.Set("")
			if runErr != nil {
				a.reportContainerFailure(srv, st, fmt.Sprintf("%s %s failed", containerActionLabel(action), c.Name), runErr, func() {
					a.runContainerActionWithDone(srv, m, st, env, c, action, done)
				})
				return
			}
			a.notify(iui.ToneSuccess, fmt.Sprintf("Container %s %s", c.Name, containerActionPastLabel(action)))
			a.loadServerContainers(srv, m, st)
			if done != nil {
				done()
			}
		})
	}()
}

func (a *App) runDaemonContainerVerb(ctx context.Context, daemon *maidcafe.Client, db *containerTabState, c maidcafe.Container, verb string, force bool) error {
	return a.runDaemonContainerAction(ctx, daemon, c, verb, force, func(label string) {
		a.post(func() { db.busyText.Set(label) })
	})
}

func (a *App) requestContainerUpdateAction(srv model.Server, m *serverMetric, st *serverDetailState, c maidcafe.Container, verb string) {
	if m == nil || m.getDaemon() == nil {
		a.notify(iui.ToneDanger, "Updating a container needs the MaidCafe daemon.")
		return
	}
	if verb == "update" {
		a.openConfirm(
			fmt.Sprintf("Update %s?", c.Name),
			fmt.Sprintf("Pull %s and recreate the container on the newer image.", c.Image),
			"Update container", iui.ToneDanger, func() {
				a.confirmOpen.Set(false)
				a.runContainerUpdate(srv, m, st, c, verb)
			})
		return
	}
	a.runContainerUpdate(srv, m, st, c, verb)
}

func (a *App) runContainerUpdate(srv model.Server, m *serverMetric, st *serverDetailState, c maidcafe.Container, verb string) {
	db := containerStateFor(st)
	if db.busy.Peek() != "" {
		return
	}
	db.busy.Set("container:" + c.ID)
	label := "Pulling " + c.Name + "…"
	if verb == "update" {
		label = "Updating " + c.Name + "…"
	}
	db.busyText.Set(label)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		runErr := a.runDaemonContainerVerb(ctx, m.getDaemon(), db, c, verb, false)
		a.post(func() {
			db.busy.Set("")
			db.busyText.Set("")
			if runErr != nil {
				a.reportContainerFailure(srv, st, fmt.Sprintf("%s %s failed", capitalize(verb), c.Name), runErr, func() {
					a.runContainerUpdate(srv, m, st, c, verb)
				})
				return
			}
			if verb == "pull" {
				a.notify(iui.ToneSuccess, "Pulled "+c.Image)
			} else {
				a.notify(iui.ToneSuccess, "Updated "+c.Name)
			}
			a.loadServerContainers(srv, m, st)
		})
	}()
}

func (a *App) requestContainerUpdateCheck(srv model.Server, m *serverMetric, st *serverDetailState, c maidcafe.Container) {
	if m == nil || m.getDaemon() == nil {
		a.notify(iui.ToneDanger, "Update checks need the MaidCafe daemon.")
		return
	}
	db := containerStateFor(st)
	if db.busy.Peek() != "" {
		return
	}
	db.busy.Set("update:" + c.ID)
	db.busyText.Set("Checking updates for " + c.Name + "…")
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		check, err := m.getDaemon().ContainerUpdateCheck(ctx, c.ID)
		a.post(func() {
			db.busy.Set("")
			db.busyText.Set("")
			if err != nil {
				a.notify(iui.ToneDanger, "Update check failed: "+err.Error())
				return
			}
			if len(check.Containers) > 0 {
				status := check.Containers[0]
				a.mergeContainerUpdateStatus(db, status)
				switch {
				case status.Error != "":
					a.notify(iui.ToneDanger, fmt.Sprintf("Update check for %s: %s", c.Name, status.Error))
				case status.HasUpdate():
					a.notify(iui.ToneWarning, fmt.Sprintf("%s: %s", c.Name, status.Label()))
				default:
					a.notify(iui.ToneSuccess, c.Name+" is up to date")
				}
			}
		})
	}()
}

func (a *App) mergeContainerUpdateStatus(db *containerTabState, status maidcafe.ContainerUpdateStatus) {
	var next maidcafe.ContainerUpdates
	if current := db.updates.Peek(); current != nil {
		next = *current
		next.Containers = append([]maidcafe.ContainerUpdateStatus(nil), current.Containers...)
	}
	replaced := false
	for i := range next.Containers {
		if next.Containers[i].Container == status.Container && next.Containers[i].Name == status.Name {
			next.Containers[i] = status
			replaced = true
			break
		}
	}
	if !replaced {
		next.Containers = append(next.Containers, status)
	}
	db.updates.Set(&next)
}

func composeStackNeedsConfirm(verb string) bool {
	switch verb {
	case "update", "recreate", "stop", "restart":
		return true
	}
	return false
}

func composeStackVerbLabel(verb string) string {
	switch verb {
	case "pull":
		return "Pull images"
	case "up":
		return "Start stack"
	case "stop":
		return "Stop stack"
	case "restart":
		return "Restart stack"
	case "recreate":
		return "Force recreate"
	case "update":
		return "Update stack"
	default:
		return capitalize(verb)
	}
}

func (a *App) requestComposeStackAction(srv model.Server, m *serverMetric, st *serverDetailState, stack maidcafe.ComposeStack, verb string) {
	if !isValidComposeProject(stack.Project) {
		a.notify(iui.ToneDanger, "Invalid compose project name.")
		return
	}
	if m == nil || m.getDaemon() == nil {
		a.notify(iui.ToneDanger, "Compose actions need the MaidCafe daemon.")
		return
	}
	if !composeStackNeedsConfirm(verb) {
		a.runComposeStackAction(srv, m, st, stack, verb)
		return
	}
	title := ""
	body := ""
	label := composeStackVerbLabel(verb)
	tone := iui.ToneNeutral
	switch verb {
	case "update":
		title = fmt.Sprintf("Update %s?", stack.Project)
		body = "Pull every service image and recreate the stack containers in " + stack.Directory + "."
	case "recreate":
		title = fmt.Sprintf("Force recreate %s?", stack.Project)
		body = "Recreate every service container in " + stack.Directory + "."
	case "stop":
		title = fmt.Sprintf("Stop %s?", stack.Project)
		body = "Stop every service container in the stack."
		tone = iui.ToneDanger
	case "restart":
		title = fmt.Sprintf("Restart %s?", stack.Project)
		body = "Restart every service container in the stack."
		tone = iui.ToneDanger
	}
	a.openConfirm(title, body, label, tone, func() {
		a.confirmOpen.Set(false)
		a.runComposeStackAction(srv, m, st, stack, verb)
	})
}

func (a *App) runComposeStackAction(srv model.Server, m *serverMetric, st *serverDetailState, stack maidcafe.ComposeStack, verb string) {
	db := containerStateFor(st)
	if db.busy.Peek() != "" {
		return
	}
	db.busy.Set("stack:" + stack.Project)
	db.busyText.Set(composeStackVerbLabel(verb) + ": " + stack.Project + "…")
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		task, err := m.getDaemon().StartComposeAction(ctx, stack.Project, verb, "")
		if err == nil && task.IsRunning() {
			task, err = m.getDaemon().WaitTask(ctx, task, containerTaskPollInterval, nil, func(stage string) {
				a.post(func() { db.busyText.Set(stack.Project + ": " + stage) })
			})
		}
		if err == nil {
			err = task.Result().Err()
		}
		a.post(func() {
			db.busy.Set("")
			db.busyText.Set("")
			if err != nil {
				a.reportContainerFailure(srv, st, fmt.Sprintf("%s %s failed", composeStackVerbLabel(verb), stack.Project), err, func() {
					a.runComposeStackAction(srv, m, st, stack, verb)
				})
				return
			}
			a.notify(iui.ToneSuccess, fmt.Sprintf("%s %s completed", composeStackVerbLabel(verb), stack.Project))
			a.loadServerContainers(srv, m, st)
		})
	}()
}

func (a *App) requestUnassignComposeStack(srv model.Server, m *serverMetric, st *serverDetailState, stack maidcafe.ComposeStack) {
	if m == nil || m.getDaemon() == nil {
		a.notify(iui.ToneDanger, "Removing a managed stack needs the MaidCafe daemon.")
		return
	}
	a.openConfirm(
		fmt.Sprintf("Unassign %s?", stack.Project),
		fmt.Sprintf("Remove %s from the daemon's stack registry. Containers and files on the host are left untouched.", stack.Project),
		"Unassign stack", iui.ToneDanger, func() {
			a.confirmOpen.Set(false)
			db := containerStateFor(st)
			if db.busy.Peek() != "" {
				return
			}
			db.busy.Set("stack:" + stack.Project)
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
				defer cancel()
				err := m.getDaemon().DeleteComposeStack(ctx, stack.Project)
				a.post(func() {
					db.busy.Set("")
					if err != nil {
						a.notify(iui.ToneDanger, "Unassign failed: "+err.Error())
						return
					}
					a.notify(iui.ToneSuccess, "Unassigned "+stack.Project)
					a.loadServerContainers(srv, m, st)
				})
			}()
		})
}

func (a *App) requestComposeScan(srv model.Server, m *serverMetric, st *serverDetailState) {
	a.openComposeScanDialog(srv, m, st)
}

// requestRuntimeInstall probes the host package manager, confirms the install
// mapping (apt/dnf/yum/...), runs the install and calls onDone to refresh the
// calling tab.
func (a *App) requestRuntimeInstall(srv model.Server, st *serverDetailState, runtime string, busy *ui.Signal[string], busyText *ui.Signal[string], onDone func()) {
	if busy.Peek() != "" {
		return
	}
	busy.Set("install")
	busyText.Set("Detecting package manager…")
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		defer cancel()
		out, err := a.detailRunCommand(ctx, srv, st, packageManagerProbeScript)
		a.post(func() {
			busy.Set("")
			busyText.Set("")
			if err != nil {
				a.notify(iui.ToneDanger, "Package manager probe failed: "+err.Error())
				return
			}
			manager := parsePackageManagerProbe(out)
			if manager == "" {
				a.notify(iui.ToneDanger, "No supported system package manager was found.")
				return
			}
			pkg := containerRuntimeInstallPackage(runtime, manager)
			if _, err := packageManagerInstallCommand(srv.Username, manager, pkg); err != nil {
				a.notify(iui.ToneDanger, err.Error())
				return
			}
			a.openConfirm(
				"Install "+containerRuntimeLabel(runtime)+"?",
				fmt.Sprintf("Use %s to install %s on this server.", packageManagerDisplayName(manager), pkg),
				"Install runtime", iui.ToneNeutral, func() {
					a.confirmOpen.Set(false)
					a.runRuntimeInstall(srv, st, runtime, manager, pkg, busy, busyText, onDone)
				})
		})
	}()
}

func (a *App) runRuntimeInstall(srv model.Server, st *serverDetailState, runtime, manager, pkg string, busy *ui.Signal[string], busyText *ui.Signal[string], onDone func()) {
	if busy.Peek() != "" {
		return
	}
	cmd, err := packageManagerInstallCommand(srv.Username, manager, pkg)
	if err != nil {
		a.notify(iui.ToneDanger, err.Error())
		return
	}
	busy.Set("install")
	busyText.Set("Installing " + pkg + "…")
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		_, runErr := a.detailRunCommand(ctx, srv, st, cmd)
		a.post(func() {
			busy.Set("")
			busyText.Set("")
			if runErr != nil {
				a.notify(iui.ToneDanger, fmt.Sprintf("Installing %s failed: %v", runtime, runErr))
				return
			}
			a.notify(iui.ToneSuccess, "Installed "+runtime)
			if onDone != nil {
				onDone()
			}
		})
	}()
}
