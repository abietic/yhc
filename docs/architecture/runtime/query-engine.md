# QueryEngine 怎样完成一轮查询

**Status:** current
**Last verified:** 2026-12-29

> **Ownership:** 说明会话、ProjectGraph 遍历、工具调度与中断恢复的职责，以及每种终态能够证明什么。

`QueryEngine` 管理一段对话。`SubmitMessage` 返回事件流和准入结果。普通输入和斜杠命令被异步接收时，第二个返回值是 `Terminal{}`。读完事件流，从最后的 `EventTerminal` 判断这一轮怎样结束。斜杠命令本身是否成功还要查 `EventCommandResult`。

一轮可能包含多次模型请求和工具调用。支持的生产入口共用 `projectGraphQueryKernel`，并按保存的会话身份、当前策略和本轮输入决定下一步。

| 遇到的问题 | 先核对 |
|---|---|
| 刚恢复就失败，尚未请求模型 | [会话的内核和阶段](#谁负责一段对话) · [恢复时切换的资源](recovery.md) |
| 模型已返回调用，工具没有运行 | [完整响应与调度](#projectgraph-内核的职责) · [当前权限](../capabilities/permissions.md) |
| 交互停在 `waiting_input` | [中断身份和持久决定](#中断怎样恢复) · [输入队列](input-queue.md) |
| 看到了 `completed`，任务仍未完成 | [终态与测试结果](#完成条件与评测范围) · [目标续跑](goals.md) |

## 谁负责一段对话

新会话写入 `project_graph/v1` 和内核阶段。后续请求保留会话的历史、权限状态、运行时视图与记录归属。恢复时先核对旧标记，不能把当前默认值套到旧会话上。

| 入口或记录 | 阶段 | 准入要求 |
|---|---|---|
| 新根会话，包括 TUI、Plain、无头、ACP 和工作台 | `full` | 每轮刷新可见工具，仍须检查实际调用权限 |
| 早期保存的 ProjectGraph 根会话 | `no_tools`、`read_only` 或 `local_tools` | 每次请求前检查可见工具。超出原范围即拒绝 |
| `RunAgent` 和 `RunAgentBackground` | 分别为 `foreground_child` 和 `background_child` | 只能从对应的子任务入口建立。继续执行还须核对原身份、父子关系和代次 |

没有标记、`legacy/v1`、未知版本或不合法阶段的会话不能继续。拒绝发生在发模型请求、运行工具或改写历史之前。保留的历史可用于检查。直接调用 `Query` 也走[运行时装配](composition.md)选定的遍历，图执行失败不会再换内核重放。

## 查询流程

`NewQueryEngine` 建立会话依赖。每次 `queryWithKernel` 为本次调用创建运行时上下文，随后进入同一个已编译的 Eino 图。

```mermaid
flowchart TD
    accTitle: 一轮查询的分支与中断
    accDescr: 准备完成后调用模型。完整响应交由图判断，按需执行工具并再次判断。等待交互时须携带对应决定恢复。
    A["核对内核和输入"] --> B["冻结本轮数据"]
    B --> C["准备上下文、压缩与限额"]
    C -->|可请求| D["模型调用与流式收集"]
    D --> E{"核对本轮结果"}
    E -->|有工具调用| F["核对调用、权限与调度"]
    F -->|需要交互| G["保存中断，返回 waiting_input"]
    G -->|匹配决定，重查策略| F
    F -->|提交工具结果| E
    E -->|继续| C
    E -->|结束| H["收尾并发布终态"]
    C -->|已到限制| H
```

### 中断怎样恢复

普通权限询问、`AskUserQuestion` 和对应修订的 Plan 审批可以触发 `StatefulInterrupt`。精确参数与图检查点字节保存在原子写入的 `0600` 伴随文件中。会话元数据和事件只携带经过筛选的身份。对话记录和完整会话检查点仍负责恢复执行上下文。

1. 入口把决定作为指向具体中断的持久 `RuntimeItem` 提交。版本不支持、内容损坏、身份不符、目标不明或已无等待者时拒绝恢复。需要人工交互的无头请求不能默认放行。
2. `ResumeWithData` 恢复原图位置，不追加一条给模型看的用户消息，也无须为该决定重发模型请求。派发前重新核对工具选择、参数、模式、规则、授权、作用域、Hook 和 Plan 约束。同一批所需的决定收齐后才能启动工具。
3. 进入前置 Hook 和工具之前，先持久标记最后一条决定。整批工具结果和本轮追加的输入落盘后，在下一轮模型请求前保存结果引用。若此后只剩一条普通终答，引擎先[结算工具批次，再提交终答](input-queue.md#审批后的终答何时算成功)。存储确认前，客户端看到的文字仍是预览。
4. 崩溃后先按[账本中的执行阶段](input-queue.md#权限决定在崩溃后能否继续)判断是否允许重新领取。若原批次的结果都能核对，恢复入口直接结算旧决定，保留已有结果供下一次提问使用。中断的模型请求不会自动重发。

`PermissionPromptFn` 选择引擎管理的结构化交互。只提供旧式 `CanUseToolFn` 时，实际工具边界对该次决定调用一次外部回调。持久意图不能替代它。内部子 Agent 仍经 `PermissionCoordinator` 同步询问，不能靠父会话图检查点恢复子任务交互。

## Eino 负责哪些步骤

Eino Compose 把节点、分支和中断恢复编译成可复用的 `compose.Runnable`。项目定义每个节点做什么、怎样判定结果以及何时可以写入。生产图没有把模型和工具循环交给 `adk.ChatModelAgent`、`adk.Runner` 或 `compose.ToolsNode`。

图内局部状态只存复制过的消息、调用、决策标签、计数和输入修订。每次调用的 `canonicalQueryRuntime` 持有现场依赖。工具注册表、Hook、权限、取消、调度和详细结果不能在并发调用之间共享可变状态。会话级输入由同一个 `RuntimeInputCoordinator` 串行管理。

## ProjectGraph 内核的职责

| 阶段 | 可以提交什么 | 排查入口 |
|---|---|---|
| `freeze → prepare` | 固定输入，处理压缩、恢复、安全点、停止信号和轮次上限。按判定进入模型、再次准备或结束 | [图节点和分支](../../../engine/graph.go) · [准备和收尾](../../../engine/round_lifecycle.go) |
| `model` | 固定完整请求，核对路由，处理流、重试与备用模型。收集器只能提交或拒绝调用集，不能在流内派发工具 | [模型轮次](../../../engine/model_round.go) · [流式处理](../../../engine/execution/stream_processor.go) |
| `reconcile → tool` | 核对轮次摘要、调用 ID、名称、参数和模型顺序，建立本轮 `toolSchedule`。只执行已提交的调用，截断的调用保留错误并经过工具后安全点 | [调度](../../../engine/tool_schedule.go) · [工具轮次](../../../engine/tool_round.go) |
| `reconcile → finalize` | 按模型顺序核对整批结果，决定继续、返回或中断。收尾时取消本轮上下文并刷新对话记录 | [图内核](../../../engine/graph_query_kernel.go) · [事件发布](../../../engine/runtime_events.go) |

模型切换成功后，旧尝试标为 `discarded`。只能撤回这次尝试对应的临时展示。已有工具副作用不能随着界面一起撤销。详见[模型与工具执行](model-and-tool-execution.md)和[过载切换上限](../platform/model-providers.md#过载时的切换上限)。

## 必须保持的行为与边界情况

- **输入。** [队列](input-queue.md)先落盘再注入，同优先级先进先出，对话回执持久化后才结算。账本损坏、版本或归属错误会阻止模型执行。父目录暂时不可用且还没有账本时，可以保留修复对话记录的机会，但不能退回内存队列接受修改。
- **图片。** [准入](../../../engine/user_image_admission.go)对直接提交、入队和恢复使用同一套校验。每次最多 20 张，单张 5 MiB、合计 10 MiB、单图 2500 万像素。只接受 PNG、JPEG、WebP 和单帧 GIF。要求规范的 base64、声明与探测类型一致、结构完整且能解码。非法输入在 Hook、记录和模型之前失败，只报告终态。持久化和模型看不到来源文件名或路径。
- **工具。** 可见清单是快照，实际派发仍查注册表。取消后未启动的调用不能开始。执行端返回错误或发生 panic 要中止。正常结果里携带的工具错误仍由整批判定处理。
- **事件。** 消费者要读完通道。归并发生在发布前，内部拒绝见 `RuntimeStateError`。通道已满时工具进度预览可能被合并或丢弃，调用开始、输入与终态等必要事件会等待消费者。
- **子任务。** 启动前独占写入初始消息和父子关系，不能覆盖并发创建的胜者。只剩子会话而没有运行记录时，恢复最多投影为 `project_graph_orphan`，不再执行。前台取消保留 `aborted_streaming` 或 `aborted_tools`，后台仍能定向取消。等待超时只结束那次等待。代次和回收见[任务与子代理](tasks-and-agents.md)。
- **释放。** `MaxTurns == 0` 表示无限制，负值在入口应被拒绝，底层 `Query` 会 panic。宿主结束对话时调用 `Close`，按所有权清理会话资源。

## Goal 的保存与展示

目标可能跨越多次查询。排查时查[入口与续跑](goals.md)、[根会话与子任务绑定](../state/sessions.md#根会话的目标与子会话绑定)和[进程预算](budgets-and-limits.md)。启动、暂停或完成都要以匹配的持久修订为准。

## 怎样验证查询行为

从用户要求推导预期，列出默认配置、支持的非默认配置、失败路径和并发中间状态。分别记录已通过、失败和未执行的检查。[默认提示词](../../../engine/context/prompt_builder.go)给 CLI、`general-purpose` 和 `verification` 子代理这项指导。它不会替换自定义根提示词，也不会自动启动第二个模型。所选检查仍受工具权限和调用预算约束。

## 完成条件与评测范围

[回合结束决策](../../../engine/turn_end.go)根据本轮结果决定线程状态和 Goal 是否需要结算。[事件发布器](../../../engine/runtime_events.go)按提交时的会话身份发布一次终态。根 Goal 的结束事件和终态按顺序相邻发布，序号由独立事务确认。

收到已准入回合的 `EventTerminal` 时，引擎已经归并终态并释放本轮占用的[会话写锁](input-queue.md)和准入名额。调用方可以按终态尝试下一步，无需等完成通知返回或事件通道关闭。下一次提交仍要独立通过准入检查。并发提交被拒时，拒绝事件没有运行时序号，原回合继续执行。

| 终态 | 如何处理 |
|---|---|
| `completed` | 本轮提交成功。之后到达的取消不会改写它。收到普通查询的完成通知时，仍须单独核对任务结果 |
| `aborted_streaming`、`aborted_tools` | 本轮已取消。重试前核实已发生的工具操作 |
| `waiting_input` | 本次事件流已经结束。线程没有完成时间，逻辑 Goal 回合保持打开。按[中断恢复步骤](#中断怎样恢复)提交决定 |
| `persistence_error` | 提交未获确认。先核对持久记录，不能从回答预览推断执行成功 |
| 其他失败原因 | 按具体原因排查，例如 `model_error` 或 `max_turns`。失败、取消和等待都不会触发查询完成通知 |

入口按 `TerminalReason.ThreadStatus()` 区分完成、取消、等待和失败。即使没有 Go 错误，`max_turns` 和 `hook_stopped` 仍表示失败。仅观察到通道关闭不能推断成功。[Plain 和无头模式](../../../cmd/yhc/cmd/turn_end_test.go)缺少终态时报告异常退出。[TUI](../../../internal/tui/command_turn_end_test.go) 只有在命令回合确认完成后才启动后续请求。旧事件流的关闭不能结束新请求。

排查斜杠命令时，先看事件所属的会话和线程。`/resume`、`/new` 和 `/fork` 切换会话后，命令终态仍属于源线程。目标会话保留[恢复时确认的状态](../state/sessions.md)，新建和分叉的会话初始为 `idle`。等待审批时执行 `/status`，命令可以返回 `completed`，线程仍为 `waiting_input`，直到原请求得到处理。

TUI 和 AppServer 在提交前用 [`BindTurnStop`](../../../engine/input_sources.go) 绑定当前回合的取消操作。对于已领取的 Goal 续跑，ACP 也使用这个接口。引擎在更新目标前核对目标身份、目标内容版本和前一回合的终态序号，避免旧请求暂停已生成的下一次续跑。显式暂停整个会话仍走 `RequestStop`。

普通查询在处理 Stop Hook 和配置的 token 续跑后才能返回 `TerminalCompleted`。主流程没有独立的自动复核步骤。`SubmitMessageWithMetadata` 保留已接收的用户任务，历史复核元数据无法重新启用已移除的配置或参数。

无头和 Harbor 共用求解路径。Harbor 可以限定单次预算并分段恢复，但任务评测器另行判分，分数不回传给求解器。核实测试是否通过或任务是否得分，要查[实际执行结果与评测记录](../../contributing/evaluation/README.md)。

## 源码入口

[会话和提交](../../../engine/engine.go) · [内核选择](../../../engine/query_kernel_selection.go) · [查询调用](../../../engine/query.go) · [本次调用的依赖](../../../engine/query_runtime.go) · [中断和恢复](../../../engine/graph_hitl.go) · [模型节点边界测试](../../../engine/model_round_owner_test.go)

旧循环的职责变迁见 [ProjectGraph 交付记录](../../history/engine/project-graph.md)。研究当时的备选路径可对照 [Eino 收敛分析](../../migration/reference/engine/query-engine-eino-convergence.md)、[替换条件](../../migration/reference/engine/p12-p21-eino-lossless-replacement-design.md)和[实现复核](../../migration/reference/engine/query-loop-eino-implementation-review.md)。
