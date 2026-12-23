# ACP 会话、工具标识和回放类型

**Status:** historical
**Closed gaps:** G42, G43, G44, G45, G46
**Last verified:** 2026-12-23

> **Ownership:** 按客户端可见的差异追溯 P48 的五项修复和兼容影响。

[设计与交付](../README.md) · [当前实现](../../architecture/platform/acp-adapter.md)

[早期 ACP 适配](acp.md)接通了 SDK 与引擎。P48 复查的是接通后仍可能出现的五种分歧。每项都要比较成功响应以外的状态。

## P48.1 删除已关闭会话

同一连接可以切换项目。新建、加载、恢复、派生以及列表返回的行都可能提供规范根目录。关闭会话时保留这项观测，删除时仍在生命周期和活动注册表锁内拒绝活动目标。

| 进程见过的范围 | 非活动会话的处理 |
|---|---|
| 唯一根目录 | 只把对应记录目录交给 `session.DeleteSession` |
| 从未见过该 ID | 沿用规范化后的默认工作目录 |
| 同一 ID 出现在多个规范根 | 该进程内持续按冲突处理，`CodeSessionConflict` 只带会话 ID。两个目录的记录和附属文件都不动 |

成功或 `os.ErrNotExist` 才清除相符的单条观测。其他错误保留记录。这没有提供跨进程的全局发现能力。复查时对比删除前后文件字节，并覆盖活动目标、无效 ID 和注册并发。

## P48.2 一次计划审批只对应一次工具调用

`ExitPlanMode` 开始、首次选择、返回重选、绕过确认和唯一一次终态更新都用 `PermissionPromptRequest.ToolUseID` 作为 `toolCallId`。计划请求 ID、修订、摘要、目标和结算仍由引擎持有，交互共用同一个绝对截止时间。空白标识必须在读计划快照或发权限请求前失败。普通工具的回退逻辑保持原状。

## P48.3 看似 JSON 的输出仍是字符串

假设工具返回了四个字符 `null`。实时结果和加载回放都应保留字符串。接收端看到的字段应是下面的形式。

```json
{"rawOutput":"null"}
```

这是字段示意。`TestACPToolRawOutputRemainsStringAcrossLiveAndReplay` 还比较对象、数组、数字、布尔值、带引号的文本和空串。实时路径解开引擎已有的字符串编码，回放直接传递校验过的持久文本，不再猜类型。脱敏、`rawInput`、呈现、更新顺序、失败状态和异常记录拒绝均保持原样。曾依赖回放返回对象的客户端要改为读取字符串。

## P48.4 子进程环境沿用系统的键名语义

`CanonicalEnvironmentKey` 在 Windows 转大写，在其他系统保留原样。Windows 的 `Path` 与 `PATH` 应在构造管理器前触发 `environment_name_duplicate`。Unix 允许两者并存。指纹按规范键和精确值稳定编码，启动时用同一规则去除继承的重名项，保留获准输入的拼写与值。

原记录在非 Windows 主机实测了 Unix，并执行了纯函数的 Windows 分支。Windows 专用测试和交叉构建只证明能编译，没有在真实 Windows 进程或 Job Object 上验证。

## P48.5 撤下私有会话导入导出

`_session/export` 和 `_session/import` 返回普通 `MethodNotFound` 与空结果。测试先后对照 `Agent.sessions` 和项目树中的类型、权限与内容。请求不得构造引擎、注册会话或落盘。

没有保留兼容别名。公共会话操作、协商后的 Goal 方法、`_session/status` 与引擎脱敏展示用的 `ExportSession` 仍然独立。若要恢复被撤的方法，必须先解决其绕开会话处理边界的问题。

## 如何复查

```sh
go test ./server/acp -run '^(TestACPToolRawOutputRemainsStringAcrossLiveAndReplay|TestExtensionHandlerRemovedSessionMigrationMethodsReturnMethodNotFound)$' -count=1 -v
```

这条命令只复查字符串和已移除的方法。其余三项的独立验证在下表中。

## 原始记录

| 阶段 | 原记录日期与取舍 | 固定版本 |
|---|---|---|
| 设计 | 2026-08-07 | [设计](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/specs/2026-08-07-acp-boundary-remediation-design.md) |
| P48 | 2026-08-07 | [契约](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/plans/p48-acp-boundary-remediation.md) |
| P48.1 · G42 | 2026-08-07 · project-native | [实施](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/plans/2026-08-07-p48-1-acp-session-root-delete.md) · [实施原稿](https://github.com/abietic/yhc/blob/569fc0fbec4a445db97b56703d32668b48541922/docs/superpowers/plans/2026-08-07-p48-1-acp-session-root-delete.md) · [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/runtime/p48-1-acp-session-root-delete.md) · [验证](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/verification/p48-1-acp-session-root-delete.md) |
| P48.2 · G43 | 2026-08-07 · preserve | [实施](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/plans/2026-08-07-p48-2-acp-plan-tool-identity.md) · [实施原稿](https://github.com/abietic/yhc/blob/569fc0fbec4a445db97b56703d32668b48541922/docs/superpowers/plans/2026-08-07-p48-2-acp-plan-tool-identity.md) · [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/runtime/p48-2-acp-plan-tool-identity.md) · [验证](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/verification/p48-2-acp-plan-tool-identity.md) |
| P48.3 · G44 | 2026-08-07 · preserve | [实施](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/plans/2026-08-07-p48-3-acp-string-raw-output.md) · [实施原稿](https://github.com/abietic/yhc/blob/569fc0fbec4a445db97b56703d32668b48541922/docs/superpowers/plans/2026-08-07-p48-3-acp-string-raw-output.md) · [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/runtime/p48-3-acp-string-raw-output.md) · [验证](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/verification/p48-3-acp-string-raw-output.md) |
| P48.4 · G45 | 2026-08-07 · adapt | [实施](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/plans/2026-08-07-p48-4-mcp-environment-identity.md) · [实施原稿](https://github.com/abietic/yhc/blob/569fc0fbec4a445db97b56703d32668b48541922/docs/superpowers/plans/2026-08-07-p48-4-mcp-environment-identity.md) · [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/runtime/p48-4-mcp-environment-identity.md) · [验证](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/verification/p48-4-mcp-environment-identity.md) |
| P48.5 · G46 | 2026-08-07 · reject | [实施](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/plans/2026-08-07-p48-5-remove-private-session-migration.md) · [实施原稿](https://github.com/abietic/yhc/blob/569fc0fbec4a445db97b56703d32668b48541922/docs/superpowers/plans/2026-08-07-p48-5-remove-private-session-migration.md) · [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/runtime/p48-5-remove-private-session-migration.md) · [验证](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/verification/p48-5-remove-private-session-migration.md) |
