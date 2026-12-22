# P51.2 依据隔离证据决定 Auto 能否放行

**Status:** historical
**Completed:** 2026-08-19
**Created:** 2026-08-07
**Source snapshot:** `origin/master` at
`de74294b29f40d19bfd0e37f09889bd6f8037d90`
**Adoption:** `project-native`

> **Ownership:** 保留 P51.2 当时的实现取舍与复核方法。

[实施记录](README.md) · [Darwin 进程隔离与 Auto 权限](../specs/2026-08-07-darwin-sandbox-auto-permission-design.md#auto-模式的放行条件) · [当前文档 · 进程隔离](../../guides/permissions-and-safety.md)

P51.2 只允许 Auto 在 `QueryEngine` 把本次 Bash 调用绑定到完整的 Darwin Guest 隔离证明后，省去常规确认。命中高风险字面目标规则的 `rm` 或 `rmdir` 仍须实时询问，只有当次 `AllowOnce` 可以放行。

关键命令和入口处理后来以 [P51.2 Core 契约](../../migration/plans/p51-2-auto-containment-admission.md)为准。

## 如何复核

替换动作或移除隔离证明后，再核对授权结果。该阶段仅完成核心处理，Desktop 展示在当时仍延期。

[交付档案](../../migration/history/runtime/p51-2-auto-containment-admission.md) · [验证记录](../../migration/verification/p51-2-auto-containment-admission.md) · [原始任务清单](https://github.com/abietic/yhc/blob/569fc0fbec4a445db97b56703d32668b48541922/docs/superpowers/plans/2026-08-07-p51-2-auto-containment-admission.md)
