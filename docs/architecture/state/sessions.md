# 会话发现、导出与恢复

**Status:** current
**Last verified:** 2026-12-30

> **Ownership:** 说明只读历史、可继续的会话、分支和清理操作各自需要的证据。

会话能出现在列表里，说明找到了记录。要继续提问，还要核对来源、执行内核和关联状态。要回滚一次文件写入，直接看[工作区文件恢复](#工作区文件恢复)。命令示例见[继续、分叉、导出与删除](../../guides/sessions.md)。

[准入与激活](#关键符号与调用顺序) · [存储分工](#存储分工) · [目标元数据](#根会话的目标与子会话绑定) · [各入口限制](#各入口的限制) · [读取示例](#示例)


## 先按结果选入口

| 目标 | 实现 | 结果边界 |
|---|---|---|
| 列出、检查或导出 | `SessionService` | 可读操作不激活模型运行时 |
| 恢复并继续会话 | `AdmitSessionResume` + `ResumeSession` | 只接受验证通过的规范来源 |
| 仅重建历史展示 | `ReplaySnapshot` | 不调用模型或工具，不追加历史 |
| 删除会话 | `DeleteSession` | 先删除对话记录，再清理经核验的关联文件 |

例如，旧会话的消息仍可导出，但保存的执行内核版本可能已不受支持。这时能读出消息，仍不能继续执行。

## 从列表定位到唯一来源

[`SessionService`](../../../engine/session_service.go) 使用 [`core.persistence` 选择的后端](../runtime/composition.md)。默认从 JSONL 发现会话。使用 [SQLite 后端](sqlite.md)时，数据库可重建发现所需的私有文件，即使先前的引擎已关闭或派生的对话记录丢失。

- 创建引擎或查询时登记项目工作目录与记录根目录。[`QuerySessions`](../../../engine/session/query.go) 按范围、筛选、排序和游标读取有限的文件头尾。它不解析媒体原件，用 `none`、`refs`、`record_corrupt` 或 `unknown` 和占位内容区分有附件、无媒体或证据不足。
- 当前可写目录位于 `.yhc`。未明确覆盖目录索引时，旧 `.eino-agent` 可作为只读来源。选中一项后，[`AdmitSessionResume`](../../../engine/session/admission.go) 不刷新目录，核对工作目录与规范的 `<CWD>/.yhc/transcripts`，只接受一个精确匹配。
- 旧记录返回 `legacy_session_import_required`，公开信息只有稳定的会话 ID。[导入前确认旧进程已停止](../../guides/sessions.md#旧版会话提示需要导入)。终端选择器和桌面 **Import and continue** 也需要明确确认，桌面只提交发现的 ID 和停止声明，不能指定源路径。
- [导入事务](../../../engine/session/migration.go)两次核对旧记录及工作板，保留源文件，提交新文件、项目标记、用户日志和目录记录，再做准入检查。用户日志应处于 `catalog_committed`，文件清单及标记必须一致。证据缺失、歧义或损坏返回 `session_import_unsafe`，不会自动修复。显式目录覆盖不能被导入命令绕过。

## 关键符号与调用顺序

```mermaid
flowchart TD
    accTitle: 同一份会话记录可以怎样读取
    accDescr: 直接恢复需要重新绑定工作目录和运行配置。回放读取不可变快照。分叉先独立保存子会话。界面状态只能恢复显示。
    Log["选定版本的记录"] --> Restore["ResumeSession"]
    Restore --> Context["校验内核、目录和关联状态"] --> Live["激活会话"]
    Log --> Snapshot["不可变回放快照"]
    Snapshot --> View["只读查看"]
    Snapshot --> Staging["ACP Load 暂存"]
    Staging -->|"发送并提交成功"| Live
    Log --> Fork["CreateFork"] --> Child["独立保存子会话"]
    Child --> Active["恢复子会话"]
    Pref["会话的 .view.json"] --> UI["仅恢复界面"]
```

### 恢复与只读回放

用已有 ID 构造引擎可以读取历史。恢复已有 Goal 或受 Plan 约束的会话时，必须先调用 `ResumeSession`，再提交输入。只读历史的引擎关闭时不会用构造参数覆盖已保存的控制状态。[AgentRunner 启动子任务](../../../engine/subagent.go)有单独的准入记录。启动时核对父子身份、执行代次和 Goal 绑定，沿用本次准入保存的 Plan。

1. CLI 启动、管理命令与 ACP 加载非活动会话时，先做来源准入。[`ResumeSession`](../../../engine/session/resume.go) 按[最近一次有效边界](transcripts.md)尽量重建当前上下文和元数据。`ValidateMessages` 开启时，消息配对等问题进入 `Warnings`，不会仅因警告而失败。`MaxMessages` 截去旧消息也会有警告。已提交的空起点或重置边界可以恢复。
2. 激活前校验[内核版本](../../../engine/query_kernel_selection.go)和工作板。新会话记录 `project_graph/v1`、`full` 阶段。已有阶段按记录固定。缺少版本或版本不兼容时仍可读取，不能直接改写或执行。没有标记时校验旧版工作项。带标记时核对权限为 `0600` 的标记、对应记录和不可变备份，拒绝损坏、隔离中或属于其他会话的数据。
3. [引擎](../../../engine/session_restore.go)在提交激活前再次检查取消。切换会话身份、消息、记录器和工作板适配器，重建缓存、用量与 `ResultStorage`，恢复执行上下文、项目依赖和可用的 Agent 状态。运行视图按持久事实重新构造，不重放历史 `QueryEvent`。对照用的工作板观察器不会随新建、恢复或分叉重新启用。

损坏的记录要区分两种情况。[`LoadFullContext`](../../../engine/transcript/persist.go) 可跳过格式错误的旧式 JSONL 行，在 `LoadResult.Corruptions` 记录损坏位置。它不会为缺失或校验失败的私有媒体拼凑内容，此类富输入会让整次读取失败。`Warnings` 不能用来证明文件完整。

只想回放时，[`LoadSessionReplaySnapshot`](../../../engine/session/replay_snapshot.go) 按同一规则选择消息，保留物理条目身份、版本、助手逻辑标识和工具配对结果。调用方读取深拷贝。损坏、重复、悬空、结果不明或未结算的工具记录，以及取消，都不能返回半份快照。此过程不激活引擎或打开追加写入器。

存储返回的恢复结果与[引擎重新加载](../../../engine/engine.go)的记录必须来自同一版本。准备和激活之间仍可能有其他进程写入。激活前在[会话写锁](../runtime/input-queue.md#同一会话有多个写入方时)内复核历史和控制状态，过时的句柄关闭时跳过可选检查点。上次完整检查点之后若只留下尚未回答的用户消息，且没有待处理的图中断，恢复状态为 `interrupted`。

[恢复后的线程](../../../engine/turn_end_restore_test.go)按持久记录区分完成、失败和取消。已核实的图中断优先恢复为 `waiting_input`。旧进程留下的 `running` 或 `waiting_input` 如果没有可处理的中断或回调，会话记为 `interrupted`，线程显示 `failed`。仅凭状态无法还原原回合的事件序号和完成时间。若审批已在另一进程处理，重新激活会话会移除旧的图请求。

[按会话 ID 启动](../../../engine/session_bootstrap.go)时，线程目录也会显示已保存的回合结果，分叉会话保留父线程信息。单独修改权限模式会保留这次结果。若另一进程还持有写锁，读者不会把尚未回答的提示显示为中断。[原进程退出后](../../../engine/session_writer_recovery_test.go)，读者只有取得写锁并确认历史和控制状态仍一致，才能在保存权限时把该回合记为 `interrupted`。

按 ID 启动和 `ResumeSession` 都会核对待审批记录与图检查点。缺少任一方或请求身份不符时，引擎拒绝继续执行。多个读者共享运行时状态时，按 ID 重开只会复用[同一条审批](../../../engine/graph_hitl.go)。即使工具调用 ID 相同，中断 ID、操作摘要或策略版本变化也会让引擎重新展示当前请求。

暂存恢复要等 `CommitRestoreStaging` 成功后才能展示、答复或领取审批。已经明确撤销的审批和已提交的工具结果按[输入账本的恢复规则](../runtime/input-queue.md)处理。

等待审批时，最后一条工具调用仍在等决定。重启不会为它补写错误结果或续跑提示。工具执行后若回合已取消或失败，且保存的消息数与转录一致，[历史修复](../../../engine/reload_pairing.go)也不会仅凭末尾的工具结果要求模型继续。

### 暂存恢复何时可以中止

`NewRestoreStagingQueryEngine` 先在私有内存中恢复。目标检查点、目录登记、待处理输入恢复写入、设置、MCP、工作树、长期服务和 Agent 记忆都推迟到提交阶段，期间不能执行模型或命令。

[`AbortRestoreStaging`](../../../engine/restore_staging.go) 仅在开始实际提交前可重复执行且不改变记录和队列文件。`CommitRestoreStaging` 涉及多个分别推进的持久状态。准备后的提交失败时留在 `committing`，可以在当前进程重试，或关闭且不再写入，由下个进程核对恢复。此时不能宣称已整体回滚。

### 新建、改名、导出与分叉

| 操作 | 持久化顺序 | 对原会话的影响 |
|---|---|---|
| [`/new`](../../../engine/session_lifecycle.go) | 锁定新 ID，写完整元数据和 `session-start`，同步文件与父目录，再激活 | 激活失败时仍停在原会话，保留已经提交的新会话及其后续写入。同步结果不明时需重读存储主本 |
| `/clear` 与 `/compact` | 前者同步 `reset-boundary` 后清空消息、替换与文件状态缓存。后者同步含消息、替换和文件状态的 `compact-boundary` 后换入摘要 | 都保留原 ID 与旧记录 |
| 改名 | 追加 `customTitle` 元数据并同步 | 不为缺失的非活动会话新建文件，同步结果不明时报告错误 |
| [导出](../../../engine/session/export.go) | 按当前有效记录生成内容。Markdown 经临时文件、同步和重命名发布 | 不导出清空前的审计历史，也不改写对话。导出内容不能用来恢复运行时 |
| [分叉](../../../engine/session/branch.go) | 绑定单一来源、版本和有效消息前缀。先准备工作板与媒体，再以禁止覆盖的方式发布子记录 | 同一次操作的精确重试复用已提交的子会话，身份冲突则拒绝。源记录保持不变 |

带引用的导出只读取描述。Markdown 使用稳定的占位符。JSON 按顺序给出脱敏的文本、图片、资源链接或嵌入项描述，不解析二进制，也不暴露私有标识、路径、摘要、客户端 URI、嵌入原文或字节。

[分叉](../../../engine/session_service.go)从读取来源到发布子记录都持有来源会话的写锁。使用活动会话时，消息数相同仍须核对最后一条历史记录的身份和控制状态，防止把清空前的上下文和清空后的新对话混在一起。还要满足三个条件。

- 有工作板标记时，子会话先复制完整工作板，分配新 BoardID 和独立备份并提交标记。旧式无标记来源不发布工作板文件。
- 校验选中的每条媒体引用，在同一父目录的私有暂存区复制内容并分配新 ID。先同步安装子存储，再发布子记录。源会话删除后，子会话仍能使用自己的文件和清单。
- Plan 文件重新绑定到子会话。审批中的状态恢复为 Active，不继承回调授权。分叉形成新根线程，不继承 Goal 或后代绑定。

### 删除时哪些内容可能留下

[`DeleteSession`](../../../engine/session/delete.go) 先核对对话记录、工作板标记、数据与备份、可选对照文件、私有媒体和工作区历史。目标身份改变、链接、意外条目或不安全的权限会阻止修改。活动记录器要先释放并解除绑定，避免关闭时重建记录。

默认文件后端先移除主记录，再清理运行输入与图检查点、工作板、媒体和工作区历史。后续失败可返回 `CleanupPendingError`。即使列表中已找不到主记录，也要保留原 ID 和根目录核对附属数据。成功时以[管理命令的清理结果](../../guides/sessions.md#清空上下文恢复文件和删除记录)为准。

[`CollectSessionMedia`](../../../engine/media_lifecycle.go) 是单独的手动操作。仅当前已保存会话的精确拥有者可以在独占期间读取全部物理消息引用与队列状态，复核对象及版本，先发布保留清单再移除未引用的原件。不提供自动、离线或跨会话的媒体清理。


## 工作区文件恢复

恢复会话只切换对话与运行状态。修改磁盘走 [`PrepareWorkspaceRestore` 和 `ConfirmWorkspaceRestore`](../../../engine/workspace_restore.go)，当前入口限于 TUI 根会话。终端操作见[带确认的文件恢复](../../guides/files.md#预览并恢复文件)。

1. 先检查文件系统、交互授权、工作区与并发状态。子会话、Plan 模式、待处理的输入、未解决的交互或仍有写入者时不能直接恢复。完整条件见 `workspaceRestoreBoundary`。
2. [变更日志](../../../engine/filehistory/restore_plan.go)按回合或单个修订准备预览。引擎核对当前状态与允许写入的路径。已与目标相同的文件不必再次写入。
3. 预览可以丢弃。确认与工具授权各自独立。中断后重新预览并授权，恢复成功后使受影响的旧读取凭据失效。对话内容保持不变。

[终端选择与反馈](../tui/session-picker.md#文件恢复前的检查)说明用户能看到什么。[当时的范围](../../history/sessions/files.md)解释旧验证为什么不能证明支持整个工作区回滚。

## 存储分工

默认文件后端下，表中的 `<id>` 代表会话标识。界面状态和运行队列各有独立生命周期。

| 文件或目录 | 保存什么 | 不能据此推断什么 |
|---|---|---|
| `<id>.jsonl` | 消息、边界、内核版本、目标、替换和文件快照 | 进程仍存活、能够自动续跑或已获操作权限 |
| `<id>.jsonl.media/` | 私有媒体原件及不透明 ID 清单 | 消息顺序、可移植归档或跨会话共享 |
| `session-roots.json` | 可发现的项目和记录根目录 | 会话正文 |
| `~/.yhc/session-imports/v1/<repository>/<session>.json` 与 `<project>/.yhc/transcripts/.imports/v1/<session>.json` | 导入阶段、文件清单、根目录和项目提交标记 | 旧进程已停止或可以改写旧文件 |
| `<id>.view.json` | 草稿、光标、滚动、跟随、当前线程和详情标签 | 当前权限、队列或未完成的交互 |
| `<id>.jsonl.runtime-inputs.json` | 队列、[权限决定的执行阶段](../runtime/input-queue.md#权限决定在崩溃后能否继续)、续跑投递与版本 | 外部操作是否已经成功 |
| `<id>.jsonl.runtime-inputs.json.lock` | 空文件，协调回合、账本、记录写入、恢复、分叉与删除 | 文件存在不代表有进程仍持锁 |
| `<id>.jsonl.write.lock` | 空文件，协调追加、替换、[终答提交](../runtime/input-queue.md#审批后的终答何时算成功)和删除 | 文件存在不代表终答已提交 |
| `<id>.workboard-v2.json` | 标记生效后的 Task、Todo、版本及工作项关联 | 执行实例正在运行 |
| `<id>.workboard-authority-v1.json` | 该会话要求的最低读取版本，首次关联执行可提升到 `workboard/v3` | 当前可变的工作板版本 |
| `<id>.workboard-legacy-backup-v1.json` | 切换时不可变的备份 | 可无损回滚到旧写入器 |
| `<id>.workboard-shadow-v1.json` | 默认关闭的兼容性对照 | 当前真实工作项、可恢复任务或分支来源 |
| Agent 输出目录 | 本地 Agent 元数据和子会话记录 | 重启后子进程依旧存活 |

新的富输入只通过校验后的写入接口保存引用，通用队列不能写入内联图片。旧内联格式只在重启时严格解码，不自动迁移。文件布局与边界详见[会话记录](transcripts.md)和[工作项](../runtime/tasks-and-agents.md)。


## 根会话的目标与子会话绑定

恢复时分别核对两种记录。它们只表达持久身份和事实，不能带回回调、模型、工具注册表、传输连接或操作权限。

| 字段 | 归属与恢复规则 |
|---|---|
| `SessionMetadataFull.goal_state` | 已保存的根会话。v4 保存目标及其修订、状态、阻塞证据、用量和时间，续跑游标和未结算调用各用 v2。恢复时装入 `RuntimeStateStore` 的只读快照，无须重放历史事件 |
| `goal_binding` | 子会话。执行前绑定根目标、目标文本修订、根会话和线程、逻辑轮次及本次 Agent 代次。只有更新代次可替换绑定，冲突或损坏不能授予子任务修改根目标的权限 |

读取 v1–v3 时保留已有身份。旧活动目标缺预算时不能自动激活。旧版有额度的续跑保留原身份，未结算的 v1 调用无法冒充 v2 请求。未知版本、语义损坏或结构不合法的目标记录只让该目标不可用，外层会话仍可读。显式清除前保留原嵌套值。分叉不继承目标或绑定。

重启后要对照续跑游标、队列、对话回执和用量账本。核对方法和各入口条件见 [Goal 的恢复和续跑](../runtime/goals.md)。

## 各入口的限制

| 入口 | 能做什么 | 限制 |
|---|---|---|
| 终端、Plain、无交互斜杠命令 | 在能力允许时新建、清空、压缩、恢复、改名、导出或分叉 | 无参数选择器属于 TUI。没有归档或删除会话的斜杠动作。详见[命令派发](../capabilities/commands.md#各入口如何展示命令) |
| [`yhc sessions`](../../../cmd/yhc/cmd/sessions.go) | 以[管理引擎](../../../engine/session_administration.go)列出、检查恢复、改名、导出、分叉或删除，无需模型请求 | 工作板恢复需要精确会话 ID、BoardID、正版本号和 `--acknowledge-data-loss`。[历史导入](../../../cmd/yhc/cmd/sessions_history_cold.go)需要另行核对来源证明与目标绑定 |
| ACP | 用协议操作列出、加载、恢复、分叉或[删除非活动会话](../platform/acp-adapter.md#如何确定要删除的会话) | 没有原子更换外部句柄的斜杠动作。Load 先验证回放、按序发送历史与配置再提交，Resume 不回放。`_session/export` 和 `_session/import` 返回 `MethodNotFound` |
| 桌面与 Web | 先只读打开历史，明确发送后才绑定 | 旧版需先导入，浏览器不能任意指定本机路径。详见[激活顺序](../desktop/README.md#打开历史与激活) |

普通写入失败不会推进消息游标。后续安全点通过完整检查点修复。最终仍失败时以 `persistence_error` 结束，下一轮须先修复，才能把新状态视为已保存。

### 冷恢复能否继续发送请求

[`ResumeInfoWithRecoveryProof`](../../../engine/session_recovery_proof.go) 额外检查用量覆盖、运行状态和完整回合。待处理的用户输入、未完成的工具调用或缺少最后助手回复的工具结果都会留下 `native_turn_incomplete`。元数据和错误提示无法结束回合。

唯一配对且已提交的工具结果尾部可产生 `tool_boundary`，包括不含内容的摘要、调用数、工具名和文件目标范围核对。这个证明本身不能恢复进程内的工具状态或允许付费调用。普通会话即使已经[核对工具结果并结算旧批准](../runtime/input-queue.md#权限决定在崩溃后能否继续)，缺少最后的助手回复时仍不满足完整回合的要求。

[专用的新回合交接](../../../engine/session_cold_tool_handoff.go)先取得来源调用锁，再核对本地边界、来源检查点、已固定的调用回执与用量。它恢复隔离的[文件读取保护](../capabilities/tool-registry.md)，并在返回前登记来源调用已使用。暂停状态仍禁止发送，实际流程见[评测工作区恢复](../../contributing/evaluation/restore-workspace.md)。

## 示例

同一份文件里，第一行和第三行是用户消息，第二行是截断的普通 JSON。普通读取可以得到两条消息，启用检查时提示连续的用户角色。严格回放会指出第 2 行损坏，不返回快照。

以下 Go 片段只展示已经确认来源后如何读取。`transcriptDir` 是记录目录，传入它时直接使用该目录，不能依赖 `ProjectDir` 再做目录选择。应用入口仍须先经过准入。

```go
resumed, err := session.ResumeSession(ctx, session.ResumeOptions{
    SessionID:        id,
    SessionDir:       transcriptDir,
    ValidateMessages: true,
})
if err != nil {
    return err
}
// 消息结构问题和截断提示见 resumed.Warnings。
// 严格回放请使用 LoadSessionReplaySnapshot，不能只检查这里的 err。
```
