# 任务进度、权限请求与用户注意力

**Status:** current

**Last verified:** 2026-12-20

> **Ownership:** 说明终端怎样展示模型尝试、任务状态和待决定的权限请求。

排查“任务还在转，按键却没有反应”时，先找[运行时事件](contracts/runtime-events.md)和当前选择的任务，再检查是否有等待输入的交互。动画只反映界面正在刷新。

- 请求重试后显示了旧状态，查[模型尝试](#model-attempt-projection)的身份和生命周期。
- 任务列表有结果但详情为空，查[任务视图](#current-task-facing-surfaces)所选的逻辑任务、执行代次与分页位置。
- 有权限请求但找不到操作入口，沿[交互和注意力路径](#permission-and-attention-path)检查。是否批准由[引擎的权限策略](../capabilities/permissions.md)裁决。

回到[终端总览](README.md)。

## Runtime Projections

The TUI does not consume one giant snapshot on every frame. The engine exposes
bounded projections for distinct consumers:

- [`TaskExplorerSnapshot`](../../../engine/task_explorer.go) for WorkItems,
  exact execution generations, task panels, activity, and the wide sidebar;
- [`ThreadCatalogSnapshot`](../../../engine/thread_catalog.go) for thread
  navigation and attach mode;
- [`AgentDetailSnapshot`](../../../engine/agent_detail.go) for explicit
  non-transcript detail such as output and lineage compatibility;
- [`AgentExecutionDetail`](../../../engine/agent_detail.go) for exact-current,
  terminal-output and lineage reads in Ctrl+T;
- [`AgentTranscriptPage`](../../../engine/agent_transcript.go) for bounded,
  generation-bound transcript pages in thread switching, Ctrl+T, Ctrl+B, and
  the `/team` read-only peek;
- [`ThreadAttentionSnapshots`](../../../engine/thread_attention.go) for
  unresolved owner-scoped interactions;
- [`AgentParentTraceSnapshots`](../../../engine/agent_trace.go) for the
  bounded child trace shown in a parent Agent tool row.

### Model-attempt projection

P29.4 attempt events are engine-owned runtime facts. `RuntimeStateStore`
retains bounded request, attempt, profile, phase, failure, admission, retry,
switch, provider-call, and output-disposition fields. They are process-local
diagnostics, not Session recovery authority.

The App attaches streamed assistant, thinking, and uncommitted tool
presentation to the exact attempt ID. TUI is the only retractable entrypoint:
after the engine confirms a constructable alternate, one tombstone removes
only the discarded attempt's ChatView items, tool index, active tree, progress
entry, and streaming/thinking state.

Pointer and attempt-owner checks prevent a
reused tool-call ID from deleting another attempt. Plain/headless, ACP, and
default library projection cannot switch after visible assistant output.
The later safe `started` event produces one bounded warning; the App does not
derive it from failed output and does not write it to chat or durable state.

### Current task-facing surfaces

Task and Agent rows share one selector, while each surface retains an explicit
presentation or compatibility boundary:

| Surface | Projection | Current interaction |
|---|---|---|
| Ctrl+T Task Explorer | defensively cached `TaskExplorerSnapshot`, exact detail readers, plus `ApplyTaskExplorerAction` | Responsive mixed list with textual WorkItem/execution kind, exact composite selection, composable local filters/search, explicit controls/list/detail focus, resolved disabled-action hints, render-derived mouse containment, WorkItem `overview`/`activity`, execution `overview`/`activity`/lazy `transcript`/`output`/`lineage`, independent detail scroll, refresh, engine-declared controls, and one typed exact-generation switch target |
| Ctrl+B Background Tasks | ordered WorkItem and exact execution rows from `TaskExplorerSnapshot` | Retained execution inspection and the same exact-generation detail, transcript, message, cancellation, pause/resume, and abort dispatcher; WorkItems are read-only |
| `/team` | ordered exact execution rows from `TaskExplorerSnapshot` plus bounded transcript readers | All-sub-agent read-only monitor, peek, and exact thread switch; parent lineage is not a TeamID |
| activity tree and wide sidebar | bounded `TaskExplorerSnapshot` summary | Selector-ordered live activity, done/total, attention, hidden counts, and compact status |
| `/tasks` | bounded `TaskExplorerSnapshot` formatted by the command layer | Labelled durable, read-only WorkItems, exact generations, links, hidden counts, and unavailability diagnostics |
| Task/Todo tool history | persisted tool-call input/result | Per-call summary or expanded raw content; not current board state |

Ctrl+T projects one deterministic list from the cached selector snapshot:
engine-ordered WorkItems first, then engine-ordered exact execution
generations. Every mixed row starts with textual `WorkItem` or `Execution`
kind.

Selection is one mutually exclusive `(BoardID, WorkItemID)` or
`(AgentID, Generation)` key; refresh and reorder restore only that exact key,
missing rows fall back by the clamped prior cursor, empty snapshots clear local
selection/detail state, and resize changes only viewport offset. No title,
owner, thread, or list position becomes identity, and the TUI does not infer a
cross-kind execution relation.

Filtering is a panel-local projection over the cached rows: `active` consumes
only exact WorkItem `in_progress` or live execution phases, `attention`
consumes only row attention facts, and `terminal` consumes only exact terminal
statuses/phases. Search is an AND condition over that filter.

One private
descriptor resolves canonical keys and their textual hints; action
availability still comes only from each exact execution's engine declaration.
Controls, list, and detail publish explicit focus. Render-derived hit regions
are invalidated whenever their frame becomes stale, and App consumes Task
Explorer mouse input before chat; pointer input never submits an action.

`Refresh` takes a defensive panel-local copy of the snapshot, including nested
row/link slices and hidden-count maps. The selected WorkItem or exact execution
then projects two pure cached views: `overview` carries identity, lifecycle,
ownership, and structural facts; `activity` carries only cached execution,
tool/count, link, attention, and diagnostic facts supported by that row kind.

Left/Right or `h`/`l` switches tabs only while detail owns focus. Vertical,
page, bound, and wheel input moves an independent detail offset, never the list
selection or offset. WorkItem links require exact `(BoardID, WorkItemID)` and
execution facts require exact `(AgentID, Generation)`. Because snapshot
attention and diagnostics lack `BoardID`, duplicate cross-board WorkItem IDs
make those facts unassignable and the panel omits them. Render and cached-tab
input remain provider-, action-, transcript-, filesystem-, and Git-I/O free.

Exact execution detail adds lazy `transcript`, `output`, and `lineage` tabs.
Entering a deep tab, explicit refresh, or transcript older-page request starts
at most one Bubble Tea command. Each request/result binds the exact selection,
Session, thread, generation, request generation, tab, and opaque cursor.
Selection movement, filter replacement, tab change, refresh supersession,
generation replacement, duplicate/out-of-order completion, and panel close
invalidate the result; the renderer observes only accepted cached state.

Transcript keeps the existing bounded generation-bound pager. Output and
lineage share `QueryEngine.AgentExecutionDetail`; lineage reads metadata only.
Because AgentRunner continuation reuses its terminal output path, a live
nonterminal generation renders no prior result.

A current terminal generation
uses the bounded output tail and must still match the requested Agent,
generation, Session, thread, and output path after I/O. A retained historical
row whose Agent ID now names another generation is explicitly unavailable
rather than rebound. These readers do not query AgentRunner messages or create
a second transcript/output store.

Starting send, continue, or cancel confirmation freezes one immutable
presentation intent: request ID, exact BoardID/revision, correlation-only
runtime revision, exact AgentID/generation, MessageID, action, and textual
target label. Payload remains separate. Refresh may replace rows and move
selection, but submission still sends that frozen identity for engine
reauthorization; result correlation cannot clear a newer pending intent.

Queued-input cancellation additionally carries the exact returned `MessageID`.
Switch declaration and application call the same engine resolver and return
one typed Session/thread/Agent/generation/mode target.
Ctrl+T copies and revalidates that complete target against fresh snapshot and
catalog facts before changing the view; stale, duplicate, mismatched,
replay-only, evicted, unresolved, and pre-dispatch targets fail visibly without
a transcript command.

A legacy Session whose WorkBoard is not authoritative
retains exact-generation read-only transcript/navigation rows but receives no
mutation controls.

Thread switching first captures the current presentation state, activates the
target mode, restores its view state, then starts at most one asynchronous
bounded transcript page for the exact Agent/thread/generation. Ctrl+T binds its
complete exact target to that pager: initial, older, and forced-refresh requests
revalidate before dispatch and again before application, so a superseded
generation cannot be rebound by a reused ThreadID.

Generic picker, Ctrl+B, and
`/team` navigation retain their existing ID-oriented lookup. The TUI applies a
page only while the same thread, generation, request generation, and cursor
remain current; older pages prepend by stable transcript-entry identity without
collapsing equal display text. See
[`switchThreadView`](../../../internal/tui/thread_view_state.go) and
[`activateThreadEntry`](../../../internal/tui/thread_navigation.go).

Replay-only and evicted-transcript activation and paging dispatch no model or
tool work, and their send/pause/resume/abort controls fail closed. Leaving a
thread with an active permission, question, repeated-tool, or
Plan dialog suspends only that presentation: the modal drops its sender before
the coordinator closes the detached UI response channel.

An empty waiter exits,
while a valid response already submitted remains deliverable exactly once. If
no response was submitted, the canonical request remains unresolved and
unsuppressed; returning to the exact owner re-presents it. Structured
Plan/question data is frozen with the submitted request, and a late settlement
cannot touch the next owner's same-kind modal. Thread navigation therefore
cannot implicitly grant, deny, resume, abort, or otherwise mutate child runtime
truth.

[`TeamsPanel`](../../../internal/tui/teams.go) is the compact multi-Agent
monitor exposed by `/team`. Its rows come only from `TaskExplorerSnapshot`;
exact thread, status, attention, attach mode, and display mode travel with that
execution row. Foreground, background, foreground-detached
`backgrounded`, waiting-input, paused, and terminal meaning is textual.

The
execution mode is derived from the current `AgentRunner` generation at selector
time; it is not a new durable field or mutation owner. `Tab` opens a
bounded read-only transcript peek and `Enter` calls the same
`activateThreadByIDWithCmd` navigation action used by the thread picker. The
monitor has no send, permission/question settlement, steering, detach, or
abort providers, and remains available while the leader request is running.

## Permission and Attention Path

The active TUI path is:

```mermaid
sequenceDiagram
    accTitle: TUI permission and Plan settlement
    accDescr: PermissionCoordinator registers one request, the owner-scoped dialog returns a typed answer, and the coordinator settles it exactly once.
    participant PC as PermissionCoordinator
    participant AD as App.MakePermissionPromptFn
    participant TS as threadAttentionStore
    participant UI as Permission/Question/Plan dialog
    PC->>PC: register canonical request + emit request event
    PC->>AD: call presentation adapter
    AD->>TS: enqueue owner-scoped request
    TS->>UI: present only for active owner thread
    UI-->>AD: explicit terminal Plan result or ordinary response
    AD-->>PC: decision
    PC->>PC: settle once + return Plan to Active + emit resolved event
```

The coordinator owns identity and exactly-once settlement
([`PermissionCoordinator.request`](../../../engine/permission_interaction.go)).
The App adapter only presents and converts the result
([`MakePermissionPromptFn`](../../../internal/tui/app.go)).
[`threadAttentionStore`](../../../internal/tui/thread_attention.go)
routes the request to `PermissionDialog`, `QuestionDialog`, or `PlanDialog`
([`presentNextThreadAttention`](../../../internal/tui/thread_attention.go)).

[`suspendThreadAttentionPresentation`](../../../internal/tui/thread_attention.go)
separates modal lifetime from coordinator lifetime during thread switching.
For Plan, the dialog renders the engine-provided exact plan identity and maps
the exact previous mode, accept-edits, bypass, cancellation, and feedback to
one explicit terminal request/revision decision.

The generic permission
response is only a completion signal; missing Plan-specific intent fails
closed, and retained feedback cannot turn Esc or force-close into Revise. The
dialog never creates session or persistent permission grants.

`PlanDialog` separately owns only presentation: explicit Review, Actions,
Feedback, and BypassConfirmation focus; one bounded rendered-line viewport;
and review/action hitboxes. A bypass action changes only focus. Explicit Yes
is the sole `Confirmed=true` path; No/Esc returns to Actions without losing
selection, review offset, feedback draft, cursor, or undo.

A request starts in
Review. In Review focus, PageUp/PageDown page the Plan, wheel events scroll only
within the review rectangle, and primary clicks focus or select without
submitting. BypassConfirmation instead admits only its own Up/Down/Tab
selection, Enter, visible No/Yes hitboxes, and Esc; review, action, feedback,
editor, page, wheel, motion, release, and unrelated pointer input are ignored.

Keyboard and mouse routing enter that confirmation branch before every generic
Plan path. The frame publishes only its outer rectangle and the current
rendered No/Yes hitboxes; review, action, and feedback geometry is cleared,
including before-first-render and resized stale-frame cases. Standard and
compact frames use the same two controls.

The previous-mode action is first
and duplicate accept-edits/bypass targets are omitted. Resize and theme
propagation preserve focus, selection, and offset and clamp only to new
rendered bounds. G24 delivery evidence is in
[`g24-plan-confirmation-input-isolation.md`](../../migration/history/tui/g24-plan-confirmation-input-isolation.md).

Feedback focus owns an independent multiline textarea built from the same
bounded construction, cursor snapshot/restore, and undo helpers as the main
composer. It consumes the App's configured submit/newline/undo bindings,
renders those effective hints, keeps paste and cursor messages inside the
modal, and uses semantic input surface/border/text/placeholder/cursor styles.
Empty feedback does not settle; Esc preserves draft/cursor/undo; typed Revise
returns to the engine without becoming a generic permission denial.

Composer and Plan external editing share one `x/editor`-option resolver with
`VISUAL` over `EDITOR` precedence. Plan launches bind the active thread,
request, revision, exact path, and monotonic generation to a full presentation
snapshot.

Completion validates the active thread-attention owner before disk
reload; stale results are ignored, failures keep approval open, and successful
results restore the reviewed digest, focus, selection, feedback, cursor, undo,
and viewport. Plan, composer, and suspend/resume use one ordered full-repaint,
focus, mouse, and blink reacquisition helper. A repeated fake-Vim PTY round
trip proves resize, alternate-screen, keyboard, page, and mouse behavior.

ProjectGraph uses the same dialogs but a different durable owner boundary.
When `PermissionRequestEvent.Source == "project_graph"`, the App may receive a
cold-reprojected request with no callback channel. The dialog response is
converted to `PermissionInteractionResult`, passed to the engine's exact active
interrupt, and persisted as a priority-now permission-decision `RuntimeItem`.
The normal queued-input scheduler then resumes the Graph. The App never stores
opaque Graph state, exact hidden arguments, or permission authority; stale
requests are rejected by the engine.

`PermissionQueue` still exists in `chat_integration.go`, but it is not the
active structured permission path wired by
[`runTUI`](../../../cmd/yhc/cmd/root.go). Coordinator-originated
events update runtime state but are not allowed to enqueue a duplicate dialog
([`handleEngineEvent`](../../../internal/tui/app.go)).
