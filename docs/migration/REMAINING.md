# 已复现的行为缺口

**Status:** gap-inventory

**Last verified:** 2026-12-20

> **Ownership:** 记录尚未解决的场景、用户影响与复查路径。

用问题编号追踪仍能复现的场景。已关闭的问题请查[交付档案](history/README.md)，是否启动新工作请查[执行队列](PLAN.md)。复查时请同时看当前代码与对应平台的测试，旧版验证范围以链接中的记录为准。

## Verified Current-Implementation Gaps

| ID | 会遇到什么 | 已覆盖的范围 | 状态 |
|---|---|---|---|
| G2 | `/rewind` 无法回滚整个工作区 | [`/changes`](../guides/terminal-context.md#预览并恢复文件) 能预览并有条件地恢复已捕获的修改。[P39 的契约](plans/p39-workspace-recovery-contract.md)与[验证结果](history/runtime/p39-0-workspace-recovery-contract.md)没有交付通用回滚命令。另见[命令注册](../architecture/capabilities/commands.md) | 尚未采纳下一步 |
| G14 | 分离的审核器只能提供建议，不能直接放行工具 | [权限决策](../architecture/capabilities/permissions.md)仍保留原有分类与授权路径。缺少有代表性的非零工作负载、延迟、人工对照与版本化样本，见[启用评估](verification/p22-enforcement-promotion-readiness.md) | P44 暂缓 |
| G28 | 一种子进程受限，不能据此推断所有宿主进程都受限 | [进程类别与约束](../architecture/platform/runtime-services.md)按 Guest Bash、shell hooks 和 stdio MCP 分开。下方列出复查环境 | 尚未采纳下一步 |

### 复查 G28

- 在 macOS 分别检查 [Seatbelt 约束](verification/p51-1-darwin-guest-seatbelt.md)和[自动执行的准入条件](verification/p51-2-auto-containment-admission.md)。普通自动批准的条件不能替代高风险调用所需的当次确认。
- 在 Linux 检查 [bubblewrap 的挂载、命名空间与拒绝路径](verification/p51-3-linux-guest-bubblewrap.md)。这组证据只覆盖经确认的调用。隔离缺失或变化时，应在启动前拒绝，不能向无隔离的执行路径重试。
- 核对 [P42 范围](plans/p42-host-execution-containment.md)与[当时的审查](reference/runtime/host-execution-containment-audit.md)。继承的环境凭据、hooks 与 stdio MCP、内存与文件描述符及进程数硬限制、Linux 上尚不存在的受保护路径都需要单独判断。整体状态仍是 `degraded`。

## 何时登记，何时关闭

登记时写清入口、复现步骤、预期与实际结果、影响、生产调用和负向测试。把推断单列，先不分配 P 编号或优先级。

关闭前确认所有受影响的入口已接入，必要的回归、竞争、回放、PTY、性能或端到端检查均通过。同步变动的[实现文档](../architecture/README.md)、[快照](STATUS.md)和参考映射，运行对应检查。结论归入[交付档案](history/README.md)，从本页移除已解决条目。
