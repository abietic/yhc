# YHC Desktop 如何在后台操作网页和原生窗口

**Status:** current
**Last verified:** 2026-12-29

> **Ownership:** 对话绑定的操作目标、启动依赖、前台焦点、人工接管和进程回收。

[连接 Chrome](../../guides/chrome.md) · [会话挂载](#会话挂载契约) · [启动依赖](#启动依赖) · [失败与回收](#断开撤权和异常退出)

在编辑器里打字时，你可以让 Agent 在已登录的 Chrome 标签页上点一个按钮。Playwright 把动作发给受控标签，macOS 上的 YHC 浮窗另外读取该标签的画面。操作绑定到所选标签页。浮窗显示时不会抢走编辑器的输入焦点。首次扩展授权和你主动接管页面时仍需与界面交互。

## 一次跨窗口操作如何交接

例如，从测试页面复制一条订单编号到 TextEdit。网页与文本窗口分别绑定目标，分别取得观察结果。确认目标后，只把所需的编号提交给文本窗口。用户接管、页面导航或窗口重新打开后，应重新观察对应目标，防止把旧引用用于新的内容。

```mermaid
sequenceDiagram
    accTitle: 人工接管时怎样恢复网页操作
    accDescr: 接管期间由用户操作。交还后先确认目标仍是同一标签，再取得新的页面观察。关闭标签则需要重新连接。
    participant U as 用户
    participant W as 工作台
    participant B as 受控标签页
    U->>W: Take over
    W-->>U: 确认接管
    U->>B: 修改测试表单
    U->>W: Return control
    alt 原标签仍可用
        W->>B: 重新观察
        B-->>W: 更新目标和可用操作
    else 原标签已关闭
        W-->>U: 断开后重新选择
    end
```

浮窗负责展示当前画面。隐藏浮窗会保留已有连接，彻底结束共享需要断开对应目标。启动过程和依赖见[各进程的调用关系](#启动依赖)。

## 一个对话可以同时挂载哪些工具

| 对话入口 | Agent 操作的目标 | 人在哪里看、在哪里操作 |
| --- | --- | --- |
| **Use Chrome** | 微软 Playwright 扩展连接所选 Chrome Profile，沿用现有登录态。Agent 在扩展管理的标签组里操作。 | macOS 浮窗观看当前受控网页。接管后在真实 Chrome 标签页操作。 |
| **Open preview** | YHC 启动独立 Chromium，在新上下文中访问指定的本机 HTTP 来源。Agent 可观察控件、输入、点击，并在观察到的画布内拖动。 | macOS 以无头模式运行 Chromium，接管后可直接在放大的浮窗中输入。Linux 使用独立的可见浏览器窗口。 |
| **Use TextEdit** | macOS 14 及以上，绑定已在系统 TextEdit 独立窗口打开的 UTF-8 `.txt` 文件，上限 64 KiB。Agent 可读取和追加文本。 | 浮窗展示所选窗口。暂停后在 TextEdit 中编辑，需要写入磁盘时由用户保存。 |
| **Use computer** | macOS 14 及以上，在系统窗口选择器中授权一个应用窗口。Agent 读取辅助功能控件并对具体控件执行操作。 | 浮窗展示授权窗口。暂停后可在原应用里操作。 |

### 会话挂载契约

例如，一个任务需要读本机网页，再把结果写进另一个应用。用户在同一对话中点 **Open preview** 和 **Use computer**。下一回合同时获得两个 MCP 命名空间，各自的 `observe` 返回各自的引用。关掉网页连接后，原生窗口仍可用。在另一条对话开始同样的任务，需要在那里单独挂载。[会话工具回归](../../../server/appserver/desktop_capabilities_test.go)

| 能力 | 可选目标，每类同时一个 | 模型可见的名称前缀 |
| --- | --- | --- |
| `browser-use` | 隔离本机预览或扩展连接的 Chrome | `mcp__yhc-chat-browser__` |
| `computer-use` | 通用 macOS 窗口或 TextEdit 文档适配器 | `mcp__yhc-computer-use__` |

Desktop 通过 `/v1/sessions/{session_id}/capabilities/{capability}` 管理挂载。只有宿主持有的 bearer 能调用该路由。选择器在宿主运行，模型获得的工具集只包含目标上的操作。会话 cookie 即使附带有效 CSRF 凭据也不能授权。[宿主 IPC](../../../desktop/main.cjs) · [挂载处理与启动配置](../../../server/appserver/chat_browser.go)

| 操作 | 调用与可观察结果 |
| --- | --- |
| 挂载 | 空闲回合时 POST 所选目标，返回 202 和新的挂载 ID。连接期间 GET 返回 `connecting`。完成握手后才开始新回合。 |
| 查看 | GET 返回该对话这一类能力的状态。初始与卸载完成时均为 `none`。切换对话会收起浮窗，保留两边已有的连接。 |
| 接管或归还 | Chrome 和通用窗口以 PATCH 提交 `action`、当前 ID 和 epoch。先停止接收新动作，再等在途调用结束。归还后须用新回合重新观察。隔离网页和 TextEdit 的接管沿用各自的私有 socket。 |
| 卸载 | DELETE 提交当前 ID，可在连接中或回合中执行。服务端取消握手、撤下该命名空间并回收其私有目录。重新挂载产生新 ID。结束对话会释放两个连接。 |

任一挂载仍在连接时，直接发送会收到忙提示，排队输入和 Goal 续跑保留在队列中。连接结束后，App Server 重新检查会话是否空闲，优先领取用户输入。连接失败不会授予操作权限。[回合准入](../../../server/appserver/session.go) · [自动领取](../../../server/appserver/runtime_queue.go)

直接发送、排队输入和 Goal 续跑都在回合开始时记录 Chrome 和通用窗口各自的控制版本。接管某个目标再归还后，旧回合即使刚获得单次批准，也不能再观察或操作该目标。另一目标的控制版本不变。尚未领取的输入在实际开始时才绑定版本，仍须遵守原有授权与重新观察要求。[两路挂载与回合测试](../../../server/appserver/runtime_queue_mount_test.go)

两个挂载均属于运行中的对话。宿主一次显示一个置顶浮窗，可在另一块面板点 **Show preview** 切换观看目标。旧版 `/chat-browser` 仍可用，旧客户端挂载 TextEdit 时沿用原工具名称。项目级 `.mcp.json` 中的 `existing-tabs` 有自己的配置生命周期。[浮窗所有权](../../../desktop/floating_preview.cjs) · [Chrome 项目配置](../../guides/chrome.md#连接工作-profile)

### 工作台如何显示当前目标的能力

建立连接后，应用服务从该挂载实际注册的 MCP 工具中选出 [`desktopActions`](../../../server/appserver/chat_browser.go) 支持的操作名。工作台用[本地文案](../../../internal/webui/assets/target_actions.mjs)展示 `supportedActions`，不把插件返回的文本当作操作说明。Chrome 的扩展授权单独显示。未连接、控制权交接中、暂停、不可用、旧宿主缺少该字段时，不显示动作列表。隔离页与 TextEdit 还要核对私有 socket 的实际状态。

工具清单描述目标能提供什么。每次操作仍要检查当前观察、模型权限与控件状态，已连接不代表允许执行。隔离网页通过 `observe` 的 `elements[].actions` 给出逐控件动作，支持选区、插入和控件滚动时可按[版本化动作参数](../../../desktop/browser-use/README.md)调用。文本插入不读取系统剪贴板。原生窗口保留 `revision/ref` 和自己的按键、滚动方向。截图仍按模型是否支持图片单独投影。

### 同批工具调用如何逐项授权

模型可以在同一批中请求读取网页和窗口。如果两次调用都需要确认，工作台按请求逐张展示授权卡。点第一张的 **Allow once（仅允许一次）** 后，图执行器接受这个决定，第二张即可操作。第二张出现时，第一项工具可能还没有开始执行。挂载决定这个对话可以操作哪些目标，单次批准只适用于卡片上的那次调用。

App Server 在图执行器接受决定时发出 `interaction_answered`。面板用 `request_id` 移走对应卡片。稍后第一项的 `interaction_resolved` 到达时，第二张卡仍可操作。工具实际读到什么、写入是否成功，要看工具结果和目标状态。[服务端 `resolveProjectGraphPermission`](../../../server/appserver/session.go) · [面板状态 `applyEvent`](../../../internal/webui/assets/state.mjs) · [同批授权顺序回归](../../../desktop/test/state.test.mjs)

### 原生窗口能做什么

`observe` 返回可读文字、控件引用、该控件支持的动作和本次观察版本。用 `press` 触发按键，`type_text` 替换可编辑文本控件的值，`scroll` 按控件声明的方向滚动，`press_key` 调用控件提供的 Enter 确认或 Escape 取消动作。`screenshot` 返回所选窗口的 JPEG 图像。这版支持可唯一识别且仍显示在屏幕上的窗口，辅助功能树最多 128 个节点。部分自绘控件只有图像可看。每次修改前校验进程实例、窗口和控件；一次观察只能提交一次修改。辅助功能树或窗口身份无法确认时，调用会返回错误。[原生工具集](../../../internal/nativeuse/serve_darwin.go) · [窗口绑定和动作执行](../../../desktop/native-use/ComputerWindow.swift)

### 模型和用户分别看到什么

会话授权决定 Agent 能操作哪个目标，本轮模型的图像输入能力决定它能否截图。纯文本模型用隔离网页的 `observe.content` 读取正文、表格行列及控件状态，用 `status` 读取可见输出，再用窗口 `observe.elements` 读回字段。视觉模型还可以截取网页或窗口，从图片里读取编号。两种模型下，用户的浮窗都直接从共享目标取帧，观看画面不会产生模型截图调用。[工具能力判定](../../../tools/registry.go) · [浮窗取帧](../../../desktop/floating_preview.cjs)

隔离预览由 [Go MCP 服务](../../../internal/browserpreview/serve.go) 发布工具。[私有 worker](../../../desktop/browser-use/worker.cjs) 通过 [BrowserUseSession.observe](../../../desktop/browser-use/lib.cjs) 在同一个 [CDP 页面会话](../../../desktop/browser-use/cdp-page.cjs) 中读取控件、可见输出和无障碍树。正文保留表格行列关系，超出预算会标记截断，不返回输入框的值、链接目标、子框架正文或节点 ID。读取期间若页面版本、文档或获准来源改变，整次观察失效。操作只能使用最近一次有效观察中的引用。

当本次请求同时提供网页观察、窗口观察和窗口输入工具，且允许自动选择工具时，[跨窗口操作提示](../../../engine/desktop_transfer.go)引导模型直接观察两端，取值后使用窗口的引用和版本写入。单次抄录取得配对回执后，提示模型报告读回值，发现差异就说明。回执只能证明写入值与读回值一致，源内容仍需独立核对。工具清单、授权和用户明确要求的后续编辑不变。

引擎每次发起模型请求时都检查实际路由。优先使用该路由的图像能力元数据，缺失时查询模型能力表。切换备用模型后重新计算工具清单。工具发现、执行和授权面板使用同一轮的能力，因此纯文本模型即使猜中截图工具名也不会触发截图授权。[模型请求与路由判定](../../../engine/model_round.go) · [工具搜索](../../../tools/tool_search.go) · [授权后继续执行](../../../engine/graph_query_kernel.go)

共享页面或窗口已经绑定到当前会话。Bash 的工具说明引导模型直接观察该目标，只在任务另外需要终端结果时调用 Bash。例如，把网页编号填入窗口可以直接从两个目标读取，无需先用 `pwd` 查询工作目录。[Bash 工具说明](../../../tools/tool_prompts.go)

隔离浮窗的 [LocalPage.start](../../../desktop/browser-use/cdp-page.cjs) 在测量页面前将无头 Chromium 的视口固定为 1280 × 720，设备缩放比为 1。模型 PNG、浮窗 JPEG 和接管输入使用同一坐标系。截图只覆盖当前视口。已登录 Chrome 使用所选标签的实际尺寸。

隔离网页的截图始终先返回原图。对于浅色背景上独立、等距的一行标记，[辅助图](../../../internal/browserpreview/reading_strip.go)从同一张截图复制像素，每三个标记增加一段空隙，方便核对重复字符。附图说明提醒模型在写入前对照原图核对分组边界的分隔符，抄录纯 ASCII 编号的短连字符时使用 `-`（U+002D），其他文本中明确给出的 Unicode 标点按原样保留。写入工具不转换字符。只有原图和辅助图各不超过 256 KiB 且满足尺寸与间距条件时才附加第二张图。它无需 OCR 或额外页面访问，不能用于定位操作。图形也可能满足这些条件，抄录时仍以原图为准。

如果编号画在 PNG 或画布里，网页的 `observe` 可能只返回图片名称。视觉模型可以调用网页 `screenshot`。工具结果保留图片块的位置，引擎把通过校验的像素作为单独的图片消息交给下一次模型请求。图片旁标明来源工具和调用 ID，提示模型直接读图，抄录前分段核对字符、重复项、大小写和标点。对于单次抄录并确认的请求，说明要求模型只写一次，再用目标窗口的 `observe` 读取字段，遇到差异就报告。该说明只随实时截图发送，工具层仍允许用户要求的多次编辑。保存会话历史时会省略截图像素，恢复会话后如需查看画面，应重新观察共享目标。[生产截图结果](../../../internal/browserpreview/serve.go) · [图片附件组装](../../../tools/mcp_result.go) · [历史中的图片处理](../../../engine/messages/tool_results.go) · [Flash 纯图片验收](../../../desktop/browser-use/acceptance/README.md#flash-如何读取只在图片里的编号)

### 读回成功后，模型答复中断怎么办

通用窗口的 `type_text` 成功后，helper 给写入操作分配一次性回执。紧接着的 `observe` 只有在**同一辅助功能控件**上读到与写入参数逐字节一致的 UTF-8 值时才返回匹配回执。如果应用把预组合字符改成等价的分解序列，观察结果仍返回实际字段值，但不签发匹配回执。回执只能确认写入结果，无法证明提交的文字与源图一致。引擎核对最近两次单独调用的名称、调用 ID 和两份回执。仅凭字段相同，或模型在消息里说“已经写好”，都不足以触发恢复。[原生写入和读回](../../../desktop/native-use/ComputerWindow.swift) · [调用与回执配对](../../../engine/desktop_readback.go)

如果最终答复在输出前遇到可恢复的模型错误，且当前策略允许同路由重试和答复恢复，引擎保留已有读回结果，最多再发一次请求。该请求的工具清单为空。只有收到完整、非空的文本答复后才发布；取消、鉴权失败或恢复请求再次失败时，保留终止原因。即使模型在恢复请求里又要求写入，该调用也不会执行。[恢复入口](../../../engine/model_round.go) · [取消、限流、流中断和重复写入回归](../../../engine/desktop_readback_test.go) · [打包版验收](../../../desktop/browser-use/acceptance/README.md#按模型能力复验截图与读回)

## 为什么浮窗不会抢键盘

隔离网页接管后，[浮窗输入代理](../../../desktop/floating-preview/view.js)先在点击处定位输入法。每次输入派发后，[`previewCaret`](../../../desktop/browser-use/cdp-page.cjs) 在隔离环境中按浏览器实际排版查找可见插入点。它只处理水平从左到右的普通文本框和多行输入框。命中当前折叠选区时，[`previewInput`](../../../desktop/browser-use/lib.cjs) 在本地回执中附加页面坐标，不附加字段值或选区偏移。浮窗按显示比例和留白换算位置，忽略过期回执。密码框、无法命中的位置或缺少浏览器支持时不更新锚点。只读观看时不聚焦代理，预编辑不外发，确认后再提交。

**已登录 Chrome** 用 `--extension --background` 连接。在 macOS 上，Playwright MCP 进程加载页面钩子，以目标 5 fps 接收当前受控 HTTP(S) 页面的 JPEG 帧，并尝试叠加操作指针。切换受控页面或发生主文档导航后，旧帧失效。没有唯一可预览的页面时，浮窗清空画面。这个入口从网页取帧，无需 macOS 屏幕录制权限。[取帧和页面身份 `ChromePreview`](../../../desktop/browser-use/chrome-preview.cjs) · [浮窗渲染](../../../desktop/floating-preview/view.js)

浮窗持续观看时，如果 4 秒内没有收到有效帧，下一次取帧请求会丢弃旧图、释放原视频流，再核对当前标签和文档，重新订阅同一页面。静止页面也可能没有新帧，重建时本次请求最多等待 350 毫秒接收首帧。若仍没有画面，浮窗显示暂不可用，后续取帧继续等待新图。查询状态不会重建视频流。停止观看后沿用 1.5 秒空闲回收，不在后台重试，也不会重放网页操作。

在 macOS 上，如果 Agent 从共享标签 A 切到共享标签 B，浮窗随新画面显示 B 的来源和路径，可见的工作台面板每秒刷新一次。目标被撤销或无法唯一确定时，两处在各自下次刷新时清除旧目标。查询参数和片段不进入地址标签。其他平台的工作台显示首次选中的页面。[面板状态投影](../../../internal/webui/assets/chat_browser.mjs) · [Chrome 当前页与取帧](../../../desktop/browser-use/chrome-preview.cjs)

**通用窗口和 TextEdit** 均需要 macOS 辅助功能与屏幕录制权限。TextEdit 专用 helper 用辅助功能定位编辑控件，按上一次读取的文本版本追加，再从编辑器读回结果。ScreenCaptureKit 按窗口 ID 和进程匹配同一个窗口，采集画面时关闭音频。窗口被替换或文件身份改变后，需要重新共享。[窗口绑定、追加与取帧 `TextEditWindow`](../../../desktop/native-use/TextEditWindow.swift) · [暂停与版本检查](../../../internal/nativeuse/session.go)

macOS 上，观看中的浮窗以 `focusable: false` 创建，通过 `showInactive()` 展示。只有隔离预览在用户明确接管后才把键盘交给浮窗。关闭浮窗只隐藏画面，切换对话会收起旧浮窗；这两种操作都保留原有连接。[浮窗焦点与 IPC `createFloatingPreview`](../../../desktop/floating_preview.cjs) · [隔离页面与输入 `BrowserUseSession`](../../../desktop/browser-use/lib.cjs)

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

- **等待接管。** 有工具调用尚未返回时，面板处于 `pausing`。面板确认 `paused` 后再手工操作。如果已派发调用的结果无法确定，连接转为 `unavailable`；先核实页面结果，再断开并重连。[调用完成与错误处理 `MCPToolCallTarget.CallTool`](../../../engine/mcp/sdk_client.go)
- **核对目标。** macOS 浮窗连接用 Playwright `Page` 对象的私有 ID 校验归还。接管和归还时，连接会向当前标签发送只返回常量的存活检查，再核对选中页与文档是否仍然相同。检查失败、超时或目标变化时不能归还。这个检查不读取网页内容，也不启动取帧。同一标签内导航可保留身份，关闭后新开相同 URL 会产生新身份。如果当前目标变了，工作台会提示恢复接管时的原标签，并在能识别地址时给出它当时的来源和路径。若原标签已关闭，需重新连接。[页面匹配回归](../../../desktop/test/chrome_preview.test.mjs)
- **重新观察。** 归还后，只有本次版本内成功的 `browser_snapshot` 才能解锁其他工具。浮窗已经显示新画面，或一次快照返回了业务错误，都不足以解锁。这个检查只约束该连接的 MCP 调用。[准入检查 `ToolCallGate`](../../../engine/mcp/tool_gate.go) · [对话接管测试](../../../server/appserver/chat_browser_handoff_test.go)

## 断开、撤权和异常退出

**Open preview 挂载。** 独立 Chromium 通过本机代理访问获准的 HTTP 来源。代理拒绝 `CONNECT` 隧道并回复 HTTP 403。写回期间若客户端先断开，代理只关闭这一条连接，同一预览仍能读取获准页面。旧版在这里遇到 `ECONNRESET` 时可能退出，导致 Desktop 在模型回合开始前就显示 `unavailable`。该状态也可能由其他握手错误引起。维护者可以先单独运行代理回归，再检查打包版的挂载和工具轨迹。[代理 `createLoopbackProxy`](../../../desktop/browser-use/lib.cjs) · [握手状态 `browserStatus`](../../../server/appserver/chat_browser.go) · [挂载与跨窗口任务验收](../../../desktop/browser-use/acceptance/README.md#验收本机网页到授权窗口)

**Use Chrome 的连接和授权有不同的寿命。** 工作台 **Disconnect** 取消待完成的握手或断开当前对话的 MCP 客户端，保留日常 Chrome 及登录态。微软扩展的 **Allow** 授予客户端浏览器级访问能力，覆盖标签、登录会话和 Cookie，并可能允许之后免提示重连。选择任务标签决定本次操作范围。需要撤销后续重连能力时，按扩展的客户端管理流程处理。[扩展授权与撤销步骤](../../guides/chrome.md#在当前-desktop-对话连接)

**Open preview 的 Chromium 由 YHC 创建并回收。** AppServer 启动包内的 `yhc serve browser-preview`，Go MCP 驱动 Node worker。独立的 guardian 使用匿名 CDP 管道控制带临时 profile 的 Chromium，worker 失联时负责关闭浏览器并删除 profile。Desktop 启动后端时传入 `--exit-on-stdin-close`，宿主退出关闭管道后，后端进入关停流程。MCP stdio 释放所拥有的进程树，成功关闭后触发该连接私有目录的清理。[隔离进程所有者](../../../desktop/browser-use/chromium-owner.cjs) · [后端宿主生命周期 `runServeApp`](../../../cmd/yhc/cmd/serve_app.go) · [传输关闭 `stdioProcessTransport.Close`](../../../engine/mcp/stdio_transport.go)

**会话的私有控制目录。** 传输关闭、主动断开和会话退出共用[同一份目录身份](../../../server/appserver/desktop_directory.go)。清理前核对原目录，通过目录句柄删除其内容。移除根目录前先独占一个临时名称，再核对移入的目录身份。遇到目录仍有内容或暂时忙时，最多再试五次，等待合计 310 ms。路径被替换或清理未确认时，主动断开返回 `browser_disconnect_failed` 并保留原挂载标识供再次断开。会话关闭会报告失败。列表中已移除会话不能单独证明目录已释放。

**后端突然退出。** 在 macOS 或 Linux 上，隔离预览的 Go 驱动和 macOS 原生窗口的 Go 驱动会在启动时核对后端传入的进程号及私有工作目录的设备号、文件号。若退出时父进程已更换，驱动在自身服务结束后[尝试移除原空目录](../../../server/appserver/desktop_orphan.go)。目录被替换、权限放宽或仍有内容时保留现场。此路径不递归删除，不接管已登录 Chrome。驱动也被同时终止时无法保证回收。

## 启动依赖

| 失败阶段 | 先检查 | 对照材料 |
|---|---|---|
| 无法选中目标 | 宿主、系统授权和目标窗口身份 | [单窗口测试](../../../desktop/native-use/README.md) |
| 已选中但没有工具 | 会话绑定、服务端启动与 MCP 初始化 | [会话与工具](#会话挂载契约) |
| 开发命令可用，打包后启动失败 | 包内可执行文件、脚本清单和宿主浏览器 | [打包检查](../../contributing/desktop-packaging.md) · [实包对照](../../../desktop/browser-use/acceptance/README.md) |

### 一个目标对应一个原生通路

在 Desktop 选中窗口或已打开的 TextEdit 文档后，先核对 Electron 主进程。它负责目标选择器，并记录应用包内两个 Swift 辅助程序的路径。会话所属的 AppServer 验证 bearer、能力类型及目标后，以自身可执行文件启动 `yhc serve native-use`。这个子进程向模型提供 stdio MCP，并为浮窗提供独立的 Unix socket。它完成 Swift 绑定后才开始接受请求。[Desktop main](../../../desktop/main.cjs) · [AppServer 启动](../../../cmd/yhc/cmd/serve_app.go) · [能力挂载](../../../server/appserver/chat_browser.go) · [Go MCP 服务](../../../internal/nativeuse/serve_darwin.go)

| 所有者 | 对调用者的承诺 |
| --- | --- |
| AppServer | 每个会话单独持有挂载与私有目录。Computer 的工具门禁在接管时暂停，归还后要求先重新观察。 |
| Go MCP 子进程 | 串行处理模型请求。Computer 观察返回一次性版本、控件引用和该控件允许的动作。TextEdit 观察返回一次性文档版本。暂停会递增 epoch，作废旧版本，并等待已派发的写入结束。 |
| Swift helper | Computer 重验进程启动时间、窗口及控件。TextEdit 重验文件身份、窗口和编辑区。两者只采集所选窗口。 |
| 浮窗 | 使用私有目录内的 `0600` socket。取帧和接管请求携带当前 session、epoch。TextEdit 允许暂停与恢复，Computer 的模型门禁由 AppServer 管理。 |

helper 写入派发后发生取消或失联时，调用者会得到结果未知的提示，重新观察后才能决定下一步。MCP stdin 关闭会收回 socket 与 helper。协议错误和超时会终止该 helper 通路。[会话状态机](../../../internal/nativeuse/session.go) · [Swift 请求与进程回收](../../../internal/nativeuse/helper.go) · [窗口](../../../desktop/native-use/ComputerWindow.swift) · [文档](../../../desktop/native-use/TextEditWindow.swift)

### Desktop 从哪里加载浏览器依赖

| 用户入口 | 生产进程与依赖来源 |
| --- | --- |
| Open preview | AppServer 用自身可执行文件启动 `yhc serve browser-preview`。Go MCP 将七个固定工具发给宿主指定的 Node worker。guardian 启动带临时 profile 的本机 Chrome/Chromium，worker 通过匿名 CDP 管道控制获准的本机来源。浮窗继续使用同一私有控制 socket。 |
| Use Chrome | Desktop 仍需 Node、npm 和微软 Playwright 扩展。经用户选取 profile 并向扩展授权后，外部 `npx --yes @playwright/mcp@0.0.86` 提供已登录标签的工具。macOS 预览钩子使用 `createRequire(process.argv[1])` 从该 MCP 安装目录解析兼容的 Playwright。 |
| 开发与验收 | Desktop 的 Playwright 开发依赖用于驱动测试实包、测试浏览器及扩展授权界面。macOS 实包验收使用全新测试 profile。 |

浏览器安装在宿主系统上。隔离预览使用新建的私有目录和 profile，浏览器与 guardian 通过继承的管道交换 CDP 消息。模型看到的工具包括观察、相对路径导航、带版本的输入动作与截图。目录、浏览器进程和浮窗归当前会话所有。[AppServer 挂载](../../../server/appserver/chat_browser.go) · [Go MCP](../../../internal/browserpreview/serve.go) · [隔离页面](../../../desktop/browser-use/lib.cjs) · [进程回收](../../../desktop/browser-use/chromium-owner.cjs) · [扩展页面钩子](../../../desktop/browser-use/chrome-preview.cjs)

包清单和打包校验共同约束本地浏览器脚本。验收机从预置的 npm 缓存加载外部 MCP，部署时该固定版本及其依赖需要可从本机缓存或 npm 获取。[资源清单](../../../desktop/package.json) · [打包校验](../../../desktop/scripts/verify_packaged_artifact.cjs) · [实包验收](../../../desktop/browser-use/acceptance/README.md)

## 如何验证改动

在仓库根目录安装好 Desktop 开发依赖后，可分别检查后端接管顺序、浮窗焦点策略和隔离驱动断连。这些测试使用受控替身。实际按键和系统焦点由打包版验收中的原生前台编辑器核对。

```sh
go test -race ./engine/mcp ./server/appserver -run 'TestToolCallGate|TestTurnRetainsBoth|TestSessionCapabilit|TestChatBrowserChromeHandoff'
node --test desktop/test/chrome_preview.test.mjs desktop/test/floating_preview.test.mjs desktop/test/chromium_owner.test.mjs
```

在已准备好测试资产的 Mac 上运行 `npm --prefix desktop run acceptance:browser`，可一起验证两个共享标签上的目标跟随、人工接管，以及隔离 Chromium 在正常断开和异常退出后的回收。真实模型在隔离网页上的任务和 TextEdit 原生窗口各有独立验收入口。[打包版与真实模型验收说明](../../../desktop/browser-use/acceptance/README.md) · [TextEdit 窗口验收](../../../desktop/native-use/README.md)
