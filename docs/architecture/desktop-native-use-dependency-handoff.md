# 原生窗口与网页预览的启动依赖

**Status:** current
**Last verified:** 2026-12-11

> **Ownership:** Desktop 原生窗口、TextEdit 与隔离浏览器的启动路径，以及各入口的运行时依赖。

| 失败阶段 | 先检查 | 对照材料 |
|---|---|---|
| 无法选中目标 | 宿主、系统授权和目标窗口身份 | [单窗口测试](../../desktop/native-use/README.md) |
| 已选中但没有工具 | 会话绑定、服务端启动与 MCP 初始化 | [会话与工具](desktop-computer-use.md) |
| 开发命令可用，打包后启动失败 | 包内可执行文件、脚本清单和宿主浏览器 | [打包检查](../contributing/desktop-packaging.md) · [实包对照](../../desktop/browser-use/acceptance/README.md) |

## 一个目标对应一个原生通路

在 Desktop 选中窗口或已打开的 TextEdit 文档后，先核对 Electron 主进程。它负责目标选择器，并记录应用包内两个 Swift 辅助程序的路径。会话所属的 AppServer 验证 bearer、能力类型及目标后，以自身可执行文件启动 `yhc serve native-use`。这个子进程向模型提供 stdio MCP，并为浮窗提供独立的 Unix socket。它完成 Swift 绑定后才开始接受请求。[Desktop main](../../desktop/main.cjs) · [AppServer 启动](../../cmd/yhc/cmd/serve_app.go) · [能力挂载](../../server/appserver/chat_browser.go) · [Go MCP 服务](../../internal/nativeuse/serve_darwin.go)

| 所有者 | 对调用者的承诺 |
| --- | --- |
| AppServer | 每个会话单独持有挂载与私有目录。Computer 的工具门禁在接管时暂停，归还后要求先重新观察。 |
| Go MCP 子进程 | 串行处理模型请求。Computer 观察返回一次性版本、控件引用和该控件允许的动作。TextEdit 观察返回一次性文档版本。暂停会递增 epoch，作废旧版本，并等待已派发的写入结束。 |
| Swift helper | Computer 重验进程启动时间、窗口及控件。TextEdit 重验文件身份、窗口和编辑区。两者只采集所选窗口。 |
| 浮窗 | 使用私有目录内的 `0600` socket。取帧和接管请求携带当前 session、epoch。TextEdit 允许暂停与恢复，Computer 的模型门禁由 AppServer 管理。 |

helper 写入派发后发生取消或失联时，调用者会得到结果未知的提示，重新观察后才能决定下一步。MCP stdin 关闭会收回 socket 与 helper。协议错误和超时会终止该 helper 通路。[会话状态机](../../internal/nativeuse/session.go) · [Swift 请求与进程回收](../../internal/nativeuse/helper.go) · [窗口](../../desktop/native-use/ComputerWindow.swift) · [文档](../../desktop/native-use/TextEditWindow.swift)

## Desktop 从哪里加载浏览器依赖

| 用户入口 | 生产进程与依赖来源 |
| --- | --- |
| Open preview | AppServer 用自身可执行文件启动 `yhc serve browser-preview`。Go MCP 将七个固定工具发给宿主指定的 Node worker。guardian 启动带临时 profile 的本机 Chrome/Chromium，worker 通过匿名 CDP 管道控制获准的本机来源。浮窗继续使用同一私有控制 socket。 |
| Use Chrome | Desktop 仍需 Node、npm 和微软 Playwright 扩展。经用户选取 profile 并向扩展授权后，外部 `npx --yes @playwright/mcp@0.0.86` 提供已登录标签的工具。macOS 预览钩子使用 `createRequire(process.argv[1])` 从该 MCP 安装目录解析兼容的 Playwright。 |
| 开发与验收 | Desktop 的 Playwright 开发依赖用于驱动测试实包、测试浏览器及扩展授权界面。macOS 实包验收使用全新测试 profile。 |

浏览器安装在宿主系统上。隔离预览使用新建的私有目录和 profile，浏览器与 guardian 通过继承的管道交换 CDP 消息。模型看到的工具包括观察、相对路径导航、带版本的输入动作与截图。目录、浏览器进程和浮窗归当前会话所有。[AppServer 挂载](../../server/appserver/chat_browser.go) · [Go MCP](../../internal/browserpreview/serve.go) · [隔离页面](../../desktop/browser-use/lib.cjs) · [进程回收](../../desktop/browser-use/chromium-owner.cjs) · [扩展页面钩子](../../desktop/browser-use/chrome-preview.cjs)

包清单和打包校验共同约束本地浏览器脚本。验收机从预置的 npm 缓存加载外部 MCP，部署时该固定版本及其依赖需要可从本机缓存或 npm 获取。[资源清单](../../desktop/package.json) · [打包校验](../../desktop/scripts/verify_packaged_artifact.cjs) · [实包验收](../../desktop/browser-use/acceptance/README.md)
