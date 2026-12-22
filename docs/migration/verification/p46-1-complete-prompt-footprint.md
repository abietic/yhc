# P46.1 完整请求的上下文占用

**Status:** verification
**Last verified:** 2026-08-06

> **Ownership:** 固定上下文阈值，比较仅消息能放下和加入系统提示、工具定义后超限的情形，观察是否在构建路由前跳过候选。

[验证索引](README.md) · [同项交付结果](../history/runtime/p46-1-complete-prompt-footprint.md) · [当前文档 · 模型路由](../../architecture/platform/model-providers.md) · [实施记录](../../superpowers/plans/2026-08-06-p46-1-complete-prompt-footprint.md)

[行为约定](#行为约定) · [执行命令](#执行命令)

## 行为约定

The production canonical model round supplies normalized messages after
user-context prepend, the cloned system prompt, and the cloned complete tool
list to one provider-neutral estimator before `ResolveFailoverChain`.
System-heavy and tool-heavy requests therefore skip an insufficient known
context window with `context_window` while preserving candidate order and all
P29.4 budgets.

The estimate is an input-fit heuristic. It is not a provider billing token
count and does not reserve output tokens.

## Deterministic Fixture

`TestP461CompletePromptFootprintSkipsSmallerContextCandidates` drives the
production query collector through `runCanonicalModelRound`. Its two cases
keep the user message below a literal 64-token alternate limit, then exceed
that limit independently with:

1. the system prompt; and
2. a tool definition whose serializable `ToolInfo.Extra` carries the dominant
   footprint.

The fixture observes the `RoleResolutionInput` delivered at the resolver seam.
It requires the smaller alternate to emit `candidate_skipped/context_window`,
never start, never enter `PrepareModel`, and never reach the provider call. A
4096-token alternate then starts as attempt/switch 1 and completes. Provider
call count remains unchanged across the skipped candidate.

## 执行命令

```bash
go test ./engine/ -run '^TestP461CompletePromptFootprintSkipsSmallerContextCandidates$' -count=1
go test ./engine/ -run '^(TestP461CompletePromptFootprintSkipsSmallerContextCandidates|TestP294)' -count=1
go test ./engine/provider/ -run '^(TestResolveFailoverChainIsDetachedOrderedAndAdmissionAware|TestP294FailoverCandidateAdmissionCodesAreStableAndNoCall)$' -count=1
go test -race ./engine/ -run '^(TestP461CompletePromptFootprintSkipsSmallerContextCandidates|TestP294)' -count=1
go test ./engine/ -count=1
make fmt
make lint
make test
make build
make docs-check
go run ./scripts/migration_manifest.go check
git diff --check
```

All commands pass on the closeout tree.

## 证据能说明什么

The fixture uses literal provider-neutral context thresholds and an in-process
resolver/call seam. It proves request-fact construction, skip accounting,
ordering, and absence of route/provider calls; it does not claim exact remote
tokenization, billing parity, live-provider behavior, physical-terminal
behavior, or remote-CI availability.
