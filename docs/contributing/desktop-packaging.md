# 桌面打包与进程验收

**Status:** current

**Last verified:** 2026-12-20

> **Ownership:** 分开核对安装目录、前后端版本、窗口生命周期和故障收尾。

日常使用从[桌面工作台](../guides/desktop-workbench.md)启动。验证打包版时，请使用目标平台的主机和图形会话，并装好开发依赖。先运行 `make desktop-check`，再按平台验证解包后的应用目录。涉及进程终止的测试使用专用配置和本次创建的进程。

| 检查目标 | 证据 |
|---|---|
| 宿主与后端是否来自同一次构建 | 资源路径、后端版本和进程身份 |
| 正常退出或后端中断后是否有残留 | 原进程是否退出、离线状态、是否意外启动替代进程 |
| 共享 Chrome 或原生窗口 | [交互验收](../../desktop/browser-use/acceptance/README.md)与[原生窗口测试](../../desktop/native-use/README.md) |

打包检查、真实窗口交互、签名与公证需要分别验证。产物留在本地构建目录。

[Linux x64](#linux-x64) · [macOS](#macos) · [Windows x64](#windows-x64)

## 构建本机产物

```bash
make desktop-package
```

The package command creates a local artifact under `desktop/dist/`.
`app.asar` must match the host entry list in [the packaging manifest](../../desktop/package.json). The WebUI
tree and platform backend under `resources/` must match the staged source bytes
exactly. Unix backends must remain executable.

`resources/licenses/` retains
the YHC and Marked material plus the license and Chromium third-party
collection from the exact pinned Electron runtime. Packaging fails when any of
these contracts is incomplete, unsafe, or divergent. CI repeats the unpacked
assembly for Linux x64 without uploading it as a release artifact. The output
is still ignored QA evidence, not proof of code signing, notarization, or
release readiness.

CI also assembles, verifies, and launches native unpacked outputs on macOS
Intel, macOS Apple Silicon, and Windows x64 runners. All three rows verify
bounded bootstrap, preload, bundled-backend identity, and graceful shutdown;
both macOS rows additionally verify last-window restoration. None of these rows
creates, signs, uploads, or validates final installer media.

`desktop/package.json` is the Desktop version source. Its canonical version has
no `v` prefix. The supported Desktop Make targets depend on that manifest and
inject its version into the staged Go backend; on startup, Electron rejects a
backend that reports a different or malformed identity. Once connected, the
sidebar footer shows the accepted version, short commit, and `dirty` marker
when applicable. This is an accidental-mismatch guard, not proof that a binary
is authentic or signed.

## Linux x64

On a Linux x64 host with `xvfb-run`, the normal-shutdown unpacked lifecycle gate
is:

```bash
make desktop-unpacked-lifecycle-smoke-linux-amd64
```

It uses a fresh HOME/XDG profile with no inherited provider credentials,
launches the packaged renderer, crosses preload IPC to identify the bundled
backend, closes the window, and requires both the app and that backend process
to exit. To exercise the packaged Linux unexpected-exit path separately, run:

```bash
make desktop-unpacked-crash-containment-smoke-linux-amd64
```

The crash target verifies the backend executable and Linux process start time,
immediately rechecks that identity, and only then sends `SIGKILL` to that PID.
This is a best-effort pre-signal guard, not an atomic pidfd guarantee. It
requires Electron and the renderer to remain alive, the fixed restart guidance
and checked entry controls to stay disabled, and `app:get-info` to return no
accepted bootstrap throughout an 11-second observation window.

The app must
then close normally without accepting a replacement bootstrap during that
window. All local Linux lifecycle targets keep Chromium's sandbox enabled. The
hosted Linux CI job uses their dedicated `-ci` variants, which opt into
`--no-sandbox`; those runs therefore do not validate the production OS
sandbox or physical UI behavior.

To exercise the same unexpected exit while a real attached turn has emitted
unfinished assistant text, run:

```bash
make desktop-unpacked-active-turn-crash-smoke-linux-amd64
```

This gate starts a smoke-owned loopback Responses provider, uses the packaged
backend to create one canonical completed session inside an isolated HOME and
workspace, then launches Desktop with only that fixture provider environment.
Desktop discovers the saved session through its normal catalog, and the first
new prompt uses the production attach path.

The gate waits until the provider
has opened the second stream and the public app snapshot reports a non-empty
AppServer active turn plus exactly one sentinel assistant message with its own
non-empty runtime turn ID and `completed: false`. It then applies the same
identity-checked backend kill and requires the partial assistant text,
session labels, and submitted prompt to remain visible while interactions and
backend-dependent controls stay unavailable.

No `terminal` or `turn.finished`
event may appear, the loopback provider must receive exactly one seed and one
active request, and the 11-second no-restart observation still applies. The
fixture does not read host provider credentials or claim compatibility with an
arbitrary OpenAI-compatible endpoint.

## macOS

On an Intel macOS host with an unlocked GUI session, run:

```bash
make desktop-unpacked-lifecycle-smoke-darwin-amd64
```

On an Apple Silicon macOS host, the corresponding unsigned unpacked-app gate
is:

```bash
make desktop-unpacked-lifecycle-smoke-darwin-arm64
```

It starts the exact `YHC.app/Contents/MacOS/YHC` executable with a fresh
`--user-data-dir`, verifies the packaged renderer and frozen preload bridge,
and observes the bundled backend in the app's isolated process group. It then
uses the browser-level graceful-close command and requires both the app and the
original backend process to disappear normally. Darwin process identity is a
best-effort `ps` observation of PID, process group, start time, state, and
resolved command path; it is not an atomic kernel ownership guarantee. A locked
or unavailable GUI session cannot satisfy this gate.

The stronger macOS window-restoration gates used by both native CI rows are:

```bash
make desktop-unpacked-window-reopen-smoke-darwin-amd64
make desktop-unpacked-window-reopen-smoke-darwin-arm64
```

It first closes only the last renderer window and confirms that renderer target
is gone while the original app and backend stay alive. It then launches the
same app again, requires the short-lived second process to exit normally, and
requires the primary process to expose one newly bootstrapped renderer with a
different target identity. A final browser-level close must still end the
original app and backend normally.

Both macOS rows remain automation evidence: they do not exercise Finder/Dock
launch, foreground focus, native picker interaction, secure-storage prompts,
signing, notarization, or a physical display acceptance scenario.

## Windows x64

On a Windows x64 host, run both native unpacked lifecycle gates with:

```powershell
make desktop-unpacked-native-smokes-windows-amd64
```

It starts the exact `desktop/dist/win-unpacked/YHC.exe` with an isolated user
profile, verifies the packaged renderer, frozen preload bridge, and bundled
`resources\bin\yhc.exe` process identity, then uses the browser-level graceful
close and requires both original process identities to retire.

A second launch
rechecks that backend's PID, UTC creation time, and normalized executable before
terminating only the backend. It requires one backend-exit notification, fixed
Offline guidance, disabled controls, no replacement backend for 11 seconds,
and a normal Electron close. Failure cleanup
queries fresh `Win32_Process` PID, UTC creation time, executable path, and the
visible parent-child tree before invoking `taskkill /PID ... /T /F`.

Missing or
changed identity, an unknown descendant executable, or an unowned backend fails
closed. The final identity checks and `taskkill` operations remain separate, so
these are best-effort PID-reuse guards rather than an atomic Windows
process-handle or Job Object ownership guarantee.

The Windows row is native automation evidence, not proof of Start-menu launch,
foreground focus, file-picker interaction, installer behavior, Authenticode,
SmartScreen reputation, or physical UI acceptance. It does not exercise macOS
window restoration.
