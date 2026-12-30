简体中文 | [English](README.en.md)

<div align="center">
  <img src="frontend/icon/ding.png" width="144" alt="ding-ssh 应用图标">
  <h1>ding-ssh</h1>
  <p>在一个工作区使用 SSH、串口、本机终端和 SFTP。</p>
</div>

[![CI](https://github.com/FunkyPantsSa/ding-ssh/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/FunkyPantsSa/ding-ssh/actions/workflows/ci.yml)
[![MIT License](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)

ding-ssh 是基于 Go、Wails v3、Vue 3 和 xterm.js 的 SSH 工作台。桌面版面向 macOS、Windows 和 Linux，无需注册应用账号。独立 Linux 服务端提供带管理员登录的浏览器工作区。两个版本都支持 SSH 终端、SFTP、隧道、远端资源监控，并可切换简体中文和英文。

[下载正式版](https://github.com/FunkyPantsSa/ding-ssh/releases/latest) · [下载开发版](https://github.com/FunkyPantsSa/ding-ssh/releases/tag/dev-latest) · [查看变更日志](CHANGELOG.md)

## 下载与安装

| 平台 | 正式发布产物 |
| --- | --- |
| macOS Apple Silicon | `ding-ssh-<version>-macos-arm64.dmg` 或 `.app.zip` |
| Windows x64 | `ding-ssh-<version>-windows-amd64-setup.exe` 或 `.zip` |
| Linux x64 桌面 | `.AppImage`、`.deb` 或 `.tar.gz` |
| Linux x64 浏览器服务端 | `ding-ssh-server-<version>-linux-amd64.tar.gz` |

正式发布附带 `SHA256SUMS.txt`。macOS 包使用临时签名（ad hoc）。Windows 桌面版需要 WebView2，Linux 桌面版需要 GTK3 和 WebKitGTK 4.1。Intel Mac 可从源码构建。Linux 浏览器服务端无需安装桌面组件。

本文描述当前源码。正式版对应发布标签，`main` 和 `dev` 的滚动构建分别发布到 `main-latest` 和 `dev-latest`。[发布列表](https://github.com/FunkyPantsSa/ding-ssh/releases)

桌面版可在 **设置 → 关于 → 应用更新** 选择 `main` 或 `dev` 渠道，并检查更新。

## 开始使用

### 连接 SSH

1. 打开 **会话管理 → 新建会话**，选择 SSH，填写名称、主机、端口和用户名。
2. 选择密码或私钥认证。桌面版也支持 SSH Agent 和自动选择。
3. 保存并连接。首次连接时通过可信渠道核对主机的 SHA256 指纹，再确认信任。连接进度会显示握手、认证和终端启动状态。
4. 在工作区右侧打开 **SFTP** 或 **监控**。常用连接可保存到多级分组，也可以从快速连接或命令面板打开。

支持连接心跳、断线重连、最多五级已保存的 SSH 跳板机，以及用于交互式网关的 JumpServer 模式。桌面版可预览导入 OpenSSH 配置快照，比较差异并选择跳过、创建副本或覆盖。

### 多终端与分屏

同一连接配置和认证身份的新终端会**共用一条 SSH 连接**。每个终端有独立的 PTY、Shell、输入输出和滚动历史。关闭一个终端只结束它的通道，最后一个终端关闭后才释放 SSH 连接和跳板链。底层连接断开时，同一连接上的终端都会受影响。终端、SFTP 和后台 SSH 命令都占用远端允许的会话通道。

在 **设置 → 通用 → 合并相同终端** 可以开启界面分组，默认关闭。SSH 连接复用在两种布局下都生效。

- **切换和新建**　同一连接在侧栏显示一行，数量标记表示已打开的终端数。在顶部切换、双击重命名，或点 `+` 新建终端。关闭后释放的编号可供新终端使用。
- **关闭和编辑**　点击侧栏分组或「分屏 · N」标签上的关闭按钮，确认后才会断开该组全部终端。即使关闭了普通标签页的确认提示，整组关闭仍会弹窗。右键可直接编辑连接配置，组内有多个终端时默认选中最近使用的终端。
- **建立分屏**　把终端标签拖到终端区域的上、下、左或右边缘。合并模式下，同一 SSH 组或本地终端组的窗格收拢成一个「分屏 · N」标签，其他终端仍各自显示。传统布局也支持跨连接分屏。
- **取消分屏**　点「取消分屏」，或将整个分屏标签拖到顶部空白处或底栏。拖动窗格标题到同一落点，或点窗格内的「移出」，只移出该窗格。终端保持运行。

桌面版可将指定终端打开到独立窗口。终端还支持缓冲区搜索、命令历史与补全、WebGL 渲染、字体和主题配置。

桌面版默认在右侧面板打开 SFTP。在 **设置 → 通用 → 独立 SFTP 窗口** 中开启后，点击 **SFTP** 会打开一个可移动、可缩放的双栏窗口。左侧是本机目录，右侧是远端目录。选中文件或目录后可用按钮或在两栏间拖放来传输，底部可查看进度和历史、暂停或取消任务。在窗口内浏览目录不会改变终端工作目录。删除前请确认所在侧和路径，删除操作不会经过回收站。

### 串口与本机终端

桌面版在 **会话管理 → 新建会话 → 串口** 中选择本机端口。默认参数为 **115200 8N1、Enter 发送 CR、无流控**。用「仅连接」打开临时控制台，或用「保存并连接」复用端口和参数。拔插后可在原标签核对设备再手动重新打开。若系统无法访问端口，请检查适配器驱动和端口权限。打开端口可能改变控制线状态并使部分设备复位。

桌面本机终端使用原生 PTY，支持 Windows 的 PowerShell / cmd 和 macOS、Linux 的本机 Shell。浏览器中的服务端终端仅在部署者显式开启后可用。

### 终端录制与回放

桌面版录制默认关闭。在 **设置 → 终端录制 → 录制设置** 打开启用开关，选择 SSH、本机终端或串口，选择记录输入及输出或仅记录输出，再保存。可以按服务器排除 SSH 会话。

- **保存格式**　默认选择加密保存。启用录制时需验证主密码，解锁工作台后会自动恢复已启用的加密录制。明文保存需重新验证主密码，会生成可直接阅读的 TXT 和配套回放文件。默认目录为系统文稿目录下的 `DING-SSH/Recordings`，可以更改。在线会话从启用时开始录制，明文切换加密并验证主密码后，会自动接续为新的加密录制。
- **录制状态**　终端底栏右侧可暂停、继续或查看当前录制。开启「精简录制状态栏」后，底栏显示圆点和悬停状态，在「录制设置」的「当前终端」中操作。
- **压缩和目录**　新回放文件按事件自动压缩，加密录制在加密前压缩。可读 TXT 保持原样。新 SSH 录制目录以终端名开头，并带有区分同名连接的标识。即使录制内容加密，文件夹名称仍然可见。旧录制可继续回放。
- **回放与清理**　在同页切到「录制回放」，按服务器、日期、格式、状态或终端编号筛选。可以拖动时间轴、逐事件查看终端画面或输入记录，也可导入 `.dingrec`、保护记录和预览清理。每次打开加密录制都需验证当前主密码。旧版及其他设备的录制如无法直接解密，需补充创建文件时的密码。成功打开后，解密密钥由本机保险库加密保管，更换主密码后仍可回放。自动清理默认关闭。

可识别的密码提示会触发过滤。自定义提示、命令参数和程序输出仍可能包含敏感内容，处理敏感信息时可先暂停录制。

## 文件、隧道和远端状态

| 功能 | 用法 |
| --- | --- |
| SFTP 文件管理 | 在右侧面板上传或下载文件与目录，支持拖拽上传、改名、删除、建目录、限速和取消。终端工作目录可与文件面板联动，终端也支持 Zmodem（`rz` / `sz`）。 |
| SSH 隧道 | 支持本地转发、远程转发、动态 SOCKS5 与反向 SOCKS5。可以编辑、启动、停止和重启。SOCKS5 支持 TCP CONNECT，请将无认证的代理限制在可信访问范围内。 |
| 远端监控 | 从终端底栏或监控面板查看远端 CPU、内存、磁盘、网络和进程。支持单次采集和实时刷新，可关闭登录后自动采集。 |
| 应用性能 | **设置 → 性能** 展示应用与本机终端任务的 CPU、内存和运行时指标，以及最近五分钟的趋势。GPU 指标随平台能力提供，桌面版可导出诊断。 |

桌面版重复下载文件夹时会显示实际保存位置并请求覆盖确认。同名文件会更新，目录里仅在本地存在的文件会保留。

如需 sudo 自动填写，在服务器编辑页按需启用。助手在识别到支持的 `sudo -i` / `sudo -s` 密码提示后显示倒计时，默认 5 秒，可设为 1–20 秒。可立即提交、手动输入或取消。助手使用保存的登录密码，默认关闭，JumpServer 模式下不可用。

## 浏览器服务器模式

`ding-ssh-server` 是独立的 Linux x64 程序。它使用单独的数据目录，管理员密码用于登录工作区，SSH 凭据用于连接远端。解压发行包并安装二进制，创建专用的非 root `ding-ssh` 用户和组后运行以下命令。初始化会交互式读取管理员密码。

```sh
sudo install -d -o ding-ssh -g ding-ssh -m 700 /var/lib/ding-ssh-server
sudo -u ding-ssh ding-ssh-server admin init \
  --data-dir /var/lib/ding-ssh-server
sudo -u ding-ssh ding-ssh-server serve --model web \
  --host 127.0.0.1 --port 20090 \
  --data-dir /var/lib/ding-ssh-server
```

在服务端本机打开 `http://127.0.0.1:20090` 登录。远程访问时，可使用支持 WebSocket 的 HTTPS 反向代理，并设置 `--public-origin` 为浏览器实际访问的源。也可用 `--tls-cert` 和 `--tls-key` 启用直接 HTTPS。

- `admin init` 只初始化一次。重置时先停服务，再用同一数据目录运行 `admin reset`。两条命令也可通过 `--password-file` 读取仅属主可读的文件。
- 浏览器支持密码和上传或粘贴的私钥内容。SSH Agent、私钥文件路径和附加 `known_hosts` 文件路径属于桌面连接方式。
- 浏览器里的本地转发发生在服务端主机。服务端 Shell 默认关闭，使用 `--allow-server-terminal` 才会开启。
- 串口、终端录制与回放、原生独立窗口、自启动、自动更新和桌面调试接口属于桌面版。

发行包附带 systemd 单元。[部署与 systemd 说明](build/server/README-server.md)

## 配置、凭据与备份

| 系统 | 默认桌面数据目录 |
| --- | --- |
| macOS | `~/Library/Application Support/ding-ssh` |
| Windows | `%APPDATA%\ding-ssh` |
| Linux | `$XDG_CONFIG_HOME/ding-ssh` 或 `~/.config/ding-ssh` |

SQLite 保存连接、分组、设置和命令历史。首次使用或升级后尚未设置主密码时，必须先设置主密码。应用通过 Argon2id 派生密钥，用 AES-256-GCM 加密服务器和凭证中的密码、私钥口令和内嵌私钥。已有凭证会自动重新加密。服务器名称、地址、命令历史及外部私钥文件不在此加密范围内。首次连接需要确认主机指纹，主机密钥变更或被撤销时会阻止连接。

**请务必牢记主密码，遗忘后无法找回。** 启动解锁、查看或复制已保存的密码和私钥、导入导出配置、启用录制和查看加密回放都需要验证主密码。在桌面 **设置 → 安全** 可更换主密码和设置空闲自动锁屏。锁屏保留会话，输入主密码即可继续。**设置 → 导入导出** 使用当前主密码加密 `.dingpack` 备份，包含 SSH 配置、凭据和分组。串口配置独立保存在本机。更换主密码后请重新导出备份。旧备份和复制到其他设备的加密录制仍需创建时的密码。迁移原始数据目录时请一并保留安全元数据。

## MCP 与调试接口

桌面版的 **设置 → 调试模式** 默认关闭。开启后可使用 HTTP API、SSE 和 Streamable HTTP MCP。默认地址为 `127.0.0.1:8765`，MCP 端点为 `/mcp`，实际地址和连接信息见设置页。客户端使用 Bearer token，各能力和作用范围需单独授权，受保护的操作会请求原生确认。

需要 stdio 的客户端可以从源码构建桥接程序。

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

桥接程序从桌面数据目录的 `debug.json` 发现调试服务，也支持 `DING_SSH_DEBUG_URL` 和 `DING_SSH_DEBUG_TOKEN`。工具目录可选 `operations`、`debug` 或 `full`，权限由应用和客户端规则决定。[MCP 接口与授权说明](docs/MCP任务与文件接口.md)

## 常用快捷键

| 快捷键 | 操作 |
| --- | --- |
| `Ctrl/Cmd+K` | 打开命令面板 |
| `Cmd+D`（macOS）或 `Ctrl+W`（Windows / Linux） | 关闭当前工作区标签 |
| `Ctrl/Cmd+1` 至 `Ctrl/Cmd+9` | 切换终端标签 |
| `Ctrl/Cmd+B` | 展开或收起左侧导航 |
| `Ctrl/Cmd+Shift+B` | 展开或收起右侧工具面板 |
| `Ctrl/Cmd+F` | 查找终端内容 |
| `Ctrl+Shift+C` 或 `Cmd+C` | 复制终端选区 |

`Ctrl+C` 保留为终端中断。浏览器可能优先处理部分组合键。

## 从源码开发

Go 版本以 [`go.mod`](go.mod) 为准，当前工具链为 `go1.26.10`。使用 Node.js `>=22.12`，[`.nvmrc`](.nvmrc) 给出了项目建议版本。桌面开发使用 Wails CLI `v3.2.0`。macOS 需要 Xcode Command Line Tools，Windows 安装器打包需要 NSIS，Linux 桌面版需安装 GTK3 与 WebKitGTK 开发依赖。[平台构建说明](build/README.md)

```sh
# macOS / Windows
go install github.com/wailsapp/wails/v3/cmd/wails3@v3.2.0
# Linux GTK3 使用这条安装命令
# GOFLAGS=-tags=gtk3 go install github.com/wailsapp/wails/v3/cmd/wails3@v3.2.0

npm --prefix frontend ci
wails3 dev
```

`wails3 task build` 构建桌面版并输出到 `build/bin/`。修改后端绑定方法或导出模型后，先运行 `wails3 task bindings`。开发时可将 `DING_SSH_DEV_CONFIG_DIR` 设为独立的绝对路径，以隔离配置、日志和测试密钥。

```sh
npm --prefix frontend test
npm --prefix frontend run build

# macOS / Windows 桌面测试
go test ./...

# Linux GTK3 桌面测试
go test -tags gtk3 ./...

# 在 Linux 上运行无桌面依赖的服务端测试
CGO_ENABLED=0 go test -tags server ./... -timeout=120s
```

使用 Task 构建和打包 Linux amd64 服务端，无需 Wails CLI 或 GTK。已生成 `frontend/dist/index.html` 时，可设置 `SKIP_FRONTEND=true` 复用前端产物。

```sh
task build:server
APP_VERSION=1.2.3 task package:server
```

二进制输出到 `build/server/bin/`，压缩包输出到 `build/packages/server/`。构建入口和发布流程见 [Taskfile](Taskfile.yml)、[分支 CI](.github/workflows/ci.yml) 和 [版本发布](.github/workflows/release.yml)。

## 项目结构与许可

| 路径 | 内容 |
| --- | --- |
| `frontend/src/`、`frontend/bindings/` | Vue 工作区、终端交互、中英文文案及生成的 Wails 绑定 |
| `internal/sshx/`、`internal/localterm/`、`internal/serialterm/` | SSH 传输和通道、SFTP、隧道、本机 PTY 及串口 |
| `internal/recording/` | 本地终端录制、回放、录制库和清理 |
| `internal/apphost/`、`internal/webserver/`、`internal/servercli/` | 应用服务、浏览器网关和服务端 CLI |
| `internal/store/`、`internal/cryptox/` | SQLite、配置迁移、导入导出和凭据保险库 |
| `internal/debugsrv/`、`cmd/ding-ssh-mcp/` | 桌面调试控制面和 MCP stdio 桥 |
| `build/`、`scripts/`、`docs/` | 平台资源、安装包、检查脚本和实现文档 |

[终端分组与分屏设计](docs/合并相同终端-TODO.md) · [串口说明](docs/串口登录功能开发方案.md) · [日志说明](docs/logging.md)

代码采用 [MIT](LICENSE) 许可。字体沿用各自的许可证。[分发字体许可](frontend/public/licenses/fonts/) · [源码中的字体许可](frontend/src/assets/fonts/)
