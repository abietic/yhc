# 运行中的输入何时生效

**Status:** current
**Last verified:** 2026-12-26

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

检查 `permission_decision.version` 和当前条目的 `state`。外层账本版本、普通消息回执和对话中单个工具结果都不能单独证明整批执行到了哪一步。

| 持久记录 | 重启后的处理 |
|---|---|
| 中断还在等待用户决定 | 重新展示有效请求，等待授权 |
| 决定 v2 为 `pending` 或 `processing` | 尚未进入工具批次。允许重新领取，仍须匹配原中断并复核当前策略 |
| 决定与当前中断不匹配 | 可能在保存下一项请求后、结算上一项决定前退出。保留两条记录，拒绝激活这个会话 |
| 决定 v2 为 `dispatching`，或存在未结算的 v1 决定 | 保留原记录并返回 `ErrToolExecutionUncertain`。[核对实际影响后再分叉](../../guides/sessions.md#工具执行到一半时进程退出了) |

[工具节点](../../../engine/graph_query_kernel.go)收齐决定后，在首个前置 Hook 或工具运行前[同步写入一次](../../../engine/graph_decision.go) `dispatching`。写入失败时保留可恢复的领取记录。写入成功后即使还没产生副作用就崩溃，也要人工核对。v1 的 `pending` 可能来自执行后的重新排队，无法安全区分。成功结算后条目才从账本中移除。

另一个进程可能在工具启动前就读过同一授权。普通入队、恢复、领取和结算都要[在同一把文件锁下核对账本内容摘要](../../../engine/input_ledger.go)，再原子替换文件。即使修订号相同，内容变化也会阻止覆盖。写入冲突时，旧进程必须重新打开会话。工具运行期间不持锁。这个保护只覆盖遵守该协议的本机账本写入，外部服务仍可能需要单独核对。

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
