# 运行中的输入何时生效

**Status:** current
**Last verified:** 2026-12-29

> **Ownership:** 每个会话用一个 `engine.RuntimeInputCoordinator` 管理查询期间收到的输入。

用户在工具运行期间补一句“先别修改”，当前工具仍会执行到安全点。定位这条输入何时生效，要分别查接收、领取和写入对话的记录。具体交互见[忙碌时的输入选择](../tui/follow-ups.md)。

## 输入从接收到交付

The query runtime no longer uses `engine/queue.Manager`. User input, steering,
Agent messages, terminal Agent notifications, asynchronous hook rewakes,
explicit stop controls, ProjectGraph permission decisions, and Goal continuations share
one versioned `RuntimeItem` union and one durable ledger next to the session
transcript.

The coordinator is outside Eino Compose local state. A Graph invocation receives
only the current plain revision, while the live coordinator remains in the
project invocation context. This keeps channel, mutex, callback, registry, and
transport ownership out of Graph checkpoints.

The unrelated generic `engine/queue.QueueManager` and `TurnQueue` helpers are not
part of this query-runtime contract.

Ordered rich input is now part of this durable contract.
`QueryEngine.EnqueuePromptInput` admits text, image, resource-link, embedded
text, and embedded-blob parts in caller order, stores media in the
session-private `MediaStore`, and persists only opaque media references in a
versioned `promptrecord.Record`.

`QueuedPromptSnapshot` is a detached,
non-dispatchable projection for editing and display. Restart, edit, claim, and
execution reconstruct the exact ordered prompt from that durable record and
fail closed on missing, corrupt, or mismatched media. The older simple-text
runtime-item form remains readable; rich input has no inline-byte or
process-local fallback.

## 调度与安全点

- `PriorityNow`, `PriorityNext`, then `PriorityLater` defines scheduling order.
  FIFO is preserved within a priority.
- `is_meta` controls presentation only; it never overrides explicit priority.
- Session, Thread, and Agent scope must match exactly. Main and child runtimes
  cannot consume each other's input.
- A queued user turn is injected after a completed tool round or claimed as a
  fresh idle turn. Steering, Agent traffic, and async rewakes may enter at the
  next legal pre-model boundary.
- `PriorityLater` is eligible after `Sleep` and at a fresh inbound invocation
  boundary. It is not represented as in-flight preemption.
- `RuntimeItemGoalContinuation` 只经[专用入口](goals.md#哪些入口能继续)领取。通用选择器与安全点无论优先级如何都要跳过它。
- 作为消息注入的条目先发 `command_lifecycle:started`，再追加用户角色的附件。内核定下终态后才会完成。目标续跑通过最终准入后，也复用同一套回执、计量和结算流程。
- `RuntimeItemPermissionDecision` 只能由匹配的图中断领取。普通空闲领取和查询安全点都跳过它。它不生成用户消息，遵循[工具批次的恢复规则](#权限决定在崩溃后能否继续)。
- New input resets the repeated-identical-tool streak because it changes the
  strategy context.

```mermaid
flowchart TD
    accTitle: Runtime input delivery
    accDescr: Producers persist a scoped item before a Graph safe point injects it, the transcript confirms delivery, and the ledger item settles.
    Producer["TUI / async hook / Agent outbox"] --> Persist["Durable RuntimeItem enqueue"]
    Persist --> Coordinator["Session input coordinator"]
    Coordinator -->|"Graph prepare or after-tool safe point"| Started["started event"]
    Started --> Attachment["model-visible attachment"]
    Attachment --> Transcript["transcript checkpoint"]
    Transcript --> Settle["settle ledger item"]
    Settle --> Completed["completed event"]
```

## 持久化与回放

Coordinator mutation uses an atomic `0600` temp-file, file sync, rename, and
directory sync sequence. File state is committed before the corresponding
in-memory state becomes observable.

普通消息和 Goal 续跑使用下列状态。

```mermaid
stateDiagram-v2
    accTitle: Durable runtime item states
    accDescr: An item moves from pending to processing and settles only after transcript confirmation, cancellation, or permanent Goal rejection.
    [*] --> Pending: durable enqueue
    Pending --> Processing: safe-point or idle claim
    Processing --> [*]: transcript confirms runtime_item_id
    Processing --> Pending: restart without transcript confirmation
    Pending --> [*]: explicit pending cancellation
    Pending --> Rejected: permanent Goal supersession
    Processing --> Rejected: permanent Goal supersession
    Rejected --> [*]: durable settlement
```

On restart:

- transcript-confirmed IDs are removed from the ledger and deduplicated;
- unconfirmed `processing` items return to `pending` unless the decision lacks execution phase evidence;
- durably rejected Goal items are discarded and never recovered to pending;
- stale stop controls are discarded;
- image parts pass the shared strict engine admission both at enqueue and
  recovery: at most 20 PNG/JPEG/WebP/single-frame GIF images, 5 MiB each,
  10 MiB total, and 25,000,000 pixels each; strict base64, declared/detected
  MIME equality, an exact terminal boundary, and complete decode are required;
- image rejection happens before ledger mutation, and corrupt persisted image
  content fails closed instead of re-entering the pending queue;
- `UserImage.Name` and `UserImage.Path` are cleared before a new runtime item
  is persisted or projected from recovered state; the TUI retains its separate
  process-local preview for labels and editing;
- unsupported or corrupt ledger versions fail closed;
- an unavailable parent under which no ledger can exist starts empty only to
  preserve the existing transcript-repair path; enqueue/claim mutations still
  require the durable write and never fall back to memory;
- a delivered external outbox ID can be acknowledged without being injected
  again.

Agent terminal notifications and SendMessage payloads use two-phase transfer:
peek the source outbox, durably enqueue the complete batch, then acknowledge the
same stable IDs. Async exit-code-2 rewakes follow the same rule and cannot fall
through the ordinary hook-message drain.

## 权限决定在崩溃后能否继续

恢复入口会一起核对权限决定、图中断和原始转录。普通消息回执、界面事件和补齐对话时生成的占位消息都不能证明工具已执行。

| 持久记录 | 重启后的处理 |
|---|---|
| 中断还在等待用户决定 | 重新展示有效请求，等待授权 |
| 决定 v2 为 `pending` 或 `processing`，原始转录没有相反证据 | 允许重新领取，仍须匹配原中断并复核当前策略 |
| 工具派发前取消，旧决定已从账本移除 | 图检查点还在时重新询问用户。新决定的序号必须大于 `retired_decision_sequence`，避免账本回滚后重用旧授权。检查点已删除时，带该标记的 `interrupted` 记录仍可恢复 |
| 决定与当前中断不匹配 | 可能在保存下一项请求后、结算上一项决定前退出。保留两条记录，拒绝激活这个会话 |
| 决定 v2 为 `dispatching`，且 `graph_results` 能逐项核对 | 在原会话保留工具结果和错误，结算旧决定。其他已排队的输入仍按原规则交付 |
| 缺少可信的整批结果，已有结果与旧账本冲突，或存在未结算的 v1 决定 | 保留原记录并返回 `ErrToolExecutionUncertain`。[核对实际影响后再分叉](../../guides/sessions.md#工具执行到一半时进程退出了) |

[工具节点](../../../engine/graph_query_kernel.go)收齐决定后，在第一个前置 Hook 或工具运行前[同步写入](../../../engine/graph_decision.go) `dispatching`。写入失败时保留可恢复的领取记录。写入后到结果引用提交前退出，仍需人工核对。v1 的 `pending` 可能来自执行后的重新排队，也需要核对。

工具结果按模型顺序写入转录后，[结果引用](../../../engine/graph_results.go)把原决定与检查点、轮次、调用、实际输入摘要、转录条目和错误状态关联起来。参数和结果正文不再复制到引用里。条目仍为 `dispatching`，只认识旧格式的读取端会停下。若同一次授权后还要运行下一批工具，先撤下上一批的恢复凭据。下一批完成后才能一起恢复。

[恢复提交](../../../engine/graph_result_recovery.go)先在会话元数据里撤下中断并记下结算摘要，再移除对应检查点，最后清掉已结算的决定。中途再次退出时，只有同一份结果和结算摘要能继续清理。分阶段恢复在提交前不会改写这些文件。

写结算摘要前，存储层会[再次核对转录版本](../../../engine/transcript/conditional_metadata.go)。提交后，恢复进程持有转录写锁，重读主本，核对原始记录和本次写入的摘要，直到清理完检查点与旧决定。若有其他写入插入两次核对之间、尾行未闭合，或自定义 `Journal` 未实现 `CommitMetadataAtRevision`，恢复会停下，保留尚未清理的证据。

原生 JSONL 丢失同步确认时，可以在同一恢复实例上重试，已经写入的摘要只需重新确认。事务存储在写事务内复核版本。若事务提交结果不明，旧句柄会拒绝继续操作，需要重新打开会话，按存储提供方最终发布的版本恢复。

## 同一会话有多个写入方时

普通回合和[根 Goal 回合](goals.md)在模型请求、工具执行和终态提交期间持有[会话写锁](../../../engine/session_writer.go)。当前协调器仍能接收后续输入。另一进程可以只读查看，不能同时激活、改写、分叉或删除这个会话。引擎在[发布终态](query-engine.md#完成条件与评测范围)前释放本轮写锁，包括进入 `waiting_input` 的情况。进程退出也会释放锁。

1. 使用输入账本的空锁文件取得写入权，[核对账本摘要](../../../engine/input_ledger.go)。即使账本没变，也要核对最新消息或生命周期边界的身份、保存的 Goal、权限、Plan、模型和中断状态。标题变更不改变执行权限。
2. [普通追加](../../../engine/transcript/session_writer.go)在会话锁内打开文件，先锁文件描述符，再取 `.write.lock` 的共享锁。持锁期间已写过记录的句柄还会核对文件长度，发现旧版客户端插写就停止。重写和[终答发布](../../../engine/transcript/turn_commit.go)需要独占 `.write.lock`。SQLite 在事务内从数据库取得记录，投影文件不能单独证明写入成功。
3. 入队、领取和结算复用当前协调器持有的锁，每次替换账本前再次核对摘要。其他客户端要等写入结束后重新打开会话。锁只约束遵守协议的本机写入方，升级前先停止旧进程。

领取和提交是分开的。两个进程竞争同一条输入时，后到的进程可能在核对旧摘要时短暂占锁。已领取的进程在提交前会短暂等待，只重试取锁。取消、持续占锁或账本变化都会阻止本次执行，不会重新领取或派发。

## 审批后的终答何时算成功

[引擎](../../../engine/graph_turn_commit.go)只在图正常返回、所有批次的结果引用可逐项核对、转录末尾恰好还差一条普通助手回复时走这条路径。根会话的 [Goal 终态事务](goals.md#一次续跑怎样避免重复投递)也使用下表的提交顺序，自行决定目标状态、用量和续跑游标。等待新输入、取消、绑定到 Goal 的子任务和需要压缩或修复转录的回合各走原有流程。

| 最后确认的写入 | 此时退出，再开原会话 |
|---|---|
| 工具结果和引用 | 核对原始历史并结算，不重跑工具或模型 |
| `interrupted` 检查点和结算摘要 | 按摘要清理匹配的旧图和决定。即使两者都已清理，也能读到工具结果，未提交的预览可能丢失 |
| 一次发布的终答和 `completed` 检查点 | 读到唯一终答及对应消息数，即使客户端还没收到成功事件 |

[转录提交](../../../engine/transcript/turn_commit.go)先编码两次写入，确认中断态后才删除旧图并结算对应决定，保留其他队列项。每次写入都要核对前一版本，写完再读回。原生 JSONL 通过同目录临时文件替换，SQLite 分两次写事务提交，读回时由数据库重新提供投影。自定义 `Journal` 缺少 `CommitTurn` 时会在清理前失败。

会话写锁覆盖两次发布和中间的清理。存储拒绝写入或确认丢失时，[终态事件](../../../engine/runtime_events.go)只报告一次 `persistence_error`。原句柄停止接收输入，重新打开会话才能确认终答是否已提交。

## 停止请求与入口差异

`RuntimeStopGraceful` waits for a canonical round boundary.
`RuntimeStopImmediate` also invokes the active abort controller. Neither mode
claims that a non-cancellable model or blocking tool was preempted.

The TUI subscribes to the coordinator and may start a fresh turn while idle.
ACP and plain transports do not fabricate hidden prompts; pending runtime input
is absorbed at their next legal inbound request boundary. `Ctrl+C` and ACP
Cancel request immediate stop only while the same turn controller remains
active. Terminal settlement and controller identity close the cancellation
race, so an idle or late Cancel cannot stop the next prompt.

Goal 续跑项有自己的通知和领取方法。`SubscribeRuntimeItems`、`ClaimNextRuntimeItem` 和图内安全点都不会分发它。只有[具备续跑能力的入口](goals.md#哪些入口能继续)能领取。永久失效时先持久化 Goal 的拒绝记录，再把协调器条目标为 `rejected` 并结算。写入失败则保留重试机会，同一项可能回到待处理状态。

## 源码入口

- [`RuntimeItem` and coordinator](../../../engine/input_coordinator.go)
- [`EnqueuePromptInput` and `QueuedPromptSnapshot`](../../../engine/queued_input.go)
- [Versioned ordered prompt record](../../../engine/internal/promptrecord/record.go)
- [Session-private media store](../../../engine/internal/mediastore/store.go)
- [Goal continuation identity and admission](../../../engine/goal_continuation.go)
- [`validateUserImages`](../../../engine/user_image_admission.go)
- [External outbox transfer](../../../engine/input_sources.go)
- [ProjectGraph safe-point projection](../../../engine/round_lifecycle.go)
- [Graph invocation revision](../../../engine/graph_query_kernel.go)
- [Transcript settlement](../../../engine/engine.go)
- [TUI idle subscription](../../../internal/tui/queued_input.go)

## 核验依据

- [Coordinator priority, recovery, replay, and persistence tests](../../../engine/input_coordinator_test.go)
- [Queued rich-input admission, edit, and recovery tests](../../../engine/queued_input_test.go)
- [Canonical safe-boundary tests](../../../engine/query_queue_drain_test.go)
- [Canonical ProjectGraph fixture](../../../engine/testdata/canonical_trace/queue_safe_boundary.golden.json)
- [Agent outbox acknowledgment tests](../../../tools/agent_runner_test.go)
- [TUI idle and restart-preview tests](../../../internal/tui/queued_input_test.go)
- [ACP next-inbound rewake test](../../../server/acp/agent_test.go)
- [P24.3 continuation, rejection, receipt, and recovery tests](../../../engine/goal_continuation_test.go)
- [P24.4 Goal wake, admission, and TUI tests](../../../engine/goal_workflow_test.go)
- [P24.4 TUI consumer and PTY tests](../../../internal/tui/goal_workflow_test.go)
