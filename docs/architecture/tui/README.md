# 终端界面与事件流

**Status:** current

**Last verified:** 2026-12-20

> **Ownership:** 从 Bubble Tea 的输入、渲染与退出路径，追溯运行时状态和各组件的职责。

用户在终端发起一次工具调用时，引擎负责授权和实际执行。`RuntimeStateStore` 按顺序更新快照，`App` 根据快照和本地交互状态显示结果。光标、选区、弹窗和草稿可以由界面持有。重绘或切换任务不能改变一次工具调用的结果。

| 用户看到的现象 | 排查路径 |
|---|---|
| 同一条事件重复出现，或者重放后顺序不同 | [事件归并与回放](contracts/runtime-events.md) → [任务与权限展示](activity-and-permissions.md) |
| 忙碌时提交了第二条消息 | [草稿与提交](contracts/composer.md) → [队列接收和取消](contracts/busy-queue.md) |
| 重新进入后显示旧状态 | [会话恢复](contracts/sessions.md) → [通知生命周期](#notification-lifecycle) |
| 文字、颜色或选区错位 | [窗口布局](#rendering-and-layout) → [主题默认值、样式与动效](visual-design.md) |
| 退出后光标或输入模式异常 | [终端生命周期](contracts/terminal-lifecycle.md) |

## Design Rule

The engine owns bounded runtime truth. The Bubble Tea
[`App`](../../../internal/tui/app.go) owns presentation and interaction
state. The CLI selects the terminal application when starting or resuming an
interactive session. The default is Bubble Tea. A linked module can wrap its
model while the host retains engine and terminal cleanup. See the
[presentation roles and example](../runtime/core-module-composition.md#切换终端和桌面界面).
A rendered row, dialog, cached view, or queued preview must never become
the only record of a runtime fact.

## Contract Index

| Contract | Question it answers |
|---|---|
| [`architecture/tui/contracts/runtime-events.md`](contracts/runtime-events.md) | How runtime facts are identified, reduced, replayed, and delivered |
| [`architecture/tui/contracts/composer.md`](contracts/composer.md) | How text, images, mentions, paste, and submission snapshots compose |
| [`architecture/tui/contracts/editing.md`](contracts/editing.md) | How undo, search, external editing, and thread-local drafts behave |
| [`architecture/tui/contracts/busy-queue.md`](contracts/busy-queue.md) | What happens when input arrives while a leader or child is busy |
| [`architecture/tui/contracts/sessions.md`](contracts/sessions.md) | What resume, fork, replay, sidecar restore, and warnings may reconstruct |
| [`architecture/tui/contracts/responsive-layout.md`](contracts/responsive-layout.md) | How compact, standard, wide, modal, and scroll geometry are selected |
| [`architecture/tui/contracts/terminal-lifecycle.md`](contracts/terminal-lifecycle.md) | Which terminal capabilities, focus, suspend, quit, and cleanup paths are guaranteed |
| [`architecture/tui/contracts/accessibility.md`](contracts/accessibility.md) | Which no-color, reduced-motion, raw-history, Unicode, and discoverability guarantees apply |

```mermaid
flowchart TD
    accTitle: TUI runtime projection
    accDescr: QueryEngine events update the runtime store before Bubble Tea projects bounded state and sends typed controls back to the engine.
    Q["QueryEngine and AgentRunner"] --> E["turnEventEmitter"]
    E -->|"decorate + reduce"| R["RuntimeStateStore"]
    E -->|"publish QueryEvent"| A["Bubble Tea App"]
    R --> S["bounded selectors"]
    S --> A
    A --> P["thread views, composer, dialogs, layout"]
    A --> C["engine controls and submission"]
    C --> Q
    Q --> D["transcript and session storage"]
    D --> A
```

The ordering in the diagram is literal: [`turnEventEmitter.Emit`](../../../engine/runtime_events.go)
decorates and applies an event before it publishes that event to the consumer.
The reducer path is therefore available even when non-lossless delivery stops
after cancellation.

## State Ownership

| State | Canonical owner | TUI role |
|---|---|---|
| Thread, turn, message tail, tool, Agent execution, worktree, Goal, terminal, unresolved interaction | [`RuntimeStateStore`](../../../engine/runtime_state.go) | Read defensive snapshots and selectors |
| Logical WorkItems, Todo compatibility, and execution relations | root-QueryEngine-lineage WorkBoard | Read only through `TaskExplorerSnapshot`; never infer or mutate locally |
| Query execution, cancellation, permission settlement, Goal transitions/admission, durable leader pending input | `QueryEngine`, `RuntimeInputCoordinator`, and their collaborators | Invoke typed controls and render results |
| Agent execution, steering, and child pending messages | `tools.AgentRunner` | Invoke only engine-declared exact-generation controls |
| Conversation history and execution checkpoint | transcript and session packages | Inspect, resume, fork, and show warnings |
| Active thread, chat projection, draft, cursor, scroll, selection, modal stack | [`App`](../../../internal/tui/app.go) and `threadViewStore` | Own bounded presentation state |
| Transient in-process notifications | [`App.Update`](../../../internal/tui/app.go) and `NotificationStack` | Accept typed delivery, assign visible time, expire by deadline, and render the newest active value |
| Terminal capability snapshot, focus observation, reacquisition, and final writes | `terminalcap.Capabilities`, `FocusState`, `restoreTerminalCapabilitiesCmd`, and `TerminalOutput` | Select supported behavior, restore App-owned modes after handoff, and serialize bounded application output |
| Active theme and component styles | [`App`](../../../internal/tui/app.go) | Resolve startup theme once, apply validated explicit choices, and propagate one `Styles` value to current/future presentation consumers |

[`threadViewState`](../../../internal/tui/thread_view_state.go) explicitly
stores presentation state. Chat items can be rebuilt from runtime selectors or
durable transcripts; queue previews are local edit affordances, not durable
pending-input truth.

## Composer and Pending Input

Each thread has its own presentation draft, structured elements, and undo
state. Image elements contain identity, label, MIME, and rune range only; one
App-owned draft-media table retains captured bytes while they remain reachable
from a thread draft or undo projection. Async image results bind request,
leader-thread, draft-revision, and insertion-anchor identity. Submission makes
one validated ordered text/image snapshot and starts one engine admission; the
draft clears only after the matching idle or busy acceptance returns.

Busy leader input goes to the engine-owned durable
`RuntimeInputCoordinator`. Rich input uses Session-private media refs and an
ordered prompt record. Queue preview, chat, history, rewrite, search, and
selection receive sanitized descriptors only. `/queue edit` is the sole TUI
path that atomically materializes an exact pending ref record and removes it
durably before restoring a detached rich draft.

Child text input first enters
the Agent outbox and is acknowledged only after the coordinator durably
accepts the complete batch; child images remain unsupported. Runtime replay
does not dispatch pending input. An idle TUI may claim it as a fresh turn,
while ACP and plain callers wait for the next legal inbound boundary.

When the saved-root Goal capability is enabled, the App also waits on the
coordinator's separate Goal-only signal. Ordinary user/runtime input is
scheduled first; only an otherwise idle TUI may claim and submit the exact Goal
continuation through QueryEngine. The status line reads the reducer's Goal
snapshot and owns no completion or eligibility decision.

See [`architecture/tui/contracts/composer.md`](contracts/composer.md),
[`architecture/tui/contracts/editing.md`](contracts/editing.md), and
[`architecture/tui/contracts/busy-queue.md`](contracts/busy-queue.md).

## Rendering and Layout

`App.View` composes explicit rectangles, applies the active modal last, and
passes every return through [`finalizeView`](../../../internal/tui/app.go).
Completed chat items may be cached by semantic identity; active items remain
mutable. Frozen-item and viewport caches additionally require exact width and
the App-owned render-environment identity, so a resize, theme change, or
different injected display-cell profile cannot reuse stale measured lines.

`ChatView` is the sole scroll-follow and unseen owner. One value records
following state, a monotonic live append epoch, the first departure baseline,
and baseline validity. Live top-level history appends advance once; mutation,
grouping, finalize, render/cache work, truncation, reset, and transcript/
session/Agent hydration do not.

Every nonempty away projection publishes one
semantic `Jump to bottom`/new-message model consumed by both rendering and App
hit testing. Same-process thread switching preserves the `ChatView` object;
durable and Agent projection replacement preserve away intent with an invalid
baseline and a count-free jump action. One cached profile-cell projection now
owns the styled run, centered final row, and inclusive/exclusive hit bounds for
both rendering and App primary-click routing.

Tool history dispatch is centralized in
[`toolHistoryRendererFor`](../../../internal/tui/tool_history_renderer.go).
The focused inventory test classifies every `RegisterDefaults` entry into a
dedicated renderer or the audited generic set
([`TestToolHistoryRendererInventoryClassifiesEveryDefaultTool`](../../../internal/tui/tool_history_generic_test.go)).
This is a default-registry rendering inventory, not a claim that every default
tool is model-visible on every turn. Visibility is separately filtered by
registry state and tool selection ([`GetToolsForPreset`](../../../tools/presets.go)).

Every rich tool-history renderer also routes its known category label through
[`toolNameStyled`](../../../internal/tui/tools.go). The shared category map
uses semantic foregrounds—brand for shell/MCP, success for file operations,
sky for search/Task/web, and permission violet for Agent/Plan—on the
palette-owned `Element` background. To-Do retains its green category alias;
unknown dynamic tools retain the plain `ToolName` style. This boundary changes
only SGR styling: label text, display width, history dispatch, interaction,
transcript, and replay behavior remain unchanged.

## Notification Lifecycle

Interactive-TUI notifications cross one bounded presentation ingress. The
composition root first creates the Bubble Tea
[`Program`](../../../cmd/yhc/cmd/root.go), then
[registers and starts](../../../cmd/yhc/cmd/root.go)
`tuiNotifyAdapter`. Concurrent engine callbacks copy a typed value into its
latest-three pending mailbox and return without waiting for `Program.Send`,
`App.Update`, rendering, or expiry. One pump removes values in FIFO order and
calls `Program.Send` outside the mailbox lock; an item already removed may
remain in flight while overflow drops the oldest pending value.

```mermaid
sequenceDiagram
    accTitle: Non-blocking TUI notification delivery
    accDescr: Engine notifications enter a bounded mailbox, one pump delivers them to Bubble Tea, and App-owned deadlines expire visible toasts.
    participant E as "Engine notification producer"
    participant M as "Bounded TUI mailbox"
    participant B as "Bubble Tea program"
    participant A as "App.Update and NotificationStack"
    E->>M: "offer typed value"
    M-->>E: "return without UI backpressure"
    M->>B: "sole pump sends outside lock"
    B->>A: "serialized delivery message"
    A->>A: "assign visible time and earliest deadline"
    A-->>B: "redraw plus generation-fenced tick"
    B->>A: "deadline message while idle"
    A->>A: "prune every item due now"
```

[`NotificationDeliveryMsg`](../../../internal/tui/notifications.go) carries
message and severity only. `App.Update` assigns creation time on acceptance;
[`NotificationStack`](../../../internal/tui/notifications.go) owns the
five-second default TTL, newest-three visible eviction, earliest deadline, and
pure defensive reads.

A valid expiry message prunes every item due at the
App-owned current time. Earlier replacement deadlines advance a generation;
stale ticks are inert. If eviction moves the real earliest deadline later, the
already scheduled earlier wake remains authoritative and reconciles after it
fires.

The most recent active notification remains in the status line, with `(+N)`
for additional active items. Severity styling, focus behavior, and reduced
motion are unchanged: focus gates only separate external desktop handlers, and
reduced motion never disables in-process delivery or settlement. `View`,
`activeToast`, `Active`, `Count`, and render methods do not read time or mutate
the stack.

This ingress is TUI-specific. Plain, headless, ACP, standalone MCP, log, and
desktop notification handlers keep their existing owners. After
[`tea.Program.Run`](../../../cmd/yhc/cmd/root.go) terminates,
[`runTUIProgram`](../../../cmd/yhc/cmd/root.go) closes the adapter,
drops pending values, and joins the pump before closing `TerminalOutput`; later
offers are no-ops.

## Sessions and Terminal Boundary

Session resume restores durable messages and execution context, then permits a
later legal transport boundary to start a new turn. It does not replay tool
calls or stale interaction callbacks. Pending runtime input is recovered from
its own ledger and remains undispatched until claimed. Presentation sidecars
restore a safe subset only. See
[`architecture/tui/contracts/sessions.md`](contracts/sessions.md).

Terminal guarantees are limited to paths evidenced by the implementation:
Bubble Tea normal quit/EOF and suspend/resume behavior, plus the deferred panic
cleanup fallback. The TUI currently starts per-request cancellation contexts
inside the App; this architecture does not claim propagation of the CLI root
context through every App-started request. See
[`architecture/tui/contracts/terminal-lifecycle.md`](contracts/terminal-lifecycle.md).

## Architectural Invariants

1. Runtime facts are reduced before publication and are not reconstructed from
   widgets.
2. Presentation state may be cached or evicted without changing engine truth.
3. Unresolved interaction identity remains owner-thread scoped.
4. Replay and session inspection never dispatch model or tool work.
5. Pending runtime input is immutable after enqueue, durable until transcript
   settlement, and has exactly one coordinator owner; local preview state is
   never delivery truth.
6. Compact layout may omit detail, but commands remain reachable and durable
   transcript evidence remains inspectable.
7. Every default registry entry is classified into a dedicated renderer or the
   audited generic fallback; dynamic tools always retain a generic path.
8. Thread switching may suspend and later rebuild owner-scoped presentation,
   but cannot resolve or suppress the underlying runtime request.
