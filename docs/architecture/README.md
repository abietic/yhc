# 从现象追到源码

**Status:** current
**Last verified:** 2026-12-23

> **Ownership:** 从入口找到执行决定、可观察的副作用与恢复依据。

先沿[源码地图](code-map.md)找调用方。包被编进二进制，只能证明该构建依赖它。要确认用户能触发某项能力，还要核对入口、配置和实际调用。

| 要解释的现象 | 第一处判断 | 接着看 |
|---|---|---|
| 同一参数在 CLI 和客户端里表现不同 | [入口、配置和模型](platform/README.md) | [ACP](platform/acp-adapter.md) · [独立 MCP](capabilities/mcp.md) |
| 输入排队、模型重试或回答中断 | [一次请求的执行顺序](runtime/README.md) | [恢复与重试](runtime/recovery.md) |
| 命令或工具消失，调用被拒绝 | [工具与扩展](capabilities/README.md) | [权限](capabilities/permissions.md) · [子进程隔离](platform/runtime-services.md) |
| 记录可读却无法续跑 | [持久化与恢复](state/README.md) | [状态目录与导入](state/paths.md) |
| 终端与引擎显示不一致 | [终端事件与布局](tui/README.md) | [任务与执行实例](runtime/tasks-and-agents.md) |
| 桌面选错对话，或页面仍展示旧状态 | [工作台与本机服务](desktop/README.md) | [设置与草稿](desktop/settings.md) · [网页与窗口授权](desktop/computer-use.md) |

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

从 [`QueryEngine.SubmitMessage`](../../engine/engine.go) 进入[生产查询路径](runtime/query-engine.md)。重点查 [`executeToolCall`](../../engine/tool_execution.go) 最终核对了哪些参数，以及 [`turnEventEmitter.Emit`](../../engine/runtime_events.go) 在向客户端发布前保存了什么。用[真实二进制测试](../../scripts/e2e/harness_test.go)中的 `TestReadEditTest` 和 `TestPermissionRejectedNoWrite` 对照成功与拒绝后的磁盘状态。
