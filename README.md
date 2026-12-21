# wisputer

Self-hosted **web + terminal admin panel** for **Gh0st OS** on the M5Stack Cardputer Zero.
One static Go binary provides a browser panel (Tabler + HTMX + xterm.js) and a
Peers-style terminal UI, so after installation the device can be managed entirely
from the browser or the built-in terminal app without touching the small screen.

> **English quick start**: `scripts/build.ps1` (or `bash scripts/build.sh`), then
> `scripts/deploy.ps1`; open `http://cardputer.lan:8080` and sign in with the
> device password. The TUI is available as the **Wisputer** app on the device
> or via `ssh cardputer.lan` + `wisputer tui`. See [INSTALL.md](INSTALL.md) for
> details. UI languages: 中文 / English.

项目名 **wisputer**（全部小写；界面上显示 `Wisputer`）。它替代在 414 MB 内存的
Cardputer Zero 上到处点小屏幕的需要：Web 面板与终端 TUI 共用同一套 daemon 服务层。

- **Web**：Go `html/template` + 现成组件库 **Tabler 1.8.5**（Bootstrap 5 管理模板，MIT）
  + **HTMX 2.0.11** + **xterm.js 6.0.0**，全部本地内嵌（无 CDN、无 Node 运行时）。
- **TUI**：Bubble Tea，布局/按键/16 色徽标参照 M5Stack **Peers** 的交互约定；
  通过本机 Unix socket 访问 daemon，只读/写都走同一 JSON API。
- **单二进制**：`GOOS=linux GOARCH=arm64 CGO_ENABLED=0`，约 12 MB；systemd 服务，
  默认 `User=steve`（非 root），`GOMEMLIMIT=24MiB`、`MemoryHigh=32M`、`MemoryMax=48M`。

## 功能

| 模块 | 能力 |
|---|---|
| 认证 | 设备用户（默认 `steve`）密码登录：`unix_chkpwd` 校验；可选的**独立管理员密码**（Web 设置页或 `wisputer passwd` 设置，仅存 Argon2id 哈希）；会话持久化、CSRF、Origin 校验、登录限速（3 次免费，5 s 起指数退避至 300 s）；默认仅允许私网/Tailscale/回环来源 (`lan_only`)，可选 HTTPS |
| 仪表盘 | 主机/系统/Gh0st 版本、内核、运行时间、CPU（总/分核/负载）、内存/交换、磁盘、温度、电池、网络接口/网关/RX-TX、关键服务状态；5 s HTMX 局部刷新 |
| 应用 | 扫描 `/usr/share/gh0st/applications` 与 `/usr/share/APPLaunch/applications`；图标 PNG/符号/首字母；运行状态来自 Gh0st cgroup；置顶/取消置顶、主屏文件夹、后台运行、Network/Camera/Microphone/Input methods/Direct keyboard 写入 `settings.json`/`config.json`/`pinned` 并 SIGHUP 重载 shell；Isolation / Network tools / Root access 经 `gh0st-helper`（需设备密码/grace） |
| M5 Store | 解析 gh0st-store 的 `catalog/about/icons/state` 与进度；本地图标切片；搜索/分类/已安装/可更新；刷新目录、安装、卸载、全部更新、镜像 `auto/github/china`；动作经 `gh0st-helper store-*` |
| 软件包与更新 | 已安装软件包（`dpkg/status`）、受保护包标记（内核/gh0st/关键系统包）；**仅 Web** 上传 `.deb`：魔数检查、`dpkg-deb -f` 校验控制字段/架构、拒绝 `Essential/Protected` 与受保护包、apt 预演（`--no-remove`，发现任何 `Remv`/受保护变更即拒绝）、SHA-256 二次确认后 `sudo apt-get install`；非保护包移除（预演确认无连带移除）；系统更新只经 Gh0st 更新引擎 helper（check/install/stop，不做通用 `apt upgrade`/autoremove），不修改 apt 源或 preferences |
| 日志 | Gh0st 用户 journal（`journalctl --user -u gh0st.service`）与可选的系统 journal（需把 `steve` 加入 `systemd-journal` 组）；纯文本渲染，行数/单元白名单 |
| Web 终端 | xterm.js 多标签 + WebSocket + PTY（设备用户登录 shell，权限等同 SSH）；首帧 CSRF、Origin 校验、并发上限（默认 4）、空闲超时；不记录按键/输出 |
| TUI | 设备上作为 Wisputer 应用（`Terminal=true`、`X-Gh0st-Sandbox=false`）在 gh0st-term 打开，或 SSH 中运行 `wisputer tui`；53×14/45×10/80×24 自适应；底部动作条 4=返回、5/6/7=动作、8=菜单，`F/X` 或方向键移动、Enter 打开、`/` 过滤、`?` 帮助、`q` 返回/退出；输入态隐藏动作条、数字按字符输入；`L` 切换中文/English |
| 设置 | 会话列表/吊销其他会话、独立管理员密码设置/清除（需设备密码，修改后吊销其他会话）、只读运行信息 |

## 构建、部署与首次使用

前置：Go 1.26+；打包 `.deb` 需要 Linux 或 WSL（含 `dpkg-deb`）；部署需要能免密
`ssh`/`scp` 到设备（示例主机名 `cardputer.lan`）。

```powershell
# Windows：交叉编译并（通过 WSL）打包 .deb
.\scripts\build.ps1 -Version 0.1.0

# 上传 + sudo dpkg -i + 校验服务/登录页；密码仅交互式输入并经 stdin 交给 sudo
.\scripts\deploy.ps1 -Version 0.1.0
```

```bash
# Linux / WSL
bash scripts/build.sh 0.1.0      # -> bin/wisputer-linux-arm64 + dist/wisputer_0.1.0_arm64.deb
```

安装完成后：

- Web：`http://cardputer.lan:8080`（或设备 IP `http://192.168.1.148:8080`），用设备用户
  `steve` 的**设备密码**登录。
- TUI：在设备应用列表打开 **Wisputer**，或 `ssh cardputer.lan` 后运行 `wisputer tui`。
- 可选独立管理员密码：登录 Web 后在 **设置** 页设置（会校验设备密码、只保存 Argon2id
  哈希到 `/var/lib/wisputer/admin.json`，并吊销其他会话）；也可在设备上运行
  `sudo wisputer passwd`。设备密码仍然用于所有特权操作。
- 详细步骤（HTTPS、root 模式、journal 组、手动安装、卸载/回滚）见 [INSTALL.md](INSTALL.md)。

## 配置

`/etc/wisputer/config.json`（`root:steve`，`0640`；缺失字段用默认值；修改后
`sudo systemctl restart wisputer`）：

```json
{
  "listen": "0.0.0.0:8080",
  "lan_only": true,
  "allowed_cidrs": ["127.0.0.0/8", "::1/128", "10.0.0.0/8", "172.16.0.0/12",
                    "192.168.0.0/16", "169.254.0.0/16", "100.64.0.0/10",
                    "fc00::/7", "fe80::/10"],
  "tls": { "enabled": false, "cert": "", "key": "" },
  "auth": { "device_user": "steve", "allow_device_password": true,
            "admin_password_hash": "" },
  "session": { "idle_minutes": 30, "absolute_hours": 12 },
  "limits": { "max_upload_mb": 256, "max_terminal_sessions": 4,
              "login_failures": 3, "login_backoff_seconds": 5,
              "login_backoff_max_seconds": 300, "max_body_kb": 64 },
  "logging": { "level": "info" }
}
```

- `lan_only=true` 仅放行回环、RFC1918/ULA/链路本地与 Tailscale CGNAT
  （`100.64.0.0/10`）来源，其它来源返回 403。`listen` 默认 `0.0.0.0:8080`。
- 包安装时自动写入默认配置（若不存在）；`packaging/config.json` 是示例模板。
- 命令：`wisputer serve --config FILE`、`wisputer tui [--socket PATH] [--lang zh|en] [--compact]`、
  `wisputer passwd [--stdin] [--clear]`、`wisputer gen-cert --host a,b`、`wisputer doctor`、`wisputer version`。

### HTTPS（可选）

```sh
sudo wisputer gen-cert --host cardputer.lan,192.168.1.148
```

按输出提示在 `/etc/wisputer/config.json` 中开启 `tls.enabled` 并填 `cert`/`key`
（或使用自己的证书），`sudo systemctl restart wisputer`。TLS 下会话 cookie 自动加
`Secure`，并发送 HSTS；自签证书首次访问需在浏览器信任/继续。指纹可用
`wisputer gen-cert` 输出或 Web 设置页查看。

### 以 root 运行（可选）

默认以 `steve` 运行。只有需要直接读取系统 journal 等场景才考虑 root；使用 systemd drop-in：

```sh
sudo mkdir -p /etc/systemd/system/wisputer.service.d
sudo tee /etc/systemd/system/wisputer.service.d/root.conf >/dev/null <<'EOF'
[Service]
User=root
Group=root
EOF
sudo systemctl daemon-reload && sudo systemctl restart wisputer
```

root 模式下 wisputer **不会绕过认证**：调用 `gh0st-helper` 时直接执行但传入
`PKEXEC_UID=<设备用户 uid>`，helper 仍校验设备密码/grace；本地 socket 仍归属
`steve`（TUI 以 `steve` 连接），写用户文件后自动 chown 回设备用户。`wisputer doctor`
会显示 `root mode: true`。安全权衡见 [SECURITY.md](SECURITY.md)。

## 安全要点（摘要）

- 密码不硬编码、不进日志/argv/URL/仓库；只经 stdin 交给 `unix_chkpwd` / `pkexec` /
  `sudo`，内存中密码用完清零。部署脚本交互式隐藏输入，只经 stdin 传给远端 `sudo -S`。
- 会话 token 256-bit，服务端只存哈希；cookie `HttpOnly; SameSite=Strict`（HTTPS 加
  `Secure`）；空闲 30 分钟 / 绝对 12 小时；所有写请求需会话绑定 `X-CSRF-Token`，
  并校验 `Origin` / `Sec-Fetch-Site`；CSP、`X-Frame-Options: DENY`、`nosniff`、
  `Referrer-Policy: no-referrer`。
- 特权操作：helper（`pkexec /usr/libexec/gh0st-helper …`，密码 stdin）与 apt
  （`sudo -k -S -v -p ""` → `sudo -n apt-get …` → `sudo -K`）。`gh0st-helper` 自身有
  3 次免费 + 5 s 起指数退避锁定；Web/TUI 共用 grace。
- `.deb` 安装拒绝受保护包与任何会移除其他包的预演；不做通用 `apt upgrade`/autoremove。
- 本地 TUI socket：`/run/user/1000/wisputer/ctl.sock`（目录 0700、socket 0600），
  `SO_PEERCRED` uid 校验；不挂进沙箱可见路径。
- 详见 [SECURITY.md](SECURITY.md)。

## 已知限制

- **应用运行/停止/聚焦**依赖后续可选的 `gh0st-shell` 控制 socket 补丁（计划中的 M6，
  尚未实现/未合并上游）。当前版本无该 socket 时应用启停按钮置灰/只读运行状态，TUI 按
  5 会提示需要补丁；其余功能（状态、隔离、设置、Store、软件包、日志、终端）不受影响。
- `.deb` 上传只在 Web 提供；TUI 会提示使用浏览器。没有文件管理、屏幕镜像/KVM、音乐/相机窗口。
- 不修改 apt 源/preferences、Tailscale、go-musicfox；不停止/卸载设备上已有的 ZeroDesk
  安装（除非用户明确在 Web/设备上操作）。
- 系统日志需要把 `steve` 加入 `systemd-journal` 组（`sudo usermod -aG systemd-journal steve`，
  重新登录后生效），或选择 root 模式。

## 测试与质量

```sh
go vet ./...
go test ./... -count=1
# Linux/WSL:
go test -race ./internal/... -count=1
```

测试覆盖：配置/哈希/自签证书/CIDR、会话/限流、desktop/应用键转义/dotted JSON 保留未知键/
pins/cgroup/root 名单、store catalog/about/icons/state/progress 解析、dpkg/apt 预演/保护策略/
deb 控制字段、Debian 版本比较、更新状态/日志/helper 退出码映射、Unix socket 权限与 peer 校验、
HTTP 登录/限流/CSRF/Origin/CSP/语言切换、应用动作/特权 reauth 流、Store/更新/软件包作业、
上传安装策略、管理员密码与会话吊销、TUI 布局/按键/过滤/密码掩码/菜单/确认/中英文渲染。
另外在 WSL(Linux) 上用真实 `serve` + 真实 PTY 中的 `tui` 做过端到端冒烟（连接、过滤、
详情、帮助、菜单、中英文切换、退出）。

## 目录结构

```
main.go                  CLI: serve / tui / passwd / gen-cert / doctor / version
internal/config/         配置、Argon2id、自签证书、CIDR
internal/runner/         固定 argv 的外部命令执行器（stdin/timeout/空环境）
internal/gh0st/          Gh0st OS 集成：desktop/app、settings/config/pins、helper、sudo/apt、
                         dpkg、store、update、logs、cgroup、root 名单
internal/system/         仪表盘采集（/proc、/sys、systemd、网络）
internal/auth/           文件会话存储、CSRF、登录限流
internal/i18n/           zh/en 翻译器与 Accept-Language
internal/server/         HTTP 路由/页面/JSON API/本地上游 socket/作业/上传/PTY 终端
internal/tui/            Bubble Tea TUI（模型、视图、主题/动作条、遮罩层）
web/templates/           Go html/template 页面（Tabler/HTMX）
web/static/              app.css/app.js、本地 vendor 前端库与 Tabler 图标
packaging/               systemd unit、desktop 文件、图标、deb 模板与构建脚本
scripts/                 build.ps1 / build.sh / deploy.ps1 / uninstall.sh
```

## 第三方组件与来源纪律

- 第三方组件与许可证见 [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md)。前端资源固定
  版本内嵌在 `web/static/vendor/`，Go 依赖全部 `vendor/`，构建不需要外网。
- **ZeroDesk 排除**：`richardhxwang/ZeroDesk` 与 `r-morato/zerodesk` 的代码未被复制、
  引用或借鉴，仅作为调研排除记录（见 `PLAN.md`）。`RELATED-PROJECTS.md` 是早期调研记录，
  结论已被 `PLAN.md` v5 取代。
- TUI 交互/布局/16 色约定参照 M5Stack Peers（`InstantComet/cz-peers`）的公开行为，
  用 Go/Bubble Tea 独立实现，未复制其 Python 代码。

## 卸载 / 回滚

```sh
sudo apt-get purge wisputer        # 或 sudo sh scripts/uninstall.sh
```

只删除 wisputer 自身：`/usr/bin/wisputer`、systemd unit、desktop 条目/图标、
`/etc/wisputer`、`/var/lib/wisputer`。**保留** `~/.config/gh0st`、`~/.config/cardputerzero`、
`~/.local/state/gh0st`、`/etc/gh0st/*`、Store 状态、apt 源与其它包（包括 ZeroDesk）。
回滚：重新安装上一版本 `.deb` 即可（配置与状态保留）。
