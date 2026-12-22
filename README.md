# wisputer

wisputer 是 M5Stack **Cardputer Zero** 的 Web 与终端管理面板。一个静态 Go 二进制同时提供浏览器界面与 TUI，所有业务由后台的 `wisputer.service`（systemd）执行。

## English overview

wisputer is a single-binary web and terminal admin panel for the M5Stack Cardputer Zero. The `wisputer.service` systemd unit runs it in the background. On Gh0st OS, the default configuration listens on port 443 with a trusted HTTPS certificate issued by Tailscale for the device's MagicDNS name. The stock Cardputer Zero system (APPLaunch) is supported as well: Gh0st-specific controls stay hidden, and the installer starts the service on port 8080 over HTTP when Tailscale is not connected.

1. Run `scripts/build.ps1` on Windows or `bash scripts/build.sh` on Linux or WSL. The command writes `dist/wisputer_<version>_arm64.deb`.
2. Run `scripts/deploy.ps1`, or copy the `.deb` to the device and run `sudo dpkg -i`. The installer enables and starts `wisputer.service` in the background.
3. Open `https://<magicdns-name>` in a browser and sign in with the device user password. Use `wisputer doctor --config /etc/wisputer/config.json` to check the platform, listen address, and certificate paths.
4. Open the **Wisputer** app on the device, or run `ssh cardputer.lan` and then `wisputer tui`.

界面语言：中文、English。

## 功能

| 模块 | 能力 |
|---|---|
| 后台服务 | `wisputer.service` 由 systemd 管理，随系统启动，日志写入 journal。默认监听端口 443 并使用 HTTPS；端口可在 `/etc/wisputer/config.json` 中修改。 |
| Web 面板开关 | Web **设置** 页显示浏览器监听状态，并提供关闭与重试按钮。TUI 的 **关于** 页显示状态，按 `7`（或菜单中的“Web 面板开关”）切换。开关状态保存在 `/var/lib/wisputer/web.json`（`0600`）。关闭后浏览器监听停止，本地 socket 与 TUI 继续运行；使用 TUI 或 `wisputer web on` 重新开启。 |
| HTTPS 与证书 | `tls.tailscale=true` 时，启动过程调用 `tailscale cert`，为设备的 Tailscale MagicDNS 名称获取公开受信证书。`wisputer-cert-refresh.timer` 每日检查证书剩余有效期，并在不足 30 天时续期。守护进程在下次 TLS 握手时读取新证书，不需要重启。也可以关闭 `tls.tailscale` 并使用自有证书或 `wisputer gen-cert` 生成的自签证书。 |
| 认证 | 设备用户密码由 `unix_chkpwd` 校验。独立管理员密码可在 Web **设置** 页或 `wisputer passwd` 中配置，只保存 Argon2id 哈希。会话持久化，写请求要求会话绑定的 CSRF 令牌，并校验 `Origin` 与 `Sec-Fetch-Site`。登录失败按 IP 与全局退避。`lan_only=true` 时仅允许回环、私网、链路本地与 Tailscale 来源。 |
| 仪表盘 | 系统、内核、Gh0st 版本、运行时间、CPU、内存与交换、磁盘、温度、电池、网络接口与网关、服务状态。页面每 5 秒局部刷新。在 Stock Cardputer Zero 系统上显示 APPLaunch 平台信息。 |
| 进程 / 任务管理器 | Web 与 TUI 读取 `/proc`：PID、用户、CPU%、内存%、RSS、状态、线程、负载与完整命令行，支持按 CPU、内存、PID、名称、用户或状态排序、过滤与查看进程详情。设备用户自己的进程直接发送信号；其它用户的进程（以及 root 模式下的全部信号）经设备密码与 `sudo` 校验后发送 TERM、KILL、HUP、INT、STOP 或 CONT，操作后清除 sudo 时间戳。PID 1 与 wisputer 守护进程拒绝操作。 |
| 系统服务 | Web 与 TUI 通过 `systemctl list-units` 与 `list-unit-files` 列出 system 与 user 范围的 service、socket 与 timer，显示运行状态、子状态与开机启用状态。支持启动、停止、重启、重载、启用开机与禁用开机。用户服务以设备用户直接执行；系统服务经设备密码与 `sudo` 校验，操作后清除 sudo 时间戳。 |
| 应用 | 扫描 `/usr/share/gh0st/applications` 与 `/usr/share/APPLaunch/applications`。Gh0st OS 上显示来自 cgroup 的运行状态，并提供置顶、主屏文件夹、后台运行、Network、Camera、Microphone、Input methods、Direct keyboard、Isolation、Network tools 与 Root access 设置。隔离与权限修改经 `gh0st-helper` 执行，需要设备密码。Stock Cardputer Zero 系统只显示应用列表、图标、启动命令与详情。 |
| M5 Store | Gh0st OS 上解析 `gh0st-store` 引擎的 `catalog`、`about`、`icons`、`state` 与进度文件，提供搜索、分类、已安装、可更新、刷新、安装、卸载、全部更新与镜像选择。已安装应用在 Store 详情页提供应用设置：Isolation、Network、Camera、Microphone、Input methods、Direct keyboard、Network tools、Root access、后台运行、置顶与主屏文件夹。Stock Cardputer Zero 系统显示使用设备 App Store 的提示。 |
| 软件包与更新 | 列出已安装 `.deb` 包并标记受保护包。Web 页面上传 `.deb` 后校验控制字段、架构、Essential 与 Protected 属性，执行 `apt-get -s --no-remove` 预演，并在确认 SHA-256 与设备密码后经 `sudo apt-get` 安装。移除操作需要预演只移除目标包。Gh0st 系统更新经更新引擎 helper 执行；不执行通用 `apt upgrade`，不修改 apt 源或 preferences。 |
| 日志 | 用户日志读取 `gh0st.service`（Gh0st OS）或 `APPLaunch.service`（Stock Cardputer Zero 系统）。系统日志需要把设备用户加入 `systemd-journal` 组，或选择 root 模式。输出经控制字符清洗与长度限制。Web 每 4 秒刷新；TUI 支持上下滚动与左右滚动（`←`/`→` 或 `h`/`l`，`0` 回到行首，`7` 右移），长行在 53 列屏幕上可以完整查看。 |
| Web 终端 | xterm.js、WebSocket 与 PTY，以设备用户运行登录 shell。首帧要求 CSRF 令牌与同源请求。并发数量、空闲超时与读写大小受限。不记录按键或输出。 |
| TUI | Bubble Tea 实现，布局、按键与 16 色索引参照 M5Stack Peers 的交互约定。设备上从 **Wisputer** 应用启动，或在 SSH 中运行 `wisputer tui`。通过 `/run/user/1000/wisputer/ctl.sock` 访问守护进程。主菜单包含仪表盘、进程、系统服务、应用、M5 Store、软件包与更新、日志、关于。动作条按键 4 返回、5–7 执行动作、8 打开菜单；`F`/`X` 或方向键移动，`Enter` 打开，`/` 过滤，`?` 帮助，`L` 切换中文与 English。语言选择保存在 `/var/lib/wisputer/ui.json`，下次启动自动沿用；`--lang` 固定本次语言。进程页支持排序、过滤、详情与信号菜单；服务页支持范围切换、过滤、详情与启停操作菜单。输入或过滤状态下动作条隐藏，数字作为字符输入。 |
| 设置 | 会话列表、吊销其他会话、独立管理员密码设置与清除、监听地址、TLS 状态与证书指纹、Web 面板开关状态、平台信息与 shell ctl 状态。 |

## 构建与部署

前置条件：

- Go 1.26 或更高版本。
- 打包 `.deb` 需要 Linux 或 WSL，并安装 `dpkg-deb`。
- 部署需要免密 SSH 密钥登录设备。部署脚本交互输入设备密码，只通过 stdin 传给远端 `sudo`。

Windows：

```powershell
.\scripts\build.ps1 -Version 0.1.3
.\scripts\deploy.ps1 -Version 0.1.3
```

Linux 或 WSL：

```bash
bash scripts/build.sh 0.1.3
```

`scripts/deploy.ps1` 上传 `.deb`，执行 `sudo dpkg -i`，启用并启动 `wisputer.service`，随后检查服务状态、`wisputer doctor` 与登录页。脚本不修改 apt 源、apt preferences、Tailscale 配置、`/etc/gh0st/*`、用户设置或其它软件包。

安装后的访问方式：

- Web：安装程序在 Tailscale 已连接时写入 HTTPS 配置，地址为 `https://<MagicDNS 名称>`。MagicDNS 名称为 `cardputer.tail02c4c8.ts.net` 时，地址为 `https://cardputer.tail02c4c8.ts.net`。设备未连接 Tailscale 时，安装程序写入 HTTP 配置，端口为 8080。
- TUI：在设备上打开 **Wisputer**，或运行 `ssh cardputer.lan` 后执行 `wisputer tui`。
- 管理员密码：在 Web **设置** 页配置，或在设备上运行 `sudo wisputer passwd`。设备密码继续用于所有特权操作。

部署、证书、Stock Cardputer Zero 系统、root 模式、卸载与故障排查见 [INSTALL.md](INSTALL.md)。

## 配置

配置文件为 `/etc/wisputer/config.json`，权限 `0640`，属主 `root:steve`。缺失字段使用默认值。修改后运行 `sudo systemctl restart wisputer`。

```json
{
  "listen": "0.0.0.0:443",
  "lan_only": true,
  "allowed_cidrs": ["127.0.0.0/8", "::1/128", "10.0.0.0/8", "172.16.0.0/12",
                    "192.168.0.0/16", "169.254.0.0/16", "100.64.0.0/10",
                    "fc00::/7", "fe80::/10"],
  "tls": {
    "enabled": true,
    "cert": "/var/lib/wisputer/tls/tls.crt",
    "key": "/var/lib/wisputer/tls/tls.key",
    "tailscale": true,
    "tailscale_min_validity_hours": 720
  },
  "auth": {
    "device_user": "steve",
    "allow_device_password": true,
    "admin_password_hash": ""
  },
  "session": { "idle_minutes": 30, "absolute_hours": 12 },
  "limits": {
    "max_upload_mb": 256,
    "max_terminal_sessions": 4,
    "login_failures": 3,
    "login_backoff_seconds": 5,
    "login_backoff_max_seconds": 300,
    "max_body_kb": 64
  },
  "logging": { "level": "info" }
}
```

| 字段 | 默认值 | 说明 |
|---|---|---|
| `listen` | `0.0.0.0:443` | 监听地址。使用 443 时需要 `CAP_NET_BIND_SERVICE`；systemd 单元通过 `AmbientCapabilities` 授予，`postinst` 也对二进制执行 `setcap`。 |
| `lan_only` | `true` | 仅允许 `allowed_cidrs` 中的来源访问。其它来源返回 403。 |
| `allowed_cidrs` | 回环、私网、链路本地、Tailscale `100.64.0.0/10`、`fc00::/7`、`fe80::/10` | 允许的来源 CIDR 或单个 IP。 |
| `tls.enabled` | `true` | 启用 TLS。 |
| `tls.cert` / `tls.key` | `/var/lib/wisputer/tls/tls.crt` / `tls.key` | 证书与私钥路径。目录属主为设备用户。 |
| `tls.tailscale` | `true` | 启动时调用 `tailscale cert` 获取或续期设备 MagicDNS 名称的受信证书。 |
| `tls.tailscale_min_validity_hours` | `720` | 证书剩余有效期低于该值时续期。 |
| `auth.device_user` | `steve` | 设备用户名。`postinst` 在 Stock Cardputer Zero 系统上把它设置为 UID 1000 对应的账户。 |
| `auth.admin_password_hash` | 空 | 管理员密码哈希。Web 修改会写入 `/var/lib/wisputer/admin.json`。 |
| `session.idle_minutes` / `absolute_hours` | `30` / `12` | 空闲与绝对会话时长。 |
| `limits.*` | 见示例 | 上传大小、终端并发、登录退避、请求体大小。 |

### 命令行

```
wisputer serve [--config FILE]
wisputer tui [--socket PATH] [--lang zh|en] [--compact]
wisputer passwd [--stdin] [--clear]
wisputer cert [--tailscale] [--domain NAME] [--cert FILE] [--key FILE] [--force] [--quiet]
wisputer web [status|on|off] [--socket PATH]
wisputer gen-cert [--host a,b] [--cert FILE] [--key FILE]
wisputer doctor [--config FILE]
wisputer version
```

`wisputer cert --tailscale` 获取或续期证书并写入 `tls.cert` 与 `tls.key`，保留属主与权限。`wisputer gen-cert` 生成自签证书。`wisputer doctor` 输出平台、配置、TLS 路径、设备用户与依赖文件检查结果。

`wisputer web off` 停止浏览器监听但保留守护进程与本地 socket；`wisputer web on` 重新启动监听；`wisputer web status` 输出开关、运行状态与监听地址。守护进程运行时命令通过本地 socket 执行；守护进程未运行时命令写入 `/var/lib/wisputer/web.json`，在下次启动生效。状态文件权限 `0600`，属主为设备用户。

### 平台检测

`wisputer` 在以下任一条件成立时使用 Gh0st OS 模式：

- `/usr/share/gh0st/applications` 存在。
- `/usr/libexec/gh0st-helper` 存在。

其它 Cardputer Zero 系统使用 Stock 模式：应用来自 `/usr/share/APPLaunch/applications`，日志单元为 `APPLaunch.service`，隔离、权限、Root 权限、后台运行与 Gh0st 更新入口隐藏，API 拒绝相应操作。

## 测试

```sh
go vet ./...
go test ./... -count=1
```

Linux 与 WSL 上运行竞态检测：

```sh
go test -race ./internal/... -count=1
```

测试覆盖配置、证书续期判断、TLS 证书热加载、Tailscale 状态解析、会话与限流、CSRF 与跨站登录拒绝、桌面文件解析、点分 JSON 写入、pins、cgroup 状态、root 名单、Store 解析、dpkg 与 apt 预演、保护策略、Debian 版本比较、系统更新、日志、helper 退出码、进程快照与信号、systemd 单元解析与服务操作、语言偏好持久化、Unix socket 权限与对端校验、Web 页面、特权二次认证流程、`.deb` 上传安装、管理员密码与会话吊销、Stock 模式降级、Store 详情设置面板，以及 TUI 布局、按键、过滤、密码掩码、日志左右滚动、任务管理器、服务控制器、商店设置菜单与中英文渲染。WSL 下另有真实 `serve` 与 PTY 中 `tui` 的端到端冒烟测试。

## 目录结构

```
main.go                  CLI：serve、tui、passwd、cert、gen-cert、doctor、version
internal/config/         配置、密码哈希、自签证书、TLS 热加载、Tailscale 证书
internal/runner/         固定 argv 的外部命令执行器
internal/gh0st/          Gh0st OS 集成与 Stock 平台检测
internal/system/         仪表盘、进程与 systemd 单元采集
internal/auth/           会话、CSRF、登录限流
internal/i18n/           中文与 English 翻译
internal/server/         HTTP 页面、JSON API、本地 socket、作业、上传、PTY 终端
internal/tui/            Bubble Tea 终端界面
web/templates/           Go html/template 页面
web/static/              本地 vendor 前端资源与图标
packaging/               systemd 单元、定时器、desktop 文件、图标、deb 模板
scripts/                 build.ps1、build.sh、deploy.ps1、uninstall.sh
```

## 卸载与回滚

```sh
sudo apt-get purge wisputer
```

或运行 `sudo sh scripts/uninstall.sh`。

卸载删除 wisputer 自身的二进制、systemd 单元与定时器、启动器条目、`/etc/wisputer` 与 `/var/lib/wisputer`。用户目录中的 `~/.config/gh0st`、`~/.config/cardputerzero`、`~/.local/state/gh0st`，`/etc/gh0st/*`，Store 状态、apt 配置与其它软件包保持原样。重新安装旧版本 `.deb` 即可回滚。

## 第三方组件与来源

第三方组件版本与许可证见 [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md)。前端资源位于 `web/static/vendor/`，Go 依赖位于 `vendor/`，构建过程不需要外网。

ZeroDesk 两个项目（`richardhxwang/ZeroDesk`、`r-morato/zerodesk`）未在本项目中复制、引用或借鉴。`RELATED-PROJECTS.md` 是早期调研记录，最终结论以 `PLAN.md` 为准。TUI 的布局与按键约定参照 M5Stack Peers 的公开交互行为，用 Go 与 Bubble Tea 独立实现。
