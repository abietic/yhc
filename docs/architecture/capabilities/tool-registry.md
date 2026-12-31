# 工具注册与模型可见性

**Status:** current
**Last verified:** 2026-12-31

> **Ownership:** `tools.Registry` 负责派发，`QueryEngine` 与 `AssembleToolPool` 决定模型能看到哪些工具。

`AllowedNames` 可以让模型看不到 Bash。要判断一次调用最终能否运行，还需核对注册表与权限策略。

[构建工具池](#构建工具池) · [注册与执行](#注册与执行) · [配置读写](#共享的-config-工具) · [边界情况](#必须保持的行为与边界情况) · [后台命令](#后台命令如何反馈进度)

## 工具调用经过哪些检查

注册表保存执行器和元数据，每轮发给模型的清单只包含其中一部分。即使调用方直接构造了 Bash 请求，也要解析注册项，核对参数、Plan 与重复调用限制、Hook 和[权限](permissions.md)。从模型清单隐藏一项工具不能代替拒绝规则。

## 内置工具组

每个受信 Go 宿主都编译同一份工具目录。`plugin_profile.modules` 选择目录中的内置能力组，第三方工具仍由其自己的模块注册。

```json
{
  "plugin_profile": {
    "version": 1,
    "modules": {
      "yhc.tools.web": false,
      "yhc.tools.mcp": false
    }
  }
}
```

省略所有 `yhc.tools.*` 选择时，目录保持当前完整顺序。`yhc.tools: false` 是总开关，会同时关闭各组。组开关不改变权限裁决或 `hideTools`，它们只决定内置行是否注册。

可通过 `yhc plugins disable yhc.tools.web` 或 `enable` 修改没有同名历史包的组。旧配置若已安装同名包，CLI 保持包优先。此时在 `plugin_profile.modules` 中显式写入 `"yhc.tools.web": false` 才是该内置组的配置入口。

```mermaid
flowchart TD
  accTitle: 工具目录的装配与共享
  accDescr: 主会话和子代理共享注册表，独立 MCP 服务从自己的注册表中选取允许导出的工具。
  S[plugin_profile.modules] --> P[RuntimeProfile]
  P --> C[受信内置目录]
  C --> R[主会话和子代理 Registry]
  C --> M[独立 MCP Registry]
  X[第三方模块工具] --> R
  X --> M
  M --> L[固定 MCP 导出范围]
```

| 组 | 代表工具 |
| --- | --- |
| `workspace` | Read, Edit, Write, Grep, Glob, LSP, Skill |
| `shell` | Bash, BashOutput, KillShell |
| `web` | WebFetch, WebSearch |
| `agents` | Agent, Task, TaskOutput, TaskStop, TeamCreate |
| `tasks` | TaskCreate, TaskGet, TaskUpdate, TaskList, TodoWrite |
| `interaction` | AskUserQuestion |
| `plan` | EnterPlanMode, ExitPlanMode |
| `runtime` | Monitor, Sleep, ToolSearch |
| `scheduling` | ScheduleCron, ScheduleWakeup |
| `mcp` | mcp_tool, ListMcpResourcesTool, ReadMcpResourceTool, McpAuth |
| `session` | Brief, Config, get_goal, update_goal |

| 配置动作 | 新会话中的效果 |
|---|---|
| 关闭 `yhc.tools.shell` | 内置 Bash 从注册表移除，主会话、子代理、ToolSearch 都无法使用它。 |
| 通过 `hideTools` 隐藏 Bash | 执行器已注册，模型的工具列表与 ToolSearch 省略 Bash。 |
| 通过 `denyTools` 拒绝 Bash | Bash 可以出现在列表中，实际调用经权限裁决拒绝。 |

[目录定义](../../../tools/registry.go) · [模块装配](../../../engine/plugins/runtime_profile_selection.go) · [会话与恢复测试](../../../engine/builtin_tool_groups_test.go)

## 构建工具池

`AssembleToolPool` snapshots enabled, non-hidden registry entries, then applies:

1. Optional whole-pool scope (`AllowedNames`).
2. Optional built-in selection (`BuiltInNames`); MCP tools are a separate
   partition and are not removed by built-in selection.
3. Simple-mode filtering of built-ins.
4. Blanket-deny permission rules.
5. The selected `core.toolVisibility` predicate, when configured.
6. Stable sorting within built-in and MCP partitions, followed by deduplication with built-ins first.

A selected predicate also scopes the conversation's built-in `ToolSearch` to
that round's advertised names. The default keeps the original registry-wide
search. Standalone MCP owns its published inventory. [Configuration and examples](../runtime/composition.md)

For each selected tool, `AssembleToolPool` includes host-owned `ToolImpl.Prompt`
instructions in that tool's model-visible description. It evaluates callbacks
outside the registry lock after pool filtering and decorates a copy of the
schema, so refresh does not duplicate instructions or mutate dispatch metadata.
Instructions already present in the description are not repeated.

The model
receives the instructions with the tool schema through the shared QueryEngine
path, including child Agents; this does not add a checker or another model call.
Tools without a registered prompt keep their existing descriptions. The Read
guidance distinguishes successful text replacement from behavioral verification.

QueryEngine translates `--tools` exclusions into deny rules as defense in
depth, builds the initial projection in `ToolUseOptions.Tools`, and installs
`RefreshTools`. Canonical ProjectGraph round preparation calls that refresh
only between completed tool rounds, so one model request sees a stable tool
surface.

QueryEngine restricts the assembly name scope for Plan Mode, unavailable
built-ins, and Goal visibility before tool instructions are evaluated. Child
prompt assembly also applies Plan filtering first. While Plan is Active, the
model sees only the explicit exploration and clarification allowlist,
TodoWrite for the current Session and Agent, Write/Edit for the plan-file
capability, and Exit.

Bash, Agent/background, ordinary project mutators,
unknown dynamic/MCP tools, and Enter fail closed. The same decision runs again
at execution, where Write/Edit must target the exact absolute session/Agent
plan file and cannot use prefix, traversal, cross-session, or symlink aliases.
Registry entries remain available for dispatch validation; Plan filtering does
not unregister them.

Active state comes from
`QueryEngine.PlanState`, not a transport-local flag. A committed Enter/Exit
therefore changes the model projection only when `RefreshTools` runs at the
next completed-round boundary; a denied, failed, or cancelled transition does
not refresh the surface. A resumed session retains its validated exact
Plan-file identity even when the current `HOME` differs; the engine carries
that capability through canonical tool context instead of letting tools
recompute another path.

## 注册与执行

File-tool read credit has an optional context-scoped owner. `WithFileReadGuards`
binds a `FileReadGuards` instance to Read/Write/Edit execution; callers without
it retain the process-global guard. These contexts neither change tool schemas
nor grant permission. Headless guard capture and cold handoff use isolated
owners, so another invocation's global read credit cannot authorize their edits.

Edit compares the bytes it will edit with the last complete text Read or
successful Write or Edit. If another writer changed the file, read the current
version again before retrying, even when the old text still occurs exactly once.
A partial reread cannot approve changed bytes until the pages cover that version.
Native file tools never create the legacy `RecordFileRead` marker. For
compatibility, Edit accepts an explicit complete marker without a content check.

An opt-in snapshot binds each entry to bytes observed by the file tool, its
relative path, size and partial/full state. Capture checks current bytes against
that evidence and detects concurrent owner updates. A later partial read keeps
the earlier complete observation; changed bytes cannot become freshly verified
full credit. Unknown observations, including PDF and raster-image reads, are not
certified. Bounds are 1024 entries, 4 MiB per file and 64 MiB total.

Restore validates the whole snapshot before creating a fresh owner. It rejects
changed bytes, noncanonical/outside paths, links, mixed file owners and special
mode bits. Partial-only entries remain unable to edit. Restored owners recheck
file bytes before granting Edit/Write read credit, including after later
observations.

Source timestamps are not reused as evidence. Ordinary filesystem
tools retain their existing external-actor race boundary between validation and
mutation; this does not make writes descriptor-pinned transactions. See the
[cold-recovery guide](../../contributing/evaluation/restore-workspace.md) for the
explicit launch and authority boundaries.

## 工具装配与职责分工

`RuntimeProfile.NewToolRegistry` is the production construction boundary. It
installs the built-in baseline first, then atomically adds enabled Go module
contributions. A `RuntimeModule.Tools` callback returns one complete `[]ToolImpl`
batch and the module's `Name` is that batch's owner. Every CLI, ACP and
conversation host obtains its registry from this boundary.

A child Agent borrows
its parent's registry and MCP manager. Each model round reapplies the child's
launch scope and the native visibility rules to the current inventory. SDK
callers passing an explicit `QueryEngineConfig.ToolRegistry` supply a fully
assembled registry. Use `profile.NewToolRegistry()` to include selected modules.

Installed `plugin.json` packages do not define executable Go handlers. Their
`mcpServers` are merged into the session's normal MCP configuration. A connected
server publishes `mcp__<server>__<tool>` through its exact connection-generation
owner. Refresh replaces that owner's full batch. Disconnect removes exactly that
batch. Disabling or uninstalling a package changes the next host assembly. A
live session retains its own manager until it closes.

```mermaid
flowchart LR
    accTitle: Tool registry ownership
    accDescr: A host merges the built-in baseline, selected Go modules and connected package MCP servers into one dispatch inventory.
    B["built-in baseline"] --> R["host tool registry"]
    G["模块工具 RuntimeModule.Tools"] --> R
    P["安装包中的 mcpServers"] --> M["MCP connection generation"]
    M --> R
    R --> E["QueryEngine dispatch"]
    R --> C["child Agent scope"]
    R --> S["model-visible projection"]
```

Go module canonical names and aliases share one namespace. An exact collision
rejects the whole module assembly. Built-in names and the reserved `mcp__`
prefix are also protected case-insensitively. The host assigns `module:<name>`
and origin `app`; its linked Go implementation declares the schema, handler
and effects.

Package MCP servers supply their remote name and schema. The
manager qualifies the name and assigns MCP origin, capabilities and connection
owner. If a refresh collides, that connection's previous rows are retired;
other owners keep their tools. `Registry.Get` rejects disabled
tools. `GetIncludeDisabled` is administrative and cannot bypass runtime policy.

`Registry.Resolve` atomically returns requested/canonical identity,
registered/enabled state, implementation, and the current capability
generation. Register, unregister, enable, disable, contract application, and
implementation update advance that generation. Aliases resolve to the
canonical implementation and share enable/disable/unregister behavior.

Immediately before a permission-bound execution, QueryEngine acquires an exact
requested/canonical/generation lease. Registry mutations wait until the lease
is consumed at dispatch, so a disable, unregister, alias replacement, or
implementation update cannot cross the final authorized generation.
Dynamic Agent descriptions are updated through the owning QueryEngine registry,
not the process-wide compatibility pointer. Starting an engine with a different
registry therefore cannot advance this registry's generation or invalidate an
unrelated in-flight permission action.

Dynamic MCP rows use the same generation and lease boundary. One connection
generation owns one complete registry contribution through
`ReplaceOwnedTools`; refresh replaces that owner's full set, reconnect removes
the retired owner and adds the new owner in one commit, and close removes only
the exact owner.

The registered implementation captures an exact SDK session
target. Replacement after permission but before lease acquisition fails the
generation check; replacement after lease acquisition waits for dispatch or
cancellation, and the dispatched implementation cannot re-resolve to a newer
MCP client.

EnterWorktree and ExitWorktree are reserved unavailable names, not default
tools. `Registry.Register` rejects either name as a primary name or alias, so
they cannot reappear in model-visible or dispatch inventory through a custom
registry. The final model-visible projection also removes caller-supplied
reserved schemas when an SDK supplies tools without a registry.

Canonical
admission recognizes old transcript calls before input parsing, hooks,
permissions, or execution. The exported Go constructors are compatibility
stubs with no Git or process-CWD behavior; supported worktree isolation
remains an `Agent(isolation="worktree")` child-CWD capability backed by the
parent QueryEngine's durable lifecycle service.

`ToolImpl` metadata affects independent MCP-server strict mode, QueryEngine's
permission action, concurrency, result budgeting, interrupt behavior, tool
prompts, and custom validation. `ToolCapabilities` is host-owned evidence for
origin, action family, network, child, dynamic, direct-interaction, and shell
completeness; every default built-in declares it, and discovered MCP tools are
dynamic/network-capable. Registration metadata never becomes user authority.
Missing or external capability facts require a person in Auto unless exact
user authority covers the action.

`WebSearchTool` snapshots the optional `YHC_DEEPSEEK_SEARCH_API_KEY` environment
credential when the registry is built. With that explicit credential, ordinary
WebSearch calls first use DeepSeek's standalone Search JSON API; no provider
switch or native Responses `web_search` support is required. Without it, the
tool uses DuckDuckGo. The dedicated variable can reference the same key used by
the model (`export YHC_DEEPSEEK_SEARCH_API_KEY="$PROV_API_KEY"`), but the tool does
not infer credentials from unrelated provider accounts or proxy endpoints.

Both backends keep the existing query/domain schema, result limit, and final
allow/block filtering. DeepSeek summaries are preferred over short snippets;
page bodies are not requested. Queries beyond its 128-character limit, empty
results, known HTTP failures, and unbudgeted transport failures use DuckDuckGo.

The bearer key goes only to the fixed official HTTPS endpoint; paid redirects
and automatic retries are disabled. Cancellation reaches both requests and
prevents starting a fallback after cancellation. The primary gets at most ten
seconds within a shared 30-second deadline for the whole search, including
fallback. No server error body is exposed.

The default registry serves ordinary CLI/TUI, headless, ACP, child Agent, and
standalone MCP dispatch; no benchmark-only search implementation is installed.
QueryEngine supplies its existing usage scope during canonical tool execution.
A budgeted invocation without a matching request-price route uses the free
backend before paid admission.

An ambiguous paid response under a cost/token
budget retains its liability and stops execution instead of issuing a fallback.
Request units and native-currency reservation semantics are owned by
[`budgets-and-limits.md`](../runtime/budgets-and-limits.md). WebFetch continues
to use its existing direct-page implementation; this change integrates Search.

WebFetch downloads use the caller's cancellation, a 30-second HTTP timeout,
and a 5 MB body limit. Response media metadata and byte signatures select
text extraction before either raw output or a model summary. HTML and XHTML
are converted to readable text. JSON, XML, and other textual responses retain
their source markup and whitespace.

Text PDFs reuse Read's local Poppler
extraction and optional `pages` range, with at most 20
pages per request; PDFs over 10 pages require an explicit range. The existing
byte offsets address extracted text within that selection. PDF extraction
retains Read's subprocess deadlines and text limit, removes its private
temporary file on exit, and reports missing parsers, image-only PDFs, or other
unsupported binary content before any summary call. It never sends document
bytes to the summary model.

WebFetch's optional model
summary uses the caller's cancellation and deadline through `SideQuery`,
alongside the configured provider's transport limits. Admission waits and
reasoning share that caller lifetime. Cancellation after dispatch retains the
normal unknown-usage fence when a final receipt is unavailable.

Foreground `BashTool` formats captured results through
[`formatShellResult`](../../../tools/bash.go). Command echoes have a separate
512-byte preview budget; the tool-call input retains the full command, so a
long script is not repeated in full. Stdout and stderr each have a 10,000-byte
preview budget, including truncation notices. Oversized previews retain the head and
tail without splitting valid UTF-8, so final test summaries remain visible.

The combined result stays within 30,000 bytes and preserves the existing
nonzero-exit, timeout, and cancellation markers. Commands up to 512 bytes keep
their existing echoed text.
On a timeout or cancellation, Bash keeps the output it already captured and
reports the interruption in the final progress event.

前台 Bash 收到完整终态记录后才报告退出码。比如 `(exit 7)` 只退出子 Shell，模型仍能看到退出码 7。若持久 Shell 在派发后退出、超时或被取消，且终态记录缺失或损坏，工具保留可用的输出预览，返回 `tools.ErrToolResultUnknown`。排队时取消还没有派发命令。

后台启动只确认任务已接收。`BashOutput` 和 `Monitor` 在丢失终态记录时保留核对提示。等待输出超时不影响仍在运行的命令。

文件工具打开文件时可能已经创建或截断了文件。随后写入或关闭失败，或队友提交计划时邮箱追加结果无法确认，也返回同一个错误。前台子代理会把未确认的结果传回父回合。引擎停止模型续调，保留未结清的审批记录，等待[人工核对](../../guides/sessions.md#工具执行到一半时进程退出了)。[跨进程回归测试](../../../engine/external_receipt_recovery_test.go)

[`LSP`](../../../tools/lsp.go) 用 ripgrep 搜索工作区文本，最多展示 50 个候选位置，并标明结果截断。它不能区分同名接收者、作用域或构建条件。`hover` 仅在找到单个候选时展示该处上下文，多个候选时列出位置和匹配行，未命中时标明展示的是查询处源码。搜索或文件读取失败会返回错误。取消会终止正在运行的搜索。

`definition`、`references` 和 `hover` 的 `line` 从 1 开始，`character` 从 0 开始，按 Unicode 码点计数。例如在 `变量.Quote` 中，`Q` 位于第 3 列（`character=3`）。位置必须落在标识符上。`symbols` 接受单行名称前缀。导航结果不授予 `Edit` 所要求的完整读取资格。

Non-empty text `Read` windows retain their numbered content and append a bounded
`Partial Read` notice when the selected window omits lines. The notice gives
the actual displayed range and total line count, including default-window and
hard-limit truncation. The input `offset` is zero-based, `line` is a one-based
centering target, and displayed line numbers start at one.

Complete windows
omit the notice. Within the existing per-line truncation limit, text after the
line-number prefix preserves source tabs and spaces so it can be copied into
an exact `Edit.old_string`. Read does not expand tabs for terminal layout;
terminal consumers own that rendering. This notice describes the current view, not edit
admission: a prior complete read or successful Write/Edit remains sufficient
after a narrower reread.

Read sends PNG, JPEG and static WebP files through the existing supplemental
attachment collector instead of formatting binary bytes as text. The active
model must accept images and the entrypoint must provide a collector. The tool
checks decoded dimensions before decoding pixels, limits each file to 5 MiB and
25 million pixels, and takes MIME type from the bytes.

Original encoded bytes
remain in the canonical attachment. Pass `preserve_image_encoding: true` when
exact pixel values matter to skip YHC's automatic transport image conversion.
The selected provider still applies its own image processing.
Unsupported encodings, invalid content, cancellation
or absent media delivery return a tool error without establishing read credit.
SVG continues through the ordinary text-window and Edit path. A successful
visual read records only unverified observation for cold guard capture.

Edit and overwriting Write require complete read/write state. On Linux and
macOS, Read can combine numbered pages and UTF-8 byte ranges from long lines within one guard owner and
session, thread, and Agent identity. An explicit owner also supports standalone
calls without a runtime identity. Each range must come from the same file bytes.
Read announces when the ranges cover every line.

If text is still missing,
Edit and Write can identify the next line page or byte offset to read. The
write tools verify the file against that evidence before modifying it. This path uses the existing
4 MiB file verification bound. Shell reads supply no read credit. Incomplete
ranges stay process-local and must be collected again after restore. A
workspace restore retains complete coverage for matching, unaffected paths.

`DefaultPermissionAllowed` 表示该内置动作符合[默认许可条件](permissions.md#必须保持的行为与边界情况)。工具仍可能改变持久状态，明确的拒绝或询问规则仍然有效。修改元数据会推进注册代次。Plan 单独执行工具清单检查，独立 MCP 还要核对[服务的注册范围](mcp.md#独立对外提供服务)。

## 共享的 Config 工具

`ConfigTool` is a normal permission-gated write tool, not a separate settings
store or a runtime-control shortcut. It uses `engine/config.SettingsSnapshot`
and `SettingsPatchContext`, shared with TUI, CLI and the AppServer settings
API. The settings owner supplies validation, provenance, revision CAS,
locking and atomic replacement; caller cancellation reaches that boundary.

The default scope is project. QueryEngine injects its trusted workspace with
`WithExecutionCWD`, including child engines; model input cannot choose a path
or change process CWD. User scope must be explicit. Persisting defaults does
not rebind the current model or permission mode. Plan filtering, explicit deny,
capability generation and dispatch leases remain authoritative. Standalone MCP
does not expose Config.

Both `setting/value` and legacy `action/key/value` forms are supported for the
shared allowlist. Only `permissions.defaultMode` and `provider.baseURL` alias
`permission_mode` and `api_base_url`. `null` removes an override. List/get
return scoped values, provenance and revision, never unknown file fields.

An explicit stale revision is rejected without retry. Without a revision,
the adapter reads a snapshot and performs the same compare-and-set write.
Credentials, rule arrays, hooks, compaction and memory are rejected without
echoing submitted values. Native integers outside the float64-safe range are
rejected; string-form JSON preserves precision before shared validation.

The old `.yhc/settings.json` writer and its private store helpers are retired.
Config does not read, migrate, delete or redirect to that store or its old
`YHC_CONFIG_DIR` override. The explicit `SettingsMigrationSpec` retains its
historical serialized format, not an automatic runtime-defaults migration.
Examples and recovery guidance are in the
[configuration guide](../../guides/models.md#用-config-工具修改设置).

## 必须保持的行为与边界情况

- Registry completeness is required for dispatch even when a tool is not model
  visible in the current iteration.
- Permission-bound dispatch must use the exact resolution generation and
  execution lease; a prior `Get` result is not equivalent authority.
- Engine-owned metadata updates must target the engine registry. The exported
  default registry remains a compatibility fallback, not a cross-engine write
  owner.
- Built-in and MCP ordering is deterministic for prompt-cache stability.
- Built-in selection applies only to built-ins; explicit whole-pool scoping can
  restrict both partitions.
- A nil selection means no extra built-in restriction. An explicit empty
  selection exposes no built-ins.
- Registry changes become model-visible only at the safe refresh boundary; do
  not mutate a tool list while a model call is in flight.
- MCP publication changes the complete registry immediately and the model
  projection on its next safe assembly. It never edits an already submitted
  request.
- Equivalent CLI, ACP, leader, and child-agent behavior depends on using this
  assembly boundary instead of transport-local filtering.
- Hiding a Plan-disallowed tool is usability only; direct calls from an old
  transcript or caller must still fail at `executeToolCall`.
- Reserved unavailable built-in names fail before parsing or registry lookup
  and cannot be restored through `Registry.Register`.
- Exact-path and symlink checks run at admission, after supported input
  rewrites, and immediately before dispatch; complete resolved
  representations and containment are part of the settled action binding.
  The generic Write/Edit tools do not yet use descriptor-relative no-follow
  opens, so this does not claim to eliminate a hostile same-user change after
  the dispatch linearization point.
- `TodoWrite` 由宿主注入可信的会话与 Agent 身份。父子清单分开，模型不能自行选择分区。持久化与独立服务的差异见[任务状态的归属](../runtime/tasks-and-agents.md#任务与执行状态由谁维护)。

## 源码入口

- [`Registry` and `ToolImpl`](../../../tools/registry.go)
- [`Registry.Register`](../../../tools/registry.go)
- [`RegisterDefaults`](../../../tools/registry.go)
- [`SetAgentTypeDescriptionsForRegistry`](../../../tools/agent.go)
- [`TodoWriteTool`](../../../tools/todo_write.go)
- [`ConfigTool`](../../../tools/config.go)
- [`SettingsSnapshot` and `SettingsPatchContext`](../../../engine/config/workbench_settings.go)
- [`SettingsMigrationSpec`](../../../tools/config_migration.go)
- [`Registry.List`](../../../tools/registry.go)
- [`Registry.ReplaceOwnedTools`](../../../tools/registry.go)
- [`Registry.RemoveOwnedTools`](../../../tools/registry.go)
- [`ToolPoolOptions` and `AssembleToolPool`](../../../tools/tool_pool.go)
- [`ToolSelection` and `ParseToolSelection`](../../../tools/presets.go)
- [`ReadTool`](../../../tools/read.go) owns text-window feedback and read-state recording.
- [`FileReadGuards.Snapshot` and `RestoreFileReadGuards`](../../../tools/read_guard_recovery.go) own opt-in content-bound read-credit capture and restoration.
- [`RecordFileRead` and `HasFileBeenRead`](../../../tools/read_state.go) own complete-read admission state.
- [`editToolPrompt` and `readToolPrompt`](../../../tools/tool_prompts.go) describe the same rule to the model.
- [`QueryEngine.modelVisibleTools`](../../../engine/engine.go)
- [`PlanState` transition owner](../../../engine/plan_state.go)
- [Central Plan tool policy](../../../engine/plan_tool_policy.go)
- [`executeToolCall` Plan defense](../../../engine/tool_execution.go)
- [`standaloneMCPToolExposable`](../../../server/mcp/server.go)
- [Canonical refresh boundary](../../../engine/round_lifecycle.go)

## 相关记录

Tool-call ordering is documented in [`model-and-tool-execution.md`](../runtime/model-and-tool-execution.md).
Migration decisions remain in [`migration/PLAN.md`](../../migration/PLAN.md).

## 后台命令如何反馈进度

Background Bash exposes a bounded preview of recent captured output through
`BashOutput` and `Monitor` while the command runs. Both tools return the preview
on request and leave the completed result available. `BashOutput` consumes the
completed-result preview once. Terminal state remains visible on later reads
and survives an optional regex filter. Invalid filters leave output available.

Records belong to one process-local ShellManager identity. `KillShell` and
`KillAll` terminate the owned shell generations and discard their background
records. Canceling a background launch prevents it from starting a replacement
shell. Foreground command exit markers retain their existing
tool-return semantics; ordinary nonzero exit does not become an engine exception.

`Monitor` reads the current status and optional tail of the same owned
background Bash record. It returns immediately and leaves pending output
available for `BashOutput`. Terminal status and exit information remain
available after the output is read.

A positive Bash `timeout` sets the execution limit in milliseconds in either
mode, up to 600,000 ms. The default is two minutes in the foreground and ten
minutes in the background. When a caller's context ends while a command waits
for its foreground shell, Bash returns the deadline or cancellation result
without submitting that command. The active command can finish in its shell.

`BashOutput` reads immediately by default. With `wait=true` it waits for the
owned command to complete, for caller cancellation, or for `timeout_ms` (default
30,000; range 1–120,000). The duration parameter requires `wait=true`. Expiry
returns a running state and leaves the command running; it does not change
Bash's execution timeout. Cancelling a wait does not stop the command or consume
pending output. Concurrent readers still consume the completed preview once.
Waiting requires the existing process-local completion record and does not add
a persistence or cold-resume capability.
