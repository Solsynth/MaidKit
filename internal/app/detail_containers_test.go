package app

import (
	"strings"
	"testing"

	"maidkit/internal/maidcafe"
)

func TestContainerInteractiveCommandBuilders(t *testing.T) {
	if got := buildContainerExecCommand("docker", "api'one", "nginx -s reload"); got != "docker exec -it 'api'\\''one' sh -c 'nginx -s reload'" {
		t.Fatalf("exec command = %q", got)
	}
	attach := buildContainerAttachCommand("podman", "web")
	if attach != "podman attach 'web'" {
		t.Fatalf("attach command = %q", attach)
	}
	if got := buildContainerTerminalScript("user", attach); got != "exec podman attach 'web'" {
		t.Fatalf("user script = %q", got)
	}
	if got := buildContainerTerminalScript("root", attach); got != "exec sudo -S podman attach 'web'" {
		t.Fatalf("root script = %q", got)
	}
}

func TestParseContainerLinesAndDedup(t *testing.T) {
	output := "abc123\tweb\tnginx:1.25\trunning\tUp 3 hours\tmyapp\t\n" +
		"def456\tworker\tbusybox\texited\tExited (0) 1 hour ago\t\tpodapp\n" +
		"badline\n" +
		"\tmissing\timage\trunning\tUp\n"
	containers := parseContainerLines(output)
	if len(containers) != 2 {
		t.Fatalf("containers = %+v", containers)
	}
	if containers[0].Name != "web" || containers[0].ComposeProject != "myapp" {
		t.Fatalf("first = %+v", containers[0])
	}
	if containers[1].ComposeProject != "podapp" {
		t.Fatalf("podman project fallback = %+v", containers[1])
	}

	envs := deduplicateContainerEnvironments([]containerEnvironment{
		{Runtime: "docker", Scope: "user", Available: true, Containers: containers},
		{Runtime: "podman", Scope: "user", Available: true, Containers: []maidcafe.Container{{ID: "abc123", Name: "web-podman"}}},
		{Runtime: "docker", Scope: "root", Available: false, Error: "denied"},
	})
	if len(envs) != 3 {
		t.Fatalf("dedup envs = %+v", envs)
	}
	if envs[0].Runtime != "docker" || len(envs[0].Containers) != 1 || envs[0].Containers[0].ID != "def456" {
		t.Fatalf("docker should keep only unseen container: %+v", envs[0])
	}
	if envs[1].Runtime != "podman" || len(envs[1].Containers) != 1 || envs[1].Containers[0].Name != "web-podman" {
		t.Fatalf("podman should win duplicate id: %+v", envs[1])
	}
	if envs[2].Runtime != "docker" || envs[2].Available || envs[2].Error != "denied" {
		t.Fatalf("error environment should survive dedup: %+v", envs[2])
	}
}

func TestImageParsingAndUnusedDetection(t *testing.T) {
	images := parseImageLines("aaaa1111\tnginx\t1.25\t128MB\t2 weeks ago\n" +
		"bbbb2222\t<none>\t<none>\t64MB\t3 days ago\n" +
		"short\n")
	if len(images) != 2 {
		t.Fatalf("images = %+v", images)
	}
	if images[0].Reference() != "nginx:1.25" || images[1].Reference() != "bbbb2222" || !images[1].IsDangling() {
		t.Fatalf("image refs = %+v", images)
	}

	used := parseUsedImageMarkers("nginx:1.25\nsha256:cccc3333aaaa\n")
	if !imageIsInUse(maidcafe.Image{ID: "aaaa1111", Repository: "nginx", Tag: "1.25"}, used) {
		t.Fatal("nginx:1.25 should be in use")
	}
	if imageIsInUse(maidcafe.Image{ID: "bbbb2222", Repository: "<none>", Tag: "<none>"}, used) {
		t.Fatal("dangling unused image should not be in use")
	}
	if !imageIsInUse(maidcafe.Image{ID: "sha256:cccc3333aaaa", Repository: "app", Tag: "v1"}, used) {
		t.Fatal("image matched by sha256 id prefix should be in use")
	}
	if !imageIsInUse(maidcafe.Image{ID: "dddd", Repository: "docker.io/library/nginx", Tag: "1.25"}, used) {
		t.Fatal("short repository name should match nginx:1.25")
	}
	// An untagged repository matches :latest.
	if !imageIsInUse(maidcafe.Image{ID: "eeee", Repository: "nginx", Tag: "<none>"}, parseUsedImageMarkers("nginx:latest\n")) {
		t.Fatal("nginx:latest should match")
	}

	envs := deduplicateImageEnvironments([]maidcafe.ImageRuntimeListing{
		{Runtime: "docker", Store: "own", Available: true, Images: []maidcafe.Image{{ID: "aaaa"}, {ID: "bbbb"}}},
		{Runtime: "podman", Store: "own", Available: true, Images: []maidcafe.Image{{ID: "aaaa"}}},
	})
	if len(envs) != 2 {
		t.Fatalf("dedup images = %+v", envs)
	}
	if len(envs[0].Images) != 1 || envs[0].Images[0].ID != "bbbb" || len(envs[1].Images) != 1 {
		t.Fatalf("dedup image lists = %+v", envs)
	}
}

func TestContainerActionAndImageCommands(t *testing.T) {
	cmd, err := containerActionCommand("ubuntu", "docker", "user", "web", "stop", false)
	if err != nil || !strings.Contains(cmd, "docker stop") || strings.Contains(cmd, "sudo") {
		t.Fatalf("stop command = %q err=%v", cmd, err)
	}
	force, err := containerActionCommand("ubuntu", "podman", "root", "abc123", "remove", true)
	if err != nil || !strings.HasPrefix(force, "sudo -n sh -c ") || !strings.Contains(force, "rm -f") {
		t.Fatalf("force delete = %q err=%v", force, err)
	}
	rootUser, err := containerActionCommand("root", "docker", "root", "web", "start", false)
	if err != nil || strings.HasPrefix(rootUser, "sudo") || !strings.Contains(rootUser, "docker start") {
		t.Fatalf("root user command = %q err=%v", rootUser, err)
	}
	if _, err := containerActionCommand("ubuntu", "docker", "user", "bad id", "stop", false); err == nil {
		t.Fatal("expected invalid container id to fail")
	}
	if _, err := containerActionCommand("ubuntu", "docker", "user", "web", "explode", false); err == nil {
		t.Fatal("expected invalid action to fail")
	}
	if _, err := containerActionCommand("ubuntu", "rkt", "user", "web", "start", false); err == nil {
		t.Fatal("expected invalid runtime to fail")
	}

	rmi, err := imageRemoveCommand("ubuntu", "docker", "user", "sha256:aaaa1111")
	if err != nil || !strings.Contains(rmi, "docker rmi") || !strings.Contains(rmi, "sha256:aaaa1111") {
		t.Fatalf("rmi = %q err=%v", rmi, err)
	}
	if _, err := imageRemoveCommand("ubuntu", "docker", "user", "bad;rm"); err == nil {
		t.Fatal("expected invalid image id to fail")
	}
	prune, err := imagePruneCommand("ubuntu", "docker", "user", true, false)
	if err != nil || !strings.Contains(prune, "docker image prune -f") {
		t.Fatalf("prune dangling = %q err=%v", prune, err)
	}
	pruneAll, err := imagePruneCommand("ubuntu", "podman", "root", true, true)
	if err != nil || !strings.HasPrefix(pruneAll, "sudo -n ") || !strings.Contains(pruneAll, "podman image prune -a -f") {
		t.Fatalf("prune all = %q err=%v", pruneAll, err)
	}
	pruneNoForce, err := imagePruneCommand("ubuntu", "docker", "user", false, true)
	if err != nil || !strings.Contains(pruneNoForce, "docker image prune -a") || strings.Contains(pruneNoForce, "-f") {
		t.Fatalf("prune no force = %q err=%v", pruneNoForce, err)
	}
}

func TestContainerRuntimeProbeAndInstallMapping(t *testing.T) {
	if !containerRuntimeAvailableOutput("--OK--\n") {
		t.Fatal("--OK-- should be available")
	}
	if containerRuntimeAvailableOutput("--MISSING--\n") || containerRuntimeAvailableOutput("--SHIM--\n") {
		t.Fatal("missing/shim should be unavailable")
	}
	cases := []struct{ runtime, manager, pkg string }{
		{"docker", "apt", "docker.io"},
		{"docker", "dnf", "moby-engine"},
		{"docker", "yum", "moby-engine"},
		{"docker", "pacman", "docker"},
		{"podman", "apt", "podman"},
		{"podman", "dnf", "podman"},
	}
	for _, tc := range cases {
		if got := containerRuntimeInstallPackage(tc.runtime, tc.manager); got != tc.pkg {
			t.Errorf("package(%s,%s) = %q, want %q", tc.runtime, tc.manager, got, tc.pkg)
		}
	}
	install, err := packageManagerInstallCommand("ubuntu", "apt", "docker.io")
	if err != nil || install != "sudo -n apt-get install -y docker.io" {
		t.Fatalf("apt install = %q err=%v", install, err)
	}
	rootInstall, err := packageManagerInstallCommand("root", "dnf", "moby-engine")
	if err != nil || rootInstall != "dnf install -y moby-engine" {
		t.Fatalf("dnf install = %q err=%v", rootInstall, err)
	}
	if got := parsePackageManagerProbe("noise\napt\n"); got != "apt" {
		t.Fatalf("probe manager = %q", got)
	}
	if got := parsePackageManagerProbe("nothing"); got != "" {
		t.Fatalf("empty probe = %q", got)
	}
	if _, err := packageManagerInstallCommand("ubuntu", "brew", "docker"); err == nil {
		t.Fatal("unsupported manager should fail")
	}
}

func TestComposeActionDisplayAndLabel(t *testing.T) {
	stack := maidcafe.ComposeStack{Project: "myapp", Directory: "/opt/stacks/web"}
	if got := composeActionDisplay(stack, "update"); got != "cd /opt/stacks/web && compose -p myapp pull && compose -p myapp up -d --force-recreate" {
		t.Fatalf("update display = %q", got)
	}
	if got := composeActionDisplay(stack, "up"); got != "cd /opt/stacks/web && compose -p myapp up -d" {
		t.Fatalf("up display = %q", got)
	}
	if containerScopeForStore("own") != "user" || containerScopeForStore("") != "root" {
		t.Fatal("store scope mapping wrong")
	}
	if !isValidComposeProject("storefront-1") || isValidComposeProject("bad project") {
		t.Fatal("compose project validation wrong")
	}
	if !isContainerRunning("running") || !isContainerRunning("paused") || isContainerRunning("exited") {
		t.Fatal("container running state wrong")
	}
}
