# YHC · Yet Hooked on Coding

YHC 是用 Go 和 [Eino](https://github.com/cloudwego/eino) 构建的编程助手。你可以在终端里让它追踪一次调用、审阅补丁或运行测试，也可以在桌面工作台继续对话，或把单次任务接入脚本。

[开始使用](docs/guides/getting-started.md) · [工作台](docs/guides/desktop-workbench.md) · [命令与快捷键](docs/guides/interaction-modes-and-commands.md) · [故障排查](docs/guides/troubleshooting.md) · [文档地图](docs/README.md)

## 先跑一次本地检查

在仓库根目录用 [go.mod](go.mod) 指定的 Go 1.27.0 工具链运行。首次构建可能下载 Go 依赖，下面两条命令都不调用模型。

```sh
go run ./cmd/yhc version --output-format json
go run ./cmd/yhc doctor
```

第一条输出构建信息，第二条检查本地配置并跳过网络探测。尚未配置模型时，即使 `doctor` 返回 0，`provider.route` 也可能显示 `fail`，`provider.credential` 显示 `skipped`。先按[模型配置指南](docs/guides/configuration-and-providers.md)设置凭据。

还没有模型凭据，也可以用[空输入示例](docs/guides/automation.md#先跑一条不需要密钥的失败用例)验证脚本。它会在请求模型前退出，便于核对退出码与 JSONL 输出。

## 让它读一段真实代码

下面以已设置 `OPENAI_API_KEY` 为例。先运行 `PROV=openai go run ./cmd/yhc config show`，核对模型和服务端点。确认无误后，在可信项目里运行下面的命令。提示和读取到的代码可能发送给所选模型服务并产生费用。

```sh
go run ./cmd/yhc exec --provider openai --tools Read \
  '读取 cmd/yhc/main.go，指出哪个函数决定退出码，并给出依据。'
```

想追问时，运行 `go run ./cmd/yhc` 进入交互终端，用 `/resume` 选择刚才的会话。`--tools` 只筛选内置工具，外部 MCP 服务和 hooks 另有配置。先了解[授权和进程隔离](docs/guides/permissions-and-safety.md)，再让助手修改文件。

| 接下来的任务 | 入口 |
|---|---|
| 在自己的仓库运行 | [构建二进制并切换工作目录](docs/guides/getting-started.md) |
| 把结果交给脚本 | [读取 JSON、JSONL 和退出码](docs/guides/automation.md) |
| 继续、分叉、导出或删除会话 | [会话操作](docs/guides/sessions-and-transcripts.md) |
| 连接 IDE 或提供工具服务 | [ACP、MCP 与其他入口](docs/guides/interaction-modes-and-commands.md) |
| 追踪一次请求或修改实现 | [运行链路](docs/architecture/README.md) · [源码地图](docs/architecture/code-map.md) · [贡献流程](CONTRIBUTING.md) |
| 查一项设计如何落地 | [设计与实施](docs/superpowers/README.md) · [交付记录](docs/migration/history/README.md) |

## 项目与许可

[项目方向](PROJECT_DIRECTION.md) 说明设计取舍。[演进记录](docs/migration/README.md) 分开维护现状、已知缺口与后续工作。[安全报告](SECURITY.md) 使用私密渠道。

项目自有代码和文档采用 [Apache-2.0](LICENSE)。随附的第三方内容保留各自的许可和声明，见 [NOTICE](NOTICE)。准备分发源码或二进制包时，按[发布审查指南](docs/publication/README.md)核对来源、依赖和随包声明。
