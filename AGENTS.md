# YHC

默认用中文回复，除非用户明确要求英文。先从用户问题、可观察契约和当前源码出发；不要把计划、注释、参考仓库或生成状态当作已实现能力。

定位实现先查[源码地图](docs/architecture/code-map.md)，复现用户操作查[使用指南](docs/guides/README.md)，提交前按[验证流程](docs/contributing/verification.md)核对证据。

## Product and architecture

This repository is an independent Go/Eino coding agent. Read
`PROJECT_DIRECTION.md` before changing scope, compatibility, or reference
adoption.

- Go version and module path are owned by `go.mod`; use `make build` for the
  supported cross-platform build and `make debug` for Delve.
- `cmd/yhc/` is the thin CLI composition surface.
- `QueryEngine` owns conversation and session composition.
- `projectGraphQueryKernel` owns the single production traversal shared by
  supported engine entrypoints. See the
  [Query Engine architecture](docs/architecture/runtime/query-engine.md).
- `tools/` remains one flat package; do not create tool subpackages.
- Use standard `(T, error)` returns, wrapped errors, grouped imports, white-box
  Go tests, and gofumpt formatting through repository commands.

## Go build tasks

Ordinary builds, tests (including race and cross-builds), vet, reviews and Make
targets share the configured Go build cache. Do not set a per-task `GOCACHE`.
On macOS/Linux use `scripts/go-cache go test ./...` or
`scripts/go-cache make verify-focused` to discard a stale shell override.
If the sandbox blocks the shared cache, request access for the same command.

For a cold build or a task that must be isolated, run
`scripts/go-cache --isolated COMMAND [ARG ...]` once per trial. Keep outputs
outside the cache and wait for all foreground work. Leave the evaluator's
own isolation and cleanup intact.

## Iteration contract

Preserve unrelated user changes. Work from current `origin/master` on a short-
lived `codex/feat/*`, `codex/fix/*`, `codex/docs/*`, `codex/test/*`, or
`codex/chore/*` branch. Keep one independently reviewable behavior change per
PR and commit only explicit task paths.

Use the public evidence workflow instead of reconstructing target selection:

1. `make change-plan` identifies changed owners and required checks.
2. `make verify-focused` runs and records the selected focused checks.
3. Commit the reviewed change, then run `make verify-merge` on the clean
   committed tree.
4. `make change-evidence` inspects current status;
   `make change-evidence-ready` must succeed before push.

`make verify` remains the whole-repository convenience verification command; it
does not replace diff-bound committed evidence. A required failed or blocked
check means the iteration is incomplete. Report local gates, remote CI,
live-provider checks, PTY checks, and physical UI acceptance separately.

Treat `master` as protected and releasable. Push only a topic branch, merge a
reviewed PR with squash, and delete the branch. The versioned pre-push hook is
defense in depth; install it once per clone with `make setup-git-hooks`.

## Skill routing

For repository changes, use `iteration-workflow` for planning, verification
and committed evidence. Choose domain guidance by the question being answered:

- `write-docs` locates the page that owns a fact and checks it against source.
- `defect-investigation` reproduces a failure, traces the cause and verifies
  the fix in the original scenario.
- `reference-parity-audit` compares a specific behavior and recommends whether
  to adopt it.
- `runtime-depth-change` covers providers, hooks, ordering, cancellation,
  recovery and resource lifetimes.
- `tui-runtime-change` covers reducers, projection, replay, queues, PTY and
  terminal behavior.

Invoke the following four skills in Codex only when named by the user.
`human-agent-docs` edits or reviews material for a reader's task.
`migration-loop` selects one evolution phase and
`migration-slice` implements one accepted change. `skill-runtime` audits local
telemetry and delegation. When another workflow needs a rule or example, read
the linked reference directly. If asked to advance an empty execution queue,
report that no work is ready. Apply the
[logging admission rules](.agents/skills/skill-runtime/SKILL.md)
before the first write, delegation or final gate. Reuse the parent run.

Project-scoped Terra agents live in `.codex/agents/`: use `terra_explorer` for
bounded read-only evidence, `terra_worker` for an isolated frozen implementation
or focused test, and `terra_reviewer` for second-line review of a cohesive risky
diff. Keep architecture, public APIs, security boundaries, concurrency,
persistence, recovery, and adoption acceptance in the parent. Writing agents
must work in an isolated snapshot and return a patch for parent review.

## Reference decisions

Current source, production wiring, focused tests, and supported entrypoints
define current behavior. Compare references only for the same observable user
problem; no reference wins by identity. Classify adoption as `preserve`,
`adapt`, `combine`, `project-native`, `reject`, or `defer`, with
`PROJECT_DIRECTION.md` as the policy owner.

Preserve ordering, permission, cancellation, persistence, recovery, and
entrypoint invariants whenever the accepted contract depends on them. Keep the
CLI thin, put reusable behavior in runtime/tool owners, and use `.reference/...`
or `REFERENCE_DIR` rather than machine-specific paths in committed files.
