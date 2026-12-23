# 权限决定与旁路审核如何分开

**Status:** historical
**Closed gaps:** G13
**Last verified:** 2026-12-23

> **Ownership:** 解释 P22 的四类决定、动作身份、独立评审和本地日志的证据边界。

[设计与交付](../README.md) · [当前实现](../../architecture/capabilities/permissions.md)

P22.H0 收紧 `acceptEdits`。过去仅凭首词就可能让 Bash 跳过确认。修复后只保留合格的 Write 和 Edit，Bash 进入一般权限流程。缺少需要的交互入口时拒绝。后续基于隔离证明的 Auto 条件见 [P51.2](guest-isolation.md#p512-哪次调用还需要询问)。

## P22.1a 先固定决定种类

| 引擎决定 | 原有路径举例 |
|---|---|
| `Allow` | 精确计划文件能力、显式允许、范围内授权、安全默认项 |
| `Deny` | 工具未入选、计划硬拒绝、显式拒绝、`dontAsk` |
| `RequireHuman` | 退出计划审批、显式询问、仍需用户或外部回调决定的请求 |
| `Review` | 原有 Auto 分类器路径，涵盖允许、拒绝和模型错误后的提示回退 |

直接库构造若没有安装策略或提示处理器，调用方仍拥有原有权限责任。不能从这些标签推断库自动安装了交互授权。

## P22.1b 许可只对确认过的动作有效

模式转换和参数校验后建立独立动作描述，绑定请求名、规范工具、来源、注册代次、规范参数和主机能力。改写参数后重新检查。复现时对照最初请求、结算后的描述和实际执行输入，避免批准一个动作、执行另一个动作。

## P22.2a 旁路评审不能替代批准

独立审核默认关闭，使用单独模型路由，只接收受限的风险、策略、脱敏动作形状和必要上下文。它可以返回意见或不可用状态，不能改变原分类、压低提示、写授权规则或触发执行。认证、超时和输入校验失败都要核对主流程结果未变。

## P22.2b 读审核报告时先核对样本

本机按事件 ID 关联资格、尝试、终态、对照和恢复。目录 `0700`，协调和分段文件 `0600`。原设计以独占文件和系统锁协调，获取期限 2 秒，清理遗留所有者的时间边界为 30 秒。活动 `events.jsonl` 加 7 份轮转，每份上限 1 MiB。损坏、不可写或异常不能影响授权结果。

[P50](settlement.md) 后来修正延迟分母和慢存储阻塞。保留这些观测只说明能评估旁路行为。[G14 的启用条件](../../migration/verification/p22-enforcement-promotion-readiness.md)仍需代表性样本和独立对照。

## 原始记录

| 阶段 | 原记录日期与取舍 | 固定版本 |
|---|---|---|
| P22 | 2026-07-26 | [契约](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/plans/p22-auto-permission-review.md) |
| P22.1a | 2026-07-27 | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/runtime/p22-1a-permission-decision-snapshot.md) |
| P22.1b | 2026-07-27 | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/runtime/p22-1b-canonical-action-policy.md) |
| P22.2a | 2026-07-27 | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/runtime/p22-2a-permission-review-shadow.md) |
| P22.2b | 2026-07-27 | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/runtime/p22-2b-permission-review-audit.md) |
| P22.H0 · G13 | 2026-07-26 | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/runtime/p22-h0-bash-containment.md) |
