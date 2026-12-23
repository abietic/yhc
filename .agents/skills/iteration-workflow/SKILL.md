---
name: iteration-workflow
description: Plan and verify a scoped YHC change through a clean commit. Use for repository edits and merge evidence, including documentation and tests.
---

# Iteration Workflow

Own the shared repository path from a scoped change plan through committed
evidence. Domain skills still own their behavioral and risk invariants. Follow
[`AGENTS.md`](../../../AGENTS.md) for repository safety and
[`docs/contributing/verification.md`](../../../docs/contributing/verification.md)
for command semantics.

## Telemetry admission and scope

Read [`$skill-runtime`](../skill-runtime/SKILL.md) before the first write,
delegation or final gate. Reuse the parent run.
Inspect the working tree. Keep unrelated files and staged changes out of the
commit. Run `make change-plan` again after adding new paths to the index. If a
migration slice is accepted, pass only its active `slice_id`; an empty queue is
valid.

## Deliver one vertical slice

Use the applicable domain skill. For a behavior change, start with a failing
test at the lowest stable boundary. For editorial changes, verify the edited
claim, link or example directly. For Go changes, use `make fmt-check` to catch
formatting issues before `make verify-focused`. Review any formatting diff and
replan before testing. Run the focused checks after each coherent step.
A required blocked or failing check stops completion. Report a genuinely
inapplicable check as `not-applicable`.

## Commit, then verify merge evidence

Commit only reviewed paths on a topic branch, then run `make verify-merge` on
the clean committed tree. If `fmt` rewrites files, follow the
[post-format verification steps](../../../docs/contributing/verification.md#格式化后为什么不能沿用检查结果).
A record containing merge checks cannot carry focused results to a new commit.
Use `make change-evidence` to inspect status and `make change-evidence-ready`
to confirm readiness before push.

## Hand off honestly

Report local gates, applicable risk packs, blocked/not-applicable checks,
remote CI, live-provider, PTY, and physical UI evidence separately. Child completion
or review is not parent acceptance or proof for the caller tree.
