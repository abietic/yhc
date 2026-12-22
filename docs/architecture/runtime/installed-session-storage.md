# 安装 SQLite 会话后端

**Status:** current
**Last verified:** 2026-12-03

> **Ownership:** 想更换会话存储的用户可以在这里完成安装、切换、验证和卸载。协议消息、存储目录或选择生效时间变化时更新本页。

切换前记下 JSONL 会话 A 的 ID。切到 SQLite 后新建会话 B，退出并重启进程，确认能继续 B。最后切回 JSONL，重新打开 A。这组检查可以验证两个后端的选择与恢复，旧记录是否迁移需要单独核对。

使用支持存储协议 v1 的 YHC 和带 `sqlite3` 标准库的 Python 3。同一个 YHC 二进制可以在内置 JSONL 和第三方 SQLite 之间切换。下面的安装命令登记本地包目录，使用期间请保留该目录。[示例清单](../../../examples/plugins/sqlite-session/plugin.json) · [后端程序](../../../examples/plugins/sqlite-session/backend.py)

## 用一次会话验证切换

从仓库根目录开始。在项目中已有 JSONL 会话时，先记下一个 ID，最后可以切回来核对。

```sh
yhc sessions list
yhc plugins install ./examples/plugins/sqlite-session
yhc plugins select persistence package.sqlite-session.persistence
yhc exec "回答一次存储测试" --output-format json
```

将最后一条命令返回的会话 ID 赋给 `sid`。下一组命令分别启动独立宿主，读取同一个 SQLite 后端。

```sh
sid='<刚创建的会话 ID>'
yhc sessions list
yhc sessions export "$sid" session.md
yhc sessions resume "$sid"
yhc sessions fork "$sid" review
yhc plugins select persistence yhc.jsonl
yhc plugins uninstall sqlite-session
yhc sessions list
```

切换决定新宿主读取哪一组会话。卸载撤销包登记，保留 SQLite 数据。重新安装并选中同名包后，可以继续恢复原来的 `sid`。已经打开的宿主持有启动时取得的程序快照。主会话及其子代理使用同一份选择。用户可从内置 JSONL 启动，无需 Python。[CLI 跨进程验收](../../../scripts/e2e/session_storage_plugin_test.go) · [ACP 加载、回放与删除验收](../../../server/acp/runtime_profile_test.go)

清单里的 `version` 是包的发布版本。宿主单独核对协议号，示例再核对 SQLite 的 `application_id`、`user_version` 与表结构。更新本地包目录中的程序会影响随后启动的宿主；需要改变数据格式的升级应先安排备份与迁移。

## 一条消息何时算保存成功

```mermaid
sequenceDiagram
    accTitle: 一次 SQLite 会话写入
    accDescr: 宿主锁定项目内的插件目录。子进程从数据库还原会话记录。宿主完成编码后，子进程提交数据库并确认，宿主随后释放锁。
    participant E as QueryEngine
    participant H as 宿主 Storage
    participant P as Python 子进程
    participant D as SQLite
    E->>H: 记录消息
    H->>P: hello v1 / begin(write)
    P->>D: 开启事务，读取已提交版本
    P-->>H: 私有 JSONL 投影可用
    H->>H: 用原有编码器写入记录
    H->>P: commit
    P->>D: 提交
    P-->>H: ok
    H-->>E: 写入成功
```

默认存储直接使用项目的 `.yhc/transcripts/`。示例使用其下的 `.yhc-storage/sqlite-session/`，数据库是 `.yhc-session-store.sqlite3`。同目录的 `*.jsonl` 供宿主编码、分页和回放，每次事务由数据库校准。私有媒体、WorkBoard 等关联文件仍由宿主管理，备份时应关闭使用该目录的宿主并保留整个目录。跨后端迁移需要另行安排。[会话适配器](../../../engine/session/volume_storage.go) · [事务记录器](../../../engine/transcript/transactional_journal.go)

## 插件作者实现什么

将以下清单保存为 `plugin.json`，与单文件入口 `backend.py` 放在同一目录。本例的包名为 `sqlite-session`，对应角色名为 `package.sqlite-session.persistence`。安装登记包路径，选择时宿主启动解释器握手，第一次访问会话时才打开数据库。[完整示例包](../../../examples/plugins/sqlite-session/plugin.json)

```json
{
  "name": "sqlite-session",
  "version": "1.0.0",
  "coreProviders": {
    "sessionStorage": {"protocolVersion": 1, "runtime": "python3", "entry": "backend.py"}
  }
}
```

每次事务启动一个子进程，标准输入、输出每行一条 JSON 消息。直接编辑配置时，宿主在使用该后端时握手。

| 宿主请求 | 插件回复 `{"version":1,"status":"ok"}` 前的责任 |
|---|---|
| `{"version":1,"op":"hello"}` | 确认支持协议。此时还没有会话路径。 |
| `{"version":1,"op":"begin","directory":"…","write":true}` | 开启事务，将已提交记录还原到指定目录。只读调用使用 `false`。 |
| `{"version":1,"op":"commit"}` | 写事务完成持久提交；只读事务释放快照。 |
| `{"version":1,"op":"abort"}` 或输入关闭 | 回滚未提交更改。下次访问从已提交记录重新生成投影。 |

宿主以独立 Python 解释器启动受信代码，使用临时工作目录和单独的进程组或 Windows Job，清空继承环境，仅在 Windows 提供系统目录。Python 隔离模式约束模块搜索；插件仍拥有启动用户的操作系统权限，可访问该用户可读写的文件与网络。自动发现项目命令不会激活存储程序。仅安装自己信任并检查过的包。[进程与握手](../../../engine/plugins/storage_process.go)

| 故障 | 用户观察到的行为 |
|---|---|
| 清单声明了未知的存储协议，或选择时找不到解释器、握手失败 | 不兼容的声明会被拒绝；选择失败会保留原设置。 |
| SQLite 文件格式未知、数据库丢失但投影仍在 | 拒绝打开，保留现有记录。可切回 JSONL 查看独立的默认会话。 |
| 插件崩溃、回复超时或宿主写入失败 | 当前操作报错。协议往返和目录锁等待各有 30 秒期限。 |
| 已发送写提交，确认丢失 | 宿主报告持久性不确定。重新打开同一后端核对会话后再决定是否重试。 |
| 尝试卸载正在配置中使用的后端 | 配置校验拒绝操作。先选择 `yhc.jsonl`，再卸载。 |

示例每次访问校验该项目的转录文件，同目录写入串行；项目历史较大时应评估一次读取或写入的成本。协议 v1 约定本机文件投影和单文件 Python 入口。[协议失败测试](../../../engine/plugins/storage_process_test.go) · [数据库恢复测试](../../../examples/plugins/sqlite-session/backend_test.py)

## 作者怎样检查自己的后端？

在 YHC 源码根目录运行第一条命令可验证随仓库提供的 SQLite 包。第二条使用独立作者的包，目录内需有 `plugin.json` 和它声明的 Python 入口。测试会执行选中的程序，请只指定受信包。

```sh
go test ./engine/plugins -run '^TestSessionStorageConformance$' -count=1
YHC_STORAGE_TEST_PACKAGE=/absolute/path/to/my-storage \
  go test ./engine/plugins -run '^TestSessionStorageConformance$' -count=1
```

```mermaid
flowchart TD
    accTitle: 存储协议自测的三个观察点
    accDescr: 宿主从包清单选择后端并握手。在临时卷写入后删除投影，验证后端能恢复数据，再检查失败写入和只读修改都不能改变已提交的记录。
    P["配置选包并握手 v1"] --> W["提交一条消息"]
    W --> H["删除 JSONL 投影，再次读出原消息"]
    H --> A["写回调失败，执行 abort"]
    A --> R["只读事务尝试修改投影"]
    R --> C["下一次读取只见原有提交"]
```

测试使用临时卷，分别检查未提交文件消失、原消息仍能从后端还原。应用重启、工作台分页与跨入口续写另有端到端用例。[作者自测](../../../engine/plugins/storage_conformance_test.go)

## 大历史的追加、列表与分页成本

```sh
go test ./engine/plugins -run '^$' -bench '^BenchmarkSessionStorageHistory$' -benchtime=3x -count=1
```

每项操作使用独立临时卷，预置两个等长会话。追加向一个已有会话写一条消息，列表返回这两个会话，分页读取一个会话的 25 条消息。下表单位为毫秒/次，来自 Apple M5 Pro、darwin/arm64、Go 1.27.0 上的一次运行，每项测量三次取均值。造数、打开追加记录器和最终内容校验均在计时外。

| 后端 | 每会话消息数 | 追加一条 | 列会话 | 读一页 |
|---|---:|---:|---:|---:|
| 默认 JSONL | 100 | 0.037 | 21.3 | 0.100 |
| SQLite 示例 | 100 | 90.9 | 107.0 | 95.8 |
| 默认 JSONL | 10,000 | 0.038 | 27.0 | 0.121 |
| SQLite 示例 | 10,000 | 120.6 | 166.0 | 126.6 |

这组数据衡量完整宿主路径，包含进程与卷同步。v1 每个事务启动一个 Python 进程，SQLite 示例在读写前核对投影，提交写事务时检查文件变化。若需要具体优化，下一项实验应分别计时进程启动、投影检查与数据库提交；当前样本只给出端到端均值。[基准代码](../../../engine/plugins/storage_benchmark_test.go) · [事务宿主](../../../engine/plugins/storage_process.go) · [示例实现](../../../examples/plugins/sqlite-session/backend.py)

## 哪些入口已经用真实后端验证

| 入口 | 当前验证方式 | 能据此确认什么 |
|---|---|---|
| CLI | [多个进程使用同一个 CLI 与真实 SQLite 插件](../../../scripts/e2e/session_storage_plugin_test.go) | 删除临时项目内的派生投影后，仍可列出、导出、恢复和 fork；切回 JSONL，再卸载和重装插件，双方历史都能找回。 |
| ACP | [SDK 客户端、模拟模型与真实 SQLite 插件](../../../server/acp/runtime_profile_test.go) | 关闭会话并移除投影后，按 ID 重新列出并加载成功；删除后列表为空。 |
| Desktop / Web | [多个真实 serve app 进程、SQLite 与模拟模型](../../../scripts/e2e/workbench_storage_test.go)，分别走桌面宿主的 Bearer 请求和 Web 配对后的 Cookie、CSRF 请求 | 正常重启及移除投影后，均按同一 ID 逐页读回消息并续写。模型收到先前对话；再次冷启动可读回新回复，切回 JSONL 可读回原来的独立会话。 |

工作台验收使用临时用户目录和临时 Git 项目。每次关闭服务都等待进程退出，只有派生的 `<会话 ID>.jsonl` 会被删除。图中每一行的读写均经过工作台 HTTP API。覆盖范围是两种客户端的鉴权、历史与续写协议，窗口渲染和真实供应商调用另行验收。

```mermaid
sequenceDiagram
    accTitle: 工作台如何证明 SQLite 拥有已提交的会话
    accDescr: 新的服务进程逐次读回同一会话。删除投影后从 SQLite 恢复并续写，切回 JSONL 后看到最初的默认会话。
    participant W as Desktop 或配对的 Web 客户端
    participant H as 当次启动的 serve app
    participant S as 所选会话后端
    Note over W,S: CLI 已在默认 JSONL 和 SQLite 各建一段不同的对话
    W->>H: 浏览 SQLite 历史，关闭服务
    W->>H: 重启后逐条翻页，以桌面身份续写
    H->>S: 提交桌面回复
    Note over H,S: 关闭服务，删除临时 SQLite 投影
    W->>H: 重新配对，逐条读回原对话和桌面回复，续写
    H->>S: 提交 Web 回复
    Note over H,S: 再次关闭并删除投影
    W->>H: 重启后读回三轮完整对话
    W->>H: 切回 JSONL 并重启，读回原默认对话
```

从仓库根目录复核。三个使用真实插件的测试需要带 `sqlite3` 的 Python 3 和 Go 工具链。用 `-v` 可以区分实际执行和因缺少解释器而跳过。

```sh
go test -v ./scripts/e2e -run '^TestInstalledSQLiteSessionStorageAcrossProcesses$' -count=1
go test -v ./server/acp -run '^TestACPInstalledStorageSurvivesProjectionLoss$' -count=1
go test -v ./scripts/e2e -run '^TestWorkbenchSQLiteRestartAndContinuation$' -count=1
go test -v ./server/appserver -run '^TestDurable(TranscriptPagerUsesConfiguredStorage|PagerContinuesWithStorageRevisionAndNoFile)$' -count=1
```

## 对照 dsh/Cordis

采用决定为 `adapt`。对照 dsh 提交 `841f76d3c51966375ebed9b25512ebce4ac02079` 的以下所有者。

| dsh 源码 | YHC 采用方式 |
|---|---|
| `packages/storage/storage/src/registry.ts` 按名注册后端，重复名称会被拒绝 | 同一持久化角色有唯一模块名，先验证配置再保存。 |
| `packages/session/session-persistence-sqlite/src/index.ts` 向 Cordis 作用域提供会话服务，作用域结束时释放资源 | 每个新宿主绑定选中的提供者；一次事务结束即收回辅助进程。 |
| `packages/session/session-persistence/src/handle.ts` 管理写入与刷新，`errors.ts` 定义格式拒绝 | 宿主等待提交确认；协议版本和 SQLite 格式版本分别检查。 |

dsh 在 JavaScript 进程内装配服务。YHC 在 Go 宿主与受信程序之间定义协议，用户可以独立安装或移除存储实现。核对参考版本可运行以下命令。

```sh
git -C .reference/deepseek-harness show 841f76d3c519:packages/session/session-persistence-sqlite/src/index.ts
```
