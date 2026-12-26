# 模型请求、输入转换与适配器

**Status:** current
**Last verified:** 2026-12-27

> **Ownership:** 说明引擎在派发前检查什么，各适配器怎样处理媒体、流式结果和用量。

先区分三种能力。YHC 能接收某种输入，Classic 消息能表示它，所选模型能正确处理它，这三项需要分别核对。比如给 GLM 发图片时，`glm-5.3-flash` 可以接收默认画质，`glm-5.3` 不能，显式指定画质也会失败。

| 观察到的情况 | 查哪里 |
|---|---|
| 请求在进入模型前被拒绝 | [输入与模型能力](#模型请求的能力约束) · [推理档位](model-providers.md#推理强度) |
| 文本重复、图片丢失、签名未续接 | [消息转换](#从-classic-转换为-agentic-输入) · [OpenAI 推理来源](#何时能续接-openai-私有推理) |
| 同一条流在不同模型下结束方式不同 | [适配器对照](#各提供方的适配器) · [工具调用何时提交](../runtime/model-and-tool-execution.md#流式输出何时提交) |
| 请求中断后无法确认用量 | [DeepSeek 诊断](#传输进度与用量) · [重启后核账](../../guides/usage.md) |

## 模型请求的能力约束

1. 引擎和会话保留与提供方无关的意图，例如推理档位。`engine/model` 记录模型能力、覆盖来源和允许的档位，适配器把有效值编码为请求选项。添加档位要同时有模型依据和适配器支持。profile 不能透传任意请求头或提供方 JSON。
2. [`SubmitPromptInput`](../../../engine/engine.go) 按字面处理[有序输入](../../../engine/prompt_input_admission.go)，不执行斜杠命令或解析 `@model`。可构造文本、图片、资源链接、嵌入文本和安全的嵌入图像。资源链接不会自动触发下载。
3. [图片校验](../../../engine/user_image_admission.go)最多接受 20 张 PNG、JPEG、WebP 或单帧 GIF。解码后每张最多 5 MiB、2500 万像素，每条输入共 10 MiB。要求无空白的规范 base64、匹配的 MIME、完整解码、文件结束后无附加数据。动态图、损坏图、格式不符或超限时，只返回位置和稳定的原因码。原文件名和本地路径不会发送或持久化。
4. 带图输入还要核对当前路由。具名 profile 用自身的有效能力和来源，旧式路由走 `PromptCapabilityResolver`。来源缺失、提供方不符、未知或不支持时，在 Hook、持久化和模型调用前拒绝，不能改用近似名称的目录项。

Hook 只看到拼接后的文字。若改写了文字，输入必须恰好含一个文本段。模型或 Plan 阶段变化、会话激活和关闭会推进路由代次，每次带图调用前再次校验。临时媒体引用只在本轮有效，结束或关闭时清除字节并失效。落盘与重放见[会话私有媒体](../state/transcripts.md#会话私有媒体)，媒体过大时另走[受限恢复](../runtime/recovery.md#media-size)。

## 从 Classic 转换为 Agentic 输入

引擎持有 `schema.Message`，直到选定提供方后才由 [`agenticChatModel`](../../../engine/provider/provider.go) 转为 `schema.AgenticMessage`。`UserInputMultiContent` 为空时只转换 `Content`。已有分段时，以分段为准，按原顺序转换，不再附加一次 `Content`。

| Classic 分段 | Agentic 内容块 | 保留的信息 |
|---|---|---|
| 文本 | `UserInputText` | 原文，包括空字符串 |
| 图片 | `UserInputImage` | 唯一的 URL 或 base64 来源、MIME 和画质 |
| 音频或视频 | `UserInputAudio`、`UserInputVideo` | 唯一来源和 MIME |
| 文件，包括 PDF | `UserInputFile` | 唯一来源、MIME 和可选文件名 |

空消息指针、载荷与类型不符、未知类型、媒体来源缺失或不唯一、base64 缺 MIME，都在规范化请求选项前返回 `AgenticInputConversionError`。此时 `Generate` 和 `Stream` 对内层模型的调用次数都是零。不会删掉出错的片段再发送。任意 `Extra`、废弃媒体扩展和项目路径不会随输入块转发，公开错误只含有界索引和原因码。

### 何时能续接 OpenAI 私有推理

一次完整的 `Generate` 或成功聚合的流可以在持久化结算前产生私有的 `assistant-origin-binding/v1`。它绑定物理记录及版本、消息位置、逻辑助手 ID、完整消息摘要，并记录实际的提供方、账号、API 家族、API 模型、路由摘要和不透明的凭据来源。

派发前重新解析凭据。路由表按解析次序发布不可变客户端，并维护账号当前版本，防止更早的解析覆盖较新的账号配置。转换前同时验证两者，只为该客户端的本次尝试生成内部凭据。只有来源完全匹配时，克隆的消息才带类型化的 `AgenticResponseMeta.OpenAIExtension`。公开的 `Message.Extra` 不能授予续接权限。

- 缺失、损坏、不匹配或旧版记录仍可打开。发往 OpenAI 或 OpenCode Go 前移除未经验证的推理和签名。两者使用相同的 Responses 协议，仍分别检查提供方身份，不能跨提供方续接私有推理。
- 失败、取消、部分输出或持久化失败不产生来源。打开、创建分支、重写、修复或恢复时，必须从已验证的物理来源重新绑定。摘要和已改写的消息不能继承。
- 私有记录、标记、推理和签名不进入公开持久化条目、导出、ACP 线路或客户端与任务展示。拒绝时仅报告有界计数和原因码。参见[输入转换和来源验证的交付记录](../../history/models/message-origin.md)。

## 各提供方的适配器

兼容的端点不保证相同的参数或结束条件。桥接层保留仅含结束信息的块，把 Claude 的停止原因、OpenAI 与 Ark 的状态和未完成原因、Gemini 的结束原因，以及 DeepSeek、GLM、Kimi、Qwen 的扩展结束原因交给 `schema.ResponseMeta.FinishReason`。执行层统一判断截断、失败和工具提交。工具参数按提供方声明的增量或累计模式组装。

| 适配器 | 请求范围 | 如何判定流已结束 |
|---|---|---|
| [DeepSeek](#deepseek-responses) | Flash 支持图文，V4 Pro 只接收文本 | 有序到达 `response.completed` 或 `response.incomplete`，后者仍须判定是否截断 |
| [GLM](#glm-chat-completions) | 5.3 系列，只有 Flash 和 FlashX 接收多模态输入 | 必须有结束原因及 `[DONE]` |
| [Kimi](#kimi-k3) | K3 文本、普通推理和函数工具 | 核对响应 ID、事件顺序和终态快照，完成后才交付函数调用 |

### OpenCode Go

[官方协议入口](https://opencode.ai/docs/console/harnesses#base-urls)支持 Responses。`agenticopencodego` 默认向 `https://opencode.ai/inference/go/openai/v1/responses` 发送请求。[客户端](../../../engine/provider/provider.go)使用已解析的 Go 端点、凭据和模型，通过 Eino 的 Responses 实现发送文本、支持的图片和函数工具，SDK 自动重试次数为零。流式用量和结束信息走现有 Responses 转换。[离线测试](../../../engine/provider/opencode_go_test.go)覆盖单次请求、流式结果、同名备用路由和推理来源。

[Go 专用客户端](../../../engine/provider/opencode_go_transport.go)按[订阅要求](https://opencode.ai/docs/console/go/#where-can-i-use-it)以 `yhc` 标识自己，用 `x-opencode-session` 发送会话 ID 的摘要。同一会话恢复后沿用该值，切换会话时随之切换。独立调用没有引擎会话 ID 时，使用该客户端独有的随机标识。客户端不跟随重定向。

[能力表](../../../engine/model/opencode_go.go)以订阅目录中的确切型号为准。未知型号不继承同名原厂模型的档位、图片能力和价格。账号可用性、配额和实际计费请查 [OpenCode Go](https://opencode.ai/docs/console/go/)。

### Claude 兼容端点

[兼容处理](../../../engine/provider/claude_compat_transport.go)只针对规范化后发送到 `https://api.deepseek.com/anthropic/v1/messages` 的 POST 请求。它将 `haiku`、`sonnet`、`opus` 映射到对应的 `claude-` 前缀名称，并移除工具中恰好等于 `custom` 的 `type` 字段。名称、描述和输入定义仍保留。Anthropic 和其他代理继续使用原始格式，不移动凭据或自动切换协议。

### DeepSeek Responses

[`agenticdeepseek`](../../../engine/provider/agenticdeepseek/model.go) 直接实现 [Responses](https://api-docs.deepseek.com/zh-cn/guides/responses_api/)。每次发送获准的完整历史，不依赖 `previous_response_id` 或 `store`。`response.failed`、畸形事件、截断及旧式 `data: [DONE]` 都让尝试失败。适配器选择依据见[版本对照](../../migration/reference/models/deepseek-responses-adapter.md)。

YHC 为 `deepseek-flash` 和 `deepseek-v4-pro` 使用 1,048,576 的上下文上限及 393,216 的最大输出。默认路由、`deepseek` 短名和选择器使用 `deepseek-flash`。`deepseek-v4-flash` 和 `deepseek-v4-flash-vision-exp` 保留图像能力和后继提示，保存过的显式身份仍按原名恢复。`LookupExactCapabilities` 不会因自定义名称含有相同子串而授权。

**图像传输。** [视觉输入](https://api-docs.deepseek.com/zh-cn/guides/vision/)保留文本与图片的顺序。Classic 桥接可传 HTTP(S) 地址和 base64，直接调用适配器还可以传 Files 的 `file_id`，工具结果也能带图。请求大小、单图大小、张数、地址、MIME、画质和文件 ID 在派发前检查。

对省略画质或 `auto` 的内联 PNG，YHC 会尝试构造[仅本次发送使用的副本](../../../engine/provider/agenticdeepseek/image_transport.go)。原图须合法且在 256 KiB 到 5 MiB 之间。副本保持比例，长边最多 8192 像素，总像素最多 1,690,000。不透明图用质量 85 的 JPEG，透明图用 PNG。只有大小至少减半才替换。`high`、`original` 和持久化原件保留原编码。

[图像处理](../../../engine/internal/mediaimage/transport.go)不会自动上传、远端留存或跨请求缓存。直接使用 SDK 时需主动开启 `Config.OptimizeImageTransport`。可对照 `TestDeepSeekLargeAutoPNGUsesBoundedTransportCopy` 和 `TestDeepSeekFlashRichTurnSurvivesHistorySnip`。

#### 传输进度与用量

`Unwrap` 保留原始错误，公开信息只给有限的 `reason` 和 `phase`。跟踪点依次覆盖 DNS、连接、TLS、上传、请求发完和响应头。并发连接中晚到的事件不能让进度倒退。`request_sent` 表示上传完但没有收到首字节，`response_headers` 要求 `GotFirstResponseByte`。已收到 HTTP 响应后读流失败标记 `response_body`。这些证据只说明当前 HTTP 跳的进度，不能断定上游、代理或网络哪一处出了故障。

标准 `*http.Transport` 使用提供方共享的副本，Responses 和 Files 的 TLS 握手上限为 30 秒。显式 `HTTPClient` 和非标准全局 transport 保持原样。整体超时与取消仍生效。流失败诊断与已展示的助手内容分别保留，失败流中的工具调用不提交。

| 终态证据 | 如何处理 |
|---|---|
| 输入、输出、总量、缓存输入和推理计数齐全、非负且相符 | 保留回执，包括显式零值。失败响应也可结算有效用量，原失败仍然成立 |
| 缺字段、无效或流中断 | 缺少有效回执。已完成或未完成的响应可保留内容和状态，严格核算下保留预留款并在提交工具前停止 |
| `RunUsageRecord.Diagnostics` | 仅记录状态码、允许的请求与响应 ID 摘要、进度、已读字节、SSE 计数与序号、终态和用量是否出现及结束类型。断流前拿到的 ID 摘要可保留 |

流式调用通过 [`providerdiag.Observer`](../../../engine/internal/providerdiag/providerdiag.go) 和[用量记录](../../../engine/execution/run_usage_ledger.go)关联。观察器持锁同步交给用量侧，读取用量快照不反向获取观察器锁。诊断没有原始标识、地址、头、密钥、请求或响应文本，也不能改变结算、释放预留或授权重试。非流式调用和未接入的适配器省略此字段。

#### 文件和服务端工具

[`FilesClient`](../../../engine/provider/agenticdeepseek/files.go) 支持上传、分页列举、读取元数据和删除。上传先发 `purpose`，再发大小精确的文件。默认 `user_data` 下图片最多 64 MiB，其他文件 32 MiB。超出普通上限的图片须核对签名。`text_recognition` 和 `rich_layout_recognition` 用于[文档解析](https://api-docs.deepseek.com/guides/document_parsing/)，最多 100 MiB。可选的有效期从创建时算起，限一小时到 30 天。

直接使用 `NewFileIDDocumentBlock` 传入有序的 `input_file`，限 Flash 和最多 20 个文档引用。拒绝 URL、base64 文档和系统角色文档。文件格式、页数、解析文本大小和账号并发还受服务端约束。断线后解析仍可能完成并计费。客户端不会自动重传，调用方负责删除远端资源。

[`ApplicationConfig`](../../../engine/provider/agenticdeepseek/application.go) 和 `WithApplicationConfig` 可在 Flash 显式启用 `deepseek_web_search`、`deepseek_read_url`、`safety_check` 及会话标题。单次调用的空配置取消继承值。`provider.NewChatModel` 可传递这些选项。CLI、TUI、ACP 和桌面设置不会自动开启它们，也不会替代本地搜索工具。

- 服务端搜索和读网址可与本地函数共存。只派发本地函数。终态元数据保留标题、按 Unicode 码点标记的引用及位置、搜索与读取次数和服务端工具项。Classic 桥接保留公开的应用元数据和索引。缺少有效索引时按原顺序回放，元数据不能注入调用或授权续接。
- 启用应用能力时，提前拒绝不兼容的结构化输出、top logprobs、强制函数和保留名称。安全检查可选 `low` 或 `high`。后者最多缓存 32 MiB 序列化块，等终态裁决后再放行，拒绝、失败或截断时不泄露部分内容。放弃等待须取消上下文。
- `PrepareBudgetStream` 拒绝已开启的服务端工具，因为仅凭 token 不能为额外步骤和费用设上限。显式 `tool_choice: "none"` 关闭这些工具。次数不能用作金额回执，文档解析另计。
- [DeepSeekMedia](../../../engine/provider/deepseek_media.go) 单独提供 PCM WAV 转写、完整 WAV 合成和分页 OCR，可按[秒、字符或页计量](../runtime/budgets-and-limits.md)。`latest_reminder` 不在 Responses 中。

### GLM Chat Completions

[`agenticglm`](../../../engine/provider/agenticglm/model.go) 直接使用 [`/chat/completions`](https://docs.bigmodel.cn/cn/guide/models/vlm/glm-5.3-flash)。只接受 `glm-5.3`、`glm-5.3-flash` 和 `glm-5.3-flashx`。保留历史 `reasoning_content`，默认发 `thinking.type=enabled` 并设 `clear_thinking=false`。流式工具调用启用 `tool_stream`。

Flash 和 FlashX 接受 HTTP(S) 或 base64 图片、HTTP(S) 视频，以及 URL、base64 或 `file_id` 文件。画质省略或为 `auto` 时不发送画质字段。按本次调用最终模型验证。强制工具选择、多模态工具结果和畸形响应均不降级重试。

结束原因之后仍可有纯用量事件。收到 `[DONE]` 后校验并发布一次用量。缺失保持未知，异常数值不能记作零。缓存输入和推理输出在回调及 Classic 转换中保留。人民币价格不写入旧的美元字段。按[原币种估算](../../guides/limits.md#费用阈值与发送前预留)，离线核对可查[计价脚本](../../../scripts/terminal_bench/native_cost.py)。

[`FilesClient`](../../../engine/provider/agenticglm/files.go) 支持 [Files](https://docs.bigmodel.cn/api-reference/%E6%96%87%E4%BB%B6-api/%E4%B8%8A%E4%BC%A0%E6%96%87%E4%BB%B6) 上传、按用途分页列举和删除。指定精确大小，上限 20 MiB。文件扩展名须与用途匹配，由客户端确定 MIME。`agent` 用于 Agent API，聊天中的 `file_id` 使用 `user_data` 支持的文档。远端 ID 由调用方管理，不进入会话状态。

### Kimi K3

[`agentickimi`](../../../engine/provider/agentickimi/model.go) 只为 `kimi-k3` 构造 [Responses](https://platform.kimi.ai/docs/api/responses) 请求。上下文上限 1,000,000，输出上限 131,072。K3.1、K2.x、媒体、命名空间工具、自定义或服务端工具和强制工具选择均不在此范围。省略固定采样字段，显式请求 `5m` 隐式缓存写入。以 `reasoning_text` 回放跨轮推理，拒绝签名和非空加密内容。

SSE 可以逐步交付文本和推理。截断和快照冲突使调用失败，禁用重定向和隐藏重试。用量必须有完整有效的计数。缓存读写是互不重叠的输入子集，推理是输出子集。回调和 Classic 桥接不重复计量。缓存时长只在实际返回时记录，显式零次写入与字段缺失分开，失败终态也可保留回执。缺失的美元价格保持未知。

GLM 和 Kimi 的空闲流都要取消请求上下文并关闭读取器。仅关闭读取器不能打断 HTTP 读取。离线 HTTP、SSE 和工具循环测试能验证转换与顺序，不能据此推断真实账号可用、已计费或具有足够预算。
