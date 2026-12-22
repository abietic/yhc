# 在 macOS 上验收一个原生窗口

要验证用户实际看到的窗口共享流程，请在打包版的当前对话中选择目标。要复现一次受控操作，请用开发命令另起测试程序。两条路径对 TextEdit 文件的限制和写入能力不同，请分别记录结果。

| 路径 | 目标 | 通过条件 |
|---|---|---|
| [Use computer](#在对话中共享一个应用窗口) | 指定应用的一个窗口 | 能读取控件，执行已授权动作并重新观察 |
| [Use TextEdit](#在工作台共享一个-textedit-窗口) | 单独打开的 UTF-8 文档，最多 64 KiB | 追加后能从编辑器读回，另行保存才能证明落盘 |
| [只读 TextEdit 测试](#验收一份真实-textedit-临时文档) | 前台临时文档，最多 1 MiB | 编辑器与磁盘比对通过，返回摘要和字节数 |
| [复选框测试程序](#从源码验证测试-app-的复选框) | 测试应用的本地偏好 | 改动可读回，能接管并恢复初始值 |

## 在对话中共享一个应用窗口

在 macOS 14 或更新版本打开 Desktop 对话，在 **Tools → Computer** 面板点 **Use computer**，选择应用窗口并确认。辅助功能用于读取和操作控件，屏幕录制用于窗口截图和浮窗。工作台、终端和系统认证界面不进入选择范围。可同时用 **Open preview** 或 **Use Chrome** 挂载网页。

例如，在测试窗口里放一个按钮，让 Agent 读出按钮名称并按一次，然后重新观察结果。点 **Pause agent** 可接管该窗口，点 **Resume agent** 后用新回合继续。点 **Disconnect** 撤销该能力，再试同一动作时这组工具已从对话中移除。不同应用暴露的 AX 动作各异，观察结果列出当前控件可用的动作。[会话契约与工具列表](../../docs/architecture/desktop-computer-use.md)

## 在工作台共享一个 TextEdit 窗口

在装有 Node.js 和 npm 的 macOS 14 及以上版本，用系统自带的 TextEdit 单独打开一份自己的 UTF-8 `.txt` 文档（上限 64 KiB），然后在 YHC Desktop 的当前对话点 **Tools → Computer → Use TextEdit**，从系统文件选择器选中同一份文件。按系统提示允许辅助功能及屏幕录制。如果文档在标签页中，先把它移到独立窗口，保持窗口打开并取消最小化。

你可以让 Agent “读一下这份笔记，然后在末尾追加一行摘要”，同时去另一个应用继续输入。浮窗显示所选窗口的画面。**Pause agent** 会等已派发的动作结束，随后你可以在 TextEdit 中编辑；**Resume agent** 后 Agent 需要重新读取文档才能追加。**Disconnect** 结束共享。追加成功表示已从编辑器读回新文本，需要落盘时请在 TextEdit 中保存。替换文件或重新打开窗口后，需要重新共享。

## 验收一份真实 TextEdit 临时文档

`TextEditDocumentPilot.swift` 用系统自带的 TextEdit 验证只读观察。将一份 UTF-8 临时文本放进当前用户的私有目录，再让这份文档获得焦点。YHC 的 `observe` 会在进程内比对前台编辑器与磁盘，向模型返回文件的 SHA-256 和字节数。文件上限为 1 MiB。

```sh
cd desktop/native-use
export TEXTEDIT_ROOT="$(mktemp -d "${TMPDIR%/}/yhc-textedit.XXXXXX")"
chmod 700 "$TEXTEDIT_ROOT"
export TEXTEDIT_DOCUMENT="$TEXTEDIT_ROOT/yhc-native-use.txt"
printf 'YHC native-use temporary document' > "$TEXTEDIT_DOCUMENT"
export YHC_TEXTEDIT_PILOT="$TEXTEDIT_ROOT/textedit-document-pilot"
swiftc -framework AppKit -framework ApplicationServices -framework CryptoKit \
  TextEditDocumentPilot.swift -o "$YHC_TEXTEDIT_PILOT"
open -a TextEdit "$TEXTEDIT_DOCUMENT"
```

保持该文档在前台。在同一终端运行下面的命令，复制输出的 MCP 条目到测试项目的 `.mcp.json`。编译出的 pilot 需要 macOS 辅助功能权限。

```sh
node -e 'const e = process.env; console.log(JSON.stringify({mcpServers: {"textedit-document": {command: e.YHC_TEXTEDIT_PILOT, args: ["--textedit-document", e.TEXTEDIT_DOCUMENT, "--temporary-root", e.TEXTEDIT_ROOT]}}}, null, 2))'
```

让 YHC 调用一次 `observe`。手工编辑并保存这份临时文件，再次调用可以核对摘要和字节数变化。观察期间切换到其他窗口、权限不足或编辑器与磁盘内容不一致，都会使本次调用失败。目录必须是系统临时目录的直接子目录，文档必须是其中的普通文件。pilot 固定目录描述符，拒绝符号链接、硬链接和读取中变化的文件。

操作者可在另一个可信终端中接管或归还该文件。`pause` 只会在私有临时根中创建一个权限为 `0600` 的状态文件，pilot 看到它后会拒绝观察。

```sh
"$YHC_TEXTEDIT_PILOT" control --temporary-root "$TEXTEDIT_ROOT" pause
"$YHC_TEXTEDIT_PILOT" control --temporary-root "$TEXTEDIT_ROOT" resume
```

```sh
TEXTEDIT_DOCUMENT_PILOT="$YHC_TEXTEDIT_PILOT" node --test test/textedit-document-contract.test.mjs
```

该验收只覆盖系统 TextEdit 与临时文本文档。它不代表通用原生应用控制，也不会访问已有个人文档。物理验收需要本机允许该编译出的 pilot 使用辅助功能。TextEdit 的 AX 写入加标准 Save 在当前系统上发生不可取消超时，因此写入、保存与提交后恢复尚未纳入该 pilot。

## 从源码验证测试 App 的复选框

这个开发程序通过 stdio MCP 连接 YHC。让专用测试应用保持在前台，再读取并修改一个复选框。测试 App 保存的是可还原的本地偏好。驱动使用 macOS 辅助功能，只读取已绑定窗口的控件，无需屏幕录制。它适合验证授权、目标识别、结果读回和人工接管。

在安装了 Swift 与 macOS SDK 的 Mac 上，从 YHC 源码仓库根目录执行以下命令。

```sh
cd desktop/native-use
export PILOT_DIR="$(mktemp -d)"
export YHC_NATIVE_FIXTURE="$PILOT_DIR/YHCNativeUseFixture.app"
export YHC_NATIVE_PILOT="$PILOT_DIR/native-use-pilot"
mkdir -p "$YHC_NATIVE_FIXTURE/Contents/MacOS"
cp FixtureInfo.plist "$YHC_NATIVE_FIXTURE/Contents/Info.plist"
swiftc -framework AppKit NativeUseFixture.swift -o "$YHC_NATIVE_FIXTURE/Contents/MacOS/YHCNativeUseFixture"
swiftc -framework AppKit -framework ApplicationServices NativeUsePilot.swift -o "$YHC_NATIVE_PILOT"
open "$YHC_NATIVE_FIXTURE"
```

在测试项目的 `.mcp.json` 中加入以下配置，从同一环境启动 YHC 新会话。macOS 若提示辅助功能未获授权，由操作者在系统设置中核对实际请求权限的进程。驱动只查询现有授权。操作时让测试窗口位于前台。

```json
{
  "mcpServers": {
    "native-use": {
      "command": "${YHC_NATIVE_PILOT}",
      "args": ["--fixture-app", "${YHC_NATIVE_FIXTURE}"]
    }
  }
}
```

让 YHC “读取测试选项，将它打开并读回”。`observe` 返回当前值和一次性观察 ID。`set_enabled` 接受该 ID 和期望布尔值，在派发前核对配置的应用路径、运行进程、前台窗口、AX 控件和观察时的状态。已有新观察、窗口切换或人工改动后应重新观察。若动作派发后未能确认结果，先读回再决定下一步。

## 验收与接管

1. 打开测试选项，关闭并重开同一 App。界面状态和 `"$YHC_NATIVE_FIXTURE/Contents/MacOS/YHCNativeUseFixture" --status` 应同时显示已启用。用新观察恢复原值。
2. 在窗口中勾选 **Pause pilot for human takeover**。期间，读取和修改工具都会拒绝请求。取消勾选后，旧 ID 仍失效。该按钮由操作者使用。
3. 在一次观察后切走焦点再返回，或关闭并重新打开 App。旧 ID 应被拒绝。这个 pilot 用辅助功能直接定位控件，未使用屏幕坐标。

可单独运行协议测试。以下物理测试还会启动一个仅可按下该 fixture 暂停控件的测试程序，模拟操作员接管。运行它时，测试 App 需在前台，系统需允许测试程序使用辅助功能。

```sh
NATIVE_USE_PILOT="$YHC_NATIVE_PILOT" node --test test/native-use-contract.test.mjs

swiftc -framework AppKit -framework ApplicationServices test/NativeUsePauseDriver.swift -o "$PILOT_DIR/pause-driver"
NATIVE_USE_PHYSICAL_ACCEPTANCE=1 NATIVE_USE_PILOT="$YHC_NATIVE_PILOT" \
  NATIVE_USE_FIXTURE_APP="$YHC_NATIVE_FIXTURE" NATIVE_USE_PHYSICAL_DRIVER="$PILOT_DIR/pause-driver" \
  node --test test/native-use-contract.test.mjs
```

要验证 MCP 长连接在 App 退出后能识别重开的新窗口，先退出手工启动的 fixture，再在同一目录运行以下回归。这个用例自行启动并关闭两个先后运行的 fixture 进程。

```sh
NATIVE_USE_RELAUNCH_ACCEPTANCE=1 NATIVE_USE_PILOT="$YHC_NATIVE_PILOT" \
  NATIVE_USE_FIXTURE_APP="$YHC_NATIVE_FIXTURE" node --test test/native-use-contract.test.mjs
```
