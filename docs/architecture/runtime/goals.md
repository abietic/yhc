# Goal 为什么没有继续

**Status:** current
**Last verified:** 2026-12-29

> **Ownership:** 解释已保存根会话的目标控制、续跑、预算核算和重启判定。

先确认**入口能领取、目标仍处于活动状态、上一轮已经结算**。一次查询返回 `completed` 只代表这一轮结束。目标状态持久化为 `complete` 才算完成。操作步骤见[终端和脚本](../../guides/terminal.md#继续已有-goal)或[桌面工作台](../../guides/desktop.md#让目标持续执行)。

## 哪些入口能继续

`goal.enabled` 在支持的生产配置中默认开启。引擎还要核对会话 ID、线程 ID、根身份和可保存的对话路径。临时会话、管理操作、子 Agent、独立 MCP、普通 `exec` 与 `-p` 都不能领取。直接构造引擎而未设置 `GoalCapability` 也不会启用。

| 入口 | 用户如何控制 | 何时领取 |
|---|---|---|
| TUI | `/goal`，状态由事件归并后展示 | 空闲时处理专用通知。用户输入和权限恢复优先 |
| Plain | `/goal`，输入只由一个读取者分发 | 先排空完整输入，再看权限等待者，领取前再查输入。EOF、`/exit` 或取消会停止自动工作并暂停活动目标 |
| 桌面 AppServer | 已连接并持有会话的工作台使用 **Tools → Goal**。仅查看状态不会接管会话 | 空闲时先处理用户输入。目标已保存但启动失败时返回 `goal_start_failed`，重新加载后再继续，避免重复创建 |
| `yhc goal run` | 选择一个已有会话，必须给正的 `--max-continuations`，不接收新提示 | 只领匹配的持久项。每轮读完事件后重读目标，只有持久化为 `complete` 才退出 `0` |
| ACP | 先[协商 Goal v1](../platform/acp-adapter.md#goal-扩展怎样协商)，首选 `yhc.goal`。通过扩展方法读取或控制，不发布 `/goal` | 按协商的命名空间显式继续指定的一项。请求和通知 ID 只用于关联，不能授权重放 |

## 先看保存状态

一个根线程最多有一个未完成的目标。活动或等待审批的 Plan 与活动 Goal 互斥。引擎在修改前核对身份和修订，将候选状态随完整会话检查点写入成功后再发布。激活和恢复还须先排除无关的后台模型调用，再按 `planMu → goalMu → QueryEngine.mu` 顺序取锁。

用已有会话 ID 构造引擎只会加载历史。会话中已有 Goal 时，先调用 `ResumeSession`，再提交输入或修改目标。[写入前的检查](../../../engine/session_writer.go)也覆盖首次创建 Goal。即使队列没有变化，先打开的客户端也不能用空目标或旧预算覆盖新状态。遇到 `saved Goal changed` 时，重新打开会话后核对新值。

| 看到什么 | 应当核对什么 |
|---|---|
| `active` 但静止 | 有无待处理输入、权限或 Plan，是否存在匹配的续跑项。老记录缺少预算时还要查[保存版本](../state/sessions.md#根会话的目标与子会话绑定) |
| `paused`、`blocked` | 暂停或阻塞后不会自动领取。同一个标准化阻塞原因须在三个不同的逻辑轮次出现。同轮重复不累计，换原因、用户介入、修改目标或恢复会重置计数 |
| `budget_limited` | 对照累计用量与目标的正额度。后加额度也要扣除已提交的用量 |
| `usage_limited` | 检查是否可能已经发出请求却缺少可信的最终用量。增加额度无法补齐证据 |
| `complete` | 核对匹配的终态和检查点。历史事件、一次工具输出或页面文字单独都不足以证明完成 |

仅在当前根目标轮次内且不受 Plan 限制时，模型才会看到目标工具。`update_goal` 提供完成或阻塞证据，最终判定在引擎。完成必须匹配目标 ID、目标文本修订和逻辑轮次，等待模型计量、前台子任务、所需交互和先到的用户输入结清，再写入完成检查点。

## 一次续跑怎样避免重复投递

1. 若因权限返回 `waiting_input`，本次查询释放写锁，保留目标的逻辑轮次。提交审批决定时，引擎先重新取锁、核对保存的目标。若另一进程已修改预算或目标，旧客户端会在执行工具前停止，须重新打开会话。等待人工或前台子任务的时间不计入 `RootActiveTimeMillis`。
2. 匹配的查询正常完成且目标可继续时，先写入对话、目标修订和续跑游标，再向[输入队列](input-queue.md)写入确定身份的条目。两次写入之间退出，重启只补建同一个条目。普通队列通知和安全点不能消费它。
3. `ClaimNextGoalContinuation` 领取后，`SubmitGoalContinuation` 重新核对目标和修订、前一轮终态、账目、预算、权限、Plan、取消和新输入。暂停、编辑或用户抢先提交时，先持久化对旧项的拒绝，再结算队列。
4. [投递续跑提示](../../../engine/goal_continuation.go)和暂停使用同一组锁。如果暂停先完成，续跑以 `aborted_streaming` 结束，不写提示、不调用模型。若投递先开始，引擎会先写入对话回执、结算队列条目并记录 `delivered`，再处理暂停。两次持久化之间进程退出时，恢复流程用对话回执核对是否已投递。
5. 已投递或已拒绝的游标都不能再次领取。[跨进程测试](../../../engine/goal_graph_recovery_test.go)会在续跑获准后、写入前暂停，重开两次，核对消息数、目标用量和队列。

审批后的工具结果已能逐项核对时，根 Goal 按[终答提交顺序](input-queue.md#审批后的终答何时算成功)保存结果。它在自己的终态事务里核对用量、排队的用户输入和结算后的队列修订，把最终回答和目标检查点一起发布。确认成功后才依次发布命令完成、`turn_finished` 和查询终态。

若收到 `persistence_error`，旧进程不会推进游标。重新打开会话，以存储主本为准。只有工具结果时，缺少续跑游标的活动目标会暂停。若最终写入已提交、只是确认丢失，则能读到对应回答和目标状态。

根目标与普通回合共用[会话写锁](input-queue.md#同一会话有多个写入方时)。Goal 自行结算用量、保存续跑游标并入队，完成这些步骤才释放锁。等待人工审批时锁已释放，此时[停止目标](../../../engine/goal_continuation.go)也要重新取得锁并核对预算和进度。

## 用量是否已经结清

显式预算和 `goal.default_token_budget` 都省略时没有目标级 token 上限，显式零无效。仍要核算实际用量。[进程限制](budgets-and-limits.md)与持久目标的预算分别生效。

根请求与绑定到同一目标的子任务共用一个准入名额。主调用、重试、备用模型，以及受该目标约束的压缩和辅助调用都要核对请求身份。派发前保存未决项，包含根和执行会话、逻辑请求、模型尝试 ID 与序号、模型配置及重试序号。

收到最终累计用量后，将归一化记录追加到 `goal-provider-usage` 并同步到磁盘，再更新总量、账本修订和预算状态，清除未决项。能证明未派发才可直接释放。可能已发出时，恢复只应用完全匹配的持久记录一次。证据缺失、冲突或持久性不确定会阻止后续根与子请求，不能用会话的 `UsageSummary` 补账。

后台子任务可能在根回合结束后才返回用量。若另一进程已接手，[用量结算](../../../engine/goal_usage.go)只能给仍然匹配的未决请求补记一条准确回执，不能覆盖新进程的权限、预算或进度。旧进程会报告冲突。重新打开会话时再核对回执、结算一次，因缺少用量而暂停的目标需要显式恢复。重复回执不累加，冲突回执不能替换已有记录。

例如，首个请求已结算 11 token，第二个请求的 22 token 已写入，进程在汇总前退出或未收到写入确认。重启核对通过后，总量为 33，再次打开仍为 33。预算耗尽时进入 `budget_limited`，还有余额且没有续跑项时为 `paused`，可手动恢复。若第二笔只有准入记录，总量仍为 11，状态为 `usage_limited`。

## 源码入口

| 排查点 | 代码与测试 |
|---|---|
| 能力和控制 | [入口条件](../../../engine/goal_capability.go) · [状态变更](../../../engine/goal_state.go) · [ApplyGoalControl](../../../engine/goal_control.go) · [配置](../../../engine/config/goal_test.go) |
| 入口差异 | [Plain](../../../cmd/yhc/cmd/plain_input.go) · [桌面控制](../../../server/appserver/goal.go)与[队列](../../../server/appserver/runtime_queue.go) · [桌面测试](../../../server/appserver/goal_test.go) · [专用进程](../../../cmd/yhc/cmd/headless_goal.go) · [ACP](../../../server/acp/goal_extension.go) |
| 终态与重启 | [GoalSnapshot](../../../engine/goal_runtime.go) · [绑定](../../../engine/goal_binding.go) · [保存与恢复](../../../engine/goal_persistence.go) · [目标工具与阻塞测试](../../../engine/goal_workflow_test.go) |
| 审批后进程退出 | [提交与结算](../../../engine/graph_turn_commit.go) · [JSONL 与 SQLite 跨进程测试](../../../engine/goal_graph_recovery_test.go) |
| 投递与用量 | [领取](../../../engine/queued_input.go) · [提交](../../../engine/input_sources.go) · [续跑游标](../../../engine/goal_continuation.go) · [用量结算](../../../engine/goal_usage.go) · [恢复测试](../../../engine/goal_usage_test.go) |

[返回查询流程](query-engine.md) · [追溯默认开启与预算变更](../../history/sessions/goal.md)
