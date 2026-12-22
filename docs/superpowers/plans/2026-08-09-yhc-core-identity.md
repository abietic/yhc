# 统一产品、命令和模块名称

**Status:** historical
**Created:** 2026-08-09
**Completed:** 2026-08-11

> **Ownership:** 公开名称切换与旧环境变量的兼容规则。

[实施记录](README.md) · [YHC 公开发布与身份迁移](../specs/2026-08-09-yhc-public-release-design.md#产品身份约定) · [当前文档 · 架构索引](../../architecture/README.md)

将公开产品、Go 模块、可执行文件与构建产物统一到 YHC。对仍受支持的 `EINO_AGENT_*` 环境变量保留确定的兼容规则。

## 如何复核

分别测试新变量、旧变量和两者同时存在。确认兼容读取没有把旧产品名带回默认输出和新构建产物。

可对照的回归测试包括 [`TestCanonicalIdentityConstants`](../../../internal/identity/identity_test.go)、[`TestLookupEnvCanonicalWinsLegacyWithoutValueExposure`](../../../internal/identity/env_test.go)。

[原始任务清单](https://github.com/abietic/yhc/blob/569fc0fbec4a445db97b56703d32668b48541922/docs/superpowers/plans/2026-08-09-yhc-core-identity.md)
