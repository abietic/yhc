# YHC 文档

**Status:** current
**Last verified:** 2026-12-23

> **Ownership:** 从手头的任务找到操作、实现、验证或历史依据。

第一次使用，从[本地检查与首次提问](guides/getting-started.md)开始。只想让 YHC 读代码，先[限制工具和权限](guides/permissions.md)，再核对[项目启用的扩展](guides/extensions.md)。已有报错，按[症状排查](guides/troubleshooting.md)。

| 你想做什么 | 入口 | 常用页面 |
|---|---|---|
| 运行 YHC 或接入脚本 | [使用指南](guides/README.md) | [选模型](guides/models.md) · [终端](guides/terminal.md) · [桌面](guides/desktop.md) · [exec](guides/exec.md) |
| 找到决定行为的代码 | [架构](architecture/README.md) | [源码地图](architecture/code-map.md) · [权限判定顺序](architecture/capabilities/permissions.md) · [会话恢复](architecture/state/sessions.md) |
| 提交改动或发布版本 | [贡献指南](contributing/README.md) | [验证提交](contributing/verification.md) · [复核评测](contributing/evaluation/README.md) · [发布审查](contributing/release.md) |
| 核实缺口与下一步 | [项目演进](migration/README.md) | [未解决的问题](migration/REMAINING.md) · [执行队列](migration/PLAN.md) · [对照研究](migration/reference/README.md) |
| 追溯一次改动 | [设计与交付](history/README.md) | [权限变更](history/permissions/settlement.md) · [模型切换](history/models/failover.md) · [桌面会话](history/desktop/workbench.md) |

## 同一个“恢复”，要找回什么

- **对话**　用 [`sessions list` 和 `resume`](guides/sessions.md) 选择项目与会话。只想查阅时也可以[只读打开历史](guides/desktop.md#重新打开旧会话)。
- **改动前的文件**　先用 [`/changes` 预览](guides/files.md#预览并恢复文件)。只对已捕获且符合条件的修改执行恢复。恢复对话不会回滚磁盘。
- **被中断任务的费用**　已开启计量记录时，用[新进程核账](guides/usage.md)。如果要在评测环境继续发出请求，先[核对捕获、恢复和预算](contributing/evaluation/README.md)。

[项目首页](../README.md) · [产品取舍](../PROJECT_DIRECTION.md) · [私密报告安全问题](../SECURITY.md)
