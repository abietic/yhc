# 配置合并与首次启动

**Status:** current
**Last verified:** 2026-12-23

> **Ownership:** 区分设置文件、首次启动检测，以及由入口另行解析的运行参数。

`yhc config show` 里的值与设置文件不一致时，先查[来源和优先级](../../guides/models.md)。[模型路由](model-providers.md)还会处理启动参数、环境变量、凭据和别名。

## 配置优先级

[`LoadEffectiveConfig`](../../../engine/config/config.go) 使用 `LoadConfigSources` 保留来源，先读用户的 `~/.claude/settings.json`，再读项目的 `.claude/settings.json`。缺文件可以继续，错误的 JSON 会报错。项目禁止设置的模型组合字段先被移除并生成诊断。`settings.local.json` 有独立读取函数，不在这个合并路径中。

| 类型 | 覆盖规则 |
|---|---|
| 普通标量 | 通常取非零覆盖值。有存在标记的字段例外，如显式 `max_turns: 0` 仍表示不限回合 |
| 模型别名或 MCP 映射 | 按键合并。项目值覆盖同名项 |
| 工具与权限列表 | 非 `nil` 时覆盖整份列表 |
| `goal` | 逐字段合并，`goal.enabled: false` 可关闭目标功能 |

默认模型为 `default`，标准权限，自动压缩，浅色主题 `daybreak`。已保存的主题优先。`SaveUserConfig` 新建目录和文件时分别请求 `0700` 和 `0600`，不会自动修复已有权限。[`SettingsWatcher`](../../../engine/config/settings.go) 在引擎运行时重载权限相关设置。

## 首次启动

[`tui.New`](../../../internal/tui/app.go) 读取 [`CheckOnboardingNeeded`](../../../engine/onboarding/onboarding.go) 的 `IsFirstRun` 显示引导。检测器分别检查用户目录、设置文件和 Anthropic 凭据。已配好其他模型仍可能缺少最后一项。是否能发请求以所选提供方的检查为准。

`GetOnboardingSteps` 只提供步骤描述。以下操作需要宿主显式调用，发布版 TUI 不自动运行设置向导。

| 接口 | 影响 |
|---|---|
| `SetupConfigDirectory`、`SetupAPIKey` | 创建用户目录，接受 `sk-ant-` 格式，写入 `credentials.json`。新文件请求 `0600`，已有文件权限不会自动修正 |
| `SetupDefaultModel`、`SetupPermissionMode` | 持久化模型和权限模式。模式值为 `default`、`permissive` 或 `strict`，保存失败须报给调用方 |
| `CreateClaudeMdTemplate` | 新建项目 `CLAUDE.md`，不覆盖已有文件 |

## 保存设置与启用能力的区别

[`buildEngineConfig`](../../../cmd/yhc/cmd/root_runtime.go) 决定 CLI 创建引擎时接入哪些能力。例如支持 Goal 的生产根会话默认启用，未配置额度时没有目标级 token 上限，直接构造的 `QueryEngine` 未传 `GoalCapability` 时仍禁用。普通单次请求、子会话和独立 MCP 不能自动接续目标，ACP 还须协商扩展。详见[入口差异](entrypoints-and-transports.md)。
