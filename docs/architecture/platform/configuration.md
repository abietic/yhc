# Configuration

**Status:** current
**Last verified:** 2026-12-20

> **Ownership:** file-backed settings in `engine/config`; CLI and ACP composition roots resolve runtime inputs from those settings.

Configuration produces a layered, non-secret settings snapshot. It does not select a network endpoint, construct a model client, or prove that an entrypoint exposes a capability. Those decisions belong to [model providers](model-providers.md) and [entrypoints](entrypoints-and-transports.md).

## Which setting wins

The default configuration selects model `default`, unlimited turns (`max_turns: 0`), standard permissions, automatic compaction and the `daybreak` light theme. A saved theme still takes precedence over this default.

`LoadEffectiveConfig` reads `~/.claude/settings.json`, then `<project>/.claude/settings.json`. Project values override user values, and both override defaults. Missing files are valid. Malformed JSON is not.

| Kind | Merge rule | Consequence |
|---|---|---|
| Scalar | non-zero overrides apply unless presence is tracked separately | an explicitly present `max_turns: 0` remains unlimited |
| Model alias or MCP server map | merge by key | a project entry replaces only the matching key |
| Tool or permission list | replace when non-nil | the upper layer owns the whole list |
| `goal` fields | merge per field | `goal.enabled: false` disables Goal |

`settings.local.json` has a loader but is outside the current two-layer `LoadEffectiveConfig` path. Treating it as a third layer would change current behavior.

## What happens after loading

```mermaid
flowchart LR
    accTitle: Configuration from file to runtime
    accDescr: User and project files merge into a settings snapshot. Provider and entrypoint owners resolve the later runtime choices.
    U["user settings"] --> M["LoadEffectiveConfig"]
    P["project settings"] --> M
    M --> S["effective settings"]
    S --> R["provider resolution"]
    S --> E["entrypoint composition"]
```

Provider flags, environment variables, credential stores and aliases are resolved later. Diagnostics may name a source, but must never show a credential value. `SettingsWatcher`, owned by `QueryEngine`, reloads permission-facing settings during engine lifetime.

## Persistence and capability boundaries

`SaveUserConfig` requests `0700` for a newly created directory and `0600` for a newly created settings file. Existing paths are not chmod'ed. Supported production roots enable Goal with no numeric token budget. A low-level `QueryEngine` with nil `GoalCapability` stays disabled. One-shot headless, unnegotiated ACP, child/review, administration, ephemeral and standalone MCP contexts cannot claim Goal work. ACP exposes its narrower surface only after the client negotiates its version-1 Goal extension.

## Code references

| Boundary | Code reference | Why it matters |
|---|---|---|
| schema and defaults | [`Config` and `DefaultConfig`](../../../engine/config/config.go) | Defines persisted fields and baseline values. |
| layer merge | [`LoadEffectiveConfig` and `MergeConfigs`](../../../engine/config/config.go) | Implements the rules above. |
| safe save and watcher | [`SaveUserConfig`](../../../engine/config/config.go) and [`SettingsWatcher`](../../../engine/config/settings.go) | Owns persistence and reload behavior. |
| CLI projection | [`buildEngineConfig`](../../../cmd/yhc/cmd/root.go) | Composes runtime settings for the CLI. |

```go
cfg, err := config.LoadEffectiveConfig(cwd)
if err != nil { return err }
runtime, err := provider.NewRuntime(ctx, provider.RuntimeOptions{Resolution: resolveProviderInput(cfg)})
```

The first call only creates settings. The second applies provider-specific precedence and creates routes.
