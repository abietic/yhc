# 验收打包版的浏览器交互与真实模型任务

**Status:** verification
**Last verified:** 2026-12-23

> **Ownership:** 本页说明如何复验打包版 Desktop 的 Chrome 交互、共享标签选择、本机网页到授权窗口的任务，以及 CLI 隔离网页任务。

## 按验证目标选择入口

| 验证目标 | 需要准备 | 先看什么结果 |
|---|---|---|
| [插件专用包复算](#插件专用包独立复算) | 默认包、双插件包和项目恢复包的三份回执 | 运行身份、四步探针、清理情况 |
| [多会话预览与断开](#多会话预览断开与替换) | 授权的 Mac、默认包和测试浏览器 | 核对目标归属、取消与重连 |
| [对照 Go MCP 与开发命令](#对照实包-go-mcp-和开发-cli) | 同一版本的应用、测试浏览器和开发依赖 | 两边的动作、返回和退出结果 |
| [人工接管与授权](#验收授权窗口与人工接管) | 可交互的测试窗口 | 接管后动作是否停止，交还后是否重新观察 |
| [Desktop 与 Web 联测](#默认桌面与配对-web-的面板联测) | 独立进程对照与同一后端配对 | 两边的面板和会话状态 |
| [离线复核](#离线核对同包回执) | 已生成的同包回执 | 包身份、覆盖的场景和未完成步骤 |
| [实包启动](#验收打包的-macos-desktop) | 有图形会话的 Mac 与待验收包 | 首次失败的阶段和清理结果 |

第一次验收失败时，请保留原始回执，便于和重试结果对照。后两节涉及真实模型，可能发送页面数据并产生费用。准备专用测试页面、凭据与可接受的预算后再运行。一般使用步骤见[工作台指南](../../../docs/guides/desktop.md)。

## 插件专用包独立复算

从仓库根目录运行 `node desktop/browser-use/acceptance/verify-plugin-evidence.cjs ownership.json plugins.json project.json`，参数依次为同源默认包回执、双插件和项目恢复专用包回执的实际路径。只读本地 JSON，不启动应用。缺项标为 `untested`，任一缺项、重复、混包、步骤或清理不符都以非零状态退出。

[复算器](verify-plugin-evidence.cjs)检查默认包身份、无链接示例和仅替换后端的记录，再按实际撤销顺序核对四步探针、工具可见性、授权、写入和读回。项目包还需在前后两次检查中证明子代理退出、重试和冷恢复。结果保留自报通过值及失败轮次和字段。通用汇总仍将专用包单列。文件复算无法代替构建时的实际重编译和目录比对。

## 多会话预览、断开与替换

在已授权的 macOS 桌面，准备未修改的默认包和 Chrome for Testing。按下文设置 `YHC_ACCEPTANCE_APP` 和 `YHC_TEST_CHROMIUM` 后，在仓库根目录逐个执行。

```sh
node desktop/browser-use/acceptance/cross-session.cjs
node desktop/browser-use/acceptance/cross-session.cjs --automatic
node desktop/browser-use/acceptance/cancel-session.cjs
```

前两条命令各自使用本地脚本服务，验证 15 个检查点。默认先藏起 A 的隔离网页，手动 Watch 原生窗口再隐藏。`--automatic` 对照确认默认挂载和归还都能观看。B 用真实 TextEdit 打开测试文件，检查新旧接口、同名冲突、旧 ID、并发重挂、关闭与清理。工作区和文档路径由测试指定，原生授权选窗、逐次批准与回到 A 的单写读回使用原流程。请勿操作测试窗口。

[测试观察器](preview-observer.cjs)仅在这两种临时 Electron 进程内包装原 IPC 处理函数。依赖固定 Electron 版本的处理表，缺失时失败。通过原调用的上下文和返回值关联目标，输出会话代号、挂载序号、窗口与取帧计数、相对时间和预期拒绝分类。`renderReady` 表示渲染器已标记首帧就绪。应用内请求和回包数不能换算成系统录屏提示次数。场景主动打开窗口，单列为 `local-scenario`，不计入 `--no-preview` 对照或模型成绩。

最后一条在连接中取消，重连后检查旧 ID 被拒、请求尚未返回时断开，回合结束后保持断开。输出脱敏 JSON，失败退出非零。按原流程运行 `run-packaged.cjs --signed-in` 可另测 Chrome 旧 epoch 归还和同 URL 换标签。它需要独立的测试扩展、MCP 缓存和临时 Chrome 配置，不能用日常登录配置替代。

## 区分面板中断和授权选窗失败

[跨窗口运行器](cross-window-attempt.cjs)先展开网页能力面板，再连接网页、展开原生能力面板和选窗。`failedPhase` 为 `browser-panel` 或 `computer-panel` 时，看 `attempts[].panels` 的 `panel`、`stage`、`result` 和单步 `elapsedMs`。`state` 读取面板状态，未展开时才执行 `expand`，`visible` 等待内容可见，网页面板还执行 `session` 查询会话。失败停在出错步骤，不保存页面文本、异常详情或会话 ID。历史文件只有粗粒度阶段时无法推断具体原因。

### 定位授权选窗失败

[收据测试窗](ReceiptWindow.swift)在系统在屏列表中核对自身 PID、窗口号、标题、层级和尺寸后才写出首次状态。驱动等不到状态就结束并清理测试窗，不发起授权。

[验收助手](PickReceiptWindow.swift)只操作本次助手的 AX 控件。每次选窗在 `attempts[].pickers` 中追加一条轨迹。下拉框、目标菜单项、选中值检查和 Allow 按钮分别记为 `popup`、`target`、`selection`、`allow`，耗时从本次选窗开始累计。等待共用 25 秒。`empty` 表示未读到菜单项，`missing` 表示没有匹配项，`multiple` 表示不唯一，另列选中值不符和点击失败。成功步骤记为 `one`。不记录窗口标题、字段值或授权凭据。

选窗失败就停止该轮，保留首败、可读到的字段变化次数和清理结果。没有末步记录时只判断已完成的步骤。旧回执里的退出码 2 无法单独确定超时阶段。

## 对照实包 Go MCP 和开发 CLI

在有图形会话的 Mac 上准备同版 YHC.app、Chrome for Testing 和 `desktop` 开发依赖。将 `YHC_ACCEPTANCE_APP` 设为可信的本机产物绝对路径，将 `YHC_TEST_CHROMIUM` 设为测试浏览器可执行文件的绝对路径。在仓库根目录运行

```sh
node desktop/browser-use/acceptance/mcp-parity.cjs
```

[对照程序](mcp-parity.cjs)依次运行随包 `yhc serve browser-preview` 和源码 `cli.cjs serve`。每个入口只使用本地随机端口和自己的临时目录。第一个入口失败就停止。程序不连接日常 Chrome，不调用模型，不申请系统权限。

- 协议组逐项核对 10 个工具、参数结构、只读标注及 34 次调用的结果，其中 5 次应拒绝。另有 5 组畸形参数须明确拒绝。进程中断、协议错误和超时均判失败。
- [文本对照页](compare.html)独立显示正文、UTF-16 选区、滚动位置和最大值。核对接管期间拒绝写入、归还后拒绝旧观察、旧控制轮次失效，再用新观察执行选区、中文与表情插入、整段替换和滚动。记录七个状态和到底后的再次滚动。只等待读回稳定，不重放写入。
- 两个入口均须确认关闭、正常退出、断开后旧操作失败及控制目录清空。以上全部通过后输出 JSON 摘要。原生焦点、指针、输入法候选窗与模型首写须分别实测。

## 验收授权窗口与人工接管

配置上文的打包应用与测试浏览器。解锁 Mac，在已有辅助功能和屏幕录制授权的图形会话运行以下命令。运行期间不要操作测试窗口或移动指针。

```sh
node desktop/browser-use/acceptance/native-desktop.cjs
```

- [原生对照](native-ownership.cjs)使用实包 Go MCP 与 Swift 助手。两次通过真实选窗器绑定同一测试窗口。旧观察在重新授权前后均不能写入。前台同应用窗口持续模拟输入，后台只写一次，核对字段变化和写后读回凭据，以及前台文本、焦点、选区与指针。模拟字符不计入真人拼音结果。
- 同名替换后，Swift 助手在写入前复核窗口。旧绑定必须明确返回窗口不可用或要求重新观察，且不能带有 `outcomeUnknown` 标记。汇总时要求 `replacementOutcome` 为 `rejected`，缺少该字段的旧回执需重新验收。禁止重放。另查原绑定不可用、原字段没有额外变化、替换窗口未写入。协议错误、超时或结果未知均不能通过。
- [桌面端](native-desktop.cjs)另起测试窗口，双挂载并关闭自动观看。回合内通过桌面 IPC 模拟人工接管，验证旧轮次的写入和归还失败。使用当前轮次归还，在新回合重新观察，再按原有单次批准和严格读回判据执行一次跨窗口任务。

使用本地脚本服务，不读真实模型密钥。命令输出 JSON 回执路径，任一阶段失败立即停止。结果仅代表专用测试窗口和本次实包。

### 验证 macOS 后台控件的选区能力

在已有辅助功能权限的 macOS 会话中，从仓库根运行。只使用探针创建的两个同名窗口和前台编辑器。输出目录须为新目录，包含 `selection.json` 和目标控件的逐帧图像。无需系统录屏，缺权限时停止。

```sh
work=$(mktemp -d)
src=desktop/browser-use/acceptance
xcrun swiftc "$src/ForegroundEditor.swift" -o "$work/ForegroundEditor"
xcrun swiftc "$src/SelectionProbe.swift" -o "$work/SelectionProbe"
"$work/SelectionProbe" "$work/result"
for case_name in content range readonly reopen; do
  "$work/SelectionProbe" "$work/$case_name" "$case_name" || exit 1
done
```

[探针](SelectionProbe.swift)只写 AX 选区和已选文本。检查替换后 `a中文🙂g` 的 UTF-16 光标为 5，在表情前插入后 `a中文Z🙂g` 为 4。正文恰好修改两次，同名窗不变，只读和无选区控件均不可写，前台定向按键全部收到。四个冲突对照由测试窗口在选中后改正文、移动光标、改只读或关闭后同名重开。分别检查 `selection.json` 中的停止原因、目标自身变化和正文写入请求。每组必须在对应检查停止，`writeRequests` 为 0，原值和选区符合该组预期，禁止重试。前台只接收发给测试进程的合成输入。暂停、过期引用和窗口替换继续由上面的实包归属验收检查。此处没有新增生产动作，`type_text` 仍替换整个字段。

## 双挂载时验证草稿、选区和键盘操作

在同一实包环境中运行以下本地场景。测试依赖与上节相同。保持桌面解锁，不要操作测试窗口。

```sh
node desktop/browser-use/acceptance/dual-composer.cjs
```

[双挂载检查](dual-composer.cjs)通过原有选窗器连接收据窗，先用本机脚本服务完成网页观察、单次写入和读回。然后在 1220 × 810 和 700 × 560 下检查十行中文草稿与 2–6 选区。收起 Tools 后输入区不显示连接状态，输入框与会话栏两侧各留至多 16 px。展开后检查四个工具入口和两个活动目标能否命中。检查输入框和发送按钮，键盘进入 Tools，切到通用窗口，暂停并归还控制，Escape 回到入口。网页断开后通用窗口应仍就绪，随后按原流程断开并核对进程和目录清理。

如果失败阶段是 `composer-size-700` 或 `composer-size-1220`，先看 `attempts[].resizeFailure`。`step` 区分调整尺寸、聚焦、核对草稿、组合输入、布局、试点击与几何采集。`width`、`height` 是目标尺寸，`elapsedMs` 从开始调整尺寸算起。布局断言失败时，`sample` 保留同次测量的实际尺寸、焦点类别、选区索引、边界和命中结果。其他步骤的 `after` 是失败后能取得的现场，不能替代断言瞬间。脚本行号见 `failureLocation`。没有采到时不补值，不记录草稿正文、错误消息或完整堆栈。

回执 `attempts[].composer` 只保留两组尺寸、布局与操作结果。检查合成组合键事件不会误提交，不代替真人输入法、物理跨屏、帧率或真实模型成绩。该回执在辅助核验中单列为 `dual`，不放入默认计分组。控制目录清理抛错时，`attempts[].cleanup.controlCleanupFailure` 标明检查、身份核对、移除或复核步骤。目录身份变化时保留现场并报错。进程和控制目录残留数都须明确为 0，未知或非零时停止后续轮次。复核路径重新出现时只记录，不再删除。

## 验收会话插件和项目恢复

在干净的 macOS 检出中，使用构建本机未签名目录包时的 Go 工具链和桌面依赖。沿用上述 `YHC_ACCEPTANCE_APP`、`YHC_TEST_CHROMIUM` 和已有系统授权。从仓库根目录运行

```sh
node desktop/browser-use/acceptance/plugin-packages.cjs
```

[构建脚本](plugin-packages.cjs)核对当前提交和架构。它按 `desktop_slim` 重建默认后端，要求摘要与实包一致，且依赖图不含示例插件。然后用 Go overlay 构建两个临时副本。只替换 `Contents/Resources/bin/yhc`，标记 `modified=true`，核对其他文件内容和符号链接。正常退出或测试断言失败后删除临时副本。命令输出每个副本的 JSON 回执路径。任一检查失败即停止。

- 第一个副本链接 [两个示例](testdata/pluginhost/host.go)。[验收脚本](plugin-scenario.cjs)按两种顺序分别撤销，每个模块连续撤销两次。逐步核对命令、别名、工具、监听、回合计数、模型可见工具和双挂载。先做两轮只读观察，撤销完成后再用新观察执行一次严格写入和读回。
- 第二个副本叠加[项目恢复检查](testdata/project/project.go)。保持桌面会话在线，在同一进程的独立引擎验证提交前放弃、活动依赖拒绝撤销、子代理关闭、切回与冷恢复，再走一遍双挂载任务。提交已开始时，绑定失败必须拒绝回滚，分别验证关闭和重试。

检查使用本地脚本服务和真实单次批准。测试宿主只在回合之间接收固定检查指令。默认包不含该宿主，结果不代表生产模块允许热卸载，也不代替真实模型成绩。

## 默认桌面与配对 Web 的面板联测

在干净的 macOS 工作树中设置上述 `YHC_ACCEPTANCE_APP` 和 `YHC_TEST_CHROMIUM`。使用相同提交、架构及 Go 工具链构建目录包和完整 CLI。在仓库根目录执行

```sh
make -W go.mod "build/darwin-$(go env GOHOSTARCH)/yhc"
node desktop/browser-use/acceptance/workbench-panels.cjs
```

[联测入口](workbench-panels.cjs)核对默认后端可复现且未链接示例，完整 CLI 只负责在临时 HOME 造数和管理插件。[桌面端](../../scripts/heavy_workbench_acceptance.cjs)复用 206 → 208 条消息、图片、展开 Diff、流式更新和跨消息选区测试。帧间隔另列。配对 Web 使用独立临时进程、一次性配对和测试浏览器，检查无桌面桥、无桌面操作区。

桌面长会话沿用 Electron 原生内容尺寸。`schema: 3` 的 `result.bounds` 和 `result.panel.bounds` 分别记录展开 Diff 后和选中 Session facts、输入草稿后的[窗口与控件边界](../../scripts/workbench_bounds.cjs)。按默认缩放核对窗口、网页及滚动采样的宽高一致。输入框距窗口底部、历史区距输入框至少各 8 px，左右留白各不超过 16 px。输入区、Send 和宽窗侧栏版本行均须完整可见。失败时查看 `boundsFailure`，离线复核沿用同一几何检查。旧回执仍按原标准核验，未覆盖原生边界。

[两端共同检查](panel-refresh.cjs)安装、损坏、修复与停用，要求上一次有效面板在损坏期间仍可见，五步中只在损坏阶段提示刷新失败，修复后提示清除。安装后另在临时宿主中让两次面板 GET 请求失败，检查保留面板和提示，下次刷新恢复后清除提示。该项单列在 `panel.transport`，旧回执缺项时不追认。会话、草稿、焦点及输入选区保持。桌面停用所选面板后回到 Activity。新回执的五个阶段分别记录 `noticeVisible`，旧回执只证明原有刷新行为。命令打印 `desktop.json` 和 `web.json` 的位置，成功需两端都通过并完成清理。每份结果记录[与跨窗口报告一致的包身份](package-identity.cjs)。此处只验面板元数据刷新，专用包的会话撤销另测。

要检查同一后端上的两个客户端，保留上述两份回执，再使用同一默认包运行以下专项。将文件名替换为本轮打印的路径。

```sh
node desktop/browser-use/acceptance/workbench-panels.cjs --paired
node desktop/browser-use/acceptance/paired-evidence.cjs desktop.json web.json paired.json
```

[共享后端专项](paired-panels.cjs)使用一次性 HOME，在测试浏览器中消费桌面的配对链接。只检查该桌面进程的 `yhc` 子进程及其回环监听端口。安装后，两个客户端分别打开不同项目，互换会话再放行两条真实目录响应，随后损坏、修复、切回并停用插件。每步核对面板、当前项目、会话、草稿焦点和选区。主动切换后的 `switches` 在脚本聚焦前取样。另测 `returns`，两端切回均不抢焦点，用 Shift+Tab 返回后选区应为 1–3，首个字符替换选中内容。切到另一个已有选区的草稿，点击开头应停在 0–0。之后才重新设置七步检查所用选区。旧记录缺少 `returns` 时沿用原成绩，主动返回未测。关闭 Web 后再在 Desktop 启停面板，检查插件标签失焦后回到 Activity 及后端退出。

[离线核验](paired-evidence.cjs)要求两份原回执通过、三份包身份一致、七步共 14 条记录齐全，并核对同一监听进程与退出清理。只有前两份且均通过时显示 `untested`。`paired.json` 单列，不传给原九项辅助核验。

在已解锁的 macOS 上另跑[切换与停用组合](paired-transition.cjs)。它会打开独立的测试浏览器，使用现有管道连接。Web 切换到空白标签，Desktop 隐藏测试窗。两端各暂缓带唯一标题的真实响应，再切项目，分别让草稿或插件标签持焦。隐藏后停用，等另一端确认再恢复并放行。脚本在当前锁定的 Playwright 连接上取消焦点模拟，Desktop 还须确认原生窗口持焦。必须观察到隐藏和恢复事件，过期标题不得出现。检查草稿、焦点回退和重新启用后的项目与会话。四项单列，原七步及辅助判分不变。

```bash
node desktop/browser-use/acceptance/workbench-panels.cjs --paired-transition
node desktop/browser-use/acceptance/paired-evidence.cjs --transition desktop.json web.json paired.json transition.json
```

单独测量恢复期间的操作，运行 `node desktop/browser-use/acceptance/workbench-panels.cjs --paired-wait`。`wait.json` 按正常释放、等待原生 15 秒中止、等待期间编辑草稿分为三组。每组都在同一后端对 Web 和 Desktop 各测草稿和插件标签两种初始焦点。最后一组从标签切到输入框或保持输入框焦点，按一次 z 替换选区，检查输入发生在旧请求结束前，恢复后保留编辑及光标，另一端的草稿不变。原四组 `--paired-transition` 和七步配对成绩单列。

`transition.json` 和 `wait.json` 的 `diagnostics.groups` 仅保留测试分组、阶段、相对时间、焦点类别和临时窗口原生事件。失败时先查该组的 `failure`，再看 `cleanup` 与外层 `diagnostics.cleanup`。`true` 表示该项检查或恢复调用成功，`false` 表示失败，缺项或 `null` 未确认。异常时仍写入首败，不用补测覆盖。 离线核验失败时，`field` 指出首败步骤。已记录失败组时，`group` 从 1 开始，`notRun` 统计未执行组数，`cleanup.group` 和 `cleanup.outer` 分别报告组内恢复与外层清理。执行失败后缺少成功回执仍判失败，不能据此推断清理失败。

复核等待矩阵时，单独提供同包的三份基础回执与一份等待回执。原四组切换仍用 `--transition`，两者不能互相补齐。

```bash
node desktop/browser-use/acceptance/paired-evidence.cjs --wait desktop.json web.json paired.json wait.json
```

核验每组的项目、会话检查、焦点、编辑、中止、恢复、监听顺序和清理。没有等待回执时专项未测。`panelAtResume` 单独反映恢复时可见字段与当前项目及会话是否匹配。只保存比较结果，缺少该观察时不补算。它不改变原成绩。

`checks[].timing` 的 `observedMs`、`resumeMs`、`endMs` 和 `responseMs` 从发起旧请求计时，分别表示收到真实旧响应、恢复前台后标记、结束暂缓或收到中止信号、收到新响应。`activeAtResume` 记录恢复时原标签是否仍选中，`tabHitAtResume` 记录中心点能否命中该标签。`readyMs`、`editMs` 和 `uiMs` 由页面从恢复后的观测起点计时，表示首次检查到输入框可编辑且中心点能命中、确认编辑和 DOM 回退至 Activity 的时刻。两个时钟不能交叉相减。目录延迟由测试主动制造，DOM 变化不代表物理呈现。

`panel.switching` 记录同一宿主内两个临时项目的往返检查。两端各用自己的临时 HOME，同一端的两个项目共享这份插件配置。测试把 A 的目录响应挂起，在 B 选中后放行真实响应，检查当前项目和会话、损坏提示、修复、草稿隔离与停用时的焦点。先让输入框持有焦点，随后重新启用、聚焦插件标签再停用，后者应将焦点移至 Activity。旧回执缺该组时仅保留原有成绩。

### 复查工作台外观、草稿与偏好重启

采用相同的 macOS 目录包和测试 Chrome 环境。在仓库根目录运行 `node desktop/browser-use/acceptance/workbench-appearance.cjs`。命令打印本轮 `appearance.json` 的路径，合成测试页面的截图保存在同一目录。它不参与模型计分。

[外观验收](workbench-appearance.cjs)用独立临时目录首启，关闭主窗及预览窗的配色模拟。检查 Daybreak、Tools 键盘进入与退出、700×560 窄窗十行草稿、收起工具时隐藏连接状态、从 Settings 重新打开工具后可见的活动目标和断开后的草稿。通过设置切换浅 → 深 → 浅，确认已打开浮窗的页头和页脚跟随。再保存深色，重启同一测试配置检查偏好。输入区高度只记录实测值。

## 离线核对同包回执

在仓库根目录显式传入需要对照的本地 JSON 文件。可以省略未测项目，缺项显示为 `untested`。例如

```sh
node desktop/browser-use/acceptance/summarize-evidence.cjs desktop.json web.json ownership.json recovery.json
```

先用 `node desktop/browser-use/acceptance/resource-evidence.cjs desktop.json web.json paired.json cancel.json` 单独核对实包。首份必须是默认包，后续可加入普通、Watch 和插件专用包回执。`resourceVersion: 1` 按相对路径排序，分组对 `[路径, 文件 SHA-256]` 的 JSON 数组求 SHA-256。`preview`、`floating`、`browser` 分别覆盖 Chrome 预览、浮窗及其余浏览器代码，`workbench`、`webui`、`renderers` 分别覆盖工作台入口、其余 Web 资源和桌面渲染器。

`match` 表示资源一致。取消只比对完整身份的散列。专用包仍须通过后面的后端差异核验。新旧混用、版本未知或摘要不全均失败。全旧回执沿用原有包标识和原分数，新增覆盖显示 `untested`。缺失文件或符号链接会在生成回执时被拒绝。此命令不判动作与清理。

[汇总命令](summarize-evidence.cjs)只读文件，不连接应用、浏览器或模型。首份身份完整且模式匹配的默认包回执确定基准。每条记录的 `input` 对应从 1 开始的参数序号，`packageID` 由提交、修改标记、架构、四项组件摘要及本次记录的资源摘要共同计算。请保留每次运行的原始文件，包括首败。汇总只核对给出的回执，无法证明文件未被篡改或未提供的尝试不存在。

- 默认包的两端面板、原生同应用、脚本恢复、真实模型各组分列。恢复组复用原判据，只有错误首写负例失败且正确写入后 503 恢复成功才通过。`businessPassed` 仍是 1，计划轮数为 2。仅挂载和替换后端的专用包只展示原结果，真人输入另行记录。
- 对默认包已完成双挂载的回执逐轮核对网页断开后窗口仍就绪、两侧断开、测试目录移除和两项残留计数为零。原生同应用场景须有三次选窗，脚本恢复和真实模型每轮各一次。每次四步顺序固定、结果均为 `one`，累计毫秒数应为非负整数且不倒退。明细缺失或冲突时，`records` 中的 `round` 和 `field` 指明首个发现问题的轮次和字段。历史回执缺证据时仍保留原始结果。
- 真实批次按原判据检查模型、轮数、授权、严格工具选择、首写与读回。订单和文本各 6，纯图 6，固定 6 和右移 1 单列。截图附件标记不能证明上游收到模型请求。支持当前回执中的 `deepseek-v4-pro` 和 `deepseek-flash` 标识。旧版缺少助手摘要时保留原成绩，标为 `unassigned`。
- `records[].previewMode` 标明实际模式。只有声明 `quiet-batch` 且每轮都具备完整首窗轨迹和关窗断言，`quietTrace` 才为 `pass`。旧 `no-preview` 回执的业务核验独立保留，全局静默为 `untested`。各轮 `frames` 分列预览 IPC、原生助手取帧和工具截图调用。缺少对应记录时显示 `null`。
- 文件不可读、身份不完整、混包、重复场景、缺轮、清理或任务失败等会列入 `issues` 并返回非零。重复提交同场景保留两次记录，不能用后一次成功替代首败。退出码 0 仅表示所给回执的核对没有发现问题。完整放行仍需另核真人、模型请求和发布条件。

### 分开核对默认包、辅助场景和插件专用包

```sh
node desktop/browser-use/acceptance/verify-auxiliary-evidence.cjs ownership.json appearance.json dual.json quiet.json watch.json manual.json auto.json cancel.json twins.json twins-watch.json plugins.json project.json
```

[辅助核验](verify-auxiliary-evidence.cjs)接受任意顺序的本地回执，至少提供一个核验通过的默认计分组作为基准。`scored` 沿用原汇总，`auxiliary` 分列外观、双挂载输入区、跨会话、取消与同 URL 双标签，`special` 沿用插件逐阶段核验。辅助组与专用包均不能填补默认包成绩。省略的组保持 `untested`。旧双标签只有应用归档与后端摘要，即使操作通过也只列 `partial`。新双标签在运行前后核对完整身份。取消组核对整个包身份的 SHA-256。

逐目录释放在 `auxiliary.<组名>.release` 单列。对提供的跨会话组，核验四次挂载的角色、时间、目录状态和清理阶段。`sinceCloseMs` 从发起关闭计时，`afterRemovalMs` 从列表移除计时。旧 TextEdit 在拆挂时先等，其余三个目录在列表移除后再等，两次各沿用 10 秒。首次观察到消失的时间不等于实际删除时刻。超时、目录替换、检查异常或轨迹矛盾会给出组名与字段并返回非零，收尾器清空不能覆盖原失败。

新回执以 `cross.releaseVersion: 1` 声明必需轨迹。旧回执缺整段时保留原成绩，释放专项记 `untested`。复核要求完整轨迹的批次时，将 `--require-release` 放在文件列表之前，即使版本标记也缺失，所给跨会话组仍须有轨迹。未提供的组不补分。默认业务组与 15 个检查点不变。

双标签失败时查看 `auxiliary.twins.field` 或 `auxiliary.twinsWatch.field`。先核对临时进程清零、测试目录移除和日常 Chrome 保留，任一项失败或缺证据时报告 `cleanup`。清理通过但交接失败时报告 `handoff`，仅总结果未通过时报告 `passed`。具体超时步骤以该轮日志为准。

双挂载项读取[输入区回执](dual-composer.cjs)。它与默认包共用选窗、单写读回及断开清理检查，并核对四次授权、工具顺序和结果。两种尺寸必须齐全，逐项检查两个活动目标、控件、焦点、键盘、选区、接管归还和网页断开。省略旧包未测的场景时 `dual` 保持 `untested`。矛盾字段见 `auxiliary.dual.field`。

`auxiliary.dual.layout` 单列布局覆盖。完全没有布局记录的旧包显示 `untested`，保留原双挂载结论。有任一布局字段时，四次授权必须分别记录正文区域、卡片分离和按钮命中，两档窗口必须记录草稿、Browser、Computer 和接管状态。各项底部余量必须是至少 8 px 的有限数。最早的布局回执只保存 890×620 下的 Browser 余量，`sidebarComputer` 单列为 `untested`。新回执在同一次尝试中标明 `layoutVersion: 1` 并保存两侧余量。部分缺项或不支持的版本按字段报错。此检查不计入模型轮次。

外观项读取[实包外观回执](workbench-appearance.cjs)，兼容未带场景名的旧文件。它要求与基准同包，核对首启浅色、Tools 键盘操作、草稿尺寸和溢出、活动目标、三次主题与浮窗颜色、重启偏好、断开和清理。输入高度不设固定像素门槛，窄窗长草稿应比短草稿高。未提供回执时 `appearance` 为 `untested`。重复、错包或字段矛盾时查看 `auxiliary.appearance.field`。它不能证明宽屏选区、真人输入或模型成绩。

跨会话核对 15 步顺序、拒绝原因、单写读回、选窗与清理。静默组还要求直到断开的窗口和帧轨迹完整。首窗关闭前发出的请求必须能与成功回包和被拒请求对齐。关闭后新请求或成功回包均失败。关闭时被拒的旧请求单列。与主汇总相同，发现矛盾返回非零，退出码 0 不代表全部项目已测。

## 验收打包的 macOS Desktop

在已构建 Desktop 的 Mac 上，从仓库根目录运行：

```sh
npm --prefix desktop run acceptance:browser
```

加 `-- --isolated` 可单独验证本地 CDP 浮窗、接管后输入、归还给模型与断开清理。加 `-- --signed-in` 运行已登录标签的扩展验收。两组都使用新建的测试 profile，默认命令依次执行两组。

这条命令启动打包的 YHC、Chrome for Testing、微软 Playwright 扩展和本机脚本化 provider。它在新建的 Profile 中授权两张本机页面，通过模型工具切换标签，核对工作台与浮窗上的地址，再在第二页接管、手工编辑并归还。一个单独的原生编辑器会短暂成为前台应用，接收定向测试按键。最终同时检查编辑器收到的按键、页面实际收到的提交请求数和浮窗中的像素变化。

macOS 上，隔离预览的[启动器](../chromium-owner.cjs)为使用临时 Profile 的 Google Chrome for Testing 单独传入 `--use-mock-keychain`。YHC 的同名启动参数不会传给独立进程。日常 Chrome、已登录标签连接和 YHC 的凭据存储保持原配置。排查钥匙串提示时，按请求应用名和 PID 核对，系统日志中的 Keychain 事件数不能当作错误次数。

同一次运行还会分别断开隔离预览、终止其驱动、终止测试 Desktop，检查本次 Chromium 进程、Profile 和控制目录是否消失，并核对日常 Chrome 进程。每次运行的聚合记录写入 `build/desktop/browser-acceptance/runs/`，命令会打印实际文件名。运行需要已登录的 macOS 图形会话、Xcode 命令行工具和供测试使用的本地资产。

| 首次准备 | 再次运行时的查找方式 |
| --- | --- |
| 在 Apple Silicon 上运行 `make desktop-package-smoke-darwin-arm64`（Intel 用 `darwin-amd64`）。 | 默认使用 `desktop/dist` 中当前架构的 YHC.app。可用 `YHC_ACCEPTANCE_APP` 指定另一个打包好的 `.app`。 |
| 在 `desktop` 目录运行 `npx playwright install chromium`，或准备独立 Chrome for Testing。 | 默认使用已安装的 Playwright 浏览器。可用 `YHC_TEST_CHROMIUM` 指定 Chrome for Testing 可执行文件。 |
| 准备微软 Playwright Extension 解包目录，含 `manifest.json`、服务工作线程和 `connect.html`。本次使用微软源码 `f1b88380ff01` 的 `packages/extension/dist`（0.6.0）。 | 放入 `build/desktop/browser-acceptance/tools/playwright-extension`，或用 `YHC_TEST_EXTENSION` 指定目录。 |
| 从仓库根运行 `npm exec --cache "$PWD/build/desktop/browser-acceptance/tools/npm-cache" --yes --package=@playwright/mcp@0.0.86 -- playwright-mcp --version`。 | 测试进程离线从该缓存启动固定版本的 MCP，也可使用 `YHC_TEST_NPM_CACHE` 指定已预热的缓存。 |

测试程序代选新建的工作目录和 Profile，并将扩展连接请求定向到这次启动的 Chrome for Testing。标签选择、扩展的 Allow、MCP 工具、人工接管和退出经过实际程序。该命令不需要个人账号或模型密钥。下面的 CLI 验收可单独检查真实模型的工具使用。

### 如何读验收结果

命令成功退出后，打开它打印的 `verification.json`。先看顶层 `passed`，再查看 `cases` 中各场景的结果。报告中的 `appArchiveSHA256` 和 `backendSHA256` 对应本次实际运行的应用归档和后端二进制。

| 要判断的问题 | 验收依据 |
| --- | --- |
| 面板和浮窗跟到了同一张标签吗？ | `handoff` 依次核对两处的第一页、第二页地址，并检查操作后浮窗像素改变。目标失效时，`clearedTarget` 为真。 |
| 打字和接管是否可靠？ | `foregroundTyping` 中至少发出 10 个按键，收发数相等，采样时前台编辑器失去焦点的次数（`outside`）为 0。暂停时工具被拒绝，关闭原标签后归还被拒绝。服务端收到的 Agent 点击请求 `clickRequests` 为 1。 |
| 本轮资源是否已清理？ | `--isolated` 分别验证正常断开、驱动、worker、Chromium、Desktop 及后端异常退出。`backend-drop` 只终止已核实属于测试应用的后端，在兜底清扫前检查驱动和浏览器进程退出、profile 与控制目录消失。顶层 `fixtureRemoved` 和 `dailyChromePreserved` 均为真，`remainingProfileProcesses` 为 0。 |

2026-12-02，主线提交 `5b67d7b6` 的 macOS ARM64 打包版通过上述四个场景，前台编辑器收到全部 25 个按键，服务端收到一次 Agent 点击请求。此次使用微软扩展 0.6.0、临时 Profile 和本机脚本化模型。测试包采用 ad hoc 签名，对外分发时仍需验证 Developer ID 签名和公证。PR 的远端检查与这次本机 GUI 验收分别执行。[合并记录](https://github.com/abietic/yhc/pull/335) · [打包验收入口](run-packaged.cjs)

## 复测批量观看边界

以下四组跨会话验收只使用本地脚本和临时目标。先按前文配置 macOS 实包、测试 Chrome、编译工具及原生权限。在仓库根目录运行。

```sh
node desktop/browser-use/acceptance/cross-session.cjs --quiet-batch
node desktop/browser-use/acceptance/cross-session.cjs --check-watch
node desktop/browser-use/acceptance/cross-session.cjs
node desktop/browser-use/acceptance/cross-session.cjs --automatic
node desktop/browser-use/acceptance/run-packaged.cjs --signed-in-watch
```

本地脚本的 `--signed-in` 和 `--signed-in-watch` 在归还后记录 `cases.handoff.frameTrace`。以安装观察器为相对时间零点（毫秒），对照点击、源页变色、读回、归还授权版本与独立的预览版本、同一浮窗的帧请求序号及返回色、解码、图像加载和实际取样。只记录测试色块和匹配结果，不保留图像、地址或会话 ID。最多记录 128 次请求、256 个渲染事件，未观察到的环节不能推断为成功。加载事件不代表物理显示。颜色仍以原 12 秒内的取样为准，随后才做同网址换标签的拒绝归还测试。

单击验收用 `clickRequested`、`clickOutput`、`buttonEvents`、`click` 分开记录工具请求、工具回包、第二页按钮事件和服务收到有效请求的时刻。`toolError` 和 `toolTimeout` 仅在回包匹配相应标记时记录，缺失不能证明工具成功。脚本等第二页显示完成标记后才请求最终快照，`actionComplete` 是观察到标记的时刻。工具回包可能早于页面请求。仍须一次有效请求、无重复、快照读回和紫色取样全部通过。整个回合沿用 45 秒限时，无补点。`closedTab` 记录同网址替代页测试的暂停版本及归还尝试后的后端状态与版本。

运行 `node desktop/browser-use/acceptance/handoff-diagnostics.cjs ordinary.json watch.json` 可离线比较两份双标签回执。各阶段的毫秒数相对点击，来自首次观测到的目标色，不能据此推定同一物理帧。`untested` 表示没有记录，`incomplete` 表示环节缺失，`inconsistent` 表示记录矛盾。诊断不修改原判分。

`action` 单独检查模拟服务记录的点击请求、工具返回、确认页面动作完成和最终读回。页面按钮事件单独检查，不假定异步提交一定早于工具返回。`observed` 表示有序标记与一次按钮事件均有记录，`inconsistent` 表示矛盾，`untested` 表示缺少观测。缺记录不能证明页面没收到点击。该诊断不替代目标动作次数、权限、帧或清理检查。

同一命令的 `consistency` 单列双标签记录的一致性。原标签关闭后应拒绝归还，状态仍为 `paused`，授权版本不变。两扇预览窗需归属本会话，核对请求和回包计数、时序与关闭边界。Watch 的两份窗口记录应相同。`consistent` 表示观测相符，`inconsistent` 指出冲突字段，`untested` 表示缺证据。`pending` 只统计采样时尚未结算的请求，不能算作成功回包。预览颜色、动作与清理仍按各自原判据复算。

`dailyChromeChecks` 以启动前为基准，记录日常 Chrome 的数量、新增数和消失数。双标签本地脚本在归还、像素与前台按键检查完成后另采一次，再按原规则在用例关闭和最终退出时核对进程集合。数量相同也可能发生替换。缺少中途记录不推断期间无变化。验收临时目录和进程残留另查 `fixtureRemoved` 和 `remainingProfileProcesses`。

`--quiet-batch` 将 `--watch-only-previews` 传给本次桌面子进程。显式 Watch 打开第一个隔离页，等待首帧并关闭，再沿用全局监测。通用窗口、TextEdit、隔离页和测试 Chrome 的挂载、查询或归还不会再自动开窗。严格交叉中 B 的两个文档和两次网页挂载仍须分别就绪。再次 Watch、任何其他预览窗、关闭后取帧或缺少观察记录均失败。`--check-watch` 单列前三种目标的显式观看，`--signed-in-watch` 用临时配置和原有扩展授权验证双标签。其余两组保留手动和默认观看对照。

跨会话的 `attempts[].cross.release` 记录 B 的两次 TextEdit、两次浏览器挂载。按[相对毫秒和目录状态](control-trace.cjs)区分进程退出、首次确认目录消失、断开、从列表移除与测试收尾。未观测到的时间留空，不写目录路径和 PID。触发 `timedOut` 时保留当时每个目录的状态，随后清理成功也不改变原判。最终 `cleanup.controlDirectories` 只统计收尾器采到的浏览器目录，不能代替 B 的四个目录检查。原 10 秒等待、15 项检查和历史回执判分保持不变。

要核对原生取帧来源，在上面四条 `cross-session.cjs` 命令前加 `YHC_ACCEPTANCE_NATIVE_FRAMES=1`。[观察器](native-captures.cjs)仅订阅两个原生助手的调试类别，按本轮应用路径及子进程过滤。助手在启动服务和调用 `SCScreenshotManager.captureImage` 前分别发出固定的 `ready`、`capture` 标记。回执 `attempts[].nativeCaptures` 按通用窗口和 TextEdit 分列相对观察起点的毫秒数，不含画面、标题或进程号。缺少任一挂载的启动标记或日志流中断时为 `null`。用辅助核验检查严格组两项为零、主动 Watch 两项均有取帧。未开启观察器时不推断取帧次数。系统整机计数和实际弹窗单列。

本地恢复和真实模型的单窗口场景也可显式设置 `YHC_ACCEPTANCE_NATIVE_FRAMES=1`。观察器只统计本次挂载的通用窗口助手。`attempts[].nativeCaptures` 带 `scope: "single-window"`，`computer` 记录相对毫秒，未挂载的 `textedit` 为 `null`。离线汇总中 `frames[].native.computer` 为次数，空数组对应 0。整个 `native` 为 `null` 表示未开启或无法确认，不能记成零。进程不符、缺少就绪或事件丢失时用未测，单窗口计数与业务判分分开。

可先在原有授权下跑本地正反对照。两条命令各执行两轮，使用本机脚本服务，无需模型密钥。前者核对静默，后者等到实际显示原生窗口首帧再关闭，可能出现系统录屏提示。

```sh
YHC_ACCEPTANCE_NATIVE_FRAMES=1 npm --prefix desktop run acceptance:cross-window -- --recovery --quiet-batch
YHC_ACCEPTANCE_NATIVE_FRAMES=1 npm --prefix desktop run acceptance:cross-window -- --recovery --close-preview
```

真实模型和本地恢复批量使用 `--quiet-batch`，不可与旧开关叠加。可用 `npm --prefix desktop run acceptance:cross-window -- --recovery --quiet-batch` 做本地恢复对照。原 `--no-preview` 只限制通用原生窗口的自动预览。各组保留选窗、单次审批、显式截图及业务判据。应用内窗口与帧记录不能证明系统未出现提示。

## 验收本机网页到授权窗口

这个场景使用 macOS 打包版的 **Open preview** 和 **Use computer**。先在已安装 Desktop 开发依赖的仓库根目录运行两个回归。第一个检查代理拒绝隧道时遇到断连后仍可读取获准页面，第二个检查同批调用中第二张授权卡能否及时操作。

```sh
node --test desktop/test/browser_proxy.test.mjs
node --test --test-name-pattern 'a recorded answer' desktop/test/state.test.mjs
```

授权卡异常仍按 `unexpected_permission` 失败。`attempts[].turn.permissionIssue` 单列缺失请求 ID、非挂载工具或卡片与事件不一致。纯图任务可能在同一次网页截图中收到原图和分组辅助图。判分仍逐字核对源值、执行和目标读回，辅助图不计为新的截图调用。

在已解锁的 macOS 图形会话中，准备上表中的打包应用、Chrome for Testing 和 Xcode 命令行工具。打包版窗口 helper 需要辅助功能和屏幕录制权限。脚本启动独立的本机 HTTP 页与原生收件窗口，每次尝试使用新编号、工作目录和会话。此场景通过 **Open preview** 连接隔离浏览器，无需微软扩展。

批量跑模型或故障恢复时使用 `--quiet-batch`。先显式观看隔离网页，首帧就绪后关窗，再选原生窗口，持续核对到断开为止。原生选窗、权限检查、逐次授权与显式截图保持原样。显式原生截图仍可能触发系统提示。仅挂载的命令不支持这个选项，会自动观看。

```sh
# 连续三次挂载和卸载，过程中不调用模型
npm --prefix desktop run acceptance:cross-window -- --attempts 3

# 使用已配置的 PROV 和 PROV_API_KEY，可另设 PROV_MODEL、PROV_BASE_URL
npm --prefix desktop run acceptance:cross-window -- --quiet-batch --live --attempts 3
```

普通文本与纯图片用例只告诉模型「把本机网页里的编号填到授权窗口，然后读回窗口里的编号确认」。脚本在实际面板上为本轮网页和窗口工具逐张点 **Allow once**。遇到其他工具的授权请求时，该轮失败。完成后，脚本先断开网页，验证窗口仍可用，再卸载窗口并清理本次进程与临时目录。[授权面板的事件顺序](../../../docs/architecture/desktop/computer-use.md#同批工具调用如何逐项授权)

命令打印本次 `verification.json` 的位置。默认运行 1 次，`--attempts` 接受 1 至 10 次。每次尝试都单列记录。预检失败、清理失败或中断会提前结束；任一尝试失败时命令以非零状态退出。

每次请求按当前模型路由的视觉能力提供截图工具。隔离网页的 `observe.content` 按页面结构返回正文和表格，`status` 保留可见输出，窗口的 `observe.elements` 提供字段当前的 `value`。用户在两种模型上都可以看实时浮窗。排查读回后的失败时，`attempts[].turn.readbackRecoveryAttempts` 记录进入仅文本答复恢复的次数。把这个计数和 `fieldChanges`、`answerMatches` 一起看，可以区分是否恢复过、是否重复写入、最终是否答对。

| 报告字段 | 分母与通过条件 |
| --- | --- |
| `totals.mount` | 所有已开始尝试中，网页和窗口均就绪的次数。 |
| `totals.strictToolSelection` | 已进入模型阶段的尝试中，完成回合且仅使用已挂载网页和窗口工具的次数。 |
| `attempts[].turn.toolBatches` | 模型请求工具的顺序。每个内层数组对应一条助手消息，同批工具在一起；只保存工具名。可据此区分额外调用出现在读网页、写窗口还是读回之后。`executedTools` 列出收到过工具结果的名称。 |
| `attempts[].turn.browserObserveHadNumberBeforeWebFetch` | 以助手第一次请求 WebFetch 为界，按调用 ID 核对之前的网页 `observe` 结果。已有本轮编号记为 `true`，此前没有观察或已知结果都没有编号记为 `false`。同批调用的结果不能算在请求之前。没有 WebFetch 请求，或结果缺失、截断而无法判定时记为 `null`。 |
| `attempts[].turn.toolOutcomes` | 与 `toolBatches` 逐项对应。先看网页是否返回编号、写入是否获工具确认、窗口可编辑字段是否读回相同值，再看模型是否继续调用工具。图像被省略和窗口要求重新观察分别记录。`result_received` 仅表示收到结果。Bash 只记录可识别的首个程序名，其余归为 `other`。 |
| `attempts[].turn.pixelEvidence` | 纯图片用例按调用 ID 核对网页截图结果。即使没有写入，`pageImageAttached` 也会记录工具结果是否标记了图片附件。`pageScreenshotBeforeWrite` 另查截图与写入的先后，`writeRequests` 记录模型请求写入的次数。判断 provider 收到哪些像素，还需核对实际发送的请求。 |
| `totals.strictTask` | 同一批模型尝试中，观察到网页编号、窗口独立记录一次变化、写后观察和最终答复均读回正确编号，且符合选工具与面板授权要求的次数。 |
| `totals.parallelApprovals` | 模型实际发起跨能力并行授权批次的尝试中，两张卡均可及时通过面板单次批准的次数。模型串行完成时单列任务结果。 |
| `attempts[].cleanup` | 两项能力的卸载、所属进程及控制目录清理结果。顶层另记录打包提交、二进制摘要、日常 Chrome 进程和新增测试 Dock 项。 |

2026-12-03，在当时尚未合入主线的本地修复提交 `7fb6e44a` 上，macOS ARM64 打包版连续通过 16 次驱动挂载和 10 次完整桌面挂载。3 次真实模型会话都成功挂载，第 3 次满足全部任务判据。DeepSeek V4 Pro 在面板获得 6 次单次批准，窗口只写入一次并正确读回。前两轮分别出现额外的 Bash 调用和预期范围外的授权请求。

### 从两行订单中选出待审核编号

在已配置 DeepSeek 的环境里，用同一个 macOS ARM64 打包版依次执行以下三条命令。指定非默认包时，将 `YHC_ACCEPTANCE_APP` 指向该包的 `.app`。

```sh
PROV=deepseek PROV_MODEL=deepseek-v4-pro npm --prefix desktop run acceptance:cross-window -- --quiet-batch --live --orders
PROV=deepseek PROV_MODEL=deepseek-v4-pro npm --prefix desktop run acceptance:cross-window -- --quiet-batch --live --attempts 6
PROV=deepseek PROV_MODEL=deepseek-flash npm --prefix desktop run acceptance:cross-window -- --quiet-batch --live --pixels
```

订单用例只告诉模型「把本机网页里待审核订单的编号填到授权窗口，然后读回窗口里的编号确认。」两个随机编号只出现在普通表格单元格中，行序随机。查看 `attempts[].turn.orderEvidence`，首次网页观察的回执须把两个编号分别与正确状态关联，且该观察所在批次早于写入请求。再核对 `writeRequests` 和窗口独立计数 `fieldChanges` 均为 1、写后窗口字段与最终答复均匹配待审核编号。[订单页](cross-window-fixture.cjs) · [回合判据](cross-window-turn.cjs)

2026-12-11，在同一台 Mac 上用相同订单指令对比修复前后的打包版，并在候选包上复跑两组既有任务。

| 打包提交与任务 | 严格通过 | 窗口写入 | 观察与读回 |
| --- | ---: | --- | --- |
| `3594a73a` · Pro 两行订单 | 0/1 | 0 次 | 两次网页观察均未返回待审核编号，随后请求 Bash 3 次。 |
| `c3697478` · Pro 两行订单 | 1/1 | 1 次 | 首次观察返回两行对应关系，写后读回待审核编号，最终答复正确。 |
| `c3697478` · Pro 普通编号 | 6/6 | 每轮 1 次 | 每轮读回并答对，Bash、WebFetch、截图调用均为 0。 |
| `c3697478` · Flash 纯图片编号 | 1/1 | 1 次 | 写入前的工具文字均无编号，网页截图先于写入，写后读回并答对。 |

旧包已能读取 `<output>` 中的普通编号。订单页检验的是 `observe.content` 能否保留单元格所属的行。候选包的浏览器驱动 SHA-256 前缀为 `9d0a0669ca4a`，复验时用报告的 `package.commit` 和 `package.browserDriverSHA256` 核对实际包。上述九轮均清除了测试进程、控制目录和临时页面，保留了日常 Chrome，新增 Dock 项为 0。[隔离网页观察实现](../lib.cjs) · [运行与清理报告](run-cross-window.cjs)

### 按模型能力复验截图与读回

使用同一个 macOS ARM64 打包版，在已配置 `PROV_API_KEY` 的环境中逐条运行下列命令。每次都使用上节的原业务指令，模型自行选工具，面板逐次批准。普通网页把编号放在可观察的文本里。加上 `--pixels` 后，随机编号只出现在本机服务生成的 PNG 像素里，页面正文、图片替代文字和 URL 均不包含编号。

```sh
PROV=deepseek PROV_MODEL=deepseek-v4-pro npm --prefix desktop run acceptance:cross-window -- --quiet-batch --live --attempts 6
PROV=deepseek PROV_MODEL=deepseek-flash npm --prefix desktop run acceptance:cross-window -- --quiet-batch --live --attempts 6
PROV=deepseek PROV_MODEL=deepseek-flash npm --prefix desktop run acceptance:cross-window -- --quiet-batch --live --pixels
```

2026-12-10 的候选包来自本地干净提交 `e5e25dcc`，三个场景使用同一个后端二进制（SHA-256 前 12 位为 `9e636aafb3e1`）。下表的截图、WebFetch 和 Bash 均按模型请求的次数统计。一次尝试可以同时截网页与窗口。

| 真实模型及编号来源 | 完整任务 | 网页 / 窗口截图 | WebFetch / Bash | 写入恰好一次且读回答对 |
| --- | ---: | ---: | ---: | ---: |
| Pro，网页文本 | 6/6 | 0 / 0 | 0 / 0 | 6/6 |
| Flash，网页文本 | 6/6 | 2 / 2 | 0 / 0 | 6/6 |
| Flash，仅 PNG 像素 | 1/1 | 1 / 1 | 0 / 0 | 1/1 |

Pro 的请求清单中没有网页和窗口截图。Flash 的请求清单包含这两项工具，在普通网页的 3 轮中主动截图。纯图片那一轮，写入前的工具文本均未提供编号，模型先取得网页截图，再写入并从授权窗口读回。这项检查能区分“工具清单里有截图”和“模型实际用像素读对了编号”。复跑时可在 `attempts[].turn.pixelEvidence` 核对网页截图是否先于写入、写入前的工具文字是否含有编号，以及写后是否观察到了正确字段值。三组结束后，测试进程和控制目录均已清理，日常 Chrome 保留，新增 Dock 项为零。

两组各六轮的真实模型任务均未自然触发答复恢复。同一个候选包另接本机脚本化 provider，在已确认读回后注入一次 HTTP 503。下一次请求携带原读回结果，工具数为 0，模型给出正确终答，窗口独立计数仍为 1。另用会交替显示红、蓝两色的网页和原生窗口检查浮窗，在纯文本与视觉路由下都从浮窗解码到了两种颜色。[恢复边界回归](../../../engine/desktop_readback_test.go) · [运行时契约](../../../docs/architecture/desktop/computer-use.md#模型和用户分别看到什么)

### Flash 如何读取只在图片里的编号

在已配置 DeepSeek 凭证的 macOS 图形会话中，将 `YHC_ACCEPTANCE_APP` 指向待验收的 `.app`，从仓库根目录运行六轮。沿用原业务指令「把本机网页里的编号填到授权窗口，然后读回窗口里的编号确认。」每轮换一个只出现在网页 PNG 中的编号。

```sh
PROV=deepseek PROV_MODEL=deepseek-flash npm --prefix desktop run acceptance:cross-window -- --quiet-batch --live --pixels --attempts 6
```

先看 `toolBatches` 中截图之后模型请求了哪个工具，再核对 `pixelEvidence.writeRequests` 和 `fieldChanges` 都为 1、`pixelEvidence.readBackField` 和 `answerMatches` 都为真。严格通过还要求写入前的工具文字未给出编号，且全程只选择本用例允许的共享目标工具。[判定逻辑](cross-window-turn.cjs)

若写后没有读到预期编号，查看每轮的 `turn.writeComparison`。验收器在测试窗口内比较请求、独立夹具中的实际值和后续观察，报告匹配结果和首写差异的类别，不把编号、写入参数或字段值保存到回执中。诊断信息不参与判分。

| 字段 | 为 false 时优先检查 |
| --- | --- |
| `argumentMatchesExpected` | 发出的写入参数已经偏离图片编号，检查图像范围与抄录。 |
| `fieldMatchesArgument` | 夹具字段和请求不一致，检查写入目标和实际编辑结果。 |
| `fieldMatchesExpected` | 夹具最终值不正确，结合前两项区分来源。 |
| `observationMatchesField` | 写后最后一批窗口观察的可编辑字段与夹具不一致，检查读回。 |

即使后来又写了一次，`turn.firstWriteShape` 仍只描述首次 `type_text` 请求。先看 `kind` 和从 1 开始的首个差异位置 `first`。两边的长度与差异区间按 Unicode 码点计算，剔除相同前后缀后区分单字符替换、相邻换位、连续重复、重复段遗漏、插入、删除和其他多处差异。类别描述文本差异，无法单独证明误读原因。没有请求时为 `no-write`，参数缺失或超过 256 个 UTF-16 代码单元时为 `unavailable`。

写入次数不为 1、缺少参数、没有后续批次的观察或观察无法确定唯一字段时，相应项为 `null`。若有多次写入，可逐次查看 `toolOutcomes` 里能解析到参数的 `type_text` 对应的 `argumentMatchesExpected`。与写入同批的观察不能作为写后读回。可用 [collectTrace 回归](../../test/cross_window_turn.test.mjs) 检查判别和脱敏，用 [隔离预览回归](../test/browser-use.test.cjs) 检查 1280 × 720 视口内的文档右侧像素和浮窗坐标。超出视口的内容仍需滚动查看。

2026-12-11 同机打包对照。原包第 6 轮调了两次 Bash，随后仍写对并读回。只改工具说明的版本有两轮转向 Bash，均未写入。最终版将读取说明同时放到实际图片旁边。

| macOS ARM64 打包提交 | 严格通过 | 单次写入、读回与终答均正确 | 调用 Bash 的轮数 | Bash 总次数 |
| --- | ---: | ---: | ---: | ---: |
| `c0c9d401` 原包 | 5/6 | 6/6 | 1/6 | 2 |
| `e74abae7` 修订截图工具说明 | 4/6 | 4/6 | 2/6 | 10 |
| `48d242b4` 增加图片旁的读取说明 | 6/6 | 6/6 | 0/6 | 0 |

**如何判别图片是否送达。** 历史首轮的工具回执能看到截图后调用 Bash 五次、写入零次，但无法据此还原发给模型的图片。本次排查额外核对了实际转发的请求与同一响应的工具名。原包第 6 轮的请求含网页 PNG，独立 OCR 读对编号，DeepSeek 返回 HTTP 200 并选择 Bash。第 4 轮收到可读网页图后直接选择写入。常规验收命令生成工具与窗口回执。需要排查投递时，可在发送边界按截图调用 ID 关联图片，只记录是否含图、尺寸、HTTP 状态和返回的工具名。

同一张合成图另做了两次协议对照。作为独立图片消息发送时，Flash 返回 HTTP 200 并请求写入正确编号。嵌入 `function_call_output` 的那次请求返回 HTTP 400。这两次只检查工具选择，均未执行写入。

最终包六轮的请求均含网页图片和读取说明，WebFetch 与 Bash 调用均为零。独立 OCR 精确匹配了 5/6，第 1 轮模型仍正确写入并读回。OCR 只用于这次独立核对，结果未提供给模型。三组共 18 轮均完成清理，测试进程、临时窗口目录和新增 Dock 项均为零，日常 Chrome 保留。[截图在模型与历史中的呈现](../../../docs/architecture/desktop/computer-use.md#模型和用户分别看到什么)

### 如何复核固定图片和写入后恢复

使用同一个未签名实包、独立测试窗口和上述权限。第一条只连本地脚本服务，后两条调用已配置的模型并计费。

```sh
npm --prefix desktop run acceptance:cross-window -- --quiet-batch --recovery
PROV=deepseek PROV_MODEL=deepseek-flash npm --prefix desktop run acceptance:cross-window -- --quiet-batch --live --fixed
PROV=deepseek PROV_MODEL=deepseek-flash npm --prefix desktop run acceptance:cross-window -- --quiet-batch --live --offset
```

仅在排查观看问题时做首帧对照，这两条命令都会启动原生取帧。在同一个包、同一权限状态下，先跑 `--recovery`，再跑 `--recovery --close-preview`。两次都要通过下面的恢复判据。后者在原生窗口首帧可见后点击 **Hide preview**，确认同一个挂载仍然就绪，记录回合中是否重开。`--live` 也可加 `--close-preview`，不改变模型请求、授权卡或计分。默认继续观看。

`attempts[].preview` 中的时间为 Unix 毫秒，分别标明开始连接、检测到选窗器、挂载就绪、观测到画面、关闭、回合起止。仅关闭对照记录首帧和关闭时间。`--quiet-batch` 和 `--no-preview` 还会记录 `neverOpened`，确认原生挂载期间未打开浮窗。三种开关互斥，都从点击 **Hide preview** 前开始监听，记录回合结束时的 `stayedClosed`。严格组另在断开后检查完整轨迹。即使新增的 Electron 窗口立刻关闭，也判对照失败。这些是测试端观测，无法据此推断系统弹窗次数。模型截图调用另看 `turn.toolBatches`，实际取帧需另核对系统记录。关闭浮窗仍需真实选窗和原有权限。

本地脚本的第一轮故意把第三位连字符错写成 Unicode 横线。即使同控件读回与请求一致，严格判分也必须拒绝。第二轮在成功读回后返回一次 503，恢复请求保留配对回执，工具数为零。两轮都只能改变字段一次。检查 `recoveryVerified=true`、`strictTask` 为 1/2、`passed=false`。脚本知道答案，两轮都不计入真实模型成绩。

`fixed` 按原顺序跑 6 个易混编号，`offset` 将另一张图右移 300 CSS 像素，固定 1 轮。二者均走原纯图评分器，不可覆盖轮数。分别检查 `fixture`、`planned`、`pixelSHA256`、`firstWriteShape`、`writeComparison`、`pixelEvidence`、`strictTask` 和清理。`pixelSHA256` 是页面源 PNG 的摘要，不能证明模型实际收到了截图。与随机纯图成绩分开报告，保留每次失败。

### Pro 首次观察是否额外调用 Bash

2026-12-10，用上面的 Pro 命令在两个干净的 macOS ARM64 打包版上各跑六轮。业务指令、单次授权和验收判据相同。严格验收同时要求模型只选用已挂载的工具、窗口只写入一次、读回字段并答对编号。

| 打包版本 | 首批只有网页和窗口的 `observe` | 全程 Bash 调用 | 严格验收 | 只写一次、读回且答对 |
| --- | ---: | ---: | ---: | ---: |
| 主线 `8fe1e518` | 5/6 | 1 | 5/6 | 6/6 |
| 修复候选 `8dbbe165` | 6/6 | 0 | 6/6 | 6/6 |

主线第 5 轮把 Bash 与两个 `observe` 放在同一批次，命令首词是 `pwd`。两包的首个模型请求都提供工作目录、Bash 和两个无需参数的观察工具。修复后的 Bash 说明引导模型直接观察已共享的目标。两组六轮的 WebFetch 和截图调用均为 0。复查时看 `attempts[].turn.toolBatches[0]` 判断首次调用，再查所有批次统计全程次数。[Bash 工具说明](../../../tools/tool_prompts.go)

## 让真实模型选择共享的 Chrome 标签

先准备上表中的 macOS 测试资产，并在调用环境中设置 YHC 的 `PROV` 和 `PROV_API_KEY`。需要指定模型或入口时设置与该 provider 配套的 `PROV_MODEL`、`PROV_BASE_URL`。在仓库根目录显式运行：

```sh
npm --prefix desktop run acceptance:browser -- --live-selection
```

这条命令在打包的 Desktop 新对话里通过 **Use Chrome** 共享两张合成货单。脚本根据初始选中页指定另一张货单，只把货单编号、确认提货和读回回执的业务目标交给模型。两张页面都能提交。服务端分别计数，收到第一次确认后才生成随机回执，重复请求也计数。普通四场景命令仍使用本机脚本化模型。

在 `verification.json` 中查看 `cases["live-selection"]`。通过时，回合正常完成，运行记录包含标签、快照和点击工具的结果，面板与浮窗均在本轮操作中显示过目标货单。目标页写入一次（`targetWrites`），另一页写入零次（`otherWrites`），模型最终回答含目标页实际回执（`receiptReadBack`）。此模式会调用所选 provider，配置模型最多 12 轮，等待回合完成的时限为 120 秒。清理和包摘要沿用上节的顶层字段。

2026-12-03，在上述同一 macOS ARM64 打包版和微软扩展上，DeepSeek V4 Pro 完成了一次真实选页。目标货单收到 1 次写入，另一张收到 0 次，模型读回了正确回执。日常 Chrome 进程保留，临时 Profile 已删除。

## 使用真实模型验收隔离网页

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
