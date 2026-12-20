# 终端界面与事件流

**Status:** current

**Last verified:** 2026-12-20

> **Ownership:** 从 Bubble Tea 的输入、渲染与退出路径，追溯运行时状态和各组件的职责。

用户在终端发起一次工具调用时，引擎负责授权和实际执行。`RuntimeStateStore` 按顺序更新快照，`App` 根据快照和本地交互状态显示结果。光标、选区、弹窗和草稿可以由界面持有。重绘或切换任务不能改变一次工具调用的结果。

| 用户看到的现象 | 排查路径 |
|---|---|
| 同一条事件重复出现，或者重放后顺序不同 | [事件归并与回放](contracts/runtime-events.md) → [任务与权限展示](activity-and-permissions.md) |
| 忙碌时提交了第二条消息 | [草稿与提交](contracts/composer.md) → [队列接收和取消](contracts/busy-queue.md) |
| 重新进入后显示旧状态 | [会话恢复](contracts/sessions.md) → [通知生命周期](#通知生命周期) |
| 文字、颜色或选区错位 | [窗口布局](#渲染与布局) → [主题默认值、样式与动效](visual-design.md) |
| 退出后光标或输入模式异常 | [终端生命周期](contracts/terminal-lifecycle.md) |

## 设计原则

CLI 启动或恢复交互会话时选择终端应用，默认使用 Bubble Tea。链接进来的模块可以包装它的模型，宿主仍负责引擎和终端清理。参见[界面职责与示例](../runtime/core-module-composition.md#切换终端和桌面界面)。

气泡、弹窗、缓存和排队预览随时可能被替换。要判断一个动作有没有执行、谁在等待授权、消息有没有送达，必须回到引擎记录。界面只保存显示与交互所需的状态。

## 按问题查契约

| 想核对什么 | 契约 |
|---|---|
| 一条事件如何标识、归并、回放和投递 | [运行时事件](contracts/runtime-events.md) |
| 文本、图片、引用和粘贴内容如何形成一次提交 | [输入框与附件](contracts/composer.md) |
| 如何撤销、搜索、调用外部编辑器或保留各线程草稿 | [编辑](contracts/editing.md) |
| 主任务或子任务忙碌时，谁接收新输入 | [输入队列](contracts/busy-queue.md) |
| 恢复、分叉和重放能重建哪些信息 | [会话与附属状态](contracts/sessions.md) |
| 宽度变化时如何选择布局和滚动范围 | [自适应布局](contracts/responsive-layout.md) |
| 如何检测终端能力并处理焦点、挂起、退出和清理 | [终端生命周期](contracts/terminal-lifecycle.md) |
| 如何处理无色、低动效、原始历史、Unicode 和操作提示 | [无障碍](contracts/accessibility.md) |

```mermaid
flowchart TD
    accTitle: 运行时事件如何更新终端
    accDescr: QueryEngine 先更新运行时状态再发布事件。界面读取快照、渲染组件，并通过引擎提供的操作提交请求。
    Q["QueryEngine 和 AgentRunner"] --> E["turnEventEmitter"]
    E -->|"补全信息并归并"| R["RuntimeStateStore"]
    E -->|"发布 QueryEvent"| A["Bubble Tea App"]
    R --> S["按需读取快照"]
    S --> A
    A --> P["对话、草稿、弹窗与布局"]
    A --> C["提交输入或调用引擎操作"]
    C --> Q
    Q --> D["对话记录与会话存储"]
    D --> A
```

[`turnEventEmitter.Emit`](../../../engine/runtime_events.go) 先补齐事件信息并更新状态，再将事件交给消费端。因此，即便取消后允许丢弃的事件停止投递，归并器中仍有对应记录。

## 状态由谁维护

| 状态 | 维护者 | 界面的职责 |
|---|---|---|
| 线程、回合、消息末尾、工具、Agent 执行、工作树、Goal、终端与待处理交互 | [`RuntimeStateStore`](../../../engine/runtime_state.go) | 读取隔离的快照，按需选择字段 |
| WorkItem、Todo 兼容数据及执行关系 | 根 QueryEngine 及其派生会话共用的 WorkBoard | 只通过 `TaskExplorerSnapshot` 读取，禁止本地推断或改写 |
| 查询、取消、授权结算、Goal 准入与状态迁移、主对话待处理输入 | `QueryEngine`、`RuntimeInputCoordinator` 及协作组件 | 调用引擎接口并显示结果 |
| Agent 执行、运行中补充要求和子任务的待处理消息 | `tools.AgentRunner` | 只调用与当前执行版本精确匹配的操作 |
| 对话历史和执行检查点 | transcript 和 session 包 | 查看、恢复、分叉并显示警告 |
| 当前线程、聊天内容、草稿、光标、滚动、选区和弹窗栈 | [`App`](../../../internal/tui/app.go) 与 `threadViewStore` | 保存有界的显示状态 |
| 进程内临时通知 | [`App.Update`](../../../internal/tui/app.go) 与 `NotificationStack` | 接收通知，记录可见时间，到期移除并显示最新一条 |
| 终端能力、焦点、重新接管及最终写入 | `terminalcap.Capabilities`、`FocusState`、`restoreTerminalCapabilitiesCmd`、`TerminalOutput` | 选择可用功能，接管后恢复由 App 管理的模式，串行写出 |
| 主题和组件样式 | [`App`](../../../internal/tui/app.go) | 启动时解析一次，验证显式切换，将同一份 `Styles` 传给已有和新建组件 |

[`threadViewState`](../../../internal/tui/thread_view_state.go) 保存界面状态。聊天条目可从引擎快照或持久记录重建。队列预览只供编辑，不能用来证明输入仍在等待处理。

## 草稿和待处理输入

每个线程有独立的草稿、结构化元素和撤销记录。图片元素只带标识、标签、MIME 和字符范围。只要某个草稿或撤销记录还能引用图片，App 就在共享媒体表中保留原始字节。异步读取完成后，要同时核对请求、主线程、草稿版本和插入位置，避免结果落到其他草稿。

提交时按原顺序生成并校验一份图文快照，向引擎提交一次。只有收到匹配的接收确认，界面才会清空草稿。不同入口处理等待输入的方式如下。

- **主对话忙碌时**，`RuntimeInputCoordinator` 持久保存会话私有的媒体引用和有序提示。队列预览、聊天、历史、改写、搜索和选择只接收脱敏描述。只有 `/queue edit` 能把对应记录还原成独立图文草稿，并在恢复草稿前原子地取出内容、持久移除待处理项。
- **子任务**先把文字放入 Agent 发件箱。协调器持久接收整批消息后才确认。子任务目前不支持图片。
- **重放时**不会派发待处理输入。空闲 TUI 可领取它并开始新回合。ACP 和逐行模式要等下一次允许接收输入的时机。
- **已保存的根会话启用 Goal 时**，App 还会监听独立的 Goal 信号。普通用户输入和运行时输入优先。只有空闲 TUI 可以领取对应的续跑请求并提交给 QueryEngine。状态栏读取归并器的 Goal 快照，无权决定目标完成或是否可续跑。

相关契约包括[草稿](contracts/composer.md)、[编辑](contracts/editing.md)和[队列](contracts/busy-queue.md)。

## 渲染与布局

`App.View` 按显式矩形组合界面，最后叠加活动弹窗。所有返回路径都经过 [`finalizeView`](../../../internal/tui/app.go)。已完成的聊天条目可按语义标识缓存，活动条目仍可变化。冻结条目和视口缓存还要求宽度、App 渲染环境完全一致。窗口大小、主题或字符单元宽度配置变化时，必须重新测量。

### 为什么跳到底部时有时没有未读数

`ChatView` 统一维护滚动跟随状态、单调递增的实时追加序号、首次离开底部的基线及其有效性。只在实时新增顶层历史时推进一次。条目修改、分组、完成、渲染、缓存、截断、重置，以及从对话、会话或 Agent 重建视图都不会推进。

离开底部后，非空视图为渲染和点击检测提供同一份 **Jump to bottom** 与新消息状态。同一进程内切换线程会保留 `ChatView`。从持久记录或 Agent 替换视图时保留离开底部的意图，但旧基线失效，因此只显示跳转操作。渲染和鼠标主键共用测量后的样式、居中行和左闭右开点击边界。

### 工具历史如何选择样式

[`toolHistoryRendererFor`](../../../internal/tui/tool_history_renderer.go) 统一分派工具历史。[清单测试](../../../internal/tui/tool_history_generic_test.go)逐项检查 `RegisterDefaults`，确保每个工具都有专用渲染器或已审查的通用路径。实际每轮能否被模型看见，还取决于注册状态和[工具选择](../../../tools/presets.go)。

专用渲染器通过 [`toolNameStyled`](../../../internal/tui/tools.go) 在 `Element` 背景上设置分类前景色。shell 和 MCP 使用品牌色，文件操作使用成功色，搜索、Task 和网页使用天蓝，Agent 和 Plan 使用权限紫色。To-Do 保留绿色别名，未知动态工具沿用 `ToolName`。只有 SGR 样式改变，标签、显示宽度、交互、分派、持久记录和回放都保持原义。

## 通知生命周期

[启动代码](../../../cmd/yhc/cmd/root.go)先创建 Bubble Tea 的 `Program`，再注册并启动 `tuiNotifyAdapter`。引擎回调只把通知复制进最多保留最近三条的待发队列，随即返回。唯一的投递循环按先进先出顺序取出通知，在锁外调用 `Program.Send`。队列溢出时丢弃最早的待发项，已取出的通知仍可继续投递。

```mermaid
sequenceDiagram
    accTitle: 终端通知的投递和过期
    accDescr: 引擎把通知放入有界队列后返回。投递循环把消息交给 Bubble Tea，界面从接收时开始计算可见时间。
    participant E as 引擎
    participant M as 待发队列
    participant B as Bubble Tea
    participant A as App.Update 与 NotificationStack
    E->>M: 提交通知
    M-->>E: 返回，无需等待界面
    M->>B: 在锁外发送
    B->>A: 串行投递
    A->>A: 记录可见时间与最早到期时间
    A-->>B: 重绘并安排带版本号的定时消息
    B->>A: 到期唤醒
    A->>A: 移除所有到期项
```

[`NotificationDeliveryMsg`](../../../internal/tui/notifications.go) 只携带消息和严重程度。`App.Update` 接收时才记时。[`NotificationStack`](../../../internal/tui/notifications.go) 默认显示五秒，最多保留最新三条，并维护最早到期时间。每次有效唤醒都移除当时已到期的所有通知。

如果新的截止时间更早，就更新版本号，旧定时消息失效。若淘汰通知使最早到期时间推迟，先前安排的唤醒仍然有效，到时再重新计算。`View`、`activeToast`、`Active`、`Count` 和渲染方法不读时钟，也不修改通知栈。

状态栏显示最新一条有效通知，其他条数用 `(+N)` 表示。焦点只影响独立的外部桌面通知。减少动效也不会关闭进程内投递和到期处理。

这条路径只供交互式 TUI 使用。逐行、无人值守、ACP、独立 MCP、日志和桌面通知各自处理。[`tea.Program.Run`](../../../cmd/yhc/cmd/root.go) 结束后，[`runTUIProgram`](../../../cmd/yhc/cmd/root.go) 关闭适配器，丢弃待发项，等待投递循环退出，再关闭 `TerminalOutput`。此后提交的新通知会被忽略。

## 会话与终端边界

恢复时重建持久消息和执行上下文，后续入口满足条件时才会启动新回合。历史工具调用和过期的交互回调不会重新执行。排队输入从独立记录恢复，需等领取后才能派发。界面的附属文件只恢复安全的子集。详见[会话](contracts/sessions.md)。

[终端生命周期](contracts/terminal-lifecycle.md)覆盖 Bubble Tea 的正常退出、EOF、挂起与恢复，以及 panic 时的延迟清理。App 为每次请求创建取消上下文。目前无法保证 CLI 根上下文的取消会传递到 App 发起的每个请求。

## 修改时要保留的约束

1. 运行时事件先归并再发布，不能从界面组件反推执行结果。
2. 缓存和淘汰界面状态不能改变引擎记录。
3. 待处理交互始终归属原线程。切换线程可以暂时隐藏并重建界面，不能替用户作答或吞掉请求。
4. 重放和查看历史都不能派发模型或工具调用。
5. 排队记录入队后不可改写，直到会话记录确认结算前都由唯一的协调器持久管理。界面预览不能证明已送达。
6. 紧凑布局可以省略细节，但命令仍须可用，持久记录仍须可查。
7. 每个默认工具都要有专用或已审查的通用渲染器，动态工具始终保留通用路径。

## 从源码复核

| 边界 | 实现与职责 |
|---|---|
| 事件顺序 | [`turnEventEmitter.Emit`](../../../engine/runtime_events.go#L47) 在投递前调用 [`RuntimeStateStore.Apply`](../../../engine/runtime_state.go#L448) 更新状态 |
| 界面状态 | [`App`](../../../internal/tui/app.go#L95) 保存交互状态，协调输入处理、渲染和终端清理 |
| 排队 | [`RuntimeInputCoordinator`](../../../engine/input_coordinator.go#L287) 管理待处理输入的接收、领取和结算 |
| 恢复 | [`QueryEngine.ResumeSession`](../../../engine/engine.go#L4381) 恢复已有会话，[`resolveResumedExecutionContext`](../../../engine/session_restore.go#L28) 确定继续执行时使用的上下文 |
| 通知 | [`tuiNotifyAdapter`](../../../cmd/yhc/cmd/root.go#L856) 隔离引擎回调与界面投递，[`NotificationStack`](../../../internal/tui/notifications.go#L38) 管理可见数量和到期时间 |
