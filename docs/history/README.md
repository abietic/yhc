# 按问题追溯设计与交付

**Status:** historical
**Last verified:** 2026-12-23

> **Ownership:** 按当时的用户问题查找权衡、实测、未覆盖范围和固定版本的原始证据。

查今天的行为，先看[操作指南](../guides/README.md)和[实现与入口](../architecture/README.md)。查某次改动，按下方主题或在本页搜索 P、G 编号。每个主题把当时的决定、交付、复核方法与遗留条件放在一起。原始记录链接固定到相应的 Git 版本，旧命令按当时的环境理解。

[查询](#查询子代理与命令) · [会话](#会话工作区与任务) · [权限](#权限与执行隔离) · [协议](#客户端与协议) · [模型](#模型与上下文) · [桌面](#桌面工作台) · [终端](#终端交互) · [项目](#项目维护与发布)

## 哪一份记录能回答问题

- 桌面创建会话后，普通切换通过了，慢加载也测过吗？对照[当时的测试包和 PR](desktop/workbench.md#哪些结果有记录)。
- 明明记录过暂缓，为什么现在能创建无预算目标？比较 [P24.6](../migration/verification/p24-6-default-promotion-readiness.md) 和 [P49](sessions/goal.md#p49-省略预算和写零有什么不同)。
- Linux 上隔离集成测试通过，是否意味着可以自动放行 Bash？查 [P51 的平台对照](permissions/guest-isolation.md)。

已关闭编号只在对应交付页登记。尚待解决的场景查[缺口清单](../migration/REMAINING.md)，下一项工作只查[执行队列](../migration/PLAN.md)。

## 查询、子代理与命令

| 主题 | 阶段 | 已关闭的缺口 |
|---|---|---|
| [第一批运行时能力如何验收](engine/first-release.md) | P1–P8 | — |
| [早期运行时故障与查询改造](engine/early-changes.md) | H0、P9–P12 | — |
| [查询内核为何收敛到一条图遍历](engine/project-graph.md) | P13 | — |
| [离开前台、执行完成与用户读到结果](engine/child-agents.md) | P14 | — |
| [命令从出现在列表到写入最近使用](engine/commands.md) | P16、P21、G27 | G27 |
| [启动卡住、权限中断与 Todo 的三次修复](engine/hardening.md) | P13–P18 后续 | — |
| [模型轮为什么不直接执行工具](engine/model-round.md) | P26 | G23 |

## 会话、工作区与任务

| 主题 | 阶段 | 已关闭的缺口 |
|---|---|---|
| [目标续跑如何从显式开启变成默认可用](sessions/goal.md) | P24、P49 | G21、G47 |
| [工作板怎样接管任务和 Todo](sessions/workboard.md) | P31 | G33 |
| [文件检查点为什么不能代替工作区恢复](sessions/files.md) | P34、P39 | G1 |
| [什么时候可以清理 Agent 的工作树](sessions/worktrees.md) | P18 | — |

## 权限与执行隔离

| 主题 | 阶段 | 已关闭的缺口 |
|---|---|---|
| [Plan 模式何时真正退出](permissions/plan-mode.md) | P17 | — |
| [计划审批怎样绑定到用户读过的文件](permissions/plan-review.md) | P20、G24 | G10、G24 |
| [权限决定与旁路审核如何分开](permissions/reviewer.md) | P22 | G13 |
| [插件配置读到的文件由谁授权](permissions/plugin-files.md) | P32 | G4 |
| [并发审批中的策略版本与审核记录](permissions/settlement.md) | P37、P50 | G35、G48、G49、G50 |
| [从执行策略到 Guest Bash 隔离](permissions/guest-isolation.md) | P42、P51 | — |

## 客户端与协议

| 主题 | 阶段 | 已关闭的缺口 |
|---|---|---|
| [ACP 怎样从实时事件走到可恢复会话](protocols/acp.md) | P23 | G15、G16、G17、G18、G19 |
| [ACP 会话、工具标识和回放类型](protocols/acp-corrections.md) | P48 | G42、G43、G44、G45、G46 |
| [ACP 如何回放含推理的助手回答](protocols/acp-media.md) | P36 | G20 |
| [独立 MCP 服务与项目工具的两种边界](protocols/mcp.md) | P28、P33 | G3、G5 |
| [脚本怎样确认一次 JSONL 请求结束](protocols/jsonl.md) | P52 | — |

## 模型与上下文

| 主题 | 阶段 | 已关闭的缺口 |
|---|---|---|
| [输入分段和推理记录的来源](models/message-origin.md) | P25、P38 | G22、G34 |
| [账号、模型配置和角色怎样选路由](models/routing.md) | P29 | G31 |
| [图文输入怎样跨过排队、恢复和回放](models/multimodal.md) | P30 | G32 |
| [模型过载时，哪个备用路由能接手](models/failover.md) | P46 | G36、G37 |

## 桌面工作台

| 主题 | 阶段 | 已关闭的缺口 |
|---|---|---|
| [工作台移植与新建会话的激活顺序](desktop/workbench.md) | 创建与激活 | — |
| [桌面消息丢失回执后怎样安全重试](desktop/message-queue.md) | 排队与恢复 | — |

## 终端交互

| 主题 | 阶段 | 已关闭的缺口 |
|---|---|---|
| [从单个聊天窗口到多线程终端](tui/first-release.md) | M0–M7 | — |
| [最初的终端交互对照](tui/interface-map.md) | 01–09 | — |
| [终端阻塞后，写入和退出谁先结束](tui/output.md) | P15 | — |
| [终端主题切换和启动配色](tui/theme.md) | P19、P40 | G6、G7、G12 |
| [Revontuli 视觉样稿与评审结果](tui/revontuli/README.md) | P19 样稿 | — |
| [从竖线拆分到语义表格](tui/tables.md) | G9 | G9 |
| [一帧里的文字、边框和点击位置怎样对齐](tui/frame.md) | G11 | G11 |
| [复制出来的文字为什么可能和选区不一致](tui/selection.md) | P27 | G30 |
| [终端空闲时通知为什么不会消失](tui/notifications.md) | P35 | G8 |
| [固定尺寸布局和渲染器缓存](tui/rendering.md) | P41 | G25、G26 |
| [任务列表刷新后，操作该落在哪次执行上](tui/task-explorer.md) | P47 | G38、G39、G40、G41 |

## 项目维护与发布

| 主题 | 阶段 | 已关闭的缺口 |
|---|---|---|
| [P38 至 P45 当时如何取舍](project/decisions.md) | P38–P45 | — |
| [一次未提交工作区的恢复与取舍](project/worktree-recovery.md) | P19 期间 | — |
| [用一次性仓库验证命令行写入](project/evaluation.md) | P43 | G29 |
| [仓库指令与缺口编号怎样保持一致](project/repository-rules.md) | 仓库规则 | — |
| [迭代验证为何要绑定到具体提交](project/verification.md) | S1–S5 | — |
| [怎样追溯首次公开前的开发](project/early-development.md) | 早期源码与未收录的实验 | — |
| [首次公开根提交的审查记录](project/source-review.md) | 来源与许可 | — |
| [YHC 首次公开发布和旧状态兼容](project/public-release.md) | 首次发布 | — |
| [公开工作区切换与私有归档](project/workspace.md) | 工作区归档 | — |
