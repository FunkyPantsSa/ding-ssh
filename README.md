<div align="center">
  <img src="frontend/icon/ding.png" width="112" alt="ding-ssh">
  <h1>ding-ssh</h1>
  <p>把 SSH、本机终端、串口和文件传输放在同一个工作区。</p>
  <p><strong>简体中文</strong> · <a href="README.en.md">English</a></p>
  <p>
    <a href="https://github.com/FunkyPantsSa/ding-ssh/releases/latest"><strong>下载正式版</strong></a> ·
    <a href="https://github.com/FunkyPantsSa/ding-ssh/releases/tag/dev-latest">试用开发版</a> ·
    <a href="CHANGELOG.md">更新日志</a> ·
    <a href="https://github.com/FunkyPantsSa/ding-ssh/issues">反馈问题</a>
  </p>
</div>

[![CI](https://github.com/FunkyPantsSa/ding-ssh/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/FunkyPantsSa/ding-ssh/actions/workflows/ci.yml)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)

在一台服务器上开两个终端，一边部署，一边看日志。需要传文件时，可以把本机和远端目录放在独立窗口里对照。排查结束后，按时间回放这次操作。

**桌面版**支持 macOS、Windows 和 Linux。连接配置保存在本机，无需注册账号。**浏览器版**由你在 Linux 主机上部署，通过浏览器登录后使用 SSH、SFTP、隧道和远端监控。两个版本都提供简体中文和英文界面。

> [!IMPORTANT]
> **从旧版升级**　已有主密码继续有效。首次解锁后，建议按提示生成恢复码并单独保存。忘记主密码时，只能用恢复码重设。

[下载安装](#下载安装) · [连接与分屏](#连接与分屏) · [文件传输](#文件传输) · [录制与回放](#录制与回放) · [备份与迁移](#备份与迁移) · [浏览器版部署](#浏览器版部署) · [源码构建](#源码构建)

## 下载安装

从 [GitHub Releases](https://github.com/FunkyPantsSa/ding-ssh/releases/latest) 下载对应平台的文件。每个正式版本都附带 `SHA256SUMS.txt`，可用来核对下载文件。

| 使用环境 | 下载文件 | 安装提示 |
| --- | --- | --- |
| macOS · Apple Silicon | `macos-arm64.dmg` 或 `macos-arm64.app.zip` 结尾 | 将应用移入「应用程序」。使用临时签名，未公证。Intel Mac 可[从源码构建](build/README.md)。 |
| Windows · x64 | `windows-amd64-setup.exe` 或 `windows-amd64.zip` 结尾 | 安装器可补装 WebView2。使用 ZIP 包时，请先确认已安装 WebView2。 |
| Linux · x64 桌面 | `.deb`、`.AppImage` 或桌面版 `.tar.gz` | 需要 GTK 3 与 WebKitGTK 4.1。`.deb` 已声明依赖。 |
| Linux · x64 无桌面环境 | `ding-ssh-server-<版本>-linux-amd64.tar.gz` | 内含独立服务程序、systemd 单元和部署说明。 |

桌面版可在 **设置 → 关于 → 应用更新** 切换 `main` 和 `dev` 渠道。[main-latest](https://github.com/FunkyPantsSa/ding-ssh/releases/tag/main-latest) 和 [dev-latest](https://github.com/FunkyPantsSa/ding-ssh/releases/tag/dev-latest) 随分支更新。需要固定版本时，请下载对应版本标签下的安装包。

## 连接与分屏

1. 首次打开桌面版时，建议设置主密码，也可以暂时跳过。在 **会话管理 → 新建会话** 选择 SSH，填写名称、地址、端口和用户名。
2. 选择密码或私钥认证。桌面版还支持 SSH Agent 和自动选择。保存后连接，或从快速连接打开已有会话。
3. 首次连接时，通过可信渠道核对服务器的 SHA256 主机指纹，再确认信任。主机密钥发生变化时，先向管理员确认原因。
4. 再打开一个终端，把标签拖到终端区域的左、右、上或下边缘即可分屏。点击「移出」或「取消分屏」可以调整布局，终端会继续运行。

### 同一台服务器开多个终端

连接配置和认证身份相同时，终端可以共用 SSH 连接。每个终端有自己的 Shell、输入输出和滚动历史。关闭一个终端只结束对应通道。底层网络断开时，共用连接的终端都会受影响。

在 **设置 → 通用 → 合并相同终端** 开启分组，侧栏会把同一连接收拢为一行。在顶部点 `+` 新建终端，双击标签重命名，右键编辑连接。关闭整组或整个分屏时始终需要确认。此开关只改变布局，关闭分组后仍可复用 SSH 连接。

桌面版会拦截误触的刷新快捷键，例如 macOS 的 `⌘ R`。如果界面意外重载，只要应用进程和会话仍在运行，就能尝试恢复工作区并重新接入已有终端。恢复时不会重复发送命令。退出应用后，需要重新连接。

### 其他连接方式

| 场景 | 操作 |
| --- | --- |
| 经跳板机连接 | 在 SSH 会话中选择已保存的跳板机，最多五级。使用交互式堡垒机时可选 JumpServer 模式。 |
| 已有 OpenSSH 配置 | 桌面版可预览导入结果，逐项选择跳过、创建副本或覆盖。 |
| 本机终端 | 从侧栏打开系统 Shell，Windows 支持 PowerShell 和 cmd。 |
| 串口调试 | 桌面版在「新建会话」选择串口。默认 115200、8N1、无流控，回车发送 CR。可以仅连接，也可以保存参数。拔插后请核对设备再重新打开端口。 |

## 文件传输

连接 SSH 后点击 **SFTP**，默认在右侧面板浏览远端文件。可以上传、下载、重命名、删除或新建目录。也可以直接把本机文件拖到终端上传。覆盖同名文件前请核对服务器和目标路径。

### 独立 SFTP 窗口

在桌面版 **设置 → 通用 → 独立 SFTP 窗口** 打开开关，再点击 **SFTP**。新窗口可以单独移动和缩放。左侧是本机，右侧是远端。选中文件或目录后点击上传、下载，也可在两栏间拖放。浏览目录不会改变终端的工作目录。

底部的 **传输队列** 显示进度、速度和剩余时间，可暂停、继续或取消。**传输历史** 可打开目标目录、重试失败任务，或查看目录传输中跳过的符号链接等项目。删除文件前请确认所在侧和完整路径，删除不会经过回收站。

| 中断任务的操作 | 对文件的影响 |
| --- | --- |
| 恢复传输 | 重新连接原服务器后，校验源文件和临时文件。通过后从断点继续，尚未开始的任务从头传输。 |
| 清理断点 | 移除断点及该任务的临时文件，保留原目标。 |
| 仅移除任务记录 | 保留所有文件和临时文件。移除后无法继续该任务。 |

## 录制与回放

桌面版默认关闭录制。进入 **设置 → 终端录制**，在标题旁切换「录制设置」和「录制回放」。

1. **选择录制范围。** 在「录制设置」中选择 SSH、本机终端或串口，按需排除服务器。可以记录输入与输出，也可以仅记录输出。保存后，已连接的终端从此刻开始录制。
2. **暂停或继续。** 状态栏可查看当前录制状态。开启精简状态栏后，操作入口在「录制设置 → 当前终端」。处理令牌、密码等敏感信息前建议暂停录制，自动过滤只能识别部分密码提示。
3. **查找历史。** 正在录制的会话不会进入回放列表。结束后刷新列表，按服务器、日期、格式、状态或终端编号筛选。每次打开加密回放都需验证主密码。
4. **定位事件。** 拖动进度条、搜索文本或逐个事件查看。终端画面和时间文本默认自动滚动。开启「跳过空闲」后，相邻事件间隔达到 3 秒就直接跳到下一事件。输入、输出和终端尺寸变化都算事件。
5. **管理空间。** 「空间管理」可预览全部历史录制，也可限定在当前筛选结果。「清理此录制」只处理选中的一条。清理会跳过正在录制、正在回放和已保护的文件。不完整的录制需单独勾选，导入项只从列表移除。自动清理默认关闭。

锁屏或休眠时暂停录制。系统唤醒并解锁后，之前正在录制的终端会自动续录，期间的内容不会补录。如果工作台也已锁定，正常解锁工作台即可。手动暂停的终端保持暂停。

录制默认使用加密格式，保存到系统文稿目录下的 `DING-SSH/Recordings`。回放数据自动压缩，选择明文格式会额外生成可直接阅读的 TXT。SSH 文件夹以终端名开头，即使选择加密保存，目录名仍然可见。 没有主密码时，只能在确认风险后使用明文录制。

## 隧道、监控与快捷键

- **隧道**支持本地转发、远程转发、动态 SOCKS5 和反向 SOCKS5。SOCKS5 支持 TCP CONNECT。请将免认证的代理监听地址限制在可信范围内。
- **远端监控**可查看 CPU、内存、磁盘、网络和进程。**设置 → 性能** 展示应用和本机终端任务的资源消耗及最近五分钟趋势。
- **sudo 助手**可在单个 SSH 会话配置中开启。识别到支持的 `sudo -i` 或 `sudo -s` 密码提示后，使用保存的登录密码倒计时提交。默认关闭，等待时间可设为 1 至 20 秒。JumpServer 模式下不可用。

| 操作 | macOS | Windows / Linux |
| --- | --- | --- |
| 打开命令面板 | `⌘ K` | `Ctrl+K` |
| 切换到第 1 至 9 个标签 | `⌘ 1…9` | `Ctrl+1…9` |
| 查找终端内容 | `⌘ F` | `Ctrl+F` |
| 复制终端选区 | `⌘ C` | `Ctrl+Shift+C` |
| 收起或展开左侧导航 | `⌘ B` | `Ctrl+B` |
| 收起或展开右侧工具面板 | `⌘ ⇧ B` | `Ctrl+Shift+B` |
| 关闭当前标签 | `⌘ D` | `Ctrl+W` |

`Ctrl+C` 保留给终端中断。浏览器可能优先处理部分组合键。完整列表见 **设置 → 快捷键**。

## 主密码与恢复码

在 **设置 → 安全** 管理主密码。应用使用 AES-256-GCM 加密保存的登录密码、私钥口令和内嵌私钥。服务器名称、地址、命令历史和外部私钥文件不在加密范围内。

- **设置主密码** 后，启动和空闲锁屏后需要解锁。支持的设备可开启 Touch ID 或 Windows Hello 快捷解锁。查看密码、复制私钥或打开加密回放，仍需输入主密码。
- **跳过设置** 后，密钥由 macOS 钥匙串、Windows 凭据管理器或 Linux Secret Service 保管。能使用此电脑账户的人也能用已保存的连接登录。查看或复制密码需要本机验证。设备不支持验证时，请先设置主密码。系统无法保管新密钥时，仍可临时连接，不能保存密码和私钥。
- **忘记主密码** 时，在解锁页选「忘记主密码？」并输入恢复码。重设后会生成新码，旧码立即失效。恢复码只显示一次。拿到恢复码和数据的人也能重设密码，请分开保管。主密码和恢复码都丢失时，无法重设。
- **关闭主密码** 需要当前主密码和可用的系统密钥库。应用会重新加密凭据，关闭自动锁屏和快捷解锁，并作废恢复码。加密录制会停止，原文件保留。重新设置主密码后可以查看已关联的录制。

旧版如果使用本地密钥文件保存了凭据，升级时请按提示设置主密码，原有连接和分组会保留。

## 备份与迁移

导入和导出配置包都需要主密码。应用用 Argon2id 处理主密码，再用处理结果保护加密密钥。

- 在 **设置 → 导入导出** 创建加密的 `.dingpack`，用于迁移 SSH 连接、分组和凭据。串口配置、外部私钥文件和录制需单独保管。
- 更换或重设主密码后请重新导出备份。旧备份需使用导出时的密码。打开旧录制或从其他设备复制的录制时，可能还需提供原文件密码。
- 升级前请退出应用，备份整个数据目录。系统保管的密钥不会随目录复制。换电脑请先设置主密码，再导出配置包。

| 系统 | 默认桌面数据目录 |
| --- | --- |
| macOS | `~/Library/Application Support/ding-ssh` |
| Windows | `%APPDATA%\ding-ssh` |
| Linux | `$XDG_CONFIG_HOME/ding-ssh` 或 `~/.config/ding-ssh` |

## 浏览器版部署

`ding-ssh-server` 使用独立的数据目录和管理员登录密码。首次登录后必须设置主密码并妥善保管恢复码。重设管理员密码不会更改主密码。SSH 连接和本地转发都从部署主机发起。浏览器支持密码和上传或粘贴的私钥内容。串口、录制、独立窗口、SSH Agent 与桌面调试接口仅在桌面版提供。

解压 Linux x64 Server 包，将程序安装到 `/usr/local/bin`，并创建专用的非 root 用户和组 `ding-ssh`。首次初始化会提示输入管理员密码。

```sh
sudo install -d -o ding-ssh -g ding-ssh -m 700 /var/lib/ding-ssh-server
sudo -u ding-ssh ding-ssh-server admin init --data-dir /var/lib/ding-ssh-server
sudo -u ding-ssh ding-ssh-server serve --model web \
  --host 127.0.0.1 --port 20090 --data-dir /var/lib/ding-ssh-server
```

在部署主机打开 `http://127.0.0.1:20090`。远程使用时可配置支持 WebSocket 的 HTTPS 反向代理，并把 `--public-origin` 设为浏览器实际访问的源。也可使用 `--tls-cert` 和 `--tls-key` 直接启用 HTTPS。服务端 Shell 默认关闭，显式传入 `--allow-server-terminal` 才会开启。[管理员密码重置与 systemd 部署](build/server/README-server.md)

## 源码构建

项目使用 Go、Wails 3.2.0、Vue 3、TypeScript、xterm.js 和 SQLite。请按 [go.mod](go.mod) 和 [.nvmrc](.nvmrc) 准备 Go 与 Node.js。macOS 需要 Xcode Command Line Tools，Windows 安装器需要 NSIS，Linux 桌面需要 GTK 和 WebKitGTK 开发包。详见[平台构建说明](build/README.md)。

```sh
# macOS / Windows
go install github.com/wailsapp/wails/v3/cmd/wails3@v3.2.0
# Linux GTK 3 改用以下命令
# GOFLAGS=-tags=gtk3 go install github.com/wailsapp/wails/v3/cmd/wails3@v3.2.0

npm --prefix frontend ci
wails3 dev
```

`wails3 task build` 输出桌面应用到 `build/bin/`。修改 Go 绑定或导出模型后执行 `wails3 task bindings`。开发时可把 `DING_SSH_DEV_CONFIG_DIR` 设为独立的绝对路径，隔离日常配置和测试数据。

<details>
<summary>测试和服务端打包</summary>

```sh
npm --prefix frontend test
npm --prefix frontend run build
go test ./...                     # macOS / Windows
go test -tags gtk3 ./...          # Linux GTK 3
CGO_ENABLED=0 go test -tags server ./... -timeout=120s  # Linux Server
```

安装 Task 后，可在 Linux 上构建独立服务端，无需 Wails CLI 或 GTK。

```sh
task build:server
APP_VERSION=1.2.5 task package:server
```

二进制和压缩包分别输出到 `build/server/bin/` 和 `build/packages/server/`。详见 [Taskfile](Taskfile.yml)、[分支 CI](.github/workflows/ci.yml) 和 [Release 工作流](.github/workflows/release.yml)。

</details>

<details>
<summary>桌面调试与 MCP</summary>

在 **设置 → 调试模式** 中按需开启 HTTP API、SSE 和 Streamable HTTP MCP。默认监听 `127.0.0.1:8765`，MCP 端点为 `/mcp`。客户端使用 Bearer token，能力和范围需单独授权。受保护的操作会要求原生确认。

需要 stdio 时，运行 `go build -o build/bin/ding-ssh-mcp ./cmd/ding-ssh-mcp`，并将客户端配置中的路径换成本机绝对路径。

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

桥接程序通过数据目录的 `debug.json` 发现服务，也支持 `DING_SSH_DEBUG_URL` 和 `DING_SSH_DEBUG_TOKEN`。可选工具集为 `operations`、`debug` 和 `full`。[MCP 工具与授权](docs/MCP任务与文件接口.md)

</details>

[工作区源码](frontend/src/) · [SSH 与 SFTP](internal/sshx/) · [录制模块](internal/recording/) · [日志说明](docs/logging.md) · [MIT 许可证](LICENSE) · [字体许可](frontend/public/licenses/fonts/)
