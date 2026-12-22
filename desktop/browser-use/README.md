# 用隔离浏览器验收本机页面

验收本机页面时，开发用 MCP 服务会为指定的 HTTP 来源启动独立 Chromium，创建新的浏览器上下文和 Unix socket。需要已有登录态时，请看[共享 Chrome 标签页](../../docs/guides/chrome-extension-sessions.md)。测试打包版见[实包验收](acceptance/README.md)。

## 先确定一个可验证的结果

例如，验证“关闭通知并刷新页面后，设置依然关闭”。在可重置的测试账号或本地数据上操作，确保页面真的会保存这个偏好。浏览器上下文是临时的，向服务端提交的修改仍可能长期生效。

1. 先读当前设置。已经关闭时记录初始状态，避免把原有值当作写入成功。
2. 如果开关已开启，关闭并保存一次。等页面报告完成，记录成功或失败。
3. 刷新、重新观察同一控件，比较保存前后的状态。若只看到一次成功提示，仍不足以验证持久化。
4. 按需恢复原值，断开连接。遇到目标变化或无法识别输入位置时，先[人工接管](#人工接管)。

## 配置一次验收会话

在 YHC 源码仓库根目录运行以下命令。需要 Node 22 或更高版本。先在本机启动待验收的项目，再把示例中的端口改成项目端口。

```sh
npm ci --prefix desktop --ignore-scripts --no-fund
export YHC_BROWSER_CLI="$PWD/desktop/browser-use/cli.cjs"
export YHC_BROWSER_CONTROL_DIR="$(mktemp -d)"
export YHC_BROWSER_ORIGIN="http://127.0.0.1:4173"
export BROWSER_USE_CHROMIUM_EXECUTABLE='/Applications/Google Chrome.app/Contents/MacOS/Google Chrome'
```

在待验收项目的 `.mcp.json` 中加入以下 server，从同一环境启动 YHC 新会话。通过图形界面启动 YHC 时，可把变量替换为对应的绝对路径和地址。每个并行会话使用单独的私有控制目录。

```json
{
  "mcpServers": {
    "local-browser": {
      "command": "node",
      "args": ["${YHC_BROWSER_CLI}", "serve", "--origin", "${YHC_BROWSER_ORIGIN}", "--control-dir", "${YHC_BROWSER_CONTROL_DIR}"],
      "env": { "BROWSER_USE_CHROMIUM_EXECUTABLE": "${BROWSER_USE_CHROMIUM_EXECUTABLE}" }
    }
  }
}
```

可以向 YHC 提出任务：“打开设置页，观察保存按钮，更改一个测试选项并保存；刷新后读回设置。” `open` 接受批准 origin 下的绝对路径。观察结果的 `content` 按主文档的无障碍树呈现标题、段落、表格行列和控件状态，长内容末尾标记截断。`status` 包含可见输出，`elements` 包含可操作控件和这一次观察的元素引用。`click` 和 `type` 消费该引用。截图通过 MCP 图片块传给支持图片的模型。页面变化后重新观察；如果写入回执未知，先用页面状态或服务端记录查证。普通文本输入可能进入 YHC 工具调用历史，请使用测试数据。

画布交互使用 `drag`。先用 `observe` 获得 `canvas: true` 的引用和该控件的 `bounds`，再传画布内部的 CSS 像素 `start_x`、`start_y`、`end_x`、`end_y`。截图可帮助视觉模型确定落点，动作仍只接受相对画布的坐标。滚动、布局变动、遮盖、超出可见范围或旧观察都会被拒绝，随后应重新截图和观察。这个 driver 以有界面 Chromium 运行，验收需要可打开本机浏览器的图形桌面。

### 如何知道当前能执行哪些动作

`observe` 的每个控件都有 `actions`。禁用控件返回空列表，只读输入框不提供写入动作。`unavailableReason` 在禁用和只读时分别为 `disabled` 和 `read-only`。动作只适用于该次观察的 `session`、`version` 和 `ref`，不能据此跳过授权。每次动作后重新观察。被遮挡、失焦、接管或超时时先检查实际状态，不要自动重放写入。

| 动作 | 适用控件及参数 |
| --- | --- |
| `type` | 替换可编辑控件内的文本。 |
| `select_text` | 普通文本框或多行文本框。`start`、`end` 是从零开始的 UTF-16 偏移，前闭后开。相等时设置插入点，不允许切开代理对。 |
| `insert_text` | 在当前插入点输入 `text` 或替换选区，限 1–4096 个 UTF-16 单元，不读写系统剪贴板。 |
| `scroll` | 观察到的纵向滚动控件或 `role="region"`。`direction` 取 `up` 或 `down`，每次滚动一个控件可视高度，已到边界时返回 `moved: false`。候选区超过 256 个时优先保留原有控件。 |

例如，在草稿中替换已知位置的文字时，先观察并选择范围，再观察、确认目标后插入新文字。观察不会返回输入框草稿或选区内容。没有可靠偏移时请用户接管。上述动作只作用于隔离网页，不会向其他窗口派发按键。

## 人工接管

在 macOS 或 Linux 的 YHC Desktop 输入框旁打开 **Tools → Browser control**。从上述终端启动 Desktop 时，它会读取 `YHC_BROWSER_CONTROL_DIR`。也可以点 **Connect**，选择运行中浏览器的私有控制目录。控制对象是所选的隔离浏览器，切换聊天后仍是同一窗口。侧栏显示获准的来源和当前页面路径，省略查询参数与片段。

点 **Take over**，等界面显示 **You have control** 后再操作浏览器。点 **Return control** 将控制权交还给代理。发生断连时，界面会重新读取驱动状态；浏览器重启后需按新的状态操作。可通过目录选择按钮切换到另一个隔离浏览器。

在另一个可信终端里，使用启动时相同的控制目录。第一个命令返回 `paused` 后可在窗口内操作；此时服务拒绝代理的输入、观察和截图。第二个命令归还控制权，之后需要一次新观察。

```sh
node "$YHC_BROWSER_CLI" pause --control-dir "$YHC_BROWSER_CONTROL_DIR"
node "$YHC_BROWSER_CLI" resume --control-dir "$YHC_BROWSER_CONTROL_DIR"
```

`close` 或断开 stdio 会关闭窗口。此服务面向自行运行的开发页面，通过临时 profile、Chromium 沙箱、代理及请求拦截限制常规 HTTP 导航。授权覆盖整个指定 origin。同源应用仍可产生服务器端副作用。登录页面、文件传输、跨站流程及日常浏览器 Profile 应使用其他经过单独授权的流程。

## 复验

在可启动 Chromium 的图形会话中，从源码根目录执行。两组测试共用启动检查，本地监听或首个浏览器启动失败时整组报错。浮窗用例共用一个浏览器进程，每例单独建立和关闭上下文。遇到启动失败先核对环境，避免多次重试。

测试使用本机随机端口和一次性浏览器上下文，分别核对写入次数、刷新后状态、跨域边界、失效引用、人工接管和断连清理。

```sh
node --test desktop/browser-use/test/*.test.cjs
```
