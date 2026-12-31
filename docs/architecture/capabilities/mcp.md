# MCP 客户端与独立服务

**Status:** current
**Last verified:** 2026-12-31

> **Ownership:** 引擎管理会话内的 MCP 客户端，`server/mcp` 负责独立服务的启动与工具接入。

会话连接外部 MCP 服务时，YHC 是客户端。运行 `yhc serve mcp` 时，YHC 独立对外提供工具。排查连接问题时，先分清进程、会话与权限分别在哪里建立。

## MCP 的两种角色

| 入口 | 从哪里得到工具 | 谁做最后判断 |
|---|---|---|
| 会话连接项目或客户端提供的 MCP 服务 | `MCPToolManager` 发现工具，在注册表发布带前缀的名字 | 引擎检查工具、权限及本次调用所绑定的连接代次 |
| [`yhc serve mcp`](#独立对外提供服务) | 仅从注册表选取独立服务明确允许的 Task 和 Todo 工具 | 服务端检查自身的读写策略和宿主权限模块 |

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

## 工具调用后断线

出站 `tools/call` 的连接代次决定这次调用发往哪里。重连能重新发现工具，不能证明上一次操作是否生效。

| 调用方收到的证据 | 引擎行为 |
|---|---|
| 派发前拒绝、请求格式或参数被拒、方法不存在 | 按拒绝处理，保留原有权限检查 |
| 工具返回可确认的结果，包括 `isError: true` 的业务错误 | 记录该结果，允许模型根据结果继续 |
| 调用后连接中断、等待超时，或桥接服务明确标记下游结果未知 | 停止本轮模型续调，提示核对。若批次已进入审批派发阶段，保留派发记录，重开时拒绝自动结算或重派 |

浏览器和原生窗口助手可能在执行操作后断开，此时桥接服务仍能返回 MCP 响应。YHC 用结果 `_meta` 中的布尔字段 `io.github.abietic.yhc/outcomeUnknown` 标记这种情况。值为 `true` 时，即使收到了 `isError: true`，客户端仍按结果未知处理。错误文案不参与判断。

[SDK 调用边界](../../../engine/mcp/sdk_client.go) · [图执行与结算](../../../engine/graph_query_kernel.go) · [服务端计数与跨进程回归](../../../engine/mcp_receipt_recovery_test.go) · [用户核对步骤](../../guides/sessions.md#工具执行到一半时进程退出了)

## 连接外部服务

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

## 独立对外提供服务

每次 `Serve` 先解析一次 `MCP_PERMISSION_MODE`。空值和小写 `open` 选用开放策略，小写 `strict` 只接受 `IsReadOnly`。其他取值，包括大小写变体和前后空格，在构造注册表和启动传输前报错。每个工具使用本次服务启动时的同一份策略。

服务只注册[八个 Task 与 Todo 工具](../../guides/permissions.md#独立的-mcp-工具服务)中可直接执行的项。隐藏项、需要 QueryEngine 的工具和 Plan 转换都不能注册。每次启动有自己的临时 Task 和 Todo 状态，不读取对话记录或持久工作板。

调用时依次检查服务读写策略、宿主权限模块、参数和 Hook。`strict` 下拒绝写操作发生在读取请求内容和调用 Hook 之前。若宿主提供了 `PermissionProvider`，还要核对注册身份，宿主可以否决。这里不复用项目的会话授权、QueryEngine 交互、重复调用检测、模型工具清单或恢复流程。[服务实现](../../../server/mcp/server.go) · [注册范围与权限测试](../../../server/mcp/server_test.go)

## 必须保持的行为与边界情况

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

## 源码入口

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
- [`server/mcp.executeRegisteredTool`](../../../server/mcp/server.go)

## 相关记录

Transport-specific parity evidence belongs in
[`migration/reference/`](../../migration/reference/README.md). Completed P33.1
delivery evidence is in
[`mcp.md`](../../history/protocols/mcp.md#p331-重连不能借用旧连接的批准).
