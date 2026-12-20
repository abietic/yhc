# 验证一个有明确范围的提交

**Status:** current

**Last verified:** 2026-12-20

> **Ownership:** 说明如何选择检查、保存与差异对应的结果，并在失败后恢复。

在仓库根目录操作。先确认分支和未提交的内容，再用 `make change-plan` 查看本次改动的归属与必跑检查。新增文件也要出现在计划里。

```mermaid
flowchart TD
    accTitle: 变更验证顺序
    accDescr: 计划决定检查项，提交前验证差异，提交后再次校验。差异改变时重新规划。
    A["make change-plan"] --> B["make verify-focused"]
    B --> C["审阅差异并提交"]
    C --> D["在干净的主题分支运行 make verify-merge"]
    D --> E{"差异或格式有变化吗"}
    E -->|有| A
    E -->|无且通过| F["make change-evidence-ready"]
```

随时用 `make change-evidence` 查看缺失项。遇到共享缓存或权限限制，见[构建缓存](#go-build-cache)与[环境受阻后的恢复](#recover-an-environment-blocked-verification-attempt)。需要核对摘要、提交与分支的匹配规则时，见[提交证据](#persist-evidence-for-a-reviewed-change)。

## Documentation-only changes

```sh
make docs-check
git diff --check
git diff --cached --check
git status --short
```

`make docs-check` 检查标题、状态、归属、文件名、链接、锚点、可达性、队列和本地参考清单。没有参考树的环境可用 `make docs-check-ci` 检查仓库内的清单一致性。两者覆盖范围不同。检查通过后还要核对命令输出、生成文件、历史和现状的分界，以及新文件是否纳入提交。

## Code changes

根据下方风险表补充测试。`make verify` 可一次运行格式检查、静态检查、测试与构建。提交证据由 `verify-focused` 和 `verify-merge` 生成。需要修正格式时先运行 `make fmt` 并检查差异。

`make fmt` and `make fmt-check` share the source-directory boundary
`GO_FORMAT_DIRS` in the [Makefile](../../Makefile). Historical artifacts under
`build/` and local reference repositories are outside that boundary. Keep new
source roots in that list rather than replacing it with the repository root.
`fmt-check` fails if the formatter itself fails, as well as when source files
need formatting.

Add risk-proportional checks when the boundary requires them:

| Boundary | Additional evidence |
|---|---|
| Concurrency or shared runtime state | focused `go test -race` with deterministic synchronization |
| TUI rendering | representative width goldens and long-history performance |
| Terminal lifecycle | PTY normal, error, cancel, panic, resize, and restoration paths |
| Session/transcript | resume, fork, replay-without-dispatch, corruption, and process restart |
| Permissions/hooks/processes | cancellation, timeout, descendant cleanup, and exactly-once settlement |
| Multiple entrypoints | TUI, plain, headless, ACP, standalone MCP, and child Agent where applicable |

The evidence layers, standard Go method choices, and maintained focused targets
are owned by [`testing-strategy.md`](testing-strategy.md). Do not copy their
commands into a second tracker.

## Select checks for a change

Use the read-only planner before running gates:

```bash
make change-plan
make change-evidence
```

`make change-plan` selects owners and required checks for the current tracked
diff. `make change-evidence` reports their current status. Neither command runs
a gate, and `blocked` is not success; use `make verify-focused` or
`make verify-merge` to execute selected checks. The migration queue orders
accepted product slices; the quality plan selects evidence for the diff. They
are linked only by an optional `slice_id`.

`make change-evidence-ready` is the separate completion assertion. It reads
evidence for explicit `HEAD` and returns non-zero unless the clean committed
tree has exact `evidence_ready` state. It does not execute or repair a gate.

Both verification commands still render their structured evidence when a
selected gate fails or remains blocked, but return non-zero so Make, hooks,
and CI cannot mistake an incomplete state for success.

Set `ITERATION_FORMAT=json` for machine-readable output, `ITERATION_BASE` to
compare another accepted base, or `ITERATION_SLICE_ID` to attach one executable
migration slice. `diff_digest` hashes a versioned prefix, the resolved comparison
base commit, and the tracked binary patch. A rebase onto a new comparison base
therefore selects new evidence even if the patch bytes are unchanged.

HEAD is
bound separately, so committing unchanged focused work keeps its digest. The
previous patch-only directories remain untouched; upgrading requires fresh
verification rather than importing their gates. Plans exclude untracked contents
from the digest and report only the outside-scope untracked count. An unclassified
tracked path,
ambiguous equal-priority owner, invalid policy, or in-progress merge/rebase
fails closed.

The project-owned contract and implementation steps are in the
[`Iteration Quality Kernel design`](../superpowers/specs/2026-08-08-iteration-quality-kernel-design.md)
and
[`S1 policy/planner plan`](../superpowers/plans/2026-08-08-iteration-quality-s1-policy-planner.md).

## Worktree inventory

Use the report-only worktree inventory when deciding which worktrees need
preservation or manual cleanup review:

```bash
make worktree-audit
WORKTREE_AUDIT_FORMAT=json make worktree-audit
```

The audit only uses read-only Git commands; it does not fetch, prune, repair,
remove, delete, check out, reset, clean, or otherwise mutate Git state. Its
review hints are decision aids, not authorization to remove a worktree or
branch, and reported risk does not make the command fail. An unreadable
worktree or invalid Git porcelain report does fail the audit so the inventory
cannot be treated as complete.

## Check module boundaries and run deep discovery

For a direct diagnostic, run:

```bash
make check-boundaries
make verify-deep
```

`check-boundaries` is selected as a required target for every
non-documentation plan and therefore also runs during the applicable merge
verification. It compares repository-internal production and test-only import
edges globally, but fails only for new forbidden production edges or new
packages beneath a configured flat root.

`verify-deep` is opt-in and independent from focused/merge evidence. It
selects bounded fault, fuzz, real-binary E2E, and PTY targets from the current
diff, stops at the first `fail` or required `blocked` result, and writes only
the strict `build/iteration/<diff-digest>/deep-intake.json`. A retry cannot
replace that intake.

The first failing report normalizes volatile timing and
exit metadata to the locked intake fields; later invocations replay the same
ordered report and original platform without running a target. A passing deep
run and a `not_applicable` platform result never promote or weaken
`evidence_ready`.

Boundary enforcement and deep defect discovery are implemented. Overall S4
product-module acceptance remains open until an accepted `Ready` product
slice touches a broad owner and demonstrates behavior-preserving deepening in
its own test-first plan. Tooling cleanup, file-size reduction, or a deferred
gap does not satisfy that gate. This terminal governance state does not create
a migration queue row and does not imply that P44 is ready.

The executable details and privacy-safe defect workflow are owned by the
[`S4 defect and boundary plan`](../superpowers/plans/2026-08-08-iteration-quality-s4-defect-boundaries.md)
and [testing strategy](testing-strategy.md).

## Go build cache

Ordinary Go and Make commands use the configured shared cache. On macOS and
Linux, the [Go task launcher](../../scripts/go-cache) uses Python 3 to resolve
`go env GOCACHE` without a shell override. Use it at the outer task boundary.
It passes the command and arguments through, including race and target flags.

```bash
scripts/go-cache go test -race ./scripts
scripts/go-cache make verify-focused
scripts/go-cache --isolated go test -count=1 ./internal/buildinfo
```

Use a separate isolated invocation for each cold trial. It owns a new empty
build cache, stops the task on interrupt or termination, and removes that
directory on exit. Keep reports outside it. Module downloads are separate.
Use `-count=1` alone to rerun tests with warm compilation. Existing graders
manage their own caches. A hard kill or host crash can prevent cleanup.

## Persist evidence for a reviewed change

After the planner has selected the change's risk evidence, use:

```bash
make verify-focused
# Commit the reviewed candidate, leaving its tracked tree clean.
make verify-merge
make change-evidence
make change-evidence-ready
```

`make verify` remains the ordinary `fmt-check`, lint, test, and build gate; it
does not persist iteration evidence. `make verify-focused` persists the exact
focused results for the current diff digest. `make verify-merge` requires those
same-digest results, a named clean non-`master` topic branch without a merge or
rebase, runs `fmt`, replans, and stops if formatting made the focused evidence
stale. It reaches `evidence_ready` only after every applicable merge gate has
completed, passing through `merge_verified` during the final persistence.

Committing an otherwise identical candidate changes only the plan's `head`.
In that one transition, `verify-merge` may explicitly move complete successful
focused gates to the new head after confirming the clean topic branch. It
rejects any other plan difference and never carries failed, blocked, or merge
results. Ordinary `evidence` reads and pre-push `--require-ready` checks never
perform this transition; merge gates still run for the exact committed head.

Results are retained below `build/iteration/<diff-digest>/` with bounded target
logs. The first executed failure is immutable within an attempt; an ordinary
retry cannot turn it into a pass. Only an unexecuted `blocked` placeholder can
be replaced when its target first executes. When `.reference` is absent,
iteration evidence marks `docs-check` not applicable, but it still executes
`docs-check-ci`.

### Recover an environment-blocked verification attempt

Diagnose the failure first. A passing retry alone does not establish a repaired
environment or test oracle. If a recorded timeout or execution block came from
the environment, explicitly start a new attempt on the same clean topic tree:

```bash
make change-evidence-restart ITERATION_RESTART_REASON=environment_timeout
# After repairing another confirmed environmental cause, use environment_repaired.
make verify-focused
make verify-merge
make change-evidence
make change-evidence-ready
```

The restart moves the entire previous directory, including original evidence
and logs, to `build/iteration/history/<diff-digest>/<attempt-id>/` without
rewriting it. The new attempt identifies that archive and starts with no gates:
all required focused and committed-tree checks must execute again. Restart
rejects stale plans, dirty/protected branches, unsafe paths, and evidence with
no executed failure or block.

`environment_timeout` additionally requires a
recorded elapsed timeout, not a normal nonzero test exit. It is not a shortcut
for unresolved functional failures; repair their cause before verification.
The advisory `iteration-metrics` command samples only active diff directories,
not historical attempts; it is not an all-attempt failure-rate report.

Verification, deep discovery, and restart share a worktree lock. A competing
operation fails rather than overwriting an active run. If restart is interrupted
between directory moves, its journal blocks verification until the same restart
command resumes it. Neither the journal nor a stale `verification.lock` is
automatically deleted. Inspect process ownership before manually removing an
abandoned lock; do not remove a lock merely because a command is slow. This
coordination is worktree-local, not a host-wide CPU scheduler.

The full `make test` command budget defaults to 15 minutes, including compilation.
For a measured cold cache or host contention, an explicit 1–60 minute budget
may be used; other gates and test assertions remain unchanged:

```bash
make verify-merge ITERATION_TEST_TIMEOUT=45m ITERATION_BUDGET_REASON=host_contention
# The other accepted budget reason is cold_cache.
```

The executed gate records its timeout and declared reason in JSON and Markdown.
Overrides are accepted only for merge verification with an applicable full test.
A reused test result must have the same recorded timeout and reason; a different
override is rejected before execution. Omitting an override preserves existing
evidence. None of these options reruns an immutable failed gate: diagnose and
restart the attempt first.

An invalid, unbounded, or unexplained override fails
before execution. Retained
`logs/test-events.jsonl` contains streaming Go test events, so a command timeout
does not hide failures behind gotestsum's final summary. These logs are local
test artifacts, not automatically published evidence or private-session exports.

The versioned pre-push hook checks each non-deletion commit being pushed with
`iteration evidence --require-ready --head <sha>`. The check is read-only: it
does not rerun gates, and it fails unless the stored base, head, diff digest,
gate state, and clean committed tree match that exact object. This evidence
check runs after the protected-`master` rule, so `EINO_ALLOW_MASTER_PUSH=1`
bypasses only direct-push protection and still requires ready evidence.

`EINO_ALLOW_STALE_EVIDENCE=1` is a separate recovery escape hatch. It prints a
warning and bypasses only committed-evidence lookup; it cannot bypass protected
`master`, malformed ref input, or normal review responsibility. Record either
bypass explicitly in the final handoff.

`coverage.json` is advisory output, never a gate. `make test-e2e` is hermetic
real-binary evidence with a local scripted provider and independent file, Git,
and tool-result oracles. It covers permission rejection, read/edit/test,
malformed input, streamed cancellation, write-based resume, and typed-overload
fallback, plus the selected engine, ACP, race, and PTY seams. `make
eval-baseline` remains a separate product evaluation. Do not substitute either
for applicable fuzz, race, PTY, live-provider, or Computer Use evidence.

## Optional Codex lifecycle hooks

The tracked `.codex/hooks.json` adds concise SessionStart context and maintains
diff/evidence state after tool, subagent, stop, and session lifecycle events.
Codex runs project hooks only after the user trusts the exact project hook
definition; disabling the `hooks` feature or omitting the config leaves the
manual Make workflow unchanged. See the
[official Codex hook documentation](https://learn.chatgpt.com/docs/hooks).

Matching hooks may run concurrently, so the adapter serializes same-session
state transitions under `build/iteration/hooks/`. It accepts one bounded JSON
document, persists only allowlisted iteration/session fields, never parses the
transcript, and emits no routine status messages. SessionStart context is
bounded to 2,048 UTF-8 bytes; Stop may request one continuation when this
session created a tracked diff and current evidence is stale.

Hooks are optional context maintenance, not a security or completion boundary.
Turning them off does not bypass the manual workflow, the versioned pre-push
checks, or `$skill-runtime` admission and terminal judgments. Run
`bash .codex/hooks/iteration_test.sh` to exercise the adapter and the
hooks-present/hooks-absent repository paths without reading a real transcript.

## Evidence interpretation

A green narrow test proves only its stated boundary. A package in
`go list -deps` proves reachability, not that every helper is wired. A command in
the registry proves discoverability, not that all dependencies are constructed.
Use [`architecture/code-map.md`](../architecture/code-map.md) and the owning
current document to interpret the result.
