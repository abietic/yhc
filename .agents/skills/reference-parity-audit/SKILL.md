---
name: reference-parity-audit
description: Compare one observable YHC behavior with specific references when compatibility or an adoption decision is requested.
---

# Reference Parity Audit

Research one concrete behavioral question at a time.

Start with the user outcome. A similarity or difference alone cannot decide adoption.

Check [`$skill-runtime` admission](../skill-runtime/SKILL.md) for the behavior under comparison.
Reuse a parent run when present.
Use `reference-audit` as the audit kind.

## Define one observable question

Good examples include:

- Which tools become model-visible and when?
- How are provider fallbacks selected?
- What constitutes recovery progress?
- How does hook cancellation terminate descendants?
- Which runtime component owns sub-agent state?

Avoid broad questions such as "How does the reference implement agents?"

## Verify references

Check [project direction](../../../PROJECT_DIRECTION.md). Resolve only the
references needed for the question from the provided source, `REFERENCE_DIR`
or a local `.reference/` checkout. Record the revision and scope of each
source. If a necessary reference is unavailable, mark its comparison blocked
and keep independently verified YHC behavior separate.

## Inspect direct evidence

Read implementation source, helpers, call sites, and tests. Do not rely on README
summaries, generated status documents, identifier similarity, or comments without
matching runtime evidence.

## Connect comparative evidence to one adoption recommendation

Start with current YHC behavior, user outcome, and supported entrypoints.
Then compare only relevant references across:

- state ownership;
- event and callback flow;
- identity and lineage;
- tool/runtime boundaries;
- permissions;
- persistence and replay;
- cancellation and recovery;
- entrypoints;
- TUI projection;
- error and terminal semantics.

For each meaningful alternative, record:

- source and test evidence;
- user-visible benefit and compatibility effect;
- safety, recovery, provider, and entrypoint consequences;
- Go/Eino fit and new ownership or complexity;
- facts that remain unresolved.

Label conclusions as verified, inference, recommendation, or unresolved. A
missing Claude feature is not a product gap without an accepted user outcome.

End with exactly one recommendation from `PROJECT_DIRECTION.md`: `preserve`,
`adapt`, `combine`, `project-native`, `reject`, or `defer`. Explain observable
consequences and which project-owned contract would result.

## Persist only requested facts

For a requested durable record, use `$write-docs` to select the fact owner.
Hand changes to `$iteration-workflow` for committed-tree verification.
