# 使用 YHC

**Status:** current
**Last verified:** 2026-12-23

> **Ownership:** 按操作环境选择命令，再找到结果、权限和故障的检查方法。

在可信项目里完成[首次启动](getting-started.md)，再[确认模型和凭据来源](models.md)。以下命令假定构建好的 `yhc` 已在 `PATH` 中。

| 工作方式 | 从哪里开始 | 怎样确认结果 |
|---|---|---|
| 在终端审阅改动 | [`yhc` 和 `yhc --plain`](terminal.md) | [附上文件、命令输出或差异](files.md)，发送前检查范围 |
| 在桌面接续工作 | [选择工作区和会话](desktop.md) | 分清查看历史、激活和排队。需要网页操作时[连接指定 Chrome 标签页](chrome.md) |
| 只读定位问题 | [筛选工具并选择权限模式](permissions.md) | 用 `/permissions` 查看模式与规则，单独核对 MCP 和 Hook 的执行范围 |
| 让脚本提交请求 | [`yhc exec`](exec.md) | 读终态和退出码，写入任务还要核对目标。可设置[调用上限](limits.md)和[跨进程用量记录](usage.md) |
| 让 IDE 管理对话或向其他客户端提供工具 | [选择 ACP 或 MCP](terminal.md#下一条输入由谁提供) | 核对客户端拿到的是会话操作还是工具列表 |
| 给项目加一条指令或一个工具 | [Skill、插件与 MCP](extensions.md) | 分别验证配置、连接、模型可见性和[授权](permissions.md) |

## 完成一轮后

[继续、分叉、导出或删除对话](sessions.md)只处理会话记录。想撤销工具改动，先看[文件恢复的限制](files.md#预览并恢复文件)。持续目标需从[已有 Goal 续跑](terminal.md#继续已有-goal)。

找不到工具、模型或记录时，按[症状定位故障](troubleshooting.md)。维护评测环境请转到[评测与冷恢复](../contributing/evaluation/README.md)。
