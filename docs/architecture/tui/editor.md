# 编辑、撤销与草稿归属

**Status:** current

**Last verified:** 2026-12-23

> **Ownership:** `internal/tui.App` 管理历史搜索和外部编辑。输入区与 Plan 弹窗各有草稿，共用文本、快照和撤销规则。

外部编辑器尚未退出时，用户可能已切换线程或修改原草稿。测试时同时保留两份不同的草稿，验证迟到的返回值不会覆盖另一份文本。历史搜索、撤销和光标恢复也需要核对原线程和结构化元素。

This contract extends [`composer.md`](composer.md). Every
editing operation preserves the selected thread's text, structured elements,
and cursor or deliberately rejects a stale result.

## 反向搜索历史

[`composerHistorySearch`](../../../internal/tui/composer_history_search.go)
stores the original rich draft, query, matching history indices, and selected
match.

- `Ctrl+R` starts search or advances to an older match.
- Matching is case-insensitive substring search, newest first.
- `Enter` accepts the preview without submitting it.
- `Esc` or `Ctrl+C` restores the original rich draft.
- Thread switching cancels search before another input owner activates.
- Search owns keys before ordinary textarea, Vim, and autocomplete handling.

No-match state restores the original draft while keeping the search query
visible. Search performs no I/O on a keypress; it scans the history already
loaded by the App.

## 外部编辑器

[`externalEditorCommand`](../../../internal/tui/external_editor.go)
is the shared composer/Plan resolver. It retains `x/editor` option behavior and
adds conventional `VISUAL` over `EDITOR` precedence; argument-bearing editor
values and Unicode or spaced file paths remain separate argv entries. The
upstream Snap guard stays fail closed. The composer expands retained paste
text into a temporary Markdown file before Bubble Tea `ExecProcess`.

When neither `VISUAL` nor `EDITOR` is configured, the accepted `x/editor`
platform default is nano on Unix and notepad on Windows. The footer currently
shows only that display name, not whether it came from `VISUAL`, `EDITOR`, or
the platform default. This is a discoverability limitation rather than an
external-editor lifecycle failure.

The completion message carries the target thread ID. The App applies the result
only if that thread is still active
([`applyComposerEditorResult`](../../../internal/tui/composer_editor.go)).
A changed target is rejected without replacing either draft.

External editing is available only for ordinary prompts. Slash and shell modes
retain their typed parsing boundary. General editor output is reconciled using
the composer range rule; intersected elements are removed rather than guessed.

Plan launches carry the active thread, approval request, Plan revision, exact
path, monotonic dialog generation, and a presentation snapshot containing
focus, selection, feedback, cursor, undo, and viewport. Completion validates
that identity against the active thread-attention request before reading disk.
A stale result is ignored; a process or read error remains visible without
closing or settling approval. Successful reload updates the reviewed-byte
digest and restores the snapshot, with current terminal geometry clamping the
viewport on render.

After either editor returns,
[`restoreTerminalCapabilitiesCmd`](../../../internal/tui/external_editor.go)
resets observed focus, requests a full repaint, and restores eligible focus
reporting, mouse cell motion, and blink in deterministic order. Suspend/resume
uses the same helper.

## 撤销

[`composerUndoEntry`](../../../internal/tui/composer_undo.go) captures full
text, cloned elements, and rune cursor offset. Each thread retains at most 100
entries. Text-changing composer operations record the prior state; successful
submission clears the stack so undo cannot resurrect sent input.

Undo, active history search, and external-editor transient state are
presentation-only and are not persisted in the session view sidecar.

A next-prompt ghost is also presentation-only. Rendering it creates no undo
entry. Explicit `Tab` or Right Arrow acceptance writes the suggestion into the
empty composer as one ordinary undoable edit; `Enter`, typing, history
navigation, mode changes, and stale async results never accept it implicitly.

## 按顺序调取历史

Up/Down recall and autocomplete have separate ownership. When history places
an entry into the composer, the exact untouched recalled text suppresses
command, file, and mention candidates. This keeps Up/Down assigned to history
traversal even when the recalled entry starts with `/`. The first edit makes
the text differ from the recall marker and re-enables normal hints.

Input-mode synchronization still follows the recalled text: a slash entry
enters command dispatch mode, while a later plain-text entry exits it. The
marker is presentation-only and is cleared when traversal returns to the
draft.

## Plan 反馈

The final Plan action opens a separate Bubbles textarea owned by
[`PlanDialog`](../../../internal/tui/plan_dialog.go). It uses the same
bounded construction, rune-cursor snapshot/restore, and max-100 undo helpers as
the composer
([`newBoundedTextarea`](../../../internal/tui/text_editor.go)), but it
never shares composer text, structured elements, history, or undo entries.

Feedback is multiline and resolves submit, newline, and undo through the App's
configured keybinding resolver. The visible footer renders those effective
bindings rather than hardcoded defaults. While Feedback owns focus, key and
non-key textarea messages—including paste completion and cursor ticks—remain
inside the modal. Pending multi-key chords are reset whenever focus ownership
changes.

Whitespace-only submit returns to Actions without settling. A nonempty submit
produces explicit typed Revise feedback; Esc returns to Actions while
preserving the draft, cursor, and undo stack. `PlanDialog.PlanResult` is the
only TUI Plan-intent source: Actions/Review Esc and force-close produce typed
Cancel with empty decision feedback even when the editor retains a draft.
The generic permission response channel is only a completion signal; missing
explicit Plan intent fails closed and cannot reconstruct Revise from widget
text.

Selecting a bypass target does not settle the dialog. `PlanDialog` replaces
the action rows with a visible risk statement and explicit No/Yes choices,
defaults to No, and requires a second Enter on Yes before emitting
`Confirmed=true`. No or Esc returns to Actions without changing the review
offset, feedback draft, cursor, or undo stack.

Theme changes, resize, and Plan reload preserve the same state. The
identity-matched external-editor round trip preserves that same snapshot and
has real PTY evidence. The semantic cursor token is stored in Bubbles'
pre-reversal form, producing a brand-background final cell in every color
profile.

`App` explicitly selects the no-color path from terminal
capabilities; a width-reserved render-only textarea clone inserts one literal
`▏` at the logical cursor while leaving the current character visible. It
does not change submitted bytes, rune cursor, undo, focus, viewport, or
runtime state. Blur and blink-hidden frames omit the caret; reduced motion
keeps it statically visible. Final-cell emulation, normalized goldens, and a
real color/no-color PTY capture cover empty/start/middle/end positions.

[共享编辑器](../../../internal/tui/text_editor.go)使用 [Bubbles v2](../../../go.mod) 的 textarea，按 rune 编辑。组合字符或通过零宽连接符拼接的 emoji 可能要多次退格才能删完。[`DisplayCellProfile`](../../../internal/tui/display_cell.go) 负责显示宽度和布局，不决定一次删多少字符。

## 按键由谁处理

`Ctrl+R` 反向搜索输入历史，`Ctrl+G` 打开外部编辑器。输入框和 Plan 反馈框共用聊天撤销键，默认为 `Ctrl+Z`。Plan 提交和换行也沿用聊天快捷键。命令面板和聊天滚动等操作由应用处理。

要修改已发送的消息，先给 [`chat:rewriteMessage`](../../../internal/tui/keybindings/schema.go) 绑定按键，默认没有快捷键。对话空闲时按键，选择一条自己的非空消息。[确认选择](../../../internal/tui/app.go)后，TUI 把原文放回草稿，等你编辑后再发送。图片只保留提示。

如果[引擎](../../../engine/engine.go)能按顺序匹配这条消息并成功截断对话，聊天视图也会从这条消息起移除后续内容。此次操作只影响内存，不改写持久化历史或还原工作区文件。要保留原对话继续试验，先用 `/fork` 分叉。旧命令 [`/rewrite` 和 `/retry`](../capabilities/commands.md#已移除命令的兼容处理) 已移除。

## 核验依据

- search behavior: [`TestReverseHistorySearchCyclesOlderAndCancelRestoresRichDraft`](../../../internal/tui/composer_history_search_test.go)
- editor stale-target and cleanup behavior: [`TestExternalEditorRejectsWrongThreadResult`](../../../internal/tui/composer_editor_test.go)
- shared resolver and Plan callback identity:
  [`TestP203ExternalEditorCommandResolution`](../../../internal/tui/external_editor_test.go)
- real Plan editor terminal round trip:
  [`TestP203PlanEditorRoundTripPTY`](../../../internal/tui/plan_editor_pty_unix_test.go)
  在常规 Unix 测试中往返两次，检查反馈光标和绕过确认界面。[竞态检测下的跳过原因](terminal-lifecycle.md#核验依据)单独记录。
- bounded per-thread undo: [`TestComposerUndoIsBoundedAndClearsAfterSubmit`](../../../internal/tui/composer_undo_test.go)
- shared-but-independent Plan feedback editing:
  [`TestP202FeedbackEditorSupportsComposerEditingContract`](../../../internal/tui/plan_feedback_editor_test.go)
- configured Plan key ownership:
  [`TestP202FeedbackUsesConfiguredSubmitNewlineAndUndoKeys`](../../../internal/tui/plan_feedback_editor_test.go)
- Plan feedback final-cell, no-color projection, layout/Unicode, and
  focus/blink/reduced-motion behavior:
  [`TestP20R2FeedbackCursorFinalCellsAcrossProfilesAndPositions`](../../../internal/tui/plan_feedback_editor_test.go)
- real color/no-color Plan feedback cursor frame:
  [`TestP20R2FeedbackCursorPTY`](../../../internal/tui/plan_feedback_cursor_pty_unix_test.go)
- explicit Plan terminal intent and bypass-back state preservation:
  [`TestP20R1BypassConfirmationBackPreservesPresentationAndCancelIsExplicit`](../../../internal/tui/plan_dialog_state_test.go)
- visible two-action bypass confirmation with default No:
  [`TestP20R3BypassConfirmationIsVisibleAndRequiresDistinctChoice`](../../../internal/tui/plan_dialog_state_test.go)
- fail-closed generic-response isolation:
  [`TestPermissionInteractionResultFailsClosedWithoutPlanTerminalResult`](../../../internal/tui/permission_lifecycle_test.go)
