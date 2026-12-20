# 从行为定位源码

**Status:** current

**Last verified:** 2026-12-20

> **Ownership:** 根据生产调用与 Go 依赖图，区分 CLI 实际使用的包、特定入口的能力和独立开发工具。

从[入口](#composition-and-shared-runtime)找到调用方，再沿[引擎](#engine-modules)、[终端](#tui-modules)或[服务](#server-modules)追到具体符号。修改前找一次真实调用，并补一条拒绝、取消或恢复的测试。下面的依赖图是定位手段，单独的 import 无法证明某个功能已启用。

## 在当前平台复核

在仓库根目录运行下面两条命令。第一条列出本机默认构建可达的模块内包，第二条还包括[独立工具和示例](#packages-outside-the-released-cli-closure)。切换平台、build tags 或产品构建方式后应重新比较。

```sh
go list -deps -f '{{if .Module}}{{if .Module.Main}}{{.ImportPath}}{{end}}{{end}}' ./cmd/yhc
go list ./...
```

例如，`engine/filehistory` 确实出现在依赖中。沿 [`OpenRevisionJournal` 的调用方](../../engine/workspace_revisions.go)可以找到变更历史，沿[恢复入口](../../engine/workspace_restore.go)可以追到预览和执行。仅凭包名推断 `/rewind` 可用会得到错误结论。

## Wiring labels

- **active**: a production path constructs or invokes the stated responsibility.
- **entrypoint-specific**: active only in the named transport or process.
- **partially wired**: the package is reachable, but only part of the stated
  surface has production callers or the current implementation is deliberately
  incomplete.
- **outside released CLI closure**: the package compiles or has tests, but
  `cmd/yhc` does not import it transitively.

The execution authority is [`QueryEngine`](../../engine/engine.go), durable
[kernel validation](../../engine/query_kernel_selection.go), and the single
[ProjectGraph traversal](../../engine/graph_query_kernel.go). Direct `Query`
and supported new or resumed Sessions enter that Graph. Retired Legacy and
unpinned transcripts have no fallback executor.

## Enforced module directions

[quality/iteration.yaml](../../quality/iteration.yaml) 定义模块、受限依赖方向与风险检查。用 `make change-plan` 看本次差异归属，用 `go run ./scripts/iteration boundaries` 核对新增生产依赖。

Entrypoint adapters may compose and import engine/tool capabilities.
`engine-runtime` and `tool-runtime` production code may not import the CLI,
TUI, ACP, MCP, app-server, desktop or Web adapters. Test-only edges remain visible diagnostics but do
not satisfy or violate a production rule. `tools` remains flat: a new Go
package directory beneath `tools/` is rejected.

`go run ./scripts/iteration boundaries` is the executable no-new-edge oracle.
It compares global repository-internal base/head edge sets, so a rename or a
duplicate import does not manufacture a new edge. It fails only for a newly
introduced forbidden production edge or new flat-root package; existing edges
remain diagnostics under `boundaries --all`, not an exception list to expand.
This initial rule is deliberately narrower than a complete layer DAG.

## Composition and shared runtime

| 包与定位符号 | 适用范围与职责 | 详见 |
|---|---|---|
| `cmd/yhc` · [`main`](../../cmd/yhc/main.go) | **active** · Owns signal context and stable process exits. | [entrypoints and transports](platform/entrypoints-and-transports.md) |
| `cmd/yhc/cmd` · [`newRootCommand`](../../cmd/yhc/cmd/root.go) | **active** · Selects conversation, server, Goal, and administration processes. | [entrypoints and transports](platform/entrypoints-and-transports.md) |
| `engine` · [`NewQueryEngine`](../../engine/engine.go) | **active** · Owns conversation orchestration, durable session state, and provider-free administration hosts. | [query engine](runtime/query-engine.md) |
| `internal/buildinfo` · [`Current`](../../internal/buildinfo/buildinfo.go) | **active** · One renderer-neutral build identity feeds CLI, slash, MCP, and release metadata. | [entrypoints and transports](platform/entrypoints-and-transports.md) |
| `tools` · [`Registry`](../../tools/registry.go) | **active** · Dispatch inventory is distinct from the filtered model-visible projection. | [tool registry](capabilities/tool-registry.md) |
| `internal/webui` · [`Assets`](../../internal/webui/assets.go) | **entrypoint-specific: `serve app --web`** · Embedded same-origin UI assets and safe client projections; it owns no engine runtime. | [desktop workbench](desktop-workbench.md) |
| `internal/identity` · [`EnvPair`](../../internal/identity/env.go) | **active** · 维护当前环境变量名与兼容名。 | [configuration](platform/configuration.md) |
| `internal/statepath` · [`ProjectRoots`](../../internal/statepath/paths.go) | **active** · 解析规范状态目录与旧目录。 | [sessions](state/sessions.md) |
| `internal/statemigration` · [`OpenCanonicalStore`](../../internal/statemigration/runtime_store.go) | **active** · 打开受限的状态存储。 | [sessions](state/sessions.md) |
| `internal/browserpreview` · [`Serve`](../../internal/browserpreview/serve.go) | **entrypoint-specific** · 启动隔离浏览器预览。 | [desktop-computer-use](desktop-computer-use.md) |
| `internal/nativeuse` · [`Serve`](../../internal/nativeuse/serve_darwin.go) | **entrypoint-specific** · 在 macOS 上连接选中的原生窗口。 | [desktop-native-use-dependency-handoff](desktop-native-use-dependency-handoff.md) |

## Engine modules

| 包与定位符号 | 适用范围与职责 | 详见 |
|---|---|---|
| `engine/attachments` · [`Processor.GetAttachments`](../../engine/attachments/attachments.go) | **partially wired** · Canonical preparation calls the seam; the current processor contributes no attachments. | [context assembly](runtime/context-assembly.md) |
| `engine/auth` · [`NewCredentialStore`](../../engine/auth/auth.go) | **active** · Credential storage supports provider resolution; it is not an authentication protocol. | [model providers](platform/model-providers.md) |
| `engine/budget` · [`TokenBudget`](../../engine/budget/token.go), [`USDBudget`](../../engine/budget/usd.go) | **partially wired** · Budget types do not imply one fully enforced global budget. | [budgets and limits](runtime/budgets-and-limits.md) |
| `engine/commands` · [`Registry`](../../engine/commands/registry.go) | **active** · Owns contextual slash discovery, strict dispatch, tombstones, and atomic prompt-command generations. | [commands](capabilities/commands.md) |
| `engine/compact` · [`BuildLLMAutoCompact`](../../engine/compact/llm_compact.go) | **active** · Owns thresholds and summary mechanics beneath the Graph lifecycle. | [compaction](runtime/compaction.md) |
| `engine/config` · [`LoadEffectiveConfig`](../../engine/config/config.go) | **active** · Produces layered settings for composition roots. | [configuration](platform/configuration.md) |
| `engine/containment` · [`NewExecutionPolicySnapshot`](../../engine/containment/policy.go) | **active** · Immutable execution-policy identity is propagated, but the current adapter is ambient-host compatibility rather than OS containment. | [runtime services](platform/runtime-services.md) |
| `engine/context` · [`BuildUserContext`](../../engine/context/context.go) | **active** · Builds model context for canonical round preparation. | [context assembly](runtime/context-assembly.md) |
| `engine/cron` · [`InspectLegacy`](../../engine/cron/migration.go) | **entrypoint-specific: `migrate-state`; scheduler disconnected** · Owns canonical task storage and explicit legacy import; no released entrypoint starts `Scheduler`. | [runtime services](platform/runtime-services.md) |
| `engine/diagnostics` · [`Snapshot`](../../engine/diagnostics/types.go) | **active** · Renderer-neutral diagnostic schema; `QueryEngine` owns fact collection and redaction. | [commands](capabilities/commands.md) |
| `engine/errors` · [`IsAbort`](../../engine/errors/errors.go) | **entrypoint-specific: CLI; partially wired** · CLI exit mapping uses abort classification; the wider taxonomy is not runtime-wide authority. | [typed errors](runtime/typed-errors.md) |
| `engine/execution` · [`CallModel`](../../engine/execution/call.go), [`ExecuteCommittedToolCalls`](../../engine/execution/streaming.go) | **active** · Provider/stream mechanics feed Graph; they do not own traversal or admission policy. | [model and tool execution](runtime/model-and-tool-execution.md) |
| `engine/history` · [`Manager`](../../engine/history/history.go) | **entrypoint-specific: TUI** · Prompt recall is separate from durable transcripts. | [TUI architecture](tui/README.md) |
| `engine/hooks` · [`Executor`](../../engine/hooks/hooks.go) | **active** · QueryEngine owns synchronous and asynchronous hook lifetime. | [hooks](capabilities/hooks.md) |
| `engine/internal/mediaimage` · [`Inspect`](../../engine/internal/mediaimage/validate.go) | **active** · Shared strict image validation and deterministic recovery derivatives. | [transcripts](state/transcripts.md) |
| `engine/internal/mediastore` · [`Store`](../../engine/internal/mediastore/store.go) | **active** · Session-private durable media bytes and opaque references. | [transcripts](state/transcripts.md) |
| `engine/internal/promptrecord` · [`Record`](../../engine/internal/promptrecord/record.go) | **active** · Versioned ordered prompt codec for replay, queueing, fork, and export. | [transcripts](state/transcripts.md) |
| `engine/internal/providerorigin` · [`Origin`](../../engine/internal/providerorigin/origin.go) | **active** · Binds durable provider and reasoning origin to dispatch identity. | [model providers](platform/model-providers.md) |
| `engine/internal/workboard` · [`NewLogicalWorkAdapter`](../../engine/internal/workboard/adapter.go) | **active** · Authoritative logical-work store, projection, execution links, and explicit recovery. | [tasks and agents](runtime/tasks-and-agents.md) |
| `engine/mcp` · [`MCPClient`](../../engine/mcp/sdk_client.go) | **active** · Agent-side MCP client/manager; distinct from the standalone server. | [MCP](capabilities/mcp.md) |
| `engine/memdir` · [`BuildUnifiedMemoryPrompt`](../../engine/memdir/prompt.go) | **active** · Loads project/user memory into model context. | [memory directory](state/memory-directory.md) |
| `engine/messages` · [`NormalizeMessagesForAPI`](../../engine/messages/normalize.go) | **active** · Normalizes API sequences and preserves tool-call boundaries. | [model and tool execution](runtime/model-and-tool-execution.md) |
| `engine/model` · [`GetCapabilities`](../../engine/model/capabilities.go) | **active** · Capability metadata also feeds context limits and role selection. | [model providers](platform/model-providers.md) |
| `engine/notify` · [`NotificationManager`](../../engine/notify/notify.go) | **entrypoint-specific** · Constructed only by compositions that opt into notifications. | [notifications](platform/notifications.md) |
| `engine/onboarding` · [`CheckOnboardingNeeded`](../../engine/onboarding/onboarding.go) | **entrypoint-specific: TUI** · Interactive first-run surface. | [onboarding](platform/onboarding.md) |
| `engine/permission` · [`PermissionPrompter`](../../engine/permission/check.go) | **active** · Shared policy, reviewer, and durable settlement coordination. | [permissions](capabilities/permissions.md) |
| `engine/plugins` · [`Loader.BuildCommandGeneration`](../../engine/plugins/loader.go) | **active** · Host profiles compose installed packages. Prompt generations, validation and loaded package contributions have distinct lifetimes. | [plugins](capabilities/plugins.md) |
| `engine/prefetch` · [`MemoryPrefetch`](../../engine/prefetch/memory.go) | **partially wired** · Memory/skill enrichers are active; the generic runner is not. | [prefetch](runtime/prefetch.md) |
| `engine/provider` · [`NewRuntime`](../../engine/provider/runtime.go) | **active** · Provider selection, credentials, role routing, and bounded failover composition. | [model providers](platform/model-providers.md) |
| `engine/recovery` · [`TryPTLRecovery`](../../engine/recovery/ptl.go) | **active** · Bounded context, media, and output recovery feed canonical lifecycle decisions. | [recovery](runtime/recovery.md) |
| `engine/services` · [`BackgroundServices`](../../engine/services/background_services.go) | **partially wired; entrypoint-specific** · Engine-owned long-session services are enabled only by selected root entrypoints. | [runtime services](platform/runtime-services.md) |
| `engine/session` · [`QuerySessions`](../../engine/session/query.go), [`SessionService`](../../engine/session_service.go) | **active** · Durable discovery, resume, fork, export, delete, and recovery facade. | [sessions](state/sessions.md) |
| `engine/skills` · [`SkillRegistry`](../../engine/skills/skills.go) | **active** · Skill discovery and activation are capabilities, not an execution loop. | [skills](capabilities/skills.md) |
| `engine/storage` · [`ResultStorage`](../../engine/storage/persistence.go) | **active** · Persists oversized tool output out of band. | [large tool results](state/large-tool-results.md) |
| `engine/transcript` · [`Recorder`](../../engine/transcript/persist.go) | **active** · Append-only messages, checkpoints, prompt records, file state, and usage authority. | [transcripts](state/transcripts.md) |
| `engine/transport` · [`ProjectLifecycleEvent`](../../engine/transport/lifecycle_jsonl.go) | **entrypoint-specific: headless JSONL** · Projects validated canonical lifecycle facts and one final process result; legacy `StructuredIO` remains inactive. | [entrypoints and transports](platform/entrypoints-and-transports.md) |
| `engine/worktree` · [`Service`](../../engine/worktree/service.go) | **active** · Owns isolated Agent worktree launch, handoff, continuation, cleanup, and restart projection. | [tasks and agents](runtime/tasks-and-agents.md) |
| `engine/filehistory` · [`RevisionJournal.PrepareRestoreOperation`](../../engine/filehistory/restore_plan.go) | **active** · 准备受保护的文件恢复计划，执行前仍要复核。 | [sessions](tui/contracts/sessions.md) |
| `engine/internal/filelease` · [`TryExclusive`](../../engine/internal/filelease/unix.go) | **active** · 检查文件租约，具体实现随操作系统变化。 | [sessions](state/sessions.md) |
| `engine/internal/processtree` · [`Tree`](../../engine/internal/processtree/tree.go) | **active** · 约束宿主拥有的进程树的生命周期。 | [runtime-services](platform/runtime-services.md) |
| `engine/internal/providercost` · [`Bound`](../../engine/internal/providercost/stream.go) | **active** · 在流式调用中传递费用边界。 | [budgets-and-limits](runtime/budgets-and-limits.md) |
| `engine/internal/providerdiag` · [`Snapshot`](../../engine/internal/providerdiag/providerdiag.go) | **active** · 保留有限的提供方失败诊断。 | [model-providers](platform/model-providers.md) |
| `engine/provider/agenticdeepseek` · [`New`](../../engine/provider/agenticdeepseek/model.go) | **active** · 创建 DeepSeek 适配器。 | [model-providers](platform/model-providers.md) |
| `engine/provider/agenticglm` · [`New`](../../engine/provider/agenticglm/model.go) | **active** · 创建 GLM 适配器。 | [model-providers](platform/model-providers.md) |
| `engine/provider/agentickimi` · [`New`](../../engine/provider/agentickimi/model.go) | **active** · 创建 Kimi 适配器。 | [model-providers](platform/model-providers.md) |
| `engine/scheduling` · [`Policy`](../../engine/scheduling/policy.go) | **active** · 约束并发与输入排序。 | [scheduling-policies](runtime/scheduling-policies.md) |

## TUI modules

Every package in this table is reachable only through the TUI entrypoint.

| 包与定位符号 | 适用范围与职责 | 详见 |
|---|---|---|
| `internal/tui` · [`App`](../../internal/tui/app.go) | **entrypoint-specific: TUI** · Bubble Tea interaction shell and projection owner. | [TUI architecture](tui/README.md) |
| `internal/tui/attachments` · [`ResolveAttachment`](../../internal/tui/attachments/attachments.go) | **entrypoint-specific: TUI** · Composer path/media resolution, distinct from engine context enrichment. | [composer contract](tui/contracts/composer.md) |
| `internal/tui/keybindings` · [`NewResolver`](../../internal/tui/keybindings/resolver.go) | **entrypoint-specific: TUI** · Effective keymap and user overrides. | [editing contract](tui/contracts/editing.md) |
| `internal/tui/terminalcap` · [`Current`](../../internal/tui/terminalcap/capabilities.go) | **entrypoint-specific: TUI** · Terminal capability detection and conservative fallbacks. | [terminal lifecycle](tui/contracts/terminal-lifecycle.md) |
| `internal/tui/vim` · [`New`](../../internal/tui/vim/vim.go) | **entrypoint-specific: TUI** · Composer Vim-mode state machine. | [editing contract](tui/contracts/editing.md) |

## Server modules

| 包与定位符号 | 适用范围与职责 | 详见 |
|---|---|---|
| `server/acp` · [`NewAgent`](../../server/acp/agent.go) | **entrypoint-specific: ACP** · Owns per-session engines, protocol replay, negotiated extensions, and event projection. | [ACP adapter](platform/acp-adapter.md) |
| `server/mcp` · [`Serve`](../../server/mcp/server.go) | **entrypoint-specific: standalone MCP** · Dispatches tools directly and creates no conversation engine. | [MCP](capabilities/mcp.md) |
| `server/appserver` · [`New`](../../server/appserver/server.go) | **entrypoint-specific: `serve app`** · Authenticated loopback app-server, bounded session admission, replay-only durable history, and typed Desktop projection. | [desktop workbench](desktop-workbench.md) |

## Packages outside the released CLI closure

These are real library, compatibility, experiment, or test surfaces. Their
presence must not be reported as shipped runtime policy.

| Package | Current placement | Relevant architecture owner |
|---|---|---|
| `engine/agents` | 独立包 | [tasks and agents](runtime/tasks-and-agents.md) |
| `engine/analytics` | 独立包 | [budgets and limits](runtime/budgets-and-limits.md) |
| `engine/api` | 独立包 | [entrypoints and transports](platform/entrypoints-and-transports.md) |
| `engine/bridge` | 独立包 | [entrypoints and transports](platform/entrypoints-and-transports.md) |
| `engine/queue` | live input uses `RuntimeInputCoordinator` | [input queue](runtime/input-queue.md) |
| `engine/remote` | 独立包 | [entrypoints and transports](platform/entrypoints-and-transports.md) |
| `engine/state` | 独立包 | [runtime events](tui/contracts/runtime-events.md) |
| `engine/tasks` | active work ownership is elsewhere | [tasks and agents](runtime/tasks-and-agents.md) |
| `engine/toolhooks` | 独立包 | [hooks](capabilities/hooks.md) |
| `internal/tui/display` | active display-cell logic lives in `internal/tui` | [responsive layout](tui/contracts/responsive-layout.md) |

Development and verification commands are also outside the released CLI
closure. They may execute the product as a subprocess or inspect its source,
but they do not become runtime owners:

| Package | Current placement | Relevant owner |
|---|---|---|
| `scripts` | manifest command and build-dependency tests | [evolution process](../migration/GUIDELINE.md) |
| `scripts/cutover_recovery` | explicit cutover inspection and repair | [evolution process](../migration/GUIDELINE.md) |
| `scripts/docs_check` | documentation gate | [documentation policy](../contributing/documentation-policy.md) |
| `scripts/e2e` | deterministic real-binary correctness harness | [testing strategy](../contributing/testing-strategy.md) |
| `scripts/evaluation` | opt-in real-repository headless evaluation harness | [testing strategy](../contributing/testing-strategy.md) |
| `scripts/internal/ownedprocess` | bounded descendant-process ownership shared by test/evaluation harnesses | [testing strategy](../contributing/testing-strategy.md) |
| `scripts/iteration` | diff policy, evidence, boundary, and deep-discovery commands | [verification guide](../contributing/verification.md) |
| `scripts/migration_queue` | evolution-queue validator and renderer | [product evolution plan](../migration/PLAN.md) |
| `scripts/migration_scan` | dated repository/reference inventory | [project evolution status](../migration/STATUS.md) |
| `scripts/publication` | public-tree publication policy checks | [verification guide](../contributing/verification.md) |
| `scripts/reference_sync` | 同步与分析本地参考仓库 | [参考仓库同步](../guides/reference-sync.md) |
| `examples/plugins/project-turns` | 模块示例 | [模块装配](runtime/core-module-composition.md) |
| `examples/plugins/scoped-contributions` | 生命周期示例 | [模块装配](runtime/core-module-composition.md) |
| `scripts/worktree_audit` | worktree/session routing inspection | [verification guide](../contributing/verification.md) |

## Known partial boundaries

- Attachment enrichment is invoked but currently contributes nothing; TUI
  attachments are a separate active feature.
- The durable file-state cache and checkpoint repair support resume
  reconstruction. [Guarded restore](tui/contracts/sessions.md#guarded-file-restore) uses a separate revision journal for captured Write/Edit effects.
- Token, task, USD, context-window, and output limits have different wiring
  states; see [budgets and limits](runtime/budgets-and-limits.md).
- `engine/services`, plugins, and prefetch each combine active seams with
  disconnected helpers; their owning documents state the exact split.
- Historical `query_kernel_canary_stage` JSON remains readable for transcript
  compatibility, while current execution uses ProjectGraph terminology and one
  kernel owner.
- The P43 real-repository evaluation harness lives in `scripts/evaluation` and
  drives the public headless binary from outside the product closure. Its
  result is verification evidence, not another entrypoint or runtime owner.
