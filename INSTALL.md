# wisputer 安装与部署

目标设备：Cardputer Zero，Gh0st OS（Debian 13 trixie arm64，414 MB RAM，默认设备用户 `steve`），
示例主机名 `cardputer.lan`（`192.168.1.148`）。默认 Web 端口 `8080`。

## 1. 前置条件

| 用途 | 需要 |
|---|---|
| 构建 Go 二进制 | Go 1.26+（`go.mod`/`vendor/` 已固定依赖，离线可构建） |
| 打包 `.deb` | Linux 或 WSL，含 `dpkg-deb`（Windows 下 `scripts/build.ps1` 自动调用 WSL `Ubuntu-24.04`） |
| 部署 | 到设备的 SSH 免密密钥登录（`ssh cardputer.lan` 可用）；部署时交互输入设备密码 |
| 设备运行 | systemd、`sudo`、`pkexec` + `gh0st-helper`、`unix_chkpwd`（`libpam-modules`）——Gh0st OS 默认自带 |

设备上已有 ZeroDesk 安装（`zerodesk-cp0`/`zerodesk`）时不需要、也不应该先卸载它们：
wisputer 默认使用 8080（不与 80/8686/8443 冲突），部署脚本不会动它们。

## 2. 构建

Windows：

```powershell
.\scripts\build.ps1 -Version 0.1.0
# -> bin/wisputer-linux-arm64
# -> dist/wisputer_0.1.0_arm64.deb (+ .sha256)
```

- 仅重新编译二进制（不打包）：`.\scripts\build.ps1 -Version 0.1.0 -SkipDeb`。
- 若 WSL 发行版不叫 `Ubuntu-24.04`：`.\scripts\build.ps1 -WslDistro <name>`。

Linux / WSL：

```bash
bash scripts/build.sh 0.1.0
```

构建参数：`GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -mod=vendor -trimpath -ldflags="-s -w -X main.version=0.1.0"`。
`vendor/` 与 `web/static/vendor/` 已随仓库提供，不需要联网下载依赖。

## 3. 部署

### 3.1 自动脚本（推荐）

```powershell
.\scripts\deploy.ps1 -Version 0.1.0
```

步骤：`scp` 上传 `dist/wisputer_0.1.0_arm64.deb` 到 `/tmp/` → 交互式隐藏输入设备密码 →
`ssh cardputer.lan "sudo -S -p '' dpkg -i /tmp/wisputer_0.1.0_arm64.deb; ..."`（密码仅经 stdin，
不落盘、不打印、不进命令行/历史）→ 自动校验 `systemctl is-active wisputer`、
`wisputer doctor` 与 `http://127.0.0.1:8080/login` 返回 200。

参数：`-HostName`（默认 `cardputer.lan`）、`-SkipVerify`。脚本不会修改 apt 源/preferences、
Tailscale、`/etc/gh0st/*` 或其它软件包。

### 3.2 手动部署

```bash
scp dist/wisputer_0.1.0_arm64.deb cardputer.lan:/tmp/
ssh -t cardputer.lan
sudo dpkg -i /tmp/wisputer_0.1.0_arm64.deb
systemctl status wisputer --no-pager
wisputer doctor --config /etc/wisputer/config.json
```

包内容：

| 路径 | 说明 |
|---|---|
| `/usr/bin/wisputer` | 静态 arm64 二进制 |
| `/lib/systemd/system/wisputer.service` | 系统服务（`User=steve`、`KillMode=process`、内存/任务/`Nice` 限制） |
| `/usr/share/gh0st/applications/wisputer.desktop` | 设备上的 **Wisputer** 应用条目（`Terminal=true`、`X-Gh0st-Sandbox=false`） |
| `/usr/share/APPLaunch/share/images/wisputer.png` | 应用图标 |
| `/usr/lib/wisputer/config.example.json` | 默认配置模板（`postinst` 用它创建 `/etc/wisputer/config.json`） |
| `/usr/share/doc/wisputer/` | 文档、示例配置、第三方许可证（注意：Gh0st OS 的 dpkg `path-exclude` 只保留其中的 `copyright`，完整文档在仓库 `README.md`/`INSTALL.md`/`SECURITY.md`） |
| `/etc/wisputer/config.json` | 仅当不存在时由 `postinst` 创建：`0640 root:steve` |
| `/var/lib/wisputer/` | 状态目录（`0700 steve:steve`）：会话、管理员哈希覆盖、作业日志、上传临时文件 |

`postinst` 执行 `systemctl daemon-reload`、`systemctl enable wisputer.service`、
`systemctl restart wisputer.service`；服务启动失败只警告不阻塞 `dpkg`。服务启动时创建
`/run/user/1000/wisputer/ctl.sock`（目录 0700、socket 0600）。

### 3.3 手动安装（不使用 deb）

```bash
sudo install -m 0755 bin/wisputer-linux-arm64 /usr/bin/wisputer
sudo install -d -m 0755 /etc/wisputer
sudo install -m 0640 packaging/config.json /etc/wisputer/config.json
sudo chown root:steve /etc/wisputer/config.json
sudo install -m 0644 packaging/wisputer.service /lib/systemd/system/wisputer.service
sudo install -m 0644 packaging/wisputer.desktop /usr/share/gh0st/applications/wisputer.desktop
sudo install -D -m 0644 packaging/icons/wisputer.png /usr/share/APPLaunch/share/images/wisputer.png
sudo install -d -m 0700 -o steve -g steve /var/lib/wisputer
sudo systemctl daemon-reload && sudo systemctl enable --now wisputer
```

（`wisputer.desktop` 放在 `/usr/share/gh0st/applications` 属于系统自带应用，因此需要
`X-Gh0st-Sandbox=false` 才能在 gh0st-term 中运行；如果设备上的 Gh0st 对自家目录图标处理
不同，可改放到 `/usr/share/APPLaunch/applications`，并在应用详情里把 Isolation 设为 off。）

## 4. 首次使用

1. 浏览器打开 `http://cardputer.lan:8080`（或 `http://192.168.1.148:8080`）。
2. 输入设备用户 `steve` 的**设备密码**登录。密码只经 stdin 交给 `unix_chkpwd` 校验，
   不写入任何文件/日志。
3. 设备端打开 **Wisputer** 应用（或在 SSH 里运行 `wisputer tui`），直接连接本机 socket，
   无需再次登录；特权动作仍会要求设备密码（helper 成功后 5 分钟内共享 grace）。
4. 可选：在 Web **设置** 页设置**独立管理员密码**（需要输入设备密码）。设置后可用它
   单独登录 Web（`admin` 会话），设备密码仍可用于特权操作；修改时会吊销其他会话。
   命令行等价：`sudo wisputer passwd`（交互式两次输入）或
   `printf '%s\n' "$PW" | sudo wisputer passwd --stdin`（避免进入 shell 历史）；
   `sudo wisputer passwd --clear` 清除。Web 设置的管理员哈希保存在
   `/var/lib/wisputer/admin.json`（0600），优先于 `config.json` 中的初始哈希。

### 界面语言

- Web：按 `Accept-Language` 或 cookie `wisputer_lang`；`/lang/zh`、`/lang/en` 切换。
- TUI：`--lang zh|en`，否则读取 `WISPUTER_LANG`、`LC_ALL`/`LANG`，默认英文；根页面/关于页按
  `L` 可即时切换中英文。

### TUI 按键速查

- `4` 返回（过滤/编辑时清空或退出输入；根页面退出）；`5/6/7` 执行底部动作条对应动作；
  `8`（≡，也显示为 `≡`）打开当前页动作菜单。
- `F`/`↑` 上、`X`/`↓` 下（或方向键），`PgUp`/`PgDn` 翻页，`Enter`/`→`/`c` 打开/确认。
- `/` 过滤列表；`?` 帮助；`q`/`Esc`/`←`/`z` 返回（根页面 `q` 退出）。
- 确认框：`5`=否、`7`=是（`y`/`n` 亦可）。输入/过滤/密码态：底部动作条隐藏，数字按字符
  输入，密码显示为 `*`；`Del` 删除/为空时返回。
- 过滤态下 `Esc`/`←` 或空过滤按退格清除过滤；过滤未清空时 `4` 先清过滤。

## 5. 配置详解（`/etc/wisputer/config.json`）

| 字段 | 默认 | 说明 |
|---|---|---|
| `listen` | `0.0.0.0:8080` | 监听地址；仅本机可设 `127.0.0.1:8080`（此时 TUI 仍可用本地 socket） |
| `lan_only` | `true` | 仅允许 `allowed_cidrs` 来源；公网返回 403 文本 |
| `allowed_cidrs` | 回环/私网/链路本地/`100.64.0.0/10`/`fc00::/7`/`fe80::/10` | 白名单 CIDR 或单个 IP；缺省字段自动填默认列表 |
| `tls.enabled` / `tls.cert` / `tls.key` | `false` / 空 | 开启后 `serve` 直接以 TLS 监听；`cert`/`key` 不能为空 |
| `auth.device_user` | `steve` | 设备用户名（不能含空白、`:`、`/`） |
| `auth.allow_device_password` | `true` | 是否允许设备密码登录 Web |
| `auth.admin_password_hash` | 空 | 初始独立管理员密码哈希（`wisputer passwd` 写入）；Web 修改会另存到 `/var/lib/wisputer/admin.json` |
| `session.idle_minutes` | `30` | 空闲超时（滑动） |
| `session.absolute_hours` | `12` | 绝对会话时长 |
| `limits.max_upload_mb` | `256` | `.deb` 上传大小上限 |
| `limits.max_terminal_sessions` | `4` | 并发 Web 终端上限 |
| `limits.login_failures` | `3` | 免费失败次数；之后 `login_backoff_seconds` 起指数退避 |
| `limits.login_backoff_seconds` / `login_backoff_max_seconds` | `5` / `300` | 登录退避参数（按 IP 与全局） |
| `limits.max_body_kb` | `64` | 普通请求体上限（上传端点除外） |
| `logging.level` | `info` | `debug`/`info`/`warn`/`error`；不记录密码、cookie、CSRF、请求体、终端内容 |

修改后 `sudo systemctl restart wisputer`。`/etc/wisputer/config.json` 不是 dpkg conffile，
升级不会覆盖；`--purge` 才删除。

## 6. HTTPS

```sh
sudo wisputer gen-cert --host cardputer.lan,192.168.1.148 --days 825
# 写入 /etc/wisputer/tls.crt (0644) 与 /etc/wisputer/tls.key (0600)，打印 SHA-256 指纹
```

然后编辑 `/etc/wisputer/config.json`：

```json
"tls": { "enabled": true, "cert": "/etc/wisputer/tls.crt", "key": "/etc/wisputer/tls.key" }
```

`sudo systemctl restart wisputer`。也可用自己的证书/私钥。开启后 cookie 带 `Secure`、
HSTS；Web 端连接地址改为 `https://cardputer.lan:8080`。自签证书首次访问需在浏览器确认
例外，或把 `tls.crt` 导入客户端信任。`wisputer doctor` 会显示 TLS 是否启用。

## 7. 系统日志（可选）

默认只显示 `steve` 用户的 `gh0st.service` 日志。要查看系统 journal（单元白名单：
`wisputer.service`、`gh0st-store.service`、`gh0st-update-install.service`、
`gh0st-update-daily.service`、`ssh.service`、`NetworkManager.service`、`tailscaled.service`、
`polkit.service`，或留空 = 全部系统日志）：

```sh
sudo usermod -aG systemd-journal steve
```

重新登录（或重启会话）后生效；`journalctl` 输出按控制字符清洗、截断。也可不修改用户组，
改用 root 模式（见下）。

## 8. 以 root 运行（可选）

```sh
sudo mkdir -p /etc/systemd/system/wisputer.service.d
sudo tee /etc/systemd/system/wisputer.service.d/root.conf >/dev/null <<'EOF'
[Service]
User=root
Group=root
EOF
sudo systemctl daemon-reload && sudo systemctl restart wisputer
```

- root 模式下 helper 直接执行但仍带 `PKEXEC_UID=<device uid>`，helper 依然校验设备密码/grace；
  非 root 时走 `pkexec /usr/libexec/gh0st-helper`。
- 运行目录/socket 会 chown 给设备用户（`steve`），TUI 仍以 `steve` 连接；写
  `~/.config/gh0st/settings.json`、`config.json`、pinned 时自动 chown 回设备用户。
- 优点：可直接读取系统 journal、不受 polkit 对 system service 的限制；代价：守护进程
  自身拥有 root 权限，攻击面变大。仅在需要时启用；默认保持 `User=steve`。

若从 root 模式退回：删除 drop-in、`daemon-reload`、`restart`；检查
`/var/lib/wisputer` 内文件所有权（`chown -R steve:steve /var/lib/wisputer`）。
回退警告：若 root 模式下写入了 `~/.config/gh0st/*` 之外的新文件，用
`find /home/steve/.config /home/steve/.local/state -user root` 检查并 chown 回 `steve`。

## 9. 卸载 / 回滚

```sh
sudo sh scripts/uninstall.sh       # 或：sudo apt-get purge wisputer
```

- 移除：`/usr/bin/wisputer`、`/lib/systemd/system/wisputer.service`、desktop 条目、图标、
  `/etc/wisputer`、`/var/lib/wisputer`、`/run/user/1000/wisputer`。
- 保留：`~/.config/gh0st`、`~/.config/cardputerzero`、`~/.local/state/gh0st`、`/etc/gh0st/*`、
  Store/更新状态、apt 配置、其它软件包（包括 ZeroDesk）。
- 回滚到旧版本：安装旧 `.deb` 即可（`sudo dpkg -i wisputer_<old>_arm64.deb`）；配置与状态保留。
  若需重新生成默认配置：`sudo mv /etc/wisputer/config.json /etc/wisputer/config.json.bak && sudo systemctl restart wisputer`
  （缺失配置会使用默认值，但不会自动写回文件）。

## 10. 故障排查

| 症状 | 检查 |
|---|---|
| 服务未启动 | `systemctl status wisputer`；`journalctl -u wisputer -n 100 --no-pager`；端口占用 `ss -ltnp | grep 8080` |
| 浏览器返回 403 | 来源不在 `allowed_cidrs`（默认仅私网/Tailscale）；或 `lan_only=false` 下反代来源问题 |
| 登录一直失败/被限速 | 确认设备用户 `steve` 的密码；`unix_chkpwd` 是否存在；等待退避（Retry-After）；`wisputer doctor` |
| 特权操作提示需要密码/失败 | helper 退出码 10=需要密码、11=密码错、12=锁定（按提示等待秒数）、1/126/127 看错误信息；确认 `pkexec` 与 `/usr/libexec/gh0st-helper` 存在；`polkit` 规则 |
| TUI 应用启动即退出 | `ssh cardputer.lan` 运行 `wisputer tui` 看错误；确认 `wisputer.service` 活跃且 `/run/user/1000/wisputer/ctl.sock` 存在；desktop 的 `X-Gh0st-Sandbox=false` |
| 应用启停按钮不可用 | 正常：需要可选的 `gh0st-shell` 控制 socket 补丁（见 PLAN.md §7，M6）；当前只读运行状态 |
| 系统日志不可读 | 把 `steve` 加入 `systemd-journal` 组，或使用 root 模式 |
| 上传 `.deb` 被拒 | 查看页面上的预演/错误信息：非 `.deb`、架构非 `arm64/all`、`Essential/Protected`、受保护包、或预演出现任一 `Remv`/受保护变更 |
| 安装脚本提示 `dpkg-deb not found` | 在 Linux/WSL 中运行 `packaging/build-deb.sh`；Windows 需启用 WSL |

`wisputer doctor --config /etc/wisputer/config.json` 会只读检查配置、设备用户 uid、helper/pkexec/sudo/
unix_chkpwd、状态/运行目录、settings/config/pinned/unsandboxed、Store catalog、shell ctl socket、
`gh0st --version`。

## 11. 已知需要人工授权/尚未做的设备操作

- **应用运行/停止/聚焦**：需要 M6 `gh0st-shell` 控制 socket 补丁（计划见 `PLAN.md` §7），
  当前未实现，UI 只读运行状态。
- **写入测试**：隔离开/关、应用 grants/folder/background/pin、Store refresh/安装/卸载、
  `.deb` 安装/卸载、系统更新安装、Web 终端交互等会修改设备或写入 root 文件的操作，需要在
  用户明确批准后再在真机上执行。
- **已有 ZeroDesk**：不会自动停止/卸载；如需释放约 32 MB 内存与 80/8686/8443 端口，由用户
  自行决定并明确授权后再操作。
