# 从私有历史发布 YHC

**Status:** historical
**Created:** 2026-08-09
**Completed:** 2026-08-11

> **Ownership:** 首次公开发布时的交付顺序、仓库设置与检查结果。

[实施记录](README.md) · [YHC 公开发布与身份迁移](../specs/2026-08-09-yhc-public-release-design.md) · [当前文档 · 发布审查](../../publication/README.md)

公开内容、品牌切换、状态延续与协议兼容各自完成检查后，才进入独立建库和公开读回。下表保留发布当时的结果。

## 发布前的依赖顺序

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

## 如何复核

复查时分别核对根提交、归档隔离、仓库设置和验证结果。历史授权只对当次操作有效。

## 2026-08-11 发布记录

| 检查项 | 当时的结果 |
|---|---|
| 仓库与归档 | [公开仓库](https://github.com/abietic/yhc)使用 Apache-2.0，默认分支为 `master`。公开与私有克隆各指向独立仓库，匿名访问私有归档返回 `404`。 |
| 公开历史 | 签名根 `8e34cc4794f0e1e9ae404c5bcf453d5e71a159c0` 无父提交、无标签，与私有归档没有可达提交或引用目标的交集。 |
| 首次 CI | `31385673631` 暴露基线提交不可达时的分类错误。[PR #9](https://github.com/abietic/yhc/pull/9) 修复后，`d050df7b9a84e95284caf7a812ef3254aee2e36f` 通过 CI `31404135021` 与 CodeQL `31404135235`。 |
| 依赖 | [PR #10](https://github.com/abietic/yhc/pull/10) 将 `golang.org/x/crypto` 升至 `v0.52.0`。13 项 Dependabot 告警均标记修复，无忽略项。 |
| 主分支 | 仅允许 squash，合并后删除分支。主分支要求 PR、已解决的讨论、严格的 `Required gates` 和线性历史，禁止强推与删除，无绕过者。 |
| 安全检查 | 启用密钥扫描、推送保护、Dependabot 告警与更新、自动安全修复、私密漏洞报告和 CodeQL。该个人公开仓库当时不能启用非提供商密钥模式。 |

[原始任务清单](https://github.com/abietic/yhc/blob/569fc0fbec4a445db97b56703d32668b48541922/docs/superpowers/plans/2026-08-09-yhc-public-release-program.md)
