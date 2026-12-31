# 人与 AI 同权审查 · 应用执行与数据范围

> 此文保留整改前审查证据。八项决定、当前目录和复验方法见[同权整改记录](ai-access-review.md)。

这份清单用于逐项确认历史差异，尚未调整任何权限、审批或应用行为。判断依据见[同权验收](development-rules.md#人与-ai-同权验收)。比较对象是同一租户、账号、有效身份绑定和当前授权下的同一业务动作。权限不足、记录越界、业务审批未通过时，两边都应受限。

## 核查范围

主分支 `a269929` 与人事分支 `77c2ed7` 的本地编译目录分别有 455、700 个能力版本，含平台能力。先用 `horizon-cli capability --search` 与 `--jsonl --full` 查目录，按 `capability get 名称@版本` 核对代表项，再沿部署注册、能力定义、执行器和查询分支检查。下文未单列版本的能力均为 `@1.0.0`。人事专有路径及行号按人事分支读取。未接入租户，未运行真实模型、审批或对外发送，未验证具体账号的生效版本和可用工具。

[主分支装配](../deployment/register.go#L114)包括数字员工、邮件、项目、身份、文档、知识、AI 用量和示例。人事分支 `deployment/register.go:124–151` 另装配人事、考勤、审批及其同步服务、企业微信，并为身份应用接入人员和企业微信目录。文章与旧网盘在[退役清单](../deployment/register.go#L66)内。下文区分直接按来源改变业务结果的分支、平台通用限制、固定协议和仍需验证的间接影响。

## 两个分支共用的执行条件

| 编号 | 已实现的差异及其作用 | 建议逐项确认 |
| --- | --- | --- |
| A1 发现与加载 | [注册表](../foundation/kernel/capability/registry/registry.go#L155)对 Agent 排除匿名、`internal-only`、`private-context` 等。后者限制进入模型上下文。[Gateway](../foundation/kernel/capability/gateway/gateway.go#L233)在嵌套调用仍检查模型上下文，受控上下文读取另核任务指定的只读能力、运行、租户、账号和绑定。已发布 Agent 的[工具筛选](../foundation/ai/configuration/agents.go#L470)又要求原子服务或 SQL 工具，读限定低风险自动，写要求 `workbench-write`、高风险确认和幂等。[助手入口](../foundation/ai/harness/service.go#L588)还核对写入标签和交互条件。 | 区分岗位明确授权和平台按 AI 来源统一删减的动作。逐项核对人工能用而工具目录排除的查询、编排和普通写入。动态发现、已发布 Agent、普通助手和后台数字员工要各测一次。 |
| A2 字段与会话 | [字段判定](../foundation/kernel/capability/contracts/confidential.go#L9)覆盖 `x-confidential` 及受保护字段名。[Gateway](../foundation/kernel/capability/gateway/gateway.go#L889)会因输出含受保护字段排除整个模型工具。可选受保护输入会从模型输入省去，必填项需受支持的安全表单和匹配会话，部分临时写回执也阻断调用。 | 区分凭据交接、普通业务敏感字段和整项不可用。逐项确认同一身份本来能读写的字段、模型能否接收明文以及如何安全提交凭据。不能由标签直接推断权限。 |
| A3 额外确认 | [风险策略](../foundation/kernel/policy/policy.go#L30)把页面点击视为明确指令。`high` 默认或 `confirm` 在 Agent、事件、工作流、API 和能力嵌套等自动化来源追加确认，`critical` 对自动化拒绝、人工需双人复核。恢复入口依赖已核准的请求。 | 按业务动作分别确认额外确认和拒绝是否调整。保留原业务审批的条件、审批人、顺序、驳回与执行效力，不能用平台确认代替业务审批。 |

[部署目录测试](../deployment/runtime_catalog_test.go#L195)比较来源声明，部分动作另有固定预期。即便声明一致，执行器仍可能返回不同记录、不同字段或直接拒绝。历史断言不能代替用户确认。未绑定发布版本的[内置入口](../foundation/ai/harness/service.go#L588)直接按 Gateway 工具目录和任务计划处理，不适用已发布 Agent 的全部筛选条件。下文关于发布工具的结论不外推到所有 AI 入口。

## 主分支及人事分支共有的应用

### 数字员工

| 编号 | 已实现的分支与影响 | 建议逐项确认 |
| --- | --- | --- |
| D1 管理动作 | [默认声明](../applications/digitalemployees/module.go#L51)限定页面。[岗位契约](../applications/digitalemployees/post_contract.go#L79)允许页面和 Agent 查询 `digitalEmployee.agent.list`、`source.list`，AI 经 `post.create` 创建并可按要求启用，人工经 `post.save` 保存暂停岗位后另行启用。AI 创建要求高风险确认，[执行器](../applications/digitalemployees/sources.go#L18)还核 `assistant:use`、创建、保存、Agent 与来源查询权限，启用另核启用和发起运行权限。[写入路径](../applications/digitalemployees/post_write.go#L159)共用配置校验和落库。查询已有岗位、修改、暂停、移除、发起运行、读取详情和审核草稿仍受页面来源限制。 | 同一管理动作统一能力和授权。逐项确认创建专属权限、额外确认和管理动作的 AI 限制。保留明确启用意图以及草稿原有审核流程。 |
| D2 可用来源与动作 | [角色筛选](../applications/digitalemployees/agent_catalog.go#L26)排除场景专用、全工具、指定上下文源、协作、子 Agent 或非零令牌预算的配置。[来源目录](../applications/digitalemployees/sources.go#L48)仅取选中发布版本固定的工具，再按 A1、A2 和当前身份过滤，排除数字员工自身、需安全表单或会话的工具。[来源必须只读](../applications/digitalemployees/sources.go#L125)，岗位 `allow` 必须包含它，`deny` 优先，固定参数不能被模型替换。[执行时](../applications/digitalemployees/agent_execution.go#L145)还会按每个 Agent 的工具、岗位授权和实时委托复核。 | 把用户明确配置的职责、允许与禁止动作、固定参数和平台统一排除的工具分开确认。范围文字参与任务说明，不能据此认定查询已限定部门、人员或日期。 |
| D3 事件与回查 | [事件候选](../applications/digitalemployees/sources.go#L79)要求只读能力有字符串或整数 `id` 入参。[生产方匹配](../foundation/kernel/capability/gateway/gateway.go#L760)按相同应用、安装和主实体取写动作声明的成功事件。[消费查询](../applications/digitalemployees/query/posts.sql#L84)与[后台执行](../applications/digitalemployees/post_worker.go#L335)匹配事件及对象，再[按对象回查](../applications/digitalemployees/sources.go#L203)。可读的列表未必能订阅事件，事件到达也未授予对象读取权。 | 将事件和回查对象的关联视为协议条件，单独列出缺少对象键或生产方的业务。逐个验证事件对象确能由同一身份查回，避免把裸事件内容当成业务查询结果。 |
| D4 委托与历史可见性 | [启用时](../applications/digitalemployees/post_write.go#L226)保存启用人的账号和身份绑定。正常手动触发也沿用委托，试运行改用试运行者。后台[重新检查](../applications/digitalemployees/post_worker.go#L87)授权。[列表与详情](../applications/digitalemployees/post_read.go#L47)的范围不同，[查看历史](../applications/digitalemployees/post_read.go#L192)另核执行人、绑定和当前来源。当前查询非空，仍不足以证明历史草稿的每一行都可见。 | 明确谁能触发他人委托、查看运行摘要与历史内容。补测部门范围缩小、部分记录失权、暂停、身份切换和撤权后的历史读取及在途动作。 |

**D2 对实际写入的影响最大。** 两个分支的[能力清单](ai-access-catalog.tsv)中，带 `workbench-write` 的仅有三项。岗位工具排除本应用的 `digitalEmployee.post.create`，也排除[需安全表单](../foundation/kernel/capability/contracts/confidential.go#L22)的 `identity.account.create`，仅剩 `notification.send` 可能作为岗位的写入工具。它仍取决于已发布角色、委托身份、岗位允许范围和确认状态。即使岗位描述写了“发邮件”或“提交审批”，这些文字也无法让当前岗位调用相应写入工具。

`digitalEmployee.run.advance` 限系统事件，`task.complete` 限 `draft.review` 的固定子调用并校验两项权限，见[声明](../applications/digitalemployees/post_contract.go#L73)、[页面与系统身份核验](../applications/digitalemployees/write.go#L23)和[父调用核验](../applications/digitalemployees/sources.go#L18)。比较审核动作时，应对照对外的 `draft.review`，不直接授予后台推进或子步骤调用权。

### 邮件、共享邮箱与应用邮箱

| 编号 | 已实现的分支与影响 | 建议逐项确认 |
| --- | --- | --- |
| M1 共享邮箱 | [共享访问条件](../applications/mail/message.go#L22)要求页面且无模型上下文。相同成员的可选邮箱、消息数、列表、详情、收发与附件范围因来源不同。另见[成员访问](../applications/mail/shared.go#L28)、[上传](../applications/mail/attachment_upload.go#L50)、[投递管理](../applications/mail/delivery.go#L33)。[分析与翻译](../applications/mail/analysis.go#L152)嵌套读信也会受来源影响。共享邮箱成员管理有独立授权，不能将消息限制外推到所有管理动作。 | 逐项对齐成员读、发、附件、重试与取消权限。测试本人、获授权成员、非成员，以及从页面调用分析时的二次读取。 |
| M2 应用邮箱 | [通知邮箱装配](../deployment/register.go#L40)声明平台发送用途，未列父调用方。[应用邮箱包装器](../applications/mail/application.go#L108)对配置和消息执行器二次检查，拒绝所有模型上下文，仅接受页面或指定父能力。即使目录列出 `notification.mailbox.*`，调用也可能被拒。 | 单独确认配置管理和业务代发两类入口。用户已获管理授权时，应核对能否通过同一管理动作完成配置。代发仍需校验应用、用途和绑定。 |
| M3 写信与发送 | [邮件起草](../applications/mail/compose_ai.go#L40)产出建议，不发送。[发送契约](../applications/mail/capability.go#L294)的 `mail.message.send` 为高风险确认，带 `agent` 标签也不等同于 `workbench-write`。相比之下，[站内通知](../foundation/system/notifications/capability.go#L112)的 `notification.send` 有该写入标签。 | 将起草和实际发送分开验收。分别确认发送入口可用性、A3 的追加确认、共享邮箱授权和原有投递回执。 |

[业务邮箱约定](mail-application.md)记录了用途、父调用方和模型访问限制。另有[收取与投递后台动作](../applications/mail/capability.go#L374)限定系统事件，[执行器](../applications/mail/helpers.go#L26)核对系统账号和权限。对照发送结果时要分别验证排队、实际投递和失败状态。

### 其他应用

| 编号 | 执行证据与分类 | 建议逐项确认 |
| --- | --- | --- |
| P1 项目 | [任务简报](../applications/projects/task.go#L275)对带任务上下文或运行因果引用的 Agent、审批恢复调用核实调用链、租户、账号、绑定、任务及分派版本，用于证明执行来源。[项目创建](../applications/projects/workflows.go#L46)的 `project.create@2.0.0` 编排校验与持久化。[导入建议](../applications/projects/import.go#L26)仅处理选中表格内容，需另行落库。人事分支 `applications/projects/requirement.go:25–76`、`story_library.go:37–66` 增加需求、基线和故事库，未见单独按 AI 来源裁行。 | 核对 `project.task.brief.record` 的来源证明是否影响同一业务写入。保留防伪造和分派版本检查，另测 A1 是否使建项目、保存或确认基线无法执行。 |
| I1 身份、文档、示例 | [组织动作](../applications/identity/structure_entries.go#L16)与[范围校验](../applications/identity/structure_repository.go#L71)按授权和组织、部门限定。账户创建的[密码输入](../foundation/system/identity/capability.go#L371)另需安全表单。[文档生成与下载](../applications/documents/capability.go#L132)校验租户、归属及用途，下载为临时结果。[示例归档](../applications/example/module.go#L172)对机器凭据核租户范围。未见这些执行器按 Agent 身份普遍删减业务记录。 | 分别核对安全输入、文件交付、写入工具加载和高风险确认。机器凭据、用户会话与受委托登录身份不可混为一类。 |
| K1 知识 | [查询](../foundation/ai/knowledge/document_read.go#L95)将 Agent 的 `knowledge.query` 单页上限设为 8。[正文](../foundation/ai/knowledge/document_read.go#L154)对 Agent 或显式偏移请求按 1,500 字符分段。人工未传偏移可读整篇。 | 属于按来源改变响应大小。核对分页、续读后能否取得完整相同数据，确认是否统一分页参数和上限。 |
| U1 AI 用量 | [名称解析](../foundation/ai/usage/agent_names.go#L25)与 [`ai.usage.get` 原始交互](../foundation/ai/usage/capability.go#L476)受页面来源和权限约束。原始交互另比对行所属账号、绑定、组织、门户和部门。用量汇总可见不代表可以查看他人原文。 | 单列名称隐藏和原文限制。保留发起人及身份范围，分别确认相同发起人能否经 AI 读取本人原文，防止把管理员汇总权限扩大成原文权限。 |

## 人事分支专有的应用与扩展

### 人事与考勤

| 编号 | 执行证据与现有理由 | 建议逐项确认 |
| --- | --- | --- |
| H1 整个应用的模型限制 | `applications/hr/contract.go:137–140` 将入职进度以外的非内部项统一标为 `private-context`，`roster_test.go:12–25` 固化该预期。139 个版本中 116 个带此标签（50 读、66 写，含 2 个访客协议），22 个内部动作，只有 `hr.onboarding.list` 留作普通模型工具候选。历史说明见 `docs/hr-onboarding.md:72`。这是人事应用既有决定，平台未规定人事只能有一个来源。 | 分开确认花名册、合同、入转调离、绩效、薪酬、统计、提醒等查询与写入的限制。逐项对照实际业务权限和字段，撤掉标签也未必能越过 A1、A2。 |
| H2 入职字段 | `applications/hr/records.go:23–46` 按组织范围或负责人核记录。`read.go:68–89,110–140` 在非页面调用中清空工号，关键词搜索也不匹配工号，省去补充资料信息和登记配置。双方仍可在范围内读取单号、姓名、岗位、部门、负责人、日期、进度和开通异常。 | 分别确认工号查询、工号显示、补充资料状态和登记配置。用同一工号、直接单号和跨部门单号比较行数与字段，避免只比较返回结构。 |
| H3 提醒与资料处理 | `applications/hr/reminder_contract.go:50,66–72` 的 `hr.reminder.list` 和 `hr.reminder.send` 受 H1 限制，发送另有高风险确认。入职列表只覆盖部分到岗和开通状态。`ai.go:25–60,169–195` 中 `hr.resume.recognize` 还显式限定页面，提取或评审入口有页面上下文、摘要及助手权限校验。 | 单独确认现成提醒的查询、实际发送和简历处理。不能靠入职列表推算全部提醒，也不能以页面已有识别按钮推断助手能独立提交业务。 |
| H4 离职与企业微信 | `applications/hr/departure_wecom.go:46–91`、`departure_wecom_target.go:96–97` 对 `hr.departure.remove` 核对永久授权、目标、人工来源和 `mailboxChecked`。人员离职与实际删除企业微信成员可能处于不同完成状态。 | 分开确认人工来源限制和业务上必须核验邮箱的事实。保留原有离职审批及目标一致性，不能由模型代填已核验或把待处理报告为已删除。 |
| T1 考勤 | `applications/attendance/contract.go:24–80,116,152–160`、`contract_test.go:35` 将 57 项分为 50 个模型私有项（27 读、23 写）和 7 个内部动作。`access.go:23–62`、`request.go:35–39` 区分成员本人和组织管理范围。周期、打卡、例外、申请、结算等均受标签影响。`attendance.period.close`、`attendance.request.submit` 和规则同步另受高风险确认约束，见能力定义及 `intake_rules.go:42–43`。 | 分别确认本人查询、管理查询、提交、同步与结算。与组织和成员本人权限保持一致，单独对照固定子步骤和原有申请审批。 |

### 审批、企业微信与身份目录

| 编号 | 执行证据与影响 | 建议逐项确认 |
| --- | --- | --- |
| B1 审批发起和模板发布 | `applications/approval/apply_entries.go:39–102` 的 `approval.instance.submit` 以成员身份提交并核请求幂等，`templates.go:24–42,71–92`、`publish.go:41–53,116–121` 的 `approval.template.publish` 要求设计或发布授权。两者都是 `medium/auto` 编排，平台不会仅因该风险级别额外确认，但 A1 可能阻止已发布 Agent 加载。 | 按申请人和模板设计者分开验收。发起成功、渠道接收、审批通过和业务生效分别取证。模板发布应核对实际外部效果，保留已有业务流程。 |
| B2 审批详情与附件 | `applications/approval/sync.go:45–65,101–117` 和 `inbox.go:21,49–57,81` 区分申请人和参与人。详情表单值、部门、参与人信息及附件内容有受保护输出，A2 会使整个详情或下载工具不可用。 | 对照本人、参与人、无关成员三种身份，分别确认列表、摘要、字段、附件访问。不要从能查看审批列表推断能下载附件。 |
| B3 页面内 AI | `applications/approval/inline_ai.go:18–78`、`suggest.go:29–64,105` 绑定页面、摘要和助手权限，部分操作另核模板发布权。解释、总结、模板建议使用筛选后的内容，不能直接提交或发布。 | 区分仅提供建议的页面功能与 B1 的正式业务动作。检查同一身份能否从普通助手发现并实际调用正式能力。 |
| W1 企业微信目录 | `applications/identity/wecom_snapshot.go:74–90,197–251` 要求账号与部门全范围及快照权限，`identity.wecomSync.read` 对非页面调用仅给数量、修订和同步时间，成员与部门数组为空，缺少差异及导入摘要。`wecom_sync.go:38–70` 的部门预览是另一动作。`wecom_import.go:25–40,54–86,129–158` 在导入时重新核对权限和计划摘要。 | 确认同一管理员是否能经 AI 查看同一快照并完成预览、导入。缺少摘要可能阻断后续导入，不能跳过摘要校验或自动执行导入。 |
| W2 接口检查 | `applications/wecom/check.go:15–43` 检查配置，`directory.go:85–115` 验证通信并返回数量。两项检查本身均未承诺返回成员明细。 | 归为能力功能边界，避免将检查接口与 W1 的快照读取混为一项。 |

人事访客补录、审批系统同步、考勤固定子步骤分别参见 `applications/hr/supplement.go:47`、`applications/approval/sync.go:79–92`、`applications/attendance/intake_contract.go:31–44`。先检查同一对外业务动作能否完整执行，再判断协议边界是否造成实际差异。

## 待确认与验证

每个编号可单独记录“对齐人工入口”“保留已确认的特定差异”或“补证后决定”，并写明适用的动作、字段、身份和理由。建议先处理导致整项不可调用的 A1、A2、D1、M2、H1 和 T1，再核对行与字段差异。A3 要与每个具体业务动作同时核对。

后续验证应使用同一身份、同一资源和同一参数，保存人工与 AI 的发现结果、工具加载结果、Gateway 回执、可见行与字段及最终业务状态。另测无权限、越范围直接 ID、撤权后旧引用、审批驳回、恢复后只执行一次，以及后台委托的身份变化。当前只完成本地目录与代码核查。
