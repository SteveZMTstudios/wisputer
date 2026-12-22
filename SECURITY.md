# wisputer 安全说明

wisputer 为 M5Stack Cardputer Zero 提供浏览器与终端管理界面。它遵循 `gh0st-app` 规则，不处理设备密码，不使用 `sudo`、`pkexec`、`doas`、`gh0st-helper` 或任何系统补丁。本文说明信任边界、访问控制与部署注意事项。

## 1 信任边界

- **后台服务**：`wisputer.service` 以 UID 1000 运行，由 systemd 管理。它不拥有 root 权限，只通过 `AmbientCapabilities=CAP_NET_BIND_SERVICE` 绑定 443。单元包含 `NoNewPrivileges=yes`、`ProtectSystem=full`、`ProtectKernelTunables=yes`、`PrivateTmp=yes` 与 `RestrictSUIDSGID=yes`；服务的主目录由运行账户解析，状态写入该用户目录。
- **无密码设计**：wisputer 没有登录页、管理员密码、设备密码输入框、密码哈希、密码校验或密码转发逻辑。特权操作不在应用内提供，由设备上的 Gh0st OS 应用与系统认证处理。
- **来源限制**：`lan_only=true` 时只允许回环、RFC1918 私网、链路本地、IPv6 ULA 与 Tailscale CGNAT（`100.64.0.0/10`）来源；其它来源在请求处理前返回 403。TLS 默认使用 Tailscale 受信证书。
- **系统写入边界**：应用只写入运行用户主目录中的配置与状态目录（`~/.config/wisputer`、`~/.local/state/wisputer`、`~/.config/gh0st`、`~/.config/cardputerzero`、`~/.local/state/gh0st`）。不写入 `/etc`、`/var/lib`、`/usr` 或其它用户目录。
- **外部命令**：仅运行固定 argv 的只读或用户级命令：`journalctl`（读取日志）、`tailscale`（获取或续期证书；可选）。不运行 shell 拼接命令，不调用提权工具，不调用 `systemctl` 或 `apt-get`。

## 2 浏览器会话与 CSRF

- 访问页面或 API 时，服务器为浏览器创建匿名会话并设置 `wisputer_session` cookie；属性为 `HttpOnly`、`SameSite=Strict`、`Path=/`，TLS 下增加 `Secure`。
- 会话令牌为 32 字节随机数；服务端只保存 SHA-256 摘要与元数据，写入 `~/.local/state/wisputer/sessions.json`（`0600`，原子替换）。空闲默认 30 分钟，绝对默认 12 小时。
- 状态变更请求要求会话绑定的 CSRF 令牌（`X-CSRF-Token` 或表单 `_csrf`），并拒绝跨站 `Origin` 与 `Sec-Fetch-Site: cross-site` 请求。
- 本地 TUI 通过 Unix socket 访问 JSON API；socket 位于 `~/.local/state/wisputer/run/ctl.sock`（目录 `0700`，socket `0600`），只接受同 uid 连接（`SO_PEERCRED`）。该路径位于 Gh0st 应用沙箱可访问的用户状态目录内。

## 3 内容、响应头与 Web 终端

- 模板使用 Go `html/template` 自动转义。日志与错误消息按纯文本渲染，控制字符被清洗，长度受限。
- CSP 为 `default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; font-src 'self'; connect-src 'self' ws: wss:; frame-ancestors 'none'; base-uri 'none'; object-src 'none'; form-action 'self'`。脚本全部来自本地 `/static/`。
- 其它响应头包括 `X-Content-Type-Options: nosniff`、`X-Frame-Options: DENY`、`Referrer-Policy: no-referrer`、非静态资源 `Cache-Control: no-store`，TLS 下增加 `Strict-Transport-Security`。
- Web 终端 `/ws/terminal` 需要有效会话 cookie、同源校验与首帧 CSRF 令牌。PTY 以服务运行用户启动登录 shell，不切换用户；并发上限默认 4，空闲 30 分钟结束，输入与输出不写入日志。

## 4 特权功能的移除

以下操作依赖系统权限或设备密码，已从 wisputer 移除，API 返回错误或路由不存在：

| 操作 | 0.2.0 处理方式 |
|---|---|
| 应用隔离、Root 权限、Network tools | 从设置菜单与 API 移除；相关请求返回 403 `system_auth_required`。由 Gh0st OS 系统认证与设备 Settings 管理。 |
| M5 Store 安装、卸载、更新、刷新 | 只读显示目录与状态；写操作 API 移除。由设备 M5 Store 完成。 |
| `.deb` 上传、安装、移除 | 只读显示已安装包；上传/安装/移除 API 与页面表单移除。由设备软件管理应用与系统认证完成。 |
| Gh0st 系统更新 | 只读显示更新状态；检查/安装/停止 API 移除。由设备更新应用完成。 |
| systemd 服务启停与开机启用 | 服务页与 API 移除；应用不调用 `systemctl`。由系统终端与系统认证处理。 |
| 其它用户进程信号 | 只允许运行用户自己的进程；PID 1 与 wisputer 守护进程被拒绝。 |
| gh0st-shell 控制 socket 补丁 | 相关代码、文档与状态显示移除。 |

## 5 证书与私钥

- Tailscale 证书与私钥默认位于 `~/.local/state/wisputer/tls/`。目录 `0700`，私钥 `0600`，证书 `0644`，属主为运行用户。`wisputer cert --tailscale` 与 TUI 关于页按 `c` 通过 `tailscale cert` 获取或续期，文件原子替换。
- 守护进程在下次 TLS 握手时读取新证书。TLS 最低版本为 TLS 1.2，支持 HTTP/2 与 HTTP/1.1。
- 自签证书由 `wisputer gen-cert` 生成，默认写入用户状态目录，私钥权限 `0600`。

## 6 文件与状态权限

- `~/.local/state/wisputer` 为 `0700`；`web.json`、`ui.json`、`sessions.json` 与私钥为 `0600`。
- `~/.config/wisputer/config.json` 由用户创建，模板默认不强制系统路径。配置写入使用同目录临时文件、fsync 与 rename；符号链接被替换而不被跟随。
- 应用用户配置（`~/.config/gh0st/settings.json`、`~/.config/cardputerzero/config.json`）只修改用户键并保留未知字段；损坏的 JSON 会被拒绝写入，不覆盖原文件。
- Store 图标解析限制在 `/usr/share/APPLaunch` 根内，拒绝路径穿越、符号链接与超大文件。

## 7 日志纪律

- 日志记录时间、动作、结果与错误摘要；不记录密码、cookie、会话令牌、CSRF 令牌、请求体、终端输入或终端输出。
- 错误消息经控制字符清洗并限制长度。`wisputer doctor` 只显示配置摘要、路径与状态，不显示密钥材料。
- 部署脚本不读取或传递密码；系统包管理器在其交互式终端提示中完成认证。

## 8 资源限制

- systemd 单元设置 `GOMEMLIMIT=24MiB`、`GOGC=50`、`MemoryHigh=32M`、`MemoryMax=48M`、`Nice=5`、`TasksMax=64`、`LimitNOFILE=4096`。
- HTTP 服务器设置 `ReadHeaderTimeout=10s` 与 `IdleTimeout=120s`。普通请求体上限默认 64 KiB。
- 命令执行设置超时；日志、错误行与终端并发均有上限。Web 终端活动会刷新会话空闲期限；会话过期或服务停止时终止 PTY 进程组。

## 9 已知边界

- 浏览器访问没有密码层；它依赖监听地址、`lan_only` 来源白名单、TLS 证书与服务账户隔离。不要把面板暴露到公网。需要公网访问时使用 Tailscale 或前置认证反向代理。
- 明文 HTTP 下 cookie 不带 `Secure`，仅适合受信局域网。
- Web 终端权限与服务运行用户相同（UID 1000）。能访问面板的来源可以获得该用户的 shell 权限。
- 进程快照包含命令行参数，服务或 Store 目录包含单元名与包名；这些信息只通过受限来源的 Web 会话或本地受保护 socket 提供，不写入日志。
- 系统服务控制、软件包安装、Store 写操作与系统更新在应用内不可用；这是 `gh0st-app` 规则的预期结果。
- `wisputer.service` 因后台 Web 面板的用途在开机时启动；`gh0st-app-check` 对此提示一条 warning。

发现安全问题时，通过私有渠道联系维护者，不要在公开 issue 中附带访问凭据或设备配置。
