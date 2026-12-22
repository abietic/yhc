# 第一次向 YHC 提交修改

**Status:** current

**Last verified:** 2026-12-22

> **Ownership:** 帮贡献者从手头的任务找到要改的文件、能验证结果的测试和提交步骤。

先看[贡献规则](../../CONTRIBUTING.md)与[仓库约定](../../AGENTS.md)。在仓库根目录运行 `git status --short --branch`，确认当前分支和已有改动。从最新的 `origin/master` 建短期主题分支。如果已有无关的已跟踪改动，请在独立 worktree 操作，保留原工作区。工具链见[从源码启动](../guides/getting-started.md)。

## 这次改什么

| 任务 | 第一步 | 交给评审的证据 |
|---|---|---|
| 修正命令示例 | 按[文档归属](documentation-policy.md)找到读者实际操作的那一页 | 一条可复现的命令、预期输出和[文档检查结果](verification.md#检查文档改动) |
| 修复运行时行为 | 沿[源码地图](../architecture/code-map.md)找到调用入口，用[回归测试](testing-strategy.md)重现失败 | 修复前后同一场景的差异，包括失败时应当保持不变的状态 |
| 调整终端或桌面交互 | 区分[自动化测试与实机观察](testing-strategy.md#哪些结论需要真实终端)，再查[桌面打包与验收](desktop-packaging.md) | 实际覆盖的平台、终端模式或可见行为，附清理结果 |
| 复核一次离线评测 | 从[计量、评分与产物诊断](offline-testing.md)找原始依据 | 测试输入、独立评分结果和仍然缺失的证据 |

例如，脚本收到 `completed`，文件却没生成。先查[脚本如何读终态](../guides/automation.md)，再跑[写入被拒绝的例子](testing-strategy.md#写入被拒绝后文件仍不存在)。如果工具确实被拒绝，优先澄清示例中的判断条件。如果拒绝后文件仍被写入，就有了要修复的回归。

准备提交时，按[从差异到提交的验证流程](verification.md)操作。安全问题请走[私密报告渠道](../../SECURITY.md)。

## 维护项目记录

例如，修改了一项权限检查，先更新当前行为和回归测试。若还需解释当初为什么这样判断，从[设计与实施](../superpowers/README.md)找到原决定，保留当时的前提和验收结果。

- 评估外部做法时，先按[项目方向](../../PROJECT_DIRECTION.md)记录取舍。已复现的缺口和已接受的计划各有[记录位置](../migration/README.md)。
- 公开发布前核对[来源与许可](../publication/README.md)、[LICENSE](../../LICENSE) 和 [NOTICE](../../NOTICE)。追溯早期目录迁移时查[切换记录](public-canonical-cutover.md)。
- 由 Agent 维护文档时，按[文档工作流程](../../.agents/skills/write-docs/SKILL.md)核对事实和链接。

## 维护仓库技能

先从[技能分工](../../AGENTS.md#skill-routing)判断这次要改什么。例如，维护指南把一项行为分到了错误的页面，改 [`write-docs`](../../.agents/skills/write-docs/SKILL.md)。页面选对了，读者仍然不知道怎样判断命令是否成功，改 [`human-agent-docs` 的写作示例](../../.agents/skills/human-agent-docs/references/writing-patterns.md)，再按[评审方法](../../.agents/skills/human-agent-docs/references/review-rubric.md)复测。

每个项目技能的 `SKILL.md` 说明任务与做法，`agents/openai.yaml` 决定 Codex 中的显示和自动调用策略。安装 Python 3 和 PyYAML 后，在仓库根目录运行以下检查。

```sh
python3 .agents/skill-runtime/validate_skills.py
python3 -m unittest discover -s .agents/skill-runtime
python3 -m unittest discover -s .agents/skills/human-agent-docs/scripts
```

默认检查随仓库分发的技能和新建且未被 Git 忽略的技能。要额外核对被忽略的本地副本，给第一条命令加 `--include-local`。本地扩展按各自的元数据检查，无需补写项目专用的默认提示词。修改调用规则后，在新会话里分别试一次普通请求和显式点名，检查实际选中的技能。
