# Onboarding

**Status:** current
**Wiring:** partially wired
**Last verified:** 2026-12-20

> **Ownership:** first-run detection and onboarding helper APIs. Provider credential readiness belongs to [model providers](model-providers.md); TUI presentation belongs to [TUI architecture](../tui/README.md).

The released TUI displays first-run guidance. It does not run a setup wizard or write configuration on the user's behalf. The helper API remains useful to an embedding host, tests, or a future explicitly wired flow.

## The active path only detects

```mermaid
flowchart LR
    accTitle: Active onboarding path
    accDescr: TUI asks the detector for first-run state and shows guidance. Setup helpers are separate library calls.
    T["tui.New"] --> C["CheckOnboardingNeeded"]
    C --> S["OnboardingState"]
    S --> W["welcome guidance"]
    H["Setup helpers"] -. "no production caller" .-> F["files"]
```

`CheckOnboardingNeeded` independently reports whether the user configuration directory is absent, `settings.json` exists, and an Anthropic key is visible in the environment or onboarding credentials file. It is intentionally Anthropic-specific. A usable OpenAI, Gemini, DeepSeek, Qwen or Ark configuration can still look incomplete here, because provider-neutral readiness is a separate provider-runtime decision.

## Helpers require an explicit host decision

| Helper | Effect | Important failure or limit |
|---|---|---|
| `SetupConfigDirectory` | creates the user directory with requested `0700` | does not repair an existing mode |
| `SetupAPIKey` | accepts `sk-ant-` key and creates `credentials.json` with requested `0600` | does not change an existing file's mode |
| `SetupDefaultModel` | persists `Model` in user settings | caller must surface persistence failure |
| `SetupPermissionMode` | persists `default`, `permissive` or `strict` | runtime semantics remain owned by permissions |
| `CreateClaudeMdTemplate` | creates project `CLAUDE.md` | never overwrites an existing file |

No released entrypoint calls these helpers as a wizard.

## Code references

| Boundary | Code reference | Why it matters |
|---|---|---|
| detector | [`CheckOnboardingNeeded`](../../../engine/onboarding/onboarding.go) | Produces the state consumed by startup. |
| active caller | [`tui.New`](../../../internal/tui/app.go) | The production presentation path. |
| possible steps | [`GetOnboardingSteps`](../../../engine/onboarding/onboarding.go) | Metadata only, not proof of a wizard. |
| writes | [`SetupAPIKey` and `CreateClaudeMdTemplate`](../../../engine/onboarding/onboarding.go) | Own the explicit helper operations. |

```go
state := onboarding.CheckOnboardingNeeded()
if state.IsFirstRun {
    // Show guidance. Do not assume a setup action has run.
}
```
