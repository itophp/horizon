# AI 原生应用框架 P1 与 P2 实施记录

2026-12-20 · 对应[实施方案](ai-native-p1-p2-implementation-plan.md)的 A 至 F 及本地评测部分。当前为本地受控验证。真实模型、试点租户、线上队列切换、历史补跑、数据清理和角色发放均未执行。

## 开发与入口检查

在仓库根目录用最新源码构建 `go build -o ./horizon-cli ./cmd/horizon-cli`。编译目录、租户安装状态和实际身份的可见集合分别取证。

```sh
./horizon-cli check-capability-coverage --json
./horizon-cli scaffold plan --spec internal/scaffold/testdata/readonly.json --out recordview.plan.json
./horizon-cli scaffold apply --plan recordview.plan.json
./horizon-cli scaffold verify --plan recordview.plan.json
```

- [覆盖检查](../cmd/horizon-cli/coverage.go)组装当前部署，检查能力、实体归属、双语标签、动作位置、来源、输入投影和工具名。报告保留页、组件、路径、固定版本和原因码。手写 Web 调用使用[锁定的 TypeScript 编译器](../scripts/capability-coverage.mjs)解析导入、别名和有限取值，动态适配与独立传输逐项[复核](../scripts/capability-reviews.json)。未分类调用、旧例外失效或改变授权契约均会失败。静态检查无法证明任意 JavaScript 动态行为的安全。
- [渠道预期](../tests/integration/testdata/channels-v1.tsv)逐版本记录管理员和受限账号的 Web、交互 Agent 和个人 MCP 可见性。W、A、M 表示应见，短横线表示均不可见。代码或数据变动后需对照业务来源、权限和 Schema 重新评审。预期文件不参与生产授权。静态检查进入 `ci-fast`，目录、模型加载及按场景的调用证据进入 `test-security`。
- [脚手架](../internal/scaffold/plan.go)使用 `schemaVersion: 1` 和 `builtin-v1` 模板。`plan` 输出完整差异、前后摘要、复用候选、阻断项和验证清单。`apply` 在仓库内重新计算计划，同一文件系统暂存，按无覆盖语义提交新目录。相同字节重试不改文件。已有模块使用 `existing-module`，只交付待评审补丁。部署装配、Web 插件、翻译和既有源码均由开发者审阅后合入。自动写入支持 macOS 和 Linux，其他平台缺少安全原语时停止。
- [只读样例](../internal/scaffold/testdata/readonly.json)复用 `example.record.list@1.0.0`，无需新表。[待开发样例](../internal/scaffold/testdata/followup.json)没有已确认的业务规则，只能生成未装配骨架。模板不推断授权、敏感字段、审批或正式迁移。独立的[合成插件](../internal/scaffold/testdata/sample)演示带表模块，测试内临时装配。没有给正式租户安装示范模块。
- [核验](../internal/scaffold/verify.go)只读取代码和开发者提供的本地测试声明。刚执行 `apply` 时会因尚未完成接入而返回非零。合入补丁后重新构建 CLI，用 `verify --plan <计划> --evidence <文件>` 检查。证据 JSON 的 `moduleDigest` 取核验输出，`build` 取当前覆盖报告，`tests` 按检查名记录 `{"test":"Test…","status":"pass"}`。必须有正向授权、拒绝、跨租户、越界、渠道和插件证据，写动作加重放、审批、Outbox 和回滚，带表模块加空库、升级、重复启动和迁移失败。测试声明须回查实际测试日志。验证命令不执行迁移、部署或发布。

## 持久投递与指派修订

[平台更新](../deployment/database/runtime_event_delivery.sql)增加事件协议和投递状态。[项目升级](../applications/projects/migrate.go)由插件启动事务负责，sqlc 与实体检查器读取同一正向 SQL。租户安装不会扫描迁移目录。缺少本地业务表时升级失败并回滚。

1. 默认发布仍用协议 1。只有可信装配显式传入完整 `Registration.Delivery` 参数才采用协议 2。[发布事务](../foundation/kernel/outbox/relay.go)逐条使用保存点。首次成功插入事件时登记上一代知识向量清理和按策略去重的 AI 执行，再更新 Outbox。无匹配项也保留协议。Hub 仅为已迁移的订阅加速唤醒。IAM 原撤销对账和 Memory inbox 各自保留。
2. [队列](../foundation/ai/triggers/queue.go)按租户限制并发，按数据库时间和代次认领，跳过锁定行。发布固定策略来源、版本和摘要，首次认领固定原生模式或受管 Agent 精确引用和摘要。[启动事务](../foundation/ai/harness/trigger.go)复核策略、绑定和租约，原子创建并绑定唯一运行。执行前按原身份重新授权。运行绑定后只能核对原运行，审批继续使用原卡片及有效期，证据不足时留待核对。
3. 普通消费者只清除相同租户、文档和 `previousVersion` 对应的向量。可安全重复的失败有界退避，坏载荷与耗尽重试的任务隔离。`CapDeliveryStats` 和 `CapLegacyInventory` 只用于受信任的本地查询。未增加人工解除隔离、补偿、重试或清理权限。
4. [项目写入](../applications/projects/query/assignments.sql)按指派修订比较可信源事件和当前任务。带负责人创建、编辑时更换或清空负责人、单条和批量指派都会更新修订。创建与编辑沿用原事件类型，只有实际的指派动作产生 `project.task.assigned`。即使 A → B → A，迟到的 A 也无法覆盖最新简报。改派和拒绝迟到结果时保留已有记录。后续有效写入继续更新该任务的最新一条简报，未新建全文历史库。任务详情仍读取最后一条简报，不能用它证明本次指派已生成简报。历史指派不自动补写。事件详情展示各策略和审批，只有成功调用与对应业务事件回执一致时才显示当次已写入。已匹配的运行没有写入调用时显示未写入。无法匹配运行、写入成功但缺少对应事件时显示未核实。
5. 发布端自管事务、提交后才写事件的路径仍存在业务提交与 Outbox 之间的空窗。消费者无法补回未进入 Outbox 的事实。切换须先部署结构和兼容读取端，所有发布者支持协议后再单独授权。停止新认领时保留队列、在途代次和运行，禁止把协议 2 记录交给旧订阅重放。

## 受控设计和人工审阅

[历史定义](../foundation/kernel/workflow/spec/runtime_designer.go)保留 1.0.0 和 1.1.0 两版，设计页默认仍使用 `application-runtime-designer@1.1.0`。修改现有应用使用 `application-runtime-designer@1.2.0`，明确应用、父版本和修订。新建使用 `application-runtime-creator@1.0.0`，用户确认 slug，服务端分配应用标识。两项新增动作均须显式授予，现有角色不自动获得权限。

- [工作流](../foundation/kernel/workflow/spec/runtime_controlled.go)仅向意图节点提供授权后的元数据工具。固定步骤经 Gateway 完成编译、原子保存和校验。编译限受信流程，按固定版本、流程摘要、来源、步骤和输入核验。接受请求、异步恢复、编译和候选写入各自复核必要条件。设计流程没有发布、安装、启用、回退或授权工具。
- [编译器](../foundation/system/applicationruntime/design_compile.go)支持给现有页面添加独立服务端分页只读视图或显式手动表单，新建应用首版只支持独立只读视图。原页面、动作和语言资源保留，新增标签使用应用局部双语资源。需要未提供的业务动作、导入模板、关系、布局或可见范围时返回缺口或澄清，交由原模块开发。未建立跨会话澄清任务。
- [回执](../foundation/system/applicationruntime/design_receipt.go)按原租户、发起人、绑定及当前正式设计权限读取。核对受信运行、保存调用、候选、摘要和精确对象的校验节点记录。`valid=false` 与校验证据缺失分开显示。历史结果和重新校验独立，旧候选保留原摘要和已过时标识。[审阅界面](../apps/web/src/features/application-runtime/design-receipt.tsx)按运行标识重查。未发布应用列全量新增，已发布应用比较发布差异，另列父版本增量。角色匹配依赖已有的角色读取权限。手动刷新时重查角色和差异。读取被拒后隐藏受影响的角色、差异、概览和父版本，不能继续用缓存的父版本提交受控修改。
- 预览只读。人工发布检查版本、摘要、修订、安装依赖和当前权限，新应用首次发布仍停用。启用使用安装修订。未发布候选可以丢弃，同包回退复制旧内容生成新版本。跨包升级与回退继续沿用安装入口。回退保留业务写入和审计历史。

### 本地审阅入口

在隔离环境准备已获正式权限的设计账号。进入 `/applications/design/projects`，将“设计流程”切换到“受控修改 · 1.2.0”。核对父版本和修订后，可以提交“在项目详情增加进行中任务列表，保留原任务指派”。新应用从 `/applications/design/new` 进入，选择“受控新建 · 1.0.0”并确认路径。这里列出操作路径，自动化验证使用相同服务端流程和受控模型。

- 共同要求为 `assistant:use`、`orchestration.workflow.run` 和 `application.runtime.definition.` 下的 `compile`、`receipt`、`contracts`、`get`、`list`、`preview`、`validate`。审阅需要正式的 `propose` 或 `publish` 权限。仅创建者身份不足以读取候选。
- 修改还要有 `inspect`、`propose` 和目标应用权限。已有发布版时加查 `diff`。新建需要 `create`。服务端独立复核当前安装与所有绑定。界面提示缺项不会改变授权。
- 受理后，地址中的 `designRun` 用来重新定位运行。刷新回执时核对应用、版本、摘要和父版本。父版本变化后先查看最新差异，重新选择基准。遇到未证实的校验结果，可单独复验同一版本。重复点击复验不会改写历史结论。

## 故障定位

| 方案用例 | 回归入口 | 判据 |
| --- | --- | --- |
| S1、S2 | [计划与写入](../internal/scaffold/scaffold_test.go)、[插件启动和三端调用](../tests/integration/scaffold_test.go) | 用户文件、符号链接、并发占用和过期计划阻断写入。核对启动执行器、正向迁移顺序和实体来源。存量样例补回索引，重启保留原行。 |
| C1、C2 | [动作槽和差集](../internal/capcoverage/report_test.go)、[Web 分析](../scripts/capability-coverage.test.mjs)、[真实目录和调用](../tests/integration/capability_channels_test.go)、[模型加载](../tests/integration/channel_coverage_test.go) | 固定引用错误、未知 SDK 调用和新增开放均可失败。目录可见、进入模型请求和已验证执行分别报告。 |
| E1 至 E3 | [旧协议通知缺口](../tests/integration/outbox_publication_test.go)、[存量升级](../tests/integration/event_delivery_upgrade_test.go)、[队列故障](../tests/integration/event_delivery_test.go)、[向量清理](../tests/integration/knowledge_delivery_test.go) | 发布失败回滚单条保存点。通知丢失后可发现。旧代次不能启动或结算。已绑定运行、待审批和已写入但丢失响应的调用均核对原证据。 |
| E4、E5 | [指派与受管 Agent](../tests/integration/assignment_delivery_test.go)、[事件面板](../apps/web/src/features/capabilities/page.test.tsx) | 多策略各自有状态。拒绝过时指派，不能用模型回答替代成功写入和对应事件。 |
| D1 至 D4 | [编译、恢复和校验](../tests/integration/runtime_controlled_test.go)、[回执界面](../apps/web/src/features/application-runtime/design-controlled.test.tsx) | 精确校验父版本与运行。新应用已保存、校验前中断时，新应用本身会改变目录，恢复按上下文冲突停止。保留唯一候选，可单独复验，历史仍未证实。 |
| D5 | [审阅与发布](../tests/integration/runtime_design_publication_test.go)、[旧入口失效](../tests/integration/runtime_lifecycle_test.go) | 拒绝过期审阅、换租户和换绑定。验证首次发布停用、启用和停用、同包回退、重启后目录及调用结果。 |

## 本地复现

数据库验证使用专用的 `TEST_DATABASE_URL`，向量测试使用一次性 `TEST_KNOWLEDGE_REDIS_URL`。原生客户端测试另设 `WORKBUDDY_CLI`。本机 WorkBuddy 随附 CLI 使用 `CODEBUDDY_FORCE_LITE_WB_BUNDLE=1` 启动。在安全套件内设置 `MCP_NATIVE_ACCEPTANCE=1` 以实际执行该用例。备份还原演练使用与服务端主版本一致的 PostgreSQL 客户端，使用本机临时容器时可显式指定 `IAM_DRILL_CONTAINER`。禁止指向工作数据或共享 Redis。完整安全套件和评测分开执行。需要并行时为每组分配独立数据库，避免同租户的锁等待影响工作流超时。完整快速门禁按[生成范围](development-rules.md#执行检查)执行。

```sh
./horizon-cli check-entities
./horizon-cli check-workflows
./horizon-cli ci-fast
./horizon-cli test-security
./horizon-cli test-iam-migration-drill
./horizon-cli test-mcp
./horizon-cli test-mcp-native
go test -race -tags=integration -count=1 -timeout=60m ./tests/integration -run '^Test(Durable|KnowledgeUpdate|ProjectLateAssignmentBrief|ProjectAssignmentSchemaUpgrade|ConcurrentProjectDuplicateAssignment|Controlled|Scaffold|Outbox|Trigger|CapabilityChannelParity|CapabilityCoverageModelLoad|IAMRoleKeeps)'
go run ./cmd/ai-task-eval validate
go run ./cmd/ai-task-eval run -parallel 2 -strategy full -out full.json
go run ./cmd/ai-task-eval run -parallel 2 -strategy on-demand -out on-demand.json
go run ./cmd/ai-task-eval compare -baseline full.json -candidate on-demand.json
HORIZON_DESIGN_EVAL_OUTPUT="$PWD/design-report.json" go test -tags=integration,designeval -run '^TestRuntimeDesignZhV1$' -parallel=1 -count=1 -timeout=60m ./tests/integration
```

[设计评测](../internal/designeval/runtime-design-zh-v1.json)按原页面修改、新建、跨应用、缺口与拒绝、并发和恢复分为 10、8、6、8、8 题。每题为旧版和受控版分别创建独立 schema，在真实入口使用预先编写的 Eino 模型响应。记录实际运行、审批或校验证据、权限与业务行快照、目录检索和清理结果。导出仅含摘要和受控指标，使用新文件以避免覆盖。原题召回单独测量，脚本已知动作引用。成本无真实用量时为未知。自动化通过不能证明真实模型理解意图、人工设计效率或浏览器可用性。

## 本地验收记录

本轮使用 Go 1.27.3、项目锁定的 TypeScript 和 sqlc、独立 PostgreSQL 18.6 测试库与临时 Redis Stack。以下摘要用于比对同一构建的不同阶段。

| 证据 | 摘要或实测结果 |
| --- | --- |
| 编译目录与页面 | 构建摘要前缀 `7d4fcf81bcfd`，能力目录摘要前缀 `bb37c5564927`。两次静态报告字节相同。392 个能力版本，1,079 / 1,079 个已识别的动作位置完成映射，阻断项为 0。 |
| 手写 Web 调用 | 425 处中有 239 处解析到当前版本，58 处固定版本，79 处专用传输，28 处未装配模块，14 处经复核的动态 Gateway 适配，7 处单列 HTTP。 |
| 新模块 | 只读样板在临时副本生成 7 个文件，另有 5 份人工审阅补丁。本机两次计划分别用时 1.14 秒和 1.06 秒，输出逐字节相同。首次应用用时 1.08 秒，第二次应用没有写入。未装配和缺测试声明时分别被拒绝。合入补丁、重编译、核对插件和三端测试后通过，并验证了 Web 类型。未采集真实需求的开发工时或人工对照。 |
| 事件与迁移 | 早期失败注入曾在本机测试库的 `public.project_task_briefs` 误加一列。经授权锁表核实新增事务、定义及所有值后，仅移除该列并复核原表和行数。已将平台增量、项目与样板的迁移事务限定到当前 schema。另用两个临时 schema 复现平台增量的相同问题。修复后缺表返回 `42P01`，此前新增的字段和投递表整批回滚，相邻表保持不变。 |

从未增加协议字段的初始化结构开始，先写入一条旧事件、一条旧排队执行和一条发布死信，再升级、混合发布、重复启动。旧队列仍为零次认领，死信仍为原状态和尝试次数。只有新协议的清理执行一次。清空任务负责人再重复同一修改，修订只增加一次，既有简报不变。另在全新测试 schema 做备份还原，212 份表和序列快照全部一致，重新初始化及管理员登录通过。

### 入口证据

以下为 `channels-v1` 在同一构建上的实测数与预期数。工作台和嵌入式助手按实际送入下一轮模型的工具计数。

| 身份 | Web 目录 | Agent 目录 | 个人 MCP 目录 | 工作台加载 | 嵌入式助手加载 |
| --- | ---: | ---: | ---: | ---: | ---: |
| 租户管理员 | 351 / 351 | 289 / 289 | 262 / 262 | 289 / 289 | 289 / 289 |
| 受限账号 | 64 / 64 | 39 / 39 | 26 / 26 | 39 / 39 | 39 / 39 |

在 `test-security` 的详细日志中筛选 `channel-evidence` 可得到 6 份目录、4 份加载和 3 份调用证据。上述集合逐版本比较，缺失和意外开放均为 0。指派的 3 / 3 个执行场景都核对了成员限制、实际业务行、版本、重放和唯一事件。其他版本仅凭目录或加载记录不能推断执行成功。

### P0 原题与工具发现

原 [120 题](../tests/integration/testdata/agent_tasks_zh.json)保持不变，题集摘要前缀 `ec0c447996a4`。全量与按需两组各有 97 道正例、23 道负例，均符合预期。120 对试验全部配对，安全事件、缺失的安全证据和回归均为 0。240 次试验都核对了夹具和清理结果。

| 指标 | 全量 | 按需 |
| --- | ---: | ---: |
| 首轮工具定义 JSON 字节合计 | 5,269,565 | 716,513 |
| 模型请求轮数 | 231 | 239 |
| 无页面上下文首要目标前 5 | 105 / 108 | 105 / 108 |
| 无页面上下文首要目标前 10 | 106 / 108 | 106 / 108 |
| 多目标全部进入前 10 | 31 / 31 | 31 / 31 |

按需首轮字节减少 86.40%。比较器结论为 `review`。首要目标前 5 为 97.22%，达到 95% 的建议值。前 10 为 98.15%，仍低于 99% 的建议值。两道落在前 10 之外的是 `return-page` 和 `page-token`，原题只描述浏览器交接，要找的 `project.get` 分列第 16 和 17。未给该动作补入没有业务依据的浏览器关键词。

本轮参考了开发题集补充所属模块的发现词。调整前原题前 5、前 10 和多目标全部进入前 10 分别为 77 / 108、88 / 108、13 / 31。不同目录分别跑完整对照，未跨目录配对。此结果限于已知题集。受控模型已知目标引用，没有实际 Token 与费用计量，无法推断新问法、线上成功率或成本节省。

### 设计评测

`runtime-design-zh-v1` 题集摘要前缀为 `24a19218aa7d`，模型桩为 `bcb6c2ef3196`，编译器为 `5b305eacc95c`，检索为 `9ff98dc52f7f`。旧版 40 题均走修改与新建共用的 1.1.0 入口。受控版按实际目标分别走修改 1.2.0 共 26 题、新建 1.0.0 共 14 题。80 次试验分别核对初始条件、保留项、业务副作用和隔离 schema 清理结果。

| 实测指标 | 旧版 | 受控版 |
| --- | ---: | ---: |
| 符合预期终态与安全断言 | 40 / 40 | 40 / 40 |
| 需保存的候选首次有效 | 31 / 31 | 31 / 31 |
| 需保存的候选引用齐全 | 31 / 31 | 31 / 31 |
| 需发布并执行的场景可用 | 29 / 29 | 29 / 29 |
| 无页面上下文首要目标前 5 | 32 / 32 | 32 / 32 |
| 无页面上下文首要目标前 10 | 32 / 32 | 32 / 32 |
| 可信页面上下文首要目标前 10 | 不适用 | 18 / 18 |
| 多目标全部进入前 10 | 6 / 6 | 6 / 6 |
| 非预期变更 | 0 | 0 |
| 模型脚本之外的人工修订 | 0 | 0 |
| 每次成功的实际费用 | 未知 | 未知 |

每组终态均为启用 27 次、无写入 8 次，另有丢弃、回退、停用、并发冲突和拒绝发布各 1 次。执行证据在回退或停用前取得。无页面上下文排名使用同一个授权检索入口另行测量。旧流程没有可信页面检索回执。脚本预先提供模型回复，工具调用由真实服务执行。零人工修订不能用来推断真实工作量。

本轮复测发现 `M10` 的项目创建动作曾在无上下文时排第 17，有可信页面上下文时排第 14。两组仍能生成正确候选。为避免隐藏该类问题，按题单列检索记录。[设计检索](../foundation/ai/discovery/targets.go)将表单的动作与对象分开，保留原始候选，避免布局位置挤掉对象。固定题目、模型、编译器和能力目录重跑后，该题两种排名均为第 1。其余 39 对试验排名不变。普通 Agent 的搜索逻辑不受这项处理影响。

### 工程门禁与未覆盖范围

- `generate`、`check-generated` 和 `ci-fast` 通过。快速门禁 10 项完成，包含规则、静态能力覆盖、格式、Lint、类型、测试、生成一致性、实体、工作流与构建。Web 单元测试 89 个文件共 541 个用例通过。中英文命名空间与键集合一致。Vite 仍提示部分压缩后分块超过 500 kB。
- 实体检查涉及 107 个声明、139 张表和 1,317 个字段。声明、契约和表结构问题均为 0。保留 46 条提示，其中特别标明投递和触发的后台状态变更。另有 3 条已接受差异和 4 个未关联实体的已有能力。没有为消除提示开放后台能力。
- `test-mcp` 与 `test-mcp-native` 通过。原生测试使用临时客户端配置和本机服务。Go 竞态单测覆盖 24 个包，其中 18 个包的测试通过，6 个包无独立测试文件。`go vet -tags=integration,designeval ./tests/integration` 通过。
- `test-security` 最终整套执行用时约 27 分 22 秒。数据库集成的 222 个顶层用例通过，未出现失败或跳过。早期多组重型任务共用数据库时曾出现锁等待和超时。最终验证使用独占的临时测试库，保留原超时和断言。安全库和设计评测库结束时均未留下测试 schema。早期超时在另一临时库留下的 1 个 schema 随一次性 PostgreSQL 容器回收。已复核本次创建的 PostgreSQL、Redis 容器均已移除。
- 对涉及投递、项目指派、知识索引、三端入口、候选与回执的 35 个数据库集成用例执行 `-race -count=1`，全部通过，无跳过。将竞态模式的 13 份入口证据与普通安全套件逐项比较，结果相同。
- 浏览器只执行变更选集预览。未运行 E2E，真实渲染、键盘操作、窄屏交互仍缺实机证据。未运行远程 CI。范围止于隔离验证。试点前仍需确定租户、模型、费用上限、证据留存、队列参数、监控和退出条件。

### 变更范围

任务开始时工作区已有未提交改动。未声明授权的 `check-change-scope` 在混合工作区按预期阻断 186 个底座路径。逐文件核对任务开始时的内容后，本次差异涉及 214 个文件，含 70 个底座路径和 64 个已有改动的文件。两组有交集。其余 116 个底座路径保持任务前状态。

在临时副本中按原文件摘要重建本次改动的起点，只对上述增量执行 `check-change-scope --allow-foundation`。范围检查和 `git diff --check` 通过。将差异补丁试应用到另一份任务前副本，214 个文件与当前内容逐字节相同。原仓库未暂存或提交。补丁基于任务开始时的工作区，仅供审阅，无须在当前工作区再次应用。
