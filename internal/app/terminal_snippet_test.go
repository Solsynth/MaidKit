package app

import (
	"strings"
	"testing"
	"time"

	"maidkit/internal/model"
)

func TestSnippetQuickPickFiltersExcluded(t *testing.T) {
	application, _ := unlockedApp(t)
	if _, err := application.store.CreateSnippet(application.ctx, model.Snippet{
		Name: "Deploy", Script: "echo deploy",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := application.store.CreateSnippet(application.ctx, model.Snippet{
		Name: "Hidden", Script: "echo hidden", ExcludedFromAutocomplete: true,
	}); err != nil {
		t.Fatal(err)
	}
	application.refreshData()
	picked := application.snippetQuickPickSnippets()
	if len(picked) != 1 || picked[0].Name != "Deploy" {
		t.Fatalf("quick pick snippets = %+v", picked)
	}
}

func TestRunSnippetQuotesScriptAndRunsInTerminal(t *testing.T) {
	application, tt := unlockedApp(t)
	defer application.closeAllSessions()
	application.openLocalTerminal()
	tt.Frame()
	sess := application.sessionByID(application.activeSession.Peek())
	waitFor(t, tt, func() bool { return sess != nil && sess.ready.Peek() }, "local shell ready")
	tt.Advance(300 * time.Millisecond)

	// A multi-line script with a quote runs as one eval'd argument, so the
	// second line is not mistaken for stdin to the first.
	application.runSnippetInSession(sess, model.Snippet{
		Name:   "Greet",
		Script: "printf 'SNIP-%s\\n' one\r\necho SNIP-TWO\n",
	})
	waitFor(t, tt, func() bool {
		text := sess.term.Text()
		return strings.Contains(text, "SNIP-one") && strings.Contains(text, "SNIP-TWO")
	}, "snippet output")

	// Blank scripts are ignored.
	before := sess.term.Text()
	application.runSnippetInSession(sess, model.Snippet{Name: "Empty", Script: "  \n\t\n"})
	tt.Advance(100 * time.Millisecond)
	if after := sess.term.Text(); after != before {
		t.Fatalf("blank snippet changed the terminal")
	}
}

func TestDangerousSnippetConfirmsBeforeRunning(t *testing.T) {
	application, tt := unlockedApp(t)
	defer application.closeAllSessions()
	application.openLocalTerminal()
	tt.Frame()
	sess := application.sessionByID(application.activeSession.Peek())
	waitFor(t, tt, func() bool { return sess != nil && sess.ready.Peek() }, "local shell ready")
	tt.Advance(300 * time.Millisecond)

	application.runSnippetInSession(sess, model.Snippet{
		Name: "Wipe", Script: "echo DANGER-MARK", Dangerous: true,
	})
	tt.Frame()
	if !application.confirmOpen.Peek() {
		t.Fatal("dangerous snippet must ask for confirmation")
	}
	if strings.Contains(sess.term.Text(), "DANGER-MARK") {
		t.Fatal("dangerous snippet ran before confirmation")
	}
	if err := tt.Click("Run snippet"); err != nil {
		t.Fatalf("confirm click: %v", err)
	}
	waitFor(t, tt, func() bool {
		return strings.Contains(sess.term.Text(), "DANGER-MARK")
	}, "confirmed snippet output")
}

func TestTerminalSnippetHeaderButtonOpensPicker(t *testing.T) {
	application, tt := unlockedApp(t)
	defer application.closeAllSessions()
	if _, err := application.store.CreateSnippet(application.ctx, model.Snippet{
		Name: "Check disk", Script: "echo CHECK-DISK",
	}); err != nil {
		t.Fatal(err)
	}
	application.refreshData()
	application.openLocalTerminal()
	tt.Frame()
	sess := application.sessionByID(application.activeSession.Peek())
	waitFor(t, tt, func() bool { return sess != nil && sess.ready.Peek() }, "local shell ready")
	tt.Advance(300 * time.Millisecond)
	tt.Frame()

	if err := tt.Click("Run snippet"); err != nil {
		t.Fatalf("click snippet button: %v", err)
	}
	tt.Frame()
	found := false
	for _, item := range tt.Menu() {
		if item == "Check disk" {
			found = true
		}
	}
	if !found {
		t.Fatalf("snippet picker menu = %q", tt.Menu())
	}
	if err := tt.ChooseMenuItem("Check disk"); err != nil {
		t.Fatalf("choose snippet: %v", err)
	}
	waitFor(t, tt, func() bool {
		return strings.Contains(sess.term.Text(), "CHECK-DISK")
	}, "picked snippet output")
	noUntracked(t, tt)
}
