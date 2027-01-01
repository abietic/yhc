# 从报错和症状定位故障

**Status:** current

**Last verified:** 2026-12-24

> **Ownership:** 先用本地检查缩小范围，再决定是否需要网络请求、修改配置或恢复文件。

回到出问题的工作目录，先运行 `yhc version --output-format json`，再做[模型与凭据检查](models.md#先做一次无网络检查)。保留故障现场原有的环境变量，先不要改用示例提供方。若使用源码，按[首次启动](getting-started.md)核对运行入口。

## 还没发出请求就失败

| 现象 | 核对 | 下一步 |
|---|---|---|
| 找不到 `./yhc` | `make build` 按平台输出 | 选[对应目录](getting-started.md)，用 `yhc version` 核对实际版本 |
| `provider.route` 失败 | 是否选中了预期提供方与模型 | 用 `PROV=openai yhc config show` 检查单次覆盖效果 |
| `provider.credential` 缺失 | 看凭据状态和来源，不打印密钥 | 查[提供方环境变量](models.md) |
| `config show` 报错 | `doctor` 会分别检查用户、项目和本地配置 | 修正报错文件里的 JSON 或值类型 |
| 改了设置仍用旧模型 | `yhc config settings --scope project` 查持久值。普通路由再看 `config show` | 检查环境覆盖、启动参数和当前会话，持久设置通常在新会话生效 |
| `doctor` 通过，启动却报 `cannot be combined with` | 独立诊断未校验命名 profile | 按[冲突来源](models.md#检查命名-profile)清理同层覆盖，再用 `yhc exec /config` 核对 |
| `session.transcript` 或网络检查被跳过 | 独立诊断没有活动会话，也不联网 | 进入会话运行 `/doctor`。如需联网验证，先确认端点再启用 `--provider-preflight` |

## 提供方拒绝了请求

| 返回状态 | 下一步 |
|---|---|
| 401，预检显示 `auth_failed` | 核对提供方和凭据来源，检查密钥是否有效。不要把密钥贴到日志里。 |
| 403，预检显示 `forbidden` | 检查账号或项目能否访问该端点，以及网关策略是否允许。预检被拒时不会发送模型请求。 |
| 429 | 预检只能确认服务可达。实际模型请求被限流时，查看服务给出的等待时间和剩余时限。若无法在时限内[同路重试](../architecture/runtime/recovery.md#overload-retry-and-profile-failover)，等限流解除后再发起请求。 |

## 工具没有运行

```mermaid
flowchart TD
    accTitle: 工具不可用的排查顺序
    accDescr: 先查工具是否出现。不可见时查内置列表或 MCP 连接，可见时查权限和执行环境，最终核对工作区。
    Seen{"当前会话能看到工具吗"} -->|"否"| Src{"来源"}
    Src -->|"内置"| Filter["检查 --tools 和禁用规则"]
    Src -->|"外部"| Conn["检查 /mcp 与连接状态"]
    Seen -->|"是"| Grant{"调用是否获准"}
    Grant -->|"否"| Policy["检查规则、模式和交互要求"]
    Grant -->|"是"| Exec["查执行错误与文件实际变化"]
```

- `exec` 不能回答授权弹窗。先在交互终端确认具体请求，再按[规则与隔离](permissions.md)缩小允许范围。即使授权成功，Bash 也可能因宿主不支持所需的沙箱而无法启动。
- `yhc mcp list` 只检查配置。`unprobed` 表示未探测。会话内用 `/mcp` 看连接，修改配置后重新启动。内置工具列表和外部 MCP 工具分别管理。
- 插件命令缺失时，运行 `yhc plugins validate`。核对 `plugin.json` 的名称、命令路径和冲突。修正后在原会话执行 `/reload-plugins`。另起进程执行 `yhc plugins reload` 不会刷新原会话。见[扩展示例](extensions.md)。

## 列出会话时报状态迁移错误

如果 `yhc sessions list` 返回 `state migration is unsafe`，先核对当前工作目录、用户状态目录以及进程是否有权访问这些位置。目录权限受限、路径不符合安全要求或旧状态不完整都需要分别排查。仅凭这个错误无法判断会话是否丢失。

在同一项目和用户环境下，通过正常授权的终端重新运行只读列表。列表成功且为空时，再核对是否选中了不同的存储后端。若明确提示旧会话需要导入，按[旧版会话检查](sessions.md#旧版会话提示需要导入)处理。不要为修复列表错误直接清空目录。路径选择和导入条件见[状态目录](../architecture/state/paths.md)。

## 有输出，但结果不对

| 现象 | 判断依据 |
|---|---|
| 脚本拿到半条回答 | 检查[退出码和 JSONL 终态](exec.md)，再核对已发生的工具写入 |
| 提示超限或用量未知 | 区分[调用次数、token、预留](limits.md)与[跨进程计量](usage.md) |
| 会话列表为空 | 回原项目执行 `yhc sessions list`，核对当前后端、目录索引和[旧记录导入](sessions.md) |
| 清空对话后文件仍变了 | `/clear` 只改变上下文。用 `git diff` 查看磁盘，用 `/changes` 核对[可恢复的记录](files.md#预览并恢复文件) |
| 终端布局或鼠标异常 | 在 TUI 用 `/terminal` 检查能力。试 `yhc --mouse=false` 或 `yhc --plain` |
| 工作台断开 | 先核对已保存历史和活动状态，再按[工作台恢复流程](desktop.md)操作，避免重复发送 |

报告问题时附版本、入口、最小复现、错误码、期望和实际结果。删去密钥、私有路径与对话内容。涉及漏洞时走[私密报告渠道](../../SECURITY.md)。

[诊断实现](../../cmd/yhc/cmd/diagnostics_extensions.go)区分配置清单与运行中的服务，[对应测试](../../cmd/yhc/cmd/diagnostics_extensions_test.go)覆盖配置损坏和不启动外部进程的检查。
