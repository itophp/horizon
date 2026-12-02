# 测试与质量门禁

## 测试执行节奏

采用“连续开发累计变更 → 阶段验收集中验证 → 发布/CI 全量回归”。测试覆盖要求保留，执行时机按批次安排；单个功能完成、一次回复或聊天结束都不自动构成验收节点，也不必为是否运行测试反复询问用户。

**E2E 当前处于暂停状态（用户现行指示）**：默认不启动任何浏览器验收；确需旁证时只跑改动模块对应的 spec；全量浏览器集合必须获得用户当轮明确授权。本节优先级高于下方各批次描述与 profiles 表的历史“何时执行”措辞。

- 普通开发：完成实现并按风险补充测试，记录受影响模块和待验命令，继续后续功能；不自动启动 ci-fast、数据库集成或 E2E，也不要求每完成一个普通功能就运行单元测试。纯文档/规则改动不启动浏览器。
- 提前定向验证：复现缺陷、排查编译错误，以及认证/授权/数据范围、敏感字段、迁移/事务、契约兼容等高风险改动，应在继续依赖该行为的开发前运行最小相关检查。SQL 行为使用真实隔离 PostgreSQL，权限覆盖允许与拒绝；这不触发无关模块或全量回归。
- 阶段验收：用户要求验收/测试，或准备提交、创建 PR 时，对累计代码变更统一运行一次 ./horizon-cli ci-fast；涉及 SQL/事务追加 test-integration，涉及安全追加 test-security（已包含 integration，不再单独重复）。浏览器默认仍不执行；用户当轮要求浏览器旁证时，只跑映射命中的模块 spec。仅文档/规则运行 ./horizon-cli check-rules。普通跨层功能完成本身不触发 ./horizon-cli ci。
- 完整回归：发布候选或用户明确要求全量验收时使用默认 ./horizon-cli ci。执行前必须取得用户对“全量 E2E”的明确授权；未授权时只执行 fast/integration 等非浏览器部分并声明 E2E 未执行。若已决定运行 ./horizon-cli ci，不先另跑一遍 ci-fast、integration 和 E2E。
- 结果复用：记录命令、检查覆盖的变更范围、结果及此后修改。同一批次中，输入未变且未受后续改动影响的已通过检查直接复用；源码、测试、契约、依赖、配置或相关环境改变时重跑受影响检查。跨会话无可靠记录则不能假定已通过。失败先修复并重跑失败集，只有新的影响或验收节点才扩大范围。
- 延后验证的回复明确写“实现已完成，尚未验证”，简列累计待验模块/命令；不能宣称测试通过或可发布。阶段验收报告区分本次执行、复用证据、未执行项和风险。

例如：连续调整账号表单、角色列表和通知布局时，先累计三个模块的待验项，阶段验收统一跑快速门禁；需要浏览器旁证时按映射只跑 administration、governance 对应文件的一次，不顺手带其它 spec。若中途修改部门授权范围，则立即定向验证该范围的允许/拒绝，不顺带启动其他浏览器流程。

## 可执行 profiles

| 命令 | 作用 | 何时执行 |
|---|---|---|
| ./horizon-cli check-rules | 规则清单、检查器回归、E2E 路由映射及 Web lint 规则用例 | 文档或规则变更，以及代码批次验收 |
| ./horizon-cli check-rule-inventory | 使用 Git 查规则文件，解析 Skill 元数据、Markdown 本地链接和章节锚点，核对 CLI 命令路由 | 需要独立验证规则清单时执行 |
| ./horizon-cli check-change-scope | 根据选定的 Git 范围识别 `foundation/` 改动 | 交付范围单独审核，支持工作区、暂存区和已提交差异。[用法](development-rules.md#执行检查) |
| ./horizon-cli check-badge-providers | 部署定义组装及徽标计数能力的 Agent 来源资格 | 改徽标定义或计数能力时单独执行。运行时授权、聚合范围和渲染行为另测。[功能验收](application-feature-standards.md#检查命令与证据) |
| ./horizon-cli ci-fast | check-rules、格式、ESLint/Go vet、TypeScript、Vitest/Go/HTTP、i18n keys、生成一致性、实体、流程和构建 | 代码批次阶段验收统一执行一次；不需要 DB/浏览器。`check-generated` 会在当前工作树重新生成，需保护原文件时使用隔离副本 |
| ./horizon-cli test-integration | 隔离真实 PostgreSQL、迁移、约束、scope、事务与并发，完整集成测试包超时为 60 分钟 | SQL、Repository、事务或权限范围改动 |
| ./horizon-cli test-security | 认证/授权/config/scope/HTTP 单元负向用例 + 数据库范围/字段投影/撤销 | 受保护端点、身份、权限、租户、敏感字段及配置边界变更 |
| ./horizon-cli test-iam-migration-drill | 隔离 schema 的旧库备份、升级、恢复、数据/序列对比与再次升级 | IAM 发布前演练；需匹配 PostgreSQL 版本的客户端或显式指定本地容器 |
| ./horizon-cli test-e2e | 真实 Go + 生产构建 preview 的关键流程，失败 screenshot/trace 和诊断 | 默认暂停；需要旁证时指定映射命中的单个 spec，全量需用户当轮明确授权 |
| ./horizon-cli test-e2e-changed --dry-run | 按 Git 改动打印 spec 映射 | 选取单个相关 spec 时使用；无映射则记录未覆盖 |
| ./horizon-cli test-e2e-smoke | `@smoke` 标记的代表性业务链路 | 当前暂停，映射未命中时记录未覆盖 |
| ./horizon-cli test-e2e-parallel | 默认栈与 governance 栈并行，覆盖与 test-e2e 相同的文件 | 全量集合：与 test-e2e 同样需明确授权 |
| ./horizon-cli ci | ci-fast → integration → E2E，顺序执行 | 发布候选且已取得全量 E2E 授权；否则只跑其非浏览器部分 |

表中“何时执行”表示覆盖要求，执行时机统一遵循上方批次规则，不表示每个功能都立即执行。文档-only 批次运行 check-rules 并审查语义，不为无关改动启动慢测试。前端快速迭代可先运行受影响 Vitest，后端先运行相关包 go test。纯布局变更用可观察交互/可访问性验证，不编写只镜像 CSS 常量的测试。

### Application Runtime 验证

按 [Runtime 开发规范](application-runtime-development.md) 区分代码和配置交付。在线纯配置对精确候选校验结构/引用/类型/权限并展示差异和隔离预览，实际发布后核对版本/摘要、入口及旧提交/工具失效；离线结果不能冒充生效。没有代码变更时不为菜单调整自动执行代码生成或全量 CI；受影响业务动作与权限仍需行为证据。引擎、贡献、组件和契约代码按阶段执行 ci-fast，SQL/权限变化追加对应专项。

### Memory Center 验证

按 [Memory 开发规范](memory-center-development.md) 和实际任务覆盖最小投影、来源授权、去重/迟提交/重放、范围、撤权、纠正/删除/过期和可靠性。未实现的来源或 Agent 接入不能以通用消费者测试代替验收；不要求页面或应用配置发布证据。仅文档/规则/Skill 修改执行 check-rules 与必要的作者校验，不启动业务、数据库或浏览器测试。

### 浏览器集合的加速入口

E2E 默认暂停。需要模块旁证时，用 `test-e2e-changed --dry-run` 查看映射，再用 `test-e2e <spec>` 运行单个对应文件，汇报具体文件和未覆盖集合。未指定 spec 的 `test-e2e`、`test-e2e-parallel` 和默认 `ci` 需用户当轮明确授权。远程工作流由用户手动触发。

- 映射表在 `scripts/e2e-changed.mjs`：`features/<模块>` 对应同名 spec，`src/{api,i18n,app,lib,components}`、`design/` 与 `runtime/server` 对应 foundation，改了 spec 就跑该 spec；无映射的路径（如迁移 SQL）会被列出并退回 `@smoke`，不会静默扩成全集。暂停期内退回 `@smoke` 视为映射未命中，不跑浏览器，在汇报中记未覆盖。`node scripts/e2e-changed.mjs --dry-run` 只打印选择结果。
- `@smoke` 用 Playwright 标题后缀标记，选择标准是“单文件内最便宜且真的跨层”，不把慢用例塞进快速集。
- `test-e2e-parallel` 按端口分组：默认栈（5179/8099/WebMCP 18794）跑 administration、foundation、mcp、webmcp；governance 栈（5183/8101）跑 governance、notifications、settings-schedules。分组由 spec 内写死的 Origin 决定，新增 spec 必须先确认它连哪个栈才能改分组。
- `E2E_WORKERS` 可提高单进程 worker 数，但所有用例共用一套 Go 服务与隔离 schema，只有所选文件互不写全局设置时才安全；默认 1。

## 测试设计

- Vitest 验证格式化、状态、错误映射；RTL + user-event 验证表单和可见交互。API 数据来自生成类型，允许隔离网络的组件 Fake；不能把它算成端到端验证。
- Go 单元用小接口/Fake；HTTP 用 httptest 验证真实生成路由、状态和编解码。生成代码重点测一致性、编译及手写集成，不逐行镜像。
- SQL/迁移/约束/事务用真实 PostgreSQL：TEST_DATABASE_URL 必填、唯一 schema 和清理、不可连生产。没有服务不能静默跳过。
- 权限新增先列允许与拒绝矩阵，覆盖未认证、无操作权限、跨租户、范围外直接 ID、适用的更新/删除/批量/导出/关联及敏感字段/撤销。新增入口必须有它自己的负向测试。
- Playwright 优先 role/label，隔离上下文/数据、明确 locale/时区/视口、等待可见完成状态。禁止固定 sleep、共享前置用例和无限重试。未检查的场景与显式排除项写进报告。

## 失败处理和环境

保留原始退出码、失败断言、堆栈和日志；先复现最小失败集，修源/夹具，再验证模块与交付 profile。禁止删除断言、关闭检查、any、吞异常或伪造结果。同一根因三轮无解就停止盲改并汇报证据。

浏览器预算不足必须以 Trace/网络/截图证据解释，使用有界状态等待；不通过无限延长、固定 sleep、重试或屏蔽网络错误来掩盖真实缺陷。配套 Chromium 通过 Playwright 安装；本机 Chrome 可用 PLAYWRIGHT_CHANNEL=chrome。生成检查与 E2E 不并发，避免产物变化干扰应用。

CI 先运行 ci-fast，再数据库，再浏览器。依赖/工具缺失应失败；失败报告保留 artifacts。`./horizon-cli ci` 本地通过不等于 GitHub Actions 已执行。

IAM 备份恢复使用 `./horizon-cli test-iam-migration-drill`，独立于默认 `integration` build tag，以免普通数据库测试隐式要求备份工具。设置隔离本地 `TEST_DATABASE_URL`，并安装匹配服务端版本的 PostgreSQL 客户端；使用仓库 Docker 服务时可设置 `IAM_DRILL_CONTAINER=xxh-baseline-postgres-1`。未安装客户端、连接非 loopback、备份/恢复失败或数据不一致均失败，不跳过。演练只操作测试唯一 schema，包含 identity 序列；不备份整个提供的数据库。范围与实际结果见 [IAM 实施记录](iam-implementation.md#备份恢复执行方式)。

## check-rules 校验内容

从仓库执行 `./horizon-cli check-rules` 时，先运行 `go test ../internal/agentrules`（Go 工具的工作目录为 `foundation/`），再运行 `pnpm rules:check`。后者按顺序执行规则清单检查、范围脚本和 E2E 映射的回归、Web ESLint 规则回归。任一步失败即退出并保留失败状态。独立执行 `check-rules` 和 `check-rule-inventory` 使用进程环境，所需工具为 Go、Git、Node.js 和对应命令用到的 pnpm 依赖，无需项目 `.env`、数据库或浏览器。单独核对清单可用 `./horizon-cli check-rule-inventory` 或 `node scripts/check-agent-rules.mjs`。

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

## 专项覆盖边界

身份端到端服务使用 cmd/e2e：TEST_DATABASE_URL 必填，创建唯一 schema、迁移、测试专用管理员，并在退出时清理。不会初始化或覆写开发租户。浏览器验收包含登录保护、主题刷新保持、退出、组织/部门/角色创建、账号关联和独立范围保存、编辑与删除；后端集成覆盖六类范围、越权 ID、跨租户、CSRF、停用和密码重置。测试固定密码只用于隔离 schema。


多部门回归覆盖 tests/memberships_test.go 的真实 HTTP + PostgreSQL：角色/覆盖隔离、SQL 成员匹配、非法切换/CSRF、跨租户及持久授权边界、临时权限部门绑定、移除/重新加入不复活；UI 使用 Playwright 验证多部门编辑与当前部门切换。

系统治理的跨层回归位于 tests/governance_test.go、governance_smtp_test.go 和后续 scope 回归；附件路径/伪类型和密文绑定另有单元测试。SMTP 测试服务与附件目录必须隔离，不能发送真实管理员邮件。关键设置/字典/文件/偏好流程在 e2e/governance.spec.ts 通过生产构建与真实后端验收。存储切换、一次性凭据、版本冲突、原子发布、动态源越权、禁用历史及跨部门缓存隔离须随行为变化扩展，不把“组件渲染”作为验收替代。

公共配置变更遵循 ADR 007：验证多公司/部门切换时系统参数与静态字典相同、本人偏好独立，旧组织目标/字典覆盖拒绝，旧受限管理权限不自动扩为 ALL。governance_global_migration_test.go 验证迁移保留字典 ID/代码/引用且不搬移旧组织设置；governance_scope_test.go 继续验证文件与跨租户隔离。公共消费功能按 baseline-shared-capabilities 选择现有消费者/选项/附件的真实允许与拒绝用例。

通知中心按 ADR 008 覆盖混选组织/账号去重、范围外组织拒绝、重复发送幂等/内容冲突、偏好/失效归属、绑定附件读取及跨租户/未绑定文件拒绝。Markdown 组件覆盖 HTML/脚本 URL/未绑定引用、GFM 与安全图片；真实浏览器用例通过接口落地一条带绑定附件的通知，再验证收到的列表只显示标题与时间、点击进入 `/notifications/:id` 详情、附件下载、标为已读、已发送正文默认收起以及投递记录，SMTP 仅隔离测试服务器。发送页编辑器是第三方富文本组件，浏览器只验证其表单接线由组件测试承担，不在浏览器里驱动 Lexical；写入/校验/幂等由 Go 集成与组件测试覆盖。

个人邮箱的 Go 测试覆盖凭证 AAD、Markdown/HTML 清理、MIME 正文与附件、endpoint 精确白名单和超时分类；组件测试覆盖自动主机/默认邮箱、邮箱编辑与凭证轮换、附件上传、发送重试和 sandbox 渲染。`tests/integration/mail_test.go` 使用真实 PostgreSQL 验证迁移、多邮箱、连接失败保留 unverified、发送主体/收件人/队列/Outbox 同事务、正文审计脱敏与跨账号拒绝。真实 SMTP/POP3 服务器互通需单独配置 `MAIL_ALLOWED_ENDPOINTS` 和一次性外部测试账号，不得向真实用户发信或删除真实邮箱数据。

Playwright 参数直接跟在命令后，例如 `./horizon-cli test-e2e e2e/notifications.spec.ts`。暂停期内只选择本次改动对应的单个 spec。使用该参数交付时报告选择的文件和未覆盖集合。默认 `./horizon-cli ci` 仍运行 WebMCP 专项和完整浏览器集合。

## WebMCP 验证

快速门禁包含工具参数、生命周期、元数据、重复名称和路由清单一致性测试。`./horizon-cli test-webmcp-e2e` 使用真实 MCP 客户端、桥接和浏览器验证连接、模块/页面上下文、账号筛选和撤销；`./horizon-cli ci` 在生成检查及数据库集成测试后、完整浏览器集之前运行此专项测试。它不依赖模型，也不能代替用户交互或后端授权测试。新增工具应验证正常及拒绝分支、页面状态与实际数据结果；保留真实点击、可访问性和后端范围测试。Agent 模型评测应作为独立的可选评测记录工具选择、参数、业务结果和失败原因，不能把概率性结果当作确定性门禁。

`pnpm webmcp:test` 已纳入 `./horizon-cli ci-fast`：真实 loopback HTTP 验证 Bearer、Origin、Host、有效会话和安装客户端白名单；临时 home 验证配置合并、备份、坏配置拒绝与技能安装。Vitest 验证严格参数、脱敏错误、权限导航和撤销旧句柄，以及设置页真实点击到安装传输。`e2e/webmcp.spec.ts` 从 `/mcp` 的 WebMCP 标签（旧 `/webmcp` 重定向）启动隔离 WebMCP 18794、Go 8099、preview 5179，使用真实 MCP Client 读取/调用页面工具并检查路由卸载/断开；不在 E2E 写用户全局客户端配置。`WEBMCP_STATE_DIR=.local/webmcp-e2e` 隔离测试配对状态。

治理/通知可用 `./horizon-cli test-e2e --config=playwright.governance.config.ts e2e/governance.spec.ts` 独立验收。该配置仍构建完整应用并运行真实 Go/隔离 PostgreSQL，使用 5183/8101、独立 .local/governance-preview、governance-results 和 governance-report，不覆盖默认端口/构建/报告，也不启动无关连接测试服务。E2E_ORIGIN 由配置传给测试，Origin/CSRF 校验保持真实。此配置覆盖所选治理、通知和定时发布用例，不代表默认全量集合已通过。

设置排期的真实数据库用例在 settings_schedules_test.go，覆盖未到期、取消、重复/并发、敏感用途证明、版本冲突、会话过期、范围/账号失效、单连接文件校验与真实 worker 循环。界面由 settings-schedules.test.tsx 和 e2e/settings-schedules.spec.ts 验证；独立配置命令 `./horizon-cli test-e2e --config=playwright.governance.config.ts e2e/settings-schedules.spec.ts`，仍须区分所选用例与默认全量。数据库测试推进隔离记录的 due 时间，不写开发库测试排期。

WebMCP 专项 E2E 还验证 `notifications/tools/list_changed` 从浏览器经过官方代理、stdio 到达真实 MCP Client，确保动态页面工具的目录变化可被客户端发现。

## 账号远程 MCP

`./horizon-cli test-mcp` 执行本机助手、Go 协议和真实隔离数据库专项；`./horizon-cli test-mcp-e2e` 运行精确 e2e/mcp.spec.ts 文件，验证真实 Go+浏览器、同源代理、Token/诊断、实际 Codex CLI 配置合并及安装后 stdio 独立调用。`./horizon-cli ci-fast` 包含本机助手测试，`./horizon-cli test-security` 包含 MCP 单元和完整数据库集合；生成一致性检查先于浏览器。真实桌面客户端互通须独立记录，不能用已安装配置或通用 SDK 客户端通过代替。

`./horizon-cli test-mcp-native` 使用本机 Codex 与 WORKBUDDY_CLI 指定的腾讯客户端随附 CLI，真实执行原生连接/工具调用与撤销拒绝，不启动模型 turn；`./horizon-cli test-mcp-native-e2e` 显式开启浏览器内原生客户端验收。常规浏览器集合不依赖全局安装的 Codex 或 WorkBuddy。桌面端的最终手动调用记录与 CLI health 分开。


## 编排与生成规格

`./horizon-cli check-workflows` 检查生成的流程 JSON Schema、结构拒绝路径和实际能力目录/依赖/预算；`./horizon-cli check-generated` 包含 docs/generated/workflows 的漂移检查。两者已接入 ci-fast。`./horizon-cli test-orchestration-example` 使用显式 TEST_DATABASE_URL，在隔离 schema 验证真实 Eino 三引擎、审批重建、Outbox/事件、去重 Trigger 与能力回调；只替换远程模型，不属于浏览器或真实模型验收。用法见 [完整示例](orchestration-example.md)。
