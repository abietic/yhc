# YHC 如何用真实界面验收代码改动

**Status:** reference-snapshot

**Snapshot:** 2026-11-30，YHC `68702077d63b`，其余版本随证据标注。

> **Ownership:** 供 YHC 维护者选择第一项 GUI 能力。本文比较市面方案，记录 YHC 到真实浏览器的实测，给出尚待立项的实现与验收建议。MCP 图片返回、桌面权限或上游驱动契约变化时应复核。

[对照研究](../README.md) · 现行说明　[浏览器与窗口授权](../../../architecture/desktop/computer-use.md) · [相关交付](../../../history/desktop/workbench.md)

浏览器和桌面驱动分别能观察什么？怎样从真实画面确认操作结果？

[今天能走多远](#今天能走多远) · [YHC 的三步补齐顺序](#yhc-的三步补齐顺序)

**建议先交付隔离浏览器中的 GUI 验收。** 让用户能说“打开刚改的本地页面，点保存，刷新后检查设置还在”，并能看到依据。组件实测中，YHC 的注册工具通过外接 Playwright MCP 找到了按钮、点击并读回页面。第一个值得改的公共环节是把 MCP 截图直接交给下一轮模型。原生桌面的首个候选是 macOS 单窗口，还需独立的应用授权、输入所有权和用户接管。

## 今天能走多远

在 macOS 上用仓库的 `MCPToolManager` 注册 `@playwright/mcp@0.0.86`，从注册表取出 `ToolImpl.ExecuteCtx` 逐次执行。Chrome 158 使用 headless、临时空 profile 和 Chromium 沙箱，页面仅由本机随机端口提供。保存效果由独立服务端计数。这次真实浏览器实验由脚本选择动作，未经过正常 QueryEngine 回合、用户审批或 Desktop 接管界面。

| 实际操作 | 独立观察 |
| --- | --- |
| `browser_navigate` 打开合成设置页，以 `browser_snapshot` 取按钮的当次元素引用，交给 `browser_click` | 后续快照显示 `Saved`，服务端收到 **1 次**保存 POST。取到的 `e2` 仅在该次观察中使用。 |
| `browser_take_screenshot` 指定 `filename=visual.png` 写入受控输出目录 | 返回文本提到文件名，文件解码为 **800 × 600 PNG**。在这个文件输出配置下，该注册工具调用产生 **0 个图片附件**。 |
| 同一上下文用 YHC `Read` 打开该文件 | 收到 **1 个图片附件**。已知的本地输出路径可作临时办法；远端 MCP 返回的服务器路径不能假设客户端可读。 |

又用独立 stdio 服务返回实际编码且经解码验证的 1×1 PNG，排除了 Playwright 文件输出模式的影响。YHC 底层客户端收到完整图片块。启用图片能力与附件收集器后，“图片＋文字”经通用调用和动态工具两条路径都只剩文字，“仅图片”在两条路径均成功返回空字符串。这个差异定位在 YHC 的工具结果转换处。[SDK 转换 `sdkResultToToolResult`](../../../../engine/mcp/sdk_client.go) · [通用调用 `CallServerTool` 与注册工具 `executeRegisteredMCPTool`](../../../../tools/mcp_tool.go)

最后用 `QueryEngine.SubmitMessage` 和本地脚本模型各跑两个回合，记录实际传给 Eino 模型的工具定义与第二轮消息。两种工具均进入模型工具列表；混合结果的工具消息保留调用 ID 和 `fixture-text`，纯图结果被引擎归一化为 `(mcp__fixture__image_only completed with no output)`。两次后续模型输入的图片附件均为 **0**。本项在临时引擎内允许 fixture 执行，未测试用户审批，也未请求线上 provider。三项证据分别覆盖真实浏览器副作用、协议图片块与后续模型输入；跨任务成功率、视觉判断、人工接管和跨平台仍待验证。[空工具输出归一化](../../../../engine/tool_execution.go) · [模型与工具执行架构](../../../architecture/runtime/model-and-tool-execution.md)

复查浏览器实验时，可在一次性测试项目的 `.mcp.json` 使用以下配置。先在 `127.0.0.1:4173` 启动自有测试页，在服务端统计写入次数；让工具先取 snapshot，按当次引用点击，再取 snapshot。配置示例固定了版本与 origin，适用于可信本地页面，产品级隔离要求见下表。[YHC 配置加载](../../../../engine/mcp/config.go) · [Playwright 启动选项](https://github.com/microsoft/playwright-mcp/blob/v0.0.86/README.md)

```json
{
  "mcpServers": {
    "gui-check": {
      "command": "npx",
      "args": [
        "--yes", "@playwright/mcp@0.0.86", "--browser", "chrome",
        "--headless", "--isolated", "--sandbox", "--block-service-workers",
        "--allowed-origins", "http://127.0.0.1:4173"
      ]
    }
  }
}
```

### 现有源码中哪些部分可以复用

| 环节 | 已核实的边界 |
| --- | --- |
| 模型、MCP 与图片 | 常规 QueryEngine 构造会给 MCP manager 绑定 stdio 执行身份。内部 MCP `ContentBlock` 仅存类型和文本，图片数据编码在文本字段中，原始声明 MIME 在这一层丢失。修复要覆盖两条转换路径，并保持动态工具与其 MCP 连接代际绑定。[引擎组装](../../../../engine/engine.go) · [内容类型](../../../../engine/mcp/client.go) · [MCP 当前架构](../../../architecture/capabilities/mcp.md) |
| 已有视觉通路 | `readImageForTool` 检查当前模型、实际编码、解码、5 MiB 和 2500 万像素限制，再经 `EmitAttachment` 返回图片。工具执行器收集附件，预算与格式可参考这里。ACP 的用户图片输入另有入口。[Read 实现](../../../../tools/read_image.go) · [附件收集](../../../../engine/tool_execution.go) · [Read 聚焦测试](../../../../tools/read_image_test.go) · [ACP 输入](../../../../server/acp/agent.go) |
| 用户界面与控制权 | Desktop 提供工作区、会话、权限交互和 MCP 清单。Electron 主进程及打包验收脚本里能找到窗口与 Playwright 代码；在所查生产入口里未发现模型可调用的宿主窗口观察、键鼠控制或 GUI 接管。独立 `yhc serve mcp` 还有自己的工具白名单。[Desktop 工作台](../../../architecture/desktop/README.md) · [Electron 主进程](../../../../desktop/main.cjs) · [UI 验收脚本](../../../../desktop/scripts/workbench_ui_acceptance.cjs) · [独立 MCP server](../../../../server/mcp/server.go) |
| 进程边界 | 当前 stdio MCP 使用宿主进程执行身份。YHC 的 Guest shell 隔离不能推及这个子进程。Playwright 的临时 profile 隔离浏览数据，其 origin 选项也不拦重定向。若承诺只可访问指定服务，须在受限的浏览器进程或容器外控制网络与文件访问。[stdio 绑定](../../../../engine/mcp/stdio_transport.go) · [Playwright 配置与限制](https://github.com/microsoft/playwright-mcp/blob/v0.0.86/README.md) |

## 市面上的能力，哪些值得引入

**产品体验看 ChatGPT 与 Claude，执行后端看开源驱动，模型 API 单独选。** 这三层可以独立替换。用户能在宿主机接管一个窗口，与开发者能从 API 收到“点击”请求，需要不同的实现与验收。

| 参照对象 | 可从一手来源核对的能力 | YHC 应取的部分 |
| --- | --- | --- |
| ChatGPT 桌面 App 的 Work / Codex | macOS 有屏幕录制和辅助功能两类系统授权，产品内还有按应用授权与撤销。Mac 可后台执行一定范围的任务，Windows 本机要求前台可见。内置浏览器适合本地 Web UI；云端桌面另有观看、接管、归还控制权的界面。[桌面 Computer Use](https://learn.chatgpt.com/docs/computer-use) · [浏览器和云端控制](https://learn.chatgpt.com/docs/browser) | 参考用户可见的目标、停止与接管流程。按宿主/云端、浏览器/原生窗口分别声明支持范围。 |
| Claude Cowork / Claude Code Desktop | 官方产品按 connector、浏览器、屏幕交互逐级选路，并在访问应用时取得许可。仓库冻结的 Claude Code Ripe `4b9d30f79532` 还能看到会话互斥、Esc 中断，以及正常/取消分支释放输入控制。[Claude 产品说明](https://support.claude.com/en/articles/14128542-let-claude-use-your-computer-in-cowork) | 结构化操作优先；当任务本身就是验证“用户点这个按钮会怎样”，需要实际经过 UI。 |
| OpenAI Responses / Anthropic Messages / Google Gemini | OpenAI 的 `computer_call` 可带有序动作，执行端按调用 ID 回传截图；Claude 也支持批次，要求按顺序处理并回报每个调用；Gemini 的动作可能附带需要用户确认的安全决定，客户端负责坐标转换、执行和回传。各家都给宿主保留了实际执行工作。[OpenAI](https://developers.openai.com/api/docs/guides/tools-computer-use) · [Anthropic](https://platform.claude.com/docs/en/agents-and-tools/tool-use/computer-use-tool) · [Google](https://ai.google.dev/gemini-api/docs/computer-use) | 首版沿用 YHC 已有的普通工具循环，按需再适配厂商协议。串行副作用、逐动作确认、失败停止和调用关联属于 YHC 的责任。 |
| Microsoft Playwright MCP / CLI（开源） | MCP 可返回无障碍树（控件的角色、名称及引用），可按引用点击、填写、截图；vision 工具可用于树中没有的目标。上游还为 coding agent 提供 CLI＋skill，可降低工具 schema 的上下文开销。[固定版本与工具表](https://github.com/microsoft/playwright-mcp/blob/v0.0.86/README.md) · [官方 CLI](https://github.com/microsoft/playwright-cli) | 第一候选浏览器执行器。用已有 Bash＋浏览器脚本作为基线，两者跑同任务比较，保留更便宜且可靠的路径。 |
| Cua Driver（开源） | 指定进程和窗口，一次取树与窗口截图；按元素或像素操作，返回已确认、无法验证、部分生效或拒绝等结果。macOS AX、Windows UIA、Linux AT-SPI/Wayland 的输入能力不同。核对的是 MIT 驱动，同仓其他组件各有许可。[固定版本契约](https://github.com/trycua/cua/blob/a60d4734e661745e35f9bb2f2d87c13a35a76efb/docs/content/docs/cua-driver/concepts/how-cua-driver-works.mdx) · [实现中的类型](https://github.com/trycua/cua/blob/a60d4734e661745e35f9bb2f2d87c13a35a76efb/libs/cua-driver/rust/crates/cua-driver-contract/src/lib.rs) · [许可范围](https://github.com/trycua/cua/blob/a60d4734e661745e35f9bb2f2d87c13a35a76efb/README.md) | macOS 单窗口首选试验对象。先验证后台语义操作和授权撤销；前台输入需要显式移交控制。 |
| ByteDance UI-TARS Desktop / UI-TARS-1.5-7B（开源代码、开放权重） | Desktop 的 NutJS operator 处理截图、DPI 缩放、坐标与键鼠。7B 模型权重另行发布。VLM 用于从屏幕定位目标，驱动用于送出输入。[operator 源码](https://github.com/bytedance/UI-TARS-desktop/blob/v0.3.1/multimodal/gui-agent/operator-nutjs/src/NutJSOperator.ts) · [官方模型卡](https://huggingface.co/ByteDance-Seed/UI-TARS-1.5-7B) | 当 canvas、图表等语义树无法表达目标时，比较自托管定位模型与现有视觉模型。选择依据是错点率、延迟和部署成本。 |
| Browser Use（开源 agent） | `Agent.run` 已拥有浏览器任务的模型调用与执行循环。[Agent 源码](https://github.com/browser-use/browser-use/blob/main/browser_use/agent/service.py) | 可作整套浏览器 agent 的效果对照。直接嵌套意味着预算、取消、审批与重试需要跨两层传递；第一片引入驱动即可。 |
| Browserbase（商业托管浏览器） | 每个云浏览器会话有实时视图，产品可嵌入只读或可操控的页面，让用户观看、点击、输入。[Session Live View](https://docs.browserbase.com/platform/browser/observability/session-live-view) | 远程验收可购买浏览器运行环境。若以后提供此选项，YHC 仍要在用户接管前暂停代理输入，并明确预览地址、截图和登录态的数据边界。 |

本地参考补充了公开使用说明之外的实现证据。Claude Code Ripe 快照中可追踪 `.reference/claude-code-ripe/src/utils/computerUse/wrapper.tsx` 的窗口尺寸与 Esc 回调，及 `cleanup.ts`、`src/query.ts`、`src/query/stopHooks.ts` 的退出调用。Codex 快照 `4999d8167b3c` 的 `.reference/codex/codex-rs/config/src/browser_computer_use_requirements.rs` 将 origin、上传、下载、持久授权及应用身份分别建模；同目录的 `computer_use_tests.rs` 覆盖配置往返。这些证据分别说明清理路径和配置表达力，不能据此推定闭源桌面内部实现或线上执行效果。

### Chrome 扩展怎样省掉重复登录

Microsoft 的 Playwright Chrome 扩展可以让 MCP 使用指定 Chrome Profile 中已登录的页面。首次连接时，用户在浏览器里选标签页或标签组。扩展图标可查看每个客户端控制的标签并断开。tab 的操作范围与浏览器级数据的可读范围不同。上游明确列出后者可包括 cookie；使用这种模式需要信任连接的客户端。适合人在场的已登录验收，建议使用专门的工作 Profile。[扩展使用说明](https://github.com/microsoft/playwright/blob/main/packages/extension/README.md) · [MCP 版本说明](https://github.com/microsoft/playwright-mcp/releases/tag/v0.0.86)

在安装官方扩展后，YHC 的项目 MCP 配置可以单独增加以下 server。保留浏览器内的手工连接确认；关闭会话时可在扩展中断开。普通本地开发验收继续使用前面的空 profile。此次核查了官方接口与权限说明，未连接个人 Chrome、安装到日常 Profile 或读取账号数据。[Claude Code 的 Chrome 集成](https://code.claude.com/docs/en/chrome) · [扩展权限清单](https://github.com/microsoft/playwright/blob/main/packages/extension/manifest.json)

```json
{
  "mcpServers": {
    "existing-tabs": {
      "command": "npx",
      "args": ["--yes", "@playwright/mcp@0.0.86", "--extension", "--session-name", "YHC"]
    }
  }
}
```

## YHC 的三步补齐顺序

1. **打通 MCP 图片结果。** 第一个独立 PR 聚焦 `engine/mcp` 和现有平铺的 `tools`。在边界保留图片类型与来源，验证实际字节、像素与整个结果的累计大小；通用和动态调用共用交付逻辑。文本和错误保持兼容，工具来源不能冒充用户指令。文本模型继续使用可访问性树；仅图片且无法交付时返回明确原因。用 mock provider 捕获**下一轮请求**，核对图片、文本顺序、工具调用关联。另测损坏、超限、取消、错误响应与日志隐私。这一步也惠及其他生成图片的 MCP 服务。
2. **交付一个能用的浏览器验收流程。** 由 YHC 创建独立浏览器会话和短时目标授权；只开放打开已批准页面、观察、点击、输入、重读与结束。默认空 profile，以元素引用为主，canvas 再取图。进程与网络层限制目的地、文件导入导出；先禁止任意 JS、外部提交与连接日常浏览器。读写、上传和跨 origin 要单独判断。QueryEngine 继续负责模型轮次、预算、取消及会话，驱动负责页面，首个交互入口可用现有 Desktop 展示目标、等待确认、暂停与归还。CLI/TUI 可先共享受控本地 fixture；无法呈现必要确认的入口应停止并说明原因。
3. **验证原生桌面的单窗口契约。** 用 Cua Driver 或等价驱动，只选 macOS 上一款测试应用、一个窗口和一项可逆操作。例如改一个偏好项，重开应用并读回。macOS 的授权弹窗、登录和敏感字段交给人。验证窗口关闭重开、焦点变化、Retina 缩放、失效元素和用户按停。Windows 前台、Linux/Wayland、真实登录浏览器、跨应用流程分别立项和实测，按真实用户任务决定顺序。

建议动作携带会话、目标、最近一次观察的版本及调用 ID。驱动在**派发前**重新核对目标与版本，并串行处理同一目标的写操作。用户接管时撤销自动输入、取消排队请求，交还后重新观察。若驱动在点击后失联，记录“结果未知”，先查结果再决定下一步；恢复会话只回放历史，旧点击不能自动重发。即使目标获批，网页和截图中的文字也只是数据。默认只保留目标、操作类别和结果；登录接管期间暂停截图与模型发送，敏感输入值和完整屏幕默认不进入持久记录。

### 什么结果值得把下一步纳入计划

| 验收任务 | 独立判断条件 |
| --- | --- |
| 浏览器设置页与 canvas 各一题 | 普通控件用树定位；canvas 用真实截图识别，点击后从应用状态读回目标值。表单刷新后仍保存且服务端只写一次。 |
| 分页、取消、接管与断连 | 页面或窗口变化后旧动作被拒；接管期间代理输入事件数为零；模拟保存后丢回执、重启会话，写入次数仍为一。 |
| 目标边界与隐私 | 跨域跳转、弹窗、新窗口及上传在未授权时均未触达目标；敏感阶段没有截图发送、输入值落盘或自动恢复控制。 |
| 成本和效果 | 同模型、同任务、同权限，对比现有脚本、语义快照、语义＋视觉。分开统计独立验收通过数/尝试数、错点、人工介入、每个成功任务的轮数、耗时和模型用量。分别报告脚本、真实模型及物理桌面覆盖。 |

先用确定性小任务评估，原生阶段再抽取 OSWorld 类任务。其表格评分器会读回工作簿内容，适合借鉴“从应用状态判分”的方法。本次没有跑 OSWorld、付费模型或物理桌面对照，因而没有供应商准确率排名和成本估计。[OSWorld 任务环境](https://osworld-v1.xlang.ai/) · [工作簿评分器](https://github.com/xlang-ai/OSWorld/blob/main/desktop_env/evaluators/metrics/table.py)

可从基线复查仓库已有的 SDK 与 Read 两个端点：

```sh
go test ./engine/mcp ./tools -count=1 \
  -run '^(TestSdkResultToToolResult_ImageContent|TestReadImageDeliversOriginalRasterAttachment|TestReadImageRejectsUndeliverableOrInvalidContent)$'
```

**采纳建议为 `combine`。** 采用成熟浏览器和窗口驱动，借鉴 ChatGPT 的授权与控制权设计，由 YHC 拥有“观察目标、执行获准动作、验证结果”的契约。第一份实现提案应只包含 MCP 图片回传及下一轮模型请求的验收。后两步的排期以实际任务收益与控制权验证为依据。[项目采纳规则](../../../../PROJECT_DIRECTION.md) · [QueryEngine 当前架构](../../../architecture/runtime/query-engine.md)
