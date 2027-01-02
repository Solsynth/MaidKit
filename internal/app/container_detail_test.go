package app

import (
	"encoding/base64"
	"strings"
	"testing"

	"maidkit/internal/maidcafe"
)

func TestContainerDetailCommandBuilders(t *testing.T) {
	inspect, err := containerInspectCommand("ubuntu", "docker", "root", "web123")
	if err != nil || !strings.HasPrefix(inspect, "sudo -n sh -c ") || !strings.Contains(inspect, "inspect --format") {
		t.Fatalf("inspect command = %q err=%v", inspect, err)
	}
	if _, err := containerInspectCommand("ubuntu", "docker", "root", "bad id"); err == nil {
		t.Fatal("expected invalid id to fail")
	}

	stats, err := containerStatsCommand("ubuntu", "docker", "user", []string{"web123", "api456"})
	if err != nil || !strings.Contains(stats, "stats --no-stream --format") ||
		!strings.Contains(stats, "web123") || !strings.Contains(stats, "api456") {
		t.Fatalf("stats command = %q err=%v", stats, err)
	}
	if _, err := containerStatsCommand("ubuntu", "docker", "user", []string{"bad id"}); err == nil {
		t.Fatal("expected invalid stats id to fail")
	}

	logs, err := containerLogsCommand("ubuntu", "podman", "root", "web123", 100, true)
	if err != nil || !strings.Contains(logs, "podman logs --tail 100 --timestamps") || !strings.Contains(logs, "web123") || !strings.HasPrefix(logs, "sudo -n ") {
		t.Fatalf("logs command = %q err=%v", logs, err)
	}

	execCmd, err := containerExecRunCommand("ubuntu", "docker", "user", "web123", "nginx -s reload")
	if err != nil || !strings.Contains(execCmd, "docker exec") || !strings.Contains(execCmd, "web123") ||
		!strings.Contains(execCmd, "nginx -s reload") {
		t.Fatalf("exec command = %q err=%v", execCmd, err)
	}
	if _, err := containerExecRunCommand("ubuntu", "docker", "user", "web123", "  "); err == nil {
		t.Fatal("expected empty exec command to fail")
	}
	terminal, err := containerTerminalCommand("root", "docker", "web123", "bash", false)
	if err != nil || terminal != "exec sudo -S docker exec -it 'web123' sh -c 'bash'" {
		t.Fatalf("terminal exec = %q err=%v", terminal, err)
	}
	attach, err := containerTerminalCommand("user", "podman", "web123", "", true)
	if err != nil || attach != "exec podman attach 'web123'" {
		t.Fatalf("terminal attach = %q err=%v", attach, err)
	}

	container := maidcafe.ContainerInspect{
		ID: "web123", Name: "/web", Image: "nginx:1.25", RestartPolicy: "unless-stopped",
		Ports: []string{"8080:80"}, Binds: []string{"/data:/data"}, Env: []string{"APP_ENV=prod"},
		Command: []string{"nginx", "-g", "daemon off;"},
	}
	script, err := containerRecreateScript("docker", container)
	if err != nil {
		t.Fatalf("recreate script: %v", err)
	}
	for _, want := range []string{
		"set -e", "docker stop 'web123' >/dev/null 2>&1 || true", "docker rm -f 'web123'",
		"docker run -d --name web", "--restart unless-stopped", "-p 8080:80", "-v /data:/data",
		"-e APP_ENV=prod", "nginx:1.25", "nginx -g 'daemon off;'",
	} {
		if !strings.Contains(script, want) {
			t.Errorf("recreate script missing %q:\n%s", want, script)
		}
	}
	recreateCmd, err := containerRecreateCommand("ubuntu", "root", "docker", container)
	if err != nil || !strings.HasPrefix(recreateCmd, "sudo -n sh -c ") {
		t.Fatalf("recreate command = %q err=%v", recreateCmd, err)
	}
	if _, err := containerRecreateScript("docker", maidcafe.ContainerInspect{ID: "web123"}); err == nil {
		t.Fatal("expected missing image to fail")
	}
}

func TestParseContainerStatsAndLogsHelpers(t *testing.T) {
	output := "web123\tweb\t1.5%\t1.2MiB / 2GiB\t0.06%\t1.1kB / 2.2kB\t0B / 4.2MB\t12\n" +
		"api456\tapi\t--\t-- / --\t--\t0B / 0B\t0B / 0B\t--\n" +
		"short\n"
	stats := parseContainerStatsLines(output)
	if len(stats) != 2 {
		t.Fatalf("stats = %+v", stats)
	}
	first := stats[0]
	if first.ID != "web123" || first.Name != "web" || first.CPUPercent == nil || *first.CPUPercent != 1.5 {
		t.Fatalf("first stats = %+v", first)
	}
	if first.MemUsage != "1.2MiB / 2GiB" || first.MemPercent == nil || *first.MemPercent != 0.06 {
		t.Fatalf("mem = %q / %v", first.MemUsage, first.MemPercent)
	}
	if first.MemUsedBytes == nil || *first.MemUsedBytes != 1258291 {
		t.Fatalf("mem used bytes = %v", first.MemUsedBytes)
	}
	if first.PIDs == nil || *first.PIDs != 12 {
		t.Fatalf("pids = %v", first.PIDs)
	}
	second := stats[1]
	if second.CPUPercent != nil || second.MemPercent != nil || second.PIDs != nil {
		t.Fatalf("placeholder stats should be nil: %+v", second)
	}

	logs := renderContainerLogLines([]maidcafe.ContainerLogLine{
		{Line: "first"},
		{Line: "second"},
	}, false)
	if logs != "first\nsecond\n" {
		t.Fatalf("rendered logs = %q", logs)
	}
}

func TestComposeDetailCommandBuilders(t *testing.T) {
	cmd, err := composeStackCommand("ubuntu", "docker", "root", "storefront", "/opt/stacks/web", "update")
	if err != nil {
		t.Fatalf("compose update: %v", err)
	}
	for _, want := range []string{
		"sudo -n sh -c", "/opt/stacks/web", "docker compose -p storefront pull && docker compose -p storefront up -d --force-recreate",
	} {
		if !strings.Contains(cmd, want) {
			t.Errorf("compose update command missing %q: %s", want, cmd)
		}
	}
	userCmd, err := composeStackCommand("ubuntu", "podman", "user", "storefront", "/opt/stacks/web", "stop")
	if err != nil || strings.Contains(userCmd, "sudo") || !strings.Contains(userCmd, "podman compose -p storefront stop") {
		t.Fatalf("compose stop command = %q err=%v", userCmd, err)
	}
	if _, err := composeStackCommand("ubuntu", "docker", "root", "bad project", "/opt/web", "up"); err == nil {
		t.Fatal("expected invalid project to fail")
	}
	if _, err := composeStackCommand("ubuntu", "docker", "root", "web", "/opt/../etc", "up"); err == nil {
		t.Fatal("expected unsafe directory to fail")
	}

	logs, err := composeLogsCommand("ubuntu", "docker", "root", "storefront", "/opt/stacks/web", 300, true)
	if err != nil || !strings.Contains(logs, "/opt/stacks/web") ||
		!strings.Contains(logs, "&& docker compose -p storefront logs --tail 300 --timestamps") {
		t.Fatalf("compose logs command = %q err=%v", logs, err)
	}

	readCmd, err := composeReadFileCommand("ubuntu", "root", "/opt/stacks/web")
	if err != nil || !strings.Contains(readCmd, "compose.yaml") || !strings.Contains(readCmd, "docker-compose.yml") {
		t.Fatalf("compose read command = %q err=%v", readCmd, err)
	}
	file, ok := parseComposeFileOutput("compose.yaml\nservices:\n  web:\n    image: nginx\n")
	if !ok || file.Name != "compose.yaml" || file.Content != "services:\n  web:\n    image: nginx" {
		t.Fatalf("parsed compose file = %+v ok=%v", file, ok)
	}
	if _, ok := parseComposeFileOutput(""); ok {
		t.Fatal("empty output should not parse")
	}
	if _, ok := parseComposeFileOutput("../evil\ncontent"); ok {
		t.Fatal("unsafe file name should not parse")
	}

	writeCmd, err := composeWriteFileCommand("ubuntu", "root", "/opt/stacks/web", "compose.yaml", "services:\n  app:\n    image: nginx\n")
	if err != nil {
		t.Fatalf("compose write: %v", err)
	}
	encoded := base64.StdEncoding.EncodeToString([]byte("services:\n  app:\n    image: nginx\n"))
	for _, want := range []string{"sudo -n sh -c", "mkdir -p", "/opt/stacks/web", encoded, "base64 -d >", "compose.yaml"} {
		if !strings.Contains(writeCmd, want) {
			t.Errorf("compose write command missing %q: %s", want, writeCmd)
		}
	}
	userWrite, err := composeWriteFileCommand("ubuntu", "user", "/srv/app", "docker-compose.yml", "x")
	if err != nil || strings.Contains(userWrite, "sudo") {
		t.Fatalf("user write command = %q err=%v", userWrite, err)
	}
	if _, err := composeWriteFileCommand("ubuntu", "root", "/srv/app", "../evil", "x"); err == nil {
		t.Fatal("expected unsafe file name to fail")
	}
}

func TestImagePrunePreviewCountsAndUpdates(t *testing.T) {
	if got := imagePrunePreview("docker", true, false); got != "docker image prune -f" {
		t.Fatalf("dangling preview = %q", got)
	}
	if got := imagePrunePreview("podman", true, true); got != "podman image prune -a -f" {
		t.Fatalf("unused preview = %q", got)
	}
	if got := imagePrunePreview("docker", false, false); got != "docker image prune" {
		t.Fatalf("no force preview = %q", got)
	}
	env := maidcafe.ImageRuntimeListing{Images: []maidcafe.Image{
		{ID: "a", Repository: "<none>", Tag: "<none>", Unused: true},
		{ID: "b", Repository: "nginx", Tag: "1.25", Unused: true},
		{ID: "c", Repository: "redis", Tag: "7", Unused: false},
	}}
	dangling, unusedTagged := imagePruneCounts(env)
	if dangling != 1 || unusedTagged != 1 {
		t.Fatalf("counts = %d dangling, %d unused tagged", dangling, unusedTagged)
	}

	outdated := true
	updates := &maidcafe.ContainerUpdates{Containers: []maidcafe.ContainerUpdateStatus{
		{Container: "web123", Name: "web", Image: "nginx:1.25", Outdated: &outdated},
	}}
	if status := imageUpdateStatus(updates, maidcafe.Image{ID: "b", Repository: "nginx", Tag: "1.25"}); status == nil || !status.HasUpdate() {
		t.Fatalf("expected update status for nginx:1.25")
	}
	if status := imageUpdateStatus(updates, maidcafe.Image{ID: "c", Repository: "redis", Tag: "7"}); status != nil {
		t.Fatalf("unexpected update status for redis:7: %+v", status)
	}
	if imageUpdateStatus(nil, maidcafe.Image{Repository: "nginx", Tag: "1.25"}) != nil {
		t.Fatal("nil updates should yield no status")
	}
}
