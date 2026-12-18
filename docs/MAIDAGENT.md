# Coding agents (`maidagent`)

**Coding agents** is a dedicated workspace tab (`CodingAgentsSessionTab`,
opened via `TerminalTabsNotifier.openCodingAgents` and listed in `PaneLauncher`
and the command palette), separate from the built-in Assistant chat tab. Its
control-plane layout and workflow take inspiration from Paseo (`paseo.sh`):

* **Structured native CLI runtime (Paseo-style).** For `claude`, `codex`,
  `opencode`, `pi` and `omp`, MaidKit can drive the CLI directly in native
  headless JSONL streaming mode (`claude -p --output-format stream-json`,
  `codex exec --json`, `opencode run --format json`, `pi/omp --mode json`)
  over local processes or SSH—rendering structured messages, collapsible
  thinking blocks, live expandable tool-call cards, todos and turn token/cost
  metrics while preserving native session/thread ids for `--resume` and real
  `SIGINT` interruption.
* **Resumable history discovery.** On this device, discovery also surfaces
  recent Claude Code (`~/.claude/projects/*/*.jsonl`) and Codex
  (`~/.codex/sessions/*/*/*/rollout-*.jsonl`) sessions so you can inspect
  their structured transcript and resume them directly.
* **Status-first sidebar.** Filter sessions by `All`, `Active`, `Attention`
  (waiting/idle) or `Exited`, pin active sessions to a top shelf, collapse host
  groups, and launch directly on a chosen host.
* **Isolated Git worktrees.** Starting a new agent can run directly in a project
  directory or create a sibling Git worktree on a new/existing branch, with an
  optional opening prompt.
* **Unified session workspace.** Switch between **Session** (live terminal +
  structured event timeline), **Changes** (built-in Git diff viewer with
  staged/unstaged/untracked files, +/- counts, `@path` mentions and quick review
  prompts), and **Files** (working-directory browser with preview and upload)
  while keeping the composer docked below.
* **Contextual quick actions.** Surface one-click Approve/Deny/Continue/Review
  chips when an agent is waiting or idle, alongside a toggleable hardware key
  deck.

## What it drives

The module recognises `codex`, `claude` (Claude Code), `antigravity`,
`opencode`, `pi` and `omp` (Oh My Pi) from their executable, argv hints, the
pane's process tree and the pane title. Detection is terminal-first, so every
TUI agent works even without a structured event protocol.

* **Discovery.** Local hosts scan `tmux list-panes` plus one process table
  snapshot; SSH hosts do the same in one remote command; daemons answer
  `GET /api/v1/agent/sessions`. Agents running outside tmux are listed
  read-only.
* **Status.** A session's status is inferred from the pane row: `exited` when
  the pane is dead, `idle` after 10 s of silence (the TUI "needs you" signal),
  `running` otherwise; structured adapters report `waiting` through a `status`
  hook event. A status watcher kept alive by the agent pane scans every 20 s
  and raises a system notification when a session turns `waiting`, `idle` or
  `exited` while the user has left the app (window unfocused, like the
  terminal adapters); `idle` re-notifies at most once every two minutes, and
  a dead managed tmux session stays visible as exited.
* **Live output.** A daemon watches a selected tmux pane at
  `daemon.agent.captureInterval` (300 ms default) and serves changes over a
  long-poll; SSH/local selections capture the pane every 450 ms. Only the
  selected session is watched.
* **Input and keys.** Text is pasted through `tmux load-buffer`/`paste-buffer`
  (immune to shell quoting), followed by Enter; the key deck sends whitelisted
  tmux key names (`Escape`, `Tab`, arrows, `C-c`, …).
* **Images.** The client parses iTerm2 OSC 1337 inline images, Kitty graphics
  APC chunks and tmux DCS passthrough from terminal snapshots, and renders
  hook-supplied images. Oh My Pi is marked as image-capable.
* **Structured events.** `POST /api/v1/agent/hooks` appends message/tool/image
  events to a hook session (or to an existing tmux session). The client also
  understands Claude Code and Codex JSONL session records.
* **Files.** The composer supports file picker, drag-and-drop and paste-as-file
  uploads into the session working directory, `@`/`/` path autocomplete, and a
  file browser with text and image preview. Paths are confined to the session
  working directory.

## MaidCafe daemon module

Enable it in `/etc/maidcafe/config.toml`:

```toml
[daemon.agent]
enabled = true
# secret = "optional dedicated credential"
# user = "deploy"
# cwd = "/srv/app"
# allowedAgents = ["codex", "claude", "antigravity", "opencode", "pi", "omp"]
maxSessions = 8
captureInterval = "300ms"
```

The module authenticates with `daemon.agent.secret`, falling back to the
terminal secret and then `metricsSecret`. It serves:

| Method | Path | Purpose |
| --- | --- | --- |
| GET | `/api/v1/agent/health` | Module version, tmux availability, catalog |
| GET | `/api/v1/agent/sessions` | Discovered tmux/process and hook sessions |
| POST | `/api/v1/agent/sessions` | Start a managed agent in `maidagent-*` tmux session |
| GET | `/api/v1/agent/sessions/:id/events` | Buffered events + long-poll (`since`, `wait`) |
| POST | `/api/v1/agent/sessions/:id/input` | Paste text (and optional Enter) |
| POST | `/api/v1/agent/sessions/:id/keys` | Whitelisted tmux keys |
| GET | `/api/v1/agent/sessions/:id/complete` | Path completion inside the session cwd |
| GET | `/api/v1/agent/sessions/:id/preview` | Bounded text/image/binary preview |
| POST | `/api/v1/agent/sessions/:id/files` | Upload a file into the session cwd |
| DELETE | `/api/v1/agent/sessions/:id` | Close a managed or hook session |
| POST | `/api/v1/agent/hooks` | Create a hook session or append a structured event |

A hook event with kind `status` sets the session's reported status (for
example `waiting`), which drives the client's notifications.

Without a daemon route, the same UI falls back to SSH (live connection) and
this device; with no route at all, the host is reported with a short reason.
