package app

import "testing"

const crontabFixtureText = `# nightly backup
SHELL=/bin/bash
0 2 * * * /usr/local/bin/backup.sh
*/15 * * * * /usr/bin/check
@reboot /usr/local/bin/start.sh
`

func TestParseCrontabStandard(t *testing.T) {
	doc := parseCrontab(crontabFixtureText)
	jobs := doc.jobs()
	if len(jobs) != 3 {
		t.Fatalf("expected 3 jobs, got %d: %+v", len(jobs), jobs)
	}
	envs, comments := 0, 0
	for _, entry := range doc.Entries {
		if entry.isEnv() {
			envs++
		}
		if entry.isComment() {
			comments++
		}
	}
	if envs != 1 || comments != 1 {
		t.Fatalf("env=%d comment=%d", envs, comments)
	}
	if jobs[0].Command != "/usr/local/bin/backup.sh" {
		t.Fatalf("first command = %q", jobs[0].Command)
	}
	if got := jobs[0].scheduleSummary(); got != "Daily at 02:00" {
		t.Fatalf("first summary = %q", got)
	}
	if got := jobs[1].scheduleSummary(); got != "Every 15 minutes" {
		t.Fatalf("second summary = %q", got)
	}
	if jobs[2].Minute != "@reboot" {
		t.Fatalf("third minute = %q", jobs[2].Minute)
	}
	if jobs[2].Command != "/usr/local/bin/start.sh" {
		t.Fatalf("third command = %q", jobs[2].Command)
	}
}

func TestParseCrontabScheduleSummaries(t *testing.T) {
	cases := []struct {
		line string
		want string
	}{
		{"* * * * * echo every-minute", "Every minute"},
		{"*/5 * * * * echo five", "Every 5 minutes"},
		{"30 4 * * * echo daily", "Daily at 04:30"},
		{"0 2 * * 1 echo mondays", "0 2 * * 1"},
		{"0,15 2 * * * echo list", "0,15 2 * * *"},
	}
	for _, tc := range cases {
		doc := parseCrontab(tc.line + "\n")
		jobs := doc.jobs()
		if len(jobs) != 1 {
			t.Fatalf("%q: expected 1 job, got %d", tc.line, len(jobs))
		}
		if got := jobs[0].scheduleSummary(); got != tc.want {
			t.Errorf("%q: summary = %q, want %q", tc.line, got, tc.want)
		}
	}
}

func TestParseCrontabCRLFBlankAndUnknown(t *testing.T) {
	text := "# keep\r\n0 1 * * * a\r\n\r\nnot a cron line\r\n0 2 * * * b\r\n"
	doc := parseCrontab(text)
	if len(doc.Entries) != 5 {
		t.Fatalf("expected 5 entries, got %d: %+v", len(doc.Entries), doc.Entries)
	}
	if !doc.Entries[0].isComment() {
		t.Fatalf("entry 0 should be comment: %+v", doc.Entries[0])
	}
	if doc.Entries[1].Command != "a" || doc.Entries[1].Hour != "1" {
		t.Fatalf("entry 1 = %+v", doc.Entries[1])
	}
	if !doc.Entries[2].isBlank() {
		t.Fatalf("entry 2 should be blank: %+v", doc.Entries[2])
	}
	if doc.Entries[3].Kind != cronKindUnknown {
		t.Fatalf("entry 3 should be unknown: %+v", doc.Entries[3])
	}
	if doc.Entries[4].Command != "b" {
		t.Fatalf("entry 4 = %+v", doc.Entries[4])
	}
	// Trailing newline is trimmed; leading env and comment lines survive.
	trimmed := parseCrontab("PATH=/usr/bin\n0 1 * * * a\n")
	if len(trimmed.Entries) != 2 || !trimmed.Entries[0].isEnv() || trimmed.Entries[0].EnvName != "PATH" {
		t.Fatalf("unexpected trimmed entries: %+v", trimmed.Entries)
	}
	if trimmed.jobs()[0].Command != "a" {
		t.Fatalf("unexpected job: %+v", trimmed.jobs())
	}
}

func TestParseCrontabEmpty(t *testing.T) {
	doc := parseCrontab("")
	if len(doc.Entries) != 0 || len(doc.jobs()) != 0 {
		t.Fatalf("empty crontab parsed entries: %+v", doc.Entries)
	}
}
