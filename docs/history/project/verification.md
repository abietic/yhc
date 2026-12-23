# 迭代验证为何要绑定到具体提交

**Status:** historical
**Last verified:** 2026-12-23

> **Ownership:** 说明 S1 至 S4 的治理交付、F0 的推送判定，以及 S5 尚需按现场复核的条件。

[设计与交付](../README.md) · [当前实现](../../contributing/verification.md)

同一条测试昨天通过，今天的提交是否仍可推送，取决于差异、检查集合和证据是否对应。先对照原计划的验证对象，再核对实际提交，不要从旧清单的勾选状态推断当前结果。

## S1 到 S4 交付了什么

| 阶段 | 当时已交付的范围 | 如何识别误判 |
|---|---|---|
| S1 | 路径归属和检查选择 | 新文件、重命名、无法归类的变化不能无声跳过。核对 `TestMatchPathPattern` 和实际计划给出的选择原因 |
| S2 | 本地验证和提交证据 | 修改提交或差异后旧证据不再适用。真实二进制用例 `TestReadEditTest` 和拒绝写入需检查磁盘，离线服务不证明线上可用 |
| S3 | 上下文与可选钩子 | 分别核对不受信任目录和非交互入口。提示不能代替验证，钩子失败不改变授权 |
| S4 | 模块依赖边界和缺陷调查 | 对比已有基线与新增依赖。长时探测有停止条件和最小复现。产品模块仍需实际获准的改动证明行为保持 |

## S5 的三组验收

F0 已执行。`make change-evidence` 查看状态，`make change-evidence-ready` 才对指定提交作出判定。只有计划、差异已变、必需项失败或受阻时，后一条命令不能放行。F0 之后 A、B、C 各自有内部顺序，三组之间没有先后依赖。

```mermaid
flowchart TD
    accTitle: F0 之后的三组验证
    accDescr: F0 核对提交证据。A 组从计划状态到工作树，B 组依次检查排队、压缩恢复、子任务和终端，C 组先统计验证耗时，再比较钩子启动。三组互不依赖。
    F0["F0 核对提交证据"]
    F0 --> A1["A1 修订计划状态"] --> A2["A2 校验状态与技能"] --> A3["A3 盘点工作树"]
    F0 --> B1["B1 追加入队"] --> B2["B2 压缩后重启"] --> B3["B3 子任务完成"] --> B4["B4 终端退出"]
    F0 --> C1["C1 统计验证耗时"] --> C2["C2 比较钩子启动"]
```

- [S5A 计划状态与工作树](../../migration/plans/s5a-worktrees.md)核对计划状态、技能声明和只读清单。工作树干净只能描述当时差异，不能证明可以删除。
- [S5B 运行时回归](../../migration/plans/s5b-runtime-tests.md)以落盘、下一轮请求、子任务回执、子进程与终端还原作独立依据。恢复后的父请求可以含一份历史结果。判断重复交付要查重复标识、新回执、新消息和重复分发。
- [S5C 验证耗时](../../migration/plans/s5c-timing.md)先分组统计已验证的记录，再在临时仓库比较完整启动过程。只替换最后的执行命令。一次耗时差无法说明跨平台安装、缓存刷新或回退是否可靠。

治理工作结项没有替任何产品功能验收，也没有改变[执行队列](../../migration/PLAN.md)。遇到不一致先保留失败记录，按[当前验证流程](../../contributing/verification.md#检查失败后怎么继续)复查。

## 原始记录

| 阶段 | 原记录日期与取舍 | 固定版本 |
|---|---|---|
| S1–S4 方案 | 2026-08-09 | [设计](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/specs/2026-08-08-iteration-quality-kernel-design.md) |
| S1 路径选择 | 2026-08-09 | [实施](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/plans/2026-08-08-iteration-quality-s1-policy-planner.md) · [实施原稿](https://github.com/abietic/yhc/blob/569fc0fbec4a445db97b56703d32668b48541922/docs/superpowers/plans/2026-08-08-iteration-quality-s1-policy-planner.md) |
| S2 验证 | 2026-08-09 | [实施](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/plans/2026-08-08-iteration-quality-s2-verification-e2e.md) · [实施原稿](https://github.com/abietic/yhc/blob/569fc0fbec4a445db97b56703d32668b48541922/docs/superpowers/plans/2026-08-08-iteration-quality-s2-verification-e2e.md) |
| S3 上下文 | 2026-08-09 | [实施](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/plans/2026-08-08-iteration-quality-s3-context-workflow.md) · [实施原稿](https://github.com/abietic/yhc/blob/569fc0fbec4a445db97b56703d32668b48541922/docs/superpowers/plans/2026-08-08-iteration-quality-s3-context-workflow.md) |
| S4 依赖与回归 | 2026-08-09 | [实施](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/plans/2026-08-08-iteration-quality-s4-defect-boundaries.md) · [实施原稿](https://github.com/abietic/yhc/blob/569fc0fbec4a445db97b56703d32668b48541922/docs/superpowers/plans/2026-08-08-iteration-quality-s4-defect-boundaries.md) |
| S5 收尾 | 2026-08-10 | [设计](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/specs/2026-08-09-iteration-quality-s5-completion-design.md) · [设计原稿](https://github.com/abietic/yhc/blob/96ec6b0e306b5c0f56291d4204ca5a22d15a97cf/docs/superpowers/specs/2026-08-09-iteration-quality-s5-completion-design.md) |
