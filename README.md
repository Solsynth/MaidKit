# MaidKit

<p align="center">
  <img src="assets/icons/icon-padded.png" width="120" alt="MaidKit Logo">
</p>

<p align="center">
  <b>A calm, cross-platform SSH server manager &amp; operations workspace</b>
</p>

<p align="center">
  <a href="LICENSE.txt"><img src="https://img.shields.io/badge/license-AGPL--3.0-blue" alt="License"></a>
  <a href="https://solsynth.dev/zh/products/maid-kit#download"><img src="https://img.shields.io/badge/download-solsynth.dev-blue" alt="Download"></a>
</p>

<p align="center">
  English · <a href="README_ZH.md">简体中文</a>
</p>

---

MaidKit is a collection of tools built by LittleSheep for acting as a "maid" to your servers. Day-to-day management is **100% SSH-based and non-intrusive**—nothing needs to be installed on your hosts. When you want fleet-wide metrics, alarms, and push notifications, the optional **MaidCafe Cloud** layer adds a lightweight, outbound-only daemon that requires zero open inbound ports.

Built with Flutter and inspired by the [Island](https://github.com/Solsynth/HyperNet.Surface) project's desktop-native design, MaidKit runs across **macOS, Windows, Linux, iOS/iPadOS, Android, and the Web** (browser builds connect via MaidCafe daemons over WebSocket/HTTP—see [docs/WEB_SUPPORT.md](docs/WEB_SUPPORT.md)).

<p align="center">
  <img src="docs/images/dashboard.png" width="760" alt="MaidKit Dashboard">
</p>

---

## Table of Contents

- [Features](#features)
- [Getting Started](#getting-started)
- [Architecture](#architecture)
- [Tech Stack](#tech-stack)
- [Contributing](#contributing)
- [Licensing](#licensing)

---

## Features

### Workspace & Terminal

- **Unified Tab & Split-Pane Workspace**: Browser-style single tab bar with drag-and-drop tabs, split panes, an inline command palette launcher, and automatic workspace layout restoration on relaunch
- **MaidTerm (`libghostty-vt`) & Web `xterm3`**: Fast native terminal rendering on desktop and mobile, with `xterm3` on the web, OSC 52 clipboard sync, keyword highlighting, cursor animation, `Ctrl+Shift` copy/paste/select-all mode, and custom color schemes
- **tmux Control Mode**: Automatically detects running tmux sessions on a host, lets you choose which session to attach, and supports nested splits, pane resizing, and sudo prompt autofill

### Server Management

| Feature | Description |
|---------|-------------|
| **Dashboard** | Live server cards showing status, network/SSH latency, load, memory, uptime, and MaidCafe health score; organize with groups, tags, environment variables, and pinned runtimes or watched processes |
| **Connections** | Connect via SSH, local/remote **Serial** ports, or **MaidCafe**-only routes; supports jump hosts, per-server HTTP CONNECT / SOCKS5 proxies, local/remote port forwarding presets, and an embedded **Tailscale** node (macOS/Linux) |
| **Activity & Processes** | Real-time CPU, memory, network, and disk charts plus a live process manager with process pinning, termination, and daemon-backed history |
| **File Management** | Dual-pane SFTP browser with drag-and-drop transfers (including recursive folder uploads as a single task), built-in syntax-highlighted editor, keyboard shortcuts, and MaidCafe file API support on Web |
| **System & Web Services** | Manage `systemd` units, `nginx` / `Caddy` configs, `crontab` jobs, packages (`apt`, `dnf`, etc.), and firewalls (`UFW`, `firewalld`, `nftables`, `iptables`) |
| **Databases** | Inspect PostgreSQL, MySQL, and MariaDB engines, run logical backups and restores, perform quick maintenance, and manage `pgBackRest` |

### Containers & Projects

- **Docker & Podman**: Start, stop, restart, pause, kill, and remove containers; view live stats, inspect details, tail logs, manage images, and update/recreate containers in one tap
- **Managed Compose Stacks**: Scan and register compose projects with the MaidCafe daemon to update individual stacks—or all stacks on a server—with live streaming output in the shared task terminal (runs on the daemon so it never interrupts if you close the page)
- **Projects Catalog**: Group compose stacks, web servers, and containers into deployment projects with TOML import and export

### MaidCafe & MaidFlow Ecosystem (Optional)

- **[MaidCafe](https://github.com/Solsynth/MaidCafe) Daemon & Cloud**: One-flow SSH setup installs an outbound-only Go daemon (or an SSH `stdio` daemon with no listening port at all) that scores host health locally, streams fleet metrics over SSE, and runs native host operations without opening inbound ports
- **Automation, Logs & Monitoring**: Reusable immutable action scripts, `cron` / `@every` scheduled jobs, container log tailing with regex alerts, image update checks, local alarm thresholds, hot-reloading configuration, and a full audit log
- **Browser Terminal & File API**: Opt-in WebSocket terminal (with NAT cloud relay) and `os.Root`-confined File API (plus `maidkit-priv` for privileged nginx/Caddy configs) so Web builds work without SSH
- **CI/CD with [MaidFlow](https://github.com/Solsynth/MaidFlow)**: Trigger MaidCafe actions directly from GitHub Actions (`Solsynth/MaidFlow@v2`) using scoped cloud credentials in `relay` mode or over an SSH/Tailscale tunnel in `direct` mode, plus push notifications via Firebase (APNs/FCM) and the in-app Metoer feed

### Snippets, AI Agent & Local MCP

- **Snippets**: Create reusable shell scripts and run them across one or more connected servers with live streaming output
- **AI Agent**: Chat with an AI operator (bring your own provider or use Solar Network AI) with model auto-discovery, reasoning effort control, `@` mentions, file/screenshot/log attachments, MCP tools, reusable skills, and an approval review mode before commands execute
- **Local MCP Server**: Expose MaidKit's SSH servers, snippets, and skills to Claude Desktop or any Model Context Protocol client

### Security & Personalization

- **Encrypted Vault**: AES-GCM 256-bit encryption with PBKDF2 (310,000 iterations), biometric unlock, `.mkb` encrypted backups, and optional per-vault encrypted cloud sync via Solar Network
- **Import, Export & Keygen**: Import connections from OpenSSH config and other formats, export configurations, and generate SSH keys or credentials in-app
- **Calm Customization & Updates**: System/light/dark themes, accent colors, workspace backgrounds, English / 简体中文 UI, screen-share privacy mode (hides server addresses), What's New changelog sheet, and Solsynth Express updates (with unattended Windows installer & portable zip builds)

---

## Getting Started

### Downloads

Prebuilt releases for desktop and mobile are available on [solsynth.dev](https://solsynth.dev/zh/products/maid-kit#download).

### Building from Source

#### Prerequisites

- [Flutter SDK](https://flutter.dev) (Dart SDK `^3.12.2`)
- **iOS App Store archives**: Install Zig `0.16.0` for the vendored Ghostty terminal library:
  ```bash
  brew install zig@0.16
  ```
- **Windows**: Install [NASM](https://www.nasm.us) (required by `webcrypto` native assets):
  ```powershell
  winget install NASM.NASM
  ```
- **Linux**: Install desktop build dependencies:
  ```bash
  sudo apt-get update -y
  sudo apt-get install -y \
    ninja-build \
    libgtk-3-dev \
    libayatana-appindicator3-dev \
    keybinder-3.0 \
    libnotify-dev
  ```

#### Run & Build

```bash
# Install dependencies
flutter pub get

# Generate routes and Drift database code (when annotations or schema change)
dart run build_runner build

# Format, analyze, and test
dart format lib test
flutter analyze
flutter test

# Run in debug mode
flutter run

# Build a release bundle
flutter build <platform>
```

<details>
<summary>Platform-specific packaging notes (Linux AppImage &amp; iOS IPA)</summary>

**Linux AppImage**

Pack the x64 release bundle with desktop entry and run helpers into `MaidKit-x86_64.AppImage`:

```bash
flutter build linux
bash buildtools/build-appimage.sh
```

**iOS App Store Archive**

The bundled Ghostty terminal library is compiled from source on iOS so it is linked by Apple's linker and includes `LC_ENCRYPTION_INFO_64`. With `zig@0.16` installed, the build hook selects it automatically:

```bash
flutter clean
flutter pub get
flutter build ipa
```

</details>

---

## Architecture

Features are flat and live directly under `lib/<feature>/`:

- **Riverpod + `flutter_hooks`** for reactive state management
- **`auto_route`** for declarative nested navigation inside workspace tabs
- **Drift** for local SQLite persistence
- **`dartssh2`** for SSH connections, plus HTTP/SSE/WebSocket for MaidCafe daemons
- **`island_ui_foundation`** for the desktop window frame

See [docs/ARCHITECTURE.md](./docs/ARCHITECTURE.md) for the full architecture guide.

---

## Tech Stack

| Layer | Technology |
|-------|------------|
| **Framework** | Flutter with Material 3 |
| **State** | Riverpod + flutter_hooks |
| **Navigation** | auto_route |
| **Database** | Drift (SQLite) |
| **SSH** | dartssh2 |
| **Encryption** | cryptography (AES-GCM, PBKDF2) |
| **Terminal** | MaidTerm (`libghostty-vt`) on native platforms, `xterm3` on Web |
| **Tailscale** | tailscale (embedded node, macOS/Linux) |
| **Ping** | dart_ping |
| **Firebase** | Cloud Messaging push (APNs/FCM), Analytics |
| **Updates** | solsynth_express |
| **MCP** | Model Context Protocol client + local server |
| **Desktop** | window_manager + island_ui_foundation |

---

## Contributing

Contributions are welcome! Please read our [Code of Conduct](./CODE_OF_CONDUCT.md) and feel free to submit issues or pull requests.

---

## Licensing

This project is licensed under the GNU Affero General Public License v3.0 (AGPL-3.0).

If you deploy an instance, fork this project, or redistribute modified versions of this software, you must comply with the AGPL-3.0 license terms, including:

- Including a copy of the original license
- Preserving existing copyright notices and attribution
- Clearly stating any modifications you made
- Providing corresponding source code to users interacting with the service over a network

Original authorship and copyright attribution to LittleSheep, Solsynth, and this project's contributors must be retained where applicable.

Please note that the AGPL-3.0 license applies to the software source code only. Certain assets, logos, icons, branding materials, and trademarks may be licensed separately and are not automatically covered under the same terms.

See [LICENSE.txt](./LICENSE.txt) for the full license text.

---

<p align="center">
  Made by LittleSheep with ❤️
</p>
