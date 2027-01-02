package app

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"regexp"
	"strconv"
	"strings"

	"maidkit/internal/maidcafe"
	"maidkit/internal/model"
)

// containerSSHFallback reports whether the server has an SSH transport a
// failed daemon read can fall back to.
func containerSSHFallback(srv model.Server) bool {
	return srv.ConnectionType == model.ConnectionSSH
}

// --- inspect ---

func containerInspectCommand(username, runtime, scope, id string) (string, error) {
	if !isValidContainerID(id) {
		return "", errInvalidContainerID
	}
	if runtime != "docker" && runtime != "podman" {
		return "", errInvalidContainerRuntime
	}
	script := runtime + " inspect --format '{{json .}}' " + shellSingleQuote(id)
	return containerScopedCommand(username, scope, script), nil
}

func prettyContainerJSON(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	var out bytes.Buffer
	if err := json.Indent(&out, []byte(trimmed), "", "  "); err != nil {
		return trimmed
	}
	return out.String()
}

// --- stats ---

const containerStatsFormat = `{{.ID}}\t{{.Name}}\t{{.CPUPerc}}\t{{.MemUsage}}\t{{.MemPerc}}\t{{.NetIO}}\t{{.BlockIO}}\t{{.PIDs}}`

func containerStatsScript(runtime string, ids []string) (string, error) {
	if runtime != "docker" && runtime != "podman" {
		return "", errInvalidContainerRuntime
	}
	targets := ""
	if len(ids) > 0 {
		parts := make([]string, 0, len(ids))
		for _, id := range ids {
			if !isValidContainerID(id) {
				return "", errInvalidContainerID
			}
			parts = append(parts, shellSingleQuote(id))
		}
		targets = " " + strings.Join(parts, " ")
	}
	return runtime + " stats --no-stream --format '" + containerStatsFormat + "'" + targets, nil
}

func containerStatsCommand(username, runtime, scope string, ids []string) (string, error) {
	script, err := containerStatsScript(runtime, ids)
	if err != nil {
		return "", err
	}
	return containerScopedCommand(username, scope, script), nil
}

var humanSizePattern = regexp.MustCompile(`^\s*([\d.]+)\s*([A-Za-z]+)?\s*$`)

func parseHumanSize(raw string) *int64 {
	match := humanSizePattern.FindStringSubmatch(strings.TrimSpace(raw))
	if match == nil {
		return nil
	}
	value, err := strconv.ParseFloat(match[1], 64)
	if err != nil {
		return nil
	}
	multiplier := float64(1)
	switch strings.ToLower(match[2]) {
	case "", "b":
		multiplier = 1
	case "kb", "k":
		multiplier = 1000
	case "kib":
		multiplier = 1024
	case "mb", "m":
		multiplier = 1000 * 1000
	case "mib":
		multiplier = 1024 * 1024
	case "gb", "g":
		multiplier = 1000 * 1000 * 1000
	case "gib":
		multiplier = 1024 * 1024 * 1024
	case "tb", "t":
		multiplier = 1000 * 1000 * 1000 * 1000
	case "tib":
		multiplier = 1024 * 1024 * 1024 * 1024
	}
	bytes := int64(value * multiplier)
	return &bytes
}

func splitIOPair(raw string) (*int64, *int64) {
	parts := strings.Split(raw, "/")
	if len(parts) != 2 {
		return nil, nil
	}
	return parseHumanSize(parts[0]), parseHumanSize(parts[1])
}

func parsePercent(raw string) *float64 {
	cleaned := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(raw), "%"))
	if cleaned == "" || cleaned == "--" {
		return nil
	}
	value, err := strconv.ParseFloat(cleaned, 64)
	if err != nil {
		return nil
	}
	return &value
}

// parseContainerStatsLines parses `docker|podman stats --no-stream --format`
// rows.
func parseContainerStatsLines(output string) []maidcafe.ContainerStats {
	var out []maidcafe.ContainerStats
	for _, rawLine := range strings.Split(output, "\n") {
		line := strings.TrimRight(rawLine, "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		fields := strings.Split(line, "\t")
		if len(fields) < 8 {
			continue
		}
		id := strings.TrimSpace(fields[0])
		name := strings.TrimSpace(fields[1])
		if id == "" || name == "" {
			continue
		}
		stats := maidcafe.ContainerStats{
			ID:         id,
			Name:       name,
			CPUPercent: parsePercent(fields[2]),
			MemUsage:   strings.TrimSpace(fields[3]),
			MemPercent: parsePercent(fields[4]),
			NetIO:      strings.TrimSpace(fields[5]),
			BlockIO:    strings.TrimSpace(fields[6]),
		}
		stats.MemUsedBytes, stats.MemLimitBytes = splitIOPair(fields[3])
		stats.NetRxBytes, stats.NetTxBytes = splitIOPair(fields[5])
		stats.BlockReadBytes, stats.BlockWriteBytes = splitIOPair(fields[6])
		if pids, err := strconv.Atoi(strings.TrimSpace(fields[7])); err == nil {
			v := pids
			stats.PIDs = &v
		}
		out = append(out, stats)
	}
	return out
}

// --- logs ---

func clampContainerTail(tail int) int {
	if tail <= 0 {
		return 300
	}
	if tail > 5000 {
		return 5000
	}
	return tail
}

func containerLogsScript(runtime, id string, tail int, timestamps bool) (string, error) {
	if !isValidContainerID(id) {
		return "", errInvalidContainerID
	}
	if runtime != "docker" && runtime != "podman" {
		return "", errInvalidContainerRuntime
	}
	flags := "--tail " + strconv.Itoa(clampContainerTail(tail))
	if timestamps {
		flags += " --timestamps"
	}
	return runtime + " logs " + flags + " " + shellSingleQuote(id), nil
}

func containerLogsCommand(username, runtime, scope, id string, tail int, timestamps bool) (string, error) {
	script, err := containerLogsScript(runtime, id, tail, timestamps)
	if err != nil {
		return "", err
	}
	return containerScopedCommand(username, scope, script), nil
}

// renderContainerLogLines renders daemon log lines as terminal text, prefixing
// timestamps when asked.
func renderContainerLogLines(lines []maidcafe.ContainerLogLine, timestamps bool) string {
	var out strings.Builder
	for _, line := range lines {
		if timestamps && line.Timestamp != nil {
			out.WriteString(line.Timestamp.UTC().Format("2006-01-02T15:04:05.000Z"))
			out.WriteString(" ")
		}
		out.WriteString(line.Line)
		out.WriteString("\n")
	}
	return out.String()
}

// --- exec / attach / recreate ---

// buildContainerExecNonInteractiveCommand builds a one-shot `runtime exec`
// command for a non-interactive exec request.
func buildContainerExecNonInteractiveCommand(runtime, containerID, command string) string {
	return runtime + " exec " + shellSingleQuote(containerID) + " sh -c " + shellSingleQuote(command)
}

func containerExecRunCommand(username, runtime, scope, containerID, command string) (string, error) {
	if !isValidContainerID(containerID) {
		return "", errInvalidContainerID
	}
	if runtime != "docker" && runtime != "podman" {
		return "", errInvalidContainerRuntime
	}
	trimmed := strings.TrimSpace(command)
	if trimmed == "" {
		return "", errInvalidContainerCommand
	}
	return containerScopedCommand(username, scope, buildContainerExecNonInteractiveCommand(runtime, containerID, trimmed)), nil
}

// containerTerminalCommand builds the shell script a terminal session runs for
// an interactive exec or attach request, elevating through sudo when the
// container lives in the root store.
func containerTerminalCommand(scope, runtime, containerID, command string, attach bool) (string, error) {
	if !isValidContainerID(containerID) {
		return "", errInvalidContainerID
	}
	if runtime != "docker" && runtime != "podman" {
		return "", errInvalidContainerRuntime
	}
	if attach {
		return buildContainerTerminalScript(scope, buildContainerAttachCommand(runtime, containerID)), nil
	}
	trimmed := strings.TrimSpace(command)
	if trimmed == "" {
		return "", errInvalidContainerCommand
	}
	return buildContainerTerminalScript(scope, buildContainerExecCommand(runtime, containerID, trimmed)), nil
}

// containerRecreateScript builds the shell script that stops and removes the
// container and starts a fresh one from the reconstructed `run` command.
func containerRecreateScript(runtime string, in maidcafe.ContainerInspect) (string, error) {
	if runtime != "docker" && runtime != "podman" {
		return "", errInvalidContainerRuntime
	}
	if !isValidContainerID(in.ID) {
		return "", errInvalidContainerID
	}
	name := strings.TrimPrefix(in.Name, "/")
	if name != "" && !isValidContainerID(name) {
		return "", errInvalidContainerID
	}
	if strings.TrimSpace(in.Image) == "" {
		return "", errInvalidContainerImage
	}
	var script strings.Builder
	script.WriteString("set -e\n")
	script.WriteString(runtime + " stop " + shellSingleQuote(in.ID) + " >/dev/null 2>&1 || true\n")
	script.WriteString(runtime + " rm -f " + shellSingleQuote(in.ID) + "\n")
	script.WriteString(in.RerunCommand(runtime) + "\n")
	return script.String(), nil
}

func containerRecreateCommand(username, scope, runtime string, in maidcafe.ContainerInspect) (string, error) {
	script, err := containerRecreateScript(runtime, in)
	if err != nil {
		return "", err
	}
	return containerScopedCommand(username, scope, script), nil
}

// --- compose ---

var composeFileNames = []string{
	"compose.yaml",
	"compose.yml",
	"docker-compose.yaml",
	"docker-compose.yml",
}

var composeSafeDirectoryPattern = regexp.MustCompile(`^/[a-zA-Z0-9_./-]+$`)
var composeFileNamePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]*$`)

func isSafeRemoteDirectory(dir string) bool {
	return composeSafeDirectoryPattern.MatchString(dir) && !strings.Contains(dir, "..")
}

func isValidComposeFileName(name string) bool {
	return composeFileNamePattern.MatchString(name) && !strings.Contains(name, "..")
}

// composeStackScript builds the `cd <dir> && runtime compose ...` script for
// one project action.
func composeStackScript(runtime, project, directory, verb string) (string, error) {
	if runtime != "docker" && runtime != "podman" {
		return "", errInvalidContainerRuntime
	}
	if !isValidComposeProject(project) {
		return "", errInvalidComposeProject
	}
	if !isSafeRemoteDirectory(directory) {
		return "", errInvalidComposeDirectory
	}
	base := runtime + " compose -p " + project + " "
	var cmd string
	switch verb {
	case "pull", "up", "stop", "restart", "recreate":
		cmd = base + composeActionArgs(verb)
	case "update":
		cmd = base + "pull && " + base + "up -d --force-recreate"
	default:
		return "", errInvalidContainerAction
	}
	return "cd " + shellSingleQuote(directory) + " && " + cmd, nil
}

func composeStackCommand(username, runtime, scope, project, directory, verb string) (string, error) {
	script, err := composeStackScript(runtime, project, directory, verb)
	if err != nil {
		return "", err
	}
	return containerScopedCommand(username, scope, script), nil
}

func composeLogsScript(runtime, project, directory string, tail int, timestamps bool) (string, error) {
	if runtime != "docker" && runtime != "podman" {
		return "", errInvalidContainerRuntime
	}
	if !isValidComposeProject(project) {
		return "", errInvalidComposeProject
	}
	if !isSafeRemoteDirectory(directory) {
		return "", errInvalidComposeDirectory
	}
	flags := "--tail " + strconv.Itoa(clampContainerTail(tail))
	if timestamps {
		flags += " --timestamps"
	}
	script := "cd " + shellSingleQuote(directory) + " && " +
		runtime + " compose -p " + project + " logs " + flags
	return script, nil
}

func composeLogsCommand(username, runtime, scope, project, directory string, tail int, timestamps bool) (string, error) {
	script, err := composeLogsScript(runtime, project, directory, tail, timestamps)
	if err != nil {
		return "", err
	}
	return containerScopedCommand(username, scope, script), nil
}

// composeReadFileScript prints the first conventional compose file's name on
// its own line followed by the file contents, exiting 2 when none exists.
func composeReadFileScript(directory string) (string, error) {
	if !isSafeRemoteDirectory(directory) {
		return "", errInvalidComposeDirectory
	}
	dir := shellSingleQuote(directory)
	var checks []string
	for _, name := range composeFileNames {
		quotedName := shellSingleQuote(name)
		checks = append(checks, "if [ -f "+dir+"/"+quotedName+" ]; then printf '%s\\n' "+quotedName+"; cat "+dir+"/"+quotedName+"; exit 0; fi")
	}
	return strings.Join(checks, "; ") + "; exit 2", nil
}

func composeReadFileCommand(username, scope, directory string) (string, error) {
	script, err := composeReadFileScript(directory)
	if err != nil {
		return "", err
	}
	return containerScopedCommand(username, scope, script), nil
}

// composeFile is one compose file read from a project directory.
type composeFile struct {
	Name    string
	Content string
}

// parseComposeFileOutput splits the read script's output into its file name
// and contents. The bool is false when no compose file was present.
func parseComposeFileOutput(output string) (composeFile, bool) {
	normalized := strings.ReplaceAll(output, "\r\n", "\n")
	idx := strings.IndexByte(normalized, '\n')
	if idx <= 0 {
		return composeFile{}, false
	}
	name := strings.TrimSpace(normalized[:idx])
	if !isValidComposeFileName(name) {
		return composeFile{}, false
	}
	content := strings.TrimRight(normalized[idx+1:], "\n")
	return composeFile{Name: name, Content: content}, true
}

// composeWriteFileCommand builds the privileged write path for a compose
// file: the content is base64-encoded and decoded inside the scope's shell, so
// a root-owned project folder is written as root without a second elevation.
func composeWriteFileCommand(username, scope, directory, fileName, content string) (string, error) {
	if !isSafeRemoteDirectory(directory) {
		return "", errInvalidComposeDirectory
	}
	if !isValidComposeFileName(fileName) {
		return "", errInvalidComposeFileName
	}
	encoded := base64.StdEncoding.EncodeToString([]byte(content))
	target := shellSingleQuote(strings.TrimSuffix(directory, "/") + "/" + fileName)
	script := "mkdir -p " + shellSingleQuote(directory) +
		" && printf %s " + shellSingleQuote(encoded) + " | base64 -d > " + target
	return containerScopedCommand(username, scope, script), nil
}

// --- images ---

func imagePrunePreview(runtime string, force, allUnused bool) string {
	flags := ""
	if allUnused {
		flags += " -a"
	}
	if force {
		flags += " -f"
	}
	return runtime + " image prune" + flags
}

// imagePruneCounts counts dangling images and unused tagged images in an
// environment.
func imagePruneCounts(env maidcafe.ImageRuntimeListing) (dangling, unusedTagged int) {
	for _, image := range env.Images {
		if image.IsDangling() {
			dangling++
		} else if image.Unused {
			unusedTagged++
		}
	}
	return dangling, unusedTagged
}

// imageUpdateStatus finds the daemon update status for an image's reference.
func imageUpdateStatus(updates *maidcafe.ContainerUpdates, image maidcafe.Image) *maidcafe.ContainerUpdateStatus {
	if updates == nil {
		return nil
	}
	reference := strings.TrimSpace(image.Reference())
	if reference == "" {
		return nil
	}
	for i := range updates.Containers {
		status := &updates.Containers[i]
		if !status.HasUpdate() {
			continue
		}
		if strings.TrimSpace(status.Image) == reference {
			return status
		}
	}
	return nil
}

var (
	errInvalidContainerCommand = containerError("Invalid container command.")
	errInvalidContainerImage   = containerError("Invalid container image.")
	errInvalidComposeProject   = containerError("Invalid compose project name.")
	errInvalidComposeDirectory = containerError("Invalid compose directory.")
	errInvalidComposeFileName  = containerError("Invalid compose file name.")
)
