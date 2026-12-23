# 复查专项验收条件

**Status:** verification
**Last verified:** 2026-12-23

> **Ownership:** 保留跨阶段使用的门槛、基准和复测方法，标明原始观测的范围。

复查一次提交，用[迭代验证流程](../../contributing/verification.md)。复现历史任务的专用场景，从[设计与交付](../../history/README.md)查当时的输入、结果和原始记录。

## 能否改变默认行为

| 问题 | 需要比较的证据 | 当时的决定与后续 |
|---|---|---|
| 审核器能参与放行吗 | [P22 样本、误判与延迟](p22-enforcement-promotion-readiness.md) | [G14](../REMAINING.md) 仍缺证据，P44 暂缓 |
| 目标续跑能默认开放吗 | [P24.6 的启用条件](p24-6-default-promotion-readiness.md) | 当时暂缓，后续判定见 [P49](../../history/sessions/goal.md) |
| 有事件就能测量路由质量吗 | [P29.5 的观测条件](p29-5-observation-readiness.md) | [路由实现](../../history/models/routing.md)和代表性采样是两件事 |

## 终端行为是否退化

- [PTY 与 VT 画面检查](tui-parity-harness.md)复现输入与输出。先确认场景、终端尺寸和稳定判据，再读画面。
- [性能基线](tui-performance-baseline.md)区分交互 p95 预算与诊断用例。比较时对齐缓存状态和数据量。

字体、颜色、真实终端滚动或实机体验另按[终端验收](../../contributing/testing-strategy.md#哪些结论需要真实终端)核对。
