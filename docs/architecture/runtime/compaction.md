# 上下文压缩与重复尝试

**Status:** current
**Last verified:** 2026-12-10

> **Ownership:** ProjectGraph 决定准备与校验顺序，`engine/compact` 负责实际变换。

一次请求过长时，先看压缩前后送给模型的消息是否真的发生变化。一次有效的压缩会切换后续请求的上下文，同时保留先前的历史。空摘要或没有进展的变换不能成为无限重试的理由。

## 压缩由谁发起

The host selects preparation and compaction independently through `core.context` and `core.compaction`. See the [configuration examples and execution diagram](composition.md).

Compaction is a set of bounded message transformations used before a model call
and during overflow recovery. `engine/compact` supplies the transformations;
the default preparation policy orders local transforms. The canonical round lifecycle records boundaries, invokes
hooks, and installs the resulting message state. `QueryEngine` then appends one
durable lifecycle record for each completed automatic or manual compaction.

Media recovery reuses the same transcript lifecycle kind for one
historical-media active-context projection, but not the ordinary compaction
pipeline or its retry counters.

## 发请求前依次做什么

1. Keep messages after the latest compact boundary.
2. Apply the general tool-result budget.
3. Resolve the preparation-time runtime model. Run snip only with at least 40
   messages and at that model's auto-compact threshold; emit a boundary when
   the transformation is material.
4. Run microcompaction: keep the existing idle-time clearing policy, then trim
   consumed history only at the preparation-time model's auto-compact threshold.
5. Apply staged context collapses at 80% of that model's auto-compact threshold.
   Count only the tokens saved after replacing each consumed tool group with
   its summary. Stop when the projected history is below the threshold or
   no more groups can reduce it. Preserve the latest unconsumed round.
   Reuse staged indexes only against the original immutable messages with
   later turns appended. Preparing a projected history starts fresh. Direct
   commit and overflow recovery leave messages untouched on an index mismatch.
6. Run pre-compact hooks and optional auto-compaction.
7. On auto-compaction, run post-compact hooks, build post-compact messages,
   clean up, and re-inject file/plan context.
8. Enforce the hard blocking limit, with one reactive-compaction attempt before
   surfacing a prompt-too-long terminal.

The execution-time content-replacement budget runs again immediately before the
model call because it is stateful and records newly persisted replacements.

## 怎样选择新工具结果的预览顺序？

```sh
yhc plugins select context yhc.preview-oldest-first
yhc plugins validate --output-format json
# 切回默认策略
yhc plugins select context yhc.context
```

例如，上下文准备完成后，一组连续且符合预算条件的新结果依次为 12,000 字节和八份 24,000 字节，总计 204,000 字节。超过宿主的 200,000 字节预算时，默认策略先缩短第一份 24,000 字节的结果。`yhc.preview-oldest-first` 先缩短 12,000 字节的结果。两种选择都只需生成一个预览。[候选分组与默认排序](../../../engine/tool_result_budget.go)

已链接的 Go 模块也可按工具名排序。例如，让诊断工具的结果尽量保留全文，可以实现可选的 `ToolResultPreviewPolicy`，再将该实例交给 `plugins.NewContextModule`。

```go
type diagnosticsContext struct{ compact.StandardContext }

func (diagnosticsContext) ToolResultPreviewPriority(c compact.ToolResultPreviewCandidate) int {
    if c.ToolName == "Diagnostics" {
        return 0
    }
    return c.SizeBytes
}
```

分数高的先生成预览，同分沿用消息顺序。已有模块可继续只实现 `Budget` 和 `Prepare`。宿主过滤豁免工具，冻结已见结果，保存新决定。已有预览直接按调用 ID 回放，即使该工具现在豁免预算。记录器拒绝写入时，当前回合以持久化错误结束，模型不会收到未保存的预览。修复写入后可重试。如果后端无法确认是否已经写入，下一次尝试先读回该会话，复用已存在的预览，只补写缺失的决定。媒体恢复提供的重试请求继续使用它自己的消息快照。[可选接口](../../../engine/compact/policy.go) · [模型调用入口](../../../engine/model_round.go)

## 必须保持的行为与边界情况

- The original input slice must not be mutated in place. A recovery stage counts
  as progress only when it returns a non-empty material transformation.
- Compact boundaries are semantic history markers; consumers and transcripts
  must observe them in the same order as the replacement messages.
- A completed compaction appends exactly one durable `compact-boundary`
  containing the complete active messages, replacements, and file-state
  projection. Earlier JSONL records remain audit history.
- A P30.3 historical-media projection appends and fsyncs one
  `compact-boundary` before active-state mutation, recovery events, or retry.
  Its bounded system marker distinguishes media recovery; it does not rewrite
  earlier ref-backed prompt records or make an attempt-local derivative
  durable.
- Tool-call/tool-result pairs must remain valid across truncation and grouping.
- User image, audio, video, and file blocks are replaced with bounded modality
  placeholders before summary-model calls; the original messages remain
  unchanged. Tool-result replacement and token transforms are likewise bounded,
  and repeated failure must terminate rather than loop indefinitely.
- Pre-compact cancellation skips that auto-compaction attempt. It does not
  silently disable hard-limit enforcement.
- The summary model is optional. Without a usable summary path, cheap
  transformations and terminal recovery still apply.
- Deterministic automatic compaction, reactive prompt-too-long recovery, and
  stateless overflow drain retain every real user request in the active history
  with its original role, text, and order. They also retain the recent tail,
  expanding it to include owners of retained tool results. Even when hook
  attachments fill the tail, the latest tool round stays intact until a later
  assistant response consumes it. Historical metadata
  is not pinned as a request, and retired history is not reloaded. Provider
  compatibility normalization may still combine adjacent user messages while
  retaining their text in order. Model-backed summaries keep their existing
  policy.
- These deterministic transformations decline when the result would not reduce
  estimated tokens. Large user requests therefore establish an irreducible
  context floor; hard-limit enforcement can terminate instead of dropping
  requirements to report recovery.
- Microcompaction does not normalize whitespace in message content or reasoning:
  indentation and spaces inside literals carry meaning. Explicit policies for
  long tool results, thinking blocks, and media remain bounded transformations.
- Standard microcompaction uses the same model context capacity and configured
  threshold overrides as auto-compaction. Below that threshold, it preserves
  old tool output and reasoning rather than rewriting cached prefixes every
  round. Under pressure, its savings target is the excess over that threshold;
  the latest unconsumed tool round and signed reasoning remain protected.
  Staged collapse counts that round toward pressure but only replaces
  consumed groups. Tool names and counts cannot stand in for a result the
  model has not seen yet. The separate per-result budget, idle-time clearing,
  and overflow recovery still apply; preserving a prefix does not disable
  those bounds.
- Preparation resolves the runtime model, including existing Plan selection,
  before measuring pressure. A matching committed binding supplies its context
  capacity; another selected profile uses the side-effect-free inventory.
  Profile names are not treated as API model names. Snip, microcompaction,
  collapse, auto-compaction, and blocking checks share that detached capacity,
  with existing user overrides allowed to narrow it. Without authoritative
  metadata, known routes use their actual API model's capability lookup and
  unknown routes retain the conservative fallback. A profile's display name
  cannot supply API capabilities.
- Dispatch and compaction guards retain the original
  selector and re-evaluate the existing routing policy after transformations;
  pressure calculation does not create a client or pin a route.
- An API-name compatibility alias can reuse a valid committed binding only
  after selected inventory profiles take precedence. If strict lookup fails,
  a changed or unavailable namespace cannot establish that the alias has no
  same-name profile. Resume admission and clearing a context-only block also
  apply the user's narrowing override to authoritative route limits.
- Snip's message-count minimum alone cannot trigger history rewriting. Snip,
  microcompaction, and collapse all receive the preparation-time model and
  honor the existing context-window and threshold overrides. Unknown models
  retain the conservative capacity fallback. Explicit `Snip` and overflow
  drain remain available independently of the proactive pressure gate.

## 示例

If the prepared history crosses the auto-compact threshold, the round lifecycle
emits compact-boundary messages and continues from `BuildPostCompactMessages`
plus reinjected project context. After the round result returns, `QueryEngine`
appends one fsynced transcript `compact-boundary`. Restart therefore selects the
same compacted active context without deleting the older audit records.

For media-size recovery, restart likewise selects the committed projected
active context. It does not rehydrate omitted historical images from older
physical prompt records or repeat the boundary.

## 源码入口

- [Canonical round message preparation](../../../engine/round_lifecycle.go)
- [Durable automatic-compaction boundary](../../../engine/engine.go)
- [Manual-compaction command commit](../../../engine/command_executor.go)
- [`GetMessagesAfterCompactBoundary`](../../../engine/compact/boundary.go)
- [`ApplyToolResultBudget`](../../../engine/compact/budget.go)
- [`SnipCompactIfNeededForContextWindow`](../../../engine/compact/snip.go)
- [`MicrocompactForContextWindow`](../../../engine/compact/micro.go)
- [`ApplyCollapsesForContextWindow`](../../../engine/compact/collapse.go) owns
  the capacity-aware production collapse projection. The model-name helper
  entrypoints retain their existing fallback behavior.
- [`SanitizeMediaForCompaction`](../../../engine/compact/strip.go)
- [`AutoCompact`](../../../engine/compact/auto.go)
- [`splitDeterministicContext`](../../../engine/compact/requirements.go) owns
  request retention and complete recent tool groups.
- [Deterministic compaction restart test](../../../engine/query_compact_requirements_test.go)
  checks durable request retention through the next provider call.
- [`BuildPostCompactMessages`](../../../engine/compact/auto.go)
- [`ApplyPostCompact`](../../../engine/compact/post_compact.go)

## 相关记录

Recovery ordering is in [`recovery.md`](recovery.md). Reference and gap
tracking remain canonical in [`../reference/`](../../migration/reference) and
[`migration/REMAINING.md`](../../migration/REMAINING.md).
