# Testing Strategy

**Status:** current
**Last verified:** 2026-11-15

> **Ownership:** test purposes, evidence boundaries, risk-pack selection, and
> rules for promoting a defect reproduction into durable regression coverage

## What Testing Must Prove

The project does not optimize for the largest test count. It optimizes for an
independent, reproducible answer to four questions:

1. Did the observable contract remain true?
2. Did the change preserve ordering, cancellation, permission, persistence,
   recovery, and cleanup invariants at the affected boundary?
3. Can a failure be reproduced with one bounded command and a clear oracle?
4. Does the evidence cover the real entrypoint and failure mode, rather than a
   helper that merely resembles them?

`make test` remains the ordinary full-suite gate. The focused targets below add
risk-specific evidence; none of them replaces the four repository gates in
[`verification.md`](verification.md).

The full-suite target defaults to four concurrent Go packages, using
`TEST_PACKAGE_PARALLEL=4`. This bounds process-launch contention, including
macOS loader delays that can consume a PTY or real-binary scenario's deadline
before its program starts. Tests, coverage, and per-scenario deadlines remain
unchanged. Use `make test TEST_PACKAGE_PARALLEL=1` on a constrained host; CI uses
that setting. This explicit `-p` setting takes precedence over `GOFLAGS=-p=...`
for the full-suite invocation. It does not change concurrency inside a package.

## Evidence Layers

| Layer | Use it for | Required oracle | Main limitation |
|---|---|---|---|
| Unit and table tests | Pure transformations, validation, state transitions, and error mapping | Explicit inputs and outputs independent of the implementation helper | Does not prove composition-root wiring or process behavior |
| Property and fuzz tests | Parsers, Unicode, serialization round trips, merge algebra, and malformed input | Invariant or second decoder, plus a retained minimal corpus for every discovered defect | Only explores the executed target and budget |
| Package integration tests | Ownership across a few real collaborators | Externally visible result, side-effect journal, or typed terminal state | In-process fixtures do not prove restart or terminal behavior |
| Scenario and contract tests | Query loop, tool lifecycle, entrypoint projection, permissions, cancellation, and recovery | Ordered event trace plus final state and side effects | A shared production helper can create a same-source oracle |
| Golden tests | Stable wire projections, terminal frames, and event sequences | Reviewed fixture with an explicit update command | Brittle for timestamps, random IDs, provider text, or physical rendering |
| Replay and fault tests | Durable writes, crash points, resume, fork, and fail-closed recovery | Fresh-process result plus proof of no duplicate dispatch or partial activation | Mock persistence alone cannot prove filesystem/process failure behavior |
| Race tests | Exactly-once settlement and shared-state ownership | Deterministic barriers and the Go race detector | A green run covers only schedules and paths reached by the test |
| PTY tests | Terminal bytes, resize, input parsing, child-process exit, and terminal-mode restoration | Raw protocol bytes, process status, and cleanup state | Does not prove fonts, pixels, OS clipboard permission, or desktop focus |
| Benchmarks | Hot-path diagnosis and comparison against a named baseline | Stable fixture, sample count, environment, and budget | A single local number is not a regression gate |
| Hermetic repository evaluation | End-to-end task outcome, allowed writes, policy, recovery, turns, and cost | Frozen repository fixture and outcome/policy rubric | Scripted providers do not prove live-provider reliability |
| Live-provider or Computer Use checks | Provider canaries and UI-only desktop behavior | Redacted observation with an explicit human-visible boundary | Nondeterministic and unsuitable as the default CI oracle |

## Standard Go Methods First

Use the standard `testing` package unless another library supplies an oracle or
execution capability that the standard library cannot provide.

- Use [Go fuzzing](https://go.dev/doc/security/fuzz/) for malformed and
  property-oriented input. Run one fuzz target per invocation, keep a bounded
  smoke budget in routine work, and retain minimized regressions in the package
  corpus.
- Use the [Go race detector](https://go.dev/doc/articles/race_detector) on
  deterministic concurrency scenarios. Replace `time.Sleep` coordination with
  channels, barriers, wait groups, or test hooks before treating a repeated
  race run as evidence.
- Use [`testing/synctest`](https://pkg.go.dev/testing/synctest) for new pure-Go
  tests whose correctness depends on goroutine quiescence or virtual time. Do
  not use it for PTYs, real subprocesses, filesystem locks, or ACP stdio.
- Use `testing/quick` or a small hand-written generator only when its property is
  clearer than a fuzz target and its seed can be reported.

Do not add a BDD, assertion, mocking, snapshot, or property framework merely to
shorten syntax. A new dependency must demonstrate a missing capability,
deterministic diagnostics, maintenance ownership, and lower total complexity.

## Executable Risk Packs

The Makefile owns the stable commands and time budgets. Select the smallest pack
that reaches the changed risk boundary, then still run the ordinary repository
gates before closeout.

| Target | Boundary | When to run |
|---|---|---|
| `make test-contract` | Query loop, terminal events, replay snapshots, transcript replacement, ACP load/delivery | Runtime, session, persistence, projection, or ACP changes |
| `make test-race` | Permission, Goal continuation, restore staging, ACP replay and reconnect settlements | Shared mutable state, cancellation, exactly-once, or lifecycle changes |
| `make test-pty` | Plain/TUI real-process workflow and terminal restoration | TUI, terminal, signal, input, resize, or process-lifecycle changes on Unix |
| `make test-fuzz-smoke` | Command parsing and TUI Unicode/annotation round trips | Parser, Unicode, serialization, selection, or display-cell changes |
| `make test-risk` | Contract, race, and PTY packs | Broad runtime changes before final gates; fuzz remains separately budgeted |
| `make test-e2e` | Real built binary with a local scripted provider, plus engine, ACP, permission-race, and PTY seams | Runtime, tools, CLI, ACP, permission-race, or terminal changes selected by the risk plan |
| `make check-boundaries` | New repository-internal production/test import edges and new packages below flat roots | Every non-documentation plan; only new forbidden production edges or flat-root erosion fail |
| `make verify-deep` | Diff-selected, bounded fault, fuzz, E2E, and PTY discovery | Opt-in diagnosis when ordinary focused evidence is insufficient; stops at the first fail or required block |
| `make eval-baseline` | P43 public-headless hermetic repository outcome, write-policy, cleanup, usage, and redacted report | Evaluation-harness changes or an explicit opt-in product baseline check; never as a default correctness gate |

Override bounded budgets only when the reason is recorded, for example
`make test-fuzz-smoke TEST_FUZZ_TIME=30s`. A timeout increase is not a fix for a
missing synchronization point.

These targets are non-default. Promoting one into required CI needs measured
runtime and flake evidence; until then, report whether the applicable pack ran,
failed, or was inapplicable instead of implying that `make test` covered it.
`eval-baseline` uses the current `localized-write-fix/v1` scripted-provider
scenario and is intentionally outside `verify`, required CI, and release
builds. Its pass does not prove live-provider quality, recovery, non-headless
entrypoints, or OS-wide process/network containment. Report publication is
deliberately no-replace. For a repeated run, choose a fresh test-owned path,
for example:

```bash
make eval-baseline EVAL_REPORT=build/evaluation/p43-second-run.json
```

Do not delete or overwrite a report whose ownership is uncertain merely to
turn a collision into a pass.

`test-e2e` is deterministic product evidence, not a substitute for the other
packs. It invokes the built binary against a local scripted provider and checks
independent file hashes, Git status, and prior tool-result assertions. Its
Make target also executes the selected engine, ACP, permission-race, and PTY
seams. The real-binary pack covers permission rejection, read/edit/test execution,
malformed tool input, streamed cancellation, write-based session resume,
interrupted-stream cold recovery, and typed-overload fallback. The cold-recovery
scenario truncates or resets a native DeepSeek stream, or supplies a completed
terminal without usable usage, after an earlier committed write. It then starts a
fresh CLI process with an explicit new invocation allowance.
It checks exact prior tool results, unchanged files, discarded partial calls, and
separate known/unknown usage segments. Synthetic successful receipts include
explicit zero cache and reasoning counts so strict accounting reaches the fault
instead of stopping at an invalid control response. Each claim is limited to its
scenario's independent oracle; a green run is not live-provider or Computer Use
evidence.

## Offline Verification Fixture Calibration

The `keyed-store-v1` fixture under `scripts/evaluation/testdata/` combines
independent progress, same-key exclusion, detached byte slices, and panic
rollback/release. Its opt-in calibration accepts independently written Mutex,
channel, and snapshot-read controls, rejects eleven single-fault mutations and the original
buggy fixture, and demonstrates that final-state-only tests miss coarse
serialization. Its progress checks include queued same-key readers and writers
alongside another key. It also checks that an update waits for its transform
and that a blocked transform cannot publish its input mutations. A same-key
read may wait or return the previous committed value; neither behavior is
required exclusively:

```bash
EINO_VERIFICATION_CALIBRATION=1 go test ./scripts/evaluation \
  -run '^TestKeyedStoreVerificationCalibration$' -count=1 -v -timeout=4m
```

This runs repository-owned Go fixtures with the race detector through the
existing owned-process runner. It makes no model calls and is separate from
the P43 `eval-baseline` scenario. It calibrates the oracle, not YHC's task
success or a model's generated tests. Compile errors, missing/unfinished test
events, interruption, and truncated output are incomplete evidence and cannot
count as detected mutations. Update acknowledgment uses a `testing/synctest`
clock and a blocked callback. Same-key exclusion and intermediate visibility
include bounded 200 ms observations; these are not exhaustive scheduling
proofs. The visibility check runs outside a fake-clock bubble because a
contended Mutex is not durably blocked in `synctest`.

Only `fixture/` and `task.md` may enter an independent agent workspace. Keep
`grader/` and `controls/` outside it. Future live evaluations must freeze their
own model/binary, inputs, budget, and independent grading conditions. The
calibration runner executes only trusted repository fixtures; it is not an OS
sandbox for submitted code and must not be used to run untrusted agent tests.

The independent `bounded-map-v1` fixture adds bounded parallel work, queued
progress, input-ordered results, first-error cancellation, joining started
callbacks, and preserving caller input. Pool and semaphore controls are accepted;
single-fault controls distinguish unbounded work, completion-order results,
missing cancellation/join, discarded errors, and changed input. The sequential
starter passes its public example but fails the concurrency contract:

```bash
EINO_VERIFICATION_CALIBRATION=1 go test ./scripts/evaluation \
  -run '^TestBoundedMapVerificationCalibration$' -count=1 -v -timeout=4m
```

These checks reuse the owned-process runner and `-race`. The grader uses
`testing/synctest` and channel barriers rather than scheduling sleeps. Callbacks
are required to cooperate with cancellation; this does not prove termination of
arbitrary callback code. As with the keyed-store fixture, only `task.md` and
`fixture/` belong in a future independent agent workspace. Calibration tests the
oracle against repository-owned implementations, without invoking an agent or
changing the production verification role.

## Offline Harness Diagnostics

The local operator-artifact adapters in
[`compare_runs.py`](../../scripts/terminal_bench/compare_runs.py) compare DSH and
YHC scoreboards with their closed per-call gateway ledgers. Supply explicit
immutable run directories; do not read a run while its writer is still active:

```bash
python3 -m scripts.terminal_bench.compare_runs \
  --run "$YHC_RUN_ROOT" --run "$DSH_RUN_ROOT" \
  --reference-trajectory "$ATIF_REFERENCE_JSON" \
  --output build/evaluation/harness-comparison.json \
  --markdown build/evaluation/harness-comparison.md
```

The report retains unknown reservations, derives cache ratio from summed known
input/cache token counters including the first request, and keeps unavailable
thinking counters separate from zero. For a settled call with missing thinking,
the reader can use a complete captured response whose digest and input, cache,
and output counts match the ledger. `thinking.response_readback_calls` counts
these recovered values. An unstarted plan has no reward. Synthetic preflight
controls cannot form a recorded DSH/YHC pair. Missing per-call evidence
stays summary-only, and contradictory counters are rejected. Request-duration
sums do not imply wall time or tool time: absent tool-time and compaction
evidence remains unavailable. Neither scoreboards nor generated
reports are provider bills, recovery proofs, or stability estimates.

When a canonical `dispatch-closeout.json` declares `finalization_checks_passed`,
the value must be the JSON boolean `true` before the reader reports samples.

Idle estimates keep a separate `known_idle_estimate_evidence` marker. A supplied
summary estimate remains `summary_only` when individual receipts lack that
field; complete receipts can promote it to `per_call_checked`. Conflicting or
invalid supplied receipts are rejected, including partial sums exceeding the
summary. Missing idle pricing is never derived by halving a peak estimate.

Optional `usage_breakdown` attributes a closed native call ledger by source,
role, model and effort only after reconciling its aggregate counters with
complete wire usage. Native and gateway call IDs are independent; this is not
a one-to-one correlation. Missing wire thinking stays unavailable, and missing
or incomplete native evidence produces no breakdown. The operator outcome
status/reason is displayed separately from reward and the native terminal
reason, so a scored artifact cannot imply normal completion after a budget stop.
The `budget_admission` section reports the native stop cause and denied-call
count alongside observed gateway budget denials that occurred before upstream.
Counts stay separate, and missing evidence stays unavailable. The dropped
gateway denial count can include reasons outside budget admission.

A plan is reported as unstarted only when its run directory has no dispatch
claim, dispatch progress, cohort, wire capture, or trial artifacts. If any of
that execution evidence exists without a scoreboard, analysis fails and the CLI
publishes no report. Evidence inside a separate `matching-zero/` directory does
not establish that the paid plan started.

The optional `--reference-trajectory` reads local ATIF v1.7 counters separately
from native runs. Thinking comes from explicit `thinking_tokens` or
`reasoning_tokens` in each step's `metrics.extra.output_tokens_details`. A step
counts once regardless of its tool calls. Copied context and deterministic
zero-inference steps are excluded. The reader counts Claude Code synthetic
messages with validated zero usage in `synthetic_agent_steps`, separately from
reported model calls and tokens. Missing counters retain partial coverage.
If a step's thinking exceeds its completion tokens, the report counts the step
in `thinking.out_of_range_steps` and excludes its thinking from the subtotal.
The report retains independently validated usage and cache counters. Conflicting
aliases and aggregate scopes still cause the reader to reject the reference.
A reference trajectory supplies no reward, invoice, or matched-pair evidence.
Current FreshGateway `known_cost` and nested `call.liability` receipts are also
accepted. Conflicting legacy and current amounts fail closed.

The report's `upstream_attempts` counts model requests and Files operations
separately using their own `upstream_attempted` markers. Local operations such as
listing tracked files contribute zero upstream attempts. Missing markers leave
the corresponding count unavailable, and an explicitly disabled Files
transport reports zero. The counts describe transport activity. Billing and
response outcomes retain their own evidence.

`collect_tool_feedback` in [`tool_feedback.py`](../../scripts/terminal_bench/tool_feedback.py)
counts tool requests from complete captured Responses or Messages replies,
including child replies absent from the parent's native event stream. It reports
emitted requests separately from native terminal receipts; neither proves a tool's
side effects. Missing, unknown, or truncated replies keep inventory incomplete.
Observed read guard counts for YHC Edit and Write bind a unique captured tool
call to a native failed terminal and the matching first later text result in a
digest-verified upstream request. They are lower bounds. The exact Edit
rejection count requires a complete Edit inventory with unique native terminals
and confirmed read guard feedback for every failed Edit. Unclassified failures
leave the exact count unavailable. Custom tool names are grouped as `other`.
Arguments, output, and error text are excluded from the report.

[`prefix_audit.py`](../../scripts/terminal_bench/prefix_audit.py) reads captured
request JSON only from the explicitly supplied wire directory:

```bash
python3 -m scripts.terminal_bench.prefix_audit \
  --wire "$WIRE_ROOT" --output build/evaluation/prefix-audit.json
```

It distinguishes append-only message history, changes to static instructions or
tool definitions, and JSON representation differences. A missing request body
or a mismatch with the ledger's `body_sha256` breaks adjacency. Older captures
without that field still support structural comparisons. The report marks a
comparison as digest-verified only when both captures matched their ledger
digests. Usage counters come from the ledger and have separate coverage.
Provider tokenization and cache keys are outside this audit's scope. Reports
export identifiers, counters, structural positions, and digests.
Keep raw input artifacts private. Both commands refuse to replace existing
reports and make no network, model, funding, or agent-dispatch calls.

For a closed independent grader result, `verify_score` in
[`score_receipt.py`](../../scripts/terminal_bench/score_receipt.py) checks the
explicit original score format against the reported rewards mapping
(`{"reward": 0}` or `{"reward": 1}`):

```bash
python3 -m scripts.terminal_bench.score_receipt \
  --score-dir "$VERIFIER_DIRECTORY" \
  --reported-rewards "$REPORTED_REWARDS_JSON" --contract "$SCORE_CONTRACT_JSON"
```

The operator contract selects `ctrf_and_reward_txt` with `ctrf_expected=true`
and the original `expected_test_names`, or `reward_txt_and_logs` /
`reward_json_and_logs` with `ctrf_expected=false`. Reward-only formats require
`test-stdout.txt` by default;
`expected_log_names` can bind other simple file names. Missing CTRF in a CTRF
contract remains an error. Reward-only results keep test counts and failed-check
names unknown, including when reward is zero. The JSON format reads only
`reward.json` as the authoritative score: it must contain exactly one `reward`
key with a binary number matching the reported reward. Duplicate keys,
non-finite values and contradictions are rejected without falling back to
`reward.txt`. Incidental scaffold CTRF is not interpreted: a grader can report
all scaffold tests passed while recording a zero behavior reward.
For example, `{"format":"reward_json_and_logs","ctrf_expected":false}`
binds `reward.json` and `test-stdout.txt` without reading scaffold test results.

When CTRF repeats a display name across parameterized pytest cases, use
`pytest_test_summary` in the all-tests CTRF contract in place of
`expected_test_names`. Set its `log` to a file listed in `expected_log_names`
and its `cases` to a mapping of full pytest node IDs to CTRF display names.
The log must end with a single complete pytest `-rA` summary. The reader
matches every declared case exactly once and checks that the case statuses
agree with CTRF by display name. Failed checks carry the full node IDs.
Other bound logs remain opaque bytes.

The reader resolves directory aliases and rechecks their target, while rejecting linked score files,
non-regular or changing evidence, and files larger than 4 MiB. It emits hashes
and parsed results as JSON, without executing artifacts or making provider calls.
The caller still owns grader identity, artifact transport, isolation and usage
closure; this utility grants no funding or resume authority and does not replace
existing sealed launchers. Its regression tests run in `make test-provider-costs`.

`attest_docker_artifact` in
[`artifact_integrity.py`](../../scripts/terminal_bench/artifact_integrity.py)
is an explicit post-upload operator check for regular files and directories.
It compares host snapshot hashes with a bounded Docker archive without
extracting the archive or requiring a guest interpreter. Source links,
unqualified archive entries, missing files and changed bytes fail closed.
Directory declarations may have one trailing `/`; the archive client uses the
canonical directory path. A trailing `/` on a regular-file target, traversal
and other non-canonical paths remain rejected.
Timeout or cancellation terminates and reaps the started archive client.
The caller must bind the container identity and isolation before and after the
check, and must prevent grading after a failed check. This helper does not
replace existing sealed launchers or automatically intercept Harbor uploads.

The proof covers the uploaded source projection. Additional regular target
entries remain unverified, preserving Harbor's merge/exclude behavior. It is
not proof of ownership, permissions, a full workspace, or agent recovery.
The helper and its standard-library tests require Python 3.9 or later; this
does not change the separately pinned Harbor runtime. The tests include
malformed archives and transport cleanup:

```bash
python3 -m unittest scripts.terminal_bench.test_artifact_integrity
```

The separate Docker regression requires an explicitly selected, cached,
digest-pinned Linux image without Python. It never pulls an image or calls a
model:

```bash
YHC_ARTIFACT_INTEGRITY_DOCKER_TEST=1 \
YHC_ARTIFACT_INTEGRITY_TEST_IMAGE="$CACHED_PYTHON_FREE_IMAGE" \
python3 -m unittest scripts.terminal_bench.test_artifact_integrity_docker
```

For closed main-service captures, `verify_artifacts` in
[`artifact_closeout.py`](../../scripts/terminal_bench/artifact_closeout.py)
compares declared file and directory trees with the native archive and the
exact verifier session's upload projections. It checks directory structure as
well as file sizes and hashes, including empty directories. Missing outputs
require independent archive absence inside the captured workspace; a failed
collection alone is insufficient. Present declared outputs outside that workspace
still require the full archive/collection/upload byte chain. Duplicate or non-canonical archive paths,
links in declared trees, mismatched projections and extra target entries are
rejected. A caller accepting reward one must separately reject missing outputs.

Declarations may also be JSON objects with `source` and `exclude`. Call
`artifact_sources` before dispatch to validate supported declarations and obtain
capture paths; retain the original declarations in the checkpoint. The closeout
binds their digest and projects the full immutable archive through the exclusion
rules before comparing collected and uploaded bytes. Directory exclusions use
the case-sensitive, unanchored, recursive GNU tar `*`/`?` glob subset; excludes on
file artifacts are ignored, matching Harbor's collector. Bracket expressions,
backslash escapes, trailing-slash patterns and destination remapping remain
blocked. Locale-dependent Unicode `?` matching may disagree with the
collector and therefore stays unverified rather than bypassing tree equality.
Excluded archive entries are never extracted or executed; path traversal and
duplicate paths are still rejected even when excluded.

An operator can opt in regular files and directory trees from a named sidecar
with `artifact_sources(declared, sidecar_services=...)`. These artifacts stay in
the checkpoint declarations and are collected separately from the main archive.
Pass the independently observed service container IDs as `sidecar_containers`
and the source byte projections as `sidecar_proofs` to `verify_artifacts`.
Use `attest_sidecar_artifact` to obtain each projection and source receipt
from the bound container after collection and before upload. The closeout checks the
collection's service, exact source identity and trial, and equality of the
source, collected and uploaded trees. A missing artifact requires source absence
before and after collection and verifier absence after upload. The operator
owns the collection hook and freshness checks for each source service.

The caller owns capture provenance, immutable evidence, isolation observations,
grader identity and closed usage. This check neither executes artifact contents
nor proves services, native session semantics or agent recovery. Existing sealed
launchers are unchanged; new operator adapters must explicitly call the helper.
Its standard-library regressions run in `make test-provider-costs`:

```bash
python3 -m unittest scripts.terminal_bench.test_artifact_closeout
```

The opt-in Docker calibration uses the installed Harbor collector and a cached
Linux GNU tar image. It checks exclusion projection and service-qualified file
and directory collection through upload to a separate `network=none` container. Native agent
sessions and official task reward require their own checks.

```bash
YHC_ARTIFACT_EXCLUSIONS_DOCKER_TEST=1 \
YHC_ARTIFACT_EXCLUSIONS_TEST_IMAGE="$CACHED_GNU_TAR_IMAGE_ID" \
python3 -m unittest scripts.terminal_bench.test_artifact_exclusions_docker
```

The pinned Harbor adapter in
[`harbor_trial.py`](../../scripts/terminal_bench/harbor_trial.py) reaps its managed
local buffered-output client before propagating collection failure or external
cancellation. Repeated cancellation cannot skip that cleanup. Termination keeps
Harbor's five-second grace and bounds the remaining join; unverified cleanup
raises `managed_client_cleanup_unverified`. This does not attest or terminate a
remote command, its descendants, or the container; their owners still control
teardown and recovery admission. A verifier timeout remains a grading failure,
even if its script had already written reward zero.

Use a Python environment with the pinned
[`requirements.txt`](../../scripts/terminal_bench/requirements.txt) for the
adapter tests. The process regressions use trusted POSIX fixtures and readiness
barriers, without Docker or model calls. The separate opt-in Docker suite also
checks a real timed-out verifier and the managed client's terminal status:

```bash
"$HARBOR_PYTHON" -m unittest scripts.terminal_bench.test_harbor_trial scripts.terminal_bench.test_harbor_clients
YHC_BENCH_DOCKER_TEST=1 YHC_BENCH_CACHED_IMAGE="$CACHED_LINUX_IMAGE_ID" \
  "$HARBOR_PYTHON" -m unittest scripts.terminal_bench.test_harbor_trial_docker
```

Before a new cohort, [`fresh_budget.py`](../../scripts/terminal_bench/fresh_budget.py)
assesses explicit per-sample caps whose sum must fit the shared cap. Every cap
must cover a complete request reservation before any sample starts. An early
sample cannot borrow another sample's unused cap, including after completion.
New plans also pin a per-sample provider-call limit between 1 and 320. Call
admission checks that limit alongside both monetary caps on every reservation.
This is a new-sample operator component and offline CLI; existing sealed paid
launchers, native YHC accounting, and the cold-recovery journal are unchanged.

```bash
python3 -m scripts.terminal_bench.fresh_budget \
  --plan "$FRESH_PLAN" --plan-sha256 "$FRESH_PLAN_SHA256"
```

The plan anchor is `fresh_budget.digest(plan)`, the canonical JSON object hash,
not a hash of the formatted file bytes. The CLI only assesses that separately
pinned plan and returns nonzero when the
batch is unaffordable. It does not read credentials, claim samples, allocate
funds, dispatch, or resume. `ready_offline` is not paid authorization. A future
caller must separately prove funding, price and model-contract freshness,
account coverage, time windows, single-use claims, and checkpoint capture.

[`reservation_bound.py`](../../scripts/terminal_bench/reservation_bound.py)
uses the documented full context ceiling and the worst input rate in a pinned
upper-bound price card. It does not infer hard bounds from character ratios,
recorded usage or cache hits. Responses uses its explicit output cap. Because
the documented Messages compatibility path can raise `max_tokens`, that dialect
conservatively reserves the model output ceiling until exclusion of that path
is proved. A post-response bound check cannot prevent an initial overspend.
Model and tariff ceilings must be refreshed before live use; these are
conditional upper-bound estimates, not provider invoices. Server-side tools
without a separately bounded price are rejected.

`FreshBudget` durably reserves a frozen request before returning it to its
caller. Request serialization preserves object and tool-schema property order;
canonical hashing of plans must not become a request-rewriting policy.
Unknown, malformed or over-bound usage keeps the full liability and
blocks new admission; a larger reported liability is not clipped to the cap.
Storage faults block further requests. Existing directories are never reopened
for dispatch, and retained files do not authorize recovery. Tests exercise
execution-order permutations, concurrent reservations, storage tampering,
process interruption and independent expected amounts through
`make test-provider-costs`; all provider calls in these fixtures are absent.

`forward_attempt` in
[`budgeted_stream.py`](../../scripts/terminal_bench/budgeted_stream.py) connects
that reservation to one HTTP POST. Its trusted caller supplies a fresh
`http.client` connection factory; the factory is never called before durable
reservation, and the POST sends the returned frozen bytes. The protocol and
endpoint come from the same reservation. Native SSE closure and complete
input/cache/output counters are required for settlement. EOF, redirects,
connection failures and partial Messages usage retain the entire reservation.
Tests compare the durable hash against bytes received by a local HTTP peer,
exercise storage failures and bounded downstream-disconnect draining, and
keep missing thinking counters unknown. A valid failed/incomplete model response
can establish known spending without establishing task success. Output above
the requested limit stops the caller even when its cost fits the conservative
Messages financial ceiling.

This is an operator transport component, exercised with synthetic peers. No
paid benchmark launcher is wired to it by default; it supplies no funding,
historical-liability certification, authorization, retry or recovery authority.
The caller must stop on `AttemptFailure`, persist its typed code, usage-known
flag and redacted stream diagnostics, and separately capture native sessions
and cumulative usage before any dispatch claim can become ready.

[`FreshGateway`](../../scripts/terminal_bench/fresh_gateway.py) exposes that
attempt to native Responses and Messages clients through an opaque token. It
requires an already-claimed sample, an explicit connection factory and a
`before_admit(body)` guard. It has no provider destination, key lookup, funding
claim or resume operation. The guard can validate the native request but cannot
rewrite it; external guard exception text is replaced with a fixed category.
Request captures are published after reservation and before connection creation;
wire records link their hashes and native terminal counters to budget call IDs.
The gateway exclusively creates a private directory and pins its directory FD;
owner, mode or identity changes block further I/O. Captures and atomic ledger
publication use that FD rather than a replaceable pathname. Existing roots are
never reopened.
Loopback is the default bind address; an operator must explicitly select a
broader bind for an isolated container topology.

Native completion or cancellation revokes new admission. Shutdown drains active
streams within a bounded interval, while incomplete usage retains its full
liability. A wire-capture/publication fault blocks the gateway even if token
spending was already durably known. These are separate states: known spending
does not certify a complete native session, checkpoint or recovery transaction.
The gateway and `FreshBudget.inspect_call` views are diagnostic, not financial
reallocation or recovery authority. Tests cover both native HTTP dialects,
unchanged request projection, redaction, capture/publication faults, cancellation
and cumulative accounting through `make test-provider-costs` using local peers.
Complete benchmark launchers still need matched adapter/checkpoint evidence and
all funding, authorization and live guards before paid use.

For native Anthropic Files clients, an operator may explicitly pass
[`FilesTransport`](../../scripts/terminal_bench/files_transport.py) with a
separate `before_request(method)` live guard. It is disabled by default and
binds once to a fresh Messages gateway. The gateway keeps the caller's fixed
origin/authentication, routes only the supported `/anthropic/v1/files`
operations, and supplies the required version and beta headers. Multipart
uploads are bounded to the official 64 MiB image limit; local body reception
must finish within the gateway drain interval (at most 30 seconds). Uploaded
bytes are forwarded unchanged, and validated ownership is durably recorded
before a returned ID becomes usable. Model requests retain their reserved
wire bytes and full context/output cost bound.

Only files acknowledged from this sample's uploads can appear in model media
blocks, metadata retrieval, scoped local listing or deletion. Listing never
queries the provider's account-wide inventory. File operations are serialized
against model handlers to prevent deletion during an admitted request. Upstream
cleanup and durable operation settlement finish before a Files response exposes
success or a definite rejection. The logical Files slot is released at that
point; subsequent native requests need not wait for the previous HTTP handler's
final drain. Model handlers remain counted separately, so this does not permit
deletion while a model request is using a file. All HTTP handlers still count
toward gateway shutdown and evidence-directory lifetime. Their
auxiliary records do not create model attempts or financial usage receipts.
Definite upload rejection permits the native SDK's inline fallback; redirects,
ambiguous failures, malformed metadata or evidence faults block further
dispatch without inventing model usage or releasing reservations. The same
bounded stream shutdown applies while waiting for file response headers.
`test_files_transport` covers these boundaries using loopback peers; full SDK
Docker qualification and refreshed official API/price, funding, account and
time checks remain separate prerequisites for a live entrypoint. This transport
does not establish native-session or cross-service recovery.

An operator can opt into host-only authenticated denial receipts with
`FreshGateway(receipt_key=...)`. The independent 32-byte HMAC key stays in the
host verifier; it is never the opaque task token or a provider credential and
must never be given to the task. A client supplies one fresh 64-character hex
`X-YHC-Request-Nonce`. Only an authenticated, fully parsed request rejected
before any reservation can receive a receipt. The exact original request bytes,
nonce, sample, protocol, route, model and plan digest are bound together. The
private receipt file and its host-ledger reference must both be durable before
the gateway emits it. Capture faults, upstream errors and ambiguous usage do
not receive this evidence. The operator pins the ledger reference and request
inputs independently and calls
[`verify_stored_receipt`](../../scripts/terminal_bench/no_dispatch.py).
HTTP 402 alone proves nothing. This is a host evidence protocol: native clients
do not verify its HMAC or reconcile their unknown usage from it, and losing the
host key leaves the receipt unverified. Existing unknown reservations remain.

For a new isolated cohort, `FreshBudget.retire_dispatch()` irreversibly retires
the unstarted sample inventory under the same lock as admission. Every started
sample must already be terminal and every call known; pending requests,
unknown usage or uncertain publication block the owner. Retirement records the
exact started/unstarted partition, call inventory, known cost and arithmetic
unused cap. Existing directories cannot be reopened, and neither remaining
claims nor reservations can dispatch afterward. A forked child is rejected
before it can acquire the inherited mutex or perform ledger I/O; closing its
inherited descriptors does not unlock the parent's ownership lock.
[`verify_retirement` and `project_funding`](../../scripts/terminal_bench/cohort_retirement.py)
recompute the proof from independently anchored inputs. An exhaustive funding
projection counts source spending outside those allocations, retired known
cost, full active allocation caps and full historical holds. Duplicate
allocation, cohort, retirement, call and hold identities within that manifest
are rejected. Cross-manifest source deduplication requires an external pinned
funding registry; this read-only projection may be repeated and does not claim
that registry check. This projection performs no
registry write and releases zero funds. Neither the arithmetic remainder nor
retirement verifies native sessions, restores services, grants new spending or
authorizes continuation. Legacy cohort ledgers are rejected, not migrated or
silently reclassified by this helper. The same focused target covers receipts,
partial retirement, conservation and negative paths with no provider calls.

## Persisted Iteration Evidence

`make verify` remains the ordinary full-suite gate. Iteration evidence is an
additional, diff-bound record:

- `make verify-focused` runs the plan-selected focused checks and persists the
  exact result for that diff digest.
- `make verify-merge` accepts only focused evidence for the same digest. On a
  named, clean non-`master` topic branch with no merge or rebase in progress, it
  may explicitly move complete successful focused evidence from the otherwise
  identical pre-commit plan to the new head. It rejects any other plan change
  and never moves failed, blocked, or merge results. It then runs `fmt`,
  rebuilds the plan, and refuses stale focused evidence before running
  applicable merge checks. It promotes sequentially through `merge_verified`
  to `evidence_ready` only when every applicable gate is complete.
- Evidence and bounded per-target logs live under
  `build/iteration/<diff-digest>/`; a pass removes its temporary log.
- The first executed failure is immutable within an attempt: a retry cannot overwrite it. A
  `blocked` placeholder with no execution result may be replaced when that
  target first actually runs.

Explicit environment-recovery attempts and recorded command-budget overrides
are owned by the [verification guide](verification.md#recover-an-environment-blocked-verification-attempt).
They preserve the previous failure and rerun all required checks; they do not
establish the cause of a flaky test or replace defect diagnosis.

`docs-check` is `not_applicable` in iteration evidence when `.reference` is
absent, while `docs-check-ci` still runs. `coverage.json` is an advisory
derived from the test profile; it never becomes a required gate or changes
`evidence_ready`.

Race, PTY, fuzz, live-provider, and Computer Use checks remain separate
evidence classes. They answer different questions and must not be inferred
from focused, merge, or hermetic E2E success.

Boundary checks compare global base/head import-edge sets while reporting
production and test-only edges separately. They reject only newly introduced
forbidden production edges and new package directories below configured flat
roots; existing diagnostics are not a growing exception baseline.

`make verify-deep` selects from `test-fault-injection`, `test-fuzz-deep`,
`test-e2e-deep`, and `test-pty-deep` using the diff's risks. A passing run
is emitted as diagnosis-only evidence and cannot change `evidence_ready`.
Only the first `fail` or required `blocked` result is persisted as the
strict `build/iteration/<diff-digest>/deep-intake.json`; retry cannot replace
it. Unsupported PTY platforms are `not_applicable` and do not hide later
targets.

## Escalation to PTY and Computer Use

Escalate only as far as the remaining claim requires:

```text
typed/runtime state -> package contract -> real process -> PTY bytes/modes
-> Computer Use only for remaining OS/window/pixel claim
```

Computer Use acceptance records the platform and app version, scenario ID,
visible claim, an authorized redacted screenshot, and cleanup result. It is
supplementary and cannot promote a failed or blocked structured gate. Risk
packs such as `make test-e2e` and `make test-pty` remain distinct from the
persisted `make verify-focused -> commit -> make verify-merge` lifecycle.

## Choosing Coverage by Changed Risk

| Changed boundary | Minimum added evidence |
|---|---|
| Query loop, model/tool lifecycle, compact, or cancellation | Contract scenario with ordered events, typed terminal reason, and side-effect assertions |
| Session, transcript, checkpoint, or durable catalog | Corruption and crash-point test, fresh-process resume, and no replay-with-dispatch |
| Permissions, hooks, queues, or ownership handoff | Happy, reject, timeout/cancel, and exactly-once race scenario |
| ACP, MCP, plain, headless, TUI, or child Agent wiring | Shared fixture across every applicable entrypoint; discovery alone is insufficient |
| Parser, Unicode, annotations, or wire encoding | Examples plus round-trip/malformed-input fuzz or property invariant |
| Terminal lifecycle or rendering | Deterministic reducer/golden coverage plus PTY; use Computer Use only for the remaining physical UI claim |
| Performance-sensitive path | Correctness test first, then named benchmark fixture and budget with environment recorded |

## Defect-to-Regression Loop

1. Freeze the symptom: entrypoint, version/tree identity, OS/terminal, expected
   and actual behavior, terminal reason, and a redacted structural trace.
2. Reduce it to one command and one oracle. Preserve a failing artifact only if
   it contains no prompt, credential, private transcript, or machine-specific
   path.
3. Classify the owner: runtime, entrypoint adapter, persistence/replay,
   presentation/terminal, provider, environment, or test oracle.
4. Add the smallest regression that fails for the causal reason. Prefer an
   independent expected trace or side-effect journal over production code
   generating its own expected value.
5. Apply the fix, rerun the reproduction, the matching risk pack, and ordinary
   repository gates. Repeat stress only where deterministic synchronization
   makes repetition meaningful.
6. Record residual boundaries explicitly: compile-only, Unix PTY, physical
   terminal, live provider, or unreproduced environment.

Use [`$defect-investigation`](../../.agents/skills/defect-investigation/SKILL.md)
for the reusable investigation flow, strict pre-sanitized session-shape
aggregation, E2E scenario catalog, and
[blind forward-test cases](../../.agents/skills/defect-investigation/references/forward-test-cases.md).
Historical specialized procedures remain indexed by
[`migration/verification/README.md`](../migration/verification/README.md); they
are evidence recipes, not a second test-strategy owner.

## Cleanup and Evidence Hygiene

- Create repository fixtures and transcripts under test-owned temporary
  directories; always close PTYs, child processes, servers, streams, and file
  descriptors.
- Default session inspection to structured metadata. Do not export or quote raw
  prompts, model responses, environment values, credentials, or transcripts.
- Report the first failing command and seed. Do not turn an unexplained retry
  into a pass or call a cross-build a runtime test.
- A test name, registry entry, package dependency, or coverage percentage is
  supporting evidence only. The observable contract and independent oracle
  decide whether the risk is covered.
