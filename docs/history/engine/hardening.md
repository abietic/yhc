# 启动卡住、权限中断与 Todo 的三次修复

**Status:** historical
**Last verified:** 2026-12-26

> **Ownership:** 保留 2026-07-23 运行时加固的现场、改动与检查范围。

[设计与交付](../README.md) · [当前实现](../../architecture/runtime/query-engine.md)

下表的四位数是[首次公开前的开发序号](../project/early-development.md#查一次改动)。链接指向对应的 Go 改动，验证数字来自文末交付记录。

| 当时的故障 | 采取的修复 | 还要核对的反例 |
|---|---|---|
| [`0669`](https://github.com/abietic/yhc/commit/52ac939ba290550527056cd5f83a3a356fb968f1) 启动卡在 `Initializing...` | 为尺寸检测保留真实终端描述符，渲染仍经过[有界输出](../tui/output.md) | 不能为取得初始尺寸绕过写入与退出约束 |
| [`0670`](https://github.com/abietic/yhc/commit/27f015652abebc87a5bfd678db2d11ab51b04c78) 交互待决时误领子 Agent 完成通知 | 中断内只允许 `ClaimNextRuntimeItem` 领取精确的权限决定 | 无关通知仍要保留，等中断结束后再投递 |
| [`0671`](https://github.com/abietic/yhc/commit/0428ab9be8f62f1b7130c3dcd536d000ea7d534f) Todo 多余确认和全局状态混用 | 显式规则优先，默认允许，Plan 可用，按受信任的会话与 Agent 身份隔离 | 写入没有变成只读。显式拒绝、询问、父子隔离和伪造输入须分别检查 |

## 当时的验证

代码收尾通过格式、两组 lint、4,452 项测试、构建、文档、清单、定向竞态和差异检查。随后 [`0672`](https://github.com/abietic/yhc/commit/d7706c2cdf83bd4ba5f7f6a483663ff603b89aad) 修复验证不稳定的问题。公开摘录只含 Go 测试的改动。Go 依赖缓存只恢复一次，最低版本步骤只选择工具链。Unix PTY 等监视器关闭并恢复尺寸后才发 `Ctrl+C`。

同步后的用例在本地连续运行 10 次，竞态运行 3 次。远程格式、lint、最低 Go 版本、测试和跨平台构建通过。此后 Todo 的持久化和旧目录权限见[工作板](../sessions/workboard.md)。

## 原始记录

| 阶段 | 原记录日期与取舍 | 固定版本 |
|---|---|---|
| P13–P18 后续 | 2026-07-23 | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/runtime/2026-07-23-runtime-hardening.md) |
