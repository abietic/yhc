# 创建会话后立即切换到新会话

**Status:** active-plan
**评审时状态**　Active · 定向检查完成，实机另验。

> **Ownership:** 创建请求、窗口激活和后台加载的先后顺序。

[实施记录](README.md) · [新建会话的激活顺序](../specs/2026-08-13-desktop-session-creation-activation-design.md) · [当前文档 · 工作台](../../architecture/desktop-workbench.md) · [当前执行队列](../../migration/PLAN.md)

服务器返回会话标识后，界面先切换到新目标，再补齐详情。创建期间禁止重复触发，旧请求晚到也不能改写当前窗口。

实现和定向验证已记录。提交后的合并检查与实机操作在该次评审时仍未确认。

## 评审时的验收条件

用延迟返回的请求检查激活顺序与忙碌状态，再用新打包的应用核对工作区名称、连续点击与历史只读行为。两类结果分开记录。

例如，让新会话 A 的详情一直等待，再选中会话 B。A 的详情到达后，界面应保持在 B。创建取消或失败时，按钮应重新可用。详情加载失败时，已经激活的会话标识仍应保留。

[工作台交付档案](../../migration/history/2026-08-13-desktop-workbench-forward-port.md)

## 原方案的技术细节

下面保留评审时的步骤和测试条件。执行前按[验证流程](../../contributing/verification.md)核对当前差异与授权。

### 1. 添加可控制返回顺序的渲染测试

**Files:**

- Create `internal/webui/assets/session_creation.mjs`
- Create `desktop/test/session_creation.test.mjs`

Write tests with deferred Promises that prove:

1. activation occurs before hydration completes;
2. hydration completion cannot reclaim a selection the user changed;
3. a second creation attempt reuses the in-flight Promise without invoking the
   picker/create callback again;
4. busy state begins before picker/create work and clears after success,
   cancellation, and failure; and
5. hydration failure preserves the already activated session identity.

Run the focused test before implementation and retain its expected failure as
the regression oracle:

```bash
node --test desktop/test/session_creation.test.mjs
```

### 2. 实现顺序控制

**Files:**

- Modify `internal/webui/assets/session_creation.mjs`
- Verify `desktop/test/session_creation.test.mjs`

Implement two narrow helpers:

- `activateCreatedSession(summary, { activate, hydrate })` invokes `activate`
  synchronously before awaiting target-scoped `hydrate` and never performs a
  later selection;
- `createSessionCreationGate(run, onBusyChange)` exposes one in-flight Promise
  and a renderer-local busy predicate, beginning before `run` is invoked and
  clearing in `finally`.

Run:

```bash
node --test desktop/test/session_creation.test.mjs
```

### 3. 让渲染进程及时激活新会话

**Files:**

- Modify `internal/webui/assets/app.mjs`
- Modify `desktop/test/onboarding_structure.test.mjs`

Split existing session synchronization into explicit phases:

1. prepare/upsert the target summary as `restoring`;
2. select the new session immediately for the create-session path only;
3. hydrate transcript, snapshot, execution settings, and stream for the target
   ID; and
4. finalize that summary without dispatching `SESSION_SELECT`.

Wrap the full native flow—from before workspace picker invocation through
hydration—in the single-flight gate. While busy, disable both New session entry
points, expose `aria-busy`, and show a visible creation label. Preserve existing
provider-setup and cancellation behavior before a session summary exists.

Run:

```bash
node --test desktop/test/session_creation.test.mjs \
  desktop/test/onboarding_structure.test.mjs
node --check internal/webui/assets/app.mjs
```

### 4. 核对定向验证和发布检查

**Files:**

- Update `quality/publication.yaml` only for exact reviewed findings introduced
  by this plan or implementation
- Regenerate `PUBLICATION_MANIFEST.json`

Run:

```bash
node --test desktop/test/*.test.mjs
make desktop-check
make docs-check-ci
make publication-check-policy
make publication-scan-expression PUBLICATION_ROOT=.
make change-plan
make verify-focused
```

Do not claim provider or packaging acceptance from these source-level gates.

### Task 5: Commit and verify the reviewed tree

Commit only the plan, renderer helper/wiring, focused tests, and required
publication evidence. Then run:

```bash
make verify-merge
make change-evidence
make change-evidence-ready
```

If any committed-tree gate changes generated evidence, review and commit that
evidence before rerunning the gate.

### 6. 打包并在新应用中实测

Build a fresh unsigned macOS package from the final committed tree and launch
that artifact after fully quitting stale YHC processes. Verify with Computer
Use:

1. selecting the `yhc` workspace shows the `yhc` label without waiting for
   hydration;
2. repeated New session activation is unavailable while creation is busy;
3. Markdown input sends and renders as heading/list/bold content;
4. Activity and Changes remain semantic; and
5. selecting saved history does not resume until the first user send.

Report unsigned/notarized status separately from local usability. Push only the
topic branch after local committed-tree evidence and physical acceptance pass.
