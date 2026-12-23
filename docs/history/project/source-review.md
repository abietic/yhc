# 首次公开根提交的审查记录

**Status:** historical
**Last verified:** 2026-12-23

> **Ownership:** 保存 2026-08-10 候选树的文件分类、扫描结论、摘要和 SBOM 变更依据。

[设计与交付](../README.md) · [当前实现](../../contributing/release.md)

下列数字只适用于初次审核的候选树。次日的仓库设置、初次 CI 失败与修复见[公开发布记录](public-release.md)。检查今天的版本要重新生成清单和扫描结果。

## 通过审查的源码范围

| 分类 | 文件 | 当时的判断 |
|---|---:|---|
| 项目原创 | 590 | 使用根目录 Apache-2.0 许可 |
| 参考后独立实现 | 1,227 | 全部有来源映射。映射供追溯，许可另验 |
| 兼容的第三方材料 | 17 | 保留对应许可与声明 |

1,834 个普通文件各纳入一次，没有遗留排除、改写、未决、子模块、链接或特殊文件。

## 脱敏后的验证结果

- 项目扫描逐条核对 720 条命中，剩余未处理数为零。Gitleaks 先检出构造的样本，候选树零命中。
- Go 漏洞扫描未发现可达受影响项，144 个依赖组件全部核对许可与 NOTICE。最初提交的跨平台 CycloneDX 清单与重新生成的结果一致。
- 格式、lint、测试、构建、文档、契约、竞态和真实二进制检查通过。

## 首次发布的证据

| Evidence | SHA-256 or version |
|---|---|
| Signed clean public root | `8e34cc4794f0e1e9ae404c5bcf453d5e71a159c0` |
| Source-mapping manifest | `fb60b8385845b158f64932116a7b46850e96d7fd4c0ffb764688988374b7cdf3` |
| Dependency-license policy | `a3e7920a65178782d3009c60088e5e4226705811faf09a34ed3aa21f3fa618ca` |
| Bootstrap CycloneDX SBOM | `a8ad37c431845ac3526bcfeeb9be139c0a9b1a774295e800c241ec6348079262` |
| Root Apache-2.0 text | `cfc7749b96f63bd31c3c42b5c471bf756814053e847c10f3eb003417bc523d30` |
| Vendored ACP SDK Apache-2.0 text | `3cf3fec4549ad049b3defd633001ce9e89923cdaee3d45d5ff4686750706e3cd` |
| Go / govulncheck | Go 1.26.5 / govulncheck 1.6.0 |
| Secret scanner / SBOM generator | Gitleaks 8.29.1 / CycloneDX Go module 1.10.0 |

## 为什么后来移出依赖清单

把生成报告放在跟踪树里，会让构建证据与待校验的源树相互影响。后续改为在忽略的构建目录生成，许可政策、许可证原文和 NOTICE 仍受版本控制。生成失败、组件漂移或许可不明仍阻止发布。旧 SBOM 摘要只供追溯。`PUBLICATION_MANIFEST.json` v2 记录源树与物化树摘要、数量和检查结果。

## 复现步骤

针对历史候选，先按原记录检查干净的已提交树，再物化到空的同级目录。没有 `.reference` 时完整核验要提供经审的外部 `REFERENCE_DIR`。不要在物化结果中手工补文件或复制被忽略的报告。现行命令见[隐私与依赖检查](../../contributing/release.md#隐私与依赖检查)。

建立远程和更改可见性分别需要授权。目标根、仓库身份、规则或首次 CI 不符时停止。

## 原始记录

| 阶段 | 原记录日期与取舍 | 固定版本 |
|---|---|---|
| 初次候选 | 2026-08-10 | [审查](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/publication/root-clearance.md) |
| SBOM 改为本地生成 | 2026-08-13 · project-native | [设计](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/specs/2026-08-13-untracked-sbom-design.md) · [实施](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/plans/2026-08-13-untracked-sbom.md) · [实施原稿](https://github.com/abietic/yhc/blob/569fc0fbec4a445db97b56703d32668b48541922/docs/superpowers/plans/2026-08-13-untracked-sbom.md) |
