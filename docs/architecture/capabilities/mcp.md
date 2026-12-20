# Model Context Protocol

**Status:** current
**Last verified:** 2026-12-03

> **Ownership:** Engine-scoped MCP client manager; independent `server/mcp` composition root

> YHC 既可作为 MCP client 连接外部 server，也可作为独立 MCP server 对外提供工具。两条路径共用工具概念，进程、会话与权限边界各自独立。

## Current MCP Boundaries

例如，项目配置的 MCP server 会由会话中的 `MCPToolManager` 连接并投影为
`mcp__server__tool`。同名的 `yhc serve mcp` 不复用那条连接，它在 stdio 上只暴露
本地可执行工具。连接失败应在 client 路径报告，不能把 server 路径描述成降级替代。

There are two distinct MCP roles:

1. The coding-agent runtime is an MCP **client**. QueryEngine owns or borrows an
   `MCPToolManager`, which loads configured servers, connects clients, discovers
   tools, and registers first-class `mcp__server__tool` entries in the runtime
   registry.
2. `yhc serve mcp` is an independent MCP **server**. It exposes directly
   executable registry tools over stdio.

These paths share tool implementations but not policy ownership.

## 恢复会话时谁持有连接？

| 场景 | 连接和关闭规则 |
|---|---|
| 普通启动 | 引擎拥有自己创建的 manager；单个项目服务离线时，其余已连接的工具仍可用 |
| 从 A 恢复 B | 先读取 B 的项目和包配置；配置错误会返回给调用方，A 的身份和连接仍可用。通过后先移除 A 的注册，再允许 B 发布同名工具 |
| ACP 暂存，有客户端描述符 | 为项目及客户端准备一代连接，准备失败会清理。回放前可见，提交重试沿用同一 manager；放弃暂存会清理其进程和工具 |
| 子代理或嵌入方传入 manager | 子代理借用父会话的 manager。嵌入方负责其传入的连接，显式设置 `OwnsMCPManager: true` 才将关闭职责交给引擎 |

```mermaid
sequenceDiagram
    accTitle: ACP 暂存提交复用准备好的连接
    accDescr: 会话在回放前连接工具服务。并发准备被拒绝，提交重试使用原有 manager，子代理退出不会断开父连接。
    participant A as ACP
    participant E as 暂存会话
    participant M as 项目与客户端 MCP
    A->>E: 准备目标项目与客户端描述符
    E->>M: 连接并发布工具
    A->>E: 回放与提交
    E-->>A: 实时插件暂时拒绝提交
    A->>E: 重试提交
    E-->>A: 使用已准备的连接
    E->>M: 会话关闭时释放本会话的注册
```

例如 A 和 B 都配置了 `fixture`，两者都提供 `mcp__fixture__capture`。恢复 B 后，子代理调用 B 的工具。再对 A 的旧 manager 执行一次关闭，只会按旧注册的所有者清理。[会话连接绑定](../../../engine/mcp_session_setup.go) · [真实 MCP 进程回归](../../../engine/mcp_image_result_test.go)

## Client path

`engine/mcp.MCPClient` supports the configured SDK transports and owns
connect/disconnect, tool/resource/prompt operations, change notifications,
OAuth helpers, and optional reconnection. Every successful connection receives
an immutable client-local generation. A registered tool captures an
`MCPToolCallTarget` containing that exact SDK session and timeout; it never
looks up the manager's current client when it executes.

`tools.MCPToolManager` serializes publication-affecting lifecycle transitions.
Each live server has one manager-local generation, exact client, unique
registry owner, complete inventory, and bounded health projection.
`tools.Registry` is the sole owner of whether the corresponding
`mcp__server__tool` rows are model-visible, permission-resolvable, and
executable.

The manager also binds the explicit StdioMCP process-class identity before a
configured stdio client can start. Project configuration, ACP transactional
session descriptors, reload, restore, and explicit reconnect retain that
identity in the stdio transport before spawn. P51.1 deliberately keeps this
binding `danger-full-access`/`disabled` through the ambient-host adapter; the
Darwin Seatbelt Guest proof is never reused by MCP. Existing process-tree
ownership remains active, but no filesystem, network, credential, syscall, or
resource sandbox is claimed for configured stdio servers.

`engine/mcp.CanonicalEnvironmentKey` is the single environment-name identity
owner for stdio process overlay and ACP descriptor admission/fingerprinting.
Windows folds names to uppercase; non-Windows keeps exact spelling. Overlay
construction removes inherited semantic duplicates but emits each admitted
overlay entry with its original key spelling and exact value. ACP rejects a
semantic duplicate before manager or process construction and fingerprints
canonical names plus exact values without persisting either descriptor or
secret material.

Initial connection publishes one complete server contribution.
`tools/list_changed` keeps the connection owner and atomically replaces its
complete contribution, including a valid empty list. Manual reconnect prepares
a new client, generation, and owner before one atomic old-to-new replacement.
Disconnect and unexpected close remove only the exact owner. Listing,
identity, collision, or registry-generation failure removes that server's
stale rows and closes it instead of retaining a split manager/registry view.
Other servers and built-ins remain untouched.

Once registered, MCP tools use normal QueryEngine validation, repeated-call,
hook, permission, execution, and result paths. Permission settlement binds the
registry generation. A later replacement invalidates an unexecuted permission;
an already acquired registry lease dispatches its captured old target once or
fails if that connection closed, but cannot jump to the replacement client.
Registry mutation waits only until lease dispatch or cancellation, not for the
network call.

Both direct and registered MCP calls return server text in the tool message.
For an image-capable model, each valid PNG, JPEG, or static WebP has a
numbered marker at its original block position. The next model request also
receives a supplemental message with locally generated tool and call labels
and the images in order.

The runtime limits each result to 20 images and
5 MiB of image files in total, and validates each decoded raster. A text-only
route, invalid image, or missing attachment collector yields an omission
reason. Transcript writes keep the source label and omit the pixels. After
resuming from disk, the agent can request a fresh observation.

The manager also exposes a revisioned, detached inventory snapshot. `/mcp`
uses this exact read model to report sorted server/tool state, source, health,
and bounded failure categories. Failed servers remain inspectable even if no
live client was installed. `/mcp add`, `remove`, and `restart` are explicitly
unavailable before side effects because persisted configuration, manager
inventory, the runtime registry, the model-visible generation, and rollback
are not one transaction.

`yhc mcp list|get` uses the same snapshot type and text projection but
does not construct clients. Its inspection manager retains only configured
server names and enabled state, labels the snapshot source `configuration`,
and reports `configured` or `disabled` with `unprobed` health. Command, URL,
argument, environment, and header material is neither retained nor rendered.
An empty configured inventory remains distinguishable from an empty live
runtime inventory through the snapshot-level source.

The complete registry remains the dispatch inventory. Model-visible MCP tools
are a filtered projection assembled at safe query/turn boundaries; see
[`tool-registry.md`](tool-registry.md).

## Independent server path

`server/mcp.Serve` creates a fresh default registry and excludes hidden,
non-executable, and `IsPlanModeTransition` entries before registering tools
with the MCP SDK. The Plan exclusion is independent of names, so a custom
executable alias cannot fabricate an interactive Enter/Exit approval on a
surface with no QueryEngine.

A registered call applies only the server-local
permission policy, pre/post hook interface, and direct execution.
`server/mcp.Serve` reads `MCP_PERMISSION_MODE` exactly once before registry
construction. Empty and exact lowercase `open` select the open typed policy;
exact lowercase `strict` selects the read-only typed policy. Every other value,
including case variants and surrounding whitespace, returns a safely quoted
configuration error before registry or transport startup. One immutable typed
value is captured by every tool closure for that `Serve` invocation.

It bypasses QueryEngine policy: no project permission rules, scoped approvals,
repeated-call guard, query hooks, recovery cascade, runtime reducer, transcript,
or model-visible pool. Treat it as a separate security boundary.

## Invariants and edge cases

- MCP names are normalized and prefixed before one owned main-registry
  publication.
- A failed configured server does not prevent other servers from initializing.
- Network connect/list/call work and registry mutation do not run while the
  manager state lock is held. One lifecycle mutex prevents refresh, reconnect,
  disconnect, and close from committing out of order.
- A late callback compares the exact client, manager generation, client
  generation, and owner before changing state. It cannot delete or fail a
  replacement generation.
- Registry hooks run synchronously after the manager lifecycle lock is
  released. A hook may inspect or close the manager without deadlocking, while
  callers of the public registry batch API retain synchronous hook delivery.
- Registry changes affect the next model tool assembly; they do not mutate a
  model request already in flight.
- Resource and prompt operations may still resolve the current manager client.
  Exact-generation pinning applies to registered tool execution.
- The SDK client's optional automatic reconnect remains a library capability
  and is not enabled by `MCPToolManager`. Production recovery uses the
  manager-owned explicit reconnect paths so every new SDK session receives a
  new manager generation and registry owner.
- Server strict mode relies on `ToolImpl.IsReadOnly`; incorrect metadata changes
  its security behavior.
- Open mode permits read and write tools; strict mode denies non-read-only
  tools before request access, hooks, timing, or execution. An impossible typed
policy follows the same fail-closed ordering with a distinct diagnostic.

The standalone allowlist is limited to Task/Todo lifecycle tools and has no
Bash, BashOutput, KillShell, or Agent launcher. A source test guards this
separate no-host-process composition root; adding such a tool requires policy
resolution before registration.
- Permission-mode parsing is byte-exact. Compatibility aliases, trimming, and
  case folding are deliberately absent so operator mistakes cannot broaden
  authority.
- Engine-scoped managers are preferred; the process-global manager is a
  compatibility fallback and must not leak session ownership.
- A configured stdio launch requires the exact StdioMCP binding captured by
  the manager and transport. A Guest or ShellHooks binding is a class mismatch,
  not additional authority.
- The package-global manager is not an inspection fallback. QueryEngine slash
  commands read only their engine-owned `RuntimeInspectionSnapshot`.
- Configuration inspection never calls `ConnectServer`, list operations, or a
  configured command. It must not claim runtime health or discovered tools.

## Code references

- [`MCPClient`](../../../engine/mcp/sdk_client.go)
- [`MCPClient.Connect`](../../../engine/mcp/sdk_client.go)
- [`MCPToolCallTarget`](../../../engine/mcp/sdk_client.go)
- [`CanonicalEnvironmentKey`](../../../engine/mcp/environment.go)
- [`stdioProcessTransport`](../../../engine/mcp/stdio_transport.go)
- [`MCPConfig` and `LoadMCPConfig`](../../../engine/mcp/config.go)
- [`MCPToolManager`](../../../tools/mcp_tool.go)
- [`MCPToolManager.InventorySnapshot`](../../../tools/mcp_tool.go)
- [`NewMCPInspectionManager`](../../../tools/mcp_tool.go)
- [`MCPToolManager.ConnectServer`](../../../tools/mcp_tool.go)
- [`MCPToolManager.ReconnectServer`](../../../tools/mcp_tool.go)
- [`MCPToolManager.refreshServerToolsGeneration`](../../../tools/mcp_session_setup.go)
- [`MCPToolManager.handleServerCloseGeneration`](../../../tools/mcp_session_setup.go)
- [`InitMCPManager`](../../../tools/mcp_tool.go)
- [`server/mcp.parseStandalonePermissionPolicy`](../../../server/mcp/server.go)
- [`server/mcp.Serve`](../../../server/mcp/server.go)
- [`server/mcp.standaloneMCPToolExposable`](../../../server/mcp/server.go)
- [`server/mcp.executeTool`](../../../server/mcp/server.go)

## Related tracking

Transport-specific parity evidence belongs in
[`migration/reference/`](../../migration/reference/README.md). Completed P33.1
delivery evidence is in
[`p33-1-mcp-live-tool-generation.md`](../../migration/history/runtime/p33-1-mcp-live-tool-generation.md).
