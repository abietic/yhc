# 公开工作区切换与私有归档

**Status:** historical
**Last verified:** 2026-12-26

> **Ownership:** 保留目录切换时如何确认私有材料可找回，区分工具交付与真实现场操作。

[设计与交付](../README.md) · [当前实现](../../contributing/release.md)

这里记录 2026 年 8 月切换工作区时的恢复条件。要查更早的源码差异和未收录实验的结论，请从[早期开发记录](early-development.md)进入，无需访问原工作区。

2026 年 8 月的目标是把后续工作转到公开仓库，同时保留旧仓库的 Git 归属、工作树、未提交内容和任务上下文。[归档前核验](../../migration/plans/workspace-backup.md)与[切换计划](../../migration/plans/workspace-cutover.md)分别记录工具与现场条件。工具合入不能证明哪台机器已经移动过目录。

```mermaid
flowchart LR
    accTitle: 新任务与旧工作区的材料分别去哪里
    accDescr: 新任务从公开仓库开始。旧材料逐项分类，已移植的核对公开版本，候选差异另行审核，恢复材料和禁止公开的内容保留在私有侧，分类不明时停止。
    New["新任务"] --> Public["公开工作区"]
    Old["旧材料"] --> Kind{"如何处理？"}
    Kind -->|"分类不明"| Stop["停止归档"]
    Kind -->|"已移植"| Compare["核对公开版本"]
    Kind -->|"候选差异"| Review["另审需求和来源"]
    Kind -->|"恢复材料或禁止公开"| Private["留在私有侧"]
```

当时 Desktop 与 Auto Permission 有先后依赖。前者若 squash 合入，后者须从新的公开基线重新分离差异并验证。私有提交、会话、凭据、未清点的工作树和本地发布材料都留在原边界。公开等价功能需从公开基线复核和独立交付。

## 必须停止的情况

- 进程以移动范围内的路径为当前目录，或仍有文件打开。`lsof`、允许的命令或校验失败。
- 源与目标的存在状态不符合当前阶段，父路径链接变化，或路径映射重叠。
- 远端身份、HEAD、分支、引用、stash、工作区状态、Git 登记或公共 Git 目录归属不一致。
- 分类未决、缺失、重复或恢复方式不合法。清单格式或校验值不符。

遇到上述情形先保留现场。未通过核验不能据此移除残留目录、修剪登记或丢弃用户改动。

## 恢复清单与归档条件

清单记录规范路径、归属、引用、工作树、未提交路径、stash 标识、占用、保留方式和移动映射。只为明确允许的非敏感普通文件计算摘要，不采集正文、密钥、环境、命令行和会话内容。原始输入结构和完整命令见下方固定版本。

## 1. 在仓库外选择路径

清单和输入均放在所有检出、移动源和归档目标之外，使用规范绝对路径并限制文件权限。先确认公开项目可以独立工作，旧远程仍指向正确的私有恢复来源。

## 2. 准备私有清单的输入

输入为单个严格 JSON 对象。拒绝未知字段与尾随内容。每类引用、工作树、未提交路径和 stash 恰有一种默认分类。可按精确身份覆盖。每棵有效工作树恰有一个映射。以 `git worktree list --porcelain` 为准，`prunable` 登记即使仍有残留目录也只保留登记和分类，不加入移动或修复。

| 分类 | 恢复方式 | 处理范围 |
|---|---|---|
| `already_forward_ported` | `retain_archive` | 公开已有等价结果，保留私有证据 |
| `candidate_public_delta` | `reexpress_public` | 另作经审查的公开改动 |
| `private_recovery` | `preserve` | 只留作私有恢复 |
| `never_public` | `exclude_public` | 禁止公开 |
| `unresolved` | `block` | 停止切换 |

## 3. 移动前采集并核验

[清单工具](../../../scripts/cutover_recovery/main.go)的 `make cutover-recovery-capture` 在仓库外写入清单。随后用 `CUTOVER_PHASE=pre-move make cutover-recovery-verify` 核验。检查时没有锁住文件系统或进程，只能说明那个时点的状态。移动前仍须核对进程和路径。尚未打开文件的应用也可能记住旧目录。

## 4. 独立执行移动与工作树修复

采集和验证不执行重命名、远端修改或登记修复。现场操作需要单独确认。在主检出与各有效关联目录都按映射移动后，才从归档主检出修复登记。用 `post-move` 阶段复核稳定集合、原始状态字节和 Git 归属。核验成功也没有授予删除归档的权限。

## 回退条件与步骤

先停止相关进程，用 `pre-rollback` 核对归档仍对应原清单，确认旧位置可安全接收。任何一项不符都保留现场。恢复原路径后，从原主检出修复有效关联登记，再用 `rollback` 比较清单。不要从历史 PR 或本文推断当前工作区的实际状态。

## 原始记录

| 阶段 | 原记录日期与取舍 | 固定版本 |
|---|---|---|
| 归档方案 | 2026-08-15 · project-native | [设计](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/specs/2026-08-15-public-canonical-cutover-design.md) · [设计原稿](https://github.com/abietic/yhc/blob/96ec6b0e306b5c0f56291d4204ca5a22d15a97cf/docs/superpowers/specs/2026-08-15-public-canonical-cutover-design.md) |
| 私有输入和操作顺序 | 2026-08-16 | [现场步骤](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/contributing/public-canonical-cutover.md) |
