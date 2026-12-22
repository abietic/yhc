# 从源码启动到第一次读代码

**Status:** current

**Last verified:** 2026-12-20

> **Ownership:** 在源码目录验证安装，在目标项目中提交一次可核对的请求。

先运行不需要密钥的本地检查，再发出第一条模型请求。失败时就能判断问题出在构建、模型选择还是网络。示例使用 POSIX shell。

## 1. 在 YHC 仓库检查工具链

准备 Git、Make 和 [go.mod](../../go.mod) 指定的 Go 1.27.0。第一次编译需要能获取依赖，检查版本无需模型凭据。

```sh
go version
go run ./cmd/yhc version --output-format json
go run ./cmd/yhc doctor
```

能看到 `schema_version`、`go_version`、`os` 和 `arch` 就说明命令已启动。`doctor` 单独报告模型路由和凭据。在空白环境里，即使 `doctor` 的退出码为 0，`provider.route` 也可能显示 `fail`，`provider.credential` 会跳过。先完成构建，选好模型后再查这两项。独立检查进程没有活动会话，`session.transcript` 显示 `skipped` 属正常情况。

## 2. 选择工作目录

只想在本仓库试用可以继续用 `go run ./cmd/yhc`。要操作其他项目，先在这里执行 `make build`。把对应目录放入当前 shell 的 `PATH`，再进入目标项目。

| 系统 | [构建产物](../../Makefile) |
|---|---|
| Linux x86-64 | `build/linux-amd64/yhc` |
| macOS Apple 芯片 | `build/darwin-arm64/yhc` |
| macOS Intel | `build/darwin-amd64/yhc` |
| Windows x86-64 | `build/windows-amd64/yhc.exe` |

例如在 Apple 芯片的 Mac 上，下面两行让本终端优先使用刚构建的版本。其他系统按表替换目录。

```sh
export PATH="$PWD/build/darwin-arm64:$PATH"
yhc version --output-format json
```

之后的指南都用 `yhc` 表示这个二进制。会话文件和项目级配置与启动目录有关。只在可信项目启动，检查已有的 hooks 和 MCP 配置。

## 3. 发送前核对端点和凭据

示例选择 OpenAI。通过现有密钥管理方式向当前 shell 注入 `OPENAI_API_KEY`，避免在命令行或项目文件里写入密钥。其他模型见[提供方与优先级](configuration-and-providers.md)。

```sh
export PROV=openai
yhc config show --output-format json
yhc doctor
```

这两条检查都不发送模型请求。发出真实代码前，确认以下两项。

- 核对 `result.provider`、`result.model` 和 `result.endpoint` 的 `value` 与 `source`，确认模型与端点符合预期。
- 确认 `result.credential_configured.value` 是 `true`，并查看同一对象的 `source`。如果设置过 `PROV_API_KEY`，它会优先于服务专用的密钥变量。此时 `doctor` 中的 `provider.route` 和 `provider.credential` 都应通过。

有一项不符，先[排查配置来源](troubleshooting.md)。本地检查通过后，仍需一次实际请求才能确认服务可用。

## 4. 用可以自己检查的问题试一次

在 YHC 仓库根目录运行。此处开始使用模型服务，可能产生费用。

```sh
yhc exec --tools Read --max-provider-calls 3 \
  '只读 cmd/yhc/main.go。收到中断信号时，哪个 context 被取消？给出函数名。'
```

对照 [main](../../cmd/yhc/main.go) 检查回答。入口调用 `signal.NotifyContext` 创建 `ctx`，再把它交给 `cmd.ExecuteContext`。如果三次调用内没有完成，先看错误和用量，别把部分输出当成通过。

`--tools Read` 限定可见的内置工具。外部 MCP 工具和已配置的 hooks 仍需单独核对，见[权限边界](permissions-and-safety.md)。

## 5. 回到同一段对话

```sh
yhc sessions list --limit 5
yhc
```

在交互终端输入 `/resume` 选择会话，再追问“失败时是谁设置退出码？”。没有交互终端时，用[脚本入口](automation.md)或[会话管理](sessions-and-transcripts.md)。如果找不到刚才的记录，先核对启动目录和存储设置。
