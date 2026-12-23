# 配置模型，查明哪个设置生效

**Status:** current

**Last verified:** 2026-12-23

> **Ownership:** 选择模型与端点，检查凭据来源，修改用户或项目默认值。

## 先做一次无网络检查

以 OpenAI 为例，通过现有的密钥管理方式把 `OPENAI_API_KEY` 注入当前 shell。不要把密钥写进命令参数、仓库或 shell 历史。下例让两条命令使用同一设置，后面的真实请求也会沿用它。其他提供方按下表替换。

```sh
export PROV=openai
yhc config show --output-format json
yhc doctor
```

先读每个字段的 `state`。在没有项目设置和其他覆盖项的环境里，对照下面两种结果。

| 当前 shell | `config show` 的关键字段 | `doctor` |
|---|---|---|
| 只设 `PROV=openai`，没有凭据 | `result.provider.state` 为 `unavailable`，提供方和端点可能没有 `value`。即使模型显示 `default` 也不能据此发请求 | 路由 `fail`，凭据 `skipped` |
| 再注入 `OPENAI_API_KEY`，未指定模型或端点 | 路由解析成功时，提供方为 `agenticopenai`，默认模型为 `gpt-4o`，凭据来源为 `env:OPENAI_API_KEY` | 路由和凭据检查通过，连通性仍为 `skipped` |

`openai` 是[配置短名](../../engine/provider/resolver.go)。[诊断字段](../../engine/diagnostics/types.go)中，空字符串的 `value` 可以省略，布尔值则保留。状态为 `unavailable` 时，`false` 也不能说明已经检查过凭据。

| 检查项 | 如何判断 |
|---|---|
| 请求发往哪里 | 在 `result.provider`、`result.model`、`result.endpoint` 中分别核对 `value` 和 `source`。显示结果会隐藏端点路径 |
| 哪份凭据生效 | `result.credential_configured.value` 应为 `true`，同一对象的 `source` 说明来源。若已设置 `PROV_API_KEY`，先检查它是否覆盖了专用变量 |
| 还缺什么 | `doctor` 的 `provider.route` 和 `provider.credential` 应通过。诊断不发请求，服务可用性仍需[实际提问](getting-started.md#4-用可以自己检查的问题试一次)验证 |

只想试一条命令时用 `PROV=openai yhc config show`。这种写法不影响下一次 `doctor`。

## 各提供方的环境变量

下表列出 YHC [内置配置](../../engine/model/provider_detect.go)的短名和默认值。`--provider` 也接受[别名](../../engine/provider/resolver.go)，例如 `dashscope` 对应 `qwen`，`volcengine` 对应 `ark`。账号实际可用的模型以所用服务为准。多个密钥变量按表中从左到右的顺序选用。

| 提供方与默认模型 | 专用密钥变量 | 端点变量 |
|---|---|---|
| `anthropic` · `claude-sonnet-4-6` | `ANTHROPIC_API_KEY` | `ANTHROPIC_BASE_URL` |
| `openai` · `gpt-4o` | `OPENAI_API_KEY` | `OPENAI_BASE_URL` |
| `google` · `gemini-2.5-flash` | `GOOGLE_API_KEY`、`GEMINI_API_KEY` | `GOOGLE_BASE_URL` |
| `deepseek` · `deepseek-flash` | `DEEPSEEK_API_KEY` | `DEEPSEEK_BASE_URL` |
| `glm` · `glm-5.3-flash` | `ZAI_API_KEY`、`ZHIPUAI_API_KEY` | `ZAI_BASE_URL` |
| `kimi` · `kimi-k3` | `MOONSHOT_API_KEY`、`KIMI_API_KEY` | `KIMI_BASE_URL` |
| `qwen` · `qwen-max` | `DASHSCOPE_API_KEY`、`QWEN_API_KEY` | `QWEN_BASE_URL` |
| `ark` · `doubao-1.5-pro-32k` | `ARK_API_KEY` | `ARK_BASE_URL` |

当前会话可用 `/model list` 查模型，用 `/model openai:gpt-4o` 请求切换。`/effort` 仅在当前适配器与模型有共同支持的推理档位时显示。多模态输入、回放与适配器差异见[模型运行时](../architecture/platform/model-providers.md)。

## 为什么改了文件还用旧模型

以普通的 provider/model 配置为例。项目中写了 `"provider": "openai"`，当前 shell 有 `PROV=glm`，这一次又传入 `--provider kimi`，最终选中 Kimi。决定端点、密钥和模型的是各自的规则。使用命名 profile 时，先核对 `model_profile`，不要与旧式指定提供方、模型、端点的方式混用。

```mermaid
flowchart TD
    accTitle: 普通模型配置的优先级
    accDescr: 用户与项目文件先合并，环境和命令参数依次覆盖，解析后可查看字段来源。权限规则另行合并。
    U["用户 settings.json"] --> F["合并文件默认值"]
    P["项目 settings.json"] --> F
    F --> R["解析提供方与模型"]
    Env["PROV、PROV_MODEL"] --> R
    Flag["--provider、--model"] --> R
    R --> D["检查选中值和来源"]
```

高优先级提供方可以排除不兼容的低优先级模型。`openai:gpt-4o` 这样的限定模型名本身也携带提供方。同一优先级的两者冲突会报错。未指定时，运行时还会按模型名、可用密钥和存储凭据尝试推断。

其他字段按下表从左到右查找。

| 字段 | 从高到低 |
|---|---|
| 密钥 | `--api-key`、`PROV_API_KEY`、提供方专用环境变量、`~/.claude/credentials.json` |
| 服务端点 | `--base-url`、`PROV_BASE_URL`、`api_base_url`、提供方专用端点变量、服务默认值 |
| 备用模型 | `--fallback-model`、`PROV_FALLBACK_MODEL`、`fallback_model` |
| 最大回合数 | 显式传入的 `--max-turns`、`CLAUDE_MAX_TURNS`、`max_turns` |
| 授权模式 | `-y` 或 `--yolo`、`--permission-mode`、`permission_mode`、`default` |

设置 `PROV` 后，通用密钥和端点只用于选定的提供方。[`/login`](../architecture/capabilities/commands.md#已移除命令的兼容处理) 已移除。`--provider-preflight` 会访问服务端，先确认端点来源。

## 编辑持久默认值

先运行 `yhc config settings --scope project` 检查原值。以下示例适合空白练习项目。`reset` 移除该层覆盖，如果之前就有项目值，请按记录恢复原值。

```sh
yhc config set reduced_motion true --scope project
yhc config settings --scope project
yhc config reset reduced_motion --scope project
```

查看 `fields.reduced_motion`。在空白项目里，设置后 `stored_value` 与 `effective_value` 都应为 `true`，`source` 为 `project`。重置后 `stored_value` 回到 `null`，生效值再按其他层级解析。`apply: new_session` 表示新会话才采用该默认值。

用户设置在 `~/.claude/settings.json`，项目设置在 `<project>/.claude/settings.json`。`settings.local.json` 参与权限规则合并，CLI 和 ACP 的常规模型配置不会从这里读取。`YHC_CONFIG_DIR` 也不会重定向这两个设置文件。新默认值在新会话中验证。

在空闲的 TUI 输入 `/settings project` 查看项目层。`/settings project reduced_motion false` 可显式覆盖上层的 `true`。`/settings project reduced_motion null` 移除覆盖。`/config` 只读当前结果。

| 设置组 | 可编辑字段 | 注意事项 |
|---|---|---|
| 模型与路由 | `provider`、`model`、`model_profile`、`api_base_url` | profile 只能选已有条目。切换到显式模型时先处理冲突字段 |
| 运行条件 | `max_turns`、`permission_mode` | 这里不能编辑凭据或绕过权限 |
| 界面偏好 | `theme`、`reduced_motion`、`prompt_suggestions` | 显式 `false` 会覆盖 `true`，要重新继承就移除项目值 |

桌面和 Web 通过 `GET /v1/settings` 读取范围、版本与字段，再用 `PATCH /v1/settings` 提交。写入和权限文件共用一把系统锁，保留未知字段，临时文件同步后再原子替换。版本过期、路径不安全或写入前被取消时，都应先重新读取，避免覆盖其他人的修改。

实现见[设置服务](../../engine/config/workbench_settings.go)、[斜杠命令](../../engine/commands/cmd_settings.go)和[工作台接口](../../server/appserver/settings.go)。

### 用 Config 工具修改设置

给模型使用的 `Config` 默认作用于当前项目，终端和 CLI 设置编辑器默认作用于用户。`Config` 按写工具检查授权，即使只查询也需要满足条件。规划模式、被拒绝或禁用时无法使用。独立 `serve mcp` 不提供它。

下面每行都是一次独立的工具调用参数。依次演示查询、写入整数、修改用户设置和清除项目覆盖。执行前先确认作用域和原值。

```jsonl
{"action":"list","scope":"project"}
{"setting":"max_turns","value":0,"scope":"project"}
{"setting":"reduced_motion","value":false,"scope":"user"}
{"setting":"max_turns","value":null,"scope":"project"}
```

- 读取后带上观察到的 `revision` 更新。版本冲突时重新读，检查差异后再重试。重置只移除选中范围的覆盖，当前会话的执行设置保持不变。
- 兼容字符串形式的布尔值和整数，以及旧的 `action/key/value` 参数。`permissions.defaultMode` 和 `provider.baseURL` 分别对应 `permission_mode`、`api_base_url`。JSON 数字最大安全整数为 9,007,199,254,740,991，更大整数需用字符串并通过设置校验。
- 不能通过这个工具读写密钥、权限规则数组、hooks、压缩或记忆。旧的 `.yhc/settings.json` 不会自动导入或删除。确认所需字段后，用共享编辑器重新设置。状态导入也不会将旧文件变成当前默认值。

## 一份可以裁剪的项目配置

```json
{
  "provider": "openai",
  "model": "gpt-4o",
  "api_base_url": "https://api.openai.com/v1",
  "fallback_model": "openai:gpt-4o-mini",
  "model_aliases": {
    "fast": "openai:gpt-4o-mini"
  },
  "max_turns": 0,
  "custom_system_prompt": "Follow the repository instructions.",
  "permission_mode": "default",
  "theme": "daybreak",
  "reduced_motion": false,
  "prompt_suggestions": true,
  "goal": {
    "enabled": true
  }
}
```

桌面、Web 和 TUI 默认使用浅色的 `daybreak`。要用深色可选择 `polar-night`。已有设置及 `dark` 和 `light` 别名仍有效。终端启动时，`EINO_THEME` 优先于文件设置。运行中可用 `/theme` 切换本次配色，终端背景由终端本身控制。ACP 不使用 `theme` 和 `reduced_motion`。

`max_turns: 0` 不设置回合数上限。`prompt_suggestions` 可触发额外模型调用，关闭后用新会话核对。`goal.enabled` 控制支持目标的入口，默认没有数值 token 上限。需要上限时在 `goal` 对象里增加正整数 `default_token_budget`。零不是有效的目标预算。

## 参数应该放在哪里

命令行参数只在本次运行生效。把参数放在使用它的子命令后面，例如 `yhc exec --model gpt-4o "解释入口"` 或 `yhc serve acp --model gpt-4o`。`serve mcp`、`version` 和 `completion` 会拒绝模型、权限和工具参数。

| 参数 | 适用入口 |
|---|---|
| `--provider`、`--model`、`--api-key`、`--base-url`、`--fallback-model`、`--provider-preflight` | 根命令的交互与 `-p` 模式、`exec`、`resume`、`serve acp` 用于配置模型 |
| `--permission-mode`、`-y` 或 `--yolo`、`--max-turns`、`--tools` | 同上，用于调整运行策略 |
| `--mouse` | 根命令的 TUI 和 `resume`。用 `--mouse=false` 禁用 |
| `-p` 或 `--print`、`--plain`、`--resume`、`--output-format` | 根命令选择交互和兼容模式 |
| `--resume`、`--output-format` | `exec` 选择会话和输出格式（文本、JSON 或 JSONL） |
| `--max-provider-calls`、`--max-total-tokens` | 参见[单次调用预算](limits.md)里的适用入口 |
| `--output-format` | `sessions`、`config`、`doctor`、`mcp` 和 `plugins` 各自定义管理命令的输出格式 |

## 控制可见的内置工具

```bash
go run ./cmd/yhc --tools Read,Grep,Glob
go run ./cmd/yhc --tools ''
```

省略 `--tools` 会使用默认内置工具集。第一条命令仅保留三个内置工具，第二条把内置工具全部关闭。动态注册的 MCP 工具仍由[权限规则](permissions.md)和 [MCP 配置](extensions.md)管理。

## 其他环境变量

| 环境变量 | 作用 |
|---|---|
| `YHC_PROVIDER_PREFLIGHT` | 启用启动时的联网预检 |
| `YHC_SIMPLE` | 使用精简工具集并禁用持久记忆 |
| `YHC_REDUCED_MOTION`、`YHC_ACCESSIBILITY` | 减少 TUI 动效 |
| `YHC_DISABLE_MOUSE` | 关闭 TUI 鼠标跟踪 |
| `YHC_DISABLE_ACP_ASSISTANT_MESSAGE_IDS` | 省略 ACP 中可选的助手消息 ID，保留分块内容 |
| `YHC_DISABLE_ACP_COMMAND_UPDATES` | 停止通知 ACP 客户端更新命令列表，命令仍能执行 |
| `YHC_DISABLE_AUTO_MEMORY` | 禁用自动持久记忆 |
| `YHC_REMOTE_MEMORY_DIR` | 选择远程记忆的根目录 |
| `YHC_CONFIG_DIR` | 更改记忆、配置主目录和用户快捷键目录。共享设置文件仍在原处 |
| `YHC_MEMORY_PATH_OVERRIDE` | 为自动记忆指定一个通过校验的绝对路径 |
| `YHC_TEAM_MEMORY_DIR` | 为团队记忆指定一个通过校验的绝对路径 |
| `YHC_SESSION_CATALOG` | 更改会话根目录索引的位置 |
| `YHC_PERMISSION_REVIEW_AUDIT_DIR` | 更改独立权限评审的审计目录 |

上表中的 `YHC_*` 也接受对应的旧名称 `EINO_AGENT_*`。如果两者同时存在，优先读取 `YHC_*`。即使新变量为空或无效，也会按该设置自身的校验和默认规则处理。

CLI 和 TUI 的布尔开关接受 `1`、`true`、`yes`、`on`，不区分大小写。配置 `YHC_DISABLE_AUTO_MEMORY` 或通过 `YHC_SIMPLE` 禁用记忆时，只接受 `1`、`true`、`yes`。

## 实现依据

| Concern | Source |
|---|---|
| Production settings merge | [`config.go`](../../engine/config/config.go), [`root.go`](../../cmd/yhc/cmd/root.go) |
| Provider field precedence | [`resolver.go`](../../engine/provider/resolver.go) |
| Runtime model and effort controls | [`execution_controls.go`](../../engine/execution_controls.go) |
| Redacted configuration and doctor diagnostics | [`diagnostics.go`](../../engine/diagnostics.go), [`cmd_diagnostics.go`](../../engine/commands/cmd_diagnostics.go) |
| Provider-free diagnostic CLI | [`diagnostics_extensions.go`](../../cmd/yhc/cmd/diagnostics_extensions.go), [`inspection_administration.go`](../../engine/inspection_administration.go) |
| Provider environment map | [`provider_detect.go`](../../engine/model/provider_detect.go) |
| Architecture | [Platform](../architecture/platform/README.md) |
