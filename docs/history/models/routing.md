# 账号、模型配置和角色怎样选路由

**Status:** historical
**Closed gaps:** G31
**Last verified:** 2026-12-23

> **Ownership:** 解释 P29 的权限来源、恢复顺序、能力准入与过载切换上限。

[设计与交付](../README.md) · [当前实现](../../architecture/platform/model-providers.md)

同名模型可能来自不同账号。需要分别确认谁能选择它、恢复时选回了哪个配置、这次调用需要什么能力，以及失败后能否切换。用户配置与项目选择先合并为不可变快照。模型清单、客户端和各入口都消费这份快照。

```mermaid
flowchart TD
    accTitle: Model portfolio ownership and runtime flow
    accDescr: User-owned accounts and project-authorized selection compile into one immutable snapshot used by metadata admission, provider clients, QueryEngine, TUI, plain/headless, and ACP.
    User["user settings and explicit input"] --> Compiler["config PortfolioCompiler"]
    Project["project profile selection"] --> Compiler
    Compiler --> Snapshot["immutable PortfolioSnapshot"]
    Snapshot --> Metadata["model metadata and role admission"]
    Snapshot --> Runtime["provider Runtime"]
    Runtime --> Clients["clients by RouteIdentity"]
    Metadata --> Engine["QueryEngine logical request"]
    Runtime --> Engine
    Engine --> TUI["TUI, plain, headless"]
    Engine --> ACP["ACP projection"]
```

## P29.0 固定未修改前的行为

先用并发和竞态测试核对配置合并、按需构造客户端与路由隔离。这个阶段只增加测试，没有引入账号字段或改变提供方请求。

## P29.1 谁能声明账号

用户层声明非机密账号、凭据来源和稳定配置 ID。项目层只能选择用户明确授权的配置。编译前保留来源层次，在解码类型化值前排除禁止的项目字段。CLI、exec、恢复、目标续跑和 ACP 共用该边界。复查同名模型的两个账号时，比较请求命中的客户端，不能只看展示名。

## P29.2 恢复会话时选哪个配置

`engine/provider.Runtime` 提供脱敏清单，`QueryEngine` 持有实际绑定。先匹配精确配置 ID，再走明确的旧版选择器兼容路径。命令、终端、无头入口和 ACP 不再各自从内置表推测。选择、推理设置、持久化与恢复均要核对，分发前再次检查绑定。

## P29.3 可选角色如何继承

区分未设置角色和显式选择。`main`、`explore`、`plan`、`general`、`summary` 在构造路由前取得独立调用快照，按所选配置的权威元数据检查静态与本次请求的能力。复核时同时看根调用、子 Agent 和恢复后的选择。

## P29.4 同一次请求共享几个上限

| 条件 | 当时允许的行为 |
|---|---|
| 结构化 `overloaded` | 可按既定顺序尝试符合条件的其他配置 |
| 仅收到 429 | 仅走同路由重试 |
| 候选无法构建或预检拒绝 | 跳过，不消耗提供方调用或切换次数，可继续检查下一项 |
| 主路由构造失败、网络或鉴权错误、取消、超时、策略拒绝、用量不确定等 | 不据此改走另一配置 |

一次逻辑请求共用调用计数、切换计数和绝对期限。每次实际分发从同一份不可变输入重建消息、系统提示和工具定义。下一次请求从当时的主路由开始。回退时须保住请求边界，不能在每个候选上重新发一套预算。

后续 [P46](failover.md) 修正输入估算和切换提示。[P29.5](../../migration/verification/p29-5-observation-readiness.md) 保留测量暂缓的依据。进程里能收到事件，仍不足以推算真实流量下的切换率。

## 原始记录

| 阶段 | 原记录日期与取舍 | 固定版本 |
|---|---|---|
| P29 | 2026-07-27 | [契约](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/plans/p29-model-portfolio-routing.md) |
| P29.0 | 2026-07-30 | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/runtime/p29-0-route-characterization.md) · [验证](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/verification/p29-0-route-characterization.md) |
| P29.1 | 2026-07-30 | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/runtime/p29-1-trusted-portfolio-compiler.md) · [验证](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/verification/p29-1-trusted-portfolio-compiler.md) |
| P29.2 | 2026-07-30 | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/runtime/p29-2-shared-inventory-model-binding.md) · [验证](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/verification/p29-2-shared-inventory-model-binding.md) |
| P29.3 | 2026-07-30 | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/runtime/p29-3-capability-admitted-role-routing.md) · [验证](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/verification/p29-3-capability-admitted-role-routing.md) |
| P29.4 · G31 | 2026-07-30 至 08-02 | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/runtime/p29-4-bounded-overload-failover.md) · [验证](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/verification/p29-4-bounded-overload-failover.md) |
