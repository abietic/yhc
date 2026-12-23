# ACP 如何回放含推理的助手回答

**Status:** historical
**Closed gaps:** G20
**Last verified:** 2026-12-23

> **Ownership:** 解释 P36.1 回放时如何保留文本分段，同时隔离提供方私有内容。

[设计与交付](../README.md) · [当前实现](../../architecture/platform/acp-adapter.md)

[P30 的用户图文输入](../models/multimodal.md)可以按序回放后，助手回答仍可能含有推理分段。P36.1 扩充的是公开展示，原始续接材料留在提供方边界内。

| 保存的内容 | 客户端看到的结果 |
|---|---|
| 多个文本段，穿插推理 | 按持久顺序发送每个文本段，含空文本段，共用一个逻辑助手消息 ID |
| 只有推理 | 不合成空白助手消息 |
| 图片、音频、视频、未知或混合分段，缺失载荷，文本拼接与 `Message.Content` 不符 | 第一次线上更新前拒绝完整快照 |

先校验整条消息，再从不可变快照投影公开内容。诊断只记录稳定原因和有界序号，不能暴露原文、提供方原始类型、签名或推理。比较加载前后的分段与标识，并在异常场景检查已发更新数为零。是否能将推理用于下一次请求，另见[来源关联](../models/message-origin.md)。

## 原始记录

| 阶段 | 原记录日期与取舍 | 固定版本 |
|---|---|---|
| P36 | 2026-08-01 · combine | [契约](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/plans/p36-acp-assistant-replay.md) |
| P36.1 · G20 | 2026-08-01 · combine | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/runtime/p36-1-acp-rich-assistant-replay.md) |
