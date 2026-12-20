# 从复现问题到提交修改

**Status:** current

**Last verified:** 2026-12-20

> **Ownership:** 为代码、文档、测试和发布维护者选择入口与检查。

一次改动先回答两个问题。用户在哪个入口遇到了什么结果？用什么证据能看出问题已经解决？例如，拒绝写入的测试应当同时检查请求结果和磁盘内容。

## 开工与提交

1. 读[仓库约定](../../AGENTS.md)与[贡献规则](../../CONTRIBUTING.md)，运行 `git status --short --branch`，保留无关修改。从最新 `origin/master` 建短期主题分支。
2. 通过[源码地图](../architecture/code-map.md)找到生产调用、实际入口和测试。涉及外部做法时，按[项目方向](../../PROJECT_DIRECTION.md)记录取舍。
3. 把一个行为、它的回归测试和对应文档放在同一份可独立审核的改动里。运行 `make change-plan` 查看必要检查。
4. 按[验证流程](verification.md)运行 `make verify-focused`，核对差异与新增文件后提交，再对干净的提交运行 `make verify-merge`。在推送前确认 `make change-evidence-ready` 成功。

## 选择维护入口

| 遇到的任务 | 从哪里开始 |
|---|---|
| 新增回归、竞争、回放、PTY 或端到端测试 | [测试策略](testing-strategy.md) |
| 校准离线测试或解释评测报告 | [离线验证与诊断](offline-testing.md) |
| 修改指南、架构页，或移动历史记录 | [文档归属和校验](documentation-policy.md) · [文档工作流程](../../.agents/skills/write-docs/SKILL.md) |
| 增加一个已复现的缺口或评估演进方案 | [范围、证据和计划](../migration/README.md) |
| 打包桌面应用并核验进程生命周期 | [桌面构建与验收](desktop-packaging.md) |
| 复查公开发布的来源与许可 | [发布审查](../publication/README.md) · [LICENSE](../../LICENSE) · [NOTICE](../../NOTICE) |
| 核对早期私有目录迁移或恢复档案 | [切换记录与复核条件](public-canonical-cutover.md) |

安全问题请走[私密报告渠道](../../SECURITY.md)。公开的复现材料只保留最小示例和脱敏结果，并遵守[行为准则](../../CODE_OF_CONDUCT.md)。
