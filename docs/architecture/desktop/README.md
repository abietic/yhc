# 桌面工作台的会话与信任边界

**Status:** current
**Last verified:** 2026-12-30

> **Ownership:** 说明 Electron、Web、AppServer 与 QueryEngine 如何分担工作区选择、会话激活、排队和故障恢复。

以“打开上周的对话，继续修复测试”为例。点击历史条目先读取已保存的消息，发送新请求时才由 AppServer 激活选中的会话。排查异常时，先确定用户当时做了哪一步。

| 操作 | 先检查 | 观察结果 |
|---|---|---|
| 在本机选择目录 | [宿主和权限](#信任与隐私边界) | 原生选择器把目录交给服务端，页面用句柄引用工作区 |
| 新建后又选中其他会话 | [创建与加载顺序](#新建会话何时切换) | 检查迟到的详情是否改变了选中项 |
| 查看历史或首次发送 | [激活顺序](#打开历史与激活) | 区分读取记录、绑定会话与开始新回合 |
| 忙碌时追加指令 | [待处理输入](#运行中追加输入) | 按接收回执和版本判断是否已入队 |
| 恢复时漏字或重复显示 | [快照与事件流](#事件游标落后时) | 对照订阅游标、快照中的引擎序号和消息标识 |
| 后端突然离线 | [退出与恢复](#后端意外退出) | 保留可读历史和草稿，先确认之前的动作结果，再决定是否重试 |

日常操作见[工作台指南](../../guides/desktop.md)。需要比较 Web 和原生宿主时，参照[共享设置](settings.md)。操作本机窗口或 Chrome 时，核对[挂载与接管](computer-use.md)。

## 打开历史怎样变成继续执行

桌面端由 Electron 主进程启动 [`runServeApp`](../../../cmd/yhc/cmd/serve_app.go)。主进程保管回环服务的 bearer 凭据，只向渲染进程开放受限的 preload 操作。AppServer 负责接收请求和展示状态，模型回合、权限、会话持久化与工具执行归 `QueryEngine`。

```mermaid
sequenceDiagram
    accTitle: 桌面端何时激活已保存的会话
    accDescr: 宿主负责选择目录，界面经过宿主读取历史。用户首次发送时，AppServer 才恢复指定会话并提交请求。
    participant U as 用户
    participant R as 工作台
    participant H as Electron 主进程
    participant S as AppServer
    participant E as QueryEngine
    U->>H: 选择工作区
    H->>S: 注册本机目录
    S-->>H: 工作区句柄
    H-->>R: 句柄和显示名称
    U->>R: 选中已保存会话
    R->>H: 请求历史页
    H->>S: 只读查询
    S-->>R: 经宿主返回历史
    U->>R: 明确发送
    R->>H: 提交请求
    H->>S: 绑定选中会话
    S->>E: 恢复并提交
    E-->>S: 事件和待处理交互
    S-->>R: 经宿主展示状态
```

### 新建会话何时切换

[`beginSessionCreation`](../../../internal/webui/assets/app.mjs) 在打开原生目录选择器前进入 [`createSessionCreationGate`](../../../internal/webui/assets/session_creation.mjs)。创建尚未结束时，重复触发会拿到同一个 Promise。取消、成功和失败都会解除忙碌状态。Web 页面不能走这条新建路径。

1. `createSessionForWorkspace` 提交工作区句柄。[`handleCreateSession`](../../../server/appserver/server.go) 校验句柄并创建会话。尚未返回会话标识时，创建失败显示在工作台上，当前对话保持原样。
2. 获得摘要后，`activateCreatedSession` 先调用 `activate`。渲染进程把目标记为 `restoring`，派发 `SESSION_SELECT`，再调用 `hydrate`。这一步选择的是已有服务端标识的新会话。
3. `hydratePreparedSession` 先为这个会话登记订阅。即使历史页失败，仍会读取快照。随后启动事件流并加载执行设置。错误提示留在原会话，用户可以在此期间切到别处。关闭或重新绑定会话后，旧订阅的响应失效。

[创建顺序测试](../../../desktop/test/session_creation.test.mjs)控制异步返回时间。[错误归属测试](../../../desktop/test/workbench_notice_recovery.test.mjs)区分创建前的全局提示与创建后的会话提示。[凭据更新后的目录选择测试](../../../desktop/test/provider_workspace_recovery.test.mjs)核对后端重启时重新获取句柄的路径。

创建前的错误提示与当前对话分开。创建成功只清除该次尝试发布的提示，保留更新的无关消息。取消、凭据失败或后端退出不会误清提示。

切换提供方成功后会更换后端，旧工作区句柄同时失效。`retryAfterProviderSetup` 重新打开原生选择器，重试期间不会并发打开多个选择器。取消就不建会话。提交提供方设置和创建会话互斥，重选目录本身不会发送请求。

### 打开历史与激活

读取目录和历史分页不构造引擎，不发模型请求，不执行工具，也不改写对话记录。首次发送才通过 [`admitDurableSession`](../../../server/appserver/durable_sessions.go) 和 attach 预留激活，随后 [`runServeApp`](../../../cmd/yhc/cmd/serve_app.go) 让工厂恢复选中的会话，`startTurn` 才能提交提示。恢复中的 ProjectGraph 交互以原类型重新展示，不伪造新消息。

Desktop 和配对 Web 重选未激活的历史会话时，[共用的消息列表](../../../internal/webui/assets/state.mjs)以最新页为准。只有旧历史已经读完、新页仍有更早记录，且开头与旧列表末段的持久 ID 连续、同序重叠时，才沿用之前读过的前缀。旧历史未读完时，从新页的游标向前读取，避免重复显示旧版记录或打乱消息顺序。活动会话仍按[快照和事件游标](#事件游标落后时)保留进行中的消息。

旧版记录可以展示历史和保留草稿，但不能直接取得写入租约。**Import and continue** 需要确认旧进程已停止，不传源路径。导入不会修改旧数据。服务端刷新列表并找到唯一可续跑的新记录后，首次发送才能绑定。取消或失败不会创建活动引擎。目录复核失败时仍可显式重试。

关闭带有浏览器或原生窗口的会话时，确认框会先消失，释放挂载可能仍在进行。若在此期间重新点选同一会话且关闭完成时仍停留在这里，[工作台](../../../internal/webui/assets/app.mjs)会在关闭成功后只读加载一次已保存的历史。没有点选、关闭失败或已经切到其他会话时，均不补读。这个操作不重发草稿，也不重新挂载或授权。见[关闭期间选择会话的回归测试](../../../desktop/test/close_selection.test.mjs)。

[输入框选区](../../../internal/webui/assets/draft_selection.mjs)只在当前页面内按会话记忆。读取可续跑的已存历史会暂时禁用输入框，保留未变更草稿的选区。切回时不抢焦点，键盘进入输入框才恢复选区一次，鼠标点击按落点定位。改稿、组字、待答卡或失去编辑资格时不沿用旧选区。见[选区回归测试](../../../desktop/test/draft_selection.test.mjs)。

## 已提交的草稿归属

普通 **Send** 的回执只能清除原会话中从未再编辑的提交稿。把文字改回原样也算编辑。关闭持久会话时保留结束时的最新草稿，关闭前发出的请求不能在迟到时清掉它。[`canClearSubmittedDraft`](../../../internal/webui/assets/state.mjs) 保护界面草稿，普通发送没有因此获得重复请求去重保证。

### 只读命令候选

[命令补全接口](../../../server/appserver/command_completion.go) `POST /v1/sessions/{session_id}/command-completions` 只读已有活动会话，接收有大小上限的草稿以及按 Unicode 码点计算的光标位置。补全、回合接收和会话关闭串行检查，忙碌或等待决定时不返回候选。补全不会激活旧会话、调用模型、执行命令或写入记录。

[`Registry.CompleteInputFor`](../../../engine/commands/input_completion.go) 按 AppServer 入口复用能力、参数和引用规则。候选来自固定选项、模型与推理档位清单、MCP 名称，不扫描路径或会话。需要模型建议时走[单独的交互式请求](../platform/runtime-services.md#交互式输入建议)。

只有会话、草稿、光标、选区和运行状态仍匹配时才展示结果。输入法组字期间暂停。选中后，`insertCompletionEdit` 优先走浏览器原生文本编辑并同步撤销与重做。仅当原生插入不可用且没有修改内容时才退回 `setRangeText`，此时不保证撤销。不能绕过已取消的 `beforeinput` 或重复插入。仍须手动发送，发送时重新检查能力。

### 运行中追加输入

有活动回合时，输入框从 **Send** 切换到 **Queue**。此路径只接收受请求大小限制的 UTF-8 文本。未改动的草稿在接收成功前沿用同一 `client_queue_id`。队列显示可以截断，但接收身份按完整规范化文本判定。

```mermaid
sequenceDiagram
    accTitle: 排队回执和执行完成是两件事
    accDescr: 引擎先持久化队列项和接收回执。当前回合结束且会话回到空闲状态后，服务才尝试领取普通输入，提交后由引擎结算。
    participant R as 工作台
    participant S as AppServer
    participant E as 引擎输入队列
    R->>S: 文本和 client_queue_id
    S->>E: EnqueueUserInputWithID
    E-->>S: 已保存的待处理项
    S-->>R: 接收回执与队列版本
    E-->>S: 回合结束且会话回到 idle
    S->>E: ClaimNextRuntimeItem
    S->>E: SubmitRuntimeItem
    E-->>S: 回合事件与结算
    S-->>R: queue.updated 与回合事件
```

| 观察到的情况 | 对应规则 |
|---|---|
| 第一次提交 | [引擎](../../../engine/queued_input.go)在同一次原子账本替换中写入待处理项和带版本的 SHA-256 接收回执。回执含标识、作用域、原顺序和规范化内容摘要，不含正文 |
| HTTP 回执丢失 | 相同 ID 和规范化文本可以取回原回执，领取、完成、取消和重启后仍有效。相同 ID 换内容会冲突，空闲时也不能用未知 ID 创建回合 |
| 快照比事件更晚到达 | 界面按单调递增的队列版本接收响应、快照或 `queue.updated`。旧版本不能覆盖新队列或清掉新草稿。即时安全点领取还会展示 `command_lifecycle` |
| 移除待处理项 | 只取消对应的待处理身份。正在执行或已不存在时返回冲突。回执随会话账本保留，低熵内容即使取消，也可能从摘要被猜出 |
| 空闲领取失败 | 停止自动领取，发出 `queue.rewake_blocked`。后续成功的队列修改或执行设置更新才会清除此状态并发出 `queue.rewake_ready` |

[AppServer 队列](../../../server/appserver/runtime_queue.go)让直接提交和空闲领取共用一把会话锁。[`finishTurn`](../../../server/appserver/session.go) 只有在会话回到 `idle` 时才尝试自动领取。用户对本次回合的立即取消也可能回到 `idle`。`waiting` 或 `error` 不自动推进。先领取普通输入，未领到且没有错误时才可能通过专用接口领取 Goal 续跑。绑定持久会话时，用户的恢复请求或待恢复的 ProjectGraph 交互先取得处理权，随后才启动队列处理。

## 工作台可以展示和修改什么

[工作台面板](../../../internal/webui/assets/workbench_panels.mjs)按窗口可见性刷新。`GET /v1/workbench/panels` 需要认证。[服务端](../../../server/appserver/workbench_panels.go)共享读取，清单无效时沿用最近一次完整结果。`stale` 变为真时只提示一次，读取恢复后即使标签没变也要清除提示。

首次请求失败时，检查器提示正在重试。已有有效清单时保留上次结果，包括成功加载的空清单。窗口隐藏或挂起后，旧请求不会改变提示。收到 404 或后端退出时停止轮询并清除局部提示。见[面板回归测试](../../../desktop/test/workbench_panels.test.mjs)。

未绑定设置文件的嵌入宿主使用静态清单。插件页只投影当前会话允许的字段，内置 Activity、Tasks 和 Changes 各有数据来源。Tasks 在同一会话中一次只读取一份概览。Changes 按发起请求时的空白选项读取差异，较晚返回的旧请求不能覆盖新请求。切换会话后，结果只更新原会话。从 Changes 切到 Tasks 后，迟到的差异结果不会触发第二次任务读取或关闭刚打开的详情。见[面板切换测试](../../../desktop/test/close_selection.test.mjs)和[请求顺序测试](../../../desktop/test/inspector_requests.test.mjs)。添加面板见[会话面板示例](../runtime/composition.md#给工作台增加会话面板)。

| 区域 | 可以做什么 | 约束 |
|---|---|---|
| [任务与执行详情](../../../server/appserver/task_explorer.go) | 查看当前宿主拥有的活动会话的工作项和执行实例。按需请求终端输出，最多 64 KiB | `agent_id`、代次、`execution_session_id` 和 `thread_id` 必须同时匹配。缺失、只在回放中出现或尚未派发的身份不能转指其他 Agent |
| [子会话](../../../server/appserver/agent_transcript_page.go) | 只读持久消息，每页最多 32 条，共展示最多 256 条，读取后复核版本 | 不控制 Agent，不改变父会话、草稿、选区或撤销历史 |
| [MCP](../../../server/appserver/mcp_inventory.go) | 查看服务器状态、工具、诊断和版本 | 不加载配置、批准新连接或重启服务 |
| [Goal](../../../engine/goal_control.go) | 创建、开始、暂停、恢复、调整预算、继续或明确确认后清除 | 按所见 ID 和版本操作空闲会话，冲突后不改投其他状态。活动目标的暂停走即时取消，最终状态以引擎为准 |
| [交互卡片](../../../internal/webui/assets/view_models.mjs) | 处理权限、提问、Plan 审批和重复调用 | 按服务端身份回复，未知类型提示重载。高风险 Bash 允许选项限本次，重复调用只可继续对应尝试一次或停止 |
| [共享设置](settings.md) | 分别编辑用户、项目默认值与当前执行选项 | 推理档位来自引擎。保存默认值不重绑正在运行的会话，密钥不进入设置快照 |

Goal 创建或恢复先提交状态，才可请求初始回合。[续跑条件、token 预算和用量覆盖](../runtime/goals.md)由引擎维护。桌面面板没有启用无交互入口的费用预留参数。[权限判断](../capabilities/permissions.md)同时约束可选项、服务端接收和引擎结算。

## 事件迟到、重连与退出

工作台收到发送回执时，[AppServer](../../../server/appserver/session.go) 可能还在恢复上次审批，也可能尚未取得会话写锁。上次审批恢复后仍在等待、已取消或失败，或者提交新输入时发生写入冲突，服务端会在客户端回合的 `turn.finished` 上标出 `prompt_rejected: true`。

在已保存的会话中首次发送时，工作台会在读取首份快照前，把刚获受理的原稿和回合 ID 暂存在发送页。激活失败或需要先处理旧审批时，原稿留在输入框。

同一会话用相同的客户端回合 ID 和正文重试时，[激活接口](../../../server/appserver/attach_turn.go)可能返回首次回执。另一端可能已经答复了其中的审批。工作台等[当前快照](../../../internal/webui/assets/state.mjs)确认后才展示恢复的审批和操作按钮。重载工作台或恢复旧审批时若快照读取失败，先重读快照。读取成功后重新加载执行设置，同时从快照游标订阅后续事件。设置加载中或模型绑定阻止派发时，发送保持禁用。快照省略 `active_turn_id` 表示原回合已不再活动，工作台清除本地旧 ID。原稿由用户确认后自行发送。

当前会话首次读取执行设置失败，或响应缺少模型或权限字段时，工作台保留可编辑的草稿，隐藏未确认的选项，暂停直接发送。**Retry settings** 只重读当前会话的执行设置，不重发消息、审批或设置修改。读取成功后按返回的模型绑定决定能否发送。已有成功结果时，刷新或修改失败保留上次确认的设置。关闭会话后不沿用旧结果。重连时若服务端返回的日志末尾早于当前订阅游标，工作台立即作废旧设置和在途读取，在新快照生效后重新读取。普通的事件淘汰不清空设置。明确返回 `501 execution_settings_unavailable` 的嵌入宿主仍可使用原有发送路径。活动回合的排队条件不变。

[草稿提交模块](../../../internal/webui/assets/draft_submission.mjs)在每个页面内追踪直发、排队和激活请求。在本页编辑或成功关闭会话后，旧请求失去清稿和恢复权限。只有收到明确的派发前拒绝，[工作台](../../../internal/webui/assets/app.mjs)才移除该回合的临时消息，提交模块才恢复发送后未经编辑的草稿。用户已经修改或清空草稿时不覆盖。执行后持久化失败不能证明没有发生外部操作，不自动恢复或重发。

[会话事件流](../../../internal/webui/assets/session_streams.mjs)按会话管理订阅、快照恢复和重连。关闭或重新绑定会使旧订阅的在途读取和重试失效。尚未重试时遇到回放缺口，恢复快照后立即重连。已经进入重试流程时，恢复后仍按退避间隔重连，最长间隔 10 秒。

事件流断开时，接收回执可能已经清空输入框。若重连游标早于可回放范围，[会话快照](../../../server/appserver/protocol.go)的 `rejected_prompt_turn_ids` 可补回丢失的拒绝通知。[事件日志](../../../server/appserver/event_log.go)在同一把锁下读取游标和最近 256 个派发前被拒的回合 ID。记录仅保留在当前会话内存中，不含草稿正文。再次接收相同 ID 的回合时移除旧记录。

只有发起窗口仍持有对应的未改动草稿时才恢复。其他窗口不复制草稿，已保存的历史仍然保留。旧服务端、会话重建或记录超出范围时，缺少拒绝证据不会触发恢复。见[断线后草稿回归](../../../desktop/test/composer_send_singleflight.test.mjs)与[服务端回放缺口测试](../../../server/appserver/writer_rejection_test.go)。

一次发送可能先恢复审批，再执行新输入。每个引擎阶段的 `terminal` 保留引擎 Turn ID。所有阶段结束后，服务端只发一次带客户端 Turn ID 的 `turn.finished`。已结束回合的文本、工具、输入、取消和交互不能替换更新的活动回合。只读的 [Activity](../../../internal/webui/assets/activity.mjs) 可补充历史，只展示合法的类别与状态组合。

即时取消当前回合时，终态保留 `aborted_streaming` 或 `aborted_tools`。只有属于此次取消的 `context canceled` 才会从终态和快照中清除。引擎可能先返回终态，服务端仍会在 `turn.finished` 前发出已受理的 `turn.cancel.requested`。无归属的取消或被拒绝的停止请求仍是错误。

### 事件游标落后时

桌面端与 Web 共用[工作台状态](../../../internal/webui/assets/state.mjs)。排查漏字、重复显示时，按下面的顺序核对。

1. [AppServer](../../../server/appserver/session.go) 在读取运行时和历史记录**之前**取得 `event_cursor`。从该游标之后订阅，读历史期间写入的事件仍会回放。已消费的事件 ID 再次到达时直接跳过。
2. 引擎可能已把尚未推送的片段合入快照。同一线程、同一引擎回合中，落在活动回复 `sequence` 到 `through_sequence` 闭区间内的片段只推进订阅游标。后续片段即使文字相同也要追加。工具结果和终态仍按各自的事件处理。
3. `message_id` 把临时行与已写入历史的消息关联起来。历史分页仍用记录 `id`。首次快照失败、从零开始回放时，已加载的历史行也参与去重。相同内容的两次发送保留两行。

主线程的[活动回复](../../../engine/runtime_state.go)为正文和推理合计保留最多 2 MiB，超限标出截断。结束后释放这份缓冲，历史预览仍用原来的短摘要。

事件已被淘汰时，[事件日志](../../../server/appserver/event_log.go)返回 HTTP 409，包括从零开始却缺少开头的情况。[`recoverReplayGap`](../../../internal/webui/assets/app.mjs) 调用 [`synchronizeReplayGap`](../../../internal/webui/assets/replay.mjs)，先从快照恢复活动回复、游标和交互，再重连，无需等历史刷新。重新绑定会话，或服务端确认当前游标超出了新日志的末尾时，才能回到较小的游标。

如果新事件已推进游标，丢弃迟到的历史响应。历史刷新过期或失败时保留当前会话和草稿并显示重试提示。快照失败才会让本次缺口恢复失败。连续出现缺口时只有第一次跳过重连退避。参见[并发读写与 SSE 重连测试](../../../server/appserver/snapshot_replay_test.go)和[回放测试](../../../desktop/test/replay.test.mjs)。

### 后端意外退出

[Electron 主进程](../../../desktop/main.cjs)只为成功启动且未按计划停止的后端发送 `app:backend-exit`。主动退出和替换提供方不走此路径。工作台显示 **Backend stopped unexpectedly. Restart YHC to reconnect.**

- [`BACKEND_UNAVAILABLE`](../../../internal/webui/assets/state.mjs) 停止事件流，撤销活动回合、待处理交互及表单、处理权、回放状态和仍在等待的请求。迟到的事件、目录、快照和请求结果不能恢复这些能力。
- 保留已显示的消息、Activity、草稿、游标和可恢复描述。部分回答保持原样，不能把后端退出记成模型完成、取消或失败。
- 新建、配置提供方、打开 Web、翻页、评审、执行设置、发送、取消和交互操作暂停。要恢复须完整退出并重开应用，重新验证后端和查找持久会话。首次启动请求前先读取本地描述和草稿。不会自动续跑或重放授权。

## 信任与隐私边界

| 边界 | 实现与限制 |
|---|---|
| 工作区 | 原生选择器把路径交给服务端，界面只收到本次后端有效的句柄和显示名。回环服务绑定地址和启动凭据，验证浏览器同源请求，限制活跃与预留会话数 |
| IPC | 开启上下文隔离和沙箱，禁用 Node 集成。检查窗口主框架和发送者。`desktop_renderer` 缺省用工作台，只读会话页只能列持久记录。重开窗口沿用运行中的[页面选择](../../../desktop/renderer.cjs) |
| 消息 | 本地 Marked 解析后只构造允许的 DOM 节点。仅放行安全的 HTTP(S) 目标，链接带 `noopener noreferrer`。助手文本不能注入原始 HTML |
| 凭据 | [宿主](../../../desktop/provider_setup.cjs)通过系统安全存储加密配置，提交后清除界面密钥。macOS 先建隐藏窗口再访问 Keychain。空配置启动不主动做可能阻塞的加密可用性检查，实际加解密失败时停止 |
| 构建身份 | 后端提供最多 64 个 ASCII 字符、数字开头且不带 `v` 的版本号，12 位小写短提交或 `unknown`，以及修改标志。版本须与 `app.getVersion()` 完全一致。桌面页脚只显示这些字段 |

启动超时、格式无效或版本不符时，先把子进程标记为主动停止，避免误报后端崩溃。版本匹配只能排除错配。签名、安全存储、真实端点和工具协议都要分别验证。模型协议兼容由[提供方适配器](../platform/model-adapters.md#claude-兼容端点)处理。

## 退出顺序与打包验收

Electron 先拦截 `before-quit`。[`createQuitRequestScheduler`](../../../desktop/lifecycle.cjs) 等当前处理器返回后再统一决定退出，避免后端已经结束时重入 `app.quit()`。

| 时点 | 宿主动作 | 不能据此推断的结果 |
|---|---|---|
| 正常停止 | `createBackendStopCoordinator` 对同一子进程合并停止请求，关闭事件流并发送 `SIGINT` | 请求取消不保证正在生成的回答已完成 |
| 等待 17 秒 | 给 [AppServer 清理](../../../cmd/yhc/cmd/serve_app.go)留 15 秒，另留 2 秒调度余量 | 超时不表示所有提供方都已返回 |
| 仍未退出 | 只升级一次到 `SIGKILL`，发出信号后另等 3 秒确认子进程退出 | 发出信号不等于已退出，也不保证最后一次持久写入之后的内容可恢复 |

对已成功启动的后端，只有观察到对应子进程退出，才能更换提供方或完成退出。否则 [`requestQuit`](../../../desktop/main.cjs) 保留应用并提示重试。启动失败时另走清理路径。

构建版本、包内文件、平台命令及其限制统一见[桌面打包验收](../../contributing/desktop-packaging.md)。例如后台进程在回答中途退出，需验证未完成文字仍可见、没有伪造终态、窗口没有自动启动替代后端。这个场景有 Linux Xvfb 自动化，不能从 macOS 和 Windows 的空闲退出测试推断通过。
