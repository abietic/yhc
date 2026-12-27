# 工具调用如何获得授权

**Status:** current
**Last verified:** 2026-12-27

> **Ownership:** `QueryEngine` 协调权限请求，`engine/permission` 提供规则判断。

模型看得到一个工具，调用时仍可能需要确认。先核对工具和参数是否被 Hook 改写，再查当前规则、Plan 限制与权限模式如何决定最终结果。

[决策顺序](#判断顺序) · [模式](#权限模式) · [自动执行条件](#default-与-auto-的放行条件) · [拒绝记录](#权限拒绝记录属于哪个会话) · [Plan 审批](#plan-的审批入口)

## 工具权限的判断流程

判断同一个动作要分三次。模型请求中的工具清单决定能提出什么，`QueryEngine.evaluateInvocationPolicy` 决定本次调用是否获准，执行前还要确认工具、参数和文件路径没有变化。用户如何操作见[权限模式与示例](../../guides/permissions.md)。

生产入口提供交互或拒绝回调。嵌入方若未安装 `CanUseTool` 和 `PermissionPrompt`，需要自己负责调用授权。`NoInvocationPolicyInstalled` 表示没有这一层策略，不能把它记成一次 `Allow`。独立 MCP 使用[服务自己的策略](mcp.md#独立对外提供服务)。

## 判断顺序

`PreToolUse` 可改写输入，停止和否决先于工具执行。引擎对实际输入做验证并构造独立的动作描述。Hook 表示允许也不能越过明确拒绝。按下表自上而下检查，遇到终局决定就不再向下放宽。

| 顺序 | 核对什么 | 结果 |
|---|---|---|
| 1 | 注册身份、工具选择、Plan 范围、宿主的 `PermissionProvider` | 选择范围外或被 Plan 排除即拒绝。宿主可以进一步否决，不能扩大范围 |
| 2 | 活动 Plan 的 `ExitPlanMode` | 直接进入[对应版本的审批](#plan-的审批入口)。普通规则、历史授权和自动模式都不能代签 |
| 3 | 明确的 `deny` | 拒绝。Write、Edit 的别名还要检查规范名称。AppServer 的 `EnterPlanMode` 通过这里后可进入更严格的规划流程 |
| 4 | 少量按字面识别的高风险 Bash 动作 | 匹配的 `rm` 或 `rmdir` 需要一次新的 `AllowOnce`。无法询问或处于 `dontAsk` 时拒绝 |
| 5 | 当前 Plan 的精确文件能力 | 只准规范 Write、Edit 操作该会话或 Agent 的计划文件，核对绝对规范路径与符号链接范围。通过后跳过普通询问和分类 |
| 6 | 其他操作的 `ask`、`allow` | 询问或按模式检查允许规则。Auto 只接受来自本地或用户设置且工具和输入均精确匹配的允许规则 |
| 7 | Bypass、注册表的默认许可、`dontAsk` | 先处理绕过模式，再处理内置状态更新的默认许可。仍未命中时 `dontAsk` 拒绝 |
| 8 | 根会话授权、工作目录、记忆目录与允许编辑的范围 | 核对命令、路径或输入指纹。Read、Grep、Glob 可按明确的目录范围授权。Auto 与 `acceptEdits` 可按范围放行 Write、Edit |
| 9 | [隔离证明和 Auto 分类](#default-与-auto-的放行条件) | 符合条件的 Bash 可直接通过。Auto 先排除必须交给人的操作，再考虑模型分类 |
| 10 | 仍需确认 | 由交互入口询问。执行层 `Checker` 对最终未解决的 `ask` 拒绝执行 |

当 Bash 仍需确认而[无交互入口](../../../cmd/yhc/cmd/headless.go)无法询问时，模型会收到命令未执行的反馈。如果上下文最后一条是 Bash 返回的结果且没有工具错误标记，反馈提醒模型利用已有结果，检查失败时先解决原因再复验，任务完成或受阻时说明实际执行和未验证的部分。返回结果本身不能证明命令成功。这条反馈不授予权限，也不会自动结束任务。

### 确认后为什么还会被拒绝

授权绑定请求名与规范工具、注册代次、最终输入、解析后的路径与根、工作目录、会话、Agent、入口、Plan 和有效策略。交互最多改写一次参数。改写后重建动作并重新检查，若变成需要单次授权的命令，则在写入会话或永久授权前拒绝，须重新发起受限请求。

ProjectGraph 恢复一批决定时，从同一个策略修订开始，逐个重建并结算。只有本批成功授权产生的修订才能推进这条链。外部变更使当前及后续决定失效。设置文件只在进程内串行读改写。派发前再次核对实际路径、能力代次和注册表读取租约，祖先路径变为符号链接或实现被替换都可能使旧许可失效。隔离工作树中的子任务以自己的工作目录为权限根，父会话提供交互也不会扩展其文件范围。

## 权限模式

| 用户选择 | 影响哪些分支 |
|---|---|
| `default` | 采用确定的允许路径，剩下的询问用户 |
| `plan` | 只开放明确列出的探索和澄清工具、TodoWrite、指定计划文件的 Write 或 Edit，以及审批出口 |
| `acceptEdits` | 允许指定根内的文件编辑。不会按命令名放行 Bash |
| `bypassPermissions` | 普通操作可跳过交互。明确拒绝和高风险命令的单次确认仍有效 |
| `dontAsk` | 不进入普通交互兜底 |
| `auto` | 先核对精确授权和可判定的安全范围，再按动作选择人工询问或分类 |

`bubble` 只供子任务把询问交给父级。`auto` 可经配置、启动参数、会话恢复和 `/permissions mode` 选择。在会话内进入绕过模式需要显式确认，普通模式设置和 ACP 模式选择不能代替确认。[`/mode`、顶层 `/bypass` 与 `/yolo`](commands.md#已移除命令的兼容处理) 已移除。启动参数 `--yolo` 仍可用。[命令定义](../../../engine/commands/cmd_permissions.go)校验一条带引号的规则和写入范围，拒绝未知选项。

TUI 的 Shift+Tab 从 Default 进入 Plan，再次按下显示风险确认。确认后才切换至 Bypass，取消保持 Plan，Bypass 再切回 Default。活动轮次和等待审批可阻止切换。主动放弃 Plan 会恢复进入前的模式。用户切换和模型请求审批是两条路径。

## Default 与 Auto 的放行条件

### Bash 还要核对隔离证明

`allow_once_only` 同时进入请求身份和持久化决定。TUI、Plain、ACP、AppServer 只应展示许可范围内的选项。适配器和引擎分别拒绝伪造的长期授权。高风险识别范围有限，未命中仍须走正常判断。

对普通内置 Bash，Default 或 Auto 只有在完整的 Darwin Seatbelt Guest 证明下，才能**依据隔离结果**跳过常规询问。要求受限工作区可用、网络被拒绝、工具和参数验证完整，且适配器、执行策略、绑定摘要、能力代次、根目录身份与各项约束完全相符。仅看到 `degraded` 不足以判定。执行前证明变化会返回 `sandbox_binding_expired`。

Linux 的 bubblewrap 不能阻止后来创建原本不存在的受保护路径，无法凭这项证明自动放行。精确规则等显式授权另行判断。权限模式不会扩大 Bash 的系统隔离范围，Shell Hook 和配置的 stdio MCP 也不继承这份证明。详见[进程隔离](../platform/runtime-services.md)和[各平台的实测边界](../../history/permissions/guest-isolation.md)。

### Auto 何时使用模型

1. 仍未获授权且能力信息不全、来自 MCP 或动态扩展、涉及网络、子 Agent、直接交互，或不能完整描述的 Shell 动作，需要人来判断。没有交互入口就拒绝。
2. 剩余符合条件的内置操作才可能进入 `ClassifyToolUse`。它使用当前对话模型，输入包含工具参数和末尾最多五条消息中的非空内容。空消息不会向前补齐。每条去除首尾空白，超过 500 字节时只取前 500 字节并追加 `...`。输出最多 256 个 token。去掉思考片段后须能唯一识别 `<allow/>` 或 `<block/>`。空白、畸形或歧义结果按拒绝处理。
3. 调用出错、结果要求询问、连续拒绝 3 次或累计拒绝 20 次时，转回交互路径。拒绝如何跨轮保存见[会话计数](#权限拒绝记录属于哪个会话)。

### 独立评审只提供观察结果

需要单独启用旁路评审。只有主 Agent 中本会进入分类器的合格内置动作才可提交，图的交互探测不会发起评审。`permission_review_v1` 投影限制字段形状、字节数和相对路径信息。最近三次公开用户提交只记录是否出现，不转发用户原文、工具返回、仓库内容或历史合成消息。

评审使用独立指定的提供方、模型和超时。结果必须是有界的严格 JSON，且请求、调用、随机标识、动作摘要、策略、注册代次、根及运行时身份仍然匹配。状态只在本进程展示，关闭时取消并等待评审结束。它不会改变授权、分类、提示、拒绝计数或派发。要判断能否参与正式裁决，查[尚未解决的 G14](../../migration/REMAINING.md)。

本地审计另行启用。每次合格事件生成独立标识，记录资格、尝试、终态、对照和写入诊断。只有同一未变更动作的直接结构化回答可作人工标签。合并请求、改写和绑定漂移都不能充当标注。审计不保存会话原文、凭据、绝对路径或动作摘要。

- 每个带审计的引擎有一个容量 128 的队列，非阻塞写入，由单个写入者消费。关闭时最多等 250 ms 排空。若接收方不响应取消，写入者可能仍然阻塞，无法据此认定数据已落盘。
- ACP 的多个会话共享同一 Agent 的存储。目录权限 `0700`，分段与协调文件 `0600`，核对身份并加锁。每段 1 MiB，最多保留 8 段，按大小轮换。独立 MCP 和子评审不参与。
- [审计报告](../../guides/permissions.md#检查或删除审计记录)区分没有数据、保留窗口和部分记录。只有尝试与终态成对出现才进入延迟分位数。孤立终态仍计入结果。丢弃、损坏或写入异常不能当成零错误。确认删除仅移除所属分段。

## 权限拒绝记录属于哪个会话？

| 情形 | 本轮拒绝明细 | Auto 模式的拒绝计数 |
|---|---|---|
| A 开始下一轮 | 清空 | 保留累计值。成功会清零连续拒绝次数 |
| A 成功恢复到 B | B 从空明细开始 | B 从零开始 |
| 在另一宿主暂存 B，随后放弃或提交重试 | 活动 A 的明细保持原样 | A 保留计数，提交的 B 使用自己的计数 |
| 子代理收到拒绝后关闭 | 只记录在子引擎 | 父引擎继续使用自己的计数 |

例如 A 连续拒绝三次后，Auto 会回到人工询问。此时暂存 B 再放弃，A 仍会询问。`sessionDenials` 在原有引擎锁内绑定这两种状态。项目审批记录、权限模块的否决和最终裁决继续遵循各自的规则。[会话绑定](../../../engine/session_denials.go) · [恢复与子代理回归](../../../engine/session_denials_test.go)

## Plan 的审批入口

`QueryEngine.PlanState` 持有阶段、计划身份、修订、进入前的模式和待处理请求。进入审批前从 `Active` 转到 `AwaitingApproval`。每个终局选择都会回到 `Active`，只有已获准且工具执行成功的退出才能提交 `Inactive`。下一轮才刷新模型看到的工具。

引擎记录初始文件摘要 `InitialPlanDigest`，入口回报实际展示的 `ReviewedPlanDigest`。结算时重读同一路径，核对 `sha256:<小写十六进制>`、修订、请求、工具调用和目标模式。`Approve`、`Revise`、`Cancel` 都是意图。只有精确结算能生成本次可用的能力。要求修改保留反馈，不计为普通拒绝。取消不授予执行权限。`allowedPrompts` 也不会变成持久规则。

| 入口 | 能证明用户看过什么、选了什么 |
|---|---|
| TUI | 单独的绕过风险确认框默认选 No。只有再次明确选 Yes 才报告 `Confirmed=true`。返回操作列表保留视口、草稿、光标和撤销状态。退出审批发出取消 |
| Plain | 展示准确内容。任何绕过目标都要再次输入 `BYPASS`，包括恢复到先前的绕过模式。否定返回目标列表，丢失输入取消 |
| ACP | 各轮使用同一工具调用 ID 和截止时间，选择绕过后再询问 Confirm 或 Back。返回时重发原选项，超时或不完整响应不能批准 |
| 桌面 AppServer | 经[审核内容接口](../../../server/appserver/interaction_routes_test.go)交付文件。服务端核对已交付的修订与摘要，确认位必须与批准的模式相符，拒绝由渲染端自行指定的身份 |
| 普通无头入口 | 没有人工审批。需要决定时进入等待或拒绝流程，绕过模式也不能代签 |
| 独立 MCP | 不注册需要 Plan 转换的工具 |

重放 JSON、旧的工具调用 ID、普通允许或合并询问都不能批准退出。兼容字段 `Approved` 只接受初始字节未变的旧输入，规范化后会清除。审批不会创建会话或永久许可。故障复现和回退条件见 [Plan 审批记录](../../history/permissions/plan-review.md)。

## 必须保持的行为与边界情况

- 权限判定区分 `Allow`、`Deny`、`RequireHuman` 和 `Review`。可见工具列表、只读标记与交互选择都不能独立决定最后执行的动作。
- `DefaultPermissionAllowed` 只对明确声明能力且标记默认许可的内置进程或运行时状态更新生效。当前包括 `TodoWrite` 和 `update_goal`。显式询问和拒绝仍优先。前者使用[会话与 Agent 对应的工作板](../runtime/tasks-and-agents.md)，后者还要核对[根目标轮次](../runtime/goals.md)。
- 规则、授权、模式、Plan 身份、根会话、工作目录、附加根与工具选择构成有效策略快照。动作身份还包含注册与执行信息。恢复和派发必须分别核对，不能只比较策略摘要。

## 源码入口

| 责任 | 代码 |
|---|---|
| 判定、策略版本和改写 | [evaluateInvocationPolicy](../../../engine/engine.go) · [动作](../../../engine/permission_action.go) · [策略快照](../../../engine/permission_policy.go) · [执行](../../../engine/tool_execution.go) · [图恢复](../../../engine/graph_hitl.go) |
| 规则与批准 | [规则](../../../engine/permission/rules.go) · [写入](../../../engine/permission/persist.go) · [作用域](../../../engine/permission/approvals.go) · [最终检查](../../../engine/permission/check.go) · [模式切换](../../../engine/execution_controls.go) |
| 工具身份与隔离 | [注册表](../../../tools/registry.go) · [执行策略](../../../engine/execution_policy.go) · [隔离绑定](../../../engine/containment/binding.go) · [改写与派发测试](../../../engine/permission_action_test.go) |
| Plan | [工具范围](../../../engine/plan_tool_policy.go) · [状态](../../../engine/plan_state.go) · [文件摘要](../../../engine/plan_digest.go) · [目标模式](../../../engine/permission_interaction.go) · [桌面结算](../../../server/appserver/permission_broker.go) |
| 模型与观测 | [分类器](../../../engine/permission/classifier.go) · [上下文截取测试](../../../engine/permission/classifier_edge_test.go) · [拒绝计数](../../../engine/permission/denial_tracking.go) · [评审](../../../engine/permission_review.go) · [评审路由](../../../engine/provider/reviewer.go) · [审计队列](../../../engine/permission_review_audit_dispatcher.go) · [本地报告](../../../engine/permission/review_audit_report.go) |

[评审设计和交付](../../history/permissions/reviewer.md) · [对照研究](../../migration/reference/engine/auto-permission-review.md)
