# Recovery

**Status:** current
**Last verified:** 2026-12-12

> **Ownership:** canonical ProjectGraph lifecycle recovery transitions;
> `runCanonicalModelRound` model retry/fallback execution; `engine/recovery`
> bounded decisions; and QueryEngine restore staging plus Goal cold
> normalization for Session activation

同一句“请求失败”可能需要完全不同的处理。请求过大时先核对内容变换，过载时核对尝试次数与路由，用户取消时核对终态。每次重新发送前都要能说明发生了什么变化、上一次尝试如何收尾。

[重试顺序](#ordered-cascades) · [目标冷恢复](#durable-goal-cold-recovery) · [跨项目切换](#从项目-a-恢复到-b哪些资源会切换) · [会话资源](#一次恢复怎样处理四种会话资源) · [子代理与记忆](#从项目-a-切到-b子代理和记忆何时使用-b)

## 失败后先检查什么

Recovery converts model/API failures into explicit retry, transformation, or
terminal transitions. `runCanonicalModelRound` now owns production
same-route retry and the overload-only ordered profile coordinator for
ProjectGraph. The package provides classifiers and bounded cascades; canonical
after-model reconciliation owns prompt-too-long, media, and max-output-token
counters and decides when recovered messages replace round state.

Media-size
recovery is bound to one exact current turn and one logical round. It may
commit one historical-media projection, prepare deterministic attempt-local
current-image derivatives, and use one freshly admitted rich fallback route.
It never strips current-turn media or rewrites canonical prompt records and
blobs.

P13.4 historically proved the same policy boundary against Eino v0.9.12 ADK
fixtures. P13.6b retired those construction and attempt adapters after the
project-owned staged Graph rollout demonstrated that production recovery needs only
`runCanonicalModelRound`, `CallModelWithRetry`, and `RecoveryManager`.

## Ordered cascades

### Overload retry and profile failover

`CallModelWithRetry` keeps 429 and bounded overload retry on the same profile.
After the overload ceiling, only the typed `overloaded` class returns to the
logical-request coordinator. The coordinator may start the next constructable
ordered profile under one provider-call, switch, and absolute-deadline budget.
All other failure classes are terminal or pre-dispatch skips.

Before resolving candidates, the coordinator admits the complete immutable
request footprint: normalized messages, system prompt, and serialized tool
schemas including `ToolInfo.Extra`. This is a conservative context-fit
estimate, not billing or an output reservation. Every dispatch restores those
immutable inputs and the exact reasoning intent; a route that cannot lower the
frozen effort is skipped before dispatch.

Failed output remains attempt-local; provider usage is still settled, and the
deferred model round cannot execute a tool. After a constructable alternate is
confirmed, the old attempt emits `discarded`, followed by an exact tombstone
only for offered retractable TUI output, then the next `started` before
dispatch. A switched attempt does not also emit `failed`. Plain/headless, ACP,
and default library projection cannot switch after visible assistant output.
The detailed attempt and entrypoint contract belongs to
[`model-providers.md`](../platform/model-providers.md#bounded-overload-failover).

P30.3 media recovery disables this generic coordinator because it owns a
separate exact `1 + 1 + 1` sequence. Legacy `fallback_model` otherwise compiles
into the same overload-only coordinator. There is no last-success stickiness,
transport switching, Retry-After cooldown, adaptive health, or background
probe.

### Prompt too long

1. Commit eligible staged collapses and retry.
2. Try reactive compaction once and retry only if it returns messages.
3. Surface `prompt_too_long`.

### Media size

1. The initial selected-route call uses the original canonical messages.
2. On `media_size`, validate the exact current-turn binding and recorder-owned
   prompt records. Replace only proved historical images with bounded
   in-position markers and prepare Recovery Profile v1 derivatives only in a
   deep provider-call clone.
3. If the candidate made no material change, terminate as `image_error`.
4. Before activating a historical projection, append and fsync one
   `compact-boundary`. Only then replace in-memory active messages, emit the
   compact/attachment events, and retry the selected route once.
5. If that call also returns `media_size`, resolve and freshly admit at most
   one distinct fallback route. The exact provider/model, capability source,
   generation, and current ordered modalities must still match immediately
   before the call.
6. Any persistence, identity, preparation, capability, cancellation, stale
   route, or exhaustion failure terminates with a bounded redacted result.

A terminal media-recovery diagnostic uses a separate assistant-message identity
from any partial provider text already displayed. The partial display remains
visible, but pending output from the failed attempt is excluded from conversation
checkpoints; the bounded diagnostic and earlier committed work remain durable.

The sequence is bounded to `1 + 1 + 1` provider calls: original, selected-route
recovery, and one eligible fallback. Generic overload fallback is disabled
inside this sequence so it cannot bypass those counters or reuse admission
from another route.

Historical eligibility comes only from recorder-owned exact prompt-record
bindings with a different ordered `TurnID`. Legacy inline media, malformed or
duplicate records, current-turn mismatch, or reordered projection fails
closed. A historical image becomes exactly one visible marker at its original
part position. Text, tools, assistant output, non-image parts, and current-turn
parts keep their order and bytes in the canonical projection.

Recovery Profile v1 accepts JPEG, PNG, and static WebP, never upscales, bounds
the long edge to 2048 and pixels to 4,194,304, uses CatmullRom resampling, and
encodes opaque output as JPEG quality 85 or alpha output as best-compression
PNG. A result is used only when strict reinspection succeeds and it is smaller
than the canonical source. Derivatives receive no durable ref or public
identity and are cleared after each provider attempt.

P30.1a remains the rollback baseline: disable this bounded recovery and make
the first `media_size` terminal. The older all-image
`compact.TryReactiveCompact` transform remains non-production evidence and is
not a recovery policy owner.

### Ref-backed prompt restore

Resume and immutable replay open the source Session MediaStore and materialize
an ordered `user-prompt` only after every referenced blob passes exact
digest, size, MIME, dimensions, and strict raster validation. Unknown record
versions or part kinds, duplicate/invalid refs, missing/corrupt blobs,
metadata mismatch, over-limit content, and cancellation reject the whole load
before live engine mutation or provider entry. Recovery never substitutes a
placeholder, drops an image, or rewrites the durable record.

Lifecycle checkpoints and explicit transcript rewrites preserve the durable
prompt record and overlay its materialized message only in the live projection.
They do not serialize that Eino message back inline.

The saved runtime-input ledger is a separate durable owner, but P30.2b now
persists rich queued input as the same ref-backed prompt record. Recovery
resolves and admits every ref before changing the exact item from pending to
processing. After a crash, complete transcript delivery coverage removes a
processing item whose same-ref prompt was already appended and synced; an
uncovered item returns to pending. The transcript is flushed before ledger
settlement, and a separate bounded runtime-item delivery identity preserves
that decision without reintroducing materialized message or image bytes.

P30.6 removes the remaining new-write bypasses. Legacy inline queue JSON is
still decoded, sanitized, validated, and resumable, but generic enqueue rejects
that shape and every current rich writer commits a prompt record derived from
typed admission. A restart-plus-media-compaction fixture pins the same queued
prompt refs before claim, while attempt-local derivatives remain outside the
record and bounded by the existing recovery profile.

Inspection and presentation use a separate ref-only projection. Paging,
listing, branching preflight, and sanitized export can preserve typed prompt
order and metadata without opening a blob; they never weaken the strict
resolver used by resume or provider entry.

Media reclamation is manual and active-owner-only. Rich transcript and queue
writers share one QueryEngine media-lifecycle gate from store publication
through durable ref commit; collection takes the exclusive side. It snapshots
every physical transcript prompt ref, including superseded lifecycle
snapshots, plus refs from every coordinator state, then revalidates the exact
transcript object/revision and coordinator revision before pruning.

The store
publishes the retained manifest before deleting an unreferenced blob, so
cancellation or a crash can retain an orphan but cannot make a live ref dangle.
No startup, timer, offline, or automatic collection path exists.

### Maximum output tokens

Native `length`, `max_tokens`, and `max_output_tokens` terminal reasons enter
the same bounded cascade as explicit max-output API errors, including responses
that contain only reasoning or terminal usage. A truncated response never
commits its pending tools; complete usage receipts remain accounted for.

1. Try the bounded override once if it can raise the prepared request's output limit.
2. Add the continuation recovery message for a bounded number of retries.
3. Surface `model_error` after exhaustion.

Every recovery dispatch remains subject to the caller's output, call, cost,
and deadline limits. Exhaustion is a failed terminal with an error, rather
than a completed task or permission to continue a stopped benchmark sample.

`DetermineRecovery`, `ApplyRecovery`, and `EmergencyTruncate` provide a generic
conversation-recovery library. They have focused tests but no current
production composition-root caller; the live query path uses the three
category-specific `Try*Recovery` cascades above.

## Durable Goal cold recovery

P24.1 recovery never resumes Goal work. A supported saved-root Goal in a
terminal, paused, blocked, or usage-limited state restores inertly. A saved
`active` Goal has no revision-bound continuation cursor in this slice, so cold
restore advances its revision, changes it to `paused`, and durably checkpoints
that normalization before the Session becomes live. Child and review Sessions
discard a nested Goal record because those scopes cannot own one.

Unknown versions, malformed-but-valid nested Goal JSON, and semantically
corrupt records do not make the enclosing Session unreadable. The engine keeps
the Goal unavailable and preserves the record across unrelated checkpoints;
only an explicit clear may remove it.

Restore staging may need to commit both the runtime-input recovery ledger and
the transcript-backed Session checkpoint containing Goal normalization. These
are separate monotonic durable owners, not one atomic store. Once commit starts,
the staging owner enters a retry-only state: failure cannot report a successful
abort or publish the Session, and a retry or the next process restore converges
the remaining write before activation. ACP registers the Session only after
this commit and closes the engine on delivery or commit failure.

## 从项目 A 恢复到 B，哪些资源会切换？

假设 A 和 B 各有一个 `main.go`，B 还有一条进程退出时正在处理的带图输入。恢复 B 后，文件读取记录来自 B 的历史快照。未交付的输入回到待处理状态，已交付的输入由 B 的记录器核销。队列和图片都跟随 B 的记录路径。

| 入口 | 文件读取状态 | 输入和项目 Hooks |
|---|---|---|
| 普通恢复 | 在切换身份时安装 B 的缓存 | 目标 Hooks 配置解析失败时，A 仍可用，B 的输入队列保留原始字节。WorkBoard 最终校验通过后，宿主提交队列恢复，再切换任务和会话身份、重建 Plan 与 Goal、安装 Hooks。队列写入失败时原任务仍可访问。 |
| 暂存回放、放弃 | 回放可读取 B；尚未准入新回合 | 队列修复与 Hooks 配置只在内存中准备。提交前放弃会丢弃这两项。 |
| 暂存提交、重试 | 成功后新子代理继承 B 的缓存副本 | 先提交持久恢复，插件启动成功后发布队列和 Hooks。中途失败可重试；已完成的队列修复保留原修订号。 |
| `/clear` | 重置记录持久化成功后，根会话换用空缓存；以后创建的子代理复制新缓存 | 沿用当前会话身份。 |

```mermaid
flowchart TD
    accTitle: B 的输入队列与项目 Hooks 在何时生效
    accDescr: 恢复先准备目标资源。配置错误或提交前放弃会丢弃准备结果。暂存提交先写入持久恢复，再启动插件；重试成功后才发布队列和 Hooks。
    P["从 B 的记录器准备输入，从 B 的目录读取 Hooks"] --> D{"恢复入口"}
    P --> X["目标配置错误：保留 A 和 B 的队列文件"]
    D -->|"普通"| I["校验任务绑定，提交输入恢复，切换身份"]
    D -->|"暂存"| S["允许回放，等待提交"]
    S -->|"放弃"| A["丢弃待发布资源"]
    S -->|"提交"| C["提交输入、Goal 与任务绑定，启动会话插件"]
    C -->|"中途失败"| R["保留已完成的写入"]
    R -->|"重试"| C
    C -->|"成功"| L["发布 B 的输入队列"]
    I --> L
    L --> H["重建运行时投影，安装 B 的 Hooks"]
```

`prepareSessionInputs` 使用传入的目标记录器决定队列与媒体归属。`bindSessionFileState` 处理启动、恢复和清空，子代理启动时复制读取记录。`preparedSessionRebind` 管理输入、记忆及项目资源的发布。宿主决定每一项持久提交的时刻。[输入绑定](../../../engine/session_inputs.go) · [文件状态](../../../engine/session_file_state.go) · [恢复发布](../../../engine/session_rebind.go) · [失败与重试测试](../../../engine/session_rebind_test.go)

## Invariants and edge cases

- Recovery state is query-local and bounded by category. Media projection and
  fallback attempt bits cannot reopen later in the same query.
- Goal recovery is activation-free. A durable Goal record alone cannot enqueue
  input, call a model, emit a Goal event, or claim permission.
- Restore-staging abort remains mutation-free only before commit begins. Once
  either durable owner has committed, the state is one-way and retry-only.
- The original input remains immutable. A callback returning nil or an empty
  message list is not progress and must not trigger another retry.
- A media recovery boundary is the fsynced active-context commit point. Before
  it, cancellation changes no active state; after it, cancellation keeps the
  truthful projection and prevents later events or provider calls.
- Canonical prompt records, refs, manifests, blobs, runtime-input items, and
  original messages are immutable. A derivative exists only in the current
  provider-call clone.
- No current-media failure can publish a text-only substitute or synthesize
  `TerminalCompleted`.
- A ref-backed prompt restore is all-or-nothing and cancellation-aware; an
  unreadable ref cannot expose partial history or enter a provider call.
- A previous collapse-drain transition cannot run the same stage again.
- Context cancellation bypasses retry waits and terminates promptly.
- Fallback routing is provider-aware and handled around the model retry seam.
  Media fallback additionally requires a fresh exact route/capability binding;
  recovery never constructs a provider client directly.
- Raw provider errors are classified and replaced by secret-safe error strings
  before they reach retry, fallback, or terminal projection.
- Recovery visibility is branch-specific: compact boundaries, continuation
  attachments, and terminal events are projected when emitted by the live
  path. Maximum-output-cap escalation currently changes only query-local state;
  it has no recovery-specific public event.

## Code references

- [Prompt-too-long integration](../../../engine/round_lifecycle.go)
- [Media-size integration](../../../engine/round_lifecycle.go)
- [Maximum-output-token integration](../../../engine/round_lifecycle.go)
- [`TryPTLRecovery`](../../../engine/recovery/ptl.go)
- [`handleMediaSizeFailure`](../../../engine/media_recovery.go)
- [`recovery.BuildMediaCandidate`](../../../engine/recovery/media.go)
- [`mediaimage.DeriveForRecovery`](../../../engine/internal/mediaimage/recovery.go)
- [`TryMaxTokensRecovery`](../../../engine/recovery/max_tokens.go)
- [`DetermineRecovery`](../../../engine/recovery/conversation.go)
- [`ApplyRecovery`](../../../engine/recovery/conversation.go)
- [`EmergencyTruncate`](../../../engine/recovery/conversation.go)
- [`CallModelWithRetry`](../../../engine/execution/retry.go)
- [`runCanonicalModelRound`](../../../engine/model_round.go)
- [`newModelAttemptCoordinator`](../../../engine/model_failover.go)
- [`restorePersistedGoalState`](../../../engine/goal_persistence.go)
- [`CommitRestoreStaging`](../../../engine/restore_staging.go)
- [`persistSessionCheckpointMessagesLocked`](../../../engine/session_checkpoint.go)
- [`promptrecord.Materialize`](../../../engine/internal/promptrecord/record.go)
- [`mediastore.Store.Resolve`](../../../engine/internal/mediastore/store.go)
- [`Recorder.LoadRefProjection`](../../../engine/transcript/persist.go)
- [`QueryEngine.CollectSessionMedia`](../../../engine/media_lifecycle.go)
- [`mediastore.Store.Collect`](../../../engine/internal/mediastore/store.go)

## Related tracking

Compaction transforms are documented in [`compaction.md`](compaction.md).
Unresolved parity belongs in
[`migration/REMAINING.md`](../../migration/REMAINING.md).

The frozen contract and remaining rich-entrypoint work are owned by
[`P30 Cross-Entrypoint Multimodal Input`](../../migration/plans/p30-cross-entrypoint-multimodal-input.md).

The retired production strip-and-retry behavior and the retained
non-production transform are reproduced in
[`P30.0 multimodal characterization`](../../migration/verification/p30-0-multimodal-characterization.md).
The fail-closed replacement is recorded in
[`P30.1a terminal media safety`](../../migration/history/runtime/p30-1a-terminal-media-safety.md).

The restart-safe immediate prompt boundary is recorded in
[`P30.2a durable media store`](../../migration/history/runtime/p30-2a-durable-media-store.md).
The ref-only saved-queue and transcript-before-settlement boundary is recorded in
[`P30.2b runtime media refs`](../../migration/history/runtime/p30-2b-runtime-media-refs.md).

Ref-only lifecycle projections, independent branching, sanitized export,
private-migration rejection, and manual reachability collection are recorded
in [`P30.2c Session media lifecycle`](../../migration/history/runtime/p30-2c-session-media-lifecycle.md).

Exact historical projection, Recovery Profile v1, durable activation, and
fresh rich fallback admission are recorded in
[`P30.3 media-size recovery`](../../migration/history/runtime/p30-3-media-size-recovery.md).
The final writer/reader and restart-compaction evidence is recorded in
[`P30.6 multimodal program closeout`](../../migration/history/runtime/p30-6-multimodal-program-closeout.md).

## 一次恢复怎样处理四种会话资源？

假设 A 正在运行。用户选择 B 后，引擎先取得 B 的记录器，读取持久历史并核对图检查点。下面两条路径分别说明一次普通恢复和一次暂存恢复。

```mermaid
flowchart TD
    accTitle: 恢复目标会话时记录器归谁
    accDescr: 目标读取或检查失败时释放新取得的记录器。普通恢复在身份切换时接管目标。暂存引擎可预览目标状态，放弃时仅释放，持久提交完成后才激活目标项目的授权。
    A["取得 B 的记录器"] --> V{"目标读取与图检查"}
    V -->|失败| F["释放新句柄，A 继续使用原记录器"]
    V -->|通过| H["引擎接管 B 的记录器与预览历史"]
    H -->|普通恢复| B["激活 B 的项目授权"]
    H -->|暂存恢复| S{"暂存引擎"}
    S -->|放弃| X["释放 B 的句柄"]
    S -->|提交成功| B
```

| 使用场景 | 宿主做什么 |
|---|---|
| 在当前会话改名 | 借用活动记录器，成功后刷新。会话切换和关闭会等待本次借用结束。对非活动会话执行相同操作时，调用方负责关闭自己打开的句柄。 |
| B 记录过工具调用的缩略输出 | 用 B 的消息和持久化替换记录恢复预览。A 刚用过相同调用 ID 也不会带入 A 的内容。 |
| A 的子代理曾获得本次会话授权 | 子代理与根共享 tracker。跨项目恢复在激活时重载目标项目的持久授权；管理入口保留自己的加载规则。 |
| 调用方直接运行图查询 | 优先使用传入的图检查点句柄。没有句柄时创建内存检查点；会话恢复仍校验持久检查点和中断身份。 |

**给 Go 存储后端作者**　`Recorder.Close` 用于正常结束写入；`Recorder.Release` 用于失败或放弃。原生 JSONL 可释放描述符而不触发同步。自定义 Journal 若在 `Close` 中发布缓冲写入，应实现 `CloseWithoutCommit() error` 以释放资源并丢弃待提交内容。旧 Journal 以 `Close` 作为兼容释放回调。Go 工厂复用同一记录器指针时，宿主跟踪正在使用它的句柄，最后一个使用者负责关闭。[记录器实现](../../../engine/transcript/persist.go) · [暂存测试](../../../engine/session_recorder_binding_test.go)

```sh
go test ./engine -run 'TestSessionRecorder|TestSessionApprovalBinding|TestCommandExecutorResumeReplaces|TestP138ProjectGraphColdRestart' -count=1
```

## 从项目 A 切到 B，子代理和记忆何时使用 B？

例如 A 的 Agent 留下了一个待清理的 Git worktree。恢复 B 后，新 Agent 从 B 的工作目录创建 worktree。即使从 A 执行 fork 得到的新会话仍在同一个 Git 仓库，重试清理也要用 Agent 持久记录中的父会话身份，源 worktree 归 A。[worktree 绑定与清理](../../../engine/worktree_lifecycle.go) · [真实 fork 清理回归](../../../engine/session_worktree_binding_test.go)

| 入口或结果 | 记忆存储 | worktree 与子代理 |
|---|---|---|
| 普通恢复 B | 激活 B 时先绑定存储，再重绑后台活动 | 安装 B 的项目 Hooks、设置、审批和 MCP 后，把 B 的服务和执行目录交给子代理，再恢复 Agent 记录。 |
| 暂存回放后放弃 | 目标记忆尚未发布 | 保留暂存宿主原来的 worktree 绑定，放弃时无需清理 B 的 worktree。 |
| 暂存提交，插件第一次启动失败 | 已到记忆发布阶段。重试交给插件同一个 B 句柄。已经写成功的 Goal 规范化检查点保留原记录 | B 的执行器仍由暂存提交持有。插件启动成功后才发布目标 worktree，重复提交沿用已激活的服务。 |

```mermaid
flowchart TD
    accTitle: 普通恢复和暂存恢复何时发布记忆及工作树
    accDescr: 普通恢复完成身份切换和状态投影后绑定记忆。暂存提交先完成输入、Goal 和 WorkBoard，再发布记忆并启动插件。两种路径最终共用项目资源发布和 Agent 恢复。
    O["普通恢复：WorkBoard 复核、输入提交、切换身份"] --> OP["重建 Plan / Goal 投影"]
    OP --> OM["绑定记忆、重绑后台活动"]
    S["暂存回放"] -->|放弃| D["释放暂存宿主"]
    S -->|提交| C["提交输入、按需写 Goal 检查点、核对续跑、激活 WorkBoard"]
    C --> M["发布目标记忆"]
    M --> P{"插件启动成功？"}
    P -->|失败后重试| C
    P -->|成功| SP["发布输入、重建 Plan / Goal 投影"]
    SP --> J["恢复待处理的图中断；安装项目 Hooks、设置、审批与 MCP"]
    OM --> J
    J --> W["向执行器发布 worktree 服务、恢复 worktree 元数据"]
    W --> A["回放 Agent 记录"]
```

记忆文件的路径由会话记录目录决定。新建会话沿用长会话开关，恢复时只有开启长会话服务且带模型的根会话使用共享目录。共享默认保留 500 条，每会话默认保留 100 条。[目录与保留量示例](core-module-composition.md#配置会话记忆的保留量) · [恢复发布入口](../../../engine/session_rebind.go) · [提交失败重试回归](../../../engine/session_rebind_test.go)

```sh
go test -race ./engine -run 'TestSessionWorktreeBinding|TestMemoryRetentionModule|TestSessionRebind' -count=1
```

### Agent、命令和 Skills 的目标项目视图

恢复 B 时，`preparedSessionRebind` 会先读取 B 的 Agent 定义和提示命令候选。身份切换处发布命令并将 B 的目录定义交给已选中的子代理执行器。Skills 在锁外按原来的时机加载，加载器即使返回部分 registry 和诊断，已读取的技能也能用于 B，诊断写入恢复结果。

暂存宿主可在提交前检查 B 的这些视图。放弃只关闭暂存宿主，活动 A 继续使用自己的 Agent、命令和 Skills。提交时插件启动失败，重试沿用已提交的输入、Goal 和 WorkBoard，只重新完成尚未发布的会话资源。

```mermaid
sequenceDiagram
    accTitle: 项目视图在普通与暂存恢复中的归属
    accDescr: 目标目录的 Agent 定义和命令候选先准备。Skills 保持在身份发布和解锁之后加载。暂存放弃不影响活动会话，提交重试不重放已持久提交的资源。
    participant A as "活动宿主 A"
    participant S as "暂存宿主"
    participant B as "项目目录 B"
    alt 普通恢复
        A->>B: 准备定义、命令候选
        A->>A: 切换身份时绑定命令与定义
        A->>B: 锁外加载 Skills
    else 暂存恢复
        S->>B: 在自己的宿主准备并绑定视图
        S->>B: 锁外加载 Skills
        alt 放弃
            S->>S: 释放暂存资源，活动 A 继续使用 A
        else 提交
            S->>S: 完成持久提交并激活目标插件
            S->>S: 激活失败时重试尚未发布的绑定
        end
    end
```

回归同时覆盖活动 A、暂存 B 的放弃，以及 B 第一次插件启动失败后的提交重试。[项目视图绑定测试](../../../engine/session_project_views_test.go) · [定义加载](../../../engine/session_agent_definitions.go) · [命令候选](../../../engine/session_prompt_commands.go) · [技能加载](../../../engine/session_skills.go)
