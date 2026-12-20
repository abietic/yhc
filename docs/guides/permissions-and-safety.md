# 工具授权与进程隔离

**Status:** current

**Last verified:** 2026-12-20

> **Ownership:** 判断一次操作由谁批准、能作用于哪里，以及无人值守时会怎样结束。

[选择模式](#选择模式) · [Bash 执行范围](#核对-bash-能影响的范围) · [验证规则](#用一条明确的规则验证结果) · [授权时效](#一次授权能用多久) · [无人值守](#无人值守任务遇到拒绝)

## 先用一个例子区分三种限制

假设任务是“定位测试失败，只读源码”。从可信目录启动，事先核对项目配置的 MCP 服务和 hooks。

```sh
yhc exec --tools Read,Grep,Glob --permission-mode plan \
  '定位测试用例与被测函数，给出文件位置。不要修改文件。'
```

- `--tools` 限定模型能看到哪些内置工具。外部 MCP 工具独立管理。
- 规则和模式决定一次具体调用是否允许。`plan` 可用于只读探索，规划文件有单独的写入例外。
- `--sandbox` 限制模型发起的 Bash 进程。配置的 shell hooks 和 stdio MCP 有各自的执行环境。

```mermaid
flowchart TD
    accTitle: 一次需要询问的调用怎样结束
    accDescr: 当策略要求人工确认时，交互端等待选择，无人值守端拒绝。即使获得授权，Bash 仍须满足所选执行配置。
    Ask["策略要求人工确认"] --> UI{"有交互入口吗"}
    UI -->|"否"| Stop["拒绝执行"]
    UI -->|"有"| Choice{"本次授权"}
    Choice -->|"拒绝"| Stop
    Choice -->|"允许"| Guard["核对最终参数和执行条件"]
    Guard -->|"满足"| Run["执行并记录结果"]
    Guard -->|"不满足"| Stop
```

这是需要人工确认的分支。明确拒绝的操作不会弹窗等待用户覆盖规则。确定性允许的操作也可以直接进入下一步检查。

## 选择模式

Set the initial mode with `--permission-mode`, `permission_mode`, or `-y`;
change it during a conversation with `/permissions mode MODE` or `/plan`.

| External mode | Unmatched tool behavior |
|---|---|
| `default` | Apply deterministic safe paths, including proof-bound ordinary Bash; ask for the remainder |
| `plan` | Deny state-changing tools; allow read-only exploration and the plan-file path |
| `acceptEdits` | Auto-allow bounded Write/Edit paths; Bash still requires the ordinary interactive or fail-closed decision |
| `bypassPermissions` | Auto-allow unmatched uses; explicit deny rules and narrow critical Bash live confirmation still win |
| `dontAsk` | Deny unmatched uses and convert asks to denies |
| `auto` | Apply exact user authority and typed bounded fast paths; incomplete shell, Agent/child, network, MCP/app/dynamic, and direct-interaction actions require a person; remaining complete built-ins may reach the primary model classifier |

`-y`/`--yolo` selects `bypassPermissions`. It is suitable only for an already
isolated, trusted workspace.

普通模式和 Auto 可在满足特定 Darwin 隔离条件时放行普通 Bash 调用。Linux 的隔离证明不触发这项自动放行。Auto 还区分精确的用户授权与普通项目规则。Auto 的主分类器复用对话模型，独立 reviewer 仅用于[观察和复核](#evaluate-the-separate-reviewer-shadow)。

一小类按字面识别的关键 `rm` 或 `rmdir` 请求需要新的单次确认 `AllowOnce`，包括在 `bypassPermissions` 模式下。`dontAsk` 会拒绝。这个识别器覆盖有限，不能据此判定其他 shell 文本都安全。

## 核对 Bash 能影响的范围

On Darwin amd64/arm64, model-issued Bash defaults to the real Seatbelt
`workspace-write` profile. On Linux amd64/arm64 it uses the fixed
`/usr/bin/bwrap` adapter when the binary and its real capability probe are
available. Both profiles expose only declared filesystem roots, deny network
and unapproved Unix sockets, bind the canonical workspace identity, and keep
shell hooks plus configured stdio MCP ambient and separately reported.

The Linux profile protects only control-plane paths that already exist when
the immutable policy is built. A workspace-local denied path that crosses a
symlink fails closed, but an absent protected path is not reserved against
later creation. Therefore Linux Guest Bash remains prompt-approved only: its
proof does not activate Default/Auto's automatic Bash admission. Darwin is the
only platform currently admitted by that shortcut.

Select the profile explicitly for one invocation:

```bash
yhc --sandbox workspace-write
```

Or set user-owned configuration:

```json
{
  "sandbox": {
    "guest_profile": "workspace-write",
    "extra_read_roots": ["/absolute/existing/non-symlink/toolchain"]
  }
}
```

The CLI overrides user configuration. Project and project-local `sandbox`
fields are discarded with a bounded diagnostic, so checked-in content cannot
select ambient execution or add roots. Extra roots must be absolute, existing,
canonical directories and cannot be a broad system or home ancestor.

`danger-full-access` is an explicit ambient rollback and prints a warning. On
an unsupported platform, missing fixed platform executable
(`/usr/bin/sandbox-exec` or `/usr/bin/bwrap`), failed real probe, or changed
workspace identity, the default Guest binding is unavailable: the app
continues running, but Bash fails before spawn and never retries ambient.

The contained Guest still inherits `os.Environ()` byte-for-byte and has no hard
memory, file-descriptor, or process-count limit. Its aggregate state is
therefore `degraded`, not fully contained. Bash admission checks the exact granular
proof instead of treating this aggregate label as authority.

Runtime bypass has a separate confirmation boundary:

```text
/permissions bypass confirm
```

`/mode`, top-level `/bypass`, and `/yolo` are not runtime aliases. ACP protocol
mode selection cannot request bypass because it carries no equivalent explicit
confirmation. The TUI confirmation dialog and the exact slash command use the
same engine-owned transition.

In the TUI, Shift+Tab cycles Default → Plan → bypass confirmation → Bypass →
Default. Canceling the confirmation leaves Plan active. A running turn or a
pending Plan approval blocks the transition even after confirmation.

## 用一条明确的规则验证结果

Rules from local, project, and user settings are aggregated. The loader reads
local rules first, and local settings are the default destination for
`/permissions rules add`, but a local allow does not override a matching deny from
another file because action priority is `deny` > `ask` > `allow`. In Auto,
every source may deny or ask, but only an exact non-wildcard local/user allow
can supply unattended authority; a checked-in project allow or a broad rule
still falls through to the remaining policy.

```json
{
  "permissions": {
    "allow": [
      "Read",
      "Grep",
      "Glob",
      "Bash(go test ./...)"
    ],
    "ask": [
      "Edit"
    ],
    "deny": [
      "Bash(rm -rf *)",
      "Read(/etc/*)"
    ]
  }
}
```

Rule values use `Tool` or `Tool(pattern)`. `*` is a wildcard. For Bash the
pattern matches `command`; for file tools it matches the path. A rule such as
`mcp__github` covers every dynamically registered `mcp__github__TOOL` tool.
Across matching rules, priority is `deny` > `ask` > `allow`.

The legacy `permission_rules` array with `Tool(pattern):action` strings is also
accepted, but structured rules are easier to audit.

Manage rules without hand-editing JSON:

```text
/permissions
/permissions rules list
/permissions rules add allow "Bash(go test ./...)" --local
/permissions rules add deny "Bash(rm -rf *)" --project
/permissions rules remove allow "Bash(go test ./...)" --local
```

## 哪些请求可能直接放行

Before prompting, the engine can allow:

- explicit allow rules outside Auto, or an exact local/user allow for the
  canonical current action in Auto;
- ordinary canonical built-in Bash in Default or Auto when its exact Darwin
  Guest proof is complete;
- `TodoWrite` under its default permission path, subject to explicit rules;
- an exact session-scoped command/path/input approval, or a contained
  Read/Grep/Glob root approval;
- `Read`, `Grep`, and `Glob` inside the current and added working directories;
- approved persistent-memory paths when memory is enabled;
- the bounded `acceptEdits` and plan-file cases described above.

Explicit `deny` and `ask` rules are evaluated before these path-based defaults.
They also override TodoWrite's default allow behavior.

Proof-bound ordinary Bash is a deterministic Default/Auto path, not an
`acceptEdits` path or a command-name allowlist. Explicit deny rules remain
useful defense in depth, but they are not a shell parser or an external
execution sandbox. Agent/child, network, MCP/app/dynamic, and
direct-interaction capabilities follow the same human-required rule in Auto
unless the user supplied exact authority for that action. Default never invokes
the Auto classifier.

## 一次授权能用多久

The TUI offers one-call and session-scoped approval in its normal dialog. Plain
mode prompts with `once`, `session`, `always`, and `deny`; `always` writes an
allow rule to `.claude/settings.local.json`. Session approvals are scoped to the
current root session and are not a substitute for a reviewed durable rule.
Both session and always decisions are derived from the final post-rewrite
action.

A critical Bash request is different: every Core adapter exposes only
`AllowOnce` and denial, and the engine rejects a forged persistent response.
An ordinary request rewritten by an adapter into a critical command is denied
without execution or grant persistence; submit the changed command again to
receive its own live `AllowOnce` request.

Always persistence encodes an exact command, exact resolved path, or
canonical JSON input with rule metacharacters escaped; if that identity cannot
round-trip, persistence fails instead of widening to a wildcard. Concurrent
always decisions in one running process serialize the settings read-merge-write
cycle, so distinct exact rules are retained. Separate processes still require
operator-level coordination when editing the same settings file.

The engine can load `<project>/.yhc/approvals.json` for compatibility,
but the normal interactive “always” path persists a settings rule, not that
file.

## 无人值守任务遇到拒绝

`exec` 没有交互式确认回调。命令需要询问时，先在交互环境核对实际工具名、重写后的参数和匹配规则。单纯把 Bash 加进 `--tools` 不能批准它。需要长期放行时，只为已经审查的具体动作设置规则，并用一个应被拒绝的相邻动作验证范围。

## Evaluate the separate reviewer shadow

The separate reviewer is off by default. To observe a separately routed model
without changing permission outcomes:

```bash
go run ./cmd/yhc \
  --permission-mode auto \
  --permission-review-shadow \
  --permission-review-provider openai \
  --permission-review-model gpt-4o-mini \
  --permission-review-timeout 8s \
  --permission-review-audit
```

Supply the selected provider's normal provider-specific credential environment
or pass `--permission-review-api-key`; add
`--permission-review-base-url` only for an intentional compatible endpoint.
Provider and model are mandatory when the shadow is enabled. Generic actor
`PROV_*` values do not select or credential the reviewer route.

Startup prints one safe diagnostic naming the provider, model, data-boundary
version, and timeout. When audit is enabled it prints a second diagnostic that
does not reveal the storage path. TUI, plain, headless, and ACP then expose
bounded `checking`, `completed`, or `unavailable` status for eligible actions.

This is measurement scaffolding, not approval:

- deterministic permission policy, the legacy actor-model classifier, prompt
  fallback, and dispatch remain authoritative;
- the reviewer cannot approve, deny, suppress a prompt, create a grant/rule, or
  change denial accounting;
- only eligible complete main-agent built-ins are observed; Bash, Agent/child,
  network, MCP/app/dynamic, ProjectGraph-probe, and standalone MCP paths are
  excluded; and
- reviewer requests, nonces, action digests, raw input, absolute paths,
  rationale, credentials, transcript/session/Agent identity, and policy bytes
  are never written to the measurement journal.

### Inspect or delete retained measurements

Audit collection requires both `--permission-review-shadow` and
`--permission-review-audit`; setting only
`--permission-review-audit-dir DIR` is rejected. The default directory is
`~/.yhc/permission-review-audit/v1`. Override it for runtime collection
with `--permission-review-audit-dir DIR` or
`YHC_PERMISSION_REVIEW_AUDIT_DIR`.

The directory is mode `0700`; owned JSONL segments and lock coordination files
are mode `0600`. Each operation pins the validated directory and regular-file
handles, so a concurrent path or symlink replacement cannot redirect journal
I/O outside that directory. An OS file lock serializes the bounded O_EXCL
sentinel and its 30-second stale recovery.

The store retains one active 1 MiB
segment plus at most seven rotated segments. This is a size window, not an
age-retention promise. A partial active tail is truncated before the next
append and represented by a typed recovery record. Malformed complete records,
including any `null`, are skipped and counted.

Generate a deterministic local aggregate without starting a provider:

```bash
go run ./cmd/yhc permission-review-audit report
go run ./cmd/yhc permission-review-audit report --output-format json
```

Use `--dir DIR` on the administration command to inspect an explicit store.
Reports never print that path. They distinguish `no_data`, `retained_window`,
and `partial`; an absent human or corpus denominator is `unavailable`, not a
zero-disagreement claim. Metrics include eligible actions, reviewer attempts,
completed/unavailable/escalated outcomes, nearest-rank p50/p95 latency, and
separate legacy-classifier, direct-human, and versioned-corpus denominators.
Every retained false allow lists only its fresh opaque event ID, comparison
source, canonical tool, and action class.

The human denominator accepts only a direct structured adapter decision for
the exact unchanged settled action. Coalesced grants, context timeout/cancel,
invalid adapter output, fail-closed rewrites, and changed input are excluded.
Production runtime does not invent corpus truth; corpus status remains
`unavailable` unless an explicit typed `versioned_corpus` record is supplied
by an offline fixture or evaluator.

Deletion is explicit and removes only the eight owned segment names. Unknown
neighboring files and the directory remain:

```bash
go run ./cmd/yhc permission-review-audit delete --confirm
```

Journal write errors and panics are contained and never alter classifier,
prompt, grant, denial-accounting, or dispatch outcomes. The retained window is
evaluation evidence only; it does not enable reviewer enforcement.

## 独立的 MCP 工具服务

`serve mcp` defaults to `MCP_PERMISSION_MODE=open`. The exact lowercase value
`strict` blocks non-read-only tools; any other non-empty value rejects server
startup. Set it explicitly for read-only exposure:

```bash
MCP_PERMISSION_MODE=strict go run ./cmd/yhc serve mcp
```

Standalone MCP exposes only TaskCreate/Get/List/Update/Stop/Output, the
combined Task adapter, and TodoWrite. Each `Serve` owns fresh ephemeral
Task/Todo state; it has no Session, durable WorkBoard, Agent, Goal, Team, or
plan authority. TodoWrite and mutating Task actions remain non-read-only, so
strict mode blocks them even though QueryEngine does not prompt for TodoWrite
by default.

## 实现依据

| Concern | Source |
|---|---|
| Modes and rule matching | [`mode.go`](../../engine/permission/mode.go), [`rules.go`](../../engine/permission/rules.go) |
| Rule loading/persistence | [`loader.go`](../../engine/permission/loader.go), [`persist.go`](../../engine/permission/persist.go) |
| Runtime ordering and exact action binding | [`engine.go`](../../engine/engine.go), [`permission_action.go`](../../engine/permission_action.go), [`permission_scope.go`](../../engine/permission_scope.go) |
| Guest sandbox selection and process bindings | [`sandbox.go`](../../engine/config/sandbox.go), [`execution_policy.go`](../../engine/execution_policy.go), [`binding.go`](../../engine/containment/binding.go) |
| Darwin Seatbelt adapter | [`seatbelt.go`](../../engine/containment/seatbelt.go), [`bash_shell.go`](../../tools/bash_shell.go) |
| Permission reviewer shadow and correlation | [`permission_review.go`](../../engine/permission_review.go), [`permission_interaction.go`](../../engine/permission_interaction.go), [`reviewer.go`](../../engine/permission/reviewer.go), [`provider/reviewer.go`](../../engine/provider/reviewer.go) |
| Redacted journal and aggregate report | [`review_audit.go`](../../engine/permission/review_audit.go), [`review_audit_report.go`](../../engine/permission/review_audit_report.go), [`permission_review_audit.go`](../../cmd/yhc/cmd/permission_review_audit.go) |
| Registry capabilities and dispatch lease | [`registry.go`](../../tools/registry.go) |
| Runtime mode controls | [`execution_controls.go`](../../engine/execution_controls.go), [`cmd_permissions.go`](../../engine/commands/cmd_permissions.go) |
| Headless/MCP policies | [`headless.go`](../../cmd/yhc/cmd/headless.go), [`server.go`](../../server/mcp/server.go) |
| Architecture | [Capabilities](../architecture/capabilities/README.md) |
