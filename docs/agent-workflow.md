# Agent 长期开发工作流

根 AGENTS.md 是入口；任务路由见 [agent-tooling.md](agent-tooling.md)，可执行门禁见 [testing.md](testing.md)。原始规范是需求来源档案，当前用户要求及版本化的 AGENTS / Skill / CI 是持续开发依据。

## 一次功能任务

以下步骤用于新增功能或实质改变业务行为。局部修复先按已有契约定位偏差，只分析受影响的环节。仅改文案、样式或规则时，直接按[任务矩阵](agent-tooling.md)验证相关部分。

1. **发现现状。** 检查 Git 与未提交变更，读取目标路径沿途 AGENTS；使用 baseline-feature-development 路由 Skill。检查实际能力目录、实体、SQL、流程定义、页面和测试；涉及 Runtime 时区分部署贡献与当前租户已发布版本。不把示例或历史文档当作当前实现的证明。
2. **还原业务过程。** 列出触发者、动作、对象、前后状态、成功条件和失败去向。区分“请求已受理”“AI 判断完成”“人工批准”“业务已完成”，把后台任务与人工页面也算作入口。
3. **区分业务决定和技术核对。** 按[决策与授权](../AGENTS.md#决策与授权)沿用已明确的需求及范围。未明确的新限制、权限、数据去留、审批责任等需要业务决定时，集中说明理由和影响并取得确认。技术实现按现有架构选择。独立授权条件仍需满足，等待时继续不依赖答案的工作。
4. **形成架构映射。** 在任务计划、进度说明或必要的设计文档中记录下述最小决策表，不要求每次新增 ADR。先选能力边界与事务，再判断同步组合、Eino Workflow、Graph、ADK 及执行方案；业务界面先选 Runtime 配置、代码或混合路径。选型缺口明确列出，不能用普通函数悄悄替代用户要求的引擎。
5. **先改唯一源。** 代码开发根据实际涉及层修改 Definition、实体、SQL 或 Goa DSL，再生成并实现；纯配置开发通过 Runtime 能力形成不可变候选，不直接写版本表或反写部署基线。编排任务先检查标准 Schema、实际已支持的节点语义、工具输出及恢复机制；原子能力先完成权限、事务和状态约束，流程只经 Gateway 调用。
6. **核对受影响入口。** 确认页面、事件/Trigger、Agent/MCP 及人工任务的实际使用方和授权范围，按需求接入。前端复用 SDK、Query、表单/表格组件与 i18n，检查状态、原因、等待与失败是否可见。
7. **按不变量验证。** 依据下文建立成功、拒绝、重放、恢复及页面交互用例。普通连续开发累计待验模块；高风险或诊断先做最小定向验证。阶段验收按 testing.md 集中执行并复用有效结果，遵守当前浏览器暂停与授权边界。
8. **核对并交付。** 用实际调用链核对最初决策，报告引擎、流程名称/版本、能力及工具暴露、真实命令/结果、生成影响、兼容性、安全和未执行项。涉及 Runtime 时分别记录 Git revision、应用配置版本/摘要及候选/发布/生效状态。注册了 Layer、ai_runs 或流程目录不等于业务已进入相应引擎。

按当前影响选择[传输契约](api-contracts.md)、[数据库执行点](database-conventions.md)和[Web 实现](../apps/web/AGENTS.md)。生成前核对[写入范围](development-rules.md#执行检查)。

## 能力与执行方案开发闭环

从业务用例识别能力，优先复用。核对能力版本的默认执行方式及实际 Binding，需要替换实现时再评估方案发布和授权切换。

三个对象分别回答不同问题：Capability 是“允许做什么”的业务契约；Execution Plan 是“这个能力版本如何执行”的版本化实现；Binding 是“此范围的新调用使用哪个已发布方案”的指针。Workflow Plan 中的节点引用能力，Plan 本身归属于一个目标能力版本。能力版本、方案版本和绑定 revision 独立，不用一个版本号代替三者。

| 开发环节 | 具体工作与可核对结果 |
|---|---|
| 分析业务 | 列触发入口、角色、对象/状态、成功与失败、人工等待和恢复，识别可独立执行的动作。 |
| 发现与拆分能力 | 检查实际 Entries/Definition、实体、权限和测试，记录复用/组合/兼容扩展/新增的理由；先定能力与事务边界，再定流程。 |
| 实现能力契约 | 在所属模块 Entries 声明能力及编排元数据，提供 Go Handler 或通过 Executor 引用固定版本的 Workflow，按契约补齐实体、授权、事件及消费者。按[插件装配](builtin-plugins.md)核实实际注册。 |
| 选择执行方案 | 原子动作和同步 Go 组合使用默认 Direct V1。由持久化流程实现的具名业务动作使用默认 Workflow V1。需要受控替换原子动作时评估 Workflow Plan，同输入输出契约的兼容只读分析可用 Graph Plan。 |
| 注册编排实现 | 默认方案由平台从注册声明派生并持久化。替代方案先注册版本化 Go Workflow/Graph 定义，再通过管理能力创建固定引用和摘要的草稿。 |
| 校验与发布 | create → validate → publish，检查当前管理/目标/节点权限、契约、引用和摘要；业务行为用隔离数据库及真实引擎验证。结构预检不执行节点/模型，不能充当业务模拟或发布证明。 |
| 绑定与回滚 | 仅在任务要求且授权的运行范围中读取当前绑定，使用 expectedRevision 执行 bind/rollback；冲突重新核对，不自动覆盖。回滚目标为兼容已发布方案（包括平台 Direct V1）。代码交付和发布不会自动切换绑定。 |
| 验证与交付 | 从原 Capability 入口核对方案身份、原生结果、事件、失败/审批/幂等及权限隔离；绑定切换只影响新调用，进行中的运行/审批仍固定原方案。报告 Capability/Plan 版本、Binding revision、验证环境及未完成项。 |

不是所有业务 Workflow 都能成为某个 Capability 的替代方案。当前 Workflow Plan 要求同输入契约与成功 Native 结果，受原子目标、来源、敏感结果、Agent/补偿等模板限制；独立 Graph Plan 要求只读及完全一致的输入输出契约。复杂业务审核可继续采用已有显式 Workflow 入口，缺少人工信号适配时单独补齐，不通过放宽 Plan 校验实现。Native/Pinned 调用均经过 Gateway；业务能力事务内不调度节点。

### 用 Workflow 实现具名能力

仓库实例见 [project.create 版本链](capability-invocation-walkthrough.md#项目创建的两个版本)。独立流程启动可返回 `runId`。具名能力自有流程的入口按能力调用状态查询，两者分开验收。

在所属插件的能力条目声明 `Executor: "workflow:<name>@<version>"`，由同一安装包的 `Workflows()` 提供该精确版本。条目的 `Handler` 使用零值。Gateway 按能力名鉴权和受理，调用方取得 `executing` 和 `invocationId`，通过能力调用记录查询终态。默认方案随注册声明派生，通过发布新能力版本更新固定流程。

下例使用插件已有的原子读取能力。该步骤的输入和输出均将映射字段声明为必填，主实体为 `demo_record`，允许来自 Workflow 的调用。

```go
input := contracts.Object(map[string]*contracts.Schema{
    "recordId": {Type: "integer"},
}, "recordId")

entry := registry.Entry{Definition: contracts.Definition{
    Name: "demo.record.summarize", Version: "1.0.0", Title: "Summarize a record",
    Domain: "demo", Entity: "demo_record", Layer: contracts.LayerOrchestration,
    Permission: "demo:read", Risk: contracts.RiskLow, Approval: contracts.ApprovalAuto,
    ReadOnly: true, Executor: "workflow:record-summary@1.0.0", Input: input,
    Output: contracts.Object(map[string]*contracts.Schema{"label": contracts.Text()}, "label"),
}}
flow := spec.Definition{
    Name: "record-summary", Version: "1.0.0", Input: input,
    Steps: []spec.Step{{
        ID: "read", Capability: "demo.record.read", Version: "1.0.0",
        Input: map[string]spec.Mapping{"recordId": {From: "input", Field: "recordId"}},
    }},
    Result: map[string]spec.Mapping{"label": {From: "read", Field: "label"}},
}
```

独立节点仍检查自身权限和审批。私有节点使用 `internal-only` 和 `parent:<能力名>@<版本>` 标记固定父能力，并保持安装包、应用、实体及资源标识一致。以步骤结果声明 `Result`，分支结果用 `ResultAlternatives` 覆盖各分支。写能力用 Workflow 的 `SuccessEvents` 显式映射事件聚合标识及可公开字段。

上述示例注册后，用 `./horizon-cli capability --id demo.record.summarize --fields layer,executor --jsonl` 确认版本及执行器。按引用用 `./horizon-cli workflow get record-summary@1.0.0 --steps` 核对步骤，再用不带 `--steps` 的同一命令核对结果映射。

Capability Orchestration Center（能力编排中心）承载上述方案管理闭环，入口为能力目录的“执行方案”；管理动作由 Gateway 按调用权限和风险策略处理。工作台复用既有 Registry、Gateway、Workflow、Graph，不提供任意代码或完整 DSL 上传。画布编辑只为本地草图；在线 DSL 保存、业务模拟/单步调试、灰度和更多 Binding 作用域仍待增强。实际能力与限制见 [实施记录](capability-flexible-orchestration-implementation.md)。

最小记录可写为：`目标能力@版本 → 复用/新增结论 → Direct 或 Workflow/Graph 引用@版本及摘要 → 原生结果与事件来源 → Plan 版本 → Binding 范围/revision（未切换则注明）→ 验证与回滚证据`。纯展示、纯计算和规范维护不机械套用创建/发布/绑定步骤；已有授权沿用，不把此流程解释成新增统一审批关卡。

## Application Runtime 开发分支

涉及应用界面时按 [应用标准功能](application-feature-standards.md) 选择对应的行为与检查，再按 [Runtime 开发规范](application-runtime-development.md) 确定只改配置还是补业务契约或注册组件。流程画布、对话工作区等专业交互走组件。登录页沿用认证入口。配置交付为授权读取精确当前版本 → 提案 → 校验 → 差异/隔离预览 → 人工发布精确候选 → 生效验证；代码交付沿唯一源、生成和测试链进行。分别报告部署基线和数据库配置的交付与生效状态。

## Memory Center 开发分支

只有明确涉及记忆采集、摄取、检索、来源、作用域、生命周期或 Agent 记忆上下文时，才按 [Memory 开发规范](memory-center-development.md) 核对用途、来源与授权，复用既有采集和能力，再验证实际数据治理行为。普通业务界面开发没有默认 Memory 步骤，也不要求填写“不适用”。记忆未接入不阻塞无关任务；规范维护不触发功能开发。

## 能力复用优先：先发现、再复用、最后新增

开发功能前，先把业务动作映射到当前已提供的能力。复用包括业务模块、身份能力、设置/字典/文件/通知等共享能力，以及已有流程、SDK 和 UI 组件；不能只复用框架库，却重新实现已有业务行为。

1. **发现候选。** 先用 [Horizon CLI](local-development.md#查询开发契约) 按类型加 `--search <词> --jsonl` 发现候选，按 `id@version` 读所选定义。搜索实际模块 `Entries()`、共享装配目录、相关 Definition、实体与成功事件、流程定义和测试；有授权运行环境时可读取能力目录。按动作、对象与语义搜索，不仅匹配名称。离线查定义用于设计，不代表当前调用者拥有执行权限；不要为发现能力执行写操作。
2. **核对可用性。** 检查输入输出 Schema/版本、权限与租户/账号范围、风险/审批、幂等、事务/事件、副作用、敏感数据和适配器允许集合。名称相近不等于语义相同；存量绕过 Gateway 或范围过宽的实现不是可复制模板。
3. **按顺序选择。** 已有完整动作直接复用；多个能力可以完成时通过 Gateway 组合；仅缺少兼容字段或语义时在原模块扩展并维护全部消费者。破坏性变化采用明确的新版本或独立能力，不静默修改旧契约。只有实际存在无法复用的独立业务语义时才新增，说明候选与不适用原因。
4. **保持复用边界。** 页面调用现有 capability SDK；Workflow 节点、Agent 工具和能力互调经 Gateway。不复制已有 SQL/业务校验，不 Resolve 后直接执行 Handler，也不为同一个动作按 UI/Agent/MCP 各写一份实现。纯计算函数和明确允许的基础设施/共享内部事务辅助按其原约定复用，不机械注册成能力。
5. **记录并验证。** 在最小架构决策中列出“需求动作 → 已有能力/版本 → 直接复用、组合、扩展或新增及原因”，简短到足以审查即可。复用仍需验证当前用例的权限、字段投影、失败与幂等，不因旧测试通过推定新入口安全；契约变化补兼容与受影响消费者测试。

尽可能复用不意味着扩大已有权限、放宽字段投影、增加纯透传包装或建立万能能力。多个写必须同一事务时，不能通过多次 Gateway 调用拼成假原子事务；按能力组合规范确定原子动作边界。工程上的复用选择由 Agent 基于代码完成，只有业务行为、权限或外部暴露产生实质变化且用户尚未明确时才询问。

## 开发前需要确认的问题

以下是按场景选择的问题库，不是每次全部发给用户的问卷。先查已有会话、需求和代码；用户决定业务意图与暴露边界，Agent 负责框架、文件位置、事务与 Schema 等工程选择。需求已明确时直接实施，不再要求用户批准技术计划。

| 场景 | 仍有歧义时询问用户 | Agent 必须自行核对 |
|---|---|---|
| 动作与完成条件 | 点击按钮表示提交申请还是立即生效？什么状态才允许公开、下载或触发后续动作？ | 状态转移、实体声明、事件事实和页面文案一致 |
| 角色和数据范围 | 谁创建、查看、修改、审核？能否自审？审核员能否看未提交草稿？ | Principal、权限目录、租户/账号/范围 SQL；UI 隐藏不算授权 |
| 业务人工审核 | 审核人如何确定？需独立页面还是现有队列？驳回是否必填原因、是否可修改重提？是否有超时规则？ | 任务归属、决定与版本条件、原因投影、撤权和重复决定；不得默认自动批准 |
| AI 参与方式 | 只需分类建议还是需 Agent 选择能力、多轮调查？哪些材料可发给模型？AI 能否触发业务写入？ | 工具白名单、结果校验、敏感信息与执行边界；用户已要求 Agent 时不能无说明退化为单次模型调用 |
| 不确定与失败 | 模型不可用、词库无效、结果不确定时转人工、失败还是允许重试？ | 未明确前不得把失败或缺失结果当作通过；业务成功与 AI 失败独立 |
| 长任务与恢复 | 用户是否需要取消、改稿重提、等待超时或版本变更后重审？ | 跨请求等待采用持久化流程，取消保留已提交事实；工程恢复机制无需另问用户选哪个库 |
| Agent/MCP/外部 API | 开放哪些操作、给哪类客户端？读取哪些字段？写操作如何确认？ | 分开记录应用内 Agent、远程 MCP、页面 WebMCP 的允许集合；沿用已答选择，不从注册能力推断已授权暴露 |
| 共享能力与交付 | 通知谁、通过什么渠道？确有多种业务方案时确认；外部部署或全量浏览器验收按当前授权要求处理 | 复用设置/字典/文件/通知；本地测试不代替上线，不重复索要已授予的权限 |
| Runtime 页面与发布 | [混合页面或完全自定义页面](application-feature-standards.md#页面布局与组件)须在实施前获得用户明确授权。发布范围不明确时，确认目标应用、租户及是否要求实际发布。未经发布授权只交付可审查候选 | 先评估 Runtime 和已有组件，检查精确版本、摘要、安装状态、定制及兼容性。页面实现授权与配置发布授权分别核对 |
| Memory 使用与沉淀 | 材料用途、共享范围或向模型提供的内容不明时集中确认；不默认采集全部内容 | 核对实际入口和渠道、当前权限、来源/时效、已有采集及正文边界 |

涉及权限扩大、自动发布、对外发送敏感材料等关键答案未定时，相关行为保持未开放，继续完成契约草案、无关原子能力和测试准备。安全默认值应公开说明，不能把默认值说成用户已选择。

## 编码前的最小架构决策

按任务规模简写；纯展示变更只记录受影响项。复杂流程建议保存在功能设计文档，避免只存在于聊天。

| 决策 | 应记录的内容 |
|---|---|
| 业务与状态 | 角色、起止状态、人工节点、失败/取消/重提语义、公开时点 |
| 能力与事务 | 需求动作对应的已有能力/版本；复用、组合、扩展或新增及原因；Layer、读写对象、权限/风险、事务边界与 Outbox |
| 运行机制 | 普通 Go 组合、Workflow、Graph、ADK 或单次模型调用；使用/不使用理由 |
| 执行方案 | 目标 Capability 版本、默认执行方式（Direct 或自有 Workflow）、适用的替代方案及引用和摘要、结果来源；Plan 版本与适用的 Binding 范围/revision、发布/生效和回滚状态 |
| 契约与来源 | 输入输出及事件来源；现有 Schema/生成命令；结构化 AI 结果、版本和原因字段 |
| 接入与数据 | UI、后台、Agent/MCP 允许集；人工任务入口；正文/凭证在审计、检查点和模型中的边界 |
| Runtime 路径 | 配置/代码/混合的选择及原因；现有能力/组件缺口；部署基线与已发布定制、版本/摘要及生效验证 |
| Memory 专项（仅明确记忆需求时） | 用途、采集/检索入口、作用域、敏感分类、来源、有效期、纠正/撤销及可靠性；不随页面开发附加 |
| 验证与缺口 | 各条分支、权限拒绝、恢复和用户可见结果的断言；现有框架缺口与未定项 |

## Eino 选型与人工节点

| 条件 | 选择 | 验收证据 |
|---|---|---|
| 单个事务动作或无需暂停的同步聚合 | 原子能力或 Go 编排 Executor | Gateway 调用与事务测试；不强制包装 Workflow |
| 业务链跨请求等待人工/外部结果，或明确要求持久化恢复 | Eino Workflow 主干 | 实际启动版本化定义，等待时持久化，重建引擎后续接原结果 |
| 有界轮询、多轮复核或只读瞬态重试 | Eino Graph 子图 | 退出条件、重试分类和步数上限测试；没有循环不强加 Graph |
| 模型需选择受限工具、组织调查或多步决策；用户明确要求 Agent | Eino ADK Runner | 原生 Runner 执行、固定版本工具白名单与当前权限交集、迭代预算与拒绝测试 |
| 固定输入、一次分类或提取，不需工具决策且无明确 Agent 要求 | Eino 模型接口可以直接调用 | 明确称为模型分类，结构化输出校验；不宣称使用 ADK |

Workflow 不代表 Graph 和 ADK 必须同时存在。`Layer=orchestration` 也可以只是同步组合；`ai_runs` 是生命周期记录，不能证明使用 ADK。

业务人工任务与 Gateway 风险确认必须分别设计：后者允许执行一个高风险调用；前者表达谁对哪一版业务对象作出什么决定、驳回原因及处理时限。可以复用审批设施，但要证明任务权限、查询范围、决定和恢复语义吻合，不自动建立第二套通用审批服务。

当前编排器已有 Gateway 审批中断与恢复、声明式条件分叉（`when`）与结构化 Agent 输出（`agent.output`）。这不证明已支持任意业务人工任务或外部信号：先读 spec、适配器及测试；不足时按需求扩展 Eino 集成与严格规格，或者明确说明尚未完成，不能造假节点/滥用风险审批顶替业务审核。恢复发布动作仍需原作者授权；审核决定使用审核人自己的身份记录，两者不能互相冒充。

## 文章发布评审隔离示例

[文章模块](../applications/articles/AGENTS.md)保留 `article-publish@1.0.0` 及测试夹具，供研究条件分叉。当前[默认装配](../deployment/register.go)未注册该插件。[退役回归](../tests/integration/application_runtime_test.go)检查旧入口失效及数据保留。以下流程仅描述该模块在显式装配后的语义。

```text
作者提交指定版本 → article-publish 流程
  → save：article.submit（进入审核中 pending_ai，清空旧结论）
  → review：受限 ADK 评审（工具仅 article.get@1.0.0），输出结构化 code
  → record：article.record-review 落库结论，并返回归一化 decision
      ├─ decision=approve → article.publish
      │     → high + confirm → 流程等待人工确认 → 获准执行后才公开
      └─ decision=reject  → article.reject  → 已驳回 → 流程结束
```

要点：

- 分叉读的是 `record` 落库后归一化的 `decision`，不是模型原文；模型只提供原因码，不能自己选择分支。`code=safe` 是唯一映射到 approve 的取值。
- [发布定义](../applications/articles/module.go)声明 `RiskHigh` 与 `ApprovalConfirm`。该流程的自动化发布需要确认。`Decide` 重建申请人身份并重新授权。`ApprovalFourEyes` 是独立的异人审批策略，不能从 confirm 推导。`article.reject` 保持 auto。
- `article.record-review` 只接受 `OriginWorkflow`：人工或 Agent 不能直接写一条 verdict 来绕过评审；`publish/reject` 只接受 `OriginWorkflow` 或 `OriginApproval`（闸门放行），且要求 `review_code='safe'` / `blocked|suspected`，与状态、版本一起条件更新。
- 已发布的屏蔽词策略优先于模型：命中而结论不是 blocked 时 `record-review` 直接冲突失败。未配置或空词库等于没有确定性规则，流程照常走，但自动化发布仍需确认；设置读取失败按 `unavailable` 处理，不静默跳过。节点失败保留在审核中，不会自动发布。
- `pending_review` 与 `article.decide` 需单独核实是否有已注册分支、队列、可见范围、本人回避和恢复入口，不能从代码存在推断已启用。
- 已知边界：驳回原因目前只有原因码（i18n 文案），自由文本原因需要新增列。

## 交付前需要证明的行为

- 功能的真实入口到达所选引擎，实际业务定义已注册；事件重投和用户重试不会重复创建流程或发布。
- 按实际契约检查 AI 结论、配置/模型失败和结构化输出。文章夹具中 `safe` 仅进入发布确认，`blocked` 或 `suspected` 走驳回。读取策略失败、结论冲突、缺字段或未知值不能当作通过。
- 有业务人工审核时，按已确定的职责分离要求核实队列可见范围、自审处理、跨租户拒绝、重复/过期/旧版本决定以及驳回原因展示。
- 等待人工时重启可恢复；取消、权限撤销、改稿重提不会让旧决定继续发布。业务已提交事实不因 AI 失败被改写。
- 工具发现和调用都遵守各渠道允许集合；敏感只读结果不因模型转述、运行记录或 Workflow 检查点绕过保密要求。分叉本身要证明未选中的分支没有产生任何能力调用。
- 数据库边界用隔离 PostgreSQL，Eino 路径用真实引擎和可控模型验证；用 stub 替换整条评审函数只能证明路由，不能证明 ADK 接入。通用生命周期示例只证明其覆盖的参考路径。

以上按实际功能选择用例，不为无关动作增加等待、审核或模型。具体门禁与执行节奏仍以 testing.md 和现行 AGENTS 为准。

## 项目 Skill 与规则维护

项目 Skills 位于 .agents/skills，另保留完整官方 goa-service-designer。元数据负责触发，正文指导流程；更细约束位于对应子目录 AGENTS，背景原理位于 docs。新增 Skill 应描述具体触发场景和不应激活的边界，避免为每个依赖复制手册。

官方 Goa Skill 通过 `npx --yes skills add goadesign/goa --skill goa-service-designer -a codex --yes --copy` 安装，来源/hash 在 skills-lock.json；项目自产 Skill 由 Git 跟踪，不伪造成上游安装项。官方指南：https://goa.design/docs/ai-development/ 。生成器依赖仍以 go.mod tool 固定版本，升级 Skill 不隐式升级服务依赖。

维护 Skill 时使用可用的 skill-creator 和官方 quick_validate.py 进行作者校验；仓库 CI 自带 check-rules，不依赖作者机器上的全局脚本。新/移动规则同步 agent-policy.json 与任务矩阵。不要直接改上游 Skill 来隐藏项目约定，把本地约定放自己的 AGENTS/Skill。

规则不自动授予部署、生产数据操作、凭证或外部消息权限；按用户授权范围持续完成工作。出现局部不明确时先推进不依赖它的部分，不把规则文档变成重复确认流程。

## 失败与可信汇报

读取完整错误，修手写源/夹具，生成问题回源契约或生成器配置。相同根因最多连续三轮盲修，之后说明证据与选项；不得跳过/删除/弱化检查。同源权限和 SQL 隔离测试是实际安全证据，前端按钮隐藏不是。

生成和浏览器验收串行，避免 Vite 热更新干扰。普通 Playwright 测试资产与 CI 独立于 MCP；失败保留退出码、screenshot、Trace 和 console/network。已配置、本地通过、远程 CI 通过分开报告。

编排任务先读取 [完整示例](orchestration-example.md)、[Schema 路线](agent-generation-plan.md)。流程 Go 源 → generate-workflows → 候选定义结构/语义检查 → Eino 编译 → Gateway 授权 → 真实数据库行为测试。生成 JSON 只用于查看/检查，当前不能从远程注册任意流程。
