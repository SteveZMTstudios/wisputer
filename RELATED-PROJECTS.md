# 类似项目调研（历史记录，2026-12-21）

> **注意**：本文是项目立项前的早期调研记录，已被 `PLAN.md` v5 与最终决策取代。
> 其中关于“复用/借鉴 ZeroDesk”的建议**已撤销**：`richardhxwang/ZeroDesk` 与
> `r-morato/zerodesk` 经复核被视为 0 人工/AI 生成代码，**不复制、不引用、不借鉴**，
> 仅在 `PLAN.md` 附录 B 保留排除记录。实现全部基于 Go 标准库/成熟第三方库、Gh0st OS
> 上游源码与设备只读观测；TUI 仅参照 M5Stack Peers 的公开交互约定。

## 当时考察过的项目（仅作历史背景）

1. **ZeroDesk（richardhxwang/ZeroDesk、r-morato/zerodesk）** — 当时认为功能最接近；
   后续复核发现两仓库均在 2026-11-17 创建并很快停更、代码质量不可接受，且不兼容
   Gh0st 的隔离/helper/launcher 模型。**结论：彻底排除，0 引用。**
2. **AdvanceWebUI for Cardputer ZERO** — C++/LVGL 的简单文件上传/安装 `.deb` 工具；
   无应用/隔离/Store/终端能力，仅作功能面参考。
3. **Kali Cyberdeck for CardputerZero** — Kali 发行版上的 Web KVM/App Deck；
   非 Gh0st OS，无 Gh0st helper 模型。
4. **EveryOS** — 通用 Web 桌面，偏重、依赖 Docker，不适合 414 MB 设备。
5. **Cockpit** — 通用 Linux 管理面板，无 Gh0st 专属能力。
6. **OpenWrt LuCI** — 只借用“状态概览 + 系统/应用/软件包/日志/终端”的信息架构思路，
   不复制代码。
7. **组件候选**：Tabler + HTMX + xterm.js（Web）；Bubble Tea（TUI）；
   `ttyd`/`gotty`/`Sshwifty` 仅作 Web SSH 交互调研，最终直接使用 xterm.js + PTY。

## 最终结论（见 PLAN.md v5）

没有现成项目同时覆盖 Gh0st OS 的 `gh0st-helper` 隔离控制、Gh0st shell 应用切换、
M5 Store、`.deb` 管理、Web 终端与低内存面板。因此独立实现 **wisputer**，并严格排除
ZeroDesk 两仓库的代码。
