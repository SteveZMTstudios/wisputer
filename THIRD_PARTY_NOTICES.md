# 第三方组件与许可

wisputer 源代码采用 MIT 许可，见 `LICENSE`。发行包包含下列第三方组件；各组件的许可证与版权声明随仓库保留。前端资源位于 `web/static/vendor/`，Go 依赖位于 `vendor/`，构建无需联网。

## 前端与静态资源

| 组件 | 版本 | 许可 | 来源 | 仓库位置 | 许可证 |
|---|---|---|---|---|---|
| Tabler Core | 1.8.5 | MIT | npm `@tabler/core@1.8.5`，https://github.com/tabler/tabler | `web/static/vendor/tabler/tabler.min.css`、`tabler.min.js` | `web/static/vendor/tabler/LICENSE` |
| Tabler Icons | 3.61.0 | MIT | npm `@tabler/icons@3.61.0`，https://github.com/tabler/tabler-icons | `web/static/icons/*.svg` | `web/static/icons/LICENSE` |
| htmx | 2.0.11 | 0BSD | npm `htmx.org@2.0.11`，https://github.com/bigskysoftware/htmx | `web/static/vendor/htmx/htmx.min.js` | `web/static/vendor/htmx/LICENSE` |
| xterm.js | 6.0.0 | MIT | npm `@xterm/xterm@6.0.0`，https://github.com/xtermjs/xterm.js | `web/static/vendor/xterm/xterm.js`、`xterm.css` | `web/static/vendor/xterm/LICENSE` |
| xterm addon-fit | 0.11.0 | MIT | npm `@xterm/addon-fit@0.11.0` | `web/static/vendor/xterm/addon-fit.js` | `web/static/vendor/xterm/LICENSE` |
| xterm addon-web-links | 0.12.0 | MIT | npm `@xterm/addon-web-links@0.12.0` | `web/static/vendor/xterm/addon-web-links.js` | `web/static/vendor/xterm/LICENSE` |
| noVNC | 1.6.0 | MPL-2.0 | https://github.com/novnc/noVNC | `web/static/vendor/novnc/` | `web/static/vendor/novnc/LICENSE.txt` |
| ZeroDesk CP0 应用图标 | 提交 `5b49344` | MIT | https://github.com/richardhxwang/ZeroDesk | `web/static/zd-icons/` | `web/static/zd-icons/LICENSE` |
| ZeroDesk CP0 壁纸 | 提交 `5b49344` | MIT | https://github.com/richardhxwang/ZeroDesk | `web/static/wallpapers/` | `web/static/wallpapers/LICENSE` |
| wayvnc（linux/arm64 修补版） | 0.9.1 + 本地补丁 | ISC | https://github.com/any1/wayvnc | `internal/server/vdesk_tools/wayvnc-linux-arm64` | `internal/server/vdesk_tools/README.md` |

vendored 前端文件的 SHA-256：

```text
b8d8fa356f7b778ae9cb0775cc4933c0158d456215fe92c7c367179403383106  web/static/vendor/tabler/tabler.min.css
e4123708bf00a4cd607c57d01d67752a42ed25bef162d376bfc037d2d5928a99  web/static/vendor/tabler/tabler.min.js
d6fdc75f204e6bdefa99b69bf1e6d4ac69b8a364f77929f45c13476b4000f717  web/static/vendor/htmx/htmx.min.js
14903579ff54664cd72f8e8699e6961a6272c21863ec1c3b118cdc8af5d4a972  web/static/vendor/xterm/xterm.js
854a7c0fb70e8b1a083c16797ab827299fb18744f5ad34f227b48337e33293c6  web/static/vendor/xterm/xterm.css
ba3ea256ce0620a0992a197d6c9baea64823fc93d8da07a9e366ca9943c18527  web/static/vendor/xterm/addon-fit.js
b74864125ef3889753b94e61eb4dabb99b2a27f920f0c9a7bd53cbe6d10f032a  web/static/vendor/xterm/addon-web-links.js
```

说明：

- Tabler Core 的许可证来自上游 `tabler/tabler` 仓库 `main` 分支。
- `web/static/vendor/tabler/tabler.min.js` 包含 Bootstrap 5.3.x 等 MIT 组件。
- `web/static/icons/download.svg` 与 `packaging/icons/wisputer.png` 为项目补充的图标。
- `web/static/vendor/novnc/novnc.bundle.js` 由 vendored CommonJS 模块生成的浏览器 IIFE。

## Go 模块

Go 模块的许可证文件保留在 `vendor/` 内，详见 `go.mod` 与 `vendor/modules.txt`。

| 模块 | 版本 | 许可 |
|---|---|---|
| github.com/charmbracelet/bubbletea | v1.3.11 | MIT |
| github.com/charmbracelet/lipgloss | v1.1.1 | MIT |
| github.com/charmbracelet/colorprofile | v0.4.1 | MIT |
| github.com/charmbracelet/x/ansi | v0.11.6 | MIT |
| github.com/charmbracelet/x/cellbuf | v0.0.15 | MIT |
| github.com/charmbracelet/x/term | v0.2.2 | MIT |
| github.com/aymanbagabas/go-osc52/v2 | v2.0.1 | MIT |
| github.com/clipperhouse/displaywidth | v0.9.0 | MIT |
| github.com/clipperhouse/stringish | v0.1.1 | MIT |
| github.com/clipperhouse/uax29/v2 | v2.5.0 | MIT |
| github.com/coder/websocket | v1.8.17 | ISC |
| github.com/creack/pty | v1.1.24 | MIT |
| github.com/erikgeiser/coninput | v0.0.0-20211004153227-1c3628e74d0f | MIT |
| github.com/lucasb-eyer/go-colorful | v1.3.0 | MIT |
| github.com/mattn/go-isatty | v0.0.20 | MIT |
| github.com/mattn/go-localereader | v0.0.1 | MIT |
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

Go 标准库（`embed`、`net/http`、`html/template`、`crypto/tls` 等）的版权归 The Go Authors，采用 BSD-3-Clause 许可。

## 交互参考

TUI 的布局、4–8 键动作条与按键语义参考 M5Stack Peers（`InstantComet/cz-peers`，MIT）。

## 桌面外壳与壁纸

`web/templates/desktop.html`、`web/static/zerodesk.css` 与 `web/static/zerodesk.js` 改编自 ZeroDesk CP0（`richardhxwang/ZeroDesk`，MIT）的桌面布局、Dock、窗口、Launchpad、顶栏和主题。壁纸 `web/static/wallpapers/{ridges,dunes}-{light,dark}.svg` 来自 ZeroDesk CP0 的 `ui/public/wallpapers`。
