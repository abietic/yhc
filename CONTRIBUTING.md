# 参与 YHC 开发

发现漏洞请按[安全策略](SECURITY.md)私密报告。普通问题和改进建议请使用[公开仓库](https://github.com/abietic/yhc)的 issue 表单。参与讨论前请阅读[行为准则](CODE_OF_CONDUCT.md)。

## 报告一个可复现的问题

写明版本或提交、操作系统、使用的入口、最短复现步骤、预期和实际结果，以及已经做过的检查。只附脱敏的输入和输出，去掉凭据、私有路径和仓库内容。截图、测试数据和提交也要检查。

例如，报告“脚本没有识别空输入”时，附上[无需密钥的复现命令](docs/guides/automation.md#先跑一条不需要密钥的失败用例)、实际退出码和最后一条 JSONL 记录的错误码。这样维护者能区分命令行参数问题和脚本解析问题。

## 提交修改

1. 从[贡献指南](docs/contributing/README.md)选任务。一个 PR 只解决一个问题，把行为变更、回归测试和受影响的指南一起提交。
2. 按[验证流程](docs/contributing/verification.md)核对本次差异，提交后确认检查结果仍与当前提交匹配。
3. 填写[PR 模板](.github/pull_request_template.md)。说明哪些入口受到影响、怎样回退。把本地检查、远端 CI、在线模型、伪终端（PTY）与实机界面的结果分开写。未测或受阻的项目请写明原因。

参考外部实现时，按[来源与署名规则](docs/publication/README.md)记录出处和许可义务。注明来源本身不授予复制权。

## Contribution requirements

By submitting a contribution, you affirm that:

1. you created the submitted expression or have the right to submit it;
2. it is compatible with this repository's Apache-2.0 licensing and any
   applicable third-party license or notice obligations;
3. you identify relevant provenance and source mappings truthfully, including
   reference-informed behavior, copied or modified third-party material, and
   required notices; and
4. you have not included secrets, private operational data, or content you are
   not authorized to publish.

There is no separate contributor license agreement. Contributions are accepted
under the terms stated in [LICENSE](LICENSE), subject to any compatible
third-party terms that apply to the material.
