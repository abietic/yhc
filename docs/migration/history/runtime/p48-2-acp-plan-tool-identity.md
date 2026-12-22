# P48.2 贯通计划工具与权限请求的标识

**Status:** historical
**Closed gaps:** G43
**Completed:** 2026-08-07
**Adoption:** `preserve`

> **Ownership:** 把引擎签发的工具调用标识贯穿 ACP 的 Plan 开始事件、每一次权限请求和唯一的终态更新。

[交付档案](../README.md) · [同项验证](../../verification/p48-2-acp-plan-tool-identity.md) · [当前文档 · ACP](../../../architecture/platform/acp-adapter.md) · [实施记录](../../../superpowers/plans/2026-08-07-p48-2-acp-plan-tool-identity.md)

相关资料　[工具权限裁决与跨入口边界](../../../architecture/capabilities/permissions.md)

## 交付结果

ACP now converts one non-empty engine `PermissionPromptRequest.ToolUseID` to a
typed SDK ID and reuses it for the initial Plan choice, every Back retry, and
bypass confirmation. The existing lifecycle ledger uses that same invocation
identity for its de-duplicated start and exactly one canonical terminal
update.

Plan RequestID, revision, reviewed digest, target, settlement, and the single
absolute interaction deadline remain unchanged engine-owned facts. Blank Plan
tool identity fails closed before snapshot I/O or client permission I/O.

## 兼容性与回退

Plan choices, option labels, two-step bypass confirmation, Back behavior,
deadline budget, timeout/cancellation/transport failures, engine execution
authorization, and non-Plan permission fallback are unchanged. No persisted
state, public schema, ACP version, or transcript data changes.

A squash revert restores only synthetic Plan permission IDs. It requires no
data rollback, but reopens G43 and again splits one tool invocation across
unrelated ACP identities.

## 核验依据

The closeout tree contains a real engine-to-ACP ordered trace for approve,
bypass, and reject; structured target and Back reuse checks; blank-ID
pre-snapshot failure; deadline, timeout, cancellation, and transport failure
coverage; focused race; and the full ACP package. Detailed repository,
contract, race, and official SDK-wire commands and limitations are in the
[verification record](../../verification/p48-2-acp-plan-tool-identity.md).
All listed local commands pass on the closeout tree.

No remote-CI, live-provider, ACP v2, new authorization owner, or non-Plan
missing-ID behavior claim is made.
