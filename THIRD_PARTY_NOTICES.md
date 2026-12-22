# Third-Party Notices

wisputer 自身代码采用 MIT 许可（见 `LICENSE`）。二进制与发行包内嵌/包含下列成熟第三方
组件；各自保留其原始许可证与版权声明。前端资源固定版本存放于 `web/static/vendor/`，
Go 依赖全部存放于 `vendor/`（`go mod vendor` 生成），构建无需联网。

## 前端 / 内嵌静态资源

| 组件 | 版本 | 许可 | 来源 | 仓库内位置 | 许可证文件 |
|---|---|---|---|---|---|
| Tabler Core（CSS/JS，含 Bootstrap 等打包插件） | 1.8.5 | MIT | npm `@tabler/core@1.8.5` / https://github.com/tabler/tabler | `web/static/vendor/tabler/tabler.min.css`、`tabler.min.js` | `web/static/vendor/tabler/LICENSE` |
| Tabler Icons（内嵌 33 个使用中的 SVG 图标） | 3.61.0 | MIT | npm `@tabler/icons@3.61.0` / https://github.com/tabler/tabler-icons | `web/static/icons/*.svg` | `web/static/icons/LICENSE` |
| htmx | 2.0.11 | 0BSD（Zero-Clause BSD） | npm `htmx.org@2.0.11` / https://github.com/bigskysoftware/htmx | `web/static/vendor/htmx/htmx.min.js` | `web/static/vendor/htmx/LICENSE` |
| xterm.js | 6.0.0 | MIT | npm `@xterm/xterm@6.0.0` / https://github.com/xtermjs/xterm.js | `web/static/vendor/xterm/xterm.js`、`xterm.css` | `web/static/vendor/xterm/LICENSE` |
| xterm addon-fit | 0.11.0 | MIT | npm `@xterm/addon-fit@0.11.0` | `web/static/vendor/xterm/addon-fit.js` | `web/static/vendor/xterm/LICENSE` |
| xterm addon-web-links | 0.12.0 | MIT | npm `@xterm/addon-web-links@0.12.0` | `web/static/vendor/xterm/addon-web-links.js` | `web/static/vendor/xterm/LICENSE` |

SHA-256（vendored 文件）：

```
b8d8fa356f7b778ae9cb0775cc4933c0158d456215fe92c7c367179403383106  web/static/vendor/tabler/tabler.min.css
e4123708bf00a4cd607c57d01d67752a42ed25bef162d376bfc037d2d5928a99  web/static/vendor/tabler/tabler.min.js
d6fdc75f204e6bdefa99b69bf1e6d4ac69b8a364f77929f45c13476b4000f717  web/static/vendor/htmx/htmx.min.js
14903579ff54664cd72f8e8699e6961a6272c21863ec1c3b118cdc8af5d4a972  web/static/vendor/xterm/xterm.js
854a7c0fb70e8b1a083c16797ab827299fb18744f5ad34f227b48337e33293c6  web/static/vendor/xterm/xterm.css
ba3ea256ce0620a0992a197d6c9baea64823fc93d8da07a9e366ca9943c18527  web/static/vendor/xterm/addon-fit.js
b74864125ef3889753b94e61eb4dabb99b2a27f920f0c9a7bd53cbe6d10f032a  web/static/vendor/xterm/addon-web-links.js
```

说明：
- Tabler 1.8.5 的 npm 包未包含仓库根 `LICENSE`；`web/static/vendor/tabler/LICENSE`
  取自上游 `tabler/tabler` 仓库 `main` 分支的 MIT 许可证（Copyright 2018-2026 The Tabler
  Authors），与 `tabler.min.js` 头部声明一致。
- Tabler Core 的 JS bundle 内打包了 Bootstrap 5.3.x 等 MIT 许可的组件（见文件头注释）。
- 图标从 `@tabler/icons` 的 outline 分类复制；`download.svg` 为补齐模板缺失图标后加入。
- 应用图标 `packaging/icons/wisputer.png` 为本项目自行绘制的简单终端提示符图形，不使用
  第三方图标。

| ZeroDesk CP0 应用图标美术（`zd-icons/*.webp`） | 提交 5b49344 | MIT | https://github.com/richardhxwang/ZeroDesk | `web/static/zd-icons/` | `web/static/zd-icons/LICENSE` |
| ZeroDesk CP0 内置矢量壁纸（`dunes` / `ridges` 等） | 提交 5b49344 | MIT | https://github.com/richardhxwang/ZeroDesk | `web/static/wallpapers/` | `web/static/wallpapers/LICENSE` |
| wayvnc（linux/arm64 修补版辅助程序） | 0.9.1 + 本地补丁 | ISC | https://github.com/any1/wayvnc | `internal/server/vdesk_tools/wayvnc-linux-arm64` | `internal/server/vdesk_tools/README.md` |

## Go 模块（`go.mod` / `vendor/modules.txt`）

所有依赖在 `vendor/` 内保留原始 `LICENSE`/`LICENSE.txt`（如模块发布时包含）。

| 模块 | 版本 | 许可 |
|---|---|---|
| github.com/charmbracelet/bubbletea | v1.3.11 | MIT |
| github.com/charmbracelet/lipgloss | v1.1.1 | MIT（间接依赖） |
| github.com/charmbracelet/colorprofile | v0.4.1 | MIT |
| github.com/charmbracelet/x/ansi | v0.11.6 | MIT |
| github.com/charmbracelet/x/cellbuf | v0.0.15 | MIT |
| github.com/charmbracelet/x/term | v0.2.2 | MIT（由 Charmbracelet 发布） |
| github.com/aymanbagabas/go-osc52/v2 | v2.0.1 | MIT |
| github.com/clipperhouse/displaywidth | v0.9.0 | MIT |
| github.com/clipperhouse/stringish | v0.1.1 | MIT |
| github.com/clipperhouse/uax29/v2 | v2.5.0 | MIT |
| github.com/coder/websocket | v1.8.17 | ISC 风格许可（见 `vendor/.../LICENSE.txt`） |
| github.com/creack/pty | v1.1.24 | MIT |
| github.com/erikgeiser/coninput | v0.0.0-20211004153227-1c3628e74d0f | MIT（仅 Windows 构建使用） |
| github.com/lucasb-eyer/go-colorful | v1.3.0 | MIT |
| github.com/mattn/go-isatty | v0.0.20 | MIT |
| github.com/mattn/go-localereader | v0.0.1 | MIT（Copyright Yasuhiro Matsumoto） |
| github.com/mattn/go-runewidth | v0.0.33 | MIT |
| github.com/muesli/ansi | v0.0.0-20230316100256-276c6243b2f6 | MIT |
| github.com/muesli/cancelreader | v0.2.2 | MIT |
| github.com/muesli/termenv | v0.16.0 | MIT |
| github.com/rivo/uniseg | v0.4.7 | MIT |
| github.com/xo/terminfo | v0.0.0-20220910002029-abceb7e1c41e | MIT |
| golang.org/x/crypto | v0.62.0 | BSD-3-Clause |
| golang.org/x/sys | v0.51.0 | BSD-3-Clause |
| golang.org/x/term | v0.49.0 | BSD-3-Clause |
| golang.org/x/text | v0.45.0 | BSD-3-Clause |

Go 工具链标准库（`embed`、`net/http`、`html/template`、`crypto/tls` 等）随 Go 发布，
版权归 The Go Authors（BSD-3-Clause）。

## 交互参考（不含代码）

TUI 的布局、底部动作条（键 4–8）、按键语义与 16 色索引约定参照 M5Stack Peers
（`InstantComet/cz-peers`，MIT）的公开行为；wisputer 的 Go/Bubble Tea 实现为独立编写，
未复制其源代码。详见 `PLAN.md` §4.1 与附录 A。

## 明确排除

`r-morato/zerodesk`：未使用、未引用、未复制其任何代码或资源。
`richardhxwang/ZeroDesk`（CP0）仅复用浏览器桌面 UI 外壳与壁纸（见下节），
未复制其应用控制或后端代码。


## noVNC (browser VNC client)

- Version: @novnc/novnc 1.6.0 (vendored under `web/static/vendor/novnc/`, copied from the ZeroDesk CP0 Linux desktop integration).
- License: MPL-2.0 (core library); see `web/static/vendor/novnc/LICENSE.txt` and `AUTHORS`.
- `web/static/vendor/novnc/novnc.bundle.js` is generated from the vendored CommonJS `lib/` modules into a single browser IIFE (the async WebCodecs H264 capability probe is disabled so loading is synchronous).
- Source: https://github.com/novnc/noVNC


## ZeroDesk CP0 desktop (adapted)

- The browser desktop shell (`web/templates/desktop.html`, `web/static/zerodesk.css`, `web/static/zerodesk.js`) adapts the layout, Dock magnification/traffic-light window behavior, Launchpad, top bar and theme tokens from ZeroDesk CP0 (`richardhxwang/ZeroDesk`, MIT).
- Wallpapers `web/static/wallpapers/{ridges,dunes}-{light,dark}.svg` are copied from ZeroDesk CP0 (`ui/public/wallpapers`, MIT).
- Only the desktop UI shell is reused; no ZeroDesk control/backend code is copied.
