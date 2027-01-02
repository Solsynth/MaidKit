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

type imageTabState struct {
	loading  *ui.Signal[bool]
	loaded   *ui.Signal[bool]
	errMsg   *ui.Signal[string]
	source   *ui.Signal[string]
	busy     *ui.Signal[string]
	busyText *ui.Signal[string]
	envs     *ui.Signal[[]maidcafe.ImageRuntimeListing]
	updates  *ui.Signal[*maidcafe.ContainerUpdates]

	// Prune options sheet.
	pruneOpen  *ui.Signal[bool]
	pruneEnv   *ui.Signal[*maidcafe.ImageRuntimeListing]
	pruneAll   *ui.Signal[bool]
	pruneForce *ui.Signal[bool]

	// Per-image action sheet.
	actionOpen  *ui.Signal[bool]
	actionEnv   *ui.Signal[*maidcafe.ImageRuntimeListing]
	actionImage *ui.Signal[*maidcafe.Image]
}

func imageStateFor(st *serverDetailState) *imageTabState {
	return st.extraFor("images", func() any {
		return &imageTabState{
			loading:     ui.NewSignal(false),
			loaded:      ui.NewSignal(false),
			errMsg:      ui.NewSignal(""),
			source:      ui.NewSignal(""),
			busy:        ui.NewSignal(""),
			busyText:    ui.NewSignal(""),
			envs:        ui.NewSignalFunc[[]maidcafe.ImageRuntimeListing](nil, nil),
			updates:     ui.NewSignal[*maidcafe.ContainerUpdates](nil),
			pruneOpen:   ui.NewSignal(false),
			pruneEnv:    ui.NewSignal[*maidcafe.ImageRuntimeListing](nil),
			pruneAll:    ui.NewSignal(false),
			pruneForce:  ui.NewSignal(true),
			actionOpen:  ui.NewSignal(false),
			actionEnv:   ui.NewSignal[*maidcafe.ImageRuntimeListing](nil),
			actionImage: ui.NewSignal[*maidcafe.Image](nil),
		}
	}).(*imageTabState)
}

// loadServerImages lists container images from the daemon first and falls back
// to the Docker/Podman CLI over SSH.
func (a *App) loadServerImages(srv model.Server, m *serverMetric, st *serverDetailState) {
	db := imageStateFor(st)
	if db.loading.Peek() {
		return
	}
	db.loading.Set(true)
	db.errMsg.Set("")
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		var envs []maidcafe.ImageRuntimeListing
		var source string
		var runErr error
		var updates *maidcafe.ContainerUpdates
		if m != nil {
			if daemon := m.getDaemon(); daemon != nil {
				if snap, err := daemon.Images(ctx); err == nil && snap.HasRuntimes() {
					envs = snap.Runtimes
					source = "MaidCafe"
					if u, err := daemon.ContainerUpdates(ctx); err == nil {
						updates = &u
					}
				}
			}
		}
		if source == "" {
			sshEnvs, err := a.sshListImages(ctx, srv, st)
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
			db.updates.Set(updates)
		})
	}()
}

func (a *App) sshListImages(ctx context.Context, srv model.Server, st *serverDetailState) ([]maidcafe.ImageRuntimeListing, error) {
	var envs []maidcafe.ImageRuntimeListing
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
			store := "own"
			if scope == "root" {
				store = "root"
			}
			env := maidcafe.ImageRuntimeListing{Runtime: runtime, Available: true, Store: store}
			cmd := containerScopedCommand(srv.Username, scope, containerImagesScript(runtime))
			imagesOut, err := a.detailRunCommand(ctx, srv, st, cmd)
			if err != nil {
				env.Available = false
				env.Error = err.Error()
				envs = append(envs, env)
				continue
			}
			images := parseImageLines(imagesOut)
			usedOut, usedErr := a.detailRunCommand(ctx, srv, st, containerScopedCommand(srv.Username, scope, containerUsedImagesScript(runtime)))
			used := usedImageMarkers{IDs: map[string]bool{}, Refs: map[string]bool{}}
			if usedErr == nil {
				used = parseUsedImageMarkers(usedOut)
			}
			for i := range images {
				images[i].Unused = !imageIsInUse(images[i], used)
			}
			env.Images = images
			envs = append(envs, env)
		}
	}
	if len(envs) == 0 && firstErr != nil {
		return nil, firstErr
	}
	return deduplicateImageEnvironments(envs), nil
}

func imageActionKey(env maidcafe.ImageRuntimeListing, image maidcafe.Image) string {
	return "image:" + env.Runtime + ":" + containerScopeForStore(env.Store) + ":" + image.ID
}

func (a *App) requestImageRemove(srv model.Server, m *serverMetric, st *serverDetailState, env maidcafe.ImageRuntimeListing, image maidcafe.Image) {
	db := imageStateFor(st)
	if !isValidImageID(image.ID) {
		a.notify(iui.ToneDanger, "Invalid image ID.")
		return
	}
	reference := image.Reference()
	scope := containerScopeForStore(env.Store)
	cmd, err := imageRemoveCommand(srv.Username, env.Runtime, scope, image.ID)
	if err != nil {
		a.notify(iui.ToneDanger, err.Error())
		return
	}
	a.openConfirm(
		fmt.Sprintf("Remove %s?", reference),
		fmt.Sprintf("Run %s rmi in the %s %s environment.", env.Runtime, env.Runtime, scope),
		"Remove image", iui.ToneDanger, func() {
			a.confirmOpen.Set(false)
			if db.busy.Peek() != "" {
				return
			}
			db.busy.Set(imageActionKey(env, image))
			db.busyText.Set("Removing " + reference + "…")
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
				defer cancel()
				_, runErr := a.detailRunCommand(ctx, srv, st, cmd)
				a.post(func() {
					db.busy.Set("")
					db.busyText.Set("")
					if runErr != nil {
						a.reportContainerFailure(srv, st, "Removing "+reference+" failed", runErr, func() {
							a.requestImageRemove(srv, m, st, env, image)
						})
						return
					}
					a.notify(iui.ToneSuccess, "Removed image "+reference)
					a.loadServerImages(srv, m, st)
				})
			}()
		})
}

// requestImagePrune opens the prune options sheet for an environment,
// defaulting to removing all unused images when tagged unused ones exist.
func (a *App) requestImagePrune(srv model.Server, m *serverMetric, st *serverDetailState, env maidcafe.ImageRuntimeListing) {
	db := imageStateFor(st)
	if db.busy.Peek() != "" {
		return
	}
	_, unusedTagged := imagePruneCounts(env)
	envCopy := env
	db.pruneEnv.Set(&envCopy)
	db.pruneAll.Set(unusedTagged > 0)
	db.pruneForce.Set(true)
	db.pruneOpen.Set(true)
}

// submitImagePrune runs the prune configured in the open sheet.
func (a *App) submitImagePrune(srv model.Server, m *serverMetric, st *serverDetailState) {
	db := imageStateFor(st)
	env := db.pruneEnv.Peek()
	if env == nil {
		return
	}
	force := db.pruneForce.Peek()
	allUnused := db.pruneAll.Peek()
	db.pruneOpen.Set(false)
	a.runImagePrune(srv, m, st, *env, force, allUnused)
}

func (a *App) runImagePrune(srv model.Server, m *serverMetric, st *serverDetailState, env maidcafe.ImageRuntimeListing, force, allUnused bool) {
	db := imageStateFor(st)
	scope := containerScopeForStore(env.Store)
	cmd, err := imagePruneCommand(srv.Username, env.Runtime, scope, force, allUnused)
	if err != nil {
		a.notify(iui.ToneDanger, err.Error())
		return
	}
	if db.busy.Peek() != "" {
		return
	}
	pruneKey := "prune:" + env.Runtime + ":" + scope
	db.busy.Set(pruneKey)
	db.busyText.Set("Pruning " + containerRuntimeLabel(env.Runtime) + " images…")
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		_, runErr := a.detailRunCommand(ctx, srv, st, cmd)
		a.post(func() {
			db.busy.Set("")
			db.busyText.Set("")
			if runErr != nil {
				a.reportContainerFailure(srv, st, "Image prune failed", runErr, func() {
					a.runImagePrune(srv, m, st, env, force, allUnused)
				})
				return
			}
			if allUnused {
				a.notify(iui.ToneSuccess, "Pruned unused "+env.Runtime+" images")
			} else {
				a.notify(iui.ToneSuccess, "Pruned dangling "+env.Runtime+" images")
			}
			a.loadServerImages(srv, m, st)
		})
	}()
}

// openImageActionSheet opens the per-image action sheet.
func (a *App) openImageActionSheet(st *serverDetailState, env maidcafe.ImageRuntimeListing, image maidcafe.Image) {
	db := imageStateFor(st)
	envCopy := env
	imageCopy := image
	db.actionEnv.Set(&envCopy)
	db.actionImage.Set(&imageCopy)
	db.actionOpen.Set(true)
}
