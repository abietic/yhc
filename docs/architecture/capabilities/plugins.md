# Plugins

**Status:** current
**Wiring:** CLI hosts assemble compiled modules and explicitly installed packages from user configuration.
**Last verified:** 2026-12-14

> **Ownership:** This file owns plugin discovery, manifest capabilities, local
> plugin management, and the actual production wiring boundary. Skill behavior,
> command dispatch, hooks, and MCP runtime semantics remain in their subsystem
> owners.

> 插件在宿主 profile 中提供能力。发现、安装、加载和启动是不同阶段，loader API 存在不代表每一种贡献都已接入默认运行时。

[链接 Go 模块](#composing-a-go-host) · [配置宿主](#configuring-a-host) · [发现插件](#discovery-model) · [跨项目恢复](#which-project-supplies-prompt-commands-after-restore) · [示例](#example)

## Composing a Go host

宿主先把编译模块合成为 `RuntimeProfile`，再由 CLI 或 `QueryEngine` 使用。模块缺少
依赖或贡献冲突时 profile 构造失败，不能在半安装状态下静默跳过一部分能力。

A host can add a tool, change how project skills load, or provide a model runtime by
passing a compiled profile to `cmd.ExecuteWithProfile`. An embedded engine accepts
the same profile in `QueryEngineConfig.RuntimeProfile`. With the default profile,
the host installs the built-in tools, commands, skills, hooks and model runtime.

For example, this module contributes a host-specific tool to every new tool
registry. The module name is the contribution owner. The host supplies the
capability metadata and the implementation still goes through normal tool
selection and permission checks.

```go
profile, err := plugins.NewRuntimeProfile(plugins.RuntimeModule{
    Name: "review",
    Requires: []string{"yhc.tools"},
    Tools: func() []tools.ToolImpl {
        return []tools.ToolImpl{reviewTool()}
    },
})
if err != nil {
    return err
}
return cmd.ExecuteWithProfile(ctx, profile)
```

`NewRuntimeProfile` resolves named dependencies in `Requires` before invoking
a module. Among ready modules it follows declaration order. `Tools` is assembled
through `RuntimeProfile.NewToolRegistry`, which makes a fresh registry and
publishes every selected owner batch. A different owner cannot reuse a canonical
name or alias, cannot occupy a built-in or reserved name, and cannot publish an
`mcp__` name.

The complete candidate fails without changing the baseline. To
replace a whole built-in module, edit the slice returned by `BuiltinRuntimeModules`
and pass it to `ComposeRuntimeProfile`. A host that
reads configuration before assembly can call `ComposeSelectedRuntimeProfile` to
skip disabled modules on the first construction.

Composition
rejects duplicate names, missing dependencies, cycles, missing factories and
configuration errors.
Factories create fresh owners for each host or session that needs them. Existing
explicit engine dependencies take precedence. A child inherits the profile and
the parent's tool scope. Cross-directory resume reloads skills and shell hooks
for the restored directory. The inspection CLI constructs the registries it
needs without constructing a provider.

Modules can introduce a new service without changing the engine or adding a
field to the built-in factory table. For example, a review module can export a key named
`ReviewPolicy` with service type `func() Policy` using `NewRuntimeService`.
Its module calls `ReviewPolicy.Provide(f, newPolicy)`. A consuming module declares
the provider module in `Requires` and obtains its factory with `ReviewPolicy.Get(*f)`.
Each profile owns its bindings. A duplicate binding or a missing service returns
an error to the module. See [the typed service interface](../../../engine/plugins/runtime_service.go).

These modules are trusted Go code linked into the host binary. The separate
`plugin.json` discovery path below handles files in user and project directories.
The profile and its factory closures live for the host process. Session files
retain their existing format. See [the Go host interface](../../../engine/plugins/runtime_profile.go)
and [the cross-project resume test](../../../engine/runtime_profile_test.go).

## Running modules in a session

A compiled module can use `Configure` to change factories for the host,
`Session` to acquire resources for one conversation engine, and `ToolServer`
to participate in one standalone MCP server. A background worker that needs
the current conversation should use `Session`. This example acquires its
worker from an application-supplied `startWorker` function.

```go
module := plugins.RuntimeModule{
    Name: "review.worker",
    SessionRequires: []string{"engine.session"},
    Session: func(scope *plugins.ModuleScope) error {
        identity, err := plugins.SessionIdentityService.Get(scope)
        if err != nil {
            return err
        }
        stop, err := startWorker(identity)
        if err != nil {
            return err
        }
        return scope.OnDispose(stop)
    },
}
```

Each engine opens its own scope. A module can publish a typed service with
`NewScopeService[T]` and `Provide`. A consumer declares its provider as a
direct dependency and retrieves the service during activation. A worker keeps the
returned service reference. Calls through a retained module scope after its startup
callback returns report an error. The identity
accessor follows an in-place resume.

The tool, command, and hook keys expose
the effective registry or executor of the host, including an explicitly shared
registry. An embedded engine configured without tool dispatch supplies a nil
tool registry. The standalone MCP scope supplies only `engine.tools` and
applies its existing tool allowlist. [Service keys](../../../engine/plugins/session_services.go)

The engine resolves startup dependencies for workboard, shell, MCP, permissions,
transcript replay, input recovery, commands, subagents, background work and query
kernel selection. Restored inputs and kernel selection consume the same loaded
transcript. Inspection starts a smaller graph. Restore staging activates live
plugins on commit.

On startup error the scope runs registered disposers back
through the failed module and its predecessors. Normal shutdown quiesces input,
disposes extensions, drains hooks, checkpoints the session and releases owned
transports. [Engine composition](../../../engine/session_scope.go) and
[scope activation](../../../engine/plugins/scope.go)

### Releasing one linked session module

A trusted Go host can opt a module into early release by setting
`RuntimeModule.SessionRevocable` when it assembles the profile. Between turns
it can call [QueryEngine.RevokeSessionModule](../../../engine/session_revoke.go)
with the module name. No model tool, command, HTTP route or renderer control
exposes this operation. The default is disabled.

The engine reserves the turn boundary for the whole operation. An active turn,
uncommitted restore, unavailable owner, unknown name or live dependent prevents
release. Release consumers before providers. The [scope](../../../engine/plugins/scope.go)
detaches the owner before running its cleanup callbacks in reverse order.
Callbacks are synchronous and must not reenter scope publication, revocation
or shutdown. A panic propagates after the remaining callbacks run. Repeating a
completed release in the live scope does nothing.

This removes the current project's subscriptions and the session's owned
commands, aliases, tools and listeners. Switching projects in this engine does
not reactivate them. The host must first drain any direct registry consumers,
including borrowers of a shared registry. Removing a tool stops future lookups
but cannot invalidate a handler already copied by a caller.

Host factories,
static contributions, installation settings and other engines' own scopes are
unchanged. New engines use the original profile. See the
[session and project checks](../../../engine/session_revoke_test.go) and
[concurrent teardown checks](../../../engine/plugins/scope_revoke_test.go).

[TestRevokeLinkedExamplesIndependently](../../../engine/session_revoke_test.go)
links the actual `project-turns` and `scoped-contributions` modules in a test
host. Only the test profile opts them into release. It completes a turn before
each change, releases each module twice in both orders and checks the
surviving turn subscription, command, alias, tool and registration listeners.
The built-in Read tool remains available. Run it with the project recovery
cases from the repository root.

```sh
scripts/go-cache go test -race ./engine -run '^Test(RevokeLinkedExamplesIndependently|ProjectPluginFollowsPublishedSession|RevokeSessionModule.*|ProjectTurnSubscriptionsFollowRealSubmissions)$' -count=1
```

This covers an in-process host with a scripted model. Packaged window
permissions, live models and the absence of example modules from a production
build need separate checks.

## Configuring a host

Installed packages may provide graph step limits, tool denials, JSONL sync
policies and external tools through `coreProviders` and `mcpServers`. A package
manifest never embeds arbitrary Go execution. For package manifests, linked Go
implementations and `plugin_profile.core`, see [Core module composition · 配置示例与时序图](../runtime/core-module-composition.md).

The CLI reads `~/.claude/plugin-profile.json`. With no profile it installs the
usual modules and discovers the usual command directories. Configuration is
user-owned across projects. Use `yhc plugins list` to see the module names
compiled into this binary, the enabled packages and the current command sources.

```sh
yhc plugins install ./review
yhc plugins disable review
yhc plugins enable review
yhc plugins disable yhc.workflows
yhc plugins validate --output-format json
yhc plugins uninstall review
```

An installed manifest can declare `"requiresPackages": ["review-base"]`.
Enable its dependencies before installing the consumer. Missing, disabled, or
cyclic package dependencies reject the candidate configuration or command reload.
Disabling or uninstalling a required package leaves a working selection intact.
An already broken configuration still permits removal for recovery.
Project discovery cannot satisfy an installed dependency. Hooks contributed by
the packages are appended in dependency order, with name order breaking ties.

Install registers the absolute directory by reference and enables it. Use a
directory whose contents you trust. Hooks can run shell commands and MCP
declarations can start local processes or connect to a server. The CLI checks
the candidate before saving and leaves package source files in place on
uninstall. The registration reserves its manifest name across projects, including
while disabled. Removing it restores ordinary discovery for that name. Different
CLI builds use the settings for the modules compiled into each binary.

The equivalent configuration contains the names of the modules to change and
the packages to load. The package key is its lowercase manifest name.

```json
{
  "plugin_profile": {
    "version": 1,
    "modules": {"yhc.workflows": false},
    "packages": {"review": {"path": "/opt/yhc/review", "enabled": true}}
  }
}
```

| Selection | Effect when disabled |
|---|---|
| `yhc.tools` | Omits the built-in model tool inventory. |
| `yhc.commands` | Keeps session exit and plugin reload controls. |
| `yhc.skills` | Omits skill discovery and the model-facing Skill tool. |
| `yhc.hooks` | Omits project and installed-package shell hooks. |
| `yhc.models` | Model-backed entrypoints report that their provider module is disabled. Plugin management remains available. |
| `yhc.background` | Skips long-session background services, including after resume. |
| `yhc.prompt-suggestions` | Skips interactive prompt suggestion service creation. |
| `yhc.workflows` | Removes the bundled prompt-command pack at the next command reload. |

An enabled Go module must have all of its declared dependencies enabled.
Module choices, skills, hooks and MCP declarations are captured when the host
starts. Restart the host to apply changes to these capabilities. Prompt
commands can refresh in an existing session with `/reload-plugins`.

## Discovery Model

`plugins.Loader` opens each configured root as one `os.Root` authority and
scans it one directory level deep. The configured path may itself be a
symlink; the opened target remains bound for that candidate. A child must be a
real enumerated directory, keep the same filesystem identity when opened, and
contain a regular `plugin.json`. Child-directory links are ignored, and a
replacement between enumeration and opening rejects the candidate.

Manifest and file-backed command bytes are read through the opened child root.
Each descriptor is checked as a regular file and read without reopening an
ambient path.

A missing manifest name falls back to the directory name.
Candidate generation discovers the entire configured source set, combines it
with the versioned bundled workflow pack, aggregates invalid-source and
invalid-command diagnostics, and does not publish loader or registry state
unless every error is resolved.
Configured root order defines deterministic override precedence for duplicate
plugin names and records the override as a diagnostic.

## Which project supplies prompt commands after restore?

Suppose A and B both define `/review:greet`. Restoring B makes that command return B’s prompt. A child in C resolves C’s directories. An embedding host can instead pin `PluginDirs`; descendants inherit those roots and the host’s `DisableBundledWorkflows` setting. The default searches the user and project `.claude/plugins` directories, including packages added after startup.

```mermaid
sequenceDiagram
    accTitle: Project prompt commands during restore
    accDescr: The source registry stays live during preparation. The session publishes the target generation with the target directory before replay. Reload uses the active roots.
    participant S as Session
    participant L as Package loader
    participant R as Command registry
    S->>L: Prepare B's roots, selected packages and bundled pack
    S->>R: Publish the target catalog at the identity change
    S->>R: Read B for replay and subsequent reloads
```

| Situation | Result |
|---|---|
| An earlier restore check rejects B | A keeps its current commands. |
| B’s sources are invalid at the switch | Restore reports a warning. Built-in commands remain available. Repair B and run `/reload-plugins` to publish its commands. |
| A manual reload fails in the current project | Its last valid generation remains available. |
| A staging host is created for replay | Its temporary project contributes no dynamic commands. The target registry is ready before replay. ACP retains its own command filter. |

A linked Go host can select a different automatic discovery directory. Explicit `PluginDirs` still take precedence. The standard loader owns package selection, file validation, trust and collision checks.

```go
module := plugins.NewPromptCommandDirsModule("team.commands", func(_ string, cwd string) []string {
    return []string{filepath.Join(cwd, ".team", "plugins")}
})
profile, err := plugins.ComposeConfiguredRuntimeProfile(selection, append(plugins.BuiltinRuntimeModules(), module)...)
```

```json
{"plugin_profile":{"version":1,"modules":{"team.commands":true}}}
```

[Session binding](../../../engine/session_prompt_commands.go) · [Root, child and restore examples](../../../engine/session_prompt_commands_test.go) · [ACP replay projection](../../../server/acp/command_discovery_test.go)

## Runtime contributions

| Contribution | Active source | Lifecycle |
|---|---|---|
| Prompt command | Installed packages and discovered manifests | Engine startup or `/reload-plugins`; invalid candidates leave the live generation intact. |
| Skill | Installed packages, including conventional `skills/` content | The host captures file contents under the package root. The session registry exposes `<package>:<skill>`. |
| Shell hook | Installed packages | Supported `PreToolUse`, `PostToolUse` and `UserPromptSubmit` command hooks follow the project's hooks in the existing executor. |
| Go tool batch | Modules linked into the host | `RuntimeModule.Tools` publishes one owner batch into every new host registry. Name or alias conflicts reject construction before a partial registry is visible. |
| MCP server | Installed packages | The normal MCP manager prepares `<package>-<server>` with the session's execution binding. Its connection generation owns the published `mcp__...` tools. Inventory inspection reads configuration without connecting. |

Plugin command names are qualified as `<plugin>:<command>`. File-backed prompt
paths use one portable local-path rule: slash and backslash relatives are
normalized, while absolute, drive-qualified, UNC, parent-escaping,
NUL-containing, and invalid paths are rejected before opening. Relative links
may resolve only beneath the bound plugin directory. Absolute, broken, and
escaping links fail closed, including an absolute link whose target is inside
the root. A regular hard-link entry inside the directory is accepted; the
authority owns reachable entries, not exclusive inode provenance.

Command bodies are materialized while the plugin root is open. Published
closures perform no later filesystem read, and the generation digest covers
the exact materialized bytes. Candidate command snapshots are sorted and
validated before
`Registry.ReplacePromptCommandGeneration` swaps them. Canonical plugin names
and aliases are qualified; configured contributions carry `configured` trust,
while the unqualified embedded pack carries `bundled` trust. Compiled core
commands have precedence.

The registry's final collision check prevents
shadowing core or another dynamic name/alias. Missing manifests/content,
invalid commands or paths, authority or identity failures, malformed bundled
data, and collisions during a manual reload leave the previous complete generation and its
revision/digest/source metadata live. An invalid higher-precedence source
never downgrades to a lower-precedence duplicate.

The installed skill loader reopens each package through its configured
parent and verifies the directory identity captured during discovery.
Unregistered manifests in discovery directories contribute prompt commands.
Their other manifest entries can appear in inventory as declaration counts.

`plugins list` and `plugins validate` check command candidates, installed
package contributions and MCP name conflicts in the current project.
`plugins reload` replaces the generation in the inspection process and
reports `process_scope=inspection-host`. Use `/reload-plugins` in the running
session to replace its own generation.

## Code References

| Symbol | Evidence |
|---|---|
| manifest and loader | [`Plugin`](../../../engine/plugins/loader.go), [`Loader`](../../../engine/plugins/loader.go) |
| root/path authority | [`pluginFileAuthority`](../../../engine/plugins/file_authority.go), [`normalizePluginLocalPath`](../../../engine/plugins/file_authority.go) |
| roots and candidate generation | [`DefaultPluginDirs`](../../../engine/plugins/loader.go), [`Loader.BuildCommandGeneration`](../../../engine/plugins/loader.go) |
| skill contribution loader | [`Loader.RegisterSkills`](../../../engine/plugins/loader.go), [`collectPluginSkills`](../../../engine/plugins/file_authority.go) |
| authorized skill parsing | [`skills.ParseSkillData`](../../../engine/skills/skills.go), [`SkillRegistry.MergeSnapshot`](../../../engine/skills/skills.go) |
| hook contribution loader | [`Loader.RegisterShellHooks`](../../../engine/plugins/loader.go) |
| MCP contribution loader | [`Loader.RegisterMCPServers`](../../../engine/plugins/loader.go) |
| prompt-command materialization | [`Loader.loadPluginFromAuthority`](../../../engine/plugins/loader.go), [`buildPluginCommand`](../../../engine/plugins/loader.go) |
| engine command reload | [`QueryEngine.ReloadPromptCommands`](../../../engine/session_prompt_commands.go) |
| candidate-only validation | [`QueryEngine.ValidatePromptCommands`](../../../engine/session_prompt_commands.go), [`Registry.ValidatePromptCommandGeneration`](../../../engine/commands/registry.go) |
| inspection CLI host | [`NewInspectionAdministrationEngine`](../../../engine/inspection_administration.go), [`newPluginsCommand`](../../../cmd/yhc/cmd/diagnostics_extensions.go) |
| engine startup wiring | [`NewQueryEngine`](../../../engine/engine.go) |
| atomic command generation | [`Registry.ReplacePromptCommandGeneration`](../../../engine/commands/registry.go) |
| local manager | [`engine/plugins/manager.go`](../../../engine/plugins/manager.go), [`engine/plugins/manager.go`](../../../engine/plugins/manager.go) |

## Example

```json
{
  "name": "review",
  "commands": [
    {"name": "security", "filePath": "commands/security.md"}
  ],
  "skills": [
    {"name": "audit", "filePath": "skills/audit.md"}
  ]
}
```

After installing this directory, the host exposes `/review:security` and
the skill `review:audit` (for a skill named `audit` in its front matter).
If the command file is replaced with an escaping link, reloading reports
the failure and preserves the last accepted command body.

See [installed package composition](../../../engine/plugins/installed_profile.go)
and [CLI selection changes](../../../cmd/yhc/cmd/plugin_selection.go).
