# 按任务使用 YHC

**Status:** current

**Last verified:** 2026-12-20

> **Ownership:** 选择日常操作、集成和故障恢复的起点。

只想确认本地能否运行，可以先做[不调用模型的检查](getting-started.md#1-在-yhc-仓库检查工具链)。脚本已经报错，直接查[故障排查](troubleshooting.md)。

## 开始使用

1. [启动与首次提问](getting-started.md)给出源码运行、跨平台构建和验证方法。
2. [配置模型](configuration-and-providers.md)说明凭据、端点和默认值分别从哪里来。
3. 选择[终端](interaction-modes-and-commands.md)、[桌面工作台](desktop-workbench.md)或[一次性脚本](automation.md)。需要操作登录中的网页时，先[连接指定的 Chrome 标签页](chrome-extension-sessions.md)。
4. 在终端里可以[附上文件、输出或变更](terminal-context.md)。写文件或跑命令前，核对[权限与隔离](permissions-and-safety.md)。退出后可以[继续、分叉、导出或删除会话](sessions-and-transcripts.md)。

遇到问题时，按[症状与检查结果](troubleshooting.md)定位。需要修改实现时，转到[架构](../architecture/README.md)。

## 接入现有工具

| 目标 | 先核对 |
|---|---|
| 让项目提供一条可复用的指令或新工具 | [Skill、插件包与 MCP 的选择](extensions-mcp-skills-plugins.md) |
| 让 IDE 管理对话，或让外部客户端调用工具 | [选择 ACP 或 MCP](interaction-modes-and-commands.md) |
| 在 macOS 测试窗口里验证原生操作 | [单窗口试验的授权和观察步骤](../../desktop/native-use/README.md) |
| 让自动化任务有清晰的停止条件 | [读取进程输出](automation.md) · [限制调用与费用](invocation-limits.md) · [跨进程查用量](invocation-usage-checkpoints.md) |

## 复现实验与恢复现场

普通的“继续上次对话”只需要[会话操作](sessions-and-transcripts.md)。下面几项面向维护评测环境的工程师，需要已有的捕获文件、服务适配或参考仓库。

| 手头已有的材料 | 操作 |
|---|---|
| 一次命令的计量目录 | [判定调用是否已结算](invocation-usage-checkpoints.md) |
| 能主动导出状态的服务 | [冷启动服务并验证时钟](service-cold-recovery.md) |
| 工作区、会话与计量记录 | [核对绑定关系与恢复凭据](workspace-session-cold-recovery.md) |
| 已核对的冷恢复快照 | [为新一轮请求分配预算并启动](cold-dispatch.md) |
| 多段 Harbor 任务记录 | [核算续跑成本](benchmark-accounting.md) |
| 待复核的评测结果 | [隔离评分并区分失败来源](benchmark-verification.md) |
| 本地对照项目 | [同步参考仓库并恢复汇总](reference-sync.md) |
