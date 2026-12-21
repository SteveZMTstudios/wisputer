# wisputer 安全说明

wisputer 通过浏览器或本机 terminal 提供接近 SSH 的管理能力，并可在需要时用设备密码调用
`sudo` 与 `gh0st-helper`。本文说明信任边界、已实施的控制和部署时需要注意的事项。

## 1. 信任边界与默认姿态

- **默认仅局域网/Tailscale 可达**：`lan_only=true` 只放行回环、RFC1918 私网、链路本地、
  IPv6 ULA/链路本地以及 Tailscale CGNAT（`100.64.0.0/10`）来源；其它来源在进入认证前即
  返回 403。默认监听 `0.0.0.0:8080`。
- **默认 HTTP 明文**：适合受信局域网；登录限速与固定失败响应降低在线猜测速度，但链路上的
  窃听不受保护。对外或不可信网络请开启 HTTPS（`wisputer gen-cert` 或自带证书），并优先
  使用 Tailscale。
- **默认非 root**：systemd 服务以设备用户 `steve` 运行，通过 `pkexec`/`sudo` 完成特权操作。
  可选的 root 模式（见 INSTALL.md §8）不会绕过密码/helper 校验，但它使守护进程本身拥有
  root 权限——仅在确有需要（如直接读系统 journal）时启用，启用后应把它当作系统级 root
  服务来对待。
- **登录是必需的**：Web 全部页面与 `/api/*` 都需要会话（`/login`、`/lang/*`、`/static/*`
  除外）；本地 TUI 通过 Unix socket 访问，由文件权限 + `SO_PEERCRED` uid 认证。

## 2. 认证与会话

- **设备密码**：固定使用 `auth.device_user`（默认 `steve`）；校验时调用
  `/usr/sbin/unix_chkpwd <user> nonull`，密码经 stdin（`<pw>\0`）传入、空环境、短超时，
  不进入 argv、环境变量、URL、日志或磁盘。进程内存中的密码在请求结束后清零（Go 层面
  尽量缩小存活窗口；不会写入任何持久化结构）。
- **可选独立管理员密码**：用于 Web 登录的第二套密码；仅保存 Argon2id 哈希
  （随机盐）。Web 设置页修改时先校验设备密码，再把哈希写入
  `/var/lib/wisputer/admin.json`（0600，目录 0700），并吊销当前会话之外的所有会话。
  `wisputer passwd` 只写 `/etc/wisputer/config.json`（0640 root:steve）中的哈希并移除
  `admin.json` 覆盖。管理员密码**不能**替代设备密码用于特权操作/helper/sudo。
- **会话**：32 字节随机 token；服务端只保存 token 的 SHA-256 与元数据，不保存原文
  （`/var/lib/wisputer/sessions.json` 0600，原子写）。Cookie 名为 `wisputer_session`，
  `HttpOnly; SameSite=Strict; Path=/`，TLS 下自动加 `Secure`。空闲超时默认 30 分钟
  （滑动）、绝对超时 12 小时；登出、吊销单个会话、吊销其他会话、修改管理员密码都会
  使相应会话立即失效。
- **登录限速**：按 IP 与全局计数；默认 3 次免费失败后从 5 秒开始指数退避、上限 300 秒；
  退避期间即使密码正确也返回 429 + `Retry-After`，不创建会话。登录接口还校验同源
  （Origin/Host）以阻止跨站登录。

## 3. CSRF、XSS、点击劫持与响应头

- 所有非 GET 状态变更需要会话绑定的 `X-CSRF-Token`（表单用 `_csrf` 隐藏字段，JS 用
  meta + `X-CSRF-Token`）；令牌与会话一一对应，跨会话令牌无效。
- 同源校验：拒绝 `Sec-Fetch-Site: cross-site`；若有 `Origin`，其主机必须与请求 `Host`
  一致。无 Origin 的非浏览器客户端（curl/scripts）允许，但浏览器跨站请求总会带 Origin。
- 模板使用 Go `html/template` 自动转义；无 `innerHTML` 拼接用户数据（终端页标签文本使用
  `textContent`）。日志与错误消息按纯文本渲染，控制字符被清洗、长度截断。
- CSP：`default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline';
  img-src 'self' data:; font-src 'self'; connect-src 'self' ws: wss:; frame-ancestors 'none';
  base-uri 'none'; object-src 'none'; form-action 'self'`。`'unsafe-inline'` 仅用于 style
  （Tabler/页面内联宽度/进度条），脚本只能来自本地 `/static/`。
- 其它响应头：`X-Content-Type-Options: nosniff`、`X-Frame-Options: DENY`、
  `Referrer-Policy: no-referrer`、非静态资源 `Cache-Control: no-store`、TLS 下
  `Strict-Transport-Security`。
- 本地 TUI socket 不暴露页面路由；仅挂载 JSON API，无 cookie/CSRF 需求（同机同用户
  可达），socket 位于 0700 运行目录内且权限 0600，并通过 `SO_PEERCRED` 校验 uid
  （非 root 仅接受自身 uid；root 模式接受 daemon uid 或设备用户 uid）。

## 4. 特权操作

| 操作 | 路径 | 密码/授权 |
|---|---|---|
| Isolation / Network tools / Root access | `pkexec /usr/libexec/gh0st-helper <verb> <stem> …`（root 模式：直接执行并设置 `PKEXEC_UID=<设备 uid>`，helper 仍校验） | helper 自身校验（3 次免费后 5 s 起退避至 300 s；成功后 300 s grace，Web/TUI 共享） |
| Store refresh / install / remove / upgrade | `gh0st-helper store-*` | refresh 免密；install/remove/upgrade 需设备密码/grace |
| 系统更新 check / install / stop | `gh0st-helper update-*` | check/stop 免密；install 需设备密码/grace |
| `.deb` 安装 | `sudo -k -S -v -p ""` 验证 → `sudo -n apt-get …` → `sudo -K` | sudo（PAM）每次重新验证，结束后清除时间戳 |
| 软件包移除 | 预演 `apt-get -s remove` 确认只移除目标 → `sudo -n apt-get … remove` → `sudo -K` | 同上；受保护/essential 包拒绝 |

- 所有外部命令使用**固定 argv**、不经过 shell；`stem`/包名/单元名/路径先做白名单或
  字符集校验。用户输入不会拼入命令行。
- helper 退出码映射：`0` 成功、`10` 需要密码（401 `reauth_required`）、`11` 密码错误
  （401 `wrong_password`）、`12` 锁定（429 + `retry_in` 秒数）、其它失败显示截断/清洗后的
  stderr。请求未带密码时先以空 stdin 调用 helper，grace 仍有效则直接成功。
- `.deb` 上传仅接受 Web 会话 + CSRF；流式写入随机文件名（0600），校验 `!<arch>\n` 魔数、
  `dpkg-deb -f` 字段、包名正则、架构仅 `arm64|all`，拒绝 `Essential`/`Protected: yes` 与
  受保护包名/前缀；apt 预演 `--no-remove` 出现任何 `Remv` 或受保护/gh0st 变更即拒绝；
  真正安装前要求请求携带与上传内容一致的 SHA-256 与设备密码；完成后删除上传文件。
- 系统更新只经 Gh0st 更新引擎（helper），不执行通用 `apt upgrade`/autoremove；不写 apt
  源或 preferences。

## 5. 文件写入与路径安全

- `settings.json` / `config.json` 写入复刻 Gh0st 的读-改-写与原子替换（同目录随机临时
  文件 + fsync + rename），保留未知键/数组与权限，不跟随符号链接，并对 `config.json.lock`
  加 flock。`pinned` 同样原子写。写入后向经校验的 `gh0st` shell 进程发送 SIGHUP 重载。
- 图标仅从 `/usr/share/APPLaunch` 根内解析（拒绝 `..`、符号链接与越界绝对路径，要求
  常规 PNG 文件且 ≤2 MB）。
- 状态/配置目录权限：`/etc/wisputer/config.json` 0640 root:steve；`/var/lib/wisputer`
  0700 steve:steve；`/run/user/1000/wisputer` 0700、socket 0600；`/var/lib/wisputer/admin.json`
  与 `sessions.json` 0600；上传文件 0600、安装完成后删除。
- 配置/证书写入使用原子替换；`gen-cert` 私钥 0600、证书 0644。

## 6. 日志纪律

- 只记录时间、动作、verb/stem/结果、耗时等元数据；从不记录密码、cookie、session token、
  CSRF token、请求体、Web 终端输入/输出。
- 错误回显经控制字符清洗并限长；`wisputer doctor` 只显示配置摘要（布尔值/路径/权限），
  不显示哈希内容或密码。
- 部署脚本 `scripts/deploy.ps1` 通过 `Read-Host -AsSecureString` 隐藏输入密码，只经 stdin
  传给远端 `sudo -S`，不写文件、不打印、不放到 ssh 命令行/历史中。

## 7. Web 终端

- `/ws/terminal` 需要有效会话 cookie，校验同源（Origin/Host）与 WebSocket 升级；连接后
  首条 JSON 必须带会话绑定的 `csrf_token` 才启动 PTY。CSRF 错误/未认证直接关闭或 401/403。
- PTY 以设备用户（而非 root）的登录 shell 启动（`$SHELL -l`，白名单绝对路径，回退
  `/bin/bash`），`HOME` 为设备用户家目录，环境变量白名单；不记录任何终端内容。
- 并发上限 `limits.max_terminal_sessions`（默认 4）；有写入大小/输入大小限制、ping/pong、
  空闲超时；连接关闭/会话吊销时终止进程组（SIGHUP/SIGTERM，宽限后 SIGKILL）。
- 浏览器端 xterm.js 本地加载；标签关闭按钮与文本使用 DOM API，不拼接 HTML。剪贴板快捷键
  Ctrl+Shift+C/V 需要浏览器授予剪贴板权限。

## 8. 资源限制

- systemd：`GOMEMLIMIT=24MiB`、`GOGC=50`、`MemoryHigh=32M`、`MemoryMax=48M`、`Nice=5`、
  `TasksMax=64`、`LimitNOFILE=4096`、`KillMode=process`。
- HTTP 超时（ReadHeaderTimeout 10s、IdleTimeout 120s）、请求体上限（默认 64 KB；上传单独
  受 `max_upload_mb` 限制）、命令超时、日志/错误行数与长度截断、上传配额、上传文件用完即删、
  终端并发与滚动缓冲限制。

## 9. 部署检查清单（建议在暴露前完成）

1. 确认 `/etc/wisputer/config.json` 权限为 `0640 root:steve`，且未被加入全局可读位置。
2. 如需外部访问，开启 HTTPS 或只通过 Tailscale 访问；不要把 `lan_only` 设为 `false` 并暴露
   到公网。若 `lan_only=false`，确保前面有认证/防火墙/反代并限制来源。
3. 不要在命令行参数、脚本、环境变量或聊天/工单中留下设备密码；部署脚本会交互式询问。
4. 检查 `/var/lib/wisputer` 内无世界可读文件；旧版本升级后确认权限保持 0700/0600。
5. 谨慎启用 root 模式；启用后检查 `~/.config/gh0st`、`~/.config/cardputerzero`、
   `~/.local/state/gh0st` 下文件所有权仍为 `steve`。
6. 定期 `journalctl -u wisputer -n 200 --no-pager` 检查异常登录/锁定/helper 失败；审计
   `/var/lib/wisputer/jobs` 安装日志。
7. 卸载/回滚不会删除用户 Gh0st 配置；如要彻底清理，手动删除 `/etc/wisputer` 与
   `/var/lib/wisputer`（`--purge` 已自动处理）。

## 10. 已知边界与例外情况

- 明文 HTTP 下 cookie 无 `Secure`，链路层窃听可获取会话；仅在受信 LAN 使用或启用 HTTPS。
- Web 登录限速在内存中，重启清零；`gh0st-helper` 自身另有独立锁定与退避。
- 应用运行/停止/聚焦依赖尚未合入的 `gh0st-shell` 控制 socket 补丁（M6），当前不可用；
  UI 以只读运行状态降级。
- 浏览器终端等同 SSH 权限；能登录 Web 的用户本就拥有设备用户权限，请以同等敏感性保护
  登录凭据。
- 本仓库不包含 ZeroDesk 代码（见 PLAN.md 附录 B），也不对其安全性作任何声明。

如发现安全问题，请私下联系仓库维护者，不要在公开 issue 中附带密码或设备访问凭据。
