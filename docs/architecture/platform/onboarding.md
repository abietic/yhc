# 首次启动时的引导

**Status:** current
**Wiring:** partially wired
**Last verified:** 2026-12-20

> **Ownership:** 区分发布版终端的首次运行检测和供宿主调用的引导接口。

相关资料　[模型路由、账号与凭据](model-providers.md) · [终端架构](../tui/README.md)

发布版 TUI 在首次启动时显示引导，不会自动运行设置向导或代写配置。嵌入式宿主可以单独使用引导接口。

## 启动时只检测首次运行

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

## 宿主显式调用的辅助接口

| Helper | Effect | Important failure or limit |
|---|---|---|
| `SetupConfigDirectory` | creates the user directory with requested `0700` | does not repair an existing mode |
| `SetupAPIKey` | accepts `sk-ant-` key and creates `credentials.json` with requested `0600` | does not change an existing file's mode |
| `SetupDefaultModel` | persists `Model` in user settings | caller must surface persistence failure |
| `SetupPermissionMode` | persists `default`, `permissive` or `strict` | runtime semantics remain owned by permissions |
| `CreateClaudeMdTemplate` | creates project `CLAUDE.md` | never overwrites an existing file |

No released entrypoint calls these helpers as a wizard.

## 源码入口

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
