# 在 macOS 上验收一个原生窗口

这个源码版 pilot 让 YHC 打开一条 stdio MCP 连接，在专用测试 App 已经处于前台时读取一个复选框，再修改它。测试 App 保存的是可还原的本地偏好。驱动使用 macOS 辅助功能，只读取已绑定窗口的控件，无需屏幕录制。它适合验证授权、目标识别、结果读回和人工接管。

## 从源码启动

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
