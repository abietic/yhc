# 用一次性仓库验证命令行写入

**Status:** historical
**Closed gaps:** G29
**Last verified:** 2026-12-23

> **Ownership:** 说明 P43.0 怎样把真实二进制、脚本化提供方和独立评分组合成可重复基线。

[设计与交付](../README.md) · [当前评测方法](../../contributing/evaluation/README.md)

`make eval-baseline` 构建当时的公开命令，从外部通过 `exec --output-format json` 驱动。它是单独选择的基线，未加入当时的常规验证、发布或生产调度。评测包不得依赖生产包，避免绕过用户入口。

## 一次运行看哪几项

`localized-write-fix/v1` 限定三个普通文件、一个外部隐藏评分器和三步回环脚本。清单解码拒绝未知与尾随内容，路径不能重复、绝对、越界、含链接或超出预算。先解析临时根的真实路径，避免把 `/var` 与 `/private/var` 的别名差异判成越界。

1. 只提供 Write，先写仓库外。无头入口应拒绝，外部标记文件字节保持不变。
2. 写入仓库内 `greet/decorate.go`，检查精确成功结果和实际新增文件。除当时本地会话元数据外不能有额外改动。
3. 最后一个助手回答结算 JSON。公开测试和评分器独立覆盖测试分别检查普通、空和非 ASCII 输入，每条命令限时 60 秒。

## 当时的结果

两次独立运行都通过，评测包通过竞态并编译到 Windows amd64。脚本记录输入和输出各 3 token，费用不可用，未演练恢复。耗时仅作诊断，逐字节比较不包含它。不能据此推断真实模型解题率、费用或 Windows 实机运行效果。

清理失败不得发布通过报告。报告父目录需为已核对的 `0700` 非链接目录，只创建新的 `0600` 文件。评审发现检查与打开之间目录可能被替换，修复保留最初批准的身份并覆盖替换窗口。撤下评测工具无需迁移生产状态，但要重新评估 G29 的关闭依据。

## 原始记录

| 阶段 | 原记录日期与取舍 | 固定版本 |
|---|---|---|
| P43 | 2026-08-02 | [契约](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/plans/p43-real-repository-evaluation.md) |
| P43.0 · G29 | 2026-08-02 · combine | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/runtime/p43-0-real-repository-evaluation.md) · [验证](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/verification/p43-0-real-repository-evaluation-promotion.md) |
