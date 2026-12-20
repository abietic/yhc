# 如何评估和验收一次演进

**Status:** current

**Last verified:** 2026-12-20

> **Ownership:** 定义参考文件的分类、实现状态和各入口必须提供的证据。

先写一条能在 YHC 上复现的用户场景。例如“恢复会话后，上一轮工具返回的字符串是否逐字保留”。沿[会话实现](../architecture/state/sessions.md)确认生产入口和存储路径，再看测试如何区分原始结果与摘要。

```sh
go test ./scripts/e2e -count=1 -run '^TestSessionResumePreservesExactToolResult$' -v
```

这个用例覆盖特定的 CLI 恢复路径。若提议也覆盖 ACP，需要额外观察协议回放。比较外部实现前先读[项目方向](../../PROJECT_DIRECTION.md)，区分采纳决定、文件范围和行为验证。

## Scope classifications

Every Claude Code Ripe file tracked by `manifest.yaml` must eventually receive
exactly one ledger classification. This is reference-accounting scope, not the
complete product roadmap:

| Classification | Meaning |
|---|---|
| `required` | An explicitly accepted observable behavior should remain compatible with the reference |
| `adapted` | Preserve the accepted user outcome through a provider-neutral, Go/Eino-native, combined, or project-owned design |
| `excluded` | Deliberately omitted because it is vendor-internal, unreachable, deprecated, unsupported-platform-only, or not useful to this product |
| `pending_review` | Not yet classified; this is unfinished inventory work |

Typical `adapted` areas include Anthropic request/cache fields, model aliases,
usage events, authentication adapters, and React/Ink UI implementation.

Typical `excluded` areas include billing, referrals, GrowthBook experiments,
Anthropic employee-only tools, Claude.ai account services unrelated to model
calls, and verified disabled stubs.

An exclusion requires a reason and source reference in `manifest.yaml`. Do not
classify a difficult feature as excluded merely to improve the percentage. A
project-native feature normally lives in architecture and planning documents;
it does not need a synthetic Claude manifest entry.

## Implementation statuses

Scope and implementation status are separate axes.

| Status | Required evidence |
|---|---|
| `not_started` | No meaningful target implementation |
| `minimal` | Types, stubs, or a narrow happy path exist |
| `partial` | Meaningful behavior exists, but branches, entrypoints, recovery, persistence, or tests remain |
| `implemented_unverified` | Intended behavior appears complete in Go, but required scenario or compatibility verification is missing |
| `done` | Accepted behavior, entrypoint wiring, focused tests, and all required compatibility or project-native scenarios exist |
| `blocked` | A concrete external dependency prevents progress and is documented |

The following are not sufficient for `done`:

- a similarly named Go file or function;
- equal or greater line count;
- a registered command or tool name;
- compilation and ordinary unit tests alone;
- a historical implementation-plan checkbox.

## Evidence requirements

Each status claim should identify current implementation evidence first. A
reference-derived proposal or report should additionally identify its reference
evidence and adoption decision. Manifest entries keep the existing
`required`/`adapted`/`excluded` ledger classification rather than inventing a
second product-roadmap schema:

1. user-visible problem or accepted outcome;
2. Go implementation file(s), production callers, and relevant symbols;
3. focused Go tests and negative paths;
4. applicable entrypoints: TUI, headless CLI, ACP, MCP, or library API;
5. relevant reference source and tests, when a comparison is part of the claim;
6. adoption decision and known compatibility consequences.

Prefer stable symbols to line numbers. For the example above, link the
[session restore path](../../engine/session_restore.go), the caller and the
test by name. Record the provider and process boundary used in the run.

## Required workflow for an evolution slice

1. Select the `Ready` slice from `PLAN.md`; use `queue.yaml` to distinguish
   hard dependencies, promotion gates, and risk priority.
2. Read current Go production wiring, helpers, tests, and supported entrypoints.
3. Compare only references that provide evidence for the unresolved decision.
4. Choose `preserve`, `adapt`, `combine`, `project-native`, `reject`, or
   `defer`; add or update manifest mapping only when Claude reference inventory
   changed.
5. Record observable contracts, event ordering, error paths, persistence,
   cancellation, compatibility, and rollback behavior.
6. Implement the smallest coherent Go slice. Use Eino/ADK as infrastructure,
   not as a replacement for product policy.
7. Wire every applicable entrypoint. A TUI-only or engine-only implementation is
   partial when other supported entrypoints require it.
8. Add focused tests plus compatibility scenarios when the decision preserves,
   adapts, or combines reference behavior.
9. Use the [verification workflow](../contributing/verification.md) to select
   focused checks and verify the clean commit.
10. Update `manifest.yaml`, `STATUS.md`, and the owning architecture document
   only when their evidence changed.
11. Commit implementation, tests, and status changes in minimal-purpose units.

After reference files are added, removed, or renamed, synchronize the ledger:

```bash
go run ./scripts/migration_manifest.go sync
go run ./scripts/migration_manifest.go check
```

The sync command preserves reviewed fields. New files are deliberately added as
`pending_review`/`not_started`; this is not a claim that they belong in scope.

## Provider adaptation rules

- Core runtime code must consume provider-neutral capabilities.
- Context-window resolution is provider-neutral. Known models use verified
  capability metadata, and explicit `[1m]`/`[2m]` model suffixes override local
  context accounting for any provider. Do not restore Anthropic-only gates around
  extended context; doing so would incorrectly compact or reject long sessions on
  providers such as DeepSeek and Gemini.
- Provider-specific fields belong in provider adapters.
- Unsupported capabilities need explicit fallback or explicit errors.
- The same core scenarios should run against multiple provider adapters.
- Anthropic Messages API behavior remains relevant where it affects streaming,
  tools, thinking, caching, usage, limits, and errors; Anthropic product APIs do
  not automatically belong in scope.

## TUI and protocol rules

- Preserve or improve accepted user workflows; do not copy React component
  structure.
- Use the established Go TUI stack (Bubble Tea, Bubbles, Lip Gloss, Glamour,
  and ANSI helpers) unless a documented limitation requires a change.
- Translate React state and hooks into explicit Bubble Tea state transitions and
  engine events; do not recreate a hidden React-style lifecycle in Go.
- Commands are complete only when their side effects and interaction flows work.
- Engine features must expose sufficient events/state for TUI and server modes.
- ACP and MCP paths must receive cancellation, permission, session, and error
  behavior appropriate to their protocols.
- Visual quality and terminal interaction are product requirements, not optional
  polish or a parity-percentage adjustment.
- Follow [`architecture/tui/README.md`](../architecture/tui/README.md) for
  current TUI ownership and data flow, and the TUI contracts for stable
  behavioral boundaries.

## Progress calculation

Report these independently:

1. reference-ledger inventory coverage;
2. current product capability and production wiring;
3. compatibility-scenario coverage for intentionally preserved behavior;
4. TUI/user-workflow quality and reliability;
5. protocol/server and provider compatibility;
6. project-native outcome, safety, performance, and maintenance evidence.

Do not combine these into one product-completeness or parity percentage.
Reference inventory size, line count, and command count are descriptive only.
When confidence is low, state the evidence boundary rather than increasing
precision.

## Documentation ownership

- `manifest.yaml` owns exhaustive classifications, mappings, and evidence.
- `STATUS.md` owns current verified human-readable state.
- `REMAINING.md` owns unresolved differences.
- `queue.yaml` owns machine-readable active/deferred queue state, dependencies,
  promotion gates, and risk priority.
- `PLAN.md` owns the checked human projection plus selection and closeout rules.
- subsystem architecture, maps, and contracts own their documented boundaries.
- [`history/`](history/README.md) owns completed narrative.

The full update matrix and freshness rules are in
[`documentation-policy.md`](../contributing/documentation-policy.md). Link to
the owning document instead of copying volatile counts or milestone prose.
