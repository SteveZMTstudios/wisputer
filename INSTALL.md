# wisputer 安装与使用

wisputer 提供 Cardputer Zero 的 Web 管理面板、浏览器桌面、虚拟桌面与 TUI。支持 Gh0st OS 与 stock APPLaunch 系统。

## 1 前置条件

- Go 1.26 或更高版本（构建）。
- Linux 或 WSL，含 `dpkg-deb`（打包 `.deb`）。
- 设备端：`systemd`、`unix_chkpwd`；Gh0st OS 上的隔离/Store/更新操作需要 `gh0st-helper` 与 `pkexec`。
- 虚拟桌面需要 `sway`、`wayvnc`、`foot`（`Recommends`，可另行安装）。

## 2 构建

Windows：

```powershell
.\scripts\build.ps1 -Version 0.3.0
```

Linux / WSL：

```bash
bash scripts/build.sh 0.3.0
```

产物：`bin/wisputer-linux-arm64` 与 `dist/wisputer_0.3.0_arm64.deb`。

## 3 安装

```sh
scp dist/wisputer_0.3.0_arm64.deb cardputer.lan:/tmp/
ssh -t cardputer.lan
sudo dpkg -i /tmp/wisputer_0.3.0_arm64.deb
systemctl status wisputer
```

包内文件：

| 路径 | 说明 |
|---|---|
| `/usr/bin/wisputer` | 静态 arm64 二进制。 |
| `/usr/lib/systemd/system/wisputer.service` | 以 UID 1000 运行，授予 `CAP_NET_BIND_SERVICE` 绑定 443；可启动 `pkexec`、`sudo`、`apt-get`、`systemctl` 等特权子进程。 |
| `/usr/share/APPLaunch/applications/wisputer.desktop` | 启动器条目，`Exec=/usr/bin/wisputer tui`。 |
| `/usr/share/APPLaunch/share/images/wisputer.png` | 启动器图标。 |
| `/usr/share/doc/wisputer/` | 文档、模板与第三方声明。 |

`postinst` 清理旧版遗留的 systemd drop-in、证书定时器与 `/usr/share/gh0st/applications` 条目，重新加载并启用服务；不修改 apt 源、preferences、Tailscale 或其它软件包。

## 4 首次使用

1. 打开 `https://cardputer.tail02c4c8.ts.net/`（或配置的监听地址）。
2. 使用设备用户（默认 `steve`）密码或已设置的独立管理员密码登录。管理员密码可用以下命令管理：

   ```sh
   wisputer passwd --config ~/.config/wisputer/config.json
   wisputer passwd --stdin --clear
   ```

3. 登录后进入仪表盘；打开 **桌面** 进入窗口化 Web 桌面，Dock 中包括仪表盘、文件、终端、应用、M5 Store、软件包与更新、服务、进程、日志、虚拟桌面和设置。
4. 设备端可打开 **Wisputer** 应用进入 TUI，或 `ssh cardputer.lan` 后运行 `wisputer tui`。

### Web 桌面与虚拟桌面

- **桌面** `/desktop`：窗口可拖动、缩放（拖拽边缘）与双击标题栏最大化；每个窗口是同一登录会话下的管理页面，可同时打开多个窗口。
- **文件** `/files`：浏览设备文件；上传、新建文件夹、重命名、删除限制在设备用户主目录内，下载可读取服务账户有权限的文件。
- **终端** `/terminal`：在浏览器中运行登录 shell；活动会刷新会话空闲时间，注销或会话过期会终止 PTY。
- **虚拟桌面** `/virtual-desktop`：首次连接时在后台启动独立的无头 `sway` 与 `wayvnc`（仅监听 `127.0.0.1` 的随机本地端口，无 VNC 认证依赖），Go 服务通过已认证的 WebSocket 转发 RFB 流量；浏览器内置的 RFB 客户端显示画面并发送键鼠事件。最后一个客户端断开 90 秒后自动停止。该桌面与 HDMI 桌面互不影响。
- 若设备没有安装 `sway` / `wayvnc` / `foot`，虚拟桌面页面会返回启动失败信息；可执行 `sudo apt-get install sway wayvnc foot`。

### 特权操作与认证

- Gh0st OS 应用隔离、Network tools、Root access、Store 安装/卸载/升级/刷新、系统更新：通过 `pkexec /usr/libexec/gh0st-helper` 执行，helper 校验设备密码并负责失败锁定与 5 分钟宽限。
- 上传 `.deb` 安装/卸载、进程信号（其它用户）、systemd 服务启停：通过 `sudo` 执行固定命令（`apt-get`、`kill`、`systemctl`），设备密码经 stdin 传给 sudo，操作结束后清除 sudo 时间戳。
- 面板不保存设备密码；密码输入框只在操作需要时出现。

## 5 TUI 按键

| 按键 | 动作 |
|---|---|
| `4` / `Esc` | 返回。过滤或输入状态下清空/退出；根页面退出程序（`q` 同样退出）。 |
| `5`、`6`、`7` | 执行底部动作条对应动作。 |
| `8` | 打开页面菜单。 |
| `f`/`↑`、`x`/`↓` | 上下移动或滚动列表；`PgUp`/`PgDn` 翻页。 |
| `z`/`←`、`c`/`→` | 日志页左右滚动。 |
| `Enter`、`→` | 打开或确认。 |
| `/` | 过滤列表。 |
| `?` | 帮助。 |
| `l` | 切换界面语言（中文 / English），选择持久保存。 |
| `b`、`g` | 日志回到行首、回到顶部。 |
| `s`、`k`、`r` | 进程页排序、信号菜单、刷新；应用页切换运行/配置视图。 |

## 6 配置

默认配置位于 `~/.config/wisputer/config.json`，文件缺失时使用内置默认值。修改后重启服务：

```sh
systemctl restart wisputer   # 或在设备上重启
```

常用配置：

```json
{
  "listen": "0.0.0.0:443",
  "lan_only": true,
  "allowed_cidrs": ["127.0.0.0/8", "::1/128", "10.0.0.0/8", "172.16.0.0/12",
                    "192.168.0.0/16", "169.254.0.0/16", "100.64.0.0/10",
                    "fc00::/7", "fe80::/10"],
  "tls": { "enabled": true, "tailscale": true, "tailscale_min_validity_hours": 720 },
  "auth": { "device_user": "steve", "allow_device_password": true },
  "session": { "idle_minutes": 30, "absolute_hours": 12 },
  "limits": { "max_upload_mb": 256, "max_terminal_sessions": 4,
              "login_failures": 3, "login_backoff_seconds": 5,
              "login_backoff_max_seconds": 300, "max_body_kb": 64 },
  "logging": { "level": "info" }
}
```

HTTP 8080 或自有证书：关闭 `tls.enabled`（或设置 `tls.tailscale=false` 并提供 `tls.cert`/`tls.key`）。证书存放在 `~/.local/state/wisputer/tls/`；`wisputer cert --tailscale` 或 TUI 关于页 `c` 可续期，守护进程下次 TLS 握手自动读取新证书。

## 7 日志与卸载

- 日志：`journalctl -u wisputer -f` 或 `journalctl --user -u wisputer -f`（按部署方式）。
- 卸载：`sudo apt-get purge wisputer`。删除自身文件并清理旧版 `/etc/wisputer`、`/var/lib/wisputer` 残留；用户目录中的 `~/.config/gh0st`、`~/.config/cardputerzero`、`~/.local/state/gh0st`、`~/.config/wisputer`、`~/.local/state/wisputer` 保留，需要时手动删除。


## 8 Ubuntu / Debian 普通服务器

同一个 `.deb` 可以安装在普通 Ubuntu/Debian 服务器（不要求 Gh0st OS 或 Cardputer 硬件）：

```sh
sudo dpkg -i wisputer_0.3.0_arm64.deb   # 架构与主机一致时
```

- `postinst` 选择 UID 1000 账户（不存在时选择第一个普通登录用户），为该用户创建 `~/.config/wisputer/config.json` 和 `~/.local/state/wisputer`。
- 未运行 Tailscale 的主机自动使用 `http://<host>:8080`；有 Tailscale 运行时使用 443/HTTPS。
- 登录用户名默认为该服务器账户；若账户未设置登录密码，可设置独立管理员密码：

  ```sh
  wisputer passwd --config ~/.config/wisputer/config.json --stdin < new-password.txt
  ```

  或在终端交互运行 `wisputer passwd`。
- 特权操作（进程信号、服务、`.deb` 安装/移除）通过该账户的 `sudo` 执行；请确保该用户在 `sudo` 组。Gh0st 专用功能（M5 Store、应用隔离、Gh0st 更新引擎）在普通 Ubuntu 上不可用，其它仪表盘、进程、服务、日志、终端、文件、软件包、桌面和虚拟桌面功能均可用。
- 虚拟桌面需要安装 `sway wayvnc foot`（Debian/Ubuntu 软件源提供）；不安装不影响其余功能。
