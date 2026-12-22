# P47.3 切换到正确的子线程

**Status:** historical
**Closed gaps:** G40
**Completed:** 2026-08-07
**Adoption:** `combine`

> **Ownership:** 同一 `ThreadID` 可能先后对应不同代的子 Agent。切换入口、引擎校验与界面激活必须认准同一代实例。

[终端档案](README.md) · [当前文档 · 终端界面](../../../architecture/tui/README.md) · [实施记录](../../../superpowers/plans/2026-08-07-p47-3-exact-thread-navigation.md)

[交付结果](#交付结果) · [兼容性](#兼容性) · [回退条件与步骤](#回退条件与步骤)

## 交付结果

P47.3 keeps `QueryEngine` as the runtime authority and `App` as the view-state
authority. The engine now resolves one
`TaskExplorerNavigationTarget{SessionID, ThreadID, AgentID, Generation, Mode}`
from the exact execution generation and exactly one current runtime-thread
catalog entry. Switch declaration and `ApplyTaskExplorerAction` call the same
resolver, so a switch result cannot be reconstructed from a standalone thread
string or a different generation.

Only one readable current `live_attach` target acquires switch. Missing,
duplicate, mismatched, superseded, replay-only, evicted, predispatch, or
revision-raced facts return typed unavailable or stale outcomes before model,
tool, Agent, permission, transcript, or Git dispatch.

Ctrl+T copies the complete typed result and revalidates it before view
activation. The exact correlation remains attached to the bounded transcript
pager: initial, older, and forced-refresh requests validate before dispatch and
their results validate again before projection. A reused ThreadID therefore
cannot apply a superseded generation's delayed or paged transcript, nor can an
ID-only catalog lookup prewrite the exact view's mode or label.

## 兼容性

The result's legacy SessionID and ThreadID fields remain populated for additive
Go source compatibility. No stored schema, WorkBoard record, replay event,
wire protocol, permission rule, provider route, or transcript format changed.
The Agent picker, Ctrl+B, `/team`, replay and evicted inspection, and generic
`activateThreadByID` callers retain their existing ID-oriented resolution and
bounded pager behavior. P47.4-P47.7 still own mixed rows, filter/focus, and
snapshot/lazy detail depth.

## 验证与评审

Engine table oracles cover the exact current generation, same-thread
supersession, missing and duplicate catalog facts, Session/Agent/transcript/mode
mismatch, replay-only, evicted, predispatch, and runtime/catalog revision
races. An engine-wired runner oracle proves successful declaration, public
resolution, typed application, and unchanged runner generation/status/pending
facts.

TUI oracles cover malformed result rejection, activation-before-mutation,
exact single-page dispatch, same-thread generation rebound, delayed initial
page rejection, PgUp rejection before a second request, and refresh failure
without mode or label prewrite. Focused normal/race suites and the complete
engine and TUI package tests passed before repository closeout.

Independent review found and drove closure of three related async boundaries:
delayed initial-page application, later paging correlation, and ID-only refresh
metadata prewrite. The final follow-up reported no remaining finding. The
repository formatting, lint, test, build, documentation, queue, migration
manifest, and diff gates passed on the final caller worktree. This slice changes
no terminal geometry or protocol lifecycle, so it claims no new PTY,
physical-terminal, or live-provider evidence; remote CI remains a separate PR
gate.

## 回退条件与步骤

A squash revert removes the additive resolver/target and the Ctrl+T-only exact
activation path without data migration. Generic thread navigation remains
available, but rollback reopens G40 because switch availability and activation
would again be separated by an ID-only boundary.
