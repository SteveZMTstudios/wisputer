# wisputer 安装与使用

wisputer 提供 Cardputer Zero 的 Web 管理面板、浏览器桌面、虚拟桌面与 TUI。支持 Gh0st OS 与 stock APPLaunch 系统。

## 1 前置条件

- Go 1.26 或更高版本（构建）。
- Linux 或 WSL，含 `dpkg-deb`（打包 `.deb`）。
- 设备端：`systemd`、`unix_chkpwd`；Gh0st OS 上的隔离/Store/更新操作需要 `gh0st-helper` 与 `pkexec`。
- 虚拟桌面需要 `sway`、`wayvnc`、`foot`（`Recommends`，可另行安装）。

## 2 构建

Windows：

```powershell
.\scripts\build.ps1 -Version 0.8.3
```

Linux / WSL：

```bash
bash scripts/build.sh 0.8.3
```

产物：`bin/wisputer-linux-arm64` 与 `dist/wisputer_0.8.3_arm64.deb`。

## 3 安装

```sh
scp dist/wisputer_0.8.3_arm64.deb cardputer.lan:/tmp/
ssh -t cardputer.lan
sudo dpkg -i /tmp/wisputer_0.8.3_arm64.deb
systemctl status wisputer
```

包内文件：

| 路径 | 说明 |
|---|---|
| `/usr/bin/wisputer` | 静态 arm64 二进制。 |
| `/usr/lib/systemd/system/wisputer.service` | 以 UID 1000 运行，授予 `CAP_NET_BIND_SERVICE` 绑定 443；可启动 `pkexec`、`sudo`、`apt-get`、`systemctl` 等特权子进程。 |
| `/usr/share/APPLaunch/applications/wisputer.desktop` | 启动器条目，`Exec=/usr/bin/wisputer tui`。 |
| `/usr/share/APPLaunch/share/images/wisputer.png` | 启动器图标。 |
| `/usr/share/doc/wisputer/` | 文档、模板与第三方声明。 |

`postinst` 清理旧版遗留的 systemd drop-in、证书定时器与 `/usr/share/gh0st/applications` 条目，重新加载并启用服务；不修改 apt 源、preferences、Tailscale 或其它软件包。

## 4 首次使用

1. 打开 `https://cardputer.tail02c4c8.ts.net/`（或配置的监听地址，Ubuntu 无 Tailscale 时为 `http://<host>:8080/`）。
2. 浏览器配对（不使用账户密码）：

   ```sh
   wisputer pair
   # 或在设备 TUI 的关于页按 p
   ```

   将输出的一次性 `XXXX-XXXX` 配对码输入登录页（10 分钟内有效，仅可使用一次）。默认会话在此浏览器保持登录 60 天（30–90 天可配）直到主动退出；如使用公共设备，勾选“临时会话”可让登录在 3 小时后自动失效。未登录时也可点登录页的“向设备发送配对请求”，Gh0st OS 会在设备屏幕显示通知。

3. 登录后进入仪表盘；打开 **桌面** 进入窗口化 Web 桌面，Dock 中包括仪表盘、文件、终端、应用、M5 Store、软件包与更新、服务、进程、日志、虚拟桌面、摄像头和设置。
4. 设备端可打开 **Wisputer** 应用进入 TUI，或 `ssh cardputer.lan` 后运行 `wisputer tui`。

### Web 桌面与虚拟桌面

- **桌面** `/desktop`：使用改造自 ZeroDesk CP0 的桌面实现——顶部菜单栏与状态栏（电量、网络、时间、语言）、macOS 风格红黄绿窗口按钮（拖动、八向缩放、最小化、最大化和双击标题栏）、随指针放大的 Dock 与全屏 Launchpad。每个窗口是同一登录会话下的管理页面；手机上窗口自动铺满可视区域，Dock 可横向滚动。桌面顶栏的“查找”按钮可让设备发声。
- **仪表盘** `/`：系统、CPU、内存、存储、电池、网络、服务与更新状态每 2 秒自动刷新。
- **文件** `/files`：右键文件/文件夹或触屏长按弹出管理器式操作菜单：打开、下载、复制、剪切、粘贴、重命名、删除、属性；工具栏提供新建文件夹、上传与粘贴。复制/移动限制在设备用户主目录内，复制同名文件自动加 “ copy” 后缀，移动不覆盖目标。
- **软件包与更新** `/packages`：`.deb` 上传并预演后，安装/卸载在当前页面弹出实时日志与进度窗口，完成后自动刷新软件包列表；Gh0st 系统更新卡片每 2 秒自动刷新状态，不再跳转到独立后台任务页。
- **日志** `/logs`：支持用户 journal、系统 journal 与内核 `dmesg`；内核日志由服务进程通过 `syslog(2)` 读取（安装包已配置 `CAP_SYSLOG`，服务启动后清除 ambient caps，子进程不继承）。
- **终端** `/terminal`：浏览器中的登录 shell；注销或会话过期终止 PTY。
- **摄像头** `/webcam`：实时查看设备摄像头（640×480 MJPEG，约 10 帧/秒），支持停止、全屏与拍照/快照。设备内置摄像头使用 `rpicam-vid`/`rpicam-still`；普通 USB 摄像头可回退 `ffmpeg` + `/dev/video0`。相机应用正在使用摄像头或没有摄像头时会显示明确提示。
- **查找设备**：任意已登录页面顶栏点“查找设备”，设备播放约 8 秒提示音便于定位（使用 PulseAudio/PipeWire 的 `speaker-test`，回退 `paplay`/`pw-play`；无法播放时会报告错误）；API 为 `POST /api/find/sound`，停止为 `POST /api/find/stop`。
- **虚拟桌面** `/virtual-desktop`：优先接入已运行的 Wayland 桌面（例如 Gh0st OS 在 HDMI 上运行的 sway 桌面）；否则使用 `/dev/dri/card0` 启动 HDMI/DRM 输出的 sway，HDMI 没有可用输出时回退无头 sway。`wayvnc` 仅监听 `127.0.0.1` 的随机端口，Go 服务通过已登录 WebSocket 转发 RFB，浏览器使用打包后的 noVNC 客户端显示画面与键盘鼠标。最后一个查看者断开后自动回收。noVNC 已编译为浏览器 bundle（`/static/vendor/novnc/novnc.bundle.js`），不再依赖浏览器支持 CommonJS 动态导入。
- 若设备没有安装 `sway` / `wayvnc` / `foot`，虚拟桌面页面会返回启动失败信息；可执行 `sudo apt-get install sway wayvnc foot`。

### 特权操作与认证

- Gh0st OS 应用隔离、Network tools、Root access、Store 安装/卸载/升级/刷新、系统更新：通过 `pkexec /usr/libexec/gh0st-helper` 执行，helper 校验设备密码并负责失败锁定与 5 分钟宽限。
- 上传 `.deb` 安装/卸载、进程信号（其它用户）、systemd 服务启停：通过 `sudo` 执行固定命令（`apt-get`、`kill`、`systemctl`），设备密码经 stdin 传给 sudo，操作结束后清除 sudo 时间戳。
- 面板不保存设备密码；密码输入框只在操作需要时出现。

## 5 TUI 按键

| 按键 | 动作 |
|---|---|
| `4` / `Esc` | 返回。过滤或输入状态下清空/退出；根页面退出程序（`q` 同样退出）。 |
| `5`、`6`、`7` | 执行底部动作条对应动作。 |
| `8` | 打开页面菜单。 |
| `f`/`↑`、`x`/`↓` | 上下移动或滚动列表；`PgUp`/`PgDn` 翻页。 |
| `z`/`←`、`c`/`→` | 日志页左右滚动。 |
| `Enter`、`→` | 打开或确认。 |
| `/` | 过滤列表。 |
| `?` | 帮助。 |
| `l` | 切换界面语言（中文 / English），选择持久保存。 |
| `b`、`g` | 日志回到行首、回到顶部。 |
| `s`、`k`、`r` | 进程页排序、信号菜单、刷新；应用页切换运行/配置视图。 |

## 6 配置

默认配置位于 `~/.config/wisputer/config.json`，文件缺失时使用内置默认值。修改后重启服务：

```sh
systemctl restart wisputer   # 或在设备上重启
```

常用配置：

```json
{
  "listen": "0.0.0.0:443",
  "lan_only": true,
  "allowed_cidrs": ["127.0.0.0/8", "::1/128", "10.0.0.0/8", "172.16.0.0/12",
                    "192.168.0.0/16", "169.254.0.0/16", "100.64.0.0/10",
                    "fc00::/7", "fe80::/10"],
  "tls": { "enabled": true, "tailscale": true, "tailscale_min_validity_hours": 720 },
  "auth": { "device_user": "steve" },
  "session": { "remember_days": 60, "temporary_hours": 3 },
  "limits": { "max_upload_mb": 256, "max_terminal_sessions": 4,
              "login_failures": 3, "login_backoff_seconds": 5,
              "login_backoff_max_seconds": 300, "max_body_kb": 64 },
  "logging": { "level": "info" }
}
```

HTTP 8080 或自有证书：关闭 `tls.enabled`（或设置 `tls.tailscale=false` 并提供 `tls.cert`/`tls.key`）。证书存放在 `~/.local/state/wisputer/tls/`；`wisputer cert --tailscale` 或 TUI 关于页 `c` 可续期，守护进程下次 TLS 握手自动读取新证书。

## 7 日志与卸载

- 日志：`journalctl -u wisputer -f` 或 `journalctl --user -u wisputer -f`（按部署方式）。
- 卸载：`sudo apt-get purge wisputer`。删除自身文件并清理旧版 `/etc/wisputer`、`/var/lib/wisputer` 残留；用户目录中的 `~/.config/gh0st`、`~/.config/cardputerzero`、`~/.local/state/gh0st`、`~/.config/wisputer`、`~/.local/state/wisputer` 保留，需要时手动删除。


## 8 Ubuntu / Debian 普通服务器

同一个 `.deb` 可以安装在普通 Ubuntu/Debian 服务器（不要求 Gh0st OS 或 Cardputer 硬件）：

```sh
sudo dpkg -i wisputer_0.8.3_arm64.deb   # 架构与主机一致时
```

- `postinst` 选择 UID 1000 账户（不存在时选择第一个普通登录用户），为该用户创建 `~/.config/wisputer/config.json` 和 `~/.local/state/wisputer`。
- 未运行 Tailscale 的主机自动使用 `http://<host>:8080`；有 Tailscale 运行时使用 443/HTTPS。
- 登录使用一次性配对码：在该服务器上运行 `wisputer pair` 生成配对码，在浏览器登录页输入；不需要账户密码。默认长期会话 60 天，可勾选 3 小时临时会话。
- 特权操作（进程信号、服务、`.deb` 安装/移除）通过该账户的 `sudo` 执行；请确保该用户在 `sudo` 组。Gh0st 专用功能（M5 Store、应用隔离、Gh0st 更新引擎）在普通 Ubuntu 上不可用，其它仪表盘、进程、服务、日志、终端、文件、软件包、桌面和虚拟桌面功能均可用。
- 虚拟桌面需要安装 `sway wayvnc foot`（Debian/Ubuntu 软件源提供）；不安装不影响其余功能。


## 0.8.0 新增

- **Passkey（FIDO2/WebAuthn，非 U2F）**：登录后在“设置与关于”按当前 HTTPS 域名创建/删除 Passkey；登录页可用 Passkey 登录。RP ID 与 origin 根据请求域名动态生成，不使用账户密码或设备密码。
- **界面框架**：侧边栏可展开/收起并记住状态；底部右侧悬浮通知中心汇总运行中的软件包任务、终端、虚拟桌面、摄像头推流、查找提示音和录制等操作。
- **仪表盘**：卡片间距收紧；“查找设备”只在仪表盘提供，使用内嵌的低码率 Ogg Vorbis 提示音（约 10 KB）以 150% 输出音量播放 8 秒并恢复原音量/静音状态（`/api/find/stop` 可停止）。
- **软件包**：移除 Gh0st 系统更新卡片，改为通用软件包管理：列出全部已安装包，支持名称/描述/版本筛选、全部/可移除/受保护过滤，每页 100 条分页；支持 APT 仓库搜索安装、可更新列表逐项升级、刷新 APT 索引、查看/编辑 `/etc/apt/sources.list`、`sources.list.d` 与 `dpkg.cfg`，并显示存储可用空间进度条。
- **摄像头**：画面旋转 180°；右上角时间叠加可开关并写入浏览器本地 WebM 录制；可设置画幅（640×480 等）与帧率（5–24 fps），显示估算延迟，并可同时打开设备麦克风（16 kHz 单声道 PCM 经浏览器重采样后与画面一起播放/录制）；提供 `/api/webcam/stream`、`/api/webcam/snapshot` 与 `/webcam/audio`。
- **文件、日志、进程、终端**：文件菜单新增简易 UTF-8 文本编辑器（最多 2 MB、原子保存）；日志只在滚动到底部时自动刷新并固定显示最新行；进程页轮询只刷新表格区域，不重建排序菜单；终端 `^D` 退出后服务端发送退出消息并关闭会话/标签页，布局已修正。
- **虚拟桌面**：补充 `vdesk-host` 画布容器尺寸（`72vh`），noVNC 客户端仍连接现有 HDMI/Wayland 桌面。

## 0.8.3 修复

- **虚拟桌面光标**：为 noVNC 增加可见的十字光标回退，并在全屏时铺满视口；连接重入时丢弃旧连接的 disconnect 事件，避免“Connection failed”闪烁。
- **页面过渡**：修复 HTMX 轮询（仪表盘 2 秒、进程 3 秒、服务/商店 5 秒、任务日志）误触发整页变暗/禁用的问题；软导航支持排队、超时、Back 取消在途请求，日志页在软导航后重新固定到底部并恢复自动刷新。
- **桌面动画**：Dock 改成 ZeroDesk 风格的连续宽度放大、弹跳与提示；启动台增加分类筛选、Enter 启动、淡出和焦点返回；窗口缩放/最小化恢复有 spring 过渡，拖动与缩放的顶部边界不再压到菜单栏。
- **软件包**：受保护的系统包不再出现在可升级列表或可安装搜索结果中，命名安装/升级也先做保护检查与 apt 依赖模拟再执行。
- **可靠性**：查找提示音重叠启动会先等待上一次音量恢复；摄像头首帧/后续帧有 10 秒读取超时，避免永久占用摄像头；终端会话按 SIGHUP/SIGTERM→SIGKILL 顺序释放 PTY；虚拟桌面在空闲停止期间会等待完成，并在 wayvnc 崩溃后自动重建。
- **配置**：删除从未生效的 `allow_device_password` 设置及其 UI/文档字段。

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
