# 按失败风险选择测试

**Status:** current

**Last verified:** 2026-12-20

> **Ownership:** 帮维护者选择能暴露缺陷的测试，说明通过后还需要核对什么。

从用户看见的失败选测试。例如，“撤销后文件内容不对”需要比较磁盘上的内容，仅检查成功提示会漏掉问题。若结论涉及文件、进程重启或终端模式，就要在对应位置观察结果。提交步骤和失败恢复见[验证流程](verification.md)。

## 写入被拒绝后文件仍不存在

脚本以 0 退出时，能否认定文件已写入？在仓库根目录运行[`TestPermissionRejectedNoWrite`](../../scripts/e2e/harness_test.go)。需要 Go、Git 和本机回环网络。测试使用临时仓库和本地模拟服务，无需模型密钥。

```sh
scripts/go-cache go test ./scripts/e2e -run '^TestPermissionRejectedNoWrite$' -count=1 -v
```

确认输出有 `--- PASS: TestPermissionRejectedNoWrite`。如果只看到 `no tests to run`，请检查命令里的用例名。这个测试同时验证三个结果。

| 观察位置 | 此场景的预期 | 只看这一项会漏掉什么 |
|---|---|---|
| 下一次模型请求 | `Write` 调用（ID 为 `w`）的结果包含 `permission denied` | 即使返回拒绝，也可能已误写磁盘 |
| CLI 终态 | `status` 和 `terminal_reason` 均为 `completed`，`exit_code` 为 0 | 对话正常结束时，工具请求仍可能被拒绝 |
| 临时仓库 | `no.txt` 不存在，Git 工作区干净 | 如果模型从未请求写入，文件同样不会出现 |

[模拟服务的步骤](../../scripts/e2e/testdata/permission-rejection/provider/steps.json)先请求 `Write`，再检查工具结果。[场景定义](../../scripts/e2e/testdata/permission-rejection/scenario.json)指定 `plan` 模式和预期文件状态。执行器 [`runScenario`](../../scripts/e2e/harness_test.go) 分别核对终态、请求次数、文件和 Git 状态。换成“允许覆盖已有文件”的场景时，还应核对写入后的内容或摘要。

## 把缺陷变成回归测试

1. 记录入口、版本或提交、系统与终端、预期和实际行为。只保留脱敏的事件顺序和结束原因。
2. 缩小到一条命令和一个可独立判断的失败。先证明旧实现确实因该原因失败，排除环境和测试预期本身的问题。
3. 沿[源码地图](../architecture/code-map.md)定位运行时、入口适配、持久化、终端或模型服务。预期值来自独立记录或外部结果，避免用被测函数计算答案。
4. 修复后重跑原场景和受影响的入口，再按[验证流程](verification.md)检查完整差异。记录首个失败命令、随机种子和仍未复现的环境。原因未明的重试成功要单独说明。

只在测试专用目录创建仓库和会话。关闭 PTY、子进程、服务、流和文件描述符。会话排查默认看结构化元数据，避免导出提示词、模型回复、环境变量、凭据、完整会话或机器路径。

## 按改动选择观察点

| 改动 | 至少验证 | 常见遗漏 |
|---|---|---|
| 查询循环、工具调用、压缩或取消 | 有序事件、明确的终态原因和副作用 | 终态后又发事件，或工具重复执行 |
| 会话、检查点、持久化目录 | 模拟损坏和崩溃，再用新进程恢复、分叉与回放 | 回放重新派发工具，或恢复了一半状态 |
| 权限、hooks、队列或所有权转交 | 放行、拒绝、超时与取消，并发竞争时仅完成一次 | 子进程未退出，迟到的结果覆盖最终决定 |
| TUI、plain、headless、ACP、独立 MCP 或子 Agent | 同一组输入走每个受影响的入口，核对依赖构造及输出 | 命令已注册，实际调用缺少依赖 |
| 解析、Unicode、标注或编码 | 典型输入、非法输入和往返不变量 | 按字节截断字符或丢失控制序列 |
| 渲染、终端生命周期 | 代表性宽度下的帧、长历史性能和[终端恢复](#哪些结论需要真实终端) | 异常退出后模式残留 |
| 性能敏感路径 | 先固定正确性，再记录基线、数据集、样本数、环境和预算 | 用单次耗时认定性能退化 |

### 用哪种方法

优先用 Go 标准库的 `testing`。只有在现有方法缺少必要能力、新依赖能稳定诊断且降低整体复杂度、维护责任明确时，才引入新的测试框架。

- **单元和表驱动测试**适合校验、状态转换与错误映射。包内集成测试把真实协作者接起来，场景测试再核对事件顺序和外部状态。进程内模拟无法验证重启行为。
- **属性与 [fuzz 测试](https://go.dev/doc/security/fuzz/)** 每次只跑一个目标，用不变量或第二个解码器判定，保留能重现缺陷的最小输入。属性更清楚且可记录种子时，可用 `testing/quick` 或小型生成器。
- **并发测试**先用通道、屏障、等待组或测试钩子固定竞争点，再跑 [race detector](https://go.dev/doc/articles/race_detector)。`time.Sleep` 不能保证顺序。依赖虚拟时间或 goroutine 静止状态的纯 Go 测试可用 [`testing/synctest`](https://pkg.go.dev/testing/synctest)，真实子进程、PTY、文件锁和 ACP stdio 要另测。
- **Golden 测试**适合稳定的协议投影、终端帧和事件序列。记录更新命令并审阅预期样本，去掉不稳定的时间戳、随机 ID 和模型文案。故障恢复还需观察新进程读到的结果。
- **基准测试与任务评测**分别回答指定路径的开销和固定任务的完成情况。`coverage.json` 只辅助定位缺少覆盖的代码。真实模型和操作系统界面需要各自的观察记录。

## 选择专项命令

[Makefile](../../Makefile)定义命令和预算，[检查策略](../../quality/iteration.yaml)按改动选择必跑项。`make test` 覆盖其中一部分用例，各专项命令仍有各自的运行条件。某项一旦被计划选中，就按计划验收。未选中的测试可以按风险加跑。

| 命令 | 适用范围 |
|---|---|
| `make test-contract` | 查询循环、终态顺序、回放快照、会话原子替换和 ACP 加载交付 |
| `make test-race` | 权限竞争、Goal 续跑、恢复的提交与中止、ACP 回放与重连 |
| `make test-pty` | Unix 上的 plain、TUI、终端尺寸和模式恢复。Windows 上记录为不适用 |
| `make test-fuzz-smoke` | 命令解析、TUI 字符宽度、控制字符和标注往返。每个目标默认 5 秒 |
| `make test-risk` | 合并运行 contract、race 和 PTY 三组，fuzz 单独安排预算 |
| `make test-e2e` | 构建真实 CLI，运行本地模拟服务场景，另测选定的引擎、ACP、权限竞争和 PTY 路径 |
| `make desktop-check` | 桌面适配与工作台相关的自动化检查，实机范围见[桌面验收](desktop-packaging.md) |

`make test` 默认通过 `TEST_PACKAGE_PARALLEL=2` 限制同时运行的包数。[CI](../../.github/workflows/ci.yml) 用 1。主机启动进程较慢时可运行 `make test TEST_PACKAGE_PARALLEL=1`。显式 `-p` 优先于 `GOFLAGS` 中的同名参数，包内并发、覆盖范围和各场景时限保持不变。

扩大探索预算时记录原因，例如 `make test-fuzz-smoke TEST_FUZZ_TIME=30s`。若缺少同步条件，延长时限也无法保证顺序。要把额外测试列为 CI 必跑项，先记录耗时和不稳定失败情况。

### 真实二进制能证明什么

`test-e2e` 包括拒绝写入、读改测、非法工具参数、流式取消、写入后恢复、过载回退等场景。文件摘要、Git 状态和前次工具结果提供独立依据。放行、失败或恢复的结论限于相应场景。

以[流中断后的冷恢复](../../scripts/e2e/stream_resume_test.go)为例。`TestDeepSeekInterruptedStreamColdResumeKeepsOnlyCommittedWork` 先完成一次写入，再由本地服务模拟 DeepSeek 流提前结束、连接重置或终态缺少用量。正常响应显式将缓存和推理用量填为 0，避免用量校验提前中断场景。

```mermaid
sequenceDiagram
    accTitle: 中断后用新进程恢复会话
    accDescr: 第一进程已写入文件，下一次调用的用量未知。新进程带独立额度恢复，先前写入保持原样，未提交的调用不得重放。
    participant A as 首次 CLI
    participant S as 本地模拟服务
    participant W as 测试仓库
    participant B as 恢复后的 CLI
    S-->>A: 请求写入 marker.txt
    A->>W: 完成写入
    A->>S: 发送工具结果
    S-->>A: 流中断或缺少用量
    Note over A: run_usage_unknown
    B->>S: 用新额度请求恢复并带回先前工具结果
    S-->>B: 继续回答并结束
    Note over W: marker.txt 保持原样，写入没有重放
```

新进程显式获得一次新的调用额度。核对旧工具结果、已写文件的内容和未执行的残缺调用，并分别检查原调用中已知与未知的用量。新请求成功也不能给旧的未知用量补零。

### 什么时候需要额外诊断

- `make verify-deep` 按风险选择 `test-fault-injection`、`test-fuzz-deep`、`test-e2e-deep` 和 `test-pty-deep`。平台不适用时继续检查。遇到首个失败或必需项阻塞时停止，将裁剪后的记录保存为 `build/iteration/<diff-digest>/deep-intake.json`。相同差异再次运行会回放原平台、顺序和结果，不会覆盖首份记录。
- `make eval-baseline` 用本地脚本模拟模型，在固定的 `localized-write-fix/v1` 仓库任务上检查 headless 结果、写入范围、清理和用量。它独立于 `verify`、必跑 CI 和发布构建。结论不覆盖真实模型、其他入口、恢复行为或操作系统级隔离。更多方法见[离线诊断](evaluation/diagnostics.md)。

评测报告禁止覆盖。再次评测前，选一个尚不存在、归本次测试所有的路径，例如下方路径。遇到重名时换路径，保留已有报告。

```sh
make eval-baseline EVAL_REPORT=build/evaluation/p43-second-run.json
```

## 哪些结论需要真实终端

| 要证明的行为 | 到哪里观察 |
|---|---|
| 输入分派、状态和布局计算 | reducer、包内契约和不同宽度的预期帧 |
| 输入字节、调整尺寸、退出和清理 | 真实进程与伪终端（PTY）。覆盖正常、报错、取消和 panic，核对退出状态、子进程、终端模式恢复 |
| 字体、像素、系统剪贴板权限和窗口焦点 | 在目标系统实机操作。记录平台、应用版本、场景、实际可见结果、经授权的脱敏截图与清理结果 |

交叉编译只说明可以构建。PTY 通过后仍需单独说明实机情况，实机观察也不能抵消结构化检查的失败。调查步骤、场景目录和[盲测用例](../../.agents/skills/defect-investigation/references/forward-test-cases.md)见[缺陷定位流程](../../.agents/skills/defect-investigation/SKILL.md)。复现早期专项验收时查[历史验证方法](../migration/verification/README.md)。
