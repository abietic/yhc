# 斜杠命令的发现与派发

**Status:** current
**Last verified:** 2026-12-23

> **Ownership:** 解释命令怎样注册、按入口和运行阶段过滤、执行并返回结果。

用户打开命令面板时会话空闲，选中 `/model` 时主任务可能已经开始。面板只能说明打开时的可用性。真正派发前，引擎会重新检查入口、阶段、参数和运行能力。想找某个操作，先查[终端命令指南](../../guides/terminal.md#按目的查斜杠命令)。

[注册规则](#注册规则) · [各入口如何展示](#各入口如何展示命令) · [执行限制](#执行条件与安全限制) · [变更历史命令](#历史命令) · [旧名称兼容](#已移除命令的兼容处理)

## 命令为何能搜到却不能执行

```mermaid
flowchart TD
    accTitle: 从选择命令到接收结果
    accDescr: 入口按职责分类，注册表按当前状态重新检查。已移除或不可用的命令不执行。引擎负责一次性应用动作，客户端展示结果。
    I["选择或输入命令"] --> C["入口识别命令归属"]
    C --> R["注册表解析名称与参数"]
    R --> A{"当前可用且参数有效？"}
    A -- 否 --> N["返回原因或旧名称用法"]
    A -- 是 --> H["生成命令动作"]
    H --> L["入口处理本地界面"]
    H --> E["引擎校验并应用动作"]
    E --> V["按来源发送命令结果"]
    V --> S["客户端展示"]
```

[`Registry.Dispatch`](../../../engine/commands/registry.go) 去掉两端空白，按小写名称处理查找，保留带引号的参数边界。未闭合的引号、末尾孤立的转义符会被拒绝。它重建当前执行环境，通过可用性和 `ValidateArgs` 检查后才调用处理函数。

引擎动作以类型化数据交给[命令执行器](../../../engine/command_executor.go)。它校验动作和载荷，只应用一次。进入运行回合后，成功、失败或取消由 `EventCommandResult` 送回。[来源身份](../../../engine/runtime_events.go)固定在提交时的会话与线程，即便动作激活另一会话也不变。客户端展示结果时不能重复修改，回放只读取已记录的结果。

在回合接收前就遭到拒绝时，调用者只拿到错误反馈，没有可排序的运行事件。此时不能把错误插进另一个仍在执行的回合。

## 注册规则

每个 `QueryEngine` 持有一份 `commands.Registry`。同一条记录定义规范名称、别名、入口、可执行阶段、执行方、参数、返回类型和可选的动态能力判定。查询返回副本。

| 要查的问题 | 使用的接口 |
|---|---|
| 名称是否已注册 | `Get`、`GetFor`、`List`、`ListFor` 查活动记录。`GetRemoved` 和 `ListRemoved` 查已移除记录 |
| 这个入口现在能用什么 | `ResolveForContext`、`GetForContext`、`ListForContext` 依据当前环境解析 |
| 如何新增命令 | [`Registry.Register`](../../../engine/commands/module_command.go) 规范化名称与别名并检查碰撞。无前缀的旧名和旧别名仍保留 |
| 如何更新提示命令 | 校验[内置工作流](../../../engine/plugins/bundled/workflows.json)和全部配置来源。`ReplacePromptCommandGeneration` 在锁内完成最终冲突检查并一起替换映射、顺序、版本、摘要、来源和诊断。失败保留完整旧版本 |

核心命令优先。内置工作流使用无前缀名称。配置插件使用 `<plugin>:<command>`，因此 `plugin:bug` 可以和已移除的 `bug` 共存。详细帮助显示来源和信任级别。附加的 [Skill 命令](../../../engine/commands/skill_commands.go)还有自己的注册条件。默认活动项和移除清单由[目录测试](../../../engine/commands/p21_catalog_test.go)维护，实际可见列表还要受当前入口和扩展影响。

## 各入口如何展示命令

| 入口 | 命令操作 | 不能从这里推断的能力 |
|---|---|---|
| TUI | 帮助、补全、命令面板和派发按 TUI 能力过滤。选择器和本地面板由界面处理 | 看得到命令不保证此刻可执行，`/copy` 还依赖交互式剪贴板 |
| Plain | 引擎命令走[普通终端分派](../../../cmd/yhc/cmd/root.go)，可用的提示工作流作为模型输入 | 不提供 TUI 面板。`/goal` 还要满足[目标条件](../runtime/goals.md#哪些入口能继续) |
| `exec` 和兼容的 `-p` | [无交互入口](../../../cmd/yhc/cmd/headless.go)接收允许的会话、运行控制、诊断和工作区命令，统一渲染输出 | 不执行交互面板或提示工作流。`yhc goal run` 只领取指定会话的目标续跑，不派发斜杠输入 |
| ACP | 通过会话引擎执行当前允许的命令，包括清空、压缩、模型、权限和诊断 | `/sessions`、`/new`、`/resume`、`/fork` 在修改前被拒绝。会话身份操作按 [ACP 协议](../platform/acp-adapter.md)办理 |
| 管理命令与独立 MCP | [进程命令](../platform/entrypoints-and-transports.md)调用专门的管理服务。独立 [MCP](mcp.md) 只暴露工具 | 均不通过对话的斜杠命令表 |

### 主任务还在运行时

[阶段规则](../../../engine/commands/registry.go)默认按空闲处理。主任务运行时，TUI 允许以下操作，具体仍需能力判定。

- `/agent`、`/team`、`/keybindings` 只能无参数使用。`/queue` 进入队列视图。
- [`/btw`](../../../engine/commands/side_question.go) 检查主会话和独立提问能力。提交问题可触发一次不带工具的模型调用。
- [`/changes` 和 `/recap`](#历史命令)需要可读的主会话历史，打开面板本身不请求模型。

### 如何进入最近使用

[命令面板](../../../internal/tui/command_palette.go)在空查询下先显示仍可用的最近成功项，最多三条，再按主命令的显示顺序去重补齐。输入查询后，同时搜索主次命令、别名、描述、来源及路径。配置插件默认属于次级命令。排序与分组可查[发现测试](../../../engine/commands/p21_discovery_test.go)。

按回车时，[TUI](../../../internal/tui/app.go) 只记下这次面板提交的身份。引擎命令要匹配当前 `queryID` 和成功结果，本地动作要匹配本次提交并且应用成功。异步复制还要等相应的剪贴板请求确认成功，单条或批量结果都只记一次。

失败、取消、过期或已被替换的请求不能写入最近使用。手工输入同一条命令、队列、异步 Hook 或回放也不会继承这次面板提交。最近使用只保存在当前面板实例。

## 执行条件与安全限制

| 操作 | 谁决定是否生效 |
|---|---|
| `/model`、`/effort` | [引擎控制](../../../engine/execution_controls.go)按当前 profile 与适配器确定[推理档位](../platform/model-providers.md#推理强度)，在锁内复核并[保存绑定](../platform/model-providers.md#保存与恢复主路由)。旧 `SetModel` 也走 `ChangeModel` |
| `/plan`、`/permissions` | [权限状态](permissions.md)和活动回合串行变更。权限规则按 `list`、`add`、`remove` 操作。绕过需要完整的 `/permissions bypass confirm` 或等价的明确界面确认 |
| `/settings` | 只在 TUI 空闲时编辑[用户或项目的默认值](../../guides/models.md#编辑持久默认值)。`null` 删除该层覆盖。持久化前检查取消和过期状态，不会切换当前模型、写入密钥或开启绕过 |
| `/new`、`/clear`、`/sessions`、`/fork` | [会话服务](../state/sessions.md)区分新身份、同一身份的清空边界、持久记录操作和分支。新身份先提交再激活。分支按操作标识选择子会话，落盘时不覆盖既有目标 |
| `/diff` | [只读 Git 服务](../../../engine/workspace_commands.go)区分非仓库、运行器缺失、命令失败、超时和取消。默认清理重定向变量，禁用可选锁、外部差异程序、文本转换和 fsmonitor |
| `/files`、`/add-dir PATH` | [文件清单](../../../engine/commands/cmd_files.go)仅从已提交消息的工具参数取路径，解析后按活动根过滤去重。添加根目录时核实目录和符号链接，跳过已覆盖的子路径，在回合检查点保存规范路径 |
| `/copy [N]` | [复制动作](../../../engine/commands/cmd_copy.go)只选择已提交的助手消息。TUI 负责 OSC 52 或本机剪贴板，不生成临时文件 |
| `/init`、`/memory`、`/commit`、`/review` | [初始化](../../../engine/commands/cmd_init.go)和[记忆](../../../engine/commands/cmd_memory.go)的修改请求、内置提交及评审工作流产生普通提示。检查 Git、编辑和外部操作仍经工具和权限判断。`/memory status` 和 `browse` 只读清单 |

## 诊断信息怎样反映实际状态

[`DiagnosticsSnapshot`](../../../engine/diagnostics.go) 为 `/status`、`/context`、`/usage`、`/config` 和 `/doctor` 提供同一结构。字段携带来源、观察时间和 `known`、`unavailable`、`stale` 或 `refreshing` 状态。

- `/context` 列消息角色和调用数，有记录时显示提供方输入用量。`/usage` 累计消息和生命周期快照，明确指出损坏或缺失导致的覆盖缺口。没有用量元数据时不能报告零。按次核费见[用量记录](../../guides/usage.md)。
- `/config` 展示各字段胜出的来源。密钥只显示是否存在，地址只保留协议和主机。`/doctor` 的本地检查不能证明提供方可连接。`yhc config show` 和 `yhc doctor` 复用这些诊断。
- `/tasks`、`/agents`、`/skills`、`/mcp`、`/hooks` 读取[运行清单](../../../engine/commands/inspection.go)。各子系统各自保证快照稳定，跨系统无共同事务。检查型命令在管理器产生副作用前拒绝任务和 MCP 修改参数。

## 历史命令

[`registerWorkspaceHistoryCommands`](../../../engine/commands/workspace_history.go) 注册只读的 `/changes` 和 `/recap`。它们要求打开的主会话和明确的绝对工作区。把已捕获内容加入草稿前再次核对来源。`/recap` 展示[已捕获的记录](../tui/session-picker.md#已捕获的改动和执行结果)，不会请模型生成摘要。

按 **r** 才进入单独的文件恢复操作。预览选中路径，再请求一次性原生权限。**t** 和 **b** 为中断恢复准备相应操作，仍需通过[文件恢复检查](../tui/session-picker.md#文件恢复前的检查)。具体按键见[预览与恢复文件](../../guides/files.md#预览并恢复文件)。

## 已移除命令的兼容处理

已移除的规范名与别名不进入活动列表。直接输入保留的旧名时返回迁移提示和 `ActionNone`，不会替用户执行替代命令。`/reset`、`/exit`、`/ctx`、`/teams` 仍是有效别名。

| 以前的输入 | 现在怎样完成 |
|---|---|
| `/branch`、`/undo`、`/rewrite`、`/retry`、`/rewind` | 修正后重新输入、[将已发送的消息放回草稿](../tui/editor.md#按键由谁处理)，或用 `/fork` 分叉。恢复文件请看 [`/changes`](../../guides/files.md#预览并恢复文件) |
| `/color`、`/fast`、`/tag`、`/share`、`/release-notes` | 分别看 `/theme`、`/model`、`/sessions rename`、`/sessions export`、`/version` 与发布记录 |
| `/mode`、`/bypass`、`/yolo`、`/allowed-tools` | 用 `/permissions` 检查规则，用 `/permissions mode` 查看或[切换模式](../../guides/permissions.md#选择模式)。在会话中绕过仍须明确确认 |
| `/login`、`/logout`、`/env`、`/output-style`、`/plugin` | 凭据由外部管理。配置和环境查 `/config`、`/doctor`，插件查管理命令或 `/reload-plugins` |
| `/session`、`/remote`、`/stats`、`/cost`、`/bashes` | 依次按任务查 `/sessions`、`/usage` 或 `/tasks` |
| `/summary`、`/onboarding` | 需要概括时直接提问，`/compact` 用于压缩，`/init` 用于初始化 |
| `/bug`、`/feedback`、`/pr-comments`、`/issue`、`/commit-push-pr`、`/cpr` | 反馈走项目渠道。操作 issue、推送和发起 PR 需明确请求，或使用已配置的带前缀工作流 |

更早的 `/history`、`/rename`、`/export` 已退出注册和直接分派，使用 `/sessions` 或 `yhc sessions`。完整变化见[命令收敛与面板交付](../../history/engine/commands.md)。
