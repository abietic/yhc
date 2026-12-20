# 配置模型，查明哪个设置生效

**Status:** current

**Last verified:** 2026-12-20

> **Ownership:** 选择模型与端点，检查凭据来源，修改用户或项目默认值。

## 先做一次无网络检查

选择已获授权的模型服务。将密钥通过运行环境注入，避免写入仓库、命令参数或 shell 历史。下面的示例只为一条命令选择提供方。

```sh
PROV=openai yhc config show --output-format json
yhc doctor
```

检查 `result.provider`、`result.model`、`result.endpoint` 和 `result.credential_configured` 的 `value` 及 `source`。后一个命令沿用原 shell 的环境。如果希望后续命令都用同一提供方，先执行 `export PROV=openai`。诊断会隐藏凭据值和端点路径，无法证明接口一定可访问。

## 各提供方的环境变量

下表列出 YHC [内置配置](../../engine/model/provider_detect.go)的短名和默认值。账号实际可用的模型以所用服务为准。多个密钥变量按表中从左到右的顺序选用。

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
| API key | `--api-key`, `PROV_API_KEY`, selected provider's key variables, `~/.claude/credentials.json` store |
| Base URL | `--base-url`, `PROV_BASE_URL`, `api_base_url`, selected provider's base-URL variable, provider default |
| Fallback model | `--fallback-model`, `PROV_FALLBACK_MODEL`, `fallback_model` |
| Max turns | explicitly supplied `--max-turns`, `CLAUDE_MAX_TURNS`, `max_turns` |
| Permission mode | `-y`/`--yolo`, `--permission-mode`, `permission_mode`, `default` |

设置 `PROV` 后，通用密钥和端点只用于选定的提供方。`/login` 不负责写入凭据。`--provider-preflight` 会访问服务端，先确认端点来源。

## Edit persistent defaults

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

### Model Config tool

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

| Flag | Scope |
|---|---|
| `--provider`, `--model`, `--api-key`, `--base-url`, `--fallback-model`, `--provider-preflight` | Root interactive/`-p`, `exec`, `resume`, and `serve acp` model setup |
| `--permission-mode`, `-y`/`--yolo`, `--max-turns`, `--tools` | Root interactive/`-p`, `exec`, `resume`, and `serve acp` runtime policy |
| `--mouse` | Root TUI and `resume`; use `--mouse=false` to disable |
| `-p`/`--print`, `--plain`, `--resume`, `--output-format` | Root interaction/compatibility selection |
| `--resume`, `--output-format` | `exec` session selection and text/JSON/JSONL output |
| `--max-provider-calls`, `--max-total-tokens` | [单次调用预算](invocation-limits.md) |
| `--output-format` | Scoped independently to `sessions`, `config`, `doctor`, `mcp`, and `plugins` administration trees |

No runtime flag is persistent. Put it after the command that consumes it, such
as `yhc exec --model gpt-4o "prompt"` or
`yhc serve acp --model gpt-4o`. `serve mcp`, `version`, and
`completion` intentionally reject provider, permission, and tool flags instead
of accepting no-op configuration.

## 控制可见的内置工具

```bash
go run ./cmd/yhc --tools Read,Grep,Glob
go run ./cmd/yhc --tools ''
```

Omitting `--tools` exposes the default built-in pool. Supplying an empty value
disables built-ins. This selector does not remove dynamically registered MCP
tools; control those with permission rules or MCP configuration.

## 其他环境变量

| Variable | Current effect |
|---|---|
| `YHC_PROVIDER_PREFLIGHT` | Enable startup preflight when truthy |
| `YHC_SIMPLE` | Use the simple tool pool and disable persistent memory |
| `YHC_REDUCED_MOTION`, `YHC_ACCESSIBILITY` | Reduce TUI motion when truthy |
| `YHC_DISABLE_MOUSE` | Disable TUI mouse tracking when truthy |
| `YHC_DISABLE_ACP_ASSISTANT_MESSAGE_IDS` | Omit optional ACP assistant message IDs without changing chunk content |
| `YHC_DISABLE_ACP_COMMAND_UPDATES` | Disable ACP command-list notifications without changing dispatch |
| `YHC_DISABLE_AUTO_MEMORY` | Disable automatic persistent memory |
| `YHC_REMOTE_MEMORY_DIR` | Select the remote-memory base directory |
| `YHC_CONFIG_DIR` | Override memory/config-home and user keybinding roots; does not redirect shared settings |
| `YHC_MEMORY_PATH_OVERRIDE` | Select one validated absolute automatic-memory path |
| `YHC_TEAM_MEMORY_DIR` | Select one validated absolute team-memory path |
| `YHC_SESSION_CATALOG` | Override the session-root catalog path |
| `YHC_PERMISSION_REVIEW_AUDIT_DIR` | Override the permission-review audit directory |

Each canonical `YHC_*` name also accepts its exact `EINO_AGENT_*` legacy alias.
When both are present, the canonical name wins even when its value is empty or
invalid; the setting owner then applies its normal validation or default.

CLI and TUI boolean helpers accept `1`, `true`, `yes`, and `on`,
case-insensitively. The memory-directory owner preserves its narrower grammar:
`YHC_DISABLE_AUTO_MEMORY` and the memory effect of `YHC_SIMPLE` accept only
`1`, `true`, and `yes`.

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
