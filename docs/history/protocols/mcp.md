# 独立 MCP 服务与项目工具的两种边界

**Status:** historical
**Closed gaps:** G3, G5
**Last verified:** 2026-12-23

> **Ownership:** 区分 P28 的启动授权与 P33 的连接代次，保留重连中旧授权的处理顺序。

[设计与交付](../README.md) · [当前实现](../../architecture/capabilities/mcp.md)

独立服务对外提供工具。项目配置的 MCP 连接向引擎贡献工具。排查一次调用时，先确定它经过哪个入口。

## P28.H0 独立服务在启动前判定模式

`server/mcp.Serve` 在入口读取一次 `MCP_PERMISSION_MODE`。空值和精确的 `open` 沿用开放模式，小写 `strict` 选择只读策略。其他值，包括带空白或大小写不同的拼法，在默认工具注册、Hook 或传输启动前返回配置错误。这里保留独立装配，不经过 QueryEngine 的普通授权流程。

## P33.1 重连不能借用旧连接的批准

每个成功连接有管理器代次、客户端代次和注册表所有者。首次连接完整发布一次。`tools/list_changed` 批量替换整组，允许有效空集。重连准备新代次后才替换旧项。断开、异常关闭、刷新失败、冲突和过时代次只移除受影响的一组。

| 发生替换的时机 | 旧调用应怎样结束 |
|---|---|
| 取得执行租约前 | 拒绝旧权限代次 |
| 已获租约，未分发 | 替换等待分发或取消 |
| 已经分发 | 使用捕获的 `MCPToolCallTarget` 一次，或因原会话已关闭而失败，不能改投新连接 |

复核时要同时观察注册表内容和两个服务端实际收到的调用。只看到工具名相同不足以判断身份。ACP 组合安装还要遵守[全部准备后一次发布](acp.md#p235-会话何时能看到-mcp-工具)和进程树清理要求。

## 原始记录

| 阶段 | 原记录日期与取舍 | 固定版本 |
|---|---|---|
| P28.H0 · G3 | 2026-07-26 | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/runtime/p28-h0-standalone-mcp-permission-policy.md) |
| P33 | 2026-07-31 · adapt | [契约](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/plans/p33-mcp-live-tool-generation.md) |
| P33.1 · G5 | 2026-07-31 | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/runtime/p33-1-mcp-live-tool-generation.md) · [验证](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/verification/p33-1-mcp-live-tool-generation.md) |
