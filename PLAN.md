# wisputer 实施计划 v5（Go 后端 + Terminal UI（参照 Peers）+ 现成 Web 组件库）

> 项目名：**wisputer**（`wisputer` 二进制、`wisputer.service`、`/etc/wisputer/config.json`）。
> 状态（v0.1.1）：本文是实施计划与调研记录，部分默认值已按部署需求调整：默认监听
> `0.0.0.0:443` 并使用 HTTPS（`tls.tailscale=true` 时经 `tailscale cert` 获取受信证书），
> 支持 Gh0st OS 与 Stock Cardputer Zero 系统（APPLaunch），Store 详情页提供已安装应用的
> Gh0st 设置菜单。运行与部署细节以 `README.md`、`INSTALL.md`、`SECURITY.md` 为准。
> M6 `gh0st-shell` 控制 socket 补丁的代码不在本仓库中；没有该补丁时应用启停界面显示只读状态。
>
> 版本说明（把之前几次误判一并了结）：
> - v1 独立 Go 实现 → v2 改推 ZeroDesk 上游补丁（依据“最后提交 3 周前、378 commits”误判为活跃）
>   → v3 核查生命周期/域名/设备实测后回到独立实现 → v4 误把 “TUI” 当成 templUI，
>   并记录了 ZeroDesk 的“可收割小模块”。
> - **v5（本版）**：
>   1. 命名确定为 **wisputer**。
>   2. **TUI = Terminal UI**（不是 templUI）；设备端终端界面直接参照 M5Stack **Peers**
>      （`InstantComet/cz-peers`，Tailscale 管理器）的交互与视觉约定。
>   3. **Web 前端不自行设计**：采用成熟现成管理模板 **Tabler**（MIT，Bootstrap 5）+
>      HTMX，服务端 Go `html/template` 渲染；不自写视觉/组件/配色。
>   4. **ZeroDesk 两个项目彻底排除**：不引用、不复制、不“收割”其任何代码，只在调研附录
>      记录排除结论；此前 v4 的“MIT 收割清单”删除。本计划的模块/模式只来自 Gh0st OS
>      上游源码、Go 标准库/成熟第三方库（MIT/BSD 等）和 Peers 的交互参考。

---

## 0. 决策摘要

| 项 | 决定 |
|---|---|
| 项目名 | **wisputer** |
| 语言/形态 | Go 单静态二进制（linux/arm64，`CGO_ENABLED=0`），systemd 系统服务，`User=steve`，非 root |
| 设备端界面 | **TUI**（Terminal UI）：在 Gh0st Terminal（`gh0st-term`）或 SSH 中运行，参照 Peers 的布局/配色/按键/底部动作条；Go 实现用 **Bubble Tea + Lip Gloss + Bubbles**（charmbracelet，MIT，成熟） |
| 浏览器界面 | **Tabler**（MIT，42k★，Bootstrap 5 管理模板，预编译 CSS/JS vendor 内嵌）+ **HTMX**（MIT，局部刷新/SSE）+ **xterm.js**（仅终端页）；Go `html/template` 服务端渲染；**不自行设计** |
| 共享逻辑 | 所有业务在 daemon 的 service 层；Web 走 HTTP/JSON+HTMX，TUI 走本地 Unix socket 的 JSON API（同一套端点），不重复实现 |
| 特权模型 | 非 root 主进程；`unix_chkpwd` 校验 `steve` 密码；Gh0st 操作走 `pkexec /usr/libexec/gh0st-helper`；deb/apt 走 `sudo -k -S -v → sudo -n apt-get → sudo -K`；不存密码、不进日志 |
| 默认监听 | `0.0.0.0:8080`，`lan_only=true`（仅私网+Tailscale 来源），可选 HTTPS（自签或自带证书） |
| 应用运行/停止 | 依赖 gh0st-shell 控制 socket 补丁（M6，需你批准）；未安装补丁时只读运行状态并禁用启停按钮 |
| 代码来源纪律 | ZeroDesk 两项目 **0 引用**；只使用 Go 标准库、Bubble Tea/Lip Gloss/Bubbles、Tabler、HTMX、xterm.js、creack/pty、coder/websocket、x/crypto 等成熟库（保留许可证）；不复制任何来历不明的代码 |

---

## 1. 被排除的来源（ZeroDesk）

- `richardhxwang/ZeroDesk`（`zerodesk-cp0`，ZDCP）与 `r-morato/zerodesk`（`zerodesk`，ZDSK）：
  按你的判断与复核，视为 **0 人工/AI 生成代码**，质量不可接受；**不复制、不引用、不作为
  架构范例**。此前 v4 列出的“可收割模块”全部撤销，本计划不再依赖它们。
- 客观状态仅作排除记录（2026-12-22）：两仓库均 2026-11-17 创建，richardhxwang 的提交集中在
  11-17～11-29 后停更约 23 天、Store 停在 0.4.2-1；r-morato 提交只在 11-17/18 两天、停更约
  34 天；`zerodesk.cc` 注册于 2026-11-29、到期 2027-11-29（1 年期）；设备上 `zerodesk-cp0`
  服务进程虽 active，但 `zerodesk-cp0-screen` 在 `app-zerodesk-cp0` cgroup 中被暂停
  （`T`，额外约 20.7 MB），`/run/zerodesk-cp0` 不存在，配对/启动路径在 Gh0st 上不可用。
- 本计划其余“事实”只取自：Gh0st OS 上游源码（`therezor/CardPuterZeroOS` dev 分支）、设备
  只读观测、各成熟库官方文档、以及 Peers 的公开源码 `app/app.py` / `.desktop` / README / tools
  （仅作 TUI 交互与布局约定参照，不复制代码；详见 §4.1 与附录 A）。

---

## 2. 目标与非目标

**目标（对应最初 8 项需求）**

1. Web 认证登录（`steve` 设备密码或可选独立管理员密码）、session、CSRF、限速；默认
   `0.0.0.0:8080` 可配，可选 HTTPS；本地 TUI 免登录（仅本机用户可达），特权动作仍需设备密码。
2. 仪表盘：系统信息、CPU/内存/存储/温度/电池、网络、服务状态、日志查看（Web + TUI）。
3. 应用管理：扫描两个 `.desktop` 目录；运行/暂停状态；pin/文件夹/后台运行；运行/停止/聚焦
   （依赖 §7 的 shell ctl 补丁；无补丁时只读状态）。
4. 应用隔离控制：Isolation on/off、Network、Camera、Microphone、Direct keyboard、Input methods、
   Network tools（可选 Root access），复用 `gh0st-helper` 与 `settings.json`/`config.json`/pinned。
5. `.deb` 上传安装/卸载（Web 上传；apt 处理依赖；预演；受保护包拒绝；已安装/可升级包
   列表；系统更新只经 Gh0st 更新引擎）。
6. M5 Store：浏览/搜索/安装/卸载/升级/刷新（复用 gh0st-store 引擎与本地 catalog）。
7. Web SSH：xterm.js（本地 vendor/embed）+ WebSocket + PTY，多会话、窗口尺寸、复制粘贴、认证。
8. 少设备交互：单命令部署、systemd 开机自启、离线可用的 UI 资源、日志与卸载/回滚方式；
   设备端 TUI 作为 `.desktop` Terminal 应用出现，可完全不用浏览器。

**非目标**：不改写/替代 Gh0st shell 或设备桌面；不做屏幕镜像/KVM；不做音乐/相机/硬件窗口；
不管理 Tailscale/go-musicfox；不修改 apt 源/preferences；不执行通用 `apt upgrade`/`autoremove`；
不提供无密码任意 root API；不自行设计 Web 视觉样式。

---

## 3. 架构与技术选型

### 3.1 组件图

```
                ┌────────────────────────── 浏览器 ──────────────────────────┐
                │  Tabler (vendored CSS/JS) + HTMX + 本地 xterm.js           │
                └───────────────────────────┬────────────────────────────────┘
                                            │ HTTP 0.0.0.0:8080（可选 HTTPS；LAN/Tailscale 白名单）
┌───────────────────────────────────────────▼────────────────────────────────┐
│ wisputer daemon（单静态二进制；systemd；User=steve；非 root）                │
│  ├─ HTTP 层：Tabler 页面(html/template) / HTMX 局部片段 / SSE / WS 终端      │
│  ├─ 本地层：Unix socket /run/user/1000/wisputer/ctl.sock（0600，peer uid 校验）│
│  ├─ 安全：session + CSRF + Origin + 限速 + CSP；本地 socket 免登录            │
│  ├─ service 层（Web 与 TUI 共用）：system / apps / isolation / store /        │
│  │        packages / updates / logs / terminal / reauth                     │
│  └─ 受控外部进程（固定 argv、无 shell、密码只走 stdin）：                     │
│       pkexec /usr/libexec/gh0st-helper <verb> …                             │
│       sudo -k -S -v → sudo -n apt-get … → sudo -K                           │
│       /usr/sbin/unix_chkpwd steve nonull                                    │
│       journalctl / systemctl / dpkg-deb -f（只读白名单）                     │
└───────────────▲─────────────────────────────────────────────────────────────┘
                │ Unix socket JSON（同一 service 层）
┌───────────────┴─────────────────────────────────────────────────────────────┐
│ wisputer tui（同一二进制 `wisputer tui`；Bubble Tea）                        │
│  在 gh0st-term（Terminal=true 应用条目）或 SSH 终端运行；参照 Peers 的布局/   │
│  配色/底部动作条/按键                                                        │
└─────────────────────────────────────────────────────────────────────────────┘
```

### 3.2 后端：为什么 Go + 依赖清单

- 单静态二进制（约 8–15 MB）、无运行时；`debug.SetMemoryLimit` + `GOGC=50` + systemd
  `GOMEMLIMIT=24MiB`、`MemoryHigh=32M`、`MemoryMax=48M`、`Nice=5`，目标 idle RSS ≤15 MB。
- 依赖（全部 vendor，离线构建；保留许可证）：
  - 标准库：`net/http`（Go 1.22+ 路由）、`html/template`、`embed`、`crypto/tls`、`encoding/json`、
    `syscall`/`os/exec`。
  - **TUI**：`github.com/charmbracelet/bubbletea`（MIT，46k★）、`lipgloss`、`bubbles`（列表/输入/
    spinner/分页等；按需）。纯 Go，无 cgo；成熟、测试完善。
  - **终端**：`github.com/creack/pty`（MIT）、`github.com/coder/websocket`（ISC/ Apache? 以
    仓库许可证为准，vendor 保留 LICENSE）。
  - **密码哈希**：`golang.org/x/crypto/argon2`（BSD）。
  - **syscall**：`golang.org/x/sys/unix`（BSD）。
  - 前端资源：`@tabler/core` + `@tabler/icons`（MIT）、`htmx.org`（MIT/BSD 双许可）、
    `@xterm/xterm` + `@xterm/addon-fit` + `@xterm/addon-web-links`（MIT）；通过本机
    npmmirror/npm 下载固定版本后拷入 `web/vendor/`，不依赖运行时 CDN。
- 构建：`scripts/build.ps1` / `Makefile`：拉取固定版本前端包 → 拷贝/校验（记录 sha256）→
  `go mod vendor` → `go build -mod=vendor -trimpath -ldflags="-s -w -X main.version=…"` →
  `GOOS=linux GOARCH=arm64 CGO_ENABLED=0`。无需 Node 参与 Go 编译；设备不运行 Node。
- **代码质量纪律**（针对 AI slop 的反面要求）：
  - 小接口、深模块：`platform`（路径/文件/cgroup/settings/pins）、`auth`、`privileged`（helper/
    sudo/unix_chkpwd 执行器）、`store`、`packages`、`updates`、`logs`、`launcher`、`tui`、`web`；
    每个模块有清晰接口注释，handler 不做业务策略。
  - 禁止包级可变单例/全局状态；依赖用显式构造注入（`NewServer(deps)`）；测试替换执行器/
    时钟/文件系统根，不靠 `hasattr` 或全局开关。
  - 所有外部命令固定 argv、无 shell；执行器统一超时/退出码/输出截断/密码 stdin 清零。
  - 解析器（catalog/about/icons/state/dpkg status/desktop/apt 输出）纯函数 + fuzz/表驱动测试。
  - 错误包装带上下文，不吞错；无死代码、无 TODO 占位、无“以后再说”的半成品；每个里程碑
    经 `go vet`、`go test -race`（Linux/WSL）和人工评审再提交。
  - 文件读写原子化、flock、权限显式；不跟随符号链接。

### 3.3 进程与权限模型

- **主进程 `User=steve`**：直接读写 `steve` 拥有的配置与 0644 状态文件；不加入额外特权组。
- systemd unit 草案 `/etc/systemd/system/wisputer.service`：

```ini
[Unit]
Description=wisputer admin panel for Gh0st OS
After=network-online.target user@1000.service
Wants=network-online.target
Documentation=file:///usr/share/doc/wisputer/README.md

[Service]
Type=simple
User=steve
Group=steve
Environment=XDG_RUNTIME_DIR=/run/user/1000
Environment=DBUS_SESSION_BUS_ADDRESS=unix:path=/run/user/1000/bus
Environment=GOMEMLIMIT=24MiB
Environment=GOGC=50
ExecStart=/usr/bin/wisputer serve --config /etc/wisputer/config.json
Restart=on-failure
RestartSec=2
MemoryHigh=32M
MemoryMax=48M
Nice=5
TasksMax=64
LimitNOFILE=4096
KillMode=process    # apt 子进程进行中时主进程重启不连带杀 dpkg
# 不能加 NoNewPrivileges / ProtectSystem：子进程 pkexec/sudo 需要提权并写 /etc、/usr
[Install]
WantedBy=multi-user.target
```

- 特权路径：

| 操作 | 执行路径 | 校验者 | 密码处理 |
|---|---|---|---|
| 设备密码登录 | `unix_chkpwd steve nonull`（stdin=`pw+\0`，空环境，3 s 超时） | PAM/shadow | 仅当前请求 `[]byte`，用完清零 |
| 可选管理员密码 | Argon2id 哈希（time=3, mem=32MB, threads=2 级别，按设备实测调） | 本进程常量时间 | 仅 `/etc/wisputer/config.json`（0640 root:steve）中哈希 |
| Isolation / Network tools / Root access | `pkexec /usr/libexec/gh0st-helper isolation\|nettools\|root …` | gh0st-helper：3 次免费后 5 s 起指数退避至 300 s；成功后对 daemon ppid 建 300 s grace | 仅请求内存，经 stdin 传入 helper；grace 期内空 stdin 直接通过 |
| Store refresh/install/remove/upgrade | 同上 helper `store-*` | gh0st-helper | 同上（refresh 免密） |
| 系统更新 check/install/stop | 同上 helper `update-*` | gh0st-helper | 同上（check/stop 免密） |
| 任意 `.deb` 安装/移除 | `sudo -k -S -v -p ""` → `sudo -n env DEBIAN_FRONTEND=noninteractive apt-get …` → `sudo -K` | sudo（PAM） | 仅请求内存，每次清 sudo 时间戳 |
| 日志 | `journalctl --user …`；系统 journal 仅在允许把 `steve` 加入 `systemd-journal` 组时 | 文件权限 | — |
| Web/TUI 终端 | `creack/pty` 启动 `$SHELL -l`（steve） | 已登录会话 / 本地 socket | — |

- **helper 关键约束**（已核对 dev 源码）：`auth::check_inner` 在 `euid==0` 且无 `PKEXEC_UID` 时
  直接放行，因此 daemon 绝不以 root 直调 helper；polkit `50-gh0st.rules` 对 `sudo`/`netdev`
  组直接放行 `org.gh0st.helper`（`/usr/libexec/gh0st-helper`），pkexec 设置 `PKEXEC_UID=1000`
  且 helper 的 `ppid` 是长期运行的 daemon，grace 在 Web/TUI 间共享。
- **M1 首测**：从 systemd system service（无 logind session）调用 pkexec 是否放行；若拒绝，
  回退 `sudo -S -v` 缓存票据 → `sudo -n env PKEXEC_UID=1000 /usr/libexec/gh0st-helper …`
  同时把同一密码经 stdin 给 helper 自校验 → `sudo -K`（保留 helper 校验，仅失去 grace）。
  绝不采用 uid 0 免检路径。
- **文件写入**：复刻 Gh0st `config::write_atomic`（同目录随机 temp + fsync + rename，保留权限，
  拒绝跟随符号链接）；改 `settings.json`/`config.json` 前对 `~/.config/cardputerzero/config.json.lock`
  flock；读-改-写保留未知键/数组，点分键↔嵌套对象转换与 Gh0st 一致。
- **日志纪律**：只记时间/动作/verb/stem/结果/耗时；绝不记密码、cookie、CSRF token、请求体、
  终端内容；错误回显去控制字符并限长；密码不进 argv/env/URL。

### 3.4 与 Gh0st 子系统的集成点

| 子系统 | 读 | 写/动作 | 生效 |
|---|---|---|---|
| 应用列表 | `/usr/share/gh0st/applications` + `/usr/share/APPLaunch/applications` 的 `.desktop`（Name/Exec/Icon/Comment/TryExec/Terminal/Hidden/NoDisplay/Type/X-Gh0st-*） | — | 刷新/轮询 |
| 运行状态 | cgroup `…/user@1000.service/app.slice/gh0st.service/app-<stem>/{cgroup.procs,cgroup.freeze,memory.current}`、`/proc/<pid>` | open/stop（M6 ctl）；否则只读 | shell 状态机 |
| 非特权 app 设置 | `~/.config/gh0st/settings.json`（0600）、`~/.config/cardputerzero/config.json`、`~/.local/state/gh0st/pinned` | `gh0st.app.<escaped>.<network\|camera\|mic\|input\|keyboard>`；`<escaped>.background/.folder`；pin 行 | 下次启动 + `SIGHUP` gh0st shell |
| 隔离/权限（特权） | `/etc/gh0st/unsandboxed`、`/etc/gh0st/nettools`、`/etc/gh0st/root-{blocked,always}`（root-only 校验后读） | helper `isolation`/`nettools`/`root` | helper 原子写；下次启动生效 |
| Store | `/var/lib/gh0st/store/{catalog,about,icons,icon-cache,state}`、`/run/gh0st-store/progress`、`/var/lib/dpkg/status`、`/var/lib/dpkg/info/*.list` | helper `store-refresh`（免密）、`store-install/remove/upgrade`（密码/grace） | helper 写 `/run/gh0st-store/job` 并启 `gh0st-store.service` |
| 系统更新 | `/var/lib/gh0st/update/state`、`/run/gh0st-update/progress`、`/etc/apt/preferences.d`（只读展示） | helper `update-check/install/stop` | 系统 unit 异步 |
| 软件包 | `/var/lib/dpkg/status`、apt lists 只读解析 | 上传 `.deb` 校验/预演 → sudo apt 安装；移除仅非保护包 | apt 事务 |
| 日志 | `journalctl --user -u gh0st.service`（已验证可用）；系统 journal 可选 | — | — |
| Shell 重载 | `systemctl --user show -p MainPID gh0st.service`，校验 `/proc/<pid>/cmdline` | `kill -HUP` | shell 重读 config/pins + rescan |

不直接调用 `gh0st store job` / `gh0st update …` / `apt upgrade`；不写 apt 源/preferences。

**关键路径/格式（核对自 dev 源码与设备）**：
- `<escaped>` = desktop 文件名（含 `.desktop`）中每个非字母数字字节替换为 `_`，如
  `zero-weather.desktop` → `zero_weather_desktop`。
- Store `catalog`：`gh0st-store 1`、date/expires、about/icons hash、`app` 14 个 tab 字段
  （package, version, size, sha256, category, flags, title, summary, author, licence, url,
  cn-url, share, desktop）；`icons` = `gh0st-icons 1` + 索引 + 空行 + PNG 拼接；`state` key=value；
  `/run/gh0st-store/progress` 为更新引擎格式。
- `gh0st-helper` 退出码 0/1/2/10（需要密码）/11（错误）/12（锁定，stderr 含秒数）/13；
  3 次免费、失败等待 5 s 起翻倍到 300 s；成功 grace 300 s。
- 当前设备：Gh0st `0.7.1+20261217222713.01c680d`（dev `01c680d`，clone 的 dev `c0c6802`
  只多 Kali rootfs 改动）；helper 支持 `root`/`root-run`/`store-refresh [--mirror …]`；
  `/dev/fb_lcd -> fb1`；`/var/lib/gh0st/store/catalog` 441 个 app；`/etc/apt/sources.list.d`
  指向 `stevezmt.top` + 国内 Debian 镜像 + tailscale 源；`/etc/apt/preferences.d` 含 Gh0st
  pin；`/etc/sudoers.d/zzzz-gh0st` 强制 `%sudo PASSWD: ALL`。

---

## 4. 客户端一：TUI（Terminal UI，参照 Peers）

### 4.1 参照对象：Peers 源码核对（`InstantComet/cz-peers`，MIT）

> 以下全部读自只读克隆的源码 `app/app.py`（2,160 行 Python）、`app/cz-peers.desktop`、README、
> `tools/{drive,screenshot}.py`，不是看截图猜的。**只参照交互/布局/配色约定**，不复制其代码；
> wisputer TUI 用 Go + Bubble Tea 重新实现（其中 `Terminal`/主循环对应 Bubble Tea 的 alt-screen/
> raw mode/WindowSizeMsg，`Row`/`chip_bar` 等由我们自己用 Lip Gloss / 手写行渲染实现）。

1. **终端与主循环（`Terminal`、`App.draw/run`，`app.py:841-943, 2334-2430`）**
   - 进入：`tty.setraw` + `\x1b[?1049h`（alt screen）`\x1b[?25l`（隐藏光标）`\x1b[?7l`
     （禁止自动换行）`\x1b[2J`；离开恢复属性与光标/换行/主屏。
   - 输入：`os.read(fd, 256)` 按字节流解析（`parse_keys`，2,160 行中段）；若 chunk 以 ESC
     结尾再等 50 ms 读后续，区分方向键序列与单独 Esc；UTF-8 字符按首字节长度切分；回车/换行
     → ENTER，0x7f/0x08 → BS，Tab，Ctrl-C，其余可打印字符原样。
   - 输出：每行用绝对定位 `\x1b[<y>;1H` + 整行 SGR 重绘；**整帧字符串与上一帧相同则完全不写**
     （省 launcher 重绘）；**永不写最后一行的最后一列**（部分终端会滚屏）；在 Gh0st 下每帧把
     光标放回 `1;1`（Magnify 跟随光标）；`SIGWINCH` 置 fresh 并唤醒重画；主循环 `select`
     监听 stdin + wake pipe，超时 1 s（用于 flash 消息过期/刷新），另有后台线程每 4 s 拉数据
     并 `wake()`。
   - 视图是栈（`App.stack`：push/pop），每视图实现 `render(w,h)`/`key(k)`/`chips()`/`typing()`；
     顶层 `draw()` 取当前视图行，若 `typing()` 为假且 Gh0st 则在最后一行覆盖渲染 `chip_bar`；
     flash 消息在 Gh0st 下**覆盖第 0 行**（反色：黑字+彩色底，默认 3 s），普通终端下在最后一行。
   - **wisputer 对应**：直接用 Bubble Tea 的 alt-screen/raw/WindowSizeMsg/渲染差分；用自定义
     `View` 接口保持与上述相同的“行模型 + 底部 chip 条 + flash 顶行”语义；不复制 Python 代码。

2. **窗口尺寸（`GH0ST_FIT_MAX=(53,14)`、`GH0ST_PANEL=(320,144)`、`size()`，`app.py:54-58, 863-885`）**
   - `grid()` = `os.get_terminal_size()`，失败回退 **45×10**。
   - 判定 `TERM_PROGRAM == 'gh0st-term'`；若网格大于 53×14（Magnify 模式默认 80×24），通过
     `TIOCGWINSZ` 的像素尺寸 `xpixel/ypixel` 除以行列得到 cell 像素（取不到时按 6×12），
     按 `min(w, 320//cw)`、`min(h, 144//ch)` 布局在左上可见区域（Terminus 12 即 **53×12**），
     最小 `max(w,20), max(h,6)`。Fit 模式直接按终端网格（≤53×14）。
   - **wisputer 对应**：Go 里用 `unix.IoctlGetWinsize` 读取 `Row/Col/Xpixel/Ypixel`（Bubble Tea
     `WindowSizeMsg` 不含像素），同样的上限与最小尺寸；非 gh0st-term 时用真实宽高（最多 120 列）。

3. **配色与字符（`S`/`sgr`/`PALETTE_INDEX`/`clip`/`wrap`，`app.py:60-173`）**
   - 只发 **ANSI 16 色索引**（SGR 30–37/90–97 前景，40–47/100–107 背景），因为 launcher 终端
     只有 16 色且会错压 24-bit 真彩；映射：白→15，灰/暗→8，蓝→12，绿→10，黄→11，红→1，
     黑→0，选中底色→4（实际约 `#203A58`），栏底色→0（黑）。**选中行上的灰字改用 7**（8 在
     蓝底上不可读）。文字加粗只用 `1`。
   - 符号：在线/离线 `●`/`○`，光标 `▸`（gh0st-term 用 `►`），无字形环境 `CZ_TS_ASCII=1` 时回退
     `*`/`-`/`>`；行字符串按显示宽度截断（East Asian 宽字符算 2 格，组合字符 0），截断末尾加
     `~`；换行按宽度折行。
   - **wisputer 对应**：复用这套 16 色索引映射与符号/回退规则；Go 用 `uniseg` 或 `go-runewidth`
     计算宽度；在 Lip Gloss 中显式使用 ANSI 16 色（不用 AdaptiveColor/真彩）。

4. **版式（`header`/`footer`/`Row`/`chip_bar`，`app.py:947-996`）**
   - 顶行（栏底 0）：`' '+title` 白粗 + 右侧 MUTED 右对齐信息（如版本/IP/状态）。
   - 列表行模板（`ListView`，`app.py:1808-1876`）：`►`(选中) / 空格；`●/○`(绿/暗)；名称列
     （宽度按总宽算：`name_w = max(8, w - 3 - 15 - 1 - link_w - 1)`，`link_w=10`(w<60) 或 16）；
     IP 15 列；最后一列右对齐（`direct` 绿、`EXIT` 黄、`relay…` 黄、离线暗）。选中行整行底色 4。
     详情/帮助为可滚动键值行（`label` 值对）；`ScrollText` 用 `↑/↓` 滚动。
   - 底部 **chip_bar（动作条）**：
     - 键位中心 `SOFTKEY_X=(49,105,161,217,273)` 对应数字键 **4,5,6,7,8**（320 px 面板）；
       `slot 0..4` ↔ 4..8。每个 chip 的 `label` 可用 `|` 给多个长短形式（如 `Connect|Go`、
       `Add key|Add`、`← Back|Back|←`、`≡` / ASCII `=`），取第一个放得下的；
       `room = max(3, 56*width//320 - 1)`；列位置 `round(SOFTKEY_X[slot]*width/320)` 居中。
     - `chips()` 返回 `(slot, label, style, action)`；样式：`main`=蓝、`danger`=红、`off`=暗；
       空槽留白。**当视图 `typing()` 为真（过滤/编辑字段）时不显示动作条**，改由视图自己的
       `footer` 显示键入提示（如 `Enter OK · Del back/delete`）。
     - `App.draw` 在视图栈深度>1 或列表有过滤文本时，自动在 slot 0 补 `← Back`；在根页面
       `4` 被映射为 `z`（退出）。
   - `footer()` 用于非动作条的按键提示（字母快捷键：黄粗 key + 灰 label），例如列表无过滤时
     `C menu  s ssh  y copy  m me  ? help`。

5. **按键语义（`UP_KEYS/DOWN_KEYS/OK_KEYS/BACK_KEYS`、`App.key`、`SOFTKEYS`，`app.py:46-50, 964-969, 2039-2053`）**
   - 上：`UP`、`f/F`、`;`；下：`DOWN`、`x/X`、`.`；确认/右：`ENTER`、`RIGHT`、`c/C`；
     返回：`ESC`、`LEFT`、`z/Z`、`BS`、`q`。
   - `App.key`：Gh0st 下数字键 4–8 先查 softkeys：不在 typing 时 `4` = 返回（栈深>1 发 ESC，
     否则发 z 退出），`5–8` 执行对应 slot 且 `off` 不触发；typing 时数字进入视图当字符。
   - 列表（`ListView.key`，`app.py:1897-1959`）：F/X 移动；PgUp/PgDn ±5；`/` 进入过滤；
     Esc/LEFT/z 清过滤，空时 Esc 退出；`q` 退出；Enter 打开动作菜单；字母快捷键 `s/y/p/i/h/k/m/l/K/e/t/r/?`。
     过滤态（`FilterBar`）：可打印字符追加，BS 删除，Enter 结束编辑保留过滤，Esc/LEFT 或空
     文本 BS 退出并清空；过滤时列表上方显示 ` / text_  N match  Enter done  Del back` 栏。
   - 菜单（`MenuView`，`app.py:1483-1521`）：`►` 选中、整行底色 4，右列是字母快捷键；F/X 选、
     Enter 执行、BACK 返回、直接按字母执行对应项。Gh0st 下底部动作条只剩自动补的 `← Back`
     （slot 0），字母提示在列表行右侧。
   - 确认框（`ConfirmView`，`app.py:1524-1545`）：chips = **slot 1 `No`（键 5）/ slot 3 `Yes`
     main（键 7）**；`y/Y/Enter` 确认，`n/N/Esc/q` 取消。
   - 表单（`SSHPrompt`，`app.py:1595-1703`）：字段 `User`/`Port`，左侧标签 + 值框；
     Gh0st 下非编辑态动作条 `5 User · 6 Port · 7 Connect|Go`；按 5/6 进入该字段编辑
     （字段框用底色 4、末尾 `_` 光标，`typing()=true` → 底部提示 `Enter OK · Del back/delete`）；
     `fresh` 标志使首次按键替换建议值；Del 在未输入时恢复旧值；Enter 提交并退出编辑；
     输入 User 时字母直接进入；校验非空/端口纯数字；下方显示预览 `ssh user@host`。
   - 提示（`NoticeView`/`SetupView`）：整行/多行消息 + `Z back` 或动作条。
   - 帮助（`HelpView`）：两列 `键 | 说明` 的可滚动列表，含版本与免责声明行。
   - **wisputer 对应**：照搬全部按键与数字软键规则；新增的密码输入沿用 SSHPrompt 的编辑态
     模式（`typing()=true`，显示为 `*` 掩码，不显示明文；提交后立即清空缓冲）；确认框同样
     **5=No / 7=Yes**（不是 5/6）。

6. **Peers 的扩展定位**：Peers 通过 Tailscale LocalAPI 的 Unix socket 通信（`_UnixHTTP`/
   `localapi`），二维码用 Sixel/`/dev/fb0` overlay 显示（Gh0st 下走 Sixel）。wisputer TUI
   **不**直接读写 `tailscaled`，也**不**碰 `/dev/fb0`；它只通过 wisputer daemon 的 Unix socket
   取数据（见 §4.2），因此无需 overlay/QR 代码，沙箱与安全边界更简单。

### 4.2 wisputer TUI 设计

- 启动方式：
  - 设备上：包安装 `/usr/share/gh0st/applications/wisputer.desktop`：
    `Type=Application; Name=Wisputer; Comment=...; Exec=/usr/bin/wisputer tui;
    Icon=/usr/share/APPLaunch/share/images/wisputer.png; Terminal=true; X-Gh0st-Sandbox=false`
    （放在 `gh0st` 自家目录使其作为系统自带应用运行、不进沙箱；`Terminal=true` 由 shell 在
    `gh0st-term` 中启动；TUI 需要访问 `~/.config/gh0st` 与 `/run/user/1000/wisputer/ctl.sock`）。
    图标用 Tabler Icons（MIT）中的合适图标渲染成 PNG 或由系统图标生成；若测试发现自家目录
    对非 `gh0st:` 图标处理不佳，退回 `/usr/share/APPLaunch/applications` 并在 README 说明需
    “Isolation off”（Peers 同款办法）——**以设备实测为准，二选一在 M1 定**。
  - SSH：`ssh cardputer.lan` 后运行 `wisputer tui`（或 `wisputer tui --socket …`）。
- 与 daemon 通信：`wisputer tui` 通过 Unix socket `/run/user/1000/wisputer/ctl.sock`（目录 0700、
  socket 0600、owner steve）访问 daemon 的本地 API（与 Web 共用 service 层与 JSON 形状）；
  daemon 校验 `SO_PEERCRED` uid==daemon uid；本地请求免 session/csrf（同用户可达）；特权动作
  由 daemon 走 helper/sudo，grace 共享；TUI 只传本次密码（掩码输入，`[]byte` 清零），不存盘。
  daemon 未运行时显示可操作错误（`wisputer daemon 未运行：sudo systemctl start wisputer`）。
- 布局（Bubble Tea 全屏 alt-screen，窗口变化自适应）：
  - 顶行：`Wisputer` + 状态（主机名/当前页/授权状态如 `已授权 4:32`），右对齐显示 IP/时钟
    或帮助键 `?`。
  - 内容区：可滚动列表/详情键值/表单；选中行用背景色 4 高亮；状态色同 Peers（绿/黄/红/灰）；
    过长文本截断加 `~`，支持自动换行；底部保留动作条一行。
  - 底行动作条（完全按 Peers `chip_bar` 算法）：固定 5 槽对应 `4 5 6 7 8`，槽位中心按
    `SOFTKEY_X=(49,105,161,217,273)` 随宽度缩放；标签支持 `长|短` 多形式取第一个放得下的，
    `room=max(3, 56*width//320 - 1)`；样式 main=蓝 / danger=红 / off=暗；视图栈深度>1 或在
    过滤态自动在 slot 0 补 `← Back`；根页面按 `4` 等同 `q` 退出；**输入态（`typing()=true`）
    隐藏动作条**，改显视图自己的键入提示（`Enter OK · Del back/delete`），此时数字按字符输入。
  - 菜单（8）：列表显示当前页全部动作 + 右侧字母快捷键，`►` 选中、底色 4；F/X、Enter、字母
    直接执行、BACK 返回；确认对话框：问题 + 明确 `5 No / 7 Yes`（slot 1/3，`y/Enter` 是、
    `n/Esc/q` 否）；错误/结果用第 0 行反色 flash（约 3 s，Gh0st 下不占动作条）。
  - 帮助（?）：两列 `键 | 说明` 可滚动列表；`4` 返回。
- 页面（与 Web 的 service 层一一对应）：
  1. **概览**：主机/内核/Gh0st 版本/uptime，CPU/内存/存储/温度/电池，网络 IPv4/接口，关键服务
     （gh0st/session/store/update-timer/ssh/tailscaled）状态；动作：刷新、服务详情、日志。
  2. **应用列表**：名称 + 运行标记（● 运行 / ◐ 暂停 / ○ 停止 / ! 内置/沙箱）+ 来源；`/` 过滤；
     Enter/详情显示：隔离状态、grants、pin/folder/background、helper 限制说明；动作 5=启动/聚焦
     （无 ctl socket 时提示补丁缺失）、6=停止、7=隔离开关（需密码）、8 菜单（grants/网络/相机/
     麦克风/键盘/输入法/网络工具/root 访问、pin、文件夹、后台运行、重载 shell SIGHUP）。
     修改非特权设置直接生效；Isolation/Nettools/Root 弹密码框（掩码）→ helper（grace 内不再问）。
  3. **Store**：分类/搜索/已安装/有更新；Enter 详情（标题/版本/大小/作者/权限 flags/描述）；
     动作：5=安装/更新（确认→密码/grace）、6=卸载、7=全部更新、8 菜单（刷新、镜像 auto/github/
     china、过滤）；作业进行时显示进度行（来自 store state/progress），`locked`/依赖失败等
     显示 helper/引擎消息。
  4. **软件包/更新**：页签或列表切换“已安装/可升级/受保护”；已安装可搜索；动作 5=卸载所选
     （仅非保护，密码确认）、6=检查系统更新、7=安装更新（确认+电量/重启提示）、8 菜单（停止
     更新、查看更新详情、刷新）；`.deb` 上传只在 Web 提供，TUI 提示用浏览器。
  5. **日志**：用户 journal（`gh0st.service`）最近 N 行，`/` 过滤、上下滚动/翻页、Enter 刷新、
     7 切换“系统日志（若已加入 systemd-journal 组）”、8 菜单（换 unit/来源）。
  6. **关于/设置**：版本、监听地址/URL（`http://<ip>:8080`）、HTTPS 状态、TLS 指纹、会话数、
     shell ctl socket 是否存在、helper pkexec 探测结果、退出。
- 终端适配（Go 实现，复刻 Peers 源码的尺寸/颜色/按键规则）：
  - `TERM_PROGRAM == "gh0st-term"` 或 `--compact`：按终端 cols/rows 与 `TIOCGWINSZ` 像素尺寸
    计算 cell（取不到用 6×12）；若网格 > 53×14（Magnify 80×24）则按
    `min(cols, 320//cw)` × `min(rows, 144//ch)`（如 53×12）布局在左上；最小 20×6；45×10 可读。
  - SSH/桌面终端：用真实宽高（最多 120 列），同样只用 ANSI **16 色索引**（白15/灰8/蓝12/
    绿10/黄11/红1/黑0/选中底4/栏底0；选中行上的灰用 7）；不用真彩、不用鼠标。
  - 符号 `●/○`、`▸`（gh0st-term 下 `►`）、无字形回退 ASCII（`*`/`-`/`>`、`=`），宽度按
    East Asian width 计算（`uniseg`）；截断尾部 `~`。
- 性能：TUI 仅在按键/尺寸变化/定时刷新（2 s，仅当前页需要实时数据时）更新；无后台轮询线程；
  切片/过滤结果缓存；空闲 CPU≈0。

---

## 5. 客户端二：Web UI（不自行设计，Tabler + HTMX）

- **不加任何自定义视觉设计**：直接使用 **Tabler**（`@tabler/core`，MIT，预编译 `tabler.min.css`/
  `tabler.min.js`；Bootstrap 5）的现有布局与组件，以及 `@tabler/icons`（MIT，内联 SVG sprite）。
  vendor 到 `web/vendor/tabler/`（附 LICENSE 与版本/sha256），`go:embed`。
- 渲染：Go `html/template` 服务端渲染整页；局部刷新用 **HTMX**（`web/vendor/htmx/`，MIT/BSD）
  `hx-get/post` + 服务端返回局部 HTML；SSE 用于指标/作业进度/日志跟随；仅终端页按需加载
  `xterm.js` + addons（`/ws/terminal`）。无 React/Vue/Svelte 构建链，无 CDN、无外部字体/图片。
- 页面骨架（组合 Tabler 现有示例，不自创）：
  - 布局：Tabler `page` + 左侧 `navbar`（或顶部导航，取决于窄屏；用 Tabler 官方 layout 示例），
    顶栏显示主机名、页面标题、HTTP/HTTPS 状态徽标、登出。
  - 登录页：Tabler 的登录卡片布局（`page-center` + `card` + `form`）——只放密码输入、可选
    “记住我”、错误 `alert`、明文 HTTP 警告；不新增图形设计。
  - 仪表盘：Tabler 卡片组（系统信息、CPU/内存/存储/温度/电池、网络、服务状态），进度条/列表
    用 Tabler 组件；如做时序曲线，使用 Tabler 自带图表组件（ApexCharts，MIT，若 vendor 体积
    可接受；否则仅用数字+进度条，不自绘）。
  - 应用：Tabler 表格（名称/图标/状态徽标/来源/操作），应用详情用 Tabler `card` + 行内开关/
    下拉/按钮；危险操作（Isolation off 等）用 Tabler `modal` 确认；统一密码弹窗复用 Tabler
    `modal` + `form`。
  - Store：Tabler 卡片网格/表格 + 分类筛选 + 搜索 + 分页；详情页用 Tabler `card`/`badge`/
    `list-group`；安装/卸载/升级按钮 + 模态确认；进度用 Tabler 进度条。
  - 软件包/更新：Tabler 表格 + 页签（Bootstrap `nav-tabs`，Tabler 样式）+ 上传表单（拖放用
    Tabler 上传样式）+ 状态徽标；系统更新卡片。
  - 终端：Tabler `card` 包裹的 xterm.js 容器（仅尺寸所需的最小 `app.css`，非视觉自创）+ 会话
    标签页（Tabler `nav-tabs`）；工具栏按钮（新建/关闭/字号）。
  - 日志：Tabler 表格/等宽文本块 + 筛选表单 + 分页；纯文本渲染防 XSS。
  - 设置：Tabler `card` + 会话列表表格 + 管理员密码表单 + Web 配置只读展示。
- 安全：Tabler/HTMX 均本地托管，CSP `default-src 'self'; script-src 'self'; style-src 'self';
  img-src 'self' data:; connect-src 'self'; frame-ancestors 'none'; form-action 'self'`（若
  Tabler 有内联 style 需求，仅允许 `'unsafe-inline'` 用于 style 并记录原因，不放松 script）。
  HTMX 关闭 eval/内联事件；登录/写请求带 CSRF。

---

## 6. 功能设计（后端 service 层）

### 6.1 仪表盘 / 系统

- hostname、`/etc/os-release`、内核、架构、`gh0st --version`（缓存）、uptime、loadavg、
  `/proc/cpuinfo`；CPU 用 `/proc/stat` 差分（1 s 缓存，仅在有客户端时计算）；内存/交换
  `/proc/meminfo`；存储 `statfs("/")`、`/boot/firmware`；温度 `/sys/class/thermal`；电池
  `/sys/class/power_supply`；网络 `net.Interfaces()` + `/proc/net/route` + `/etc/resolv.conf`
  + `/proc/net/wireless` + 每接口 rx/tx 差分；服务状态 `systemctl show`（`gh0st.service` 用户
  单元、`gh0st-store.service`、`gh0st-update-daily.timer`、`ssh.service`、`tailscaled.service`、
  `wisputer.service`、存在的 `zerodesk-cp0.service` 只读）。
- 日志：用户 journal `journalctl --user -u gh0st.service -n N --no-pager -o short-iso`（分页/过滤/
  增量）；系统日志可选（需 `systemd-journal` 组）。固定 argv；输出限行宽/行数；纯文本渲染。

### 6.2 应用管理

- 列表解析/过滤规则与 Gh0st 一致（Hidden/NoDisplay/TryExec/Terminal/Type）；图标：PNG 仅从
  `/usr/share/APPLaunch` 根内解析（拒绝 `..`/符号链接逃逸、普通文件、≤2 MB、`image/png`，
  ETag）；`gh0st:<symbol>` 无可读文件 → 首字母占位（不伪造）。
- 运行状态来自 cgroup（`running/paused/closing/stopped` + memory.current）；无 ctl socket 时
  不推断前台。
- 非特权设置：pin/unpin/排序（`pinned` 行含 `folder:<name>`）、文件夹（`gh0st.app.<escaped>.folder`，
  trim ≤32 字符无控制符/`/`）、后台运行（`gh0st.app.<escaped>.background`，默认取
  `X-Gh0st-Background`）；写后发 `SIGHUP` 给校验过的 gh0st shell 进程。
- 运行/停止/聚焦：M6 ctl socket（§7）。

### 6.3 隔离控制

| UI 开关 | 存储/接口 | 默认 | 需密码 | 备注 |
|---|---|---|---|---|
| Isolation | `/etc/gh0st/unsandboxed`；helper `isolation <stem> on\|off` | on | 是 | 自家/`X-Gh0st-Sandbox=false` 显示“内置”不可改；风险提示 |
| Network | settings.json `gh0st.app.<escaped>.network` | true | 否 | 下次启动生效 |
| Camera | `…camera` | true | 否 | 同上 |
| Microphone | `…mic` | true | 否 | 同上 |
| Direct keyboard | `…keyboard` | false | 否（同 Settings；强警告） | 仅非自家 |
| Input methods | `…input` | false | 否 | 扫描 bridge drop-in；无输入法时禁用并提示 |
| Network tools | `/etc/gh0st/nettools`；helper `nettools <stem> on\|off` | 未授权 | 是 | 仅声明 `nettools` 的 app 显示 |
| Root access（可选） | helper `root <stem> never\|ask\|always` | ask | 是 | 仅 helper 支持时显示（dev 0.7.1 支持） |

读 root-only 名单按 `unsandboxed::load` 语义校验（否则视为空并标注）；`stem` 必须来自扫描
列表且匹配 `[A-Za-z0-9._+-]{1,100}`、不以 `.` 开头；写后失效缓存并返回新状态；标注“下次
启动生效”。

### 6.4 `.deb` / 软件包 / 系统更新

- **只读列表**：解析 `/var/lib/dpkg/status`（streaming）+ 更新/可升级（`/var/lib/gh0st/update/state`
  分组与大小、只读 apt 候选）；标注受保护包。只读展示 apt 源摘要与关键 pin。
- **上传安装**（仅 Web）：`POST /api/packages/upload`（multipart、CSRF、大小上限默认
  256 MB）→ 流式写随机名 0600 到 `/var/lib/wisputer/uploads/` → 校验 `!<arch>\n`、
  `dpkg-deb -f` 字段（固定 argv/空环境/10 s）、包名正则、架构仅 `arm64|all`、拒绝
  `Essential/Protected: yes` 与保护集（`gh0st`、`gh0st-*`、`linux-image-*`、`linux-headers-*`、
  `raspi-firmware`、`apt`、`dpkg`、`sudo`、`systemd`、`libc6`、`openssh-server`、`tailscale`、
  `polkitd`、`whiptail` 等，可扩展核心前缀不可关）→ 预演 `apt-get -s -q -o Debug::NoLocking=true
  install --no-remove <path>`（60 s）：出现任何 `Remv` 或受保护/`gh0st*` 变更即拒绝 → 前端
  展示预演清单+维护者脚本风险警告+二次确认密码 → 校验 sha256 → `sudo -k -S -v` → transient
  systemd unit（`sudo -n systemd-run --unit=wisputer-apt-<id> --collect …`，日志落
  `/var/lib/wisputer/jobs/<id>.log`）运行 `env DEBIAN_FRONTEND=noninteractive apt-get -y
  --no-remove -o Dpkg::Options::=--force-confdef -o Dpkg::Options::=--force-confold
  -o Dpkg::Use-Pty=0 install <path>` → `sudo -K`；成功后删上传（失败保留有限日志后也删）。
  若 systemd-run 不可用则直接 `sudo -n apt-get …`（unit 的 `KillMode=process` 兜底）。
- **移除**：仅非保护、非 essential/required；先 `apt-get -s remove` 确认无连带移除，再
  `apt-get -y --no-remove remove <name>`。
- **系统更新**：读 `/var/lib/gh0st/update/state`；动作 `update-check`（免密）、`update-install`
  （密码/grace，确认+电量/重启提示）、`update-stop`（免密）；不提供单包升级/通用 apt upgrade。

### 6.5 M5 Store

- 解析 `/var/lib/gh0st/store/{catalog,about,icons,icon-cache,state}` + `/run/gh0st-store/progress`；
  mtime/size 缓存；图标从本地 PNG 包切片（校验长度/魔数/PNG）；已安装/更新用 dpkg 已装版本 +
  Debian 版本比较（对照 `gh0st-core::debver` 规则/向量）；搜索/分类/详情/权限 flags。
- 动作经 helper：`store-refresh [--mirror …]`（免密）、`store-install [--mirror …] pkg[=ver]…`、
  `store-remove pkg`、`store-upgrade [--mirror …]`；默认镜像读 `settings.json`
  `gh0st.store.mirror`（可覆盖）；进度轮询 state/progress 与 `/run/gh0st-update/lock`；outcome
  映射可读消息；不直接调 `gh0st store`。

### 6.6 Web SSH / 终端

- `GET /ws/terminal`：升级校验会话 cookie + Origin/Host；连接后首条 JSON（≤2 KB）
  `{type:"open", csrf_token, cols, rows}` 才 `creack/pty.StartWithSize` 启动 `$SHELL -l`（passwd
  取，白名单校验绝对路径，否则 `/bin/bash`）；`Dir=$HOME`；env 白名单 `TERM=xterm-256color
  COLORTERM=truecolor LANG=C.UTF-8 HOME USER LOGNAME SHELL PATH`。
- 客户端文本 JSON `input`/`resize`；服务端二进制帧为 PTY 输出，文本帧 `exit`/`pong`；读取上限、
  ping/pong、空闲超时、单用户并发≤4；关闭/登出/吊销时 SIGHUP+SIGTERM→2 s→SIGKILL 进程组；
  不记录按键/输出。
- 前端 xterm.js（本地 vendor，按需加载）：多 tab、FitAddon resize、选区复制/粘贴、字号；
  UI 明示等同 SSH 权限。

---

## 7. Gh0st shell 控制 socket 补丁（M6，需批准）

- 事实：shell 无外部启动/聚焦/停止 app 的 IPC（link 是匿名 socketpair；portal 只开文件且限
  前台 app；通知只 toast；信号仅 USR1 截图/HUP 重载/TERM 退出；直接 exec 会绕过沙箱并抢面板
  键盘）。因此 Web/TUI 的运行/停止/聚焦必须给 `gh0st-shell` 加控制 socket。
- 方案：`crates/gh0st-shell` 新增 `ctl.rs`（或并入 `run.rs`）：
  - 监听 `$XDG_RUNTIME_DIR/gh0st-shell-ctl.sock`（runtime 目录 0700、socket 0600、umask 077、
    CLOEXEC、退出清理；沙箱 bwrap 不绑定 runtime 目录 → 沙箱 app 不可见；同 uid 非沙箱进程与
    现状同级）；并入 shell 主 poll fd 集合（仅多一个 fd，空闲零唤醒）；每连接一行 JSON（≤1 KB）：
    `{"cmd":"open|stop|home|status","app":"<stem>"}` → `{"ok":true,…}` 或 `{"ok":false,"error":"…"}`；
    stem 正则白名单。
  - `open`：锁屏/息屏/Prompt/关机确认等状态拒绝；查 `self.apps`，置
    `Pending::Open(app.file.clone(), vec![])` → `run_pending` 在按键抬起后走
    `open_over_front`（park 当前前台 → resume 或 `launch()` 完整沙箱/cgroup/link/权限询问）。
  - `stop`：`self.tasks.close(&id, now)`（与切换器 Del/8 一致：解冻→SIGTERM→3 s→SIGKILL→清理）。
  - `status`：只读返回 screen/front/tasks；日志写 journal；可用 `GH0ST_SHELL_CTL=0` 关闭。
  - 估算 200–350 行含测试（`--sim`/测试覆盖 open/stop/status/锁定拒绝）。
- 上游/部署：可向 `therezor/CardPuterZeroOS` 提 issue/PR（不阻塞）；未合并期间构建带补丁的
  arm64 `gh0st` 包部署，保留原包回滚（`/usr/bin/gh0st` 与 `/usr/libexec/gh0st-helper` 硬链接，
  用 `dpkg -i` 正确处理）；OS 更新覆盖补丁后自动降级（socket 缺失 → 只读状态+按钮禁用）。

---

## 8. 认证、会话、CSRF 与特权流

- **Web 登录** `POST /api/auth/login {password, remember?}`：用户名固定 `steve`；先校验设备
  密码（`unix_chkpwd`），若配置了管理员哈希再校验 Argon2id；失败统一 `401`；按 IP+全局限速
  （3 次免费，5 s 起指数退避至 300 s，状态在内存，不影响 helper 锁定）。`unix_chkpwd` 不计入
  helper 失败次数，匿名爆破不会锁死设备 Settings。
- 会话：随机 32 字节 token；服务端只存 SHA-256 + 元数据（创建/最后访问/IP/UA 摘要/方式），
  持久化 `/var/lib/wisputer/sessions.json`（0600 原子写）；cookie
  `wisputer_session=…; HttpOnly; SameSite=Strict; Path=/`（HTTPS 加 `Secure`）；登录轮换；
  空闲 30 min / 绝对 12 h；登出/吊销全部/单会话；管理员密码变更吊销其他会话。
  `GET /api/auth/session` 返回会话绑定 `csrf_token`。
- CSRF/同源：非 GET/HEAD/OPTIONS 的 `/api/*` 需 `X-CSRF-Token` 与会话匹配；校验 Origin/Referer
  与 Host 同源；上传 multipart 同样带 CSRF 头；WebSocket 首帧 CSRF；响应
  `Cache-Control: no-store`（静态资源除外）、`X-Content-Type-Options: nosniff`、
  `Referrer-Policy: no-referrer`、`X-Frame-Options: DENY`、CSP。
- 本地 TUI：Unix socket 路径 0600 + `SO_PEERCRED` uid 校验；无 cookie/csrf；特权动作仍需密码
  （helper grace 与 Web 共享）。
- **特权二次确认**：请求可不带 `password`，后端先空 stdin 调 helper（grace 有效直接成功）；
  返回 10 → `401 {error:"reauth_required"}` → Web 弹 Tabler modal / TUI 弹出掩码输入 → 重发
  带密码 → stdin 给 helper；11 错密码、12 锁定（解析秒数并倒计时）、1/126/127 显示截断的
  stderr；本地退避并提示“会计入 helper 全局尝试计数”。sudo 路径每次 `-k -S -v` → `-n` →
  `-K`，不缓存。管理员密码仅用于 Web 登录/查看（特权仍需设备密码）。

---

## 9. API 路由（Web `/api/*` + 本地 socket 同构）

| 方法与路径 | 权限 | 说明 |
|---|---|---|
| `POST /api/auth/login` / `POST /api/auth/logout` / `POST /api/auth/logout-all` | 无（登录，限速+Origin）/ 会话 | 登录/登出/全部吊销 |
| `GET /api/auth/session`、`GET /api/auth/sessions`、`DELETE /api/auth/sessions/{id}` | 会话 | 会话信息+CSRF/列表/吊销 |
| `POST /api/auth/admin-password` | 会话+CSRF+设备密码 | 设置/更换/清除管理员密码 |
| `GET /api/system`、`GET /api/system/logs`、`GET /api/system/events`(SSE) | 会话 | 仪表盘/日志/事件推送 |
| `GET /api/apps`、`GET /api/apps/{stem}`、`GET /api/apps/{stem}/icon` | 会话 | 列表/详情/图标 |
| `PATCH /api/apps/{stem}` | 会话+CSRF | 免密设置（background/folder/network/camera/mic/input/keyboard） |
| `POST /api/apps/{stem}/pin`、`DELETE`、`POST /api/apps/pins/reorder` | 会话+CSRF | pin 操作 |
| `POST /api/apps/{stem}/isolation` / `nettools` / `root` `{on/mode, password?}` | 会话+CSRF+密码/grace | helper 隔离/网络工具/root 模式 |
| `POST /api/apps/{stem}/open` / `stop` | 会话+CSRF（本地 socket 免） | M6 ctl；无 socket → 409/503 |
| `GET /api/store/catalog`、`/api/store/apps/{pkg}`、`/api/store/icon/{pkg}`、`/api/store/state` | 会话 | Store 数据/图标/状态 |
| `POST /api/store/refresh` / `install` / `remove` / `upgrade` | 会话+CSRF（install/remove/upgrade 需密码/grace） | helper store-* |
| `GET /api/packages`、`/api/packages/{name}` | 会话 | 已安装/可升级/受保护 |
| `POST /api/packages/upload`、`DELETE /api/packages/uploads/{id}` | 会话+CSRF | 上传校验+预演/丢弃 |
| `POST /api/packages/install` / `remove` | 会话+CSRF+密码 | apt 事务（job） |
| `GET /api/jobs/{id}` | 会话 | 作业状态/日志尾 |
| `GET /api/system/update`、`POST /api/system/update/check|install|stop` | 会话（install 需密码/grace） | 系统更新 |
| `GET /api/settings/web` | 会话 | 配置只读展示 |
| `WS /ws/terminal` | 会话+首帧 CSRF+Origin | PTY 终端 |
| `GET /local/api/...`（Unix socket，同 JSON 形状；免 session/csrf；无上传端点） | 本机 uid | TUI 使用 |
| `GET /` 等页面 / HTMX 片段 | 会话（登录页除外） | Tabler 页面 |

路由参数先校验正则与存在性；未知字段 400；全部返回 `Cache-Control: no-store`（静态资源除外）。

---

## 10. 安全清单

| 威胁 | 控制 |
|---|---|
| 未授权访问 | 登录强制（设备密码/可选管理员哈希）；默认 `lan_only` 私网+Tailscale 白名单（公网 403，警告横幅）；登录限速+全局上限+固定延迟；会话 256-bit 只存哈希、超时、轮换、吊销；本地 socket 0600+peer uid |
| 密码泄露 | 不硬编码；不落日志/仓库/配置（仅 Argon2id 哈希 0640）；只经 stdin 给 unix_chkpwd/pkexec/sudo；请求体不记日志；`[]byte` 清零；部署脚本本地安全输入经 stdin；TUI 掩码输入 |
| 明文传输 | 默认 HTTP 仅 LAN+警告；可选自签证书 `wisputer gen-cert`（SAN 主机名/IP）或自带证书；HTTPS 下 HSTS+Secure cookie；推荐 Tailscale |
| CSRF/XSS/点击劫持 | SameSite=Strict + 会话绑定 X-CSRF-Token + Origin/Referer + JSON Content-Type；WS 首帧 CSRF；CSP（见 §5）；模板自动转义、无 `innerHTML` 拼接；nosniff/X-Frame-Options DENY |
| 命令注入 | 固定 argv、无 shell、空环境+白名单 env、stem/包名/unit 名白名单；TUI 不执行 shell 命令 |
| 路径穿越/符号链接 | 图标/静态只从白名单根；上传随机名；原子写拒绝跟随符号链接；不服务任意路径 |
| 恶意/畸形上传 | 大小上限+流式落盘；deb 魔数+`dpkg-deb -f` 超时空环境；字段校验；预演 `--no-remove`；受保护包拒绝；维护者脚本风险明示；用完删除 |
| 越权/提权 | 主进程非 root；helper 仅 pkexec（绝不 uid 0 直调免检）；sudo 仅固定 apt 命令且 `-k/-K`；deb 不能动 Gh0st/内核/关键包；Store 仅经 helper 校验 catalog |
| 资源耗尽 | GOMEMLIMIT/GOGC+systemd 内存限制；请求体/超时/并发上限；上传配额；终端会话上限；日志/字段截断；无客户端不轮询；TUI 事件驱动 |
| 沙箱 app 访问面 | Web 依赖认证而非仅 IP；默认仅私网；本地 socket 不在沙箱可见路径（runtime 目录不绑定进沙箱）；helper 仍需密码；TUI 作为系统应用（X-Gh0st-Sandbox=false）运行 |
| 供应链/许可证 | 依赖 vendor+go.sum；前端资源固定版本+sha256 记录；保留 Tabler/HTMX/xterm.js/Bubble Tea/pty 等 LICENSE/NOTICE；不使用任何 ZeroDesk 代码 |
| 终端滥用 | 会话绑定+CSRF+Origin+并发限制+空闲超时+审计连接事件；UI 明示等同 SSH 权限 |

---

## 11. 部署、自启动、配置、卸载

- 交付物：`wisputer` 静态二进制；`wisputer_<ver>_arm64.deb`（二进制+unit+默认配置+文档+桌面
  条目+图标）；`scripts/build.ps1`、`scripts/deploy.ps1`（构建→scp→SSH 远端 `sudo dpkg -i`，
  密码本地安全输入经 stdin，不落盘；验证 8080 响应 + `wisputer doctor` 只读自检）、
  `scripts/uninstall.sh`、可选 `gh0st-shell-ctl.patch` 构建/回滚脚本。
- 安装（postinst）：
  - `/etc/wisputer/config.json`（0640 root:steve，不存在才创建）；
  - `/var/lib/wisputer/`（steve:steve 0700，sessions/jobs/uploads）；
  - `/run/wisputer` 由 systemd `RuntimeDirectory`? 用户 runtime 下：daemon 启动时确保
    `/run/user/1000/wisputer` 0700 并 bind Unix socket 0600（不需要 tmpfiles）；
  - 写 `/etc/systemd/system/wisputer.service`，`enable --now`；不存在的才写；
  - `/usr/share/gh0st/applications/wisputer.desktop`（Terminal=true，X-Gh0st-Sandbox=false，
    Exec=/usr/bin/wisputer tui，Icon PNG）与 `/usr/share/APPLaunch/share/images/wisputer.png`；
  - 可选：`usermod -aG systemd-journal steve`（需确认）；可选管理员密码经 stdin 写哈希；
  - **不修改** apt 源/preferences、其他服务、ZeroDesk、Tailscale、go-musicfox。
- 默认配置：`listen="0.0.0.0:8080"`；`lan_only=true`，允许 loopback/RFC1918/link-local/
  Tailscale `100.64.0.0/10`/IPv6 ULA/link-local；`tls.enabled=false`（`cert/key` 路径）；
  `auth.device_user="steve"`、`allow_device_password=true`、`admin_password_hash=""`；
  `session.idle_minutes=30`、`absolute_hours=12`；`limits.max_upload_mb=256`、
  `max_terminal_sessions=4`、`login_failures=3`、退避 5→300 s；`logging.level="info"`。
- 首次使用：Web `http://cardputer.lan:8080` 用 `steve` 设备密码登录；或设备上打开 Wisputer
  （TUI）、或 SSH `wisputer tui`。
- 可选 HTTPS：`sudo wisputer gen-cert --host cardputer.lan,192.168.1.148` 后改配置重启；可选
  管理员密码：`sudo wisputer passwd`（交互输入只写哈希）。
- 卸载：`sudo apt-get remove wisputer`（prerm 停用并禁用服务；postrm 删 unit/桌面条目；
  `--purge` 删 `/etc/wisputer` 与 `/var/lib/wisputer`）；**不动**用户配置（settings.json/
  config.json/pinned）、`/etc/gh0st/*`、Store 状态、apt 源/其他服务；M6 补丁单独回滚。
- 现有 ZeroDesk 占用（只读记录，不自动动）：`zerodesk-cp0` 服务 ~11.9 MB + 暂停的
  `zerodesk-cp0-screen` ~20.7 MB + 暂停的 Python `zerodesk` ~19.8 MB，端口 80/8686/8443。
  默认 wisputer 用 8080 共存；是否停用/卸载它们请另行授权。

---

## 12. 测试矩阵

| 层级 | 用例 |
|---|---|
| 单元 | 配置点分键↔嵌套、`app_key` 转义（含 `.desktop` 点/连字符）、desktop 解析与过滤、debver、catalog/about/icons/state/progress、dpkg status、apt 预演输出、helper 退出码/锁定秒数、unix_chkpwd 输入格式、argon2id、限速器、CSRF/Origin、路径/包名/stem 正则、deb 控制字段、session 存储（只存哈希/过期/吊销）、全小写文件名与格式边界；fuzz 解析器 |
| 主机集成 | `httptest` + 可替换执行器（假 helper/sudo/unix_chkpwd/dpkg-deb/apt-get/journalctl）；临时目录模拟 HOME/配置/cgroup；SSE/WS（WSL/Linux 真实 PTY）；上传预演（合格/缺依赖/含 Remv/受保护/非 deb/超大/坏包）；登录/锁定/CSRF/XSS；WS 未认证/坏 Origin/坏 CSRF/多 tab/resize |
| TUI | Bubble Tea 测试（teatest/模拟 Update/View）+ 伪终端驱动：53×14、45×10、80×24、120×40 窗口尺寸；Peers 键位（4/5/6/7/8/F/X/Enter/`/`/`?`/`q`）；输入态数字不进动作条；密码掩码；菜单全动作；列表滚动/过滤；空/错误/加载状态；Unicode 宽度；daemon 未运行提示 |
| Web | Tabler 页面无外部请求；HTMX 片段与整页一致；CSP 违规检查；暗/亮与窄屏（Tabler 自带响应式）；键盘可达；XSS 载荷作为纯文本；终端懒加载 xterm.js；不使用自定义视觉 CSS（代码审查清单） |
| 设备只读 | 部署后 `doctor`；登录成功/失败/限速；仪表盘与 SSH 的 free/df/uptime 对照；Apps/Store(441)/包列表/日志；未登录/缺 CSRF/错 Origin 拒绝；服务重启后 session 持久；TUI 从 `gh0st-term` 启动能连上 daemon |
| 设备写操作（需批准） | ① 无害 app（如 `zero-weather`）Isolation off→核对 `/etc/gh0st/unsandboxed`→on 复位；② grants/background/folder/pin 改后 SIGHUP 并还原（先备份 settings.json/config.json/pinned）；③ Store refresh（只刷新）、安装一个小 app 再卸载；④ 自建极简无脚本测试 deb 安装/卸载；⑤ 受保护/会连带移除的 deb 预演拒绝；⑥ 系统更新 check（不 install）；⑦ 多 tab Web 终端/resize/复制粘贴/退出清理；⑧ 若批准 M6：ctl open/stop/status 与回滚；⑨ 重启后自启正常 |
| 安全回归 | 登录暴力/helper 错误退避/locked（匿名登录失败不触发 helper 锁定）、sudo 失败清理、上传路径穿越/符号链接、图标穿越、WS Origin/CSRF、`lan_only` 公网源拒绝、密码不出现在日志/配置/进程参数（grep 审计）、Unix socket 权限/peer uid |
| 资源/共存 | idle RSS ≤15 MB（硬限 48 MB）、空闲 10 分钟 CPU≈0、4 SSE/终端并发、Store 解析 <100 ms、50 MB 上传 RSS 平稳；与 shell/Store/现有 ZeroDesk 共存；安装前后 `/etc/apt/sources.list.d/*` 与 `/etc/apt/preferences.d/*` sha256 不变、`apt-cache policy gh0st-kernel`/`dpkg --audit` 正常；卸载无残留 |

---

## 13. 里程碑

| 里程碑 | 内容 | 退出标准 |
|---|---|---|
| **M0** | 确认本计划（名称、TUI 参照 Peers、Web 用 Tabler、零 ZeroDesk 引用、问题清单） | 用户确认 |
| **M1** 骨架与双客户端外壳 | Go module/vendor/构建脚本；CLI（serve/tui/passwd/gen-cert/doctor/version）；配置/日志；systemd unit；Unix socket；TUI 框架（Bubble Tea 布局/动作条/菜单/帮助/输入）+ Web 骨架（Tabler 布局/登录页/HTMX）；session/CSRF/Origin/限速/CSP/HTTPS；unix_chkpwd 登录；pkexec 探测（空密码 verify-password 应得 10 而非 126/未授权）；`.desktop` 条目在设备上实测 | 单测通过；TUI 在 gh0st-term 53×14/45×10 与 80×24 渲染无溢出；Tabler 登录页可登录；pkexec 结论明确（否则按 §3.3 回退） |
| **M2** 仪表盘+应用+隔离 | §6.1/6.2/6.3：系统/服务/日志预览；Apps 扫描/图标/cgroup；设置写+SIGHUP；helper 隔离/nettools/root + 授权流；TUI 与 Web 两套页面 | 设备只读验收；经批准完成设置写/还原与隔离往返；TUI 菜单/密码框流程通过 |
| **M3** Store | §6.5：catalog/about/icons/state/progress 解析；列表/搜索/详情/图标；helper 动作与进度；TUI/Web 页面 | 441 app 浏览正确；经批准完成 refresh 与安装卸载验证 |
| **M4** 包/更新 | §6.4：dpkg 解析、上传校验+预演、sudo apt 事务、保护规则、移除、系统更新 helper；TUI 包/更新页（无上传） | 假 apt 全流程 + 设备测试 deb 往返；源/pin/内核包未变 |
| **M5** 终端+日志 | §6.6/6.1：PTY WebSocket+xterm.js 多 tab/resize/复制粘贴/清理；日志页（TUI/Web） | 设备多 tab 可用无残留；日志正常 |
| **M6**（可选，需批准）shell ctl 补丁 | §7：gh0st-shell socket+测试；arm64 包构建/部署/回滚；Web/TUI open/stop 接入 | 从 Web 与 TUI 启停 app 成功且面板/输入/沙箱正常；可回滚 |
| **M7** 打包交付 | deb（postinst/prerm/postrm、.desktop/图标）、部署/卸载脚本、README/INSTALL/SECURITY、全量测试、内存/共存/回滚验收 | 一条命令部署成功；重启自启；TUI 从 home 可打开；全测试通过 |

---

## 14. 风险与未决问题

**风险**

| 风险 | 缓解 |
|---|---|
| TUI 作为自家系统应用（`/usr/share/gh0st/applications` + `X-Gh0st-Sandbox=false`）是否被 shell 正确接受（图标非 `gh0st:`、Terminal=true、运行时可见 runtime socket） | M1 在设备上实测三种方案（gh0st 自家目录 / APPLaunch+Isolation off / 仅 SSH）；按结果选型并写入 README |
| 替换 `/usr/bin/gh0st`（M6） | 小补丁只调用现有状态机；sim+设备测试；原包回滚；自动探测降级；可选提 PR 给 CardPuterZeroOS |
| pkexec 在 system service 下受限 | M1 首测；sudo 代理 helper 回退（保留 helper 校验，仅失去 grace） |
| 414 MB 内存 + 现有 ZeroDesk 占 ~32 MB+ | GOMEMLIMIT/MemoryHigh/MemoryMax/Nice；按需轮询；建议（由用户决定）停用/移除不需要的 ZeroDesk |
| 误操作 apt/内核/Store 同名 app | 受保护包拒绝、`--no-remove` 预演+实际、不跑 apt upgrade、不写源/preferences、测试前后哈希比对 |
| 与 Settings/shell 并发写配置 | 共用 `config.json.lock` flock；原子写；读-改-写保留未知键；重试 |
| 明文 HTTP/暴力破解 | 默认 LAN-only；登录限速固定延迟；helper 锁定；HTTPS 可选；不记录/不存密码；推荐 Tailscale |
| 前端组件/license 漂移 | 固定 Tabler/HTMX/xterm.js/Bubble Tea 版本与 sha256；vendor 进仓库；保留 LICENSE；升级前跑 UI/TUI 回归 |
| 需求蔓延导致代码质量下降 | 明确非目标；每里程碑人工评审 + 静态检查 + race + fuzz；不复制 ZeroDesk 等来历不明代码 |

**未决问题（请确认）**

1. Web 组件库：确认用 **Tabler（Bootstrap 5，MIT）+ HTMX + Go html/template** 吗？（备选 AdminLTE；不自行设计。）
2. TUI 参照 Peers 的约定（53×14、4 返回/5–7 动作/8 菜单/F/X/Enter、16 色索引、底部动作条），确认吗？设备入口偏好：gh0st 自家目录 unsandboxed（推荐）、APPLaunch + Isolation off（Peers 做法）、还是仅 SSH？
3. 是否批准 **M6 gh0st-shell 控制 socket 补丁**及未合并期间设备部署（保留回滚）？不批准则应用只读状态。
4. 认证：默认 `steve` 设备密码；是否保留**可选独立管理员密码**（仅 Web 登录；特权仍需设备密码）？
5. 是否允许安装时把 `steve` 加入 `systemd-journal` 组以查看系统日志？
6. 保留任意非保护 `.deb` 上传安装/移除（带预演/保护/密码）吗？
7. 默认 `0.0.0.0:8080` + LAN-only 明文 HTTP 可接受吗？是否首装即启用自签 HTTPS？
8. 批准哪些设备写操作测试（§12 ①–⑨）及隔离开关测试用哪个无害 app？
9. 是否授权**停止/卸载设备上现有 ZeroDesk 安装**以释放约 32 MB 内存与 80/8686/8443 端口？默认不动。
10. 名字大小写：`wisputer` 全小写作为命令/包名，界面显示 `Wisputer`，确认吗？

---

## 附录 A：Peers 参照要点（`InstantComet/cz-peers`，MIT，源码核对）

源码：`app/app.py`（2,160 行）、`app/cz-peers.desktop`、`README.md`、`tools/drive.py`；只读克隆于
`C:\Users\stevezmt\AppData\Local\Temp\opencode\cz-peers`。**只参照交互/布局/配色/按键约定，
不复制任何代码**。行号均指 `app/app.py`：

| 主题 | 源码位置 | 核对到的实际行为 |
|---|---|---|
| 终端进入/离开 | `841-855` | `tty.setraw`；进入 `\x1b[?1049h \x1b[?25l \x1b[?7l \x1b[2J`（alt-screen/隐光标/禁换行/清屏）；离开恢复 SGR/换行/光标/主屏并 `tcsetattr` |
| 尺寸 | `54-58, 863-885` | `GH0ST_FIT_MAX=(53,14)`、`GH0ST_PANEL=(320,144)`；`os.get_terminal_size` 失败回退 45×10；Gh0st Magnify 用 `TIOCGWINSZ` 像素/行列求 cell（缺省 6×12），布局限制在 `min(w,320//cw) × min(h,144//ch)`；最小 `max(w,20), max(h,6)` |
| 输入解析 | `parse_keys`（约 770-840 行区间内） | 256 字节读、ESC 结尾再等 50 ms；回车/换行→ENTER；0x7f/0x08→BS；Tab/Ctrl-C；UTF-8 按首字节长度切分 |
| 配色 | `60-100` | 只用 ANSI 16 色索引：白15 灰8 蓝12 绿10 黄11 红1 黑0 选中底4 栏底0；选中行上灰字改 7；ASCII 回退 `*`/`-`/`>`；gh0st-term 下光标 `►` 否则 `▸` |
| 文本宽度/截断 | `103-173` | 东亚宽字符 2 格、组合字符 0；超宽截断末尾 `~`；`wrap` 按空格折行；`Row` = 多段带样式文本 + 填充底色，整行 `sgr` 渲染 |
| 顶栏/底栏 | `947-962` | `header`：栏底 0、`' '+title` 白粗、右侧 MUTED 右对齐；`footer`：黄粗键 + 灰说明 |
| 动作条 | `964-996, 2039-2053` | `SOFTKEY_X=(49,105,161,217,273)`（键 4..8）；`SOFTKEYS={'4':0..'8':4}`；`room=max(3,56*width//320-1)`；标签 `|` 多形式取首个放得下；`col=round(x*width/320)` 居中；`main`=蓝、`danger`=红、`off`=暗；`typing()` 为真时不画动作条、由视图 `footer` 提示；根页 `4`→`z` 退出，栈深>1 或过滤时自动 slot0 `← Back` |
| 主循环/绘制 | `2334-2430` | 每行 `\x1b[y;1H` 绝对定位；整帧不变不写；不写最后行最后一列；Gh0st 每帧光标回 `1;1`；`SIGWINCH` 置 fresh；`select` 监听 stdin+wake pipe，1 s 超时；后台线程 4 s 刷新；flash 消息 Gh0st 下覆盖第 0 行反色 |
| 键映射 | `46-50` | UP=`UP/f/F/;`，DOWN=`DOWN/x/X/.`，OK=`ENTER/RIGHT/c/C`，BACK=`ESC/LEFT/z/Z/BS/q` |
| 列表 | `1767-1959` | 选中前导 `►`+底色 4；●/○；名称/IP15/链接列（direct 绿、EXIT 黄、relay 黄、离线暗）；过滤栏 ` / text_  N match  Enter done  Del back`；空态提示；字母快捷键 s/y/p/i/h/k/m/l/K/e/t/r/?、`/` 过滤、PgUp/PgDn ±5 |
| 菜单 | `1483-1521` | `►`+底色 4；左标签 + 右字母提示；F/X、Enter、BACK、直接字母选择；Gh0st 下动作条仅剩自动 `← Back` |
| 确认框 | `1524-1545` | chips：slot1 **No（键 5）**、slot3 **Yes main（键 7）**；`y/Y/Enter`=确认，`n/N/Esc/q`=取消 |
| 表单 | `1595-1703` | 字段 `[User, Port]`；Gh0st 动作条 5 User/6 Port/7 Connect；按 5/6 进入编辑态（底色 4、`_` 光标、`typing()=true` → `Enter OK · Del back/delete`）；`fresh` 首键替换建议值、Del 未输入时恢复旧值；校验非空/数字；预览 `ssh user@host` |
| 帮助 | `1069-1109` | 可滚动 `键 | 说明` 列表，含版本/免责声明 |
| 数据源 | `183-217` | 仅 Tailscale LocalAPI Unix socket（`_UnixHTTP`/`localapi`）；QR 用 Sixel/fb overlay（wisputer 不需要） |

- 设备入口 `.desktop`：`Terminal=true`，`Exec=/usr/bin/python3 /usr/share/APPLaunch/apps/cz-peers/app.py`，
  `Categories=Network;`；Gh0st 下 `TERM_PROGRAM=gh0st-term`。
- 已知需要 wisputer 自定义的地方：密码输入掩码（Peers 没有密码框）；其余布局/按键/配色照搬。

## 附录 B：排除记录（ZeroDesk，不引用代码）

- `richardhxwang/ZeroDesk`：2026-11-17 创建，378 commits 全部在 11-17～11-29，之后 23 天零提交；Store 停在 0.4.2-1，仓库已发 0.4.3/0.5.0-beta；无 CI；`zerodesk.cc` 注册 2026-11-29、到期 2027-11-29（1 年）；设备服务 active 但 `zerodesk-cp0-screen` 在 `app-zerodesk-cp0` 中被暂停（~20.7 MB），`/run/zerodesk-cp0` 不存在，`/api/hello` 回落 SPA，配对/启动在 Gh0st 上不可用。
- `r-morato/zerodesk`：2026-11-17 创建，21 commits 只在 11-17/18，之后 34 天零提交；0 release/tag；作者 12 月活跃于其它仓库但未回到该项目；设备上作为 Gh0st 应用暂停在 bwrap（~19.8 MB，8443 仍监听）。
- 结论：两个项目均视为 0 人工/AI 生成、质量不可接受且已停更；**不复制、不引用、不 fork、不作为上游**。较早 v4 的“MIT 收割清单”作废。

## 附录 C：Gh0st OS 依据（dev `c0c6802` / 设备 `01c680d`）

- `docs/{apps,isolation,store,updates,terminal,portal,design}.md`；`crates/gh0st/src/{helper,auth,store,update/*,root,root_rules,sudo}.rs`；`crates/gh0st-core/src/{apps,config,sandbox,unsandboxed,nettools,store,registry,debver,desktop,notify,link}.rs`；`crates/gh0st-shell/src/{run,tasks}.rs`；`packaging/polkit/{50-gh0st.rules,org.gh0st.policy}`、`packaging/sudoers/zzzz-gh0st`、`packaging/systemd/*`。
- 设备只读核对：`gh0st 0.7.1`；helper usage 含 `root`/`root-run`/`store-refresh [--mirror …]`；`/dev/fb_lcd -> fb1`；`/run/gh0st-helper` 首次 gated 调用才创建；`journalctl --user -u gh0st.service` 可用；`apt` 源与 preferences/内核 pin 现状见 §3.4。
