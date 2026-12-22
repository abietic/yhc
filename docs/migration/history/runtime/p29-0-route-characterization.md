# P29.0 路由隔离的基线测试

**Status:** historical
**Completed:** 2026-07-30

> **Ownership:** 先用并发与竞态测试固定不同路由间的隔离行为。该阶段只增加测试，没有改变实际路由。

[交付档案](../README.md) · [同项验证](../../verification/p29-0-route-characterization.md) · [当前文档 · 模型路由](../../../architecture/platform/model-providers.md)

[交付结果](#交付结果) · [核验依据](#核验依据) · [兼容性与回退](#兼容性与回退)

## 交付结果

P29.0 completed a test-only `combine` slice inside the accepted P29 program.
It preserved current config merging, provider resolution, provider-specific
adapters, lazy provider routing, diagnostics, and CLI/ACP composition while
adding executable prerequisites for route-isolated portfolio work.

The slice adds no production configuration field, named account/profile,
credential destination, client cache key, provider request, diagnostic field,
entrypoint behavior, session record, role routing, or failover policy.

## 核验依据

The characterization fixtures:

- pin user-then-project merging and the legacy flag/environment/config/store
  resolution order;
- reproduce the current provider-only cache collision with fake clients;
- define a private `_test.go` target identity and cache, including all equality,
  isolation, unused-route, and concurrent single-construction cases;
- construct all six current provider branches without network calls;
- scan current errors, diagnostic JSON, and target-only serialization for one
  unique credential sentinel; and
- use AST composition gates to retain CLI TUI/plain/headless/headless-goal and
  ACP create/restore ownership through one provider runtime.

The full fixture-to-contract map and exact reproduction commands are in
[`p29-0-route-characterization.md`](../../verification/p29-0-route-characterization.md).

## 验证方法

The focused `TestP290` matrix and provider race target passed. Repository
format, lint, test, and cross-platform build gates passed; the full test gate
completed 6,197 tests with one documented opt-in physical-terminal diagnostic
skip. Documentation, migration-manifest, source-scan, and diff gates are part
of the same closeout.

## 兼容性与回退

Current runtime and durable data are unchanged. Rollback deletes the four
`_test.go` fixtures plus this verification/history record and restores the
previous queue text; no data or configuration migration is required.

P29.1 remains queued after this closeout. It requires a separate root-PLAN
promotion and must map these fixtures to production compiler, route-identity,
secret-redaction, adapter, and entrypoint acceptance tests. G31 remains open.
