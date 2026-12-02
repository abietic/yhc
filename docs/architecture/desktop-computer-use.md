# YHC Desktop 如何在后台操作网页和原生窗口

**Status:** current
**Last verified:** 2026-12-02

> **Ownership:** 本文说明 Desktop 对话绑定的操作目标、前台输入焦点、人工接管和进程回收。连接步骤见[已登录 Chrome 与本地预览](../guides/chrome-extension-sessions.md)。

在编辑器里打字时，你可以让 Agent 在已登录的 Chrome 标签页上点一个按钮。Playwright 把动作发给受控标签，macOS 上的 YHC 浮窗另外读取该标签的画面。日常工作能继续的原因是网页操作有自己的目标，显示浮窗时也不会激活它。首次扩展授权和你主动接管页面时仍需与界面交互。

## 三个入口分别操作什么

| 对话入口 | Agent 操作的目标 | 人在哪里看、在哪里操作 |
| --- | --- | --- |
| **Use Chrome** | 微软 Playwright 扩展连接所选 Chrome Profile，沿用现有登录态。Agent 在扩展管理的标签组里操作。 | macOS 浮窗观看当前受控网页。接管后在真实 Chrome 标签页操作。 |
| **Open preview** | YHC 启动独立 Chromium，在新上下文中访问指定的本机 HTTP 来源。Agent 可观察控件、输入、点击，并在观察到的画布内拖动。 | macOS 以无头模式运行 Chromium，接管后可直接在放大的浮窗中输入。Linux 使用独立的可见浏览器窗口。 |
| **Use TextEdit** | macOS 14 及以上，绑定已在系统 TextEdit 独立窗口打开的 UTF-8 `.txt` 文件，上限 64 KiB。Agent 可读取和追加文本。 | 浮窗展示所选窗口。暂停后在 TextEdit 中编辑，需要写入磁盘时由用户保存。 |

Desktop 主进程负责选取 Profile 或文档。App Server 只接受带 Desktop bearer 凭据的连接请求，每个对话一次绑定一个目标。新连接须等当前模型回合结束，**Disconnect** 在回合中也可使用。项目 `.mcp.json` 里的 `existing-tabs` 是另一个入口，本页的对话按钮和浮窗属于 Desktop 创建的连接。[主进程 IPC](../../desktop/main.cjs) · [`Server.handleChatBrowser` 与驱动配置](../../server/appserver/chat_browser.go) · [项目 MCP 配置](../guides/chrome-extension-sessions.md#连接工作-profile)

## 为什么浮窗不会抢键盘

**已登录 Chrome** 用 `--extension --background` 连接。在 macOS 上，Playwright MCP 进程加载页面钩子，以目标 5 fps 接收当前受控 HTTP(S) 页面的 JPEG 帧，并尝试叠加操作指针。切换受控页面或发生主文档导航后，旧帧失效。没有唯一可预览的页面时，浮窗清空画面。这个入口从网页取帧，无需 macOS 屏幕录制权限。[取帧和页面身份 `ChromePreview`](../../desktop/browser-use/chrome-preview.cjs) · [浮窗渲染](../../desktop/floating-preview/view.js)

在 macOS 上，如果 Agent 从共享标签 A 切到共享标签 B，浮窗随新画面显示 B 的来源和路径，可见的工作台面板每秒刷新一次。目标被撤销或无法唯一确定时，两处在各自下次刷新时清除旧目标。查询参数和片段不进入地址标签。其他平台的工作台显示首次选中的页面。[面板状态投影](../../internal/webui/assets/chat_browser.mjs) · [Chrome 当前页与取帧](../../desktop/browser-use/chrome-preview.cjs)

**TextEdit** 才需要 macOS 辅助功能与屏幕录制权限。Swift helper 用辅助功能定位绑定窗口的编辑控件，按上一次读取的文本版本追加，再从编辑器读回结果。ScreenCaptureKit 按窗口 ID 和进程匹配同一个窗口，采集画面时关闭音频。窗口被替换或文件身份改变后，需要重新共享。[窗口绑定、追加与取帧 `TextEditWindow`](../../desktop/native-use/TextEditWindow.swift) · [暂停与版本检查 `TextEditSession`](../../desktop/native-use/textedit-server.cjs)

macOS 上，观看中的浮窗以 `focusable: false` 创建，通过 `showInactive()` 展示。只有隔离预览在用户明确接管后才把键盘交给浮窗。关闭浮窗只隐藏画面，切换对话会收起旧浮窗；这两种操作都保留原有连接。[浮窗焦点与 IPC `createFloatingPreview`](../../desktop/floating_preview.cjs) · [隔离页面与输入 `BrowserUseSession`](../../desktop/browser-use/lib.cjs)

## 已登录 Chrome 如何交还控制权

例如，Agent 已读到「提交」按钮，你接管同一标签修改表单后再归还。如果按旧观察直接点击，操作的可能是已修改的表单。YHC 为每次交接递增控制版本（`epoch`）。旧回合准备的调用会被拒绝，新回合必须取得成功的页面快照，后续动作才会放行。

```mermaid
sequenceDiagram
    accTitle: macOS 已登录 Chrome 的接管与归还
    accDescr: 接管先停止接受新的工具调用，等在途调用结束后由用户操作。归还时检查页面身份，Agent 重新观察后才可点击。
    participant U as 用户
    participant D as Desktop 工作台
    participant G as App Server 与 MCP 客户端
    participant C as 已授权的 Chrome 标签
    U->>D: Take over
    D->>G: 收起浮窗，按当前控制版本请求暂停
    G->>G: 拒绝新调用，等已派发调用结束
    G-->>D: paused
    U->>C: 在原标签修改表单
    U->>D: Return control
    D->>G: 按暂停版本请求归还
    G->>C: 核对接管时记录的 Page 身份
    G-->>D: 就绪，恢复只读浮窗
    G->>C: 放行新回合的 browser_snapshot
    C-->>G: 快照成功
    G->>C: 放行后续网页动作
```

- **等待接管。** 有工具调用尚未返回时，面板处于 `pausing`。面板确认 `paused` 后再手工操作。如果已派发调用的结果无法确定，连接转为 `unavailable`；先核实页面结果，再断开并重连。[调用完成与错误处理 `MCPToolCallTarget.CallTool`](../../engine/mcp/sdk_client.go)
- **核对目标。** macOS 浮窗连接用 Playwright `Page` 对象的私有 ID 校验归还。同一标签内导航可保留身份，关闭后新开相同 URL 会产生新身份。如果当前目标变了，工作台会提示恢复接管时的原标签，并在能识别地址时给出它当时的来源和路径。若原标签已关闭，需重新连接。[页面匹配回归](../../desktop/test/chrome_preview.test.mjs)
- **重新观察。** 归还后，只有本次版本内成功的 `browser_snapshot` 才能解锁其他工具。浮窗已经显示新画面，或一次快照返回了业务错误，都不足以解锁。这个检查只约束该连接的 MCP 调用。[准入检查 `ToolCallGate`](../../engine/mcp/tool_gate.go) · [对话接管测试](../../server/appserver/chat_browser_handoff_test.go)

## 断开、撤权和异常退出

**Use Chrome 的连接和授权有不同的寿命。** 工作台 **Disconnect** 取消待完成的握手或断开当前对话的 MCP 客户端，保留日常 Chrome 及登录态。微软扩展的 **Allow** 授予客户端浏览器级访问能力，覆盖标签、登录会话和 Cookie，并可能允许之后免提示重连。选择任务标签决定本次操作范围。需要撤销后续重连能力时，按扩展的客户端管理流程处理。[扩展授权与撤销步骤](../guides/chrome-extension-sessions.md#在当前-desktop-对话连接)

**Open preview 的 Chromium 由 YHC 创建并回收。** 隔离浏览器有独立守护进程，驱动退出导致 IPC 断开时，它会等待已开始的启动操作，再终止自己启动的 Chromium。Desktop 启动后端时传入 `--exit-on-stdin-close`，宿主退出关闭管道后，后端进入关停流程。MCP stdio 释放所拥有的进程树，成功关闭后触发该连接私有目录的清理。[隔离进程所有者](../../desktop/browser-use/chromium-owner.cjs) · [后端宿主生命周期 `runServeApp`](../../cmd/yhc/cmd/serve_app.go) · [传输关闭 `stdioProcessTransport.Close`](../../engine/mcp/stdio_transport.go)

## 如何验证改动

在仓库根目录安装好 Desktop 开发依赖后，可分别检查后端接管顺序、浮窗焦点策略和隔离驱动断连。这些测试使用受控替身。实际按键和系统焦点由打包版验收中的原生前台编辑器核对。

```sh
go test -race ./engine/mcp ./server/appserver -run 'TestToolCallGate|TestChatBrowserChromeHandoff'
node --test desktop/test/chrome_preview.test.mjs desktop/test/floating_preview.test.mjs desktop/test/chromium_owner.test.mjs
```

在已准备好测试资产的 Mac 上运行 `npm --prefix desktop run acceptance:browser`，可一起验证两个共享标签上的目标跟随、人工接管，以及隔离 Chromium 在正常断开和异常退出后的回收。真实模型在隔离网页上的任务和 TextEdit 原生窗口各有独立验收入口。[打包版与真实模型验收说明](../../desktop/browser-use/acceptance/README.md) · [TextEdit 窗口验收](../../desktop/native-use/README.md)
