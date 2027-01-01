package app

import (
	"regexp"
	"strings"

	"maidkit/internal/maidcafe"
)

// containerEnvironment is one runtime store (user or root) for either the
// daemon or an SSH listing.
type containerEnvironment struct {
	Runtime    string
	Scope      string // "user" | "root"
	Store      string
	Available  bool
	Error      string
	Containers []maidcafe.Container
}

func containerScopeForStore(store string) string {
	if store == "own" {
		return "user"
	}
	return "root"
}

func containerScopeLabel(scope string) string {
	if scope == "user" {
		return "user"
	}
	return "root"
}

func containerRuntimeLabel(runtime string) string {
	if runtime == "podman" {
		return "Podman"
	}
	return "Docker"
}

func containerEnvironmentsFromSnapshot(snap maidcafe.ContainersSnapshot) []containerEnvironment {
	var out []containerEnvironment
	for _, rt := range snap.Runtimes {
		out = append(out, containerEnvironment{
			Runtime:    rt.Runtime,
			Scope:      containerScopeForStore(rt.Store),
			Store:      rt.Store,
			Available:  rt.Available,
			Error:      rt.Error,
			Containers: rt.Containers,
		})
	}
	return out
}

func isContainerRunning(state string) bool {
	switch strings.ToLower(strings.TrimSpace(state)) {
	case "running", "restarting", "paused":
		return true
	}
	return false
}

func isContainerPaused(state string) bool {
	return strings.EqualFold(strings.TrimSpace(state), "paused")
}

var (
	containerSafeIDPattern    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:-]*$`)
	containerSafeImagePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:@/-]*$`)
	containerSafeProject      = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]*$`)
)

func isValidContainerID(id string) bool { return containerSafeIDPattern.MatchString(id) }
func isValidImageID(id string) bool {
	return containerSafeImagePattern.MatchString(id) && !strings.Contains(id, "..")
}

// containerScopedCommand wraps a shell script for the scope's privilege
// boundary. Root operations use non-interactive sudo when the SSH user is not
// root.
func containerScopedCommand(username, scope, script string) string {
	prefix := ""
	if scope == "root" {
		prefix = rootCommandPrefix(username)
	}
	return prefix + "sh -c " + shellSingleQuote(script)
}

func containerRuntimeProbeScript(runtime string) string {
	return `
if ! command -v ` + runtime + ` >/dev/null 2>&1; then echo '--MISSING--'; exit 0; fi
if [ "` + runtime + `" = docker ] && docker --version 2>/dev/null | grep -qi podman && command -v podman >/dev/null 2>&1; then
  echo '--SHIM--'; exit 0
fi
echo '--OK--'
`
}

func containerRuntimeAvailableOutput(output string) bool {
	return strings.Contains(output, "--OK--")
}

func containerListScript(runtime string) string {
	return `
` + runtime + ` ps -a --format '{{.ID}}\t{{.Names}}\t{{.Image}}\t{{.State}}\t{{.Status}}' |
while IFS="$(printf '\t')" read -r id name image state status; do
  labels=$(` + runtime + ` inspect --format '{{with index .Config.Labels "com.docker.compose.project"}}{{.}}{{end}}\t{{with index .Config.Labels "io.podman.compose.project"}}{{.}}{{end}}' "$id")
  printf '%s\t%s\t%s\t%s\t%s\t%s\n' "$id" "$name" "$image" "$state" "$status" "$labels"
done
`
}

func parseContainerLines(output string) []maidcafe.Container {
	var out []maidcafe.Container
	for _, rawLine := range strings.Split(output, "\n") {
		line := strings.TrimRight(rawLine, "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		fields := strings.Split(line, "\t")
		if len(fields) < 5 {
			continue
		}
		missing := false
		for _, field := range fields[:5] {
			if strings.TrimSpace(field) == "" {
				missing = true
				break
			}
		}
		if missing {
			continue
		}
		project := ""
		if len(fields) > 5 && strings.TrimSpace(fields[5]) != "" {
			project = strings.TrimSpace(fields[5])
		} else if len(fields) > 6 && strings.TrimSpace(fields[6]) != "" {
			project = strings.TrimSpace(fields[6])
		}
		out = append(out, maidcafe.Container{
			ID:             strings.TrimSpace(fields[0]),
			Name:           strings.TrimSpace(fields[1]),
			Image:          strings.TrimSpace(fields[2]),
			State:          strings.TrimSpace(fields[3]),
			Status:         strings.TrimSpace(fields[4]),
			ComposeProject: project,
		})
	}
	return out
}

func containerImagesScript(runtime string) string {
	return runtime + " images --format '{{.ID}}\t{{.Repository}}\t{{.Tag}}\t{{.Size}}\t{{.CreatedSince}}'\n"
}

func parseImageLines(output string) []maidcafe.Image {
	var out []maidcafe.Image
	for _, rawLine := range strings.Split(output, "\n") {
		line := strings.TrimRight(rawLine, "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		fields := strings.Split(line, "\t")
		if len(fields) < 5 || strings.TrimSpace(fields[0]) == "" {
			continue
		}
		out = append(out, maidcafe.Image{
			ID:         strings.TrimSpace(fields[0]),
			Repository: strings.TrimSpace(fields[1]),
			Tag:        strings.TrimSpace(fields[2]),
			Size:       strings.TrimSpace(fields[3]),
			Created:    strings.TrimSpace(fields[4]),
		})
	}
	return out
}

func containerUsedImagesScript(runtime string) string {
	return `
ids=$(` + runtime + ` ps -aq 2>/dev/null)
if [ -n "$ids" ]; then
  ` + runtime + ` ps -a --no-trunc --format '{{.Image}}'
  ` + runtime + ` inspect --format '{{.Image}}' $ids 2>/dev/null
fi
`
}

type usedImageMarkers struct {
	IDs  map[string]bool
	Refs map[string]bool
}

func parseUsedImageMarkers(output string) usedImageMarkers {
	used := usedImageMarkers{IDs: map[string]bool{}, Refs: map[string]bool{}}
	shortHex := regexp.MustCompile(`^[a-f0-9]{12,64}$`)
	for _, rawLine := range strings.Split(output, "\n") {
		raw := strings.TrimSpace(rawLine)
		if raw == "" {
			continue
		}
		withoutDigest := strings.TrimSpace(strings.Split(raw, "@")[0])
		if strings.HasPrefix(withoutDigest, "sha256:") {
			full := withoutDigest[7:]
			used.IDs[full] = true
			if len(full) >= 12 {
				used.IDs[full[:12]] = true
			}
		} else if shortHex.MatchString(withoutDigest) {
			used.IDs[withoutDigest] = true
			if len(withoutDigest) >= 12 {
				used.IDs[withoutDigest[:12]] = true
			}
		} else {
			used.Refs[withoutDigest] = true
			name := withoutDigest
			if slash := strings.LastIndex(withoutDigest, "/"); slash >= 0 {
				name = withoutDigest[slash+1:]
			}
			used.Refs[name] = true
			if !strings.Contains(name, ":") {
				used.Refs[name+":latest"] = true
			}
		}
	}
	return used
}

func imageIsInUse(image maidcafe.Image, used usedImageMarkers) bool {
	id := strings.TrimSpace(image.ID)
	idBare := strings.TrimPrefix(id, "sha256:")
	if used.IDs[id] || used.IDs[idBare] || (len(idBare) >= 12 && used.IDs[idBare[:12]]) {
		return true
	}
	for usedID := range used.IDs {
		if len(usedID) >= 12 && len(idBare) >= 12 && (strings.HasPrefix(usedID, idBare) || strings.HasPrefix(idBare, usedID)) {
			return true
		}
	}
	repository := strings.TrimSpace(image.Repository)
	tag := strings.TrimSpace(image.Tag)
	if repository == "" || repository == "<none>" {
		return false
	}
	candidates := map[string]bool{
		image.Reference(): true,
		repository:        true,
	}
	if tag != "" && tag != "<none>" {
		candidates[repository+":"+tag] = true
	} else {
		candidates[repository+":latest"] = true
	}
	shortRepo := repository
	if slash := strings.LastIndex(repository, "/"); slash >= 0 {
		shortRepo = repository[slash+1:]
	}
	candidates[shortRepo] = true
	if tag != "" && tag != "<none>" {
		candidates[shortRepo+":"+tag] = true
	} else {
		candidates[shortRepo+":latest"] = true
	}
	for candidate := range candidates {
		if used.Refs[candidate] {
			return true
		}
		for ref := range used.Refs {
			if ref == candidate ||
				strings.HasSuffix(ref, "/"+candidate) ||
				strings.HasSuffix(candidate, "/"+ref) ||
				strings.HasSuffix(ref, ":"+candidate) ||
				strings.HasSuffix(candidate, ":"+ref) {
				return true
			}
		}
	}
	return false
}

func deduplicateContainerEnvironments(environments []containerEnvironment) []containerEnvironment {
	seenByScope := map[string]map[string]bool{"user": {}, "root": {}}
	kept := map[int][]maidcafe.Container{}
	type indexed struct {
		idx int
		env containerEnvironment
	}
	order := make([]indexed, 0, len(environments))
	for i, env := range environments {
		order = append(order, indexed{idx: i, env: env})
	}
	// Prefer podman when both runtimes report the same container id.
	for i := range order {
		for j := i + 1; j < len(order); j++ {
			if order[j].env.Runtime == "podman" && order[i].env.Runtime != "podman" {
				order[i], order[j] = order[j], order[i]
			}
		}
	}
	seenEnv := map[int]bool{}
	for _, item := range order {
		if !item.env.Available {
			continue
		}
		seen := seenByScope[item.env.Scope]
		if seen == nil {
			seenByScope[item.env.Scope] = map[string]bool{}
			seen = seenByScope[item.env.Scope]
		}
		list := make([]maidcafe.Container, 0, len(item.env.Containers))
		for _, c := range item.env.Containers {
			if seen[c.ID] {
				continue
			}
			seen[c.ID] = true
			list = append(list, c)
		}
		kept[item.idx] = list
		seenEnv[item.idx] = true
	}
	out := make([]containerEnvironment, 0, len(environments))
	for i, env := range environments {
		if listed, ok := kept[i]; ok {
			if len(listed) == 0 {
				continue
			}
			env.Containers = listed
		}
		out = append(out, env)
	}
	return out
}

func deduplicateImageEnvironments(environments []maidcafe.ImageRuntimeListing) []maidcafe.ImageRuntimeListing {
	seenByScope := map[string]map[string]bool{}
	kept := map[int][]maidcafe.Image{}
	order := make([]int, len(environments))
	for i := range order {
		order[i] = i
	}
	for i := range order {
		for j := i + 1; j < len(order); j++ {
			if environments[order[j]].Runtime == "podman" && environments[order[i]].Runtime != "podman" {
				order[i], order[j] = order[j], order[i]
			}
		}
	}
	for _, idx := range order {
		env := environments[idx]
		if !env.Available {
			continue
		}
		scope := containerScopeForStore(env.Store)
		seen := seenByScope[scope]
		if seen == nil {
			seen = map[string]bool{}
			seenByScope[scope] = seen
		}
		list := make([]maidcafe.Image, 0, len(env.Images))
		for _, im := range env.Images {
			if seen[im.ID] {
				continue
			}
			seen[im.ID] = true
			list = append(list, im)
		}
		kept[idx] = list
	}
	out := make([]maidcafe.ImageRuntimeListing, 0, len(environments))
	for i, env := range environments {
		if listed, ok := kept[i]; ok {
			if len(listed) == 0 {
				continue
			}
			env.Images = listed
		}
		out = append(out, env)
	}
	return out
}

func containerActionVerb(action string) string {
	if action == "remove" {
		return "rm"
	}
	return action
}

func containerActionLabel(action string) string {
	switch action {
	case "start":
		return "Start"
	case "stop":
		return "Stop"
	case "restart":
		return "Restart"
	case "pause":
		return "Pause"
	case "unpause":
		return "Unpause"
	case "kill":
		return "Kill"
	case "remove":
		return "Delete"
	default:
		return capitalize(action)
	}
}

func containerActionPastLabel(action string) string {
	switch action {
	case "start":
		return "started"
	case "stop":
		return "stopped"
	case "restart":
		return "restarted"
	case "pause":
		return "paused"
	case "unpause":
		return "unpaused"
	case "kill":
		return "killed"
	case "remove":
		return "deleted"
	default:
		return action
	}
}

func containerActionCommand(username, runtime, scope, id, action string, force bool) (string, error) {
	if !isValidContainerID(id) {
		return "", errInvalidContainerID
	}
	if runtime != "docker" && runtime != "podman" {
		return "", errInvalidContainerRuntime
	}
	verb := containerActionVerb(action)
	switch action {
	case "start", "stop", "restart", "pause", "unpause", "kill", "remove":
	default:
		return "", errInvalidContainerAction
	}
	base := runtime + " " + verb + " "
	if action == "remove" && force {
		base += "-f "
	}
	base += shellSingleQuote(id)
	return containerScopedCommand(username, scope, base), nil
}

func imageRemoveCommand(username, runtime, scope, imageID string) (string, error) {
	if !isValidImageID(imageID) {
		return "", errInvalidImageID
	}
	if runtime != "docker" && runtime != "podman" {
		return "", errInvalidContainerRuntime
	}
	base := runtime + " rmi " + shellSingleQuote(imageID)
	return containerScopedCommand(username, scope, base), nil
}

func imagePruneCommand(username, runtime, scope string, force, allUnused bool) (string, error) {
	if runtime != "docker" && runtime != "podman" {
		return "", errInvalidContainerRuntime
	}
	flags := ""
	if allUnused {
		flags += " -a"
	}
	if force {
		flags += " -f"
	}
	base := runtime + " image prune" + flags
	return containerScopedCommand(username, scope, base), nil
}

// --- interactive container commands ---

func buildContainerExecCommand(runtime, containerID, command string) string {
	return runtime + " exec -it " + shellSingleQuote(containerID) + " sh -c " + shellSingleQuote(command)
}

func buildContainerAttachCommand(runtime, containerID string) string {
	return runtime + " attach " + shellSingleQuote(containerID)
}

func buildContainerTerminalScript(scope, command string) string {
	if scope == "root" {
		return "exec sudo -S " + command
	}
	return "exec " + command
}

// --- compose actions ---

func composeActionArgs(action string) string {
	switch action {
	case "pull":
		return "pull"
	case "up":
		return "up -d"
	case "stop":
		return "stop"
	case "restart":
		return "restart"
	case "recreate":
		return "up -d --force-recreate"
	case "update":
		return "pull && " // caller composes full update display separately
	default:
		return action
	}
}

func composeActionDisplay(stack maidcafe.ComposeStack, action string) string {
	where := ""
	if dir := strings.TrimSpace(stack.Directory); dir != "" {
		where = "cd " + dir + " && "
	}
	if action == "update" {
		return where + "compose -p " + stack.Project + " pull && compose -p " + stack.Project + " up -d --force-recreate"
	}
	return where + "compose -p " + stack.Project + " " + composeActionArgs(action)
}

func isValidComposeProject(project string) bool {
	return containerSafeProject.MatchString(project)
}

// --- runtime install mapping ---

func containerRuntimeInstallPackage(runtime, packageManager string) string {
	if runtime == "podman" {
		return "podman"
	}
	switch packageManager {
	case "apt":
		return "docker.io"
	case "dnf", "yum":
		return "moby-engine"
	default:
		return "docker"
	}
}

func containerPackageManagerExecutable(manager string) string {
	switch manager {
	case "apt":
		return "apt-get"
	case "dnf":
		return "dnf"
	case "yum":
		return "yum"
	case "pacman":
		return "pacman"
	case "zypper":
		return "zypper"
	case "apk":
		return "apk"
	default:
		return ""
	}
}

func packageManagerInstallCommand(username, manager, pkg string) (string, error) {
	exec := containerPackageManagerExecutable(manager)
	if exec == "" || !containerSafeImagePattern.MatchString(pkg) {
		return "", errInvalidPackage
	}
	var args string
	switch manager {
	case "apt":
		args = "install -y " + pkg
	case "dnf", "yum":
		args = "install -y " + pkg
	case "pacman":
		args = "-S --noconfirm " + pkg
	case "zypper":
		args = "--non-interactive install " + pkg
	case "apk":
		args = "add " + pkg
	}
	return rootCommandPrefix(username) + exec + " " + args, nil
}

func packageManagerDisplayName(manager string) string {
	switch manager {
	case "apt":
		return "APT"
	case "dnf":
		return "DNF"
	case "yum":
		return "YUM"
	case "pacman":
		return "Pacman"
	case "zypper":
		return "Zypper"
	case "apk":
		return "APK"
	default:
		return manager
	}
}

const packageManagerProbeScript = `
for pair in "apt-get apt" "dnf dnf" "yum yum" "pacman pacman" "zypper zypper" "apk apk"; do
  set -- $pair
  if command -v "$1" >/dev/null 2>&1; then echo "$2"; exit 0; fi
done
echo ""
`

func parsePackageManagerProbe(output string) string {
	for _, rawLine := range strings.Split(output, "\n") {
		line := strings.TrimSpace(rawLine)
		switch line {
		case "apt", "dnf", "yum", "pacman", "zypper", "apk":
			return line
		}
	}
	return ""
}

var (
	errInvalidContainerID      = containerError("Invalid container ID.")
	errInvalidContainerRuntime = containerError("Unsupported container runtime.")
	errInvalidContainerAction  = containerError("Unsupported container action.")
	errInvalidImageID          = containerError("Invalid image ID.")
	errInvalidPackage          = containerError("Invalid package or package manager.")
)

type containerError string

func (e containerError) Error() string { return string(e) }
