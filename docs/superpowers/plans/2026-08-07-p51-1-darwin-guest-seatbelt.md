# P51.1 在 macOS 上隔离模型发起的 Bash

**Status:** historical
**Completed:** 2026-08-08
**Created:** 2026-08-07
**Source snapshot:** `origin/master` at
`6ae2573aa3854a514fe550248b316921fa9a2984`
**Adoption:** `project-native`

> **Ownership:** 保留 P51.1 当时的实现取舍与复核方法。

[实施记录](README.md) · [Darwin 进程隔离与 Auto 权限](../specs/2026-08-07-darwin-sandbox-auto-permission-design.md#交付顺序) · [当前文档 · 进程隔离](../../guides/permissions-and-safety.md)

在 Darwin 的 amd64 和 arm64 上，为模型 Bash 绑定 Seatbelt 限制，把工作区内写入、后台子进程、持久 Shell 与取消纳入同一生命周期。

## 如何复核

在真实宿主上分别验证允许写入和越界写入，再核对后台进程与取消。其他平台或仅生成策略文本的测试不能证明内核已执行限制。

[交付档案](../../migration/history/runtime/p51-1-darwin-guest-seatbelt.md) · [验证记录](../../migration/verification/p51-1-darwin-guest-seatbelt.md) · [原始任务清单](https://github.com/abietic/yhc/blob/569fc0fbec4a445db97b56703d32668b48541922/docs/superpowers/plans/2026-08-07-p51-1-darwin-guest-seatbelt.md)
