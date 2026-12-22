# 依赖检查按需生成 SBOM

**Status:** historical
**Accepted:** 2026-08-13
**Completed:** 2026-08-13
**Adoption:** `project-native`

> **Ownership:** 如何让依赖清单随当前代码生成，同时保留许可证检查和生成失败时的阻断条件？

[设计说明](README.md) · [当前文档 · 发布审查](../../publication/README.md)

2026-08-13 已实施并在本地验证。

**实施记录**　[按需生成 SBOM](../plans/2026-08-13-untracked-sbom.md)

[设计决定](#设计决定) · [变更后的约定](#变更后的约定) · [实现范围](#实现范围) · [验证方法](#验证方法)

## 设计决定

Keep YHC's Apache-2.0 license, third-party licenses, `NOTICE`, and reviewed
dependency-license policy. Stop committing `sbom.cdx.json` and stop treating a
static SBOM digest as part of the publication-tree identity.

Dependency-license verification may generate an SBOM under ignored build state
as an intermediate input. `make sbom` remains an on-demand local command whose
output is not source. GitHub's dependency graph remains an independent way to
export an SBOM for the current public repository.

## 为什么保留许可证

Repository visibility grants public access, not a general right to use, modify,
or redistribute YHC. The root Apache-2.0 text supplies that grant and matches the
contribution contract. Removing it would turn YHC into source-visible,
all-rights-reserved code while leaving third-party attribution obligations in
place.

The repository also distributes a modified ACP SDK and adapted Contributor
Covenant material. Their license and attribution evidence remains independent
of YHC's project-owned license and must not be removed as part of SBOM cleanup.

## 当时的问题

The repository currently commits one generated CycloneDX document and couples
it to:

- publication path classification;
- a deterministic normalization command;
- source-tree materialization and manifest digests;
- dependency-license verification; and
- current publication documentation.

That coupling is self-imposed. Neither the Apache-2.0 grant nor GitHub public
repository operation requires a committed SBOM. It adds generated-source churn
to ordinary dependency updates and makes an otherwise optional report part of
the source-tree contract.

## 变更后的约定

1. `sbom.cdx.json` is absent from the tracked tree.
2. `make sbom` generates the current dependency report only below ignored
   `build/publication/` state.
3. `make license-check` generates or consumes that ignored report and still
   reconciles the complete module set with `quality/dependency-licenses.yaml`.
4. Publication materialization no longer searches for an SBOM path or stores an
   SBOM digest/pass field in `PUBLICATION_MANIFEST.json`.
5. Publication policy still covers every tracked file exactly once and retains
   source-mapping, secret, vulnerability, license, and tree checks.
6. No runtime, CLI, provider, session, permission, protocol, or state behavior
   changes.

## 实现范围

Remove the tracked SBOM rule and manifest fields. Decouple the license command
from a repository-relative SBOM path by passing the generated build artifact
explicitly. Delete normalization that existed only to make host-specific
generator metadata byte-identical for source control.

Update focused publication tests to prove:

- a source tree without `sbom.cdx.json` materializes and verifies;
- release manifests reject obsolete or malformed fields under the selected
  schema;
- dependency-license reconciliation still fails on missing, stale, duplicate,
  or incompatible dependency evidence; and
- the generated SBOM stays outside the tracked publication payload.

Historical release plans continue to record that the bootstrap release used a
committed SBOM. Only current publication documentation changes.

## 失败与回退

SBOM generation or dependency reconciliation remains fail-closed for
`license-check`; an unavailable generator is a failed check, not a reason to
skip license evidence. Publication-tree verification must not depend on build
state left by an earlier command.

The change is reversible with one squash revert. A future distribution contract
may add artifact-attached or release-generated SBOMs without restoring a
generated document to the source tree.

## 验证方法

Use the repository iteration workflow and require:

- focused publication package tests;
- `make change-plan` and `make verify-focused`;
- a committed clean tree followed by `make verify-merge`;
- `make change-evidence-ready`;
- public pull-request required checks on the exact branch commit; and
- post-squash checks on the final `master` commit.

## 不在本次范围内的事项

- changing YHC's Apache-2.0 license;
- removing third-party license or notice material;
- weakening dependency-license review;
- changing product runtime behavior; or
- deciding whether to replace the vendored ACP SDK. That is a separate
  post-merge compatibility audit against current upstream releases.
