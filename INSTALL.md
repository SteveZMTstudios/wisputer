# wisputer 安装与运维

wisputer 是 M5Stack Cardputer Zero 的 Web 与终端管理面板。它遵循 `gh0st-app` 规则：不请求或保存密码，不使用 `sudo`、`pkexec`、`doas` 或 `gh0st-helper`，不写入系统目录，不依赖任何补丁。Gh0st OS 与 Stock Cardputer Zero 系统（APPLaunch）均受支持。

## 1 前置条件

| 用途 | 要求 |
|---|---|
| 构建二进制 | Go 1.26 或更高版本。`go.mod` 与 `vendor/` 已固定依赖，可离线构建。 |
| 打包 `.deb` | Linux 或 WSL，含 `dpkg-deb`。Windows 下 `scripts/build.ps1` 调用 WSL 发行版 `Ubuntu-24.04`。 |
| 部署 | 到设备的 SSH 访问。`scripts/deploy.ps1` 通过交互式 SSH 终端调用设备包管理器；脚本本身不读取密码。 |
| 运行 | systemd、`journalctl`（systemd 包）；`tailscale` 为可选依赖，仅在启用 Tailscale 证书时调用。 |

安装脚本不停止或卸载 `zerodesk-cp0` 或 `zerodesk`，不修改 apt 源、apt preferences、Tailscale 配置或用户设置。

## 2 构建

Windows：

```powershell
.\scripts\build.ps1 -Version 0.2.0
```

产物为 `bin/wisputer-linux-arm64` 与 `dist/wisputer_0.2.0_arm64.deb`。只构建二进制时加 `-SkipDeb`。

Linux 或 WSL：

```bash
bash scripts/build.sh 0.2.0
```

## 3 部署

### 3.1 使用部署脚本

```powershell
.\scripts\deploy.ps1 -Version 0.2.0
```

脚本用 `scp` 把 `.deb` 上传到 `/tmp/`，再通过 `ssh -t` 在设备终端调用 `sudo dpkg -i`，系统认证提示由设备终端处理。脚本随后检查服务状态、`wisputer doctor` 与根页面 HTTP 响应。脚本不写入或转发密码。

选项：

- `-HostName <主机名>`，默认 `cardputer.lan`。
- `-Scheme https|http` 与 `-Port <端口>`。默认值为 `https` 与 `443`。
- `-SkipVerify` 跳过安装后检查。

### 3.2 手动部署

```bash
scp dist/wisputer_0.2.0_arm64.deb cardputer.lan:/tmp/
ssh -t cardputer.lan
sudo dpkg -i /tmp/wisputer_0.2.0_arm64.deb
systemctl status wisputer --no-pager
wisputer doctor
```

### 3.3 包内文件

| 路径 | 说明 |
|---|---|
| `/usr/bin/wisputer` | 静态 arm64 二进制。 |
| `/usr/lib/systemd/system/wisputer.service` | 以 UID 1000 运行；仅授予 `CAP_NET_BIND_SERVICE`；包含 `NoNewPrivileges`、`ProtectSystem=full`、`ProtectKernelTunables`、`PrivateTmp` 与 `RestrictSUIDSGID`。状态写入用户自己的主目录。 |
| `/usr/share/APPLaunch/applications/wisputer.desktop` | 启动器条目。`Exec=/usr/bin/wisputer tui`，`Terminal=true`。 |
| `/usr/share/APPLaunch/share/images/wisputer.png` | 启动器图标。 |
| `/usr/lib/wisputer/config*.json` | 配置模板。实际配置位于 `~/.config/wisputer/config.json`，可以省略。 |
| `/usr/share/doc/wisputer/` | 文档、许可证与第三方声明。 |

`postinst` 只调用 `systemctl daemon-reload` 与 `systemctl enable --now wisputer.service`，并清理旧版遗留在 `/usr/share/gh0st/applications/wisputer.desktop` 的启动器条目。`prerm` 停用并停止 `wisputer.service`。`postrm` 在 purge 时清理旧版 `/etc/wisputer` 与 `/var/lib/wisputer` 残留。安装脚本不写入 `/etc` 配置、不添加用户组、不设置 setuid/setgid、不安装 sudoers 或 polkit 规则。

## 4 首次使用

- Web：打开 `https://cardputer.tail02c4c8.ts.net`（或设备的 MagicDNS 名称）。页面没有登录表单，也不请求密码。访问控制依赖监听地址、`lan_only` 来源白名单、TLS 与运行账户。
- TUI：在设备应用列表中打开 **Wisputer**，或运行 `ssh cardputer.lan` 后执行 `wisputer tui`。
- 界面语言：Web 使用 `/lang/zh` 与 `/lang/en`；TUI 在根页面与关于页按 `l` 切换。选择保存在 `~/.local/state/wisputer/ui.json`（`0600`），下次启动自动沿用；`--lang` 固定本次 TUI 语言。
- 系统认证：安装应用、管理 Store、系统更新、服务控制及其它需要特权的操作由设备上的 Gh0st OS 界面与系统认证处理。wisputer 不提供这些操作，也不收集密码。

### TUI 按键

| 按键 | 动作 |
|---|---|
| `4`、`z`、`←` | 返回。过滤或输入状态下清空过滤或退出输入；根页面退出程序。根菜单用 `q` 退出。 |
| `5`、`6`、`7` | 执行底部动作条对应动作。关于页按 `7` 开关 Web 面板；日志页按 `7` 右移。 |
| `8`（≡） | 打开页面动作菜单。关于页包含 Web 面板开关、证书续期与语言切换。 |
| `f`/`↑`、`x`/`↓` | 上下移动或滚动列表；`PgUp`/`PgDn` 翻页。 |
| `Enter`、`→`、`c` | 打开或确认。 |
| `/` | 过滤列表。 |
| `?` | 打开帮助。 |
| `l` | 切换界面语言（中文 / English）。 |
| `b`、`g` | 日志页：回到行首、回到顶部。 |
| `z`/`←`、`c`/`→` | 日志页：左右滚动。 |
| `5`、`7`（确认对话框） | 选择 No 或 Yes。`y` 与 `n` 同样有效。 |

主菜单顺序为仪表盘、进程、应用、M5 Store（只读）、软件包与更新（只读）、日志、关于。

- **进程 / 任务管理器**：`f`/`x` 或方向键移动，`s` 切换排序（CPU、内存、PID、名称、用户、状态），`/` 过滤，`k` 打开信号菜单，`Enter` 查看详情，`r` 刷新。只允许向运行用户自己的进程发送 TERM、KILL、HUP、INT、STOP、CONT；PID 1 与 wisputer 守护进程被拒绝。
- **应用**：用户设置包括置顶、主屏文件夹、后台运行、Network、Camera、Microphone、Input methods、Direct keyboard。修改只写入 `~/.config/gh0st` 与 `~/.config/cardputerzero` 并通知 Gh0st shell 重新加载。
- **日志**：`6` 切换用户与系统日志，`f`/`x` 与 `PgUp`/`PgDn` 上下滚动，`z`/`c` 或 `←`/`→` 左右滚动，`b` 回到行首，`7` 右移，`g` 回到顶部。
- **关于**：`c` 续期 Tailscale 证书，`l` 切换语言，`w` 或 `7` 切换 Web 面板。

## 5 配置详解

配置文件位于 `~/.config/wisputer/config.json`；不存在时使用内置默认值。字段说明见 [README.md](README.md#配置)。修改后运行 `systemctl --user restart wisputer` 或在设备终端运行 `sudo systemctl restart wisputer`。服务日志在用户 journal：`journalctl --user -u wisputer -f`。

常用修改：

- 使用 HTTP 8080：在配置中设置 `"listen": "0.0.0.0:8080"` 与 `"tls": {"enabled": false, "tailscale": false}`。仅适合受信局域网。
- 使用指定端口：修改 `listen`，例如 `0.0.0.0:8443`。443 以外的端口不需要绑定特权端口的能力。
- 自有证书：设置 `tls.enabled=true`、`tls.tailscale=false`、`tls.cert` 与 `tls.key` 指向运行用户可读的证书与私钥。
- 自签证书：运行 `wisputer gen-cert --host cardputer.lan,192.168.1.148`，默认写入 `~/.local/state/wisputer/tls/tls.crt` 与 `tls.key`。

## 6 HTTPS 与证书

设备连接 Tailscale 且 tailnet 启用 HTTPS 证书时，默认配置使用 `tailscale cert` 为设备 MagicDNS 名称获取受信证书。证书与私钥保存在 `~/.local/state/wisputer/tls/`（目录 `0700`，私钥 `0600`，证书 `0644`）。守护进程在下次 TLS 握手时读取更新后的文件，无需重启。

手动或从 TUI 续期：

```sh
wisputer cert --config ~/.config/wisputer/config.json --tailscale
systemctl --user status wisputer
```

TUI 关于页按 `c` 调用同一续期流程。原每日刷新定时器已移除；需要定期续期时可在设备终端按需运行 `wisputer cert --tailscale --quiet`，或使用任何系统级计划任务。证书只对 Tailscale MagicDNS 名称有效；通过局域网 IP 访问 443 时浏览器会报告域名不匹配。

## 7 Web 面板开关

Web **设置** 页顶部卡片显示状态、监听地址与错误，并提供关闭或重试启动按钮。TUI 关于页按 `7` 或 `w` 切换。开关状态保存在 `~/.local/state/wisputer/web.json`（`0600`）。

```sh
wisputer web status
wisputer web off
wisputer web on
```

关闭后浏览器监听停止，本地 socket 与 TUI 继续运行；`wisputer web on` 或 TUI 可重新开启。

## 8 Stock Cardputer Zero 系统与写边界

Stock 系统使用 `/usr/share/APPLaunch/applications`，日志单元为 `APPLaunch.service`。wisputer 在两种系统上提供相同的只读系统视图、进程管理、日志、Web 终端与用户级应用设置；Stock 系统没有 Gh0st OS 的用户配置语义，应用页与 Store 页显示只读信息。

应用只写入以下用户目录：

- `~/.config/wisputer/config.json`（可选配置）
- `~/.local/state/wisputer/`（`web.json`、`ui.json`、`sessions.json`、TLS 证书）
- `~/.config/gh0st/settings.json`、`~/.config/cardputerzero/config.json`、`~/.local/state/gh0st/pinned`（应用用户设置）

其余路径只读。wisputer 不写入 `/etc`、`/var/lib`、`/usr` 或其它用户目录。

## 9 故障排查

| 症状 | 检查 |
|---|---|
| 服务未运行 | `systemctl status wisputer`、`journalctl --user -u wisputer -n 100 --no-pager`。 |
| 端口 443 绑定失败 | 确认没有其它进程占用 443，并检查 `systemctl show -p AmbientCapabilities wisputer.service`。 |
| 浏览器提示证书错误 | 使用 `https://<MagicDNS 名称>` 访问；检查 `wisputer cert --config ~/.config/wisputer/config.json --tailscale`。 |
| 浏览器返回 403 | 来源不在 `allowed_cidrs` 中，或 `lan_only=true`。 |
| 页面没有登录界面 | 0.2.0 起移除密码认证；依赖来源白名单、监听地址与 TLS。不要把 `lan_only` 关闭并暴露到公网。 |
| 应用设置保存失败 | 确认 `~/.config/gh0st` 与 `~/.config/cardputerzero` 属主为运行用户且可写；损坏的 JSON 不会被覆盖。 |
| 日志不可读 | 系统 journal 需要把用户加入 `systemd-journal` 组；先查看用户日志。 |
| 进程信号失败 | 只能操作运行用户自己的进程；其它用户的进程被拒绝。 |
| 旧版启动器条目重复 | 确认旧文件 `/usr/share/gh0st/applications/wisputer.desktop` 已由 `postinst` 清理；重新安装本 `.deb`。 |
| `.deb` 检查提示服务开机运行 | 后台 Web 面板是该应用的用途；该 warning 为有意保留。 |

`wisputer doctor` 以只读方式输出平台、配置摘要、TLS 路径、运行时目录、状态目录、用户配置、Store 目录与 journalctl 路径。

## 10 卸载与回滚

```sh
sudo apt-get purge wisputer
```

或运行 `sudo sh scripts/uninstall.sh`。卸载删除自身文件并清理旧版 `/etc/wisputer` 与 `/var/lib/wisputer` 残留。用户目录中的 Gh0st 配置、wisputer 配置与状态保留。回滚时安装旧版本 `.deb`；旧版本会重新引入本版本已移除的密码与提权流程，仅在有明确需要时使用。
