# 四个终端客户端的交互对照

**Status:** verification
**Last verified:** 2026-12-23
**Acceptance:** M7.4
**Build tag:** `parity`

> **Ownership:** 用真实伪终端和 VT 模拟器采集画面。先核对实际运行的客户端和场景，再比较交互结果。

[验证索引](README.md) · [终端界面](../../architecture/tui/README.md) · [2026-07-16 原记录](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/verification/tui-parity-harness.md)

## 选择场景

仓库有六个场景。[`welcome_screen`](../../../internal/tui/parity/testdata/scenarios/welcome_screen.yaml)、[`prompt_input`](../../../internal/tui/parity/testdata/scenarios/prompt_input.yaml)、[`command_hint`](../../../internal/tui/parity/testdata/scenarios/command_hint.yaml)、[`help_command`](../../../internal/tui/parity/testdata/scenarios/help_command.yaml)、[`multiline_input`](../../../internal/tui/parity/testdata/scenarios/multiline_input.yaml)、[`window_resize`](../../../internal/tui/parity/testdata/scenarios/window_resize.yaml)。[对照规则](../../../internal/tui/parity/parity.go)限定哪些场景可参与比较。普通测试和 `make test-pty` 都不会自动完成这组跨客户端对照。

| `PARITY_PROJECT` | 可比较的场景 | [测试入口](../../../internal/tui/parity/parity_test.go)怎样启动 |
|---|---|---|
| `yhc` | 六项 | 依次查 `-yhc-bin`、`PARITY_YHC_BIN`、仓库内的 `build/linux-amd64/yhc`。禁用鼠标，使用测试密钥和 `agenticopenai` |
| `crush` | 六项 | 用 `PARITY_CRUSH_BIN` 指定二进制 |
| `claude-code-ripe` | 六项 | 在 `PARITY_CLAUDE_DIR` 下运行 `bun scripts/dev-cli.ts`，关闭自动更新和遥测 |
| `codex` | 仅 `welcome_screen` | 依次查 `-codex-bin`、`PARITY_CODEX_BIN` 和 `PATH`，用临时 `CODEX_HOME` 启动 |

## 单独采集 YHC 欢迎页

测试会给 YHC 传 `--yolo`。只在隔离的测试环境运行，别在有真实凭据或待处理文件的目录里提交输入。下面的命令从仓库根目录构建临时测试程序，切到空目录，用临时主目录和本机回环地址启动。

```bash
(
  set -eu
  work=$(mktemp -d)
  trap 'rm -rf -- "$work"' EXIT
  mkdir "$work/home" "$work/run"
  scripts/go-cache go build -o "$work/yhc" ./cmd/yhc
  scripts/go-cache go test -tags=parity -c ./internal/tui/parity -o "$work/parity.test"
  cd "$work/run"
  env -i HOME="$work/home" PATH=/usr/bin:/bin LANG=en_US.UTF-8 \
    PARITY_PROJECT=yhc PARITY_YHC_BIN="$work/yhc" PROV_BASE_URL=http://127.0.0.1:1 \
    PARITY_SCENARIO=welcome_screen "$work/parity.test" \
    -test.v -test.run '^TestCaptureSingle$' -test.timeout 40s
)
```

核对输出里的 `welcome_screen / initial [yhc]` 和实际画面。`TestCaptureSingle` 遇到未知项目名也会启动 YHC，且不会调用 `SupportsScenario`。看到一帧画面只能说明该场景采集成功。

## 复核 Codex 启动条件

先检查默认项目名和凭据环境处理。下面两项不启动 Codex。

```bash
scripts/go-cache go test -tags=parity ./internal/tui/parity \
  -run '^(TestYHCIdentityDefaults|TestCodexParityEnvironmentRemovesInheritedAuth)$' -count=1 -v
```

已安装 Codex 时可再运行启动测试。

```bash
scripts/go-cache go test -tags=parity ./internal/tui/parity \
  -run '^TestCodexInvocationDeterministic$' -count=1 -v
```

两次启动各用独立主目录，去掉继承的 `OPENAI_API_KEY`、`CODEX_API_KEY` 和 `OPENAI_BASE_URL`，关闭启动更新检查和备用屏幕。断言要求两次各采到一帧，规范化后相同且含 `codex`。登录选项的个数、认证成功和模型响应都不在断言内。扩大场景范围前要先隔离模型与网络依赖，再验证两次采集稳定。

## 阅读对照结果

`TestGenerateParityReport` 需要指定 `PARITY_REPORT_OUTPUT` 或 `-report-output`。缺少程序可能导致整个测试跳过。单个场景失败时，测试会记日志并继续写其余结果。逐项检查 `SKIP`、失败日志和报告中的客户端组合。结构比较会处理 ANSI、行尾空白和品牌名，有疑问时回看原画面。
