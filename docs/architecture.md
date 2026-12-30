# AI-Native 概念架构与运行机制

Horizon 为单仓库、单 Go 服务的能力中心框架：独立业务动作以能力为契约，经 Gateway 执行，Eino 提供持久化流程和 Agent 执行，事件将已提交事实与后续 AI 行为连接起来。图展示当前框架结构，不表示所有业务模块已完成同等程度的接入。

![系统概念架构：功能模块与层级](assets/horizon-system-architecture.svg)

[打开 SVG 原图](assets/horizon-system-architecture.svg)：按交互接入、应用呈现、智能编排、能力契约与执行、平台共享服务、数据事件与记忆、基础设施七层组织功能模块。安全治理、插件扩展与工程保障作为跨层支撑。该图是职责视图，不表示请求执行顺序；以下章节单独解释实际调用机制。

## 1. 概念职责：任务组织在上，能力执行在下

概念主线与 README 保持一致：**交互与触发 → 任务与编排 → Gateway → 能力体系 → 业务执行 → 业务事实与运行记忆 → 事件反馈**。简单动作可直达 Gateway，不强制经过编排。

- 任务与编排层使用 Eino Workflow、Graph、ADK，分别组织业务主干、局部循环与受限决策。
- 工作台与助手先从 Gateway 取得当前授权目录，再按[页面语义和任务意图加载工具](agent-capability-discovery.md)。模型可以在授权范围内继续搜索，个人远程 MCP 保留完整的授权目录。
- Capability Orchestration Center 管理能力版本的 Execution Plan 与 Binding，复用 Registry 契约、Gateway 管理入口和现有 Eino 引擎；运行时由 Gateway 解析并固定方案，不要求每次调用先访问管理页面。
- Gateway 是统一执行边界；能力体系在其后展开为模型、注册和触发。模型描述契约，注册使能力可发现并绑定执行者，触发将当前调用关联到已注册动作。
- Entity 与 Schema 是这套能力语言的核心：实体声明对象字段、关系与状态，Schema 描述能力输入输出和流程结构。实体需要对照迁移校验，操作参数按具体动作投影；结构校验不替代权限与业务规则。README 的关系图、任务闭环、调用时序和审核分支图分别解释这些概念如何协作。
- 业务执行产生结果，持久化保存业务事实和恢复状态；事件异步驱动后续 Agent 或专用业务路径。
- 编码 Skills、Schema、知识上下文和验证是横向支撑，不作为每次用户访问必须顺序经过的阶段。

图中编排位于 Gateway 上方是职责组织关系，不是鉴权顺序。流程启动本身是一项能力，仍先经 Gateway 受理；之后 Workflow 节点、Graph 调用和 ADK 业务工具每次再经 Gateway。模型和注册也不是运行时每次重新创建。以下展开实际调用顺序，避免把概念图理解成新的执行入口。

## 2. 从一次访问展开流程

主线为：**访问与触发入口 → Gateway → 能力与契约解析 → 执行分支 → 数据与执行记录 → 返回结果，当前调用结束**。提交后的事件走独立异步分支，再驱动下一轮访问。

能力与契约放在 Gateway 之后，表示访问先进入统一入口，再由 Gateway 使用已注册契约处理和分派。Gateway 并非先完成所有校验再读取契约；源码中先建立身份、检查请求并 Resolve，随后按契约执行权限、Schema、幂等与策略检查。模型声明和启动注册是支撑这次调用的前置工作，不是每次请求都会执行的步骤。

```mermaid
flowchart TD
    ACCESS[访问入口：页面 / 助手工具 / MCP / 事件 / 流程节点] --> GW[进入 Capability Gateway：可信身份与调用上下文]
    subgraph CONTRACT[能力与契约：Gateway 内部使用的三条子流程]
        MODEL[能力模型：Definition / Schema / 元数据]
        REG[能力注册：Entries / 启动校验 / Handler 绑定]
        RESOLVE[能力触发解析：名称 + 版本 + 输入 + 来源]
        MODEL -. 代码声明到启动装配 .-> REG
        REG -. 运行时查找已注册契约 .-> RESOLVE
    end
    GW --> RESOLVE
    RESOLVE --> CHECK[Gateway 按契约准入：权限 / Schema / 幂等 / 风险策略]
    CHECK -->|拒绝| ERROR[稳定错误 / 不执行业务]
    CHECK -->|需确认| WAIT[保存待审批 / 返回确认状态]
    CHECK -->|允许| SELECT[解析并固定 Execution Plan / Binding]
    CENTER[Capability Orchestration Center：方案版本 / 发布 / 绑定 / 回滚] -. 管理能力经 Gateway 维护方案 .-> GW
    SELECT --> DISPATCH[按 Direct / Workflow / Graph 方案分派执行]
    WAIT -. 人工决定后重建身份与重新授权 .-> GW
    DISPATCH --> ATOM[原子能力：领域规则 / 数据范围 / 查询或事务写]
    DISPATCH --> COMPOSE[同步组合：Go Executor]
    DISPATCH --> ORCH[Eino Workflow：受理 / 依赖 / 暂停恢复]
    COMPOSE -->|子能力| GW
    ORCH -->|普通节点| GW
    ORCH --> GRAPH[Graph：有界循环 / 只读重试]
    ORCH --> AGENT[ADK：受限工具决策]
    GRAPH -->|能力调用| GW
    AGENT -->|业务工具| GW
    ATOM --> DB[读取或提交业务数据 / 按实际事务保存结果]
    DB --> RESULT[Gateway 返回：成功 / 失败 / 已受理 / 待审批]
    ORCH -. 受理返回 runId .-> RESULT
    ERROR --> END[原接入方接收结果 / 当前请求结束]
    WAIT --> END
    RESULT --> END
    CHECK -. 调用 / 审批 / 审计记录 .-> LOG[(PostgreSQL 执行记录)]
    ORCH -. ai_runs / 加密检查点 .-> LOG
    DB -->|仅成功写入的事务路径| OUTBOX[业务事实 Outbox]
    OUTBOX -. 提交后异步 .-> HUB[Relay 持久化 / Event Hub 异步分发]
    HUB --> TRIGGER[AI Trigger：去重 / 深度 / 身份重建]
    TRIGGER --> NEXT[通用 Agent 或专用业务路径]
    NEXT --> GW
```

[Gateway](../foundation/kernel/capability/gateway/execute.go) 在 Direct 的事务型执行路径中共同提交幂等占位、业务写入、Outbox 和成功回执。处理器失败时回滚业务保存点并记录失败。自行提交的服务与外部系统仍有独立的提交窗口。Relay 持久化事件并更新发布状态后才通知进程内订阅者，消费进度和后续 AI 任务状态另行跟踪。

## 3. 每一层包含哪些子流程

表中 `kernel/`、`system/`、`runtime/`、`ai/` 与 `integrations/` 均相对 `foundation/`，应用与 Web 路径相对仓库根。

| 流程层 | 子流程与职责 | 当前代码位置 |
|---|---|---|
| 01 访问与触发入口 | 页面/SDK、助手工具、远程 MCP、页面 WebMCP、事件与流程节点将意图转成能力请求；传输层不复制业务逻辑。 | `apps/web/src/features`、`runtime/transport`、`integrations/mcp` |
| 02 Gateway 统一入口 | 建立可信身份与调用链；使用契约完成权限、Schema、幂等、风险策略；允许则分派，拒绝则结束，需确认则持久化后返回。 | `kernel/capability/gateway`、`system/identity`、`policy`、`approval` |
| 03 能力模型 | 声明名称/版本、输入输出、权限/风险、幂等、成功事件和日志白名单；关联实体与编排元数据。属于设计/代码声明过程。 | `contracts`、模块 `Definition`、`entity_*.go` |
| 03 能力注册 | 模块 `Entries()` 汇总定义与 Handler，经共享装配、启动校验和 Registry 注册，形成可发现目录。属于启动过程。 | 模块 `Entries()`、`runtime/app/capabilities.go`、`registry` |
| 03 能力触发解析 | Gateway 用请求名称/版本定位已注册契约，校验输入和执行政策后取得分派结果；不重新注册，也不直接绕过 Gateway 调 Handler。 | `Gateway.Invoke`、`Registry.Resolve`、工具/事件适配器 |
| 04 执行分支 | 原子能力执行业务约束与 SQL；同步组合经 Gateway 互调；Eino Workflow 管持久化步骤，Graph/ADK 按需承接循环与工具决策，节点仍回到 Gateway。 | `system/*`、`applications/*`、`integrations/*`、`system/identity`、`kernel/workflow`、`ai/{harness,tools}` |
| 05 数据与执行记录 | 原子能力读写业务数据；调用治理保存调用/审批/审计；AI/编排保存独立运行和加密恢复状态。不同记录由对应执行者维护，不是组合能力直接访问业务表。 | PostgreSQL、sqlc/pgx、`audit`、`ai_runs`、`orch_checkpoints` |
| 06 返回与当前调用结束 | 返回稳定错误、业务结果、待审批或已受理状态。独立流程可返回 runId，自有流程按 invocationId 跟踪；当前请求结束与长期流程完成分别表达，审批/重启后可继续原运行。 | Gateway Result、统一传输信封、SDK / Query / 页面状态 |
| 07 提交后异步分支 | Outbox → Relay → Event Hub → Trigger。核对订阅认领、去重、深度与身份重建。并非所有请求都有事件。 | `kernel/{outbox,eventhub}`、`ai/triggers` |

能力“触发解析”指请求进入能力执行过程；事件“AI Trigger”指已提交事实引起的新行为，两者不是同一个阶段。工具发现只读取允许的目录，也不等于触发了业务执行。

常见路径应分别理解：

- **查询/同步写入**：访问 → Gateway / 契约解析与准入 → 原子或同步组合 → 结果返回，当前请求结束。
- **拒绝**：准入失败 → 稳定错误 → 结束，不执行业务；幂等命中可在执行前返回原结果。
- **风险确认**。保存待审批调用与审批卡后结束当前请求。由服务端核对决定者的权限，再以原申请人和已固定的执行方案继续。拒绝、超时和流程取消会同时关闭对应的等待记录。
- **持久化流程**由工作器运行 Eino，节点回到 Gateway。区分返回 `runId` 的独立流程和返回 `executing`、`invocationId` 的具名能力。受理、等待、恢复、终态分别核实。
- **业务事件**：成功写入后的异步事件 → Trigger → 下一轮调用，与原请求的返回和业务成功状态分开。

工程契约与门禁属于横向支撑：AGENTS/Skills、Goa、SQL、实体和流程 spec 指导并约束上述过程，不作为用户请求必须经过的执行层。Redis 向量检索、文件存储及模型服务也按实际能力需求选择。

`Layer` 与 `Kind` 是不同维度：前者描述原子或编排，后者描述 service/sql/command/external/event 形态。`Reads/Writes` 用于依赖冲突检查，`Effect` 描述副作用，`RetrySafe` 描述重试保证；这些元数据不能替代授权、事务或业务顺序。详见 [ADR 016](decisions/016-capability-taxonomy-and-orchestration.md)。

## 4. 三类执行方式与事务

1. 单个查询或原子动作直接执行能力。新模块写能力用 TxExecutor，将业务数据与 Outbox 放入同一事务。
2. 同步聚合用非事务 Executor，经 Gateway 调多个能力。TxExecutor 内不得再调用 Gateway；多个业务事务不会被组合成全局原子事务。
3. 跨请求等待和恢复使用持久化 Eino Workflow。受理只保存运行意图；节点之后逐个执行与授权。Graph 与 ADK 只按实际需要加入。

旧领域服务自持事务的模块，在业务提交后写入 Outbox 仍是 best effort；架构目标不能掩盖这个窗口。补偿是新的业务动作，也需要权限和审批，不等于数据库回滚。

Gateway 风险确认与业务人工审核分别设计。前者允许执行一个操作；后者包含审核人、对象版本、任务范围、通过/驳回与原因。当前审批恢复桥接不代表已经支持任意业务任务信号。参见 [开发工作流](agent-workflow.md)。

## 5. 数据、身份与可追踪性

- Principal 来自可信会话或经验证的凭证。IAM 决定租户成员及授权，组织、部门与任职由[身份应用](iam-application-boundary.md)管理。调用来源、授权点、数据范围与字段投影分开检查，SQL 约束实际记录范围。
- `cap_invocations` 是业务调用，`cap_approvals` 是操作确认，`ai_runs` 是独立 AI/编排运行头；correlation/causation/depth 连接因果链。AI 失败不得推翻已提交业务事实。
- `orch_checkpoints` 保存加密运行状态、manifest 和回执，恢复前及节点执行前重建原身份。恢复沿用原节点幂等键；取消不回滚已提交动作。
- [Relay](../foundation/kernel/outbox/relay.go)追加 `cap_events` 并标记发布后，由 [Event Hub](../foundation/kernel/eventhub/hub.go) 在进程内异步分发。[Trigger](../foundation/ai/triggers/engine.go)读取策略或认领失败可能结束本次处理。事件持久化和去重不能证明每个消费者都已处理。需要可靠消费时核对该消费者自身的补扫、重试、去重及失败恢复证据，勿从 [Memory 的 SQL](../foundation/db/query/memory.sql)推断其他订阅者具备相同机制。
- 审计仅保存允许字段。TransientResult 可防止调用结果持久化/重放，但模型回答、检查点和事件仍需独立检查敏感材料边界。

## 6. 工程契约与复用

| 唯一事实源 | 作用 | 生成 / 验证 |
|---|---|---|
| Goa `foundation/design` | 会话、系统、公开投影、能力/AI 传输信封 | Goa/OpenAPI/Orval |
| 模块 Definition/Entries | 业务输入输出与执行政策 | Schema 校验、Registry、工具适配；对外允许集另行维护 |
| 部署和模块 SQL、查询 | 物理结构与范围查询 | [空库和升级执行点](database-conventions.md)、sqlc、隔离 PostgreSQL 测试 |
| 模块 entity_*.go | 字段分类、关系与状态语义 | metadata 对照迁移和能力做 E1–E10 校验 |
| `foundation/kernel/workflow/spec` 和插件 Go 定义 | 版本化流程结构与预算 | 流程 JSON Schema、导出示例、workflowcheck、Eino 编译 |

能力优先直接复用、Gateway 组合或兼容扩展，确有缺口才新增。工具适配与部分业务类型仍有手写部分，不把生成路线误写成全部自动生成。[Schema 路线](agent-generation-plan.md)保留阶段结论，当前声明缺口以[实体检查](entity-model.md#12-验证)和实际调用链为准。

前端使用 TanStack Query 管远程状态、React Hook Form + Zod 管表单、TanStack Table 管表格；页面动作使用 capability SDK，文案走 en/zh-CN i18next。共享设置、字典、文件与通知按 [公共能力约定](shared-capabilities.md) 接入。

## 7. 当前能力与待完成项

[按需发现](agent-capability-discovery.md)已接入运行入口。统一[人机协作与任务恢复](agent-task-handoff-design.md)和[端到端任务评测](agent-task-evaluation-design.md)为设计方案。现有审批、浏览器恢复和运行统计的证据范围分别见对应方案。

文章和网盘应用已移除，既有安装、配置和业务数据保留为历史记录。当前应用清单与配置归属见[应用管理与应用配置](application-settings.md)。

框架已提供版本化 Workflow、Graph、ADK、操作审批中断恢复、补偿、流程规格生成和完整生命周期参考；实际装配见[部署注册](../deployment/register.go)和[传输装配](../foundation/runtime/transport/governance.go)。支持这些机制不等于所有业务已使用它们。

[部署注册](../deployment/register.go)汇集已启用插件贡献的 Graph。CLI 列目录、流程校验与运行端从同一装配读取 Graph，固定引用仍须匹配版本和摘要。跨入口核对见[能力发现与执行](security.md#远程-mcp-动态能力目录现行)。

用[项目创建](capability-invocation-walkthrough.md#项目创建的两个版本)追踪已注册的自有流程及旧版入口。

核对各入口时要分清业务能力与会话操作。登录、临时授权和会话快照保留 [IAM 接口](decisions/015-capability-centric-platform.md)。操作审批决定、任务继续和浏览器配对各自验证原身份或会话。账号远程 MCP 使用个人令牌，WebMCP 只提供当前页面声明的工具。不能用一个入口的目录推断另一个入口的操作权限。见[跨入口验证](testing.md#账号远程-mcp)。

[助手知识接口](../foundation/runtime/transport/assistant.go)的列表和入库请求分别经 Gateway 调用 `knowledge.list@1.0.0` 和 `knowledge.create@1.0.0`。[Goa 路由](../foundation/design/assistant.go)保留 40,000 字符的正文上限，[创建能力](../foundation/ai/knowledge/management.go)允许 100,000 字符。需要跨请求重试时传入相同的 `Idempotency-Key`。省略该头时使用本次请求的关联标识，不能据此合并不同请求。

当前不提供远程任意流程上传/发布、通用可视化设计器、任意 SQL/命令执行器或 exactly-once 保证。业务人工任务与外部信号仍须逐项验证或扩展；条件分支与结构化 ADK 输出已由 `when` / `agent.output` 支持，不能仅按目标图宣称其余能力。

## 8. 验证与运维边界

`./horizon-cli ci-fast` 无浏览器但包含[生成写入](development-rules.md#执行检查)。SQL 和权限改动加真实隔离 PostgreSQL 验证，`test-security` 已包含集成。远程工作流仅由用户手动触发。执行时机和浏览器授权见[测试矩阵](testing.md#浏览器执行范围)。

模型、原生客户端、浏览器与远程 CI 验收分别记录。本地启动及手动流程按钮见 [README](../README.md)，实现细节见 [编排方案](orchestration-plan.md)、[安全约定](security.md) 和 [测试矩阵](testing.md)。

## Capability Orchestration Center：能力编排中心

Gateway 在身份、契约、幂等及策略检查后解析执行方案：优先当前租户绑定，无覆盖时用[能力版本默认方案](../foundation/kernel/capability/contracts/execution_plan.go)，普通处理器为 Direct V1，自有流程为 Workflow V1。调用与审批受理将方案身份与调用记录同时写入；审批恢复读取固定记录并重建原申请人权限。`kernel/executionplan` 负责持久化解析，`system/executionplans` 贡献管理能力，不替换现有 Registry、Gateway 或 Workflow。当前支持 Direct、注册引用的 Workflow 与兼容只读 Graph；Workflow 受理在同一事务写调用与固定运行记录，先返回 executing，最终只投影成功 Native 的业务结果。Native/Pinned 节点仍走完整 Gateway，Graph 通过固定引用接入 Eino 的有界模型纠错子图，只读工具经 Gateway 固定 Direct 版本；独立 Graph Plan 仅替换契约完全一致的只读能力，复用同一持久化队列和预算检查点。详见 [实施记录](capability-flexible-orchestration-implementation.md)。

能力编排中心的控制面由 `system/executionplans` 的管理能力和 `features/execution-plans` 工作台组成，`kernel/executionplan` 管理持久化与解析。方案与绑定存储在 `cap_execution_plans` / `cap_execution_bindings`，变更历史和 `cap_execution_records` 连接版本选择与实际 invocation/run。默认方案按能力版本派生。替代方案从已注册 Go Workflow/Graph 引用创建，校验、发布、绑定分别执行。Binding 使用 revision 比较更新，已受理调用不受后续切换影响。

入口在业务能力目录下，支持版本管理、远程引用搜索、编译图、本地草图、结构预检、版本比较、历史及本人实际节点事件。结构预检无业务或模型执行，不能证明真实流程成功；在线完整 DSL 保存、业务模拟/单步执行、灰度和更多作用域尚未提供。所有管理能力由 Gateway 检查目标及节点权限、租户和本人范围，按风险决定审批。开发时如何从业务用例形成能力、方案及绑定，见 [开发闭环](agent-workflow.md#能力与执行方案开发闭环)。
