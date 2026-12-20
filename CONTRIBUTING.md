# Contributing to YHC

从[贡献指南](docs/contributing/README.md)选择测试与验证路径。安全漏洞请[私密报告](SECURITY.md)，避免在公开 issue 中披露细节。

## Before opening an issue or pull request

Use the issue forms and pull request template in the [public repository](https://github.com/abietic/yhc). For a bug, include a minimal reproduction, the expected and observed results, the YHC version and the affected entrypoint. Remove credentials, tokens, private paths and repository contents from logs, test data, screenshots and commits.

Read the [Code of Conduct](CODE_OF_CONDUCT.md) and the [security policy](SECURITY.md). Follow the [source and notice policy](docs/publication/README.md) for any reference-informed work. A source mapping documents provenance and grants no copying rights.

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

## Development and verification

Start from the current `origin/master` on a topic branch. Keep the change focused and preserve unrelated work. Include focused regression tests and update the [documentation that owns the behavior](docs/contributing/documentation-policy.md).

```sh
make change-plan
make verify-focused
```

Review the full diff including new files and commit only the intended paths. On the clean commit, run the remaining [verification steps](docs/contributing/verification.md).

```sh
make verify-merge
make change-evidence
make change-evidence-ready
```

In the pull request, state which entrypoints changed, what you tested and which environments still need verification. Separate local checks from CI, live-provider checks and physical UI acceptance.
