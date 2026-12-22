# 长期记忆与工作树隔离

**Status:** current
**Last verified:** 2026-08-07

> **Ownership:** 定位私有、团队与自定义 Agent 的记忆目录，核对索引和注入时机。

会话转到临时 worktree 后，工作目录与长期记忆根可能不同。写入前先核对项目根、记忆作用域和索引文件，避免把长期资料留在即将删除的目录里。

## 运行时职责

Persistent file memory is independent from transcript and compaction memory:

| Owner | Data |
|---|---|
| `engine/memdir` | project/user/team/Agent Markdown memory and indexes |
| `engine/compact.MemoryStore` | ranked session-derived entries used by prefetch and long-session services |
| transcript JSONL | durable conversation messages and session metadata |

`QueryEngine` owns the stable `MemoryProjectRoot` used for model-visible prompt
assembly. Child engines inherit that root, including worktree-isolated Agents.
This is deliberate: durable memory must not be written into an ephemeral
worktree that clean completion removes. Filesystem tools, project rules, and
project skills use the child worktree CWD independently. Session resume updates
the stable memory root to the restored session CWD.

## 路径与作用域

| Scope | Root |
|---|---|
| private | `GetAutoMemPathForProject(root)` |
| team | canonical absolute `YHC_TEAM_MEMORY_DIR` |
| Agent user | `GetMemoryBaseDir()/agent-memory/<agent>` |
| Agent project | `<root>/.yhc/agent-memory/<agent>` |
| Agent local | `<root>/.yhc/agent-memory-local/<agent>`; with `YHC_REMOTE_MEMORY_DIR`, `<remote>/projects/<sanitized-root>/agent-memory-local/<agent>` |

Auto memory is disabled by the explicit disable flag or simple/bare mode.
Library callers opt in through `QueryEngineConfig.EnablePersistentMemory`; that
keeps embedded runtimes from acquiring an implicit home-directory write owner.

## 记忆如何进入模型请求

`BuildUnifiedMemoryPrompt` creates enabled roots, emits the private/team write
policy, reads each `MEMORY.md` independently, and injects private before team.
Team content is wrapped in a marked shared-content element. Custom Agent memory
uses `BuildAgentMemoryPrompt` with one independently bounded index.

```mermaid
flowchart LR
    accTitle: Memory directory prompt inputs
    accDescr: Private, team, and custom-Agent memory files feed different model-visible prompts under one project root.
    Root["MemoryProjectRoot"] --> Private["private MEMORY.md"]
    Root --> Team["team MEMORY.md"]
    Root --> Agent["custom-Agent MEMORY.md"]
    Private --> Prompt["model-visible memory prompt"]
    Team --> Prompt
    Agent --> Child["child Agent system prompt"]
```

## 主题发现与快照

`ScanMemoryFiles` recursively discovers Markdown topic files, excludes every
`MEMORY.md`, reads bounded frontmatter, sorts newest first, and caps results.
`ScanMemoryDirectories` preserves private/team scope instead of merging their
independent directories into one authority.

For custom Agents, snapshot sources live under
`<root>/.claude/agent-memory-snapshots/<agent>`. User-scope Agent memory checks
strict timestamp metadata. Empty memory can initialize from direct snapshot
files; an older/missing sync marker yields an explicit keep-or-replace decision.
Keep advances only the marker. Replace removes only top-level local Markdown,
preserves other content, installs direct snapshot files, then advances the
marker after success.

## 共享写入的保护措施

Team-memory Write/Edit paths must pass both logical and filesystem-resolved
containment, including symlink chains and non-existent tails. The proposed full
content is scanned for bounded high-confidence credential formats before
persistence. Generic words such as `token` are not treated as credentials.

## 源码入口

| Symbol | Evidence |
|---|---|
| enablement and private roots | [`engine/memdir/paths.go`](../../../engine/memdir/paths.go), [`engine/memdir/paths.go`](../../../engine/memdir/paths.go) |
| unified and Agent prompts | [`engine/memdir/prompt.go`](../../../engine/memdir/prompt.go), [`engine/memdir/prompt.go`](../../../engine/memdir/prompt.go) |
| team containment and secret guard | [`engine/memdir/team.go`](../../../engine/memdir/team.go), [`engine/memdir/team.go`](../../../engine/memdir/team.go), [`engine/memdir/team.go`](../../../engine/memdir/team.go) |
| topic scan | [`engine/memdir/scan.go`](../../../engine/memdir/scan.go) |
| snapshot decision and mutation | [`engine/memdir/agent_snapshot.go`](../../../engine/memdir/agent_snapshot.go), [`engine/memdir/agent_snapshot.go`](../../../engine/memdir/agent_snapshot.go), [`engine/memdir/agent_snapshot.go`](../../../engine/memdir/agent_snapshot.go) |
| Write/Edit guards | [`tools/write.go`](../../../tools/write.go), [`tools/edit.go`](../../../tools/edit.go) |
| child stable-memory/worktree split | [`SubAgentExecutor.ExecuteAgent`](../../../engine/subagent.go) |

## 示例

```markdown
---
name: session-resume-boundary
description: Durable resume ownership
type: project
---

Transcript JSONL is the conversation authority; the live reducer is bounded.
```
