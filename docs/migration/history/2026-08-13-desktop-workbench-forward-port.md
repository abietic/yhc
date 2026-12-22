# 移植 Desktop 工作台

**Status:** historical
**Completed:** 2026-08-13

> **Ownership:** Electron 负责窗口，本机 app-server 负责接入。打开历史记录和恢复对话分别触发，查看旧消息不会自动启动查询。

[交付档案](README.md) · [当前文档 · 工作台](../../architecture/desktop-workbench.md)

实施依据　[Desktop 工作台的移植边界](../../superpowers/specs/2026-08-13-yhc-desktop-workbench-forward-port-design.md) · [将 Desktop 工作台移植到公开代码树](../../superpowers/plans/2026-08-13-yhc-desktop-workbench-forward-port.md)

## 交付结果

这次移植把 Electron 工作台、本机 app-server 和内嵌 Web UI 接到了同一个 `QueryEngine`。选择工作区时页面只传递句柄。打开已有会话先展示保存的历史，首次发送时才接续会话。工作台还增加了受限 Markdown 渲染、Activity 摘要和处理权限、提问、计划审批与重复工具调用的卡片。

## 哪些结果有记录

| 证据 | 覆盖范围 | 还不能确认什么 |
|---|---|---|
| 8 月 13 日的 Go 定向测试 | 会话准入、历史读取、交互路由、工作区句柄、DeepSeek 的 Anthropic 兼容工具格式 | 其他提供方端点和任意工具格式的兼容性 |
| 同次 Node 测试 | 渲染状态、Markdown 安全性、Activity、交互、宿主生命周期、路由、提供方配置和布局 | 新打包应用里的实际操作 |
| [当时的本地包记录](https://github.com/abietic/yhc/blob/82c325951c6caed154d02f8877e102a1160b4983/docs/migration/history/2026-08-13-desktop-workbench-forward-port.md) | 在未签名测试包上检查了启动、会话选择、只读重开历史、首次发送激活和真实模型回复显示 | 没有单列[加载尚未完成时切到另一会话](../../superpowers/plans/2026-08-13-desktop-session-creation-activation.md)的操作结果 |
| [PR #14](https://github.com/abietic/yhc/pull/14) | 正文记载了提交后检查、132 项桌面测试、macOS arm64 目录包和 ad-hoc 签名。合并记录确认工作台和新建会话修复已于 8 月 26 日合入（UTC+8） | 正文仍写着草稿和最终实机验收待完成。不能把两个包视作同一产物，也不能由合并状态推断实机结果 |

上述记录均未证明通过 Developer ID 签名、公证或分发验收。追溯当次远端 CI 请查 PR 的检查记录。复核今天的版本，查看[工作台操作](../../guides/desktop-workbench.md)、[激活顺序](../../architecture/desktop-workbench.md#新建会话何时切换)和[打包验收](../../contributing/desktop-packaging.md)。
