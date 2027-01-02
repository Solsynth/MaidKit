# MaidKit contributor guidance

Read `docs/ARCHITECTURE.md` before making structural changes.

MaidKit is a native Go desktop application built on IUF and its IslandUI
blueprint (IUI). It is the root Go module `maidkit`.

## Layout

- `main.go` opens the native-UI window with the IslandUI shell; `iuf.json`
  carries the app identity and icon.
- `internal/vault` owns `.maidkit` SQLite files, PBKDF2/AES-GCM keys and the
  portable archive format; `internal/store` persists servers, credentials,
  snippets, history and workspace snapshots.
- `internal/importx` implements connection JSON/CSV and the FinalShell, XShell,
  SecureCRT, MobaXterm, PuTTY and OpenSSH importers plus the `.mkb` backup.
- `internal/settings` maps every preference key and default.
- `internal/sshx` dials SSH with passwords, private keys, ssh-agent, proxies and
  jump hosts; `internal/app` builds the IUI pages and attaches sessions to IUF's
  terminal plugin. The terminal plugin adds keyword highlights and an `OnCommand`
  hook used for command history.
- Other packages live flat under `internal/`: `agent`, `cloud`, `localmcp`,
  `maidcafe`, `model`, `serial`, `sqlutil`, `tailscale`, `termx`, `update`.
- Shared fonts, icons and translations are embedded from `assets/`.

## Checks

```sh
gofmt -w .
go vet ./...
go test ./...
go build ./...
```

## Guidelines

- Keep the interface quiet, functional, and desktop-oriented. Prefer standard
  IslandUI (IUI) components and existing theme tokens over custom chrome.
- Use calm colors already defined in the app; avoid gradients, glows, glass
  effects, decorative hero sections, and fake dashboards.
- Keep spacing on a simple 4/8/12/16/24/32 scale. Use borders and contrast for
  hierarchy rather than effects.
- Store persistent data through `internal/store` and `internal/vault`; do not
  write vault or credential data anywhere else.
- Keep the IUF dependency pointed at `../../IUF` through the `replace` directive
  in `go.mod` unless the whole checkout layout changes.
