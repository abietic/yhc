# 通知投递与界面提示

**Status:** current
**Last verified:** 2026-12-20

> **Ownership:** 引擎分发通知，TUI 决定提示的显示与清理时机。Agent 完成命令使用独立事件。

一轮对话完成后没有看到提醒，先检查入口是否安装了通知处理器、焦点策略是否抑制外部提醒，以及处理器是否报错。通知投递失败不会改变回合的结算结果。

## 各通知处理器如何独立投递

```mermaid
flowchart LR
    accTitle: Completion notification delivery
    accDescr: QueryEngine emits a completion notification. The manager sends it to installed handlers and continues after an individual handler failure.
    Q["QueryEngine completion"] --> N["notify.NotifyCompletion"]
    N --> M["NotificationManager.Send"]
    M --> B["terminal bell"]
    M --> O["OS notification"]
    M --> T["TUI toast adapter"]
```

`NotificationManager.Send` snapshots its handler list under a lock, skips an
unsupported handler, continues after errors and returns the first error. `Disable`
makes delivery a no-op. `SetMinLevel` only stores a value. `Send` does not
currently filter by that value.

| Handler | Observable delivery | Policy |
|---|---|---|
| `TerminalBellHandler` | BEL on stdout when stdout is a character device | focus-gated |
| `OSNotifyHandler` | `notify-send` on Linux or `osascript` on macOS | focus-gated |
| `LogHandler` | append-only log entry | not focus-gated |
| `tuiNotifyAdapter` | maps engine type and urgency to a toast severity | TUI only, not focus-gated |

The engine currently emits the completion notification. Error and permission
convenience emitters are available but have no production engine caller. A
model-fallback warning intentionally bypasses this manager and is projected as a
safe `EventModelAttempt` notice by TUI, Plain/Headless or ACP. Its contract lives
in [model providers](model-providers.md#过载时的切换上限).

## 源码入口

| Boundary | Code reference | Why it matters |
|---|---|---|
| contracts and fan-out | [`notify`](../../../engine/notify/notify.go) | Defines handler capability and error behavior. |
| entrypoint adapters | [`root.go`](../../../cmd/yhc/cmd/root.go) | Installs CLI and TUI handlers. |
| completion event | [`QueryEngine`](../../../engine/engine.go) | Emits the current production notification. |
| toast lifecycle | [`App.Update`](../../../internal/tui/app.go) and [`NotificationStack`](../../../internal/tui/notifications.go) | Owns TUI projection after delivery. |

```go
mgr := notify.NewNotificationManager()
mgr.AddHandler(&notify.OSNotifyHandler{})
mgr.SetExternalPolicy(func() bool { return appIsUnfocused })
notify.NotifyCompletion(mgr, sessionID, "Turn completed")
```

The example requests delivery. An unavailable OS command is a handler error and
does not undo the completed turn.
