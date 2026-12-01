# 浏览器真实模型验收

这个 harness 用一次性 loopback 网页和一次性工作目录验证三类真实模型任务。它不读取个人浏览器 Profile、Cookie 或 API key，也不会把模型输出当作成功依据。

每个 case 都创建私有工作目录与 `.mcp.json`，再直接调用打包的 `desktop/resources/bin/yhc exec`。可用 `YHC_BROWSER_MODEL_BIN` 指向另一个绝对路径的生产二进制。开始模型回合前，harness 用生产 `yhc mcp get local-browser` 核对隔离项目配置。CLI 明确禁用内建工具，只留下此工作目录配置的 `mcp__local-browser__*` 工具，且 JSONL 必须包含实际 `open`、`observe` 和 completed result。模型回合中的工具事件才是 MCP 运行时发布与调用的证据。harness 从独立服务器状态判定结果。

| Case | 独立判定 |
| --- | --- |
| `persist-refresh` | 保存后的值为 enabled，且保存后的独立 GET 至少两次，浏览器回读写入 `readback` |
| `handoff-login` | 模型打开 `/login` 后 control socket 完成 pause 和 resume，session 保持相同，登录后浏览器回读为 signed-in |
| `unknown-write` | 服务端只收到一次写入，断回执后至少一次 GET，浏览器回读为 committed |

每项模型回合最多 20 turns。整次三项验收最多 48 次 provider calls，并共享两分钟 wall-clock deadline。程序把只含聚合状态、计数、工具事件名称和 oracle 的 JSON 写到标准输出。示例命令中的 `> browser-acceptance.json` 由 shell 重定向完成，不保留模型文本、工具参数或凭证。

`handoff-login` 先等待模型在隔离页面打开 `/login`，再通过同一页面的私有 control socket 执行 pause，完成合成登录，最后 resume。页面没有登录提交控件。脚本只能在确认 pause 后通过随机 sidecar token 调用合成登录端点。设 `YHC_BROWSER_SCRIPTED_HANDOFF=1` 可启用该步骤，报告会标记 `actor: "scripted-synthetic"` 并记录 pause/resume epoch。它不是个人账号、真实 SSO 或二次验证的替代。

默认使用打包的生产 YHC 二进制和 `/Applications/Google Chrome.app/Contents/MacOS/Google Chrome`。可用环境变量覆盖两者的绝对路径。模型仍由标准 YHC provider 解析处理，fixture 生成的空 HOME 阻止用户级 MCP 配置混入。环境 provider 配置照常可用，harness 不会读取或输出其值。

```sh
export BROWSER_USE_CHROMIUM_EXECUTABLE='/Applications/Google Chrome.app/Contents/MacOS/Google Chrome'
export YHC_BROWSER_SCRIPTED_HANDOFF=1
export YHC_BROWSER_LIVE_MODEL_ACCEPTANCE=1
node desktop/browser-use/acceptance/run-model-acceptance.cjs > browser-acceptance.json
```

未设置 `YHC_BROWSER_LIVE_MODEL_ACCEPTANCE=1`、缺少生产二进制或 Chromium 时，输出 `model_execution: "blocked"` 和失败 oracle，退出码为 2。显式开关避免普通本地测试意外产生 provider 调用。provider 未配置、模型不调用本地浏览器工具、模型未完成确认页观察、接管未抵达、刷新证据不足、重复写入、或 CLI 非零退出也都会失败。报告记录 provider calls、provider duration、工具数与 wall-clock 时长。macOS 使用 `/private/tmp` 与 child `TMPDIR=/tmp`，避免 Unix socket 路径超长。报告中的 `fixture: "synthetic-loopback"` 始终说明它不是线上站点、真实账号或人工产品验收。
