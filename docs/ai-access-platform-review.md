# AI 调用业务能力的平台限制审查

> 此文保留整改前审查证据。八项决定、当前目录和复验方法见[同权整改记录](ai-access-review.md)。

审查基于主分支 `a269929`，并对比人事分支 `77c2ed7`。通过 Horizon CLI 查询编译目录、读取创建数字员工的定义和 Agent 发布结构，再沿服务端实际调用链核对。以下是静态代码结论。租户启用版本、账号权限、绑定和一次具体执行的结果需另行核实。本次未修改授权、绑定或运行逻辑。

## 首先区分三种现象

| 现象 | 优先核查 | 处理方向 |
| --- | --- | --- |
| 人能操作，AI 目录没有 | 是否只靠临时授权、该版本是否接收 Agent 来源、是否依赖交互会话，再看入口及发布工具筛选 | 保留业务权限和数据范围。单独审查入口额外排除的动作 |
| 目录有，模型没调用 | 是否选对版本、是否只在下一轮加载、执行轮次是否用尽、当前组件或任务是否只开放特定工具 | 在原授权集合内改善发现与诊断 |
| 调用了却没完成 | 检查 Gateway 拒绝原因、记录与字段范围、审批状态、业务处理器结果和实际回执 | 区分待确认、已拒绝、无可访问数据及执行失败 |

**最需要产品确认的是绑定前后的能力差异。** 内置 Agent 可直接取 Gateway 的 Agent 目录。选择已发布的 Agent 后，即便选择「全部工具」，模型仍受工具类型、风险和写入标签过滤。普通助手还多一层写入条件。相同账号和相同业务权限下，绑定版本可能反而失去原来可用的动作。[工具选择逻辑](../foundation/ai/harness/service.go#L588)和[发布筛选](../foundation/ai/configuration/agents.go#L470)可直接核实这一点。

## 业务授权和数据保护

这些检查决定谁能以什么身份访问哪些数据。调整工具目录时仍应保留，并让各入口走同一业务校验。

| 检查 | 实际生效条件与影响 | 理由与建议 |
| --- | --- | --- |
| [能力授权点](../foundation/kernel/capability/contracts/contracts.go#L186)与 [IAM](../foundation/system/identity/policy.go#L184) | 需授权的动作按能力名检查。策略组不能直接授予整组调用权。成员能力要求已解析的工作空间成员，匿名、机器和内部步骤走不同条件。`assistant:use` 允许使用 AI，不能授予业务动作。 | [授权决策](decisions/019-capability-permissions.md)明确按动作授权。诊断要显示缺失的动作和主体类型。 |
| [会话刷新](../foundation/kernel/capability/gateway/gateway.go#L148)与[后台身份](../foundation/system/identity/governance.go#L74) | 人工界面可重载有效临时权限。Agent 目录和调用使用正式权限，审批、委托任务重建账号与身份绑定。临时授权带来的页面可见性不保证 AI 可用。 | 临时会话权不能自然延长到后台。若希望交互助手使用临时权，须先决定过期、审批跨期和转后台时如何收回。 |
| [应用和组织](../foundation/kernel/capability/gateway/access.go#L48) | 按租户检查安装启用、应用启用、已发布定义和兼容性。代理组织下要求动作声明支持组织范围。平台操作员与停用资源另查。 | 编译目录只能证明系统具备该能力。诊断时分别核对安装、资源及当前工作身份。 |
| [授权策略](../foundation/system/identity/authorize.go#L122)与[执行检查](../foundation/kernel/capability/gateway/access.go#L250) | 执行时带入动作、资源、来源及适用的记录标识。策略可拒绝、要求绑定或属性、约束行和屏蔽字段。策略依赖的字段或行过滤支持缺失时可拒绝。 | 目录阶段没有具体记录，不能由工具可见推导记录可见。具体查询仍要核查应用如何应用租户及所属人等范围。 |
| [字段控制](../foundation/kernel/capability/gateway/access.go#L87)与[结果投影](../foundation/kernel/capability/gateway/execute.go#L246) | 目录裁剪输入输出结构，调用时拒绝越权字段，输出按字段权限及策略掩码裁剪。固定版本同样过滤。 | 保留服务端控制。敏感正文、不可见行和凭证不应通过摘要、历史消息或工具记录补回。 |
| [机器身份](../foundation/kernel/capability/gateway/gateway.go#L200)与[自动化目标](../foundation/kernel/capability/gateway/access.go#L28) | 机器凭证校验固定能力版本、参数、来源、委托及可调用入口。机器定时任务只接受声明支持自动化来源的低风险自动批准目标。 | 这是特定凭证的授权边界。与用户委托给 AI 的定时任务分别配置、分别审计。 |

## 来源、模型上下文与审批

- **声明与发现。** [来源声明](../foundation/kernel/capability/contracts/contracts.go#L502)为空时允许非匿名来源，仍受其他检查。[Registry](../foundation/kernel/capability/registry/registry.go#L157)隐藏内部、系统及持久化系统步骤，Agent 还排除支持匿名入口的动作和私有上下文。默认目录先按来源选版本，权限不足不会回落到旧版本。已固定版本另按指定引用过滤。内部步骤需要可信父调用有直接依据。对同时支持匿名与登录的动作一律不向 Agent 展示，代码未给出逐项业务理由，建议单独核对登录场景。
- **执行与组合。** [Gateway](../foundation/kernel/capability/gateway/gateway.go#L233)实际校验系统身份、来源、远程 MCP、父能力及版本。[嵌套调用](../foundation/kernel/capability/gateway/context.go#L94)改用 `capability` 来源，不能伪装成人工点击，事务内禁止互调。模型上下文随组合保留。私有上下文读取要求匹配任务、租户、账号、绑定和指定只读能力。事件链深度上限为 8。应保留可信调用链，业务页面独占某项动作则需逐项说明理由。
- **敏感输入与会话。** [机密字段](../foundation/kernel/capability/contracts/confidential.go#L16)既看显式标记也看特定字段名。含机密输出的动作不进入 Agent 目录。可选敏感输入从模型结构移除。必需敏感输入依赖[安全表单](../foundation/kernel/capability/gateway/secure_input.go#L18)、原会话和匹配任务。标为工作台表单的动作还要求工作台 Agent。需要会话的动作在无会话后台不能使用，普通审批恢复也不能凭空恢复会话。建议为可公开部分提供受控投影，禁止让模型索要密码或验证码。
- **决策。** [Policy](../foundation/kernel/policy/policy.go#L23)拒绝禁止调用的动作。高风险或声明确认的动作，人工直接操作通常直接执行，Agent、能力组合、Workflow、事件、外部 API 和自动化等来源需确认。明确双人复核时仍需复核。极高风险禁止自动化，人工也需复核。低、中风险且自动批准的写入可能直接生效。需要审批又仅返回瞬时结果的写动作会被[Gateway](../foundation/kernel/capability/gateway/gateway.go#L293)拒绝。不能笼统承诺“所有 AI 写入都有审批”。
- **确认与续跑。** [审批执行](../foundation/kernel/capability/gateway/gateway.go#L588)检查待处理状态、期限、申请人绑定或审核权限，双人复核要求另一个账号，带独立主体标记时还要求不同主体。批准后复核原请求身份、授权、输入及流程状态，按原申请人执行。[Agent 继续回答](../foundation/ai/harness/approval_continuation.go#L29)另查原任务、审批回执、固定 Agent 与模型配置。业务审批已通过、业务已成功、助手已继续回答是三个不同结果。

## 工具配置、发现和实际执行

| 环节 | 发现的限制 | 判断与建议 |
| --- | --- | --- |
| [配置读取](../foundation/ai/configuration/capability.go#L75)和[发布绑定](../foundation/ai/configuration/agents.go#L317) | 工具搜索、Agent 搜索和完整版本配置要求人工界面及正式全租户读取权。发布、绑定拒绝机器凭证，要求各自正式全租户授权和配置修订号，声明为中风险自动批准，未限定人工来源。 | 可读目录与可写配置的来源不对称。[安全文档](security.md#agent-版本与运行上下文)同时存在“仅人工”和“未限定人工”描述。以执行代码为准，确认能否让获权 Agent 或账号 MCP 发布、切换绑定，以及是否增加确认。 |
| [模型配置](../foundation/ai/configuration/capability.go#L119)与[模型路由](../foundation/system/governance/ai_models.go#L139) | 通用读取投影隐藏密钥值，保存检查正式全租户授权和修订号。不同用途可选不同模型。执行前还需模型已启用且配置可用。 | 将模型配置失败与工具缺失分开报告。保存模型配置与发布 Agent 是不同授权点，应分别决定可调用来源。 |
| [发布候选](../foundation/ai/configuration/agents.go#L470) | 先限定可由 Agent 发现的原子 Service 或 SQL，排除仅远程 MCP 和含机密输出的定义。托管读取限低风险、自动批准、无机密输入与安全表单。工作台写入另要求非只读、高风险、确认、幂等和 `workbench-write`。 | 生命周期、机密和幂等有技术依据。未见所有业务均应排除编排动作、普通中风险写入或其他已授权读取的逐项依据。建议按业务分类复核，避免为了入选把风险等级改高。 |
| [发布校验](../foundation/ai/configuration/agents.go#L388)与[运行解析](../foundation/ai/configuration/agents.go#L149) | 固定工具需精确版本且模型工具名不能冲突，最多 256 个，不能与全部模式同时选择。版本目录有 256 条限制，迭代次数 1 至 12。已解除绑定的槽位报错，未配置过的入口可能走内置路径。 | 版本固定有利于审计。数量和轮次是实现限额，未见逐项业务依据。应区分版本满、无绑定、未获权和找不到工具。 |
| [动态搜索](../foundation/ai/discovery/middleware.go#L16)与[授权复核](../foundation/ai/harness/discovery.go#L89) | 使用该中间件的入口在工具超过 15 个时，首次最多选 10 个业务或页面候选，每轮最多 20 个工具含 `tool_search`。检索结果下一轮加载，未加载的调用返回 `tool_not_loaded`。授权或外部工具版本变化可中止当前上下文。 | 目的为控制模型上下文与防止过期调用。低迭代上限可能只够检索。建议分别展示已授权、已加载、已调用和被拒绝的数量及原因。 |
| [调用适配器](../foundation/ai/tools/tools.go#L43)与[任务续跑](../foundation/ai/harness/task_resume.go#L244) | 工具按固定版本或当前目录重新过滤。严格续跑仅允许已验证记录的指定读取、计划中的写入参数，并抑制已经执行的重复写入。 | 这是恢复协议和重复执行防护。应保留，等待选择或审批时给出明确状态。 |

## 不同入口的实际差异

| 入口与证据 | 影响、依据和建议 |
| --- | --- |
| [内置工作台与普通助手](../foundation/ai/harness/service.go#L588) | 没有发布版本时直接使用 Gateway Agent 目录，计划仍可进一步限制。此路径没有套用发布工具筛选。绑定版本后「全部工具」仍要通过发布筛选。未见一项全局业务决策说明为何默认入口范围更宽，需确认期望。 |
| [已发布工作台 Agent](../foundation/ai/harness/service.go#L288) | 可手选或使用明确默认版本。场景专用版本不能在工作台手选或作为默认。工作台人工运行可提请符合发布条件的写入。绑定工作台的本地工具路径没有自动追加出站 MCP。 |
| [上下文来源](../foundation/ai/harness/managed.go#L155)与[记忆读取](../foundation/ai/harness/memory.go#L120) | 已发布 Agent 按声明选择工作空间资料和可用工具对应的实体信息。记忆通过受任务约束的私有读取提供。允许查看实体说明不授予读取记录的权利。建议分开展示上下文来源和业务工具。 |
| [普通助手](../foundation/runtime/transport/assistant.go#L33)与[浏览器助手](../foundation/ai/harness/browser.go#L412) | 两者走助手的工具筛选。绑定后，写操作除工作台要求外还需 `assistant-write` 且不依赖工作台安全表单。此次两分支检索到该额外标签的业务声明仅有[创建数字员工](../applications/digitalemployees/post_contract.go#L96)。标签不授予权限。是否只开放这一项需明确决定。 |
| [助手审批后续跑](../foundation/ai/harness/approval_continuation.go#L171) | [浏览器助手](../foundation/ai/harness/browser.go#L392)与工作台均保存人工发起来源。通用续跑重建人工来源后，以 `assistant=false` 进入模型循环，可能切换为工作台工具筛选。应验证同一助手在审批前后工具是否一致。尚未证明发生了未授权写入。 |
| [页面工具](../foundation/ai/harness/browser.go#L75)与[单轮聊天](../foundation/ai/assistant/service.go#L238) | 页面工具有独立命名空间和最多 40 个描述的限制，恢复时核对原任务、身份、会话、调用编号及密封清单。聊天接口可转发工具定义并返回模型提出的调用。两者都不能把客户端声明当作业务授权。保留 Gateway 实际回执作为完成依据。 |
| [工作台团队](../foundation/ai/harness/team_branch.go#L176)与[后台作业](../foundation/ai/harness/team_jobs_worker.go#L213) | 成员工具取主、子版本与当前权限交集。成员写入要求明确授权、双方固定工具、人工来源和有效会话。后台重建原身份且不满足上述写入条件。保留委托边界，向用户说明被哪一方排除。 |
| [业务事件](../foundation/ai/triggers/execute.go#L38)与[用户定时任务](../foundation/ai/automation/worker.go#L205) | 分别重建事件产生人和任务所有者身份。已绑定版本走托管只读工具。未绑定过的槽位可使用[内置执行方式](../foundation/ai/configuration/trigger.go#L61)，进入通用工具路径，不能推断所有后台 Agent 都只读。应分别核查旧任务、已绑定任务及清除绑定后的结果。 |
| [Runtime 组件](../foundation/system/applicationruntime/ai_agent.go#L18)和[表单建议](../foundation/system/applicationruntime/ai.go#L299) | 场景要求有效绑定或显式版本。相关查询限定组件声明的 Provider、获权版本、本次记录及投影字段。表单还要能执行原人工命令。由组件约束输出和数据范围有直接依据，不宜继承工作台全部工具。 |
| [数字员工](../applications/digitalemployees/sources.go#L48) | 另有岗位来源、允许与禁止动作、固定参数、身份绑定和每个成员的版本限制。来源读取与工具调用分开，试运行使用发起人，启用后的任务使用启用人。此路径不等同于平台普通定时 Agent，详见[工作区说明](requirement-analysis/digital-employees/agent-workspace.md)。 |
| [Workflow](../foundation/kernel/workflow/compiler.go#L261) 与 [Graph](../foundation/kernel/workflow/spec/graph.go#L69) | 固定步骤用 Workflow 来源，Agent 工具用 Agent 来源，声明中需固定原子工具版本。绑定时再与发布版本取交集并按[工作台候选规则](../foundation/kernel/workflow/agent.go#L70)筛选，[写入前保存检查点](../foundation/kernel/workflow/agent.go#L291)。Graph 只接受指定低风险、自动批准、无输出字段授权规则的非瞬时只读原子工具，[拒绝模型自行调用工具](../foundation/kernel/workflow/graph.go#L217)。保留步骤与恢复约束。 |
| [远程 MCP 入站](../foundation/integrations/mcp/http.go#L69) | 从凭证重建用户和绑定。普通目录取默认版本，应用协议可选具体版本，[限定凭证](../foundation/integrations/mcp/catalog.go#L67)再按授权引用收窄。业务执行走 Agent 来源并检查幂等。它不继承发布 Agent 的工具表，也不能借工作台会话填安全表单。 |
| [出站 MCP](../foundation/integrations/mcp/outbound/agent.go#L243) | 工具由单独的 Provider 追加，要求正式目录和调用授权。调用再查连接修订、授权、获批工具、摘要及参数。绑定助手可追加外部工具，固定的本地工具清单未逐项约束它们。[只读标记](../foundation/integrations/mcp/outbound/transport.go#L40)缺失也可进入审核，不能据此保证远端无副作用。需决定是否要求显式只读声明和逐 Agent 外部工具授权。 |

## 人事分支差异及处理顺序

对比两个提交，Registry、Gateway、Policy、IAM、工作台工具选择、Workflow 与 MCP 上述核心逻辑一致。人事分支的 `deployment/register.go` 另装配人事、考勤、审批、企业微信等应用，业务能力集合不同。其 `foundation/ai/configuration/agents.go` 将发布指令从 1 至 4000 字符改为只校验最小长度，`foundation/runtime/app/capabilities.go` 新增 AI 设置页 1.0.10，沿用 1.0.9 的保存授权。上述差异没有放宽当前用户的业务数据范围。

1. **优先核实授权一致性。** 用同一账号、同一版本和同一输入对照内置、绑定、审批后续跑和后台任务。特别核查助手续跑、未绑定后台写入及出站 MCP 是否符合原委托范围。
2. **需要业务确认。** 决定普通助手与工作台是否应对同类动作采用相同条件，哪些已授权动作仍需额外确认或仅人工处理，是否允许 AI 管理 Agent 发布与绑定。当前代码能证明过滤条件，不能证明每个被过滤动作的业务理由。
3. **可先改善诊断。** 把无权限、未安装、入口不支持、版本不匹配、缺少会话、尚未加载与待审批分别显示。保留租户、账号、资源、字段和审批校验，避免通过扩大账号授权来解决工具路由问题。
