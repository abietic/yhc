# 怎样维护一条文档结论

**Status:** current

**Last verified:** 2026-12-22

> **Ownership:** 决定一个事实写在哪一页、用什么证据支持，以及改动后还要更新哪些链接与记录。

先想清楚读者看完要做什么。把答案写在最贴近这个问题的一页，其他页面链接过去。两处说法冲突时，从当前入口、生产调用和测试重新核对。

## 给脚本补一条失败说明

读者想知道怎样识别空输入。可以直接在[脚本指南](../guides/automation.md#先跑一条不需要密钥的失败用例)给出一条无需密钥的命令，说明怎样保留退出码、读取哪一条记录。首页只需把读者带到该示例。

| 要核对的事实 | 证据 | 能写进指南的结论 |
|---|---|---|
| 哪条路径读取输入 | [`runHeadless` 调用 `resolveHeadlessPrompt`](../../cmd/yhc/cmd/headless.go) | 给 `exec -` 传空标准输入会触发用法错误 |
| 脚本应读哪个字段 | [`TestHeadlessJSONLUsageFailureHasNoRuntimeIdentity`](../../cmd/yhc/cmd/headless_jsonl_e2e_test.go) | 最终 `result` 记录中 `result.error.code` 为 `usage_error` |
| 外部进程看到什么 | 用构建好的 `yhc` 跑指南中的命令 | 退出码为 2，标准输出只有一条记录 |

可直接写成“给 `exec -` 传入空输入时，进程以 2 退出。使用 JSONL 的脚本读取 `result.error.code`，按 `usage_error` 处理。”保留空输入和输出格式两个条件，避免把其他失败也解释为参数错误。

如果只是补漏，在指南写清条件即可。若入口的实际行为变了，还要更新[入口架构](../architecture/platform/entrypoints-and-transports.md)和对应回归测试。保留旧版本的历史结果。

## 先决定写在哪里

| 读者的问题 | 主要页面 | 写到什么程度 |
|---|---|---|
| 从哪里开始 | [文档地图](../README.md)与各目录 `README.md` | 给出任务、入口和下一步 |
| 产品要解决什么问题 | [项目方向](../../PROJECT_DIRECTION.md) | 目标、取舍、参考采纳规则与非目标。变动时同步相关 Agent、Skill 和索引 |
| 如何完成任务 | [操作指南](../guides/README.md) | 前提、操作、可观察的结果、失败后怎么继续 |
| 现在如何实现 | [架构](../architecture/README.md)与[源码地图](../architecture/code-map.md) | 谁负责、调用顺序、入口差异、不变量、故障和代码位置 |
| 怎样复现或验收 | [贡献指南](README.md)、[演进验证方法](../migration/verification/README.md) | 契约、环境、测试数据、命令、预算和成败标准。命令或预算变化时同步修改 |
| 如何评估一个外部做法 | [对照研究](../migration/reference/README.md)和[参考文件映射](../migration/manifest.yaml) | 对比同一问题，标出快照、证据、结论、影响和当前替代方案。映射数量不能衡量产品完成度 |
| 当时为什么这样设计，按什么条件验收 | [设计说明](../specs/README.md)与[实施记录](../plans/README.md) | 保留取舍、前提和复核步骤。涉及分阶段演进时，链接对应的[演进契约](../migration/plans/README.md) |
| 某次工作当时交付了什么 | [交付档案](../migration/history/README.md) | 完成时间、当时的边界、结果和当前页面。历史记录用过去时 |

### 演进记录随什么变化

- **核验现状**时更新[当前快照](../migration/STATUS.md)，会变化的计数集中放在这里。参考树增删文件后，按[清单维护步骤](../migration/README.md#添加或更新记录)同步、审阅并核对映射。
- **复现缺口**后，在[问题清单](../migration/REMAINING.md)记录差异、证据、后果与采纳状态。推测和建议单独标明。
- **接受或调整任务**后，按[演进规则](../migration/GUIDELINE.md)更新[详细契约](../migration/plans/README.md)，写明范围、不变量、顺序、验收和回退。状态、依赖、检查和优先级由[队列数据](../migration/queue.yaml)维护，运行 `go run ./scripts/migration_queue render` 更新[执行计划](../migration/PLAN.md)中的生成区。
- **交付后**，同步现行指南、架构、问题清单和计划，完整结果只写进一份交付记录。仅当 Claude 参考映射变化时更新相应映射证据。

## 标记页面的用途

在 `docs/` 下创建 Markdown 页时，使用一个一级标题，在前 30 行内声明 `Status` 和 `Ownership`。日期记录实际核验时间。下面是示例，创建时替换标题、日期和职责说明。

```markdown
# 在脚本里处理空输入

**Status:** current

**Last verified:** YYYY-MM-DD

> **Ownership:** 说明脚本如何根据进程退出码和 JSONL 结果判断空输入。
```

| `Status` | 何时使用 | 容易混入的内容 |
|---|---|---|
| `current` | 对照当前源码核实过的支持行为 | 尚未接入的设计 |
| `active-plan` | 计划、验收标准和执行条件 | 已上线的能力声明 |
| `gap-inventory` | 已复现且未解决的问题 | 尚无复现的想法 |
| `reference-snapshot` | 指定日期或版本的对照，可写 `**Snapshot:**` | 后续演进顺序 |
| `verification` | 可复现的步骤、测试数据或实测预算 | 跨环境的无条件承诺 |
| `historical` | 已完成的决定和证据，可写 `**Completed:**` | 当前状态或待办事项 |

`Status` 只写上表中的一个值。关闭根问题时，从未解决清单移除该项，并在唯一的历史交付页前 30 行添加 `**Closed gaps:**`。多个编号按数字严格递增，以英文逗号和一个空格分隔。检查器会拒绝重复归档和仍列为未解决的编号。未关闭根问题的交付页省略该字段。

## 核对生产调用和代码链接

若存在 `.codegraph/`，先用 CodeGraph 定位，再读源码。沿支持的入口检查依赖构造、实际调用、可见结果和失败路径，并用定向测试验证。符号定义、注释、注册表和 `go list -deps` 只能帮助找位置。

在[源码地图](../architecture/code-map.md)区分下面五种情况。尤其要核对独立 MCP、插件贡献类型、已注册命令以及只供辅助调用的 API。

| 标记 | 已核实的范围 |
|---|---|
| `active` | 支持的生产入口确实调用该能力 |
| `entrypoint-specific` | 只有点名的入口调用 |
| `active seam / no-op` | 生产路径会调用，当前没有实际效果 |
| `partially wired` | 包已使用，但该能力仍缺调用者或已构造的依赖 |
| `outside product closure` | 发布入口无法到达 |

当前架构页末尾用短表或列表写出符号、仓库相对链接及其职责。例如，[`QueryEngine.SubmitMessage`](../../engine/engine.go) 接收文本请求并返回事件通道和终态。优先用稳定的符号名。需要行号时，指向声明或首条可执行语句，改动后重新定位。历史或对照材料可以引用指定提交，同时注明快照并链接当前实现。

## 选择图示和示例

- 跨多个参与者的有序交互用[时序图](testing-strategy.md#真实二进制能证明什么)，分支或职责转移用[流程图](verification.md#3-验证已提交的内容)。一个图只回答一个问题。为 Mermaid 写上标题和简述，含标点的节点文字加引号。
- 精确字段、入口和版本差异用表格。单个条件用一句话说明。因果关系和取舍用正文解释，避免逐节点重述整张图。
- 命令配前提、预期结果和失败处理。说明示例省略的权限、持久化、取消或入口条件。可从代码、结构化输出或测试重现的行为，要给出相应依据，不能只留截图。

## 拆页或改名

1. 先列出旧路径、旧标题和对应的新位置。一个目录面向同一类读者或同一阶段，专题文件名用小写连字符。目录索引用 `README.md`。演进控制文件保留 `GUIDELINE.md`、`STATUS.md`、`REMAINING.md` 和 `PLAN.md`。
2. 逐组移动。编号只用于真实顺序，用文件名说明主题，避免 `NOTES.md`、`FINAL.md`、`misc.md` 等模糊名称。除非已发布路径确需兼容，旧内容由 Git 历史保留。
3. 从新位置重新计算相对路径，检查指向该页的链接、页内锚点、源码行号和显示的文件名。仅改标题也可能破坏链接。搜索仓库里的旧路径，包括 `AGENTS.md`、Skills、脚本、测试和 CI，核对外部使用说明。
4. 从[文档地图](../README.md)经目录索引打开每个受影响的页面。再按[文档检查](verification.md#检查文档改动)核对孤立页、标题、链接、清单、示例和发布扫描。

### 实施计划的额外约束

[实施记录索引](../plans/README.md)按主题分表，`docs/plans/` 下的每份实施计划在所有表中合计出现一次。设计页链接到对应的实施记录。从搜索直接打开计划时，读者也应能分清评审时的状态、后续合并结果和实际测过的场景。例如，[新建会话修复](../plans/2026-08-13-desktop-session-creation-activation.md)已合入，普通切换的实机记录仍不足以证明慢加载时的行为。

整理旧清单时，先核实原文在固定提交中可读，再把逐文件步骤和过时的操作指令换成原文链接。保留设计理由、验收和回退条件、已有结果与未确认项。对照实施记录逐项检查图里的编号和依赖。历史编号与实施编号不同时，说明采用哪一套。

表头依次为“实施记录”“所属设计或契约”“评审时状态”。[检查器](../../scripts/docs_check/main.go)也识别原英文表头 `Plan`、`Owning accepted contract`、`State`。两种格式都按第三列首词核对状态。

| 索引首词 | 文件的 `Status` | 首个顶层引用块 |
|---|---|---|
| `Executed`、`Historical` | `historical` | 不得保留有效的必需技能指令 |
| `Active`、`Ready`、`Queued`、`Draft` | `active-plan` | 无强制声明要求 |
| `Accepted`、`Accepted-design` | `active-plan` | 必须声明 `**For agentic workers:** REQUIRED SUB-SKILL:` |

其他首词会被拒绝。有效声明中至少写一个 `$skill-name`，可以用行内代码包裹，每个名称都需对应 `.agents/skills/<skill>/SKILL.md`。遗漏或重复 `$`、拼错标识、旧式 `superpowers:*` 或在声明中裸写仓库技能名都会失败。普通正文、代码围栏、嵌套引用和稍后的引用块不能替代首个顶层声明。

使用 Agent 时，[写作流程](../../.agents/skills/write-docs/SKILL.md)负责事实和页面归属，[对照审核](../../.agents/skills/reference-parity-audit/SKILL.md)负责外部证据，[迭代流程](../../.agents/skills/iteration-workflow/SKILL.md)负责验证与交接。涉及权限、并发、持久化、恢复或生命周期的结论，交给独立评审者再走一次失败路径。
