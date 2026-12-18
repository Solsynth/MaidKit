# Coding agents (`maidagent`)

**Coding agents** lives in the workspace's **home tab** (the non-closeable tab
whose `DashboardTab` id is `dashboard`), as its **Agents** mode beside the
servers dashboard. Tapping the already-selected home tab in the workspace bar
opens a sheet that introduces the other mode and asks before switching; the tab
chip's icon and label follow the active mode. Both modes stay mounted once
visited so drafts, selection and scroll positions survive, and the inactive
mode pauses its polling. `HomeMode` is owned by `homeModeProvider`
(`lib/servers/home_mode.dart`); `openCodingAgents()` selects the home tab and
switches to Agents mode (a split `paneId` still mounts a standalone
`CodingAgentsSessionTab`), while `openDashboard()` returns it to the servers
view. The older built-in Assistant chat tab (`AgentChatSessionTab`, `AgentPage`)
is separate and unchanged. The control-plane layout and workflow take
inspiration from Paseo (`paseo.sh`):

* **Structured native CLI runtime (Paseo-style).** For `claude`, `codex`,
  `opencode`, `pi` and `omp`, MaidKit can drive the CLI directly in native
  headless JSONL streaming mode (`claude -p --output-format stream-json`,
  `codex exec --json`, `opencode run --format json`, `pi/omp --mode json`)
  over local processes or SSH—rendering structured messages, collapsible
  thinking blocks, live expandable tool-call cards, todos and turn token/cost
  metrics while preserving native session/thread ids for `--resume` and real
  `SIGINT` interruption.
* **Periodic streaming with persistence.** For `omp` and `pi`, MaidAgent keeps
  a long-lived `--mode rpc` process per conversation instead of spawning a
  fresh `--mode json -p` process each message. That preserves in-process context,
  captures the native session id for resume, publishes the agent's live slash
  command catalog (`available_commands_update` → composer `/` picker, persisted
  with the conversation), applies live `set_model`/`set_thinking_level` changes,
  sends mid-turn `steer` messages, and aborts with the protocol `abort` command.
  Other structured CLIs still use one-shot JSONL turns.
* **Persisted structured conversations.** Conversations created or resumed in
  MaidAgent are saved per session under
  `<application support>/maidagent_conversations/` (session metadata, model,
  permission mode, provider session id and timeline events). The next app run
  loads them before discovery, normalizes an interrupted `running` turn to
  `idle`, skips duplicate Claude/Codex history discoveries of the same provider
  session, and resumes the native CLI with its saved provider id. Closing a
  session removes its stored file; native tmux sessions keep living on the host
  as before.
* **Resumable history discovery.** On this device, discovery also surfaces
  recent Claude Code (`~/.claude/projects/*/*.jsonl`) and Codex
  (`~/.codex/sessions/*/*/*/rollout-*.jsonl`) sessions so you can inspect
  their structured transcript and resume them directly.
* **Agents home canvas.** The Agents home has no page header or conversation
  sidebar: it opens straight on machine quick-start cards (this device plus
  every non-serial server), ordered by how often a chat was started from each
  (`MaidAgentMachineUsageStore`, persisted in `SharedPreferencesAsync`). Each
  machine remembers the agents used there
  (`MaidAgentMachineAgentsStore`): a new draft preselects the last used agent
  and kicks off its capability probe, the agent picker lists recently/most-used
  agents first, and machine cards show the remembered agent glyphs. One tap on
  a machine opens a new draft conversation as its own workspace tab. Below the
  machine cards sits the full conversation list: search, status filters
  (`All`, `Active`, `Attention`, `Exited`), a pinned shelf, and collapsible host
  groups that nest tracked workspace folders (with quick draft/untrack actions)
  and a scratchpad/other bucket.
* **Each conversation is a workspace tab.** `MaidAgentConversationTab` mounts
  `MaidAgentConversationPage` in the shared workspace tab bar beside terminals
  and other documents; the bar chip carries the conversation title and a
  running spinner. A draft tab is retargeted in place to the launched session's
  id on first send, and the title follows the session/topic updates. Closing a
  working conversation asks first; closing a draft discards it. The app-wide
  `MaidAgentWorkspaceController` keeps scanning, structured streaming and loaded
  history shared between the home canvas and every open conversation tab.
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
historyDir = "/var/lib/maidcafe/agent"
```

The module authenticates with `daemon.agent.secret`, falling back to the
terminal secret and then `metricsSecret`. It exposes one provider-neutral
session API over persistent JSON-RPC (`omp`/`pi`), one-shot structured JSONL
(`claude`/`codex`/`opencode`), ACP (`antigravity`/`agy`, optional `opencode`),
direct PTY attach and tmux drivers. It serves:

### Local device daemon

On this device MaidAgent routes sessions through the local MaidCafe daemon
(default `http://127.0.0.1:8747`) instead of spawning agent CLIs directly.
Settings → Agent → **Local MaidCafe daemon** stores the URL and API secret, or
imports a MaidCafe config file. When nothing is saved yet, MaidKit looks for
`$MAIDCAFE_CONFIG`, `~/.config/maidcafe/config{.local,}.toml`,
`/etc/maidcafe/config.toml`, and a sibling `../MaidCafe/config.local.toml`
(checkout layout), reading `daemon.listen` and the same secret fallback order.
A local daemon `config.local.toml` with `[daemon.agent] enabled = true` and a
`metricsSecret` is enough to pick local sessions up on the next scan. Folder
browsing, `@` path completion, file lists, previews, uploads and Git status all
go through the daemon as well; the local device no longer shells out to list
directories when the daemon is reachable.

| Method | Path | Purpose |
| --- | --- | --- |
| GET | `/api/v1/agent/health` | Module version, tmux availability, backends, agent catalog |
| GET | `/api/v1/agent/capabilities` | Live models/defaults for one agent (`agent`, `cwd`, `refresh`) or all |
| GET | `/api/v1/agent/sessions` | Managed sessions persisted by the daemon |
| POST | `/api/v1/agent/sessions` | Start a session (`agent`, `cwd`, optional `title`/`backend`/`model`/`reasoning_effort`/`permission_mode`; unknown ids need explicit `pty`/`tmux` backend) |
| GET | `/api/v1/agent/sessions/:id` | Session snapshot including model, provider session id and commands |
| GET | `/api/v1/agent/sessions/:id/events` | Buffered events + long-poll (`since`, `wait`); includes session state, commands and HUD |
| GET | `/api/v1/agent/sessions/:id/stream` | SSE stream of those event pages (`since`); one `events` frame per change, `hello` first |
| POST | `/api/v1/agent/sessions/:id/input` | Prompt, `steer`, or `followUp` (`mode`); tmux pastes and optional Enter |
| POST | `/api/v1/agent/sessions/:id/keys` | Whitelisted keys; `C-c`/`Escape` aborts RPC/structured turns |
| POST | `/api/v1/agent/sessions/:id/abort` | Abort the active turn (RPC protocol `abort`, structured SIGINT, tmux C-c) |
| PATCH | `/api/v1/agent/sessions/:id/config` | Update `model`, `reasoning_effort`, `permission_mode`, `title`; RPC processes apply live |
| GET | `/api/v1/agent/sessions/:id/commands` | Live slash-command catalog (omp/pi RPC, persisted with the session) |
| GET | `/api/v1/agent/fs/list` | List one absolute directory for the local folder picker (`path`, `limit`) |
| GET | `/api/v1/agent/fs/complete` | Complete a path prefix against an absolute cwd before a session exists (`cwd`, `path`, `limit`) |
| GET | `/api/v1/agent/sessions/:id/complete` | Path completion inside the session cwd |
| GET | `/api/v1/agent/sessions/:id/preview` | Bounded text/image/binary preview |
| POST | `/api/v1/agent/sessions/:id/files` | Upload a file into the session cwd |
| GET | `/api/v1/agent/sessions/:id/git/status` | Git branch/worktree/changed files with +/- counts |
| GET | `/api/v1/agent/sessions/:id/git/diff` | Unified diff (`path`, `untracked`) |
| DELETE | `/api/v1/agent/sessions/:id` | Close a session and terminate its process/tmux session |
| POST | `/api/v1/agent/hooks` | Create a hook session or append a structured event |

MaidKit consumes the agent event stream over SSE (`/stream`) and reconnects
from its last cursor; the long-poll `/events` route remains for daemons without
the SSE route. Daemon-backed sessions are interactive even without a tmux pane,
because prompts, steering, keys and aborts go through the session API.

A hook event with kind `status` sets the session's reported status (for
example `waiting`), which drives the client's notifications. Hook sessions are
read-only; agent sessions accept the same structured event shape through hooks.
Session metadata and event logs persist under `historyDir`; a running turn is
reported `idle` on reload and its saved provider session id is used to resume.
Session snapshots include a `hud` object with context usage
(`context_used`/`context_window`/`context_ratio`), structured todos, queued
message count and token rate; todo changes also emit a stable `todo:hud` event.

Without a daemon route, the same UI falls back to SSH (live connection) and
this device; with no route at all, the host is reported with a short reason.
