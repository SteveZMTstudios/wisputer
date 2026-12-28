<p align="center">
  <img src="assets/icon.png" alt="Wisputer 图标" width="128" height="128">
</p>

# wisputer

[![CI](https://github.com/SteveZMTstudios/wisputer/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/SteveZMTstudios/wisputer/actions/workflows/ci.yml)
[![Release](https://github.com/SteveZMTstudios/wisputer/actions/workflows/release.yml/badge.svg?branch=main)](https://github.com/SteveZMTstudios/wisputer/actions/workflows/release.yml)
[![Latest release](https://img.shields.io/github/v/release/SteveZMTstudios/wisputer)](https://github.com/SteveZMTstudios/wisputer/releases)
[![License](https://img.shields.io/github/license/SteveZMTstudios/wisputer)](LICENSE)
[![Go version](https://img.shields.io/github/go-mod/go-version/SteveZMTstudios/wisputer)](go.mod)
[![Platform](https://img.shields.io/badge/platform-Cardputer%20Zero%20%7C%20Linux-blue)](INSTALL.md)

wisputer 是面向 M5Stack Cardputer Zero 与 Linux 服务器的网页和终端管理面板。单个 Go 二进制文件提供后台服务、浏览器界面和 TUI，支持 Gh0st OS、stock Cardputer Zero 与通用 Debian/Ubuntu 系统。

## 功能

- **仪表盘**：系统信息、CPU 与 30 点趋势图、内存、Swap/zram、磁盘、温度、电池、网络、服务状态和监听端口；每 2 秒刷新。
- **浏览器桌面**：`/desktop` 提供 ZeroDesk CP0 风格桌面，窗口内打开文件、终端、软件包、摄像头、设置等管理页面。
- **文件管理器**：筛选、排序、多选删除、打包下载、图片/视频/音频/文本预览、多文件与拖拽上传；支持文本编辑。未挂载的 U 盘与 SD 卡可直接列出并挂载。
- **软件包**：可用、已安装、可更新三个分类；支持仓库搜索、`.deb` 上传与依赖预演、安装、移除、升级、APT 源配置和实时任务日志。
- **终端**：xterm.js + WebSocket 多标签登录 shell；移动端提供 Esc、Tab、Ctrl、Alt、方向键、`^C` 和粘贴快捷栏。
- **摄像头**：实时 MJPEG 画面、180° 旋转、时间叠加、全屏、快照、麦克风监听和浏览器本地 WebM 录制；支持可撤销的拉流令牌。
- **虚拟桌面**：通过浏览器查看和控制现有 HDMI/Wayland 桌面；无现有桌面时自动启动 headless sway + wayvnc，并在最后一个客户端断开后停止。
- **日志、进程与服务**：查看用户 journal、系统 journal 和 `dmesg`；管理进程与 systemd 服务。
- **应用与 M5 Store**：查看应用状态、置顶、文件夹、后台运行与沙箱权限；浏览和管理 M5 Store 应用。
- **查找设备**：以 100% 音量播放内嵌提示音 8 秒，播放期间可停止。
- **主题与语言**：浅色、深色、跟随系统；中文与英文界面。
- **TUI**：在设备或 SSH 中提供仪表盘、进程、服务、应用、Store、软件包、日志和关于页面。
- **Passkey**：支持 FIDO2/WebAuthn 登录，可在设置页创建和删除凭证。

## 开始使用

1. 在设备上生成一次性浏览器配对码：

   ```sh
   wisputer pair
   ```

   也可以在 TUI 的**关于**页按 `p` 生成。

2. 打开命令输出的地址，输入配对码登录。默认会话保持 60 天；勾选**临时会话**可使用 3 小时会话。

3. 登录后访问：
   - `/`：仪表盘
   - `/desktop`：浏览器桌面
   - `/files`：文件管理器
   - `/packages`：软件包
   - `/terminal`：Web 终端
   - `/webcam`：摄像头
   - `/virtual-desktop`：虚拟桌面
   - `/settings`：设置与关于

4. 在设备上打开 Wisputer 应用，或通过 SSH 运行 `wisputer tui`，可进入终端界面。

构建和安装步骤见 [INSTALL.md](INSTALL.md)。

## 配置

配置文件位于 `~/.config/wisputer/config.json`，可选；文件不存在时使用默认值。修改后重启服务：

```sh
systemctl restart wisputer
```

示例：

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
  "session": { "remember_days": 60, "temporary_hours": 3 },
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

- `tls.tailscale` 为 `true` 时，服务通过 `tailscale cert` 获取并自动续期证书。无 Tailscale 的服务器可在安装时使用 `http://<host>:8080` 配置。
- `trusted_proxies` 中的 CIDR 表示可信反向代理；仅来自这些地址的请求会读取 `X-Forwarded-For` 和 `X-Real-IP`。
- `auth.device_user` 指定执行特权操作时使用的设备账户，默认 `steve`。
- 状态与运行数据位于 `~/.local/state/wisputer/`，包括会话、上传文件、任务日志、Webcam 令牌和 TLS 证书。

## 运行方式

- 后台服务以设备用户身份运行；特权操作通过 `gh0st-helper` 或 `sudo` 执行。
- 浏览器使用一次性配对码登录，也可使用 Passkey。
- 文件管理器可写用户主目录与可写挂载卷；`/tmp`、`/var/log`、`/etc` 只读浏览。
- 受保护的系统软件包由系统维护。

## 命令行

```text
wisputer serve [--config FILE]                    启动守护进程
wisputer tui [--socket PATH] [--lang zh|en] [--compact]
                                                  打开 TUI
wisputer pair [--socket PATH]                     生成一次性浏览器配对码
wisputer web [status|on|off] [--socket PATH]      查看或开关 Web 面板
wisputer gen-cert [--host a,b] [--cert FILE] [--key FILE]
                                                  生成自签名 TLS 证书
wisputer cert [--tailscale] [--domain NAME] [--cert FILE] [--key FILE] [--force] [--quiet]
                                                  获取或续期 Tailscale 证书
wisputer doctor [--config FILE]                   只读部署自检
wisputer version                                  显示版本
```

更多参数可通过 `wisputer <command> --help` 查看。

## 构建与测试

Windows：

```powershell
.\scripts\build.ps1
```

Linux / WSL：

```bash
bash scripts/build.sh
```

默认构建 `arm64`、`amd64`、`riscv64`，产物位于 `bin/` 和 `dist/`。测试命令：

```sh
go vet ./...
go test ./... -count=1
go test -race ./internal/... -count=1
```

## 第三方组件

前端组件、Go 依赖及内嵌资源的许可证与来源见 [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md)。
