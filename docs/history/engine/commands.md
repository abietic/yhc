# 命令从出现在列表到写入最近使用

**Status:** historical
**Closed gaps:** G27
**Last verified:** 2026-12-26

> **Ownership:** 解释 P16 的执行责任、P21 的分层发现，以及 G27 何时才算一次成功使用。

[设计与交付](../README.md) · [当前实现](../../architecture/capabilities/commands.md)

能找到名字、按下回车、动作完成是三个时点。P16 先处理入口和执行责任，P21 收窄发现范围，G27 又把最近使用记录移到实际结算之后。

## P16 让入口复用一次执行结果

- H0 先限制删除不归当前调用方管理的凭据。P16.0–P16.3 校准 Plain 与解析器、可见性和别名，统一命令契约。动作只由一个所有者执行，再以类型化结果投影。
- P16.4a1、4a2、4b 将会话生命周期、统一服务和派生操作放到持久边界。恢复或重放不应重复执行原副作用。
- P16.5a–d 覆盖执行安全、诊断、工作区与终端能力以及扩展检查。P16.6 和 P16.7a–c 分别接入内置工作流、CLI、会话和诊断。原始分期从 [P16.H0 原始交付记录](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/runtime/post-parity.md#p16h0-unowned-credential-deletion-containment) 追溯。

## P21 搜索与直接调用

[原序号 `0710`](../project/early-development.md#哪些内容没有按源码发布) 的命令基线 有 57 条编译期核心记录，39 条支持、13 条不可用、5 条隐藏，另有 7 个默认工作流。TUI、Plain、Headless、ACP、管理入口最多各发现 46、36、18、14、0 条。这些数字只适用于当时的比较。

P21.0 保留 39 个支持结果，把不可用和隐藏名称移出活跃发现，直接调用旧名时给出迁移提示。P21.1 让空搜索先列最多三条当前仍可达的最近选择，再列去重后的主要命令。输入搜索词时才包含合适的次要命令。分发前仍须复核当前阶段。P21.2 缩小默认工作流范围，P21.3 复查命令、别名、入口和动作回放。

旧记录中 G 编号曾随清单变化。这里按 P21 查命令调整，现行闭环登记中的 G13 指向[权限修复](../permissions/reviewer.md)。

## G27 最近使用什么时候改变

原先仅在选择后检查可用性就更新 Recent，失败也会留痕。修复后，回车只创建待结算记录。

| 调用 | 写入 Recent 的条件 |
|---|---|
| 引擎命令 | 精确匹配 `queryID`，单条或批量的 `CommandResultSucceeded` 完成投影后只记一次 |
| TUI 本地动作 | 匹配单调提交标识，严格分发成功且原动作拥有者已应用 |
| 复制 | 还需对应剪贴板请求的原生成功结果 |

拒绝、失败、取消、缺失、过期、被替代或重复结算均不能新增记录。回放和异步 Hook 也不能替用户制造一次选择。

## 原始记录

| 阶段 | 原记录日期与取舍 | 固定版本 |
|---|---|---|
| G27 · G27 | 2026-07-28 · preserve | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/tui/g27-result-bound-command-recency.md) |
| P16 | 2026-07-23 | [契约](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/plans/p16-command-surface.md) |
| P21 | 2026-07-26 | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/runtime/p21-command-surface-simplification.md) |
