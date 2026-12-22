# wisputer 实施计划与现状

wisputer 是面向 **Cardputer Zero** 的自托管管理面板、浏览器桌面与虚拟远程桌面，支持 Gh0st OS 与 stock APPLaunch 系统。

## 已实现

- **后端**：Go 单静态二进制（linux/arm64）、`wisputer.service`（UID 1000，`CAP_NET_BIND_SERVICE`）、配置 `~/.config/wisputer/config.json`、状态 `~/.local/state/wisputer/`、本地控制 socket 与 TUI。
- **Web**：Tabler + HTMX 服务端渲染登录/仪表盘/应用/Store/软件包/服务/进程/日志/文件/设置页面；xterm.js WebSocket 终端；浏览器桌面 `/desktop`（改造自 ZeroDesk CP0：菜单栏/状态栏、可拖动/缩放/最小化/最大化的红黄绿窗口、放大 Dock 与 Launchpad）；虚拟桌面 `/virtual-desktop`（优先 HDMI/Wayland，回退无头 sway + wayvnc，按需启动、WebSocket RFB 转发、noVNC 显示）。
- **管理功能**：
  1. 仪表盘：系统、CPU、内存、存储、温度、电池、网络、更新状态。
  2. 进程 / 任务管理器：`/proc` 排序、过滤、详情、信号（含 sudo 授权给其它用户进程）。
  3. systemd 服务：系统/用户服务列表与 start/stop/restart/reload/enable/disable。
  4. 应用：两目录 `.desktop` 扫描、运行状态（cgroup）、置顶/文件夹/后台运行/配置重载、Gh0st 权限（Isolation、Network、Camera、Microphone、Direct keyboard、Input methods、Network tools、Root access）；应用启停由设备主屏或任务切换器完成（Gh0st shell 没有公开的外部启停接口）。
  5. 软件包：`.deb` 上传、控制字段检查、apt 模拟预演、安装/卸载、已安装与可升级列表、受保护包保护。
  6. M5 Store：目录浏览/搜索/刷新、安装/卸载/升级、进度显示。
  7. 系统更新：检查、安装、停止、自动检查与通道设置。
  8. 日志：用户与系统 journal、过滤、分页、横向滚动（TUI `z`/`c`、`b`、`g`）。
  9. Web 终端：多标签、窗口尺寸、复制粘贴、活动刷新会话。
  10. 文件管理器：浏览/下载/上传/新建目录/重命名/删除。
  11. 浏览器桌面（移动端自适应）与虚拟桌面（优先 HDMI/现有 Wayland，回退无头 sway，noVNC 显示）。
- **认证**：一次性浏览器配对码（`wisputer pair` / TUI 按 `p`）登录；默认 60 天长期会话（30–90 天可配）、可选 3 小时临时会话；会话/CSRF/Origin/登录限速；特权操作经 Gh0st helper（`pkexec`）或 `sudo` 完成，密码不落盘、不进日志。
- **客户端**：TUI（Bubble Tea，参照 M5Stack Peers 布局/动作条/按键，语言偏好持久化）与 Web 共享后端 API；Web 桌面窗口复用同一套管理页面。
- **部署**：`DEBIAN/control`、systemd 单元、`/usr/share/APPLaunch/applications/wisputer.desktop`、postinst/prerm/postrm、构建与部署脚本、文档与测试。

## 主要模块

```
main.go                  CLI：serve/tui/pair/web/gen-cert/cert/doctor/version
internal/config/         配置、TLS 与 Tailscale 证书
internal/auth/           会话、CSRF、登录/特权限速
internal/gh0st/          Gh0st 路径/helper/pkexec/sudo/Store/更新/dpkg/应用设置/cgroup
internal/server/         HTTP 页面、JSON API、PTY 终端、文件、桌面、虚拟桌面
internal/system/         系统概览、进程采集、systemd 服务
internal/tui/            Bubble Tea 终端界面
web/templates/           页面模板（含 files/desktop/virtual_desktop）
web/static/              本地前端库、zerodesk.js/css、wallpapers/、vdesk.js
packaging/               systemd、launcher、图标、deb 维护脚本
```

## 验证

- `go vet ./...`、`go test ./... -count=1`、WSL `go test -race ./internal/...`。
- 设备端：服务启动、登录、管理操作（需设备密码授权）、浏览器桌面（移动端自适应）与虚拟桌面（优先 HDMI/现有 Wayland，回退无头 sway，noVNC 显示）。
