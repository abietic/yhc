# 公开源码与发布审查

**Status:** current

**Last verified:** 2026-10-29

> **Ownership:** 说明哪些文件可以进入公开树，以及如何分开验证来源、隐私、依赖和发布产物。

一份可以构建的工作树还需要经过来源和隐私检查，才能成为公开候选。按下表查找证据。历史上的[首次公开审查](root-clearance.md)只能说明当时的候选树。

| 要确认的事 | 依据 |
|---|---|
| 文件归属、第三方条款和映射 | [分类策略](../../quality/publication.yaml) · [公开树范围](#what-the-public-tree-contains) |
| 是否混入本地路径、记录或密钥 | [隐私与依赖检查](#privacy-and-dependency-gates) |
| 二进制分发需要保留哪些声明 | [原生依赖](#native-dependency-notices) · [NOTICE](../../NOTICE) |
| 哪个提交可作为首次发布的根 | [独立根提交](#clean-root-publication) |

先物化候选树，针对相同内容运行检查。准备远程仓库和更改可见性分别需要明确授权。任何一步发现树身份、签名、规则或 CI 结果不符时都应停下复核。

## What the public tree contains

[`quality/publication.yaml`](../../quality/publication.yaml) classifies every
tracked path exactly once. A publishable path must be one of:

- project-owned original expression;
- independently expressed, reference-informed material with a current entry in
  [`docs/migration/manifest.yaml`](../migration/manifest.yaml); or
- compatible third-party material carrying its retained license and notice
  evidence.

The checker rejects unresolved, rewrite-pending, excluded-but-present,
unclassified, overlapping, private-operational, or reconstructable material.
Reference mappings preserve provenance and learning value; they are evidence,
not a license grant or future design authority.

The public tree never copies `.reference`, `.git`, `.eino-agent`, `.yhc`,
`.claude`, ignored build evidence, local transcripts, credentials, or
untracked files. YHC builds against the upstream Apache-2.0 ACP Go SDK.
The Go dependency inventory records its version and license. The Web UI
distributes Marked 18.0.9 under the MIT License. Its retained license and
notice are under `internal/webui/assets/vendor/`. The root
[`NOTICE`](../../NOTICE) records both attributions.

`server/appserver/**`, `internal/webui/**`, `desktop/**`, and the desktop serve
composition file are separately classified as mutually exclusive project-owned
rules. Marked runtime and retained license/notice paths are separately
classified as MIT third-party material.

The Node dependency policy
(`quality/node-dependency-licenses.yaml`) is the reviewed source of truth.
`make node-sbom` deterministically generates CycloneDX evidence below ignored
`build/publication/` state, matching the Go SBOM boundary; generated reports
are not public source. In particular,
`desktop/package-lock.json` is audited by the structured Node lockfile
validator for exact policy decisions, npm registry `resolved` URLs, and
integrity values. The generic expression scan still examines all other lockfile
fields after masking only those validated package fields; the publication URL
host allowlist contains no npm registry entry and this policy has no directory
exception for the lockfile.

Desktop packages, staged backend binaries, and platform artifacts remain
ignored local-QA outputs. They are not source-release evidence and this tree
does not claim that any local package is signed, notarized, or distribution
ready.

## Privacy and dependency gates

The repository scanner reports only path, line, rule identifier, and a digest
of the matched bytes. Fixed synthetic fixtures and non-secret public examples
may be accepted only through an exact reviewed tuple in the publication policy.
The scan fails when such a tuple is missing, duplicated, changed, or stale;
there are no directory-level or rule-level waivers.

Release checks also require:

- zero reachable Go vulnerability findings;
- an exact cross-platform dependency component set;
- a generated CycloneDX inventory reconciled with reviewed SPDX and NOTICE
  evidence for every component;
- a pinned secret scanner that first detects its own constructed canary; and
- the repository Makefile formatting, lint, test, and build gates.

`make sbom` writes the current CycloneDX report only below ignored
`build/publication/` state. `make license-check` regenerates that report and
passes it explicitly to the fail-closed dependency-license checker. The report
is build evidence, not public source and not part of publication-tree identity.
`quality/dependency-licenses.yaml` remains the reviewed source-of-truth for
license, notice, replacement, and local modification decisions.

See [`root-clearance.md`](root-clearance.md) for the candidate review summary
and reproduction commands.

## Clean-root publication

The public repository starts with one newly created root commit containing
only the materialized, verified tree. The private source repository keeps its
complete Git, pull-request, Actions, and artifact history. The clean root does
not copy those objects merely to preserve blame or commit identifiers.

Remote preparation and public visibility are distinct approval boundaries. If
any repository identity, scan result, signature, ruleset, or exact-root CI
fact differs at either boundary, the release remains private and stops.

## Native dependency notices

Chroma's formatter registry embeds Liberation Mono in the native executable,
even when YHC selects terminal output. The reviewed scopes are MIT for Chroma
and OFL-1.1-RFN for the font. The retained
[`COPYING`](../../third_party/notices/chroma.COPYING) includes both complete
licenses and the font copyright and reserved-name statements.

[`provenance`](../../third_party/notices/chroma.PROVENANCE.json) pins the
upstream version and source digest. Its detector observation remains separate:
CycloneDX reports OFL-1.1-no-RFN, which does not replace the reviewed scopes.
The dependency checker admits that raw observation only for the exact reviewed
Chroma version, requires both scopes and notice retention, and rejects unknown
license identifiers. The actual SBOM observation must equal the reviewed set;
another known SPDX identifier or an additional observation requires new review.

Use `make cli-package` for CLI delivery. Each of the four platform ZIP packages
contains its executable and readable license/provenance files. `make build`
also refreshes the license sidecars in each platform directory. Distribute the
whole package rather than extracting a binary and discarding its notices.
Desktop packaging copies the same two Chroma files into `resources/licenses/`.

The after-pack verifier checks their exact bytes and digest against the reviewed
source; file presence alone is insufficient. The notice directory's
`.gitattributes` retains upstream COPYING line endings during Windows Git
checkout, including `core.autocrlf=true`; the digest check still rejects CRLF
conversion or any other byte change.

This checkout rule is separately classified
as project-owned control metadata and grants no permission to other notice files.
Both delivery entrypoints use Go's
read-only module resolver with `GOWORK=off` and offline lookup to bind the selected
Chroma version and reject active replacements.

They inspect the actual backend's
Go build information, reject missing or changed Chroma dependencies and
replacements, and check both GOOS and GOARCH against the supported package
architecture. Missing architectures and universal backends are rejected.
Desktop inspection bootstraps the backend's build Go version with the launcher,
then selects that exact existing version from PATH or Go's standard toolchain
module cache.

It never requests a toolchain download or disables checksum
validation, and all inspection commands share a 30-second deadline. Packaging
therefore needs the actual build toolchain and resolved module metadata in cache;
an older launcher can use an already cached newer compiler.

Publication outputs retain file-data synchronization and same-directory rooted
rename promotion, with directory identities revalidated around promotion. Unix
platforms also synchronize the parent directory and reject synchronization errors.
Windows verifies and closes the directory handle without issuing the unsupported
read-only directory flush; this does not provide Unix parent-directory crash
durability. File write, data-sync, rename and close failures remain fatal on every
platform, as do unexpected directory inspection and close failures.

`go test ./scripts/publication` checks archive contents, source digest drift,
license-scope separation, changed detector sets, module and binary version drift,
replacements, unknown identifiers and unsafe inputs. Desktop tests use real Go
binary fixtures for each supported package layout. A real Git CRLF-checkout
regression verifies both license bundling and Windows CLI packaging, including
rejection without the checkout rule and after license-byte changes. Local
build and package evidence does not establish code signing, notarization or
permission to publish a release.
