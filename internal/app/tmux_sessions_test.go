package app

import (
	"testing"

	"maidkit/internal/maidcafe"
	"maidkit/internal/model"
)

func TestDefaultTmuxSessionName(t *testing.T) {
	cases := []struct {
		server model.Server
		want   string
	}{
		{model.Server{ID: 7, Name: "prod web/db!"}, "maidkit-prod-web-db"},
		{model.Server{ID: 7, Name: "  ###  "}, "maidkit-7"},
		{model.Server{ID: 9, Name: "---build"}, "maidkit-build"},
	}
	for _, tc := range cases {
		if got := defaultTmuxSessionName(tc.server); got != tc.want {
			t.Errorf("defaultTmuxSessionName(%q) = %q, want %q", tc.server.Name, got, tc.want)
		}
	}
	long := model.Server{ID: 3, Name: "abcdefghijklmnopqrstuvwxyz0123456789"}
	if got := defaultTmuxSessionName(long); len(got) > len("maidkit-")+32 {
		t.Errorf("long name not bounded: %q", got)
	}
}

func TestTmuxSessionCandidatesAndNextName(t *testing.T) {
	existing := []maidcafe.TmuxSession{
		{Name: "maidkit-web", Windows: 2, Attached: 1},
		{Name: "build", Windows: 1, Attached: 0},
	}
	candidates := tmuxSessionCandidateNames(existing, []string{"maidkit-old", "build"})
	want := []string{"maidkit-web", "build", "maidkit-old"}
	if len(candidates) != len(want) {
		t.Fatalf("candidates = %v, want %v", candidates, want)
	}
	for i := range want {
		if candidates[i] != want[i] {
			t.Fatalf("candidates = %v, want %v", candidates, want)
		}
	}

	// A detached base is reused as-is; an attached one gets a free suffix.
	if got := nextTmuxSessionName("build", existing, nil); got != "build" {
		t.Errorf("detached base = %q, want build", got)
	}
	if got := nextTmuxSessionName("maidkit-web", existing, nil); got != "maidkit-web-2" {
		t.Errorf("attached base = %q, want maidkit-web-2", got)
	}
	// A detached base marked in use still must not be joined.
	if got := nextTmuxSessionName("build", existing, []string{"build", "build-2"}); got != "build-3" {
		t.Errorf("in-use base = %q, want build-3", got)
	}
	if got := nextTmuxSessionName("fresh", existing, nil); got != "fresh" {
		t.Errorf("unknown base = %q, want fresh", got)
	}
}

func TestAttachTmuxSessionFocusesLiveTab(t *testing.T) {
	application, tt := unlockedApp(t)
	defer application.closeAllSessions()
	srv, err := application.store.CreateServer(application.ctx, model.ServerDraft{
		Name: "prod", Host: "10.0.0.5", Username: "root", ConnectionType: model.ConnectionSSH,
	})
	if err != nil {
		t.Fatal(err)
	}
	application.refreshData()
	tt.Frame()

	sess := newSession("tmux-live", "prod")
	id := srv.ID
	sess.ServerID = &id
	sess.ServerName = srv.Name
	sess.tmuxName = "maidkit-prod"
	application.addSession(sess)
	tt.Frame()
	tabsBefore := len(application.workspaceTabs.Peek())

	if !application.attachTmuxSession(srv, "maidkit-prod") {
		t.Fatal("attach returned false")
	}
	tt.Frame()
	if got := len(application.workspaceTabs.Peek()); got != tabsBefore {
		t.Fatalf("attach on a live session opened another tab: %d -> %d", tabsBefore, got)
	}
	if got := len(application.sessions.Peek()); got != 1 {
		t.Fatalf("attach on a live session opened another session: %d", got)
	}
	if names := application.tmuxOpenSessionNames(srv.ID); len(names) != 1 || names[0] != "maidkit-prod" {
		t.Fatalf("open tmux session names = %v", names)
	}
	tabID, paneID, ok := application.liveTmuxPane(srv.ID, "maidkit-prod")
	if !ok {
		t.Fatal("live tmux pane not found")
	}
	if application.workspaceSelected.Peek() != tabID {
		t.Fatalf("selected tab = %q, want %q", application.workspaceSelected.Peek(), tabID)
	}
	if tab := application.workspaceTabByID(tabID); tab == nil || tab.focusedPaneID() != paneID {
		t.Fatalf("focused pane not restored on %q", tabID)
	}
}
