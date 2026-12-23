# 工具授权与进程隔离

**Status:** current

**Last verified:** 2026-12-23

> **Ownership:** 判断一次操作由谁批准、能作用于哪里，以及无人值守时会怎样结束。

[选择模式](#选择模式) · [Bash 执行范围](#核对-bash-能影响的范围) · [验证规则](#用一条明确的规则验证结果) · [授权时效](#一次授权能用多久) · [无人值守](#无人值守任务遇到拒绝)

## 先用一个例子区分三种限制

假设任务是“定位测试失败，只读源码”。先选可信目录，再核对项目启用的 MCP 服务和 Hook。即使筛选了内置工具，也要单独检查这两类扩展。

```sh
yhc exec --tools Read,Grep,Glob --permission-mode plan \
  '定位测试用例与被测函数，给出文件位置。不要修改文件。'
```

- `--tools` 限定模型能看到哪些内置工具。外部 MCP 工具独立管理。
- 规则和模式决定一次具体调用是否允许。`plan` 可用于只读探索，规划文件有单独的写入例外。
- `--sandbox` 限制模型发起的 Bash 进程。shell hooks 和配置的 stdio MCP 直接在宿主环境中运行，不受这个 Bash 沙箱限制。

```mermaid
flowchart TD
    accTitle: 一次需要询问的调用怎样结束
    accDescr: 当策略要求人工确认时，交互端等待选择，无人值守端拒绝。即使获得授权，Bash 仍须满足所选执行配置。
    Ask["策略要求人工确认"] --> UI{"有交互入口吗"}
    UI -->|"否"| Stop["拒绝执行"]
    UI -->|"有"| Choice{"本次授权"}
    Choice -->|"拒绝"| Stop
    Choice -->|"允许"| Guard["核对最终参数和执行条件"]
    Guard -->|"满足"| Run["执行并记录结果"]
    Guard -->|"不满足"| Stop
```

这是需要人工确认的分支。明确拒绝的操作不会弹窗等待用户覆盖规则。即使已获授权，如果参数被改写成需要重新确认的关键命令，或宿主无法启用指定的 Bash 沙箱，这次请求仍会失败。

## 选择模式

启动时用 `--permission-mode` 或配置项 `permission_mode` 选模式。对话中输入 `/permissions mode` 查看当前模式，输入 `/permissions mode auto` 切到自动分类，或用 `/plan` 进入规划模式。补全只列出可以直接切换的模式。[绕过模式需要单独确认](#在会话中切换到绕过模式)。

| 模式 | 未命中明确规则时怎样处理 |
|---|---|
| `default` | 自动放行符合条件的操作，包括满足下文隔离条件的普通 Bash 命令。其余操作询问用户 |
| `plan` | 按清单开放探索和澄清工具，允许更新待办、编辑指定计划文件并申请退出。普通项目写入仍被拒绝 |
| `acceptEdits` | 放行限定范围内的 Write 和 Edit。Bash 仍需按策略确认，无法确认时拒绝 |
| `bypassPermissions` | 通常直接放行。明确的拒绝规则和少数高风险 Bash 命令的单次确认仍生效 |
| `dontAsk` | 拒绝未获授权的操作，遇到需要询问的情形也直接拒绝 |
| `auto` | 先检查精确授权和内置规则。部分操作必须由人确认，其余信息完整的内置工具调用可交给对话模型分类 |

`-y` 和 `--yolo` 选择 `bypassPermissions`。仅在已隔离、可信的工作区使用。`auto` 复用对话模型来分类，独立评审模型仅用于[观察和复核](#观察独立评审模型的判断)。

一小类按字面识别的关键 `rm` 或 `rmdir` 请求需要新的单次确认 `AllowOnce`，包括在 `bypassPermissions` 模式下。`dontAsk` 会拒绝。这个识别器覆盖有限，不能据此判定其他 shell 文本都安全。

## 核对 Bash 能影响的范围

先确认平台是否支持 `workspace-write`。下表适用于模型调用的 Bash，覆盖 amd64 和 arm64。

| 系统 | 默认隔离机制 | `default` 和 `auto` 能否据此放行普通 Bash 命令 |
|---|---|---|
| macOS | Seatbelt，使用 `/usr/bin/sandbox-exec` | 仅当本次调用的隔离条件全部满足时可以 |
| Linux | 固定使用 `/usr/bin/bwrap`，启动前实测能力 | 不能仅凭隔离结果自动放行，仍需授权 |

两者都绑定当前工作区，只开放声明的文件系统根目录，禁止联网和未经许可的 Unix 套接字。shell hooks 和配置的 stdio MCP 仍在宿主环境中执行，程序会单独报告它们的状态。

Linux 只保护创建策略时已存在的控制文件和目录。如果工作区内受保护的路径经过符号链接，系统会拒绝执行。但当时不存在的路径仍可能在之后被创建，因此 Linux 的隔离结果不足以触发自动放行。

只为本次启动指定隔离方式，可运行

```bash
yhc --sandbox workspace-write
```

要长期使用，可在用户设置中写入以下配置。请把示例路径换成实际需要的只读目录。

```json
{
  "sandbox": {
    "guest_profile": "workspace-write",
    "extra_read_roots": ["/absolute/existing/non-symlink/toolchain"]
  }
}
```

命令行优先于用户设置。项目和项目本地配置里的 `sandbox` 字段会被忽略并触发提示。项目不能自行切回宿主环境或追加目录。额外目录必须已存在，使用规范的绝对路径，不得包含符号链接，也不能覆盖范围过大的系统或用户目录。

平台不支持、缺少上表中的程序、能力探测失败或工作区身份变化时，YHC 仍可运行，但会在创建 Bash 进程前拒绝请求。它不会自动改用宿主环境重试。显式选择 `danger-full-access` 才会切回宿主环境，并显示警告。

**启动前仍需检查环境变量。** 隔离进程原样继承 `os.Environ()`，也没有内存、文件描述符或进程数的硬上限。因此总状态显示 `degraded`。判断某次调用能否执行时，系统逐项检查实际满足的隔离条件。

### 在会话中切换到绕过模式

需要明确确认时使用完整命令

```text
/permissions bypass confirm
```

[`/mode`、顶层 `/bypass` 和 `/yolo`](../architecture/capabilities/commands.md#已移除命令的兼容处理) 已移除。启动参数 `--yolo` 仍可用。ACP 的模式选择没有对应的确认步骤，因此不能请求绕过。TUI 的确认框和这条命令都由引擎处理。

在 TUI 按 Shift+Tab 依次切换 Default → Plan → 确认绕过 → Bypass → Default。取消确认会留在 Plan。若当前回合仍在运行或计划正在等待审批，即使确认也无法切换。

## 用一条明确的规则验证结果

本地、项目和用户规则会合并。系统先读取本地规则，`/permissions rules add` 默认也写到本地。多条规则命中同一个动作时，优先级是 `deny` > `ask` > `allow`。例如下面的 `Read` 允许一般读取，但 `Read(/etc/*)` 仍会拒绝读取相应路径。

在 `auto` 下，任何来源都能要求确认或拒绝。只有本地或用户设置中精确匹配、不带通配符的允许规则，才能直接授权无人值守操作。项目提交的允许规则或宽泛的匹配规则仍需经过后续判断。

```json
{
  "permissions": {
    "allow": [
      "Read",
      "Grep",
      "Glob",
      "Bash(go test ./...)"
    ],
    "ask": [
      "Edit"
    ],
    "deny": [
      "Bash(rm -rf *)",
      "Read(/etc/*)"
    ]
  }
}
```

用 `Tool` 匹配工具，用 `Tool(pattern)` 限定参数，`*` 表示通配符。Bash 匹配 `command`，文件工具匹配路径。`mcp__github` 会覆盖动态注册的所有 `mcp__github__TOOL`。旧版 `permission_rules` 数组仍接受 `Tool(pattern):action` 字符串，新配置建议使用上面的结构化格式，便于逐条审查。

也可以在会话中列出、添加和移除规则。下例的拒绝规则会写入项目设置，执行前先确认共享范围。

```text
/permissions
/permissions rules list
/permissions rules add allow "Bash(go test ./...)" --local
/permissions rules add deny "Bash(rm -rf *)" --project
/permissions rules remove allow "Bash(go test ./...)" --local
```

## 哪些请求可能直接放行

普通请求先看明确的 `deny` 和 `ask`。两者可以覆盖内置待办和目标更新的默认许可。当前计划文件的写入是例外，精确匹配后仍受拒绝规则约束，但可以跳过普通询问。完整顺序见[调用授权](../architecture/capabilities/permissions.md#判断顺序)。

- 匹配允许规则。`auto` 只接受上文所述的精确授权。
- 本次调用与当前根会话中批准的命令、路径或输入完全一致，或属于已批准的 Read、Grep、Glob 目录范围。
- Read、Grep、Glob 的目标位于当前或已添加的工作目录中，或操作符合已启用的持久记忆路径规则。
- 已开放的 `TodoWrite` 或 `update_goal` 使用内置默认许可。`acceptEdits` 与 `auto` 下的编辑也可以按目录范围放行。
- `default` 或 `auto` 下，普通内置 Bash 调用符合 macOS 的所有隔离条件。这条路径不适用于 `acceptEdits`，也不能仅凭命令名触发。

没有精确授权时，`auto` 对隔离条件不完整的 shell 操作、Agent 和子任务、网络、MCP、应用、动态工具及直接交互要求人工确认。`default` 不调用自动分类器。拒绝规则可以额外限制命令，但无法解析所有 shell 语义，也无法隔离外部进程。

## 一次授权能用多久

| 选项 | 生效范围 |
|---|---|
| `once` | 仅用于这次调用 |
| `session` | 当前根会话内，限最终批准的动作或读取范围 |
| `always` | 写入 `.claude/settings.local.json`，以后仍可能匹配 |
| `deny` | 拒绝这次请求 |

逐行模式提供以上四个选项。TUI 普通对话框可选择单次或会话内授权。保存会话授权或长期规则时，以参数重写后的最终动作为准。

需要单次确认的关键 Bash 请求只有 `AllowOnce` 和拒绝两个选项。引擎会拒绝异常的持久授权响应。如果适配器把普通请求改写成关键命令，引擎会拒绝执行，也不保存授权。请核对改写后的命令，重新提交并单独确认。

`always` 保存精确命令、解析后的完整路径或规范化的 JSON 输入，并转义规则元字符。若无法无损还原动作，保存会失败，授权范围不会扩大。同一进程内的并发保存会依次读取、合并和写回。多个进程同时编辑同一设置文件时，需要自行协调。

引擎兼容读取 `<project>/.yhc/approvals.json`。交互式 `always` 写入本地设置文件。

## 无人值守任务遇到拒绝

`exec` 没有交互式确认回调。命令需要询问时，先在交互环境核对实际工具名、重写后的参数和匹配规则。单纯把 Bash 加进 `--tools` 不能批准它。需要长期放行时，只为已经审查的具体动作设置规则，并用一个应被拒绝的相邻动作验证范围。

## 观察独立评审模型的判断

独立评审默认关闭。下面的配置会向指定服务发送评审请求，可能计费。评审结果只供比较，实际的授权、提示和执行仍沿用原流程。

```bash
go run ./cmd/yhc \
  --permission-mode auto \
  --permission-review-shadow \
  --permission-review-provider openai \
  --permission-review-model gpt-4o-mini \
  --permission-review-timeout 8s \
  --permission-review-audit
```

启用时必须明确提供服务和模型。使用该服务专用的凭据环境变量，或通过 `--permission-review-api-key` 指定。仅在确定要使用兼容端点时添加 `--permission-review-base-url`。主模型通用的 `PROV_*` 配置不会自动选定评审服务或提供凭据。

启动时会显示服务、模型、数据边界版本和超时时间。启用审计后还有一条不含路径的提示。TUI、逐行模式、无人值守命令和 ACP 会显示 `checking`、`completed` 或 `unavailable`。

- 只有主 Agent 发起且信息完整、符合条件的内置工具调用会参与评审。Bash、Agent 和子任务、网络、MCP、应用、动态工具、ProjectGraph 探测和独立 MCP 服务都不参与。
- 评审模型不能允许或拒绝动作、隐藏提示、创建授权或规则，也不能改变拒绝计数。现有策略、主模型分类器、人工确认和工具分派仍按原顺序生效。
- 审计记录不保存评审请求、随机数、动作摘要、原始输入、绝对路径、判断理由、凭据、对话记录、会话或 Agent 身份和策略原文。

### 检查或删除审计记录

同时启用 `--permission-review-shadow` 和 `--permission-review-audit` 才能采集数据。只传 `--permission-review-audit-dir DIR` 会报错。默认目录是 `~/.yhc/permission-review-audit/v1`，可通过该参数或 `YHC_PERMISSION_REVIEW_AUDIT_DIR` 改写。

目录权限为 `0700`，JSONL 分段和锁文件为 `0600`。每次操作都固定已验证的目录和普通文件句柄，防止并发替换路径或符号链接将读写重定向到目录之外。系统文件锁串行处理独占创建的标记文件和超过 30 秒的过期恢复。

最多保留一个 1 MiB 的活动分段和七个旧分段。保留窗口取决于大小，不能据此推算天数。再次追加前会截掉活动分段末尾不完整的记录，并写入恢复事件。完整但格式错误的记录（包括 `null`）会跳过并计数。

以下命令只统计本地数据，不启动模型服务。

```bash
go run ./cmd/yhc permission-review-audit report
go run ./cmd/yhc permission-review-audit report --output-format json
```

管理命令可用 `--dir DIR` 指定目录，报告不显示该路径。先看结果是 `no_data`（无数据）、`retained_window`（保留窗口）还是 `partial`（部分可用）。没有可用的人工或语料对照时，结果为 `unavailable`，不能据此断言分歧为零。

报告列出符合条件的动作、评审尝试次数、完成、不可用和升级处理的次数，以及按最近秩法计算的 p50、p95 延迟。原分类器、人工决策和版本化语料各自统计样本量。每个误放行样本只列出新生成的不透明事件 ID、对照来源、规范工具名和动作类别。

人工样本必须是适配器对同一个未变更动作直接返回的结构化决定。合并授权、超时、取消、无效输出、拒绝执行的改写和输入变更都不计入。语料对照需要离线评测或测试数据提供明确的 `versioned_corpus` 记录，线上运行不会生成这类标准答案。

下列命令会删除八个指定名称下的审计分段，保留目录及其中的其他文件。

```bash
go run ./cmd/yhc permission-review-audit delete --confirm
```

审计写入失败或发生 panic 时，原有分类、确认、授权、拒绝计数和工具执行结果都保持不变。

## 独立的 MCP 工具服务

[启动独立 MCP 服务](extensions.md#把-yhc-作为独立-mcp-服务)时，`MCP_PERMISSION_MODE` 的默认值是 `open`。小写的 `strict` 仅允许只读操作。其余非空值会使启动失败。

服务只注册 TaskCreate、TaskGet、TaskList、TaskUpdate、TaskStop、TaskOutput、组合工具 Task 和 TodoWrite。每次 `Serve` 都新建临时 Task 和 Todo 状态，不能控制会话、持久 WorkBoard、Agent、Goal、Team 或计划。`strict` 会拦截修改状态的 Task 操作和 TodoWrite，即使 QueryEngine 默认允许 TodoWrite。

## 实现依据

| Concern | Source |
|---|---|
| Modes and rule matching | [`mode.go`](../../engine/permission/mode.go), [`rules.go`](../../engine/permission/rules.go) |
| Rule loading/persistence | [`loader.go`](../../engine/permission/loader.go), [`persist.go`](../../engine/permission/persist.go) |
| Runtime ordering and exact action binding | [`engine.go`](../../engine/engine.go), [`permission_action.go`](../../engine/permission_action.go), [`permission_scope.go`](../../engine/permission_scope.go) |
| Guest sandbox selection and process bindings | [`sandbox.go`](../../engine/config/sandbox.go), [`execution_policy.go`](../../engine/execution_policy.go), [`binding.go`](../../engine/containment/binding.go) |
| Darwin Seatbelt adapter | [`seatbelt.go`](../../engine/containment/seatbelt.go), [`bash_shell.go`](../../tools/bash_shell.go) |
| Permission reviewer shadow and correlation | [`permission_review.go`](../../engine/permission_review.go), [`permission_interaction.go`](../../engine/permission_interaction.go), [`reviewer.go`](../../engine/permission/reviewer.go), [`provider/reviewer.go`](../../engine/provider/reviewer.go) |
| Redacted journal and aggregate report | [`review_audit.go`](../../engine/permission/review_audit.go), [`review_audit_report.go`](../../engine/permission/review_audit_report.go), [`permission_review_audit.go`](../../cmd/yhc/cmd/permission_review_audit.go) |
| Registry capabilities and dispatch lease | [`registry.go`](../../tools/registry.go) |
| Runtime mode controls | [`execution_controls.go`](../../engine/execution_controls.go), [`cmd_permissions.go`](../../engine/commands/cmd_permissions.go) |
| Headless/MCP policies | [`headless.go`](../../cmd/yhc/cmd/headless.go), [`server.go`](../../server/mcp/server.go) |
| Architecture | [Capabilities](../architecture/capabilities/README.md) |
