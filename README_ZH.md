# MaidKit

<p align="center">
  <img src="assets/icons/icon-padded.png" width="120" alt="MaidKit Logo">
</p>

<p align="center">
  <b>一款安静、跨平台的 SSH 服务器管理与运维工作区</b>
</p>

<p align="center">
  <a href="LICENSE.txt"><img src="https://img.shields.io/badge/license-AGPL--3.0-blue" alt="License"></a>
  <a href="https://solsynth.dev/zh/products/maid-kit#download"><img src="https://img.shields.io/badge/download-solsynth.dev-blue" alt="Download"></a>
</p>

<p align="center">
  <a href="README.md">English</a> · 简体中文
</p>

---

MaidKit 是小羊在给服务器当“女仆”（日常运维）时打造的工具合集。日常管理 **100% 基于 SSH 且完全非侵入**——无需在服务器上安装任何额外软件。当你需要集群指标、告警与推送通知时，可选的 **MaidCafe Cloud** 层会提供一个轻量、仅主动外连的守护进程，无需开放任何入站端口。

MaidKit 基于 Flutter 构建，汲取了 [Island](https://github.com/Solsynth/HyperNet.Surface) 项目的桌面原生设计理念，现已支持 **macOS、Windows、Linux、iOS/iPadOS、Android 与 Web**（浏览器版本通过 WebSocket/HTTP 连接 MaidCafe 守护进程，详见 [docs/WEB_SUPPORT.md](docs/WEB_SUPPORT.md)）。

<p align="center">
  <img src="docs/images/dashboard.png" width="760" alt="MaidKit 仪表盘界面">
</p>

---

## 目录

- [功能特性](#功能特性)
- [快速开始](#快速开始)
- [架构](#架构)
- [技术栈](#技术栈)
- [贡献](#贡献)
- [许可证](#许可证)

---

## 功能特性

### 工作区与终端

- **统一标签页与分屏工作区**：浏览器风格的单一顶部标签栏，支持拖拽标签页、自由分屏、内置命令面板启动器，并在重启后自动恢复工作区布局
- **MaidTerm（`libghostty-vt`）与 Web `xterm3`**：原生平台采用高性能终端渲染，Web 端使用 `xterm3`，支持 OSC 52 剪贴板同步、关键词高亮、光标动画、`Ctrl+Shift` 复制/粘贴/全选模式与自定义配色方案
- **tmux 控制模式**：自动探测主机上运行中的 tmux 会话，支持选择挂载目标、嵌套分屏、窗格尺寸调整以及 sudo 密码自动填充

### 服务器管理

| 功能 | 说明 |
|------|------|
| **仪表盘** | 实时展示服务器状态、网络/SSH 延迟、负载、内存、运行时间与 MaidCafe 健康评分；支持分组、标签、环境变量，以及固定运行时与关注进程 |
| **连接方式** | 支持 SSH、本地/远程 **串口（Serial）** 与纯 **MaidCafe** 路由；支持跳板机、单服务器 HTTP CONNECT / SOCKS5 代理、本地/远程端口转发预设，以及内置 **Tailscale** 节点（macOS/Linux） |
| **活动与进程** | 实时 CPU、内存、网络与磁盘性能图表，搭配支持固定监控、终止进程与守护进程历史数据的进程管理器 |
| **文件管理** | 双窗格 SFTP 浏览器，支持拖拽传输（含文件夹递归上传为单条传输任务）、内置语法高亮编辑器、键盘快捷键，以及 Web 端通过 MaidCafe 文件 API 访问 |
| **系统与 Web 服务** | 管理 `systemd` 单元、`nginx` / `Caddy` 配置、`crontab` 定时任务、软件包（`apt`、`dnf` 等）与防火墙（`UFW`、`firewalld`、`nftables`、`iptables`） |
| **数据库** | 巡检 PostgreSQL、MySQL 与 MariaDB 引擎，执行逻辑备份与恢复、快速维护以及 `pgBackRest` 管理 |

### 容器与项目

- **Docker 与 Podman**：启动、停止、重启、暂停、终止与删除容器；查看实时资源占用、检查详情、跟踪日志、管理镜像，并支持一键更新与重建容器
- **托管 Compose 栈**：扫描并将主机上的 Compose 项目交由 MaidCafe 守护进程管理，支持更新单个栈或服务器上的全部托管栈，并在共享任务终端中实时流式输出（任务运行在守护进程上，关闭页面也不会中断）
- **项目目录**：将 Compose 堆栈、Web 服务与容器编组为部署项目，支持 TOML 格式导入与导出

### MaidCafe 与 MaidFlow 生态（可选）

- **[MaidCafe](https://github.com/Solsynth/MaidCafe) 守护进程与云端**：通过 SSH 一键安装仅主动外连的 Go 守护进程（或完全不监听端口的 SSH `stdio` 模式），在本地计算主机健康评分、经由 SSE 实时推送集群指标并远程执行原生主机操作，无需开放任何入站端口
- **自动化、日志与监控**：可复用的不可变操作脚本、`cron` / `@every` 定时任务、容器日志跟踪与正则告警、镜像更新检查、本地告警阈值、配置热重载及完整审计日志
- **浏览器终端与文件 API**：可选开启的 WebSocket 终端（支持 NAT 云端中继）与受 `os.Root` 限制的文件 API（配合 `maidkit-priv` 修改 nginx/Caddy 等特权配置），让 Web 版无需 SSH 即可完整运维
- **结合 [MaidFlow](https://github.com/Solsynth/MaidFlow) 的 CI/CD 集成**：通过 GitHub Action（`Solsynth/MaidFlow@v2`）在流水线中触发守护进程操作——支持使用限定作用域的云端凭据走 `relay` 中继模式，或经由 SSH/Tailscale 隧道走 `direct` 直连模式；同时支持 Firebase（APNs/FCM）推送通知与应用内 Metoer 信息流

### 脚本片段、AI Agent 与本地 MCP

- **脚本片段**：创建可复用的 Shell 脚本，在单台或多台已连接服务器上批量执行并实时查看流式输出
- **AI Agent**：与可执行服务器工具的 AI 助手对话（支持自带模型提供商或使用 Solar Network AI），支持模型自动发现、推理强度调节、`@` 提及、附带文件/截图/日志、MCP 工具、可复用技能，以及执行前的审批（审查模式）
- **本地 MCP 服务器**：通过本地 Model Context Protocol 服务器将 MaidKit 的 SSH 服务器、脚本片段与技能暴露给 Claude Desktop 或任意 MCP 客户端

### 安全与个性化

- **加密凭证库**：采用 AES-GCM 256 位加密与 PBKDF2（310,000 次迭代），支持生物识别解锁、`.mkb` 加密备份归档，以及基于 Solar Network 的按凭证库加密云同步
- **导入导出与密钥生成**：支持从 OpenSSH 配置等格式导入连接、导出连接配置，以及在应用内生成 SSH 密钥与凭据
- **克制的个性化与更新**：系统/浅色/深色主题、强调色、工作区背景图、简体中文 / English 双语、屏幕共享隐私模式（隐藏服务器地址）、版本更新日志弹窗（What's New），以及基于 Solsynth Express 的应用内更新（含 Windows 无人值守安装程序与便携版压缩包）

---

## 快速开始

### 下载安装

桌面端与移动端预构建版本可在 [solsynth.dev](https://solsynth.dev/zh/products/maid-kit#download) 下载。

### 从源码构建

#### 前置条件

- 已安装 [Flutter SDK](https://flutter.dev)（Dart SDK `^3.12.2`）
- **iOS App Store 归档**：安装 Zig `0.16.0` 以编译内置 Ghostty 终端库：
  ```bash
  brew install zig@0.16
  ```
- **Windows**：安装 [NASM](https://www.nasm.us)（`webcrypto` 原生资源所需）：
  ```powershell
  winget install NASM.NASM
  ```
- **Linux**：安装桌面构建依赖：
  ```bash
  sudo apt-get update -y
  sudo apt-get install -y \
    ninja-build \
    libgtk-3-dev \
    libayatana-appindicator3-dev \
    keybinder-3.0 \
    libnotify-dev
  ```

#### 运行与构建

```bash
# 安装依赖
flutter pub get

# 修改路由注解或 Drift 数据库结构后生成代码
dart run build_runner build

# 格式化、代码检查与测试
dart format lib test
flutter analyze
flutter test

# 调试模式运行
flutter run

# 构建发布版本
flutter build <platform>
```

<details>
<summary>平台打包说明（Linux AppImage 与 iOS IPA）</summary>

**Linux AppImage**

将 x64 发布包与桌面入口和运行辅助文件打包为 `MaidKit-x86_64.AppImage`：

```bash
flutter build linux
bash buildtools/build-appimage.sh
```

**iOS App Store 归档**

内置 Ghostty 终端库会在 iOS 上从源码编译，由 Apple 链接器链接并包含 `LC_ENCRYPTION_INFO_64` 加密元数据。安装 `zig@0.16` 后，构建 hook 会自动选用：

```bash
flutter clean
flutter pub get
flutter build ipa
```

</details>

---

## 架构

功能模块扁平化组织，直接位于 `lib/<feature>/` 下：

- **Riverpod + `flutter_hooks`** 负责响应式状态管理
- **`auto_route`** 负责工作区标签页内的声明式嵌套导航
- **Drift** 负责本地 SQLite 持久化
- **`dartssh2`** 负责 SSH 连接，MaidCafe 守护进程则通过 HTTP/SSE/WebSocket 通信
- **`island_ui_foundation`** 提供桌面端窗口框架

完整架构说明请参见 [docs/ARCHITECTURE.md](./docs/ARCHITECTURE.md)。

---

## 技术栈

| 层级 | 技术 |
|------|------|
| **框架** | Flutter + Material 3 |
| **状态管理** | Riverpod + flutter_hooks |
| **路由** | auto_route |
| **数据库** | Drift (SQLite) |
| **SSH** | dartssh2 |
| **加密** | cryptography (AES-GCM, PBKDF2) |
| **终端** | 原生端 MaidTerm（`libghostty-vt`），Web 端 `xterm3` |
| **Tailscale** | tailscale（内置节点，macOS/Linux） |
| **Ping** | dart_ping |
| **Firebase** | 云消息推送（APNs/FCM）、Analytics |
| **更新** | solsynth_express |
| **MCP** | Model Context Protocol 客户端 + 本地服务器 |
| **桌面端** | window_manager + island_ui_foundation |

---

## 贡献

欢迎各种形式的贡献！参与前请阅读我们的[行为准则](./CODE_OF_CONDUCT.md)，并随时提交 Issue 或 Pull Request。

---

## 许可证

本项目基于 GNU Affero General Public License v3.0 (AGPL-3.0) 许可证发布。

如果你部署本软件的实例、分叉本项目，或重新分发本软件的修改版本，你必须遵守 AGPL-3.0 许可证条款，包括：

- 包含原始许可证的副本
- 保留现有的版权声明和署名
- 清楚地说明你所做的任何修改
- 为通过网络与服务交互的用户提供相应的源代码

在适用情况下，必须保留对 LittleSheep、Solsynth 以及本项目贡献者的原始作者身份和版权归属。

请注意，AGPL-3.0 许可证仅适用于软件源代码。某些资产、Logo、图标、品牌材料和商标可能单独许可，并不自动受相同条款约束。

完整的许可证文本请参见 [LICENSE.txt](./LICENSE.txt)。

---

<p align="center">
  由 LittleSheep + ❤️ 打造
</p>
