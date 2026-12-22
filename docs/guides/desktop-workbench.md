# 在桌面工作台继续项目

**Status:** current

**Last verified:** 2026-12-22

> **Ownership:** 启动本机应用、选择工作区、继续对话，以及排查队列与后端中断。

只想查一段旧对话，可以直接[打开已保存的记录](#重新打开旧会话)。选中记录和发送下一条消息是两个步骤，后者才会尝试接续会话。

## 从源码启动

准备好 Go、Node.js 和 npm，在仓库根目录运行 `make desktop-dev`。首次启动可能需要下载依赖。仅查看已有记录时可以先停在首页。提交模型请求前，确认当前提供方、工作区和工具权限。

1. 选择 **New session** 或首页的 **Open workspace**，在系统窗口中选择一个可信目录。[新建后还在加载](#新建后还在加载)时，先看当前选中的工作区。要接续旧对话，直接从列表打开。
2. 先核对最后一轮结果。打开已有对话只加载保存的记录，不调用模型。按 **Send** 继续时，应用才会尝试激活会话并提交请求。如果旧模型配置已失效，激活可能失败。
3. 试着发送“只阅读 README，指出构建命令的出处”。请求可能计费。看 **Activity** 里的进度，需要确认时核对对话中的操作卡片。
4. 回合运行时，发送按钮变为 **Queue**。要补充文字，点 **Queue** 后确认条目已入队。用 **Remove** 移除尚未开始的条目，用 **Cancel** 请求取消正在执行的回合。

```mermaid
flowchart TD
    accTitle: 桌面查看历史与继续工作的分界
    accDescr: 选中历史可直接阅读。第一次发送才需要激活，运行中的后续输入可以排队。激活失败时先修正设置。
    Pick["选择已保存对话"] --> View["查看记录"]
    View --> Send{"按下 Send"}
    Send -->|否| View
    Send -->|是| Attach{"激活成功"}
    Attach -->|否| Check["检查配置与工作区"]
    Attach -->|是| Run["执行新回合"]
    Run -->|"运行中点 Queue"| Queue["后续文字排队"]
    Run -->|"本轮结束"| Result["核对本轮结果"]
```

## 新建后还在加载

在桌面工作台选好目录后，先看会话列表。服务端返回新会话后，工作台就会选中它。此时可能仍显示 **Opening**，等加载结束再发送。若在等待时选中另一条会话，原请求返回后应留在你最后选中的会话。

| 看到什么 | 怎么做 |
|---|---|
| **Creating session…**，新建按钮暂不可用 | 检查系统目录选择器是否还开着。取消选择会保留原会话。已经选好目录时，等待本次操作结束 |
| 仍停在原会话，工作台顶部有创建错误 | 先按提示检查目录和模型配置。若需更换凭据，按[启动前检查](#启动前检查)处理 |
| 新会话已出现，提示 **Session restored without complete history** | 会话已经创建，但历史或快照未读全。先核对这条会话里的内容，避免重复新建 |

配对的 Web 页面没有本机目录选择器。要换目录，回到桌面应用。排查窗口切换顺序时可查[加载过程中改选会话的示例](../superpowers/specs/2026-08-13-desktop-session-creation-activation-design.md#设计决定)。

## 在输入框旁打开工具

点 **Tools**，根据当前会话和宿主选择 **Browser**、**Computer**、**Goal** 或 **Browser control**。例如，要共享登录中的标签页，选择 [Browser → Use Chrome](chrome-extension-sessions.md)。要操作一个原生窗口，选择 [Computer → Use computer](../../desktop/native-use/README.md)。

在工具区按 Esc 会收起控件并保留草稿。已连接的目标和正在执行的目标任务仍显示状态。需要结束共享时点 **Disconnect**。

## 按任务查找

[修改共享设置](#修改共享设置) · [处理任务和队列](#发送排队与取消) · [语音与朗读](#录制草稿与朗读回答) · [后端中断](#后端意外退出) · [故障排查](#故障排查)

配对 Web 客户端可用 `yhc serve app --web` 启动。工作台共用会话界面，选择本机目录或管理凭据要回到桌面宿主。打包与进程测试见[桌面验收](../contributing/desktop-packaging.md)。

## 启动前检查

- macOS 的 Intel 和 Apple 芯片构建要求 macOS 13 或更新版本。共享原生窗口还要满足[额外条件](../../desktop/native-use/README.md)。
- 使用与本仓库兼容的 Go、Node.js 和 npm，准备一个可信工作目录。要实际调用工具，还需要支持工具调用的模型配置。
- 可通过启动环境提供模型凭据。桌面凭据配置依赖系统加密存储。首次没有已保存的配置时，启动不会主动读取钥匙串。首次保存或读取已有加密配置时可能出现系统授权提示。

要更换提供方配置，先关闭活动会话并等待目录选择完成。保存期间不能创建工作区。若上次创建失败且仍有待重试的目录，保存凭据并重启后端后，需要在重新打开的选择器中再选一次目录。取消选择不会创建会话。凭据保存失败时先处理报错。

## 只读浏览与扩展面板

只想列出已有会话时，可以选择内置只读窗口。下面两条命令分别用于切换和还原，运行其中一条后重启桌面应用。浏览器端继续使用完整工作台。

```sh
yhc plugins select desktopRenderer yhc.sessions
```

```sh
yhc plugins select desktopRenderer yhc.workbench
```

要在检查器显示项目、会话 ID、状态和模型，在仓库根目录执行 `yhc plugins install ./examples/plugins/session-facts`。等待下一次刷新后查找 **Session facts**。用 `yhc plugins disable session-facts` 从打开的桌面与配对 Web 窗口撤下该面板。参见[插件清单](../../examples/plugins/session-facts/plugin.json)、[界面选择](../architecture/runtime/core-module-composition.md#切换终端和桌面界面)和[面板生命周期](../architecture/runtime/core-module-composition.md#给工作台增加会话面板)。

## 修改共享设置

在侧栏选择 **Settings**，或按 Cmd/Ctrl + 逗号。这里和 TUI 的 `/settings`、CLI 的 `yhc config settings` 使用同一个设置服务。凭据单独管理，保存设置不会测试模型连接。

1. 选择 **User defaults**。要覆盖某个工作区，先打开该项目的活动会话，再选 **Workspace overrides**。
2. 查看已存值、生效值和来源。切换分类或搜索不会丢失未保存的输入。命名 profile 从宿主目录中选择。改用显式模型时，需要确认移除冲突配置。
3. 要重新继承，点 **Reset override** 或 **Use user default**。数值 0 和布尔值 false 也是有效覆盖。误操作可用 **Undo reset** 撤销。
4. 点 **Save changes** 才写入文件。版本冲突时保留草稿，核对其他人的改动后再 **Reload**。放弃未保存的编辑需要确认。

| 设置 | 何时生效 |
|---|---|
| 默认模型、提供方、回合上限与授权模式 | 新会话。输入框附近的模型、推理档位和访问控件只改变当前会话 |
| 主题与低动效 | 界面可预览生效值 |
| `prompt_suggestions` | 控制是否允许请求建议，保存时不会主动发起请求 |
| 凭据 | 优先使用宿主环境和已有配置。桌面保管的密钥只在提供方和端点一致时复用，Web 端仅显示宿主配置说明 |

浏览器编辑器接受不超过 `9007199254740991` 的非负十进制整数。超出范围时，使用终端或 CLI 更改，再重新加载，避免四舍五入。可改字段见[持久默认值](configuration-and-providers.md#编辑持久默认值)。

### 保存权限规则

按当前显示范围添加或移除规则，点 **Save** 一次提交。工作区范围由选中的活动会话决定。这里不能替代对话中正在等待的授权或 Plan 审批。

| 结果 | 如何处理 |
|---|---|
| 取消、放弃或版本校验被拒绝 | 本次批量修改没有提交，核对当前版本 |
| 网络故障或等待超过 15 秒 | 写入结果未知。保留草稿，显式 **Reload** 读取新版本，避免盲目重复提交 |
| `runtime_reload_failed` | 文件可能已写入，当前运行时未加载。先检查保存结果再处理加载问题 |

## 发送、排队与取消

在工作区内选择模型、推理档位和授权模式。发送后可以继续输入，迟到的回复只会清空当时提交且未被修改的草稿。普通发送失败时先核对活动记录，再决定是否重发。

运行、等待或停止期间，按钮会切换为 **Queue**。队列接受的是后续文本。相同的入队请求可凭接收记录重试，避免重复安排。列表按服务端版本更新，旧响应不能覆盖较新的队列。

需要决定时，使用对应的授权、提问、计划或重复调用卡片。直接发送一段 JSON 无法替代这些操作。

### 查看任务与子对话

在已激活的会话中打开 **Tasks**，刷新工作项和 Agent 执行记录。只有执行会话和线程身份完整时才能打开详情。终态输出预览上限为 64 KiB。

**Open conversation** 每次最多读取 32 条消息，显示窗口最多保留 256 条。查看子对话不会切换父会话或改变草稿、光标和撤销历史。遇到仅供回放、尚未派发、信息不完整或读取期间目标发生变化的记录，回到任务页刷新。

### 检查 MCP 与网页连接

MCP 面板只显示当前会话的服务、工具、诊断和版本。需要增删或重连时，按[扩展配置](extensions-mcp-skills-plugins.md)修改并核对会话生命周期。验收开发页面可用[隔离浏览器](../../desktop/browser-use/README.md)。已有登录态的页面参见[Chrome 操作](chrome-extension-sessions.md)。

### 补全命令与请求建议

| 操作 | 结果 | 是否请求模型 |
|---|---|---|
| 空闲时输入 `/mod`，按 Tab 补全 | 插入 `/model ` 并展示参数候选 | 否 |
| 在空草稿中点 **Suggest next step** | 生成一条临时建议 | 是，可能计费 |
| 对建议点 **Use** | 填入草稿，可编辑或撤销，不会自动发送 | 否 |
| 检查草稿后点 **Send** | 提交草稿 | 本地命令如 `/help` 不调用模型，普通提示会请求模型，可能计费 |

方向键预览命令，Tab 插入所选项或首项。只有选中了行，Enter 才会插入，否则保留换行。Esc 关闭菜单，Cmd/Ctrl+Enter 发送。输入法组字时暂停补全。Chromium 下补全可以作为一次原生编辑撤销或重做，兼容路径不保证撤销历史。

查看未激活的历史、回合进行中或等待决定时无法补全。旧建议会在输入、切换会话或运行状态改变后失效。规划模式、等待决定或目标用量尚未结算时无法请求建议。若会话启动时已关闭建议，重新启用后要新建会话。

### 让目标持续执行

在空闲的活动会话中打开 **Tools → Goal**，填写目标，可以附带正的 token 预算，再点 **Create and start**。暂停、恢复、继续、修改预算和清除是独立操作。目标版本有变化时先重新加载，清除需要确认。

- 活动回合中点 **Pause** 会请求取消，最终状态以运行时收尾结果为准。其他修改要求会话空闲且没有待审批计划。
- 目标已保存但首轮未启动时，重新加载后再判断是否显式继续。面板显示目标与用量状态，不会为上游调用预留费用。

## 录制草稿与朗读回答

桌面语音调用独立的 DeepSeek API，默认关闭。启动 Electron 前按需设置开关，修改后重启。录音或回答内容会发给相应的服务，可能计费。

```bash
export YHC_DESKTOP_RECORD_DRAFT=1  # Enable microphone recording and transcription
export YHC_DESKTOP_READ_ALOUD=1    # Enable read aloud on completed answers
export YHC_DESKTOP_SPEECH_PRICE_CARD="$PWD/desktop-speech-prices.json"
export YHC_DESKTOP_SPEECH_MAX_COST=1
```

将任一开关设为 `0` 可关闭对应功能。从启动环境提供 `YHC_DESKTOP_SPEECH_API_KEY` 或 `DEEPSEEK_API_KEY`。两项功能共用本地 AppServer 生命周期内的预算，币种取自价目表。重启后重新计数，调用前预留费用，计费不确定时暂停语音功能。

下面是带日期的 `upper_bound` 价目表格式示例。实际使用前请对照[服务商价目表](https://api-docs.deepseek.com/zh-cn/quick_start/pricing/)更新费率，保存到上面的路径。本地估算不能替代账单。

```json
{
  "version": 1,
  "currency": "CNY",
  "source": "https://api-docs.deepseek.com/zh-cn/quick_start/pricing/",
  "as_of": "2026-11-21T00:00:00Z",
  "window": "upper_bound",
  "routes": [
    {"provider":"agenticdeepseek","model":"asr","api_model":"asr","cached_input_per_million":"0","uncached_input_per_million":"0","output_per_million":"0","metered":{"unit":"audio_second","amount":"0.78","per":3600}},
    {"provider":"agenticdeepseek","model":"tts","api_model":"tts","cached_input_per_million":"0","uncached_input_per_million":"0","output_per_million":"0","metered":{"unit":"billing_character","amount":"3","per":10000}}
  ]
}
```

- 首次使用 **Record draft** 需要麦克风权限。录音保留在内存，点 **Stop and transcribe** 或录满 60 秒时会调用语音服务，可能计费。转写文字只追加到草稿。先检查，再发送或排队。**Cancel recording** 丢弃待处理录音。
- 成功完成一轮且能识别最终回答时才显示 **Read aloud**。点击后将可见回答发送给语音服务，**Stop reading** 取消生成或停止播放。
- 切换会话会取消未完成的语音动作。音频使用后丢弃，已插入的文字按普通草稿处理。

## 后端意外退出

看到 **Backend stopped unexpectedly. Restart YHC to reconnect.** 时，消息、活动记录和草稿仍可查看。旧进程的许可请求、问题、计划审批和取消控件不能在新进程中继续使用。

完全退出并重新打开 YHC。刷新页面、打开 Web 或重新配置提供方都不会重启后端。重新打开保存的会话，对照最后一条持久记录检查实际进度，再决定是否发送新指令。中断前屏幕上出现的流式文字可能还没有写入记录，旧回合不会自动继续。

## 关闭窗口与退出应用

macOS 上关闭最后一个窗口会保留应用和本地后端。从 Dock 激活 YHC，或再次启动同一个应用，可恢复最小化窗口或创建新窗口。要结束后端，使用 **Quit YHC**。

有活动请求时，**Quit and stop turns** 会中断它们。后端最多有 17 秒清理时间，必要时强制终止后再等待 3 秒。无法确认进程退出时，应用保持打开并提示重试。中断不会把未完成的回复变成完整结果。

## 重新打开旧会话

打开已有会话先读历史。若旧格式记录的 **Send** 不可用，停止所有可能继续写入的旧进程，选择 **Import and continue**。导入保留旧文件，不发送草稿。等待目录刷新和校验通过，再决定是否发送。

## 故障排查

| 现象 | 处理 |
|---|---|
| 新建后停留在原会话或显示 **Opening** | [根据选中的工作区和提示判断创建进度](#新建后还在加载) |
| 反复请求钥匙串权限 | 若使用未签名构建，换用签名身份一致的构建验证 |
| 能读历史，第一次发送却失败 | 核对已保存的模型、凭据和端点，必要时新建会话 |
| 交互卡片没有可用操作 | 重新加载会话状态，避免用普通消息冒充决定 |
| 无法移除排队项 | 检查是否已开始处理。仅在它是当前活动回合时使用 **Cancel** |
| 队列提示需要处理 | 自动领取已停止。移除不再需要的待处理项，或修正执行设置并重试更新。刷新本身不会领取任务 |
| 应用无法启动 | 运行 `make desktop-check` 后用 `make desktop-dev` 重建。检查 `YHC_BIN` 指向的程序与桌面端版本是否匹配 |

## 维护入口

- [`serve_app.go`](../../cmd/yhc/cmd/serve_app.go) composes `yhc serve app`.
- [`server.go`](../../server/appserver/server.go) owns loopback protocol;
  durable-session, activation, and interaction helpers live beside it.
- [`main.cjs`](../../desktop/main.cjs) owns the Electron host and IPC boundary.
- [`app.mjs`](../../internal/webui/assets/app.mjs) owns renderer state; its
  adjacent assets own safe Markdown projection, Activity presentation, and
  typed cards.
