# 新批次的预算、网关与停止条件

**Status:** current
**Last verified:** 2026-12-23

> **Ownership:** 为新样本核对额度，追踪每次请求，并确认失败或结束后还有哪些费用未结清。

新批次使用独立的样本额度和请求记录。这里只演示离线检查。恢复旧环境并显式继续请求，要走[冷恢复后的调度](dispatch.md)。只想汇总已结束的工作，查[分段核账](accounting.md)。

| 你手上的证据 | 能决定什么 |
|---|---|
| [预算计划和独立摘要](#为新一批任务设置预算) | 确定已知的单次上界能否装入样本和批次额度。`ready_offline` 不能直接开始计费 |
| [流返回了失败](#处理流式请求失败) | 分开记录传输结果和用量是否已知。不要把未知用量写成零 |
| [原始请求与网关记录](#跟踪网关里的单次调用) | 按调用标识核对预留、请求和最终计数 |
| [本机拒绝回执](#如何确认请求未发出) | 判断能否证明在预留前已拒绝。单看 HTTP 402 不够 |
| [结束批次的记录](#结束批次后怎样读余额) | 区分已结算费用、仍需保留的额度和算术余额 |

## 为新一批任务设置预算


[`fresh_budget.py`](../../../scripts/terminal_bench/fresh_budget.py) 要求每个样本的额度至少覆盖一次完整预留，所有额度的总和不能超过共享额度。每个样本的提供方调用次数上限在 1 到 320 之间。其他样本即使已经完成，也不能借用它省下的额度。

```sh
python3 -m scripts.terminal_bench.fresh_budget \
  --plan "$FRESH_PLAN" --plan-sha256 "$FRESH_PLAN_SHA256"
```

`FRESH_PLAN` 是计划文件路径。`FRESH_PLAN_SHA256` 必须来自独立固定的 `fresh_budget.digest(plan)`，即规范化 JSON 对象的摘要。文件缩进不同会影响原始文件的摘要。该命令不读取密钥、不领取样本、不申请经费，也不发请求。预算不足返回非零状态。

[预留上界](../../../scripts/terminal_bench/reservation_bound.py)使用已确认的完整上下文上限和价格表中最坏的输入费率。Responses 使用显式输出限制。Messages 兼容路径可能提高 `max_tokens`，因此按模型输出上限预留。没有单独计价上界的服务端工具不能加入。使用前须重新核实价格、模型契约、账号范围、经费、时窗、单次领取与检查点。事后发现超额已经无法阻止首笔支出。

`FreshBudget` 先持久化本次请求的预留，再交给调用方。请求保留对象和工具 schema 的属性顺序。使用量未知、畸形或超限时保留全部责任并阻止下一次准入，实际报告更高也不截断。存储故障同样阻止继续。已存在的目录不能重新打开用于派发。

## 处理流式请求失败

`forward_attempt` in
[`budgeted_stream.py`](../../../scripts/terminal_bench/budgeted_stream.py) connects
that reservation to one HTTP POST. Its trusted caller supplies a fresh
`http.client` connection factory; the factory is never called before durable
reservation, and the POST sends the returned frozen bytes.

The protocol and
endpoint come from the same reservation. Native SSE closure and complete
input/cache/output counters are required for settlement. EOF, redirects,
connection failures and partial Messages usage retain the entire reservation.
Tests compare the durable hash against bytes received by a local HTTP peer,
exercise storage failures and bounded downstream-disconnect draining, and
keep missing thinking counters unknown.

A valid failed/incomplete model response
can establish known spending without establishing task success. Output above
the requested limit stops the caller even when its cost fits the conservative
Messages financial ceiling.

This is an operator transport component, exercised with synthetic peers. No
paid benchmark launcher is wired to it by default; it supplies no funding,
historical-liability certification, authorization, retry or recovery authority.
The caller must stop on `AttemptFailure`, persist its typed code, usage-known
flag and redacted stream diagnostics, and separately capture native sessions
and cumulative usage before any dispatch claim can become ready.

## 跟踪网关里的单次调用

[`FreshGateway`](../../../scripts/terminal_bench/fresh_gateway.py) exposes that
attempt to native Responses and Messages clients through an opaque token. It
requires an already-claimed sample, an explicit connection factory and a
`before_admit(body)` guard. It has no provider destination, key lookup, funding
claim or resume operation.

The guard can validate the native request but cannot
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

### 文件上传如何占用额度

For native Anthropic Files clients, an operator may explicitly pass
[`FilesTransport`](../../../scripts/terminal_bench/files_transport.py) with a
separate `before_request(method)` live guard. It is disabled by default and
binds once to a fresh Messages gateway.

The gateway keeps the caller's fixed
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
success or a definite rejection.

The logical Files slot is released at that
point; subsequent native requests need not wait for the previous HTTP handler's
final drain. Model handlers remain counted separately, so this does not permit
deletion while a model request is using a file. All HTTP handlers still count
toward gateway shutdown and evidence-directory lifetime.

Their
auxiliary records do not create model attempts or financial usage receipts.
Definite upload rejection permits the native SDK's inline fallback; redirects,
ambiguous failures, malformed metadata or evidence faults block further
dispatch without inventing model usage or releasing reservations.

The same
bounded stream shutdown applies while waiting for file response headers.
`test_files_transport` covers these boundaries using loopback peers; full SDK
Docker qualification and refreshed official API/price, funding, account and
time checks remain separate prerequisites for a live entrypoint. This transport
does not establish native-session or cross-service recovery.

## 如何确认请求未发出

An operator can opt into host-only authenticated denial receipts with
`FreshGateway(receipt_key=...)`. The independent 32-byte HMAC key stays in the
host verifier; it is never the opaque task token or a provider credential and
must never be given to the task. A client supplies one fresh 64-character hex
`X-YHC-Request-Nonce`.

Only an authenticated, fully parsed request rejected
before any reservation can receive a receipt. The exact original request bytes,
nonce, sample, protocol, route, model and plan digest are bound together. The
private receipt file and its host-ledger reference must both be durable before
the gateway emits it. Capture faults, upstream errors and ambiguous usage do
not receive this evidence.

The operator pins the ledger reference and request
inputs independently and calls
[`verify_stored_receipt`](../../../scripts/terminal_bench/no_dispatch.py).
HTTP 402 alone proves nothing. This is a host evidence protocol: native clients
do not verify its HMAC or reconcile their unknown usage from it, and losing the
host key leaves the receipt unverified. Existing unknown reservations remain.

## 结束批次后怎样读余额

For a new isolated cohort, `FreshBudget.retire_dispatch()` irreversibly retires
the unstarted sample inventory under the same lock as admission. Every started
sample must already be terminal and every call known; pending requests,
unknown usage or uncertain publication block the owner. Retirement records the
exact started/unstarted partition, call inventory, known cost and arithmetic
unused cap.

Existing directories cannot be reopened, and neither remaining
claims nor reservations can dispatch afterward. A forked child is rejected
before it can acquire the inherited mutex or perform ledger I/O; closing its
inherited descriptors does not unlock the parent's ownership lock.
[`verify_retirement` and `project_funding`](../../../scripts/terminal_bench/cohort_retirement.py)
recompute the proof from independently anchored inputs.

An exhaustive funding
projection counts source spending outside those allocations, retired known
cost, full active allocation caps and full historical holds. Duplicate
allocation, cohort, retirement, call and hold identities within that manifest
are rejected. Cross-manifest source deduplication requires an external pinned
funding registry; this read-only projection may be repeated and does not claim
that registry check.

This projection performs no
registry write and releases zero funds. Neither the arithmetic remainder nor
retirement verifies native sessions, restores services, grants new spending or
authorizes continuation. Legacy cohort ledgers are rejected, not migrated or
silently reclassified by this helper. The same focused target covers receipts,
partial retirement, conservation and negative paths with no provider calls.
