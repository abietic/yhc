# 最初的终端交互对照

**Status:** historical
**Last verified:** 2026-12-23

> **Ownership:** 把九份界面研究按用户动作合并，保留原始差距和今天的复查入口。

[设计与交付](../README.md) · [当前实现](../../architecture/tui/README.md)

这些是 2026-07-11 留下的对照维度。旧实现图把参考行为、当时差距、拟修改的文件和验收条件写在一起。今天先沿一条用户路径定位现行实现，再按编号回到同一项的原始对照。

| 原编号 | 在界面上做什么 | 比较依据 |
|---|---|---|
| 01 布局 | 从欢迎页进入第一条对话，再缩窄窗口 | [内容区、底栏与断点](../../architecture/tui/layout.md)能否容纳必要控件 |
| 02 消息 | 提交多行文本，在回答期间翻阅历史 | [事件与快照](../../architecture/tui/events.md)中哪些变化只影响当前消息 |
| 03 工具 | 跟随一次调用直到返回或取消 | [活动与权限](../../architecture/tui/activity-and-permissions.md)能否分辨开始、进展与结果 |
| 04 输入 | 切换普通输入、斜杠命令和 Shell 模式后提交 | [输入框](../../architecture/tui/composer.md)在哪一步保留或清除草稿 |
| 05 确认 | 在非当前线程收到审批，切过去选择后返回 | [交互](../../architecture/tui/activity-and-permissions.md)是否仍归属于原请求，授权另看引擎 |
| 06 动效 | 在等待、执行与完成之间切换，打开减少动态效果 | [辅助功能](../../architecture/tui/accessibility.md)下能否依靠文字区分状态 |
| 07 状态 | 缩窄窗口再切换运行状态 | [布局](../../architecture/tui/layout.md)中哪些信息可省略，哪些需要一直可见 |
| 08 会话 | 从列表选中旧记录，比较预览和恢复 | [会话选择](../../architecture/tui/session-picker.md)如何处理不可用条目 |
| 09 样式 | 切换主题并在无颜色环境复查 | [视觉规则](../../architecture/tui/visual-design.md)是否保持对齐，提示是否依赖颜色 |

当时实测范围见 [M0–M7](first-release.md)。下表保留每项原设计的组件、样例和验收任务。

## 原始记录

| 阶段 | 原记录日期与取舍 | 固定版本 |
|---|---|---|
| 01 · 布局 | 2026-07-11 | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/tui/implementation-maps/01-layout.md) |
| 02 · 消息 | 2026-07-11 | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/tui/implementation-maps/02-messages.md) |
| 03 · 工具 | 2026-07-11 | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/tui/implementation-maps/03-tools.md) |
| 04 · 输入与命令 | 2026-07-11 | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/tui/implementation-maps/04-input.md) |
| 05 · 权限 | 2026-07-14 | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/tui/implementation-maps/05-permissions.md) |
| 06 · 加载与进度 | 2026-07-11 | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/tui/implementation-maps/06-spinner.md) |
| 07 · 状态栏 | 2026-07-11 | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/tui/implementation-maps/07-status.md) |
| 08 · 会话与任务 | 2026-07-11 | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/tui/implementation-maps/08-sessions.md) |
| 09 · 样式与主题 | 2026-07-11 | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/tui/implementation-maps/09-styling.md) |
