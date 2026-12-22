# Harbor 续跑与成本核对

**Status:** current

**Last verified:** 2026-12-20

> **Ownership:** 核对多次进程调用的预算、分段日志、恢复条件与离线计价。

先保留每次调用的原始用量，再按任务汇总。重启一次 `exec` 会开启新的计量周期。上一段的用量记录用于核账。继续运行前要为新请求单独确认可用额度。

- 只想限制一次请求，见[调用与预算](invocation-limits.md)。
- 需要证明工作区与会话能一起恢复，见[冷恢复步骤](workspace-session-cold-recovery.md)。
- 需要判定得分是否可信，见[隔离评分](benchmark-verification.md)。

[计量与超时](#单次任务的计量与超时) · [分配额度](#给下一段运行单独分配额度) · [续跑条件](#判断上一段能否安全接续) · [离线汇总](#离线汇总与币种换算)

## 单次任务的计量与超时

Harbor continuation metadata retains one ledger per incremental invocation in
`usage.call_ledgers`; `call_ledger_complete` describes history coverage separately
from `usage.complete`. Older logs remain valid without synthesized history.


The [Harbor adapter](../../scripts/terminal_bench/yhc_agent.py) accepts optional
agent arguments `--ak max_provider_calls=30 --ak max_total_tokens=200000`.
For the opt-in evaluation controller's disconnected grading containers and
failure classification, see [Isolated benchmark verification](benchmark-verification.md).

An optional `--ak execution_timeout_sec=1740` passes `--timeout 1740s` to YHC;
choose a duration below Harbor's outer timeout to leave shutdown time. All three
controls default to disabled. Complete usage fills Harbor input,
output and cache counters; partial usage stays in metadata so it cannot be
mistaken for a complete total. Cost remains unset.

On Harbor timeout/cancellation, the adapter checks the invocation PID and Linux
executable identity, sends an interrupt, and allows a bounded shutdown before
Harbor collects logs. The original cancellation still propagates. Settled usage
can survive in the final cancelled result; an interrupted call without usage
remains unknown. Hard kills or failed shutdown can still leave an incomplete
stream, so this is not a durable crash-recovery ledger.

For local Docker running an amd64 task through Rosetta on an arm64 host,
`/proc/PID/exe` can identify the emulator rather than the uploaded YHC binary.
The identity guard then refuses to signal that PID. Keep this guard and set an
explicit internal deadline at least 60 seconds before the outer deadline; for
an outer 1200-second limit, use `--ak execution_timeout_sec=1140`.

An offline
streaming check confirms that the internal deadline preserves completed usage
and marks the unfinished response unknown. It does not establish an actual
bill or make incomplete usage safe for automatic budget continuation.

## 给下一段运行单独分配额度

Budget continuation is opt-in. Supply a JSON list of new finite allowances to
authorize attempts after a budget stop, for example:

```bash
--ak max_provider_calls=30 \
--ak 'continuation_budgets=[{"max_provider_calls":10,"max_total_tokens":200000}]'
```

The initial allowance and every additional allowance apply to one invocation;
the list authorizes additional spending, rather than resetting an overall
financial cap. At least one limit in each grant must be positive. No grants are
configured by default. The adapter only continues after an exit-1
`run_budget_exceeded` result with complete usage and a saved session ID.

For the
pinned Harbor 0.22 Docker backend it also compares every declared Compose
service's container ID, image, start time, PID and restart count before the
first invocation and before each continuation. Missing, stopped, paused,
unhealthy, replaced or restarted services block the next invocation. An
unsupported backend or an unavailable inventory also blocks continuation;
ordinary independent runs do not require this inventory. No configured Docker
healthcheck is reported as `not_configured`, without claiming application
health was verified.

It runs
`exec --resume` in the same environment with existing files and conversation
history. Unknown usage, cancellation, other errors and exhausted grants stop
the run. The overall configured execution timeout and Harbor timeout do not
restart. Session recovery preserves completed tool history; the model can still
choose to repeat an action, so continuation is an opportunity to finish, not a
guarantee of zero repeated work or eventual reward.

Prior streams and stderr are archived as `yhc.segment-0000.*`, etc.;
`yhc.jsonl` is the latest segment. Harbor metadata contains per-segment usage
and the aggregate across segments. Missing segment usage makes the total
unknown; it never becomes zero. The continuation list must be supplied before
the trial starts. Once Harbor has deleted the environment, this adapter cannot
restore the entire workspace from a session ID alone. A resumed trial also has
different allowances and must be reported separately from a fresh baseline.

## 判断上一段能否安全接续

Harbor metadata under `yhc.recovery` separates a live continuation check from
cold recovery after teardown. The check is a point-in-time observation of the
declared containers, not a memory snapshot or a future authorization. It cannot
detect an application restarting inside an unchanged container, discover
external state owners, or freeze time while the agent is stopped. An unknown
usage receipt still blocks spending even if the entire environment remains
alive. No diagnostic or saved file authorizes another request.

| State | What currently survives | Cold recovery boundary |
|---|---|---|
| YHC conversation and tool history | Native session files; `exec --resume` loads them in the existing workspace | An archived file or session ID alone does not prove a fresh environment can load it |
| Workspace and file-backed data | Captured files can be retained; an explicit copy can restore known files | There is no automatic complete-environment restore entrypoint |
| Sidecar process memory and background processes | Continue only while those processes remain alive | Container stop/restart loses RAM; retained container files do not restore it |
| Logical clocks and wall time | Live services keep advancing their own clocks | No generic clock checkpoint, pause or rebase is implemented |
| External side effects | Require their own durable state and reconciliation | Conversation replay cannot roll back or deduplicate arbitrary external actions |

[`recovery`](../../scripts/terminal_bench/recovery.py) can assess an existing
capture on a POSIX host without starting it or modifying its files. Supply a new host-owned
output path outside the task's writable mounts:

```bash
mkdir -m 700 /path/to/private-recovery-reports
python -m scripts.terminal_bench.recovery /path/to/checkpoint-manifest.json \
  --inspect-docker --output /path/to/private-recovery-reports/assessment.json
```

`--inspect-docker` only inspects the manifest's owned container handles; it
does not establish complete service discovery. Omit it for a file-only check.
The output parent must be private, owned by the caller, and use a real path
without symbolic-link traversal.

The caller must still keep it outside task
mounts; file permissions alone do not protect a file inside a writable mount.
The report verifies the archive digest when available, distinguishes retained
files from verified restoration, and reports `can_resume: false`. A legacy
`capture: complete` or `retained_environment_required: false` never overrides
this boundary.

The [cooperative service cold recovery](service-cold-recovery.md) operator
entrypoint supports explicit service exports, independent probes and logical
clock restoration. It does not upgrade these legacy captures or authorize an
agent continuation. The original file-only two-service fixture in
[`test_recovery_docker`](../../scripts/terminal_bench/test_recovery_docker.py)
actually reconstructs a file-backed SQLite service and probes its data, RAM
and clock generation separately. Its successful file copy does not establish
restoration support for arbitrary benchmark services.

For a new DeepSeek stream failure, inspect the admitted call's `diagnostics`
in the final native JSONL result or Harbor usage metadata. The fields separate
HTTP status, request/response ID hashes, transport phase, validated event
sequence, body bytes, terminal presence and authoritative usage.

Cancellation,
deadline, transport error and clean EOF without a terminal event have distinct
categories. They describe the configured HTTP hop and do not identify the
physical cause of a proxy or upstream reset. An absent diagnostic means the
adapter did not supply it; it never means a successful or zero-cost request.

## 离线汇总与币种换算

For offline cost reports, use
[`report_costs`](../../scripts/terminal_bench/report_costs.py) with existing
statistics and explicit dated rate cards. It groups successful trials
separately, counts each unique trial once, preserves unknown/lower-bound usage,
and keeps bills distinct from price scenarios:

```bash
python -m scripts.terminal_bench.report_costs \
  --statistics build/experiment/statistics.json \
  --rates build/experiment/rates.json --output build/experiment/costs.json
```

A rate card has `name`, `currency`, `as_of`, `source`, and `models`, keyed by
the experiment's explicitly recorded `manifest.model_request`. Each model has
`cached_input_per_million`, `uncached_input_per_million`, and
`output_per_million`. Statistics are trial rows with unique `trial_path`,
`manifest`, `reward` and `usage`, as emitted by the experiment summarizer.

Historical recovered subsets use `partial_usage_lower_bound` with
`complete=false` and `totals`. When continuation records are missing, `totals`
retains validated usage and native cost receipts from the available segments.
Their known native estimates remain separate by currency and explicitly
incomplete; a missing segment is not a zero-cost segment.

Older token-only
subsets cannot supply a native estimate. Cache and thinking subsets are not
charged twice.
No rate is guessed for an unlisted model, and `actual_billed_cost` stays null.
Choose the rate card in the account's settlement currency: providers can publish
independent CNY and USD prices, so their ratio is not a foreign-exchange rate.
The optional `--settlement-currency CNY` records the explicitly checked account
currency and identifies matching cards. This offline command does not access
the account or verify that declaration. There is no default USD conversion.

For a separate display view, add `--display-currency USD --fx fx.json`. An FX
snapshot has `base`, `quote`, `rate`, `as_of` (ISO date/time), and `source`;
`rate` means one unit of `base` buys that many units of `quote`. For example,
`{"base":"CNY","quote":"USD","rate":"0.14","as_of":"2026-10-03","source":"example fixture"}`
illustrates the schema, not a current exchange rate.

The report preserves the
original price scenarios and adds `converted_estimates`, including the exact
snapshot used. It permits inversion of an explicitly supplied pair, rejects
duplicate or conflicting pairs, and never chains rates or infers missing ones.
Missing FX leaves the converted amount unknown.

Each report freezes its supplied
rate; a later revaluation requires a new output file, so currency fluctuations
cannot silently rewrite historical estimates. Unknown and lower-bound usage
remain unknown and lower-bound after conversion. These views do not implement
a currency spending cap or reconstruct provider invoices.

The CLI checks each trial's Harbor `result.json` for continuation history, so
an older summarizer's latest-segment-only usage cannot undercount the run.
Continuation preserves every segment's model routes. Route `model` values are
configured profile names, not resolved vendor model IDs. Mixed or unknown
profiles, or missing routes in a partly described continuation, remain unpriced.

Older usage without any route fields
retains the explicit experiment-model assumption; a single-model estimate assumes the
experiment's recorded model applies to all counted calls and does not prove
the provider's resolved model identity.
This is a supplied-cohort estimate; it does not read the account's bill,
automatically infer historical prices/time bands, or enforce a currency limit.
