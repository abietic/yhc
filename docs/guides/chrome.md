# 连接已登录的 Chrome 标签页

**Status:** current
**Last verified:** 2026-12-02

> **Ownership:** YHC 负责注册和调用项目 MCP 工具。Microsoft Playwright Extension 负责浏览器内的连接确认、标签选择与断开。

**先选合适的浏览器环境。** 若只需验收本机页面，用[独立浏览器预览](../../desktop/browser-use/README.md)。需要已有登录态时，使用专门的 Chrome Profile，只打开测试所需的页面。扩展授权可能覆盖整个 Profile，选中标签只限定本次任务的操作对象。

| 需要做什么 | 操作 | 完成后检查 |
|---|---|---|
| 使用已登录站点 | 在 Chrome 自行完成登录，再选择目标标签 | 核对 Profile、站点和连接请求 |
| 临时填写表单 | **Take over**，完成后 **Return control** | 重新观察页面后再操作 |
| 结束本次连接 | **Disconnect** | 若还需取消后续免提示连接，检查扩展中的 **Manage clients** 和令牌 |

## 在当前 Desktop 对话连接

要核对不同入口的权限，或判断人工接管后何时能继续操作，请查[Desktop 后台网页与原生窗口操作](../architecture/desktop/computer-use.md)。

在目标 Chrome Profile 安装微软 Playwright Extension，登录并打开任务页。在 YHC Desktop 当前对话点 **Tools → Browser → Use Chrome**，选择这个 Profile 的目录，例如 `Default` 或 `Profile 2`。勾选任务标签后，扩展的 **Allow** 会授予客户端浏览器级访问能力，覆盖该 Profile 的其他标签、登录会话和 Cookie，也可能允许下次免提示重连。只想暴露测试数据时，选用独立测试 Profile。

**看 Agent 在操作哪一页。** 在 macOS 上，假设你同时共享了列表页和详情页，Agent 切到详情页后，置顶浮窗显示详情页画面，可见的工作台面板也会更新到同一页。两处地址都只显示站点和路径。你可以在其他应用继续打字。浮窗可显示操作指针，帧保存在内存中，无需屏幕录制权限。若当前没有可预览网页，两处都会清除旧目标。点 **×** 或切换对话会收起浮窗，回到原对话点 **Show preview** 可重新打开。其他平台的面板在扩展返回可识别地址时显示首次选中页。

**临时接手。** 在 macOS 点 **Take over**，等面板确认由你控制后，在原 Chrome 标签里操作。点 **Return control** 后，Agent 会先重新读取页面。若面板提示恢复原标签，回到接管时的那一张再归还。如果已经关闭了原标签，点 **Disconnect**，再用 **Use Chrome** 重新选择。重新打开相同网址会产生新的标签身份。

**结束连接。** 点 **Disconnect** 会断开当前对话，日常 Chrome 和登录态保留。若要撤销以后免提示重连的能力，在扩展的 **Manage clients** 页面轮换令牌，并按扩展提示重启 Chrome。

验收本机项目时，在同一面板输入开发服务端口并点 **Open preview**。macOS Desktop 在后台运行独立 Chromium，用置顶浮窗显示当前页面和最近一次代理操作的位置。看进度时可以继续在其他应用打字。点 **Take over** 后浮窗放大，可以在同一页面点击、滚动和输入。点 **Return control** 后代理需要重新观察。关闭浮窗会隐藏画面，在原对话点 **Show preview** 可重新打开，页面里的草稿仍在。如果隐藏时由你接管，代理会继续等待交还控制。切换对话会关闭原对话的浮窗。

Linux Desktop 使用独立可见窗口接管。每条对话独立连接一个浏览器，**Disconnect** 撤掉这条对话的浏览器工具，关闭对话会回收连接。两种模式都需要本机 Node 和 npm。Windows 可使用 Chrome 扩展模式。

**Tools** 一次展开一个面板。切换 Browser 和 Computer 会保留两个连接，面板收起后可从标题栏 **Tools** 或 **Settings → Conversation tools** 重新查看状态。窗口较矮时，授权卡出现会自动收起网页或应用窗口的详情。要结束共享，请在对应面板点 **Disconnect**。

macOS 14 及以上版本在 **Tools → Computer** 面板点 **Use computer** 可以授权一个应用窗口，同时保留网页连接。也可以共享一份已经打开的纯文本文档。点 **Use TextEdit** 选择文件后即可查看后台追加的结果。[TextEdit 共享与暂停操作](../../desktop/native-use/README.md#在工作台共享一个-textedit-窗口)

## 连接工作 Profile

1. 在用于工作的 Chrome Profile 中，按微软说明安装 **Playwright Extension**。打开目标页面并登录。在该 Profile 的 `chrome://version` 复制完整的 **Profile Path**。同名的 `Profile 2` 可以位于不同的用户数据目录。
2. 在 YHC Desktop 打开 **Settings → Extensions · MCP → Signed-in Chrome tab**，粘贴完整的 Profile Path。点 **Set up in a project** 并在原生目录选择器中选择受信任项目。Desktop 会新建 `.mcp.json`。如果该目录或上级已有配置，点 **Copy server entry**，检查现有 `mcpServers` 里是否已有 `existing-tabs`，缺少时再粘贴。首次启动 MCP server 需要 Node.js 和 npm。Desktop 会查找本机安装；如果弹出文件选择器，选择该安装的 Node 可执行文件。生成的配置包含本机绝对路径。
3. 打开 YHC 新会话，让它“列出本次允许的浏览器标签，然后读回设置页当前状态”。在浏览器的扩展连接页核对客户端，选择目标标签并点击 **Allow**。把其他标签拖入受控标签组也会改变客户端能操作的范围。
4. 结束任务时点击扩展图标，在客户端管理页断开 YHC。下次使用时可以再次选择仍保留登录态的标签页。[官方连接流程](https://github.com/microsoft/playwright/blob/main/packages/extension/README.md)

使用 CLI 或 TUI 时，也可以把下面的条目加入项目配置。将两个占位路径替换为本机 Node 可执行文件和 npm 自带的 `npx-cli.js` 的绝对路径，再把 Profile Path 拆成上级目录和最后一段，分别填入 `--user-data-dir` 与 `--profile-dir-name`。运行 `node -p "process.execPath"` 可查看 Node 路径。macOS 和 Linux 的标准 npm 安装可用 `node -p "require('node:fs').realpathSync(process.argv[1])" "$(command -v npx)"` 查看脚本路径。

```json
{
  "mcpServers": {
    "existing-tabs": {
      "command": "<absolute-path-to-node>",
      "args": ["<absolute-path-to-npx-cli.js>", "--yes", "@playwright/mcp@0.0.86", "--extension", "--background", "--browser", "chrome", "--user-data-dir", "<absolute-chrome-data-directory>", "--profile-dir-name", "Profile 2", "--session-name", "YHC"],
      "env": {
        "PLAYWRIGHT_MCP_EXTENSION_TOKEN": "",
        "PLAYWRIGHT_MCP_CDP_ENDPOINT": "",
        "PLAYWRIGHT_MCP_CDP_HEADERS": "",
        "PLAYWRIGHT_MCP_CONFIG": "",
        "PLAYWRIGHT_MCP_EXECUTABLE_PATH": "",
        "PLAYWRIGHT_MCP_ISOLATED": "",
        "PLAYWRIGHT_MCP_USER_DATA_DIR": ""
      }
    }
  }
}
```

这个配置保留扩展内的选页确认。**选中标签限制可操作的页面，Profile 决定浏览器级数据的范围。** 微软说明客户端可能读取包括 cookies 在内的浏览器级数据。使用专门的工作 Profile，只连接可信的 MCP server。页面正文及截图会成为工具结果，使用时应考虑当前模型的数据接收范围。[扩展权限清单](https://github.com/microsoft/playwright/blob/main/packages/extension/manifest.json) · [YHC MCP 客户端](../architecture/capabilities/mcp.md)

## 验证对话连接或项目配置

从对话按钮连接时，可以用打包版复验两张授权标签之间的切换、前台输入和断开清理。[打包版验收与结果判读](../../desktop/browser-use/acceptance/README.md#验收打包的-macos-desktop)

下面的记录针对 **Set up in a project** 创建的 `.mcp.json` 入口。

在打包的 macOS ARM64 版 YHC Desktop 中，通过设置界面为临时项目创建配置，再次选择同一项目时原文件逐字节保留。真实 Desktop 会话将 `existing-tabs` 列为已连接，工具清单包含 `browser_tabs` 和 `browser_snapshot`。验收脚本为原生目录选择器提供了临时项目路径。

在新的临时 Chrome for Testing Profile 中加载微软官方源码构建的扩展。首次访问本机测试页面时，匿名请求看不到登录标志；只有测试登录路由写入合成 cookie 后，页面才显示标志。测试脚本模拟操作者，在真实扩展界面选中这一页并点击 Allow。MCP 的标签列表包含选中页，未列出另一张已打开的测试页；对选中页的快照能读回登录标志。测试结束后关闭浏览器并清理临时 Profile。

上述列表和快照由 YHC 自己读取。验收通过临时项目的 `.mcp.json` 启动 `tools.InitMCPManager`，从 YHC 注册表实际调用 `browser_tabs` 和 `browser_snapshot`。动作由测试脚本选择，未请求线上模型。实测组合为 **Playwright MCP 0.0.86** 和 **官方扩展 0.6.0 源码构建**。企业浏览器策略、商店自动更新和具体网站的单点登录条件需在对应环境复核。[YHC 注册入口](../../tools/mcp_tool.go) · [实测扩展源码版本](https://github.com/microsoft/playwright/tree/f1b88380ff01eeb677a8779caacbdd274aae819b/packages/extension) · [固定版本 MCP](https://github.com/microsoft/playwright-mcp/releases/tag/v0.0.86)
