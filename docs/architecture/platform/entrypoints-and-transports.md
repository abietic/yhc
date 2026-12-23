# 命令入口与传输方式

**Status:** current
**Wiring:** supported composition roots are active; legacy structured and remote transport surfaces remain inactive
**Last verified:** 2026-12-23

> **Ownership:** 定位命令行程序、协议服务及实际接入生产路径的传输组件。

相关资料　[MCP 客户端与独立服务](../capabilities/mcp.md)

从命令名查入口实际创建的运行时、传输方式和后台服务。例如，独立 MCP 服务会构建工具注册表，无需启动完整的对话循环。

[已接入的入口](#生产入口) · [未激活的协议](#尚未接入的传输方式) · [生产调用](#源码入口) · [示例](#示例)

## 生产入口

这张图用于先判断进程边界，再追查询行为。`yhc serve mcp` 是直接 registry dispatch，
所以它没有会话恢复或模型循环。`serve app` 先由 AppServer 接住 HTTP/SSE，再为激活的
session 构造 engine。

```mermaid
flowchart LR
    accTitle: Executable entrypoints and runtime owners
    accDescr: Conversation, Goal, and ACP processes create QueryEngine instances; standalone MCP creates only a direct tool registry.
    Cobra["cmd/yhc Cobra root"] --> TUI["default TUI"]
    Cobra --> Plain["--plain REPL"]
    Cobra --> Headless["exec / --print compatibility"]
    Cobra --> GoalRun["goal run"]
    Cobra --> ACP["serve acp over stdio"]
    Cobra --> App["serve app over loopback HTTP"]
    Cobra --> MCP["serve mcp over stdio"]
    Cobra --> Admin["version / completion / administration"]
    TUI --> Engine["QueryEngine"]
    Plain --> Engine
    Headless --> Engine
    GoalRun --> Engine
    ACP --> Engine
    App --> AppServer["server/appserver"]
    AppServer --> Engine
    MCP --> Registry["standalone tools.Registry"]
```

| 命令入口 | 用法与输出 | 运行边界 |
|---|---|---|
| `yhc`、`yhc --plain` | 全屏终端或逐行对话 | 共用 `QueryEngine`。默认由 Bubble Tea 显示事件和快照，Plain 通过逐行输入处理命令和提示 |
| `yhc exec`、`yhc -p` | 接收提示参数和标准输入，输出 text、JSON 或 JSONL | 各执行一次请求。根命令直接接提示参数时必须带 `-p` |
| `yhc goal run` | 必填 `--resume SESSION_ID` 和正数 `--max-continuations N`，输出 text 或 JSON | 只执行已有目标的匹配续跑项，不接收新提示。见[目标入口](../runtime/goals.md#哪些入口能继续) |
| `yhc resume` | 接受会话 ID，打开配置的交互终端 | 要逐行继续，用 `yhc --plain --resume SESSION_ID`。要从脚本提交新请求，用 `yhc exec --resume SESSION_ID` |
| `yhc serve acp` | ACP SDK，标准输入和输出 | 一个 Agent 管理多个 ACP 会话，各有自己的引擎 |
| `yhc serve app` | 回环地址上的认证 HTTP 和 SSE，可启用同源 Web UI | 按需为激活的桌面会话创建引擎 |
| `yhc serve mcp` | MCP SDK，标准输入和输出 | 直接暴露独立工具清单，无对话循环 |
| `yhc version`、`yhc completion` | 版本信息或 shell 补全脚本 | 无需初始化模型或会话 |

下面是标准构建中可从帮助发现的管理命令。用 `yhc <命令> <子命令> --help` 核对参数，尤其是删除和恢复所需的标识与证明。

| 管理入口 | 操作对象 | 副作用与限制 |
|---|---|---|
| `yhc sessions list`、`yhc sessions resume` | 已保存的会话 | 列表支持分页和搜索。恢复只校验并报告结果，随后退出 |
| `yhc sessions rename`、`yhc sessions export`、`yhc sessions fork` | 名称、Markdown 导出、子会话 | 分叉先提交子会话，再验证能否激活 |
| `yhc sessions delete` | 精确会话 ID | [删除记录和关联数据](../../guides/sessions.md#清空上下文恢复文件和删除记录)会直接执行，不恢复工作区文件 |
| `yhc sessions recover-workboard`、`yhc sessions recover-history` | 工作板、工作区历史 | 前者需要工作板身份、版本和 `--acknowledge-data-loss`。后者从标准输入读取来源证明，另验摘要、迁移 ID 和目标绑定 |
| `yhc config show`、`yhc doctor` | 有效配置及来源、诊断 | 解析路由，不探测提供方连通性 |
| `yhc config settings`、`yhc config set`、`yhc config reset` | [共享设置](../../guides/models.md#编辑持久默认值) | 分别查看、写入和移除指定作用域的覆盖值 |
| `yhc mcp list`、`yhc mcp get` | 已配置的服务 | 不启动或连接服务，健康状态为 `unprobed` |
| `yhc plugins list`、`yhc plugins validate`、`yhc plugins reload` | 当前版本与候选配置 | 验证不切换版本，重载只更新本次管理进程 |
| `yhc plugins install`、`yhc plugins uninstall`、`yhc plugins enable`、`yhc plugins disable`、`yhc plugins select` | [本地包、模块和角色选择](../capabilities/plugins.md) | 更新持久配置，影响后续启动的宿主 |
| `yhc usage inspect` | [启用后保留的用量记录](../../guides/usage.md) | 只读 JSON，不授予续跑或消费权限 |
| `yhc permission-review-audit report`、`yhc permission-review-audit delete` | 本地脱敏评审记录 | 分别生成报告、删除记录 |
| `yhc migrate-state inspect`、`yhc migrate-state apply` | 指定来源的旧版状态 | 先检查，再显式导入 |

TUI, plain, headless, ACP, and child-Agent conversation entrypoints all use
`NewQueryEngine` and therefore enter the same compiled ProjectGraph. New root
Sessions pin `project_graph/v1/full`; supported resumed and child Sessions keep
their durable ProjectGraph stage. Retired Legacy, unpinned, invalid-stage, and
unknown-version transcripts remain inspectable but fail continuation before
model/tool work or transcript rewrite. The standalone MCP server bypasses
`QueryEngine` and exposes tools directly, so it does not create a conversation
Graph.

`serve app` is a Desktop transport rather than a second conversation runtime.
It binds a random bearer capability to a loopback authority and accepts neither
arbitrary listen hosts nor renderer-supplied workspace paths. The Electron host
first exchanges a selected workspace for a short-lived opaque handle, then uses
that handle to create a session.

Durable sessions may be listed and their
transcripts paged without constructing `QueryEngine`; selecting one reconstructs
chat history only. The first submitted prompt attaches/resumes its exact durable
session and then starts the turn. Snapshot and SSE data are bounded typed
projections: safe Markdown is rendered client-side from text, and pending
permission, question, Plan approval, and repeated-tool decisions are resolved
through typed interaction requests.

The Activity panel is a semantic lifecycle
projection, not a raw event-stream dump. See the [Desktop workbench
architecture](../desktop/README.md) for boundary details.

共用 ProjectGraph 的入口未必能领取目标。TUI、Plain、桌面 AppServer、专用 `goal run` 和完成协商的 ACP 分别有自己的控制与领取方式，见 [Goal 入口对照](../runtime/goals.md#哪些入口能继续)。

`exec` owns a deterministic process contract. With no positional prompt, or
with the explicit `-` sentinel, it reads stdin. When both a prompt and piped
stdin are present, stdin is appended inside an explicit `<stdin>` block rather
than discarded. `--output-format text` writes only assistant/command output to
stdout; diagnostics go to stderr. `--output-format json` writes exactly one
schema-versioned result object containing status and exit code.

`--output-format jsonl` writes a version-1 stream of `event` records followed
by exactly one `result` record. Event records keep only bounded
Session/thread/turn identity, sequence, UTC timestamp, causation, and a closed
payload union: validated canonical assistant/tool lifecycle, typed command
result, compact boundary, max-turn status, or user interruption.

Legacy assistant/stream/tool-result events are skipped rather than duplicating
the canonical facts. Invalid canonical payload or invalid UTF-8 fails the output
boundary. Process exits remain `0` for completion, `1` for runtime failure,
`2` for usage/validation, and `130` for cancellation.

The JSONL caller explicitly requests assistant and command output, matching the
content already visible in text/JSON modes. Tool input, progress, and output
come only from the engine's validated canonical projection, which redacts
credential-like values before the transport. The final error passes through
the same headless redaction owner as JSON. JSONL does not make headless
interactive: permission and Plan requests still fail closed without a live
adapter, and `-y` retains its existing explicit bypass meaning.

This bounded process stream is deliberately separate from AppServer protocol
version 2. JSONL has no replay ID, reconnect cursor, interaction settlement, or
Desktop session lease; AppServer keeps those long-lived concerns in its
`WireEvent` and snapshot owners. Both transports consume engine-owned facts,
but neither wire schema embeds or versions the other.

[会话管理引擎](../../../engine/session_administration.go)复用 `SessionService`。列出会话无需编译 ProjectGraph。恢复和分叉会验证持久化内核及对应检查点，关闭时不会补写第二个目标检查点。分叉验证失败时只清理本次创建的子会话。具体边界见[会话存储](../state/sessions.md)。

[诊断入口](../../../cmd/yhc/cmd/diagnostics_extensions.go)加载配置失败时，`config show` 返回错误，`doctor` 把失败列在检查结果里。插件候选验证失败时保留原有版本。插件安装和选择由[本地配置管理](../../../cmd/yhc/cmd/plugin_selection.go)负责。CLI 没有插件市场，也没有 `mcp add` 或 `mcp remove`。

[共享运行参数](../../../cmd/yhc/cmd/root_runtime.go)只绑定到根命令、`exec`、`goal run`、`resume`、`serve acp` 和 `serve app`。使用子命令时，参数放在该子命令之后。`serve mcp`、`version` 和 `completion` 会拒绝模型、权限和内置工具选择参数。独立 MCP 的默认日志只记录工具名、字节数、结果状态和耗时，省略参数、结果正文和原始工具错误。

Runtime semantics for Graph interrupts belong to
[`query-engine.md`](../runtime/query-engine.md) and
[`permissions.md`](../capabilities/permissions.md). At the transport boundary,
an unresolved permission, question, or Plan approval
returns a durable `waiting_input` boundary rather than retaining a transport
callback as runtime truth. The TUI can answer the reprojected owner-scoped
request and schedule its typed decision immediately.

ACP drives the same
interrupt inside a Prompt: it requests protocol permission, enqueues the
targeted decision, and continues that Graph turn. On ACP Resume/Load, a pending
durable request is resolved and resumed before a new user prompt is accepted.

The plain REPL now does the same: its event driver renders the exact request,
enqueues the typed response, claims the one decision item, and continues the
same turn; after resume it settles a pending request before accepting new
input. Headless has no interaction provider and reports `waiting_input`
fail-closed. The standalone MCP server does not register Plan-transition
tools. No transport synthesizes a model-visible approval turn or a generic
permission grant.

ACP does not project transient provider argument fragments. The canonical
lifecycle emits one tool start for each committed invocation, then emits one
redacted complete effective input after permission settlement and immediately
before dispatch. A prompt-scoped ACP ledger de-duplicates the start and
projects that later input, replacement-safe progress, and one terminal result.
Current ordering and delivery limits are owned by
[`acp-adapter.md`](acp-adapter.md).

Provider fallback visibility is transport-specific but derives from the same
typed model-attempt event. TUI shows one warning for the later safe `started`
attempt; Plain and Headless write it only to stderr; ACP sends the private
`_session/status` extension; library callers receive typed events without a
forced writer. The notice never enters assistant history, transcripts, or
structured headless output. Detailed admission and disposal semantics belong
to [`model-providers.md`](model-providers.md#过载时的切换上限).

## 尚未接入的传输方式

P52.1 production-wires only `engine/transport`'s versioned lifecycle projector
and writer to headless `exec`. Its older bidirectional `StructuredIO` and
`StreamAdapter` remain disconnected, as does all of `engine/remote`.

| Package | Implemented surface | Wiring status |
|---|---|---|
| `engine/transport` legacy surface | JSON `StructuredIO` and the unversioned `StreamAdapter` | Disconnected; only `LifecycleWriter` and `ProjectLifecycleEvent` are active through headless JSONL. |
| `engine/remote` | stdio/TCP newline-delimited JSON transports and `SessionServer` | Disconnected; the type named `WebSocketTransport` uses `net.Conn` TCP framing, not a WebSocket protocol. |

These inactive surfaces must not be described as the transport used by IDEs or
the current SDK path. ACP stdio remains the production IDE-facing protocol
entrypoint.

## 源码入口

| Symbol | Evidence |
|---|---|
| root command tree and mode selection | [`newRootCommand`](../../../cmd/yhc/cmd/root.go), [`runRoot`](../../../cmd/yhc/cmd/root.go) |
| TUI and plain engine construction | [`runTUI`](../../../cmd/yhc/cmd/root.go), [`runPlainREPL`](../../../cmd/yhc/cmd/root.go), [`drivePlainQueryEvents`](../../../cmd/yhc/cmd/root.go) |
| headless input, result, and renderer ownership | [`newExecCommand`](../../../cmd/yhc/cmd/headless.go), [`resolveHeadlessPrompt`](../../../cmd/yhc/cmd/headless.go), [`renderHeadlessResult`](../../../cmd/yhc/cmd/headless.go) |
| dedicated Goal continuation process | [`newGoalCommand`, `newGoalRunCommand`, and `driveHeadlessGoal`](../../../cmd/yhc/cmd/headless_goal.go) |
| sessions administration tree and renderer | [`newSessionsCommand`](../../../cmd/yhc/cmd/sessions.go), [`renderSessionAdministrationSuccess` 与 `renderSessionAdministrationFailure`](../../../cmd/yhc/cmd/sessions.go) |
| provider-free session-service host | [`NewSessionAdministrationEngine`](../../../engine/session_administration.go) |
| provider-free diagnostic/extension host | [`NewInspectionAdministrationEngine`](../../../engine/inspection_administration.go), [`newConfigCommand`](../../../cmd/yhc/cmd/diagnostics_extensions.go) |
| process exit taxonomy and signal context | [`ExitCode`](../../../cmd/yhc/cmd/cli_errors.go), [`main`](../../../cmd/yhc/main.go) |
| build identity | [`buildinfo.Current`](../../../internal/buildinfo/buildinfo.go), [`newVersionCommand`](../../../cmd/yhc/cmd/version.go) |
| ACP stdio bootstrap and per-session engine identity | [`newServeACPCommand`](../../../cmd/yhc/cmd/serve_acp.go), [`server/acp.Agent.createEngine`](../../../server/acp/agent.go) |
| ACP event, Plan resolution, and canonical tool lifecycle projection | [`server/acp.Agent.resolveProjectGraphPermission`](../../../server/acp/agent.go), [`server/acp.Agent.streamEvent`](../../../server/acp/agent.go), [`acpToolLifecycleLedger`](../../../server/acp/tool_lifecycle.go) |
| negotiated ACP Goal extension | [`server/acp.Agent.handleGoalExtension`](../../../server/acp/goal_extension.go) |
| AppServer long-lived wire protocol | [`appserver.WireEvent`](../../../server/appserver/protocol.go), [`appserver.ProtocolVersion`](../../../server/appserver/protocol.go) |
| MCP stdio bootstrap and safe default hook | [`newServeMCPCommand`](../../../cmd/yhc/cmd/serve_mcp.go), [`DefaultMCPToolHook`](../../../server/mcp/server.go) |
| headless JSONL projection and writer | [`ProjectLifecycleEvent`](../../../engine/transport/lifecycle_jsonl.go), [`LifecycleWriter.WriteEvent`](../../../engine/transport/lifecycle_jsonl.go), [`LifecycleWriter.WriteResult`](../../../engine/transport/lifecycle_jsonl.go) |
| disconnected legacy structured I/O | [`engine/transport/structured_io.go`](../../../engine/transport/structured_io.go) |
| disconnected remote transport | [`engine/remote/transport.go`](../../../engine/remote/transport.go) |

## 示例

```bash
# Canonical non-interactive execution with one JSON result:
yhc exec --output-format json "summarize this repository"

# Versioned lifecycle events followed by one process result:
yhc exec --output-format jsonl "summarize this repository"

# Continue an existing Goal with an explicit process bound:
yhc goal run --resume SESSION_ID --max-continuations 8

# Conversation runtime exposed to an IDE:
yhc serve acp

# Tool server exposed to an MCP client; no conversation loop is created:
yhc serve mcp

# Provider-free durable session inspection:
yhc sessions list --output-format json --limit 20
yhc sessions resume SESSION_ID

# Provider-free diagnostics and extension inspection:
yhc config show --output-format json
yhc doctor
yhc mcp list
yhc plugins validate --output-format json
```
