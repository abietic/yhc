# 桌面工作台的会话与信任边界

**Status:** current

**Last verified:** 2026-12-22

> **Ownership:** 说明 Electron、Web、AppServer 与 QueryEngine 如何分担工作区选择、会话激活、排队和故障恢复。

以“打开上周的对话，继续修复测试”为例。点击历史条目先读取已保存的消息，发送新请求时才由 AppServer 激活选中的会话。排查异常时，先确定用户当时做了哪一步。

| 操作 | 先检查 | 观察结果 |
|---|---|---|
| 在本机选择目录 | [宿主和权限](#信任与隐私边界) | 原生选择器把目录交给服务端，页面用句柄引用工作区 |
| 新建后又选中其他会话 | [创建与加载顺序](#新建会话何时切换) | 检查迟到的详情是否改变了选中项 |
| 查看历史或首次发送 | [激活顺序](#activation-ordering) | 区分读取记录、绑定会话与开始新回合 |
| 忙碌时追加指令 | [待处理输入](#busy-turn-prompt-queue) | 按接收回执和版本判断是否已入队 |
| 后端突然离线 | [退出与恢复](#unexpected-backend-exit-containment) | 保留可读历史和草稿，先确认之前的动作结果，再决定是否重试 |

日常操作见[工作台指南](../guides/desktop-workbench.md)。需要比较 Web 和原生宿主时，参照[共享设置](workbench-experience.md)。

## 设计取舍与适用范围

The Desktop app is an Electron shell over the existing YHC runtime, not a
second agent implementation. [`runServeApp`](../../cmd/yhc/cmd/serve_app.go)
creates a loopback `server/appserver.Server`; the Electron main process starts
that command, owns the bearer bootstrap capability, and exposes a narrow IPC
operation set. The renderer gets typed JSON through preload IPC and cannot
directly open files, spawn the backend, or hold the loopback credential.

The backend may include a `desktop_renderer` identifier in its startup line.
An omitted identifier selects the workbench. Electron resolves the identifier
to a bundled page, binds its main frame to the window, and checks that binding
on IPC. The sessions page may only list durable sessions. Closing and reopening
a window reuses the running backend's selection. See the
[renderer catalog](../../desktop/renderer.cjs) and [configuration example](runtime/core-module-composition.md#切换终端和桌面界面).

The full Desktop and Web workbenches share an inspector tab registry. The
authenticated `GET /v1/workbench/panels` route reads the current panel declarations for hosts bound to a settings file.
Visible windows refresh the catalog independently of the engine.

The server
shares reads across clients and retains the last complete catalog when a
manifest is invalid. The inspector announces the retained catalog once when
`stale` becomes true and clears the notice on the next successful read, even
if the tabs are unchanged. Embedded hosts without a settings binding serve their
static catalog. Contributed tabs project selected fields from the current client
session. The built-in Activity, Tasks and Changes tabs retain their own data
sources. See the [panel example and lifecycle](runtime/core-module-composition.md#给工作台增加会话面板).

`server/appserver` owns live Desktop session admission and projection. It is
the only bridge from the transport to `QueryEngine`; `QueryEngine` continues to
own model turns, durable session semantics, permissions, and tool execution.

```mermaid
sequenceDiagram
    accTitle: Desktop session activation boundary
    accDescr: A saved session remains read-only until a prompt explicitly attaches it to QueryEngine through the loopback app-server.
    participant User
    participant Renderer as "Web UI renderer"
    participant Host as "Electron main process"
    participant Server as "Loopback app-server"
    participant Engine as "QueryEngine"
    User->>Host: choose workspace
    Host->>Server: register local path
    Server-->>Host: opaque workspace handle
    Host-->>Renderer: handle and display label
    User->>Renderer: select saved session
    Renderer->>Server: durable history page / snapshot
    Server-->>Renderer: transcript projection only
    User->>Renderer: first new prompt
    Renderer->>Server: attach then start turn
    Server->>Engine: resume exact session and submit prompt
    Engine-->>Server: typed events and pending interactions
    Server-->>Renderer: semantic activity, messages, interaction card
```

## 会话操作的先后顺序

### Read-only command candidates

`POST /v1/sessions/{session_id}/command-completions` reads only an already-live
session. It accepts a bounded draft and rune cursor; missing sessions are not
attached. `QueryEngine.CompleteCommandInput` delegates to
`Registry.CompleteInputFor` with the app-server entrypoint, using the same
capability admission, argument metadata and dispatch quoting as TUI. The
app-server serializes this local snapshot with turn admission and session close.
Busy or pending-decision state suppresses candidates. Completion does not
dispatch a command, invoke a provider or append runtime/transcript data.

Static choices, model/effort inventory and MCP names are supported sources;
path scanning, session discovery and model-generated suggestions are excluded.
The renderer fences results to the session, draft, rune cursor, selection and
runtime state. IME composition suspends the menu. Explicit acceptance applies
only the engine-produced edit and never submits it; a later Send still
revalidates live capabilities.

`insertCompletionEdit` inserts plain text through Chromium's native textarea
editing path, preserving Undo/Redo. The normal input handler synchronizes
history edits to the session draft. If native insertion is unavailable and has
not changed the input, `setRangeText` is a compatibility fallback without an
undo guarantee. A cancelled `beforeinput` is not bypassed, and an already-applied
native edit is not inserted twice.

### 新建会话何时切换

[`beginSessionCreation`](../../internal/webui/assets/app.mjs) 在打开原生目录选择器前进入 [`createSessionCreationGate`](../../internal/webui/assets/session_creation.mjs)。创建尚未结束时，重复触发会拿到同一个 Promise。取消、成功和失败都会解除忙碌状态。Web 页面不能走这条新建路径。

1. `createSessionForWorkspace` 提交工作区句柄。[`handleCreateSession`](../../server/appserver/server.go) 校验句柄并创建会话。尚未返回会话标识时，创建失败显示在工作台上，当前对话保持原样。
2. 获得摘要后，`activateCreatedSession` 先调用 `activate`。渲染进程把目标记为 `restoring`，派发 `SESSION_SELECT`，再调用 `hydrate`。这一步选择的是已有服务端标识的新会话。
3. `hydratePreparedSession` 按目标 ID 读取记录、快照和执行设置，启动事件流。读取历史或快照失败时，`SESSION_NOTICE` 也指向该 ID。加载完成无需再派发选择事件，用户可以在此期间切到别处。

[创建顺序测试](../../desktop/test/session_creation.test.mjs)控制异步返回时间。[错误归属测试](../../desktop/test/workbench_notice_recovery.test.mjs)区分创建前的全局提示与创建后的会话提示。[凭据更新后的目录选择测试](../../desktop/test/provider_workspace_recovery.test.mjs)核对后端重启时重新获取句柄的路径。

### Activation ordering

The server distinguishes durable discovery from activation. Durable session
listing and transcript paging use the existing session/transcript owners
without constructing an engine. [`admitDurableSession`](../../server/appserver/durable_sessions.go)
and attach handling reserve activation only when the renderer starts the first
turn. [`runServeApp`](../../cmd/yhc/cmd/serve_app.go) then asks the factory to
resume the exact selected session before `startTurn` invokes the new prompt.

The ordering invariant is: opening a saved row has no provider request, model
resume, tool effect, or transcript mutation. A user send is the explicit
activation boundary. Pending recovered ProjectGraph interactions remain typed
server state and are reprojected instead of inventing a user message.

A discovered legacy-only row is a separate pre-activation state. Desktop may
show its history and retain a draft, but it cannot attach, lease, or write that
session. **Import and continue** requires an explicit stopped-producer
confirmation and sends no source path. A successful import leaves legacy bytes
unchanged, refreshes durable discovery, and grants first-send attach authority
only after the server returns one exact canonical resumable row. Cancelled or
failed import never constructs a live engine; a catalog-verification failure
keeps the explicit import retry available.

### Task Explorer and execution detail are read-only

The Task Explorer reads only the current, owned live session. It projects work
items and execution rows, then requires the exact `agent_id`, generation,
`execution_session_id`, and `thread_id` quartet before showing one execution's
detail. A missing, replay-only, pre-dispatch, or mismatched identity is not
retargeted to a different Agent.

Terminal output is the only explicitly requested full-output payload and is
bounded to 64 KiB; other returned metadata text is separately bounded. A child
conversation can be opened only from a complete execution session/thread
identity; it is a read-only durable transcript page, with a post-I/O revision
fence, at most 32 messages per page, and a total 256-item display window.
Neither view controls an Agent, switches the parent session, nor changes the
parent draft, selection, or Undo history.

### MCP inventory is observation, not administration

The MCP panel reads the current owned session's inventory snapshot: server
state, exposed tools, diagnostics, and revision. Its route uses the existing
session manager and does not load configuration. It cannot authorize a new
connection, toggle a server, or refresh/restart MCP runtime state.

### Goal is a QueryEngine lifecycle projection

Goal controls create, start, pause, resume, edit budget, continue, or clear one
Goal through the existing `QueryEngine` lifecycle. Lifecycle mutations are bound
to the observed Goal ID and revision and require an owned idle session;
conflicts do not retry a different state. During an active Goal turn, Pause uses
the existing immediate-cancel boundary; runtime aftercare determines the final
status. Creation and resume may request an explicit initial turn only after the
durable transition succeeds; clearing requires explicit renderer confirmation.

Token budget, active-time accounting, and usage coverage belong to the existing
Goal owner. The newer upstream-cost reservation is a headless flag concern and
is not injected into Desktop; this panel does not claim a cost UI.

## 信任与隐私边界

The host's native picker registers a workspace path once. The server stores a
short-lived capability and returns a handle plus display label; renderer
requests carry the handle rather than a filesystem path. The app-server accepts
only loopback authority, binds its bootstrap token to that authority, validates
same-origin browser requests, and limits live/reserving session capacity.

The Electron window uses context isolation, sandboxing, disabled Node
integration, and a trusted-sender IPC check. Provider setup stays in the host:
when safe storage is available it encrypts the stored profile; the renderer
clears the submitted API key and receives status rather than the credential.
These measures do not validate an arbitrary provider's credential, endpoint,
or tool schema.

On macOS the Host creates its hidden `BrowserWindow` before a configured
provider profile can touch Electron safe storage, so Keychain service identity
is established by the YHC application rather than a generic pre-window
identity. An absent profile does not synchronously call
`safeStorage.isEncryptionAvailable()` during bootstrap: that API may block the
main thread for Keychain input.

The provider dialog is admitted from the
presence of the required safe-storage methods, while the first encryption and
every configured-profile decryption still fail closed on an operation error.
This keeps an empty-profile launch non-interactive; it does not turn unsigned
QA packaging into secure-storage, signing, or Keychain-prompt acceptance.

The backend bootstrap also projects one bounded build identity: a canonical
Desktop version (numeric prefix, no `v`, at most 64 ASCII characters), a
twelve-character lowercase commit or `unknown`, and the modified flag. The
Electron host accepts the bootstrap only when the backend version exactly
matches `app.getVersion()`.

A timeout, malformed identity, or mismatch
marks the child as intentionally stopping before it is killed, so that
rejection cannot later be projected as an unexpected backend crash. The
renderer receives only this bounded build object through `app:get-info` and
shows it as plain text in the Desktop footer; the browser surface does not.

This identity check detects accidental shell/backend combinations. It is not
binary authentication, signature verification, or tamper resistance: an
arbitrary replacement binary can still claim the expected version and build
fields.

## 渲染进程展示哪些状态

Workspace creation errors are owned by the creation attempt, not the selected
conversation. `showSessionCreationError` publishes a global banner before a
session exists. Successful creation clears only that banner's publication
identity before hydration; cancellation, failed credentials and backend loss
leave it available. A newer unrelated banner survives. After creation, history
and activation errors carry the created session's identity.

Workspace handles belong to one backend lifetime. Successful provider setup
replaces that backend, so `retryAfterProviderSetup` retires the pending handle
and re-enters single-flight native selection. Cancellation creates no session;
fresh selection obtains a new capability. Provider submission and session
creation exclude each other in both controls and handlers. This never retains
a renderer path, extends an old handle or sends a turn.

The shared Desktop/Web renderer defaults to navigation plus conversation;
Activity and Changes are optional. Narrow navigation/inspector drawers are
mutually exclusive modal regions with inert backgrounds, Escape and focus
return. An expanded wide inspector is non-modal. Empty Web state offers browsing,
not a local workspace picker; a healthy backend with no session is Connected,
not Offline. The composer is hidden until a session can use it.

Settings use the shared Go schema and transaction service rather than a second
configuration loader. User scope works without a session; project scope is
resolved from a host-owned live session. The editor keeps revision-bound drafts,
choice-only catalogs, explicit model-conflict confirmation and reversible
override deletion. Its category/search filters preserve input nodes and drafts.
Credentials are not part of the settings snapshot. See the
[experience contract](workbench-experience.md) and
[settings service](../guides/configuration-and-providers.md#编辑持久默认值).

The optional preload `apiResult` channel carries public HTTP errors as plain
data, preserving `message`, bounded `code` and HTTP `status` across contextBridge.
The renderer constructs its own Error so a settings 409 remains a conflict.
It shares the original operation allowlist and trusted-sender check; neither
channel admits renderer-supplied workspace creation. Unknown host/network
errors return fixed guidance, not stack/cause details. The legacy `api`
success and rejection behavior remains compatible.

Current execution effort choices come from `QueryEngine.ReasoningEffortOptions`,
the same runtime owner used by TUI, rather than an AppServer provider table.

The renderer keeps a bounded session state and reconciles snapshots with SSE.
Messages are rendered with the locally vendored Marked parser into an explicit
allowlist of DOM nodes. Links are restricted to safe HTTP(S) destinations and
created with `noopener noreferrer`; raw HTML is not injected. This gives normal
Markdown formatting without treating assistant text as executable page markup.

[`interactionViewModel`](../../internal/webui/assets/view_models.mjs) projects
four actionable classes: permission, question, Plan approval, and repeated
tool call. Resolution uses a typed request tied to server-side identity. An
unknown or unprojectable interaction is non-actionable and tells the user to
reload, rather than guessing a broad permission response.

Permission cards consume the engine-owned decision constraint described by the
[permissions architecture](capabilities/permissions.md). A critical Bash
request therefore exposes only `allow_once`; AppServer also rejects forged
session/always resolutions before engine settlement rechecks the same bound.

Repeated-tool cards are bound to the exact guarded attempt and canonical tool
identity. Their controls can continue that call once or stop it; they do not
create cross-request or always-allow authority.

Terminal events settle only their own Turn ID. Once a turn is settled, late
assistant, stream, tool, input, cancellation, or interaction events from that
turn cannot clear or replace a newer active turn. Read-only semantic Activity
may still arrive for history, while the next snapshot remains the state
reconciliation owner.

An immediate user cancellation for the active turn retains the typed
`aborted_streaming` terminal reason but treats its causally owned `context
canceled` error as a successful control outcome. Both the terminal event and
final snapshot therefore clear that error, settle any partial assistant output,
and return the active composer to idle. An unowned cancellation or a stop
request rejected before it produces a terminal remains an error.

When a reconnect cursor falls behind the bounded event log,
[`recoverReplayGap`](../../internal/webui/assets/app.mjs) uses
[`synchronizeReplayGap`](../../internal/webui/assets/replay.mjs#L1) to apply
the server snapshot before refreshing durable transcript history.

The snapshot
advances the event cursor and restores live interactions, Activity, and turn
state, then stream reconnection proceeds without waiting for the best-effort
transcript refresh. Transcript replacement is fenced to that snapshot cursor:
if a newly reconnected stream advances the cursor first, the renderer discards
the stale history response instead of replacing newer runtime messages. Only
the first consecutive replay gap bypasses reconnect backoff.

A temporary,
failed, or stale transcript refresh therefore leaves the synchronized live
session and local draft usable with a visible retry notice; a snapshot failure
still fails recovery. The bounded snapshot complements rather than replaces
the durable transcript.

[`activityPresentation`](../../internal/webui/assets/activity.mjs) maps valid
server activity entries to stable lifecycle language such as turn started,
command running, or question waiting. It rejects invalid category/state pairs;
the Activity panel therefore remains an operator summary, while raw stream
debugging stays outside the normal UI.

### Submitted draft ownership

Ordinary Send has separate draft ownership: a late accepted response clears
only its original session's untouched submitted draft. Every subsequent edit
revokes that authority, including editing back to the same text. Closing a
durable session preserves its latest draft at completion, not a captured older
copy; replies from that closed send cannot clear it. These UI protections do
not add ordinary-Send idempotency or change runtime queue admission.

### Busy-turn prompt queue

When a live Session has an active Turn, the composer changes from **Send** to
**Queue**. Desktop accepts text only on this path. The renderer retains one
client-generated UUID for the unchanged draft until admission succeeds, while
the app-server maps that identity into the existing engine-owned runtime input
coordinator. The queue shown by the renderer is always replaced from a server
response, snapshot, or `queue.updated` event; it is not an optimistic local
execution queue. Every projection carries the coordinator's monotonic queue
revision. The renderer ignores an older mutation response, SSE event, or
Session snapshot instead of replacing newer queue state or clearing a newer
draft.

```mermaid
sequenceDiagram
    accTitle: Desktop busy-turn queue ownership
    accDescr: The renderer supplies retry identity, QueryEngine owns durable admission, and the app-server starts queued work only after the current turn becomes idle.
    participant User
    participant Renderer as "Desktop renderer"
    participant Server as "Loopback app-server"
    participant Engine as "QueryEngine coordinator"
    User->>Renderer: Queue text while a Turn is active
    Renderer->>Server: prompt + stable client_queue_id
    Server->>Engine: EnqueueUserInputWithID
    Engine-->>Server: durable pending item
    Server-->>Renderer: accepted queue snapshot
    Engine-->>Server: current Turn reaches idle terminal
    Server->>Engine: ClaimNextRuntimeItem
    Server->>Engine: SubmitRuntimeItem
    Engine-->>Server: normal events and terminal settlement
    Server-->>Renderer: queue.updated and Turn events
```

Direct-Turn admission and idle queue claims share one session lock, so they
cannot both acquire active-Turn ownership. A successful idle terminal may
immediately claim the next generic runtime item; waiting or error terminals do
not automatically drain another item. Engine preflight and settlement remain
authoritative.

The app-server never settles an item on behalf of the renderer,
and the generic idle claim deliberately excludes Goal continuations. On durable
attach, the explicit attach Turn (or a restored ProjectGraph interaction) owns
admission before the runtime-input pump starts, so recovered queued work cannot
preempt the user's resume request.

Reusing one `client_queue_id` with the same normalized text is idempotent.
Reusing it with different text fails with a conflict rather than guessing
whether the first request crossed the transport boundary. QueryEngine writes a
versioned SHA-256 admission receipt in the same atomic ledger replacement as
the first pending item.

The receipt retains identity, exact normalized-payload
digest, scope, and original ordering metadata, but not prompt text. It survives
claim, settlement, cancellation, and process restart, so an exact retry after a
lost HTTP acknowledgement returns a historical acknowledgement without
creating work; an unknown identity while idle still cannot create a Turn. The
receipt remains for the lifetime of the Session runtime ledger.

This preserves
correct retry semantics at the cost of retaining an offline-guessable digest
for low-entropy cancelled prompts until that Session ledger is deleted.

Removing a queued row cancels only that exact pending identity; an
already-processing or absent identity conflicts. A safe-point claim within the
active Turn is projected through `command_lifecycle` and an authoritative
`queue.updated` revision before later stale transport state can win. If an idle
runtime claim fails, the server stops automatic draining and emits only the
fixed, non-sensitive `queue.rewake_blocked` projection.

A later successful
queue mutation or execution-setting update clears that exact blocked state and
emits `queue.rewake_ready`; arbitrary errors cannot clear it. Prompt text is
UTF-8, capped by the existing request budget, and the queue projection is
independently truncated for display.
Rich media, queue editing, Goal controls, Task Explorer, command discovery,
and ghost suggestions are outside this Desktop queue boundary.

### Unexpected backend exit containment

An unexpected backend exit changes Host availability; it is not a runtime
terminal event. Electron sends the bounded `app:backend-exit` notification only
for a normally bootstrapped child that was not intentionally stopped for quit
or provider replacement. The renderer ignores child diagnostics and dispatches
one fixed `BACKEND_UNAVAILABLE` transition with the local message **Backend
stopped unexpectedly. Restart YHC to reconnect.**

That transition stops renderer event streams and atomically retires every
process-owned capability. It clears active Turn IDs, pending interactions and
their form state, attention and resolution ownership, replay-in-progress state,
and outstanding review or execution-setting request generations. It preserves
the messages already projected, semantic Activity history, drafts, event
cursors, and durable/resumable descriptors. In particular, a partial assistant
projection is not marked completed, cancelled, or failed: only engine-owned
terminal data may make that claim.

The Host availability flag also rejects late events, snapshots, catalog pages,
session upserts, and asynchronous request results. Persisted descriptors and
drafts are loaded synchronously before the first bootstrap request, so a stale
backend payload cannot replace that local recovery data or regain an active
Turn or interaction capability. New workspace creation, provider configuration,
Open Web, catalog and transcript paging, review, execution settings, Send,
Cancel, and interaction controls all remain unavailable.

Recovery requires closing and reopening the complete YHC app. There is no
renderer restart IPC, automatic child restart, automatic turn continuation, or
permission replay. A new app process must bootstrap and validate a fresh
backend, rediscover durable sessions, and wait for a later explicit prompt to
attach saved work. In-process restart remains a separate Host-lifecycle design
problem because safe replacement requires start ownership, generation fencing,
and quit/provider-transition arbitration.

## 模型提供方的兼容处理

The provider runtime, not Desktop, owns wire dialects. The Claude adapter keeps
the upstream Anthropic request format for Anthropic and arbitrary proxies. Only
the canonical DeepSeek Anthropic-compatible endpoint gets a narrow transport
projection that omits the unsupported `tools[*].type = "custom"` discriminator
while retaining the tool name, description, and input schema. It does not move
credentials to another endpoint or silently switch provider protocols.

## 各入口与验证范围

`desktop/package.json` owns the Desktop version used by both Electron and the
backend staged by the supported Desktop Make targets. Electron accepts the
backend bootstrap only when that version and its bounded build identity are
well formed and match the shell. `make desktop-dev` stages the host backend
then starts Electron.

`make desktop-check` runs the renderer/host tests and
Node syntax checks; `make desktop-package` builds a local unpacked Electron
artifact. Its
[`afterPack` verifier](../../desktop/scripts/verify_packaged_artifact.cjs)
requires the exact application archive entry set, a byte-identical WebUI tree,
the byte-identical staged platform backend, an executable Unix backend, and the
required license material.

The Desktop CI job assembles the same unpacked
layout for Linux x64 after the Node audit, SBOM, and license checks. It then
starts that exact executable in an isolated Xvfb profile and uses a temporary
loopback DevTools connection to verify the packaged renderer, frozen preload
bridge, trusted `app:get-info` IPC, and the packaged backend process identity.
Closing the renderer must end Electron normally and retire that exact backend
PID.

The same job launches a second isolated instance in explicit crash mode,
immediately rechecks the backend PID, Linux start time, and executable before
sending `SIGKILL`, and requires the renderer to remain ready. That pre-signal
check is a best-effort guard; it is not atomic Linux pidfd ownership.

One
backend-exit notification must produce the fixed recovery guidance and disable
the checked new-session, composer, Cancel, Open Web, and provider controls.
Those observations and an empty `app:get-info` must remain stable for 11
seconds—longer than the Host's 10-second bootstrap budget—before Electron
closes normally. The renderer exposes only a `data-yhc-bootstrap` ready/error
state for these read-only completion oracles.

Both macOS native rows also launch the exact unsigned unpacked
`YHC.app/Contents/MacOS/YHC` executable for their architecture with an isolated
user-data directory. Each verifies the same packaged renderer, frozen preload
bridge, trusted `app:get-info` IPC, and bundled backend path, then closes the
last renderer window without quitting the primary app, proves that exact
renderer target has disappeared, and starts the same app again.

The second
process must exit with status zero through Electron's single-instance path,
while the original app and backend identities remain unchanged. The primary
process must create one new renderer target with a different identity and
complete the same bootstrap contract before a browser-level graceful close
ends Electron and retires the original backend.

[`createWindowRestoreCoordinator`](../../desktop/lifecycle.cjs) is the shared
owner for both macOS `activate` and `second-instance` restoration. One attempt
covers the complete check, create, and renderer-load interval. A usable window
is restored and focused even when the backend is unavailable so it can retain
offline guidance; creating a replacement window requires an accepted backend.

Window creation, `ready-to-show`, load-failure cleanup, and the `closed`
callback are bound to the same `BrowserWindow` target so an older attempt cannot
show, destroy, or clear a newer owner. Initial startup remains a separate hidden
window → backend → renderer sequence and cannot be double-loaded by a concurrent
activation event.

Darwin ownership is observed with locale-pinned `ps` fields for PID, process
group, state, start time, and resolved command path. That observation is best
effort rather than an atomic kernel identity or signal guarantee. The window
restoration row does not perform backend crash injection, prove Finder/Dock
foreground focus, or validate signing, notarization, Keychain prompts, or a
physical display.

The macOS Intel row applies that same renderer-restoration contract to the
unsigned x64 app on its native runner. Keeping both macOS rows executable
catches architecture-specific launch or packaging drift that byte-level package
inspection cannot observe; neither row is distribution evidence.

The Windows Server 2025 x64 row launches the exact unpacked `YHC.exe` with an
isolated user profile and verifies the same renderer, frozen preload bridge,
trusted `app:get-info` IPC, bundled `resources\bin\yhc.exe` identity, and
browser-level graceful shutdown.

A second isolated launch installs the same
backend-exit observer, rechecks the backend PID, UTC creation time, and
normalized executable path, then applies `taskkill /PID ... /F` to that backend
alone. It requires the same single notification, fixed Offline guidance,
disabled controls, empty `app:get-info`, and 11-second no-restart observation
before the Electron app closes normally.

Failure cleanup remains separate: it takes a fresh `Win32_Process` snapshot,
accepts only the observed app/backend executable tree, rechecks the root
identity, and then applies `taskkill /PID ... /T /F`; unknown or incomplete
lineage fails closed. Both crash injection and cleanup separate the last
identity observation from process termination, so they are best-effort
PID-reuse defenses rather than atomic process-handle or Job Object ownership.
Last-window restoration remains outside the Windows row.

Backend shutdown is a Host-owned, per-child single-flight lifecycle. The first
Electron `before-quit` event is prevented, and
[`createQuitRequestScheduler`](../../desktop/lifecycle.cjs#L50) defers the
single quit decision until that event handler has returned; this avoids a
reentrant `app.quit()` when the backend has already exited.

The
[`createBackendStopCoordinator`](../../desktop/lifecycle.cjs#L239) stops event
streams, sends `SIGINT`, and waits 17 seconds before escalating once to
`SIGKILL`. That graceful window covers the app-server's 15-second bounded
session, engine, transcript, and HTTP cleanup with a two-second scheduling
margin. After actually sending `SIGKILL`, the Host starts a separate three-second
window for the child `exit` event.

For a normally bootstrapped backend, provider
replacement and Electron quit proceed only after that exact exit is observed;
otherwise [`requestQuit`](../../desktop/main.cjs) keeps the app open with
fixed retry guidance. Startup-failure cleanup is a separate lifecycle. This
ordering protects cleanup time but does not promise that an interrupted model
turn completes, that every provider responds during shutdown, or that a
force-killed process persisted work beyond its last durable write.

A separate native packaging matrix runs the same unpacked `afterPack` contract
on macOS 15 Intel, macOS 15 Apple Silicon, and Windows Server 2025 x64 runners.
Those jobs prove that each native electron-builder path can assemble the exact
ASAR, WebUI, backend, and license payload. All three rows add the automated
normal lifecycle and backend crash containment above; both macOS rows also add
last-window restoration. The matrix does not produce installer media, sign
code, or upload artifacts.

The Linux CI invocation uses `--no-sandbox` because it runs inside the hosted
test environment. That evidence therefore does not validate Chromium's OS
sandbox or another platform. Both macOS lifecycle rows and the Windows row keep
the normal sandbox but are still automation, not evidence of Finder, Dock, or
Start-menu launch, foreground focus, native picker or secure-storage
interaction, installer behavior, or physical UI behavior.

The Linux Xvfb job adds a separate active-turn crash oracle. A smoke-owned
loopback Responses provider first lets the exact packaged backend create one
completed canonical session under the isolated HOME and workspace. The
packaged Desktop then discovers that session through the normal catalog and
uses the existing first-send attach path for a second request whose response
emits one assistant delta but never completes.

Before killing the backend, the
smoke requires the public app snapshot to report one non-empty AppServer active
turn plus exactly one sentinel assistant projection with its own non-empty
runtime turn ID and `completed: false`.

After the Host reports the exit, the
smoke requires the partial text, submitted prompt, and session labels to remain
projected; fixed Offline guidance, retired interactions and capabilities, zero
session `terminal`/`turn.finished` events, exactly two fixture requests, and the
11-second no-restart window must all hold. This exercises the packaged IPC/SSE ordering
race without exposing a workspace-picker bypass or renderer-only state seam.

The native macOS and Windows crash rows still use the idle crash oracle; the
active-turn fixture is currently Linux Xvfb automation, not cross-platform or
physical UI evidence. CI neither uploads nor promotes the unsigned output.
These artifacts remain ignored QA output. This architecture document does not
claim signature, notarization, distribution readiness, remote CI success, or
compatibility with an arbitrary endpoint that implements a different
provider/tool dialect.

## 源码入口

- [`startDesktopHost`](../../desktop/lifecycle.cjs#L50) owns the prepare-window,
  start-backend, verify-bootstrap, then load-renderer startup order.
- [`providerSetupStorageAvailable`](../../desktop/provider_setup.cjs#L310)
  admits macOS setup without a synchronous Keychain availability probe; the
  adjacent read/write functions retain operation-level failure handling.
- [`startBackend` and `notifyBackendExit`](../../desktop/main.cjs) own child
  bootstrap identity and the unexpected-exit notification boundary.
- [`reducer` and `BACKEND_UNAVAILABLE`](../../internal/webui/assets/state.mjs)
  own the atomic renderer containment and late-result fence.
- [`handleBackendExit` and `bootstrapApp`](../../internal/webui/assets/app.mjs)
  register the crash listener before asynchronous bootstrap and apply global
  control admission.
- [`QueryEngine.EnqueueUserInputWithID`](../../engine/queued_input.go)
  owns retry-stable text admission; the admission receipt in
  [`RuntimeInputCoordinator`](../../engine/input_coordinator.go) preserves
  exact acknowledgement across settlement and restart, while
  [`RuntimeInputConflictError`](../../engine/input_coordinator.go) keeps
  identity reuse fail closed.
- [`session.enqueuePrompt`](../../server/appserver/runtime_queue.go) and
  [`session.startNextRuntimeItemLocked`](../../server/appserver/runtime_queue.go)
  own Desktop queue projection and serialized idle admission without taking
  engine settlement authority.
- [`send`](../../internal/webui/assets/app.mjs) and
  [`canQueuePrompt`](../../internal/webui/assets/state.mjs) own the
  retry-stable renderer request and active-Turn-only control projection.
- [`unpacked_lifecycle_smoke.cjs`](../../desktop/scripts/unpacked_lifecycle_smoke.cjs)
  owns the isolated loopback fixture, canonical preseed, public snapshot
  oracle, identity-checked crash, and no-restart automation boundary.
- [`createBackendStopCoordinator`](../../desktop/lifecycle.cjs) owns intentional
  provider-replacement and quit shutdown; it does not provide crash restart.

- [`Registry.CompleteInputFor`](../../engine/commands/input_completion.go) owns
  entrypoint-specific candidates and shared argument edits;
  [`QueryEngine.CompleteCommandInput`](../../engine/command_completion.go) binds
  them to live capabilities.
- [`handleCommandCompletion`](../../server/appserver/command_completion.go)
  owns bounded live-session HTTP admission;
  [`mountCommandCompletion`](../../internal/webui/assets/command_completion.mjs)
  owns transient keyboard, IME and request-fenced presentation.

- [`Server.handleTaskExplorer`](../../server/appserver/task_explorer.go) owns
  the current-owned-session snapshot; [`Server.handleAgentExecutionDetail`](../../server/appserver/agent_execution_detail.go)
  verifies the exact execution lineage and applies the terminal-output bound.
- [`Server.handleAgentTranscriptPage`](../../server/appserver/agent_transcript_page.go)
  owns the bounded child-conversation projection; the renderer's
  [`createAgentConversationView`](../../internal/webui/assets/agent_conversation.mjs)
  preserves parent reading state while that projection is open.

- [`Server.handleMCPInventory`](../../server/appserver/mcp_inventory.go) projects
  the owned session's existing MCP snapshot only; [`createMCPInventoryView`](../../internal/webui/assets/mcp_inventory.mjs)
  renders that observation without a connection-management control.
- [`Server.permissionSettingsContext`](../../server/appserver/permission_settings.go)
  binds workspace-rule edits to an owned session instead of a renderer path;
  [`permission.RuleSettingsPatchContext`](../../engine/permission/settings.go)
  owns the revision-bound atomic file update.
- [`QueryEngine.ApplyPermissionRuleSettings`](../../engine/permission_settings.go)
  serializes the shared execution-control check with persistence and refuses to
  turn a pending interaction or Plan approval into a broader permission.
  Its persist-to-install path and file-watcher reloads share one engine-owned
  mutex from disk read through cache installation, so an older watcher read
  cannot overwrite a newly applied rule. Watcher shutdown and MCP lifecycle
  waits remain outside that mutex.
- [`backendRequest`](../../desktop/main.cjs) and the
  [browser transport](../../internal/webui/assets/transport.mjs) apply the same
  15-second deadline to permission reads and writes through JSON-body completion.
  The [permission controller](../../internal/webui/assets/permission_settings.mjs)
  retires the old revision after conflicts or uncertain writes; only an explicit
  Reload with draft-discard confirmation permits editing a fresh snapshot.

- [`QueryEngine.ApplyGoalControl`](../../engine/goal_control.go) maps typed
  revision-bound controls to the existing Goal lifecycle; [`Server.handleGoal`](../../server/appserver/goal.go)
  owns owned-session admission and explicit turn start after a saved transition.
- [`renderEmptyState`](../../internal/webui/assets/app.mjs) and
  [`homeConfigurationSummary`](../../internal/webui/assets/workbench_home.mjs)
  own Home's view-only projection; [`createSession`](../../internal/webui/assets/app.mjs)
  reaches native workspace selection before the existing session-creation path.

- [`canClearSubmittedDraft`](../../internal/webui/assets/state.mjs) owns the
  renderer's draft-clearing fence, not Turn execution or retry idempotency.
- [`retryAfterProviderSetup` and `showSessionCreationError`](../../internal/webui/assets/app.mjs)
  own fresh workspace selection and creation-banner identity;
  [`TestWorkspaceHandleBelongsToOneServerLifetime`](../../server/appserver/workspace_handle_test.go)
  checks old capabilities remain inadmissible after backend replacement.

Related owners: [entrypoints and transports](platform/entrypoints-and-transports.md),
[sessions](state/sessions.md), [model providers](platform/model-providers.md),
and the [Desktop workbench guide](../guides/desktop-workbench.md).
