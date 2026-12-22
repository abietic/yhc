# P50.3 将审计写入移出权限决策路径

**Status:** historical
**Closed gaps:** G50
**Completed:** 2026-08-08
**Adoption:** `project-native`

> **Ownership:** 通过有界队列和单写入者提交评审审计。慢存储、失败或异常由审计路径单独处理，权限分类与结算保持独立。

[交付档案](../README.md) · [同项验证](../../verification/p50-3-review-audit-dispatcher.md) · [当前文档 · 授权策略](../../../architecture/capabilities/permissions.md) · [实施记录](../../../superpowers/plans/2026-08-07-p50-3-review-audit-dispatcher.md)

## 交付结果

Reviewer-audit storage no longer executes on permission or reviewer producer
goroutines. Each configured QueryEngine owns one bounded single-writer queue;
producers attempt admission without waiting, and sink latency, error, panic, or
queue pressure cannot alter permission classification, prompt settlement,
reviewer events, grants, or tool dispatch.

Engine close stops reviewer producers before closing audit admission and waits
at most 250ms for the dispatcher. A sink that ignores cancellation may retain
the one writer goroutine blocked inside external code, but it cannot hold
QueryEngine close. Queue drops, sink failures, flush expiry, and
enqueue-after-close attempts have typed saturated in-memory counters. The
writer durably coalesces unreported deltas only when the sink can accept them;
reports mark retained diagnostics partial without inventing missing records.

## 兼容性与回退

Permission outcomes and event order are unchanged. Audit writes may now trail
the permission outcome, and process termination or bounded shutdown can lose
accepted-but-not-retained evidence. This is explicit measurement degradation,
not authorization degradation. The local store keeps its existing locking,
rotation, strict schema, retention, and deletion ownership.

A squash revert removes the dispatcher lifecycle and typed diagnostics as one
atomic rollback. No permission state, grant, rule, Session, transcript, or
remote schema migration is required. Restoring direct sink calls also restores
the synchronous-latency defect, so it is not a safe partial rollback.

## 核验依据

Deterministic blocked-sink, full/closed queue, sink error/panic, diagnostic
retry, concurrent producer/close, cooperative cancellation, exactly-once
accepted delivery, structured prompt, permission cancellation, and bounded
engine-close fixtures cover the accepted contract. Strict schema, saturated
aggregation, partial-report, and provider-free CLI fixtures cover evidence
loss without raw payloads or reconstructed denominators.

Focused, race, repository, documentation, queue, manifest, and diff gates are
recorded in the
[verification record](../../verification/p50-3-review-audit-dispatcher.md).
Remote CI remains a separate merge gate.
