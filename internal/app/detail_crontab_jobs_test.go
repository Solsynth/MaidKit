package app

import (
	"context"
	"encoding/base64"
	"fmt"
	"strings"
	"testing"

	"maidkit/internal/model"
	"maidkit/internal/settings"
)

func TestCronDocumentEditing(t *testing.T) {
	doc := parseCrontab(crontabFixtureText)
	if got := doc.toCrontabText(); !strings.HasPrefix(got, "# nightly backup\nSHELL=/bin/bash\n") || !strings.HasSuffix(got, "@reboot /usr/local/bin/start.sh\n") {
		t.Fatalf("toCrontabText = %q", got)
	}

	draft := cronJobDraft{Minute: " 30 ", Hour: " 4 ", DayOfMonth: "*", Month: "*", DayOfWeek: "*", Command: " /usr/bin/job "}
	job := cronJobEntry(draft)
	if job.Raw != "30 4 * * * /usr/bin/job" || job.Command != "/usr/bin/job" {
		t.Fatalf("cronJobEntry = %+v", job)
	}
	added := doc.addingJob(job)
	if len(added.jobs()) != 4 || len(doc.jobs()) != 3 {
		t.Fatalf("addingJob mutated source or missed job: added=%d source=%d", len(added.jobs()), len(doc.jobs()))
	}
	replaced := doc.replacingJob(0, job)
	if replaced.jobs()[0].Command != "/usr/bin/job" || replaced.jobs()[1].Command != "/usr/bin/check" {
		t.Fatalf("replacingJob = %+v", replaced.jobs())
	}
	if !strings.Contains(replaced.toCrontabText(), "SHELL=/bin/bash\n") {
		t.Fatalf("replacingJob dropped env line: %q", replaced.toCrontabText())
	}
	removed := doc.removingJob(1)
	if len(removed.jobs()) != 2 || removed.jobs()[1].Minute != "@reboot" {
		t.Fatalf("removingJob = %+v", removed.jobs())
	}

	macro := cronJobEntry(cronJobDraft{Minute: "@daily", Hour: "*", DayOfMonth: "*", Month: "*", DayOfWeek: "*", Command: "/usr/bin/run"})
	if macro.Raw != "@daily /usr/bin/run" || macro.Minute != "@daily" || macro.Hour != "" {
		t.Fatalf("macro entry = %+v", macro)
	}
}

func TestCronJobValidation(t *testing.T) {
	valid := cronJobDraft{Minute: "*/5", Hour: "0-6", DayOfMonth: "1,15", Month: "JAN", DayOfWeek: "MON", Command: "/usr/bin/true"}
	if msg := validateCronJob(valid); msg != "" {
		t.Fatalf("valid draft rejected: %q", msg)
	}
	cases := []struct {
		draft cronJobDraft
		want  string
	}{
		{cronJobDraft{Minute: "", Hour: "*", DayOfMonth: "*", Month: "*", DayOfWeek: "*", Command: "true"}, "Minute is required."},
		{cronJobDraft{Minute: "0", Hour: "*", DayOfMonth: "*", Month: "*", DayOfWeek: "*", Command: ""}, "Command is required."},
		{cronJobDraft{Minute: "0;rm", Hour: "*", DayOfMonth: "*", Month: "*", DayOfWeek: "*", Command: "true"}, "Minute contains characters cron does not accept."},
		{cronJobDraft{Minute: "0", Hour: "*", DayOfMonth: "*", Month: "*", DayOfWeek: "*", Command: "echo a\necho b"}, "Command must be a single line."},
		{cronJobDraft{Minute: "@bogus", Hour: "*", DayOfMonth: "*", Month: "*", DayOfWeek: "*", Command: "true"}, "Minute uses an unknown schedule macro."},
		{cronJobDraft{Minute: "0", Hour: "*", DayOfMonth: "*", Month: "*", DayOfWeek: "*", Command: "true"}, ""},
	}
	for _, tc := range cases {
		if got := validateCronJob(tc.draft); got != tc.want {
			t.Errorf("validateCronJob(%+v) = %q, want %q", tc.draft, got, tc.want)
		}
	}
}

func TestCronInstallCommand(t *testing.T) {
	doc := parseCrontab("0 1 * * * /bin/a\n")
	cmd, remove := cronInstallCommand(doc)
	if remove || !strings.HasPrefix(cmd, "echo ") || !strings.HasSuffix(cmd, " | base64 -d | crontab -") {
		t.Fatalf("install command = %q remove=%v", cmd, remove)
	}
	encoded := strings.TrimSuffix(strings.TrimPrefix(cmd, "echo "), " | base64 -d | crontab -")
	decoded, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		t.Fatal(err)
	}
	if string(decoded) != "0 1 * * * /bin/a\n" {
		t.Fatalf("decoded crontab = %q", decoded)
	}
	emptyCmd, remove := cronInstallCommand(crontabDocument{Entries: []cronEntry{{Raw: "", Kind: cronKindBlank}}})
	if !remove || emptyCmd != "crontab -r" {
		t.Fatalf("empty install = %q remove=%v", emptyCmd, remove)
	}
}

func TestDetailCrontabAddEditDelete(t *testing.T) {
	application, tt := unlockedApp(t)
	tt.Resize(1800, 1300)
	tt.Frame()
	if err := application.prefs.SetBoolean(settings.KeyServerMetricsEnabled, false); err != nil {
		t.Fatal(err)
	}
	srv := addDetailTestServer(t, application)
	application.openServerDetail(srv)
	tt.Frame()
	st := application.detailStateFor(srv.ID)
	cs := crontabStateFor(st)
	calls := &detailCalls{}
	st.exec = func(ctx context.Context, s model.Server, cmd string) (string, error) {
		calls.add(cmd)
		switch {
		case strings.Contains(cmd, "crontab -l"):
			return crontabFixtureText, nil
		case strings.Contains(cmd, "base64 -d | crontab -"):
			return detailTestCapture("", 0), nil
		case strings.Contains(cmd, "crontab -r"):
			return detailTestCapture("", 0), nil
		default:
			return "", fmt.Errorf("unexpected command: %s", cmd)
		}
	}

	if err := tt.Click("Crontab"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return tt.HasText("/usr/local/bin/backup.sh") }, "crontab jobs")

	// Add job: validation rejects empty command, then a valid job installs.
	if err := tt.Click("Add cron job"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return cs.dialogOpen.Peek() && tt.HasText("Add cron job") }, "cron add dialog")
	cs.hour.Set("5")
	tt.Frame()
	if err := tt.Click("Add job"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return tt.HasText("Command is required.") }, "cron command validation")
	if calls.countContaining("base64 -d | crontab -") != 0 {
		t.Fatal("invalid job should not install a crontab")
	}
	cs.command.Set("/usr/bin/true")
	tt.Frame()
	if err := tt.Click("Add job"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		return calls.countContaining("base64 -d | crontab -") == 1 &&
			tt.HasText("4 jobs · ubuntu") && tt.HasText("Daily at 05:00")
	}, "cron job added")
	if !decodedCrontabContains(t, calls, "0 5 * * * /usr/bin/true\n") {
		t.Fatalf("added job not in installed crontab: %q", calls.snapshot())
	}

	// Edit the first job.
	if err := tt.Click("Edit job"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return cs.dialogOpen.Peek() && tt.HasText("Edit cron job") }, "cron edit dialog")
	if cs.command.Peek() != "/usr/local/bin/backup.sh" {
		t.Fatalf("edit dialog command = %q", cs.command.Peek())
	}
	cs.command.Set("/usr/local/bin/backup2.sh")
	tt.Frame()
	if err := tt.Click("Save"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		return calls.countContaining("base64 -d | crontab -") == 2 &&
			tt.HasText("/usr/local/bin/backup2.sh") && !tt.HasText("/usr/local/bin/backup.sh")
	}, "cron job edited")
	if !decodedCrontabContains(t, calls, "0 2 * * * /usr/local/bin/backup2.sh\n") {
		t.Fatalf("edited job not in installed crontab: %q", calls.snapshot())
	}

	// Delete a job after confirmation.
	if err := tt.Click("Delete job"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return tt.HasText("Remove cron job?") }, "cron delete confirm")
	if err := tt.Click("Remove"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		return calls.countContaining("base64 -d | crontab -") == 3 && tt.HasText("3 jobs · ubuntu")
	}, "cron job deleted")
	decoded := decodedCrontabText(t, calls)
	if strings.Contains(decoded, "/usr/local/bin/backup2.sh") {
		t.Fatalf("deleted job still installed: %q", decoded)
	}
	if !strings.Contains(decoded, "/usr/local/bin/start.sh") || !strings.Contains(decoded, "0 5 * * * /usr/bin/true") {
		t.Fatalf("remaining jobs missing after delete: %q", decoded)
	}
	noUntracked(t, tt)
}

func lastCrontabInstall(t *testing.T, calls *detailCalls) string {
	t.Helper()
	var last string
	for _, cmd := range calls.snapshot() {
		if strings.Contains(cmd, "base64 -d | crontab -") {
			last = cmd
		}
	}
	if last == "" {
		t.Fatalf("no crontab install command found: %q", calls.snapshot())
	}
	return last
}

func decodedCrontabText(t *testing.T, calls *detailCalls) string {
	t.Helper()
	cmd := lastCrontabInstall(t, calls)
	// The captured command wraps the remote line in a capture shell, so take
	// the base64 token between "echo " and " | base64 -d".
	start := strings.Index(cmd, "echo ") + len("echo ")
	end := strings.Index(cmd[start:], " | base64 -d")
	if start < len("echo ") || end < 0 {
		t.Fatalf("unparseable install command: %q", cmd)
	}
	encoded := strings.Fields(cmd[start : start+end])[0]
	decoded, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		t.Fatalf("bad base64 in %q: %v", cmd, err)
	}
	return string(decoded)
}

func decodedCrontabContains(t *testing.T, calls *detailCalls, want string) bool {
	t.Helper()
	return strings.Contains(decodedCrontabText(t, calls), want)
}
