package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"maidkit/internal/maidcafe"
	"maidkit/internal/model"

	"src.solsynth.dev/islandui/iuf/blueprints/iui"
	"src.solsynth.dev/islandui/iuf/ui"
)

// containerLogPollInterval is how often a followed log view re-reads the tail.
// Tests shorten it.
var containerLogPollInterval = 2 * time.Second

const (
	containerDetailKindContainer = "container"
	containerDetailKindCompose   = "compose"
)

// containerDetailViewState is what the containers tab is drilled into: the
// list (nil), one container, or one compose project.
type containerDetailViewState struct {
	Kind      string
	Container *containerDetailState
	Compose   *composeDetailState
}

type containerDetailState struct {
	srv       model.Server
	m         *serverMetric
	st        *serverDetailState
	env       containerEnvironment
	container maidcafe.Container

	// parentCompose is set when the detail was opened from a compose project,
	// so Back returns there instead of the list.
	parentCompose *composeDetailState

	loading    *ui.Signal[bool]
	tab        *ui.Signal[string] // logs | rerun | details
	inspect    *ui.Signal[*maidcafe.ContainerInspect]
	inspectErr *ui.Signal[string]
	stats      *ui.Signal[*maidcafe.ContainerStats]
	statsErr   *ui.Signal[string]
	update     *ui.Signal[*maidcafe.ContainerUpdateStatus]
	busy       *ui.Signal[string]

	logs          *ui.Signal[string]
	logsErr       *ui.Signal[string]
	logsLoading   *ui.Signal[bool]
	logTail       *ui.Signal[string] // "100" | "300" | "1000"
	logTimestamps *ui.Signal[bool]
	following     *ui.Signal[bool]
	logCancel     context.CancelFunc
	logGen        int

	execOpen        *ui.Signal[bool]
	execAttach      *ui.Signal[bool]
	execCommand     *ui.Signal[string]
	execInteractive *ui.Signal[bool]
}

func newContainerDetailState(srv model.Server, m *serverMetric, st *serverDetailState, env containerEnvironment, c maidcafe.Container) *containerDetailState {
	return &containerDetailState{
		srv:             srv,
		m:               m,
		st:              st,
		env:             env,
		container:       c,
		loading:         ui.NewSignal(true),
		tab:             ui.NewSignal("logs"),
		inspect:         ui.NewSignal[*maidcafe.ContainerInspect](nil),
		inspectErr:      ui.NewSignal(""),
		stats:           ui.NewSignal[*maidcafe.ContainerStats](nil),
		statsErr:        ui.NewSignal(""),
		update:          ui.NewSignal[*maidcafe.ContainerUpdateStatus](nil),
		busy:            ui.NewSignal(""),
		logs:            ui.NewSignal(""),
		logsErr:         ui.NewSignal(""),
		logsLoading:     ui.NewSignal(false),
		logTail:         ui.NewSignal("300"),
		logTimestamps:   ui.NewSignal(false),
		following:       ui.NewSignal(false),
		execOpen:        ui.NewSignal(false),
		execAttach:      ui.NewSignal(false),
		execCommand:     ui.NewSignal("bash"),
		execInteractive: ui.NewSignal(true),
	}
}

func containerDaemon(m *serverMetric) *maidcafe.Client {
	if m == nil {
		return nil
	}
	return m.getDaemon()
}

func containerLogTailLines(raw string) int {
	switch strings.TrimSpace(raw) {
	case "100":
		return 100
	case "1000":
		return 1000
	default:
		return 300
	}
}

func containerCommandError(output string, rc int) error {
	if trimmed := strings.TrimSpace(output); trimmed != "" {
		return errors.New(trimmed)
	}
	return fmt.Errorf("The command exited with code %d.", rc)
}

// openContainerDetail drills the containers tab into one container.
func (a *App) openContainerDetail(srv model.Server, m *serverMetric, st *serverDetailState, db *containerTabState, env containerEnvironment, c maidcafe.Container) {
	ds := newContainerDetailState(srv, m, st, env, c)
	db.detail.Set(&containerDetailViewState{Kind: containerDetailKindContainer, Container: ds})
	a.loadContainerDetail(ds)
}

// closeContainerDetail returns the containers tab to the list.
func (a *App) closeContainerDetail(db *containerTabState, ds *containerDetailState) {
	if ds != nil {
		a.stopContainerLogFollow(ds)
		if ds.parentCompose != nil {
			db.detail.Set(&containerDetailViewState{Kind: containerDetailKindCompose, Compose: ds.parentCompose})
			a.loadComposeDetail(ds.parentCompose)
			return
		}
	}
	db.detail.Set(nil)
}

// loadContainerDetail reads inspect, stats, logs and the update status for the
// drilled-in container. Reads prefer the daemon and fall back to SSH.
func (a *App) loadContainerDetail(ds *containerDetailState) {
	ds.loading.Set(true)
	ds.inspectErr.Set("")
	ds.statsErr.Set("")
	tail := containerLogTailLines(ds.logTail.Peek())
	stamps := ds.logTimestamps.Peek()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		in, inspectErr := a.fetchContainerInspect(ctx, ds)
		var stats *maidcafe.ContainerStats
		var statsErr error
		if inspectErr == nil && in.IsRunning() {
			stats, statsErr = a.fetchContainerStats(ctx, ds)
		}
		text, logsErr := a.fetchContainerLogs(ctx, ds, tail, stamps)
		update := a.fetchContainerUpdateStatus(ctx, ds, false)
		a.post(func() {
			ds.loading.Set(false)
			if inspectErr != nil {
				ds.inspectErr.Set(inspectErr.Error())
			} else {
				copied := in
				ds.inspect.Set(&copied)
			}
			ds.stats.Set(stats)
			if statsErr != nil {
				ds.statsErr.Set(statsErr.Error())
			} else {
				ds.statsErr.Set("")
			}
			if logsErr != nil {
				ds.logsErr.Set(logsErr.Error())
			} else {
				ds.logs.Set(text)
				ds.logsErr.Set("")
			}
			ds.update.Set(update)
		})
	}()
}

func (a *App) fetchContainerInspect(ctx context.Context, ds *containerDetailState) (maidcafe.ContainerInspect, error) {
	if daemon := containerDaemon(ds.m); daemon != nil {
		in, err := daemon.ContainerInspect(ctx, ds.container.ID)
		if err == nil {
			return in, nil
		}
		if !containerSSHFallback(ds.srv) {
			return maidcafe.ContainerInspect{}, err
		}
	}
	if !containerSSHFallback(ds.srv) {
		return maidcafe.ContainerInspect{}, errors.New("Inspecting this container needs the MaidCafe daemon or an SSH connection.")
	}
	cmd, err := containerInspectCommand(ds.srv.Username, ds.env.Runtime, ds.env.Scope, ds.container.ID)
	if err != nil {
		return maidcafe.ContainerInspect{}, err
	}
	out, rc, err := a.detailRunCaptured(ctx, ds.srv, ds.st, cmd)
	if err != nil {
		return maidcafe.ContainerInspect{}, err
	}
	if rc != 0 {
		return maidcafe.ContainerInspect{}, containerCommandError(out, rc)
	}
	trimmed := strings.TrimSpace(out)
	if trimmed == "" {
		return maidcafe.ContainerInspect{}, errors.New("Inspect returned no data for " + ds.container.ID + ".")
	}
	return maidcafe.ParseContainerInspectJSON([]byte(trimmed))
}

func (a *App) fetchContainerStats(ctx context.Context, ds *containerDetailState) (*maidcafe.ContainerStats, error) {
	if daemon := containerDaemon(ds.m); daemon != nil {
		stats, err := daemon.ContainerStats(ctx, ds.container.ID)
		if err == nil {
			return &stats, nil
		}
		if !containerSSHFallback(ds.srv) {
			return nil, err
		}
	}
	if !containerSSHFallback(ds.srv) {
		return nil, errors.New("Reading container stats needs the MaidCafe daemon or an SSH connection.")
	}
	cmd, err := containerStatsCommand(ds.srv.Username, ds.env.Runtime, ds.env.Scope, []string{ds.container.ID})
	if err != nil {
		return nil, err
	}
	out, rc, err := a.detailRunCaptured(ctx, ds.srv, ds.st, cmd)
	if err != nil {
		return nil, err
	}
	if rc != 0 {
		lower := strings.ToLower(out)
		if strings.Contains(lower, "no such container") || strings.Contains(lower, "no containers") ||
			strings.Contains(lower, "you must provide at least one") || strings.TrimSpace(out) == "" {
			return nil, nil
		}
		return nil, containerCommandError(out, rc)
	}
	samples := parseContainerStatsLines(out)
	for i := range samples {
		id := samples[i].ID
		if id == ds.container.ID || strings.HasPrefix(id, ds.container.ID) || strings.HasPrefix(ds.container.ID, id) {
			return &samples[i], nil
		}
	}
	if len(samples) == 1 {
		return &samples[0], nil
	}
	return nil, nil
}

func (a *App) fetchContainerLogs(ctx context.Context, ds *containerDetailState, tail int, timestamps bool) (string, error) {
	if daemon := containerDaemon(ds.m); daemon != nil {
		logs, err := daemon.ContainerLogs(ctx, ds.container.ID, "captured", tail)
		if err == nil && len(logs.Lines) == 0 {
			logs, err = daemon.ContainerLogs(ctx, ds.container.ID, "runtime", tail)
		}
		if err == nil {
			return renderContainerLogLines(logs.Lines, timestamps), nil
		}
		if !containerSSHFallback(ds.srv) {
			return "", err
		}
	}
	if !containerSSHFallback(ds.srv) {
		return "", errors.New("Reading container logs needs the MaidCafe daemon or an SSH connection.")
	}
	cmd, err := containerLogsCommand(ds.srv.Username, ds.env.Runtime, ds.env.Scope, ds.container.ID, tail, timestamps)
	if err != nil {
		return "", err
	}
	out, rc, err := a.detailRunCaptured(ctx, ds.srv, ds.st, cmd)
	if err != nil {
		return "", err
	}
	if rc != 0 && strings.TrimSpace(out) == "" {
		return "", containerCommandError(out, rc)
	}
	return out, nil
}

func (a *App) fetchContainerUpdateStatus(ctx context.Context, ds *containerDetailState, check bool) *maidcafe.ContainerUpdateStatus {
	daemon := containerDaemon(ds.m)
	if daemon == nil {
		return nil
	}
	var updates maidcafe.ContainerUpdates
	var err error
	if check {
		updates, err = daemon.ContainerUpdateCheck(ctx, ds.container.ID)
	} else {
		updates, err = daemon.ContainerUpdates(ctx)
	}
	if err != nil {
		return nil
	}
	return updates.ForContainer(ds.container.ID, ds.container.Name)
}

// refreshContainerLogs reloads the log tail once.
func (a *App) refreshContainerLogs(ds *containerDetailState) {
	if ds.logsLoading.Peek() {
		return
	}
	tail := containerLogTailLines(ds.logTail.Peek())
	stamps := ds.logTimestamps.Peek()
	ds.logsLoading.Set(true)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		text, err := a.fetchContainerLogs(ctx, ds, tail, stamps)
		a.post(func() {
			ds.logsLoading.Set(false)
			if err != nil {
				ds.logsErr.Set(err.Error())
				return
			}
			ds.logs.Set(text)
			ds.logsErr.Set("")
		})
	}()
}

func (a *App) stopContainerLogFollow(ds *containerDetailState) {
	ds.logGen++
	if ds.logCancel != nil {
		ds.logCancel()
		ds.logCancel = nil
	}
	ds.following.Set(false)
}

// toggleContainerLogFollow starts or stops polling the log tail.
func (a *App) toggleContainerLogFollow(ds *containerDetailState) {
	if ds.following.Peek() {
		a.stopContainerLogFollow(ds)
		return
	}
	tail := containerLogTailLines(ds.logTail.Peek())
	stamps := ds.logTimestamps.Peek()
	ctx, cancel := context.WithCancel(context.Background())
	ds.logCancel = cancel
	ds.logGen++
	gen := ds.logGen
	ds.following.Set(true)
	go func() {
		for {
			text, err := a.fetchContainerLogs(ctx, ds, tail, stamps)
			if ctx.Err() != nil {
				return
			}
			a.post(func() {
				if gen != ds.logGen {
					return
				}
				if err != nil {
					ds.logsErr.Set(err.Error())
				} else {
					ds.logs.Set(text)
					ds.logsErr.Set("")
				}
			})
			select {
			case <-ctx.Done():
				return
			case <-time.After(containerLogPollInterval):
			}
		}
	}()
}

// setContainerLogTail changes the tail window and reloads (restarting a live
// follow so it picks up the new window).
func (a *App) setContainerLogTail(ds *containerDetailState, tail string) {
	ds.logTail.Set(tail)
	if ds.following.Peek() {
		a.stopContainerLogFollow(ds)
		a.toggleContainerLogFollow(ds)
		return
	}
	a.refreshContainerLogs(ds)
}

func (a *App) setContainerLogTimestamps(ds *containerDetailState, value bool) {
	ds.logTimestamps.Set(value)
	if ds.following.Peek() {
		a.stopContainerLogFollow(ds)
		a.toggleContainerLogFollow(ds)
		return
	}
	a.refreshContainerLogs(ds)
}

// --- actions ---

func (a *App) containerDetailRunning(ds *containerDetailState) bool {
	if in := ds.inspect.Peek(); in != nil {
		return in.IsRunning()
	}
	return isContainerRunning(ds.container.State)
}

func (a *App) requestContainerDetailAction(ds *containerDetailState, action string) {
	if !isValidContainerID(ds.container.ID) {
		a.notify(iui.ToneDanger, "Invalid container ID.")
		return
	}
	if !containerNeedsConfirm(action) {
		a.runContainerDetailAction(ds, action)
		return
	}
	running := a.containerDetailRunning(ds)
	forceRemove := action == "remove" && running
	verb := containerActionLabel(action)
	title := fmt.Sprintf("%s %s?", verb, ds.container.Name)
	if action == "remove" && forceRemove {
		title = fmt.Sprintf("Force delete %s?", ds.container.Name)
	}
	body := fmt.Sprintf("%s container %s (%s).", verb, ds.container.Name, ds.container.Image)
	label := verb + " container"
	tone := iui.ToneNeutral
	if action == "kill" || action == "remove" {
		tone = iui.ToneDanger
	}
	if action == "remove" && forceRemove {
		body = fmt.Sprintf("Container %s is %s. Force delete removes it with SIGKILL.", ds.container.Name, ds.container.State)
	}
	a.openConfirm(title, body, label, tone, func() {
		a.confirmOpen.Set(false)
		a.runContainerDetailAction(ds, action)
	})
}

func (a *App) runContainerDetailAction(ds *containerDetailState, action string) {
	if ds.busy.Peek() != "" {
		return
	}
	forceRemove := action == "remove" && a.containerDetailRunning(ds)
	ds.busy.Set(action)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
		defer cancel()
		var runErr error
		if daemon := containerDaemon(ds.m); daemon != nil {
			runErr = a.runDaemonContainerAction(ctx, daemon, ds.container, action, forceRemove, nil)
		} else if containerSSHFallback(ds.srv) {
			cmd, err := containerActionCommand(ds.srv.Username, ds.env.Runtime, ds.env.Scope, ds.container.ID, action, forceRemove)
			if err != nil {
				runErr = err
			} else {
				_, runErr = a.detailRunCommand(ctx, ds.srv, ds.st, cmd)
			}
		} else {
			runErr = errors.New("Running a container action needs the MaidCafe daemon or an SSH connection.")
		}
		a.post(func() {
			ds.busy.Set("")
			if runErr != nil {
				a.reportContainerFailure(ds.srv, ds.st, containerActionLabel(action)+" "+ds.container.Name+" failed", runErr, func() {
					a.runContainerDetailAction(ds, action)
				})
				return
			}
			a.notify(iui.ToneSuccess, fmt.Sprintf("Container %s %s", ds.container.Name, containerActionPastLabel(action)))
			if action == "remove" {
				a.closeContainerDetail(containerStateFor(ds.st), ds)
				a.loadServerContainers(ds.srv, ds.m, ds.st)
				return
			}
			a.loadContainerDetail(ds)
			a.loadServerContainers(ds.srv, ds.m, ds.st)
		})
	}()
}

// runDaemonContainerAction starts one daemon container verb and follows its
// task to completion.
func (a *App) runDaemonContainerAction(ctx context.Context, daemon *maidcafe.Client, c maidcafe.Container, verb string, force bool, onStage func(string)) error {
	task, err := daemon.StartContainerAction(ctx, c.ID, verb, force)
	if err != nil {
		return err
	}
	if !task.IsRunning() {
		return task.Result().Err()
	}
	finished, err := daemon.WaitTask(ctx, task, containerTaskPollInterval, nil, onStage)
	if err != nil {
		return err
	}
	return finished.Result().Err()
}

func (a *App) checkContainerDetailUpdate(ds *containerDetailState) {
	daemon := containerDaemon(ds.m)
	if daemon == nil {
		a.notify(iui.ToneDanger, "Update checks need the MaidCafe daemon.")
		return
	}
	if ds.busy.Peek() != "" {
		return
	}
	ds.busy.Set("update-check")
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		check, err := daemon.ContainerUpdateCheck(ctx, ds.container.ID)
		a.post(func() {
			ds.busy.Set("")
			if err != nil {
				a.notify(iui.ToneDanger, "Update check failed: "+err.Error())
				return
			}
			if len(check.Containers) == 0 {
				return
			}
			status := check.Containers[0]
			ds.update.Set(&status)
			a.mergeContainerUpdateStatus(containerStateFor(ds.st), status)
			switch {
			case status.Error != "":
				a.notify(iui.ToneDanger, fmt.Sprintf("Update check for %s: %s", ds.container.Name, status.Error))
			case status.HasUpdate():
				a.notify(iui.ToneWarning, fmt.Sprintf("%s: %s", ds.container.Name, status.Label()))
			default:
				a.notify(iui.ToneSuccess, ds.container.Name+" is up to date")
			}
		})
	}()
}

func (a *App) requestContainerDetailUpdate(ds *containerDetailState, verb string) {
	daemon := containerDaemon(ds.m)
	if daemon == nil {
		a.notify(iui.ToneDanger, "Updating a container needs the MaidCafe daemon.")
		return
	}
	if verb == "update" {
		a.openConfirm(
			fmt.Sprintf("Update %s?", ds.container.Name),
			fmt.Sprintf("Pull %s and recreate the container on the newer image.", ds.container.Image),
			"Update container", iui.ToneDanger, func() {
				a.confirmOpen.Set(false)
				a.runContainerDetailUpdate(ds, verb)
			})
		return
	}
	a.runContainerDetailUpdate(ds, verb)
}

func (a *App) runContainerDetailUpdate(ds *containerDetailState, verb string) {
	if ds.busy.Peek() != "" {
		return
	}
	ds.busy.Set(verb)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		runErr := a.runDaemonContainerAction(ctx, containerDaemon(ds.m), ds.container, verb, false, nil)
		a.post(func() {
			ds.busy.Set("")
			if runErr != nil {
				a.reportContainerFailure(ds.srv, ds.st, capitalize(verb)+" "+ds.container.Name+" failed", runErr, func() {
					a.runContainerDetailUpdate(ds, verb)
				})
				return
			}
			if verb == "pull" {
				a.notify(iui.ToneSuccess, "Pulled "+ds.container.Image)
			} else {
				a.notify(iui.ToneSuccess, "Updated "+ds.container.Name)
			}
			a.loadContainerDetail(ds)
			a.loadServerContainers(ds.srv, ds.m, ds.st)
		})
	}()
}

// requestContainerDetailRecreate rebuilds the container from its inspect data:
// stop, force remove, then `run -d` with the reconstructed arguments.
func (a *App) requestContainerDetailRecreate(ds *containerDetailState) {
	in := ds.inspect.Peek()
	if in == nil {
		a.notify(iui.ToneDanger, "Inspect the container before recreating it.")
		return
	}
	if !containerSSHFallback(ds.srv) {
		a.notify(iui.ToneDanger, "Recreating a container needs an SSH connection.")
		return
	}
	name := strings.TrimPrefix(in.Name, "/")
	if name == "" {
		name = ds.container.Name
	}
	command := in.RerunCommand(ds.env.Runtime)
	a.openConfirm(
		fmt.Sprintf("Recreate %s?", name),
		fmt.Sprintf("Stop and remove %s, then start it again from:\n%s", name, command),
		"Recreate container", iui.ToneDanger, func() {
			a.confirmOpen.Set(false)
			a.runContainerDetailRecreate(ds)
		})
}

func (a *App) runContainerDetailRecreate(ds *containerDetailState) {
	in := ds.inspect.Peek()
	if in == nil || ds.busy.Peek() != "" {
		return
	}
	if !containerSSHFallback(ds.srv) {
		a.notify(iui.ToneDanger, "Recreating a container needs an SSH connection.")
		return
	}
	ds.busy.Set("recreate")
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		cmd, err := containerRecreateCommand(ds.srv.Username, ds.env.Scope, ds.env.Runtime, *in)
		var out string
		var rc int
		if err == nil {
			out, rc, err = a.detailRunCaptured(ctx, ds.srv, ds.st, cmd)
			if err == nil && rc != 0 {
				err = containerCommandError(out, rc)
			}
		}
		a.post(func() {
			ds.busy.Set("")
			if err != nil {
				a.reportContainerFailure(ds.srv, ds.st, "Recreating "+ds.container.Name+" failed", err, func() {
					a.runContainerDetailRecreate(ds)
				})
				return
			}
			name := strings.TrimPrefix(in.Name, "/")
			if name == "" {
				name = ds.container.Name
			}
			a.notify(iui.ToneSuccess, "Recreated "+name)
			a.closeContainerDetail(containerStateFor(ds.st), ds)
			a.loadServerContainers(ds.srv, ds.m, ds.st)
		})
	}()
}

// --- exec / attach ---

func (a *App) openContainerExecDialog(ds *containerDetailState, attach bool) {
	ds.execAttach.Set(attach)
	if !attach && strings.TrimSpace(ds.execCommand.Peek()) == "" {
		ds.execCommand.Set("bash")
	}
	ds.execInteractive.Set(true)
	ds.execOpen.Set(true)
}

func (a *App) submitContainerExecDialog(ds *containerDetailState) {
	attach := ds.execAttach.Peek()
	command := strings.TrimSpace(ds.execCommand.Peek())
	interactive := ds.execInteractive.Peek()
	if !attach && command == "" {
		return
	}
	if attach || interactive {
		if !containerSSHFallback(ds.srv) {
			a.notify(iui.ToneDanger, "A terminal session needs an SSH connection.")
			return
		}
		script, err := containerTerminalCommand(ds.env.Scope, ds.env.Runtime, ds.container.ID, command, attach)
		if err != nil {
			a.notify(iui.ToneDanger, err.Error())
			return
		}
		title := ds.container.Name + " exec"
		if attach {
			title = ds.container.Name + " attach"
		}
		ds.execOpen.Set(false)
		a.openServerCommandTerminal(ds.srv, title, script)
		return
	}
	if !containerSSHFallback(ds.srv) {
		a.notify(iui.ToneDanger, "Running a container command needs an SSH connection.")
		return
	}
	cmd, err := containerExecRunCommand(ds.srv.Username, ds.env.Runtime, ds.env.Scope, ds.container.ID, command)
	if err != nil {
		a.notify(iui.ToneDanger, err.Error())
		return
	}
	if ds.busy.Peek() != "" {
		return
	}
	ds.execOpen.Set(false)
	ds.busy.Set("exec")
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		out, rc, runErr := a.detailRunCaptured(ctx, ds.srv, ds.st, cmd)
		a.post(func() {
			ds.busy.Set("")
			if runErr == nil && rc != 0 {
				runErr = containerCommandError(out, rc)
			}
			if runErr != nil {
				a.reportContainerFailure(ds.srv, ds.st, "Exec failed", runErr, func() {
					ds.execOpen.Set(true)
				})
				return
			}
			if strings.TrimSpace(out) != "" {
				ds.logs.Set(out)
			}
			a.notify(iui.ToneSuccess, "Ran "+command)
		})
	}()
}
