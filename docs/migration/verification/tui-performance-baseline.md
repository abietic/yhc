# 终端交互的性能基线

**Status:** verification
**Acceptance:** M7.4, the P10 workflow audit, and G11.F2
**Measured:** 2026-07-26
**Machine baseline:** Darwin arm64, Apple M5 Pro

> **Ownership:** 区分用户交互的 p95 预算与诊断用基准。万条消息用例会主动使视口缓存失效，测到的是可见行重组开销。

[验证索引](README.md) · [当前文档 · 终端界面](../../architecture/tui/README.md)

[行为约定](#行为约定) · [复现步骤](#复现步骤)

## 行为约定

下列上限取自[交互热路径测试](../../../internal/tui/performance_bench_test.go)、[稳定帧测试](../../../internal/tui/g11f2_performance_test.go)和[磁盘读取测试](../../../engine/session/inspect_performance_test.go)。每项单独取 p95，超过上限才失败。

| 从操作到可见结果 | p95 上限 |
|---|---:|
| 普通按键到画面更新 | 50 ms |
| 内存中有 1 万条消息，重组可见行 | 50 ms |
| 在 20 个已有视图的 Agent 间切换并出帧 | 100 ms |
| 在 20 个 Agent 中搜索待处理项并显示选择框 | 50 ms |
| 首次打开 256 条消息的子会话，显示可用内容 | 100 ms |
| 处理一批 64 个流式事件并出帧 | 500 ms |
| 后台事件到进度可见 | 500 ms |
| 从磁盘上的 1 万条记录打开最近消息 | 500 ms |
| 已冻结 1 万条历史消息，视口失效后重绘稳定帧 | 20 ms |
| 侧栏有 100 行实时状态，绘制稳定帧 | 50 ms |

内存测试每次都让视口缓存失效。稳定帧还要验证预热后没有重新渲染已完成的历史项，进入缓存的数量受视口限制。切换已有视图、首次加载子会话和从磁盘读取分别计时。

流式重绘另有静态检查，要求 `streamBatchWindow` 至少为 `time.Second / 30`。这个间隔无法证明实际帧率。

以下数据来自 2026-07-26 的机器与测试版本。跨机器验收使用上表的上限。

## Baseline

Command:

```bash
go test ./internal/tui ./engine ./engine/session -run '^$' \
  -bench 'Benchmark(ChatRender10KMessages|AgentThreadCatalog20|StreamBatch64|ThreadSwitch20Agents|RuntimeSnapshot20Agents|InspectRecent10KMessages)' \
  -benchmem -benchtime=200ms -count=3
```

Median of three runs for the first five benchmark families:

| Benchmark | Median | Bytes/op | Allocs/op |
|---|---:|---:|---:|
| 10K-message visible render | 4.81 us | 1,600 | 2 |
| 20-Agent catalog/filter/overlay | 198.54 us | about 69,000 | 808 |
| 64-event stream batch plus frame | 203.05 us | about 55,500 | 623 |
| cached thread switch plus frame | 110.74 us | about 281,000 | 435 |
| 20-Agent narrow runtime snapshot | 8.34 us | 19,936 | 49 |
| 20-Agent full runtime snapshot | 12.38 us | 27,616 | 109 |
| 10K-message disk recent projection | 220.63 us | about 1,126,000 | 59 |

The same run's p95 smoke gate observed 3.58 us for the 10K visible render,
296.88 us for a 20-Agent thread switch, 285.58 us for a 64-event batch, and
546.42 us for ordinary key-to-frame. The disk-backed 10K recent-view gate
observed 742.42 us p95; the explicit background event-to-visible-frame path
observed 321.21 us p95. These values provide regression context; only the
contract table is asserted across machines.

The P10 workflow audit added two composite gates. Three closeout runs observed
97.29-117.67 us p95 for a 20-Agent attention search plus picker overlay and
606.08-682.92 us p95 from switching into a cold 256-message child view to the
first usable visible transcript. The real PTY measured 34.2-58.5 ms for
`/agent`, visible-label search, selection, and first child transcript, plus
11.5-23.2 ms for failed evicted transcript retrieval. PTY values include
terminal transport and 10 ms polling granularity and remain diagnostic rather
than portable assertions.

G11.F2 adds two steady-frame diagnostics:

```bash
go test ./internal/tui -run '^$' -bench '^BenchmarkG11F2' \
  -benchmem -benchtime=200ms -count=3
```

On the machine baseline, the median 10K frozen-history dirty frame was
18.95 us with 1,344 bytes and 2 allocations per operation. The median
100-live-sidebar-row frame was 1.636448 ms with about 793 KB and
4,448-4,449 allocations per operation. These values are diagnostic; the
20 ms and 50 ms p95 rows above are the portable product gates.

The frozen-history test uses 10,000 native completed `HistoryItem` values with
semantic render counters. After warming, only a viewport-bounded subset may
enter the render cache, and a dirty steady frame must not increment any
counter. That structural assertion proves that a passing latency sample is not
hiding frozen-item re-segmentation or a full-history render.

## Architecture Implications

- `ChatView.Render` remains O(visible rows) because follow offset walks backward
  only until the viewport budget is filled and completed items use frozen
  render caches.
- `TaskAgentSnapshot` is the frequent-render selector. Full event/message rings
  are copied only for detail/replay paths.
- Per-thread presentation objects are retained and switched by identity;
  switching does not rebuild every Agent transcript or scan the full catalog.
- Stream deltas are losslessly reduced in batches of at most 64 and the timer
  window is `time.Second / 30`, making the redraw ceiling exact rather than an
  approximate 33 ms value.
- Catalog and switch allocations are the next optimization opportunity, but
  their measured latency is far below product budgets. Any allocation refactor
  must preserve defensive-copy and independent draft/search/selection state.
- A steady dirty `ChatView` frame may assemble visible cached rows but may not
  invoke completed-item rendering again. Wide sidebar projection remains
  bounded by its viewport even when the runtime selector contains 100 live
  rows.

## 复现步骤

在仓库根目录用未插桩的测试程序复测。加覆盖率时，部分计时检查会跳过，请核对每条 p95 输出和结构断言。

```bash
scripts/go-cache go test ./internal/tui ./engine/session \
  -run '^(TestTUIHotPathPerformanceBudgets|TestG11F2SteadyFrame|TestInspectRecent10KPerformanceBudget)' \
  -count=1 -v
```

定位耗时或分配变化时，再运行[原始基准命令](#baseline)，一并记录机器、版本、预热状态与采样次数。
