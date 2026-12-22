# YHC 文档地图

**Status:** current

**Last verified:** 2026-12-22

> **Ownership:** 从读者手头的任务找到操作步骤、实现依据与验证记录。

第一次使用，从[本地检查与首次提问](guides/getting-started.md)开始。遇到报错，按[症状排查](guides/troubleshooting.md)。追溯一次改动，可以从[设计与实施](#设计与实施)找到对应的决定和验收记录。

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
| 当时约定了什么，分几步交付 | [演进契约](migration/plans/README.md) · [设计说明](specs/README.md) · [实施记录](plans/README.md) |
| 如何复现、当时结果怎样 | [验证方法](migration/verification/README.md) · [交付档案](migration/history/README.md) |
| 如何维护这些记录 | [演进记录索引](migration/README.md) |

## 设计与实施

查[设计说明](specs/README.md)了解当时的取舍，再按主题查[实施记录](plans/README.md)里的验收条件和复核方法。要确认今天的行为，回到[使用指南](guides/README.md)与[源码地图](architecture/code-map.md)。

```mermaid
flowchart LR
    accTitle: 从问题选择设计、交付或当前实现
    accDescr: 查历史时沿设计、实施和验收阅读，查当前行为时核对使用指南和源码，安排工作时另看执行队列。
    Q["你想核实什么？"] -->|当时的决定| S["设计依据"]
    S --> P["实施记录"]
    P --> E["交付与验证"]
    Q -->|今天的行为| A["使用指南与源码"]
    Q -->|下一步任务| B["执行队列"]
```

### 沿一个问题查到底

例如，搜到“新建会话已修复”，要判断慢加载时切到别的会话是否做过实机测试。先看[如何让旧请求最后返回](plans/2026-08-13-desktop-session-creation-activation.md#评审时的验收条件)，再核对[受测的包和实际操作](migration/history/2026-08-13-desktop-workbench-forward-port.md#哪些结果有记录)。只记录了普通切换时，这个场景仍待核实。

| 问题 | 设计依据 | 实施记录 | 接着查 |
|---|---|---|---|
| 新建会话后，窗口应该何时切换？ | [新建会话的激活顺序](specs/2026-08-13-desktop-session-creation-activation-design.md) | [创建会话后立即切换到新会话](plans/2026-08-13-desktop-session-creation-activation.md) | [新建后还在加载](guides/desktop-workbench.md#新建后还在加载) |
| 终端退出后怎样确认子进程已结束？ | [S5 的依赖顺序](specs/2026-08-09-iteration-quality-s5-completion-design.md#各阶段的依赖关系) | [B4 的伪终端测试](plans/2026-08-09-iteration-quality-s5b-regression-oracles.md#如何复核) | [仍需真实终端检查的范围](contributing/testing-strategy.md#哪些结论需要真实终端) |
| 权限策略在结算前被修改怎么办？ | [权限结算、耗时统计与审计写入](specs/2026-08-07-permission-remediation-design.md) | [P50.1 重建动作后复核权限版本](plans/2026-08-07-p50-1-project-graph-revision-fence.md) | [当时的回归验证](migration/verification/p50-1-project-graph-revision-fence.md) |
| 为什么回放的 JSON 外观文本仍是字符串？ | [ACP v1 的五处边界修复](specs/2026-08-07-acp-boundary-remediation-design.md) | [P48.3 让 ACP 回放保留字符串类型](plans/2026-08-07-p48-3-acp-string-raw-output.md) | [当时的交付结果](migration/history/runtime/p48-3-acp-string-raw-output.md) |
| 准备移动旧工作树时该先保留什么？ | [公开工作区切换与私有归档](specs/2026-08-15-public-canonical-cutover-design.md) | [归档前怎样证明工作区可恢复](plans/2026-08-16-public-canonical-cutover-recovery.md) | [现场检查与回退](contributing/public-canonical-cutover.md) |

### 怎样读历史记录

实施记录保留当时的限制和复核方法。需要查看原始任务清单时，使用各页指向固定版本的链接。原清单中的分支、路径和发布命令仅用于追溯。涉及写入、删除或切换工作区时，重新核对目标、权限和回退条件。

有些工作沿用[演进契约](migration/plans/README.md)，没有单独的设计页。按阶段编号可以交叉查找[交付档案](migration/history/README.md)和[验证记录](migration/verification/README.md)。

回到[项目首页](../README.md)。
