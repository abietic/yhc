# 从一条请求读懂 YHC

**Status:** current

**Last verified:** 2026-12-20

> **Ownership:** 定位对话入口、执行顺序、工具副作用与可恢复状态的实现。

以 `yhc exec "读一下 main.go"` 为例。命令行解析输入，`QueryEngine` 管理这段会话，ProjectGraph 组织每一轮模型请求与工具执行。终端和协议客户端消费执行事件。要查包的路径，从[源码地图](code-map.md)开始。

## 各入口是否运行对话循环

| 入口 | 何时执行 | 关键差异 |
|---|---|---|
| TUI、Plain、`exec` | 提交用户输入时 | 全屏、逐行和单次进程有不同的交互能力 |
| `goal run` | 对已有目标显式续跑 | 有自己的继续次数和停止条件 |
| `serve acp` | 客户端在 ACP 会话中提交请求 | 协议管理会话句柄与授权交互 |
| `serve app` | 工作台提交新请求时 | 可以先读取已保存的历史，再激活会话 |
| `sessions`、`config show`、`doctor` | 管理或检查后退出 | 无需向模型提问，部分管理命令会写入本地状态 |
| `serve mcp` | 直接调度允许提供的工具 | 独立工具服务，没有对话循环 |

[入口与传输](platform/entrypoints-and-transports.md)给出进程级差异。直接调用 [`engine.Query`](../../engine/query.go) 也走同一条 ProjectGraph 执行路径，无需启动 CLI。

## 读文件的请求怎样到达磁盘

```mermaid
sequenceDiagram
    accTitle: 从输入到一次读取和回答
    accDescr: 会话把本轮交给图执行，模型提出读文件请求。工具层检查后返回结果或拒绝，再由本轮处理后续请求与终态。
    participant U as 调用端
    participant Q as QueryEngine
    participant G as ProjectGraph
    participant M as 模型
    participant T as 工具执行层
    U->>Q: 提交输入
    Q->>G: 核对会话并开始本轮
    G->>M: 发送上下文与可见工具
    M-->>G: 提议 Read
    G->>T: 提交完整的工具调用
    alt 参数有效且允许读取
        T-->>G: 文件内容或预览
    else 策略拒绝
        T-->>G: 拒绝结果
    end
    opt 允许继续请求模型
        G->>M: 携带工具结果继续请求
        M-->>G: 生成回答
    end
    G-->>Q: 事件与本轮结果
    Q-->>U: 展示进度或终态
```

图中只展示一次工具调用，省略了重试、并行工具和更多轮交互。日志里出现 `Read` 只说明模型提过请求。要证明读到了哪个文件，还要查[工具结果](runtime/model-and-tool-execution.md)和[权限决定](capabilities/permissions.md)。

1. **准备请求。** [上下文装配](runtime/context-assembly.md)选择本轮材料。[压缩](runtime/compaction.md)与[预算](runtime/budgets-and-limits.md)分别处理内容和额度，不能靠截断界面预览控制实际请求大小。
2. **提交工具。** 执行层验证参数，检查规划模式与重复调用，再运行前置 hook。如果 hook 改写了参数，权限检查以改写后的最终输入为准。执行成功与失败走各自的后置路径。[工具注册表](capabilities/tool-registry.md)和[hooks](capabilities/hooks.md)解释模型看见的工具与实际调度的差别。
3. **呈现与恢复。** 引擎先把事件交给状态归并器，再发布给消费者。运行中快照服务于界面，[会话记录](state/transcripts.md)负责跨进程恢复。即使会话因兼容性检查失败而不能续跑，历史记录仍可能允许查看或导出。

## 按现象找负责的模块

| 现象或目标 | 先读 | 再核对 |
|---|---|---|
| 模型重试、回答中断 | [运行时](runtime/README.md) · [恢复顺序](runtime/recovery.md) | [模型适配](platform/model-providers.md) |
| 选错模型、缺少命令或工具 | [平台装配](platform/README.md) | [命令、插件与工具](capabilities/README.md) |
| 新增模块或替换策略 | [核心模块配置](runtime/core-module-composition.md) | [调度策略](runtime/scheduling-policies.md) · [工具分组](runtime/tool-groups.md) |
| 重启后找不到记录 | [存储与会话](state/README.md) | [可安装的存储后端](runtime/installed-session-storage.md) |
| 用户看见的状态与实际执行不一致 | [TUI](tui/README.md) · [ACP](platform/acp-adapter.md) | [任务与子代理](runtime/tasks-and-agents.md) |
| 工作台设置或授权异常 | [工作台交互](workbench-experience.md) | [宿主与服务协议](desktop-workbench.md) |
| 网页或原生窗口操作中断 | [挂载与接管](desktop-computer-use.md) | [启动依赖与回收](desktop-native-use-dependency-handoff.md) |

## 从源码复核

- [`QueryEngine.SubmitMessage`](../../engine/engine.go) 接收输入。[`queryKernelForTurn`](../../engine/query_kernel_selection.go) 校验内核标记，[`newProjectGraphQueryKernel`](../../engine/graph_query_kernel.go) 构造执行路径。旧 `legacy/v1` 或缺少内核标记的记录不会自动改用新内核。
- [`runCanonicalRoundPreparation`](../../engine/round_lifecycle.go) 决定请求准备顺序。[`executeToolCall`](../../engine/tool_execution.go) 负责工具调用准入与执行。
- [`turnEventEmitter.Emit`](../../engine/runtime_events.go) 处理事件顺序。[真实二进制测试](../../scripts/e2e/harness_test.go)里的 `TestReadEditTest` 和 `TestPermissionRejectedNoWrite` 分别从文件内容核对执行与拒绝路径。
