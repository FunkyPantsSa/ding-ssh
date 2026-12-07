# 2026-12-04 分屏菜单、独立窗口与 SFTP 验收

本轮接续当前 `dev` 分支的未提交修改，完成前端、Go、正式构建及隔离桌面的验证。没有连接用户保存的服务器，没有使用用户保存的密码或私钥。代码保持未提交状态。

## 本轮补齐与修复

- 补全分屏菜单、方向提示和独立 SFTP 限制提示的英文翻译，修复翻译覆盖测试失败。
- 已断开的会话禁用独立窗口操作；打开窗口失败通过现有 Toast 展示，并捕获异步错误。
- 独立终端和 SFTP 使用独立的内容布局，填满标题栏下方区域，背景跟随主题。
- 修复独立 SFTP 继承抽屉入场动画的问题。锁屏时 WebKit 把动画停在时间 0，面板的计算样式为 `opacity: 0`、`translateX(14px)`；DOM 和真实文件操作均正常，但原生窗口截图呈空白。独立窗口现不运行抽屉动画，最终测得 `opacity: 1`、`animation: none`，面板位于 960×640 视口内的 x=8 到 x=952、底部 y=632。
- 子菜单按主菜单外边框计算间距，向左翻转时也保留间距；菜单使用自然内容宽度，避免贴右边后宽度再次变化。空间不足提示分行显示并提高字号和对比度。

主要实现入口：[App.vue](../../frontend/src/App.vue)、[TabBar.vue](../../frontend/src/components/TabBar.vue)、[SftpPanel.vue](../../frontend/src/components/SftpPanel.vue)、[TerminalView.vue](../../frontend/src/components/TerminalView.vue)、[样式](../../frontend/src/style.css)、[独立会话服务](../../internal/apphost/detached.go)、[SFTP 原生窗口范围检查](../../internal/apphost/sftp_scope.go)。

## 自动化与构建

| 检查 | 本轮结果 |
| --- | --- |
| `go test -count=1 ./...` | 全部通过 |
| `go test -race -count=1 ./internal/apphost ./internal/sshx ./internal/localterm` | 全部通过，未报告竞态 |
| `npm --prefix frontend test -- --reporter=dot` | 101 个测试文件、599 项测试通过 |
| `npm --prefix frontend run build` | TypeScript 检查与 Vite 构建通过 |
| macOS `go build -tags production` | 正式桌面二进制构建通过，不含测试探针 |
| `CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -tags server,production` | Linux 服务端交叉构建通过 |
| `git diff --check` | 通过 |

构建仍出现现有的 macOS 链接警告（重复 `-lobjc`、SDK/最低部署版本提示）及前端较大 chunk 提示，未导致上述检查失败。

本机原始日志：[Go 全量](../../.smoke/split-fixes/go-all.log)、[Go race](../../.smoke/split-fixes/go-race.log)、[前端测试](../../.smoke/split-fixes/frontend-tests.log)、[前端构建](../../.smoke/split-fixes/frontend-build.log)、[桌面构建](../../.smoke/split-fixes/desktop-build.log)、[服务端构建](../../.smoke/split-fixes/server-build.log)。

## 隔离桌面端到端验证

环境为 macOS arm64、Wails 3.1.0 / WKWebView、独立数据库与密钥目录。建立两条本机 PTY 和一条连接到本机隔离 SSH/SFTP 服务的真实 TCP 连接。

为操作不同窗口，在仅用于本机验收的构建中通过 Go overlay 加入临时 loopback 探针，向指定 Wails 窗口执行测试动作；正式源码和正式构建不包含该探针。UI 操作为真实 WKWebView 内的 DOM 事件；文件传输通过该窗口的 Wails 原生绑定进入真实 SFTP 数据通道。截图使用 macOS 指定窗口像素抓取，并逐张做视觉复核，不以 DOM 存在代替可见性。

| 流程 | 已核验结果 |
| --- | --- |
| 分屏及成员菜单 | 两个本机终端和 SSH 终端合为三窗格；主菜单和成员子菜单是 body 下的同级浮层；成员名称完整，菜单不超出视口；整组横排/竖排切换成功 |
| 独立终端（本机及 SSH） | 选择指定成员后附着到原会话；重复打开复用同一原生窗口；本机 shell 执行 `printf` 后产生的独立输出行和 SSH 夹具返回的独立输出行，均在主窗口和弹窗缓冲区确认；会话创建时间保持不变 |
| 关闭独立终端 | 原连接保持 connected，主窗口切回对应原窗格，独立原生窗口从窗口列表移除 |
| 独立 SFTP 初始状态 | `/tmp` 立即加载，根目录上级按钮禁用；实际路径、目录和文件列表在原生截图中可见 |
| 原生绑定范围 | `/etc`、`/tmp-other/file`、`/tmp/../etc`、指向 `/etc` 的符号链接均拒绝；拒绝修改 `/tmp` 本身、拒绝切换其他会话、拒绝从独立 SFTP 向终端发送目录同步 |
| 文件传输 | 262,163 字节、包含完整 0–255 字节序列和中文的文件上传并下载，逐字节相等；上传与下载包含中文文件名和零字节文件的目录，逐文件内容相等 |
| SFTP 界面 CRUD | 从可见的新建按钮创建目录，通过 F2 重命名，通过 Delete 和确认按钮删除；目录列表与真实文件系统均核对成功 |
| 关闭独立 SFTP | SSH 连接及创建时间保持不变，主窗口回到对应窗格，标签总数保持三条 |
| 窄窗口及缩放 | 900×600 目标窗口（系统回报 CSS 视口 901×601）下，80%、100%、125% 界面缩放均检查主菜单与子菜单边界、左右翻转及空间不足禁用状态 |

文件往返 SHA-256：`e8dcf256ed9b853e172d585028c7cd71943eb2e902f1dfc73d90212ad36c275f`。

本机结构化结果：[桌面流程报告](../../.smoke/split-fixes/evidence/desktop-report.json)、[菜单边界和缩放报告](../../.smoke/split-fixes/evidence/menu-edge-report.json)。

本机像素证据：[成员子菜单](../../.smoke/split-fixes/evidence/group-member-submenu.png)、[125% 右下角菜单](../../.smoke/split-fixes/evidence/group-menu-edge-125.png)、[SFTP 加载完成](../../.smoke/split-fixes/evidence/detached-sftp-loaded.png)、[文件和目录四条完成记录](../../.smoke/split-fixes/evidence/detached-sftp-transfers.png)、[SFTP 空白问题修复前](../../.smoke/split-fixes/evidence/detached-sftp-before-fix.png)。这些原始证据位于被 Git 忽略的本机测试目录，不随源码仓库分发。

## 尚未完成的原生验收

系统接口明确报告屏幕锁定（`CGSSessionScreenIsLocked = true`）。窗口属于当前桌面且可按窗口抓图，但 WebKit 报告 `document.visibilityState = hidden`，应用无法获得原生焦点，部分 CSS 动画和终端渲染帧停在初始时间。普通激活、显示和恢复窗口不能改变这一系统状态。

因此本轮没有宣称以下项目已通过：

- 解锁桌面上的原生鼠标/键盘操作、真实 hover 轨迹与拖放手感。
- 主窗口和独立终端之间切换原生焦点时的 PTY 尺寸接管；对应的后端聚焦窗口限制已有自动化覆盖。
- 终端 WebGL 的最终可见像素、重绘时序及动画顺滑度；本轮已核验输入、真实 PTY 输出及两个视图的终端缓冲区内容。
- 系统打开/保存文件对话框；本轮文件传输使用显式隔离测试路径。
- 外部 OpenSSH/堡垒机兼容性以及 Windows/Linux 原生桌面行为；SFTP 数据验证使用本机真实 TCP 夹具。

本轮验收完成后关闭隔离桌面、临时观测端口及 SSH/SFTP 夹具，保留日志和截图供复查。未提交、未推送代码。
