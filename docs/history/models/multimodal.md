# 图文输入怎样跨过排队、恢复和回放

**Status:** historical
**Closed gaps:** G32
**Last verified:** 2026-12-23

> **Ownership:** 按一次图文请求追踪 P30 的输入校验、私有媒体、队列写入与错误恢复。

[设计与交付](../README.md) · [当前实现](../../architecture/state/transcripts.md)

用“文字 A、图、文字 B”检验最小场景。P30.0 记录了终端占位顺序与引擎实际收到的“全部文字、再给图”之间的差异。原 ACP 只保留文本和不抓取内容的资源链接，其他块会在修改前拒绝。后续改动以引擎收到的顺序和重启读回为准。

## 哪些输入能被接纳

| 阶段 | 边界 | 失败时核对什么 |
|---|---|---|
| P30.1a | 最初将第一次 `media_size` 作为 `TerminalImageError` 结算一次 | 不触发响应式压缩、重写消息、发送压缩事件或再调模型。后来的例外见 P30.3 |
| P30.1b | 直接提交、繁忙排队、持久队列恢复和安全点共用图像校验 | Hook、轮次事件、记录、队列或分发之前拒绝，只报告从零开始的序号和原因 |
| P30.1c | `SubmitPromptInput` 接收版本化的有序文本与内联图片，先绑定路由和能力 | 不支持的目标不能静默去掉图后再提交 |

当时 v1 限 PNG、JPEG、WebP 和单帧 GIF。每次最多 20 张，每张解码后最多 5 MiB、2,500 万像素，总计最多 10 MiB。须检查规范 base64、声明与探测 MIME、尺寸、完整解码与结尾，拒绝截断、动画、尾随载荷及算术溢出。

## 先保存媒体，再公开引用

- **P30.2a 直接发送**　已保存会话先发布并同步私有图像，再追加并同步一条有序的 `user-prompt` 记录，最后才发出用户事件或调用提供方。记录保留身份、引用、类型、大小、尺寸与细节级别，无原始字节、摘要、路径、URI 或 base64。
- **P30.2b 忙碌时发送**　先将媒体写入相应会话，再持久化只含有序内容和引用的输入项。队列 ID 负责调度和结算。纯文本和有效旧记录仍可读取。
- **P30.2c 管理会话**　列表、分页与脱敏导出避免无谓地加载字节。分支使用独立文件和新引用，删除来源后仍能恢复。回收前须从完整物理记录和持久输入等引用来源证明不可达。

## P30.3 媒体过大时保留当前问题

只将记录能证明属于历史消息的图片变成有序占位。当前轮的原件不变，在请求副本中可产生确定且更小的衍生图。一次逻辑轮次最多有原路由调用、同一路由一次恢复和一个符合条件的不同候选。最终仍失败就给出脱敏图像错误，不得伪造纯文字成功。

## P30.4 什么时候清空终端草稿

空闲时取得已接受的事件流身份，繁忙时取得已持久化的队列 ID。两条路径都要确认接纳才清除草稿。接纳或落盘失败保留原草稿，复核时还要比较重启后的分段顺序。

```mermaid
sequenceDiagram
    accTitle: 多模态草稿的提交过程
    accDescr: 终端把有序内容交给引擎。引擎校验媒体、关联身份和可用能力，再处理提交。
    participant User as 用户
    participant App as TUI
    participant Engine as QueryEngine
    participant Store as MediaStore
    participant Queue as 输入队列
    User->>App: 回车提交草稿快照
    App->>Engine: 有序的 UntrustedPromptInput
    alt 空闲时接收
        Engine-->>App: 事件流标识
        App-->>User: 显示脱敏行<br/>清空草稿
    else 忙时接收
        Engine->>Store: 保存规范字节及引用
        Engine->>Queue: 只把引用写入队列
        Engine-->>App: 队列 ID 和脱敏内容
        App-->>User: 显示排队行<br/>清空草稿
    else 准入或队列持久化失败
        Engine-->>App: 有界的分类错误
        App-->>User: 原样保留草稿
    end
```

## ACP 与最终验收

P30.5a 让 ACP 按输入顺序处理 Text、ResourceLink、图像、嵌入文本和二进制内容。音频、未知组合、必需元数据缺失或目标不支持时，在调用模型前按块序号拒绝。P30.5b 在加载响应之前回放 v1 和 v2 提示，同一条记录共用消息 ID。嵌入二进制仍是一个 Resource 块，不能从提供方侧的描述文本重建。

P30.6 复核了生命周期、读写和隐私后关闭 G32。它没有扩大线上的媒体类型。助手返回内容另按 [P36 的约束](../protocols/acp-media.md)复查。

## 原始记录

| 阶段 | 原记录日期与取舍 | 固定版本 |
|---|---|---|
| P30 | 2026-07-27 | [契约](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/plans/p30-cross-entrypoint-multimodal-input.md) |
| P30.0 | 2026-07-29 至 07-30 | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/runtime/p30-0-multimodal-characterization.md) · [验证](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/verification/p30-0-multimodal-characterization.md) |
| P30.1a | 2026-07-29 | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/runtime/p30-1a-terminal-media-safety.md) |
| P30.1b | 2026-07-29 | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/runtime/p30-1b-strict-image-admission.md) |
| P30.1c | 2026-07-29 | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/runtime/p30-1c-ordered-prompt-admission.md) |
| P30.2a | 2026-07-29 | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/runtime/p30-2a-durable-media-store.md) |
| P30.2b | 2026-07-29 | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/runtime/p30-2b-runtime-media-refs.md) |
| P30.2c | 2026-07-30 | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/runtime/p30-2c-session-media-lifecycle.md) |
| P30.3 | 2026-07-30 | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/runtime/p30-3-media-size-recovery.md) |
| P30.4 | 2026-07-30 | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/tui/p30-4-tui-media-projection.md) |
| P30.5a | 2026-07-30 | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/runtime/p30-5a-acp-rich-ingress.md) |
| P30.5b | 2026-07-30 | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/runtime/p30-5b-acp-rich-load-replay.md) |
| P30.6 · G32 | 2026-07-30 | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/runtime/p30-6-multimodal-program-closeout.md) |
