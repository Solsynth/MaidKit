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

// composeService is one service container of a compose project plus the
// runtime store it lives in.
type composeService struct {
	Env       containerEnvironment
	Container maidcafe.Container
}

type composeDetailState struct {
	srv       model.Server
	m         *serverMetric
	st        *serverDetailState
	stack     maidcafe.ComposeStack
	project   string
	directory string
	runtime   string
	scope     string

	tab      *ui.Signal[string] // services | logs | file
	loading  *ui.Signal[bool]
	loaded   *ui.Signal[bool]
	errMsg   *ui.Signal[string]
	services *ui.Signal[[]composeService]
	busy     *ui.Signal[string]

	logs          *ui.Signal[string]
	logsErr       *ui.Signal[string]
	logsLoading   *ui.Signal[bool]
	logTail       *ui.Signal[string]
	logTimestamps *ui.Signal[bool]
	following     *ui.Signal[bool]
	logCancel     context.CancelFunc
	logGen        int

	file        *ui.Signal[*composeFile]
	fileErr     *ui.Signal[string]
	fileLoading *ui.Signal[bool]

	editor *ui.Signal[*composeEditorState]
}

func composeRuntimeOrDefault(runtime string) string {
	if runtime == "podman" {
		return "podman"
	}
	return "docker"
}

func composeScopeOrDefault(scope string) string {
	if scope == "user" {
		return "user"
	}
	return "root"
}

// openComposeDetail drills the containers tab into one compose project.
func (a *App) openComposeDetail(srv model.Server, m *serverMetric, st *serverDetailState, db *containerTabState, stack maidcafe.ComposeStack, runtime, scope string) {
	runtime = composeRuntimeOrDefault(runtime)
	if runtime == "docker" && len(stack.Containers) > 0 {
		for _, c := range stack.Containers {
			if c.Runtime == "podman" {
				runtime = "podman"
				break
			}
		}
	}
	ds := &composeDetailState{
		srv:           srv,
		m:             m,
		st:            st,
		stack:         stack,
		project:       stack.Project,
		directory:     strings.TrimSpace(stack.Directory),
		runtime:       runtime,
		scope:         composeScopeOrDefault(scope),
		tab:           ui.NewSignal("services"),
		loading:       ui.NewSignal(true),
		loaded:        ui.NewSignal(false),
		errMsg:        ui.NewSignal(""),
		services:      ui.NewSignalFunc[[]composeService](nil, nil),
		busy:          ui.NewSignal(""),
		logs:          ui.NewSignal(""),
		logsErr:       ui.NewSignal(""),
		logsLoading:   ui.NewSignal(false),
		logTail:       ui.NewSignal("300"),
		logTimestamps: ui.NewSignal(false),
		following:     ui.NewSignal(false),
		file:          ui.NewSignal[*composeFile](nil),
		fileErr:       ui.NewSignal(""),
		fileLoading:   ui.NewSignal(false),
		editor:        ui.NewSignal[*composeEditorState](nil),
	}
	db.detail.Set(&containerDetailViewState{Kind: containerDetailKindCompose, Compose: ds})
	a.loadComposeDetail(ds)
	a.loadComposeFile(ds)
}

func (a *App) closeComposeDetail(db *containerTabState, ds *composeDetailState) {
	if ds != nil {
		a.stopComposeLogFollow(ds)
	}
	db.detail.Set(nil)
}

// loadComposeDetail refreshes the project's service containers.
func (a *App) loadComposeDetail(ds *composeDetailState) {
	ds.loading.Set(true)
	ds.errMsg.Set("")
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		var envs []containerEnvironment
		var loadErr error
		if daemon := containerDaemon(ds.m); daemon != nil {
			if snap, err := daemon.Containers(ctx); err == nil && snap.HasRuntimes() {
				envs = containerEnvironmentsFromSnapshot(snap)
			}
		}
		if len(envs) == 0 && containerSSHFallback(ds.srv) {
			sshEnvs, err := a.sshListContainers(ctx, ds.srv, ds.st)
			if err != nil {
				loadErr = err
			} else {
				envs = sshEnvs
			}
		}
		var services []composeService
		for _, env := range envs {
			for _, c := range env.Containers {
				if c.ComposeProject == ds.project {
					services = append(services, composeService{Env: env, Container: c})
				}
			}
		}
		if len(services) == 0 {
			for _, c := range ds.stack.Containers {
				runtime := ds.runtime
				if c.Runtime == "docker" || c.Runtime == "podman" {
					runtime = c.Runtime
				}
				env := containerEnvironment{Runtime: runtime, Scope: ds.scope, Available: true}
				state := c.State
				services = append(services, composeService{
					Env: env,
					Container: maidcafe.Container{
						ID: c.ID, Name: c.Name, Image: c.Image, State: state, Status: state,
						ComposeProject: ds.project,
					},
				})
			}
		}
		a.post(func() {
			ds.loading.Set(false)
			ds.loaded.Set(true)
			if loadErr != nil {
				ds.errMsg.Set(loadErr.Error())
			}
			ds.services.Set(services)
		})
	}()
}

// loadComposeFile reads the project's first conventional compose file over
// SSH (root-owned folders included).
func (a *App) loadComposeFile(ds *composeDetailState) {
	if ds.fileLoading.Peek() {
		return
	}
	ds.fileLoading.Set(true)
	ds.fileErr.Set("")
	if !containerSSHFallback(ds.srv) {
		ds.fileLoading.Set(false)
		ds.fileErr.Set("Reading the compose file needs an SSH connection.")
		return
	}
	cmd, err := composeReadFileCommand(ds.srv.Username, ds.scope, ds.directory)
	if err != nil {
		ds.fileLoading.Set(false)
		ds.fileErr.Set(err.Error())
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		out, rc, runErr := a.detailRunCaptured(ctx, ds.srv, ds.st, cmd)
		a.post(func() {
			ds.fileLoading.Set(false)
			switch {
			case runErr != nil:
				ds.fileErr.Set(runErr.Error())
			case rc == 2:
				ds.file.Set(nil)
				ds.fileErr.Set("")
			case rc != 0:
				ds.fileErr.Set(containerCommandError(out, rc).Error())
			default:
				if parsed, ok := parseComposeFileOutput(out); ok {
					ds.file.Set(&parsed)
					ds.fileErr.Set("")
				} else {
					ds.file.Set(nil)
					ds.fileErr.Set("")
				}
			}
		})
	}()
}

// --- actions ---

func (a *App) requestComposeDetailAction(ds *composeDetailState, verb string) {
	if !isValidComposeProject(ds.project) {
		a.notify(iui.ToneDanger, "Invalid compose project name.")
		return
	}
	if containerDaemon(ds.m) == nil && !containerSSHFallback(ds.srv) {
		a.notify(iui.ToneDanger, "Compose actions need the MaidCafe daemon or an SSH connection.")
		return
	}
	if !composeStackNeedsConfirm(verb) {
		a.runComposeDetailAction(ds, verb)
		return
	}
	title := ""
	body := ""
	label := composeStackVerbLabel(verb)
	tone := iui.ToneNeutral
	where := ds.directory
	if where == "" {
		where = "the project directory"
	}
	switch verb {
	case "update":
		title = fmt.Sprintf("Update %s?", ds.project)
		body = "Pull every service image and recreate the stack containers in " + where + "."
	case "recreate":
		title = fmt.Sprintf("Force recreate %s?", ds.project)
		body = "Recreate every service container in " + where + "."
	case "stop":
		title = fmt.Sprintf("Stop %s?", ds.project)
		body = "Stop every service container in the stack."
		tone = iui.ToneDanger
	case "restart":
		title = fmt.Sprintf("Restart %s?", ds.project)
		body = "Restart every service container in the stack."
		tone = iui.ToneDanger
	}
	a.openConfirm(title, body, label, tone, func() {
		a.confirmOpen.Set(false)
		a.runComposeDetailAction(ds, verb)
	})
}

func (a *App) runComposeDetailAction(ds *composeDetailState, verb string) {
	if ds.busy.Peek() != "" {
		return
	}
	ds.busy.Set("stack:" + verb)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		var runErr error
		if daemon := containerDaemon(ds.m); daemon != nil {
			task, err := daemon.StartComposeAction(ctx, ds.project, verb, ds.directory)
			if err == nil && task.IsRunning() {
				task, err = daemon.WaitTask(ctx, task, containerTaskPollInterval, nil, nil)
			}
			if err == nil {
				err = task.Result().Err()
			}
			runErr = err
		} else if containerSSHFallback(ds.srv) {
			cmd, err := composeStackCommand(ds.srv.Username, ds.runtime, ds.scope, ds.project, ds.directory, verb)
			if err == nil {
				var out string
				var rc int
				out, rc, err = a.detailRunCaptured(ctx, ds.srv, ds.st, cmd)
				if err == nil && rc != 0 {
					err = containerCommandError(out, rc)
				}
			}
			runErr = err
		} else {
			runErr = errors.New("Compose actions need the MaidCafe daemon or an SSH connection.")
		}
		a.post(func() {
			ds.busy.Set("")
			if runErr != nil {
				a.reportContainerFailure(ds.srv, ds.st, composeStackVerbLabel(verb)+" "+ds.project+" failed", runErr, func() {
					a.runComposeDetailAction(ds, verb)
				})
				return
			}
			a.notify(iui.ToneSuccess, fmt.Sprintf("%s %s completed", composeStackVerbLabel(verb), ds.project))
			a.loadComposeDetail(ds)
			a.loadServerContainers(ds.srv, ds.m, ds.st)
		})
	}()
}

// requestComposeServiceAction runs one lifecycle action on a single service
// container of the project.
func (a *App) requestComposeServiceAction(ds *composeDetailState, svc composeService, action string) {
	a.requestContainerActionWithDone(ds.srv, ds.m, ds.st, svc.Env, svc.Container, action, func() {
		a.loadComposeDetail(ds)
		a.loadServerContainers(ds.srv, ds.m, ds.st)
	})
}

// --- merged logs ---

func (a *App) refreshComposeLogs(ds *composeDetailState) {
	if ds.logsLoading.Peek() {
		return
	}
	if !containerSSHFallback(ds.srv) {
		ds.logsErr.Set("Merged compose logs need an SSH connection.")
		return
	}
	tail := containerLogTailLines(ds.logTail.Peek())
	stamps := ds.logTimestamps.Peek()
	cmd, err := composeLogsCommand(ds.srv.Username, ds.runtime, ds.scope, ds.project, ds.directory, tail, stamps)
	if err != nil {
		ds.logsErr.Set(err.Error())
		return
	}
	ds.logsLoading.Set(true)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		out, rc, runErr := a.detailRunCaptured(ctx, ds.srv, ds.st, cmd)
		if runErr == nil && rc != 0 && strings.TrimSpace(out) == "" {
			runErr = containerCommandError(out, rc)
		}
		a.post(func() {
			ds.logsLoading.Set(false)
			if runErr != nil {
				ds.logsErr.Set(runErr.Error())
				return
			}
			ds.logs.Set(out)
			ds.logsErr.Set("")
		})
	}()
}

func (a *App) stopComposeLogFollow(ds *composeDetailState) {
	ds.logGen++
	if ds.logCancel != nil {
		ds.logCancel()
		ds.logCancel = nil
	}
	ds.following.Set(false)
}

func (a *App) toggleComposeLogFollow(ds *composeDetailState) {
	if ds.following.Peek() {
		a.stopComposeLogFollow(ds)
		return
	}
	if !containerSSHFallback(ds.srv) {
		ds.logsErr.Set("Merged compose logs need an SSH connection.")
		return
	}
	tail := containerLogTailLines(ds.logTail.Peek())
	stamps := ds.logTimestamps.Peek()
	cmd, err := composeLogsCommand(ds.srv.Username, ds.runtime, ds.scope, ds.project, ds.directory, tail, stamps)
	if err != nil {
		ds.logsErr.Set(err.Error())
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	ds.logCancel = cancel
	ds.logGen++
	gen := ds.logGen
	ds.following.Set(true)
	go func() {
		for {
			out, rc, runErr := a.detailRunCaptured(ctx, ds.srv, ds.st, cmd)
			if ctx.Err() != nil {
				return
			}
			if runErr == nil && rc != 0 && strings.TrimSpace(out) == "" {
				runErr = containerCommandError(out, rc)
			}
			a.post(func() {
				if gen != ds.logGen {
					return
				}
				if runErr != nil {
					ds.logsErr.Set(runErr.Error())
				} else {
					ds.logs.Set(out)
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

func (a *App) setComposeLogTail(ds *composeDetailState, tail string) {
	ds.logTail.Set(tail)
	if ds.following.Peek() {
		a.stopComposeLogFollow(ds)
		a.toggleComposeLogFollow(ds)
		return
	}
	a.refreshComposeLogs(ds)
}

func (a *App) setComposeLogTimestamps(ds *composeDetailState, value bool) {
	ds.logTimestamps.Set(value)
	if ds.following.Peek() {
		a.stopComposeLogFollow(ds)
		a.toggleComposeLogFollow(ds)
		return
	}
	a.refreshComposeLogs(ds)
}

// --- editor ---

func (a *App) openComposeEditor(ds *composeDetailState) {
	file := composeFile{Name: "compose.yaml"}
	if current := ds.file.Peek(); current != nil {
		file = *current
	}
	ds.editor.Set(newComposeEditorState(file))
}

// saveComposeEditor writes the edited compose file through the scope's
// privileged write path, then reloads the file and containers.
func (a *App) saveComposeEditor(ds *composeDetailState) {
	ed := ds.editor.Peek()
	if ed == nil || ed.saving.Peek() {
		return
	}
	if !containerSSHFallback(ds.srv) {
		ed.errMsg.Set("Saving a compose file needs an SSH connection.")
		return
	}
	content, err := composeEditorContent(ed)
	if err != nil {
		ed.errMsg.Set(err.Error())
		return
	}
	fileName := ed.fileName.Peek()
	cmd, err := composeWriteFileCommand(ds.srv.Username, ds.scope, ds.directory, fileName, content)
	if err != nil {
		ed.errMsg.Set(err.Error())
		return
	}
	ed.saving.Set(true)
	ed.errMsg.Set("")
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		out, rc, runErr := a.detailRunCaptured(ctx, ds.srv, ds.st, cmd)
		if runErr == nil && rc != 0 {
			runErr = containerCommandError(out, rc)
		}
		a.post(func() {
			ed.saving.Set(false)
			if runErr != nil {
				ed.errMsg.Set(runErr.Error())
				a.reportContainerFailure(ds.srv, ds.st, "Saving "+fileName+" failed", runErr, func() {
					a.saveComposeEditor(ds)
				})
				return
			}
			a.notify(iui.ToneSuccess, "Saved "+fileName)
			ed.open.Set(false)
			a.loadComposeFile(ds)
			a.loadComposeDetail(ds)
		})
	}()
}
