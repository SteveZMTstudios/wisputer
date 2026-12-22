# wisputer

wisputer 是 M5Stack **Cardputer Zero** 及普通 Linux（Ubuntu/Debian）服务器的 Web 与终端管理面板，同时提供浏览器桌面与虚拟远程桌面。一个静态 Go 二进制同时提供后台服务（systemd）、Web 界面（Tabler + HTMX + xterm.js）与 TUI（Bubble Tea，按键与布局参照 M5Stack Peers）。支持 Gh0st OS 与出厂/Stock Cardputer Zero（APPLaunch）系统。

## 功能

| 模块 | 能力 |
|---|---|
| 登录与会话 | 浏览器不输入账户密码：在设备上运行 `wisputer pair`（或 TUI 关于页按 `p`）生成 10 分钟有效的一次性配对码，在登录页输入即可建立会话；登录页还可“向设备发送配对请求”，通过 Gh0st OS 通知提醒设备端；默认保持登录 60 天（30–90 天可配），也可勾选 3 小时临时会话。 |
| 浏览器桌面 | `/desktop` 使用改造自 ZeroDesk CP0 的桌面实现：顶部菜单栏/状态栏、macOS 风格红黄绿窗口（拖动、八向缩放、最小化、最大化）、放大 Dock 与全屏 Launchpad；窗口内打开以下全部管理页面。 |
| 仪表盘 | 系统信息、CPU、内存、磁盘、温度、电池、网络、更新状态与任务进度，每 2 秒自动刷新。 |
| 进程 / 任务管理器 | 读取 `/proc`，排序、过滤、查看详情，向进程发送 TERM/KILL/HUP/INT/STOP/CONT（其它用户进程通过系统授权）。 |
| 服务 | 像 Windows 服务面板一样管理 systemd 单元：运行状态、启动/停止/重启/重载，以及“启动类型：自动/手动”（systemd enabled/disabled）。 |
| 应用管理 | 列出并管理两种卡片的 launcher 应用：查看运行状态，置顶/取消置顶、文件夹、后台运行与配置重载；应用的启动/停止由设备主屏或任务切换器完成（Gh0st shell 未公开外部启停接口）。 |
| 应用权限（Gh0st OS） | Isolation、Network、Camera、Microphone、Direct keyboard、Input methods、Network tools、Root access；通过 `pkexec /usr/libexec/gh0st-helper` 与用户配置写入。 |
| 软件包与更新 | `/packages` 上传 `.deb`、控制字段检查、apt 模拟预演、在线安装/移除；安装、卸载与系统更新都在当前页面以实时日志/进度窗口或自动刷新区域展示，不再跳转到独立后台任务页。 |
| M5 Store | 浏览、搜索、刷新 Store 目录；安装、卸载、升级 Store 应用。 |
| 日志 | 用户 journal、系统 journal 与内核 `dmesg` 查看、过滤、自动刷新、横向滚动（TUI 使用 `z`/`c` 或 `←`/`→`，`b` 行首，`g` 顶部，`s` 轮换来源）。 |
| Web 终端 | xterm.js + WebSocket + PTY，多标签会话、窗口尺寸同步、复制粘贴。 |
| 文件管理器 | `/files` 参照桌面文件管理器：右键或触屏长按文件打开操作菜单，支持打开文件夹、下载、复制/剪切/粘贴、重命名、删除、属性，以及新建文件夹与上传；写操作限制在用户主目录内。 |
| 摄像头 | `/webcam` 实时查看设备摄像头（640×480 MJPEG，约 10 帧/秒），支持停止、全屏与拍照/快照；同一时间只允许一个摄像头使用者。 |
| 查找设备 | 页面顶部与桌面顶栏的“查找设备”按钮让设备发声 8 秒；也可调用 `POST /api/find/sound`。 |
| 虚拟桌面 | `/virtual-desktop` 在浏览器中查看并控制 Linux 桌面：优先接入已运行的 HDMI/Wayland 桌面（如 Gh0st Desktop 的 sway），否则启动使用 HDMI/DRM 输出的 sway（`LIBSEAT_BACKEND=noop`），无 HDMI 时回退无头 sway；`sway` + `wayvnc` 仅监听 `127.0.0.1`，由已登录 WebSocket 转发，使用打包的 noVNC（来自 ZeroDesk CP0 的 MPL-2.0 客户端）显示与输入。最后一个客户端断开后自动停止。 |
| 设置与关于 | Web 面板开关、监听/TLS 信息、证书续期、语言偏好、会话管理（含长期/临时标记）与退出。 |
| TUI | 仪表盘、进程、服务、应用、Store、软件包与更新、日志、关于；数字键 `4`–`8` 对应底部动作条，`f`/`x` 或方向键移动，`z`/`c` 横向滚动，`l` 切换语言，语言偏好持久化。 |

## 权限与系统认证

- Web 登录：仅使用一次性浏览器配对码（`wisputer pair` / TUI 关于页按 `p`），不接受账户密码；默认创建 60 天长期会话，也可勾选 3 小时临时会话；特权操作确认仍由系统 helper/sudo 校验设备用户密码。
- 特权操作：使用系统自带的认证入口。Gh0st OS 上通过 `pkexec /usr/libexec/gh0st-helper` 执行隔离、Store、更新等操作，由 helper 校验设备密码并限制尝试次数；任意 root 命令通过 `sudo`（密码经 stdin 传递）执行 `apt-get`、`systemctl`、`dpkg` 等固定命令。密码只在请求内短暂存在，不写入日志、配置或命令行。
- 服务进程本身以设备用户（UID 1000）运行，仅通过 `AmbientCapabilities=CAP_NET_BIND_SERVICE CAP_SYSLOG` 绑定 443 端口并读取内核日志；启动后清除 ambient caps，特权子进程由系统工具按需启动。

## 配置与状态

- 配置文件：`~/.config/wisputer/config.json`（可选，不存在时使用默认值；可用 `--config` 覆盖）。
- 状态目录：`~/.local/state/wisputer/`，包含 `sessions.json`、`web.json`、`ui.json`、`tls/`、`uploads/`、`jobs/`、`vdesk/` 等（目录 `0700`，文件 `0600`）。
- 默认监听 `0.0.0.0:443`，启用 Tailscale 受信证书（`tailscale cert`）。首次安装时 `postinst` 会根据主机生成 `~/.config/wisputer/config.json`：检测到 Tailscale 运行时使用 443/HTTPS；普通 Ubuntu/Debian 服务器没有 Tailscale 时自动使用 `http://<host>:8080`，设备用户取 UID 1000 账户（不存在时取第一个普通用户），服务单元通过 systemd drop-in 适配其它 UID。安装后如账户不在 `sudo` 组，把该用户加入 `sudo` 组即可执行特权管理操作。
- 数据目录示例字段见 `~/.local/state/wisputer` 与 `packaging/config.*.json`。

## 构建与安装

```powershell
.\scripts\build.ps1 -Version 0.8.3
```

或在 Linux / WSL：

```bash
bash scripts/build.sh 0.8.3
```

产物：`dist/wisputer_0.8.3_arm64.deb`。安装：

```sh
scp dist/wisputer_0.8.3_arm64.deb cardputer.lan:/tmp/
ssh -t cardputer.lan
sudo dpkg -i /tmp/wisputer_0.8.3_arm64.deb
systemctl status wisputer
```

`postinst` 只启用并启动 `wisputer.service`，不修改 apt 源、Tailscale 或其它软件包。虚拟桌面需要 `sway`、`wayvnc` 与 `foot`（Debian 包，已在 `Recommends` 中声明）；缺失时其它功能不受影响。

浏览器配对：在设备上运行 `wisputer pair`（或打开 TUI → 关于 → 按 `p`）获得 `XXXX-XXXX` 配对码与登录地址，在浏览器登录页输入即可。

访问：

- Web：`https://cardputer.tail02c4c8.ts.net/`（或设备 MagicDNS 名称）；登录后打开 `/desktop` 进入浏览器桌面，`/virtual-desktop` 打开虚拟桌面。
- TUI：设备应用列表中的 **Wisputer**，或 `ssh cardputer.lan` 后执行 `wisputer tui`。

## 命令行

```
wisputer serve [--config FILE]
wisputer tui [--socket PATH] [--lang zh|en] [--compact]
wisputer pair [--socket PATH]
wisputer web [status|on|off] [--socket PATH]
wisputer gen-cert [--host a,b] [--cert FILE] [--key FILE]
wisputer cert [--tailscale] [--domain NAME] [--cert FILE] [--key FILE] [--force] [--quiet]
wisputer doctor [--config FILE]
wisputer version
```

## 测试

```sh
go vet ./...
go test ./... -count=1
go test -race ./internal/... -count=1   # Linux / WSL
```

## 第三方组件

前端组件 Tabler、HTMX、xterm.js 与 Go 依赖许可证见 [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md)。TUI 交互参照 M5Stack Peers 的公开按键约定独立实现。

## 0.8.0 新增

- **Passkey（FIDO2/WebAuthn，非 U2F）**：登录后在“设置与关于”按当前 HTTPS 域名创建/删除 Passkey；登录页可用 Passkey 登录。RP ID 与 origin 根据请求域名动态生成，不使用账户密码或设备密码。
- **界面框架**：侧边栏可展开/收起并记住状态；底部右侧悬浮通知中心汇总运行中的软件包任务、终端、虚拟桌面、摄像头推流、查找提示音和录制等操作。
- **仪表盘**：卡片间距收紧；“查找设备”只在仪表盘提供，使用内嵌的低码率 Ogg Vorbis 提示音（约 10 KB）以 150% 输出音量播放 8 秒并恢复原音量/静音状态（`/api/find/stop` 可停止）。
- **软件包**：移除 Gh0st 系统更新卡片，改为通用软件包管理：列出全部已安装包，支持名称/描述/版本筛选、全部/可移除/受保护过滤，每页 100 条分页；支持 APT 仓库搜索安装、可更新列表逐项升级、刷新 APT 索引、查看/编辑 `/etc/apt/sources.list`、`sources.list.d` 与 `dpkg.cfg`，并显示存储可用空间进度条。
- **摄像头**：画面旋转 180°；右上角时间叠加可开关并写入浏览器本地 WebM 录制；可设置画幅（640×480 等）与帧率（5–24 fps），显示估算延迟，并可同时打开设备麦克风（16 kHz 单声道 PCM 经浏览器重采样后与画面一起播放/录制）；提供 `/api/webcam/stream`、`/api/webcam/snapshot` 与 `/webcam/audio`。
- **文件、日志、进程、终端**：文件菜单新增简易 UTF-8 文本编辑器（最多 2 MB、原子保存）；日志只在滚动到底部时自动刷新并固定显示最新行；进程页轮询只刷新表格区域，不重建排序菜单；终端 `^D` 退出后服务端发送退出消息并关闭会话/标签页，布局已修正。
- **页面与桌面**：同源导航使用软加载（fetch 后替换页面内容），点击后旧页面保持可见并变暗、顶部进度条动画，加载完淡入新内容，无需等待浏览器白屏转圈；支持浏览器前进/后退并在离开页面时清理终端/摄像头/虚拟桌面连接。桌面按 ZeroDesk CP0 移植图标美术（Liquid Glass 图标、Dock 悬停放大/提示、启动台搜索、顶部日期时间、窗口圆角与红绿灯），壁纸使用其内置矢量图。
- **虚拟桌面**：优先连接正在运行的 Gh0st OS HDMI Wayland 桌面（`wayland-1` / `HDMI-A-1`），内嵌修补版 wayvnc（修复输出电源管理冲突与 pixman 下空白帧）以捕获真实 HDMI 画面并转发键盘鼠标；没有现成桌面时才回退到自带 sway。

## 0.8.3 修复

- **虚拟桌面光标**：为 noVNC 增加可见的十字光标回退，并在全屏时铺满视口；连接重入时丢弃旧连接的 disconnect 事件，避免“Connection failed”闪烁。
- **页面过渡**：修复 HTMX 轮询（仪表盘 2 秒、进程 3 秒、服务/商店 5 秒、任务日志）误触发整页变暗/禁用的问题；软导航支持排队、超时、Back 取消在途请求，日志页在软导航后重新固定到底部并恢复自动刷新。
- **桌面动画**：Dock 改成 ZeroDesk 风格的连续宽度放大、弹跳与提示；启动台增加分类筛选、Enter 启动、淡出和焦点返回；窗口缩放/最小化恢复有 spring 过渡，拖动与缩放的顶部边界不再压到菜单栏。
- **软件包**：受保护的系统包不再出现在可升级列表或可安装搜索结果中，命名安装/升级也先做保护检查与 apt 依赖模拟再执行。
- **可靠性**：查找提示音重叠启动会先等待上一次音量恢复；摄像头首帧/后续帧有 10 秒读取超时，避免永久占用摄像头；终端会话按 SIGHUP/SIGTERM→SIGKILL 顺序释放 PTY；虚拟桌面在空闲停止期间会等待完成，并在 wayvnc 崩溃后自动重建。
- **配置**：删除从未生效的 `allow_device_password` 设置及其 UI/文档字段。

## 桌面产品边界

wisputer 的 `/desktop` 是 ZeroDesk CP0 风格的外壳，窗口内承载的是 wisputer 自己的服务端管理页面（文件、终端、设置、软件包、商店等），不是 ZeroDesk 的原生 Svelte 应用。ZeroDesk 的 Finder、Settings 分页、Terminal 分屏、Music/Piano/Recorder、Zagent、Device screen 等依赖其独立 agent API，当前不随 wisputer 发布，也不在 UI 中伪装成可用应用。若要继续移植这些应用，需要逐项实现对应 API 与窗口嵌入契约，而不是复制组件外壳。

## 0.8.3 审计收口

- 移除手写软导航路由，恢复原生文档导航，使用 Chromium 跨文档 View Transition + 顶部进度条；页面脚本、监听器、定时器和 socket 由浏览器卸载保证回收。HTMX 轮询继续绕过导航进度。
- 增加 GitHub Actions CI（Linux）：`go vet ./...`、`go test ./... -count=1`、`go test -race ./internal/... -count=1`、所有前端 JS `node --check`。
- 增加 WebAuthn/CBOR/COSE/断言签名测试向量、英文页面无中文泄漏测试、web.json 状态读写测试和摄像头帧超时测试。
- 统一 sudo 特权管线（`prepareSudo`/`runSudo`/`startSudoJob`）；统一文件复制/移动；复用 `grant_row`；命名 `settingsConfig`；将 web.json 状态移入 `internal/config`；用 `system.Statfs` 替代重复实现。
- 按页面加载 xterm，移除 213 KB 的 Tabler JS；修复受保护升级空列表文案、find 启动互斥/静音读取、vdesk 停止等待上限、Launcher 焦点和触摸放大。

## 0.8.3 审计回归修复

- 恢复移动端侧边栏折叠：移除 Tabler JS 后由 app.js 直接切换 `.navbar-collapse.show` 并更新 `aria-expanded`。
- 恢复导航 watchdog：12 秒未完成时解除 `nav-busy` 和进度条，避免取消导航后页面不可点击。
- 修复录音中切换麦克风时共享 `chunks` 导致的两个 WebM 损坏；每段录制使用独立块数组。
- 页面卸载通过 `pagehide` 触发资源清理并移除录音活动，避免残留永久“运行中”通知；iframe 内容增加 4 秒淡入兜底。
