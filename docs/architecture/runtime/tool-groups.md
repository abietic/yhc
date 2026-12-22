# 内置工具分组装配

**Status:** current
**Last verified:** 2026-12-02

> **Ownership:** 内置工具目录与运行时配置共同决定哪些工具在各入口注册。

找不到一个内置工具时，按顺序检查所属分组是否启用、注册表中是否有这项工具，以及当前模型能否看到它。实际调用还要经过[授权判断](../capabilities/permissions.md)。

每个受信 Go 宿主都编译同一份工具目录。`plugin_profile.modules` 选择目录中的内置能力组，第三方工具仍由其自己的模块注册。

```json
{
  "plugin_profile": {
    "version": 1,
    "modules": {
      "yhc.tools.web": false,
      "yhc.tools.mcp": false
    }
  }
}
```

省略所有 `yhc.tools.*` 选择时，目录保持当前完整顺序。`yhc.tools: false` 是总开关，会同时关闭各组。组开关不改变权限裁决或 `hideTools`，它们只决定内置行是否注册。

可通过 `yhc plugins disable yhc.tools.web` 或 `enable` 修改没有同名历史包的组。旧配置若已安装同名包，CLI 保持包优先。此时在 `plugin_profile.modules` 中显式写入 `"yhc.tools.web": false` 才是该内置组的配置入口。

```mermaid
flowchart TD
  accTitle: 工具目录的装配与共享
  accDescr: 主会话和子代理共享注册表，独立 MCP 服务从自己的注册表中选取允许导出的工具。
  S[plugin_profile.modules] --> P[RuntimeProfile]
  P --> C[受信内置目录]
  C --> R[主会话和子代理 Registry]
  C --> M[独立 MCP Registry]
  X[第三方模块工具] --> R
  X --> M
  M --> L[固定 MCP 导出范围]
```

| 组 | 代表工具 |
| --- | --- |
| `workspace` | Read, Edit, Write, Grep, Glob, LSP, Skill |
| `shell` | Bash, BashOutput, KillShell |
| `web` | WebFetch, WebSearch |
| `agents` | Agent, Task, TaskOutput, TaskStop, TeamCreate |
| `tasks` | TaskCreate, TaskGet, TaskUpdate, TaskList, TodoWrite |
| `interaction` | AskUserQuestion |
| `plan` | EnterPlanMode, ExitPlanMode |
| `runtime` | Monitor, Sleep, ToolSearch |
| `scheduling` | ScheduleCron, ScheduleWakeup |
| `mcp` | mcp_tool, ListMcpResourcesTool, ReadMcpResourceTool, McpAuth |
| `session` | Brief, Config, get_goal, update_goal |

| 配置动作 | 新会话中的效果 |
|---|---|
| 关闭 `yhc.tools.shell` | 内置 Bash 从注册表移除，主会话、子代理、ToolSearch 都无法使用它。 |
| 通过 `hideTools` 隐藏 Bash | 执行器已注册，模型的工具列表与 ToolSearch 省略 Bash。 |
| 通过 `denyTools` 拒绝 Bash | Bash 可以出现在列表中，实际调用经权限裁决拒绝。 |

[目录定义](../../../tools/registry.go) · [模块装配](../../../engine/plugins/runtime_profile_selection.go) · [会话与恢复测试](../../../engine/builtin_tool_groups_test.go)
