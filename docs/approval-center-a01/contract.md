# 审批中心 A01 契约基线与交接

**A 阶段已完成，2026-12-22。** 仓库基线 `8bfa432`，对应[需求 v1.3](../approval-center-requirements-and-design.md)和[开发计划 A01](../approval-center-agent-development-plan.md)。本包固定的是用于开发协作的 **1.0.0 离线契约**。没有注册新能力、生成平台代码、创建数据库对象或向企微发单。

A02–A05 可以用同一个模板、两种任职和一张历史单独立开发。**同租户多组织仍是业务要求与现有身份模型之间的缺口。** 现有数据结构只能直接验证同租户多部门，以及不同租户的同名部门隔离。D02 的业务选择决定跨组织路径如何落地。

## 1　拿到本包后使用哪些文件

| 文件 | 用法 | 使用方 |
| --- | --- | --- |
| [示例配置](connections.example.yaml) | 两个租户各一个企微连接，含脱敏账号、部门、回调路径和占位密钥文件路径 | A02、A03 |
| [JSON Schema](contract.schema.json) | Draft 7 的 Config、Design、Field、Branch、PublishInput、Preview、SubmitInput、Instance 等定义。根对象可验证配置或采购夹具 | A02–A08 |
| [采购样例](purchase.json) | 只把对应动作的 input 用作请求。directory 是模拟上游，binding 和 correlation 是模拟服务端数据，expected 是只读断言 | A03–A09 |
| [可复现的样例检查](verification.md) | 解析结构，用样例人员数据重算分支、金额及抄送，校验实例关联和反例 | 全部任务 |

只在本包使用这些结构表达领域共识。它们不替代后续在所属应用内注册的 Capability、Entity、SQL 或生成 SDK。采购样例的字段集合、整数数量、两位小数、单个测试附件及人员组合均不构成生产限制。复杂控件仍按需求第 3–4 节单独核实。

## 2　已核实的仓库入口

在本次工作树用由 `./cmd/horizon-cli` 构建的 CLI 检索 application、capability、page、workflow、graph，逐行解析 JSON，并按精确版本读取下表七项定义。关键词 approval 在应用、页面、工作流和图中均无匹配。能力命中四个身份审计导出相关项及 knowledge.update，均不承担本应用业务。[部署插件清单](../../deployment/register.go)装配了身份和邮件应用，尚无审批插件。这里的数字来自编译目录，不能证明某个租户已安装、已发布或当前调用者有权使用。

| 已注册能力，均为 @1.0.0 原子只读 | 策略组 | 实际可用信息与复用决定 |
| --- | --- | --- |
| identity.organizations.read | organizations:read | items 和 total，可用于经授权的组织参考。目录有数组不代表租户可创建多个组织 |
| identity.departments.read | departments:read | items、accounts、organizations 和 total。用稳定 ID 与 parentId，manager 为文本 |
| identity.accounts.read | accounts:read | 可见账号 ID、用户名、状态。未提供完整任职和直属主管关系 |
| identity.roles.read | roles:read | 角色 ID、状态、成员数、授权目录。适合作为授权范围内的设计候选，不可据人数推导成员 |
| identity.roleGrant.list | access:manage | 给管理者查看近期授予。返回 principalId、bindingId、roleId、有效期和撤销时间，不能当作有效账号全集 |
| identity.externalIdentity.list | 空 | 外部登录绑定的 providerId、时间及撤销记录，不可据此推导企微 userid |
| mail.message.suggest-draft | mail:send | 必填 sourceText、locale、includeSubject，输出 suggestions。仅参考其结构和权限模式，不调用邮件能力生成审批内容 |

[Authority() 实现](../../foundation/kernel/capability/contracts/contracts.go)在策略组非空时使用能力全名作授权点，空组也不意味着匿名可用。不要把管理目录的全量权限授予普通发起人。

### 影响实现的四个事实

1. [初始化 SQL](../../deployment/database/init.sql)中 identity_organizations_tenant_id_key 对 tenant_id 唯一，identity_department_memberships 的主键是租户、账号和部门。[任职查询](../../applications/identity/query/department_memberships.sql)也以此关联。预览输入传 departmentId，租户与账号取可信上下文，organizationId 由有效任职解析。需求附录原“任职 301”不能直接当作数据表主键。
2. [角色查询](../../foundation/db/query/identity.sql)中的 IAMListContextRoleGrants 只取最近 100 项，[调用方](../../foundation/system/identity/context_roles.go)要求管理范围。受限人员解析契约应由身份侧提供，核对主体、绑定身份、有效期、撤销和组织范围。[部门模型](../../applications/identity/entity_department.go)也缺少可直接信任的负责人账号。样例中的 managerId、reports、grants.status 是测试替身提供的事实，不是现有数据库列。
3. [邮件插件](../../applications/mail/plugin.go)演示注册和 Worker 注入。[运行时注册结构](../../foundation/runtime/app/registration.go)未提供任意 HTTP 路由挂载点。回调拟由部署侧独立入口接收，验签解密后以受限系统身份经 Gateway 收件。附件复用[绑定文件服务](../../foundation/system/files/profile_transaction.go)，读取前由业务检查父对象与权限。
4. [表单建议组件](../../apps/web/src/features/application-runtime/protocol/ai-form-assistant.tsx)、[邮件建议实现](../../applications/mail/compose_ai.go)和[安全规则](../security.md)支持按页面字段提供建议。复用当前租户的 Runtime 引用及 assistant:use 校验，模型没有业务工具。模板与申请的写入由正式命令承担。

复查示例。二进制缺失或过期时以 `go run ./cmd/horizon-cli` 替换命令前缀。

```shell
./horizon-cli application --search approval --jsonl
./horizon-cli capability --search identity --jsonl
./horizon-cli capability --search mail.message.suggest-draft --jsonl
./horizon-cli capability get identity.roleGrant.list@1.0.0
./horizon-cli capability schema identity.departments.read@1.0.0
./horizon-cli capability get mail.message.suggest-draft@1.0.0
```

## 3　拟新增动作和授权边界

下表逐项对应需求第 10 节。名称统一加 `approval.`，版本均为 `1.0.0`，拟按动作全名授权。每个动作在所属模块的 Entries() 注册一次。读动作按当前范围投影。写动作使用预期修订或请求键防重。外部副作用不在数据库事务内执行。AI 动作只给建议或解释，另校验已发布页面引用、源业务权限、字段白名单及当前对象范围。风险分级和授权对象待实现时按现有规则落实，清单不授予任何权限。

| 动作 | 输入 → 输出 | 执行、授权对象与失败语义 |
| --- | --- | --- |
| template.list | 用途、筛选与分页 → 可见版本摘要 | 只读。按管理或发起范围过滤后计数 |
| template.get | templateCode、version → Design 与版本 | 只读。发起视图不可泄露管理员配置 |
| template.create | Design、requestId → 模板编码与草稿修订 | 事务写。可选保存整份草稿，更新与创建互不替代 |
| template.update | Design、expectedRevision → 新草稿修订 | 事务写。拒绝并发覆盖，不改变已发布版本 |
| template.publish | PublishInput → PublishOutput | 模板发布权。支持无草稿直接发布，按目标记录幂等结果，成功即生效 |
| template.disable | 模板引用、expectedRevision → 停发结果 | 事务写。仅停止新申请，不移除旧单 |
| draft.save | 模板引用、values、已有草稿修订或新建请求键 → Draft | 事务写。校验草稿归属及文件引用，不能替他人保存 |
| instance.preview | PreviewInput → Preview | 组合受限人员解析、规则计算和预览记录。不得外发，结果绑定当前主体与修订 |
| instance.submit | SubmitInput → SubmitOutput | 提交权及本人资源范围。只接受有效预览，结果未知不重发 |
| instance.list | 筛选与分页 → 可见实例、总数 | 只读。人员和组织过滤先于分页 |
| instance.get | instanceId → Instance 的授权投影 | 只读。未获授权的字段与附件不得透出 |
| instance.refresh | instanceId、requestId → 同步任务及最近结果 | 校验实例读取与刷新权，合并同单并发请求 |
| attachment.get | instanceId、attachmentId → 受控文件 | 检查归属、用途和当前下载权限，不回传渠道凭据 |
| sync.reconcile | 已授权的范围、窗口、requestId → 任务与进度 | 管理范围内补读。游标由服务端保管，不能重新发起审批 |
| template.suggest | 说明、选区、当前设计与修订 → 字段和路径建议 | 限制在可编辑模板范围，不能发布或保存 |
| template.describe | 已有发布结果引用 → 生效说明或异常解释 | 仅在结果可见时生成，不影响生效 |
| draft.suggest | 事项描述、模板或草稿引用 → 推荐、字段值、来源与冲突 | 仅建议可写字段。文件正文授权另见 D09 |
| instance.explain | 预览或实例引用 → 有来源的进度摘要 | 按原对象可见性，未返回的驳回原因不得推测 |

### 服务之间的交点

- **身份侧缺口。** A04 在身份应用确认受限解析入口，拟议 `identity.resolveParticipants@1.0.0`。输入为业务对象引用、发起部门、选择器及授权上下文，输出为有效任职、按节点分组的账号 ID 与可公开的未决原因。禁止将任意角色成员枚举接口暴露给页面。若现有身份服务不足，先单列底座授权，不能通过审批模块直读 IAM 表绕过。
- **执行。** 跨能力编排为非事务 Executor，经 Gateway 传递原上下文和确定性子键。事务写入委托给所属模块的原子动作。内部收件、认领、回执与同步落库按可信父调用或系统事件限制，不出现在用户工具中。纯字段转换、分支匹配、令牌缓存和素材转换不注册公共动作。
- **事件。** 业务写与 Outbox 同事务。建议分别记录 approval.template.published、approval.instance.submitted、approval.instance.statusChanged 和 approval.sync.completed。每个成功目标发布一次生效事实。受理事件要求真实单号，重复同步不得重复产生状态变化。其他成功写入的事件随具体原子动作声明，外层不重复发送。
- **错误与披露。** 区分无权访问、预览过期、业务拒绝、发送结果未知、渠道失联和附件不可用。向前端返回可公开的原因与字段路径，沿用中英文错误契约。日志保留关联号和错误类别，不保存提示词、模型输出、附件正文、令牌或真实外部标识清单。

## 4　如何从同一份数据复现采购流程

以下全部是合成数据。样例的 `trustedContext`、`directory`、`binding` 和渠道结果只存在于测试环境，不能将整个文件作为请求传给页面或模型。

### 模板和发布

- `publishInput.design` 是统一编辑器的内容。名称、组织范围、字段列表、路径共用修订。示例采用已有修订 2 发布业务版本 3。首次直接发布省略 expectedRevision，不能要求用户先创建草稿；发布版本与草稿修订分别管理，不能假设版本恒等于修订加一。
- `fields` 按数组顺序展示。key 是稳定业务标识，label 可改名。采购明细子字段使用 `items.name`、`items.quantity`、`items.unitPrice` 映射。编辑时用 rowId 定位行，不用显示行号做永久引用。报价文件 501 为虚构的私有文件 ID。本文只用单价字段演示 Money，总价是预览派生值，不提交一个不存在的 amount 控件。
- `publishOutput.targets` 是每个适用目标的独立结果。active 才能发起，failed 表示明确拒绝，unknown 禁止重复创建。配置版本与外部模板 ID 只在服务端 binding 中使用。正式发布按租户、请求键和目标防重，同键不同内容报告冲突。
- `branches` 保存按组织和部门 ID 匹配的条件，nodes 有序，人员选择器在发起时展开。single、any、all 分别表示单人、或签和会签。收件对象使用账号 ID。样例中两位指定抄送人表示本次测试的岗位持有人，不固定为生产岗位规则。抄送时点与角色解析范围由 D05 决定。

### 两个预览共用一份草稿

使用 `draft` 的业务版本 3、草稿修订 4 和账号 201。分别把 `scenarios[].input` 传给预览能力，预期值见同项 expected。两个场景是互相独立的测试，只有研发分支继续提交。

| 项目 | 研发一部 | 生产一部 |
| --- | --- | --- |
| 租户、组织、部门 | tenant-demo、11、101 | tenant-demo、11、102 |
| 企微发起人与部门 | u201、3101 | u201、3102 |
| 匹配路径 | sz-rd | sz-prod |
| 审批人员顺序 | 部门负责人 205 → 角色 27 的 206、207 或签 | 直属上级 209 → 上级部门 103 的负责人 211 → 角色 28 的 212、213 会签 |
| 抄送 | 208 → u208 | 210 → u210 |
| 合计 | 2 × 6,800.00 = 13,600.00 | 同左 |

研发路径不得包含失效授予的 209、210 或苏州的 403。209、210 在生产路径中因其他**独立关系**入选。测试数据明确给出这些关系，不从失效角色推导其他权限。示例固定顺序用于比较输出，角色内部的数组顺序不形成串行审批规则。

### 发起和回流

1. 研发样例以 `submitInput` 提交，字段仅 draftId、expectedRevision、previewId、requestId。申请人、模板、企微连接、节点与抄送按可信上下文重建。原申请改变时旧预览不能再次提交。
2. 样例 `submitOutput` 为已受理的 i-805，单号为字符串 202612220001。尚无可靠单号时可返回 queued、sending、failed 或 unknown，不能报告 accepted。请求结果未知时先按原意图追踪，不能把新请求键当成允许重复提交的依据。
3. `expectedInstance` 是渠道回读后的标准化快照。205 先同意，206 随后同意，207 没有操作记录。评论 m1 独立于审批意见。报价表单与评论中的两份同名 PDF 使用不同附件 ID 和来源。测试回调和主动查询都应得到相同业务结果，重复通知不重复写通过事件。
4. `otherTenant` 为苏州租户的隔离对照。部门 401 同名“研发一部”，外部单号与深圳相同，实例为 i-foreign。查找键至少包含 tenant、connectionKey、externalNo。深圳账号无权读取这条记录，不能使用苏州账号或映射解析深圳审批人。该条记录不是深圳模板的另一次发布。

### 渠道适配仍需验证的部分

[企微接口索引与请求映射](../approval-center-requirements-and-design.md)见第 11 和 13 节。当前固定内部语义，未把样例当成企微原始 HTTP 请求。A03 用脱敏样本及经授权测试企业核实指定部门、会签与或签字段、抄送时点、附件限制、回调订阅与不同详情结构。新旧流程编码不能混发。审批回调无权修改登录主体或扩大实例可见范围。

## 5　D01–D10 决策依赖

C 阶段已确认 D03 部门负责人按部门关联账号，直属上级按员工每条部门任职关联账号。D05 指定抄送人时通过后抄送。D07 详情和附件限发起人本人。D09 模型只用主动输入、表单字段和脱敏流程，排除附件正文、意见和评论。下表保留 A01 时点的决策清单，当前行为见 [C 阶段实施记录](../approval-center-c.md)。

待决策仅阻塞表中相应行为。需求已定的单页编辑、发布即启用、文件配置与内嵌 AI 不再列为待决定事项。

| 决策 | 依赖任务 | 样例中已给定的条件 | 仍需明确的生产选择 |
| --- | --- | --- | --- |
| D01 发起入口 | A03、A06、A10 | Horizon 发起，企微办理 | 企微原生发起是否也开放，如何处理其默认路径 |
| D02 身份与组织 | A02、A03、A04、A06 | 两租户各一组织，201 从两条有效任职中选一条 | 业务组织是否就是租户组织，是否要求同租户多组织；多任职和代提规则。若要求同租户多组织，需单独设计身份边界与迁移 |
| D03 负责人 | A04、A06 | 用 managerId 和 reports 分别模拟负责人及主管 | 谁提供和维护权威关系，主管链与部门层级的取法 |
| D04 分支冲突 | A04、A05、A06 | 两个精确条件各命中一条 | 无匹配、多匹配、子部门继承与优先级。不能以数组首条替代决定 |
| D05 角色与抄送 | A03–A06 | 限本组织，角色 27 或签、28 会签，指定账号抄送 | 生产角色作用域、关系、顺序、抄送时点及岗位来源 |
| D06 异常人员 | A04–A06、A09 | 正向样例人员都能映射 | 缺人、自审、同人重复、离职和无法映射时如何处理，不默许跳过或替换 |
| D07 访问范围 | A02、A06、A07、A09 | 仅展示本人授权样例，另租户拒绝 | 参与人、抄送人、审计员可见字段、下载范围和原生单导入 |
| D08 数据保留 | A02、A07、A09、A10 | 合成引用，无真实文件和密钥 | 正文、素材、回调与审计的归档、删除和保存期限 |
| D09 模型暴露 | A05–A07、A09 | 仅使用合成说明和表单数据 | 哪些真实制度、材料、评论和字段可以给模型，是否允许解析附件正文 |
| D10 试运行目标 | A03、A07、A09、A10 | 无真实企业和时限承诺 | 试点企业、模板、实例规模、限流配额、同步时限和告警负责人 |

## 6　移交边界

A02 可按上述动作拆解插件和数据结构，A03 使用虚构连接与绑定，A04 实现同租户任职与角色解析测试，A05 用字段列表和分支构造同页编辑器。B 阶段不得将样例配置自动装入运行环境。所有真实授权、结构变更与联调按[开发计划](../approval-center-agent-development-plan.md)和[项目规则](../../AGENTS.md)分别执行。

A01 的完成证据是可解析的配套文件、可复算的预览和一致的预期实例。T01–T24 为后续业务验收，本阶段没有将其中任何一项标记为实单通过。
