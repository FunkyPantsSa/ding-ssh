[简体中文](README.md) | English

<div align="center">
  <img src="frontend/icon/ding.png" width="144" alt="ding-ssh application icon">
  <h1>ding-ssh</h1>
  <p>One workspace for SSH, serial consoles, local shells, and SFTP.</p>
</div>

[![CI](https://github.com/FunkyPantsSa/ding-ssh/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/FunkyPantsSa/ding-ssh/actions/workflows/ci.yml)
[![MIT License](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)

ding-ssh is an SSH workbench built with Go, Wails v3, Vue 3, and xterm.js. The desktop app runs on macOS, Windows, and Linux without a ding-ssh account. The standalone Linux server provides a browser workspace with an administrator login. Both support SSH terminals, SFTP, tunnels, and remote resource monitoring, with a choice of Simplified Chinese or English.

[Download the stable release](https://github.com/FunkyPantsSa/ding-ssh/releases/latest) · [Download the development build](https://github.com/FunkyPantsSa/ding-ssh/releases/tag/dev-latest) · [Read the changelog](CHANGELOG.md)

## Download and install

| Platform | Versioned release assets |
| --- | --- |
| macOS Apple Silicon | `ding-ssh-<version>-macos-arm64.dmg` or `.app.zip` |
| Windows x64 | `ding-ssh-<version>-windows-amd64-setup.exe` or `.zip` |
| Linux x64 desktop | `.AppImage`, `.deb`, or `.tar.gz` |
| Linux x64 browser server | `ding-ssh-server-<version>-linux-amd64.tar.gz` |

Versioned releases include `SHA256SUMS.txt`. macOS packages use ad hoc signing. The Windows app requires WebView2, and the Linux desktop app requires GTK3 and WebKitGTK 4.1. Intel Macs can build from source. The Linux browser server runs without desktop libraries.

This README describes the current source. Versioned releases come from tags, and rolling builds from `main` and `dev` are published as `main-latest` and `dev-latest`. [All releases](https://github.com/FunkyPantsSa/ding-ssh/releases)

On desktop, use **Settings → About → App updates** to choose the `main` or `dev` channel and check for updates.

## Getting started

### Connect over SSH

1. Open **Session management → New session**, choose SSH, and enter a name, host, port, and username.
2. Choose password or private-key authentication. The desktop app also supports SSH Agent and automatic selection.
3. Save and connect. On the first connection, verify the host's SHA256 fingerprint through a trusted channel before accepting it. The connection progress view shows the handshake, authentication, and terminal startup.
4. Open **SFTP** or **Monitor** on the right. Organize frequently used connections in nested groups and open them from Quick Connect or the command palette.

SSH supports keepalives, reconnection, up to five saved jump hosts, and a JumpServer mode for interactive gateways. The desktop app can preview an OpenSSH Config import, compare changes, and skip, duplicate, or overwrite entries.

### Multiple terminals and split panes

New terminals with the same connection profile and authentication identity **share one SSH connection**. Each terminal has its own PTY, shell, input, output, and scrollback. Closing a terminal ends its channel. Closing the last terminal releases the SSH connection and its jump chain. A connection loss affects every terminal on that connection. Terminals, SFTP, and background SSH commands count toward the remote server's session channel limit.

Enable **Settings → General → Group terminals by connection** to change the workspace layout. Grouping is off by default. SSH connection sharing works with either layout.

- **Switch or open terminals.** Each connection gets one sidebar row with an open-terminal count. Switch between its tabs at the top, double-click a tab to rename it, or use `+` to open a terminal. A new terminal can reuse the number of a closed tab.
- **Close or edit.** Closing a sidebar group or a **Split · N** tab always asks for confirmation before disconnecting its terminals, even when ordinary tab confirmations are off. Right-click to edit the connection directly. The menu defaults to the most recently used terminal in the group.
- **Split the workspace.** Drag a terminal tab to the top, bottom, left, or right edge of the terminal area. In grouped mode, panes within one SSH connection or the local terminal group appear under one **Split · N** tab. Other terminals keep their own tabs. The standard layout also supports splits across connections.
- **Cancel a split.** Click **Cancel split**, or drag the split tab to empty space in the top bar or to the status bar. To remove a single pane, drag its header to the same area or click **Remove** on the pane. The terminals keep running.

The desktop app can open a terminal in a separate window. Terminals also support scrollback search, command history and completion, WebGL rendering, and configurable fonts and themes.

SFTP opens in the right panel by default. On desktop, enable **Settings → General → Separate SFTP window**, then click **SFTP** to open a movable, resizable window. Browse local files on the left and remote files on the right. Use the transfer buttons or drag files and folders between panes. The bottom panel shows progress and history and lets you pause or cancel transfers. Browsing leaves the terminal's working directory unchanged. Check the side and path before deleting an item because deletion bypasses the trash.

### Serial consoles and local shells

On desktop, open **Session management → New session → Serial** and choose a local port. Defaults are **115200 8N1, CR on Enter, and no flow control**. Choose **Connect only** for a temporary console or **Save and connect** to reuse the port settings. After unplugging a device, check the port in the existing tab before reopening it. If the system cannot access the port, check the adapter driver and device permissions. Opening a port can change control-line states and reset some devices.

Desktop local terminals use native PTYs with PowerShell or cmd on Windows and local shells on macOS and Linux. A browser can open a server-side shell when the administrator enables it.

### Terminal recording and playback

Desktop recording is off by default. Open **Settings → Terminal recording → Recording settings**, enable recording, and choose SSH, local shells, or serial consoles. You can capture input and output or output only, and exclude individual SSH servers.

- **Storage format.** Encrypted storage is selected by default. Verify your master password to enable recording. Encrypted recording resumes when you unlock the workspace. Plaintext storage requires fresh master password verification and creates a readable TXT file with a companion playback file. The default folder is `DING-SSH/Recordings` under the system Documents folder. Open sessions start recording from the time you enable it. Switching from plaintext to encrypted storage starts a new encrypted recording for each active capture after password verification.
- **Recording status.** Use the right side of the terminal status bar to pause, resume, or open the current recording. **Compact recording status** keeps a dot and a hover status in the bar. The controls are under **Current terminals** in Recording settings.
- **Compression and folders.** New playback files compress individual events when this saves space, before encryption. Readable TXT files stay uncompressed. New SSH recording folders start with the terminal name and include an identifier to distinguish connections. Folder names are visible even for encrypted recordings. Existing recordings remain playable.
- **Playback and cleanup.** Use the **Recordings** tab on the same page to filter by server, date, format, status, or terminal number. Scrub the timeline, step through events, inspect captured input, import `.dingrec` files, protect recordings, or preview cleanup. Opening an encrypted recording requires your current master password each time. Older files and recordings from other devices may also need their original password once. The local vault then protects the recording key so playback keeps working across master password changes. Automatic cleanup is off by default.

Recognized password prompts trigger input filtering. Custom prompts, command arguments, and program output can still contain sensitive data. Pause recording when needed.

## Files, tunnels, and monitoring

| Feature | How it works |
| --- | --- |
| SFTP file management | Upload or download files and directories from the right panel. It supports drag-and-drop uploads, rename, delete, new directories, rate limits, and transfer cancellation. The terminal and file panel can follow each other's working directory. Terminals also support Zmodem (`rz` / `sz`). |
| SSH tunnels | Create, edit, start, stop, and restart local forwards, remote forwards, dynamic SOCKS5, and reverse SOCKS5. SOCKS5 supports TCP CONNECT. Restrict access to unauthenticated proxies to trusted clients. |
| Remote monitoring | View remote CPU, memory, disks, network, and processes from the terminal status bar or monitoring panel. Choose one-time or live sampling, or turn off collection on login. |
| App performance | **Settings → Performance** displays CPU, memory, and runtime metrics for ding-ssh and its local terminal tasks, with five-minute trends. GPU metrics depend on platform support. The desktop app can export diagnostics. |

When you download a folder again on desktop, the app shows the destination and asks before overwriting. Matching files are updated, and files that exist only in the local folder are kept.

The optional sudo helper is configured per server. It shows a countdown for supported `sudo -i` / `sudo -s` password prompts. The default is five seconds, adjustable from one to twenty seconds. You can submit immediately, type manually, or cancel. It uses the saved login password, starts disabled, and is unavailable in JumpServer mode.

## Browser server mode

`ding-ssh-server` is a standalone Linux x64 program with its own data directory. The administrator password signs into the workspace, and SSH credentials authenticate to remote hosts. Extract the release archive and install the binary. Create a dedicated, unprivileged `ding-ssh` user and group before running these commands. Initialization prompts for the administrator password.

```sh
sudo install -d -o ding-ssh -g ding-ssh -m 700 /var/lib/ding-ssh-server
sudo -u ding-ssh ding-ssh-server admin init \
  --data-dir /var/lib/ding-ssh-server
sudo -u ding-ssh ding-ssh-server serve --model web \
  --host 127.0.0.1 --port 20090 \
  --data-dir /var/lib/ding-ssh-server
```

Open `http://127.0.0.1:20090` on the server host and sign in. For remote access through an HTTPS reverse proxy, enable WebSocket forwarding and set `--public-origin` to the origin used by the browser. For direct HTTPS, supply `--tls-cert` and `--tls-key`.

- Run `admin init` once. To reset the password, stop the server and run `admin reset` with the same data directory. Both commands accept `--password-file` for an owner-readable file.
- Browser connections use passwords or uploaded or pasted private keys. SSH Agent, private-key file paths, and additional `known_hosts` file paths are desktop options.
- Local forwards created in the browser listen on the server host. The server shell is off by default and requires `--allow-server-terminal`.
- Serial ports, terminal recording and playback, native detached windows, autostart, automatic updates, and desktop debug endpoints belong to the desktop app.

The release archive includes a systemd unit. [Deployment and systemd guide](build/server/README-server.md)

## Profiles, credentials, and backups

| System | Default desktop data directory |
| --- | --- |
| macOS | `~/Library/Application Support/ding-ssh` |
| Windows | `%APPDATA%\ding-ssh` |
| Linux | `$XDG_CONFIG_HOME/ding-ssh` or `~/.config/ding-ssh` |

SQLite stores connections, groups, settings, and command history. On first use or after an upgrade without a master password, you must set one. The app derives a key using Argon2id and uses AES-256-GCM to encrypt passwords, key passphrases, and embedded private keys in servers and credentials. Existing secrets are re-encrypted automatically. Server names, addresses, command history, and external key files are outside this protection. New host fingerprints require confirmation. Changed or revoked host keys block the connection.

**Keep your master password safe. It cannot be recovered.** Enter it to unlock the app, view or copy stored secrets, import or export a backup, enable recording, or play an encrypted recording. On desktop, use **Settings → Security** to change the master password or configure idle auto-lock. Locking preserves active sessions. **Settings → Import / Export** encrypts `.dingpack` backups of SSH profiles, credentials and groups with the current master password. Serial profiles are stored separately on the local machine. Export a fresh backup after changing your master password. Old backups and recordings copied to other devices still require the original password. When copying a full data directory, keep the associated keys and security metadata with it.

## MCP and debugging

**Settings → Debug mode** on desktop is off by default. When enabled, it provides an HTTP API, SSE, and Streamable HTTP MCP. The default listener is `127.0.0.1:8765` and the MCP endpoint is `/mcp`. Check the settings page for the current connection details. Clients authenticate with Bearer tokens and receive separate capability and scope permissions. Protected actions prompt for native confirmation.

Clients that require stdio can build the bridge from source.

```sh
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

The bridge discovers the debug service from `debug.json` in the desktop data directory. It also accepts `DING_SSH_DEBUG_URL` and `DING_SSH_DEBUG_TOKEN`. Choose the `operations`, `debug`, or `full` tool catalog. The app and client rules govern permissions. [MCP interfaces and authorization guide (Chinese)](docs/MCP任务与文件接口.md)

## Keyboard shortcuts

| Shortcut | Action |
| --- | --- |
| `Ctrl/Cmd+K` | Open the command palette |
| `Cmd+D` (macOS) or `Ctrl+W` (Windows / Linux) | Close the current workspace tab |
| `Ctrl/Cmd+1` through `Ctrl/Cmd+9` | Switch terminal tabs |
| `Ctrl/Cmd+B` | Toggle the left navigation |
| `Ctrl/Cmd+Shift+B` | Toggle the right tool panel |
| `Ctrl/Cmd+F` | Search the terminal buffer |
| `Ctrl+Shift+C` or `Cmd+C` | Copy selected terminal text |

`Ctrl+C` sends a terminal interrupt. Browsers may intercept some keyboard shortcuts.

## Develop from source

Use the Go toolchain in [`go.mod`](go.mod), currently `go1.26.10`. The frontend requires Node.js `>=22.12`, with a recommended version in [`.nvmrc`](.nvmrc). Desktop development uses Wails CLI `v3.2.0`. macOS requires Xcode Command Line Tools, Windows installer packaging requires NSIS, and Linux desktop builds require GTK3 and WebKitGTK development libraries. [Platform build guide](build/README.md)

```sh
# macOS / Windows
go install github.com/wailsapp/wails/v3/cmd/wails3@v3.2.0
# Use this install command for Linux GTK3
# GOFLAGS=-tags=gtk3 go install github.com/wailsapp/wails/v3/cmd/wails3@v3.2.0

npm --prefix frontend ci
wails3 dev
```

`wails3 task build` builds the desktop app into `build/bin/`. Run `wails3 task bindings` after changing exported Go models or bound methods. Set `DING_SSH_DEV_CONFIG_DIR` to a separate absolute path to isolate development settings, logs, and test keys.

```sh
npm --prefix frontend test
npm --prefix frontend run build

# macOS / Windows desktop tests
go test ./...

# Linux GTK3 desktop tests
go test -tags gtk3 ./...

# Run on Linux for server tests without desktop dependencies
CGO_ENABLED=0 go test -tags server ./... -timeout=120s
```

Use Task to build and package the Linux amd64 server without the Wails CLI or GTK. Set `SKIP_FRONTEND=true` to reuse a build that already contains `frontend/dist/index.html`.

```sh
task build:server
APP_VERSION=1.2.3 task package:server
```

Server binaries go to `build/server/bin/` and archives to `build/packages/server/`. See [Taskfile](Taskfile.yml), [branch CI](.github/workflows/ci.yml), and [versioned releases](.github/workflows/release.yml) for build and release automation.

## Project layout and license

| Path | Purpose |
| --- | --- |
| `frontend/src/`, `frontend/bindings/` | Vue workspace, terminal UI, Chinese and English strings, and generated Wails bindings |
| `internal/sshx/`, `internal/localterm/`, `internal/serialterm/` | SSH transports and channels, SFTP, tunnels, local PTYs, and serial consoles |
| `internal/recording/` | Local terminal capture, playback, library, and cleanup |
| `internal/apphost/`, `internal/webserver/`, `internal/servercli/` | Application services, browser gateway, and server CLI |
| `internal/store/`, `internal/cryptox/` | SQLite, migration, import/export, and credential vault |
| `internal/debugsrv/`, `cmd/ding-ssh-mcp/` | Desktop debug control plane and MCP stdio bridge |
| `build/`, `scripts/`, `docs/` | Platform resources, packaging, checks, and implementation guides |

[Terminal grouping and split design](docs/合并相同终端-TODO.md) · [Serial console guide](docs/串口登录功能开发方案.md) · [Logging guide](docs/logging.md) (Chinese)

Code is released under the [MIT License](LICENSE). Fonts retain their own licenses. [Distributed font licenses](frontend/public/licenses/fonts/) · [Font licenses in source](frontend/src/assets/fonts/)
