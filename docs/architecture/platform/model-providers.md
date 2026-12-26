# 模型路由、账号与凭据

**Status:** current
**Last verified:** 2026-12-26

> **Ownership:** 从用户设置选择模型，确定每次请求的身份、切换条件和可恢复状态。

要让某个模型生效，先看[配置示例](../../guides/models.md)。已经选对模型但请求被拒绝，查[适配器怎样处理消息](model-adapters.md)。

## 从一次失败定位模型路由

| 现象 | 首先核对 | 下一步 |
|---|---|---|
| 配置的模型没有生效 | [来源与优先级](#路由解析的优先级) | [命名配置](#编译受信任的模型配置) |
| 主模型过载后没有切换 | [重试与切换条件](#过载时的切换上限) | [推理档位](#推理强度) |
| 模型可用却不能处理附件 | [请求能力检查](model-adapters.md#模型请求的能力约束) | [不同适配器](model-adapters.md#各提供方的适配器) |
| 重启后选择发生变化 | [持久绑定](#保存与恢复主路由) | [诊断输出](#诊断可读取的信息) |

## 路由解析的优先级

CLI 和 ACP 都用 `NewConfiguredRuntime` 编译配置。启动时构造选中的命名 profile 或内部的 `legacy.main`。独立的 MCP 服务不会创建模型运行时。旧式配置按字段分别解析。

| 字段 | 从高到低 |
|---|---|
| 提供方 | 显式参数、`PROV`、设置。都缺失时还可从专用密钥环境变量及凭据库推断。 |
| 模型 | 显式参数、`PROV_MODEL`、设置。先合并别名，同名时显式别名覆盖配置。 |
| 密钥 | 显式密钥、适用的 `PROV_API_KEY`、提供方环境变量、凭据库。 |
| 端点 | 显式地址、适用的 `PROV_BASE_URL`、设置、提供方环境变量、默认地址。 |

[`resolveProviderInput`](../../../cmd/yhc/cmd/root_runtime.go) 只从常规设置传入提供方、模型、端点和别名。[库级解析器](../../../engine/provider/resolver.go)接受调用方提供的密钥和输出上限。把 `api_key` 或 `max_tokens` 写入常规 `settings.json` 不会为 CLI 设置这两个值。

提供方和模型按来源一起比较。模型自带或能推断出的提供方沿用模型的来源等级，可覆盖低等级的提供方。高等级的提供方与模型冲突时，清除冲突的模型，使用该提供方的默认模型。通用密钥和端点只在 `PROV` 为空或与目标提供方一致时适用。跨提供方解析备用路由时，清除通用环境值。

[OpenCode Go](../../guides/models.md#使用-opencode-go-订阅) 在同一订阅下提供多个厂商的模型。选中 `opencode-go` 后，未带提供方前缀的模型名属于该订阅。解析器识别 `opencode-go/` 和 `opencode-go:` 前缀，发送请求时保留服务端 ID。Go 与直连账号共用模型名时，[备用选择器](../../../engine/provider/inventory.go)保留提供方，避免派发时重新选中主账号。

## 编译受信任的模型配置

用户设置定义 `provider_accounts`、`model_profiles`、元数据、角色、回退策略及默认 `model_profile`。项目只能选择用户明确标记 `project_selectable` 的 profile。若项目越权定义配置，加载器会在类型解码前移除项目的整组模型配置，诊断只列来源路径和键名。其他项目设置仍正常合并。

| 账号认证方式 | 客户端如何取得凭据 |
|---|---|
| `env` | 读取指定名称的环境变量 |
| `credential` | 通过 [`ResolveNamedCredential`](../../../engine/auth/auth.go) 读取具名记录 |
| `provider_default` | 查缓存前先解析到具体的提供方环境变量或凭据库来源 |

账号端点限绝对 HTTP(S) 地址，去掉写法差异后才比较。包含用户信息、查询或片段的地址会被拒绝。明文 `api_key`、自定义请求头、未知嵌套字段、同层混用命名和旧式选项、项目越权选择也不能通过校验。

`PortfolioSnapshot` 保存规范化账号与 profile、每个字段的来源、有效角色与回退策略，并单独标记哪些角色确实由用户配置。版本由这些事实确定，不包含凭据及其摘要、诊断、源路径、时间戳或映射的遍历顺序。

## 路由选择与回退

| 调用 | 可以做什么 | 何时创建客户端 |
|---|---|---|
| `InventorySnapshot`、`ResolveInventorySelector` | 查看可选项并按规范化 ID 匹配。命名 profile 优先，除旧式绑定外需用 `legacy:<selector>` 明确选择旧命名空间。 | 不创建 |
| [`ResolveModel`](../../../engine/provider/runtime.go) | 按当前策略解析模型名称，返回 `ResolvedConfig`。 | 不创建 |
| [`ResolveRoleCall`](../../../engine/provider/role_resolver.go) | 校验角色路由，返回含配置版本、能力要求、限制和实际推理档位的 `RoleCallSnapshot`。 | 不创建 |
| `PrepareModel` | 提前验证显式指定的旧式备用路由。 | 准备时创建 |
| `routingChatModel` | 按本次请求的模型选客户端，重新绑定工具元数据并转交提供方使用的模型名。 | 按需创建或复用 |

客户端按 `RouteIdentity` 同步缓存。身份包含提供方、规范化端点、实际认证方式和引用、适配器摘要。profile 名、API 模型名、密钥及其摘要都不参与该键。共享客户端的 profile 仍分别传递模型名。身份相同也要[复核当前凭据及私有推理来源](model-adapters.md#何时能续接-openai-私有推理)。不使用的 profile 无需读取密钥。

## 过载时的切换上限

每个逻辑请求从当前主路由开始。`runCanonicalModelRound` 冻结配置版本、角色、主备顺序、能力要求、展示策略、取消信号、消息、系统提示、工具定义及预算。旧式 `fallback_model` 只允许一个不同的备用模型、一次切换、最多六次提供方调用，所有尝试共用 45 秒期限。下一次请求仍从主路由开始。

| 发生了什么 | 下一步 | 计数与输出 |
|---|---|---|
| 429 | 只允许同路重试 | 仍属于当前尝试，实际调用共用预算 |
| 分类为 `overloaded` | 按顺序检查候选的身份、能力、输入模态、推理档位和上下文容量 | 不合格、重复或构造失败只记跳过，不消耗调用、尝试或切换名额 |
| 备用路由构造成功且旧输出可撤销或未公开 | 旧尝试发出 `discarded`。如有可撤回的临时内容，再精确撤回该次展示。新尝试发出 `started`。 | 新 profile 消耗一次切换。工具绑定、推理参数、用量准入和原请求还原通过后，实际派发才计一次调用 |
| 网络、认证、协议、持久化、未知错误或用量不明确 | 结束或按错误类别交给[恢复流程](../runtime/recovery.md)，不能用过载策略换模型 | 取消、到期和预算耗尽也不能再开尝试。未能继续的失败尝试以 `failed` 结束 |

候选容量估算包含规范化消息、系统提示和工具的完整可序列化 JSON，包括 `ToolInfo.Extra`。整数加法饱和到平台上限。这个估算只判断输入能否装下，费用和输出预留见[预算](../runtime/budgets-and-limits.md)。

换 profile 前只在请求副本里移除推理、签名和提供方私有元数据。失败尝试仍结算用量，归属到逻辑请求、尝试、profile 和重试。只有完整判定成功的结果才写入助手和工具历史，收集流式输出时不执行工具。

TUI 按尝试标识撤回临时文本、思考和未提交的工具显示，在新尝试开始时提示一次。Plain、Headless、ACP 和默认库调用一旦公开助手内容就不能这样切换。Plain 和 Headless 只向 stderr 输出切换提示，ACP 用 `_session/status`，库保留类型化事件。提示只有规范化的备用 profile 和切换次数，不写入会话记录或结构化输出。

带图输入最初只准许选定路由。`media_size` 有[单独的恢复次数和重新准入条件](../runtime/recovery.md#media-size)，恢复期间关闭普通过载回退。没有独立媒体能力绑定的摘要模型也不会接收本轮媒体。

## 按 Agent 角色选择模型

根会话用 `main`。Explore、Plan 和其他子 Agent 分别映射到 `explore`、`plan`、`general`。显式角色配置优先。没有配置时，Explore 和 Plan 可使用宿主可信注入的 `SubagentModel`，其余情况继承当前主绑定。项目里的 Agent 描述和模型生成的工具参数没有改路由的权限。

`AgentRunner` 分配身份与工作树后，在允许持久化执行前确定子角色。初始会话写入 Agent 名称、类型、`model_role` 和绑定 v1，记录和执行共用同一份已确定的调用信息。恢复时重新校验保存的角色和绑定。缺少这两项的旧子会话延续父级继承，下一次获准执行时才升级。

只有启用的根会话工具调用摘要使用 `summary`。子会话不启用此摘要。压缩、记忆、权限分类和解释、回调进度及下述评审各自选择模型。WebFetch 抓取原文不调用模型，页面摘要走其注入模型的默认路由，具名 profile 随调用携带选择器、提供方和推理档位，以便提前预留费用。

## 权限评审的独立路由

CLI 或 ACP 显式开启影子评审后，[`NewApprovalReviewer`](../../../engine/provider/reviewer.go) 要求明确的提供方、模型和正超时。它用独立客户端，在统一期限内对精简的版本化请求做一次生成，严格解析有大小上限的 JSON。结果如何影响工具见[权限裁决](../capabilities/permissions.md)。

评审可用专设密钥或所选提供方自己的环境变量与凭据库。它忽略执行模型的通用 `PROV`、`PROV_MODEL`、`PROV_API_KEY` 和 `PROV_BASE_URL`，不会回退到执行模型。初始化错误隐藏密钥和地址。独立 MCP 服务不会构造评审器。

## 推理强度

`/effort` 选择提供方的推理档位。[`DefaultReasoningEfforts`](../../../engine/model/reasoning_effort.go) 用精确的模型身份和提供方判断默认能力。命名 profile 的有效元数据和适配器还必须同时支持所选值。此选项与本地续跑的 `TokenBudget` 分开。

| 适配器 | 可显式指定的档位 | 请求中的表示 |
|---|---|---|
| Claude | `low`、`medium`、`high`、`xhigh`、`max` | `output_config.effort` |
| OpenAI Responses | `none`、`minimal`、`low`、`medium`、`high`、`xhigh` | Responses 推理选项 |
| OpenCode Go | 按[确切型号](../../../engine/model/opencode_go.go)取子集，例如 `kimi-k3` 仅 `max`，`deepseek-v4-pro` 支持 `high`、`max` | Responses `reasoning.effort` |
| Ark Responses | `minimal`、`low`、`medium`、`high` | Ark 推理选项 |
| Gemini | `low`、`high` | Gemini thinking level |
| DeepSeek Flash、V4 Pro 和兼容的 Flash 名称 | `none`、`low`、`high`、`max` | Responses `reasoning.effort`，不发旧版 thinking 字段 |
| GLM 5.3、Flash、FlashX | `low`、`high`、`max` | 开启 thinking 并写入 `reasoning_effort` |
| [Kimi K3](model-adapters.md#kimi-k3) | `low`、`high`、`max` | Responses `reasoning.effort`，适配器默认 `max` |
| Qwen | 无 | 保留提供方默认值 |

`/effort default` 恢复 profile 的默认值，未配置则不加调用级选项。显式值不受支持时，在用量准入和派发前拒绝。手动切换或恢复模型时，可清除不兼容的旧档位并提示用户。同一请求内切换备用模型时必须保留已确定的档位，不能满足的候选直接跳过。

## 保存与恢复主路由

`QueryEngine.ChangeModel` 先解析候选，取得活动回合锁后再核对路由代次和推理设置。先写检查点，再改运行状态。确定写入失败时保留旧绑定。写入结果不明时，当前进程阻止模型请求、压缩和再次切换，直到重新加载会话。

`SessionMetadataFull.model_binding` 是独立版本化的可选记录。v1 保存逻辑类型和值、提供方和 API 模型、配置版本、身份与元数据摘要、已知上下文和输出上限、实际推理档位。账号、端点、密钥、请求头、客户端和健康状态不入记录。

| 恢复时看到的状态 | 可以继续做什么 |
|---|---|
| 选择器缺失、提供方或 API 模型变化、路由身份漂移 | 明确重新绑定。压缩不能解除身份阻塞 |
| 上下文上限缩小 | 只因容量受阻时，可通过压缩并持久化符合上限的历史解除阻塞 |
| 配置版本、元数据或输出限制变化 | 兼容时提示。缺少必需元数据时阻止派发 |
| v1 无效或版本不支持，但外层 JSON 合法 | 保持会话可读，检查点和持久分支原样保留记录，禁止直接派发。列表与导出只显示 `invalid` 或 `unsupported_version` |

每次调用前复核当前绑定。活动分支在引擎锁内读取最新绑定，持久分支复制保存的记录。有效绑定对外只显示状态、类型和逻辑值。

## 诊断可读取的信息

独立的 [`config show` 和 `doctor`](../../../cmd/yhc/cmd/diagnostics_extensions.go) 调用 `ResolveConfig`，不编译命名 profile。要核对账号、实际模型和来源，按[命名配置示例](../../guides/models.md#检查命名-profile)在会话中读取 `/config`。

`InventorySnapshot` 返回独立、排序的可选项，包括显示名、模型、元数据、推理默认值和单向摘要。`DiagnosticsSnapshot` 无需创建客户端或联网，只展示提供方、模型、字段来源、是否有密钥和仅限协议与主机的地址。

上下文窗口来自显式后缀、精确名称、别名或最长匹配模式。未知模型的运行估算不会充当已知限制。`doctor` 跳过提供方连通性，只有显式预检才发起连接或认证探测。

## 源码入口

| Boundary | Code reference | Why it matters |
|---|---|---|
| Legacy provider resolution | [`ResolveConfig`](../../../engine/provider/resolver.go) | Owns explicit, environment, settings, credential-store, and provider-default precedence for legacy routes. |
| Portfolio compilation | [`CompilePortfolio`](../../../engine/config/portfolio.go) | Validates account/profile authority, metadata, roles, failover policy, and the immutable non-secret snapshot. |
| Request capability policy | [`ResolveAdapterReasoningEffort`](../../../engine/model/reasoning_effort.go) | Separates canonical request intent, exact-model defaults, ordered adapter support, and provider wire dialects. |
| Request lowering | [`buildProviderEffortOption`](../../../engine/execution/call.go) | Produces the final typed provider SDK option immediately before provider admission and dispatch. |
| Named credentials | [`ResolveNamedCredential`](../../../engine/auth/auth.go) | Resolves opaque user-owned credential references only when a selected route is constructed. |
| Configured runtime | [`NewConfiguredRuntime`](../../../engine/provider/configured_runtime.go) | Joins source-aware configuration with the single shared CLI/ACP provider runtime. |
| Client isolation | [`NewRouteIdentity`](../../../engine/provider/route_identity.go) | Defines the complete non-secret identity used to isolate and reuse provider clients. |
| Role and failover admission | [`Runtime.ResolveFailoverChain`](../../../engine/provider/role_resolver.go) | Freezes the primary, ordered alternates, capability/context decisions, and shared limits without constructing routes. |
| Logical attempts | [`newModelAttemptCoordinator`](../../../engine/model_failover.go) | Owns complete-request candidate admission, candidate order, attempt identity, switch commitment, and bounded attempt events. |
| Canonical dispatch | [`runCanonicalModelRound`](../../../engine/model_round.go) | Freezes model-visible inputs and owns retry, switching, stream classification, and final commit. |
| Same-route retry | [`CallModelWithRetry`](../../../engine/execution/retry.go) | Keeps 429 and overload retry on one profile under the shared provider-call/deadline budget. |
| Durable model changes | [`QueryEngine.ChangeModel`](../../../engine/execution_controls.go) | Serializes admission and checkpoint commit before changing the live main binding. |
| Dynamic effort controls | [`QueryEngine.ReasoningEffortOptions`](../../../engine/execution_controls.go) | Projects the same exact model/adapter intersection to commands and ACP. |
| Safe diagnostics | [`QueryEngine.DiagnosticsSnapshot`](../../../engine/diagnostics.go) | Exposes bounded runtime facts without credentials, endpoints, or opaque binding data. |
| 生产入口 | [CLI 的 `buildEngineConfig`](../../../cmd/yhc/cmd/root_runtime.go) · [ACP 的 `NewModelRuntime` 调用](../../../server/acp/agent.go) | 默认由[宿主工厂](../../../engine/plugins/runtime_profile.go)绑定 `provider.NewConfiguredRuntime` |

## 相关记录

[模型绑定的演变](../../history/models/routing.md) · [完整输入估算与失败尝试清理](../../history/models/failover.md) · [多模态恢复](../../history/models/multimodal.md)
