# P29.0 路由隔离的行为基线

**Status:** verification
**Last verified:** 2026-07-30

> **Ownership:** 用测试配置核对用户级和项目级配置的合并顺序，并检查不同路由间的隔离。该阶段保留原有生产行为。

[验证索引](README.md) · [同项交付结果](../history/runtime/p29-0-route-characterization.md) · [当前文档 · 模型路由](../../architecture/platform/model-providers.md)

[结果](#结果) · [Current Limitation Versus Target Fixture](#current-limitation-versus-target-fixture) · [复现步骤](#复现步骤)

## 结果

P29.0 changes no production behavior. Its fixtures prove:

- user settings are merged before project settings, with project routing
  scalars and alias keys overriding lower-precedence values;
- current provider resolution retains explicit, generic `PROV_*`,
  provider-specific environment, configured, and credential-store behavior;
- the current route registry caches one client per provider, so a
  same-provider model selection reuses the first endpoint and credential;
- a test-only complete identity can distinguish provider, canonical endpoint,
  auth kind/reference, and adapter digest while excluding profile ID,
  provider-local model, resolved secret, and secret hash;
- distinct endpoint and auth reference routes isolate, same-route different
  models share, unused routes stay uninitialized, and concurrent access
  constructs once in the target-only cache;
- all six current `newAgenticModel` branches construct deterministic clients
  without a provider request;
- one credential sentinel is absent from resolution/initialization errors,
  diagnostic JSON, and serialized test-only target identities; and
- CLI TUI/plain/headless/headless-goal plus ACP create/restore composition
  continue through their existing single provider-runtime boundaries.

## Current Limitation Versus Target Fixture

| Evidence | Meaning |
|---|---|
| `TestP290CurrentProviderCacheCannotIsolateSameProviderRoutes` | Reproduces current behavior: `routeRegistry.models` is keyed only by provider and same-provider selection inherits the main endpoint and credential. |
| `TestP290TargetRouteIdentityEqualityAndIsolation` | Describes accepted equality and lazy-isolation behavior only in `_test.go`; it is not a production compiler or cache. |
| `TestP290TargetRouteCacheConstructsOnceConcurrently` | Proves the test-only target cache admits one construction under concurrent access. |

## Fixture Map

| Contract | Fixture |
|---|---|
| Effective user/project merge | [`TestP290EffectiveConfigMergeRetainsLegacyLayerOrder`](../../../engine/config/p29_0_characterization_test.go), [`TestP290LoadEffectiveConfigMergesUserThenProject`](../../../engine/config/p29_0_characterization_test.go) |
| Legacy provider resolution | [`TestP290LegacyCredentialPrecedence`](../../../engine/provider/p29_0_characterization_test.go), [`TestP290LegacyProviderModelAndEndpointPrecedence`](../../../engine/provider/p29_0_characterization_test.go) |
| Current provider-only collision | [`TestP290CurrentProviderCacheCannotIsolateSameProviderRoutes`](../../../engine/provider/p29_0_characterization_test.go) |
| Target identity, isolation, unused route, and serialization | [`TestP290TargetRouteIdentityEqualityAndIsolation`](../../../engine/provider/p29_0_characterization_test.go) |
| Target concurrent single construction | [`TestP290TargetRouteCacheConstructsOnceConcurrently`](../../../engine/provider/p29_0_characterization_test.go) |
| Six constructors plus resolution/initialization error redaction | [`TestP290CurrentErrorsAndSixProviderConstructorsDoNotExposeSecret`](../../../engine/provider/p29_0_characterization_test.go) |
| CLI composition and diagnostic redaction | [`TestP290CLIRuntimeCompositionRootsStayUnified`](../../../cmd/yhc/cmd/p29_0_composition_test.go), [`TestP290DiagnosticProjectionDoesNotExposeSecret`](../../../cmd/yhc/cmd/p29_0_composition_test.go) |
| ACP composition | [`TestP290ACPCompositionRootsStayUnified`](../../../server/acp/p29_0_composition_test.go) |

## 复现步骤

```bash
go test ./engine/config ./engine/provider ./cmd/eino-agent/cmd ./server/acp \
  -run '^TestP290' -count=1
go test -race ./engine/provider -run '^TestP290' -count=1
```

The repository closeout also runs:

```bash
make fmt
make lint
make lint-new
make test
make build
make docs-check
go run ./scripts/migration_manifest.go check
git diff --check
```

## Evidence Limit

Passing P29.0 establishes executable prerequisites for a later P29.1
promotion. It does not provide named accounts or profiles, a production
`RouteIdentity`, credential migration, portfolio diagnostics, durable profile
binding, role selection, manual switching, or failover. G31 remains open.
