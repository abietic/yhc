# YHC 文档地图

**Status:** current

**Last verified:** 2026-12-20

> **Ownership:** 从读者手头的任务找到操作步骤、实现依据与验证记录。

第一次使用，从[本地检查与首次提问](guides/getting-started.md)开始。遇到报错，按[症状排查](guides/troubleshooting.md)。追溯一次改动，可以从[设计与实施](superpowers/README.md)找到对应的决定和验收记录。

## 使用与集成

| 我想完成的事 | 从这里开始 | 何时算完成 |
|---|---|---|
| 让助手读代码 | [终端操作](guides/interaction-modes-and-commands.md) · [模型与凭据](guides/configuration-and-providers.md) | 能确认它读到了哪段内容、请求发往哪个模型 |
| 在桌面上接手工作 | [桌面工作台](guides/desktop-workbench.md) · [Chrome 标签页](guides/chrome-extension-sessions.md) | 分清查看历史、激活会话和授权操作 |
| 跑无人值守任务 | [脚本示例](guides/automation.md) · [权限与隔离](guides/permissions-and-safety.md) | 能识别成功、拒绝、超限和中断 |
| 找回一次对话 | [会话与记录](guides/sessions-and-transcripts.md) | 找到正确的项目和 ID，选好继续、分叉或导出 |
| 增加工具或指令 | [MCP、Skills、插件](guides/extensions-mcp-skills-plugins.md) | 能分辨已配置、已连接和当前可调用 |

要把文件恢复到修改前的状态，先查[哪些变更可以恢复](guides/terminal-context.md#预览并恢复文件)。[全部操作指南](guides/README.md)另有进程退出后的用量核对、评测复现和评测环境的冷恢复步骤。

## 阅读源码与提交修改

沿一条具体问题找依据。例如，脚本没有写入目标文件时，先核对[进程结果](guides/automation.md)，再查[权限决策](architecture/capabilities/permissions.md)与[工具执行](architecture/runtime/model-and-tool-execution.md)，最后补一个断言文件内容的[回归测试](contributing/testing-strategy.md)。

- [运行链路](architecture/README.md)解释一次输入怎样变成模型请求、工具调用和可回放的记录。[源码地图](architecture/code-map.md)把职责对应到包与符号。
- [贡献与验证](contributing/README.md)说明如何选检查、保存证据和提交变更。[文档维护](contributing/documentation-policy.md)说明同一个事实应该改在哪一页。
- [发布审查](publication/README.md)覆盖来源、依赖、隐私与发布目录。[安全报告](../SECURITY.md)提供私密反馈入口。

## 判断一个能力是否已经交付

先查[当前实现](architecture/README.md)和[核验快照](migration/STATUS.md)。有未满足的场景，查[已复现缺口](migration/REMAINING.md)。只有[执行队列](migration/PLAN.md)能说明接下来做什么。

| 要核对的证据 | 入口 |
|---|---|
| 为什么采纳、改造或暂缓某个设计 | [项目方向](../PROJECT_DIRECTION.md) · [对照研究](migration/reference/README.md) |
| 当时约定了什么，分几步交付 | [演进契约](migration/plans/README.md) · [设计说明](superpowers/specs/README.md) · [实施记录](superpowers/plans/README.md) |
| 如何复现、当时结果怎样 | [验证方法](migration/verification/README.md) · [交付档案](migration/history/README.md) |
| 如何维护这些记录 | [演进记录索引](migration/README.md) |

回到[项目首页](../README.md)。
