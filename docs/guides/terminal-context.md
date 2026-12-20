# 在终端里附上文件、输出或变更

**Status:** current

**Last verified:** 2026-12-20

> **Ownership:** 选择发送给模型的上下文，检查草稿、排队与工作区恢复的不同后果。

要解释某一段代码时，先指定范围，检查预览，再发送。要回到磁盘上的旧版本，请直接看[带确认的文件恢复](#guarded-file-restore)。两种操作会影响不同的对象。

| 想发给模型的内容 | 入口 |
|---|---|
| 文件中选定的行 | [在输入框里附上行号](#attach-selected-file-lines-in-the-tui) |
| 某次命令的输出 | [选择终端片段](#attach-selected-terminal-output-in-the-tui) |
| 当前 Git 差异 | [选择文件或 hunk](#attach-a-git-file-or-hunk-in-the-tui) |
| 本次会话里工具实际写过的内容 | [查看已记录的变更](#review-captured-changes-and-execution-facts) |

## Attach selected file lines in the TUI

Type a file mention with an inclusive line range, for example
`Explain @engine/prompt_suggestion.go#1-20`, then press Tab to attach the
selected candidate. `#20` selects one line; `@file:path#20-80` also works.
The source must be a regular UTF-8 text file no larger than 5 MiB. Invalid or
out-of-bounds ranges report an error and never attach the whole file instead.

Keep the cursor on or immediately after the reference to see its selected
lines, byte size and a short preview. A clipped preview still submits the
complete selected range. In the standard editor, Backspace at the reference
end removes the attachment; Ctrl+Z restores it. The attachment retains the
content captured when it loaded, even if the file later changes. Remove and
reattach to capture a newer version. History recall restores only the visible
reference. See the [composer contract](../architecture/tui/contracts/composer.md#file-line-ranges).

## Attach selected terminal output in the TUI

With an ordinary prompt draft, drag over the relevant output in the chat and
press **Alt+A** to
attach that selection to the draft. Mouse tracking is enabled by default;
Shift+drag uses the terminal's own selection and does not create a YHC
selection. For longer output, press **Ctrl+O**, select text in the current
expanded transcript and press Alt+A to return with the snippet attached.
Help and `/keybindings` show the configured `selection:attachContext` binding.

The `[Output #N]` reference retains the selected text when the source later
changes. Move the cursor onto or immediately after it to preview the captured
bytes. Preview clipping affects display only. Backspace at the reference end
removes the attachment; Ctrl+Z restores it in the standard editor. Press Enter
separately when ready to send the draft.

A selection can contain up to 5 MiB; oversized or changed selections give a
reason and preserve the draft. Select again after resizing or changing the
expanded projection. History recall restores a visible reference and marks
its output body as not restored. See the
[composer contract](../architecture/tui/contracts/composer.md#selected-terminal-output).

## Attach a Git file or hunk in the TUI

Run **`/attach-diff`** from an empty leader draft, or press **d** outside the
search field in **Alt+C** to keep the current draft. Left/Right cycles **all**
(HEAD to worktree), **staged** (HEAD to index) and **unstaged** (index to
worktree). `/attach-diff staged` opens a specific source directly.

Up/Down selects a file; **Tab** switches between that file and its individual
hunks. **Enter** attaches the highlighted file patch or one hunk, including
its file headers, as `[Diff #N]`. **Esc** cancels without editing the draft.
The selector shows a short preview; the attachment keeps the complete captured
patch even if Git or the file changes later. Send the draft separately.

Capture is read-only and bounded to 5 MiB; binary, malformed and oversized
diffs cannot be attached. Untracked files use `@file` instead. Without a HEAD,
choose staged or unstaged explicitly. Selection is available in an idle,
editable leader draft and performs no model call. It does not stage, apply or
revert changes. The existing `/diff` remains a display command.

## Manage attached context in the TUI

Press **Alt+C** in an ordinary prompt draft to view all its attached context.
The list includes file ranges, whole files, terminal-output snippets, Skills,
MCP resources, large pasted text, images and Git diffs. Up/Down selects an item and shows
its captured preview and size. Long previews are clipped while the full
captured content remains attached; images show metadata. Loading items update
when their existing read finishes.

Press **/** to search names, paths and sources (case-insensitive). **Enter** or
**Esc** leaves the search field and keeps the query. **Tab** cycles attachment
types; **Shift+Tab** cycles backwards. Search and type filters combine, and
search does not inspect attachment bodies.

Outside the search field, press **s** to cycle draft order, highest token use
first, and lowest token use first. Ties retain draft order; loading or
unavailable estimates stay at the end. Sorting preserves the highlighted
attachment and marks, and changes only the list. Reopening resets to draft
order.

Press **Space** to mark individual attachments or **Ctrl+A** to toggle all
current matches, including offscreen rows. Changing the search or type clears
marks. **Delete** or **Backspace** removes the marked set; with no marks, it
removes the highlighted item. If any target is still loading, the whole batch
waits. Outside the search field, **Ctrl+Z** restores the entire batch with its
captured content in one step.

**Enter** outside search closes the list and positions the cursor at the
highlighted reference; **Esc** closes the list, and **Ctrl+C** closes even while
searching. Closing does not submit the draft. Search, type and marks reset on
reopening. Send the draft separately when ready. The entry and undo bindings
are configurable; Help and `/keybindings` show `chat:manageContext`.

Each row shows an approximate token count (`~123t`); selecting a text attachment
shows its share of the known model context window. The summary counts **all** attached
content, including items hidden by filters. Loading items show `pending`, and
the total is marked partial until their content is available. Removal and undo
refresh the estimate.

When attachment estimates reach **80%** of the known model window, the panel
shows a warning; at **100%** it shows an alert. Partial totals are identified,
and hidden attachments still count. These thresholds use unrounded estimates.
Remove large items to reduce the total; undo restores their estimate and any
warning. Compact views prioritize the warning and list controls.

Counts use the engine's rough text heuristic over complete captured content,
including file/output context metadata. Images carry a generic estimate marked
`*`; their actual provider cost may differ substantially. `Window` is model
capacity, and `Last input` is the latest provider-reported input use. These are
separate values, not remaining space or a forecast of the next request.

Shared
message overhead, ordinary draft text, history, instructions and tools are not
in the attachment total. A warning concerns attachment estimates alone, and
does not block sending or trigger compaction. No warning does not guarantee
that the full request fits. Unknown capacity/usage shows unavailable; child
views do not inherit the leader's numbers. Compact terminal views may omit summary
rows. Inspecting the panel performs no new file reads or provider calls.

The list manages the current draft. Switching Agent threads closes it before
showing the next draft, and recalled text references have no attachment body
to list. See the
[composer contract](../architecture/tui/contracts/composer.md#attached-context-manager).

## Steer a running task or queue the next turn

While the leader task is running, type a follow-up and press Enter. Select
**Steer now** to apply it at the next safe point, or **Next turn** to wait for
the active task to end. Tab or arrow keys switch the choice; Enter submits and
Esc keeps the draft. Running tools finish before steering takes effect. If the
task ends first, the input starts a fresh invocation.

Pending rows show the input ID, delivery mode and state. Open `/queue` for
recent delivery receipts: use Up/Down to select, `e` to restore a pending input
for editing, and `d` to withdraw it. Editing requires an empty composer and
completed attachment loading. Submit the edited draft again to choose its
new delivery mode. Once the engine claims an input, editing and withdrawal are
unavailable. A stale panel refreshes ownership before applying either action.

The panel distinguishes pending, claimed and transcript-confirmed delivered
input. Editing and withdrawal appear only after the engine acknowledges the
removal. Unknown or unavailable means delivery evidence is incomplete.
`/queue list`, `/queue edit <id|last>` and `/queue remove <id|last|all>` remain
available. Pending input and its chosen mode survive restart; recent completed
receipts are view-local. See the [runtime input contract](../architecture/tui/contracts/busy-queue.md).

## Review captured changes and execution facts

Use **`/changes`** to browse this session's captured Write/Edit operations by
turn. Up/Down selects a row; Enter collapses a turn or opens a file. In a file
preview, Tab moves between hunks, Space marks a hunk, and **a** adds the marked
hunks to the ordinary draft. With no marks, **a** adds the complete capture.
Esc returns to the list, then closes it. Submit the draft separately when ready.
Opening from the command palette preserves an existing draft and attachments. See [guarded file restore](#guarded-file-restore) for an explicitly authorized disk change.

The view uses recorded before/after text, including failed tools that changed
a file. It does not read a new Git diff. Unsupported, pending and uncaptured
operations show their limitations; Bash, child and external effects are outside
this capture. Each file is limited to 1 MiB of UTF-8 text. Adding captured
context preserves its original bytes and can be undone with Ctrl+Z.

Use **`/recap`** for a factual execution summary: last observed turn outcome,
retained tool counts, current tasks, accepted input and file coverage. Task
completion, cancellation and execution termination remain separate. A missing
verification receipt is shown explicitly. Completion and resume display a
compact version when facts are available. Inspection makes no model call.
See the [session contract](../architecture/tui/contracts/sessions.md#captured-changes-and-execution-facts).

## Ask a side question

Use `/btw <question>` to ask about the conversation and current tool progress
while the leader task continues. `/btw` without arguments opens a question
editor. The command palette supports the same form and preserves the current
draft. Asking makes one tool-free call to the current model and may incur
provider usage. Pending permissions, Plan approval, unfinished Goals, and
unavailable models explain why a question cannot run.

The answer uses the bounded snapshot captured when you ask; it does not track
later changes. Esc cancels or closes the answer. Enter on an answer explicitly
adds its question and answer to your normal message draft; sending that draft
is a separate action. Side questions are ephemeral and are not restored with
a session. Closing the panel or changing engine/thread discards their local
presentation. See the [side question contract](../architecture/tui/contracts/composer.md#side-questions).

## Request a next-step suggestion

In the TUI, leave the leader input empty and press `Ctrl+Space`. YHC shows
progress, then a suggested next prompt or a short explanation such as an early
conversation, disabled suggestions, or a timed-out request. Suggestions need
at least two assistant messages. `Tab` or Right Arrow copies a candidate into
the draft; press Enter separately to send it. Enter with an unaccepted ghost
only dismisses it. Typing, Escape, or Ctrl+C cancels the pending request or
dismisses its feedback.

The same shortcut still requests argument completion inside a supported slash
command. It follows the configurable `chat:argumentSuggest` binding shown in
Help and `/keybindings`. Desktop/Web uses the existing **Suggest next step**
button with the same result categories. These helper requests may incur
provider usage; they use the current model and do not run tools. See the
[composer contract](../architecture/tui/contracts/composer.md#next-prompt-ghost)
and [runtime service boundary](../architecture/platform/runtime-services.md#interactive-prompt-suggestions).

## Guarded file restore

In `/changes`, select a completed turn or captured file and press **r**. Review
the exact paths, current/target existence, permissions and diff. Tab cycles
files; arrows scroll. Enter confirms the preview, then a separate allow-once
permission decides whether the engine may apply it. Esc discards the preview.
No model call is made, and conversation messages and your draft stay intact.

This is available for complete new Write/Edit captures on macOS and Linux.
Legacy history, Bash/hooks/MCP/child effects, unsupported content, active work,
queued input and conflicting external changes explain why a restore cannot be
prepared. Stop active work and withdraw queued input before trying again.

If interrupted, open `/changes` and press **t** to preview retry or **b** to
preview rollback to the pre-restore states. Every attempt asks again; restart
does not apply files automatically. Unknown bytes are preserved. After a file
changes, the next model turn must Read it again before Write/Edit. See the
[restore contract](../architecture/tui/contracts/sessions.md#guarded-file-restore)
for capture limits and recovery boundaries.
