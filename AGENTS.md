# 项目长期开发规则（Capability-Centric AI-Native）

**Capability 是系统唯一契约**。React、Agent、Workflow、外部 API 和事件动作共用 Gateway。Outbox 和 Event Hub 驱动 AI Trigger。

```
Business Capability → Business Event → AI Behavior → Business Capability
```

用户最新明确指令优先。

按 [开发与验收规则](docs/development-rules.md)、目录 AGENTS.md 和专项 Skill 实施。

## 工程实现原则
- 禁止过度防御性编程、过度工程化和推测性设计。
- 严格遵循现有架构、类型契约、数据契约和接口契约。
- 契约已经保证的条件，不得进行重复防御性校验。
- 未经明确要求，不得引入 fallback、默认值、兼容层、备用实现或自动降级机制。
- 禁止通过吞噬异常、返回空数据或伪造默认结果掩盖真实错误。
- 对于违反系统不变量的情况，应立即失败并暴露真实原因。
- 重构时应删除已被替代的实现，不得无故保留新旧两套逻辑。
- 不得为尚不存在的业务需求提前设计抽象层、扩展点或配置项。
- 优先复用现有组件，不得重复实现已有能力。
- 不得为了通过测试而弱化业务约束或修改正确的测试断言。
- 在系统边界保留必要的输入校验、权限验证、事务控制和安全保护。
- 以满足实际需求的最小完整实现为目标，而不是追求假设性场景下的全面兼容。
- 新增防御性逻辑必须具有明确的业务依据或技术依据。

## 开始任务与规则发现

1. 检查 Git 和目标模块，保留已有修改。编辑前读根到目标目录沿途的 AGENTS.md。
2. 功能开发先用 [baseline-feature-development](.agents/skills/baseline-feature-development/SKILL.md)，按 [任务矩阵](docs/agent-tooling.md) 选 Skill。README 见 docs/AGENTS.md。
3. 使用锁定版本。增改依赖先核对官方 API、兼容性与许可证，记录于 docs/versions.md / docs/decisions。
4. MCP 暴露按能力契约和安全规则核对读写与授权范围。
5. 分析能力、流程、Graph、应用或页面前，用 `./horizon-cli <类型>` 和 `./horizon-cli <类型> schema [标识@版本]` 核对契约。无二进制时用 `go run ./cmd/horizon-cli`。[类型与用法](docs/local-development.md#horizon-cli)
6. 增改或移除业务规则前，说明需求依据、理由与影响，经需求方明确确认后实施。
7. 限制和校验规则须由开发者主动提出。需求未明确时不得擅自添加。确有必要时，须先说明理由与影响，询问开发者并取得明确授权后再实施。

## 身份应用与 IAM

- [身份应用](applications/AGENTS.md) 位于 `applications/identity/`，管理资料、部门、任职、职责及用户入口（`identity_`）。每个租户自动建立一个组织，组织与部门资料由应用持有。
- IAM 内核位于 `foundation/system/identity/`，为内部应用及 Gateway 提供主体、租户、Credential、认证、授权、审查及审计（`iam_`）。
- 账号切换以空库为基线。初始化、创建、注册和邀请统一使用 IAM 登录账号与租户成员关系，授权通过独立授予。应用的部门归属不参与 IAM 登录或身份选择。浏览器登录和注册由部署配置确定 IAM 租户，登录后直接建立已授权会话。

## 跨目录契约

- 可独立触发的业务动作由所属模块在 `Entries()` 注册一次；页面、API、Agent、Workflow 和事件共用 Gateway。能力之间也只经 Gateway 调用，事务执行器内禁止互调。判据见 [能力拆分与组合](docs/capability-composition.md)。
- 业务入口共用权限和数据范围。工作台与 AI 助手共享能力及外部 MCP 目录。调用来源用于审计、审批和可信协议校验。
- 业务模块维护实体、关系和状态转移。新增表、字段、能力或修改状态须同步声明并运行 `./horizon-cli check-entities`。原子写入与 Outbox 同事务。既有提交后写事件须说明一致性边界。[实体模型](docs/entity-model.md) · [底座规则](foundation/AGENTS.md)
- 服务端以可信身份执行授权和租户、账号范围检查。各入口的审批、幂等与敏感数据保护遵循同一契约。调用、事件和 AI 任务通过关联标识追踪。
- 校验失败须返回具体原因与相关字段或业务条件，所有入口保留原因。[错误契约](docs/development-rules.md#错误契约与验收)
- 改动契约或生成输入后运行 `./horizon-cli generate` 与 `./horizon-cli check-generated`。禁止手改生成物、关闭检查、吞异常、删断言或伪造结果。
- **内核边界与授权**。应用开发不动内核，内核相关业务由插件 manifest/plugin.yaml 的 Schema 声明。`foundation/` 内核文件禁止写入业务名称。应用迁移随 `applications/<module>/migrations/` 由应用安装、升级、卸载流程执行，禁止写入 `foundation/db/migrations/`。**修改 `foundation/` 下任何文件（包括代码、迁移、规则文档和 AGENTS.md）须先获用户明确授权**。详见 [baseline-database-change](.agents/skills/baseline-database-change/SKILL.md)。

## 目录与任务入口

业务逻辑、实体、能力及 Runtime 贡献归属 `applications/<module>/`。

| 目录 | 职责与规则 |
|---|---|
| [foundation/](foundation/AGENTS.md) | Go 底座、运行时装配、身份、能力网关、编排、SQL 与 API 契约 |
| [applications/](applications/AGENTS.md) | 网盘、项目、文章和示例应用 |
| [apps/web/](apps/web/AGENTS.md) | React 前端、Runtime 渲染、SDK 消费与国际化 |
| `internal/repository/dbgen/` | 底座与应用共享的 sqlc 生成代码，输入和验证见 [SQL 规则](foundation/db/AGENTS.md) |
| [scripts/](scripts/AGENTS.md) · [docs/](docs/AGENTS.md) | 工程门禁、自动化脚本和规范文档 |
| [.agents/skills/](.agents/skills/AGENTS.md) | 项目工程 Skills 和维护约定 |

根目录 `go.mod` 的 Go 模块名为 `horizon`。

## 验证与交付

- **E2E 默认暂停。** 浏览器旁证按 `test-e2e-changed --dry-run` 的映射选单个 `./horizon-cli test-e2e <spec>`，报告文件和未覆盖集合。无匹配时记录未覆盖。未指定 spec 的 E2E、`test-e2e-parallel`、默认 `ci` 和远程全量 E2E 均需当轮明确授权。远程 `ci.yml`、`e2e.yml` 仅由用户手动触发。未运行时写“E2E 未执行（按当前指示暂停）”。
- 普通开发累计受影响模块；阶段验收、提交或 PR 前跑一次 `./horizon-cli ci-fast`。触及表结构加 `test-integration`，其余专项按 [测试矩阵](docs/testing.md) 执行。
- 用 `./horizon-cli check-change-scope` 核对交付范围。仅当所选改动已获用户明确授权才传 `--allow-foundation`。[范围选项与规则检查](docs/development-rules.md#执行检查)
- 代码生成与浏览器验收串行，避免生成产物干扰 Vite。不要把缺少数据库/浏览器导致的跳过报告为通过。
- 同一根因连续三轮无解时停止盲改，报告证据与选项。
- 汇报行为和文件变化、框架/Skill、命令和结果、生成与 i18n/安全影响、未执行检查和剩余风险。区分本地与远程 CI。

## Code Review 重点

优先报告跨层契约或权限边界被绕过、生成物与源不一致、缺失负向用例，以及未执行却报告通过的检查。底座实现和数据安全的专项检查见 [底座规则](foundation/AGENTS.md)，前端与国际化见 [Web 规则](apps/web/AGENTS.md)。
