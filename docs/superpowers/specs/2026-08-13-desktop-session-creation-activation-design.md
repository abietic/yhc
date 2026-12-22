# 新建会话的激活顺序

**Status:** active-plan
**Accepted:** 2026-08-13
**Parent product contract:**
[`2026-08-13-yhc-desktop-workbench-forward-port-design.md`](2026-08-13-yhc-desktop-workbench-forward-port-design.md)

> **Ownership:** 服务器已返回会话标识，为什么窗口仍停留在旧对话？怎样防止较慢的请求抢回焦点？

[设计说明](README.md) · [核对当前执行队列](../../migration/PLAN.md) · [当前文档 · 工作台](../../architecture/desktop-workbench.md)

**创建成功就切换，加载结束不再切换。** 这条约定只适用于新建会话。打开已保存的会话时，查看历史和首次发送仍是两个步骤。

[实施记录与测试](../plans/2026-08-13-desktop-session-creation-activation.md) · [工作台操作](../../guides/desktop-workbench.md#新建后还在加载) · [评审时的完整设计](https://github.com/abietic/yhc/blob/96ec6b0e306b5c0f56291d4204ca5a22d15a97cf/docs/superpowers/specs/2026-08-13-desktop-session-creation-activation-design.md)

## 问题背景

当时，服务端已经返回新会话 A 的标识和工作区名称，窗口却要等消息、快照、执行设置和事件流就绪才切换。请求一慢，看起来就像选目录没有生效。如果用户在等待期间又选了 B，A 最后返回时还会抢回焦点。

## 设计决定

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

窗口在收到会话标识后立即切换。用户接下来可以离开 A。后台请求只更新它所属的会话，不替用户再次选择。

## 状态与交互约定

- 从打开目录选择器起到创建和加载结束，界面显示创建中，禁止并发新建。忙碌状态只保留在当前窗口，成功、取消和失败后都要解除。
- 未取得标识前取消或创建失败，保留原会话。需要配置模型时沿用已有提示。已取得标识后加载不全，保留新会话和工作区名称，在对应会话里提示。
- 看见新名称只说明选中项已经切换。此时输入框可能仍不可用，能否发送取决于该会话的加载和执行状态。

## 可复现的回归依据

[定向测试](../../../desktop/test/session_creation.test.mjs)控制详情何时返回，无需猜测延迟。测试先确认 A 已选中，再模拟用户改选 B，最后放行 A 的详情请求并核对选中项仍为 B。实机还要核对工作区名称、连续点击、消息展示和历史记录的首次发送。

## 回退与结论范围

该方案只改渲染进程的调用顺序。回退时恢复原顺序，不迁移数据，也不改变服务协议、模型调用、会话租约或历史写入方式。原定本地包验收不涵盖签名、公证和分发。
