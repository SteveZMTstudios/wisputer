# wisputer

wisputer 是 M5Stack **Cardputer Zero** 的 Web 与终端管理面板。一个静态 Go 二进制同时提供浏览器界面与 TUI，后台由 `wisputer.service`（systemd）运行。

## English overview

wisputer is a web and terminal admin panel for the M5Stack Cardputer Zero. It provides a browser UI (Tabler, HTMX, xterm.js) and a terminal UI (Bubble Tea) from one static binary. It follows the `gh0st-app` rules: no password prompts, no `sudo`, `pkexec` or `doas`, no root helper, no privileged patch, and no system file writes. The service runs as UID 1000 and keeps writable state under the user's home directory.

1. Build with `scripts/build.ps1` on Windows or `bash scripts/build.sh` on Linux or WSL. The output is `dist/wisputer_<version>_arm64.deb`.
2. Deploy with `scripts/deploy.ps1`; the device package manager asks for system authorization in its own interactive prompt. Or copy the `.deb` to the device and run the installer from a terminal.
3. Open `https://<magicdns-name>` in a browser. There is no login page or password prompt. Access is limited by the listen address, `lan_only` CIDRs, and the service account.
4. Open **Wisputer** on the device, or run `ssh cardputer.lan` and then `wisputer tui`.

界面语言：中文、English。语言选择保存在 `~/.local/state/wisputer/ui.json`（`0600`）。

## 功能

| 模块 | 能力 |
|---|---|
| 后台服务 | `wisputer.service` 以 UID 1000 运行，日志写入用户 journal。默认监听 `0.0.0.0:443` 并使用 Tailscale 受信证书；配置文件位于 `~/.config/wisputer/config.json`，状态目录为 `~/.local/state/wisputer`。 |
| 仪表盘 | 读取 `/proc`、`/sys` 与网络接口，显示系统、CPU、内存、磁盘、温度、电池与网络状态。页面每 5 秒局部刷新。 |
| 进程 / 任务管理器 | Web 与 TUI 读取 `/proc`，显示 PID、用户、CPU%、内存%、RSS、状态、线程、负载与命令行。支持排序、过滤、详情和信号菜单（TERM、KILL、HUP、INT、STOP、CONT）。只允许向运行用户自己的进程发送信号；PID 1 与 wisputer 守护进程被拒绝。 |
| 应用 | 扫描 `/usr/share/APPLaunch/applications`（以及 Gh0st OS 自带应用目录），只读显示运行状态。Gh0st OS 上提供用户级配置：置顶、主屏文件夹、后台运行、Network、Camera、Microphone、Input methods、Direct keyboard，写入 `~/.config/gh0st` 与 `~/.config/cardputerzero` 并通知 Gh0st shell 重新加载。 |
| M5 Store | 只读解析 Store 的 `catalog`、`about`、`icons`、`state` 文件，显示目录、已安装版本与可更新项。安装、卸载和更新由设备上的 M5 Store 与系统认证完成。 |
| 软件包与更新 | 只读显示已安装的 `.deb` 软件包与 Gh0st 更新引擎状态。安装、移除和系统更新由设备上的软件管理应用与系统认证完成。 |
| 日志 | 读取用户 journal（`gh0st.service` 或 `APPLaunch.service`）和可选系统 journal。输出清洗控制字符并限制长度。TUI 支持上下滚动与左右滚动（`←`/`→` 或 `z`/`c`，`b` 回到行首，`g` 回到顶部，`7` 右移）。 |
| Web 终端 | xterm.js、WebSocket 与 PTY，以服务运行用户启动登录 shell。需要会话 cookie、同源校验与首帧 CSRF 令牌。并发、超时与读写大小受限；不记录按键或输出。 |
| TUI | Bubble Tea 实现，布局与按键参照 M5Stack Peers 的交互约定。主菜单包含仪表盘、进程、应用、M5 Store（只读）、软件包与更新（只读）、日志与关于。动作条按键 4 返回、5–7 执行动作、8 打开菜单；`f`/`x` 或方向键移动，`Enter` 打开，`/` 过滤，`?` 帮助，`l` 切换语言。 |
| 设置与关于 | Web 面板状态与开关、监听地址、来源限制、TLS 证书信息、语言偏好、TUI 信息与兼容边界。 |

## 明确边界

wisputer 不请求、不保存、不转发设备密码，也不使用 `sudo`、`pkexec`、`doas`、`gh0st-helper`、root 模式或任何系统补丁。以下功能需要系统权限，已从应用内移除，由设备上的 Gh0st OS 应用与系统认证完成：

- 应用隔离、Root 权限与 Network tools 授权。
- M5 Store 安装、卸载、更新与目录刷新。
- `.deb` 上传、安装、移除与 Gh0st 系统更新执行。
- systemd 系统/用户服务启停与开机启用控制。
- 其它用户进程的信号操作。

## 构建与部署

前置条件：

- Go 1.26 或更高版本。
- 打包 `.deb` 需要 Linux 或 WSL，并安装 `dpkg-deb`。
- 部署需要到设备的 SSH 访问；安装步骤由设备上的系统交互认证完成。

Windows：

```powershell
.\scripts\build.ps1 -Version 0.2.0
.\scripts\deploy.ps1 -Version 0.2.0
```

Linux 或 WSL：

```bash
bash scripts/build.sh 0.2.0
```

`scripts/deploy.ps1` 通过 `scp` 上传 `.deb`，再通过交互式 SSH 终端调用设备包管理器；脚本不读取或传递密码。脚本不修改 apt 源、apt preferences、Tailscale 配置、`/etc/gh0st/*` 或其它软件包。

安装后的访问方式：

- Web：默认 `https://<MagicDNS 名称>`；未连接 Tailscale 时可在 `~/.config/wisputer/config.json` 中改用 HTTP 8080。
- TUI：在设备上打开 **Wisputer**，或运行 `ssh cardputer.lan` 后执行 `wisputer tui`。
- 系统认证：由设备上的 Gh0st OS 界面、M5 Store 或系统终端处理。

更多说明见 [INSTALL.md](INSTALL.md) 与 [SECURITY.md](SECURITY.md)。

## 配置

配置文件为 `~/.config/wisputer/config.json`，属主为设备用户。文件不存在时使用内置默认值，目录与文件由服务创建。修改后运行 `systemctl --user restart wisputer` 或在设备终端重启服务。

```json
{
  "listen": "0.0.0.0:443",
  "lan_only": true,
  "allowed_cidrs": ["127.0.0.0/8", "::1/128", "10.0.0.0/8", "172.16.0.0/12",
                    "192.168.0.0/16", "169.254.0.0/16", "100.64.0.0/10",
                    "fc00::/7", "fe80::/10"],
  "tls": {
    "enabled": true,
    "tailscale": true,
    "tailscale_min_validity_hours": 720
  },
  "session": { "idle_minutes": 30, "absolute_hours": 12 },
  "limits": { "max_terminal_sessions": 4, "max_body_kb": 64 },
  "logging": { "level": "info" }
}
```

| 字段 | 默认值 | 说明 |
|---|---|---|
| `listen` | `0.0.0.0:443` | 浏览器监听地址。绑定 443 使用 systemd 的 `CAP_NET_BIND_SERVICE`。 |
| `lan_only` | `true` | 仅允许 `allowed_cidrs` 中的来源访问。其它来源返回 403。 |
| `allowed_cidrs` | 回环、私网、链路本地、Tailscale `100.64.0.0/10`、`fc00::/7`、`fe80::/10` | 允许的来源 CIDR 或单个 IP。 |
| `tls.enabled` | `true` | 启用 TLS。 |
| `tls.cert` / `tls.key` | `~/.local/state/wisputer/tls/tls.crt` / `tls.key` | 证书与私钥路径；省略时使用默认位置。 |
| `tls.tailscale` | `true` | 通过 `tailscale cert` 获取设备 MagicDNS 名称的受信证书。 |
| `tls.tailscale_min_validity_hours` | `720` | 启动或续期时检查的剩余有效期阈值。 |
| `session.idle_minutes` / `absolute_hours` | `30` / `12` | 浏览器会话空闲与绝对时长。 |
| `limits.max_terminal_sessions` | `4` | Web 终端并发上限。 |
| `limits.max_body_kb` | `64` | 普通请求体上限。 |
| `logging.level` | `info` | `debug`、`info`、`warn` 或 `error`。 |

### 命令行

```
wisputer serve [--config FILE]
wisputer tui [--socket PATH] [--lang zh|en] [--compact]
wisputer web [status|on|off] [--socket PATH]
wisputer gen-cert [--host a,b] [--cert FILE] [--key FILE]
wisputer cert [--tailscale] [--domain NAME] [--cert FILE] [--key FILE] [--force] [--quiet]
wisputer doctor [--config FILE]
wisputer version
```

`wisputer web off` 停止浏览器监听并保留守护进程与本地 socket；`wisputer web on` 重新开启；`wisputer web status` 输出状态。开关状态保存在 `~/.local/state/wisputer/web.json`（`0600`）。

## 测试

```sh
go vet ./...
go test ./... -count=1
```

Linux 或 WSL 上运行竞态检测：

```sh
go test -race ./internal/... -count=1
```

测试覆盖配置、TLS 与 Tailscale 证书逻辑、会话与 CSRF、进程快照、语言偏好、无密码页面渲染、只读边界、用户配置写入、TUI 导航与日志方向键，以及 systemd 打包检查。仓库通过 `gh0st-app` 技能检查器检查：源码 0 error / 0 warning，`.deb` 0 error（1 条有意保留的“开机运行”提示，因为后台 Web 面板是该应用的用途）。

## 目录结构

```
main.go                  CLI：serve、tui、web、gen-cert、cert、doctor、version
DEBIAN/control           Debian 打包元数据模板
internal/config/         配置、TLS 热加载、Tailscale 证书、自签证书
internal/runner/         固定 argv 的外部命令执行器
internal/gh0st/          Gh0st OS 路径、桌面条目、用户配置、只读状态解析
internal/system/         仪表盘与进程采集
internal/auth/           匿名浏览器会话与 CSRF
internal/i18n/           中文与 English 翻译
internal/server/         HTTP 页面、JSON API、本地 socket、PTY 终端
internal/tui/            Bubble Tea 终端界面
web/templates/           Go html/template 页面
web/static/              本地 vendored 前端资源与图标
packaging/               systemd 单元、desktop 文件、图标、deb 脚本
scripts/                 build.ps1、build.sh、deploy.ps1、uninstall.sh
```

## 卸载与回滚

```sh
sudo apt-get purge wisputer
```

或运行 `sudo sh scripts/uninstall.sh`。卸载删除 wisputer 自身文件与旧版 `/etc/wisputer`、`/var/lib/wisputer` 残留。用户目录中的 `~/.config/gh0st`、`~/.config/cardputerzero`、`~/.local/state/gh0st`、`~/.config/wisputer`、`~/.local/state/wisputer` 保留；需要清除时手动删除。重新安装旧版本 `.deb` 可回滚。

## 第三方组件与来源

第三方组件版本与许可证见 [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md)。前端资源位于 `web/static/vendor/`，Go 依赖位于 `vendor/`，构建不需要外网。

TUI 的布局与按键约定参照 M5Stack Peers 的公开交互行为，用 Go 与 Bubble Tea 独立实现。`ZeroDesk` 两个项目（`richardhxwang/ZeroDesk`、`r-morato/zerodesk`）未在本项目中复制、引用或借鉴。
