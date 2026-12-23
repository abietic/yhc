# 从执行策略到 Guest Bash 隔离

**Status:** historical
**Last verified:** 2026-12-23

> **Ownership:** 区分 P42、P51 的执行绑定、免常规确认条件、实测平台与 G28 的未覆盖范围。

[设计与交付](../README.md) · [当前实现](../../architecture/platform/runtime-services.md)

批准执行、获得隔离绑定和证明隔离在本机生效，需要分别核对。交付时只有 Guest Bash 采用下列适配器。Shell hooks 与配置的 stdio MCP 各自持有宿主绑定，HTTP hooks 和独立 MCP 不属于该进程边界。

| 阶段 | 当时验证的范围 | 不能推出的结论 |
|---|---|---|
| P42.0 | 固定执行策略和传递关系 | 已经限制读写或网络 |
| P51.1 | Darwin 的工作区写入和子进程约束 | 能自动放行 Bash |
| P51.2 | Darwin 特定绑定下的 Auto，另有高风险字面目标确认 | 任意 shell 语法都能识别或自动放行 |
| P51.3 | Linux amd64 真实 Bubblewrap 集成，arm64 交叉编译 | Linux Auto 放行或 arm64 内核实测 |

## P42.0 给启动决策固定输入

最初的快照深复制并规范化输入，校验档位、状态与适配器组合。摘要包含根与子代关系，诊断隐藏路径与秘密。子代不得借派生改变根、网络、环境、凭据标识或资源权限。这个阶段仍沿用宿主权限。

## P51.1 Darwin 的工作区边界

TUI、Plain、Headless、目标续跑和 ACP 在执行前确定绑定。Darwin amd64 与 arm64 使用固定的 `/usr/bin/sandbox-exec`，工作区可写，整体为 `degraded`。平台、程序、策略、探测或根目录不可用时，引擎仍可用，Guest Bash 必须在启动前停止。不能自动改走宿主路径。

持久 Bash 在启动和每次提交前都复核绑定与根身份。ShellManager 管理墙钟时限、保留输出和进程组清理。恢复及子 Agent 重新捕获和探测相同或更窄的根，同一路径替换了目录也应拒绝。P51.1 的 Darwin 检查与其他平台的交叉编译分开计。

## P51.2 哪次调用还需要询问

- 普通 Auto 省略确认要求本次动作具备完整 Darwin Guest 证明。显式本地或用户精确允许规则有独立来源，不能据此签发证明。
- 命中特定高风险字面目标的 `rm` 或 `rmdir` 需要实时 `AllowOnce`。持久规则、Bypass、分类器、审核器和请求合并都不能提供这次确认。DontAsk 下拒绝。不支持的语法只表示该识别器未匹配。
- 引擎将决定绑定到规范输入、工具注册代次、Guest 策略、绑定及代次、约束维度和根身份。中断恢复后继续验证。发生漂移时应在取得工具或提交命令前返回 `sandbox_binding_expired`，持久 shell 写入前还要再验根目录。

当时定向命令的环境是 Darwin arm64。真实隔离用例取不到绑定而跳过时，不能算作隔离通过。桌面打包和实机验收另计。

## P51.3 Linux 的确认与探测

Linux amd64 与 arm64 的 `/usr/bin/bwrap` 从空根开始，只读投影声明的运行时目录，可写绑定工作区和临时目录，只读覆盖已存在的受保护路径。进入用户、PID、IPC 和网络命名空间，移除 capabilities，通过 seccomp 限制套接字操作及 `io_uring_setup`。

探测须覆盖允许读写、拒绝越界、TCP 与 UDP 拒绝和后代约束。启动和命令提交都复核身份并传递 seccomp 描述符。此阶段的调用仍需人工批准。要求真实探测时运行下列集成测试，程序缺失或探测失败会导致用例失败。

```sh
YHC_REQUIRE_LINUX_BWRAP=1 go test ./engine/containment -run '^TestBubblewrapLinuxIntegration$' -count=1
```

提交 `3501ae2` 的 [Linux amd64 CI 任务](https://github.com/abietic/yhc/actions/runs/32887604283/job/97931665052) 用时 31 秒，未跳过。该任务在一次性托管环境允许用户命名空间，并按需调整 AppArmor 限制。这项结果不能直接套用到另一台机器。

## G28 为什么仍然保留

环境凭据仍可能随宿主继承，内存、文件描述符和进程数缺硬限制。还须另查 hooks、stdio MCP 及 Linux 上尚未出现的保护路径。回退或探测失败都不能静默转为无隔离执行。后续状态见[未解决的问题](../../migration/REMAINING.md#复查-g28)与[使用时的权限说明](../../guides/permissions.md)。

## 原始记录

| 阶段 | 原记录日期与取舍 | 固定版本 |
|---|---|---|
| 设计 | 2026-08-19 · project-native | [设计](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/specs/2026-08-07-darwin-sandbox-auto-permission-design.md) |
| P42 | — · project-native | [契约](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/plans/p42-host-execution-containment.md) |
| P42.0 | 2026-08-02 · project-native | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/runtime/p42-0-execution-policy-snapshot.md) |
| P51.1 | 2026-08-08 至 08-09 · project-native | [实施](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/plans/2026-08-07-p51-1-darwin-guest-seatbelt.md) · [实施原稿](https://github.com/abietic/yhc/blob/569fc0fbec4a445db97b56703d32668b48541922/docs/superpowers/plans/2026-08-07-p51-1-darwin-guest-seatbelt.md) · [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/runtime/p51-1-darwin-guest-seatbelt.md) · [验证](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/verification/p51-1-darwin-guest-seatbelt.md) |
| P51.2 | 2026-08-19 · project-native | [契约](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/plans/p51-2-auto-containment-admission.md) · [实施](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/plans/2026-08-07-p51-2-auto-containment-admission.md) · [实施原稿](https://github.com/abietic/yhc/blob/569fc0fbec4a445db97b56703d32668b48541922/docs/superpowers/plans/2026-08-07-p51-2-auto-containment-admission.md) · [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/runtime/p51-2-auto-containment-admission.md) · [验证](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/verification/p51-2-auto-containment-admission.md) |
| P51.3 | 2026-08-26 · adapt | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/runtime/p51-3-linux-guest-bubblewrap.md) · [验证](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/verification/p51-3-linux-guest-bubblewrap.md) |
