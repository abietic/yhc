# 创建会话后立即切换到新会话

**Status:** active-plan
**评审时状态**　Active · 定向检查完成，实机另验。

> **Ownership:** 创建请求、窗口激活和后台加载的先后顺序。

[实施记录](README.md) · [新建会话的激活顺序](../specs/2026-08-13-desktop-session-creation-activation-design.md) · [当前文档 · 工作台](../../architecture/desktop-workbench.md) · [当前执行队列](../../migration/PLAN.md)

**定向测试通过，慢加载时的实机表现仍缺单独记录。** [PR #14](https://github.com/abietic/yhc/pull/14) 合入了这次修复。[工作台交付档案](../../migration/history/2026-08-13-desktop-workbench-forward-port.md#交付结果)记载了本地包的会话切换，但没有说明是否让旧请求在切换后才返回。

## 评审时的验收条件

新建 A，等服务端返回会话标识，暂不返回详情。此时应已选中 A。接着手动选中 B，再让 A 加载完成。**最后仍应选中 B**。只截取 A 首次出现的画面，无法判断后续是否发生了第二次切换。

| 改变的条件 | 应看到的结果 |
|---|---|
| 目录选择器仍开着，再次请求新建 | 复用正在进行的操作，不再打开选择器 |
| 取消选择，或创建未返回会话就失败 | 保持原选择，解除创建中的状态 |
| 已返回 A，读取历史失败 | 保留 A 的标识，把加载问题记在 A 上，避免重复创建 |

## 怎样复核

在仓库根目录用 Node.js 运行以下测试，无需启动 Electron 或配置模型。

```sh
node --test desktop/test/session_creation.test.mjs desktop/test/onboarding_structure.test.mjs
```

- [顺序测试](../../../desktop/test/session_creation.test.mjs)控制 Promise 的完成时机，断言切换前后的选中项、创建次数和失败后能否重试。
- [接入检查](../../../desktop/test/onboarding_structure.test.mjs)读取渲染代码，核对 `SESSION_SELECT` 出现在加载之前。实际调用见[新建会话的顺序](../../architecture/desktop-workbench.md#新建会话何时切换)。

要记录实机结果，按[打包验收](../../contributing/desktop-packaging.md)标出应用版本、平台和签名状态。在新包里核对工作区名称、连续点击、Markdown 发送与展示、Activity、Changes 和只读历史。若无法控制加载时机，单列慢加载场景为未验证。

[原始任务清单](https://github.com/abietic/yhc/blob/96ec6b0e306b5c0f56291d4204ca5a22d15a97cf/docs/superpowers/plans/2026-08-13-desktop-session-creation-activation.md)
