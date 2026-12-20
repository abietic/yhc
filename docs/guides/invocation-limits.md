# 为 exec 限制调用、时间和估算费用

**Status:** current

**Last verified:** 2026-12-20

> **Ownership:** 解释单次调用的准入、在途请求、预留与用量缺失。

一条任务可能触发多次模型请求。调用次数、耗时、token 和费用各自回答不同的问题。先用[脚本示例](automation.md)确认能识别退出码，再增加约束。

| 要限制的对象 | 参数 | 到达限制时 |
|---|---|---|
| 主任务和子任务的请求次数 | `--max-provider-calls` | 拒绝超出额度的下一次调用 |
| 已上报的 token 总量 | `--max-total-tokens` | 达到阈值后不再接纳新调用，已发出的响应仍可能超出阈值 |
| 查询运行时间 | `--timeout` | 到期请求取消，清理仍需要时间 |
| 按价格表估算的费用 | `--price-card` 与 `--max-estimated-cost` | 默认依据已有估算停止，严格预留另有前提 |

## 调用次数与 token

After engine execution, ordinary `exec` reports current-invocation usage: JSON and the final
JSONL `result` contain `usage`; text mode prints a numeric summary on stderr.
Resuming a session starts a fresh counter. TUI, plain mode, ACP, and `goal run`
do not automatically enable this invocation collector.

Both budget controls are **off by default** (`0`). Enable either or both:

```bash
yhc exec "inspect the failing tests" --output-format json \
  --max-provider-calls 30 --max-total-tokens 200000
```

`--max-provider-calls` limits admitted YHC provider calls across the main loop,
children, compaction, retries/fallbacks, WebFetch AI and engine-owned auxiliary
calls. Reservations proven not dispatched are refunded. This counts YHC client
entries, not HTTP attempts hidden inside a third-party SDK, external hook/MCP
traffic, or a currency amount.

`--max-total-tokens` checks accumulated provider-reported tokens before admitting
the next call. The last response and concurrent in-flight calls can exceed the
threshold; it is not a strict token reservation or spending cap. Missing,
invalid, or ambiguous usage prevents further calls only when this token control
is enabled. With both controls off, usage collection preserves existing retry
and fallback behavior. Opaque custom permission reviewers are skipped while
limits apply; statistics-only runs mark their coverage incomplete.

Main/child model requests include explicitly enabled invocation limits in a
fixed policy block before conversation history. It describes total limits,
including usage already consumed by children and auxiliary calls; it does not
claim they are remaining allowances. Live counters stay in usage reporting so
they cannot rewrite the cached request prefix each round. The policy is not
saved as conversation history. Admission checks remain authoritative.

## 超时与取消

`yhc exec --timeout 29m` optionally cancels the query after that duration,
including its active child/tool/provider contexts. The timer starts after provider configuration,
before engine initialization, resume and query submission; zero (the default)
disables it.
An earlier caller deadline still wins.

The explicit invocation deadline survives
child foreground/background detachment and child continuation with fresh
contexts; ordinary parent cancellation leases
retain their existing behavior. With an invocation collector, enforced
context deadlines are included as an absolute UTC cutoff in the model's policy,
instead of a changing countdown.

The policy asks
for targeted verification and honest reporting of unfinished work; it cannot
guarantee the model will finish early. Cancellation uses the existing exit
`130` path and settles available usage; shutdown/logging can take additional
time, so leave a margin before an external container kill deadline.

## 费用阈值与发送前预留

For native currency estimates, pass `--price-card public-prices.json`.
Add `--max-estimated-cost 1.50` to stop new calls once the reported estimate
reaches that amount in the card's currency; this option defaults to disabled.
In-flight responses can exceed this stopping threshold.

The public price-card
schema, exact route-selector matching, incomplete-cost behavior and explicit
Harbor continuation grants are owned by
[budgets and limits](../architecture/runtime/budgets-and-limits.md#native-currency-estimates-and-stopping-threshold).
A price card records an estimate; it does not read the provider's account bill.

For a conservative pre-dispatch ceiling on that estimate, add
`--reserve-cost-before-dispatch --max-output-tokens-per-call 16384` alongside a
positive `--max-estimated-cost`. This optional mode is off by default. The card
must declare `window: "upper_bound"` and an explicit `api_model` for every route.
Currently only the built-in local DeepSeek adapter supports this mode.

Each
request reserves the full supported context capacity at the higher input rate
plus the output bound before dispatch; known usage refunds the difference.
Consequently a call can be denied while some budget remains. Unknown response
cost retains the reservation and stops retries. This controls the declared
estimate, not the provider's invoice or external tool charges.

A rejected admission returns exit `1` with `error.code=run_budget_exceeded`.
`usage.budget_stop_cause` distinguishes `provider_calls`, `total_tokens`,
`estimated_cost_threshold`, and `estimated_cost_reservation`. A reservation
denial can occur while money remains because the next full bound cannot fit.
Incomplete usage under a token or monetary threshold, or missing required pricing,
returns `run_usage_unknown`. Cancellation
retains exit `130`. Reaching a threshold in a successful final answer does not
itself turn success into failure; the next admission is the enforcement point.

`usage` contains input/output/total tokens, cached input, reasoning output,
known/unknown/in-flight calls, denied calls, and breakdowns by model, source,
role, and effort. `total_tokens` is at least input plus output. Cached input and
reasoning output are subsets, never added again.

Missing usage is **unknown**,
not zero: totals are partial when `complete=false`. Cache and reasoning details
are those supplied by the adapter; an omitted detail cannot prove that no
caching or thinking occurred. `provider_duration_ms` sums call lifetimes and
may exceed invocation `elapsed_ms` when calls overlap. No price is inferred.

## 退出后如何核账

A forced process kill may prevent the final summary from being written.
Opt-in [invocation usage checkpoints](invocation-usage-checkpoints.md) retain
admission and settlement records for inspection from a new process; they do
not grant automatic continuation or reuse the previous budget.

`usage.call_ledger` adds up to 1,024 individual admission records per invocation:
model/provider labels, source/role/effort, attempt/retry indices, timing,
settlement state, and known cached/uncached input plus output/thinking tokens.
`dropped_records` reports omitted details; aggregate totals still include those
calls. Unsettled/unknown/released records have null tokens.

`resolved_model` is
observed from supported typed response metadata and otherwise says `unknown`.
`cache_write_prompt_tokens` is a subset of input, paired with
`cache_write_reported_calls` in invocation and route totals. A per-call write
counter is omitted when unreported and can explicitly be zero. `cache_ttl` is
included only when supported typed response metadata actually reports it;
request settings do not supply it.

This adds no separate write-token price.
The [invocation usage contract](../architecture/runtime/budgets-and-limits.md#invocation-usage-and-per-call-history)
explains identity, privacy, truncation, and supported entrypoint boundaries.

The collector is invocation-local and distinct from durable Goal accounting.
Embedded consumers can explicitly share `QueryEngineConfig.RunUsage`;
existing Goal accounting remains authoritative and fails closed independently.
See [`RunUsage`](../../engine/execution/run_usage.go),
[provider admission](../../engine/execution/provider_usage.go), and
[headless composition](../../cmd/yhc/cmd/headless.go).

要汇总多段运行或处理评测环境的超时，见 [Harbor 续跑与成本报告](benchmark-accounting.md)。
