# YHC 首次公开发布和旧状态兼容

**Status:** historical
**Last verified:** 2026-12-26

> **Ownership:** 记录私有历史与新根的隔离、身份切换、首次 CI 失败及修复后的验证。

[设计与交付](../README.md) · [当前实现](../../contributing/release.md)

追查根提交之前的改动，请看[早期源码摘录和经验](early-development.md)。后续整理使用独立标签，保留了下文记录的公开根和主线祖先关系。

## 发布前的依赖顺序

这次发布只转移审查过的文件内容。新仓库从全新根提交开始。旧提交、引用、PR、Actions 和产物历史留在私有归档。准备远程与更改可见性分别授权。身份、签名、规则和 CI 需要逐项读回。

```mermaid
flowchart TD
    accTitle: 首次公开发布的依赖顺序
    accDescr: 清点公开内容后，产品身份、状态迁移、协议兼容和依赖审核汇合到最后一次发布检查。通过后才创建独立根并切换远端。
    A["清点公开内容"] --> B["统一产品身份"]
    B --> C["确定状态目录"] --> D["保留旧状态的恢复途径"]
    B --> E["兼容 ACP 与 MCP"]
    A --> F["审核依赖、来源与治理设置"]
    D --> G["最终发布检查"]
    E --> G
    F --> G
    G --> H["创建独立根提交并核对远端"]
```

| 交付边界 | 原定验收与回退依据 |
|---|---|
| 名称和配置 | 新变量、仅旧变量与二者并存分别测试。兼容读取不把旧产品名带回新输出和构建产物 |
| 状态基础 | 分开检查显式路径、目标冲突和输入校验。配置和按键的兼容不意味着可以复制凭据 |
| 状态延续 | 模拟导入中断后重试，核对会话关联、后台任务、写入位置和旧文件。能列出历史不代表可继续执行 |
| 客户端协议 | 分别测试新旧标识、相同双声明和冲突声明，核对一次操作只有一份结果。名称变更不能改变 Goal 或 MCP 的语义 |
| 来源与依赖 | 未分类文件或未审扫描命中会阻止发布。见[首次源码审查](source-review.md)，依赖清单随后改为本地生成 |
| 干净根与读回 | 仓库或根不符时保持私有并停止，不能为了保留 blame 导入旧 Git 对象 |

## 2026-08-11 发布记录

| 检查项 | 当时的结果 |
|---|---|
| 仓库与归档 | [公开仓库](https://github.com/abietic/yhc)使用 Apache-2.0，默认分支为 `master`。公开与私有克隆各指向独立仓库，匿名访问私有归档返回 `404`。 |
| 公开历史 | 签名根 `8e34cc4794f0e1e9ae404c5bcf453d5e71a159c0` 无父提交、无标签，与私有归档没有可达提交或引用目标的交集。 |
| 首次 CI | `31385673631` 暴露基线提交不可达时的分类错误。[PR #9](https://github.com/abietic/yhc/pull/9) 修复后，`d050df7b9a84e95284caf7a812ef3254aee2e36f` 通过 CI `31404135021` 与 CodeQL `31404135235`。 |
| 依赖 | [PR #10](https://github.com/abietic/yhc/pull/10) 将 `golang.org/x/crypto` 升至 `v0.52.0`。13 项 Dependabot 告警均标记修复，无忽略项。 |
| 主分支 | 仅允许 squash，合并后删除分支。主分支要求 PR、已解决的讨论、严格的 `Required gates` 和线性历史，禁止强推与删除，无绕过者。 |
| 安全检查 | 启用密钥扫描、推送保护、Dependabot 告警与更新、自动安全修复、私密漏洞报告和 CodeQL。该个人公开仓库当时不能启用非提供商密钥模式。 |

表中是发布时点的设置。现行状态目录和导入检查见[持久化路径](../../architecture/state/paths.md)。原开发目录是否已移动需按[私有归档记录](workspace.md)另行判断。

## 原始记录

| 阶段 | 原记录日期与取舍 | 固定版本 |
|---|---|---|
| 总方案 | 2026-08-11 · project-native | [设计](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/specs/2026-08-09-yhc-public-release-design.md) · [实施](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/plans/2026-08-09-yhc-public-release-program.md) · [实施原稿](https://github.com/abietic/yhc/blob/569fc0fbec4a445db97b56703d32668b48541922/docs/superpowers/plans/2026-08-09-yhc-public-release-program.md) |
| 核心标识 | 2026-08-11 | [实施](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/plans/2026-08-09-yhc-core-identity.md) · [实施原稿](https://github.com/abietic/yhc/blob/569fc0fbec4a445db97b56703d32668b48541922/docs/superpowers/plans/2026-08-09-yhc-core-identity.md) |
| 状态基础 | 2026-08-11 | [实施](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/plans/2026-08-09-yhc-state-foundation.md) · [实施原稿](https://github.com/abietic/yhc/blob/569fc0fbec4a445db97b56703d32668b48541922/docs/superpowers/plans/2026-08-09-yhc-state-foundation.md) |
| 状态延续 | 2026-08-11 | [实施](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/plans/2026-08-09-yhc-state-continuity.md) · [实施原稿](https://github.com/abietic/yhc/blob/569fc0fbec4a445db97b56703d32668b48541922/docs/superpowers/plans/2026-08-09-yhc-state-continuity.md) |
| 协议兼容 | 2026-08-11 | [实施](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/plans/2026-08-09-yhc-protocol-compatibility.md) · [实施原稿](https://github.com/abietic/yhc/blob/569fc0fbec4a445db97b56703d32668b48541922/docs/superpowers/plans/2026-08-09-yhc-protocol-compatibility.md) |
| 发布条件 | 2026-08-09 | [实施](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/plans/2026-08-09-yhc-publication-readiness.md) · [实施原稿](https://github.com/abietic/yhc/blob/569fc0fbec4a445db97b56703d32668b48541922/docs/superpowers/plans/2026-08-09-yhc-publication-readiness.md) |
| 干净根 | 2026-08-11 | [实施](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/plans/2026-08-09-yhc-clean-root-cutover.md) · [实施原稿](https://github.com/abietic/yhc/blob/569fc0fbec4a445db97b56703d32668b48541922/docs/superpowers/plans/2026-08-09-yhc-clean-root-cutover.md) |
