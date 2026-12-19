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

* **Daemon-driven agents.** Every coding-agent session is started, observed and
  controlled through the server's MaidCafe daemon `maidagent` module; MaidKit
  opens no SSH session for agent work. The daemon drives each agent with its
  own backend — persistent JSON-RPC for `pi`/`omp`, structured JSONL for
  `claude`/`codex`/`opencode`, ACP for `antigravity`, or a PTY/tmux terminal —
  and MaidKit renders the normalized event stream: structured messages,
  collapsible thinking blocks, expandable tool-call cards, todos, token/cost
  metrics, and terminal snapshots for TUI backends.
* **Periodic streaming with persistence.** For `omp` and `pi`, the daemon keeps
  a long-lived `--mode rpc` process per conversation. That preserves in-process
  context, captures the native session id for resume, publishes the agent's
  live slash command catalog (`available_commands_update` → composer `/`
  picker), applies live `set_model`/`set_thinking_level` changes, sends
  mid-turn `steer` messages, and aborts with the protocol `abort` command.
  Other structured CLIs still use one-shot JSONL turns.
* **Persisted structured conversations.** The daemon persists session metadata
  and event logs under its configured `historyDir`; a running turn is reported
  `idle` on daemon reload and its saved provider session id is used to resume.
  Closing a session removes its stored history and ends its process/tmux
  session.
* **Agents home canvas.** The Agents home has no page header or conversation
  sidebar: it opens straight on server quick-start cards (every non-serial
  server), ordered by how often a chat was started from each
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
  `MaidAgentWorkspaceController` keeps scanning and event streaming shared
  between the home canvas and every open conversation tab.
* **Isolated Git worktrees.** Starting a new agent can run directly in a project
  directory or create a sibling Git worktree on a new/existing branch, with an
  optional opening prompt. Because the daemon has no exec request, the
  worktree is created by running `git worktree add` in one daemon terminal
  session.
* **Unified session workspace.** Switch between **Session** (live terminal +
  structured event timeline), **Changes** (built-in Git diff viewer with
  staged/unstaged/untracked files, +/- counts, `@path` mentions and quick review
  prompts), and **Files** (working-directory browser with preview and upload)
  while keeping the composer docked below.
* **Contextual quick actions.** Surface one-click Approve/Deny/Continue/Review
  chips when an agent is waiting or idle, alongside a toggleable hardware key
  deck.

## What it drives

The daemon module recognises `codex`, `claude` (Claude Code), `antigravity`,
`opencode`, `pi` and `omp` (Oh My Pi) from their executable, argv hints, the
pane's process tree and the pane title. Detection is terminal-first, so every
TUI agent works even without a structured event protocol.

* **Discovery.** Daemons answer `GET /api/v1/agent/sessions`; no SSH scan runs.
  Managed sessions (started by `maidagent` or backed by a persisted daemon
  session) are listed; sessions outside tmux stay read-only.
* **Status.** A session's status comes from the daemon: `exited` when the pane
  is dead, `idle` after 10 s of silence (the TUI "needs you" signal), `running`
  otherwise; structured adapters report `waiting` through a `status` hook
  event. A status watcher kept alive by the agent pane scans every 20 s and
  raises a system notification when a session turns `waiting`, `idle` or
  `exited` while the user has left the app (window unfocused, like the
  terminal adapters); `idle` re-notifies at most once every two minutes, and
  a dead managed tmux session stays visible as exited.
* **Live output.** The daemon watches a tmux pane at
  `daemon.agent.captureInterval` (300 ms default) and emits terminal snapshots
  as events; MaidKit follows the session's event stream over SSE (or the
  long-poll fallback).
* **Input and keys.** Prompts, steering, whitelisted keys and aborts go
  through the daemon session API; a tmux backend pastes through `tmux
  load-buffer`/`paste-buffer`, while structured backends receive JSON over
  their control channel.
* **Images.** The client parses iTerm2 OSC 1337 inline images, Kitty graphics
  APC chunks and tmux DCS passthrough from terminal snapshots, and renders
  hook-supplied images. Oh My Pi is marked as image-capable.
* **Structured events.** `POST /api/v1/agent/hooks` appends message/tool/image
  events to a hook session (or to an existing tmux session); the daemon
  normalizes each backend's protocol into the same event stream.
* **Files.** The composer supports file picker, drag-and-drop and paste-as-file
  uploads into the session working directory, `@`/`/` path autocomplete, and a
  file browser with text and image preview. All of it goes through the daemon's
  agent file routes; paths are confined to the session working directory.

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

### Running the daemon on this machine

MaidAgent has no dedicated local host: every session belongs to a saved
server. To work on the machine running MaidKit, run the MaidCafe daemon locally
and add it as a normal **MaidCafe daemon** server with the loopback endpoint
(for example `http://127.0.0.1:8747`) and its API secret
(`daemon.agent.secret`, then `daemon.terminal.secret`, then
`daemon.metricsSecret` from its config). A `maidcafe` server row has no SSH
transport, so its endpoint is dialed directly even when it is loopback. Folder
browsing, `@` path completion, file lists, previews, uploads, Git status and
worktree creation all go through that daemon route.

| Method | Path | Purpose |
| --- | --- | --- |
| GET | `/api/v1/agent/health` | Module version, tmux availability, backends, agent catalog |
| GET | `/api/v1/agent/capabilities` | Live models/defaults for one agent (`agent`, `cwd`, `refresh`) or all |
| GET | `/api/v1/agent/sessions` | Managed sessions persisted by the daemon |
| POST | `/api/v1/agent/sessions` | Start a session (`agent`, `cwd`, optional `title`/`backend`/`model`/`reasoning_effort`/`permission_mode`/`create_directory_if_missing`; unknown ids need explicit `pty`/`tmux` backend) |
| GET | `/api/v1/agent/sessions/:id` | Session snapshot including model, provider session id and commands |
| GET | `/api/v1/agent/sessions/:id/events` | Buffered events + long-poll (`since`, `wait`); includes session state, commands and HUD |
| GET | `/api/v1/agent/sessions/:id/stream` | SSE stream of those event pages (`since`); one `events` frame per change, `hello` first |
| POST | `/api/v1/agent/sessions/:id/input` | Prompt, `steer`, or `followUp` (`mode`); tmux pastes and optional Enter |
| POST | `/api/v1/agent/sessions/:id/keys` | Whitelisted keys; `C-c`/`Escape` aborts RPC/structured turns |
| POST | `/api/v1/agent/sessions/:id/abort` | Abort the active turn (RPC protocol `abort`, structured SIGINT, tmux C-c) |
| PATCH | `/api/v1/agent/sessions/:id/config` | Update `model`, `reasoning_effort`, `permission_mode`, `title`; RPC processes apply live |
| GET | `/api/v1/agent/sessions/:id/commands` | Live slash-command catalog (omp/pi RPC, persisted with the session) |
| GET | `/api/v1/agent/fs/list` | List one absolute directory for the server folder picker (`path`, `limit`) |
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

A server needs a reachable MaidCafe daemon with the `daemon.agent` module
enabled to run coding agents. Without a daemon route, the host is reported with
a short reason and no agent operation falls back to SSH.
