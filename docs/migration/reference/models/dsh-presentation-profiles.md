# DSH 的 TUI 与 Desktop 如何装配

**Status:** reference-snapshot
**Snapshot:** DeepSeek Harness `841f76d3c519`，YHC `528c98f5`，2026-12-01
**Adoption:** `adapt`

> **Ownership:** DSH 的终端应用、桌面窗口与客户端渲染服务分别由谁启动，YHC 可借鉴哪一层。

[对照研究](../README.md) · 现行说明　[工作台](../../../architecture/desktop/README.md) · [相关交付](../../../history/desktop/workbench.md)

命令行安装、桌面启动和会话运行分别由哪些进程负责？

| 用户动作 | DSH 的入口与所有者 | YHC 当前的实现 |
|---|---|---|
| 启动交互式终端 | CLI 创建 Cordis 根上下文，按 profile 装配 bundle，将其余参数交给应用。终端应用可单独安装；官方示例为 `turtle-ui`。 | `runTUI` 创建 QueryEngine 和 Bubble Tea Program。 |
| 打开桌面窗口 | Electron 主进程持有窗口、后端子进程及退出流程。Desktop 的 renderer 启动 Web Client。 | Electron 的 `main.cjs` 创建 BrowserWindow 并启动 `yhc serve app --web`。 |
| 提供或替换渲染器 | Web Client loader 激活客户端插件。挂载代码通过 `ctx.inject(['uiRenderer'])` 获取服务，替换服务时重新挂载。 | 当前 TUI 和 Desktop 使用各自固定的界面组件，运行时配置作用于其后端引擎。 |

```sh
# DSH 官方示例，在 tui profile 中安装终端应用后启动
dsh plugin --profile tui add github:deepseek-harness/turtle-ui
dsh --profile tui
```

此快照可验证 CLI 的安装和装配机制。外部 `turtle-ui` 包的绘制与退出行为未作运行验收。[启动器实现](https://github.com/deepseek-ai/deepseek-harness/blob/841f76d3c51966375ebed9b25512ebce4ac02079/apps/cli/src/profile-boot.ts) · [官方 TUI 示例](https://github.com/deepseek-ai/deepseek-harness/blob/841f76d3c51966375ebed9b25512ebce4ac02079/apps/cli/reference/README.md)

Desktop 的进程所有权和依赖注入属于不同层。客户端可以更换渲染服务；Electron 继续管理窗口和后端退出。[Electron 主进程](https://github.com/deepseek-ai/deepseek-harness/blob/841f76d3c51966375ebed9b25512ebce4ac02079/apps/desktop/src/main.ts) · [Web 启动](https://github.com/deepseek-ai/deepseek-harness/blob/841f76d3c51966375ebed9b25512ebce4ac02079/apps/web/src/main.ts) · [渲染器挂载](https://github.com/deepseek-ai/deepseek-harness/blob/841f76d3c51966375ebed9b25512ebce4ac02079/packages/client/web/src/mount.ts)

**采用建议为 `adapt`。** 如果 YHC 要支持第二种终端界面，可在入口配置中选择整套 TUI。要扩展已有界面，则可优先给主题、面板或事件视图提供有生命周期的注册接口。终端恢复、窗口权限和后端退出仍归各自宿主。这是界面层的后续设计建议。[YHC 终端入口](../../../../cmd/yhc/cmd/root.go) · [桌面主进程](../../../../desktop/main.cjs) · [当前进度](../../../architecture/runtime/modules.md)
