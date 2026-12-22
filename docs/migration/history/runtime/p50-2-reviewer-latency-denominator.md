# P50.2 只统计真正发生的评审耗时

**Status:** historical
**Closed gaps:** G49
**Completed:** 2026-08-08
**Adoption:** `project-native`

> **Ownership:** 延迟样本只计入实际尝试评审并留下终态结果的事件。跳过评审的请求会稀释延迟分布。

[交付档案](../README.md) · [同项验证](../../verification/p50-2-reviewer-latency-denominator.md) · [当前文档 · 授权策略](../../../architecture/capabilities/permissions.md) · [实施记录](../../../superpowers/plans/2026-08-07-p50-2-reviewer-latency-denominator.md)

## 交付结果

Reviewer p50, p95, and sample count now describe retained events for which a
reviewer attempt and terminal result both exist. Terminal-only setup or
projection failures remain visible as outcomes and lifecycle diagnostics, but
no longer masquerade as reviewer duration. A retained window without any pair
reports latency as unavailable and omits percentile JSON fields.

Eligible, attempt, terminal, comparison, and corpus counts remain independent.
Completed and unavailable attempt-terminal results both contribute latency
because both represent an actual reviewer attempt. Nearest-rank percentile
math, field names, storage, retention, and provider-free reporting remain
unchanged.

## 兼容性与回退

This is a measurement-semantics correction only. It does not change permission
classification, reviewer authority, prompt behavior, exact grants, policy
persistence, tool dispatch, or entrypoint ownership. Reports over historical
terminal-only records may expose fewer latency samples and different
percentiles; their outcome counts remain intact.

A squash revert of the sample-admission guard and focused tests restores the
old denominator. No durable audit schema or record migration is required.

## 核验依据

Test-first fixtures reproduce the old four-terminal/three-attempt mismatch and
the terminal-only false sample. A retained matrix covers completed, timeout,
reviewer-unavailable, invalid-result, terminal-only, attempt-only,
eligible-only, zero-pair JSON omission, and unsorted percentile input. The CLI
path proves two terminal outcomes produce one latency sample through the real
local store.

Focused, race, repository, documentation, queue, manifest, and diff gates are
recorded in the
[verification record](../../verification/p50-2-reviewer-latency-denominator.md).
Remote CI remains a separate merge gate.
