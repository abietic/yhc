# Desktop 工作台的移植边界

**Status:** active-plan
**Accepted:** 2026-08-13
**Source review:** approved private-archive Desktop tip and public YHC
`origin/master`, both reviewed 2026-08-13
**Adoption:** `adapt` and `project-native`

> **Ownership:** 如何在公开仓库里复用既有会话与权限路径，并让 Electron、Web UI 和本机服务分工明确？

[设计说明](README.md) · [核对当前执行队列](../../migration/PLAN.md) · [当前文档 · 工作台](../../architecture/desktop-workbench.md)

工作台沿用 YHC 的会话、权限和工具执行逻辑。用户可以先打开历史，决定继续时才发送请求。此处保留移植时的设计约束，验收结果见[工作台交付档案](../../migration/history/2026-08-13-desktop-workbench-forward-port.md#交付结果)。

**实施记录**　[将 Desktop 工作台移植到公开代码树](../plans/2026-08-13-yhc-desktop-workbench-forward-port.md) · [新建会话的激活顺序](2026-08-13-desktop-session-creation-activation-design.md)

[工作台与服务端分工](#工作台运行状态由-app-server-管理) · [继续历史会话](#从历史继续时重新检查会话) · [交互权限](#交互按类型限制权限) · [交付范围](#验收证据与结论范围)

## 设计决定

移植采用了 [T3 Code 在 `e4abc31` 的布局](https://github.com/pingdotgg/t3code/tree/e4abc31)，分为项目与会话导航、对话与输入区、Activity 与 Changes 检查区。YHC 保留自己的 `QueryEngine`、模型、记录、权限和工作树实现。

原方案只从公开基线引入逐项审阅过的文件和许可材料。私有分支的提交图、作者信息、评测现场、凭据和本机状态都留在私有侧。移植不能覆盖公开代码树中已经独立演进的逻辑。

## 工作台运行状态由 app-server 管理

```mermaid
flowchart TD
    accTitle: 桌面和 Web 如何共用会话运行时
    accDescr: 桌面通过 Electron 主进程，Web 通过同源连接，分别向本机服务提交操作。服务验证身份后调用 QueryEngine，再按权限和会话状态返回受限结果。
    D["桌面页面"] -->|"固定的预加载接口"| H["Electron 主进程"]
    H -->|"携带进程凭据"| S["本机 app-server"]
    W["Web 页面"] -->|"同源请求"| S
    S -->|"指定会话"| Q["QueryEngine"]
    Q --> P["权限与交互"]
    Q --> T["会话与记录"]
```

渲染进程管理草稿、面板、滚动位置和分页游标。是否允许操作、能否接续会话、使用哪个模型，由服务和运行时决定。页面只接收展示和操作所需的数据。

| 边界 | 移植时约定的行为 |
|---|---|
| 本机服务 | 只监听回环临时端口，核对准确的 Host 和端口。仅能建立连接还不够，处理请求前必须验证凭据 |
| Electron | Go 子进程每次启动生成随机凭据，只经父进程控制的标准输出交付一次。主进程仅在内存保管，禁止经页面、参数、文件、日志或诊断输出传播。后端退出时取消流，重启后旧凭据和浏览器会话失效 |
| 预加载接口 | 只允许固定操作，校验 IPC 来源。禁用页面任意导航、新开窗口、Node 集成和直接访问文件系统 |
| Web 配对 | 短时一次性配对码经同源 URL 片段交付。从准确的 Origin 换取限定路径的 HttpOnly、SameSite=Strict Cookie 和独立 CSRF 令牌。拒绝过期、重放和跨站请求。写操作还要求 Origin 和 CSRF 请求头均匹配 |
| 模型配置 | 桌面宿主仅在安全存储可用时保存加密密钥和校验后的配置。解密值只交给后端子进程环境。Go 端构造模型，接口不回显密钥 |

## 从历史继续时重新检查会话

| 用户操作 | 设计要求 |
|---|---|
| 查看历史 | 只从可信目录描述读取有限记录，不获取租约、不创建引擎、不开事件流、不调用模型 |
| 首次发送 | [`AdmitDefaultSessionResume`](../../../engine/session/admission.go) 确认目标后，从获准的规范目录取得租约，创建 [`QueryEngine`](../../../engine/engine.go) 并提交请求。相同请求合并或复用同一回执，内容冲突则拒绝 |
| 选择旧格式会话 | 只能查看和保留草稿，不能直接继续或写入。选择 **Import and continue** 并确认旧写入方停止后，才允许通过 [`ImportSessionForResume`](../../../engine/session/migration.go) 导入 |
| 导入完成 | 再次核对规范目录，只有唯一、可接续的条目才能发送。取消、目标不明、记录损坏或过期时保留原件，禁止为旧记录创建租约或引擎 |

接续失败时释放占用，保留草稿和历史，等待明确重试。新建会话的窗口切换使用[另一条路径](2026-08-13-desktop-session-creation-activation-design.md)。

## 交互按类型限制权限

请求产生方指定类型。结算时需匹配会话、来源、请求、类型、版本、待处理项和适用的尝试次数。重复提交复用同一终态，过期或跨类型操作应拒绝。

| 类型 | 允许用户做什么 |
|---|---|
| 权限 | 在引擎给出的范围内允许或拒绝 |
| 提问 | 选择有效选项或输入长度受限的回答 |
| 计划评审 | 批准、提交修改反馈或拒绝 |
| 重复工具调用 | 仅对本次受保护的尝试选择继续或停止 |

Activity 只概括回合、工具、终态和需要关注的操作，不泄露原始协议内容、对话、推理或工具输入。Changes 查看受跟踪文件的差异。要确认写入结果还需查看目标文件。

## 助手 Markdown 的构建与展示

原设计用 [Marked 18.0.9](https://github.com/markedjs/marked/tree/v18.0.9) 分词，由 YHC 按允许列表创建 DOM 节点并赋予文本。禁止把模型返回的 HTML 直接交给页面解释。原始 HTML、未知结构和不合规链接按文本显示。链接只接受不含凭据的绝对 HTTP 或 HTTPS 目标，图片不加载。

流式回答和恢复后的助手消息共用显示规则和资源上限。用户、工具、系统和推理文本保持原样。

## 统一使用公开产品名称

| 位置 | 移植时确定的标识 |
|---|---|
| 产品、Go 模块、命令 | `YHC`、`github.com/abietic/yhc`、`yhc` |
| 桌面包、应用标识、后端覆盖变量 | `yhc-desktop`、`com.abietic.yhc.desktop`、`YHC_BIN` |
| 预加载接口、页面存储、浏览器会话与 CSRF | `yhcDesktop`、`yhc.desktop.*`、YHC 前缀 |
| 项目和用户状态 | 新写入使用 `.yhc`，旧 `.eino-agent` 只按兼容规则读取和导入 |

沿用[产品标识](../../../internal/identity/identity.go)和[状态路径](../../../internal/statepath/paths.go)的定义，不引入旧桌面包的别名或存储键。应用图标从项目自己的矢量源生成，在打包后核对。

## 公开依赖与 CI 的覆盖范围

原定要求包括锁定依赖、检查来源和完整性、全树 npm 审计、许可和 SBOM 核对、Dependabot 覆盖及发布分类。保留 Marked 的 MIT 许可和声明，其余依赖通过包管理器安装。生成的 `node_modules`、二进制和包不进入源码树。依赖和扫描例外逐项审查。

## 分步实施与回退

原计划先固定产品标识和公开发布约束，再接入运行时、本机服务、渲染与宿主。接通后才更新架构、指南和包验证。共享变更若影响 TUI、Plain、ACP 或 MCP，先拆分或回退相关改动。无法证明会话准入时保留只读路径，不能回退到直接续写旧记录。

## 验收证据与结论范围

须分别核对同一版本的 Go 和桌面测试、供应链检查、提交后验证、发布扫描、远端 CI 和新包实测。实机场景包括配置提供方、新建、流式 Markdown、浏览历史、首次发送、交互、取消、重启及诊断检查。

## 范围与排除项

当时未纳入内嵌终端、文件浏览器、浏览器预览、远程中继、移动端或自动授权。签名、公证、更新与公开分发也需单独决策。今天的功能范围见[工作台指南](../../guides/desktop-workbench.md)。

[评审时的完整设计](https://github.com/abietic/yhc/blob/96ec6b0e306b5c0f56291d4204ca5a22d15a97cf/docs/superpowers/specs/2026-08-13-yhc-desktop-workbench-forward-port-design.md)
