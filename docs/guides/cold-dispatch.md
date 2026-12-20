# 在冷恢复后显式启动新请求

**Status:** current

**Last verified:** 2026-12-20

> **Ownership:** 为评测调度器分配新额度，恢复文件读取保护，并执行一次受限的续接。

先按[工作区冷恢复](workspace-session-cold-recovery.md)核对捕获身份、工作区、会话和结算。任一证明缺失就停止，不要把旧额度重新投入运行。这里的命令会发出新请求，可能产生费用。

| 在哪里发起 | 检查项 |
|---|---|
| 单个可信的恢复环境 | [文件读取保护与新请求](#restore-file-guards-and-explicitly-dispatch-a-new-turn) |
| 评测启动器 | [调度参数](#dispatch-through-the-benchmark-recovery-launcher) |
| 多个会话共享预算 | [跨会话准入](#admit-spending-across-sessions) |
| 需要宿主中转 | [选择网关](#opt-in-to-the-host-gateway-transport) |

## Restore file guards and explicitly dispatch a new turn

Add `--capture-read-guards` to the source `yhc exec --output-format json`
invocation. It creates an isolated guard owner and emits `read_guards` in the
terminal JSON. `complete: true` means the saved hashes still match actual
file-tool observations. A failed capture reports `complete: false`; it preserves
the ordinary result and accounting but cannot supply a cold handoff. Old
captures without this field cannot be upgraded by guessing read credit.

After restoring the v2 bundle, the trusted host can call
[`cold_tool_handoff`](../../scripts/terminal_bench/paused_recovery.py) with the
anchored operator record, current native proof, retained checkpoint and original
ordered history. It repeats the joint checks and prepares a bounded handoff
object; it does not start execution or authorize spending. Serialize it into a
private host-owned regular file in a private directory and independently retain
the SHA-256 of those exact file bytes. Transfer it through the trusted control
channel, outside the task's editable inputs.

The host still owns cumulative usage, fresh service/clock and workspace proofs,
the immutable image, route/configuration identity and a separate finite spending
authorization. The CLI handoff verifies the exact native state and source
invocation checkpoint; it does not replace these host-level gates. Do not build
this input from task-authored JSON or treat its checksum as authentication of
an untrusted launcher.

An explicitly approved new turn can then use this shape; replace the uppercase
identifiers and paths with checked inputs, including the separately authorized
limit in the current price card's native currency:

```bash
yhc exec "Continue the saved task." --resume SESSION_ID \
  --output-format json \
  --cold-tool-handoff /private/control/handoff.json \
  --cold-tool-handoff-sha256 HANDOFF_FILE_SHA256 \
  --usage-checkpoint-dir /workspace/.yhc/usage-checkpoints/NEW_INVOCATION \
  --timeout 900s --max-provider-calls 20 \
  --price-card /private/control/current-prices.json \
  --reserve-cost-before-dispatch --max-output-tokens-per-call 16384 \
  --max-estimated-cost NEW_NATIVE_CURRENCY_LIMIT
```

Capture and cold handoff currently require JSON output; JSONL/TUI and automatic
benchmark dispatch are not integrated. The operator launcher below is a separate
explicit operation. These options are off by default. Normal
resume and default budget behavior are unchanged. The cold path requires an
explicit resume, a fresh checkpoint namespace, finite timeout/call limits and
cost reservation; it never imports old limits or reopens the old writer.

Before the shared agent traversal starts, the CLI reads the handoff against its
external digest, validates the actual closed source checkpoint, checks loaded
native state and recreates file read credit against current bytes. The
source-invocation lock and existing-claim check precede native resume; an
exclusive claim is fsynced under `.yhc/cold-dispatch-claims/` before dispatch.

Changing JSON whitespace or choosing another new usage segment cannot reopen
that source claim. Failures after the claim, including route-revision rejection,
denied reservation or process death, keep it consumed. Preserve the records and
reconcile explicitly; do not delete claims to retry automatically.

`cold_recovery` in the terminal result identifies the exact old and new segments,
native digest, retained guard count, optional invalidated guard count and consumed
claim. Its scope is file-tool
state restoration for an **explicit new user turn**, not resumption of an old
Graph frame or tool replay. New usage is counted in the new invocation. The
source checkpoint and earlier history remain unchanged, and original component
receipts continue to report `can_resume_agent: false`.

## Dispatch through the benchmark recovery launcher

[`ColdBenchmarkLauncher.dispatch`](../../scripts/terminal_bench/cold_dispatch.py)
connects a restored v2 bundle to the same production JSON CLI handoff. Capture
and restore still start no Agent. The launcher starts at most one explicit new
turn per source invocation; it neither loops through grants nor changes the
solver. The ordinary Harbor adapter continues to require same-live-runtime
continuity. Historical sealed batches and legacy retained containers do not
gain this capability.

Before dispatch, the launcher reloads the anchored bundle and private restore
claim/receipt. It checks the current workspace generation and complete file
tree, performs a fresh native load and closed-checkpoint inspection, and
re-probes every cooperative service's state, process identity and advancing
clock. The activation epoch and service instances must match the original
host claim. Older receipts without those observations are blocked. Observation
timestamps may change; container/process/image/storage identity may not.

The operator must provide a private, independently anchored JSON grant with
exactly the fields accepted by `validate_grant`:

| Fields | Required meaning |
|---|---|
| `version`, `scope` | `1`, `benchmark-cold-dispatch-v1` |
| `dispatch_id` | Fresh canonical UUID; also names the fresh checkpoint namespace |
| `bundle_sha256`, `attempt_id` | The original bundle digest and exact completed restore attempt |
| `usage_history_sha256` | Canonical digest of the complete original ordered history |
| `expires_unix` | Integer UTC epoch seconds; enough validity for the entire new timeout |
| `currency`, `max_cumulative_estimated_cost` | Native currency and cumulative Session envelope, including historical estimates |
| `binary_sha256` | Independently verified immutable `/opt/yhc/yhc` artifact |
| `price_card` | Full current upper-bound card, with explicit API models and the same native currency |
| `route` | Exactly `provider`, `model`, `base_url`; the existing native route guard also applies |
| `tools` | Explicit list of tool names; an empty list keeps CLI defaults |
| `limits` | Exactly `max_provider_calls`, `max_total_tokens`, `max_output_tokens_per_call`, `max_estimated_cost`, `timeout_sec` |

The grant digest uses the same canonical encoding as the bundle digest,
not a SHA of arbitrary JSON whitespace. Obtain it from the trusted authorizer;
hashing task-authored JSON does not turn it into permission. Calls must be
1–200, output tokens 1–65536, and timeout 1–900 seconds. A zero total-token
threshold disables only that threshold. The new cost cap must be positive.

The current keeper protocol requires Docker `network_mode: none`. Before any
native probe, source claim or cohort allocation, `validate_gateway_transport`
therefore requires a literal loopback IP in `route.base_url`, HTTP(S), and a
valid port (1–65535 when explicit). Host/external addresses, DNS names including
`localhost`, scoped or IPv4-mapped IPv6 and ambiguous shorthand addresses are blocked without
DNS lookup or a connection attempt.

The optional host transport below adds a
bounded pipe while keeping this network profile; without it the route must
already be reachable inside the isolated container. Neither choice proves real
gateway account coverage or provides a spending grant.

The optional [host-pipe fixture](../../scripts/terminal_bench/test_host_gateway_pipe_docker.py)
keeps an independent synthetic-only byte-channel calibration. Its immutable
[test helper](../../scripts/terminal_bench/testdata/host_gateway_pipe.py) forwards
opaque JSON request and response-body bytes over bounded, nonce-bound standard
input/output frames to an
owned host-loopback fake provider.

It supports only a literal synthetic
credential, the fixture's Responses path and fixed headers; it reconstructs
HTTP framing rather than preserving every HTTP header. It performs no DNS,
proxy lookup,
redirect following or automatic retry. An absolute deadline also bounds slow
headers; frame, request and response sizes are capped. It verifies byte counts,
checksums and request sequence, without interpreting provider usage.

The fixture inserts the bridge only after production cohort admission, then
removes it before the workspace's post-dispatch process inventory. It exercises
actual native pause/destroy/restore/dispatch, read guards and closed cumulative
usage. The host checks each real CLI admission checkpoint and the cohort claim
before replying.

A truncated HTTP stream must retain unknown usage and the
full new cohort allocation; a denied shared budget must start no bridge or
request. User-file progress and cooperative service state are checked again.
A helper that exits during startup must be reaped with closed pipes and no
relay thread, while the consumed claim and complete allocation remain retained
and the owned workspace is quarantined with its data volume intact.

This original fixture remains test-only. The separate operator transport below
uses the production launcher and keeper. Successful byte transfer grants neither
resume authority nor spending authority and is not provider-usage closure.
Real funding/account coverage and provider billing closure remain separate
unverified requirements. Do not use the fixture helper for paid traffic.

A loopback address is only a necessary transport condition. It does not prove
that a trusted gateway is ready or grant spending permission. The independently
anchored grant, token, joined restore proof and budget gates still apply.
Historical grants and closed cohort usage retain their original route metadata;
the new-dispatch transport policy does not rewrite or invalidate their ledger
replay.

All historical usage must be complete, uniquely identified and free of retained
or outstanding reservations. The launcher adds its known native estimates
without rewriting earlier rows, then reserves the full new cap inside the
cumulative envelope. Different currencies are blocked; no exchange rate is
guessed.

The launcher additionally requires the shared cohort ledger below.
Neither envelope is an account balance or an invoice. A funding controller must
still check account coverage, price freshness and the gateway's per-request
reservation policy, then provide an opaque gateway token. The launcher reads
only `YHC_BENCH_GATEWAY_TOKEN`; it does not fall back to host provider keys.

### Admit spending across Sessions

[`CohortAdmission`](../../scripts/terminal_bench/cohort_admission.py) owns a
private host ledger outside every task mount. The trusted authorizer supplies
one plan and its independent canonical digest. Its exact schema is:

| Field | Meaning |
|---|---|
| `version`, `scope` | `1`, `benchmark-cohort-admission-v1` |
| `cohort_id`, `currency` | The captured cohort UUID and one native settlement currency |
| `max_estimated_cost`, `expires_unix` | Shared positive decimal ceiling and UTC expiry covering the entire new timeout |
| `sessions` | 1–128 objects, each with exactly `session_id`, `max_estimated_cost`, `usage_history` |
| `external_reservations` | Up to 128 objects with exactly `reservation_id` (UUID), positive `amount`, and `state` (`outstanding` or `retained`) |

Each Session history uses the complete ordered history format above. Invocation
and call UUIDs must be unique across the entire inventory. Every Session's grant
must fit both its plan ceiling and the shared ceiling. The plan attests the
supplied cohort inventory; it cannot discover omitted spending or operations
through another launcher. Keep all work against this budget on this single
ledger. Never clone, rewind, delete or initialize another ledger to represent
the same funds. The host operator and independent anchors remain trusted.

Initialize once, using the authorizer's private plan, then reuse the exact
ledger path and digest for every participating Session:

```bash
python3 -m scripts.terminal_bench.cohort_admission init \
  --plan /absolute/private-control-dir/cohort-plan.json \
  --plan-sha256 COHORT_PLAN_CANONICAL_SHA256 \
  --ledger-dir /absolute/private-control-dir/cohort-ledger

python3 -m scripts.terminal_bench.cohort_admission inspect \
  --plan-sha256 COHORT_PLAN_CANONICAL_SHA256 \
  --ledger-dir /absolute/private-control-dir/cohort-ledger
```

Initialization requires a new directory and never resets an existing ledger.
An imported incomplete history or external hold is conserved and blocks all
new dispatch. Mixed currencies, stale/reset histories, unknown Sessions, reused
source/dispatch identities, and unverified accounting are also blocked. There
is no automatic migration, hold release, top-up or retry command.

One nonblocking POSIX lock spans the whole dispatch, so this entrypoint runs
one Session per cohort at a time. A competing process fails before native
probes. With verified accounting, the gate requires enough headroom for the
**full new cost cap**, counting every Session's known estimates and all holds.
Insufficient funds leave the journal, histories and workspace progress intact;
no source claim is consumed. A checked admission is repeated immediately before
the durable reservation and single-use dispatch claim.

The append-only, hash-chained journal syncs a high-water intent, event and
directory before acknowledging a reservation. Missing, changed, torn or
unsealed files fail closed. After execution, the launcher reconciles the actual
checkpoint and terminal usage again before replacing that reservation with the
new verified cost. Unused allocation becomes available to other Sessions.

Unknown/partial accounting, a crash or a failed settlement retains the full
allocation; any verified partial cost is counted within it, never added twice.
An abandoned reservation is retained on restart even when its process lock has
disappeared. Existing closed history rows remain unchanged. Explicit inspection
reports known estimates, outstanding/retained amounts, total exposure and the
updated per-Session histories; it authorizes no new call.

With a checked grant and token in the operator environment, use the target's
service project/definition and the original capture identity:

```bash
python3 -m scripts.terminal_bench.recovery_bundle dispatch \
  --service-contract /absolute/private-dir/service-contract.json \
  --service-definition /absolute/private-dir/target-services.json \
  --service-project target-project \
  --service-snapshot /absolute/private-dir/service-snapshot \
  --workspace-container TARGET_CONTAINER_ID --cwd /workspace \
  --cohort-id COHORT_UUID --attempt-id ATTEMPT_UUID \
  --snapshot /absolute/private-dir/bundle --bundle-sha256 BUNDLE_SHA256 \
  --dispatch-grant /absolute/private-control-dir/grant.json \
  --dispatch-grant-sha256 GRANT_CANONICAL_SHA256 \
  --cohort-ledger /absolute/private-control-dir/cohort-ledger \
  --cohort-plan-sha256 COHORT_PLAN_CANONICAL_SHA256 \
  --control-dir /absolute/private-control-dir
```

A host source-invocation lock precedes native probes. The launcher syncs its
single-use claim, complete original history and new exposure before dispatch.
The immutable container helper rechecks the tree and binary, passes the opaque
token through process memory, and starts the existing CLI with a new checkpoint
namespace. The Go handoff independently revalidates native/accounting/file
guards and consumes its own source claim. No task executable runs on the host.

The host retains an observation and reconciles the actual new checkpoint with
the terminal result before appending its invocation to cumulative history.
The container reader caps stdout at 8 MiB and stderr at 8 KiB while the child
runs. Output overflow, deadline or pipe failure kills the owned process group,
including pipe-holding descendants after the leader exits.

A transport failure
or leftover process also quarantines the exact owned workspace and confirms it
stopped before returning. This container boundary covers descendants that leave
the original process group. Admission and quarantine require the explicit
Docker restart policy `no`; missing policy evidence is blocked.

These
failures cannot produce a completion receipt; the data volume and claim remain.
Unknown usage, an open checkpoint, a transport failure, changed route or denied
reservation cannot reopen a consumed claim. Preserve the journal and new
checkpoint for explicit reconciliation. A successful receipt authorizes no
later retry; `automatic_paid_resume` remains false.

Budget exhaustion preserves progress but does not itself prove another cold
handoff is possible: the next source must still satisfy the supported paused
Session, tool, service, clock and closed-usage contract. Unsupported states stay
blocked even when funds remain. A source claim cannot be reopened with a new
grant or a different control directory; the shared ledger also remembers it.

This remains the explicitly cooperative, isolated keeper protocol above.
Service/workspace observations are point-in-time checks within that closed
world, not transactions against arbitrary external host actors. Network or
environment transitions, unsupported tool/process state and ordinary Harbor
cold recovery remain blocked. Offline fixtures exercise synthetic loopback
providers; they prove no paid gateway or model capability.

### Opt in to the host gateway transport

The optional
[`HostGatewayTransport`](../../scripts/terminal_bench/host_gateway_transport.py)
connects the existing CLI to a trusted host-owned HTTP gateway through the
keeper RPC's standard input/output. It is disabled when its two options are
absent. It currently supports the DeepSeek Responses route, an explicit numeric
loopback HTTP endpoint on both sides, and the captured native route/token
identity.

DNS, proxies, redirects, other API protocols and network-profile
changes remain unsupported. The gateway owns provider credentials, account
coverage and its reservation policy; this transport reads no provider key and
implements no replacement budget or billing system.

Before capture, install the repository's `workspace_io.py` and
`host_gateway_transport.py` at their fixed `/opt/checkpoint/` paths in the same
immutable image as the CLI. Capture and restore must use that exact image.
Prepare a private host-owned JSON binding with exactly these fields:

| Field | Required value |
|---|---|
| `version`, `scope` | `1`, `benchmark-host-gateway-transport-v1` |
| `grant_sha256` | The separately anchored dispatch grant's canonical digest |
| `workspace_container_id` | Exact target container ID |
| `upstream_base_url` | Explicit numeric host-loopback HTTP URL and port, without credentials, query or path prefix |
| `gateway_token_sha256` | SHA-256 of the existing opaque `YHC_BENCH_GATEWAY_TOKEN`, never the provider key |
| `expires_unix` | UTC expiry covering the full granted timeout |

Anchor that binding's canonical digest independently, then add these options to
the dispatch command above:

```bash
  --host-gateway-transport /absolute/private-control-dir/transport.json \
  --host-gateway-transport-sha256 TRANSPORT_CANONICAL_SHA256
```

Pure binding and token checks precede the source lock. The existing consumed
check precedes every readiness probe; a losing/replayed dispatcher cannot probe
or change the winner's Session. Workspace inventory and the anchored image are
verified before invoking the immutable helper. Helper bytes and local port
availability are checked, followed by a host TCP readiness check with no HTTP
request. These checks precede cohort admission and are repeated before its
durable allocation. They establish point-in-time transport readiness, not
account, provider, price or billing verification.

The claim and complete new allocation remain durable before the CLI starts.
Nonce, sequence, integrity, route/model, output cap, actual call count and
expiry checks bound each forwarded request. Framing is capped at 8 MiB per
frame, requests at 4 MiB, and total response bytes at 8 MiB. The grant's call
window cannot be extended by the 15-second transport shutdown grace. After a
stream fault or non-2xx response, no later request is forwarded; only terminal
checkpoint readback can close the channel. Unknown usage retains its allocation.

The container binds a loopback server only while the existing immutable CLI
operation runs. Its task environment receives the opaque gateway token; the
host Docker client does not inherit provider-key or proxy variables. The
normal post-dispatch inventory still requires a passive keeper. A broken pipe,
unclosed server or leftover process retains the claim and allocation and
quarantines the owned workspace. Neither that failure nor a successful receipt
allows automatic paid retry or reopens the old source.

Captured history uses the explicit migration above. The
[revision journal](../../engine/filehistory/revisions.go) continues to reject
an incompatible root, pending marker or invalid imported provenance. The
[review owner](../../engine/workspace_revisions.go) preserves unavailable
history; ordinary turns and effectful commands stop when it cannot be
revalidated. The gateway transport supplies no alternative recovery authority.
