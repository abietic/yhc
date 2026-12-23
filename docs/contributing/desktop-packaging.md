# 桌面打包与进程验收

**Status:** current

**Last verified:** 2026-12-23

> **Ownership:** 分开核对安装目录、前后端版本、窗口生命周期和故障收尾。

日常使用从[桌面工作台](../guides/desktop.md)启动。验证打包版时，请使用目标平台的主机和图形会话，并装好开发依赖。先运行 `make desktop-check`，再按平台验证解包后的应用目录。涉及进程终止的测试使用专用配置和本次创建的进程。

| 想验证什么 | 运行环境 | 能据此判断什么 |
|---|---|---|
| 程序与资源是否配套 | [本机打包](#构建本机产物) | 清单、版本、可执行权限和许可 |
| 后端退出时能否保留生成中的消息 | [Linux x64](#linux-x64) | 进程、未完成文本、控制项和请求数 |
| 关闭最后一个窗口后能否恢复 | [macOS](#macos) | 主进程与后端保持原身份，新窗口重新接入 |
| 故障清理会不会误杀别的进程 | [Windows x64](#windows-x64) | 终止前复核进程树，身份不明时停止 |
| 能否操作共享 Chrome 或本机窗口 | 对应的交互环境 | 分别按[浏览器验收](../../desktop/browser-use/acceptance/README.md)和[原生窗口测试](../../desktop/native-use/README.md)执行 |

## 打包测试提示 Go 版本过旧

如果 `go version` 已满足 [go.mod](../../go.mod)，但打包测试报 `go.mod requires go ... GOTOOLCHAIN=local`，先在仓库根目录比较两次结果。第一条允许 Go 按项目选择工具链，第二条只看 `PATH` 中的本地版本。

```sh
go version
GOTOOLCHAIN=local go version
```

[生成许可证测试数据的脚本](../../desktop/test/chroma_fixture.cjs)在临时目录使用本地工具链。在 macOS 或 Linux 上，若只有第二条版本过低，可让本次检查优先使用项目选中的工具链。

```sh
scripts/go-cache env PATH="$(go env GOROOT)/bin:$PATH" make desktop-check
```

这只调整当前命令。检查通过后，仍须按目标平台验证实际产物。

## 构建本机产物

```sh
make desktop-package
```

在 `desktop/dist/` 查本地产物。按[打包清单](../../desktop/package.json)核对 `app.asar` 的宿主入口，逐字节比较 `resources/` 中的 WebUI 和后端与暂存内容。Unix 后端还要保留执行位。`resources/licenses/` 需包含 YHC、Marked、所用 Electron 和 Chromium 第三方声明，以及[后端的许可与来源](release.md#原生依赖的许可声明)。

桌面版本来自 `desktop/package.json`，不带 `v` 前缀。构建时注入后端，连接时拒绝格式错误或不一致的身份。侧栏页脚显示版本、短提交和适用时的 `dirty` 标志。这能发现错配，二进制真伪需另验签名。

[CI](../../.github/workflows/ci.yml)在下列平台运行[解包应用测试](../../desktop/scripts/unpacked_lifecycle_smoke.cjs)。各自使用隔离的用户目录，等待渲染器经 preload 确认随包后端。正常退出需要核实应用和原后端都已消失。故障用例只终止已核实的后端，检查离线提示、入口禁用和 11 秒内没有替代后端，再关闭应用。身份复核与发信号之间仍有进程号复用窗口。

## Linux x64

安装 `xvfb-run` 后，按要观察的场景选择命令。三条依次检查正常退出、后端意外退出和生成过程中后端退出。

```sh
make desktop-unpacked-lifecycle-smoke-linux-amd64
make desktop-unpacked-crash-containment-smoke-linux-amd64
make desktop-unpacked-active-turn-crash-smoke-linux-amd64
```

故障注入在 `SIGKILL` 前复核可执行文件和进程开始时间。Electron 与渲染器应保持存活，`app:get-info` 不再返回已接受的启动信息。本地保留 Chromium 沙箱。托管 Linux CI 的 `-ci` 变体使用 `--no-sandbox`，不能证明生产沙箱或真实显示效果。

最后一个用例使用本机模拟的 Responses 服务，不继承宿主凭据。先在隔离目录创建一个已完成会话，再通过正常目录发现、接入并发送提示。第二条流开启后，快照须有 AppServer 活动轮次，恰好一条带运行时轮次 ID 的指定消息，且 `completed: false`。随后终止后端，检查会话标签、输入和部分回答仍可见，未出现 `terminal` 或 `turn.finished`，模拟服务只收到初始化和活动请求各一次。

## macOS

在已解锁的图形会话里，按 Intel 或 Apple Silicon 选一条。两条都覆盖重开窗口和后端故障。

```sh
make desktop-unpacked-native-smokes-darwin-amd64
make desktop-unpacked-native-smokes-darwin-arm64
```

启动 `YHC.app/Contents/MacOS/YHC`，使用独立 `--user-data-dir`。关闭最后一个窗口时，旧渲染目标消失，原应用和后端继续运行。再次启动同一应用，第二进程正常退出，主进程只出现一个新目标，重新完成启动。最后通过浏览器协议退出整个应用。进程身份依据 `ps` 的 PID、进程组、开始时间、状态和命令路径判断。

只排查单项时，用上面相同的架构后缀，把 `native-smokes` 换成 `lifecycle-smoke`、`window-reopen-smoke` 或 `crash-containment-smoke`。Apple Silicon 另有 `make desktop-unpacked-shared-settings-smoke-darwin-arm64`，检查[共享设置](../architecture/desktop/settings.md)和重载后的后端身份。

## Windows x64

```powershell
make desktop-unpacked-native-smokes-windows-amd64
```

从独立配置启动 `desktop/dist/win-unpacked/YHC.exe`，核对 `resources\bin\yhc.exe` 身份并正常关闭。第二次启动时复核 PID、UTC 创建时间和规范化路径，终止后端后只能收到一次退出通知。

失败清理前重新用 `Win32_Process` 核对可见父子树、创建时间和可执行路径，确认后才可调用 `taskkill /PID ... /T /F`。身份变化、未知后代或无法确认归属时停止。此项不覆盖 macOS 的窗口恢复。

## 哪些结果仍需单独验收

保留各平台的构建标识和日志。上述检查只覆盖解包应用。Finder、Dock 或开始菜单启动、前台焦点、系统文件选择器、安全存储提示、显示器实测、安装包、签名、公证以及 SmartScreen 信誉都需要各自的证据。
