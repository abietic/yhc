---
name: tui-runtime-change
description: Change or review the YHC terminal interface, reducer, queue, replay, rendering or PTY lifecycle. Use for engine changes that affect the TUI projection.
---

# TUI Runtime Change

Treat the TUI as a projection of engine-owned runtime truth.

Check [`$skill-runtime` admission](../skill-runtime/SKILL.md) for the affected TUI or runtime state.
This is risk-bearing work. Start or reuse a run before selecting the contract.
Use `tui-runtime-change` as the audit kind.

## Route the change

Start with the [TUI map](../../../docs/architecture/tui/README.md).
Follow the observable behavior to the owning contract.

| Question | Contract |
|---|---|
| Which facts survive reduction and replay? | [Events](../../../docs/architecture/tui/events.md) and [activity and permissions](../../../docs/architecture/tui/activity-and-permissions.md) |
| What is edited, submitted or queued? | [Composer](../../../docs/architecture/tui/composer.md), [editor](../../../docs/architecture/tui/editor.md) and [follow-ups](../../../docs/architecture/tui/follow-ups.md) |
| Which session opens and what is restored? | [Session picker](../../../docs/architecture/tui/session-picker.md) and [session state](../../../docs/architecture/state/sessions.md) |
| What appears at this size or color depth? | [Layout](../../../docs/architecture/tui/layout.md), [visual design](../../../docs/architecture/tui/visual-design.md) and [accessibility](../../../docs/architecture/tui/accessibility.md) |
| Which terminal modes and resources must be restored? | [Terminal lifecycle](../../../docs/architecture/tui/terminal-lifecycle.md) |

Use the [verification index](../../../docs/migration/verification/README.md)
for PTY and performance checks. Keep [comparison snapshots](../../../docs/migration/reference/README.md#终端交互)
separate from the current implementation.

## Preserve core invariants

1. Engine reducers own runtime facts; the TUI owns presentation.
2. Runtime-visible events carry stable session, thread, request, and owner
   identities where required.
3. Replay reconstructs state without dispatching tools or model calls.
4. Render cost is bounded by visible content and active animation.
5. Compact views may omit detail, but sanitized transcript/raw evidence remains
   available.
6. Terminal modes are restored after normal exit, error, timeout, and cancel.
7. Every model-visible tool has a dedicated renderer or audited generic path.

## Implement state before presentation

When adding a visible capability:

1. define the engine/runtime event;
2. update reducer transitions;
3. add replay behavior;
4. expose a stable projection;
5. render it in the TUI.

Do not make widget-local state the only source of runtime truth.

## Verify by boundary

Use:

- reducer and transition tests for runtime state;
- replay tests proving no dispatch;
- golden tests at representative widths such as 40, 80, 120, and 180;
- PTY tests for paste, resize, mouse, alternate-screen, approval, cancel, and
  terminal restoration;
- race tests for engine/session/TUI/ACP interactions;
- performance tests for long history, fan-out, and event batching.

Update only the affected TUI contract, map, or verification document through
`$write-docs` when documentation was requested or owned facts changed.
Finish through `$iteration-workflow`; it owns shared repository verification
and final caller-worktree evidence.
