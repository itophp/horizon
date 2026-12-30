# Go 底座规则

继承[根规则与底座写入授权](../AGENTS.md#决策与授权)。本文件中的包路径相对 `foundation/`，工程命令从仓库根运行。按[任务矩阵](../docs/agent-tooling.md)选择涉及的 Skill。

## 目录与依赖

- `kernel/` 提供能力、策略、审批、审计、事件、元数据、Runtime 和编排机制。`system/` 提供平台服务与 IAM，`ai/` 和 `integrations/` 负责智能任务与协议接入。
- `runtime/app/` 消费部署注册，`runtime/transport/` 装配服务与工作线程。入口在仓库根的 `cmd/` 和 `deployment/`。底座不导入应用包或部署装配包，包括测试和间接依赖。见[依赖测试](../deployment/dependencies_test.go)。
- 业务名称、业务权限、设置键、页面和流程由应用贡献，不进内核。扩展遵循[插件声明与装配](../docs/builtin-plugins.md)，不为单个应用增加分支。旧实现不能作为扩大依赖的依据。
- 传输改[Goa DSL](design/AGENTS.md)，数据访问改[SQL 源](db/AGENTS.md)。生成物包括 `gen/`、仓库根的 `internal/repository/dbgen/` 和 `apps/web/src/api/generated/`，禁止手改。`scripts/go.sh` 的工作目录为 `foundation/`。

## 能力与执行

1. `kernel/capability/contracts` 保持独立于存储和传输。按 [ADR 016](../docs/decisions/016-capability-taxonomy-and-orchestration.md) 声明 Layer、依赖、效果及重试保证。校验名称、版本、Schema、执行器、敏感输入输出、授权、幂等、成功事件和日志白名单。目录校验失败应阻止启动。
2. 业务动作由所属模块 `Entries()` 注册，新动作不增加平行业务 HTTP 路由。Gateway 解析固定版本，结合可信身份、来源、字段、权限、幂等与风险策略分派。禁止 Resolve 后直接调用 Handler。既有独立传输入口须单独核对鉴权、输入、事件和审计。
3. 原子写使用 `ExecuteTx`，业务数据与 `cap_outbox` 同事务。自持事务后再写事件的既有路径要说明失败窗口。同步组合通过注入的 Gateway 调用，缺少依赖返回 `unavailable`。嵌套调用继承可信上下文，使用 `OriginCapability`、递增深度和确定性子键。事务内禁止再调 Gateway。见[组合约束](../docs/capability-composition.md)。
4. 业务对象按[实体模型](../docs/entity-model.md)声明。跨实体读写核对 `Entities` 和主实体，状态变化绑定真实动作，后台转移保留可解释的提示。静态检查和数据库行为分别验证。

## 身份、安全与数据访问

- 凭证或会话建立 Principal，认证传输检查 Origin 和 CSRF。客户端的租户、组织、部门、账号或 owner 字段只作为已授权范围内的业务输入。IAM 管主体、租户、凭证、授权和审计，业务归属由身份应用管理。见 [IAM 边界](../docs/iam-application-boundary.md)。
- 身份服务在建立会话、处理请求和启动工作线程前校验插件策略组并绑定能力目录。冲突即失败，注册不授予权限。调用、临时授予、委托与恢复使用同一可信目录。按 [ADR 019](../docs/decisions/019-capability-permissions.md) 核对 `Authority()` 与策略组，未知权限默认拒绝。按[授权上下文](../docs/security.md#临时授权与角色合并)区分多角色允许范围的合并与临时授权中的显式拒绝。
- 授权检查和 SQL 范围同时生效，组织范围内的 ALL 仍限于可信组织。正式与临时授权分开，重建身份时重查当前权限。临时申请与最终批准分开记录，禁止自批、转授临时权限和超出审批人正式范围。
- 遵守[人与 AI 同权](../AGENTS.md#人与-ai-同权)。同一可信身份对同一业务动作共享发现、权限、数据范围和原有业务审批。安全表单只交换凭证，不能按来源缩减业务字段。按[同权测试](../docs/testing.md#人与-ai-同权测试)验证实际目录、直接调用和恢复。
- 审批、来源限制和重放由服务端确定。决策条件更新，重建申请人身份并重新授权，核对重复、过期、跨租户、撤权及已取消的运行。操作风险确认与业务人工审核分别建模。
- 输入、响应、导出和日志按字段投影。调用输入只落 `Loggable` 白名单，审批接口只返回可公开参数。凭证、原始审批正文、敏感数据、隐含推理、SQL 与上游原始异常不得进入对外错误或追踪。按[安全约定](../docs/security.md)验证允许、拒绝、撤销和范围外 ID。
- 配置集中校验，非法安全配置启动失败。请求 ID、结构化日志、有界超时与体积限制沿用现有机制。context 和取消传到数据库，服务关闭有界。缓存变更验证撤销及跨进程失效。

## 流程、事件与 AI

- Go Definition/Step 为流程运行源，`kernel/workflow/spec/` 管通用规格，插件贡献固定版本的流程及图。离线校验不执行或授权。见[执行方案与自有流程](../docs/agent-workflow.md#能力与执行方案开发闭环)。
- 默认方案由执行器派生。替代方案的发布和绑定分开，绑定、历史和 Outbox 同事务。受理时固定方案、调用、运行和检查点，恢复沿用原版本与 invocation。替代流程读取 Native 结果，自有流程按声明映射结果和事件。受理事务不得执行节点。
- Eino 节点继续经过 Gateway。检查点加密并绑定租户、运行和键。节点与恢复前重建原账号及可信绑定，工具固定版本与当前授权取交集。查询、取消按租户和本人隔离，取消撤销未执行审批，已提交动作不自动回滚。
- 事件保留 correlation、causation 和触发深度。区分事件持久化、进程内分发、策略认领及任务终态。按策略和事件去重并检查深度。AI 失败不回写已成功的业务动作。SSE 断开与业务取消分开处理。
- 按改动查[远程 MCP](../docs/security.md#远程-mcp-动态能力目录现行)、[出站 MCP](../docs/security.md#出站-mcp-连接)、[页面工具](../docs/security.md#页面-webmcp)、[Memory](../docs/memory-center-development.md) 和[共享能力](../docs/shared-capabilities.md)。不同入口不可相互借用凭证、权限或调用来源。

## Application Runtime

`kernel/applicationruntime/` 定义协议，`system/applicationruntime/` 管理发布与投影。按[配置生命周期](../docs/application-runtime-database.md)区分部署贡献、安装修订、租户不可变版本和调用者可见范围。基本应用按平台清单与插件托管声明识别，业务应用升级不得覆盖已发布定制。检查新租户模板和存量升级两条路径。

[Runtime 版本策略](../docs/application-runtime-database.md#应用版本策略)检查正式权限，latest 另验升级权限。生命周期用运行修订，配置用不可变四级版本。部署不得覆盖业务定制或草稿。开发摘要仅限交互租户。基本应用由 `base_applications.go` 和插件 `Catalog.Managed` 确定。升级同步迁移新租户 provisioning 模板。system-only 仅限系统账号及事件来源，禁止混用固定父能力的 internal-only 标签。

## 远程 MCP 动态能力目录（现行）

远程 MCP 与 AI 助手共享自动化能力发现；Token 绑定租户、账号和可选身份绑定，每次请求按当前正式权限重建目录，历史固化工具集合不再限制能力。业务调用必须经 Gateway，并保持来源、数据范围、审批和幂等检查；手动和内部专用能力不进入自动化目录。权限变更须覆盖发现、猜测调用和撤权后的拒绝。详见 docs/security.md 和 docs/decisions/011-remote-mcp.md（从仓库根解析）。

## 执行方案管理

`system/executionplans` 遵循 docs/security.md 的权限、审批与隔离规则。绑定、历史及 Outbox 同事务。受理时原子固定调用、运行、检查点和已注册方案，恢复沿用原方案。替代方案取经 Gateway 校验的 Native 结果。Workflow 能力按自身权限受理与复查，按流程声明映射结果与成功事件。事务复用 Queries，禁止跨连接或调用 Gateway。

## 底座评审重点

优先检查 Gateway 绕行、实体与迁移漂移、跨实体能力漏 `Entities`、状态转移漏绑定、缺失租户/账号范围、审批未重建申请人、Outbox 原子性误报、事件缺少去重或深度限制、敏感字段进入 trace/DTO、生成代码手改、源契约与 SDK 漂移以及缺失负向用例。
可信组件由注册契约解释，缓存随注册失效。Provider、创建、编辑和动作分别检查固定版本、授权与字段映射。页面不能扩大能力权限。批量组合核对独立事务、operationId、子幂等键及结果重放。`system-only` 与固定父能力的私有步骤分别校验。
