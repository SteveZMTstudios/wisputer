# 安装与使用

wisputer 以单个静态二进制提供 Web 管理面板、浏览器桌面和 TUI，支持 Cardputer Zero（Gh0st OS 或 stock APPLaunch）以及通用 Debian/Ubuntu 服务器。

## 前置条件

- 构建设备：Go 1.26 或更高版本；生成 `.deb` 需要 Linux 或 WSL 中的 `dpkg-deb`。
- 目标设备：systemd、`sudo`、`unix_chkpwd`；sudo 用户组与 UID 1000 账户。
- Gh0st OS 的隔离、Root 权限、M5 Store 和系统更新功能依赖 `gh0st-helper` 与 `pkexec`。
- 虚拟桌面为可选功能，需要 `sway`、`wayvnc` 和 `foot`。
- 摄像头需要 `rpicam-vid`、`rpicam-still` 或 `ffmpeg` + `/dev/video0`。

## 构建

Windows 上运行：

```powershell
.\scripts\build.ps1
```

Linux / WSL 中运行：

```bash
bash scripts/build.sh
```

默认构建 `arm64`、`amd64`、`riscv64`，产物为 `bin/wisputer-linux-<arch>` 和 `dist/wisputer_<version>_<arch>.deb`。版本号读取 `VERSION`；可在命令后传入版本与架构，例如 `bash scripts/build.sh 0.10.0 arm64`。

## 安装到设备

1. 将 `.deb` 复制到设备：

   ```sh
   scp dist/wisputer_0.10.0_arm64.deb cardputer.lan:/tmp/
   ```

2. 登录设备并安装：

   ```sh
   ssh -t cardputer.lan
   sudo dpkg -i /tmp/wisputer_0.10.0_arm64.deb
   ```

3. 检查服务状态：

   ```sh
   systemctl status wisputer
   ```

`postinst` 会创建 systemd drop-in（设备用户不是 UID 1000 时），写入首次使用的配置文件，并将服务设为开机启动。检测到运行的 Tailscale 时配置 `0.0.0.0:443` 与 HTTPS；否则配置 `0.0.0.0:8080` 与 HTTP。安装还会把设备用户加入 `systemd-journal` 组，用于读取系统日志。

安装文件：

- `/usr/bin/wisputer`：静态二进制文件。
- `/usr/lib/systemd/system/wisputer.service`：systemd 服务。
- `/usr/share/APPLaunch/applications/wisputer.desktop`：APPLaunch 应用入口。
- `/usr/share/doc/wisputer/`：README、安装文档、许可证和示例配置。

## 首次登录

1. 在设备上生成一次性配对码：

   ```sh
   wisputer pair
   ```

   或在设备 TUI 的**关于**页按 `p`。

2. 打开命令输出的地址，输入配对码。
3. 登录后打开 `/desktop` 进入浏览器桌面，或直接访问 `/`、`/files`、`/packages` 等页面。
4. 在设备上打开 **Wisputer** 应用；通过 SSH 登录后运行 `wisputer tui` 可打开终端界面。

默认会话保持 60 天。在登录页勾选**临时会话**可创建 3 小时会话。登录页也支持使用已注册的 Passkey 登录。

## 配置

配置文件位于 `~/.config/wisputer/config.json`；文件不存在时使用默认值。修改配置后重启服务：

```sh
systemctl restart wisputer
```

常用字段：

```json
{
  "listen": "0.0.0.0:443",
  "lan_only": true,
  "allowed_cidrs": ["127.0.0.0/8", "::1/128", "10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "169.254.0.0/16", "100.64.0.0/10", "fc00::/7", "fe80::/10"],
  "trusted_proxies": [],
  "tls": {
    "enabled": true,
    "tailscale": true,
    "tailscale_min_validity_hours": 720
  },
  "auth": { "device_user": "steve" },
  "session": { "remember_days": 60, "temporary_hours": 3 }
}
```

- 使用自有证书时，将 `tls.tailscale` 设为 `false`，并设置 `tls.cert` 与 `tls.key`。
- 无 Tailscale 的环境可将 `listen` 设为 `0.0.0.0:8080` 并设置 `tls.enabled` 为 `false`。
- `trusted_proxies` 接受 CIDR 列表；只有来自这些地址的请求会使用 `X-Forwarded-For` 和 `X-Real-IP`。
- `auth.device_user` 是执行特权操作的设备账户。

状态目录为 `~/.local/state/wisputer/`，包含 `sessions.json`、`web.json`、`ui.json`、`webcam.json`、`uploads/`、`jobs/` 和 `vdesk/`。

## TUI 按键

| 按键 | 功能 |
|---|---|
| `4` / `Esc` | 返回上一页或退出输入框 |
| `5`–`7` | 执行底部动作条中的操作 |
| `8` | 打开页面菜单 |
| `f` / `x`、方向键 | 移动焦点 |
| `z` / `c`、左方向键 / 右方向键 | 日志页横向滚动 |
| `Enter` / 右方向键 | 打开或确认 |
| `/` | 过滤列表 |
| `?` | 打开帮助 |
| `l` | 切换中文 / English |
| `b` / `g` | 日志跳到顶部 / 底部 |
| `s` / `k` / `r` | 切换日志来源 / 发送信号菜单 / 刷新 |
| `p` / `7` / `c` / `m` | 关于页生成配对码 / 开关 Web 面板 / 续期证书 / 管理会话 |

## 日志与卸载

查看服务日志：

```sh
journalctl -u wisputer -f
```

升级：

```sh
sudo dpkg -i /tmp/wisputer_0.10.0_arm64.deb
```

卸载软件包：

```sh
sudo apt-get purge wisputer
```

`postrm` 会删除遗留的 `/etc/wisputer` 与 `/var/lib/wisputer`。用户配置和状态保留在设备用户目录：

- `~/.config/wisputer`
- `~/.local/state/wisputer`
- `~/.config/gh0st`
- `~/.config/cardputerzero`
- `~/.local/state/gh0st`

## Ubuntu 与 Debian 服务器

同一 `.deb` 可用于通用 Ubuntu/Debian 服务器，按主机架构选择 `arm64`、`amd64` 或 `riscv64`：

```sh
sudo dpkg -i wisputer_0.10.0_amd64.deb
```

安装脚本优先选择 UID 1000 账户，不存在时选择第一个普通登录用户。安装后在该账户下运行 `wisputer pair` 生成配对码并登录。没有 Tailscale 时默认使用 `http://<host>:8080`。执行特权操作的用户需要位于 `sudo` 组。

需要虚拟桌面时安装依赖：

```sh
sudo apt-get install sway wayvnc foot
```
