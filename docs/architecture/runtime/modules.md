# 可替换的策略与会话资源

**Status:** current
**Last verified:** 2026-12-12

> **Ownership:** 选择模块时要保留的执行、授权和恢复顺序，及对应的回归入口。

选择实现之前，先分清**要换一条策略**，还是**要改变会话持有的资源**。例如，切到 SQLite 可以换掉记录器，恢复时由谁提交、什么时候释放旧句柄仍由引擎决定。

[模块名、默认值与配置](composition.md#从配置到一次会话) · [工具分组](../capabilities/tool-registry.md#内置工具组) · [安装存储后端](../state/sqlite.md) · [依赖与清理](composition.md#上游项目资源失败时谁需要重试)

## 改一项能力，需要重编译吗？

| 我想做什么 | 交付方式 | 何时生效 |
|---|---|---|
| 调整重试、压缩、工具可见性或 Agent 并发 | 选择内置模块，或用 `plugin.json` 组合宿主支持的策略。[配置示例](composition.md) | 新宿主读取配置 |
| 提供自己的存储代码，或接入外部工具 | 安装实现存储协议 v1 的 Python 包，或声明一个 MCP 工具服务。[SQLite 示例](../state/sqlite.md) · [MCP 示例](../../guides/extensions.md#安装提供-mcp-工具的本地包) | 新宿主使用所选存储或连接所配置的工具服务 |
| 改终端界面、桌面页面或面板 | 包可选择已有终端驱动和随宿主发布的桌面页面，也可声明只读面板。[界面示例](composition.md#切换终端和桌面界面) | 驱动和页面在启动时选择，面板布局支持运行中刷新 |
| 编写新的 Go 策略或包装 Bubble Tea 模型 | 实现 `RuntimeModule` 并链接进宿主，再按名称选择。[模块契约](../../../engine/plugins/core_modules.go) | 构建包含该模块的宿主后可选 |

例如，让新会话在模型首次失败后停止可选重试，可以选 `yhc.fail-fast`。要让记录写入 SQLite，安装包提供的是实际执行事务的程序。两者都通过配置选择，代码的发布方式不同。[策略清单解析](../../../engine/plugins/package_core.go) · [存储进程](../../../engine/plugins/storage_process.go)

## 哪些规则由内核决定

| 内核契约 | 插件可参与的部分 | 宿主必须保证的结果 |
|---|---|---|
| 模块依赖与资源释放 | 声明依赖，通过会话服务取得对象，在作用域登记清理动作 | 启动前校验依赖，启动失败时撤销已取得的资源。正常关闭时先停产生活动的服务，再写最终检查点，最后释放剩余资源。[模块作用域](../../../engine/plugins/scope.go) · [关闭顺序](../../../engine/session_scope.go) |
| 图执行与工具授权 | 选择遍历、缩小模型工具清单、增加权限否决 | 所有入口遵守原生校验、审批与执行顺序，已拒绝的操作不会因更换模块获准。[查询内核](query-engine.md) |
| 会话身份、检查点与恢复提交 | 选择会话存储后端，准备目标资源 | 核对会话、线程、Agent 与图阶段。普通执行会话先复核 WorkBoard 并提交输入恢复，再发布新身份。暂存持久提交开始后，只能重试或关闭。[恢复顺序](recovery.md#从项目-a-恢复到-b哪些资源会切换) |
| 执行控制、预算与终态 | 配置重试候选、队列优先级、并发和预留名额 | 领取、去重、取消、Goal 用量结算和终态由宿主执行。[调度边界](scheduling-policies.md) · [执行契约](query-engine.md) |
| 事件与界面宿主 | 选择终端驱动、Desktop 已打包页面和只读面板 | TUI 负责恢复终端，Electron 持有窗口、IPC 和后端进程。ACP 与配对 Web 沿用宿主的事件和连接协议。独立 `serve mcp` 直接导出工具，不创建会话引擎。[入口与传输](../platform/entrypoints-and-transports.md) |

## 会话资源如何绑定

| 会话资源 | 已统一的生命周期 | 对外可用范围 |
|---|---|---|
| AgentRunner、WorkBoard | 根会话管理 runner 和任务权威，子代理借用；恢复时重检目标任务绑定。共享 runner 按所属根绑定执行器及删除准入 | 嵌入方可注入 runner，任务交接与结算由宿主负责。[绑定示例](composition.md#两个会话能共用一个-agentrunner-吗) |
| 设置监听、项目 Shell Hooks、Skills、提示命令 | 切换项目时更新监听与项目资源。Hooks 冻结目标配置，暂存提交后安装；Skills 在暂存回放前绑定目标视图 | 工厂、加载内容或目录可选，各自的切换时机由会话管理。[Hooks 时序](../capabilities/hooks.md#恢复后从哪个项目加载-shell-hook) · [Skills 示例](../capabilities/skills.md#跨项目恢复时技能属于谁) |
| MCP 连接、Agent 定义查询 | 根会话管理连接，子代理按归属借用。已链接插件通过 `engine.agent-definitions` 查询当前会话，取得独立只读快照 | MCP 服务可配置；Agent 查询接口提供当前视图，修改和生效由宿主管理。[连接归属](../capabilities/mcp.md#恢复会话时谁持有连接) · [只读查询](tasks-and-agents.md#会话插件怎样读取-agent-目录) |
| 输入队列、文件读取状态、大工具结果文件 | 从目标记录器绑定队列、投递凭据和媒体目录；文件读取历史从快照重建，子代理复制当前缓存；大结果按会话延迟落盘 | 调度策略可选，队列账本、读取缓存和本地 `tool_results` 使用内置实现。[输入与文件恢复](recovery.md#从项目-a-恢复到-b哪些资源会切换) · [结果文件](../state/large-tool-results.md#会话绑定与恢复) |
| 恢复时发布资源 | `preparedSessionRebind` 持有输入、记忆发布动作、目标 Hooks 和 MCP 状态，普通与暂存恢复共用项目资源发布入口。WorkBoard 复核、Goal 检查点和提交顺序由内核控制 | 当前用于宿主内部。插件作用域另有依赖启动、失败回滚与释放契约。[资源发布](../../../engine/session_rebind.go) · [暂存提交](../../../engine/restore_staging.go) · [作用域](../../../engine/plugins/scope.go) |

## 项目切换的失败路径

在 A 工作时尝试恢复 B。只要还处在可放弃的暂存阶段，B 的私有视图就不能代替 A 的活动状态。开始持久提交后，按[恢复顺序](recovery.md)决定重试或关闭。

| 会话边界 | 可复现的例子 | 代码与回归 |
|---|---|---|
| **记录器** | 从 A 恢复 B，B 的读取报错。释放新取得的 B 一次，A 仍可续写。在活动 A 上改名只刷新借用的记录器。 | [会话记录器](../../../engine/session_recorder.go) · [取得、借用和暂存测试](../../../engine/session_recorder_binding_test.go) · [查看、回放与 fork 回滚](../../../engine/session/storage_test.go) |
| **工具结果预览** | A、B 各有调用 `target-tool`。恢复 B 后取 B 已保存的预览；旧记录没有预览时沿用当前预算策略。只有重置边界写成功才清空预览历史。 | [预览绑定](../../../engine/session_preview_history.go) · [恢复与清空测试](../../../engine/command_executor_test.go) |
| **项目审批记录** | A 和子代理共享会话级授权。暂存恢复到 B 时仍保留 A 的授权；提交后加载 B 的项目持久授权，调用方注入的对象继续可用。 | [审批绑定](../../../engine/session_approval_binding.go) · [跨项目测试](../../../engine/session_approval_binding_test.go) |
| **图检查点句柄** | 引擎从所选记录器定位检查点，直接查询缺少句柄时使用内存。同一会话身份产生相同的检查点 ID，恢复仍须通过图身份校验。 | [句柄选择](../../../engine/graph_hitl.go) · [中断恢复与只执行一次测试](../../../engine/graph_hitl_test.go) |

## 工具预览、用量和运行状态如何切换？

| 观察点 | 例子 | 可观察的结果 |
|---|---|---|
| **可选预览策略** | 同组新工具结果超限时，默认先缩短最大的结果。选择 `yhc.preview-oldest-first` 后先缩短靠前的结果。 | 恢复 B 时，已保存的预览逐字进入模型请求。旧记录没有预览历史时，新策略可以参与选择。[配置与 Go 接口示例](compaction.md#怎样选择新工具结果的预览顺序) · [模型输入与存储回归](../../../engine/session_preview_policy_test.go) |
| **用量视图绑定** | 活动会话 A 的输入用量为 2。暂存宿主回放 B，B 的供应商报告输入用量为 0。 | A 仍显示 2。暂存宿主可以显示 B 的已知零值，提交后继续使用同一份摘要。缺少用量记录的会话显示未知。[跨项目与暂存回归](../../../engine/session_views_binding_test.go) |
| **运行状态绑定** | 在 A 执行 `/resume B`，或关闭活动子代理。 | 命令在 A 开始，就在 A 的状态机上收尾。B 从空闲态开始。关闭子代理或放弃暂存会释放其跟踪器和计时器，父会话仍可保持活动。[回合绑定](../../../engine/session_run_state.go) · [关闭回归](../../../engine/session/activity_test.go) |

```mermaid
flowchart LR
    accTitle: 恢复 B 时的会话状态归属
    accDescr: B 的记录提供保存的预览和用量。普通恢复在身份切换处绑定，暂存宿主先展示私有视图，提交沿用，放弃则释放自己的活动跟踪器。各引擎单独拥有状态机和计时器。
    B["B 的会话记录"] --> P["已保存预览 → 模型请求"]
    B --> U["B 的用量摘要"]
    U --> O["普通恢复：随 B 身份绑定"]
    U --> S["暂存宿主：可读 B 的用量"]
    S -->|提交| C["沿用 B 的视图与运行状态"]
    S -->|放弃| D["释放暂存宿主的跟踪器"]
    A["A 的进行中回合"] --> F["在 A 的状态机上收尾"]
```

## 按能力复查

- 新增回调时，对照 [Hook 快照与撤销](../capabilities/hooks.md#怎样撤销一个原生-hook)和[命令、工具、监听的释放顺序](composition.md#怎样让命令工具和监听随插件一起释放)。撤销不改变已开始的一次分发。
- 启用包后发现调用次数或并发上限变化，分别检查[调度策略](scheduling-policies.md)、[工具可见性](../capabilities/tool-registry.md)和[跨进程用例](../../../scripts/e2e/core_modules_test.go)。只关闭[自动预取](prefetch.md#只关闭自动技能预取)不会禁用显式 Skill。
- 工作台面板刷新失败时，先查[上一次有效目录](../desktop/README.md)。选择随包发布的页面和贡献只读面板是两种不同操作，见[界面模块](composition.md#切换终端和桌面界面)和[面板示例](composition.md#给工作台增加会话面板)。

## 资源归属的回归用例

| 资源 | 验收场景 |
|---|---|
| Shell 绑定与释放 | 根与真实子代理分别创建管理器，借用优先，目标构造被拒时保留源身份，修复后可重试。[生命周期测试](../../../engine/session_shell_module_test.go) |
| MCP 会话连接 | 同名工具切换所有者；并发准备只连接一次；提交失败后重试复用准备代际；子代理退出时父工具可用。[真实进程测试](../../../engine/mcp_image_result_test.go) |
| Skills 跨项目恢复 | A 与 B 有不同的技能。验证暂存回放、普通恢复、空目录和禁用 workspace 工具组。[会话测试](../../../engine/skill_wiring_test.go) |
| 提示建议与后台服务 | 独立实例、失败回滚、暂存恢复和关闭检查点。[活动测试](../../../engine/session_activity_providers_test.go) |
| 子代理执行器创建与继承 | 两个根会话各自启动真实子代理；子代理退出后父任务仍可写，工厂失败时共享资源保持未绑定。[工厂测试](../../../engine/session_subagent_factory_test.go) |
| 大工具结果落盘 | 启动和恢复统一按记录目录与会话 ID 创建句柄，每回合取得自己的实例。真实子代理的大结果写入子目录，暂存放弃保持目录未创建。[路径示例与架构图](../state/large-tool-results.md#会话绑定与恢复) |
| WorkBoard 启动与恢复绑定 | 暂存后标记损坏，首次提交失败；修复后插件拒绝一次，再重试，根与子代理继续使用同一任务权威。普通恢复续写只进入目标会话。[恢复测试](../../../engine/session_workboard_binding_test.go) |

存储协议 v1 的后端实现可单独运行[作者自测](../state/sqlite.md#作者怎样检查自己的后端)和[历史读取基准](../state/sqlite.md#大历史的追加列表与分页成本)。
