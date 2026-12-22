# 在脚本里调用 YHC

**Status:** current

**Last verified:** 2026-12-20

> **Ownership:** 为一次 exec 选择输入、输出、限额和可检查的结束条件。

需要判断任务成败时，请直接调用构建好的 `yhc`，让 shell 读到程序自己的退出码。`go run` 可能把子进程的非零状态折算为自己的退出码。安装步骤见[首次运行](getting-started.md)。

## 先跑一条不需要密钥的失败用例

给 `exec -` 传空输入。它应当在调用模型前返回用法错误。在启用了 `set -e` 的脚本里也可以安全捕获这次预期失败。

```sh
rc=0
yhc exec --output-format jsonl - </dev/null || rc=$?
test "$rc" -eq 2
```

标准输出只有一条终态记录。错误信息供人阅读，程序应判断 `result.error.code`。

```json
{"schema_version":1,"type":"result","result":{"status":"failed","exit_code":2,"error":{"code":"usage_error","message":"no prompt provided via stdin"}}}
```

## 再处理一次实际请求

已[配置模型](configuration-and-providers.md)时可运行下面的 POSIX shell 示例，需要 `jq`。模型请求可能计费。`--tools ''` 关闭内置工具，已配置的 MCP 和 hooks 仍需单独检查。输入仅包含一段示例代码。

```sh
(
  rc=0
  reply=$(printf '%s\n' 'func add(a, b int) int { return a - b }' |
    yhc exec --tools '' --max-provider-calls 2 --timeout 60s \
      --output-format json '指出函数名与实现的矛盾。' ) || rc=$?
  if [ "$rc" -eq 0 ]; then
    printf '%s\n' "$reply" | jq -er '
      select(.schema_version == 1 and .status == "completed" and .exit_code == 0) | .output'
  else
    printf '%s\n' "$reply" | jq -er '.error.code // .status' >&2 ||
      printf '无法解析结果，进程退出码为 %s\n' "$rc" >&2
    exit "$rc"
  fi
)
```

预期回答会指出 `add` 实际做了减法。传了位置参数时，管道内容作为 `<stdin>` 区块附加。省略位置参数或显式传 `-` 则直接把标准输入当作提示。二进制的诊断信息走 stderr，解析 JSON 时不要合并两条流。

## 选择结果格式

| 格式 | 读取方法 | 遇到中断时 |
|---|---|---|
| `text` | 直接给人看，脚本保留进程退出码 | 不从最后一句话推断成功 |
| `json` | 读取一个对象，检查 `.schema_version`、`.status`、`.exit_code`，失败时读 `.error.code` | 保留进程退出码，单独处理空输出和解析错误 |
| `jsonl` | 逐行解析，按 `.type` 区分 `event` 和 `result`。终态字段在 `.result` 内 | 没有读到 `result` 就结束时，结果未知 |

```mermaid
flowchart TD
    accTitle: JSONL 消费端怎样识别任务结束
    accDescr: 事件只更新进度。读取到结果才核对状态和进程退出码。提前遇到 EOF 或解析失败时结果未知。
    Read["读取下一行"] --> Kind{"读到了什么"}
    Kind -->|"event"| Update["按 event.kind 更新进度"]
    Update --> Read
    Kind -->|"result"| Done["核对 result.status、result.exit_code 和进程退出码"]
    Kind -->|"提前 EOF 或格式错误"| Lost["结果未知，检查已发生的操作"]
```

进度事件可能包含已提交的回答片段和工具状态。一个工具完成后，后续步骤仍可能失败。没有终态时，先检查[会话](sessions-and-transcripts.md)和工作区差异，再决定是否重试会产生副作用的命令。

| 进程退出码 | 处理建议 |
|---|---|
| `0` | 请求完成。需要改动代码的任务另查 diff 和测试结果 |
| `1` | 检查 JSON 的 `.error.code` 或 JSONL 的 `.result.error.code`，区分运行失败、等待输入或回合上限 |
| `2` | 修正参数或输入，重试同一份错误输入没有帮助 |
| `130` | 任务取消，先检查已有写入和计量记录 |

## 为无人值守任务设置边界

`--max-provider-calls` 约束这次调用及子任务的模型请求次数。`--max-total-tokens` 按已报告用量阻止下一次请求，在途请求可能让总数超过阈值。`--timeout` 到期时会取消查询，清理和写日志仍需要时间。外层脚本或 CI 的超时应比它长。

需要成本预留时，查[计价、限额与断点](invocation-limits.md)。跨进程核账需要显式开启[用量记录](invocation-usage-checkpoints.md)。无人值守入口无法回答授权弹窗，遇到拒绝先看[授权路径](permissions-and-safety.md)。

[命令实现](../../cmd/yhc/cmd/headless.go)里的 `headlessEnvelope` 定义单对象字段，[进程入口](../../cmd/yhc/main.go)负责退出码。[端到端测试](../../scripts/e2e/harness_test.go)用本地模拟服务核对文件变更和拒绝路径。
