# 离线校准、计量与产物诊断

**Status:** current

**Last verified:** 2026-12-23

> **Ownership:** 解释测试能发现哪些缺陷，以及如何复核一次已结束评测的计量、评分和文件。

等日志停止写入并封存后再开始校准，避免把半条记录当作一次失败。保留原始数据在本地，分享时仅使用脱敏摘要。运行下列命令前，根据各节说明准备测试数据、镜像或已有记录。

| 需要做的判断 | 入口 |
|---|---|
| 测试能否识别一处刻意引入的错误 | [离线校准](#校准离线验证数据) |
| 两次运行是否可以比较 | [对照报告](#排查离线评测故障) · [轨迹与用量](#轨迹用量和预算读回) |
| 分数来自哪个输入 | [独立评分](scoring.md#验证独立评分) · [文件副本](#检查上传文件与容器副本) |
| 何时应该停止新的调用 | [批次预算](gateway.md#为新一批任务设置预算) · [流式失败](gateway.md#处理流式请求失败) |

例如，评分报告缺少一笔调用时，先核对[网关记录](gateway.md#跟踪网关里的单次调用)，再核对关闭回执。证据缺失时保留未知值。

## 校准离线验证数据

在仓库根目录运行以下命令。它们只运行仓库提供的可信实现，使用 `-race` 检查评分程序能否识别已知缺陷。不会向模型提问。可按名称只选其中一组，每组预留四分钟。

```sh
scripts/go-cache env EINO_VERIFICATION_CALIBRATION=1 go test ./scripts/evaluation \
  -run '^Test(KeyedStore|BoundedMap)VerificationCalibration$' -count=1 -v -timeout=8m
```

| 测试数据 | 应通过的实现 | 要抓住的失败 |
|---|---|---|
| [`keyed-store-v1`](../../../scripts/evaluation/verification_fixture_test.go) | 独立编写的互斥锁、通道与快照读取实现 | 初始错误实现及 11 个单点变体。只看最终状态会漏掉粗粒度串行化。还要看不同键能否推进、同键更新是否互斥、字节切片隔离，以及 panic 后的回滚与释放 |
| [`bounded-map-v1`](../../../scripts/evaluation/batch_verification_test.go) | 工作池和信号量实现 | 初始串行版本通过公开示例却不满足并发要求。还要识别无界并行、按完成顺序输出、遗漏取消或等待、丢失错误和修改输入 |

键值测试在变换被阻塞时观察另一键是否仍能推进，检查未提交更改是否外泄。同键读取可以等待，也可以返回上一版。确认更新使用 `testing/synctest` 与阻塞回调。部分可见性和互斥检查使用 200 ms 观察窗口，不能穷尽调度。并发映射用通道和测试时钟划分阶段，已启动的回调仍要配合取消。

编译失败、缺失测试事件、中断和输出被截断都算证据不全。独立评测工作区只能包含 `task.md` 与 `fixture/`，将 `controls/` 和 `grader/` 放在外面。这套运行器不隔离任意提交的代码。通过校准不会给出 YHC 的解题分数，`eval-baseline` 另有自己的场景。

## 排查离线评测故障

The local operator-artifact adapters in
[`compare_runs.py`](../../../scripts/terminal_bench/compare_runs.py) compare DSH and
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
these recovered values.

An unstarted plan has no reward. Synthetic preflight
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
or incomplete native evidence produces no breakdown.

The operator outcome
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

## 轨迹、用量和预算读回

The optional `--reference-trajectory` reads local ATIF v1.7 counters separately
from native runs. Thinking comes from explicit `thinking_tokens` or
`reasoning_tokens` in each step's `metrics.extra.output_tokens_details`. A step
counts once regardless of its tool calls. Copied context and deterministic
zero-inference steps are excluded.

The reader counts Claude Code synthetic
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

`collect_tool_feedback` in [`tool_feedback.py`](../../../scripts/terminal_bench/tool_feedback.py)
counts tool requests from complete captured Responses or Messages replies,
including child replies absent from the parent's native event stream. It reports
emitted requests separately from native terminal receipts; neither proves a tool's
side effects.

Missing, unknown, or truncated replies keep inventory incomplete.
Observed read guard counts for YHC Edit and Write bind a unique captured tool
call to a native failed terminal and the matching first later text result in a
digest-verified upstream request. They are lower bounds.

The exact Edit
rejection count requires a complete Edit inventory with unique native terminals
and confirmed read guard feedback for every failed Edit. Unclassified failures
leave the exact count unavailable. Custom tool names are grouped as `other`.
Arguments, output, and error text are excluded from the report.

## 检查消息前缀与缓存变化

[`prefix_audit.py`](../../../scripts/terminal_bench/prefix_audit.py) reads captured
request JSON only from the explicitly supplied wire directory:

```bash
python3 -m scripts.terminal_bench.prefix_audit \
  --wire "$WIRE_ROOT" --output build/evaluation/prefix-audit.json
```

It distinguishes append-only message history, changes to static instructions or
tool definitions, and JSON representation differences. A missing request body
or a mismatch with the ledger's `body_sha256` breaks adjacency. Older captures
without that field still support structural comparisons.

The report marks a
comparison as digest-verified only when both captures matched their ledger
digests. Usage counters come from the ledger and have separate coverage.
Provider tokenization and cache keys are outside this audit's scope. Reports
export identifiers, counters, structural positions, and digests.
Keep raw input artifacts private. Both commands refuse to replace existing
reports and make no network, model, funding, or agent-dispatch calls.

## 检查上传文件与容器副本

`attest_docker_artifact` in
[`artifact_integrity.py`](../../../scripts/terminal_bench/artifact_integrity.py)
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

## 核对主服务与附属服务产物

For closed main-service captures, `verify_artifacts` in
[`artifact_closeout.py`](../../../scripts/terminal_bench/artifact_closeout.py)
compares declared file and directory trees with the native archive and the
exact verifier session's upload projections. It checks directory structure as
well as file sizes and hashes, including empty directories.

Missing outputs
require independent archive absence inside the captured workspace; a failed
collection alone is insufficient. Present declared outputs outside that workspace
still require the full archive/collection/upload byte chain. Duplicate or non-canonical archive paths,
links in declared trees, mismatched projections and extra target entries are
rejected. A caller accepting reward one must separately reject missing outputs.

Declarations may also be JSON objects with `source` and `exclude`. Call
`artifact_sources` before dispatch to validate supported declarations and obtain
capture paths; retain the original declarations in the checkpoint. The closeout
binds their digest and projects the full immutable archive through the exclusion
rules before comparing collected and uploaded bytes.

Directory exclusions use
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

## 检查 Harbor 进程回收

The pinned Harbor adapter in
[`harbor_trial.py`](../../../scripts/terminal_bench/harbor_trial.py) reaps its managed
local buffered-output client before propagating collection failure or external
cancellation. Repeated cancellation cannot skip that cleanup. Termination keeps
Harbor's five-second grace and bounds the remaining join; unverified cleanup
raises `managed_client_cleanup_unverified`.

This does not attest or terminate a
remote command, its descendants, or the container; their owners still control
teardown and recovery admission. A verifier timeout remains a grading failure,
even if its script had already written reward zero.

Use a Python environment with the pinned
[`requirements.txt`](../../../scripts/terminal_bench/requirements.txt) for the
adapter tests. The process regressions use trusted POSIX fixtures and readiness
barriers, without Docker or model calls. The separate opt-in Docker suite also
checks a real timed-out verifier and the managed client's terminal status:

```bash
"$HARBOR_PYTHON" -m unittest scripts.terminal_bench.test_harbor_trial scripts.terminal_bench.test_harbor_clients
YHC_BENCH_DOCKER_TEST=1 YHC_BENCH_CACHED_IMAGE="$CACHED_LINUX_IMAGE_ID" \
  "$HARBOR_PYTHON" -m unittest scripts.terminal_bench.test_harbor_trial_docker
```
