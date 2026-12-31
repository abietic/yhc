# 继续、分叉、导出或删除一次会话

**Status:** current

**Last verified:** 2026-12-31

> **Ownership:** 在正确的项目识别会话，选择是否发起模型请求，区分上下文、磁盘文件和历史记录。

先回到启动 YHC 的项目目录，执行 `yhc sessions list --limit 20`。以下示例中的 `SESSION_ID` 要替换成列表里显示的完整 ID。如果两个会话名称相似，用完整 ID 核对操作目标。列表可能包含首条提示，分享前先脱敏。

## 选择恢复入口

| 目标 | 命令 | 执行后的状态 |
|---|---|---|
| 只核对能否恢复 | `yhc sessions resume SESSION_ID` | 输出恢复结果并退出，不提交新的模型请求 |
| 自己接手对话 | `yhc resume SESSION_ID` | 打开交互终端。已批准且确认尚未开始的工具批次可能自动继续 |
| 交给脚本继续 | `yhc exec --resume SESSION_ID "解释上次失败"` | 提交新请求，可能计费 |
| 用逐行模式继续 | `yhc --plain --resume SESSION_ID` | 在当前终端等待下一条输入 |

```mermaid
flowchart TD
    accTitle: 继续、导出和分叉的选择
    accDescr: 从当前项目确定会话 ID。只查看可导出，要新路线先分叉，要接着问则恢复原会话。遇到旧格式先检查导入条件。
    Locate["列出会话"] --> Legacy{"提示 import required"}
    Legacy -->|"是"| Import["核对旧进程并检查导入"]
    Legacy -->|"否"| Use{"接下来要做什么"}
    Use -->|"留一份可读副本"| Export["导出 Markdown"]
    Use -->|"接着问"| Resume["在原会话继续"]
    Use -->|"保留原对话，另试方案"| Child["分叉，再使用子会话 ID"]
```

列表中同名的会话可以用 ID 区分。若同一 ID 出现在多个存储根，直接恢复会失败。不要用猜测的文件路径绕过这个检查。

## 工具执行到一半时进程退出了

先用 `yhc sessions resume SESSION_ID` 检查原会话。若获批批次的每项结果都已保存并能核对，YHC 会在原会话里保留这些结果，包括工具返回的错误。恢复本身不会重跑工具、Hook 或中断的模型请求。你可以接着问“根据上次结果，哪些操作成功了，哪些还需要检查？”新提问按正常请求处理。

审批后已看到回复，却收到 `persistence_error` 或 `could not confirm the final answer` 时，先退出旧客户端，重新打开原会话检查最后一条消息。保存可能已经成功，也可能只保存了工具结果。若已有完整回复，直接接着读。若只剩工具结果，可以要求 YHC 根据已有结果总结。不要仅因缺少终答就重新执行写入操作。

如果这轮在执行 Goal，再核对[目标状态和用量](../architecture/runtime/goals.md#先看保存状态)。没有可核对的续跑项时，活动目标会暂停。看到 `usage_limited` 时，说明用量还无法确认，调高预算也不能恢复自动续跑。

看到 `tool execution outcome is uncertain` 时，先核对**同一批里的所有操作**。有些工具可能已经写入文件或调用了外部服务，另一些可能还没开始。若有未结清的审批，YHC 会暂停原会话的恢复。旧版本保存的授权也可能缺少判断依据。

免审批操作也会停下当前回合。即使会话能重新打开，或回合显示已取消，重试前仍要确认已经发生的变化。

- **命令和文件**。对照文件内容、版本差异和命令日志。Bash 可能在写入后超时，或因 `set -e` 提前退出。部分输出和后台任务编号都不能证明命令已完成。
- **MCP 和桌面操作**。例如提交工单后连接中断，先到原服务查工单号或操作记录。浏览器或窗口操作后，重新读取当前页面或控件的值。重连后看到同名工具也无法确认上一次写入。[断线和工具回执的判定](../architecture/capabilities/mcp.md#工具调用后断线)

若提示 `saved permission decision does not match the active interrupt`，保存的决定无法对应当前请求。下面的核对和分叉步骤也适用。

1. 先[导出对话](#先导出留档再分叉试另一种实现)，对照工作区差异、外部服务记录和 Hook 日志。缺少返回结果不能证明操作没发生。
2. 核对后分叉会话或新建会话，明确说明哪些操作已经完成、还需要做什么。分叉保留已有对话，不继承旧批准和待办队列。
3. 无法确认的写入先保留现场。不要删掉原会话的队列或检查点来强制重试。

ACP 加载历史时也可能先提示 `unsettled tool calls`。这表示记录里缺少配对结果。可用 `yhc sessions resume SESSION_ID` 核对能否恢复，未批准的请求仍需决定。

## 首次回复中断或记录过大

第一次等模型回复时进程退出，重新打开会话后如果只看到已保存的问题，状态为 `interrupted`。恢复不会自动重发问题。核对执行记录后，再决定是否继续。

看到 `transcript record exceeds the 8 MiB reader limit` 时，限制针对[编码后的一条记录](../architecture/state/transcripts.md#写入与恢复规则)，包括转义和换行。新问题被拒绝时可以缩短输入。回复保存失败时，先退出原客户端，重开核对最后保存的内容。屏幕上显示过的文字可能没有写入。

如果重开时也报同样的错误，已有记录超过了读取上限。保留原会话，核对工作区及工具实际产生的改动后，再新建会话继续。不要删除超长行或截断文件，后面可能还有审批和执行结果。

## 另一个客户端也打开了会话

**升级或回退前，先让旧客户端完成当前回合并退出。** 旧版可能没有取得会话写锁就开始执行。若还在运行的进程只保存了问题，新版无法区分它和已经崩溃的进程。即使两个窗口都报告完成，也可能留下交错的回复。

出现 `another writer owns or changed the runtime input ledger`、`transcript revision changed` 或 `saved Goal changed` 时，先等另一个客户端结束当前回合，再关闭旧窗口，重新打开原会话。锁文件正常情况下会保留，不要手动删除。

核对最后一条消息、待审批的操作和 Goal 预算。若只看到自己刚发出的问题，恢复状态为 `interrupted`，YHC 不会自动重发。确认没有待处理操作后，再决定是否重新提问。

若 `/new` 提示 `activate committed new session`，新会话已经保存，当前窗口仍在原会话。用提示中的新 ID 执行 `yhc sessions resume SESSION_ID` 核对进度。

## 先导出留档，再分叉试另一种实现

```sh
yhc sessions list --search "release"
yhc sessions export SESSION_ID review.md
yhc sessions fork SESSION_ID alternative
yhc sessions list --limit 5
```

- **导出**生成的 `review.md` 供阅读和脱敏后分享，不能用它恢复执行。
- **分叉**创建一条子会话并记录来源。用新生成的子会话 ID 继续，原对话保持不变。要沿用规划阶段，仍需单独准备子会话的 Plan 文件。
- **工作目录仍然共享。** 分叉不会复制项目源码。父、子会话写入同一个文件时会互相影响。

交互环境中，`/resume` 打开选择器，`/fork alternative` 提交成功后切换到子会话。ACP 客户端应使用协议提供的会话操作。子会话恢复失败时，客户端不能继续使用一个假定已存在的新句柄。

## 清空上下文、恢复文件和删除记录

**恢复会话、清空上下文和删除记录都不会回滚工作区文件。** 要撤销某次写入，先查看[文件恢复条件](files.md#预览并恢复文件)。[`/rewind` 和 `/undo`](../architecture/capabilities/commands.md#已移除命令的兼容处理) 已移除。

| 操作 | 改变的对象 | 仍保留什么 |
|---|---|---|
| `/new` | 创建新会话 | 原会话及工作区文件 |
| `/clear` | 在原会话追加上下文重置边界 | 重置前的记录 |
| `/compact` | 用摘要等内容缩短活跃上下文 | 先前的原始记录 |
| `/changes` 中预览并确认恢复 | 本会话完整捕获且符合恢复条件的 Write/Edit 变更 | 对话和输入草稿 |
| `yhc sessions delete SESSION_ID` | 指定会话及其[关联数据](../architecture/state/sessions.md#删除时哪些内容可能留下)，包括该会话捕获的文件历史 | 其他会话、独立的输入历史、导出文件等 |

删除前先停止仍在使用该会话的进程，核对 ID，按需要导出。**删除命令直接执行，不弹出确认框。** 可先查看 `yhc sessions delete --help`。确认要删除后，才运行下面的命令。

```sh
yhc sessions delete SESSION_ID --output-format json
```

成功时检查 `result.cleanup_completed`，再重新列出会话。如果主记录已移除、附属数据清理失败，先检查错误及目录权限，保留原 ID 处理剩余清理。不要为修复一条记录删除整个 `.yhc` 目录。

## 默认存在哪里

| 位置 | 用途 |
|---|---|
| `<project>/.yhc/transcripts/<session-id>.jsonl` | 默认后端的消息与执行记录，可能附带媒体、运行中输入和恢复数据 |
| `~/.yhc/session-roots.json` | 定位会话根的目录索引，`YHC_SESSION_CATALOG` 只改变索引位置 |
| `~/.claude/history.jsonl`、`<project>/.yhc/history` | TUI 的输入历史，可能含粘贴内容 |
| `~/.eino-agent/session-roots.json` | 默认目录发现时读取的旧版索引。显式指定索引后不再合并 |

安装了[其他会话后端](../architecture/state/sqlite.md)时，数据可能由数据库持有。应使用同一后端的会话命令管理。不要把隐藏目录、完整对话、导出文件或媒体提交到仓库。

## 旧版会话提示需要导入

先检查来源。停止旧进程、确认它不再写入后，才执行带 `--confirm-legacy-stopped` 的复制操作。

```sh
yhc migrate-state inspect --owner session --session SESSION_ID
```

- 只导入，使用 `yhc migrate-state apply --owner session --session SESSION_ID --confirm-legacy-stopped`。
- 导入后进入终端，使用 `yhc resume SESSION_ID --confirm-legacy-stopped`。

导入检查旧记录、WorkBoard 等文件与项目归属，复制到 `.yhc`，保留旧来源。仅能查看或导出的历史仍可能缺少受支持的执行内核标记。导入不能使已经退役的内核重新可用。

## 能读到消息，为什么无法回放

普通读取可以跳过损坏的旧格式记录。严格回放要求整份历史完整，工具调用也要能与结果配对。遇到回放失败时先保留原记录，核对错误中的行号、媒体和工具结果。重新导出能看到的文字，无法修补缺失的原件。参见[同一份文件的两种读取结果](../architecture/state/sessions.md#示例)。

## 实现与排障依据

| Concern | Source |
|---|---|
| Transcript recorder | [`persist.go`](../../engine/transcript/persist.go) |
| New-session commit | [`session_lifecycle.go`](../../engine/session_lifecycle.go) |
| Resume and context restore | [`session_restore.go`](../../engine/session_restore.go), [`resume.go`](../../engine/session/resume.go) |
| Session command service | [`session_service.go`](../../engine/session_service.go), [`cmd_sessions.go`](../../engine/commands/cmd_sessions.go) |
| Provider-free sessions CLI | [`sessions.go`](../../cmd/yhc/cmd/sessions.go), [`session_administration.go`](../../engine/session_administration.go) |
| Durable fork commit | [`branch.go`](../../engine/session/branch.go), [`persist.go`](../../engine/transcript/persist.go) |
| Session-root catalog | [`catalog.go`](../../engine/session/catalog.go) |
| TUI prompt history | [`history.go`](../../internal/tui/history.go), [`history.go`](../../engine/history/history.go) |
| Architecture | [State](../architecture/state/README.md) |
