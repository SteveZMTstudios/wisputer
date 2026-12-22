# wisputer 安全说明

wisputer 是 Cardputer Zero 的系统管理面板，提供登录认证、系统/应用/软件包/Store/服务管理与远程桌面。本文说明认证、边界与部署注意事项。

## 1 认证与授权

- **浏览器配对**：浏览器登录只接受一次性配对码。配对码由本机 `wisputer pair`（经 0600 本地 Unix socket）或 TUI 关于页按 `p` 生成，8 位随机字符、10 分钟有效、仅可使用一次；新码使旧码失效，错误尝试沿用按 IP 退避的限速（默认 3 次后 5 秒起指数增长到 300 秒）。不接受账户或管理员密码，也不保存密码哈希。未登录的登录页可发送“配对请求”，写入 `~/.local/state/gh0st/notify/wisputer.pair` 由 Gh0st OS 显示通知；该端点同源校验并按 IP 限速，不包含配对码。
- **会话**：`wisputer_session` Cookie 为 `HttpOnly`、`SameSite=Strict`、`Path=/`，TLS 下加 `Secure`；服务端仅保存令牌的 SHA-256 摘要。配对登录默认创建长期会话：保持登录 60 天（`remember_days`，限制在 30–90 天），忽略空闲超时，直到主动退出或绝对期限到期；登录页勾选“临时会话”则 3 小时后到期（`temporary_hours`）。Cookie `Max-Age` 与对应期限一致；设置页与 TUI 可查看并吊销会话。
- **CSRF / 同源**：所有状态变更请求需要会话绑定 CSRF 令牌（表单 `_csrf` 或 `X-CSRF-Token`），并拒绝跨站 `Origin` 与 `Sec-Fetch-Site: cross-site`。WebSocket 终端与虚拟桌面在握手后第一帧校验会话与 CSRF。
- **特权操作确认**：系统认证不用于浏览器登录；特权操作确认使用设备用户密码，Gh0st OS 上调用 `pkexec /usr/libexec/gh0st-helper <固定动词>`（由 helper 通过 `unix_chkpwd` 校验、限次与计时），其它系统命令通过 `sudo` 执行固定 argv。设备密码只在当前请求内以字节切片存在，经 stdin 传给系统工具，使用后清零，不写入日志、配置或命令行参数。
- **会话级授权**：gh0st-helper 提供 5 分钟宽限；sudo 命令完成后立即执行 `sudo -K` 清除时间戳。

## 2 外部命令

- 所有外部命令使用固定 argv、无 shell 拼接与超时；输入经过校验（应用 stem、包名、systemd unit 名、PID、文件路径等）。
- Gh0st OS：`gh0st-helper`、`pkexec`、`unix_chkpwd`、`journalctl`、`dpkg-query`、`dpkg-deb`、`apt-get`（模拟）、`systemctl`、`tailscale`。
- 系统日志：内核环缓冲由服务进程通过 `klogctl(2)`/`syslog(2)` 在有界缓冲内直接读取（服务单元启动时带 `CAP_SYSLOG`，启动后立即清除 ambient caps，web 终端、摄像头、音频等子进程不继承该能力）；查找设备使用 `speaker-test -D pulse`（回退 `paplay`/`pw-play`）固定参数发声 8 秒并验证首次播放是否成功；摄像头使用 `rpicam-vid`/`rpicam-still`（如不存在且 `/dev/video0` 可用则回退 `ffmpeg`）固定参数。
- 虚拟桌面：优先连接到已运行的 Wayland/HDMI 桌面；否则以 `LIBSEAT_BACKEND=noop`、`WLR_DRM_DEVICES=/dev/dri/card0`、pixman 软件渲染在 HDMI 上启动 sway，无 DRM 时回退无头 sway。`wayvnc` 仅监听 `127.0.0.1` 随机端口并禁用 VNC 认证（`enable_auth=false`），由已登录 WebSocket + CSRF 查询参数保护并用 noVNC（MPL-2.0，来自 ZeroDesk CP0 集成）显示；WebSocket 断开后 90 秒回收进程组。

## 3 文件与内容

- 模板使用 `html/template` 自动转义；日志与错误消息清洗控制字符并限制长度。CSP 为 `default-src 'self'`，脚本全部来自本地 `/static/`；终端页按需使用 xterm.js；WebSocket 允许 `ws:`/`wss:`。
- **文件管理器**：下载仅允许服务账户可读的普通文件；上传、新建目录、重命名、删除、复制、移动限制在设备用户主目录内（拒绝 `..`、路径分隔符、NUL、路径穿越，复制/移动显式拒绝符号链接文件），上传采用同目录临时文件+原子重命名。复制/移动拒绝把目录放入自身内部，复制遇到同名文件自动使用“ copy”后缀，移动不覆盖已有目标；复制只读目录时先以可写权限创建并在填充子项后恢复权限。
- **摄像头**：`/webcam/stream` 与 `/webcam/snapshot` 仅接受已登录会话（Cookie），MJPEG 画面通过同源 HTTP 响应返回；摄像头进程由服务用户运行，同一时间只允许一个流或快照，断开请求即取消进程。无摄像头或相机应用占用时返回明确错误。
- **虚拟桌面/桌面**：noVNC 客户端由仓库内 `novnc.bundle.js` 提供，所有脚本均来自 `/static/`；iframe 仅允许同源页面。
- Store 图标解析限制在 `/usr/share/APPLaunch` 根内，拒绝路径穿越、符号链接与超大文件。
- `.deb` 上传限制大小（默认 256 MB），安装前检查控制字段并拒绝受保护包（内核/引导关键包）；虚拟桌面画布仅通过本地 WebSocket 获取帧缓冲。

## 4 文件位置

- 配置：`~/.config/wisputer/config.json`（可选）。
- 状态：`~/.local/state/wisputer/`（`0700`）：`sessions.json`、`web.json`、`ui.json`、`tls/`、`uploads/`、`jobs/`、`vdesk/`、`run/`。私钥、会话与上传文件权限 `0600`/`0700`。
- 应用用户配置：`~/.config/gh0st/settings.json`、`~/.config/cardputerzero/config.json`、`~/.local/state/gh0st/pinned`。根拥有的权限列表 `/etc/gh0st/*` 仅通过 helper 修改。

## 5 日志纪律

- 记录时间、动作、结果、退出码与错误摘要；不记录设备密码、配对码、cookie、会话令牌、CSRF 令牌、请求体、终端输入/输出或上传文件内容。
- 错误消息经控制字符清洗并限制长度；`wisputer doctor` 只显示路径与权限状态。

## 6 资源与已知限制

- systemd 单元：`GOMEMLIMIT=24MiB`、`GOGC=50`、`MemoryHigh=32M`、`MemoryMax=48M`、`Nice=5`、`TasksMax=64`、`LimitNOFILE=4096`、`AmbientCapabilities=CAP_NET_BIND_SERVICE CAP_SYSLOG`（守护进程启动后清除 ambient caps，避免子进程继承）；`KillMode=process` 允许 apt/dpkg 事务跨服务重启完成。
- HTTP 服务器：`ReadHeaderTimeout=10s`、`IdleTimeout=120s`，普通 JSON 请求体 64 KiB，上传 256 MB 上限。
- 虚拟桌面在 Pi Zero 2 W 上为 CPU 软件渲染，帧率与分辨率受设备性能限制；服务于最后一个客户端断开 90 秒后自动停止。
- Web 终端、摄像头与文件管理器以设备用户（UID 1000）权限运行；其它用户进程信号、服务与软件包操作需要系统授权。
- 明文 HTTP 仅适合受信局域网；公网访问请使用 Tailscale 或 HTTPS 反向代理。

## 0.7.0 安全与认证补充

- **Passkey**：WebAuthn 挑战 5 分钟过期并与 HttpOnly cookie 绑定；仅接受 ES256（P-256）凭证，校验 RP ID 哈希、origin、用户存在标志、ECDSA 签名和签名计数器；登录沿用 IP 限速，失败计次、成功清除；凭证文件 `~/.local/state/wisputer/passkeys.json`（0600）只保存公钥与元数据。
- **查找提示音**：Alarm 文件内嵌在二进制中播放，不读取任意路径；Pulse/PipeWire sink 临时设为 150% 且解除静音，播放结束或停止后恢复原状态；启动时验证首次播放进程，失败直接报错。
- **摄像头录制**：录制在浏览器本地用 Canvas/MediaRecorder 生成 WebM 下载，不经服务器存储；右上角时间叠加与录制帧在同一画布绘制。
- **文本编辑器**：仅允许编辑主目录内已存在的普通 UTF-8 文件（符号链接拒绝，2 MB 限制），使用同目录临时文件原子替换并保留权限。


## 0.8.0 虚拟桌面与配置补充

- **虚拟桌面捕获**：优先连接现有 Gh0st OS Wayland 桌面（自动发现 `/run/user/*/wayland-*` 与 `HDMI-A-1`）。arm64 使用内嵌的修补版 wayvnc 0.9.1（ISC，见 `internal/server/vdesk_tools/README.md`）：把被桌面 shell 占用的输出电源管理失败按“已开机”处理并强制使用 `zwlr-screencopy`，避免 pixman 下 ext-image-copy-capture 返回纯灰帧；找不到时回退系统 wayvnc。服务仍只监听 127.0.0.1 随机端口，浏览器经已登录 WebSocket 访问。
- **APT 源配置**：仅允许编辑白名单路径（`sources.list`、`sources.list.d/*.list|*.sources`、`/etc/dpkg/dpkg.cfg`），拒绝 `..`；保存需要设备用户密码并经 sudo/tee，内容上限 64 KB 且不允许 NUL。搜索词限制为 `[A-Za-z0-9][A-Za-z0-9.+_-]{0,63}`。
- **摄像头音频**：`/webcam/audio` 仅向已登录会话输出设备麦克风的 16 kHz 单声道 PCM；摄像头空闲/推流互斥仍由原 manager 管理，录制在浏览器本地完成。

发现安全问题时，请通过私有渠道联系维护者，不要在公开 issue 中附带凭据。

## 0.8.1 安全与可靠性补充

- **受保护软件包**：按名称安装/升级现在先检查 `gh0st.ProtectionReason`，再运行 apt 依赖模拟并拒绝会改动受保护包的方案；可升级列表与 APT 搜索也隐藏受保护项的升级/安装按钮。
- **查找提示音**：重叠的启动请求会等待上一次播放的 sink 状态恢复后再读取/提升音量，避免把 150% 误当成原始状态；读取失败时不再用 100% 猜测覆盖用户音量。
- **摄像头**：首帧和后续帧最多等待 10 秒，超时即终止采集进程并释放摄像头管理器，防止静默摄像头永久占用。
- **虚拟桌面**：空闲停止与重新启动互斥；连接前探测本地端口，wayvnc/sway 崩溃后不会在 90 秒内持续返回失效连接。
- **终端**：PTY 清理按 SIGHUP→SIGTERM→(2 秒)→SIGKILL 顺序执行，并在 PID 仍保留时回收进程，避免向已复用 PID 发送信号。
- **配置面**：移除从未生效的 `allow_device_password` 设置，避免把无作用的安全开关展示给用户。

## 0.8.2 审计收口

- 删除软导航后，HTTP 表单/链接恢复浏览器导航语义，页面脚本通过正常卸载释放；HTMX 轮询不触发导航状态。
- 新增 CI 在 Linux 上强制执行竞态测试、vet、全部 Go 测试、前端语法检查，并把 `TestEnglishPagesHaveNoHan` 纳入 Linux 门禁。
- 新增 Passkey CBOR/authData/ES256 断言/挑战生命周期/凭证持久化测试。
- 查找提示音启动与停止互斥，静音状态未知时不再强制解除静音；vdesk 停止等待有上限；受保护升级隐藏时使用准确的空状态文案。
