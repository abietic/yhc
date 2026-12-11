# Hooks

**Status:** current
**Last verified:** 2026-12-12

> **Ownership:** `engine/hooks.Executor`, with canonical QueryEngine/ProjectGraph lifecycle integration

## Current Hook Lifecycle

The hook executor combines programmatic hooks and configured shell hooks for
prompt, tool, compact, session, turn, notification, agent, stop, and async
lifecycle events. QueryEngine owns the executor lifetime; `executeToolCall`
owns the tool-hook ordering.

## Tool lifecycle

- Pre-tool programmatic hooks run before configured shell hooks. Results are
  aggregated; updated input flows to later hooks and permission checks.
- Permission behavior uses `deny > ask > allow`. An allow is not authority to
  override a rule denial.
- Exit code `2` from a pre-tool shell hook is blocking. Other non-zero exits are
  surfaced as hook-failure attachments and do not execute as successful hook
  output.
- Post-tool hooks can replace the result, attach context, or prevent another
  model turn. Execution failures use the post-tool-failure branch.
- `continue: false` is represented as a stop/prevent-continuation decision and
  must survive through the query terminal decision.

## Shell and async lifecycle

Shell hooks use their configured timeout or `DefaultShellHookTimeout`. On Unix,
the child starts in a process group so cancellation/timeout can terminate
descendants; Windows uses the platform-specific process helper. The executor,
not a detached goroutine, owns async shell hooks and joins or cancels them on
shutdown. An async `asyncRewake` completion with exit code `2` can request a
later engine turn through the owning transport.

QueryEngine binds the hook executor to its immutable execution-policy digest
independently from Bash. Synchronous shell hooks receive that identity before
spawn; asynchronous hooks retain the snapshot captured at dispatch even after
the launching turn ends. The current adapter is explicitly `disabled` and
preserves ambient host authority, so this binding is not OS containment.

User-prompt hooks run before normal turn submission. A rejected prompt does not
enter ProjectGraph; an updated prompt and additional context become the
submitted input.

Registration deep-clones the shell-hook configuration under the executor lock.
Tool and prompt execution, plus read-only `/hooks` inspection, each consume a
detached snapshot of the exact executor-owned generation. Inspection therefore
does not re-read configuration files as an alternate runtime truth.

## Invariants and edge cases

- Tool order is pre-hook, permission, execution, post-hook. Changing this is an
  observable contract change.
- Hook timeout and parent cancellation must terminate descendants, not only the
  immediate shell process.
- Async results are drained at safe query boundaries; they do not publish into
  the model history concurrently.
- Stop hooks and long-session memory services are QueryEngine-owned and are not
  present in the independent MCP server.

## Code references

- [`Executor`](../../../engine/hooks/hooks.go)
- [`Executor.ExecutePreTool`](../../../engine/hooks/hooks.go)
- [`Executor.ExecutePostTool`](../../../engine/hooks/hooks.go)
- [`Executor.ExecuteUserPromptSubmit`](../../../engine/hooks/hooks.go)
- [`Executor.ShellHookSnapshot`](../../../engine/hooks/hooks.go)
- [`ExecuteShellHook`](../../../engine/hooks/shell.go)
- [Unix process-group termination](../../../engine/hooks/shell_process_unix.go)
- [`executeToolCall` hook ordering](../../../engine/tool_execution.go)
- [`RunStopHooks`](../../../engine/hooks/stop_hooks.go)

## Related tracking

Do not encode planned hook behavior as current. Use [`migration/PLAN.md`](../../migration/PLAN.md)
and [`migration/REMAINING.md`](../../migration/REMAINING.md) for unfinished depth work.

## Which project supplies shell hooks after restore?

Suppose project A configures a pre-tool hook for `Read`, and B has no hook file. Starting in A enables its hook. Resuming B clears A's shell hooks. If B's file contains invalid JSON, resume reports the loader error and A stays active.

```mermaid
sequenceDiagram
    participant S as Session
    participant L as Profile loader
    participant E as Session hook executor
    S->>L: Prepare target project B
    L-->>S: Detached configuration for B
    alt Ordinary resume or staged commit
        S->>E: Replace project hooks, including an empty set
    else Staged abort
        S->>S: Discard prepared configuration
    end
```

| Example | What the executor sees |
|---|---|
| Fresh root with an injected executor and an empty project | The injected hooks stay active. |
| Staged resume into B, followed by an edit to B's hook file | Commit installs the version read during preparation. Abort leaves the executor's previous configuration in place. |
| A child starts with its own working directory | The child uses the parent's selected loader and a fresh executor. The parent's hooks stay active when the child exits. |

The default loader reads `.claude/hooks.json`. The profile also determines which installed hook contributions are included. [Session binding](../../../engine/session_project_hooks.go) · [Restore and child tests](../../../engine/session_project_hooks_test.go)

## 插件怎样只撤销自己的回合监听？

已链接的插件声明依赖 `engine.session` 和 `engine.hooks`，用 `OnSessionProject` 在项目生效时订阅回合。示例模块把 `SubscribeTurnEnd` 返回的释放函数交给项目作用域。[完整 Go 插件](../../../examples/plugins/project-turns/module.go)

```mermaid
sequenceDiagram
    accTitle: 回合监听随项目切换
    accDescr: 宿主接受 A 的提示，两个插件各收到一次通知。恢复到 B 时旧订阅撤销。只有完成发布的项目才能收到后续回合。
    participant E as 会话引擎
    participant S as 项目作用域
    participant H as 回合监听
    S->>H: 为项目 A 登记
    E->>H: 提示通过准入，开始回合
    E->>H: 本次提交结束，交付助手文本
    E->>S: 发布项目 B
    S->>H: 撤销 A 的登记，再登记 B
```

| 操作 | 可观察结果 |
|---|---|
| 两个模块订阅同一事件 | 按注册顺序调用。释放句柄可重复调用，只移除该次注册。分发开始时取得快照，正在执行的分发沿用原快照。单个回调 panic 会写入日志，随后继续其余回调。 |
| 提交新的普通提示或子代理提示 | 开始回调在提示准入后运行，可返回模型可见附件。结束回调在该次提交的终态事件前运行，取得本次最后一条助手消息的文本。编号从当前会话绑定的 1 开始。 |
| 运行斜杠命令、回放记录、继续图中断、内部 Goal 续跑或异步 Hook 唤醒 | 这些入口不创建新的插件提示回合。一次提交因权限中断而等待时，该次回调也随提交结束。 |
| 暂存恢复 B 后放弃 | 保留活动 A 的监听。提交 B 后注册 B 的监听，关闭会话时释放当前监听。 |

[注册与分发](../../../engine/hooks/lifecycle.go) · [真实提交、撤销与跨项目测试](../../../engine/session_turn_hooks_test.go)
