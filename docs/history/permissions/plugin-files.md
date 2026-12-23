# 插件配置读到的文件由谁授权

**Status:** historical
**Closed gaps:** G4
**Last verified:** 2026-12-23

> **Ownership:** 说明 P32.1 如何固定根目录、校验文件和发布完整的命令版本。

[设计与交付](../README.md) · [当前实现](../../architecture/capabilities/plugins.md)

插件目录在枚举之后可能被替换。只验证一次路径字符串，无法证明随后读到的文件仍属于获准目录。P32.1 让读取和发布都绑定到实际打开的根和内容。

| 边界 | 允许 | 拒绝或保留 |
|---|---|---|
| 配置根 | 通过 `os.Root` 固定打开时的目标，配置根可以是链接 | 子插件须是真实枚举的目录，打开时仍要核对身份 |
| 文件 | 统一处理两种分隔符，经子根打开，在被读取的描述符上确认普通文件。允许受约束的相对链接和普通硬链接条目 | 拒绝绝对、盘符、UNC、向上越界、NUL、断链和被替换的目标。诊断不带外部字节 |
| 发布 | 用同一份已读取内容生成命令正文和摘要 | 清单、命令或更高优先级的重复项无效时，拒绝整个候选，保留旧修订、摘要、来源快照和分发 |

核验时，在加载后替换文件，再调用原命令。显式重新加载成功之前，正文和代次都应不变。库调用 `RegisterSkills` 的重新打开路径另验，不能从命令注册推断技能已被生产入口加载。

当时验证包含链接、目录替换、文件类型、优先级、并发与竞态。Windows 目标只记录编译。回退时不能让摘要对应一份文件、执行时再从宿主路径读取另一份。

## 原始记录

| 阶段 | 原记录日期与取舍 | 固定版本 |
|---|---|---|
| P32 | 2026-07-31 | [契约](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/plans/p32-plugin-file-authority.md) |
| P32.1 · G4 | 2026-07-31 | [交付](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/history/runtime/p32-1-plugin-file-authority.md) · [验证](https://github.com/abietic/yhc/blob/76dffba97af90ccf07ae41e7d5866dff31d84e6c/docs/migration/verification/p32-1-plugin-file-authority.md) |
