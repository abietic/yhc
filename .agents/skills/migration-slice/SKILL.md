---
name: migration-slice
description: Deliver one accepted YHC execution-queue item with its compatibility decision, tests and evidence.
---

# Migration Slice

Work on one accepted slice from the [execution queue](../../../docs/migration/PLAN.md).
Check dependencies and promotion gates before implementation. An empty queue
or a deferred item leaves nothing to execute. Keep scope, architecture,
compatibility decisions and acceptance in the parent review.

Check [`$skill-runtime` admission](../skill-runtime/SKILL.md) for the accepted slice ID.
Reuse a parent run when present.
Use `migration-slice` as the audit kind.

## Establish current state

1. Read `git status --short` and the relevant diff.
2. Preserve unrelated and uncommitted user changes.
3. Read the [project direction](../../../PROJECT_DIRECTION.md),
   [execution queue](../../../docs/migration/PLAN.md),
   [open gaps](../../../docs/migration/REMAINING.md),
   [documentation policy](../../../docs/contributing/documentation-policy.md)
   and the affected architecture documents.
4. Select exactly one accepted slice. Do not silently expand its scope.

## Freeze the behavioral contract

Read current Go source, production callers, helpers, and tests first. Then read
reference sources and tests only if the accepted contract requires a comparison.

Define observable acceptance criteria for:

- entrypoints;
- event and callback ordering;
- permissions;
- persistence and replay;
- cancellation and recovery;
- error semantics;
- model-visible behavior;
- TUI and ACP behavior where applicable.

Classify the accepted decision as `preserve`, `adapt`, `combine`, or
`project-native`; `reject` and `defer` do not enter implementation. Record
compatibility consequences. Do not treat planning checkboxes or a missing
reference feature as implementation evidence.

## Implement the smallest coherent slice

1. Add focused tests for the observable contract.
2. Implement only required behavior.
3. Cover every relevant entrypoint.
4. Preserve the project-owned ordering and failure semantics frozen by the
   accepted contract. Add compatibility coverage where reference behavior is
   intentionally retained.
5. Avoid unrelated cleanup or redesign.

## Verify the slice, then hand off closeout

Run focused tests while iterating. Add race, PTY, golden, or performance tests
when the boundary requires them.

Map every acceptance criterion to current source or focused-test evidence. Do
not reuse results from before the latest behavioral or contract change.

Then hand the changed slice and its focused evidence to `$iteration-workflow`.
If owned facts need durable documentation, route the edit through
`$write-docs`; this skill does not duplicate shared repository verification or
committed-evidence mechanics.
