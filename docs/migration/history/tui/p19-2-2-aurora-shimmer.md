# P19.2.2 加载提示的颜色变化

**Status:** historical
**Completed:** 2026-07-25

> **Ownership:** 在原有加载周期内使用 Revontuli 配色，让动词提示的颜色变化与等待状态同步。

[终端档案](README.md) · [当前文档 · 终端界面](../../../architecture/tui/README.md)

[交付结果](#交付结果) · [保留的边界](#保留的边界) · [核验依据](#核验依据) · [回退条件与步骤](#回退条件与步骤)

## 交付结果

The TUI replaced the borrowed amber/orange spinner-verb treatment with the
Revontuli aurora sequence while preserving the existing spinner lifecycle.
Thinking, responding, and tool-use modes now share one 2.4-second sine phase on
the existing 120ms clock. The positional three-cell glimmer remains unchanged;
its highlight interpolates from brand teal through `AuroraSky` to the
permission-violet foreground.

Both ANSI themes use the flat cyan `SpinnerShimmer` semantic without
constructing a truecolor value. Reduced motion renders the whole verb through
the static brand style. After the existing quiet threshold, early waiting uses
`AuroraSky` and full stall uses `SpinnerStalled`.

The adoption decision was `adapt`: the useful reference glimmer and waiting
outcomes remain, but their identity, period, fallback, and accessibility
behavior are project-owned.

## 保留的边界

- The fixed `✦` and eight-tick P19.2.1 foreground pulse remain the only glyph
  animation.
- No timer, Bubble Tea message, runtime event, state owner, layout rectangle,
  cache, or durable field changed.
- Spinner verbs, the three-second thinking delay, positional sweep, waiting
  text, classifier/hook override, and effort/elapsed/token suffix ordering
  remain intact.
- Inline Agent/task/tool icons continue using their caller-owned P19.2.1 peak
  styles; P19.2.2 changes only the main spinner verb and waiting/stalled
  treatment.

## 核验依据

[`spinner_aurora_test.go`](../../../../internal/tui/spinner_aurora_test.go)
pins the four truecolor palettes, both ANSI fallbacks, phase period, reduced
motion, waiting/stalled semantic colors, and deterministic verb rendering.
[`spinner_aurora.golden`](../../../../internal/tui/testdata/spinner_aurora.golden)
records Polar Night, Daybreak, and both ANSI paths. Existing P19.2.1 pulse
tests remained green.

Closeout used:

```text
go test ./internal/tui -run <P19.2.1-and-P19.2.2-focused-pattern> -count=20
go test -race ./internal/tui -run <P19.2.2-focused-pattern> -count=1
go test ./internal/tui -count=1
make fmt
make lint
make test
make build
make lint-new
make docs-check
go run ./scripts/migration_manifest.go check
git diff --check
```

## 回退条件与步骤

Reverting this slice restores the two-stop amber shimmer and subtle early
waiting color. P19.2.1 remains the safe owner for the fixed glyph, semantic
pulse, reduced-motion icon, inline running icons, and existing 120ms clock.

Current spinner ownership is documented in
[TUI visual design](../../../architecture/tui/visual-design.md#加载动画).
