[简体中文](README.md) | English

<div align="center">
  <img src="frontend/icon/ding.png" width="240" alt="ding-ssh application icon">
  <h1>ding-ssh</h1>
  <p><strong>SSH terminals, SFTP, tunnels, and local shells in one workspace.</strong></p>
</div>

[![CI](https://github.com/FunkyPantsSa/ding-ssh/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/FunkyPantsSa/ding-ssh/actions/workflows/ci.yml)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)

**ding-ssh** is an SSH workstation built with Go, Wails v3, and Vue 3. The desktop app keeps connections, terminals, files, and remote status in one window, with data stored locally. A separate Linux server provides an authenticated browser workspace. Desktop debug mode also exposes HTTP, SSE, and MCP interfaces for explicitly authorized scripts and AI clients.

`main` is the stable branch; `dev` is for ongoing development. Download versioned packages from [GitHub Releases](https://github.com/FunkyPantsSa/ding-ssh/releases) and see [CHANGELOG](CHANGELOG.md) for version history.

## Contents

- [Features](#features)
- [Installation and first connection](#installation-and-first-connection)
- [Sudo password assistant](#sudo-password-assistant)
- [Resource and performance monitoring](#resource-and-performance-monitoring)
- [Browser server mode](#browser-server-mode)
- [MCP and automation](#mcp-and-automation)
- [Data and security](#data-and-security)
- [Keyboard shortcuts](#keyboard-shortcuts)
- [Development and tests](#development-and-tests)
- [Project layout](#project-layout)
- [CI and releases](#ci-and-releases)
- [Documentation and license](#documentation-and-license)

## Features

| Area | Current capabilities |
| --- | --- |
| Serial connections | Local desktop serial ports, temporary sessions, saved profiles, quick connect, split terminals, and manual reopen |
| SSH connections | Password, private key, SSH Agent, and automatic authentication; connection progress, keepalive, reconnect, host fingerprint confirmation; up to 5 saved jump hosts and JumpServer mode |
| Session management | Nested groups, search, drag to group, duplicate configurations; OpenSSH Config import preview with skip, copy, overwrite, and field differences |
| Terminal workspace | Tabs, horizontal/vertical splits, drag to split, terminal search, WebGL with fallback; completion, local command history, and a global command palette |
| SFTP | Upload/download files and directories, drag to upload, rename, delete, create directories, transfer progress/cancel, rate limits; bidirectional terminal/file-panel directory sync; Zmodem (rz/sz) support |
| Tunnels | Local and remote forwarding, dynamic SOCKS5, reverse SOCKS5; start, stop, restart, and edit |
| Local terminals | Windows PowerShell / cmd, macOS zsh / bash, Linux shells through native PTYs |
| Sudo assistant | Per-server opt-in; recognizes `sudo -i` / `sudo -s` prompts and shows a cursor-adjacent password popover with a configurable countdown and manual entry |
| Monitoring | Remote CPU, memory, disk, network, and process information; a separate application performance page with process usage, runtime state, and 5-minute trends |
| Appearance and language | Theme palettes, custom ANSI colors, backgrounds, fonts, materials, scaling; live switching between Simplified Chinese and English |
| Data and updates | Encrypted credentials, optional master password, encrypted `.dingpack` import/export; desktop `main` / `dev` update channels, download verification, and installation |
| Browser mode | Standalone Linux amd64 server, administrator login, browser terminals and file transfers; separate data directory, no GTK or desktop window dependency |
| Automation | Desktop debug HTTP API, SSE, MCP, and a standalone stdio bridge; capability switches, client scopes, native approval, and optional persistent audit |

Browser and desktop modes have different permissions, file access, and authentication options; see [Browser server mode](#browser-server-mode).

## Installation and first connection

### Downloads

Versioned releases include these packages and `SHA256SUMS.txt`:

| Platform | Package |
| --- | --- |
| macOS Apple Silicon | `ding-ssh-<version>-macos-arm64.dmg` / `.app.zip` |
| Windows x64 | `ding-ssh-<version>-windows-amd64-setup.exe` / `.zip` |
| Linux x64 desktop | `.AppImage` / `.deb` / `.tar.gz` |
| Linux x64 server | `ding-ssh-server-<version>-linux-amd64.tar.gz` |

The current release workflow does not produce macOS Intel packages; build from source on an Intel Mac. macOS packages are ad-hoc signed and not notarized: use Finder's right-click → Open on first launch. Linux desktop builds require GTK3 and WebKitGTK 4.1 (declared by the `.deb` package); the server does not. Windows requires the WebView2 runtime.

The Windows installer supports a custom directory and provides an uninstall entry. Updates to protected directories request UAC elevation through a separate installation helper; cancelling keeps the existing version. User data is stored separately from the installation.

### First connection

1. Open **Session management → New session** and choose SSH. Enter a name, address, port, and username.
2. Choose password, private key, SSH Agent, or automatic authentication; optionally configure a group, jump hosts, and saved credentials.
3. On first connection, verify the SHA256 host fingerprint through a trusted channel before choosing Trust and connect. A changed host key interrupts the connection and requires confirmation.
4. Double-click the server to open a terminal. Use the right panel for SFTP and remote status; expand connection progress to diagnose a slow connection.
5. Adjust themes, language, fonts, close confirmations, and the update channel in Settings. Changing language keeps existing terminal sessions open.

The desktop app can preview and import `~/.ssh/config`. It saves a snapshot, does not rewrite the original, and does not execute shell directives such as `ProxyCommand` or `LocalCommand`. Use a strong passphrase and protect exported `.dingpack` files when moving configurations.

### Serial consoles

On desktop, choose **Session management → New session → Serial** and select a local port. The default is **115200 8N1, CR on Enter, and no flow control**. Use **Connect only** for a temporary session, or **Save and connect** to keep a profile in the selected group and find it later in Quick Connect. Enter credentials at the device prompt. Opening a port can change control line states and reset some devices.

On Windows, use the device manufacturer's driver if needed. On Linux, check the device's group or ACL if access is denied. After reconnecting the adapter, verify the device and port in the same tab, then choose **Reopen** or **Edit serial parameters**. Ports stay closed when ding-ssh starts.

Profiles store local port names, line settings, and optional USB identifiers. Encrypted `.dingpack` exports contain SSH configuration and explicitly created groups. Serial profiles stay on the original machine. Set `DING_SSH_DISABLE_SERIAL=1` to disable desktop serial. While serial is enabled, debug JavaScript evaluation is disabled and serial tabs restrict workspace observation and automation. The serial service is unavailable when the app starts with CDP enabled.

### Tunnels

| Mode | Who uses the listening port | Where destinations are reached from |
| --- | --- | --- |
| Local forwarding | The host running ding-ssh | The SSH server |
| Remote forwarding | The SSH server | The host running ding-ssh |
| Dynamic SOCKS5 (`-D`) | Local applications | The SSH server |
| Reverse SOCKS5 (`-R`) | Applications on the SSH server | The host running ding-ssh |

SOCKS5 supports TCP CONNECT. Reverse SOCKS5 requires remote forwarding permission on the SSH server. The proxy has no authentication: enable it only for trusted servers, keep it on loopback, and restrict network access. It can reach internal and loopback services accessible to the ding-ssh host; stop the tunnel when finished.

## Sudo password assistant

Enable **Sudo password autofill** in the server editor and set its automatic submission delay: **5 seconds by default, configurable as an integer from 1 to 20 seconds**. Reconnect after saving.

When a supported `sudo -i` / `sudo -s` password prompt is detected, a countdown appears near the terminal cursor. Submit immediately, switch to manual entry, or press Esc to cancel; typing or pasting in the terminal also cancels the pending automatic submission. Only a saved login password is used automatically; private-key passphrases are never treated as sudo passwords. A failed password attempt switches subsequent prompts to manual entry.

The assistant is disabled by default and unavailable in JumpServer mode. Operations that may change the terminal context—nested SSH, `su`, tmux / screen, containers, and multiline pastes—pause it until reconnection. Prompt recognition is not a general shell parser; enter the password manually for custom prompts. This feature is independent of MCP's `terminal.sudo` / `sudo.credential` permissions.

## Resource and performance monitoring

- **Remote status:** the terminal sidebar and bottom status area show the connected server's resources, with one-shot and real-time collection. These figures do not describe the local application's overhead.
- **Settings → Performance:** application and local-terminal-task CPU / RSS, Go runtime metrics, frontend delay, output backlog, process details, and the last 5 minutes of CPU, memory, and available GPU trends.
- Choose 1-second or 2-second sampling, pause, or refresh manually. Background recording is off by default; enabling it keeps sampling after leaving the page. Desktop builds can export performance diagnostics.
- CPU uses 100% per core. Summed RSS may count shared pages multiple times; the Go heap is already included in the main process RSS. Direct GPU timing excludes composition performed by WindowServer; zero does not mean the app has no GPU cost.
- Windows supports CPU and memory working-set sampling for the application process tree and local terminal tasks. GPU metrics depend on platform support. Unsupported or failed measurements show an explicit status. Browser mode separates server-host resources from current browser-page metrics and cannot inspect the visitor's complete browser process usage.

## Browser server mode

`ding-ssh-server` is a standalone headless program for **Linux amd64**. Run it on a server and access the workspace through a browser. Its administrator login is separate from SSH credentials. It uses an explicit private data directory and does not read the desktop profile or system keyring.

Install the binary from its release archive and create a dedicated, unprivileged `ding-ssh` user and group first. These commands prompt for the administrator password twice without putting it in command-line arguments:

```bash
sudo install -d -o ding-ssh -g ding-ssh -m 700 /var/lib/ding-ssh-server
sudo -u ding-ssh ding-ssh-server admin init \
  --data-dir /var/lib/ding-ssh-server

sudo -u ding-ssh ding-ssh-server serve --model web \
  --host 127.0.0.1 --port 20090 \
  --data-dir /var/lib/ding-ssh-server
```

`admin init` never overwrites an existing administrator. To reset the password, stop the service, run `ding-ssh-server admin reset --data-dir /var/lib/ding-ssh-server`, and restart. Initialization/reset can also read an owner-only file using `--password-file FILE`; delete it afterwards. Use the same data directory for every command, and explicitly select `--model web` when serving.

Deployment notes:

- The default listener is `127.0.0.1:20090`. For remote access, use an HTTPS reverse proxy and set `--public-origin https://ssh.example.com`; the proxy must support WebSocket. Direct HTTPS is also available through `--tls-cert FILE --tls-key FILE`.
- `--host 0.0.0.0` broadens exposure. Use HTTPS and a firewall across untrusted networks. Browser authentication uses an HttpOnly session cookie, CSRF checks, and failed-login rate limits.
- Browser connections support passwords and uploaded/pasted private-key contents. Server SSH Agents, private-key file paths, and additional `known_hosts` file paths are unavailable.
- A browser's “local” forwarding or terminal runs on **the server host**, not the visitor's computer. Host shell access is off unless explicitly enabled with `--allow-server-terminal`.
- Native window controls, autostart, native file dialogs, application self-update, and the desktop debug control plane are not exposed as browser features.

The archive includes a systemd unit that runs without root and restricts filesystem access. See [server instructions](build/server/README-server.md) for installation details and `ding-ssh-server --help` for command options.

## MCP and automation

Enable the control plane in desktop **Settings → Debug mode**; it is off by default. The default listener is `127.0.0.1:8765`; configure a different port or use `0` to select a free port. The settings page and `debug.json` in the configuration directory provide the actual address, status, and authorization details.

Clients can use the Streamable HTTP MCP endpoint `/mcp`, HTTP API, SSE event stream, or stdio bridge. Terminal read/input, connections, credential use, remote file access, configuration changes, and UI inspection have separate permissions. Initially only basic metadata is exposed. Issue separate client tokens to limit servers, sessions, paths, and lifetime.

**Authorization boundaries:**

- HTTP requires `Authorization: Bearer <token>`; query tokens are rejected. Tokens are secrets: do not commit them or include them in shared screenshots.
- Permission expansion and protected operations require independent native confirmation. Remote writes must also match a nonempty write allowlist and the client's path scopes.
- `exec.local`, `automation.trusted`, and `eval` permit powerful execution and should be granted only to fully trusted local automation.
- A stdio tool profile filters discovery, not authorization. Use the actual `tools/list` / `GET /v1/tools` response as the tool catalog.
- The debug HTTP control plane is separate from the browser server login and has no TLS / OAuth. Keep it on loopback and prefer SSH port forwarding for remote debugging.

Build and configure a stdio client:

```bash
go build -o build/bin/ding-ssh-mcp ./cmd/ding-ssh-mcp
```

```json
{
  "mcpServers": {
    "ding-ssh": {
      "command": "/absolute/path/to/build/bin/ding-ssh-mcp",
      "args": ["-tool-profile", "operations"]
    }
  }
}
```

The bridge discovers the address and token from the desktop profile's `debug.json` by default. `DING_SSH_DEBUG_URL` / `DING_SSH_DEBUG_TOKEN` are also supported. `operations` targets routine operations, `debug` targets UI debugging, and `full` exposes the complete catalog. Use `--launch` / `--profile` only when an isolated test instance must be started automatically; do not apply development-test authorization to a daily-use profile.

See [MCP task and file interfaces](docs/MCP任务与文件接口.md) for workflows and file-write procedures (Chinese).

## Data and security

Desktop data lives under `os.UserConfigDir()/ding-ssh`: typically `%APPDATA%\ding-ssh` on Windows, `~/Library/Application Support/ding-ssh` on macOS, and `$XDG_CONFIG_HOME/ding-ssh` or `~/.config/ding-ssh` on Linux. The server uses the separate directory supplied to `--data-dir`.

- **Storage:** SQLite with WAL stores servers, credentials, groups, settings, and command history; legacy JSON migration is supported.
- **Credentials:** sensitive fields use AES-256-GCM. Desktop profiles prefer the system keyring, preserve compatible existing file keys, and can use a private key file for a new profile when the keyring is unavailable. An Argon2id-based master password is optional. The server does not use the desktop keyring.
- **Forgot your master password?** You need the current password to change or disable it. While unlocked, export a .dingpack file under Settings → Import & Export and store the export password separately. If already locked, quit the app, keep the original data directory intact by renaming it, then relaunch to create a fresh profile. Import the backup using its export password and set a new master password. A new profile cannot decrypt the old vault. Without the original password or a usable backup, encrypted credentials cannot be recovered.
- **Idle auto-lock** is off by default. Under Settings → Security, enable the startup master password and select 1, 5, 10, 15, 30 or 60 minutes. All desktop windows share one timer. Terminal output does not reset it. Sessions stay connected, and entering the master password restores all windows. Disabling the master password turns auto-lock off. Use the system screen lock to protect other applications.
- **Backups:** the desktop app exports passphrase-encrypted `.dingpack` files with servers, credentials, and groups, up to 500 servers. The database, key, and security metadata belong together; copying only the database and deleting the original key can make credentials unreadable. A data directory containing its key remains sensitive.
- **Host trust:** new fingerprints require confirmation; changes are blocked and revoked entries rejected. User OpenSSH trust sources are read-only. Reconnect and headless calls cannot approve new trust for you.
- **Logs and audit:** `internal/logx` redacts and rotates logs; persistent audit is optional. Check addresses, paths, and business content before sharing diagnostics. See [logging.md](docs/logging.md) (Chinese).
- **Network use:** desktop use requires no application account. SSH connections, update checks, and optional font downloads contact their respective services. Automatic update checks can be disabled in Settings.

For development/automation, set the absolute-path environment variable `DING_SSH_DEV_CONFIG_DIR` to isolate databases, logs, and test keys without accessing the daily-use system keyring. Do not set it for production use.

## Keyboard shortcuts

| Shortcut | Action |
| --- | --- |
| `Ctrl/Cmd+K` | Command palette |
| `Command+D` (macOS) / `Ctrl+W` (Windows, Linux) | Close the current workspace tab |
| `Ctrl+1` … `Ctrl+9` | Switch tabs |
| `Ctrl/Cmd+B` | Toggle left navigation |
| `Ctrl/Cmd+Shift+B` | Toggle right tool panel |
| `Ctrl/Cmd+F` | Search terminal buffer; Enter / Shift+Enter to navigate |
| `Ctrl+Shift+C` / `Cmd+C` | Copy terminal selection |
| `Ctrl+V` / `Ctrl+Shift+V` / `Cmd+V` / `Shift+Insert` | Paste into terminal |
| `Ctrl+=` / `Ctrl+-` / `Ctrl+0` | Increase/decrease/reset terminal font size |
| `Alt+↓` (configurable) | Enter completion navigation |

`Ctrl+C` remains terminal interrupt. Some combinations depend on operating-system and browser reserved shortcuts.

## Development and tests

### Requirements

- Go: follow [`go.mod`](go.mod), currently toolchain `go1.26.10`.
- Node.js: `>=22.12`; prefer the version in [`.nvmrc`](.nvmrc). Frontend dependencies use the npm lockfile.
- Desktop CLI: Wails `v3.1.0`. macOS requires Xcode Command Line Tools; Windows installer packaging requires NSIS.
- Linux desktop builds need `build-essential`, `pkg-config`, `libgtk-3-dev`, `libwebkit2gtk-4.1-dev`, `libayatana-appindicator3-dev`, and `librsvg2-dev`; GTK3 builds use `-tags gtk3`.

```bash
# Install the CLI on macOS / Windows; use the next line instead for Linux GTK3
go install github.com/wailsapp/wails/v3/cmd/wails3@v3.1.0
# GOFLAGS=-tags=gtk3 go install github.com/wailsapp/wails/v3/cmd/wails3@v3.1.0

npm --prefix frontend ci
wails3 dev                           # Frontend HMR + Go rebuilds
wails3 task build                    # Desktop production build in build/bin/
```

Run `wails3 task bindings` after changing exported backend models or bound methods, then rebuild the frontend. See [`Taskfile.yml`](Taskfile.yml) and [`build/README.md`](build/README.md) for platform packaging tasks. Windows PATH helpers are in `scripts/dev/`.

```bash
# Frontend unit/component tests, typecheck, and build
npm --prefix frontend test
npm --prefix frontend run build

# Go tests; use go test -tags gtk3 ./... for Linux desktop
go test ./...

# Server tests without GTK
CGO_ENABLED=0 go test -tags server ./... -count=1 -timeout=120s

# Full local UI gate: build, tests, size budgets, and theme token checks
bash scripts/verify-ui2.sh
```

PTY tests require real pseudoterminal permissions. Restricted sandboxes may skip these cases; native-system CI remains part of release validation.

The server cross-build and package tasks need neither the Wails CLI nor GTK:

```bash
# Requires Node, Go, and Task; wails3 task can be used instead of task
# Build the embedded frontend, then cross-compile Linux amd64
task build:server
APP_VERSION=1.2.3 task package:server

# Reuse frontend/dist; fails if index.html is missing
SKIP_FRONTEND=true APP_VERSION=1.2.3 task package:server
```

Server binaries are written to `build/server/bin/`; archives and checksums to `build/packages/server/`. Build outputs, dependencies, and local test artifacts should not be committed.

## Project layout

```text
main.go / server_main.go   Desktop / server build-tag entrypoints
internal/apphost/         Application services and desktop/browser facades
internal/sshx/            SSH, SFTP, tunnels, trust, sudo, remote status
internal/localterm/       Local PTYs
internal/store/           SQLite, migration, import/export
internal/cryptox/         Credential vault
internal/webserver/       Browser login, sessions, CSRF, and gateway
internal/servercli/       Server CLI, initialization, and data-directory lock
internal/debugsrv/        HTTP / SSE / MCP control plane
internal/resourcemonitor/ Application process sampling
internal/updater/         Desktop updates
cmd/ding-ssh-mcp/          MCP stdio bridge
frontend/src/             Vue UI, state, terminals, and bilingual strings
frontend/bindings/        Generated Wails TypeScript bindings
build/                    Platform resources, installers, and systemd unit
scripts/                  Packaging, versions, quality gates, and audits
docs/                     Interfaces, security designs, and validation notes
```

## CI and releases

[`ci.yml`](.github/workflows/ci.yml) runs branch tests, frontend checks, native Windows tests, and desktop/server packaging. Successful `main` / `dev` builds update their `main-latest` / `dev-latest` prerelease channels. These rolling branch builds are separate from versioned releases.

[`release.yml`](.github/workflows/release.yml) runs preflight checks when a version tag is pushed, builds macOS arm64, Windows amd64, Linux amd64 desktop packages and the Linux amd64 server package, then publishes a GitHub Release with checksums. A formal release should pass local tests and stable-branch CI before tagging the matching `main` commit; verify the release workflow and every package afterwards.

## Documentation and license

- [MCP task and file interfaces](docs/MCP任务与文件接口.md) (Chinese)
- [Server installation and systemd](build/server/README-server.md)
- [Platform builds and packaging](build/README.md)
- [Logging conventions](docs/logging.md) (Chinese)
- [Version history](CHANGELOG.md)

Code is licensed under [MIT](LICENSE). Bundled fonts retain their own licenses; see `frontend/public/licenses/fonts/` and `frontend/src/assets/fonts/`.
