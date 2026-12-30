# 验证一次提交

**Status:** current

**Last verified:** 2026-12-31

> **Ownership:** 说明哪些检查随差异变化，怎样验证即将推送的提交，以及检查失败后从哪里继续。

先在仓库根目录核对差异。新建的文件若还未纳入 Git，就不会出现在验证计划里。提交后，只有 `make change-evidence-ready` 成功，才说明本地验证结果与这次提交匹配。远端 CI 和人工验收另行记录。

## 从改动到推送

### 1. 确认哪些文件会被检查

```sh
git status --short --branch
git diff --stat
git diff --cached --stat
```

遇到 `??`，逐个确认新文件是否属于这次修改。比如新增了 `docs/guides/example.md`，先检查内容，再用 `git add -- docs/guides/example.md` 纳入它。如果已跟踪的文件还有无关修改，把它们留在原工作区，另用独立 worktree 完成本次提交。

```sh
make change-plan
```

在 `Changed owners` 里逐个核对预期路径，再看 `Required checks`。未跟踪文件只计入 `Outside-scope untracked count`，内容不参与验证摘要。计划包含未暂存的已跟踪修改，只看暂存区可能漏掉其他人的改动。

`make change-plan` 只列出检查项。初始表里的 `blocked` 表示尚无执行结果。要看已运行的检查，用 `make change-evidence`。

### 2. 验证差异并提交

文档改动先按[文档检查](#检查文档改动)试跑示例，代码改动按[测试策略](testing-strategy.md)补回归。

改到 Go 文件时，建议在 `make verify-focused` 前先运行 `make fmt-check`。它只列出需要格式化的文件。确认工作树没有无关改动后，可用 `make fmt` 统一格式，检查 `git diff` 后回到第 1 步。这样能在提交前发现对齐问题，避免[格式化使提交后的验证中断](#格式化后为什么不能沿用检查结果)。

核对范围后执行以下命令。

```sh
make verify-focused
git diff --check
git diff --cached --check
```

确认 `verify-focused` 成功后，逐项审阅 `git diff` 和 `git diff --cached`。下面假设只改了已有的脚本指南，实际提交时替换为本次审阅过的路径和说明。

```sh
git add -- docs/guides/exec.md
git diff --cached -- docs/guides/exec.md
git commit -m "docs: clarify how to read exec results" -- docs/guides/exec.md
```

如果又修改了内容，回到第 1 步。如果只是暂存并提交同一份内容，且原记录只有通过或不适用的 focused 检查，就可以在干净的主题分支上沿用。

### 3. 验证已提交的内容

用 `git status --short --branch` 确认当前位于主题分支，不能是 `master` 或 detached HEAD。已跟踪文件和暂存区都要与 `HEAD` 一致，且没有正在进行的 merge 或 rebase。

```sh
make verify-merge
make change-evidence
make change-evidence-ready
```

`verify-merge` 先核对 focused 结果和工作树，再运行 `fmt` 并重新规划。全部适用检查通过后，状态从 `merge_verified` 进入 `evidence_ready`。后两条命令分别用于查看记录和断言当前提交已通过，都不会补跑检查。`fail` 或必需项 `blocked` 时，验证命令仍输出结果并以非零状态退出。

```mermaid
flowchart TD
    accTitle: 验证未通过时从哪一步继续
    accDescr: 文件或基线变化需要重新规划。环境问题需保留失败记录，修复环境后开启新一轮验证。仅本地检查全部通过才可以推送。
    A["查看 make change-evidence"] --> B{"当前验证状态"}
    B -->|"仅有未执行的占位项"| J["按当前步骤运行检查"]
    B -->|"文件或基线已变"| C["重新规划并验证差异"]
    B -->|"检查已执行但失败或受阻"| D{"已确认原因吗"}
    D -->|"实现或测试有误"| E["修复并重现原场景"] --> C
    D -->|"环境已修复"| F["make change-evidence-restart"] --> K["重跑 focused 和 merge 检查"]
    D -->|"尚未查明"| G["保留首个失败和日志"]
    B -->|"检查已齐且提交未变"| H["运行 make change-evidence-ready"]
    H -->|"成功"| I["推送主题分支"]
    H -->|"未通过"| G
```

## 检查文档改动

| 改了什么 | 怎样核对 | 应当看到什么 |
|---|---|---|
| 指南、架构或索引 | `make docs-check-ci`，有本地参考树时再跑 `make docs-check` | [文档规则](documentation-policy.md)、队列、清单和迭代策略均通过。前者用 `check-ledger` 核对仓内账目，后者用 `check` 对照参考树 |
| 仓库技能及其参考页 | 在 Git 工作树执行 `make docs-check-ci` | 同时校验 Git 跟踪的 `.agents/skills/` Markdown 内的本地链接和锚点。本机未跟踪的技能不参与，技能链接也不算文档导航。无 Git 索引的源码归档跳过这一项 |
| 引用早期实现 | `make docs-check-ci`，再按[开发序号](../history/project/early-development.md#查一次改动)核对原文 | 检查器会拦截文档和受跟踪技能中指向旧仓库的 GitHub 地址，覆盖 Markdown、HTML、CSS 和 YAML。公开摘录没有对应文件时，写明证据范围，保留可核实的结论 |
| 首页、贡献入口或安全政策 | 运行下方公开仓库检查 | 公开文件、固定链接和必要声明都在。两个文档目标都没有执行这条 Go 测试 |
| 移动含长路径或模拟数据的示例 | `make publication-scan-expression PUBLICATION_ROOT=.` | 没有新增或失效的命中。遇到报告时按[发布审查](release.md#隐私与依赖检查)逐条核对 |
| 命令、输出或图示 | 以文中前提重跑成功与失败示例，渲染图示 | 退出码、输出字段、分支条件互相吻合。链接检查无法证明这些行为 |

修改命令或模型配置说明时，另外运行下面的 Go 测试。它们对照 Cobra 检查入口和参数，核对启动提示、技能、现行文档和验证页中的命令，还会用[模型指南](../guides/models.md)的 JSON 示例初始化运行时。举例说明旧名称时，把名称链接到[迁移表](../architecture/capabilities/commands.md#已移除命令的兼容处理)。仍需在目标入口实测参数组合和命令可用性。

```sh
scripts/go-cache go test ./cmd/yhc/cmd ./scripts/docs_check ./engine/commands ./engine/provider -count=1 \
  -run '^Test(DocumentedCLIEntrypoints|CLICommandTreeAndFlagScope|RuntimeHelpDescribesSupportedInputs|CurrentCommandReferences|CommandMentions|SkillMigrationLinks|PermissionModeCompletion|ProviderNameHints|ModelGuideDefaults|ModelGuideRuntimeExamples)$'
```

公开仓库检查单独运行。

```sh
scripts/go-cache go test ./scripts/docs_check -run '^TestPublicGovernanceFilesAndCanonicalLinks$' -count=1
```

缺少 `.reference` 时，迭代验证把 `docs-check` 记为 `not_applicable`，仍会执行 `docs-check-ci`。若移动示例还改到了 `quality/publication.yaml`，[分类规则](../../quality/iteration.yaml)会把该文件归入 `governance`。重新运行 `make change-plan`，按新计划接受测试、构建和模块边界等检查。

## 为什么旧记录不能直接复用

[差异摘要](../../scripts/iteration/git.go) `diff_digest` 包含版本前缀、实际比较基点和已跟踪文件的二进制补丁。`HEAD` 单独记录。基点变化后，即使补丁相同也要重新验证。旧版只按补丁保存的记录留在原目录，不导入当前验证。

只有提交前后的计划除 `head` 外完全一致、主题分支干净、focused 结果完整且成功时，[合并前验证](../../scripts/iteration/verify.go)才能沿用它们。失败、阻塞和 merge 结果都不会随提交迁移。`make verify` 方便一次运行 `fmt-check`、静态检查、测试和构建，不保存本流程所需的记录。

- 计划按 [Makefile](../../Makefile) 默认与 `origin/master` 比较。`ITERATION_BASE` 可指定其他认可的基线，`ITERATION_FORMAT=json` 输出机器可读结果。需要关联已接受的演进任务时设置 `ITERATION_SLICE_ID`，任务顺序由[执行队列](../migration/PLAN.md)决定。
- 文件没有归属、同优先级归属冲突、策略无效或存在未完成的 merge/rebase 时，先处理相应问题再规划。
- 每个克隆可用 `make setup-git-hooks` 安装[推送前检查](../../.githooks/pre-push)。它先保护 `master`，再只读核对每个非删除目标的提交、基点、摘要和验证状态。推送其他提交时，当前 `HEAD` 的结果不能代替目标提交的结果。

只在例外恢复时核对已有的绕过设置。`EINO_ALLOW_MASTER_PUSH=1` 只影响直接推送保护。`EINO_ALLOW_STALE_EVIDENCE=1` 会警告并跳过证据查询，分支保护和引用格式检查仍在。使用任一设置都要在交接中说明，仍须评审。

## 检查失败后怎么继续

先运行 `make change-evidence`，再查 `build/iteration/<diff-digest>/`。失败时保留限长日志，通过后移除临时日志。每轮验证保留第一次执行失败的结果。只有尚未执行的 `blocked` 占位项，才能在首次运行时补上结果。

| 现象 | 接下来做什么 |
|---|---|
| `fmt` 改写了文件 | 检查格式差异与 `head-tree-clean`。如果已记录 merge 检查，见[格式化后如何重新验证](#格式化后为什么不能沿用检查结果) |
| 测试断言失败 | 留下首条命令和随机种子，定位实现或预期值的问题，按[缺陷复现步骤](testing-strategy.md#把缺陷变成回归测试)修复并复测 |
| 找不到缓存或缓存不可写 | 核对 [Go 缓存](#使用共享缓存)，确认进程有权限。分清命令未能启动和用例已经失败 |
| 等待时间过长或主机争用 | 查看 `logs/test-events.jsonl` 里的实时 Go 测试事件，先排除已有的断言失败。下方预算仅适用于迭代验证中的全量 `test` |
| 验证锁被占用 | 核实同一 worktree 上是否仍有验证、深度检查或重启操作。慢任务不能据此判定为死锁 |

### 格式化后为什么不能沿用检查结果

如果 `fmt` 通过，`head-tree-clean` 却受阻，先看 `git diff`。例如把 Go 测试中的文档路径改短，`gofumpt` 会重新对齐同组字符串。即使 `git diff -w` 看不出差别，文件字节和差异摘要仍然变了。`fmt` 和 `fmt-check` 都按 [`GO_FORMAT_DIRS`](../../Makefile) 选择目录。

[验证器](../../scripts/iteration/verify.go)在新摘要下记录 `merge/fmt` 和工作树检查。此时即使重跑 focused 成功，再提交也可能收到 `focused promotion cannot carry failed, blocked, or merge evidence`。[记录迁移检查](../../scripts/iteration/store.go)只接受纯 focused 结果，单独修改提交号无法消除已有的 merge 记录。

保留原记录并审阅格式差异。有其他必要修正时，按最终差异从第 1 步重新验证。若要原样复核已提交的同一版本，可在独立、干净的主题工作树核对同一基点、提交和所需参考树，依次运行 `make change-plan`、`make verify-focused` 和[提交后的检查](#3-验证已提交的内容)。证据保存在执行验证的工作树里。不要把过期记录当作超时重启。

### 环境恢复后重新验证

只有确认环境原因并修复后，才在原来的干净主题分支上重新开始。若上一次有实际超时记录，可运行以下命令。

```sh
make change-evidence-restart ITERATION_RESTART_REASON=environment_timeout
```

其他已修复的环境故障用 `environment_repaired`。普通的非零退出不满足 `environment_timeout`。[重启逻辑](../../scripts/iteration/restart.go)要求至少一项检查实际执行后失败或受阻。仅有占位项、计划过期、路径不安全或分支不符合要求时，重启会被拒绝。

重启将完整记录移至 `build/iteration/history/<diff-digest>/<attempt-id>/`，新记录关联原目录，从空结果开始。重新运行 `make verify-focused` 和[提交后的全部检查](#3-验证已提交的内容)。`make iteration-metrics` 只汇总当前目录，无法据此统计历史尝试的失败率。

若移动中断，使用相同命令和原因继续。恢复日志会阻止新验证，系统不会自动清除该日志或遗留的 `verification.lock`。先核实进程归属，确认锁已废弃再处理。锁仅协调同一 worktree。

### 何时调大全量测试预算

已有超时失败记录时，先按[环境恢复步骤](#环境恢复后重新验证)重启并重跑 focused 检查。合并前的全量 `test` [默认限时](../../scripts/iteration/runner.go)为 15 分钟，包含编译。确有主机争用或冷缓存证据时，可指定 [1 至 60 分钟的预算](../../scripts/iteration/budget.go)和原因。比如遇到主机争用，用下列命令替换第 3 步中的 `make verify-merge`。

```sh
make verify-merge ITERATION_TEST_TIMEOUT=45m ITERATION_BUDGET_REASON=host_contention
```

冷缓存使用 `cold_cache`。只有含全量测试的 merge 验证接受这两个参数，其他检查和用例自身的时限不变。实际执行的预算与原因写入 JSON 和 Markdown。复用结果时省略参数可保留原值，显式指定的值必须一致。改预算无法重跑已记录的失败。

## 使用共享缓存

日常构建、测试和评审共用配置好的 Go 缓存。在 macOS 或 Linux 上，[任务启动脚本](../../scripts/go-cache)用 Python 3 去掉 shell 对 `GOCACHE` 的覆盖，按 `go env GOCACHE` 使用现有配置。在最外层调用一次即可。

```sh
scripts/go-cache go test -race ./scripts
scripts/go-cache make verify-focused
```

只想重新执行测试时用 `-count=1`，仍能复用编译结果。专门测冷构建时，每轮单独运行 `scripts/go-cache --isolated go test -count=1 ./internal/buildinfo`。它创建空缓存，中断或终止时停止任务，退出时清理目录。报告留在外面，模块下载另算。强制杀进程或主机崩溃可能留下目录。已有评测器沿用自身隔离方式。

## 只读预览 Go 改写建议

在仓库根目录运行 `scripts/go-cache make go-fix-preview`。默认查看 `./...` 的 `stringsseq`、`mapsloop`、`newexpr` 和 `errorsastype`。可以缩小范围，多个规则或包用空格隔开。

```sh
scripts/go-cache make go-fix-preview GO_FIX_RULES="stringsseq stringscut" GO_FIX_PACKAGES="./tools ./engine/commands"
```

[预览目标](../../Makefile)用 `go vet` 调用当前工具链的 `fix` 分析器，关闭写入并输出 JSON 诊断。仅有改写建议时命令成功。包加载、类型检查或工具执行失败时，命令返回非零。即使退出码为 0，也要查看 JSON 中的 `error` 字段，分析器自身的错误可能只在那里报告。它不加入 CI 或提交门禁。规则限于目标列出的名称，包参数使用 `.` 或 `./` 开头的本地路径。

要看补丁文本，可单独执行 `scripts/go-cache go fix -diff -stringsseq ./tools`。该命令有差异也返回非零，需同时看标准错误。采纳前核对边界行为，例如末尾空行、映射覆盖顺序和指针零值。实际修改后重新运行 [提交验证](#从改动到推送)。若改动涉及发布策略中的行号，再运行 `make publication-check-policy publication-scan-expression PUBLICATION_ROOT=.`。

## 其他维护工具

| 工具 | 用途和限制 |
|---|---|
| `make worktree-audit` | 只读列出 worktree。可设 `WORKTREE_AUDIT_FORMAT=json`。风险提示供人工判断，无法读取或解析时命令失败。它不会清理分支，也不授权删除 |
| `make check-boundaries` | 非纯文档计划必跑。对比全仓库内部依赖，分开列出生产和测试引用。新增禁止的生产引用或在规定平铺的目录下新建包会失败 |
| `make verify-deep` | 按差异选择[额外诊断](testing-strategy.md#什么时候需要额外诊断)。仅供排查，不改变 `evidence_ready` |

**使用 Codex 时**，只有信任项目的 [hooks 配置](../../.codex/hooks.json)且开启相应功能后，才会自动维护上下文。[适配器](../../scripts/iteration/hook.go)接收有大小限制的 JSON，按会话串行更新 `build/iteration/hooks/`，只保存允许的字段，不解析对话正文。`SessionStart` 最多提供 2,048 个 UTF-8 字节。若本会话产生已跟踪改动且验证过期，`Stop` 最多要求继续一次。

关掉 hooks 仍可手动执行本页流程。推送前检查和 `$skill-runtime` 约定照常适用。用 `bash .codex/hooks/iteration_test.sh` 验证有无配置的两种路径，无需读取真实会话。另见 [Codex hooks 说明](https://learn.chatgpt.com/docs/hooks)。

**追溯设计时**，可查[迭代质量设计](../history/project/verification.md)、
[策略与计划生成](../history/project/verification.md)和
[缺陷与模块边界](../history/project/verification.md)。边界检查落地只证明检查工具可用。S4 的产品模块验收仍需已接受的 `Ready` 任务在实际模块上以测试证明行为保持，不能据此把 P44 视为可执行任务。
