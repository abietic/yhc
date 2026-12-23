# 隔离评测并解释失败原因

**Status:** current

**Last verified:** 2026-12-23

> **Ownership:** 配置可选的 Harbor 评分环境，区分任务得分与独立验证结果。

模型已提交补丁，但评分容器没启动。此时即使有结果文件，也缺少判断补丁是否正确的证据。先查容器与隔离记录，再[核对评分文件](#验证独立评分)。有关用量，见[分段核账](accounting.md)。

下述评测控制器将交付物复制到独立的断网容器。普通 Harbor CLI 不会自动启用这项策略。

## 配置评测环境

Install the pinned [requirements](../../../scripts/terminal_bench/requirements.txt).
Use `IsolatedVerifierTrial.create(config)` with an environment whose import path
is `scripts.terminal_bench.harbor_trial:IsolatedDockerEnvironment`, or a subclass
that preserves its checks. Pass an absolute host-only `verifier_proof_dir` in
`config.environment.kwargs`. Keep this directory outside container log mounts.

The adapter checks it against every agent and sidecar bind before startup;
external or opaque volume drivers remain unqualified because they can hide
host bindings. Proof lookup uses Harbor's actual session IDs, including its
shortened IDs for long trial names.

On a POSIX host, set `IsolatedTrialConfig(separate_agent_capture=True, ...)`
for a fresh Linux trial when the agent honors Harbor's `environment_logs_dir`.
The evaluator binds the same host `agent/` directory at `/harbor/operator/agent`
and checks the binding in rendered Compose. A search under `/logs` then sees
the workload logs without picking up the agent's live output. Native session
files in the task workspace remain accessible. The relocated bind still
preserves partial agent output when the trial times out.

Each effective task or step verifier must declare a separate Linux environment
with an immutable, already cached `sha256:` image ID or `repository@sha256:`
reference (optionally including a tag before `@`). Its image must contain
the official tests and their dependencies. Shared verifiers, image builds,
Windows graders, sidecars and additional verifier mounts remain unqualified.
Tasks that require these need their own verified isolation contract before use.
Source-trial recovery is also blocked; this factory admits fresh trials only.

[`isolated_task`](../../../scripts/terminal_bench/harbor_trial.py) copies the loaded
runtime configuration and makes each verifier's baseline and phase policies
`no-network`. It preserves the task files, instructions, artifacts and agent
network policy. [`IsolatedDockerEnvironment`](../../../scripts/terminal_bench/harbor_trial.py)
then performs these checks in order:

1. Inspect the exact cached reference and resolve its Linux content ID; do not
   pull or build a grading image at dispatch.
2. Remove only Harbor's exact verifier-log bind request, append a native Docker
   `network_mode: none` override and render the complete Compose configuration.
   Admit only the standalone grader with no mounts; task-authored mounts are
   rejected rather than silently removed.
3. Start the container and compare its actual image with the resolved content
   ID, independently checking networking, privileges and mounts. A repository
   manifest digest can differ from that content ID; record both reference and ID.
4. Write an exclusive version-2 host-owned proof, including
   `log_storage=container_private`, before `start()` returns. Harbor can upload
   model-produced artifacts only after this point.

The grader writes `/logs/verifier` on its private Linux filesystem. Reporting
`capabilities.mounted=false` makes the pinned Harbor verifier download completed
logs before it parses reward, including its existing filtered-download path.
This preserves a grader's own UID-based permissions: a host-shared directory
may report ownership as the accessing user on Docker Desktop, defeating a
root-only directory's intended protection from an unprivileged artifact child.
The adapter does not modify the official grader or add container privileges.

Network changes from this static environment are rejected. The container cannot
access the host proof directory or the host's result directory. Version-1 proofs
attest the previous log-bind topology and do not qualify the private-log
contract. Keep historical records unchanged and requalify a new entrypoint;
missing, stale or conflicting proof blocks evaluation acceptance. Keeping a
container or archive does not authorize resuming the agent.

## 先判断验证是否完整，再看得分

Call [`classify_trial`](../../../scripts/terminal_bench/trial_policy.py) using
host-owned accounting, native completion, checkpoint, deadline, isolation and
Harbor result receipts. `budget_denied` must reflect an actual controller or
native usage-ledger denial, never model text or an inferred shortage.

| Evidence | Ledger status |
|---|---|
| Closed known usage, native completion, verified capture and isolation, finite reward (including zero) | `completed` |
| Explicit budget denial with closed usage, capture and verified grading, without an independent controller/grader failure | `budget_paused` |
| Grading exception, timeout, missing reward, invalid capture or missing isolation proof | `failed` |
| Unknown, outstanding, missing or invalid accounting | `unknown_usage` |

Unknown accounting takes precedence and retains reservations. The result also
records a detailed reason so a grading failure cannot be presented as budget
exhaustion. Harbor can retain an earlier native exception while hiding a later
grader exception, so a missing grade still fails even when budget denial is
known. Every outcome keeps `can_resume_agent=false`; joint recovery proof
and new dispatch admission remain separate requirements. This helper neither
allocates money nor releases reservations.

## 验证独立评分

评分器已经停止写入后，在 POSIX 宿主上按原来声明的格式运行 [`verify_score`](../../../scripts/terminal_bench/score_receipt.py)。下面三个变量都是**路径**。第一项指向已封存的评分目录，另外两项分别指向上报分数和原始评分约定的 JSON 文件。

```sh
python3 -m scripts.terminal_bench.score_receipt \
  --score-dir "$VERIFIER_DIRECTORY" \
  --reported-rewards "$REPORTED_REWARDS_JSON" \
  --contract "$SCORE_CONTRACT_JSON"
```

| 原始格式 | 要核对的文件 | 结果边界 |
|---|---|---|
| `ctrf_and_reward_txt` | `ctrf.json`、`reward.txt` 与指定的测试清单。`ctrf_expected` 为 `true` | 缺 CTRF 就报错。`fail_fast` 允许低分时止于首个失败，未执行的后缀单列在 `tests_not_run` |
| `reward_txt_and_logs` | `reward.txt` 与日志。`ctrf_expected` 为 `false` | 未指定 `expected_log_names` 时需有 `test-stdout.txt`。无法推算用例数量 |
| `reward_json_and_logs` | `reward.json` 和同样的日志。`ctrf_expected` 为 `false` | JSON 仅有数值 `reward`，取 0 或 1。键重复、非有限数或值不符都报错，不退回文本评分 |

**例子。** 约定为 `{"format":"reward_json_and_logs","ctrf_expected":false}`，日志齐全，`reward.json` 与上报文件都只有 `{"reward":0}`。此时读取成功，`reward` 为 0，`test_counts` 和 `failed_checks` 都是 `null`。即使目录里另有一份脚手架生成的 CTRF，也不能说所有检查失败或都通过。保持目录不变，只把上报分数改为 1，命令以状态 2 退出并报告 `reward_json_mismatch`。

CTRF 一般用 `expected_test_names` 指定检查。参数化 pytest 重名时，在全量模式用 `pytest_test_summary` 代替。`log` 必须列在 `expected_log_names` 中，`cases` 将完整节点 ID 对应到显示名。日志末尾要有唯一完整的 `pytest -rA` 摘要，每个声明项恰好出现一次，状态与 CTRF 一致。其他日志保留原始字节。

读取器重新核对目录别名和目标，拒绝链接文件、非常规文件、读取期间变化的证据和大于 4 MiB 的单个文件。回执提供文件哈希和解析结果。评分者身份、隔离、[交付物传输](diagnostics.md#检查上传文件与容器副本)和[用量结算](accounting.md)要另验。这个命令不执行文件内容，也不授予续跑权限。

## Node 评分长时间没有输出

先到宿主机的 `verifier_proof_dir` 查找与该次隔离凭据同名的 `*.stall.json`。它只用于排查卡顿，得分和超时仍以 Harbor 的官方结果为准。

[隔离环境](../../../scripts/terminal_bench/harbor_trial.py)只在断网的 `tests` 容器执行官方 `/tests/test.sh` 时启用采集。镜像须声明 Node 20、22 或 24 的完整版本，并提供 `/usr/local/bin/node`。已有 `NODE_OPTIONS` 时跳过采集。[观察器](../../../scripts/terminal_bench/verifier_stall.py)每 10 秒检查进程和评分日志，连续至少 45 秒没变化时尝试采集一次。日志被缓冲、子进程仍在切换时不会触发。

- 先看 `tasks` 中各系统线程在发信号前的状态和等待点，再看 `threads` 中主线程和 Worker 的原生栈、活跃句柄 `handles` 和仍被引用的句柄 `referenced`。计数按类型汇总。
- [采集脚本](../../../scripts/terminal_bench/verifier_snapshot.cjs)从评分脚本的子进程中选择一个进程，优先选择名称含 `vitest` 的进程。`candidate_count` 是候选数量，`pid` 是本次采样对象。信号回调可能出现在主线程栈顶，不能据此定位 JavaScript 源码行。单次快照也无法证明死锁。
- `unavailable` 表示未拿到原生栈，有时仍能看到系统线程等待点。没有文件时，先查运行时条件、进程是否持续变化以及 Docker 是否可用。

## 离线复现

Run the pure classification checks with the system Python. Run the actual
Harbor factory checks in the virtualenv containing the pinned requirements:

```bash
python3 -m unittest scripts.terminal_bench.test_trial_policy scripts.terminal_bench.test_verifier_stall scripts.terminal_bench.test_score_receipt
python -m unittest scripts.terminal_bench.test_harbor_trial
```

The Docker check is explicitly opt-in and requires a locally cached Linux image
with `/bin/sh`, `sleep`, and the normal Unix tools. It creates a trusted synthetic
test image from a never-started container; it never pulls, installs dependencies
or calls a model. Supply its immutable base image ID:

```bash
YHC_BENCH_DOCKER_TEST=1 YHC_BENCH_CACHED_IMAGE="$CACHED_FIXTURE_IMAGE_ID" \
  python -m unittest scripts.terminal_bench.test_harbor_trial_docker
```

To also exercise repository-digest resolution, supply an already cached
`YHC_BENCH_CACHED_REFERENCE=repository@sha256:...`. This additional case starts
and inspects the disconnected environment, comparing the reference with the
resolved content ID; it does not run that image's grader or install its tests.

The check runs Harbor's actual trial, artifact upload and grading path for
reward one, reward zero and a failed grader. At upload it verifies that the
host proof already exists, Docker reports `none`, and the artifact is absent
until that upload. It cleans only its own UUID-labelled resources. These are
offline execution proofs, not provider-quality, account-coverage, spending
authorization or cold-recovery evidence.

For the additional permission regression, opt in with
`YHC_BENCH_DOCKER_UID_TEST=1` and choose a cached image that also has `python3`
and a `nobody` account. The check makes a root-only log directory, proves that
a dropped-UID child can neither read nor write it, then downloads the trusted
marker. This tests the effective filesystem boundary and log retrieval, not
just the intended Compose settings.

要复现 Node 卡顿，使用本机已缓存、符合上述条件且可写 `/tests` 的测试镜像。把 `CACHED_NODE_IMAGE_ID` 设为不可变镜像 ID。测试在临时容器内让 Node 和 Worker 等待，缩短采集等待时间，校验快照后放行并检查结果。它不运行原任务的官方测试。

```bash
YHC_BENCH_NODE_VERIFIER="$CACHED_NODE_IMAGE_ID" \
  python -m unittest scripts.terminal_bench.test_verifier_stall_docker
```
