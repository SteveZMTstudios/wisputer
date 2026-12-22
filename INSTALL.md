# wisputer 安装与运维

目标设备为 M5Stack Cardputer Zero。Gh0st OS 与 Stock Cardputer Zero 系统（APPLaunch）均受支持。默认 Web 端口为 443，使用 Tailscale 签发的受信 HTTPS 证书；端口与 TLS 可在 `/etc/wisputer/config.json` 中修改。

## 1 前置条件

| 用途 | 要求 |
|---|---|
| 构建二进制 | Go 1.26 或更高版本。`go.mod` 与 `vendor/` 已固定依赖，可离线构建。 |
| 打包 `.deb` | Linux 或 WSL，含 `dpkg-deb`。Windows 下 `scripts/build.ps1` 调用 WSL 发行版 `Ubuntu-24.04`。 |
| 部署 | 到设备的 SSH 密钥登录。部署脚本交互读取设备密码，经 stdin 传给远端 `sudo`。 |
| 运行 | systemd、`sudo`、`pkexec`、`gh0st-helper`（Gh0st OS）、`unix_chkpwd`、`tailscale`（用于自动 HTTPS 证书）。 |

设备上已有的 ZeroDesk 安装保持原样。安装脚本不停止或卸载 `zerodesk-cp0` 与 `zerodesk`，不修改 apt 源、apt preferences 或 Tailscale 配置。

## 2 构建

Windows：

```powershell
.\scripts\build.ps1 -Version 0.1.3
```

产物为 `bin/wisputer-linux-arm64` 与 `dist/wisputer_0.1.3_arm64.deb`。只构建二进制时加 `-SkipDeb`。WSL 发行版名称不同时使用 `-WslDistro <名称>`。

Linux 或 WSL：

```bash
bash scripts/build.sh 0.1.3
```

构建命令为 `GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -mod=vendor -trimpath -ldflags="-s -w -X main.version=0.1.3"`。

## 3 部署

### 3.1 使用部署脚本

```powershell
.\scripts\deploy.ps1 -Version 0.1.3
```

脚本依次完成以下操作：用 `scp` 把 `.deb` 上传到 `/tmp/`。隐藏输入设备密码，经 stdin 传给远端 `sudo -S -p '' dpkg -i`。`dpkg` 的 `postinst` 创建配置、状态目录、证书目录与 systemd drop-in，启用并重启 `wisputer.service`，并在配置启用 Tailscale 时启用 `wisputer-cert-refresh.timer`。脚本随后检查服务状态、`wisputer doctor` 与登录页响应。

选项：

- `-HostName <主机名>`，默认 `cardputer.lan`。
- `-Scheme https|http` 与 `-Port <端口>`。默认值为 `https` 与 `443`。未连接 Tailscale 的 Stock Cardputer Zero 系统使用 `-Scheme http -Port 8080` 校验。
- `-SkipVerify` 跳过安装后检查。

### 3.2 手动部署

```bash
scp dist/wisputer_0.1.3_arm64.deb cardputer.lan:/tmp/
ssh -t cardputer.lan
sudo dpkg -i /tmp/wisputer_0.1.3_arm64.deb
systemctl status wisputer --no-pager
wisputer doctor --config /etc/wisputer/config.json
```

### 3.3 包内文件

| 路径 | 说明 |
|---|---|
| `/usr/bin/wisputer` | 静态 arm64 二进制。`postinst` 在可用时执行 `setcap cap_net_bind_service=+ep`，允许非 root 绑定 443。 |
| `/lib/systemd/system/wisputer.service` | 系统服务。包含 `AmbientCapabilities=CAP_NET_BIND_SERVICE`、`KillMode=process`、`GOMEMLIMIT=24MiB`、`GOGC=50`、`MemoryHigh=32M`、`MemoryMax=48M`、`Nice=5`、`TasksMax=64`。 |
| `/lib/systemd/system/wisputer-cert-refresh.service` 与 `.timer` | 每日运行 `wisputer cert --tailscale --quiet`，在证书剩余有效期不足 30 天时续期。 |
| `/usr/lib/wisputer/config.https-tailscale.json` | 默认 HTTPS 模板：监听 443，开启 `tls.tailscale`。 |
| `/usr/lib/wisputer/config.http.json` | HTTP 回退模板：监听 8080，关闭 TLS。设备未连接 Tailscale 时由 `postinst` 使用。 |
| `/usr/lib/wisputer/wisputer.desktop` | 启动器条目的来源文件。`postinst` 将其复制到 `/usr/share/gh0st/applications/`（Gh0st OS）或 `/usr/share/APPLaunch/applications/`（Stock）。 |
| `/usr/share/APPLaunch/share/images/wisputer.png` | 启动器图标。 |
| `/usr/lib/wisputer/config.example.json` | 配置模板。Gh0st OS 的 dpkg `path-exclude` 会去掉大部分 `/usr/share/doc/*`，因此运行时模板放在 `/usr/lib/wisputer`。 |
| `/usr/share/doc/wisputer/` | 文档与许可证。Gh0st OS 上通常只保留 `copyright`，完整文档在源码仓库中。 |

`postinst` 还会执行以下操作：

- 读取 UID 1000 对应的账户名。Gh0st OS 上为 `steve`，Stock Cardputer Zero 系统上为首次启动向导创建的账户。
- 写入 `/etc/systemd/system/wisputer.service.d/10-device-user.conf`，设置 `User`、`Group`、`XDG_RUNTIME_DIR` 与 `DBUS_SESSION_BUS_ADDRESS`。
- 创建 `/etc/wisputer/config.json`（`0640`，属组为设备用户组）与 `/var/lib/wisputer/tls`（`0700`，属主为设备用户）。已有配置保持不变。
- 在现有配置不含 Tailscale 时停用证书刷新定时器；配置启用 Tailscale 时启用该定时器。

`postinst` 不修改 `~/.config/gh0st`、`~/.config/cardputerzero`、`/etc/gh0st/*`、apt 配置、Tailscale 配置或其它软件包。

## 4 首次使用

- Web：打开 `https://cardputer.tail02c4c8.ts.net`（或设备的 MagicDNS 名称）。用设备用户密码登录。
- TUI：在设备应用列表中打开 **Wisputer**，或运行 `ssh cardputer.lan` 后执行 `wisputer tui`。
- 独立管理员密码：在 Web **设置** 页设置，或运行 `sudo wisputer passwd`。Web 设置要求输入设备密码，只保存 Argon2id 哈希到 `/var/lib/wisputer/admin.json`，并吊销其他会话。设备密码继续用于所有特权操作。
- 界面语言：Web 按 `Accept-Language`、`wisputer_lang` cookie 与持久化偏好选择中文或 English，`/lang/zh` 与 `/lang/en` 可切换。TUI 使用 `--lang zh|en`、`WISPUTER_LANG` 或 `LANG` 作为初始语言；在根页面与关于页按 `l` 切换后，选择写入 `/var/lib/wisputer/ui.json`（`0600`，属主为设备用户），下次启动 Web 与 TUI 自动沿用。`--lang` 固定本次 TUI 语言。

### TUI 按键

| 按键 | 动作 |
|---|---|
| `4` | 返回。过滤或输入状态下清空过滤或退出输入；根页面退出程序。 |
| `5`、`6`、`7` | 执行底部动作条对应动作。在 **关于** 页按 `7` 开启或关闭 Web 面板；在 **进程** 页按 `7` 打开信号菜单；在 **日志** 页按 `7` 右移。 |
| `8`（≡） | 打开该页面的动作菜单。Store 详情页的菜单包含已安装应用的应用设置。 |
| `F`/`↑`、`X`/`↓` | 上下移动或滚动列表。`PgUp`/`PgDn` 翻页。 |
| `Enter`、`→`、`c` | 打开或确认。 |
| `/` | 过滤列表。 |
| `?` | 打开帮助。 |
| `q`、`Esc`、`←`、`z` | 返回。根页面按 `q` 退出。**日志** 页已有横向偏移时 `←` 先向左滚动，到行首后再返回。 |
| `←`/`→`、`z`/`c` | 在 **日志** 页左右滚动长行；`b` 回到行首，`g` 回到顶部。 |
| `5`、`7`（确认对话框） | 选择 No 或 Yes。`y` 与 `n` 同样有效。 |

过滤、输入与密码状态会隐藏动作条，数字按键作为字符写入输入内容。密码输入显示为 `*`。

主菜单顺序为仪表盘、进程、系统服务、应用、M5 Store、软件包与更新、日志、关于。

- **进程 / 任务管理器**：`F`/`X` 或方向键移动，`s` 切换排序（CPU、内存、PID、名称、用户、状态），`/` 过滤，`k` 打开信号菜单（结束、强制结束、挂起、中断、暂停、继续），`Enter` 查看详情，`r` 刷新，`5` 刷新。
- **系统服务**：`F`/`X` 移动，`s` 切换范围（全部、系统、用户），`/` 过滤，`a` 打开服务操作菜单（启动、停止、重启、重载、启用开机、禁用开机），`Enter` 查看详情，`r` 刷新。
- **日志**：`6` 切换用户与系统日志，`F`/`X` 与 `PgUp`/`PgDn` 上下滚动，`←`/`→` 与 `z`/`c` 左右滚动，`b` 回到行首，`7` 右移，`g` 回到顶部。
- **关于**：`c` 续期 Tailscale 证书，`a` 设置或更换管理员密码，`d` 清除管理员密码，`m` 管理并吊销浏览器会话，`w` 或 `7` 切换 Web 面板。

## 5 配置详解

`/etc/wisputer/config.json` 的字段与默认值见 [README.md](README.md#配置)。常用修改：

- 仅监听本机：设 `listen` 为 `127.0.0.1:8080`，设 `tls.enabled` 为 `false`。TUI 仍通过本地 socket 访问。
- 使用指定端口：修改 `listen`，例如 `0.0.0.0:8443`。使用 443 以外的端口时，systemd 与 `setcap` 的授权仍然有效。
- 关闭自动证书：设 `tls.tailscale` 为 `false`，并把 `tls.cert`、`tls.key` 指向可用证书与私钥。
- 关闭 TLS：设 `tls.enabled` 为 `false`。此配置只适用于受信局域网或本机监听。

修改配置后运行 `sudo systemctl restart wisputer`。

## 6 HTTPS 与证书

### 6.1 Tailscale 受信证书

设备已连接 Tailscale 且 tailnet 启用 HTTPS 证书时，安装程序写入 HTTPS 配置。`wisputer.service` 启动时调用 `tailscale cert` 获取证书；证书文件位于 `/var/lib/wisputer/tls/tls.crt` 与 `tls.key`，权限分别为 `0644` 与 `0600`，属主为设备用户。

`wisputer-cert-refresh.timer` 每日运行以下命令：

```sh
/usr/bin/wisputer cert --config /etc/wisputer/config.json --tailscale --quiet
```

证书剩余有效期不足 `tls.tailscale_min_validity_hours`（默认 720 小时）或证书域名不匹配时，命令调用 `tailscale cert --min-validity ...` 获取新证书并原子替换文件。守护进程在下次 TLS 握手时读取新文件，不需要重启。

手动检查或续期：

```sh
wisputer cert --config /etc/wisputer/config.json --tailscale
sudo systemctl start wisputer-cert-refresh.service
systemctl list-timers wisputer-cert-refresh.timer --no-pager
```

证书只对 Tailscale MagicDNS 名称有效。通过局域网 IP 或 `cardputer.lan` 访问 443 时，浏览器会报告证书域名不匹配；使用 MagicDNS 名称可完成受信校验。`https://cardputer.tail02c4c8.ts.net` 是该设备的受信地址。

### 6.2 自签证书或自有证书

```sh
sudo wisputer gen-cert --host cardputer.lan,192.168.1.148 --days 825
```

该命令写入 `/etc/wisputer/tls.crt` 与 `/etc/wisputer/tls.key`（或 `--cert`、`--key` 指定的路径），并输出 SHA-256 指纹。随后在 `/etc/wisputer/config.json` 中设置：

```json
"tls": {
  "enabled": true,
  "cert": "/etc/wisputer/tls.crt",
  "key": "/etc/wisputer/tls.key",
  "tailscale": false
}
```

运行 `sudo systemctl restart wisputer`。也可使用公有 CA 或内部 CA 签发的证书。

### 6.3 从 HTTP 8080 切换到 HTTPS 443

升级安装不会覆盖现有 `/etc/wisputer/config.json`。设备已有 HTTP 配置时，执行以下步骤切换：

```sh
wisputer cert --config /etc/wisputer/config.json --tailscale
sudo install -o root -g steve -m 0640 \
  /usr/lib/wisputer/config.https-tailscale.json /etc/wisputer/config.json
sudo systemctl enable --now wisputer-cert-refresh.timer
sudo systemctl restart wisputer
wisputer doctor --config /etc/wisputer/config.json
```

Stock Cardputer Zero 系统或未连接 Tailscale 的设备使用 `/usr/lib/wisputer/config.http.json`。切换前确认 443 端口空闲，并确认 `tailscale status` 显示 `Running`。

### 6.4 Web 面板开关

Web **设置** 页顶部的 **Web 面板服务** 卡片显示运行状态、监听地址与错误信息，并提供 **关闭 Web 面板** 或 **重试启动** 按钮。关闭后浏览器访问停止，页面返回重新开启说明。Web 开关请求需要会话与 CSRF 令牌。

TUI 的 **关于** 页显示 Web 面板状态，按 `7` 切换。关闭前弹出确认对话框，确认后监听停止，本地 socket 与 TUI 继续运行。非 compact 模式可按 `w` 或使用菜单中的 **Web 面板开关**。

在设备或 SSH 中以设备用户运行：

```sh
wisputer web status
wisputer web off
wisputer web on
```

`/var/lib/wisputer/web.json` 保存开关状态（`0600`，属主为设备用户）。服务重启后沿用保存的状态。守护进程未运行时，命令只写入该文件并在下次启动生效。Web 面板关闭或启动失败时，`wisputer.service` 与本地控制 socket 保持运行，TUI 可继续查看日志、管理应用与重新开启 Web 面板。

## 7 Stock Cardputer Zero 系统

Stock 系统（APPLaunch）使用 `/usr/share/APPLaunch/applications`，日志单元为 `APPLaunch.service`。`wisputer` 在该系统上提供：

- 仪表盘、系统与服务状态。
- 进程 / 任务管理器、systemd 系统与用户服务控制（依赖设备上的 `systemctl`、`sudo` 与可用的 systemd 用户实例）。
- 应用列表、图标、启动命令与详情。
- `.deb` 上传预演、安装与移除。
- 用户日志与 Web 终端。
- 管理员密码、会话、语言切换。

以下 Gh0st OS 能力在 Stock 系统上隐藏，对应 API 返回错误：

- Isolation、Network tools、Root access 与权限开关。
- 后台运行、置顶与主屏文件夹设置。
- Gh0st Store 引擎管理（使用设备上的 App Store）。
- Gh0st 系统更新引擎。
- 经 shell 控制 socket 打开或停止应用。

`postinst` 根据 `/usr/share/gh0st/applications` 是否存在选择启动器条目位置。Stock 系统上条目写入 `/usr/share/APPLaunch/applications/wisputer.desktop`。TUI 通过 `Terminal=true` 在 APPLaunch 中运行；若 Stock 系统的启动器未启动带 `Terminal=true` 的条目，可改用 `ssh cardputer.lan` 后运行 `wisputer tui`。

## 8 系统日志

用户日志默认读取所在平台的启动器单元：Gh0st OS 上为 `gh0st.service`，Stock 系统上为 `APPLaunch.service`。TUI 的 **日志** 页提供横向滚动，长 journal 行可在 53 列面板内查看。

查看系统 journal 需要把设备用户加入 `systemd-journal` 组：

```sh
sudo usermod -aG systemd-journal steve
```

重新登录后生效。也可改用 root 模式。系统日志可选单元为 `wisputer.service`、`gh0st-store.service`、`gh0st-update-install.service`、`gh0st-update-daily.service`、`ssh.service`、`NetworkManager.service`、`tailscaled.service`、`polkit.service`，或留空读取全部系统日志。

## 9 root 模式

默认服务以设备用户运行。需要直接读取系统 journal 时，可添加 systemd drop-in：

```sh
sudo mkdir -p /etc/systemd/system/wisputer.service.d
sudo tee /etc/systemd/system/wisputer.service.d/20-root.conf >/dev/null <<'EOF'
[Service]
User=root
Group=root
EOF
sudo systemctl daemon-reload
sudo systemctl restart wisputer
```

root 模式下：

- 调用 helper 时直接执行 `/usr/libexec/gh0st-helper`，同时设置 `PKEXEC_UID=<设备用户 uid>`。helper 继续校验设备密码与 grace 周期。
- 本地 socket 与证书文件的属主保持为设备用户。
- 写入用户设置文件时，`WriteAtomic` 把属主恢复为设备用户。
- Web 终端仍以设备用户凭据运行。

删除 `20-root.conf` 并重启服务即可恢复非 root 模式。切换后检查 `/var/lib/wisputer` 与用户设置目录的属主：

```sh
sudo chown -R steve:steve /var/lib/wisputer
find /home/steve/.config /home/steve/.local/state -user root -print
```

## 10 卸载与回滚

```sh
sudo apt-get purge wisputer
```

或运行 `sudo sh scripts/uninstall.sh`。

`prerm` 停止并停用 `wisputer.service` 与 `wisputer-cert-refresh.timer`，删除由 `postinst` 安装的启动器条目。`postrm` 删除 drop-in，并在 `purge` 时删除 `/etc/wisputer`、`/var/lib/wisputer` 与 `/run/user/*/wisputer`。用户设置、`/etc/gh0st/*`、Store 状态、apt 配置与其它软件包保持原样。

回滚时安装旧版本 `.deb`。已有配置与状态保留。

## 11 故障排查

| 症状 | 检查 |
|---|---|
| 服务未运行 | `systemctl status wisputer`、`journalctl -u wisputer -n 100 --no-pager`、`ss -ltnp | grep -E ':(443|8080)'`。 |
| 服务启动后立即退出 | 检查 `journalctl -u wisputer` 中的 `tailscale certificate:` 错误。确认 `tailscale status` 显示 `Running`，或改用 HTTP 模板、自有证书。 |
| 端口 443 绑定失败 | 确认没有其它进程占用 443，并检查 `systemctl show -p AmbientCapabilities wisputer.service` 与 `getcap /usr/bin/wisputer`。 |
| 浏览器提示证书错误 | 使用 `https://<MagicDNS 名称>` 访问。IP 地址不在 Tailscale 证书的 SAN 中。检查 `wisputer cert --config /etc/wisputer/config.json --tailscale`。 |
| 浏览器返回 403 | 来源不在 `allowed_cidrs` 中，或反向代理改变了来源地址。 |
| 登录失败或返回 429 | 确认设备用户密码，查看 `Retry-After`，等待退避时间。检查 `unix_chkpwd` 是否存在。 |
| 跨站登录请求 | 从其他 Origin 或带 `Sec-Fetch-Site: cross-site` 的登录请求返回 403，不设置会话 cookie。 |
| 特权操作要求密码或失败 | helper 退出码 10 表示需要密码，11 表示密码错误，12 表示锁定并附带等待秒数。确认 `pkexec`、`/usr/libexec/gh0st-helper` 与 polkit 规则存在。 |
| TUI 启动后退出 | 在 SSH 中运行 `wisputer tui` 查看错误。确认 `wisputer.service` 活跃，且 `/run/user/1000/wisputer/ctl.sock` 存在。 |
| TUI 日志长行显示不全 | 在日志页按 `←`/`→` 或 `z`/`c` 左右滚动，按 `b` 回到行首，按 `7` 右移。 |
| 语言选择未沿用 | 确认 `/var/lib/wisputer/ui.json` 可写、权限 `0600`、属主为设备用户。使用 `--lang` 时本次启动固定为该语言。 |
| 进程信号或系统服务操作要求密码或失败 | 系统范围操作使用设备密码与 `sudo`；确认设备用户在 `sudo` 组且 `sudo`、`systemctl` 可用。用户服务无需密码，但需要可用的 systemd 用户实例。 |
| 用户服务列表为空 | 确认设备存在已启动的 user manager（`user@<uid>.service`），并且 `systemctl --user list-units` 可在设备用户环境下运行。 |
| 应用启停按钮不可用 | 需要 `gh0st-shell` 控制 socket 补丁与运行中的 shell。没有该 socket 时界面显示只读运行状态。 |
| 系统日志不可读 | 把设备用户加入 `systemd-journal` 组，或启用 root 模式。 |
| 上传 `.deb` 被拒 | 页面显示控制字段解析、apt 预演与保护策略结果。常见原因是文件不是 `.deb`、架构不是 `arm64` 或 `all`、包为 Essential 或 Protected、属于受保护包，或预演包含 `Remv`。 |
| Store 详情无应用设置 | 应用需要处于已安装状态，并且 Store 条目对应已扫描的启动器条目。Stock 系统不提供该设置面板。 |
| 打包提示 `dpkg-deb` 缺失 | 在 Linux 或 WSL 中运行 `packaging/build-deb.sh`。Windows 上启用 WSL。 |

`wisputer doctor --config /etc/wisputer/config.json` 以只读方式输出平台、配置摘要、TLS 路径、设备用户、依赖文件、状态目录、运行时目录、用户配置、root 名单、Store catalog、shell ctl socket 与 `gh0st --version`。

## 12 设备写入边界

`wisputer` 在设备上执行以下写入类动作时调用 helper 或 `sudo`，需要设备密码：

- 应用 Isolation、Network tools 与 Root access。
- Store 的安装、卸载与全部更新。
- `.deb` 安装与移除。
- Gh0st 系统更新安装。
- 管理员密码设置与清除（需要设备密码或管理员身份）。
- 进程信号：设备用户自己的进程直接发送；其它用户的进程（以及 root 模式下的全部信号）经设备密码与 `sudo` 发送，结束后清除 sudo 时间戳。PID 1 与 wisputer 守护进程拒绝操作。
- systemd 系统服务操作（启动、停止、重启、重载、启用/禁用开机启动）：经设备密码与 `sudo` 执行，结束后清除 sudo 时间戳。systemd 用户服务以设备用户身份直接执行。
- 界面语言偏好：写入 `/var/lib/wisputer/ui.json`（`0600`）。

应用 grants、后台运行、置顶与文件夹修改写入用户配置文件，并在下次启动时生效。对真机执行这些写入操作前，先确认对应应用、包或更新的回滚方式。
