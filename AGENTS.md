# Horizon 项目开发规则

用户最新明确指令优先。独立业务动作以 **Capability** 为统一契约，经 Gateway 执行。Goa 描述传输，Entity 描述业务对象，SQL 定义物理结构，Runtime 描述页面，Workflow 定义流程。按问题找到相应的源。

## 开始任务

1. 检查 Git 状态、目标路径的差异和实际入口，保留已有改动。编辑前读从根到目标目录沿途的 AGENTS.md。功能开发先用 [baseline-feature-development](.agents/skills/baseline-feature-development/SKILL.md)，其他任务按[任务矩阵](docs/agent-tooling.md)选受影响部分。
2. 分析能力、流程、Graph、应用或页面时，先用 `./horizon-cli <类型> --jsonl` 配合 `--search` 或 `--id` 发现候选，按 `get <标识@版本>` 读定义，`schema` 查类型。完整解析对象。二进制缺失或过期时用 `go run ./cmd/horizon-cli`。区分[编译目录](docs/local-development.md#查询开发契约)、租户生效版本和当前调用者权限。
3. 以已确认需求确定目标，以实际装配、代码和测试核实现状。冲突时说明差异。示例、历史实现和计划不能代替当前行为或授权。

## 决策与授权

- 用户已明确决定的规则和范围直接沿用。修复既有契约的偏差时给出依据和回归证据。技术选型由开发者按现有架构完成，避免重复询问。
- 不擅自增删业务规则、限制或校验。未明确的业务语义、权限、数据去留等会改变结果时，先说明需求依据、理由和影响，取得明确确认。仅暂停依赖该决定的部分。
- 前端默认使用 ApplicationRuntime 和已有组件。实施混合页面或完全自定义页面前，须按[页面组合规则](docs/application-feature-standards.md#页面布局与组件)获得用户明确授权。
- **修改 `foundation/` 下任何文件（含生成物、规则文档和 AGENTS.md）须先获用户明确授权。** 应用开发不动内核，不在内核新增业务名称。运行可能写入底座的命令前检查[生成范围](docs/development-rules.md#执行检查)。部署、发布、Binding 切换及对外操作分别核对授权范围。

## 实现与审查

- 复用现有实现，遵循类型、数据和接口契约。做满足需求的最小完整改动，不为假设需求加抽象或配置。保留已声明的默认行为。未经明确要求不新增兜底、默认值、兼容层、备用实现或自动降级。移除旧实现前核查固定引用、存量安装和运行中任务，确认已被替代后清理。
- 同一可信边界内，前置契约已保证且输入未变的条件不重复校验。独立入口、异步恢复及写入时保留必要的授权、校验和事务控制。新增防御逻辑须有明确依据。违反不变量应失败，按[错误契约](docs/development-rules.md#错误契约与验收)传递可公开的具体原因，禁止吞错或伪造成功。
- [业务应用](applications/AGENTS.md)持有业务实现、实体、能力和页面贡献，部署层装配插件。业务表变更归应用，按[数据库约定](docs/database-conventions.md)核对执行链，不写入内核迁移。身份应用维护资料与任职，IAM 管理登录和授权，部门归属不决定登录身份。
- 每个独立动作由所属模块在 `Entries()` 注册一次，能力间只经 Gateway 调用，事务执行器内禁止互调。业务写与 Outbox 同事务，既有提交后写事件路径说明一致性边界。区分事件发布、消费者认领与 AI 任务完成。
- 服务端以可信身份检查[授权点](docs/decisions/019-capability-permissions.md)、租户和资源范围。各入口遵循同一业务授权，另核对调用来源、审批、幂等、审计和敏感字段。工作台与 AI 助手共享能力和外部 MCP 目录，按[实际入口](docs/security.md)核对工具发现、读写和授权范围。审查优先检查越权、跨层绕行、生成漂移及缺失负例。
- 使用锁定版本。增改依赖先核对官方 API、兼容性与许可证，记录于 [版本清单](docs/versions.md) 或相关决策。禁止手改生成物、关闭检查、放宽业务约束或削弱正确断言。
- 应用管理列出所有应用。应用专属配置由插件 `plugin.yaml` 的 `settings` 声明，仅在应用管理维护。系统设置只留平台公共项。

## 验证与交付

按[开发与验收规则](docs/development-rules.md)和[测试矩阵](docs/testing.md)选择验证。新增或变更表、字段、能力、关系或状态时同步实体声明并跑 `check-entities`。契约或生成输入变化时核对授权后跑 `generate` 和 `check-generated`。

纯文档或规则跑 `./horizon-cli check-rules`。代码批次阶段验收、提交或 PR 前执行 `ci-fast` 及相关专项。**E2E 默认暂停**，遵守[浏览器执行范围](docs/testing.md#浏览器执行范围)。远程 CI 由用户手动触发。

交付前用 `./horizon-cli check-change-scope` 核对所选范围。说明行为、文件、采用的框架与 Skill、检查结果、未覆盖项和风险，按影响说明生成、i18n 和安全。区分本地与远程证据，跳过不算通过。同一根因连续三轮无解时停止盲改，报告证据与选项。

[底座](foundation/AGENTS.md) · [Web](apps/web/AGENTS.md) · [脚本](scripts/AGENTS.md) · [文档与 README](docs/AGENTS.md) · [Skill 维护](.agents/skills/AGENTS.md)
