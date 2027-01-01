# MaidKit contributor guidance

Read `docs/architecture.md` before making structural changes.

## Tech stack rules

- Use Material 3 (`ThemeData.useMaterial3`) for standard controls and theming.
- Use `hooks_riverpod` for state management. Prefer `ConsumerWidget` for read-only reactive views and `HookConsumerWidget` only when hooks are needed.
- Keep feature code directly under `lib/<feature>/`; do not introduce deep `presentation`, `domain`, or `data` folders by default.
- Use `auto_route` for navigation. Add route annotations/configuration and regenerate code with `dart run build_runner build`; never edit generated `*.g.dart` or `*.gr.dart` files.
- Store persistent data in Drift and place app-wide schema changes in `lib/data/local/app_database.dart`.
- Use `dartssh2` for SSH behavior. Do not put credentials or private keys in Drift; introduce a secure credential store when authentication is implemented.

## Window and layout rules

- Keep the app wrapped in `MaidKitWindowScaffold`. On desktop the window is borderless and the workspace's single tab bar is the window title bar; `shared/presentation/window_chrome.dart` owns the drag area, window buttons and macOS traffic-light alignment. Do not add a second bar above it.
- Preserve desktop window initialization in `main.dart` when changing startup code.
- The main workspace is one tab shell: `SessionsWorkspace` (`lib/servers/tabs_screen.dart`) renders `terminalTabsProvider` under **one** workspace tab bar. A `WorkspaceTab` is a document that owns its panes and its own `SessionLayout` tree; its panes hold `SessionTab` content instances (the servers dashboard, terminals, file management, file editors, agent chats, assets, projects, MaidCafe cloud, settings). Do not reintroduce a navigation rail, bottom bar, per-pane tab strips, or `AutoTabsRouter`.
- The bar lists tabs, not panes: one entry per workspace tab, printing how many panes it is split into. A split adds a pane to the current tab (`splitSelectedTab`), so the tab keeps its place and the layout ratio is stored per tab. A pane shows exactly one content viewport — no strip of its own — and each pane is one `MaidKitPanel`; the gutter between panels separates panes, so never draw a rule between them. Every tab stays mounted with only the selected one visible, so terminals keep scrollback across switches. The home dashboard tab (`dashboard`) never splits: it is the workspace's floor and the only tab that cannot be closed. Any other split always adds an **empty** pane; nothing is cloned. That pane shows `PaneLauncher` (`lib/servers/pane_launcher.dart`), the session-actions command palette inline and searchable over everything a pane can mount, and every `TerminalTabsNotifier.open*` takes an optional `paneId` so a pick mounts into the pane that asked (a fresh content id, since a tab's id is its bar identity) or opens a workspace tab when none is named. The one entry that skips the launcher is the terminal's context menu *Open File Management*: it calls `openFileManagement(server, splitRight: true)`, which splits the tab to the right of the terminal's pane and mounts the file manager straight into the new pane.
- `AppRouter` owns a single route (`ServerWorkspacePage`). Detail pages opened from a tab are pushed with `TabNavigator.of(context).push(...)` so they stay inside that tab's own stack; never call `context.router.push` from inside the workspace.
- App-level shortcuts live in the window shell, not in the workspace: the tab bar and the terminal are not always the focus owner. Cmd/Ctrl+W closes the focused pane — route it through `TerminalTabsNotifier.closePaneInTab`, which falls through to closing the tab when that pane is the last one, so the close guard can ask before abandoning a running terminal task, a replying agent chat, or a dirty file editor. The workspace tab bar's ✕ still closes its whole tab. A pane's grab handle also closes that pane on middle click.
- Reference `../SolarNetwork/Island/lib/shared/widgets/app_scaffold.dart` when extending window behaviour.

## UI guidelines

- Make the interface quiet, functional, and desktop-oriented. Prefer standard Material 3 components and the Island foundation helpers over custom chrome.
- Use calm theme colors already defined in `app.dart`; do not introduce gradients, glows, glass effects, decorative hero sections, or fake dashboards.
- Avoid oversized rounded corners, pill-heavy navigation, large shadows, and unnecessary cards.
- Keep spacing on a simple 4/8/12/16/24/32 scale. Use borders and contrast for hierarchy rather than effects.
- Do not add a page-level app bar to the tab workspace unless there is a clear product requirement. The window title bar and tab navigation provide the surrounding chrome.
- Keep responsive behavior intentional. The workspace has no rail or bottom bar any more; its breakpoint is the workspace tab bar: below 768 logical pixels only the selected entry keeps its title and the others collapse to their icon (a split tab keeps its pane count), animated rather than snapped.

## Checks

Run formatting, code generation when annotations or Drift schema change, then `flutter analyze` and `flutter test`.

## Release CI

`.github/workflows/build.yml` builds Windows, Linux, and Android on tag pushes
(or a manual run) and uploads them to Solsynth Express. The Windows job also
produces the Inno Setup installer and a Microsoft Store MSIX (`msix_config` in
`pubspec.yaml`, store mode, unsigned for Partner Center). The installer reads
its version from `setup.iss` defines that CI fills from `pubspec.yaml`; the
MSIX is published as `<major>.<minor>.<build>.0` because the Store forbids a
non-zero revision and rejects a package whose full name matches an earlier
submission, so the build number goes into the third component (tag `3.2.0+59`
-> `3.2.59.0`). A manual run can override it with the `msstore_version` input.
A separate `publish-msstore` job uploads that MSIX to Partner Center on tag
pushes (or a manual run with `msstore: draft`/`publish`); the five `MSSTORE_*`
values are repository secrets and a missing one fails the job with a named
error rather than skipping it.

## Native Go port (`next` branch)

The `next` branch adds a native Go implementation of MaidKit on IUF
(`../../IUF`) and its IslandUI blueprint (`blueprints/iui`), alongside the
Flutter app. It is the root Go module `maidkit`:

```sh
gofmt -w .
go vet ./...
go test ./...
go build ./...
```

- `main.go` opens the native-UI window with the IslandUI shell; `iuf.json`
  carries the app identity and icon.
- `internal/vault` owns `.maidkit` SQLite files, PBKDF2/AES-GCM keys and the
  portable archive format, wire-compatible with the Flutter vault; `internal/store`
  persists servers, credentials, snippets, history and workspace snapshots.
- `internal/importx` implements connection JSON/CSV and the FinalShell, XShell,
  SecureCRT, MobaXterm, PuTTY and OpenSSH importers plus the `.mkb` backup.
- `internal/settings` maps every preference key and default from the Flutter app.
- `internal/sshx` dials SSH with passwords, private keys, ssh-agent, proxies and
  jump hosts; `internal/app` builds the IUI pages and attaches sessions to IUF's
  terminal plugin (not MaidTerm). The terminal plugin adds keyword highlights
  and an `OnCommand` hook used for command history.
