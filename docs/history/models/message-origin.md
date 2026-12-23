# 输入分段和推理记录的来源

**Status:** historical
**Closed gaps:** G22, G34
**Last verified:** 2026-12-23

> **Ownership:** 说明 P25 怎样避免丢失输入，以及 P38 怎样限制私有推理内容的复用。

[设计与交付](../README.md) · [当前实现](../../architecture/platform/model-adapters.md#从-classic-转换为-agentic-输入)

两次修复分别处理请求与响应。输入转换不能静默丢段，响应中的提供方私有状态也不能无条件进入下一次请求。

## P25 进入 AgenticModel 前保持顺序

P25.1 在提供方转换处修复了用户输入丢失。已接纳的经典消息中，文本、图片、音频、视频、文件和 PDF 分段按消息与段内原顺序传给内层模型。遇到无效或不可表达的组合，调用前返回脱敏的类型化错误。复核时比较内层收到的全部分段，在失败用例还要确认调用次数为零。

这个转换能力没有新增上传入口，也没有替换 `schema.Message`、ProjectGraph、持久化或重试机制。用户能从哪些入口提交什么媒体，另见[图文输入](multimodal.md)。

## P38.0 续接时何时保留推理

Agentic OpenAI 回答完成后，`assistant-origin-binding/v1` 在助手消息旁保存私有来源关联。复用需要同时满足三组条件。

1. 恢复出的物理记录、消息序号、逻辑助手 ID 和完整载荷摘要相符。
2. 提供方、账号、API 家族与模型、路由摘要和凭据来源一致。
3. 当前发布的路由仍然有效。

缺失旧记录、数据损坏、凭据轮换、切换配置或恢复后漂移时，在本次尝试的副本里去掉推理文本、结构化推理与签名、提供方元数据。公开文本和工具历史仍保持原状。比较同源、切换后和再次恢复的实际请求，不能从客户端看得到的回答推断私有内容是否被重用。ACP 的公开回放见 [P36](../protocols/acp-media.md)。

## 原始记录

| 阶段 | 原记录日期与取舍 | 固定版本 |
|---|---|---|
| P25 · G22 | 2026-07-26 | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/runtime/p25-agentic-provider-input-fidelity.md) |
| P38 | 2026-08-02 · adapt | [契约](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/plans/p38-provider-reasoning-origin.md) |
| P38.0 · G34 | 2026-08-02 · adapt | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/runtime/p38-0-provider-reasoning-origin.md) |
