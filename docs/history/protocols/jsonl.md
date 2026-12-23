# 脚本怎样确认一次 JSONL 请求结束

**Status:** historical
**Last verified:** 2026-12-23

> **Ownership:** 记录 P52.1 为自动化调用方划定的事件、错误和最终结果边界。

[设计与交付](../README.md) · [当前用法](../../guides/exec.md)

`yhc exec --output-format jsonl` 与兼容的 `-p` 路径使用同一套 v1 投影。脚本既要观察进度，也要知道整次请求的结局。只读取最后一条工具消息会漏掉之后的失败。

1. `engine/transport` 只投影已提交并校验的助手、工具事实与规定的生命周期边界。工具载荷沿用引擎脱敏。
2. 不支持的事件族留在 v1 之外。已支持类型如果内容无效或 UTF-8 非法，按传输失败处理，诊断不带原始字节。
3. 适配器读完事件通道，抑制重复的引擎终态，在输出流仍可写时给出唯一的分类结果。输出端已经断开时无法承诺送达。

## 当时实际测到了什么

2026-08-27 的 Darwin arm64 记录使用本机回环模拟服务。

| 场景 | 同时核对的结果 |
|---|---|
| OpenAI | 根外写入拒绝、根内写入成功，工具开始、输入、终态与助手增量，事件标识递增且最终结果只有一条 |
| DeepSeek Responses | SSE 顺序、无状态请求里的实际工具结果、私有推理和 logprobs 未外泄，`response.failed` 与缺失终态都能识别 |

```sh
go test ./engine/transport ./cmd/yhc/cmd -run 'TestLifecycle|TestHeadlessJSONL' -count=1
```

这里没有连接真实提供方。单对象 JSON 和文本输出保留原契约。长连接、重连、游标回放、AppServer 与文件上传生命周期均须另查各自证据。

## 原始记录

| 阶段 | 原记录日期与取舍 | 固定版本 |
|---|---|---|
| P52.1 | 2026-08-24 至 08-27 · adapt | [契约](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/plans/p52-1-headless-jsonl-lifecycle.md) · [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/runtime/p52-1-headless-jsonl-lifecycle.md) · [验证](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/verification/p52-1-headless-jsonl-lifecycle.md) |
