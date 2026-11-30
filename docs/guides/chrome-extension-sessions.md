# 让 YHC 使用已经登录的 Chrome 标签页

**Status:** current
**Last verified:** 2026-11-30

> **Ownership:** YHC 负责注册和调用项目 MCP 工具。Microsoft Playwright Extension 负责浏览器内的连接确认、标签选择与断开。

验收 SSO 后的页面时，用户可以先在 Chrome 中完成登录和双重验证，再选择标签让 YHC 接手。浏览器沿用该 Profile 的登录态。这个入口适合有人在场的任务。[Playwright 官方扩展说明](https://github.com/microsoft/playwright/blob/main/packages/extension/README.md)

## 连接工作 Profile

1. 在用于工作的 Chrome Profile 中，按微软说明安装 **Playwright Extension**。打开目标页面并登录。在该 Profile 的 `chrome://version` 查看 **Profile Path**，记下最后一段，例如 `Profile 2`。它可能与 Chrome 菜单中的显示名不同。
2. 将下面的 `existing-tabs` 条目加入受信任项目已有的 `.mcp.json`。将 `Profile 2` 换成刚才查到的目录名。首次运行需要 Node 和 npm。npm 会获取固定版本的 MCP server。
3. 打开 YHC 新会话，让它“列出本次允许的浏览器标签，然后读回设置页当前状态”。在浏览器的扩展连接页核对客户端，选择目标标签并点击 **Allow**。把其他标签拖入受控标签组也会改变客户端能操作的范围。
4. 结束任务时点击扩展图标，在客户端管理页断开 YHC。下次使用时可以再次选择仍保留登录态的标签页。[官方连接流程](https://github.com/microsoft/playwright/blob/main/packages/extension/README.md)

```json
{
  "mcpServers": {
    "existing-tabs": {
      "command": "npx",
      "args": ["--yes", "@playwright/mcp@0.0.86", "--extension", "--profile-dir-name", "Profile 2", "--session-name", "YHC"]
    }
  }
}
```

这个配置保留扩展内的选页确认。**选中标签限制可操作的页面，Profile 决定浏览器级数据的范围。** 微软说明客户端可能读取包括 cookies 在内的浏览器级数据。使用专门的工作 Profile，只连接可信的 MCP server。页面正文及截图会成为工具结果，使用时应考虑当前模型的数据接收范围。[扩展权限清单](https://github.com/microsoft/playwright/blob/main/packages/extension/manifest.json) · [YHC MCP 客户端](../architecture/capabilities/mcp.md)

## 已验证的行为

在新的临时 Chrome for Testing Profile 中加载微软官方源码构建的扩展。首次访问本机测试页面时，匿名请求看不到登录标志；只有测试登录路由写入合成 cookie 后，页面才显示标志。测试脚本模拟操作者，在真实扩展界面选中这一页并点击 Allow。MCP 的标签列表包含选中页，未列出另一张已打开的测试页；对选中页的快照能读回登录标志。测试结束后关闭浏览器并清理临时 Profile。

上述列表和快照由 YHC 自己读取。验收通过临时项目的 `.mcp.json` 启动 `tools.InitMCPManager`，从 YHC 注册表实际调用 `browser_tabs` 和 `browser_snapshot`。动作由测试脚本选择，未请求线上模型。实测组合为 **Playwright MCP 0.0.86** 和 **官方扩展 0.6.0 源码构建**。企业浏览器策略、商店自动更新和具体网站的单点登录条件需在对应环境复核。[YHC 注册入口](../../tools/mcp_tool.go) · [实测扩展源码版本](https://github.com/microsoft/playwright/tree/f1b88380ff01eeb677a8779caacbdd274aae819b/packages/extension) · [固定版本 MCP](https://github.com/microsoft/playwright-mcp/releases/tag/v0.0.86)
