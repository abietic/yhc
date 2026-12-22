# P47.1 确认操作时锁定原执行目标

**Status:** historical
**Closed gaps:** G38
**Completed:** 2026-08-07
**Adoption:** `combine`

> **Ownership:** 在 `Ctrl+T` 中发起发送、继续或取消时，记住当时的执行实例与快照。等待用户确认期间，列表刷新可能已经换了顺序。

[终端档案](README.md) · [当前文档 · 终端界面](../../../architecture/tui/README.md) · [实施记录](../../../superpowers/plans/2026-08-07-p47-1-task-explorer-action-intent.md)

[交付结果](#交付结果) · [Correlation And Compatibility](#correlation-and-compatibility) · [Proof And Rollback](#proof-and-rollback)

## 交付结果

P47.1 keeps `TaskExplorerPanel` as the sole owner of transient Ctrl+T action
state and keeps the engine provider as the only mutation authority. Starting
send, continue, or cancel confirmation now captures one immutable intent from
the displayed row and cached snapshot: request ID, exact BoardID and board
revision, correlation-only runtime revision, exact AgentID and generation,
queued-input MessageID, action, and textual target label. Mutable payload text
is stored separately and copied only when the user submits.

A refresh can replace rows, remove the original row, or move selection to an
equal-looking execution, but it cannot rewrite the pending intent. Submission
therefore sends the original identity to the engine for current-truth
reauthorization instead of rebuilding a request from the current selection.
The prompt renders the frozen textual target without provider or runtime I/O.

## Correlation And Compatibility

Before synchronous provider dispatch, the panel copies the submitted intent
locally and clears only that old pending value. If dispatch re-enters the panel
and starts a newer prompt, the older result cannot clear or rewrite it. Exact
result matching covers request, board, board revision, AgentID, generation,
MessageID, and action.

A successful send uses the engine's established
`MessageID == RequestID` result rule; other actions preserve the frozen
request MessageID. Runtime revision remains correlation-only because the
engine returns current reauthorization truth rather than echoing it exactly.

Immediate inspect, switch, pause, and resume actions still use the existing
engine-declared availability and exact selected execution. No public API,
durable format, engine event, replay, permission, ACP, Ctrl+B, `/team`,
WorkBoard, or `AgentRunner` behavior changed. P47.2 owns WorkItem-scoped
settlement, P47.3 owns exact navigation activation, and P47.4-P47.7 retain the
deeper explorer presentation scope.

## Proof And Rollback

The table-driven regression exercises send, continue, and cancel across both
original-row removal and equal-label row reordering with changed board and
runtime revisions. It first reproduced retargeting to the new selection, then
proved every submitted field remains bound to the original intent. Separate
tests prove an older synchronous result cannot erase a newer prompt and that
repeated render calls are pure.

The existing P31.4 confirmation contract now
also asserts the frozen target shown to the user. Independent review found one
send-result correlation mismatch against the real engine shape; an additional
red test reproduced the missing refresh before the action-specific rule closed
it.

Focused normal and race tests plus the repository formatting, lint, test,
build, documentation, migration-manifest, queue, and diff gates close the local
candidate. This presentation-state repair changes no terminal control-byte,
process-lifecycle, responsive-layout, durable, or live-provider boundary, so a
new PTY or physical-terminal claim is not required. Remote CI is reported
separately when unavailable because of quota exhaustion.

A squash revert restores selection-at-submit behavior without data migration,
but reopens G38. No later P47 or P48 slice is required for rollback.
