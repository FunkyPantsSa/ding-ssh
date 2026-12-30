<div align="center">
  <img src="frontend/icon/ding.png" width="112" alt="ding-ssh">
  <h1>ding-ssh</h1>
  <p>SSH sessions, local shells, serial consoles, and file transfers in one workspace.</p>
  <p><a href="README.md">简体中文</a> · <strong>English</strong></p>
  <p>
    <a href="https://github.com/FunkyPantsSa/ding-ssh/releases/latest"><strong>Download the latest release</strong></a> ·
    <a href="https://github.com/FunkyPantsSa/ding-ssh/releases/tag/dev-latest">Try a development build</a> ·
    <a href="CHANGELOG.md">Changelog</a> ·
    <a href="https://github.com/FunkyPantsSa/ding-ssh/issues">Report an issue</a>
  </p>
</div>

[![CI](https://github.com/FunkyPantsSa/ding-ssh/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/FunkyPantsSa/ding-ssh/actions/workflows/ci.yml)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)

Deploy from one terminal while watching logs in another. Compare local and remote directories in a separate SFTP window, then replay the session to review what happened.

The **desktop app** runs on macOS, Windows, and Linux. It keeps connection profiles on your computer and requires no account. For **browser access**, host ding-ssh on a Linux machine and sign in to use SSH, SFTP, tunnels, and remote monitoring. Both editions support English and Simplified Chinese.

> [!IMPORTANT]
> **Upgrading from an earlier release**　Keep using your existing master password. After unlocking, generate a recovery code when prompted and store it separately. It is the only way to reset a forgotten master password.

[Downloads](#downloads) · [Connect and split terminals](#connect-and-split-terminals) · [File transfers](#file-transfers) · [Recording and playback](#recording-and-playback) · [Backups and migration](#backups-and-migration) · [Browser deployment](#browser-deployment) · [Build from source](#build-from-source)

## Downloads

Choose a package from [GitHub Releases](https://github.com/FunkyPantsSa/ding-ssh/releases/latest). Each stable release includes `SHA256SUMS.txt` to check your download.

| Platform | File to look for | Installation |
| --- | --- | --- |
| macOS · Apple Silicon | Ends in `macos-arm64.dmg` or `macos-arm64.app.zip` | Move the app to Applications. It has an ad hoc signature and no notarization. For Intel Macs, [build from source](build/README.md). |
| Windows · x64 | Ends in `windows-amd64-setup.exe` or `windows-amd64.zip` | The installer can download WebView2. Install the runtime separately if needed for the ZIP. |
| Linux · x64 desktop | `.deb`, `.AppImage`, or the desktop `.tar.gz` | Requires GTK 3 and WebKitGTK 4.1. The Debian package declares these dependencies. |
| Linux · x64 server | `ding-ssh-server-<version>-linux-amd64.tar.gz` | Includes the headless binary, a systemd unit, and deployment instructions. |

Switch between the `main` and `dev` update channels under **Settings → About → App updates**. The [main-latest](https://github.com/FunkyPantsSa/ding-ssh/releases/tag/main-latest) and [dev-latest](https://github.com/FunkyPantsSa/ding-ssh/releases/tag/dev-latest) builds track their branches. For a specific version, download the package from its release tag.

## Connect and split terminals

1. On first launch, set a master password (recommended) or skip for now. Open **Session management → New session**, select SSH, and enter a name, host, port, and username.
2. Choose password or private key authentication. Desktop users can also select SSH Agent or Automatic. Save and connect, or use Quick connect for an existing session.
3. On the first connection, check the server's SHA256 host fingerprint through a trusted channel before accepting it. If the host key changes, check with the server administrator.
4. Open another terminal and drag its tab to any edge of the terminal area. Remove a pane from the split or end the split to rearrange terminals while they keep running.

### Multiple terminals on the same host

Terminals with matching connection settings and authentication identities can share one SSH connection. Each has its own shell, I/O, and scrollback. Closing a terminal ends its channel. A network failure affects all terminals sharing that connection.

Enable **Settings → General → Group terminals by connection** to give each connection one sidebar entry. Click `+` for a new terminal, double-click a tab to rename it, or right-click to edit the connection. Closing a group or a whole split always requires confirmation. Grouping only changes the layout. SSH connection sharing works in either layout.

The desktop app intercepts accidental reload shortcuts such as `⌘ R` on macOS. If the interface reloads while the app process and sessions are still alive, it attempts to restore the workspace and reattach terminals without resending commands. Quitting the app ends the sessions.

### Other ways to connect

| Scenario | What to use |
| --- | --- |
| Jump hosts | Select up to five saved jump hosts in the SSH profile. Use JumpServer mode for interactive gateways. |
| Existing OpenSSH configuration | Preview the import on desktop and decide which profiles to skip, duplicate, or overwrite. |
| Local shell | Open the system shell from the sidebar. On Windows, choose PowerShell or cmd. |
| Serial console | Select Serial under New session on desktop. Defaults are 115200 baud, 8N1, no flow control, and CR on Enter. Connect once or save the settings. After reconnecting a device, verify its identity before reopening the port. |

## File transfers

Click **SFTP** in an SSH session to browse the remote host in the right panel. Upload, download, rename, delete, or create directories. You can also drop local files onto a terminal to upload them. Check the host and destination path before confirming an overwrite.

### Separate SFTP window

On desktop, enable **Settings → General → Separate SFTP window**, then click **SFTP**. Move or resize the window independently. Local files are on the left and remote files on the right. Choose Upload or Download, or drag files and folders between panes. Browsing directories leaves the terminal's working directory unchanged.

The **Transfer queue** shows progress, speed, and estimated time remaining. Pause, resume, or cancel a task there. Use **Transfer history** to reveal a destination, retry a failed job, or check for skipped items such as symbolic links. Check which pane and path you are deleting from. Deletions bypass the trash.

| Interrupted task action | What happens |
| --- | --- |
| Resume transfer | Reconnect to the original host. The app checks the source and partial files before resuming. Queued jobs that never started begin from scratch. |
| Discard partial transfer | Removes the checkpoint and its temporary files, leaving the original destination intact. |
| Remove task only | Keeps all files, including temporary ones. You can no longer resume the removed task. |

## Recording and playback

Recording is off by default on desktop. Open **Settings → Terminal recording** and switch between **Recording settings** and **Recordings** next to the heading.

1. **Choose what to capture.** Select SSH, local shells, or serial consoles and exclude individual servers if needed. Capture input and output or output only. Existing connections start recording when you save the settings.
2. **Pause and resume.** Check the status bar for the current state. In compact mode, use the controls under **Recording settings → Current terminals**. Pause before handling tokens and passwords. Automatic filtering can only recognize some password prompts.
3. **Find a recording.** Active sessions stay out of the playback list. Refresh after a recording ends and filter by server, date, format, status, or terminal number. Each encrypted playback requires your master password.
4. **Find an event.** Scrub the timeline, search text, or step through individual events. The terminal and timeline text scroll automatically by default. **Skip idle time** jumps to the next event when the gap is at least three seconds. Input, output, and terminal resizing all count as events.
5. **Manage storage.** Preview cleanup for all recordings or just the current filter. **Clean up this recording** affects the selected item alone. Cleanup skips active, open, and protected recordings. Incomplete recordings require explicit inclusion. Removing an import keeps the original file. Automatic cleanup is off by default.

Recording pauses when the screen locks or the computer sleeps. Active recordings resume automatically once the computer is awake and unlocked. If the workspace also locked, unlock it as usual. The gap is left unrecorded, and sessions you paused manually stay paused.

By default, recordings are encrypted and stored in `DING-SSH/Recordings` under the system Documents folder. Playback data is compressed automatically. Plaintext mode also writes a readable TXT file. SSH directory names start with the terminal name, which remains visible even with encrypted storage. Without a master password you can record in plaintext only, after confirming the risks.

## Tunnels, monitoring, and shortcuts

- **Tunnels** support local and remote forwarding, dynamic SOCKS5, and reverse SOCKS5. SOCKS5 handles TCP CONNECT. Restrict unauthenticated proxy listeners to trusted clients.
- **Remote monitoring** shows CPU, memory, disk, network, and processes. **Settings → Performance** shows app and local terminal resource usage with five-minute trends.
- **Sudo assistance** is opt-in per SSH profile. It recognizes supported `sudo -i` and `sudo -s` password prompts and offers to submit the saved login password after a 1–20 second countdown. This option is unavailable in JumpServer mode.

| Action | macOS | Windows / Linux |
| --- | --- | --- |
| Open the command palette | `⌘ K` | `Ctrl+K` |
| Switch to tab 1–9 | `⌘ 1…9` | `Ctrl+1…9` |
| Search terminal output | `⌘ F` | `Ctrl+F` |
| Copy selected text | `⌘ C` | `Ctrl+Shift+C` |
| Toggle left navigation | `⌘ B` | `Ctrl+B` |
| Toggle right tools | `⌘ ⇧ B` | `Ctrl+Shift+B` |
| Close the current tab | `⌘ D` | `Ctrl+W` |

`Ctrl+C` sends a terminal interrupt. Browsers may intercept some shortcuts. See **Settings → Keyboard shortcuts** for the full list.

## Master password and recovery code

Use **Settings → Security** to manage your master password. AES-256-GCM protects saved login passwords, key passphrases, and embedded private keys. Server names, addresses, command history, and external private key files remain outside this protection.

- **Set a master password** to lock the workspace at startup and enable idle locking. On supported devices you can opt into Touch ID or Windows Hello for quick unlock. Viewing a password, copying a private key, or playing an encrypted recording still requires the master password.
- **Skip setup** to use macOS Keychain, Windows Credential Manager, or Linux Secret Service to store the encryption key. Anyone using your computer account can connect with saved credentials. Viewing or copying passwords requires device verification. If verification is unavailable, set a master password first. If the system cannot store a new key, you can still connect temporarily without saving passwords or private keys.
- **Forgot your master password?** Enter your recovery code on the unlock screen. A reset issues a new code and immediately revokes the old one. Each code is shown once. Anyone with both the code and your data can reset the password, so store them separately. If you lose both the password and the code, a reset is impossible.
- **Turn off the master password** by entering your current password with the system keyring available. This re-encrypts credentials, disables idle locking and quick unlock, and revokes the recovery code. Encrypted recording stops. Existing files remain accessible after you set a master password again if their keys are linked to this profile.

If an older version stored your key in a local file, follow the prompt to set a master password during upgrade. Connections and groups are preserved.

## Backups and migration

Importing or exporting a backup requires a master password. The app uses Argon2id to derive a key from the master password to protect the data key.

- Create an encrypted `.dingpack` under **Settings → Import / Export** to migrate SSH profiles, groups, and credentials. Keep serial profiles, external key files, and recordings separately.
- Export a fresh backup after changing or resetting the master password. Old backups require the password used at export. Older recordings or files copied from another device may also require the original file password.
- Before upgrading, quit the app and back up the entire data directory. System keyring entries do not travel with a copied directory. To switch computers, set a master password and export a backup first.

| Platform | Default desktop data directory |
| --- | --- |
| macOS | `~/Library/Application Support/ding-ssh` |
| Windows | `%APPDATA%\ding-ssh` |
| Linux | `$XDG_CONFIG_HOME/ding-ssh` or `~/.config/ding-ssh` |

## Browser deployment

`ding-ssh-server` has its own data directory and administrator password. Set the required master password after the first sign-in and keep the recovery code safe. Resetting the administrator password leaves the master password unchanged. SSH connections and local forwards originate on the server host. Browsers support passwords and uploaded or pasted private keys. Serial consoles, recording, separate windows, SSH Agent, and desktop debugging require the desktop app.

Extract the Linux x64 Server archive, install the binary in `/usr/local/bin`, and create a dedicated unprivileged `ding-ssh` user and group. The initialization command prompts for the administrator password.

```sh
sudo install -d -o ding-ssh -g ding-ssh -m 700 /var/lib/ding-ssh-server
sudo -u ding-ssh ding-ssh-server admin init --data-dir /var/lib/ding-ssh-server
sudo -u ding-ssh ding-ssh-server serve --model web \
  --host 127.0.0.1 --port 20090 --data-dir /var/lib/ding-ssh-server
```

Open `http://127.0.0.1:20090` on the server host. For remote access, use an HTTPS reverse proxy with WebSocket support and set `--public-origin` to the origin used by the browser. For direct HTTPS, use `--tls-cert` and `--tls-key`. The server shell stays off unless you pass `--allow-server-terminal`. [Administrator password reset and systemd setup](build/server/README-server.md)

## Build from source

The project uses Go, Wails 3.2.0, Vue 3, TypeScript, xterm.js, and SQLite. Use the Go and Node.js versions in [go.mod](go.mod) and [.nvmrc](.nvmrc). macOS needs Xcode Command Line Tools. Windows installer builds require NSIS. Linux desktop builds need GTK and WebKitGTK development packages. See the [platform build guide](build/README.md).

```sh
# macOS / Windows
go install github.com/wailsapp/wails/v3/cmd/wails3@v3.2.0
# For Linux GTK 3, use this command instead
# GOFLAGS=-tags=gtk3 go install github.com/wailsapp/wails/v3/cmd/wails3@v3.2.0

npm --prefix frontend ci
wails3 dev
```

`wails3 task build` writes desktop artifacts to `build/bin/`. Run `wails3 task bindings` after changing Go bindings or exported models. Point `DING_SSH_DEV_CONFIG_DIR` at a separate absolute path to isolate test data from your everyday profile.

<details>
<summary>Tests and server packaging</summary>

```sh
npm --prefix frontend test
npm --prefix frontend run build
go test ./...                     # macOS / Windows
go test -tags gtk3 ./...          # Linux GTK 3
CGO_ENABLED=0 go test -tags server ./... -timeout=120s  # Linux Server
```

With Task installed, build the standalone server on Linux without the Wails CLI or GTK.

```sh
task build:server
APP_VERSION=1.2.5 task package:server
```

Binaries go to `build/server/bin/` and archives to `build/packages/server/`. See the [Taskfile](Taskfile.yml), [branch CI](.github/workflows/ci.yml), and [release workflow](.github/workflows/release.yml).

</details>

<details>
<summary>Desktop debugging and MCP</summary>

Enable the HTTP API, SSE, and Streamable HTTP MCP under **Settings → Debug mode** when needed. The default listener is `127.0.0.1:8765` with the MCP endpoint at `/mcp`. Clients authenticate with Bearer tokens and receive separate capability and scope permissions. Protected actions prompt for native confirmation.

For stdio clients, run `go build -o build/bin/ding-ssh-mcp ./cmd/ding-ssh-mcp` and replace the example path below with the absolute path to the binary.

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

The bridge discovers the service through `debug.json` in the data directory. It also accepts `DING_SSH_DEBUG_URL` and `DING_SSH_DEBUG_TOKEN`. Choose the `operations`, `debug`, or `full` tool catalog. [MCP tools and permissions (Chinese)](docs/MCP任务与文件接口.md)

</details>

[Workspace](frontend/src/) · [SSH and SFTP](internal/sshx/) · [Recording](internal/recording/) · [Logging guide](docs/logging.md) · [MIT License](LICENSE) · [Font licenses](frontend/public/licenses/fonts/)
