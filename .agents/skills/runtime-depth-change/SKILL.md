---
name: runtime-depth-change
description: Change or review YHC model and tool execution, routing, cancellation, recovery, hooks or service lifetime where ordering and side effects matter.
---

# Runtime Depth Change

Identify one observable boundary in current source, entrypoints and tests.
For accepted migration work, check the relevant PLAN item. Consult reference
implementations only when the contract depends on a comparison. Keep public
contracts, OS process semantics, concurrency and recovery decisions in the
parent review.

Check [`$skill-runtime` admission](../skill-runtime/SKILL.md) for the affected subsystem.
This is risk-bearing work. Start or reuse a run before selecting the contract.
Use `runtime-depth-change` as the audit kind.

## Tool pool and MCP

Read `docs/architecture/capabilities/tool-registry.md`.

Preserve:

- complete runtime registry for dispatch;
- separately filtered model-visible projection;
- deterministic built-in precedence on conflicts;
- stable partition ordering;
- refresh only at safe lifecycle boundaries;
- permission checks as defense in depth;
- equivalent CLI, ACP, leader, and sub-agent behavior.

## Provider routing

Read `docs/architecture/platform/model-providers.md`.

Preserve:

- one explicit routing/resolution policy;
- provider-specific adapters and metadata;
- lazy creation of fallback routes;
- actionable configuration diagnostics;
- secret redaction;
- consistent behavior across all entrypoints.

Do not collapse provider-specific adapters merely because an endpoint is
OpenAI-compatible.

## Recovery and compaction

Read `docs/architecture/runtime/compaction.md` and
`docs/architecture/runtime/recovery.md`.

Preserve:

- ordered recovery stages;
- staged handling of oversized requests;
- immutable original input;
- progress only for a non-empty material transformation;
- no duplicate callback or recovery execution;
- bounded media and token transformations;
- observable evidence in TUI and ACP.

## Hook lifecycle

Read `docs/architecture/capabilities/hooks.md`, the production call sites and
their tests. For a planned migration, also check its accepted queue entry and
reference evidence.

Freeze the contract for:

- default and configured timeout;
- cancellation;
- descendant process termination;
- exit-code semantics;
- blocking versus non-blocking failures;
- `continue=false`;
- user-prompt and post-tool branches.

Use the [P4 delivery record](../../../docs/migration/history/runtime/p1-p8.md#p4-hook-and-service-lifecycle-depth)
for historical context. Verify each current claim against its production path.

## Verification

Run subsystem-focused tests and race, PTY, or process-lifecycle tests when
relevant. Then hand the changed subsystem and risk evidence to
`$iteration-workflow` for shared repository verification and committed
evidence.
