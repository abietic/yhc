# 重启后能找回什么

**Status:** current

**Last verified:** 2026-12-23

> **Ownership:** 区分可继续的会话、历史记录、界面偏好、文件变更与长期记忆。

恢复后还能看见草稿、重放消息、继续提问，是三件不同的事。先找到对应数据的写入位置，再检查读取和恢复的前提。若要确认工具是否执行，还得看调用结果。

```mermaid
flowchart TD
    accTitle: 持久状态的读取与继续路径
    accDescr: SessionService 选择一个会话来源，transcript 提供可验证的历史，QueryEngine 只在准入成功后恢复可继续的运行时。
    Catalog["Session catalog"] --> Service["SessionService"]
    Transcript["JSONL 或已安装后端"] --> Service
    Service --> Check["准入与完整性检查"]
    Check -->|"通过"| Engine["QueryEngine 恢复"]
    Check -->|"失败"| Refusal["明确拒绝或只读检查"]
    Engine --> Projection["TUI / ACP 投影"]
```

目录索引只负责定位。`SessionService` 解析来源后，需要校验记录和内核版本才能继续。执行回放本身不会重新派发工具调用。

| 要回答的问题 | 持久来源 | 核对入口 |
|---|---|---|
| 读取哪个根目录 | 规范路径、覆盖变量与旧数据来源 | [目录与导入](paths.md) |
| 哪个会话能继续 | 会话身份、执行元数据与来源 | [发现、恢复、分叉和删除](sessions.md) |
| 清空后为何还有旧消息 | 消息、生命周期边界及媒体引用 | [对话记录](transcripts.md) · [存储后端](sqlite.md) |
| 待发送输入去了哪里 | 输入记录与实际交付记录 | [输入队列](../runtime/input-queue.md) |
| 如何找回完整的长输出 | 会话下的独立输出文件 | [工具结果存储](large-tool-results.md) |
| 工作区文件能否恢复 | 完整的 Write/Edit 捕获与恢复凭据 | [引擎的恢复准入](sessions.md#工作区文件恢复) · [终端确认](../tui/session-picker.md#文件恢复前的检查) |
| 为什么另一个会话知道项目约定 | 项目、用户、团队或 Agent 记忆 | [记忆目录](memory-directory.md) |
| 能否恢复滚动和界面状态 | `.view.json` 中允许保存的显示数据 | [终端恢复](../tui/session-picker.md) |

不要混用输入历史、对话记录与工作区变更日志。比如 `/clear` 影响后续模型上下文，同时保留历史文件，也不会自动回滚代码。
