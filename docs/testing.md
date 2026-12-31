# 测试与质量门禁

## 测试执行节奏

- **普通开发**按风险补测试，累计受影响模块和待验命令。单次回复不构成阶段验收。复现故障、排查编译错误或改认证、授权、数据范围、敏感字段、迁移、事务和契约兼容时，在依赖该行为前先跑最小相关检查。SQL 行为用真实隔离 PostgreSQL，权限测允许和拒绝。
- **纯规则或文档**运行 `./horizon-cli check-rules`，另做[规则场景复核](#规则场景复核)。纯在线配置按下文 Runtime 验证，不触发代码生成。
- **代码批次验收**在用户要求阶段验收、提交或创建 PR 前集中跑一次 `./horizon-cli ci-fast`。SQL、Repository、事务追加 `test-integration`，安全边界追加 `test-security`（已含集成）。先核对[生成写入范围](development-rules.md#执行检查)。完整回归按下文授权范围执行，避免重复跑已包含的步骤。
- **结果复用**记录命令、受验范围、环境、结果和后续修改。只有证据可靠且相关输入未变时才能复用。失败先重跑最小失败集，修复后复验受影响部分。延后验证写明“实现已完成，尚未验证”和待验项。区分执行、复用、失败、跳过及未覆盖风险。

## 人与 AI 同权测试

`TestAIAccessEffectiveDirectory` 按完整版本比较默认和固定目录，业务能力、业务字段和授权结果不得出现单侧差异。协议控制按有限集合单测，不能用快照放行新差异。`TestAIAccessRequiredFieldGrant`、`TestAIAccessResourceScope`、`TestAIAccessSeparateApprover` 验证受限身份的读写、审批、重放及撤权。`TestGatewayCredentialSession` 验证原会话完成重新认证、冻结和恢复、跨会话拒绝、邀请领取及凭证不落库。人事部署还须运行 `TestAIAccessHRSupplementExchange` 和入职、审批及数据隔离用例。

依照[同权验收](development-rules.md#人与-ai-同权验收)，新增、移除或修改能力、来源筛选、数据范围及审批时，按同一身份和同一业务动作比较。

1. `check-rules` 和 `ci-fast` 运行 `go test -count=1 -run '^TestAIAccess' ./deployment`。使用整个部署的注册结果，核对每个版本的授权点、无权限拒绝、实际注册表筛选、受保护字段、审批策略、已发布工具条件和 Go 代码中显式的来源判断。反例验证相同来源声明下添加私有标签仍会被发现。
2. `test-integration` 在隔离 PostgreSQL 运行 `TestAIAccessEffectiveDirectory` 和 `TestAIAccessResourceScope`。先启用测试部署中的目标应用，再比较同一身份经 Gateway、固定版本和 Agent 工具适配器得到的目录及授权结构。真实创建项目，比较成员内外记录、字段、直接 ID、成员移除后的旧工具和无权限账号。另跑 `TestCapabilityChannelParity` 的渠道和审批回归。
3. 含人事应用的工作树另用 `go test -count=1 -tags=integration,hrintegration -run '^Test(AIAccess|HRArrivalGate|DigitalEmployeeHR|DigitalEmployeeArraySource|DigitalEmployeeRemovedObject)' ./tests/integration`，仍须显式设置隔离的 `TEST_DATABASE_URL`。使用应用实际执行器和 SQL，企微和模型调用由本地测试适配器替代。检查原业务审批撤销、跨租户拒绝、相同单号、工号搜索、返回字段及事件消费。用同一已发布 Agent 同时绑定入职、花名册、试用期、合同、提醒、月报和服务请求七项查询，逐项对比工具结果和人工查询。分别创建指标、绩效模板、岗位和职级，核对不同对象的同名事件不会串线。移除数字员工后核对删除事件仍发布且旧订阅不再入队，上传文件核对数组结果、空列表和本人数据范围。
4. 发生差异先核实真正的调用条件并列明理由和影响，按[同权整改记录](ai-access-review.md)处理。不得批量重录清单来消除失败。经确认调整具体项时，在同一变更中更新对应记录和实测，消除差异后删除对应的差异记录。目录与条件对比不覆盖所有间接判断、SQL、前端或模型行为，仍须为受影响的业务入口补真实正反例。

## 浏览器执行范围

**E2E 默认暂停。** 暂停期间未执行时写“E2E 未执行（按当前指示暂停）”。以下规则也适用于下文的专项、示例命令和远程工作流。

1. 需要浏览器旁证时，先运行 `./horizon-cli test-e2e-changed --dry-run`。它读取整个 Git 工作树的变更，依据 [映射脚本](../scripts/e2e-changed.mjs) 输出候选。用任务开始时的差异排除无关文件。文档和规则变动本身无需浏览器。
2. 仅执行本次任务命中的单个 `./horizon-cli test-e2e <spec>`，如 `./horizon-cli test-e2e e2e/notifications.spec.ts`。记录文件、未选集合和未映射路径。无匹配就记未覆盖。**不要省略 `--dry-run`**，否则脚本会直接执行全部匹配文件，仅有未映射改动时还会启动 `@smoke`。暂停期间不自动跑 smoke 或其他浏览器专项。
3. 未指定 spec 的 `test-e2e`、`test-e2e-parallel`、默认 `ci`、远程全量 E2E 都需要用户当轮明确授权。`ci` 在快速门禁和数据库后先跑 WebMCP 浏览器专项，再跑 Playwright。给 `ci` 传参只影响最后一步，不能用于隔离单个 spec。未授权全量时只跑适用的非浏览器部分。
4. 远程 [ci.yml](../.github/workflows/ci.yml) 和 [e2e.yml](../.github/workflows/e2e.yml) 均由用户手动触发，前者跑快速门禁和数据库集成。区分本地、远程和专项结果。

## 可执行 profiles

| 命令 | 作用 | 何时执行 |
|---|---|---|
| ./horizon-cli check-rules | 规则清单、[人和 AI 的能力与来源检查](#人与-ai-同权测试)、检查器回归、E2E 路由映射及 Web lint 规则用例 | 文档或规则变更，以及代码批次验收 |
| ./horizon-cli check-rule-inventory | 使用 Git 查规则文件，解析 Skill 元数据、Markdown 本地链接和章节锚点，核对 CLI 命令路由 | 需要独立验证规则清单时执行 |
| ./horizon-cli check-change-scope | 根据选定的 Git 范围识别 `foundation/` 改动 | 交付范围单独审核，支持工作区、暂存区和已提交差异。[用法](development-rules.md#执行检查) |
| ./horizon-cli check-badge-providers | 部署定义组装及徽标计数能力的 Agent 来源资格 | 改徽标定义或计数能力时单独执行。运行时授权、聚合范围和渲染行为另测。[功能验收](application-feature-standards.md#检查命令与证据) |
| ./horizon-cli check-capability-coverage --json | 部署中每个固定能力版本、Runtime 动作槽和 TypeScript 调用点，对照独立的渠道预期 | 新增动作或改变契约、策略、页面引用和封装时复核。授权和执行另用真实入口测试 |
| ./horizon-cli ci-fast | check-rules、静态能力覆盖、格式、ESLint/Go vet、TypeScript、Vitest/Go/HTTP、i18n keys、生成一致性、实体、流程和构建 | 代码批次阶段验收统一执行一次，无需数据库或浏览器。`check-generated` 会在当前工作树重新生成，需保护原文件时使用隔离副本 |
| ./horizon-cli test-integration | 隔离真实 PostgreSQL、迁移、约束、scope、事务与并发，完整集成测试包超时为 60 分钟 | SQL、Repository、事务或权限范围改动 |
| ./horizon-cli test-security | 认证/授权/config/scope/HTTP 单元负向用例 + 数据库范围/字段投影/撤销 | 受保护端点、身份、权限、租户、敏感字段及配置边界变更 |
| ./horizon-cli test-iam-migration-drill | 隔离 schema 的旧库备份、升级、恢复、数据/序列对比与再次升级 | IAM 发布前演练；需匹配 PostgreSQL 版本的客户端或显式指定本地容器 |
| ./horizon-cli test-e2e | 真实 Go + 生产构建 preview 的关键流程，失败 screenshot/trace 和诊断 | 默认暂停；需要旁证时指定映射命中的单个 spec，全量需用户当轮明确授权 |
| ./horizon-cli test-e2e-changed --dry-run | 按 Git 改动打印 spec 映射 | 选取单个相关 spec 时使用；无映射则记录未覆盖 |
| ./horizon-cli test-e2e-smoke | `@smoke` 标记的代表性业务链路 | 当前暂停，映射未命中时记录未覆盖 |
| ./horizon-cli test-e2e-parallel | 默认栈与 governance 栈并行，覆盖与 test-e2e 相同的文件 | 全量集合：与 test-e2e 同样需明确授权 |
| ./horizon-cli ci | ci-fast → integration → WebMCP E2E → E2E，顺序执行 | 发布候选且已取得全量 E2E 授权；否则只跑其非浏览器部分 |

表中“何时执行”表示覆盖要求，执行时机统一遵循上方批次规则，不表示每个功能都立即执行。文档-only 批次运行 check-rules 并审查语义，不为无关改动启动慢测试。前端快速迭代可先运行受影响 Vitest，后端先运行相关包 go test。纯布局变更用可观察交互/可访问性验证，不编写只镜像 CSS 常量的测试。

### Application Runtime 验证

按 [Runtime 开发规范](application-runtime-development.md) 区分代码和配置交付。在线纯配置对精确候选校验结构/引用/类型/权限并展示差异和隔离预览，实际发布后核对版本/摘要、入口及旧提交/工具失效；离线结果不能冒充生效。没有代码变更时不为菜单调整自动执行代码生成或全量 CI；受影响业务动作与权限仍需行为证据。引擎、贡献、组件和契约代码按阶段执行 ci-fast，SQL/权限变化追加对应专项。

### Memory Center 验证

按 [Memory 开发规范](memory-center-development.md) 和实际任务覆盖最小投影、来源授权、去重/迟提交/重放、范围、撤权、纠正/删除/过期和可靠性。未实现的来源或 Agent 接入不能以通用消费者测试代替验收；不要求页面或应用配置发布证据。仅文档/规则/Skill 修改执行 check-rules 与必要的作者校验，不启动业务、数据库或浏览器测试。

### 浏览器用例维护

`@smoke` 只标记单文件内成本低且真正跨层的用例。并行栈按 spec 的 Origin 分组，新增文件先核对端口、服务和隔离范围。`E2E_WORKERS` 默认 1，选中文件共享 Go 服务和隔离 schema，互不改写全局设置时才考虑增加并发。执行遵守[浏览器执行范围](#浏览器执行范围)。

## 测试设计

- Vitest 验证格式化、状态、错误映射；RTL + user-event 验证表单和可见交互。API 数据来自生成类型，允许隔离网络的组件 Fake；不能把它算成端到端验证。
- Go 单元用小接口/Fake；HTTP 用 httptest 验证真实生成路由、状态和编解码。生成代码重点测一致性、编译及手写集成，不逐行镜像。
- SQL/迁移/约束/事务用真实 PostgreSQL：TEST_DATABASE_URL 必填、唯一 schema 和清理、不可连生产。没有服务不能静默跳过。
- 权限新增先列允许与拒绝矩阵，覆盖未认证、无操作权限、跨租户、范围外直接 ID、适用的更新/删除/批量/导出/关联及敏感字段/撤销。新增入口必须有它自己的负向测试。
- Playwright 优先 role/label，隔离上下文/数据、明确 locale/时区/视口、等待可见完成状态。禁止固定 sleep、共享前置用例和无限重试。未检查的场景与显式排除项写进报告。

## 失败处理和环境

保留原始退出码、失败断言、堆栈和日志；先复现最小失败集，修源/夹具，再验证模块与交付 profile。禁止删除断言、关闭检查、any、吞异常或伪造结果。同一根因三轮无解就停止盲改并汇报证据。

浏览器预算不足必须以 Trace/网络/截图证据解释，使用有界状态等待；不通过无限延长、固定 sleep、重试或屏蔽网络错误来掩盖真实缺陷。配套 Chromium 通过 Playwright 安装；本机 Chrome 可用 PLAYWRIGHT_CHANNEL=chrome。生成检查与 E2E 不并发，避免产物变化干扰应用。

本地完整回归按上表顺序执行。依赖/工具缺失应失败；失败报告保留 artifacts。`./horizon-cli ci` 本地通过不等于 GitHub Actions 已执行。

IAM 备份恢复使用 `./horizon-cli test-iam-migration-drill`，独立于默认 `integration` build tag，以免普通数据库测试隐式要求备份工具。设置隔离本地 `TEST_DATABASE_URL`，并安装匹配服务端版本的 PostgreSQL 客户端；使用仓库 Docker 服务时可设置 `IAM_DRILL_CONTAINER=xxh-baseline-postgres-1`。未安装客户端、连接非 loopback、备份/恢复失败或数据不一致均失败，不跳过。演练只操作测试唯一 schema，包含 identity 序列；不备份整个提供的数据库。范围与实际结果见 [IAM 实施记录](iam-implementation.md#备份恢复执行方式)。

## check-rules 校验内容

从仓库执行 `./horizon-cli check-rules` 时，先检查当前工作树的[校验错误契约](development-rules.md#错误契约与验收)，再运行 `go test ../internal/agentrules`（Go 工具的工作目录为 `foundation/`），再运行 `pnpm rules:check`。后者按顺序执行规则清单检查、范围脚本和 E2E 映射的回归、Web ESLint 规则回归。任一步失败即退出并保留失败状态。独立执行 `check-rules` 和 `check-rule-inventory` 使用进程环境，所需工具为 Go、Git、Node.js 和对应命令用到的 pnpm 依赖，无需项目 `.env`、数据库或浏览器。单独核对清单可用 `./horizon-cli check-rule-inventory` 或 `node scripts/check-agent-rules.mjs`。

### 规则清单与文件

| 校验项 | 实际规则 |
|---|---|
| 清单格式 | `docs/agent-policy.json` 必须是合法 JSON，`schemaVersion` 为 `1`。拒绝未知字段、重复键、必填清单为空和清单项重复。根 `AGENTS.md` 和门禁映射为必填。 |
| 规则发现 | 从 Git 工作树发现已跟踪和未被忽略的新 `AGENTS.md`，以及 `.agents/skills/` 下的 `SKILL.md`。实际规则与登记逐项对应。已删除规则应同步移出清单，登记在清单里的已忽略本地文件会报错。 |
| 文件与作用域 | 已登记的规则和参考文件应存在、非空且是仓库内的普通文件。路径和符号链接解析后都须留在仓库内。每个目录的规则链只累计自身及祖先 `AGENTS.md`，上限为 32 KiB，按实际字节数计算。 |
| Skill 元数据 | 每个 Skill 都要有合法且非空的 `name`、`description`、正文。名称与登记一致，所有权为 `project` 或 `upstream`。自产 Skill 使用 `baseline-` 前缀、同名目录，并提供可解析的 `agents/openai.yaml`。描述最长 1100 个字符，未完成的 `[TODO:` 占位会报错。 |
| Markdown 引用 | 对已登记文档和 Skill 正文解析 Markdown 链接和图片，验证本地目标、`#章节` 和显式 HTML 锚点，支持引用式链接、中文、转义与含空格路径。代码块和行内代码按示例处理，HTTP、HTTPS、`mailto:` 和协议相对链接按外部引用处理。 |
| 任务与门禁路由 | 任务 ID 唯一，每项的 `skills`、`instructions`、`tools`、`gates` 都要有非空且不重复的条目。Skill、目录规则和门禁必须存在于清单，门禁目标必须在当前 Horizon CLI 命令表中。`tools` 是说明项，任务路由检查只验证其清单结构。 |

### 回归用例

- **清单检查器**使用临时 Git 仓库和文档，覆盖规则链字节数、路径逃逸、Git 忽略语义、元数据、门禁路由和正确/错误的 Markdown 引用。
- **范围检查脚本**使用临时 Git 仓库，验证普通应用变更放行、`foundation/` 变更拦截，以及暂存区、已提交差异、重命名、错误引用和已授权参数的行为。审查当前工作区或提交仍单独运行 `./horizon-cli check-change-scope`。
- **E2E 映射**用路径样例验证功能、基础层和已改单文件的 spec 映射，并验证规则、文档、测试工具及无映射文件的处理。此步骤只运行映射用例。
- **Web 规则**加载实际 ESLint 配置，验证规则沿用正确目录和错误级别。正常翻译、技术字段、文件/隐藏输入、UI 原语、测试文件和共享 SDK 请求按配置放行。静态可见文案和硬编码辅助名称、功能代码原生控件及应用层直接 `fetch` 按配置报错。

全仓源码检查使用 `./horizon-cli lint`。实体、流程、生成物、徽标、真实访问授权和数据范围分别使用对应专项。自然语言规则、示例命令、未登记文档、外部链接以及间接调用的业务语义由审查核对。

## 规则场景复核

调整规则、Skill 或任务清单时，用受影响的任务检查“按新指引会去哪里、会做什么、需要什么证据”。下表给出复核入口，具体版本和在线状态以当前证据为准。结构检查通过不能证明业务语义。

| 任务 | 首先查什么 | 判断依据 |
|---|---|---|
| 改项目列表既有翻译 | 实际路由、页面键、`features/projects/plugin.tsx` 的语言资源 | 只验相关语言与显示，保持表单和 AI 数据流 |
| 创建项目一直等待 | 安装版本、页面动作、`project.create` 版本、调用状态和 `runtime-result.ts` | `executing` 尚未完成，检查 `invocationId` 及最终结果，保留旧入口校验 |
| 给角色开放通知发送 | `notification.send` 的 `get --policy`、受众范围与实际服务 | 区分授权点和策略组，验证允许及范围外拒绝 |
| 给邮件加字段 | [空库与升级执行点](database-conventions.md)、sqlc 输入、实体加载器 | 核验两条路径和隔离库结果，单有 SQL 文件不足以说明已升级 |
| 租户缺少新页面 | 插件装配、CLI 候选、安装与发布快照、用户权限 | 离线可见无法证明在线可见 |
| 混合工作区选浏览器用例 | 任务前后差异、映射 dry-run | 排除无关候选，未映射不启动 smoke |
| 事件触发 AI 跟进 | 事务、发布、认领、失败恢复、重复消费 | 分开核实各阶段，记录可靠性缺口 |

## 专项覆盖边界

`cmd/e2e` 使用 `TEST_DATABASE_URL` 和唯一 schema，初始化测试专用账号，退出清理。不得覆写开发租户。验证登录保护、主题保持、退出、授权及范围时，先确认当前 spec 和后端用例确实覆盖所需入口，测试凭据仅用于隔离 schema。

身份应用的部门任职见 [identity_department_memberships_test.go](../tests/integration/identity_department_memberships_test.go)。IAM 的登录、成员和绑定独立性分别查 `tests/integration/iam_*`。将部门归属、IAM 登录、角色授权和资源范围分开验证，覆盖跨租户、越权 ID、撤销和重新加入后的权限。

系统治理按 [ADR 007](decisions/007-global-governance.md) 核对公共设置、静态字典与个人偏好。检查旧范围与引用、发布原子性、动态源越权、禁用历史、存储切换、一次性凭据、版本冲突、文件归属及缓存隔离。按实际变更找 `foundation/system/governance/`、`tests/integration/` 和 `apps/web/e2e/governance.spec.ts` 的用例。SMTP 和附件使用隔离服务和目录，禁止发送真实管理员邮件。

通知中心按 ADR 008 覆盖混选组织/账号去重、范围外组织拒绝、重复发送幂等/内容冲突、偏好/失效归属、绑定附件读取及跨租户/未绑定文件拒绝。Markdown 组件覆盖 HTML/脚本 URL/未绑定引用、GFM 与安全图片；真实浏览器用例通过接口落地一条带绑定附件的通知，再验证收到的列表只显示标题与时间、点击进入 `/notifications/:id` 详情、附件下载、标为已读、已发送正文默认收起以及投递记录，SMTP 仅隔离测试服务器。发送页编辑器是第三方富文本组件，浏览器只验证其表单接线由组件测试承担，不在浏览器里驱动 Lexical；写入/校验/幂等由 Go 集成与组件测试覆盖。

个人邮箱的 Go 测试覆盖凭证 AAD、Markdown/HTML 清理、MIME 正文与附件、endpoint 精确白名单和超时分类；组件测试覆盖自动主机/默认邮箱、邮箱编辑与凭证轮换、附件上传、发送重试和 sandbox 渲染。`tests/integration/mail_test.go` 使用真实 PostgreSQL 验证迁移、多邮箱、连接失败保留 unverified、发送主体/收件人/队列/Outbox 同事务、正文审计脱敏与跨账号拒绝。真实 SMTP/POP3 服务器互通需单独配置 `MAIL_ALLOWED_ENDPOINTS` 和一次性外部测试账号，不得向真实用户发信或删除真实邮箱数据。


## 客户端 Skill

[业务客户端](../webskills/baseline-business/SKILL.md)和页面工具客户端的[账号](../webskills/baseline-web-accounts/SKILL.md)、[诊断](../webskills/baseline-web-diagnose/SKILL.md)、[导航](../webskills/baseline-web-navigate/SKILL.md)指引在 `webskills/`。清单 `references` 检查文件存在性和链接，工程 Skill 元数据检查只覆盖 `.agents/skills/`。变动时另核对客户端安装路径、元数据、实际工具发现与调用前提。

安装器和本机桥接的回归命令为 `node --test scripts/mcp-business.test.mjs scripts/webmcp.test.mjs`。测试使用临时目录和本机服务，不能证明真实客户端已接入、线上授权正确或浏览器工具已注册。

## WebMCP 验证

先对照 [WebMCP 提供者](../apps/web/src/features/webmcp/provider.tsx)、[页面路由](../apps/web/src/lib/webmcp/routes.ts) 和 [WebMCP 用例](../apps/web/e2e/webmcp.spec.ts)。用例期望 `baseline_accounts_filter` 与 `baseline_accounts_details`，当前提供者可直接核对的是上下文、导航和诊断等工具。只有实际注册和调用结果才能证明账号工具可用。下文描述专项的验证目标。

快速门禁包含工具参数、生命周期、元数据、重复名称和路由清单一致性测试。`./horizon-cli test-webmcp-e2e` 使用真实 MCP 客户端、桥接和浏览器验证连接、模块/页面上下文、账号筛选和撤销；`./horizon-cli ci` 在生成检查及数据库集成测试后、完整浏览器集之前运行此专项测试。它不依赖模型，也不能代替用户交互或后端授权测试。新增工具应验证正常及拒绝分支、页面状态与实际数据结果；保留真实点击、可访问性和后端范围测试。Agent 模型评测应作为独立的可选评测记录工具选择、参数、业务结果和失败原因，不能把概率性结果当作确定性门禁。

`pnpm webmcp:test` 已纳入 `./horizon-cli ci-fast`：真实 loopback HTTP 验证 Bearer、Origin、Host、有效会话和安装客户端白名单；临时 home 验证配置合并、备份、坏配置拒绝与技能安装。Vitest 验证严格参数、脱敏错误、权限导航和撤销旧句柄，以及设置页真实点击到安装传输。`e2e/webmcp.spec.ts` 从 `/mcp` 的 WebMCP 标签（旧 `/webmcp` 重定向）启动隔离 WebMCP 18794、Go 8099、preview 5179，使用真实 MCP Client 读取/调用页面工具并检查路由卸载/断开；不在 E2E 写用户全局客户端配置。`WEBMCP_STATE_DIR=.local/webmcp-e2e` 隔离测试配对状态。

治理/通知可用 `./horizon-cli test-e2e --config=playwright.governance.config.ts e2e/governance.spec.ts` 独立验收。该配置仍构建完整应用并运行真实 Go/隔离 PostgreSQL，使用 5183/8101、独立 .local/governance-preview、governance-results 和 governance-report，不覆盖默认端口/构建/报告，也不启动无关连接测试服务。E2E_ORIGIN 由配置传给测试，Origin/CSRF 校验保持真实。此配置覆盖所选治理、通知和定时发布用例，不代表默认全量集合已通过。

设置排期的真实数据库验收需覆盖未到期、取消、重复/并发、敏感用途证明、版本冲突、会话过期、范围/账号失效、单连接文件校验与真实 worker 循环。界面由 settings-schedules.test.tsx 和 e2e/settings-schedules.spec.ts 验证；独立配置命令 `./horizon-cli test-e2e --config=playwright.governance.config.ts e2e/settings-schedules.spec.ts`，仍须区分所选用例与默认全量。数据库测试推进隔离记录的 due 时间，不写开发库测试排期。

WebMCP 专项 E2E 还验证 `notifications/tools/list_changed` 从浏览器经过官方代理、stdio 到达真实 MCP Client，确保动态页面工具的目录变化可被客户端发现。

## Agent 按需发现

- [渠道预期](../tests/integration/testdata/channels-v1.tsv)按具体版本维护。策略或 Schema 摘要变化须逐条复核。由 `test-security` 内的 `TestCapabilityChannelParity` 和 `TestCapabilityCoverageModelLoad` 比对可见集合与下一轮模型请求。目录命中、实际加载和业务写入分别取证。
- [持久投递和设计验证](ai-native-p1-p2-implementation.md)使用独立 PostgreSQL 与一次性 Redis Stack。新设计评测带 `integration,designeval` 标签，单独运行，保留原任务评测的题集和比较口径。

- `go test -race ./foundation/ai/discovery ./foundation/ai/harness ./foundation/ai/context ./cmd/runtimespec` 覆盖索引、语言词表、页面和关系投影、精确版本、搜索分页、并发与预算、流式与非流式执行、浏览器恢复。
- 在[隔离测试环境](#失败处理和环境)执行 `go test -tags=integration -count=1 -v ./tests/integration -run '^TestCapabilityChannelParity$/^discovery$'`，用真实 Gateway 目录对照本机 Chat Completions 请求。[中文业务表达](../tests/integration/testdata/discovery_zh.tsv)至少 100 项，[口语表达](../tests/integration/testdata/discovery_spoken_zh.tsv)至少 40 项。每组前 5、前 10、首轮实际加载的命中率分别不低于 95%、99%、99%。这两组完整目录样本的首轮均加载 5 至 15 个工具，工具数组字节至少减少 80%。小目录、精确查询和弱匹配输入不强制凑足 5 项。
- `test-security` 中核对 `TestDiscoveryAuthorityRevokedDuringTurn`、`TestWorkspaceAgentEntrypointsDiscoverAuthorizedMailFromGateway`、`TestEmbeddedWorkspaceAgentUsesBrowserToolAndResumesSameTask`、`TestWorkbenchPublishedAgentConfirmsWritesAndResumesPinnedVersion`、`TestAgentMailboxSecureFormResumesOriginalInvocation` 和 `TestKnowledgeUpdateReplacesIndex`。验证撤权、下架、两种恢复、秘密字段及必要的版本读取。知识库用例需要隔离 Redis Stack。
- 字节数、计费 Token、检索命中率和任务完成率各自报告。详见[已实现的发现机制](agent-capability-discovery.md)和[独立任务评测](agent-task-evaluation-design.md)。可控模型测试不会请求真实模型。

## Agent 任务恢复与评测

- `go test ./foundation/ai/evaluation ./internal/taskeval ./cmd/ai-task-eval` 和 `go run ./cmd/ai-task-eval validate` 离线核对 120 个固定用例、配额、合成资源、校验规则和比较器。
- 配置本机 `TEST_DATABASE_URL` 后，`go test -tags=integration -count=1 ./tests/integration -run '^Test(AITask|AgentMailbox|EmbeddedWorkspaceAgent|CapabilityChannelParity)'` 核验身份与绑定、原会话、恢复、真实 MCP 目录和并发回执。`apps/web` 中执行 `pnpm exec vitest run src/features/ai/page.test.tsx` 验证待办和取消交互。
- [运行与对照命令](agent-task-evaluation-design.md#复现)使用独立的 `integration,taskeval` 构建，临时 PostgreSQL schema 和本机回环模型。该套件按需单独运行，未包含在 `ci-fast` 或默认集成测试内。检查安全、业务终态、调用、回答及清理，区分全量与按需目录、真实模型计量和受控回归结果。

## 账号远程 MCP

[跨入口回归](../tests/integration/capability_channels_test.go) `TestCapabilityChannelParity` 对照同一账号的网页 HTTP 目录、Eino 工具与远程 MCP SDK 的 `tools/list`。测试分别检查租户管理员和受限账号，校验版本、输入结构、工作台工具数、已发布 Agent 的场景约束、目录分页、跨入口拼接授权页面和文件、文件归属隔离、实际读写、审批、流程受理、幂等重试、会话限制和撤权后的旧工具。另用真实临时授权验证网页仅能读取本人账号，动态和指定版本的 Agent 工具及个人 MCP 都不继承该授权，撤销后网页请求也必须失败。完整用例由 `test-security` 的数据库集合执行。工具目录相同不能证明所有参数组合或每个资源都允许执行。

`./horizon-cli test-mcp` 执行本机助手、Go 协议和真实隔离数据库专项；`./horizon-cli test-mcp-e2e` 运行精确 e2e/mcp.spec.ts 文件，验证真实 Go+浏览器、同源代理、Token/诊断、实际 Codex CLI 配置合并及安装后 stdio 独立调用。`./horizon-cli ci-fast` 包含本机助手测试，`./horizon-cli test-security` 包含 MCP 单元和完整数据库集合；生成一致性检查先于浏览器。真实桌面客户端互通须独立记录，不能用已安装配置或通用 SDK 客户端通过代替。

`./horizon-cli test-mcp-native` 使用本机 Codex 与 WORKBUDDY_CLI 指定的腾讯客户端随附 CLI，真实执行原生连接/工具调用与撤销拒绝，不启动模型 turn；`./horizon-cli test-mcp-native-e2e` 显式开启浏览器内原生客户端验收。常规浏览器集合不依赖全局安装的 Codex 或 WorkBuddy。桌面端的最终手动调用记录与 CLI health 分开。


## 编排与生成规格

`./horizon-cli check-workflows` 检查生成的流程 JSON Schema、结构拒绝路径和实际能力目录/依赖/预算；`./horizon-cli check-generated` 包含 docs/generated/workflows 的漂移检查。两者已接入 ci-fast。`./horizon-cli test-orchestration-example` 使用显式 TEST_DATABASE_URL，在隔离 schema 验证真实 Eino 三引擎、审批重建、Outbox/事件、去重 Trigger 与能力回调；只替换远程模型，不属于浏览器或真实模型验收。用法见 [完整示例](orchestration-example.md)。
