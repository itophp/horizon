# Agent 任务与工具矩阵

先读[根规则](../AGENTS.md)和目标文件沿途的 AGENTS.md。按实际改动选下表的一行或几行。业务功能从 [baseline-feature-development](../.agents/skills/baseline-feature-development/SKILL.md) 进入，文案、排障、规则维护和单层修复可直接进入对应专项。已确认的需求沿用，新增业务决定和受限操作按[决策与授权](../AGENTS.md#决策与授权)办理。

成员固有能力按 [ADR 019](decisions/019-capability-permissions.md) 逐版本声明。核对 CLI 的 `Authorization`、插件权限引用、基身份准入和 Runtime 投影。角色授权编辑器只处理受权能力。变更后运行 `test-security`，验证无角色的有效成员、失效成员、权限撤销与匿名入口。

## 根据任务选择

[agent-policy.json](agent-policy.json) 的 `tasks` 登记候选 Skill、规则、工具和门禁。`gates` 映射 CLI 命令名，不携带执行参数或授权。按[测试矩阵](testing.md)决定时机和参数，`e2e-changed` 只用于 `--dry-run` 映射。`generated` 和 `fast` 会重新生成文件，先核对[写入范围](development-rules.md#执行检查)。CLI 行的验证项用于改动命令本身。只读查询无须启停服务。

| 任务 | 重点框架/工具与职责 | 使用的 Skill | 读取的目录规则 | 必要验证 |
|---|---|---|---|---|
| 分析能力、流程、Graph、应用与页面 Schema，管理开发服务 | Horizon CLI 用 `--jsonl` 逐条筛选目录，用 `get` 按版本读取定义，用 `schema` 查类型结构。检测本地环境，管理 Go/Vite 后台热更新，用 `status` 和 `logs` 排障 | baseline-capability-composition、baseline-quality-gates | [本地开发](local-development.md#horizon-cli)、foundation/AGENTS.md | 多版本筛选、字段投影、JSON/JSONL/表格、start/status/stop、热更新、HTTP 就绪、外部进程隔离与日志脱敏 |
| 新功能、业务行为调整 | 先还原入口、角色、状态与副作用，记录复用和缺口 | baseline-feature-development | [应用](../applications/AGENTS.md)、[工作流](agent-workflow.md) | 按影响选下列专项，代码阶段验收跑 `ci-fast` |
| 生成应用骨架、核对动作入口 | `scaffold plan/apply/verify` 分开预览、新目录写入和取证。静态覆盖按固定版本比对独立预期 | baseline-feature-development、baseline-capability-composition、baseline-quality-gates | [脚手架与覆盖检查](ai-native-p1-p2-implementation.md)、[数据库约定](database-conventions.md) | `check-capability-coverage --json`、模板逐文件比对、授权与受限身份分别跑 Web、Agent 和个人 MCP |
| 持久投递和受控设计 | 分清 Outbox、投递、运行和业务回执。核对工作流版本、父版本、作用域、运行身份与校验证据 | baseline-capability-composition、baseline-security、baseline-application-runtime | [本地验证](ai-native-p1-p2-implementation.md)、[安全边界](security.md) | `test-security` 验证故障恢复和候选审阅。独立运行设计评测和原任务回归 |
| 独立动作、能力复用、审批或事件 | 版本、Gateway、事务、Outbox 与消费者 | baseline-capability-composition，涉及权限加 baseline-security | [能力拆分](capability-composition.md)、[调用实例](capability-invocation-walkthrough.md) | [人与 AI 同权测试](testing.md#人与-ai-同权测试)核对真实目录、授权、数据范围、撤权及原审批。分别验证并发幂等、业务回执、发布、消费和任务终态 |
| Agent 工具发现、交接与评测 | 核对注册目录、本次授权、本轮加载、原身份办理和逐项回执 | baseline-capability-composition、baseline-security、baseline-quality-gates | [按需发现](agent-capability-discovery.md)、[任务恢复](agent-task-handoff-design.md)、[本地多 Agent 协作](agent-teams.md)、[端到端评测](agent-task-evaluation-design.md) | [发现测试](testing.md#agent-按需发现)核对中文召回、猜名、撤销、恢复、模型载荷与个人 MCP 完整目录。`ai-task-eval` 核验合成任务、审批、重放与配对证据 |
| Workflow、Graph、ADK、执行方案 | 默认执行、节点依赖、等待、恢复、版本与 Binding | baseline-capability-composition | [执行方式](agent-workflow.md#能力与执行方案开发闭环)、[编排](orchestration-plan.md) | `check-workflows`、生成一致性、真实引擎的失败与恢复 |
| 应用、菜单、Runtime 页面、徽标 | 查插件贡献、页面绑定和安装快照，区分代码与在线配置 | baseline-application-runtime | [应用标准](application-feature-standards.md)、[Runtime](application-runtime-development.md) | 配置按候选、差异、隔离预览、授权发布及生效分开验。徽标另查 `check-badge-providers` |
| 移动端入口、业务页面与触控交互 | 通过 ApplicationRuntime 对齐 PC 端业务逻辑，按移动场景独立设计界面 | baseline-application-runtime、baseline-ui-design、baseline-web-development、baseline-internationalization | [移动端](../apps/mobile/AGENTS.md) 及同目录 `UI.md` | 用 `pnpm --filter @baseline/mobile` 定向验收，按影响核对权限、校验、动作参数、业务结果及触控体验 |
| 布局、视觉、可访问性 | 先选[页面模板](page-templates.md)和[组件](ui-component-guidelines.md) | baseline-ui-design | [Web](../apps/web/AGENTS.md)、[设计系统](design-system.md) | 按改动范围验几何、长文本、键盘和状态。实景受[浏览器执行范围](testing.md#浏览器执行范围)约束 |
| React 路由、组件、表单、表格、请求 | Router、TanStack Query/Table、shadcn、RHF、Zod、SDK | baseline-web-development | [Web](../apps/web/AGENTS.md)，改原语再读 [UI](../apps/web/src/components/ui/AGENTS.md) | 相关 Vitest、真实请求与错误反馈、类型 |
| 文案、翻译、格式化 | 找到插件或共享命名空间，核对 i18next、Intl | baseline-internationalization | [i18n](../apps/web/src/i18n/AGENTS.md) | 两种语言键、变量、格式及相关显示 |
| IAM、授权、审计和敏感字段 | 可信 Principal、授权点、调用来源、资源范围 | baseline-security | [身份边界](iam-application-boundary.md)、[授权决策](decisions/019-capability-permissions.md) | 允许、拒绝、跨租户、撤销、投影。`test-security` 已含集成 |
| MCP 接口或工具 | 区分账号远程入口、出站连接与页面桥接。用 [horizon-app](mcp-operations.md#horizon-app) 查看远程账号可调用版本和本凭证回执 | baseline-security、baseline-quality-gates | [安全](security.md)、[操作](mcp-operations.md)、[互通证据](mcp-verification.md) | [对照三个入口](testing.md#账号远程-mcp)的版本、参数和真实调用，另查猜测调用、专用凭据范围、撤销和客户端接入 |
| 设置、字典、附件、通知、业务邮箱 | [应用配置](application-settings.md)由插件声明，平台公共设置、受控服务和已有消费者按归属复用 | baseline-shared-capabilities | [共享能力](shared-capabilities.md) | 生效、版本、历史引用、真实来源和目标范围 |
| 明确涉及记忆采集、检索、来源、生命周期 | 区分业务事实、经验与模型可见材料 | baseline-memory-integration | [Memory](memory-center-development.md) | 最小投影、去重、撤销、纠正与过期 |
| 表、列、查询、事务、种子或升级 | PostgreSQL、pgx、sqlc，查空库和存量执行点 | baseline-database-change | [数据库约定](database-conventions.md)、[SQL](../foundation/db/AGENTS.md)、[集成](../tests/integration/AGENTS.md) | 隔离库升级、约束、范围、并发与回滚，按输入生成 |
| 实体、关系、能力归属和状态 | 定位声明加载器，核对 SQL 和注册能力 | baseline-entity-model | [实体模型](entity-model.md) | `check-entities` 区分错误、提示与未声明项，补适用负例 |
| Goa 传输 DSL | 仅传输契约用 Goa、OpenAPI、Orval | goa-service-designer | [设计](../foundation/design/AGENTS.md)、[API](api-contracts.md) | 生成一致性、HTTP 成败路径和消费者 |
| 本地初始化、工程脚本、测试、交付 | CLI、Go、Vitest、隔离数据库、Playwright | baseline-quality-gates | [脚本](../scripts/AGENTS.md)、[测试](testing.md) | 按改动验证命令退出码、失败清理或对应行为 |
| 规则、Skill、项目文档 | 清单、元数据、链接、指令链和真实任务 | baseline-quality-gates，维护 Skill 时配合 skill-creator | [文档](AGENTS.md)、[Skill](../.agents/skills/AGENTS.md) | `check-rules`、[场景复核](testing.md#规则场景复核)和适用的作者校验 |

## 定位实际入口

本地开发使用 [`./horizon-cli start`](local-development.md#管理开发服务) 在后台启动热更新。核对浏览器实际版本时区分 CLI 离线定义、租户发布指针和本地开发摘要。验证重载时覆盖编译失败后旧服务可用、修复后新进程就绪、前端刷新和 `stop` 清理。

- [部署装配](builtin-plugins.md)决定编译候选。以 `applications/projects/plugin.go`、`runtime_v3.go` 和 Web 的 `features/projects/plugin.tsx` 追踪已注册应用。租户实际页面还需核对安装、发布快照和当前授权。
- 模板、条件路由、发起与单据同步查[审批中心规则](../applications/approval/AGENTS.md)。连接、企微控件映射与签名回调查[企业微信规则](../applications/wecom/AGENTS.md)。跨应用排查从[渠道接口](../applications/approval/port/channel.go)和[部署装配](../deployment/register.go)追踪调用。
- 登录、Credential、租户成员与授权查 `foundation/system/identity/`。组织资料、部门及任职查 `applications/identity/`，业务任职不参与 IAM 登录。授权以具体动作的 `Authority()` 为准，策略组保留在声明及治理场景。
- 能力、页面、HTTP、SQL 和流程各有源文件。变更前确认生成器实际覆盖的领域和手写适配。shadcn 组件源码可维护，Goa、sqlc、Orval 等输出从源生成。前端显示和工具发现都无法代替服务端检查。
- 本地验证应能独立运行。只在任务需要、环境可用且已获相应授权时使用 MCP、真实模型或外部客户端。没有业务需求时不新增接入。

## 规则如何被发现

OpenAI 官方说明：AGENTS 按根到当前目录组合；从根启动不等于所有子目录规则已载入，所以根规则要求改文件前主动读取沿途规则。[AGENTS.md 官方说明](https://learn.chatgpt.com/docs/agent-configuration/agents-md)。

项目 Skill 放在 `.agents/skills`，元数据用于发现，详细内容按触发加载；也可显式 `$baseline-feature-development`。新增后通常可自动发现；若列表未刷新，重新打开会话。[Skills 官方说明](https://learn.chatgpt.com/docs/build-skills)。

`webskills/` 是安装给业务 MCP 或页面工具客户端的使用指引，按[客户端验证](testing.md#客户端-skill)维护。清单将其列为参考文件，避免作为仓库开发 Skill 触发。

项目不修改用户全局 Codex 配置。换用其他编码 Agent 时，确认其支持的规则/Skill 加载机制；不假定 Markdown 文件名就能自动生效。`check-rules` 验证仓库结构，不能证明某次会话实际加载了哪些指令；会话应说明读取来源。
