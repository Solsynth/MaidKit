package app

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"maidkit/internal/maidcafe"
	"maidkit/internal/model"

	"src.solsynth.dev/islandui/iuf/blueprints/iui"
	s "src.solsynth.dev/islandui/iuf/style"
	"src.solsynth.dev/islandui/iuf/ui"
)

// tmuxBrowserState drives the tmux background-session browser dialog: one
// server's listing, a busy marker for attach/kill, and a load error.
type tmuxBrowserState struct {
	open       *ui.Signal[bool]
	serverID   *ui.Signal[int64]
	serverName *ui.Signal[string]
	loading    *ui.Signal[bool]
	busy       *ui.Signal[string]
	errText    *ui.Signal[string]
	installed  *ui.Signal[bool]
	loaded     *ui.Signal[bool]
	sessions   *ui.Signal[[]maidcafe.TmuxSession]
}

func newTmuxBrowserState() *tmuxBrowserState {
	return &tmuxBrowserState{
		open:       ui.NewSignal(false),
		serverID:   ui.NewSignal(int64(0)),
		serverName: ui.NewSignal(""),
		loading:    ui.NewSignal(false),
		busy:       ui.NewSignal(""),
		errText:    ui.NewSignal(""),
		installed:  ui.NewSignal(false),
		loaded:     ui.NewSignal(false),
		sessions:   ui.NewSignalFunc[[]maidcafe.TmuxSession](nil, nil),
	}
}

// tmuxBrowsers holds one dialog state per App. The dialog is rendered from
// workspaceWithSidebar, so no App field is needed to host it.
var tmuxBrowsers sync.Map

func (a *App) tmuxBrowser() *tmuxBrowserState {
	if st, ok := tmuxBrowsers.Load(a); ok {
		return st.(*tmuxBrowserState)
	}
	st := newTmuxBrowserState()
	actual, _ := tmuxBrowsers.LoadOrStore(a, st)
	return actual.(*tmuxBrowserState)
}

// openTmuxBrowser shows the tmux sessions a server's host still runs, so a
// terminal that detached can be picked up again. A server already listed
// reloads its sessions.
func (a *App) openTmuxBrowser(server model.Server) {
	st := a.tmuxBrowser()
	st.serverID.Set(server.ID)
	st.serverName.Set(server.Name)
	st.errText.Set("")
	st.sessions.Set(nil)
	st.loaded.Set(false)
	st.installed.Set(false)
	st.open.Set(true)
	a.reloadTmuxBrowser()
}

func (a *App) reloadTmuxBrowser() {
	st := a.tmuxBrowser()
	server, ok := a.serverByID(st.serverID.Peek())
	if !ok {
		st.errText.Set("That server no longer exists.")
		return
	}
	st.loading.Set(true)
	go func() {
		listing := a.listTmuxSessions(server)
		a.post(func() {
			st.sessions.Set(listing.sessions)
			st.installed.Set(listing.tmuxInstalled)
			st.loaded.Set(true)
			st.loading.Set(false)
			if !listing.tmuxInstalled && server.ConnectionType != model.ConnectionSerial {
				st.errText.Set("tmux is not available on this host.")
			}
		})
	}()
}

// tmuxBrowserAttach attaches the chosen session as a terminal tab (or focuses
// it when this client already mounts it) and closes the browser.
func (a *App) tmuxBrowserAttach(name string) {
	st := a.tmuxBrowser()
	server, ok := a.serverByID(st.serverID.Peek())
	if !ok {
		return
	}
	st.busy.Set(name)
	st.open.Set(false)
	st.busy.Set("")
	a.attachTmuxSession(server, name)
}

// tmuxBrowserConfirmKill asks before ending a session, then kills it and
// reloads the listing.
func (a *App) tmuxBrowserConfirmKill(name string) {
	st := a.tmuxBrowser()
	server, ok := a.serverByID(st.serverID.Peek())
	if !ok {
		return
	}
	a.openConfirm(
		"Kill tmux session?",
		fmt.Sprintf("End \"%s\" on %s? Every process running in it stops.", name, server.Name),
		"Kill session", iui.ToneDanger, func() {
			a.confirmOpen.Set(false)
			a.killTmuxBrowserSession(server, name)
		},
	)
}

func (a *App) killTmuxBrowserSession(server model.Server, name string) {
	st := a.tmuxBrowser()
	st.busy.Set(name)
	go func() {
		err := a.killTmuxSessionNamed(server, name)
		a.post(func() {
			st.busy.Set("")
			if err != nil {
				st.errText.Set(err.Error())
				return
			}
			st.errText.Set("")
			a.reloadTmuxBrowser()
		})
	}()
}

// tmuxBrowserDialog renders the session browser. It is mounted from the
// workspace sidebar shell so it works on every page.
func (a *App) tmuxBrowserDialog() {
	p := a.colors
	st := a.tmuxBrowser()
	appDialog(st.open, iui.DialogOptions{
		Title: "tmux sessions", MaxWidth: 520, MaxHeight: 620,
		OnClose: func() {
			if st.busy.Peek() == "" {
				st.open.Set(false)
			}
		},
	}, func() {
		ui.Dynamic(func() {
			if st.loading.Get() {
				row := ui.Row().Style(s.Of(s.Padding(24), s.Gap(10), s.Align(s.Center), s.Justify(s.Center)))
				row.Children(func() {
					a.appSpinner(16)
					ui.Text("Listing tmux sessions…").Style(s.FontSize(13), s.TextColor(p.OnSurfaceVariant))
				})
				return
			}
			sessions := st.sessions.Get()
			if msg := st.errText.Get(); msg != "" && len(sessions) == 0 {
				ui.Column().Style(s.Of(s.Gap(10), s.Padding(8, 4))).Children(func() {
					ui.Text(msg).Style(s.FontSize(13), s.TextColor(p.OnSurfaceVariant), s.LineHeight(1.5))
				})
				return
			}
			if len(sessions) == 0 {
				ui.Text("No tmux sessions are running on this host.").Style(
					s.FontSize(13), s.TextColor(p.OnSurfaceVariant), s.LineHeight(1.5),
				)
				return
			}
			ui.Column().Style(s.Of(s.Width(s.Fill), s.Gap(6))).Children(func() {
				if msg := st.errText.Get(); msg != "" {
					iui.Note(iui.ToneDanger, msg)
				}
				for _, session := range sessions {
					session := session
					busy := st.busy.Get() == session.Name
					row := ui.Row().Style(s.Of(
						s.Width(s.Fill), s.Padding(8, 10), s.Gap(10), s.Align(s.Center),
						s.Radius(iui.RadiusControl), s.Background(p.Container),
					))
					row.Children(func() {
						iui.CodeIcon.Element(16).Style(s.NoShrink(true), s.TextColor(p.OnSurfaceVariant))
						ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
							ui.Text(session.Name).Style(s.Of(
								s.Font(uiFontSans), s.FontSize(13), s.FontWeight(s.Semibold),
								s.TextColor(p.OnSurface), s.NoWrap(true), s.Overflow(s.Clip),
							))
							detail := fmt.Sprintf("%d window", session.Windows)
							if session.Windows != 1 {
								detail += "s"
							}
							if session.Attached > 0 {
								detail += fmt.Sprintf(" · %d attached", session.Attached)
							}
							if session.Created > 0 {
								when := time.Unix(session.Created, 0).Format("2006-01-02 15:04")
								detail += " · " + when
							}
							ui.Text(detail).Style(s.Font(uiFontMono), s.FontSize(11), s.TextColor(p.OnSurfaceVariant))
						})
						if busy {
							a.appSpinner(14)
						} else {
							iui.Button("Attach", iui.ButtonOptions{
								Kind: iui.KindNeutral, Size: iui.SizeXSmall,
								OnClick: func() { a.tmuxBrowserAttach(session.Name) },
							})
							iui.IconButton("Kill tmux session", iui.DeleteIcon, iui.ButtonOptions{
								Kind: iui.KindQuiet, Size: iui.SizeXSmall,
								OnClick: func() { a.tmuxBrowserConfirmKill(session.Name) },
							})
						}
					})
				}
			})
		})
	})
}

// tmuxSessionContextLabel is the status-bar label for a tmux terminal.
func tmuxSessionContextLabel(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return ""
	}
	return "tmux · " + name
}

// tmuxHostUser is exported for tests of the query user parameter.
var _ = context.Background
