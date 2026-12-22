---
name: defect-investigation
description: Reproduce and localize a YHC failure, explain its cause, and verify an authorized repair. Use for reported defects, flaky tests, regressions or performance changes with an observable symptom.
---

# Investigate one observable failure

Capture the symptom and affected entrypoint before deciding on a repair.
Use the [intake template](templates/defect-intake.md) for missing evidence,
including version, minimal trigger, independent expected result and cleanup.
Keep these as working notes unless a durable report was requested. Diagnosis
alone ends with the cause, uncertainty and proposed regression.

Check [`$skill-runtime` admission](../skill-runtime/SKILL.md) before investigation.
For a new audit use `defect-investigation` as both skill and kind with the
smallest stable subsystem or issue. Record the first reproduction, causal
finding and verification only when they change the outcome.

## Get a reliable reproduction

1. Inspect the current tree and preserve unrelated changes. Follow the
   [source map](../../../docs/architecture/code-map.md) to the caller, state
   owner and effect. Treat earlier reviews and reports as hypotheses.
2. Reduce the symptom to one bounded operation and an expectation independent
   of the code under test. Use an existing test, then the smallest new case
   that exposes the difference. Save the first failing seed, status, event
   order and side effects needed to explain it.
3. Follow the [testing strategy](../../../docs/contributing/testing-strategy.md)
   for the lowest boundary that can establish the claim. When a package test
   cannot exercise it, select a [sanitized end-to-end scenario](references/e2e-scenarios.md).
   Keep test repositories, processes, sessions, reports and recovery files
   disposable. A scripted provider only establishes the paths it executed.
4. For timing faults replace sleeps with a barrier, channel or controlled clock.
   A successful retry leaves the original failure unexplained.

## Find the causal difference

For each plausible explanation choose an observation that could rule it out.

| Symptom | Distinguishing evidence |
|---|---|
| Events out of order or emitted twice | Ordered public events and a typed terminal result |
| Replay repeats a write or loses a result | Side-effect journal and a fresh process reading durable state |
| Parser accepts an invalid record | Frozen input or a second decoder with an independent expectation |
| Queue, cancellation or shutdown race | Deterministic synchronization, matching race or process-lifecycle tests |
| Slower or more variable results | Same workload, versions, cache state and sample counts before and after the change, including the spread |
| Terminal left unusable | PTY bytes, mode changes, child exit and restoration on failure |
| Clipping, focus, permissions or actual clipboard behavior | Physical application observation after structured checks |

Name the enabling condition, causal defect and observable consequence. If the
failure cannot be reproduced, distinguish missing environment, inconclusive
expectation and a negative result. Report exactly which check would separate
the remaining explanations.

## Protect session data

For a session-specific report, start with `yhc sessions list --output-format json`. Filter by project and
limit the fields before reporting. Titles and paths can identify people.
Inspect raw session content only with explicit authorization and a redaction
plan. Avoid exporting transcripts, prompts, credentials and environment dumps.

For recurring patterns, [session_shape.py](scripts/session_shape.py) accepts
pre-sanitized categorical records only. Use `--input <sanitized.jsonl> --output json`.
Build fresh synthetic examples from those patterns and check cleanup. For
interactive evidence, close the PTY, wait for child processes and restore modes
even when a check fails. Only retain authorized, redacted visual evidence.

## Verify an authorized fix

Write a failing regression for the cause, change the owning layer, then repeat
the original operation under matching conditions. Preserve ordering, permission,
cancellation, persistence, recovery and cleanup. Select `$runtime-depth-change`
or `$tui-runtime-change` when those contracts change. Update affected behavior
documentation with `$write-docs`.

Report original failure, cause, regression and retest separately. A scoped test,
live provider, PTY and physical UI each prove different things. For a changed
tree hand the evidence to `$iteration-workflow`. To evaluate this skill itself,
use the [independent cases](references/forward-test-cases.md) without revealing
the expected findings to the reviewer.
