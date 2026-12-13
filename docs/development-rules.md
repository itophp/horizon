# Agent 开发与验收规则

从仓库根的 [AGENTS.md](../AGENTS.md) 开始。根规则管理系统边界和执行权限，目录规则约束具体实现，[任务矩阵](agent-tooling.md) 用来选 Skill，[开发工作流](agent-workflow.md) 提供设计和实现步骤，[测试矩阵](testing.md) 决定检查范围和时机。将本指南交给 Agent 时，同时提供仓库访问权限，使它能读取实际代码和目录规则。

开发应用时同时读取 [应用标准功能开发规范](application-feature-standards.md)，按业务需要落实页面与组件、列表与筛选、详情与表单、关联选择、徽标、导入、AI 和流程规则。

## 开发顺序

1. 用 `git status --short` 和目标路径的 `git diff` 确认工作区及已有修改。编辑前读取根到目标文件父目录沿途的 `AGENTS.md`。功能任务先加载 `baseline-feature-development`，再按任务矩阵加载受影响层。
2. 确定业务对象、操作者、前后状态、失败去向和实际入口。先用 `./horizon-cli <类型> --jsonl` 查询能力、流程、Graph、应用或页面，按需加 `--search`、`--id`、`--fields`。逐行解析完整对象，用 `<类型> get <标识@版本>` 核对对应定义，分析类型结构时再用 `<类型> schema [标识@版本]`。定义变更后重建 CLI 或用 `./scripts/go.sh run ../cmd/horizon-cli` 查询当前源码。运行环境的授权、发布版本和 Binding 仍需单独核对。[CLI 契约查询](local-development.md#查询开发契约)
3. 先决定能力复用、事务边界和授权，再确定是否使用编排及 Runtime。新增业务逻辑放在所属 `applications/<module>/`，以插件声明贡献给平台。任何 `foundation/` 文件变动都须事先获得用户明确授权，生成操作也要计入影响范围。
4. 修改契约的唯一源，按受影响层更新实体、迁移、能力、流程和应用贡献；接通消费者和真实入口。生成产物从源重建，权限、幂等、失败与状态恢复按实际调用链验证。
5. 按下表选择验证。普通迭代累计待验项，高风险或故障先定向验证，阶段验收按批次运行 `ci-fast` 和适用专项。交付前用 `check-change-scope` 审查本批次范围，并记录仍需人工确认的规则。

## 按改动选择规则和证据

| 改动 | 必须遵循的系统规则 | 验证入口和审查证据 |
|---|---|---|
| 应用、插件、内核边界 | 模块持有业务逻辑、能力、实体、Runtime 贡献和迁移。插件 manifest 和 Registrar 提供扩展，部署层聚合，内核保持通用 | `check-change-scope` 查 `foundation/` 路径；`./scripts/go.sh test ../deployment -run '^TestFoundationDoesNotDependOnApplications$'` 查 Go 依赖方向。审查业务声明归属和用户授权。[应用规则](../applications/AGENTS.md) · [内核规则](../foundation/AGENTS.md) · [内置插件](builtin-plugins.md) |
| Capability、事件、AI Trigger | 先复用；独立业务动作由所属模块在 `Entries()` 注册一次。React、API、Agent、MCP、Workflow 和事件动作共享 Gateway、权限和数据范围。能力之间也经 Gateway，原子事务执行器内不调其他能力。原子写入与 Outbox 同事务，既有提交后写事件路径按实际一致性汇报 | `check-entities`、`check-generated` 和对应 Go/集成测试；审查实际入口、成功事件、重放去重、关联标识和触发深度。[能力组合](capability-composition.md) · [能力中心架构](decisions/015-capability-centric-platform.md) |
| 迁移、SQL、实体和状态 | SQL 是物理事实，实体声明描述字段、关系、枚举和状态转移。业务迁移随应用生命周期，查询通过受限范围及事务执行，sqlc 输出由源生成 | `check-entities`、`check-generated`、`test-integration`；用隔离 PostgreSQL 验证迁移、数据范围、约束、并发和回滚。[实体模型](entity-model.md) · [SQL 规则](../foundation/db/AGENTS.md) · [集成测试规则](../tests/integration/AGENTS.md) |
| IAM、权限、敏感字段、MCP | 以可信 Principal 解析授权和租户、账号及资源范围，SQL 强制过滤，审计与响应按白名单投影。部门与任职归身份应用，登录凭证和租户授权归 IAM。工具发现和调用都执行当前授权 | `test-security` 已包含 `test-integration`；按需加 `test-mcp`。测试真实入口的允许、拒绝、跨租户、范围外直接 ID、撤销及审批，审查输出、日志和事件中的敏感字段。[安全规则](security.md) · [身份边界](iam-application-boundary.md) · [MCP 操作](mcp-operations.md) |
| 执行方案、Workflow、Graph、ADK | 简单能力使用默认 Direct；需要持久等待、恢复或图执行时按实际语义选 Eino 方案。节点经 Gateway，运行固定原定义和方案版本。代码注册、方案发布和 Binding 生效分别核对 | `check-workflows`、`check-generated`；需要行为证据时使用真实引擎、隔离数据库和可控模型验证失败、审批、恢复和版本固定。`test-orchestration-example` 验证参考流程。[执行方案开发](agent-workflow.md#能力与执行方案开发闭环) |
| Runtime、React、i18n | 应用页面用 Runtime 声明，流程画布和对话工作区以注册组件实现，登录页沿用认证入口。组件可维护自身样式，页面布局使用 Schema 和公共组件。Provider/Action 复用现有能力，React 使用生成 SDK、TanStack Query 和 shadcn。界面维护 `en` 与 `zh-CN` | 代码跑 `ci-fast` 和相关 Vitest；候选配置校验精确版本、引用、权限和差异，获授权发布后核对生效版本。徽标改动跑 `check-badge-providers`。浏览器按下方规则选单个 spec。[应用标准功能](application-feature-standards.md) · [Runtime 规范](application-runtime-development.md) · [Web 规则](../apps/web/AGENTS.md) |
| 设置、字典、附件、通知、Memory | 业务通过既有共享服务使用设置、选项、文件和通知，继续执行原资源范围。涉及 Memory 时约束采集来源、最小数据投影、作用域和生命周期 | 按实际入口补来源越权、附件访问、撤销或重放测试；Memory 另查去重、纠正、删除和有效期。[共享能力](shared-capabilities.md) · [Memory 规范](memory-center-development.md) |
| API、依赖和生成物 | 传输契约从 Goa DSL 生成 OpenAPI/Orval，查询和模型从 SQL 源生成，能力和 Runtime 规格从注册定义生成。新增或升级依赖先核对官方 API、兼容性、许可证及锁定版本 | `check-generated` 加相关编译和 HTTP 测试；审查源、输出和消费者同批交付。[API 契约](api-contracts.md) · [版本清单](versions.md) |

## 错误契约与验收

- 在发现问题的分支使用稳定的业务错误码或结构化校验原因。字段校验给出公开字段路径和未满足的条件，涉及上下限、格式、关联或状态时说明违反了哪项要求。沿用已有业务校验和授权范围。
- Gateway、嵌套能力、HTTP 错误响应和成功传输中的失败结果均须保留可公开原因。客户端优先使用该原因，同时维护 `zh-CN` 和 `en` 翻译。测试至少用两种不同原因触发同一错误类别，并核对入口实际返回的信息和页面提示。
- 鉴权失败沿用防枚举响应。未知故障应报告发生了哪类故障，并在可用时附排查标识。错误响应和界面只展示已声明可公开的信息，用户提交值、凭证、数据库、驱动及上游原始异常留在对应的安全边界内。
- `check-rules` 在当前工作树检查 Go 与 Web 生产代码，包括未跟踪的新文件。Go AST 检查器禁止裸校验错误，同时核对静态原因的中英文资源；Web ESLint 拒绝不带原因的 `Error("invalid")` 和 `ApiError("invalid", 400)`。业务源码与翻译不得恢复中英文旧提示。动态转发、未知错误的保护及翻译是否准确由失败路径测试和审查核对。

## 执行检查

以下命令从仓库根运行。已有 CLI 缺少新命令时，执行 `./horizon-cli build-cli`；没有本机 CLI 时执行 `go run ./cmd/horizon-cli build-cli`。

```sh
./horizon-cli check-rules
./horizon-cli check-change-scope
./horizon-cli check-change-scope --staged
./horizon-cli check-change-scope --base main
./horizon-cli ci-fast
```

- `check-rules` 运行规则清单、Go 检查器回归和 JS 规则用例。单独核对清单使用 `./horizon-cli check-rule-inventory` 或 `node scripts/check-agent-rules.mjs`，校验 Git 可见规则、Skill YAML、登记文档的本地链接及章节锚点和命令路由。`pnpm rules:check` 执行清单与 JS 用例。
- `check-change-scope` 检查暂存、未暂存及未忽略的新文件；`--staged` 只检查暂存区；`--base <ref>` 检查从目标引用与 `HEAD` 的共同祖先到 `HEAD` 的已提交差异。默认发现任何 `foundation/` 路径即以非零退出，并列出文件。已有明确授权且覆盖所选范围时，可追加 `--allow-foundation` 并在交付说明中注明授权；参数仅声明已有授权。此门禁单独运行，以便使用准确的提交范围。脚本入口为 `node scripts/check-change-scope.mjs`，定向测试为 `node --test scripts/check-change-scope.test.mjs`。
- `ci-fast` 覆盖格式、静态检查、类型、单元和 HTTP 用例、翻译键、生成一致性、实体、流程和构建。`check-generated` 会实际在当前工作树重新生成再对比摘要，`ci-fast` 也会调用它。工作树有他人生成物改动或需要保护原文件时，用包含同一批输入的隔离副本执行。
- SQL、事务、权限、MCP 等专项按上表追加。E2E 默认暂停；需要浏览器旁证时可用 `./horizon-cli test-e2e-changed --dry-run` 查看映射，再运行对应的单个 `./horizon-cli test-e2e <spec>`。无映射则记录未覆盖。全量 E2E 和默认 `ci` 需当轮明确授权。远程工作流由用户手动触发。[测试矩阵](testing.md)

## Agent 交付记录

- **变更范围**　业务结果、目标模块、读取的目录规则和 Skill，说明复用的能力及实际入口。
- **契约及安全**　列出受影响的能力、Schema、生成物、权限范围和 i18n。涉及版本发布或 Binding 时，写明实际状态和验证环境。
- **检查结果**　逐项记录命令、检查范围、通过/失败/未执行及原因。区分本地与远程结果；浏览器未运行时写“E2E 未执行（按当前指示暂停）”。
- **人工核对**　对照 diff 和调用链核实业务归属、Gateway 复用、可信身份、字段投影、事务和授权。自动化证据只覆盖命令实际检查的结构或用例。
