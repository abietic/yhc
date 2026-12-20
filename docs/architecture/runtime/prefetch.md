# Query Prefetch

**Status:** current
**Wiring:** query enrichers are active; the standalone runner is outside production wiring
**Last verified:** 2026-12-11

> **Ownership:** This file owns asynchronous memory/skill enrichment used by
> canonical ProjectGraph round preparation and the separate generic prefetch library. Prompt construction
> order belongs in [`context-assembly.md`](context-assembly.md); memory and skill stores
> belong in [`memory-directory.md`](../state/memory-directory.md) and
> [`skills.md`](../capabilities/skills.md).

排查“记忆文件存在，模型却没看到”时，分别核对项目根、预取完成时间和本轮实际消费的结果。异步任务已经启动，只能证明收集开始了。

## Active Query Path

The canonical ProjectGraph lifecycle uses two small best-effort prefetchers, not
`PrefetchRunner`.

```mermaid
sequenceDiagram
    accTitle: Canonical prefetch timing
    accDescr: Memory starts once per query and skills start per Graph iteration; both may attach bounded context only to a later model round.
    participant Q as ProjectGraph runtime
    participant M as MemoryPrefetch
    participant S as SkillPrefetch
    participant R as next model round
    Q->>M: Start(initial messages), once per Query call
    loop each query iteration
        Q->>S: Start(current messages)
        Q->>Q: model stream and tool round
        Q->>M: CollectMissing(active messages)
        M-->>Q: missing bounded memory attachment
        Q->>S: CollectMissing(active messages)
        S-->>Q: up to two missing skill attachments
        Q->>R: append attachments to continuation
    end
```

### 只关闭自动技能预取

将以下内容保存为 `manual-skills/plugin.json`。安装包后选择它贡献的 `context` 角色，对新宿主生效。

```json
{"name":"manual-skills","coreProviders":{"skipPrefetch":["skill"]}}
```

```sh
yhc plugins install ./manual-skills
yhc plugins select context package.manual-skills.context
yhc plugins validate --output-format json
```

| 配置 | 工具回合后可自动加入的附件 |
|---|---|
| 默认 `yhc.context` | 先记忆，再技能，已有相同附件时跳过 |
| `skipPrefetch: ["skill"]` | 记忆。显式调用 `Skill` 仍从当前会话目录读取技能 |
| `skipPrefetch: ["memory"]` | 技能 |
| `skipPrefetch: ["memory", "skill"]` | 两种预取器都不启动 |

执行 `yhc plugins select context yhc.context` 可切回默认策略。包还可在同一份 `coreProviders` 中声明 `"context":"budget-only"`。已链接的 Go 模块可以在上下文实现上增加 `AllowsPrefetch(compact.PrefetchKind) bool`，原有实现默认启用两种预取。上图中的收集时机、压缩后的去重以及恢复时的投递顺序均由宿主保持。[包配置](../../../engine/plugins/package_core.go) · [普通回合、媒体和中断恢复测试](../../../engine/prefetch_policy_test.go)

### Memory prefetch

`MemoryPrefetch.Start` launches one goroutine before the main loop. It loads
the compact memory store, ranks entries against the latest user query, formats
them under an approximate character budget, and returns a system attachment.
`Collect` waits for that goroutine.

The result remains non-consuming. At the after-tool safe point, the canonical
lifecycle uses `CollectMissing` against the active model context. A system-role
meta attachment of kind `memory_prefetch` with exactly the same rendered content
suppresses another delivery. Ordinary text and other roles or attachment kinds
do not suppress it. Collection preserves both history and the completed result;
it does not set a lifetime delivery flag.

Memory removed by compaction can be attached again at a later after-tool safe
point in the same query. A new query still loads and ranks its own snapshot; a
changed snapshot remains eligible even if some entries overlap earlier memory.
Existing duplicates are not rewritten. The shared QueryEngine/ProjectGraph path
therefore avoids adding the same visible attachment on every tool round without
changing memory extraction, ranking, budgets, or the initial delivery timing.

### Skill prefetch

A new `SkillPrefetch` is created for every loop iteration. It scans the latest
user message against skill names, tags, and description words, invokes at most
two matches, truncates each result, and returns user-role meta attachments.

Discovery runs in a background worker; collection waits for an accepted
`Start`. At the after-tool safe point, `CollectMissing` filters identical skill
attachments already present in the active model context. The matching,
collection, source-generation, and re-delivery contracts are owned by
[Skills](../capabilities/skills.md). Explicit `Skill` invocation remains the
path for a requested invocation rather than automatic discovery.

## Standalone Prefetch Library

`PrefetchRunner` and `PrefetchCache` implement a separate library surface:
TTL/priority caching plus Git status, `CLAUDE.md`/`AGENTS.md`/settings reads,
and skill-directory listings. No production composition root constructs a
`PrefetchRunner`; it is exercised by package tests only.

| Surface | Wiring |
|---|---|
| `MemoryPrefetch` | Active in `newCanonicalQueryRuntime` and canonical round preparation. |
| `SkillPrefetch` | Active, best-effort, per iteration. |
| `PrefetchRunner` | Outside the production call path. |
| `PrefetchCache` | Used by `PrefetchRunner`; not the cache behind active memory/skill prefetch. |

## Code References

| Boundary | Code reference | Why it matters |
|---|---|---|
| query construction | [`newCanonicalQueryRuntime`](../../../engine/query_runtime.go) and [`runCanonicalRoundPreparation`](../../../engine/round_lifecycle.go) | Starts memory once and skill discovery per iteration. |
| attachment collection | [canonical prefetch drain](../../../engine/round_lifecycle.go) | Adds results after a tool round for the next continuation. |
| memory ranking and budget | [`MemoryPrefetch.Start`](../../../engine/prefetch/memory.go) | Implements the blocking collect contract and result shape. |
| skill matching | [`SkillPrefetch.Start`](../../../engine/prefetch/skill.go) and [`findMatchingSkills`](../../../engine/prefetch/skill.go) | Owns matching and bounded rendering; collection semantics belong to the skill owner. |
| library runner | [`PrefetchRunner.RunPrefetch`](../../../engine/prefetch/runner.go) | Implements the disconnected generic runner. |
| cache eviction | [`PrefetchCache.Set`](../../../engine/prefetch/cache.go) | Defines TTL/priority library behavior. |

## Example

A user prompt containing a skill name can receive the skill body as a
`skill_prefetch` attachment after a tool round. Code that requires the skill
to run must still call the `Skill` tool; prefetch is an optimization, not a
guarantee.
