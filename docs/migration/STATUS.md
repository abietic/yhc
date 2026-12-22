# 当前实现与核验快照

**Status:** current

**Last verified:** 2026-12-20

> **Ownership:** 给出有日期和统计口径的代码规模、参考清单与关键行为依据。

以下统计来自提交 `ec37240b` 及对应的仓库清单。比较新版本时，请使用同一套计数规则。这里记录能从本地源码、测试和扫描结果核对的事实。远程 CI、真实模型计费和物理终端显示需要各自的验收记录。

## 从用户行为追到实现

| 观察到的行为 | 先核对 | 容易误判之处 |
|---|---|---|
| 一次请求触发多轮工具调用 | [查询引擎](../architecture/runtime/query-engine.md) · [模型与工具](../architecture/runtime/model-and-tool-execution.md) | `exec` 的 JSONL 事件只表示进展，需读到末尾的结果 |
| 切换或恢复一个会话 | [持久化](../architecture/state/sessions.md) · [桌面](../architecture/desktop-workbench.md) | 桌面选中历史和激活运行时是两个阶段。恢复会话不会自动还原代码 |
| 允许某项操作 | [权限](../architecture/capabilities/permissions.md) · [进程隔离](../guides/permissions-and-safety.md) | 工具对模型可见、请求获准、子进程获得隔离是三个判断 |
| 任务显示完成 | [任务和执行代次](../architecture/runtime/tasks-and-agents.md) · [终端投影](../architecture/tui/README.md) | 逻辑任务和一次运行各有身份，旧运行的输出不能归给新一代 |
| 从另一个客户端接入 | [协议与入口](../architecture/platform/entrypoints-and-transports.md) · [模型适配](../architecture/platform/model-providers.md) | CLI、ACP、MCP 和 AppServer 的发现、权限和回放接口不同 |

[已复现的缺口](REMAINING.md)与[已采纳的执行顺序](PLAN.md#execution-topology)分别维护。要复查旧结论，先确定[当时使用的场景和环境](verification/README.md)。

## 代码规模

在仓库根目录运行 `go run ./scripts/migration_scan -json`。表中的行数沿用该扫描器的统计口径。终端是产品的一部分，不要把两行相加。

| 范围 | 生产文件 | 生产行数 | 测试文件 | 测试行数 |
|---|---:|---:|---:|---:|
| Go 产品 | 843 | 284,461 | 957 | 300,159 |
| 其中 TUI | 120 | 56,156 | 171 | 45,735 |

扫描器识别了 81 个产品包、47 个工具构造器和 23 个命令文件。要判断某个包能否从当前平台的可执行文件到达，按[源码地图](../architecture/code-map.md)检查 `go list -deps` 和生产调用。工具是否可用还取决于注册、配置和授权。

## 参考文件怎样计数

[清单](manifest.yaml)的 `scope` 表示采纳范围，`status` 表示这一行的实现证据。复查 `files` 中两列的交叉计数即可得到下表。

| 范围 | done | minimal | not_started | 合计 |
|---|---:|---:|---:|---:|
| required | 390 | 0 | 0 | 390 |
| adapted | 416 | 0 | 0 | 416 |
| excluded | 0 | 8 | 1,070 | 1,078 |
| 合计 | 806 | 8 | 1,070 | 1,884 |

`summary.mapped_files` 为 817，`status: done` 共 806 行。这两项回答的问题不同。处于 `excluded` 的行也可能有关联代码。不要用文件数计算产品完成率。

```sh
awk '/^      scope:/{s=$2} /^      status:/{print s,$2}' docs/migration/manifest.yaml |
  sort | uniq -c
```

该命令适用于当前清单的缩进和字段顺序。要校验类型、路径和数量，准备好[本地参考树](../guides/reference-sync.md)后运行 `go run ./scripts/migration_manifest.go check`。范围定义见[验收规则](GUIDELINE.md)。
