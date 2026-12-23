# 工作台移植与新建会话的激活顺序

**Status:** historical
**Last verified:** 2026-12-23

> **Ownership:** 说明桌面会话的只读打开、首次发送与创建后选择，区分当时的测试包和合并证据。

[设计与交付](../README.md) · [当前实现](../../architecture/desktop/README.md)

## 交付结果

Electron 负责窗口，页面只传工作区句柄，本机 app-server 把会话和交互接到同一个 `QueryEngine`。打开已有会话先读历史，首次发送才接续。工作台同时加入受限 Markdown、Activity 摘要和处理权限、提问、计划审批与重复工具调用的卡片。

## 新建会话何时切换

创建成功取得 ID 就选中新会话。后到的详情只更新该会话，不能重新夺走焦点。下图中 A 的详情在用户改选 B 之后才返回。

```mermaid
sequenceDiagram
    accTitle: 先选中新会话，后来返回的详情只更新它自己
    accDescr: 服务端返回 A 的标识后，工作台立即选中 A。用户在加载期间改选 B。A 的详情返回后，选中项仍为 B。
    participant U as 用户
    participant W as 工作台
    participant S as 本机服务
    U->>W: 新建会话
    W->>S: 请求创建 A
    S-->>W: A 的标识与工作区名称
    Note over W: 选中 A
    W->>S: 加载 A 的详情
    U->>W: 改选 B
    S-->>W: A 的详情
    Note over W: 更新 A，仍选中 B
```

## 状态与交互约定

- 从打开目录选择器起到创建和加载结束，界面显示创建中，禁止并发新建。忙碌状态只保留在当前窗口，成功、取消和失败后都要解除。
- 未取得标识前取消或创建失败，保留原会话。需要配置模型时沿用已有提示。已取得标识后加载不全，保留新会话和工作区名称，在对应会话里提示。
- 看见新名称只说明选中项已经切换。此时输入框可能仍不可用，能否发送取决于该会话的加载和执行状态。

## 可复现的回归依据

[定向测试](../../../desktop/test/session_creation.test.mjs)控制详情何时返回，无需猜测延迟。测试先确认 A 已选中，再模拟用户改选 B，最后放行 A 的详情请求并核对选中项仍为 B。实机还要核对工作区名称、连续点击、消息展示和历史记录的首次发送。

回退只影响渲染进程调用顺序，不迁移会话，也不改协议、租约或模型调用。复查原边界见[移植计划](../../migration/plans/desktop-port.md)和[创建后激活](../../migration/plans/desktop-activation.md)。

## 哪些结果有记录

| 证据 | 覆盖范围 | 还不能确认什么 |
|---|---|---|
| 8 月 13 日的 Go 定向测试 | 会话准入、历史读取、交互路由、工作区句柄、DeepSeek 的 Anthropic 兼容工具格式 | 其他提供方端点和任意工具格式的兼容性 |
| 同次 Node 测试 | 渲染状态、Markdown 安全性、Activity、交互、宿主生命周期、路由、提供方配置和布局 | 新打包应用里的实际操作 |
| [当时的本地包记录](https://github.com/abietic/yhc/blob/82c325951c6caed154d02f8877e102a1160b4983/docs/migration/history/2026-08-13-desktop-workbench-forward-port.md) | 在未签名测试包上检查了启动、会话选择、只读重开历史、首次发送激活和真实模型回复显示 | 没有单列[加载尚未完成时切到另一会话](../../migration/plans/desktop-activation.md)的操作结果 |
| [PR #14](https://github.com/abietic/yhc/pull/14) | 正文记载了提交后检查、132 项桌面测试、macOS arm64 目录包和 ad-hoc 签名。合并记录确认工作台和新建会话修复已于 8 月 26 日合入（UTC+8） | 正文仍写着草稿和最终实机验收待完成。不能把两个包视作同一产物，也不能由合并状态推断实机结果 |

上述记录均未证明通过 Developer ID 签名、公证或分发验收。追溯当次远端 CI 请查 PR 的检查记录。复核今天的版本，查看[工作台操作](../../guides/desktop.md)、[激活顺序](../../architecture/desktop/README.md#新建会话何时切换)和[打包验收](../../contributing/desktop-packaging.md)。

## 原始记录

| 阶段 | 原记录日期与取舍 | 固定版本 |
|---|---|---|
| 工作台移植 | 2026-08-13 · adapt | [设计](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/specs/2026-08-13-yhc-desktop-workbench-forward-port-design.md) · [设计原稿](https://github.com/abietic/yhc/blob/96ec6b0e306b5c0f56291d4204ca5a22d15a97cf/docs/superpowers/specs/2026-08-13-yhc-desktop-workbench-forward-port-design.md) · [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/2026-08-13-desktop-workbench-forward-port.md) · [交付初稿](https://github.com/abietic/yhc/blob/82c325951c6caed154d02f8877e102a1160b4983/docs/migration/history/2026-08-13-desktop-workbench-forward-port.md) |
| 创建与激活 | 2026-08-13 | [设计](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/specs/2026-08-13-desktop-session-creation-activation-design.md) · [设计原稿](https://github.com/abietic/yhc/blob/96ec6b0e306b5c0f56291d4204ca5a22d15a97cf/docs/superpowers/specs/2026-08-13-desktop-session-creation-activation-design.md) |
