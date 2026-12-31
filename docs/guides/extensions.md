# 添加常用指令、工具和插件

**Status:** current

**Last verified:** 2026-12-31

> **Ownership:** 选择扩展方式，验证安装结果，区分配置检查、运行时连接与独立服务。

| 目的 | 最小改动 | 怎么验证 |
|---|---|---|
| 把团队的审阅要求交给模型 | [项目 Skill](#添加项目-skill) | 新会话中打开 `/skills` |
| 增加一条有名字的提示命令 | [插件命令](#添加插件提示命令) | `yhc plugins validate`，再在会话中重载 |
| 让助手调用独立程序 | [MCP 客户端](#为会话连接-mcp-服务) | 先查配置，再在会话里用 `/mcp` |
| 一并分发命令、服务或其他能力 | [本地插件包](#安装提供-mcp-工具的本地包) | 在新宿主上核对注册、调用和卸载 |
| 让外部客户端调用 YHC 提供的工具 | [独立 MCP 服务](#把-yhc-作为独立-mcp-服务) | 用客户端检查工具列表与策略 |

先确认你要增加什么。Skill 提供可复用的提示内容。接入 MCP 服务还涉及启动或连接外部进程，请先检查脚本、配置和访问范围。开发宿主内的 Go 扩展时，另查[模块装配](../architecture/runtime/composition.md)。

## 添加项目 Skill

把下面的内容保存为 `<project>/.agents/skills/review-package/SKILL.md`。需要跨项目使用时，放在 `~/.agents/skills/`。项目 Skill 优先于用户 Skill。同一范围内，`.agents/skills` 优先于兼容目录 `.claude/skills`。独立的 `.md` 文件仍受支持。放在 Skill 包内的辅助文件可供它读取，不会单独注册命令。

```markdown
---
name: review-package
description: Review one Go package
argument-hint: <package>
args:
  - name: package
    description: Package path
    required: true
---
Review {{package}} for correctness, concurrency, and missing tests.
```

重新启动后输入 `/review-package`，按 Tab 补全。灰色的 `<package>` 提示需要填写包路径。试运行 `/review-package engine/commands`。如果短名与内置或插件命令冲突，用 `/skill:review-package engine/commands`。Ctrl+K 也能搜索 Skill，并将命令放进草稿。

- 用 `/skills` 搜索已加载的条目，查看来源、状态和格式错误。增改文件后重启，或在重新加载的引擎中恢复会话。目前没有通用的 Skill 热重载命令。
- `args` 按位置绑定，再替换 `{{name}}`。值包含空格时加引号。自由文本可用 `$ARGUMENTS` 占位，也可让 YHC 把参数追加到正文后。
- `user-invocable: false` 隐藏直接调用入口。`disable-model-invocation: true` 则只允许用户显式调用。详见[Skill 注册与调用](../architecture/capabilities/skills.md)。

## 添加插件提示命令

在 `~/.claude/plugins/` 或 `<project>/.claude/plugins/` 下创建 `quality/` 目录，把以下内容保存为其中的 `plugin.json`。

```json
{
  "name": "quality",
  "version": "1.0.0",
  "commands": [
    {
      "name": "review",
      "description": "Review current changes",
      "filePath": "commands/review.md"
    }
  ]
}
```

再创建 `quality/commands/review.md`，写入具体要求，例如“只报告会改变当前包行为的问题。每个问题给出一种复现方式。”在会话中执行 `/quality:review [arguments]` 时，文件正文会作为提示交给模型。`skill:` 前缀保留给 Skill。

更改清单或提示后，在原会话执行 `/reload-plugins`。系统会一起检查内置工作流、所有配置来源和命令，并报告版本、摘要、来源和信任状态。整批候选全部通过才会替换运行中的版本。任何来源无效、包损坏或与核心命令、名称、别名冲突时，旧版本及其提示内容保持有效。配置的插件命令始终带限定名。

只想核对来源和注册结果，可在终端运行以下命令，无需配置模型。

```bash
yhc plugins list
yhc plugins validate --output-format json
yhc plugins reload
```

`validate` 构建完整候选并检查冲突，不会替换正在使用的版本。`yhc plugins reload` 只更新当前管理进程，无法通知另一个运行中的对话。安装、卸载、启用和停用会更新本机配置，供后续启动使用。

新宿主会接入已安装包声明的命令、Skill、hooks 和 `mcpServers`。另有进程外的[会话存储包和 SQLite 示例](../architecture/state/sqlite.md)。独立 MCP 服务只按自己的清单提供 Task 和 Todo 工具，不会公开已安装包的工具。

### 插件验证失败时检查路径

配置的插件根目录可以是符号链接。打开后，以它实际指向的目录为准。插件子目录必须是能直接列出的真实目录，清单与命令文件解析后必须仍在各自的子目录内。系统在发布命令前先读取提示内容。

指向包内的相对链接可以使用，反斜杠按路径分隔符处理。绝对路径、断开的链接、越界、带盘符的路径、UNC 路径和含 NUL 的无效路径都会导致校验失败。若链接指向包外，将所需内容复制进包内或改用包内相对链接，先执行 `yhc plugins validate` 再重载。路径校验通过后仍需审查提示本身，因为模型将读到这些内容。

## 为会话连接 MCP 服务

用项目根目录的 `.mcp.json` 连接一个已安装且可信的 stdio 服务。下面的 `filesystem-server` 是占位程序名，替换成你本地实际的可执行文件，并按该服务的接口填写参数。这里没有自动下载依赖或授予写权限。

```json
{
  "mcpServers": {
    "filesystem": {
      "command": "filesystem-server",
      "args": ["."],
      "timeout": 60
    }
  }
}
```

下列来源按优先级从低到高合并，都使用顶层键 `mcpServers`。

1. `~/.claude/mcp_servers.json`
2. `<project>/.claude/mcp_servers.json`（旧版项目路径）
3. 从当前目录逐级向上找到的第一份 `.mcp.json`

命令、参数、环境变量值、工作目录和请求头中的 `$VAR` 与 `${VAR}` 都会展开。

启动时，各服务独立连接。单个服务失败不妨碍其他服务和助手启动。连接成功后，工具以 `mcp__SERVER__TOOL` 注册，仍需通过权限检查。收到 `tools/list_changed` 后，系统一次替换该服务的完整工具列表。断连或刷新无效时只撤下该服务的工具，重连后再注册。下一轮模型请求会看到更新后的列表。

在运行中的对话里查看连接和实际可用工具。

```text
/mcp
/mcp filesystem
```

在全屏终端里，`/mcp` 打开已连接服务列表。选中服务后按 Enter 查看工具，按 `r` 重连，按 `d` 断开。断开会从当前会话撤下该服务的工具，配置文件仍会保留。用 `/mcp filesystem` 可单独查看该服务的来源、健康状态、连接诊断和工具列表。

工具、资源、资源模板和提示词都可以分页返回。YHC 按服务端顺序取完各页，一次查询的所有页共用同一个超时。列出名称时不会调用工具、读取资源正文或执行提示词。

如果某个服务的工具全部消失，先按上面的示例查看该服务的连接诊断。若显示 `tool_refresh_failed`，检查服务端的 `tools/list` 是否重复返回游标，或整轮查询是否超时。YHC 会丢弃已收到的页面，撤下该服务的旧工具。此时全屏终端的已连接列表里已没有该服务，修正服务后请重启 YHC。

增删服务时，修改对应配置文件并重启 YHC。面板里的 `a` 只显示配置方法。`/mcp add`、`/mcp restart` 和 `/mcp remove` 均不可用。

只检查配置时，运行下面两条命令。它们不会启动会话或连接服务。

```bash
yhc mcp list
yhc mcp get filesystem --output-format json
```

结果中的 `configured` 或 `disabled` 来自配置，`unprobed` 表示尚未探测。输出会隐藏命令、URL、参数、环境变量值和请求头。要确认当前会话能否调用该工具，请回到对话中查看 `/mcp`。

## 安装提供 MCP 工具的本地包

在仓库根目录用 Node.js 生成目录查询示例。安装期间请保留生成的包目录。最后一条命令需要已配置的模型，可能计费。

```sh
node examples/plugins/catalog/prepare.mjs ./catalog-local
yhc plugins install ./catalog-local
yhc plugins validate --output-format json
yhc exec "look up the catalog item build-cache"
```

包的 `plugin.json` 中声明了 `mcpServers`。服务 `ref` 注册为 `catalog-ref`，工具名为 `mcp__catalog-ref__lookup`。新会话里用 `/mcp catalog-ref` 查看连接。`yhc plugins disable catalog` 和 `yhc plugins uninstall catalog` 会改变下次启动时加载的内容，已有对话在关闭前保留自己的连接。

想用本地模拟服务复现安装、查询和卸载，可运行 `go test ./scripts/e2e -run '^TestInstalledCatalog' -count=1`。下面是生成的清单片段，Node 路径以实际环境为准。

```json
{
  "name": "catalog",
  "mcpServers": [{
    "name": "ref",
    "command": "/absolute/path/to/node",
    "args": ["server.mjs"]
  }]
}
```

清单不能直接声明任意进程内工具。需要在同一进程执行时，使用链接进来的 Go 模块。`RuntimeModule.Tools` 回调提供一批 `tools.ToolImpl`，由模块名标识归属。如果两个模块声明相同的规范名或别名，注册会在写入任一批次之前失败。包内工具也不能替换内置工具或直接发布 `mcp__` 名称。

## 把 YHC 作为独立 MCP 服务

```bash
MCP_PERMISSION_MODE=strict go run ./cmd/yhc serve mcp
```

这个 stdio 服务使用内置工具注册表，不加载模型、构造 `QueryEngine`、连接外部 MCP、保存会话记录或执行斜杠命令。示例用 `strict` 启动只读服务。连接客户端前先确认[默认模式、可用工具与权限](permissions.md#独立的-mcp-工具服务)。

## 实现依据

| Concern | Source |
|---|---|
| MCP config/client | [`config.go`](../../engine/mcp/config.go), [`mcp_tool.go`](../../tools/mcp_tool.go) |
| Skills | [`skills.go`](../../engine/skills/skills.go), [`skill.go`](../../tools/skill.go) |
| Plugin command bootstrap | [`loader.go`](../../engine/plugins/loader.go), [`session_prompt_commands.go`](../../engine/session_prompt_commands.go) |
| Standalone MCP | [`server.go`](../../server/mcp/server.go) |
| Architecture | [Capabilities](../architecture/capabilities/README.md) |
