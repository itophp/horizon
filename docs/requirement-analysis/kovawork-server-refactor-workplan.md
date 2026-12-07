# KovaWork 服务端功能重构进当前系统（horizon）——重构工作清单与推进步骤

> 状态：第 7 轮——用户裁决：**知识文档复用现行知识库功能**、映射表 **#14/#16/#17/#18 确认舍弃**、重申**不使用当前 Horizon 项目功能**；§12 方案 D 已更新（仍为执行基线）。
> 本文按 system-requirement-analysis 技能维护；结论标注：已验证（带证据）/ 推断（基于证据）/ 待确认。
> 来源：用户口头需求（2026-11-10），尚未在 KovaWork 建正式需求。

## 0. 需求意图摘要

把 KovaWork（源码 `D:\deepseek-harness`，服务端位于 `kova-server/`）的服务端功能——项目协同（项目/需求/故事/缺陷/计划/模块树）、白板（Drawnix 文档）、知识库、原型托管、测试中心、Agent 协作（技能/预设/MCP/团队）等——重构进当前系统 horizon（`D:\horizon`，Go 能力中枢 + React 前端）。产出物是一份结构化的重构工作清单与推进步骤（现状梳理 → 差距分析 → 重构方案 → 实施计划 → 验证与迁移），本轮不写任何业务代码。

- 角色：架构/开发（执行重构）、产品（确认取舍）、运维（切换与回滚）。
- 成功标准：报告五段齐全（现状/差距/方案/计划/验证），每条现状结论带代码证据，映射结论（复用/适配/新建/舍弃）逐功能可查。
- 明确不做：本轮不改源代码；不执行迁移；不启动浏览器 E2E（按仓库现行指令 E2E 暂停）。
- **范围裁决（2026-11-10 用户指令，详见 §9）**：舍弃 账号/审计/JWT、Agent 团队、云工作区、Web 平台、远程环境与部署、MCP 暴露、远程会话中继/审批、推送通知；**不复用当前系统的项目与成员模块**（协作域自管）。
- 用户已声明：特殊约束（时间窗、必须保留功能、不可变技术栈）后续补充 → 列入开放问题，影响排期与取舍的结论均以「待约束确认」标注。

## 1. 调研方法与证据基线

- 双库只读调研：KovaWork 源 `D:\deepseek-harness`，目标系统 `D:\horizon`；并行派发只读 subagent，事实须带 `路径:行号`。
- 已核对的结构事实（lead 自查）：
  - `D:\horizon\services` 下含 `kernel/ system/ ai/ applications/ integrations/ runtime/ db/ design/ gen/ cmd/ internal/ tests/`；`applications/` 已有 `articles、drive、example、projects`；`system/` 有 `dictionaries、files、governance、identity、memory、notifications、orchestration、settings`；`ai/` 有 `assistant、context、evaluation、harness、knowledge、tools、triggers、workflow`；`integrations/mcp`。（目录列举，2026-11-10）
  - `D:\deepseek-harness\kova-server\src\` 按领域单文件组织：`server.ts、auth.ts、database.ts、migrate.ts、defects.ts、modules-plans.ts、prototypes.ts、requirement-attachments.ts、requirement-dev-plans.ts、requirement-state.ts、test-center.ts、agent-collaboration.ts、project-agent-capabilities.ts、cloud-workspaces.ts、mcp.ts、mcp-tokens.ts、environments.ts、remote-local-sessions.ts、remote-session-relay.ts、web-platform.ts、browser-assets.ts、runtime-result.ts`，另有 `migrations/、mirror-v2/、mcp/、chat-host/、runtime-manager/、web-gateway/、web-portal/`。（目录列举，2026-11-10）
- 市面参考（已检索，来源真实）：
  - Jira Cloud REST v3（issue/workflow 资源模型）：https://developer.atlassian.com/cloud/jira/platform/rest/v3/intro/
  - tldraw（无限画布 SDK，文档即 JSON、可自托管协同）：https://github.com/tldraw/tldraw
  - Outline（Markdown 知识库、实时协同）：https://github.com/outline/outline

## 2. KovaWork 服务端现状梳理（已调研，证据相对 `D:\deepseek-harness`）

### 2.1 技术栈与服务形态（已验证）

- Node 22+ / TypeScript ESM + Fastify v5 + pg（无 ORM，手写 SQL）+ zod + argon2 + ws + MCP SDK（kova-server/package.json:6-28）。
- PostgreSQL 15+；42 个纯 SQL 迁移（`src/migrations/*.sql`），启动按文件名序自动应用（advisory lock + schema history，src/migrate.ts:19-39）。
- 私有 API `src/server.ts`（监听默认 127.0.0.1:4318）；`scripts/server.mjs` 统一拉起 API + Chat Host + Runtime Manager + Web Gateway，公共入口默认 8088；桌面形态经 plugins/business-server 内嵌同一服务（README.md:20-26,82-85）。
- 部署三形态：本地桌面（Electron 内嵌）、单机脚本、云端多进程；kova-cli 为 Rust 管理 CLI。

### 2.2 功能模块清单（服务端全部实现，均为事实）

| 业务域 | 服务端入口 | 核心表（迁移证据） |
| --- | --- | --- |
| 账号/审计/JWT | auth.ts:87-130、server.ts:198-279 | kovawork_users / refresh_tokens / audit_logs（001:1-38） |
| 项目与成员 | server.ts:281-393 | projects / project_members / workspace_bindings（001:40-69） |
| 需求域（树/评审/验证/附件/开发计划/影响面/就绪度） | server.ts:419-772,1299-1367、requirement-state.ts、requirement-attachments.ts、requirement-dev-plans.ts | requirements / remaining_items / acceptance_items / requirement_revisions / requirement_reviews / requirement_members / verifications / requirement_executions(+turns) / requirement_attachments / requirement_dev_plans(+tasks) / status_suggestions（001,010,032,035,039,040） |
| 用户故事（澄清→分析→候选→范围→正式需求） | server.ts:858-1210 | user_stories / story_problems / story_questions / story_analyses / story_requirement_candidates / story_requirements / story_executions / story_revisions（011） |
| 缺陷（分析/证据/修复清单/验证/关联/绑定） | defects.ts:94-493 | defects / defect_evidence / defect_analyses / defect_fix_items / defect_verifications / defect_executions(+turns) / defect_revisions / defect_requirements / defect_stories（012,029,040） |
| 功能模块树 + 计划(迭代) + 总览/上卷 | modules-plans.ts:91-493 | modules / plans（034） |
| 白板（Drawnix JSON 文档/patch/修订/绑定） | server.ts:1545-1810 | kovawork_diagrams / diagram_requirements / diagram_node_requirements / diagram_revisions / diagram_executions（005,008） |
| 知识文档（Markdown+快照，个人/项目双域） | server.ts:1854-2040 | knowledge_docs / revisions / executions / blobs（007,009,013） |
| 原型页面（层级/说明/联动需求） | prototypes.ts:101-270 | prototype_groups / prototype_pages / prototype_page_requirements / prototype_revisions / prototype_executions（018,024,033） |
| 测试中心（套件/用例/数据集/环境/计划/批次/runner 租约/提案/缺陷草稿/webhook/导入导出） | test-center.ts（分节行号见子报告） | 023/026/027/028/030 全套 test_* 表 |
| Agent 技能 / MCP 注册 / Agent 预设 | project-agent-capabilities.ts:117-425 | project_skills / project_mcp_servers / project_agent_presets（038） |
| Agent 团队（runs/任务 DAG/提案决策/事件流/租约） | agent-collaboration.ts:148-660 | agent_runs / agent_members / kovawork_tasks / agent_task_dependencies(防环触发器 019:77-99) / agent_handoffs / agent_run_events / agent_run_leases / agent_plan_revisions / agent_command_proposals / agent_activity_events / agent_questions（019,020,014） |
| 普通/计划任务调度 | server.ts:2219-2350 | kovawork_agent_task_schedules / runs |
| 提醒 | server.ts:2041-2143 | reminder_lists / reminders（004） |
| 云工作区（文件/终端/git/协同/租约） | cloud-workspaces.ts:298-953 | cloud_workspaces / git_credentials / cloud_sessions(+events) / workspace_leases / cloud_attachments（014,015） |
| Web 平台（运行时/票据/模型凭证/用量） | web-platform.ts:156-548 | web_sessions / runtime_instances / runtime_tickets / model_credentials / model_quotas / model_usage / workspace_previews（016） |
| 远程环境与部署 | environments.ts:249-732 | environments / environment_projects / environment_previews / environment_deployments（017） |
| MCP 暴露（63 个 kovawork_* 工具=REST 代理）+ Bearer 令牌 | mcp.ts:7-43、mcp/tools.mjs:15-192、mcp-tokens.ts:27-56 | mcp_tokens（037） |
| 远程会话中继/审批 | remote-local-sessions.ts、remote-session-relay.ts:131-149 | — |
| 推送通知 | **未找到**独立通知模块 | — |

### 2.3 数据模型要点（事实）

- 约 100 张表，统一 `kovawork_` 前缀；几乎所有业务主表带 `version`（乐观锁）与 `deleted_at`（软删除）；executions/turns/events 等日志型表无 version。
- 状态枚举全集（存储值即上述大写下划线串）：
  - 需求 status 7 值 + review_status 3 值 + verify_status 3 值 + 验收项 result 3 值（001:79,109；010:10；032:9）。
  - 故事 stage 7 值（011:13）；缺陷 status 11 值 + severity 4 值 + reproducibility 4 值 + 验证 result 4 值 + 证据类型 4 值（012）。
  - 测试：用例 status 3 / case_type 10 / executor_type 5（MANUAL/BROWSER/API/COMMAND/AI，023:89）；批次/run/step 同构 8 值（QUEUED…CANCELLED）；提案 4 值；缺陷草稿 4 值。
  - Agent run 10 值、task 8 值（019）；计划(迭代) 4 值（034:38）；开发计划任务 5 值（039:25）；状态建议 4 值（040:46）。
- 关键关联：requirements.parent_id 自关联 + module_id/plan_id；story_requirements 候选↔正式需求；test_case_links 多态（REQUIREMENT/STORY/PROTOTYPE/DEFECT）；测试 run 批次冻结 target/environment/git 快照（023:191-198）。

### 2.4 关键业务流程（事实，重构必须保留的语义）

1. **需求状态机**：IN_PROGRESS 需 review APPROVED；DONE 需就绪度（验收项全过+无未闭缺陷）；内容变更重置 review/verify；Agent 提终态只登记待确认建议，终态仅人采纳（server.ts:546-569,616-617；requirement-state.ts:15-18,131-148）。
2. **故事流**：分析提交→ANALYSIS_REVIEW（前置：无 OPEN 问题）→通过 REQUIREMENT_DRAFTING→绑定会话提交候选→SCOPE_REVIEW→人工范围确认物化正式需求→READY（server.ts:1024-1156）。
3. **缺陷流**：分析版本追加→修复清单→四态验证记录→关联需求/故事→修订快照；终态人工确认。
4. **测试流**：preflight→Agent 提案 DRAFT→人工 confirm（版本漂移→CONFLICTED）→批次冻结快照→runner claim+lease→逐步骤判定→失败生成缺陷草稿→rerun 幂等。
5. **审批语义四类**：终态建议人工采纳；团队 APPROVE_PLAN/RESULT 显式用户决策；测试提案人工 confirm；skill/mcp/preset 删除依赖宿主侧人工确认 + 乐观锁。
6. **会话-资源绑定**：每域一张 executions 表（session_id UNIQUE），绑定写 executions，反查 sessions/:id/{domain}-binding；团队会话绑定走 SCHEDULER/WRITER 租约。
7. **权限**：单租户；system_role（ADMIN/USER）+ project_role（OWNER/MANAGER/MEMBER/VIEWER）双层；查询 JOIN project_members 强制项目范围，VIEWER 不可写；知识库个人域按 created_by 过滤。

### 2.5 接口与内容格式（事实）

- REST `/api/v1/<资源>`，zod 校验，统一错误码（INVALID_REQUEST/VERSION_CONFLICT/NOT_FOUND），写接口 expectedVersion 乐观锁。
- 鉴权：JWT access 15min + 刷新令牌 30 天轮换；/mcp 走用户绑定 Bearer（可只读）。
- 白板=Drawnix JSON 文档（≤5000 元素，jsonb 整体存储 + 服务端原子 apply-patch）；知识库=Markdown 主载体 + affine 快照双存 + blob 表；原型=仅元数据+html_url（HTML 本体不入库，托管在外部，推断在 prototype-deploy/ 或 DSH web server，未完全确认）；开发计划=content_md + 结构化任务表。

## 3. horizon 现状与能力盘点（基于旧版基线；**新版增量与修订见 §10.0**，证据相对 `D:\horizon`）

### 3.1 架构骨架（事实）

- **Gateway 唯一执行入口**：`services/kernel/capability/gateway/gateway.go:93-181` 固定流水线：身份(98)→权限(124)→Schema(128)→幂等(131-141)→policy.Admit(142)→审批(169-179)→执行；`execute.go:95-110` ExecuteTx 路径业务数据与 cap_outbox 同事务；审批 `gateway.go:324-405`（PrincipalForTask 重建申请人身份 :374、four-eyes 禁自批 :340-342、条件更新/过期冲突）。
- **policy 确定性规则**：`kernel/policy/policy.go:23-57`——人类可直跑 high；自动化（Agent/Workflow/Event/API）high→confirm；critical 对自动化 forbidden、人类 four-eyes。
- **事件**：cap_outbox（00015:40-59，correlation/causation/depth）→ Relay → cap_events → eventhub（at-least-once）；AI Trigger 去重 UNIQUE(tenant,policy,event)（00015:113-143）、depth≤8（gateway.go:36）。
- **实体模型**：`kernel/metadata/validate.go:41-96` E1-E10 校验（列存在/NOT NULL/枚举↔CHECK/FK）；`make check-entities`。
- **传输**：契约源 `services/design/capability.go`——POST `/api/capabilities/{name}/invocations`(148) 是唯一业务写入口；业务模块**不得**自建 REST。
- **装配**：`runtime/app/capabilities.go:26-85` CapabilityModules（Articles/Projects/Plugins/Core/MCP/Orchestration/Documents/Knowledge/Memory），组装于 `transport/governance.go:96-131`。

### 3.2 现有模块与能力（事实）

| 模块 | 能力数 | 覆盖 |
| --- | --- | --- |
| system/identity | 12 | 账号/组织/部门/角色 CRUD |
| system/settings | 12 | 工作区设置/草稿发布/回滚/**计划任务 schedule**/导出 |
| system/dictionaries | 10 | 字典及草稿/覆盖/导入导出 |
| system/files | 5 | 文件列表/驱动/上传/读/删 |
| system/notifications | 11 | 受众/预览/发送/收件箱/投递重试/SMTP 测试 |
| system/memory | 30+ | 个人/项目/实体记忆中心 |
| system/orchestration | 4 | workflow.run/get/cancel/list（LayerOrchestration） |
| applications/projects | 26 | 项目/成员/负责人转移/**计划 plan**/任务/简报，含 status.change 状态机 |
| applications/articles | 9 | 文章 + revision 乐观锁 + 评审发布流 |
| applications/drive | ~20 | 共享空间/分块上传/回收站 |
| integrations/mcp | 8 | 账号级 MCP token（创建/轮换/吊销/审计）+ 能力清单 |
| ai/knowledge | 5 | kb_documents/kb_chunks 检索/重建索引 |
| ai/ 其余 | 非能力 | assistant（/api/assistant/chat）、harness（ai_runs Agent 运行时）、tools（能力→Agent 工具适配 tools.go:37-60）、triggers（事件触发引擎） |

### 3.3 数据与实体机制（事实）

- 现有 57 张迁移表（iam_*、gov_*、cap_*、ai_*、kb_*、mcp_*、articles、projects/project_members/project_plans/project_tasks/project_task_briefs、drive_*、memory_* 等，00001-00026）。
- 实体声明一实体一文件（如 `applications/projects/entity_project.go:7-55`），States + Transitions 绑定能力；`entity_project.go:41-54`（archived 为 Terminal）与 `00024_projects.sql:10` CHECK 对应；project_tasks 同理（00024:69 ↔ entity_project_task.go:50-54）。
- 乐观锁范式：articles.revision bigint DEFAULT 1（00022:9）+ 条件更新 `WHERE … AND revision=$6`（db/query/articles.sql:10-28）；gov_*/memory_* 全线 revision。
- sqlc：`services/db/query/*.sql` → `internal/repository/dbgen`。

### 3.4 身份权限（事实）

多租户：Principal 从 ctx（gateway.go:98）；能力 Permission 声明（如 projects:read/write/admin，projects/module.go:24-28）+ 网关双重检查（gateway.go:124）；cap_approvals pending 唯一（00015:87-108）。

### 3.5 前端（事实）

`apps/web/src/app/router/router.tsx`（/capabilities:86、/ai:95、/articles:96、/drive:98-101、/knowledge:102）；功能页 `src/features/<模块>/`；SDK：Orval 生成 + `src/lib/capabilities.ts:259-280` invoke()（自动幂等键、awaiting_approval→ApiError）；样板页 `features/projects/page.tsx`（TanStack Query+DataTable+EditorDialog+URL 筛选）；i18n en/zh-CN 16 个 locale 文件。

### 3.6 新增业务模块标准路径（事实，重构即按此复制 N 次）

迁移+query → entity_*.go+Entries() → 挂 runtime/app/{capabilities,entities}.go →（可选）plugin.yaml → 前端 features+capabilities.ts+双 locale+router → `make generate`/`check-generated`/`check-entities`/`ci-fast`（触表加 `test-integration`）。

### 3.7 与 KovaWork 功能重叠度结论（事实 + 标注推断）

- ✅ 已有：项目/成员/计划/任务、知识检索（RAG）、文件（gov_files+drive）、通知、MCP token、审批基建（单卡确认+four-eyes）、Agent 运行时与事件触发。
- ❌ 空白（lead 已 grep 复核：全库 `requirement|defect` 仅命中 kernel/contracts.go:19 一行注释）：需求域、用户故事、缺陷、功能模块树、测试管理、白板、原型页面、会话-资源绑定、项目级技能/MCP注册/预设、Agent 团队编排。
- ◐ 近似：project_plans ≈ KovaWork 计划(迭代)（两者状态同为 PLANNED/ACTIVE/COMPLETED/CLOSED，00024 ↔ kova 034:38）；articles 评审流 ≈ 需求评审流的范式样板；kb_documents ≈ 知识库检索层但无文档树/修订/双作用域（推断：需新建文档实体并复用 kb_chunks 做索引）。

## 4. 市面参考（已检索，来源真实）

| 参考系统 | 对应功能 | 关系 | 借鉴点 / 差异点 | 来源 |
| --- | --- | --- | --- | --- |
| Jira Cloud REST v3 | 需求/缺陷工作项 | 可借鉴 | 工作项类型与工作流状态解耦、状态分类（类别）思想；差异：不引入可配置字段系统，状态机固定在实体声明+Transitions | https://developer.atlassian.com/cloud/jira/platform/rest/v3/intro/ |
| tldraw | 白板 | 可借鉴/对照 | 「文档即 JSON」+ 可选自托管实时协同；采纳与 KovaWork 一致的整体 JSON+服务端原子 patch 方案，实时协同列为后续增强而非本次范围 | https://github.com/tldraw/tldraw |
| Outline | 知识库 | 可借鉴 | Markdown 主载体 + 树形层级 + 修订历史 + 协作；印证 KovaWork 知识文档模型可平移，检索层复用 kb_chunks 向量 | https://github.com/outline/outline |

## 5. 差距分析与功能映射（复用 / 适配 / 新建 / 舍弃）

### 5.1 功能映射总表（结论均为基于两份调研证据的推断，标注待确认者除外）

| # | KovaWork 域 | 结论 | horizon 落点与说明 |
| --- | --- | --- | --- |
| 1 | 账号/JWT/审计 | **复用+舍弃** | 复用 identity 与 cap_invocations/gov_audit；**舍弃**自签 JWT/刷新族（horizon 会话体系替代） |
| 2 | 项目与成员 | **直接复用** | applications/projects 已覆盖（§3.2）；角色映射：VIEWER→read、MEMBER→write、MANAGER/OWNER→admin（需映射表，待确认 MANAGER/OWNER 是否需区分） |
| 3 | 计划(迭代) | **适配复用** | project_plans 状态同构；补 goal/start/end 与需求挂接（requirements.plan_id） |
| 4 | 功能模块树 | **新建** | collab 模块新实体（树+rollup 派生读能力） |
| 5 | 需求域全家（树/评审/验证/验收/剩余/附件/开发计划/影响面/就绪度） | **新建（最大块）** | 详见 §6.2；状态建议表用 cap_approvals 替代（见 5.2） |
| 6 | 用户故事 | **新建** | 同上 |
| 7 | 缺陷 | **新建** | 终态人工采纳语义由 policy confirm 原生承载（自动化 Origin 提终态→审批卡） |
| 8 | 白板 | **新建** | JSON 文档+原子 patch（参考：tldraw「文档即 JSON」）；blob 走 drive/files；实时协同**舍弃（后置）** |
| 9 | 知识文档 | **新建+复用** | 文档树/修订/双作用域新建（参考：Outline）；检索复用 ai/knowledge kb_chunks |
| 10 | 原型页面 | **新建** | 元数据+html_url+层级+需求绑定；HTML 托管改走 drive 文件或静态托管（KovaWork 亦只存 URL） |
| 11 | 测试中心 | **新建（第二大块）** | 套件/用例/数据集/环境/命令模板/计划/批次/租约/步骤判定/提案/缺陷草稿全套 |
| 12 | 项目技能/MCP注册/预设 | **新建** | ai/agentassets（暂名）；与 integrations/mcp 账号级 token 对接为项目级注册 |
| 13 | Agent 团队（runs/DAG/提案/租约） | **适配+新建** | 执行底座复用 ai_runs/harness + kernel/workflow；团队计划/任务/租约表按需新建（范围待确认，见开放问题 6） |
| 14 | 普通/计划任务调度 | **适配复用** | settings.schedule + notifications；KovaWork 调度表舍弃 |
| 15 | 提醒 | **适配复用** | notifications（站内/SMTP）+ schedule 组合；reminder 表舍弃 |
| 16 | 云工作区（文件/终端/git/lease） | **舍弃（待确认）** | 桌面沙箱配套；horizon 无此运行时形态。若确需远程工作区须单独立项 |
| 17 | Web 平台（运行时/模型凭证/用量） | **舍弃（待确认）** | horizon ai/harness 已有运行时与模型面；用量计费不在本次范围 |
| 18 | 远程环境与部署 | **舍弃（待确认）** | 独立部署面，与协作域正交 |
| 19 | 远程会话中继/审批代理 | **舍弃** | 桌面形态专属 |
| 20 | chat-host/runtime-manager/web-gateway/web-portal/kova-cli | **舍弃** | 部署形态由 horizon runtime + apps/web 取代 |
| 21 | MCP 工具暴露（63 个 kovawork_* = REST 代理） | **适配** | 能力注册后经 ai/tools(tools.go:37-60)+integrations/mcp 自动暴露；**须建旧工具名→能力名映射表**，存量技能/提示要迁移 |
| 22 | 会话-资源绑定（executions 每域一张） | **新建（轻量）** | ai/conversations 扩展统一 conversation_resource_bindings（泛化多域绑定） |
| 23 | 推送通知（KovaWork 缺失） | **增强** | 需求/缺陷/测试事件→SuccessEvents→outbox→notifications，顺带补齐短板 |

### 5.2 关键语义机制对照（重构必须保真的部分）

| KovaWork 机制 | horizon 等价物 | 差异处理 |
| --- | --- | --- |
| 写接口 expectedVersion 乐观锁 → VERSION_CONFLICT | revision 条件更新（articles 范式 query/articles.sql:10-28） | 同范式直迁；错误码对齐 |
| 终态仅人采纳（status_suggestions 表） | policy：自动化 Origin 调 high+confirm → cap_approvals | **表可省**，用审批卡承载；采纳记录=审批决策记录（待评审确认） |
| 测试提案 confirm（版本漂移→CONFLICTED） | 业务状态 + 审批卡（confirm）+ baseVersion 检查 | CONFLICTED 语义保留在提案状态机 |
| 团队 APPROVE_PLAN/RESULT 显式决策 | cap_approvals 或 kernel/workflow 审排节点 | 按团队域范围确认后定 |
| 单租户 + project_role 双层 | 多租户 tenant_id 全表强制 + Permission 三级 | 迁移须注入 tenant + 账号映射（§6.4） |
| 查询 JOIN project_members 强制范围 | sqlc 查询 + 租户/账号条件 + Gateway 双重检查 | 负向用例必须覆盖越权 |
| 每域 executions 会话绑定 | 新 conversation bindings 表 | 统一一张泛化表替代 N 张 |
| requirement_*_revisions 修订快照 | 保留业务修订表（cap_invocations 只有调用输入，无业务快照视图） | 新建表沿用快照语义 |
| MCP Bearer 只读令牌 | mcp.token.*（含审计） | 直迁语义 |

## 6. 重构方案

### 6.1 目标架构与模块划分（建议，属设计决策待评审）

推荐**方案 B：独立协作模块群 + Gateway 互调**（备选 A：全部并入 applications/projects——缺点模块过大、权限边界混同）：

```text
applications/collab        功能模块树、需求域、用户故事、缺陷、开发计划任务
applications/documents     知识文档树、原型页面元数据
applications/whiteboards   白板文档（大 JSON + 原子 patch）
applications/testing       测试中心
ai/agentassets             项目技能、项目 MCP 注册、Agent 预设、会话资源绑定
复用不动：projects、ai/knowledge、drive/files、notifications、identity、
          integrations/mcp、kernel/workflow、ai/harness、settings/schedule
```

- 跨模块取数一律 `gateway.Invoke`（如 collab 校验成员可见性调 project.get/member.list；documents 检索调 knowledge.search），禁止直连他域 dbgen——符合 AGENTS 架构边界。
- 每个能力完整声明 Definition（Name/Version/Schema/Permission/Risk/Approval/Idempotency/SuccessEvents + Layer/Kind/Reads/Writes/Effect/RetrySafe）；需求/缺陷终态与测试 confirm 类能力定为 Risk=high + Approval=confirm，即由 policy 原生复刻「终态人工采纳」。

### 6.2 数据模型设计（实体域）

B-1 基线：KovaWork 约 100 张 `kovawork_*` 表（§2.2-2.3）；horizon 57 张表（§3.3）。

B-2 新增实体（初稿清单，字段到列级设计在阶段 0 评审定稿；全部带 tenant_id/revision/deleted_at，状态列与 KovaWork 枚举原值一致）：

| 目标实体（表） | 关键字段（含状态列） | 关联 | 对应 KovaWork 表 |
| --- | --- | --- | --- |
| collab_modules | name/parent_id/description/detailed_description/need_count(派生) | parent 自关联；project_id→projects | modules（034） |
| requirements | title/description/implementation_plan/status(7值)/review_status(3值)/verify_status(3值)/priority/module_id/plan_id/parent_id/assignee/developers | parent 自关联、module/plan/project、members | requirements（001,034） |
| requirement_revisions / _reviews / _verifications / _attachments / _dev_plans(+tasks) | 快照/评审/验证(3值)/附件/计划任务(5值) | requirement_id | 同名 kova 表 |
| user_stories(+problems/questions/analyses/candidates) | stage(7值)/review_status/goal/persona | project_id、candidates→requirements | 011 全套 |
| defects(+evidence/analyses/fix_items/verifications/links) | status(11值)/severity(4值)/reproducibility(4值)/verify_result(4值) | module_id、defect_requirements/defect_stories | 012 全套 |
| documents（知识文档） | title/content_md/parent_id/scope(personal/project) | parent 自关联、project | knowledge_docs（007,013） |
| prototype_pages(+groups/links) | title/html_url/page_description/parent_id | requirements | 018,024,033 |
| whiteboards | title/graph(jsonb ≤5000 元素)/diagram_type | requirements/elements | kovawork_diagrams（005,008） |
| test_suites/test_cases(+steps/datasets)/test_environments/command_templates/test_plans | status(3值)/case_type(10值)/executor_type(5值) | links 多态(需求/故事/原型/缺陷) | 023,026-028,030 |
| test_batches/test_runs/test_step_runs/artifacts | 批次/run/step 同构 8 值状态；冻结快照字段 | case/环境/git 快照 | 023 |
| test_proposals / defect_drafts | 提案 4 值 / 草稿 4 值 | base_case+base_version | 026,023 |
| project_skills / project_mcp_servers / project_agent_presets | 同 kova 038 | project | 038 |
| conversation_resource_bindings | session_id/conversation_id/resource_type/resource_id | ai_conversations | 各域 executions（泛化） |
| （agent 团队表，如纳入范围） | run 10 值/task 8 值/租约/事件 seq | member/任务 DAG 防环 | 019,020,014 |

状态域 C-1（枚举原值保留，CHECK + entity States 双侧一致；此处列核心）：

| 实体.字段 | 枚举（存储值=KovaWork 原值） | horizon 承载 |
| --- | --- | --- |
| requirements.status | DRAFT/READY/IN_PROGRESS/BLOCKED/WAITING_ACCEPTANCE/DONE/CANCELLED | CHECK + Transitions 绑定 requirement.* 能力；DONE/CANCELLED 为 Terminal 且能力 Approval=confirm |
| requirements.review_status / verify_status | NOT_REVIEWED/APPROVED/CHANGES_REQUESTED（×2 组） | CHECK + 内容变更重置逻辑在能力内 |
| user_stories.stage | DRAFT/ANALYZING/ANALYSIS_REVIEW/REQUIREMENT_DRAFTING/SCOPE_REVIEW/READY/CANCELLED | CHECK + story.* 能力逐跳绑定 |
| defects.status | NEW/ANALYZING/READY_TO_FIX/FIXING/VERIFYING/WAITING_ACCEPTANCE/RESOLVED/CLOSED/BLOCKED/REOPENED/CANCELLED | 同上；终态 Approval=confirm |
| test_proposals.status | DRAFT/CONFIRMED/DISMISSED/CONFLICTED | CONFLICTED 由 baseVersion 漂移产生 |
| test 批次/run/step | QUEUED/WAITING_FOR_RUNNER/RUNNING/PASSED/FAILED/BLOCKED/TIMED_OUT/CANCELLED | CHECK（运行态不走审批） |

状态域 C-2（跳转链保真要求，重构验收以此逐条对账）：

- 需求：「草稿」由创建产生；内容修订（非追加参考）→ review/verify 重置 NOT_*；READY→IN_PROGRESS 条件 review=APPROVED（评审门）；→DONE 条件验收项全 PASSED 且无未关闭缺陷（就绪度门，server.ts:565-569 语义）；Agent 提终态→审批卡（原 202 建议），人批准才落库；CANCELLED/DONE 为终态。
- 故事：分析提交→ANALYSIS_REVIEW（前置无 OPEN 问题）→通过 REQUIREMENT_DRAFTING→候选提交→SCOPE_REVIEW→人工范围确认物化正式需求（幂等）→READY；拒绝回 ANALYZING。
- 缺陷：NEW→ANALYZING→READY_TO_FIX→FIXING→VERIFYING→WAITING_ACCEPTANCE→RESOLVED/CLOSED；BLOCKED/REOPENED 旁路；终态审批同需求。
- 测试提案：DRAFT→(人 confirm，版本漂移则) CONFIRMED / CONFLICTED；DISMISSED 终态。
- 迭代计划：复用 horizon project_plans 现有链（PLANNED→ACTIVE→COMPLETED→CLOSED，按 horizon 既有 Transitions）。

### 6.3 接口对接方案

1. **人类入口**：apps/web 新增 features/collab、features/documents、features/whiteboards、features/testing（含 i18n en/zh-CN），全部经 `lib/capabilities.ts` invoke 生成的 SDK，禁止裸 fetch。
2. **Agent/MCP 入口**：能力注册后由 ai/tools 与 integrations/mcp 自动暴露为工具；交付「旧 kovawork_* 工具名 → 新能力名」映射表，迁移期双名兼容由 MCP 层别名承担（推断：需在 mcp 工具装配处加别名映射，工作量计入阶段 4）。
3. **旧 REST /api/v1/\*：不保留**（违反唯一写入口边界）；如需只读过渡视图，仅允许在网关侧临时提供并明确下线时间（不推荐）。
4. **事件对接**：需求/缺陷/测试的 SuccessEvents→outbox→eventhub→（a）notifications 提醒（补 KovaWork 短板）；（b）ai triggers 联动（如缺陷 VERIFYING→触发验证助手）。

### 6.4 数据迁移策略

- **一次性全量 ETL**（Go 离线命令，幂等可重放，按依赖序）：iam 映射（kovawork_users→iam_accounts，tenant 注入，邮箱/用户名冲突策略待确认）→ projects→project_members（角色三级映射）→ modules/plans→requirements 树（递归保序）→ stories→defects→documents/whiteboards/prototypes→test_center→agentassets。
- **ID 策略**：保留 UUID 主键防断链；display 序号重新生成；version→revision 原值；deleted_at 原值。
- **对账**：每域行数/状态分布/树闭合/外键悬空 SQL 对账 + 抽样人工核对（比例待定）。
- 增量/双跑：若切换窗口长，需补 CDC 或「旧库只读+重放写入」方案（代价高，默认不做，见开放问题 3）。

### 6.5 交互域总览（目标态，页面级设计在阶段 1-3 各模块实施时细化）

```mermaid
flowchart LR
  P[项目列表（现有）] -->|进入某项目| O[项目总览/模块树（新增）]
  O --> R[需求列表/详情（新增）]
  R -->|评审通过| D[开发计划任务（新增）]
  R -->|提交缺陷| B[缺陷列表/详情（新增）]
  D --> T[测试中心（新增）]
  B --> T
  T -->|失败生成缺陷草稿| B
  R -.验收未过.-> B
  D -->|知识沉淀| K[知识文档（新增）]
  K --> S[知识检索（现有）]
  O --> W[白板/原型（新增）]
  R -->|绑定原型| W
  T -->|通过| O
```

总体流程描述：用户从现有「项目列表」进入项目总览（入口衔接现有 projects 模块与成员可见性）；主线为「模块树 → 需求详情（评审门/验收门）→ 开发计划任务 → 测试中心 → 验收回到项目总览」，需求 DONE 由就绪度门（验收项全过+无未闭缺陷）守住，回到总览刷新上卷统计（终点回衔）；分支一：任何阶段提交缺陷进缺陷流，验证记录四态回写，RESOLVED 后需求就绪度自动重算；分支二：测试失败可一键生成缺陷草稿并物化为正式缺陷，形成「测试→缺陷→修复→重测」闭环；分支三：需求可绑定白板/原型/知识文档，知识文档沉淀后进入现有 /knowledge 检索（回衔现有能力）；异常路径：乐观锁冲突停在原页可重试、越权 403、终态操作进入审批卡等待人工批准，均不清空已填数据；新旧边界：项目/成员/计划/任务/文件/通知/检索完全复用现有页面，需求/故事/缺陷/测试/白板/知识文档/原型为新增 features，挂现有路由与导航。工作项模型（工作项类型与工作流状态解耦）参考 Jira；白板采用整体 JSON+原子 patch（参考 tldraw，实时协同后置）；知识文档 Markdown+树+修订（参考 Outline）。

## 7. 实施计划（阶段、工作量、风险）

> 工作量为估算（推断）：按 2 人团队（1 名熟 horizon 的 Go 后端 + 1 名全栈）净人日，含单测/实体校验/i18n，不含全量 E2E 与旧端兼容层。

| 阶段 | 内容与退出标准 | 涉及目录 | 估算 |
| --- | --- | --- | --- |
| 0 基线与设计定稿 | 本报告评审；约束确认（开放问题 1-6）；表结构列级设计+状态机映射评审；工具名映射表；迁移 PoC（1 张表全链路） | docs、db/migrations 草案 | 8-12 人日 |
| 1 协作核心 | collab 模块：模块树/需求域（状态机+评审+验收+附件+开发计划）/缺陷域；`check-entities`+`ci-fast`+`test-integration` 过；负向用例（越权/冲突/终态审批）齐 | applications/collab、db、features/collab | 35-45 人日 |
| 2 内容域 | 故事流；documents（知识文档+原型）；whiteboards（patch+绑定） | applications/{collab 擢故事},documents,whiteboards、features | 25-35 人日 |
| 3 测试中心 | 套件/用例/数据集/环境/命令模板/计划/批次/租约/步骤判定/提案/缺陷草稿 | applications/testing、features/testing | 30-40 人日 |
| 4 Agent 资产与联动 | agentassets（技能/MCP注册/预设）+会话绑定+MCP 工具名映射+事件→通知/触发器联动 | ai/agentassets、integrations/mcp | 12-18 人日 |
| 5 迁移与切换 | ETL 命令+对账+双跑只读验证+切换演练+回滚演练 | services/cmd 迁移命令、docs | 15-20 人日 |
| 合计 | | | **125-170 人日** |

风险与应对：

| 风险 | 等级 | 应对 |
| --- | --- | --- |
| 状态机/审批语义在 Gateway 下走样（如终态建议、故事门） | 高 | 阶段 0 状态机映射评审为硬门；每条跳转写负向用例；C-2 清单逐条对账 |
| 多租户注入遗漏/越权 | 高 | 全部查询走 sqlc 模板 + code review 清单（AGENTS Review 重点）+ 越权负向用例 |
| MCP 工具名变更破坏存量 Agent 技能/提示 | 中 | 阶段 0 出映射表；MCP 层别名过渡；迁移脚本扫描存量技能引用 |
| 测试中心租约/并发语义重写偏差 | 中 | 对照 kova claim+lease 代码逐条移植；并发单测 |
| 白板大 JSON 性能（≤5000 元素 jsonb patch） | 中 | 基准测试纳入阶段 2 退出标准；必要时分区/增量 blob |
| 数据迁移 UUID/版本映射与账号冲突 | 中 | 阶段 0 PoC 验证；对账 SQL 先行编写；幂等可重放 |
| 范围蔓延（云工作区/Web 平台等被要求纳入） | 中 | 映射表已标「舍弃（待确认）」，变更须走范围确认 |
| E2E 暂停令下浏览器覆盖不足 | 低 | 按仓库指令只跑对应模块 spec（需授权）并如实报告未覆盖集合 |

## 8. 验证与迁移（功能验证 / 切换 / 回滚）

### 8.1 分层验证

1. 静态与生成：每阶段 `make generate && make check-generated && make check-entities`；提交前 `make ci-fast`；触表加 `make test-integration`。
2. 浏览器（按现行 E2E 暂停令）：仅按 `scripts/e2e-changed.mjs` 映射跑改动模块的单个 spec（需当轮授权），报告选中文件与未覆盖集合。
3. 业务语义验证清单（必须全部脚本化/用例化）：需求评审门与就绪度门、内容变更重置 review/verify、故事 OPEN 问题门与候选物化幂等、缺陷四态验证记录、测试提案版本漂移→CONFLICTED、批次冻结快照、乐观锁冲突返回、自动化提终态→审批卡、人类批准落库、多租户/项目角色越权负向、白板 patch 原子性与 5000 元素上限、kb 检索命中迁移后的文档。
4. 数据对账：行数一致、状态分布一致、需求树闭合、外键悬空=0、附件/blob 可下载、抽样 5% 人工核对字段级一致性。

### 8.2 切换与回滚

- 推荐**策略 C（只读过渡+一次切换）**：旧 KovaWork 置只读 → 全量 ETL → 对账 → 新系统按模块功能开关灰度启用（plugin.yaml/能力启用位）→ 观察 1-2 周 → 旧系统归档下线。期间增量写入需求若有，按 §6.4 重放窗口处理（待确认）。
- 回滚：切换点 DB 快照 + ETL 幂等可重放；触发条件（对账失败/关键流程阻断/严重越权）；动作=关闭新模块功能开关→旧库恢复写→公告回滚；RTO 目标待用户约束确认后定。
- 不推荐长期双写双跑（两套状态机语义漂移代价最高）。

## 9. 方案 B：约束收敛版（执行基线；§5-§8 方案 A 保留作对比）

### 9.0 范围裁定（用户 2026-11-10 明确指令）

**舍弃（不再建设、不迁移）**：账号/审计/JWT（#1）、Agent 团队（#13，含 013/019/020 及 kovawork_tasks 全套）、云工作区（#16，014/015）、Web 平台（#17，016）、远程环境与部署（#18，017）、MCP 暴露（#21：不做 MCP server/Bearer token/63 工具名映射/integrations-mcp 对接）、远程会话中继/审批（#19）、推送通知（#23：不做事件→notifications 接线；KovaWork reminder 默认降级 P2 仅数据层，见开放问题）。

**不复用**：horizon `applications/projects`（含 project_plans）——协作域**自管**项目/成员/角色/迭代。

**平台前提（推断，不可去掉）**：登录仍走 horizon identity/Principal（否则无租户与权限主体）；cap_invocations/gov_audit 由平台自动产生（非建设项）；原子写能力的 SuccessEvents→Outbox 是 AGENTS 强制边界，仍须声明，但**不建通知消费者**。

**默认裁决（小项，2026-11-10 用户确认 MCP 项后更新）**：项目技能/Agent 预设/会话-资源绑定纳入范围；**项目 MCP 注册（project_mcp_servers）舍弃**——能力经 Entries() 注册后自动出现在账号级 /mcp（工具=能力，见 §10.2），不需要项目级 MCP 注册/装配；附件与白板 blob 复用 files/drive；知识检索复用 ai/knowledge kb_chunks；AI 触发联动（如缺陷待验证→触发助手）降为 P2 可选。

### 9.1 目标架构：自包含协作域

```text
applications/collab        自管项目/成员(四角色)/迭代 + 功能模块树 + 需求域 + 用户故事 + 缺陷域 + 开发计划
applications/documents     知识文档树、原型页面元数据
applications/whiteboards   白板文档（JSON + 原子 patch）
applications/testing       测试中心
ai/agentassets             项目技能、Agent 预设、会话资源绑定（无项目 MCP 注册：能力自动暴露于账号级 /mcp）
外部复用（仅平台设施，非业务互依）：identity(Principal/租户)、files/drive(存储)、
          ai/knowledge(检索)、settings.schedule(P2 调度)、kernel 审批卡与 Outbox
```

- **与方案 A 的关键差异**：collab 不再 `gateway.Invoke` 调 projects 取成员可见性——项目/成员表在 collab 域内，可见性校验内聚；现有 `applications/projects` 原样保留互不影响（并存关系见开放问题 9）。
- 角色承载（设计决策）：`collab_project_members.role` 保留 KovaWork 四值 OWNER/MANAGER/MEMBER/VIEWER；能力 Permission 三级映射 VIEWER→read、MEMBER→write、MANAGER/OWNER→admin；OWNER 专属操作（负责人转移/解散项目）在 handler 内按 role 细粒度校验并绑定对应 Transition。
- 估算 collab 域能力约 50 个（项目/成员 ~8、模块树 ~4、迭代 ~5、需求 ~15、故事 ~8、缺陷 ~10），documents ~12、whiteboards ~6、testing ~35、agentassets ~8。

### 9.2 数据模型（方案 B 增量，替代 §6.2 中依赖 projects 的部分）

迁移总规模由 ~100 表缩至 **约 55-60 表**（协作核心 1:1 直迁，无跨 schema 阻抗）。相对 §6.2 的变化：

| 变化 | 内容 |
| --- | --- |
| 新增（因自管） | collab_projects、collab_project_members(role 四值)、collab_plans（迭代，PLANNED/ACTIVE/COMPLETED/CLOSED 原值，替代原「复用 project_plans」） |
| 移除 | agent 团队全套（agent_runs/members/tasks/dependencies/handoffs/events/leases/plan_revisions/command_proposals/activity/questions）、cloud_* 全套、web_sessions/runtime_*/model_*、environments 全套、mcp_tokens、workspace_bindings、status_suggestions（沿用审批卡替代）、reminder（默认，P2 可选恢复） |
| 保留 | requirements 全家、stories 全家、defects 全家、modules、knowledge→documents、prototypes、whiteboards、test_center 全家、project_skills/project_agent_presets（不含 project_mcp_servers）、conversation_resource_bindings（泛化各域 executions） |

实体声明、CHECK 枚举原值、revision 乐观锁、状态机 Transitions 绑定均按 §6.2/§5.2 执行，不再重复；需求/故事/缺陷/提案的跳转链仍以 §6.2 C-2 清单为验收对账基准。

### 9.3 接口对接（收敛版）

1. 人类入口：apps/web 新增独立一级导航「项目协同」（新增入口：现有应用外壳的导航菜单），下挂 collab/documents/whiteboards/testing 四组 features；全部走 capability SDK。
2. Agent 入口：ai/harness → ai/tools(tools.go:37-60) → Gateway 直接调用能力（Eino 工具面，**非 MCP**）；无工具名兼容层工作。
3. 无旧 `/api/v1` 兼容、无 MCP server、无通知接线；事件仍写 Outbox，消费仅留（可选 P2）AI triggers。

### 9.4 数据迁移（收敛版）

- ETL 域缩减为：users→iam_accounts（仅账号映射，做 owner 归属）→ collab 核心五组 1:1 直迁（projects/members/plans/modules/requirements 树/stories/defects）→ documents/whiteboards/prototypes → test_center → agentassets；version→revision、UUID 保留、tenant 注入、deleted_at 保留，同 §6.4。
- 舍弃域数据（云工作区/团队运行/环境等）不迁移，原库归档只读保留备查。

### 9.5 交互域总览（方案 B；页面级设计在各阶段细化）

```mermaid
flowchart LR
  N[应用导航（现有）] -->|新增菜单「项目协同」| P[协作项目列表（新增）]
  P -->|进入项目| O[项目总览/模块树（新增）]
  O --> R[需求列表/详情（新增）]
  R -->|评审通过| D[开发计划任务（新增）]
  R -->|提交缺陷| B[缺陷列表/详情（新增）]
  D --> T[测试中心（新增）]
  B --> T
  T -->|失败生成缺陷草稿| B
  R -.验收未过.-> B
  D -->|知识沉淀| K[知识文档（新增）]
  K --> S[知识检索（现有）]
  O --> W[白板/原型（新增）]
  R -->|绑定原型/白板| W
  T -->|通过| O
```

总体流程描述：用户从现有应用外壳导航进入新增的「项目协同」一级菜单（入口衔接现有导航壳与登录态，不依赖现有项目模块页面）；主线为「协作项目列表 → 项目总览/模块树 → 需求详情（评审门/验收门）→ 开发计划任务 → 测试中心 → 验收回到项目总览刷新上卷」，需求 DONE 仍由就绪度门守住（终点回衔本域总览）；分支一：任何阶段提交缺陷进入缺陷流，验证记录四态回写，RESOLVED 后就绪度自动重算；分支二：测试失败一键生成缺陷草稿物化为正式缺陷，形成「测试→缺陷→修复→重测」闭环；分支三：需求绑定白板/原型/知识文档，知识文档沉淀后进入现有 /knowledge 检索页可检索（回衔唯一现有业务页面）；迭代（collab_plans）在总览页切换，需求列表按迭代过滤；异常路径：乐观锁冲突停留原页可重试、越权 403、终态操作进审批卡等待人工批准，均不清空已填数据；新旧边界：除导航壳/登录/知识检索外全部为新增页面，与现有 projects/drive/articles 页面零耦合。工作项模型参考 Jira（类型与工作流解耦）、白板整体 JSON+原子 patch 参考 tldraw、知识文档 Markdown+树+修订参考 Outline。

### 9.6 实施计划（收敛版；估算口径同 §7）

| 阶段 | 内容与退出标准 | 估算 |
| --- | --- | --- |
| 0 基线与设计定稿 | 范围终确认（开放问题 4 小项）；列级表设计+状态机映射评审；迁移 PoC | 8-12 人日 |
| 1 协作核心（自管） | collab：项目/成员(四角色)/迭代/模块树/需求域/故事/缺陷/开发计划；门禁与负向用例同 §7 | 40-53 人日 |
| 2 内容域 | documents（知识文档+原型）、whiteboards（patch+绑定） | 25-35 人日 |
| 3 测试中心 | 套件/用例/数据集/环境/命令模板/计划/批次/租约/判定/提案/缺陷草稿 | 30-40 人日 |
| 4 Agent 资产 | 技能/预设/会话绑定（无 MCP 面、无通知接线） | 6-10 人日 |
| 5 迁移与切换 | ETL+对账+灰度+回滚演练 | 12-18 人日 |
| **合计** | | **121-168 人日（报 120-165）** |

与方案 A（125-170）总量接近：省掉的集成/兼容工作（MCP 映射、通知接线、团队域）大致被「自管项目/成员/迭代」的新建成本抵消；换来的是**迁移 1:1 直迁更简单**与**KovaWork 四角色语义完整保真**。

风险表在 §7 基础上调整：

| 风险 | 等级 | 应对 |
| --- | --- | --- |
| 双项目体系并存（现有 projects 与协作项目）导致入口/认知混淆 | 高（新增） | 导航命名区分（「项目协同」独立一级菜单）；产品口径在开放问题 9 定夺后写入 i18n 与帮助文案 |
| 四角色→Permission 三级映射漏判（OWNER 专属操作被 MANAGER 执行） | 中（新增） | 角色矩阵进阶段 0 评审；每条 OWNER-only 操作写负向用例 |
| 其余（状态机走样/租户越权/租约并发/白板性能/迁移映射） | 同 §7 | 同 §7 |

### 9.7 验证与切换（收敛版）

同 §8，裁剪：删除 MCP 工具名与通知相关验证项；新增「双项目并存互不可见」验证（协作项目不出现在现有 projects 能力/页面，反之亦然）与「OWNER-only 负向用例」；对账域缩减至 §9.4 所列；切换/回滚策略不变（只读过渡+功能开关+幂等重放）。

## 10. 方案 C：基于 Horizon 最新版的执行基线（2026-11-10，commit a4bdf82）

### 10.0 新版基线增量（相对 §3，全部已验证；协作域建设规则以本节 + 最新 AGENTS 为准）

| 变化 | 事实与证据 |
| --- | --- |
| 新增 `system/applicationruntime`（34 能力） | 四级版本化应用定义（部署 3 位 + 服务端第 4 位）、安装生命周期 11 能力、定义工作流 16 能力（propose→validate/diff/preview→publish，publish/rollback=high+manual-only）、数据面 3 能力（Provider 只绑只读能力、Action 经 Gateway 子调用）；设计 Agent（/applications/design）只能提案不能发布；表 00027/00028（快照/版本不可变触发器）；前端渲染器 49 文件 + /apps/<slug> 动态路由已实现；**M3/M4 联合验收未完成**（docs/application-runtime-phase-3-4.md:18-32） |
| 新增 `system/executionplans`（13 能力） | capability@version 的 direct/workflow/graph **版本化实现绑定**，Gateway 每次调用 Resolve（gateway.go:211-218）；不是业务任务清单机制（plan=implementation_ref+contract_hash，无业务步骤/负责人） |
| Gateway 流水线新增两步 | RuntimeReference 新鲜度检查（gateway.go:177-184）+ executionplan.Resolve（gateway.go:211-218）；其余（身份→权限→Schema→幂等→policy→审批→TxExecutor+Outbox）不变 |
| projects 模块 | 现 23 能力：原 22 + 新增 `project.task.assign.batch`（applications/projects/batch.go:15-21，LayerOrchestration 有界批量）；用户已裁决**不复用**，协作域仍自管 |
| Memory Center | 49 能力不变；memory.entity 白名单**仍仅 example_record**（entity_scope.go:26,56-59；db/query/memory.sql:52,113,122）——协作实体接入需改 5 处（P2 可选） |
| 插件机制 | 内置插件唯一装配源 runtime/app/plugins.go:11；projects 为唯一样板（applications/projects/plugin.go:25-36；前端 features/projects/plugin.tsx → apps/web/src/app/plugins/builtins.tsx → registry.ts:29-136，路由/菜单/双语/权限标签编译期校验） |
| 迁移编号 | 00026 → 00030；协作域新表从 **00031** 起 |
| 功能清单漂移 | docs/system-feature-inventory.md（未入库）统计行与源码有出入：projects 实为 23（非 24）、drive 实为 31（非 33），且未收录两个新域——建议重盘（开放问题 10） |

**业务界面三条接入路径**（docs/application-runtime-development.md:9-17）：(a) 硬编码 features/<模块>（最成熟，administration/governance/drive/articles 现状）；(b) 内置插件（编译期可信，projects 样板）；(c) Runtime 版本化应用定义（声明式，runtime-host 动态应用）。官方边界：「普通业务列表、详情、表单和按钮优先复用 Runtime；平台管理页、专用编辑器及复杂视图按实际能力选型」；混合=定义承载通用 + 可信组件/插槽承载复杂区。

### 10.1 范围（完全沿用方案 B 裁决，不变）

舍弃八项（账号/JWT/审计、Agent 团队、云工作区、Web 平台、远程环境与部署、MCP 暴露、远程会话中继/审批、推送通知）；不复用现有 projects（协作域自管项目/成员/角色/迭代）。平台前提同 §9.0。

### 10.2 架构（方案 C 核心变化：前端接入与新增平台能力利用）

后端不变：`applications/{collab,documents,whiteboards,testing}` + `ai/agentassets`，Entries() 全量声明 + Gateway；跨模块 `gateway.Invoke`；角色/状态机/乐观锁同 §9.1-9.2。

**前端改为「内置插件 + 混合插槽」路径（推荐 b+c 混合）**：

1. 每个 application 模块贡献一个 Runtime Application（仿 projects/plugin.go:25-36 经 `r.Applications(...)`，装配走 runtime/app/plugins.go 唯一源；前端 plugin.tsx → builtins.tsx → registry.ts）。
2. 页面分层：普通列表/表单/详情优先声明式定义（PageV2 list/detail/form，Provider 绑只读能力、Action 绑写能力固定版本）；白板画布、测试运行/步骤判定、需求树与 diff 等复杂视图走**可信组件插槽**（混合路径）。
3. 选型理由（推断）：(c) 全声明式动态应用的 M3/M4 联合验收未完成，生产大型域优先编译期可信路径；(b) 与 projects 同路径、有唯一可抄样板；后续可把通用页面渐进迁移为声明式定义（三路径并存，架构不锁定）。
4. **Agent/自动化入口（含 MCP）= 零专项工作**（用户 2026-11-10 确认：不要额外特殊的 MCP）：协作域能力注册进 `Entries()` 后自动可达三条通道——(a) ai/harness Agent 工具适配（ai/tools，Origin=Agent 经 Gateway）；(b) Runtime 贡献导出 AgentTools（applicationruntime/data.go:478-510）；(c) 账号级 `/mcp` 端点：**每个能力定义即注册为 MCP 工具**（`d.ToolName()` 构建工具、经 `s.gateway.Invoke` 执行，integrations/mcp/http.go:95-123），且「远程 MCP 与 AI 助手共享自动化能力发现；每次请求按当前正式权限重建目录，历史固化工具集合不再限制能力」（services/AGENTS.md「远程 MCP 动态能力目录（现行）」段；docs/system-feature-inventory.md §7）。因此：不做旧 kovawork_* 工具名映射、不建项目级 MCP 注册表（project_mcp_servers 舍弃）、不建 MCP Bearer 令牌（沿用 mcp.token.*）。
5. **executionplans 的正确用法**：不承载 KovaWork 开发计划（需求开发计划仍在 collab 新建，见 §9.2）；但协作域关键能力（如需求终态流转）上线后**可选配** workflow/graph 实现绑定（平台已内置，零新建成本，P2 评估）。
6. 建设规则新增引用：services/AGENTS.md 的「内置插件权限目录」「runtime.ts 生成禁手改」「Runtime v2 定义按贡献权限投影、批量经注入 Gateway」「定义存储部署不可覆盖更新」「执行方案管理独立权限/manual-only/绑定 revision 同事务」段落，阶段 0 纳入开发规范清单。

### 10.3 可选增强（P2，待确认）

- **协作实体接入 Memory**：需求/缺陷等加入 memory.entity resourceType 白名单（entity_scope.go:26,56-59 + db/query/memory.sql:52,113,122 共 5 处 + Gateway adapter），获得「项目记忆」对协作对象的覆盖。
- **设计 Agent 提效**：用 /applications/design 为协作域生成声明式页面候选（人工发布），降低阶段 2/3 表单页手写成本。

### 10.4 实施计划（在 §9.6 基础上微调）

| 阶段 | 增量变化 | 估算 |
| --- | --- | --- |
| 0 基线与设计定稿 | 新增：前端接入路径 PoC（用 collab 模块树走内置插件样板全链路：plugin.go→plugins.go→plugin.tsx→registry→菜单/路由/权限标签）；插件化开发规范清单（含 services/AGENTS 新段落） | 10-14 人日 |
| 1 协作核心（自管） | 不变；前端按插件路径交付（声明式表单 + 详情可信组件） | 40-53 人日 |
| 2 内容域 | 白板画布=可信组件插槽；知识文档/原型表单优先声明式 | 25-35 人日 |
| 3 测试中心 | 运行/步骤判定视图=可信组件；套件/用例表单优先声明式 | 30-40 人日 |
| 4 Agent 资产 | 不变 + AgentTools 贡献元数据 | 6-10 人日 |
| 5 迁移与切换 | 不变（新表从 00031 起编号） | 12-18 人日 |
| **合计** | | **123-170 人日（与方案 B 基本持平：插件样板与混合插槽成本 ≈ 声明式表单节省）** |

风险表在 §9.6 基础上调整：

| 风险 | 等级 | 应对 |
| --- | --- | --- |
| 依赖较新的插件/Runtime 渲染设施（projects 单样板、M3/M4 未完成联合验收） | 高（新增） | 阶段 0 强制 PoC；复杂视图一律可信组件不进声明式引擎；若渲染设施不达标，回退 (a) 硬编码 features（三路径并存，不锁死） |
| RuntimeReference 新鲜度导致协作页在能力重发布后失效路径未验证 | 中（新增） | 阶段 1 验证清单加入「能力版本升级→页面失效提示→重载恢复」用例 |
| 双项目体系并存 / 四角色映射漏判 / 状态机走样 / 租户越权 / 租约并发 / 白板性能 / 迁移映射 | 同 §9.6 | 同 §9.6 |

### 10.5 验证（在 §9.7/§8 基础上补充）

- 插件注册：registry.ts 编译期冲突校验通过；菜单/路由/双语/权限标签四项装配断言。
- 声明式页面（如采用）：按 baseline-application-runtime 验证要求——候选校验、差异与只读预览、发布后菜单/页面生效、旧表单失效、资源释放、重启保留。
- RuntimeReference：能力重发布后页面失效与恢复路径用例。
- 其余同 §8/§9.7：门禁命令、业务语义 11 条清单、双项目互不可见、OWNER-only 负向、数据对账、只读过渡+功能开关切换与回滚。

## 12. 方案 D：单一 KovaWork 应用（现行执行基线；2026-11-10 用户指令「做一个总的 KovaWork 应用，不要做散的」）

### 12.0 决策

放弃方案 C 的 4+1 模块拆分，改为**一个模块 `applications/kovawork` 承载全部协作功能**，对用户呈现为**一个「KovaWork」应用**：一个一级菜单、一个内置插件、一套权限目录、一条路由前缀 `/kovawork`、一个 i18n 命名空间。范围裁决更新（2026-11-10 第三次确认）：舍弃八项 + 映射表 **#14 普通/计划任务调度、#16 云工作区、#17 Web 平台、#18 远程环境与部署**（由「待确认」转正式舍弃）；自管项目/成员、MCP 零专项不变；**知识文档整域复用现行知识库（ai/knowledge：knowledge.* 能力 + kb_documents/kb_chunks + 现有 /knowledge 页面），不新建文档实体、不建知识页面**。

### 12.1 模块内结构（一个模块，内部分域；建议，表前缀待确认）

```text
applications/kovawork/
├── module.go / entities.go                # 唯一 Entries()（约 100 能力）与实体汇总（按子包分文件聚合）
├── projects/                              # 自管项目/成员(四角色)/迭代
├── trees/                                 # 功能模块树（+rollup）
├── requirements/                          # 需求域（评审/验收/附件/开发计划/修订/执行绑定）
├── stories/  defects/                     # 用户故事、缺陷
├── prototypes/  whiteboards/              # 原型、白板（知识文档不在此建：复用 ai/knowledge）
├── testing/                               # 测试中心全套
└── agentassets/                           # 技能/预设/会话资源绑定
```

- 表统一 `kw_` 前缀（建议，开放问题 12），迁移从 00031 起；一实体一 `entity_<name>.go`，`make check-entities` 规则不变。
- 能力命名统一前缀 `kovawork.`（如 `kovawork.requirement.create`）；权限一套三极 `kovawork:read/write/admin`（插件权限目录声明一次），四角色映射不变（§9.1）。
- **域内互查走模块自有领域服务直查本模块表**（成员可见性、需求↔缺陷↔测试关联）——协作域内关联密集，统一模块后不再需要跨模块 `gateway.Invoke`，事务边界更简单（对 platform 其他模块仍走 Gateway，规则不破）。
- 前端：一个内置插件贡献「KovaWork」应用，内部子导航＝项目列表 → 项目工作台（模块树/需求/故事/缺陷/测试/白板/原型）；**知识不设新页面**——沉淀与检索直接用现有 knowledge.* 能力与 /knowledge 页面；普通列表表单优先声明式，复杂视图可信组件（同 §10.2）。Agent/MCP 通道同 §10.2-4（零专项）。

### 12.2 与方案 C 的差异与收益

| 维度 | 方案 C（4+1 模块） | 方案 D（单一应用） |
| --- | --- | --- |
| 入口/导航 | 4 组页面 + agentassets | 1 个一级菜单、1 个插件、1 条路由前缀 |
| 跨域调用 | collab↔testing 等需 gateway.Invoke | 域内直查，事务边界简化 |
| 权限目录/装配 | 4 套插件样板 | 1 套（kernel/plugin Registrar 声明一次） |
| 迁移 ETL | 多模块多目标 | 单前缀单模块，1:1 直迁更聚焦 |
| 治理风险 | 无大模块风险 | 需防 god-module：子包边界约定 + Entries 按子包分文件 + Review 清单（能力聚合校验 registry 启动已有，先例 memory 49 能力） |

### 12.3 交互总览（方案 D；入口合并为一个应用）

```mermaid
flowchart LR
  N[应用导航（现有）] -->|一级菜单「KovaWork」（新增）| P[KovaWork 项目列表（新增）]
  P -->|进入项目| H[项目工作台·总览/模块树（新增）]
  H --> R[需求/故事（新增）]
  R -->|评审通过| D[开发计划任务（新增）]
  R -->|提交缺陷| B[缺陷（新增）]
  D --> T[测试中心（新增）]
  B --> T
  T -->|失败生成缺陷草稿| B
  D -->|知识沉淀| S[知识库（现有）]
  H --> W[白板/原型（新增）]
  T -->|验收通过| H
```

总体流程描述：用户从现有应用外壳点击新增的一级菜单「KovaWork」进入应用（唯一新增入口，来源为现有导航壳与登录态，不依赖现有项目模块页面）；主线为「KovaWork 项目列表 → 项目工作台（模块树/总览）→ 需求详情（评审门/验收门）→ 开发计划任务 → 测试中心 → 验收通过回到工作台总览刷新上卷」，需求 DONE 仍由就绪度门守住（终点回衔本应用工作台）；分支一：任何阶段提交缺陷进入缺陷流，验证记录四态回写，RESOLVED 后就绪度自动重算；分支二：测试失败一键生成缺陷草稿物化为正式缺陷，形成「测试→缺陷→修复→重测」闭环；分支三：需求绑定白板/原型；知识沉淀直接经现有 knowledge.* 能力写入现行知识库，在现有 /knowledge 页面检索（回衔现有业务页面，知识检索为唯一跨到现有页面的出口）；所有子域（故事/缺陷/测试/白板/原型）都在同一应用内切换，无跨应用跳转；异常路径：乐观锁冲突停留原页可重试、越权 403、终态操作进审批卡等待人工批准，均不清空已填数据；新旧边界：除导航壳/登录/知识检索外全部为该应用新增页面，与现有 projects/drive/articles 页面零耦合。工作项模型参考 Jira、白板整体 JSON+原子 patch 参考 tldraw（同 §6.5；知识域经复用现行知识库覆盖，Outline 参考不再适用）。

### 12.4 实施计划（阶段为单一模块内的交付批次，划分不变）

| 阶段 | 增量变化（相对 §10.4） | 估算 |
| --- | --- | --- |
| 0 基线与设计定稿 | PoC 改为「KovaWork 应用骨架一次成型」：模块/唯一插件/路由前缀/权限目录/i18n 命名空间/子包边界约定 | 10-14 人日 |
| 1 协作核心 | 落在 kovawork/{projects,trees,requirements,stories,defects} | 38-50 人日 |
| 2 内容域 | kovawork/{prototypes,whiteboards}；知识整域复用现有 knowledge.*（含数据迁移降级，见开放问题 13） | 18-27 人日 |
| 3 测试中心 | kovawork/testing | 30-40 人日 |
| 4 Agent 资产 | kovawork/agentassets（技能/预设/会话绑定） | 5-8 人日 |
| 5 迁移与切换 | 不变（kw_ 前缀 1:1 直迁） | 12-18 人日 |
| **合计** | | **115-160 人日**（较方案 C 省 5-13：插件样板 4→1、域内直查省互调、知识域整块复用） |

风险表在 §10.4 基础上调整：

| 风险 | 等级 | 应对 |
| --- | --- | --- |
| god-module 治理（约 100 能力/约 50-55 表集中一模块） | 中（新增） | 子包边界写进阶段 0 规范；Entries 按子包分文件聚合；Review 清单加「禁止跨子包直调内部函数，走领域服务接口」 |
| 其余（插件/渲染设施较新、RuntimeReference、双项目并存、四角色映射、状态机走样、租户越权、租约并发、白板性能、迁移映射） | 同 §10.4/§9.6 | 同前 |

### 12.5 验证（在 §10.5 基础上补充）

- 单插件装配断言：权限目录仅一套 kovawork:*；/kovawork 全部子路由与菜单可达、双语键集一致（i18n 可按子域拆文件，en/zh-CN 键集合一致规则不变）。
- 子包边界静态检查（可选 lint/约定）：跨子包仅经领域服务接口与 Gateway。
- 其余同 §8/§9.7/§10.5（门禁命令、业务语义 11 条、双项目互不可见、OWNER-only 负向、数据对账、只读过渡+功能开关切换与回滚）。

## 13. 开放问题（2026-11-10 第三次更新）

**已裁决（§9.0/§10.1/§12.0，2026-11-10 累计）**：舍弃八项；不复用现有项目与成员（协作域自管，**重申不使用当前 Horizon 项目功能**）；MCP 无专项工作（能力自动注册到 MCP Server，project_mcp_servers 舍弃）；合并为单一 KovaWork 应用（单模块/单插件/单入口）；**知识文档整域复用现行知识库（ai/knowledge，不新建文档实体与页面）**；映射表 **#14 普通/计划任务调度、#16 云工作区、#17 Web 平台、#18 远程环境与部署正式舍弃**。

**仍待用户拍板：**
1. 时间要求、必须保留的旧功能、不可变更技术栈（影响排期与阶段裁剪）。
2. 旧 Electron 端是否保留（默认不保留，不做旧 /api/v1 兼容层）。
3. 切换窗口能否接受旧系统只读 1-2 周；否则需 CDC 增量方案。
4. §9.0 小项默认裁决（MCP/知识已裁决）：技能/预设/会话绑定纳入；提醒（#15）P2 仅数据层；AI 触发联动 P2；附件/blob 复用 files/drive。
5. **前端接入路径终选**（§10.2 推荐「内置插件+混合插槽」）：认可否？或指定全硬编码 (a) / 全声明式 (c)。
6. P2 可选增强是否纳入：协作实体接入 Memory 白名单；关键能力配 workflow 实现绑定（executionplans）；设计 Agent 生成页面候选。
7. KovaWork 用户→iam_accounts 冲突策略（邮箱对齐失败：人工建号 or 自动映射表）。
8. 原型 HTML 托管选型（drive 文件 vs 独立静态托管）与 blob 存储分层（gov_files vs drive_*）。
9. 现有 horizon projects 模块存续口径（保留他用 / 冻结 / 长期合并进 collab）。
10. docs/system-feature-inventory.md 统计漂移（projects 23 非 24、drive 31 非 33、缺 applicationruntime/executionplans 两域）——是否重盘更新（该文件未入库，归属待确认）。
11. chat-host/mirror-v2 协议补调研（仅当会话绑定迁移需要其语义）。
12. 应用命名与标识（方案 D 新增）：应用显示名沿用「KovaWork」还是另起中文名；能力前缀 `kovawork.`（建议）/表前缀 `kw_`（建议）/路由 `/kovawork`（建议）是否认可。
13. **KovaWork 知识数据迁移降级确认（本轮新增）**：复用现行知识库后，默认仅把各文档 content_md 正文迁入 kb_documents（title 对齐幂等键）；树形层级、修订历史、affine 快照、blob 附件、项目/个人双作用域**不迁**（原库归档只读）。若需保留「项目域知识」语义，后续可经 memory.entity 白名单接入协作实体（P2，见 §10.3）。
