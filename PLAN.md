# wisputer 计划（历史）

v5 计划已被 0.2.0 重写取代。本实现遵循 `gh0st-app` 技能规则：

- 不请求、保存或转发设备密码。
- 不使用 `sudo`、`pkexec`、`doas`、`gh0st-helper` 或 root 模式。
- 不依赖 gh0st-shell 控制 socket 补丁；相关提案与代码已移除。
- 不写入系统目录；配置与状态保存在用户主目录。

架构、功能边界与验证方式见 [README.md](README.md)、[INSTALL.md](INSTALL.md) 与 [SECURITY.md](SECURITY.md)。
