# MaidKit architecture

MaidKit is a native Go desktop SSH server manager built on IUF (Island UI
Framework) and its IslandUI blueprint (IUI). The root module is `maidkit`.

## Entry point

`main.go` starts `iuf.App`, resolves the user data directory (or
`MAIDKIT_DATA_DIR`), creates `app.New(...)` and opens the single IUI window.
The app identity, icon and platform metadata live in `iuf.json`.

## Packages

| Package | Responsibility |
| --- | --- |
| `internal/app` | IUI pages, state, workspace panes, terminal integration and UI actions |
| `internal/vault` | `.maidkit` SQLite files, PBKDF2/AES-GCM keys and portable archives |
| `internal/store` | Servers, credentials, snippets, history and workspace snapshots |
| `internal/model` | Shared data models and JSON column helpers |
| `internal/settings` | Preference keys, defaults and themes |
| `internal/sshx` | SSH dialing with passwords, keys, ssh-agent, proxies and jump hosts |
| `internal/importx` | Connection importers/exporters and `.mkb` backups |
| `internal/maidcafe` | MaidCafe daemon client, installation, containers, terminals and actions |
| `internal/cloud` | Solar Network cloud sign-in, sync, billing and MaidCafe relay |
| `internal/agent` | AI agent client, conversations, tools, tokens and attachments |
| `internal/localmcp` | Local Model Context Protocol server |
| `internal/serial` | Local and remote serial port connections |
| `internal/tailscale` | Embedded Tailscale node integration |
| `internal/termx` | Terminal helpers shared with the IUF terminal plugin |
| `internal/update` | In-app update checks and installation |
| `internal/sqlutil` | Small SQLite helper utilities |
| `assets` | Embedded fonts, icons and localization files |

## Terminal and UI

`internal/app` builds the IUI view tree and attaches terminal sessions to IUF's
terminal plugin. The plugin provides rendering, keyword highlighting and the
`OnCommand` hook used for command history. The workspace keeps its tab/panes
model in the app package and restores saved layouts from `internal/store`.

## Data and security

Vault files use SQLite with AES-GCM encrypted payloads and PBKDF2-derived keys.
The portable `.mkb` archive format is wire-compatible with the earlier Flutter
implementation. Credentials and private keys stay inside the vault; they are
never stored in plain settings or workspace snapshots.

Cloud sync relies on device-held keys so the service relays encrypted payloads
without reading server addresses, credentials, scripts or deployment data. See
`docs/cloud_sync_design.md` for the protocol design.
