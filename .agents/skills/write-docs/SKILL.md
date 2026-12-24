---
name: write-docs
description: Write, reorganize or audit YHC documentation. Use for instructions, architecture, decisions, migration records, examples or navigation whose accuracy depends on this repository.
---

# Maintain source-backed YHC documentation

Start with the reader's question. Follow [documentation policy](../../../docs/contributing/documentation-policy.md)
and the affected directory index. For a spelling fix, preserve surrounding text
and check the edited line. For a behavior claim, establish the owning source
and lifecycle before choosing a page.

Apply the [`$skill-runtime` admission rules](../skill-runtime/SKILL.md) to the
existing run. For a new audit pass `--skill write-docs --kind documentation`
and the affected path as `--scope`.
Record only decisions that affect ownership, evidence or validation.

## Give each fact one home

| Reader question | Source of record |
|---|---|
| How do I use or troubleshoot this? | `docs/guides/` |
| What actually runs, and where? | `docs/architecture/` |
| How do I contribute, test or publish? | [Contributor tasks](../../../docs/contributing/README.md), [evaluation](../../../docs/contributing/evaluation/README.md) or [release checks](../../../docs/contributing/release.md) |
| What outcome or adoption rule did we choose? | `PROJECT_DIRECTION.md` |
| What is verified, missing or ready for work? | [Implementation status](../../../docs/migration/STATUS.md), [open gaps](../../../docs/migration/REMAINING.md) or [execution queue](../../../docs/migration/PLAN.md) respectively |
| What conditions still require verification? | [Reviewed plans](../../../docs/migration/plans/README.md) and [reusable checks](../../../docs/migration/verification/README.md) |
| Why did we choose this design and what shipped? | One topic in [design and delivery history](../../../docs/history/README.md), with dated decisions and evidence |
| What did a comparison establish? | [Versioned comparisons](../../../docs/migration/reference/README.md) |

Link other pages to that owner. When work closes, update the relevant guide
and architecture, then fold the decision, failure, acceptance conditions,
outcome and remaining limits into its history topic. Link to the exact Git
revision before retiring a procedure. Avoid keeping parallel narratives for
the design, steps, tests and result. Preserve the original phase IDs. Register
a closed gap on one historical page only.

For a reader arriving directly at a plan, distinguish its review state from
what later merged and what ran on a particular build. Only the current
execution queue selects migration work. User authorization is separate.

## Verify the claim before drafting

1. Follow the relevant [entrypoint](../../../docs/architecture/code-map.md)
   through production callers to the effect, error or saved state. Check other
   supported entrypoints when their behavior differs. Registration, comments
   and a successful build alone cannot establish reachability.
2. Check the corresponding test or command. Record what actually ran, including
   the negative path where it changes the next step. Label inference, planned
   behavior, unresolved gaps and missing environments. A field copied from
   notes needs verification. Check the versioned definition for optionality
   and the actual output for nesting. For a write, compare the target before
   and after the attempt, including when the request is denied.
   For configuration examples, start with an isolated home and project.
   Compare the stored default with the value and source at startup. Try a
   conflicting override and an explicit zero or false. A standalone diagnostic
   can use a different resolver from the command readers will run. Exercise
   the documented command and say which substitutions or local services it used.
3. Use `$reference-parity-audit` for a new comparative decision. Keep reference
   versions and evidence separate from current YHC behavior. Use `.reference/`
   or `REFERENCE_DIR` in durable instructions.
4. Preserve required metadata, stable identifiers, existing security constraints
   and generated-file boundaries. Update a generated source through its owner.

For CLI examples, check the full subcommand's `--help` and the handler that
consumes its flags. For slash commands, verify the target entrypoint and
whether the session is busy. Exercise the example in that context. Link any
retired names to the [migration table](../../../docs/architecture/capabilities/commands.md#已移除命令的兼容处理).
Run the [command checks](../../../docs/contributing/verification.md#检查文档改动)
when changing command guidance.

## Improve the reading path

For a rewrite, use [examples and diagrams](../human-agent-docs/references/writing-patterns.md).
The reader should be able to run a safe example, recognize the result and locate
the evidence. Use the [review guide](../human-agent-docs/references/review-rubric.md)
for structural changes, including accessibility and HTML fallback. Read these
files directly within this task, without starting a second writing workflow.

For a collection, inventory each path once. Record H1, lifecycle, ownership,
current owner, inbound index, evidence and a KEEP, CORRECT, RENAME or MERGE
decision. Map moves before changing paths. Preserve unique evidence, repair
links, labels and anchors, then search for stale names and conflicting status.
Seek independent review for claims about security, permissions, persistence,
concurrency, recovery or lifecycle.

## Verify the edited tree

Run `make docs-check` after the final edit. Exercise changed examples when
possible. For diagrams verify the actual render and text alternatives. A
structural check cannot establish behavior or visual quality. Hand changed
paths, tests, exclusions and remaining uncertainty to `$iteration-workflow`
for committed-tree verification.
