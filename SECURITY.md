# wisputer 安全说明

wisputer 为 M5Stack Cardputer Zero 提供浏览器与终端管理界面，并在需要时用设备密码调用 `sudo` 与 `gh0st-helper`。本文说明信任边界、已实施的控制与部署注意事项。

## 1 信任边界与默认配置

- **后台服务**：`wisputer.service` 以设备用户（默认 `steve`）运行，由 systemd 启动并设置开机自启。`KillMode=process` 使面板重启时正在运行的 apt 或 dpkg 事务不随主进程终止。
- **Web 面板开关**：浏览器监听可由 Web 设置页、TUI 关于页或 `wisputer web` 开关。开关保存在 `/var/lib/wisputer/web.json`（`0600`）。关闭浏览器监听后，daemon 与本地 socket 继续运行；本地 socket 仍按 uid 与 `0700` 目录、`0600` socket 限制访问。Web 开关写入需要会话与 CSRF 令牌。
- **端口与 TLS**：默认监听 `0.0.0.0:443` 并启用 HTTPS。配置 `tls.tailscale=true` 时，证书来自 `tailscale cert`，对设备的 Tailscale MagicDNS 名称有效，由公开 CA 签发。`tls.tailscale=false` 时可使用自有证书或自签证书。关闭 TLS 时仅适合受信局域网或回环监听。
- **来源限制**：`lan_only=true` 时仅允许回环、RFC1918 私网、链路本地、IPv6 ULA 与 Tailscale CGNAT（`100.64.0.0/10`）来源。其它来源在认证前返回 403。
- **非 root 运行**：特权动作经 `pkexec`、`gh0st-helper` 与 `sudo` 完成。可选 root 模式不绕过密码、helper、进程信号或系统服务操作的密码校验，但守护进程本身获得 root 权限。仅在需要直接读取系统 journal 时启用。
- **登录要求**：Web 页面与 `/api/*` 需要有效会话，`/login`、`/lang/*`、`/static/*` 除外。本地 TUI 通过 Unix socket 访问 JSON API，由文件权限与 `SO_PEERCRED` 校验认证。

## 2 认证与会话

- **设备密码**：使用 `auth.device_user` 指定的账户。校验调用 `/usr/sbin/unix_chkpwd <user> nonull`，密码经 stdin 以 `<密码>\0` 形式传入，使用空环境与短超时。密码不进入 argv、环境变量、URL、日志或磁盘，请求结束后清空内存缓冲。
- **独立管理员密码**：用于 Web 登录。仅保存 Argon2id 哈希与随机盐。Web 设置页先校验设备密码，再把哈希写入 `/var/lib/wisputer/admin.json`（`0600`，目录 `0700`），并吊销发起修改的会话之外的全部会话。`wisputer passwd` 把哈希写入 `/etc/wisputer/config.json`（`0640 root:steve`）并删除 `admin.json` 覆盖。管理员密码不能替代设备密码执行特权操作。
- **会话**：令牌为 32 字节随机数。服务端只保存令牌的 SHA-256 摘要与元数据，写入 `/var/lib/wisputer/sessions.json`（`0600`，原子替换）。Cookie 名为 `wisputer_session`，属性为 `HttpOnly`、`SameSite=Strict`、`Path=/`，TLS 下增加 `Secure`。空闲超时默认 30 分钟，绝对超时默认 12 小时。登出、吊销单个会话、吊销其他会话与修改管理员密码立即使对应会话失效。
- **登录限速**：按 IP 与全局计数。默认 3 次免费失败后从 5 秒开始指数退避，上限 300 秒。退避期间即使密码正确也返回 429 与 `Retry-After`，不创建会话。
- **跨站登录**：`POST /login` 校验同源。请求携带其他 `Origin` 或 `Sec-Fetch-Site: cross-site` 时返回 403，不设置 cookie。测试覆盖这两种情况，部署后的 `https://cardputer.tail02c4c8.ts.net` 也通过了相同检查。

## 3 CSRF、XSS 与响应头

- 非 GET 状态变更要求会话绑定的 `X-CSRF-Token`（HTML 表单使用 `_csrf` 隐藏字段）。令牌与会话一一对应，其他会话的令牌无效。
- 同源校验拒绝 `Sec-Fetch-Site: cross-site`。请求带 `Origin` 时，其主机必须与请求 `Host` 一致。无 Origin 的非浏览器客户端（如 curl）可通过，浏览器跨站请求会携带 Origin。
- 模板使用 Go `html/template` 自动转义。终端页标签使用 `textContent` 与 DOM API，不拼接用户 HTML。日志与错误消息按纯文本渲染，控制字符被清洗，长度受限。
- CSP 为 `default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; font-src 'self'; connect-src 'self' ws: wss:; frame-ancestors 'none'; base-uri 'none'; object-src 'none'; form-action 'self'`。`'unsafe-inline'` 仅用于 style。脚本全部来自本地 `/static/`。
- 其它响应头包括 `X-Content-Type-Options: nosniff`、`X-Frame-Options: DENY`、`Referrer-Policy: no-referrer`、非静态资源的 `Cache-Control: no-store`，以及 TLS 下的 `Strict-Transport-Security: max-age=31536000`。
- 本地 TUI socket 位于 `0700` 运行目录内，权限 `0600`，只挂载 JSON API，不提供页面路由。非 root 模式下只接受同 uid；root 模式下接受 daemon uid 或设备用户 uid。

## 4 特权操作

| 操作 | 执行路径 | 授权 |
|---|---|---|
| Isolation、Network tools、Root access | `pkexec /usr/libexec/gh0st-helper <verb> <stem> ...`。root 模式下直接执行并设置 `PKEXEC_UID=<设备 uid>`，helper 继续校验。 | helper 校验设备密码。3 次免费失败后按 5 秒起指数退避至 300 秒。成功后建立 300 秒 grace，Web 与 TUI 共享。 |
| Store refresh、install、remove、upgrade | `gh0st-helper store-*` | refresh 免密。install、remove 与 upgrade 需要设备密码或有效 grace。 |
| Gh0st 系统更新 check、install、stop | `gh0st-helper update-*` | check 与 stop 免密。install 需要设备密码或有效 grace。 |
| `.deb` 安装 | `sudo -k -S -v -p ""` 验证设备密码，随后以 `sudo -k -S -p "" apt-get ...` 执行，密码再次经 stdin 传入，结束时 `sudo -K` | sudo 通过 PAM 校验设备密码，操作结束后清除时间戳。 |
| 软件包移除 | `apt-get -s remove` 预演确认只移除目标包，随后以 `sudo -k -S -p "" apt-get ... remove` 执行（密码经 stdin 传入）与 `sudo -K` | 同上。受保护包、Essential 包与 Protected 包被拒绝。 |
| 进程信号 | 同一设备用户的进程直接调用 `kill(2)`；其它进程与 root 模式下的全部信号经 `sudo -k -S -v -p ""` 验证后执行 `sudo -k -S -p "" /usr/bin/kill -s SIG PID`（密码经 stdin 传入），结束后 `sudo -K`。root 模式下验证后直接执行固定命令。 | 设备密码；仅允许 TERM、KILL、HUP、INT、STOP、CONT；PID 1 与 wisputer 守护进程被拒绝。 |
| systemd 用户单元 | `systemctl --user <action> <unit>` 以设备用户直接执行。 | 仅操作设备用户的 systemd 用户实例；范围、单元名与动作先经白名单校验。 |
| systemd 系统单元 | `sudo -k -S -v -p ""` 验证后执行 `sudo -k -S -p "" systemctl <action> <unit>`（密码经 stdin 传入），结束后 `sudo -K`。root 模式下验证后直接执行固定命令。 | 设备密码；仅允许 start、stop、restart、reload、enable、disable；单元名限定 service、socket 与 timer。 |

- 外部命令使用固定 argv，不经过 shell。`stem`、包名、单元名与路径先经过白名单或字符集校验。
- helper 退出码映射如下：`0` 成功，`10` 需要密码并返回 401 `reauth_required`，`11` 密码错误并返回 401 `wrong_password`，`12` 锁定并返回 429 与 `retry_in` 秒数，其它值返回清洗并截断后的 stderr。请求未带密码时先以空 stdin 调用 helper，有效 grace 可直接成功。
- `.deb` 上传需要 Web 会话与 CSRF 令牌。上传文件以随机名写入（`0600`），校验 `!<arch>\n` 魔数、`dpkg-deb -f` 控制字段、包名正则与架构（仅 `arm64` 或 `all`）。拒绝 `Essential`、`Protected: yes` 与受保护包名或前缀。apt 预演使用 `--no-remove`，出现任何 `Remv`、受保护包或 gh0st 包变更即拒绝。安装前要求请求携带与上传内容一致的 SHA-256 与设备密码。安装结束后删除上传文件。
- Gh0st 系统更新经更新引擎 helper 执行。wisputer 不执行通用 `apt upgrade` 或 autoremove，不写入 apt 源或 preferences。
- Stock Cardputer Zero 系统上，helper、Store 引擎与更新引擎入口返回错误，对应界面元素隐藏或显示提示。

## 5 证书与私钥

- Tailscale 证书与私钥保存在 `/var/lib/wisputer/tls/`。目录权限 `0700`，属主为设备用户。私钥权限 `0600`，证书权限 `0644`。`wisputer cert --tailscale` 先写私钥再写证书，两者均经原子替换安装。
- `wisputer-cert-refresh.timer` 每日运行续期检查。证书剩余有效期低于 `tls.tailscale_min_validity_hours`（默认 720 小时）或域名不匹配时，命令调用 `tailscale cert` 获取新证书。守护进程在下次 TLS 握手时读取新文件。
- 自签证书由 `wisputer gen-cert` 生成，私钥权限 `0600`。自签证书不会获得浏览器信任，只适合受控客户端导入证书或测试环境。
- TLS 最低版本为 TLS 1.2，支持 HTTP/2 与 HTTP/1.1。

## 6 文件写入与路径安全

- `settings.json` 与 `config.json` 的写入采用读、改、写流程与原子替换：同目录随机临时文件、fsync、rename。未知键、数组与权限保持不变，符号链接被替换而不被跟随。`config.json.lock` 使用 flock 串行化写入。写入后向校验过的 `gh0st` shell 进程发送 SIGHUP。
- 图标从 `/usr/share/APPLaunch` 根内解析，拒绝 `..`、符号链接与越界绝对路径，要求常规 PNG 文件且不超过 2 MB。
- `/etc/wisputer/config.json` 权限 `0640`，属组为设备用户组。`/var/lib/wisputer` 权限 `0700`，属主为设备用户。`/run/user/<uid>/wisputer` 权限 `0700`，socket 权限 `0600`。`admin.json`、`web.json`、`ui.json` 与 `sessions.json` 权限 `0600`。上传文件权限 `0600`，任务结束后删除。
- 配置、证书与系统 drop-in 文件使用原子替换写入。Gh0st OS 的 dpkg `path-exclude` 会去掉 `/usr/share/doc/*` 中的大部分文件，运行时模板放在 `/usr/lib/wisputer/`。

## 7 日志纪律

- 日志只记录时间、动作、verb、应用标识、结果与耗时。日志不记录密码、cookie、会话令牌、CSRF 令牌、请求体、终端输入或终端输出。
- 错误消息经控制字符清洗并限制长度。`wisputer doctor` 只显示配置摘要、路径与权限，不显示哈希或密码。
- 部署脚本使用 `Read-Host -AsSecureString` 隐藏输入密码，通过 stdin 传给远端 `sudo -S`。密码不写入文件，不输出到终端，不会保留在 ssh 命令行或 shell 历史中。

## 8 Web 终端

- `/ws/terminal` 需要有效会话 cookie，校验同源与 WebSocket 升级。连接后的首条 JSON 消息必须携带会话绑定的 `csrf_token`。令牌错误时连接以策略违规关闭。
- PTY 以设备用户（非 root）运行登录 shell。shell 路径来自账户配置，只接受绝对路径的常规文件，否则回退 `/bin/bash`。环境变量为白名单。终端输入与输出不写入日志。
- 并发上限为 `limits.max_terminal_sessions`（默认 4）。单条读取上限 64 KiB，维度限制为 20–400 列与 5–200 行。
- 终端连接每 10 秒重新校验会话。会话吊销、过期或终端 30 分钟无活动时关闭 WebSocket，并终止进程组：SIGHUP、SIGTERM，2 秒后 SIGKILL。终端活动会通过 `Lookup` 滑动会话空闲期限。
- 浏览器端 xterm.js 从本地加载。标签与按钮使用 DOM API 创建，不拼接 HTML。Ctrl+Shift+C 与 Ctrl+Shift+V 通过浏览器剪贴板 API 复制选区或粘贴文本。

## 9 资源限制

- systemd 单元设置 `GOMEMLIMIT=24MiB`、`GOGC=50`、`MemoryHigh=32M`、`MemoryMax=48M`、`Nice=5`、`TasksMax=64`、`LimitNOFILE=4096`。
- HTTP 服务器设置 `ReadHeaderTimeout=10s` 与 `IdleTimeout=120s`。普通请求体上限为 `limits.max_body_kb`（默认 64 KiB）。上传大小上限为 `limits.max_upload_mb`（默认 256 MiB）。
- 命令执行设置超时。日志、错误行、上传大小、终端并发与滚动缓冲均有上限。上传文件在安装或丢弃后删除。

## 10 部署检查清单

- 确认 `/etc/wisputer/config.json` 权限为 `0640 root:<设备用户组>`，且不位于全局可读目录。
- 通过 Tailscale MagicDNS 名称访问 Web，或使用受信证书。不要把 `lan_only` 设为 `false` 并暴露到公网。必须对外提供时，在前面增加认证、防火墙或反向代理，并限制来源。
- 在仓库、脚本、命令行参数、聊天记录与工单中避免留下设备密码。
- 检查 `/var/lib/wisputer` 与 `/var/lib/wisputer/tls` 的属主与权限。升级后确认 `tls.key` 保持 `0600`。
- 启用 root 模式前确认确有需要。切换后检查用户设置目录中 root 属主的文件。
- 用 `journalctl -u wisputer -n 200 --no-pager` 检查登录失败、锁定与 helper 失败，用 `/var/lib/wisputer/jobs` 审计安装日志。
- 卸载时使用 `apt-get purge wisputer` 或 `scripts/uninstall.sh`。卸载不会删除用户 Gh0st 配置。

## 11 已知边界

- 明文 HTTP 下 cookie 不带 `Secure`，链路层窃听可获取会话。仅在受信局域网使用，或启用 HTTPS。
- 登录限速保存在内存中，服务重启后清零。`gh0st-helper` 另有独立锁定与退避。
- Tailscale 证书只对设备的 MagicDNS 名称有效。通过局域网 IP 或 `cardputer.lan` 访问 443 时，浏览器报告域名不匹配。
- 应用运行、停止与聚焦依赖 `gh0st-shell` 控制 socket 补丁与运行中的 shell，相关代码不在本仓库中。没有该 socket 时界面只读运行状态。
- 进程快照包含命令行参数，服务列表包含系统与用户单元名；这些信息仅通过需要认证的 Web 会话或受文件权限与对端校验保护的本地 socket 提供，不写入日志。
- 浏览器终端权限与 SSH 相同。能够登录 Web 的账户拥有设备用户权限，登录凭据需要按同等敏感性保护。
- Stock Cardputer Zero 系统不提供隔离、Root 权限、Store 引擎与 Gh0st 更新控制。API 会拒绝这些操作。

发现安全问题时，通过私有渠道联系维护者，不要在公开 issue 中附带密码或设备访问凭据。
