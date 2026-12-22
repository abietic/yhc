# 模型请求中的上下文顺序

**Status:** current
**Last verified:** 2026-08-07

> **Ownership:** `QueryEngine` 收集来源，ProjectGraph 在每轮请求前按顺序组装内容。

定位一段文本为何出现在请求中，先追踪谁收集了它，再检查发送前的顺序。以项目指令为例，读取到文件后还会经过上下文准备。只看磁盘内容，无法确定模型最终收到什么。

## 模型请求的装配顺序

The context package builds user/system metadata, discovers instruction files,
and provides prompt and attachment helpers. Exported prompt builders are not all
production composition roots. The authoritative model-facing order is the
sequence currently called by `QueryEngine.submitMessage` and
`runCanonicalRoundPreparation`.

## QueryEngine 从哪里收集内容

For a submitted turn, QueryEngine:

1. Runs user-prompt hooks, then appends the user message and hook attachments.
2. Builds user context (date, platform, CWD) and system context (current git
   snapshot).
3. Builds the base system text from custom plus append prompts.
4. Appends the enabled unified memory prompt.
5. Appends discovered CLAUDE.md content.
6. Captures the current model-visible tools in `ToolUseOptions` and passes all
   sources to `Query`.

This is the current code order. The broader `AssembleFullSystemPrompt` helper is
an available API but is not the authoritative QueryEngine assembly path.

## ProjectGraph 在调用模型前如何排序

1. Append drained async-hook messages to history.
2. Select history after the compact boundary.
3. Apply tool-result budget, snip, microcompact, and collapse transforms.
4. Append system context to the system message.
5. Run optional auto/reactive compaction and reinjection.
6. Apply stateful content-replacement budgeting.
7. Prepend user context as a meta user message.
8. Normalize messages for the provider API.
9. Call the model with the stable tool projection.

After a tool round, queue messages, generated attachments, memory-prefetch, and
skill-prefetch results are appended to tool results and therefore enter the
next iteration in that order.

## 必须保持的行为与边界情况

- Context helpers return copies or new slices; callers must not mutate shared
  history while a model request is in flight.
- Model and compaction requests group results for each assistant tool batch
  before its tool-owned attachments. Attachments keep their relative order,
  and submitted or queued user input ends the group.
- `PrependUserContext` skips injection when `NODE_ENV=test`.
- Missing instruction files are non-errors; malformed or inaccessible files are
  handled by their discovery/load contract.
- System and user context have different API roles. Moving both into one string
  changes provider-visible message order and caching.
- The `engine/attachments.Processor` seam is called by canonical after-tool
  reconciliation, but its
  current `GetAttachments` implementation returns no attachments. Generated
  tool attachments and hook attachments use other active paths; do not infer a
  populated processor pipeline from the package's presence.

## 源码入口

- [QueryEngine context collection](../../../engine/engine.go)
- [`BuildUserContext`](../../../engine/context/context.go)
- [`BuildSystemContext`](../../../engine/context/context.go)
- [`ComposeBaseSystemPrompt`](../../../engine/context/context.go)
- [`AppendSystemContext`](../../../engine/context/context.go)
- [`PrependUserContext`](../../../engine/context/context.go)
- [`LoadClaudeMdContent`](../../../engine/context/claudemd.go)
- [`attachments.Processor.GetAttachments`](../../../engine/attachments/attachments.go)
- [Canonical round preparation](../../../engine/round_lifecycle.go)
- [Queue/attachment/prefetch order](../../../engine/round_lifecycle.go)

## 相关记录

Compaction details are in [`compaction.md`](compaction.md), tool visibility in
[`tool-registry.md`](../capabilities/tool-registry.md), and open gaps in
[`REMAINING.md`](../../migration/REMAINING.md).
