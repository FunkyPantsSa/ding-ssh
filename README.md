简体中文 | [English](README.en.md)

<div align="center">
  <img src="frontend/icon/ding.png" width="240" alt="ding-ssh 应用图标">
  <h1>ding-ssh</h1>
  <p><strong>一个工作区，管理 SSH 终端、SFTP、隧道和本机 shell。</strong></p>
</div>

[![CI](https://github.com/FunkyPantsSa/ding-ssh/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/FunkyPantsSa/ding-ssh/actions/workflows/ci.yml)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)

**ding-ssh** 是 Go + Wails v3 + Vue 3 构建的 SSH 工作台。桌面版把连接、终端、文件和运行状态放在同一窗口，配置保存在本机；独立的 Linux 服务端则提供带管理员登录的浏览器工作区。桌面调试模式还提供 HTTP、SSE 和 MCP 接口，供脚本与 AI 客户端在明确授权后使用。

`main` 为稳定分支，`dev` 用于日常开发。正式安装包见 [GitHub Releases](https://github.com/FunkyPantsSa/ding-ssh/releases)，版本变化见 [CHANGELOG](CHANGELOG.md)。

## 目录

- [功能](#功能)
- [安装与上手](#安装与上手)
- [sudo 密码助手](#sudo-密码助手)
- [资源与性能监控](#资源与性能监控)
- [浏览器服务器模式](#浏览器服务器模式)
- [MCP 与自动化](#mcp-与自动化)
- [数据与安全](#数据与安全)
- [快捷键](#快捷键)
- [开发与测试](#开发与测试)
- [项目结构](#项目结构)
- [CI 与发布](#ci-与发布)
- [文档与许可](#文档与许可)

## 功能

| 模块 | 当前能力 |
| --- | --- |
| 串口连接 | 桌面本机串口枚举、临时连接与保存配置，支持快速连接、终端分屏和断开后手动重开 |
| SSH 连接 | 密码、私钥、SSH Agent、自动选择认证；连接进度、心跳、断线重连、主机指纹确认；最多 5 级保存的跳板机与 JumpServer 模式 |
| 会话管理 | 多层分组、搜索、拖拽归组、复制配置；OpenSSH Config 预览导入，支持跳过、创建副本、覆盖及差异比较 |
| 终端工作区 | 多标签、横向/纵向分屏、拖拽分屏、终端搜索、WebGL 渲染及降级；命令补全、本地历史、全局命令面板 |
| SFTP | 文件与目录上传下载、拖拽上传、重命名、删除、新建目录、传输进度与取消、限速；终端与文件面板目录双向联动；Zmodem（rz/sz）支持 |
| 隧道 | 本地转发、远程转发、动态 SOCKS5、反向 SOCKS5；启停、重启与编辑 |
| 本机终端 | Windows PowerShell / cmd、macOS zsh / bash、Linux shell，使用本机 PTY |
| sudo 助手 | 按服务器启用；识别 `sudo -i` / `sudo -s` 提示，在光标处显示密码弹框，支持可配置倒计时和手动输入 |
| 监控 | 远端 CPU、内存、磁盘、网络与进程信息；独立的应用性能页，展示进程资源、运行时状态和最近 5 分钟趋势 |
| 外观与语言 | 主题色板、自定义 ANSI 色、背景、字体、材质与缩放；简体中文 / English 即时切换 |
| 数据与更新 | 加密凭据、可选主密码、加密 `.dingpack` 导入导出；桌面版 `main` / `dev` 更新通道、下载校验与安装 |
| 浏览器模式 | Linux amd64 独立服务端、管理员登录、浏览器终端和文件传输；独立数据目录，无 GTK / 桌面窗口依赖 |
| 自动化 | 桌面调试模式的 HTTP API、SSE、MCP，以及独立 stdio 桥；能力开关、客户端范围、原生审批与可选持久审计 |

浏览器模式与桌面模式的权限、文件访问和认证能力不同，见[浏览器服务器模式](#浏览器服务器模式)。

## 安装与上手

### 下载

正式 Release 提供以下产物，并附 `SHA256SUMS.txt`：

| 平台 | 安装包 |
| --- | --- |
| macOS Apple Silicon | `ding-ssh-<version>-macos-arm64.dmg` / `.app.zip` |
| Windows x64 | `ding-ssh-<version>-windows-amd64-setup.exe` / `.zip` |
| Linux x64 桌面 | `.AppImage` / `.deb` / `.tar.gz` |
| Linux x64 服务端 | `ding-ssh-server-<version>-linux-amd64.tar.gz` |

当前发布工作流不生成 macOS Intel 安装包；可在 Intel Mac 上从源码构建。macOS 构建为临时签名且未公证，首次打开可在 Finder 里右键选择「打开」。Linux 桌面版需要 GTK3 和 WebKitGTK 4.1（`.deb` 声明运行依赖）；服务端不需要这些组件。Windows 需要 WebView2 运行时。

Windows 安装器支持选择目录并提供卸载入口。在受保护目录更新时，安装助手会单独请求 UAC 权限；取消授权会保留旧版本。用户配置与安装目录分开保存。

### 第一次连接

1. 打开应用，在「会话管理 → 新建会话」中选择 SSH，填写名称、地址、端口和用户名。
2. 选择密码、私钥、SSH Agent 或自动选择认证；按需设置分组、跳板机和凭据引用。
3. 首次连接时，通过可信渠道核对 SHA256 主机指纹，再选择「信任并连接」。主机密钥变化会中止连接，需要重新确认。
4. 双击服务器进入终端。右侧工具面板可切换 SFTP 与远端状态；连接较慢时可展开连接进度查看原因。
5. 使用设置调整主题、语言、字体、关闭确认和更新通道。切换语言不会关闭现有终端会话。

桌面版可预览导入 `~/.ssh/config`，导入的是配置快照，不会回写原文件，也不会执行 `ProxyCommand` / `LocalCommand` 等 shell 指令。通过 `.dingpack` 搬家时，请使用强口令并妥善保存配置包。

### 串口控制台

桌面版在 **会话管理 → 新建会话 → 串口** 中选择本机端口。默认参数为 **115200 8N1、Enter 发送 CR、无流控**。用「仅连接」可以直接打开设备，使用「保存并连接」可把配置留在原分组里，之后从快速连接打开。端口打开后，由用户在设备提示符处手动输入账号和密码。打开端口可能改变控制线状态并使部分设备复位。

Windows 如需安装适配器驱动，请使用设备厂商提供的版本。Linux 请核对端口的所属组或设备 ACL。拔插后，在原标签核对设备和端口，再选择「重新打开」或「修改参数」。应用启动时不会自动打开串口。

端口、通信参数和可选的 USB 标识保存于本机独立配置，并随分组调整。加密 `.dingpack` 导出保留 SSH 配置和显式分组，排除串口配置。桌面可通过 `DING_SSH_DISABLE_SERIAL=1` 关闭串口入口。启用串口时，调试 JavaScript 执行关闭，串口标签上的工作区观测和自动化受限。启用 CDP 的启动配置不加载串口服务。

### 使用隧道

| 模式 | 谁使用监听端口 | 连接目标的位置 |
| --- | --- | --- |
| 本地转发 | 运行 ding-ssh 的主机 | SSH 服务器侧 |
| 远程转发 | SSH 服务器侧 | 运行 ding-ssh 的主机 |
| 动态 SOCKS5（`-D`） | 本机应用 | SSH 服务器侧 |
| 反向 SOCKS5（`-R`） | SSH 服务器上的应用 | 运行 ding-ssh 的主机 |

SOCKS5 支持 TCP CONNECT。反向 SOCKS5 需要远端允许远程转发；代理无认证，只应对可信服务器启用，保持回环监听并限制网络访问。它可以访问本机可达的内网及回环服务，用完请停止隧道。

## sudo 密码助手

在服务器编辑页开启「sudo 自动填写密码」，并设置「自动提交等待时间」：**默认 5 秒，可设置 1–20 秒的整数**。保存后重新连接生效。

识别到支持的 `sudo -i` / `sudo -s` 密码提示后，终端光标附近会显示倒计时。可以立即提交、改为手动输入，或按 Esc 取消；在终端输入或粘贴也会取消当前自动提交。只有保存的登录密码会被自动使用，私钥口令不会当作 sudo 密码。密码错误后的重试改为手动输入。

这项功能默认关闭，不适用于 JumpServer 模式；再次 SSH、`su`、tmux / screen、容器和多行粘贴等可能改变终端上下文的操作会使助手暂停，重新连接后恢复。提示识别不是通用 shell 解析器，遇到自定义提示时请手动输入。此功能独立于 MCP 的 `terminal.sudo` / `sudo.credential` 权限。

## 资源与性能监控

- **远端状态**：终端侧栏和底部状态区展示所连接服务器的资源信息，可切换单次采集与实时刷新；远端状态不等于本机应用开销。
- **设置 → 性能**：展示 ding-ssh 应用进程与本机终端任务的 CPU / RSS、Go 运行时、前端延迟、输出积压和进程明细，包含最近 5 分钟的 CPU、内存与可用 GPU 指标趋势。
- 支持 1 秒 / 2 秒采样、暂停和手动刷新；「后台记录」默认关闭，开启后离开性能页仍会采样。桌面版可导出性能诊断。
- CPU 以单核 100% 计算；RSS 相加可能重复计算共享页，Go 堆已包含在主进程 RSS 内。GPU 直接计时不包含 WindowServer 代做的合成开销，零值不表示没有 GPU 成本。
- Windows 支持应用进程树与本地终端任务的 CPU 和内存工作集采样。GPU 指标取决于平台能力，不支持或读取失败的指标会明确显示状态。浏览器模式分别展示服务端资源与当前浏览器页面状态，不能读取访问者浏览器的完整进程资源。

## 浏览器服务器模式

`ding-ssh-server` 是面向 **Linux amd64** 的独立无界面程序。在服务器上运行，通过浏览器访问工作区；管理员登录与 SSH 账号是两套独立凭据。服务端使用显式的私有数据目录，不读取桌面配置或系统钥匙串。

先安装发行包中的二进制，并创建专用的非 root `ding-ssh` 用户和组。以下命令会交互式读取并确认管理员密码，不把密码放进命令行：

```bash
sudo install -d -o ding-ssh -g ding-ssh -m 700 /var/lib/ding-ssh-server
sudo -u ding-ssh ding-ssh-server admin init \
  --data-dir /var/lib/ding-ssh-server

sudo -u ding-ssh ding-ssh-server serve --model web \
  --host 127.0.0.1 --port 20090 \
  --data-dir /var/lib/ding-ssh-server
```

`admin init` 不会覆盖已有管理员。需要重置时先停止服务，再运行 `ding-ssh-server admin reset --data-dir /var/lib/ding-ssh-server`，随后重启。也可通过 `--password-file FILE` 从仅属主可读的文件初始化或重置密码，用后删除该文件。所有命令必须使用同一数据目录，启动服务必须显式指定 `--model web`。

部署时请注意：

- 默认仅监听 `127.0.0.1:20090`。需要远程访问时，推荐通过 HTTPS 反向代理，并设置 `--public-origin https://ssh.example.com`；代理应支持 WebSocket。也可用 `--tls-cert FILE --tls-key FILE` 直接启用 HTTPS。
- `--host 0.0.0.0` 会扩大暴露范围。跨不可信网络访问应使用 HTTPS 与防火墙；浏览器登录使用 HttpOnly 会话 cookie、CSRF 校验与失败登录限速。
- 浏览器连接仅支持密码或上传/粘贴的私钥内容，不读取服务端 SSH Agent、私钥文件路径或额外的 `known_hosts` 文件路径。
- 浏览器中的「本地」转发和终端发生在**运行服务的主机**，不是访问者的电脑。本机 shell 默认关闭，只有 `--allow-server-terminal` 明确开启后可用。
- 桌面原生窗口操作、开机自启、原生文件选择、应用自动更新和桌面调试控制面不作为浏览器功能开放。

安装包包含 systemd 单元，以非 root 用户运行并启用目录隔离。完整部署说明见 [服务端说明](build/server/README-server.md)，命令帮助见 `ding-ssh-server --help`。

## MCP 与自动化

桌面版在「设置 → 调试模式」开启控制面；默认关闭。启用后默认在 `127.0.0.1:8765` 监听，端口可配置，填 `0` 自动选择空闲端口。实际地址、状态和授权信息以设置页及配置目录中的 `debug.json` 为准。

支持直接连接 Streamable HTTP MCP 端点 `/mcp`，也支持 HTTP API、SSE 事件流和 stdio 桥。终端读取/输入、连接、凭据使用、远端文件读写、配置修改、UI 观测等分别授权；新启用时只开放基础元信息。可为不同客户端签发独立 token，限制服务器、会话、路径与有效期。

**授权边界：**

- HTTP 使用 `Authorization: Bearer <token>`，不接受 query token。token 属于敏感信息，不应提交进仓库或共享截图。
- 扩大权限及受保护操作需要独立的原生确认；远端写入还必须命中非空的写入白名单和客户端路径范围。
- `exec.local`、`automation.trusted`、`eval` 等允许高权限执行，只应授予完全信任的本机自动化。
- stdio 的工具目录配置只改变工具发现范围，不改变权限。工具以实际 `tools/list` / `GET /v1/tools` 返回为准。
- 调试 HTTP 控制面不是浏览器服务端登录入口；它不提供 TLS / OAuth。保持回环监听，远程调试优先使用 SSH 端口转发。

构建并配置 stdio 客户端：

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

默认从桌面配置目录的 `debug.json` 自动发现地址和 token，也支持 `DING_SSH_DEBUG_URL` / `DING_SSH_DEBUG_TOKEN`。`operations` 适合日常运维，`debug` 面向界面调试，`full` 为完整工具目录。只有需要自动启动隔离测试实例时才使用 `--launch` / `--profile`；不要把开发测试授权用于日常配置。

接口用法与任务、文件写入流程见 [MCP 任务与文件接口](docs/MCP任务与文件接口.md)。

## 数据与安全

桌面数据目录为 `os.UserConfigDir()/ding-ssh`：Windows 通常是 `%APPDATA%\ding-ssh`，macOS 是 `~/Library/Application Support/ding-ssh`，Linux 是 `$XDG_CONFIG_HOME/ding-ssh` 或 `~/.config/ding-ssh`。服务端使用 `--data-dir` 指定的独立目录。

- **存储**：SQLite（WAL）保存服务器、凭据、分组、设置和命令历史；支持旧 JSON 数据迁移。
- **凭据**：敏感字段使用 AES-256-GCM 加密。桌面默认使用系统钥匙串，保留已有文件密钥的兼容路径；新配置在钥匙串不可用时可使用目录中的私有密钥文件。可启用基于 Argon2id 的主密码。服务端不使用桌面钥匙串。
- **忘记主密码** 更换和关闭主密码都需要当前密码。如果工作台仍然解锁，请先在「设置 → 导入导出」导出 .dingpack，另存导出密码。如已锁定，退出应用后保留完整的原数据目录，给目录改名再启动即可新建配置。用导出密码导入备份并设置新的主密码。新配置不能解密旧保险库。没有主密码或可用备份，原加密凭证无法恢复。
- **空闲自动锁屏** 在桌面版「设置 → 安全」启用启动主密码后，可选择 1、5、10、15、30 或 60 分钟，默认关闭。主窗口和独立窗口共用计时，终端输出不会延长时间。锁屏保留会话，输入主密码后恢复所有窗口。关闭主密码会同时关闭自动锁屏。此功能只锁定桌面界面，不能替代系统锁屏。
- **备份**：桌面版提供口令加密 `.dingpack`，包含服务器、凭据和分组，最多 500 台服务器。数据库、密钥和安全元数据属于同一份配置；请勿只复制数据库后删除原密钥，也不要把含密钥的数据目录当作无敏感信息的备份。
- **主机信任**：新指纹需要确认，变更会拦截，撤销记录会拒绝。用户 OpenSSH 信任源只读；自动重连和无界面调用不会替你批准新主机。
- **日志与审计**：日志由 `internal/logx` 脱敏并轮转；持久审计为可选功能。分享诊断前仍应检查地址、路径和业务内容。日志说明见 [logging.md](docs/logging.md)。
- **联网行为**：桌面无需应用账号；主动 SSH、更新检查和按需字体下载会访问相应网络服务。更新可在设置中关闭自动检查。

开发/自动化可设置绝对路径 `DING_SSH_DEV_CONFIG_DIR` 隔离数据库、日志和测试密钥；它不会访问日常系统钥匙串。生产运行不要设置此变量。

## 快捷键

| 快捷键 | 作用 |
| --- | --- |
| `Ctrl/Cmd+K` | 命令面板 |
| `Command+D` (macOS) / `Ctrl+W` (Windows, Linux) | 关闭当前工作区标签 |
| `Ctrl+1` … `Ctrl+9` | 切换标签 |
| `Ctrl/Cmd+B` | 展开/收起左侧导航 |
| `Ctrl/Cmd+Shift+B` | 展开/收起右侧工具面板 |
| `Ctrl/Cmd+F` | 搜索终端缓冲区；Enter / Shift+Enter 跳转 |
| `Ctrl+Shift+C` / `Cmd+C` | 复制终端选区 |
| `Ctrl+V` / `Ctrl+Shift+V` / `Cmd+V` / `Shift+Insert` | 粘贴到终端 |
| `Ctrl+=` / `Ctrl+-` / `Ctrl+0` | 终端字号放大/缩小/恢复 |
| `Alt+↓`（可配置） | 进入补全候选导航 |

`Ctrl+C` 保留为终端中断。部分组合键受操作系统和浏览器保留键限制。

## 开发与测试

### 环境

- Go：以 [`go.mod`](go.mod) 为准，当前工具链 `go1.26.10`。
- Node.js：`>=22.12`，建议使用 [`.nvmrc`](.nvmrc) 指定的版本；前端使用 npm lockfile。
- 桌面 CLI：Wails `v3.1.0`。macOS 需要 Xcode Command Line Tools；Windows 打包安装器需要 NSIS。
- Linux 桌面构建需要 `build-essential`、`pkg-config`、`libgtk-3-dev`、`libwebkit2gtk-4.1-dev`、`libayatana-appindicator3-dev`、`librsvg2-dev`；GTK3 构建使用 `-tags gtk3`。

```bash
# macOS / Windows 安装 CLI；Linux GTK3 使用下一条替代
go install github.com/wailsapp/wails/v3/cmd/wails3@v3.1.0
# GOFLAGS=-tags=gtk3 go install github.com/wailsapp/wails/v3/cmd/wails3@v3.1.0

npm --prefix frontend ci
wails3 dev                           # 开发：前端热更新 + Go 重编译
wails3 task build                    # 桌面生产构建，输出 build/bin/
```

修改导出后端模型或绑定方法后运行 `wails3 task bindings`，再构建前端。平台打包入口及可用任务见 [`Taskfile.yml`](Taskfile.yml) 与 [`build/README.md`](build/README.md)。Windows PATH 辅助脚本位于 `scripts/dev/`。

```bash
# 前端单元/组件测试、类型检查与构建
npm --prefix frontend test
npm --prefix frontend run build

# Go 测试；Linux 桌面改用 go test -tags gtk3 ./...
go test ./...

# 无 GTK 的服务端测试
CGO_ENABLED=0 go test -tags server ./... -count=1 -timeout=120s

# 完整本地 UI 门禁：构建、测试、体积预算、主题 token 检查
bash scripts/verify-ui2.sh
```

PTY 测试依赖真实伪终端权限；沙箱环境可能跳过相关用例，发布前还应以原生系统 CI 为准。

服务端交叉构建与打包不需要 Wails CLI 或 GTK：

```bash
# 需要 Node、Go 和 Task；也可将 task 换成 wails3 task
# 先构建嵌入前端，再交叉编译 Linux amd64 二进制
task build:server
APP_VERSION=1.2.3 task package:server

# 已有 frontend/dist 时复用；缺少 index.html 会报错
SKIP_FRONTEND=true APP_VERSION=1.2.3 task package:server
```

二进制位于 `build/server/bin/`，服务端压缩包与校验文件位于 `build/packages/server/`。构建输出、依赖目录和本地测试资料不应提交到仓库。

## 项目结构

```text
main.go / server_main.go   桌面 / server build tag 入口
internal/apphost/         应用服务、桌面与浏览器门面
internal/sshx/            SSH、SFTP、隧道、主机信任、sudo、远端状态
internal/localterm/       本机 PTY
internal/store/           SQLite、迁移、导入导出
internal/cryptox/         凭据保险库
internal/webserver/       浏览器登录、会话、CSRF 与网关
internal/servercli/       服务端命令行、初始化与数据目录锁
internal/debugsrv/        HTTP / SSE / MCP 控制面
internal/resourcemonitor/ 应用进程资源采样
internal/updater/         桌面更新
cmd/ding-ssh-mcp/          MCP stdio 桥
frontend/src/             Vue 界面、状态、终端与双语文案
frontend/bindings/        Wails 生成的 TypeScript 绑定
build/                    平台资源、安装器与 systemd 单元
scripts/                  打包、版本、质量门禁与审计脚本
docs/                     接口、安全设计与验证说明
```

## CI 与发布

[`ci.yml`](.github/workflows/ci.yml) 负责分支测试、前端检查、原生 Windows 测试和桌面/服务端打包；`main` / `dev` 成功构建会更新各自的 `main-latest` / `dev-latest` 预发布更新通道。它们是滚动分支构建，不等同于版本标签的正式 Release。

[`release.yml`](.github/workflows/release.yml) 在版本标签推送时运行预检，构建 macOS arm64、Windows amd64、Linux amd64 桌面包及 Linux amd64 服务端包，汇总校验和后发布 GitHub Release。正式发布应先完成本地测试和稳定分支 CI，再在对应的 `main` 提交上创建版本标签；发布后核对 Release 工作流与全部安装包。

## 文档与许可

- [MCP 任务与文件接口](docs/MCP任务与文件接口.md)
- [服务端安装与 systemd](build/server/README-server.md)
- [平台构建与打包](build/README.md)
- [日志规范](docs/logging.md)
- [版本记录](CHANGELOG.md)

代码采用 [MIT 许可证](LICENSE)。随应用分发的字体保留各自的许可证，见 `frontend/public/licenses/fonts/` 与 `frontend/src/assets/fonts/`。
