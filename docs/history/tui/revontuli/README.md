# Revontuli 视觉样稿与评审结果

**Status:** reference-snapshot
**Last verified:** 2026-07-24

> **Ownership:** 保留 P19 配色、动效和角色的原始视觉对照，标出未直接采用的细节。

[设计与交付](../../README.md) · [P19 与 P40 的交付范围](../theme.md) · [当前视觉规则](../../../architecture/tui/visual-design.md)

这些是 2026-07-24 评审过的 HTML 提案。将 `demo/` 和其中的 `assets/` 一起保存在本地，用浏览器打开[样稿首页](demo/index.html)。浏览器启用减少动态效果后，流式示例直接显示完整回复，角色保持静止。聚焦角色后按 Enter 或空格可切换庆祝姿态。不能运行 HTML 时，按下表阅读设计取舍。

| 页面 | 观察什么 | 当时如何处理 |
|---|---|---|
| [组件](demo/components.html) | 模式边框、输入折行、粘贴与多行消息 | 保留现有布局和真实块光标，不为装饰改变输入语义 |
| [动效](demo/dynamics.html) | 加载、流式输出和层叠 | 复用原节拍与渲染缓存，保留减少动态效果路径。通知到期另验 |
| [角色](demo/mascot.html) | 角色轮廓、表情和留白 | HTML 会铺满背景。终端脸部用默认背景留白，没有固定的脸部色值 |
| [主题](demo/themes.html) | 深浅色切换与色板 | 全部组件和旧缓存都要响应切换。显式运行时选择在本进程内优先 |

## 为什么浅色样稿不能直接照搬

原 Daybreak 方案在指定 `bg0` 上的六个强调色都低于目标 4.5∶1。teal 为 3.12∶1，sky 为 3.27∶1，violet 为 4.21∶1，success 为 3.07∶1，warning 为 4.24∶1，error 为 4.27∶1。后来按修订色板检查。真实终端的整体背景由用户掌握，色板测试无法证明所有终端上的对比度。

可配置状态行、窗口预热和调试浮层不在这次视觉交付内。逐项规格、原始色值与评审意见见[固定版本的设计说明](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/plans/p19-tui-revontuli-design/README.md)。
