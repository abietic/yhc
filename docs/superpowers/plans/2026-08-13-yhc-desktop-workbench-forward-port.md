# 将 Desktop 工作台移植到公开代码树

**Status:** active-plan
**Created:** 2026-08-13
**评审时状态**　Active · 实现完成，提交与实机另验。

> **Ownership:** 公开代码树中的工作台移植顺序及分层验收条件。

[实施记录](README.md) · [Desktop 工作台的移植边界](../specs/2026-08-13-yhc-desktop-workbench-forward-port-design.md) · [当前文档 · 工作台](../../architecture/desktop-workbench.md) · [当前执行队列](../../migration/PLAN.md)

移植把 Electron 和 Web UI 接到现有的 `QueryEngine`。[PR #14](https://github.com/abietic/yhc/pull/14) 已合并。要核对当时测到了什么，查[工作台交付档案](../../migration/history/2026-08-13-desktop-workbench-forward-port.md#交付结果)。新建会话在慢加载时会不会抢回焦点，另查[激活顺序的复核方法](2026-08-13-desktop-session-creation-activation.md)。

## 评审时的验收条件

| 移植顺序 | 需要保留的行为 | 什么情况要停下来 |
|---|---|---|
| 1. 统一交互和历史读取 | 运行时给出带类型的交互与受限的记录页，TUI 和 ACP 继续使用原有契约 | 共享逻辑回归时先隔离桌面入口，回退引入问题的改动 |
| 2. 接入本机服务 | Go 子进程生成访问凭据，Electron 主进程保管，页面通过受限操作和工作区句柄请求服务 | 页面能拿到本机路径或服务凭据时停止交付 |
| 3. 分开查看历史和继续对话 | 浏览不创建运行时，首次发送才接续。旧格式需确认原写入进程已停止，显式导入后再核对目标 | 无法确认目标或导入结果时保留只读浏览，禁止直接续写旧记录 |
| 4. 接入 Web UI 与 Electron | 展示安全的 Markdown、Activity 和 Changes，用对应卡片处理提问、权限和计划审批 | 打包后交互失败，修复并重新打包复测 |
| 5. 核对来源与依赖 | 逐项审查公开代码、Node 依赖、完整性、漏洞与许可，保留第三方声明 | 审查有缺口时不宣称具备发布条件 |
| 6. 核对提交和包 | 分别记录本地验证、远端检查、打包、实机结果和分发资格 | 单元测试通过不能替代实机验收，签名与公证另查 |

## 如何复核

从[历史读取测试](../../../server/appserver/durable_sessions_test.go)和[首次发送测试](../../../server/appserver/attach_turn_test.go)入手。在仓库根目录运行，分别确认浏览未持有会话租约、重复接续请求复用回执。

```sh
scripts/go-cache go test ./server/appserver -run '^(TestDurableHistoryNeverAcquiresLeaseOrCreatesLiveRuntime|TestAttachTurnCoalescesAndReplaysReceipt)$' -count=1 -v
```

确认两项都有 `PASS` 后，再按[桌面验收](../../contributing/desktop-packaging.md)核对目标平台。原方案只允许移植已审阅的行为、源码与许可材料，禁止带入私有 Git 历史。

[原始任务清单](https://github.com/abietic/yhc/blob/96ec6b0e306b5c0f56291d4204ca5a22d15a97cf/docs/superpowers/plans/2026-08-13-yhc-desktop-workbench-forward-port.md)
