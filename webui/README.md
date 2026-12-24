# 工作台富文本的构建与验收

Electron 读取应用资源中的工作台，配对的浏览器从 AppServer 加载相同内容。Go 会嵌入已提交的[生产资源](../internal/webui/assets/rich)。修改 TypeScript、样式、字体或 Vite 配置后，请重新构建并检查产物差异。只验证开发服务器，无法确认 Go 实际嵌入了哪些资源。

## 从锁文件构建

在仓库根目录运行。子 shell 退出后会回到原目录。

```sh
(
  cd webui && npm ci && npm run build
)
git status --short -- webui internal/webui/assets/rich
```

[构建脚本](package.json)先检查类型，再运行 Vite。检查生成文件和[第三方声明](../internal/webui/assets/rich/THIRD-PARTY.md)，确认产物能从打包版和配对 Web 端加载。

## 用同一条消息比较两端

| 消息内容 | 预期 |
|---|---|
| 普通段落和列表 | 用 Markdown 对应的 DOM 节点展示 |
| 带语言标记的代码块、数学公式 | 按需加载 React 与对应渲染器，Shiki 使用 CSS 类，KaTeX 使用本地 WOFF2 字体 |
| 支持的流程图或时序图 | beautiful-mermaid 计算布局，页面只接收允许的 SVG 图形 |
| 未支持的图形 | 保留可读、可复制的源码 |
| 图片 | 本地 PNG、JPEG、GIF 或 WebP 数据可预览，外部地址显示替代文本 |

例如，发送以下内容，检查图中方向与源码一致，再验证能通过宿主提供的剪贴板操作复制内容。

~~~~markdown
```mermaid
flowchart LR
    accTitle: 打开历史
    accDescr: 打开对话后查看已保存的历史记录。
    A["打开对话"] --> B["查看历史"]
```
~~~~

## macOS 跨宿主验收

先按[桌面构建指南](../docs/contributing/desktop-packaging.md)准备后端和桌面依赖。以下示例适用于 Apple 芯片。把 `ELECTRON` 和 `CHROME` 设置为本机可执行文件的实际路径。原生测试使用临时 WKWebView 存储，每次 Web 启动都配对新后端。

```sh
probe_dir=$(mktemp -d)
swiftc -parse-as-library webui/acceptance/WKWorkbench.swift -o "$probe_dir/workbench"
node webui/acceptance/workbench.cjs build/desktop/darwin-arm64/yhc "$ELECTRON" "$CHROME" "$probe_dir/workbench"
```

分别检查 `electron`、`pairedWeb` 和 `wkwebview` 的两份回执。`dark` 记录宿主配色，`appliedTheme` 记录工作台实际选中的主题。

| 运行轮次 | `dark` | `appliedTheme` |
|---|---|---|
| `light` | `false` | `daybreak` |
| `dark` | `true` | `polar-night` |

对照 `drawings[0]`，两轮的背景和标签颜色都应变化。即使单轮 `passed` 为真，配色对照失败也会让命令退出非零。

WKWebView 的 `pairedWebStatus` 单独记录读取会话列表的 HTTP 状态。`401` 表示这次请求未通过认证。富文本渲染通过不能证明已能读取会话。剪贴板操作也需单独验证。
