# 在终端审阅代码和管理任务

**Status:** current

**Last verified:** 2026-12-23

> **Ownership:** 区分交互终端、脚本、管理命令与协议服务的输入和副作用。

## 下一条输入由谁提供

直接运行 `yhc` 打开全屏终端。只需要逐行对话时用 `yhc --plain`，面板和快捷键仅在支持的界面可用。

| 输入来源 | 入口 | 交互边界 |
|---|---|---|
| 脚本提交一条提示 | [`yhc exec`](exec.md) | 子命令选项跟在 `exec` 后。根命令的一次性兼容形式为 `yhc -p` |
| 已保存的对话 | [`yhc resume SESSION_ID`](sessions.md) | `sessions resume` 只验证恢复，随后退出 |
| 桌面工作台 | [`yhc serve app`](desktop.md) | 工作台通过本机服务访问会话 |
| IDE 管理对话 | `yhc serve acp` | 由客户端管理会话句柄与授权交互 |
| 外部客户端只需调用工具 | `yhc serve mcp` | 只暴露[独立服务允许的工具](permissions.md)，不启动对话 |

## 在终端完成一次审阅

1. 输入 `/help` 查当前可用命令，或用 Ctrl+K 搜索并填写参数。`/help NAME` 可查用法。
2. 输入 `/diff stat` 看改动范围。只想讨论一段文件时，试试 `解释 @cmd/yhc/main.go#1-10`，按 Tab 附上选中的内容。更多选法见[上下文操作](files.md)。
3. 运行中追加要求时，选 **Steer now** 在下一个安全点补充，或 **Next turn** 等当前任务结束。`/queue` 可以查看待处理输入。已经被执行方接收的条目不能再撤回。
4. 用 `/recap` 看执行情况，`/changes` 查实际捕获的文件变更。[文件恢复](files.md#预览并恢复文件)需要单独预览与授权。

## 按目的查斜杠命令

| 目的 | 命令与限制 |
|---|---|
| 新建、清空、压缩、分叉 | `/new`、`/clear`、`/compact`、`/fork` 对历史的影响不同，见[会话操作](sessions.md) |
| 检查运行状态 | `/status` 看当前状态，`/context` 看上下文，`/usage` 看用量，`/doctor` 看诊断 |
| 改模型与设置 | `/model` 与 `/effort` 作用于当前模型，`/config` 查看来源，空闲时用 `/settings` 改[持久默认值](models.md#编辑持久默认值) |
| 调整授权 | `/plan` 进入规划，`/permissions` 检查模式与规则 |
| 查看项目 | `/diff`、`/files`、`/add-dir PATH`。后者会扩大会话工作范围 |
| 查看执行与任务 | `/tasks` 查看 WorkBoard，`/agents` 查看运行中的 Agent 和可用类型，Ctrl+T 打开任务面板 |
| 使用扩展 | `/skills`、`/mcp`、`/reload-plugins`。`/commit` 和 `/review` 是内置工作流提示，工具仍需授权 |
| 退出 | `/quit` 或 `/exit`。退出后按[会话指南](sessions.md)继续 |

欢迎页有时仍会提示 `/mode`。该命令已移除，切换模式请用 [`/permissions mode MODE`](permissions.md)，例如 `/permissions mode plan`。

快捷操作随入口和忙闲状态变化。以当时的 `/help` 和[命令注册表](../architecture/capabilities/commands.md)为准。`/login`、`/plugin`、`/branch`、`/rewind` 等旧名称只给迁移提示。`/settings` 已有独立的编辑功能。

## 继续已有 Goal

在支持保存的 TUI 或 Plain 会话中，`/goal 让失败的测试通过` 会立即启动目标。用 `/goal pause` 暂停、`/goal resume` 继续。创建时会读取 `goal.default_token_budget`。预算和配置都省略时，Goal 继续累计用量，但没有目标级 token 上限。脚本无法用普通 `exec` 代替目标续跑。

```bash
yhc goal run \
  --resume SESSION_ID \
  --max-continuations 8 \
  --output-format json
```

`goal run` 不接收新提示，也不读取标准输入。它只消费所选目标可继续的工作，可能发出多次付费请求。标准输出是一个带版本的 `goal_run` 对象。普通 `exec` 和 `-p` 各提交一条提示。

| 退出码 | 怎样处理 |
|---|---|
| `0` | 持久化目标为 `complete` |
| `1` | 检查是否暂停、被阻塞、达到预算或续跑次数上限，或仍在等待 |
| `2` | 检查参数与用法 |
| `130` | 取消后已处理持久化停止状态 |

需要按请求控制消耗时，查[调用上限](limits.md)和[Harbor 分段核账](../contributing/evaluation/accounting.md)。[目标状态和续跑条件](../architecture/runtime/goals.md)与单次进程预算分开计算。

## 在命令面板里填参数

打开 Ctrl+K，空列表最多先显示三条进程内的最近命令和十二条建议。搜索时还可以看到暂时无法执行的命令及原因。只有成功执行的命令才进入最近列表，退出进程后清空。

1. 方向键选择，F1 展开来源、参数、直接副作用和是否调用模型。`Effect: none (direct)` 只说明处理器本身没有直接写入。`possible` 取决于动作，`unknown` 表示扩展未声明。
2. 按 Enter 选择命令。无参数命令可能立即运行。有参数时按 Tab 或 Shift+Tab 切换字段，带星号的字段必填。方向键切换已有选项，也可直接输入。
3. Esc 返回列表并保留草稿。确认 Skill 后，完整调用先进入输入框，再按 Enter 才会提交给模型。仅浏览和填写参数不发起模型请求。
4. 切换会话、修改草稿或重新加载命令后，重新打开表单。正在运行时，TUI 仅提供 `/agent`、`/team`、`/keybindings`、`/queue`、`/btw`、`/changes` 和 `/recap` 等当下可用操作，派发时重新检查状态。

## 哪些行为取决于入口

| 场景 | 可用范围与限制 |
|---|---|
| 查看任务和取消队列项 | 在 TUI 用 Ctrl+T、Ctrl+B、`/team` 等入口。任务操作受引擎提供的可用动作限制。Plain、普通脚本和 ACP 不提供同一套面板控制 |
| 复制和搜索 | `/copy [N]`、`/keybindings`、`/terminal`、`/search` 供 TUI 使用。复制只选已完成的助手消息，要求剪贴板可用，也不会生成备份 |
| 工作区检查 | TUI、Plain、脚本和 ACP 共用 `/diff`、`/files`、`/add-dir`。非 Git 目录、超时或取消时检查错误。文件列表排除工作范围以外的记录，添加目录会解析真实路径并检查重复 |
| 项目初始化与记忆编辑 | 在 TUI 或 Plain 使用 `/init` 和项目级 `/memory edit`、`/memory delete`、`/memory migrate`。后续由 Agent 通过普通授权工具完成操作 |
| 运行内置工作流 | `/commit`、`/review` 来自内置提示包。关闭包后命令不可用。重新加载失败时保留上一整代命令与帮助 |
| Goal 自动继续 | TUI 和 Plain 的持久根会话支持。Plain 优先处理用户输入和授权，遇到 EOF 或取消会持久暂停自动工作。协商支持的 ACP 客户端仍需显式继续 |
| IDE 恢复会话 | ACP 使用协议的 resume、load、fork 管理外部句柄。斜杠形式的 `/new`、`/resume`、`/fork` 会拒绝。`/clear` 和 `/compact` 由引擎处理 |
| 提供工具服务 | 独立 MCP 直接调用获准的工具，没有对话、压缩、历史回放和斜杠命令。任务数据只在该服务进程内存活 |

用量、费用、凭据或连通性没有可靠数据时，保留未知状态。要查某条命令为什么没有出现，先看[排查步骤](troubleshooting.md)，再看[注册与过滤规则](../architecture/capabilities/commands.md)。

需要核对实现时，从[入口与传输](../architecture/platform/entrypoints-and-transports.md)定位分发代码，再查[命令与参数](../architecture/capabilities/commands.md)。
