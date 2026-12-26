# Horizon AI 原生应用框架 P1 与 P2 实施方案

2026-12-20 · 技术设计稿 · 适用于当前包含 P0 改动的工作区

本文保留设计时的现状、建议与决策清单。当前命令、已落地的边界和本地验证结果见[实施记录](ai-native-p1-p2-implementation.md)。

**建议先把新增业务动作的入口检查做成自动回归，再让脚手架和 AI 设计器复用同一套检查。** 事件恢复可以并行开发。先验证已经存在的项目应用，再试点创建新应用。现有契约或可信组件表达不了需求时，再转入所属模块开发。

| 路线 | 使用者要完成的事 | 首次交付 | 通过条件 |
| --- | --- | --- | --- |
| [P1-1 应用脚手架与生成器](#p11) | 开发者增加一个业务模块 | 本地预览、确定性生成、接入清单和可执行样例 | 能接入真实部署目录，受限身份被正确拒绝，重复执行不覆盖文件 |
| [P1-2 事件可靠消费与恢复](#p12) | 任务指派后，即使进程重启也能查明简报去向 | 持久投递、认领、失联对账和人工核对 | 丢通知不丢任务，已启动的任务不因超时重跑，旧指派不能覆盖新简报 |
| [P1-3 能力覆盖率自动检查](#p13) | 开发者提交页面时知道哪些入口能用、为什么受限 | 静态检查、真实入口差集、脱敏报告 | 意外开放、必需入口遗漏、未知高风险写入口均能阻断验收 |
| [P2 AI 自动设计和组合应用](#p2) | 业务用户描述需求，设计者审阅可操作的应用候选 | 结构化设计、受控编译、候选回执、差异和预览 | 可复现、可拒绝、可回退，设计流程不能自行发布或扩权 |

文中的新命令、类型、表、工作流版本和验收指标均为建议。**本稿不修改运行行为，也不授权新增权限、生产数据回放、模型调用、部署、发布或切换 Binding。** 需要产品或数据负责人决定的事项集中在[决策清单](#decisions)。

## 1. 继承的现状和验证口径

| 已有基础 | 已有证据 | 本轮设计要补的缺口 |
| --- | --- | --- |
| [P0-1 按需发现](agent-capability-discovery.md) | Gateway 先生成授权目录。Agent 搜索后下一轮加载，个人 MCP 保留完整授权目录和分页 | 把逐版本入口检查固化成仓库测试。分开报告授权、检索、加载和执行 |
| [P0-2 任务交接](agent-task-handoff-design.md) | 原发起人、原租户和身份绑定办理。新等待 24 小时，审批 10 分钟，浏览器 15 分钟。MCP 只读本人任务进度 | 复用既有等待和凭据规则。事件触发没有浏览器会话，不能借交接恢复获得登录权限 |
| [P0-3 任务评测](agent-task-evaluation-design.md) | 2026-12-16 本地受控对照每组 120/120 符合预期，包括拒绝、取消和部分完成。按需首轮工具 JSON 少 86.86%，请求轮数从 231 增到 263 | 精确引用脚本已知工具。自然问法前 5 仅 77/108，前 10 仅 88/108。31 个多目标请求中仅 13 个全部进前 10，结论仍为 `review` |

本次重新查询编译目录得到 **390 个能力版本**。上轮隔离夹具下，租户管理员在 Web、交互 Agent、个人 MCP 分别可见 351、289、262 个版本，三端同见 261 个。受限账号分别为 64、39、26 个，三端同见 26 个。管理员仅 Web 可见的 64 个版本中，29 个涉及机密参数，18 个依赖审批会话，14 个涉及机密结果，2 个由本人办理，1 个为导航启动投影。以上数字用于复查差异，不能硬编码为权限规则或线上指标。

### 用一个业务场景串联四项工作

以“在项目详情为项目经理增加进行中任务视图，支持从原入口指派成员，指派后可查交接简报进度”为例。

1. 从 `projects/project.detail@2.0.7` 查到现有 `tasks` Provider 和 `project-tasks` 组件。`project.task.list@1.0.0` 已有 `projectId`、`status`、分页和总数，可以直接组合。
2. 指派使用 `project.task.assign@1.0.0`。Web、Agent 和个人 MCP 各自按授权执行同一个动作。禁止因为页面新增按钮就扩大角色授权。
3. 指派产生 `project.task.assigned`。分别报告指派写入、事件发布、触发策略认领、运行结果和简报写入。模型运行完成但没有简报回执时，不能显示“简报已生成”。
4. 如果需求扩展为“提供独立的客户跟进记录”，先查有无满足业务语义和授权边界的既有契约。确认缺少时，设计器输出待开发项，开发者用 P1-1 接入。新能力进入部署、租户生效并通过 P1-3 后再继续组合。

```mermaid
flowchart LR
  A[业务需求] --> B{已有契约足够吗}
  B -- 缺少业务语义 --> C[P1-1 本地生成模块骨架]
  C --> D[人工实现与评审]
  D --> E[P1-3 检查入口和权限]
  E --> F[独立部署与租户启用流程]
  F --> B
  B -- 足够 --> G[P2 生成候选]
  G --> H[校验和预览]
  H --> I[人工发布与按需启用]
  I --> J[业务动作经 Gateway 执行]
  J --> K[P1-2 事件消费与结果对账]
  H -. 契约或权限不符 .-> A
```

两个开发路径共用注册目录和 Gateway。开发机可以生成待评审源码，在线设计器只组合服务端已支持的声明。生成源码、注册插件、部署代码、安装应用、发布配置、启用应用和用户有权使用分别取证。

<a id="p11"></a>
## 2. P1-1 应用脚手架与生成器

### 2.1 先解决重复接入工作

[现有 CLI](../cmd/horizon-cli/main.go) 能初始化仓库、查询契约和生成派生物。[插件管理器](../foundation/kernel/plugin/plugin.go) 已支持内置插件注册。缺少的是从已确认业务需求到可审查模块的标准入口。按[既有生成路线](agent-generation-plan.md)，第一版只支持 Go 内置插件及其 Runtime V3 贡献。

建议将命令接到 `cmd/horizon-cli`，纯规划与模板逻辑放 `internal/scaffold/`。新模块先生成完整目录，已有模块只输出可审查的变更计划和补丁。不要自动重写已有 `Entries()`、部署装配和全局翻译。

```sh
# 拟新增，当前 CLI 尚不支持
./horizon-cli scaffold plan --spec followup.json --out followup.plan.json
./horizon-cli scaffold apply --plan followup.plan.json
./horizon-cli scaffold verify --plan followup.plan.json
```

下面是示例输入。它请求生成代码结构，未声明任何客户数据范围或角色授予。

```json
{
  "schemaVersion": 1,
  "mode": "new-module",
  "module": "followup",
  "plugin": {"id": "com.horizon.followup", "version": "1.0.0"},
  "application": {"id": "followup", "route": "/followup"},
  "entities": [{"name": "followup_record"}],
  "actions": [
    {"ref": "followup.record.list@1.0.0", "entity": "followup_record", "kind": "query"},
    {"ref": "followup.record.create@1.0.0", "entity": "followup_record", "kind": "command"}
  ],
  "locales": ["zh-CN", "en"]
}
```

`spec` 只在开发期使用。以模块 `Definition`、Entity、SQL、插件 manifest 和 Runtime 源文件作为长期维护对象。业务权限、查询范围、敏感字段、审计白名单、状态转换、审批、幂等、事件载荷和迁移策略均由开发者确认。缺少这些信息时只生成未装配骨架，在计划中列出阻断项。不得生成返回成功的空执行器、默认管理员授权或空租户谓词。

### 2.2 技术流程

| 步骤 | 实现 | 失败时的行为 |
| --- | --- | --- |
| 解析 | 严格解码版本化 JSON。复用 [CLI 目录](../cmd/horizon-cli/catalog.go) 与 [manifest Schema](../foundation/kernel/plugin/manifest.schema.json)，再扫描未装配模块 | 重复 ID、版本、路由、工具名、翻译键或路径越界均给出原位置。已存在等价动作时列为复用候选 |
| 规划 | `Plan(spec, catalog, tree)` 输出模板版本、输入和目录摘要、目标相对路径、前后摘要、接口引用、待决策项和验证清单 | 路径只由受控模板构造，拒绝符号链接逃逸。输入不能注入脚本、Shell、模板路径或 SQL |
| 生成 | `Render(plan)` 用 Go `embed`、`text/template`、`go/format` 和类型化 JSON 编码。固定遍历顺序，不写时间戳或随机标识 | 相同输入生成相同字节。预览展示完整 diff，禁止覆盖已有文件或手改生成物 |
| 写入 | `Apply` 从可信模板重新计算计划，校验工作区前置摘要。新模块在同一文件系统暂存，全部通过后无覆盖地提交新目录。跨目录接入只交付补丁 | 计划陈旧或文件并发出现立即停止。重复应用若字节完全相同则报告无变化。失败不删除用户文件 |
| 验证 | `Verify` 检查注册、实体、版本、引用、语言资源、P1-3 报告和声明的测试结果。按文件区分骨架、已实现、已接入 | 未装配、占位代码、缺负例或缺数据执行路径均不能报告已完成。验证命令本身不迁移数据库或发布应用 |

### 2.3 输出边界和样板验收

| 所属目录 | 生成或建议变更 | 人工必须补齐 |
| --- | --- | --- |
| `applications/<module>/` | `plugin.yaml`、`plugin.go`、`module.go`、`entities.go`、`entity_*.go`、`runtime_v3.go`、`plugin_test.go`。按需提供 `workflows.go` | 参考[项目插件](../applications/projects/plugin.go)和[契约测试](../applications/projects/plugin_test.go)。独立动作只注册一次。原子写用事务执行器，组合用非事务执行器经 Gateway 调子能力 |
| 应用数据层 | 按需列出 `migrations/`、`query/`、`sqlc.yaml` 的接入位置和检查项 | 手写表、复合租户关系、列表与详情范围、条件更新、业务写与 Outbox 同事务。不能从 Entity 反推正式迁移 |
| 部署与 Web | 为 [BuiltinPlugins](../deployment/register.go)、[Web 插件注册](../apps/web/src/app/plugins/builtins.tsx)、中英文标签、表单和列表提供补丁 | 确认依赖、安装版本、标签、页面授权和可送入模型的字段。标准 Runtime 页面不再复制一套独立路由或业务 API |
| 测试与文档 | 生成带明确期望的测试用例清单、可编译的插件测试和模块接入说明 | 成功、未授权、跨租户、范围外 ID、写重放、审批和事件断言由业务规则给出。验证失败不能用跳过测试代替 |

**数据层必须打通三个入口。** [数据库初始化](../deployment/database/initialize.go)只执行显式更新，租户安装不扫描应用迁移目录。首个带表样板建议由应用暴露受审的迁移入口，明确在依赖就绪、接收业务请求前执行，参考[邮件模块](../applications/mail/migrate.go)。应用 `sqlc.yaml` 显式列入同一组正向 SQL。[实体检查器](../cmd/entitycheck/main.go) 当前只调用 `metadata.Load()`，可由部署层收集插件显式提供的 `fs.FS` 传给[已有可变参数](../foundation/kernel/metadata/schema.go)，保持顺序一致并避免重复加载。执行验证覆盖空库、存量库、重复启动和中途失败。

第一批以两个夹具验收。一个只组合现有只读能力，验证不创建新表或重复注册。另一个在隔离目录和数据库中完成最小“列表、详情、新增”样板，验证模板、装配、权限、回滚和三端证据。记录从需求确认到首个可用页面的人工改动文件数、用时和返工原因，与手工样板比较后再决定扩展模板。

<a id="p12"></a>
## 3. P1-2 事件可靠消费与恢复

### 3.1 断点在哪里

[Relay.Once](../foundation/kernel/outbox/relay.go) 已在同一事务中锁定 Outbox 批次，逐事件使用保存点，插入 `cap_events` 并标记已发布。提交后才对首次插入的事件调用 [Hub.Dispatch](../foundation/kernel/eventhub/hub.go)。Hub 异步启动订阅函数，没有持久确认。此时进程退出，事件仍在库中，订阅者却可能从未收到通知。

| [实际装配](../foundation/runtime/transport/governance.go) | 已有保障 | 建议增量 |
| --- | --- | --- |
| [AI Trigger](../foundation/ai/triggers/engine.go) | 策略去重、执行行唯一、[StartTrigger](../foundation/ai/harness/store.go) 在模型调用前同事务创建并绑定运行，已有终态对账 | 补发布到认领的空窗、`queued` 未启动、僵尸租约和多策略进度 |
| [知识旧向量清理](../foundation/ai/knowledge/document_update.go) | 按租户、文档和 `previousVersion` 清理，失败写日志 | 用作可重复清理的首个消费者。处理函数显式返回结果，错误进入持久重试 |
| [IAM 撤销](../foundation/system/identity/identity_binding.go) | 事件通知加[基于 Outbox 的定期对账](../foundation/db/query/identity.sql) | 保留现行失效判断与对账。不得等消费者成功才拒绝失效身份，也不能按投递完成直接清空撤权依据 |
| [Memory](../foundation/db/query/memory.sql) | 独立 `memory_event_inbox`，按源事件发现和认领 | 保持单一消费路径，只统一观察口径。无须重复投递或重做记忆管线 |

第一版沿用 PostgreSQL、pgx 和 sqlc。数据库承担当次发布所需的持久记录，Hub 在迁移完成的订阅上只用于加速唤醒，轮询负责最终发现。未迁移的订阅保留原语义。对使用自管事务、提交后才写事件的[现有执行路径](../foundation/kernel/capability/gateway/execute.go)，另列生产端一致性缺口。消费端无法恢复从未写入 Outbox 的业务事实。

### 3.2 表和事务

**每类消费者只保留一处执行状态。** 普通后台消费者使用新投递表。AI 触发直接复用 `ai_trigger_executions`，由发布事务为适用策略登记待执行行，不再先写通用投递再转一遍 AI 队列。

| 对象 | 键与最小字段 | 不变量 |
| --- | --- | --- |
| 扩展 `cap_events` | 新增 `delivery_protocol`，存量标为原协议，新发布由事务显式指定协议版本 | 即使匹配到零条策略也记录分派方式。按事件和迁移范围分流，不能根据“查不到投递行”推断该走旧订阅 |
| 新表 `cap_event_deliveries` | 主键 `(tenant_id,event_id,consumer_key)`，前两列外键到 `cap_events`。记录 `consumer_version,status,attempts,available_at,lease_until,lease_epoch,last_error_code,finished_at` | 消费者稳定标识参与去重，处理器升级不产生第二份副作用。只存来源引用与脱敏原因码 |
| 扩展 `ai_trigger_executions` | 保留 `(tenant_id,policy_id,event_id)` 唯一键和 `run_id`。新增策略来源租户、策略摘要、受管 Agent 版本引用、协议版本、认领代次和租约字段、下次可领时间、尝试数、处置修订及核对原因 | 固定现有 `policy_version`，不将版本加入去重键。就绪队列只认领新协议标记且无 `run_id` 的记录。旧行不按新默认值激活 |
| 队列索引与运维 | 就绪集合建 `(available_at,tenant_id,event_id)` 部分索引，租约集合按 `lease_until` 建部分索引。按租户和消费者查看最早等待时长、重试次数、待核对量 | 终态不进热队列。使用数据库时间，按租户限制并行度，指标标签不放事件 ID、账号或原文 |

在 `deployment/database/` 增加平台增量并接入 [Initialize 与 applySchemaUpdates](../deployment/database/initialize.go)，同步 [sqlc 配置](../foundation/sqlc.yaml)、[查询](../foundation/db/query/capability.sql)、实体声明、状态约束和生成物。验证两个版本共存时旧进程看得懂所有旧状态。新增状态如 `needs_review` 需要先兼容所有读取端，或保留原执行状态，另设核对字段。优先选后者。

**发布事务 T1。** 给 Relay 注入一个小型登记接口，如 `EnqueueTx(ctx, tx, event) error`。由部署装配可信的本地实现。接口限同库短 SQL，无网络、模型、Gateway 或业务写入。内核不依赖具体业务应用。每条事件执行以下顺序。

```text
锁定待发布行并建立保存点
  插入 cap_events，按租户和事件 ID 去重
  若首次插入
    登记匹配的通用投递
    按已启用的匹配策略登记 AI queued 行
  用原尝试号检查并更新 Outbox 发布状态
任一登记失败 → 回滚该保存点，按现有发布失败规则处理该行
提交批次 → 唤醒 worker，丢失唤醒由轮询补足
```

沿用 `PoliciesForEvent` 的筛选顺序，同一策略 ID 优先租户的启用项，其次全局启用项，各自按版本选择。查询改为接收当前事务的 Queries，防止跨池读取。**建议以首次成功发布时确定策略集合**，保存来源、版本和内容摘要，禁止迟到事件默默改用新策略。执行时按 `event:<policyID>` 核验实际场景绑定，区分明确绑定与原生未绑定模式。受管版本与配置摘要在首次认领时原子固定，恢复时不能重选。已停用、摘要漂移或撤权则停止并留原因。无适用策略、系统事件无有效发起人和深度超限沿用原有判断，不能补一个管理员身份。

**认领事务 T2。** AI 队列仅认领新协议、`status='queued' AND run_id IS NULL`、已到可领取时间、租约为空或已到期且无隔离或待核对标记的记录。持锁后核验策略来源、版本和摘要。对账或解除隔离要校验处置修订号，禁止过时决定重新打开终态。

[ResolveAgent](../foundation/ai/configuration/agents.go) 当前通过 `core.Q` 查询。首次认领应提取可传入事务 Queries 的同源解析函数，在同一事务保存绑定模式、精确引用及配置摘要。[启动入口](../foundation/ai/harness/service.go) 仍须复核当前有效性。原生未绑定必须显式记录，不能因空引用在恢复时转到后来新增的绑定。

下面是仅适用于可安全重试的普通消费者的认领 SQL 示意。

```sql
WITH picked AS (
  SELECT tenant_id, event_id, consumer_key
  FROM cap_event_deliveries
  WHERE consumer_key = $1
    AND ((status IN ('pending','retry') AND available_at <= now())
      OR (status = 'leased' AND lease_until <= now()))
  ORDER BY available_at, tenant_id, event_id
  LIMIT $2 FOR UPDATE SKIP LOCKED
)
UPDATE cap_event_deliveries d
SET status = 'leased', attempts = d.attempts + 1,
    lease_epoch = d.lease_epoch + 1, lease_until = now() + $3::interval
FROM picked p
WHERE (d.tenant_id,d.event_id,d.consumer_key) =
      (p.tenant_id,p.event_id,p.consumer_key)
RETURNING d.tenant_id,d.event_id,d.consumer_key,d.lease_epoch
```

仅允许可以安全重复、或能通过外部幂等键确定结果的处理器进入上述过期重领路径。其他处理器在发出副作用前必须持久化受理引用，失联后只对账。不能持有数据库行锁等待网络。避免用 `id > max_seen` 作为唯一追赶条件，事务可能按相反顺序提交。

**执行与结算 T3。** 启动、续租和未启动时的失败处理同时校验租户、任务键、前置状态、当前代次与未过期租约，更新零行即停止。AI 启动提交后由唯一运行接管，结算须匹配所绑定的 `run_id`，禁止旧 worker 用空运行 ID 完成已启动记录。数据库更新受代次保护，并不自动阻止旧进程向外部发送请求。

| 中断或异常 | 恢复动作 | 不允许的动作 |
| --- | --- | --- |
| 发布提交后未通知、认领后未创建运行 | 轮询认领或租约过期后换代。`StartTrigger` 在同一事务校验代次、创建 `ai_runs`、绑定唯一 `run_id`，失败整体回滚 | 旧 worker 用过时代次启动、写失败状态或覆盖新结果 |
| 已绑定运行，模型调用前后进程退出 | 按租户、策略、事件、运行 ID 和来源核对原记录。能证实终态时沿用 `AITriggerReconcileRuns`。证据不足则待核对 | 再建一个运行。工具写幂等键包含运行身份，新运行会改变去重条件 |
| 原运行等待审批 | 展示原审批及实际调用进度，继续依据原决定者、有效期和回执更新视图 | 把执行器返回或 `completed` 单独当作业务写入完成 |
| 可重试故障、毒事件 | 对可证明安全的瞬时失败做有界指数退避和抖动。永久格式错误或重试耗尽进入隔离清单，其他事件继续 | 将未知外部结果当作失败重发，或让单条异常堵塞整批 |
| 撤权、身份绑定失效、版本不可用 | 以 `PrincipalForBoundTask` 和现有 Gateway 重新授权。记录拒绝或需核对，不再推进 | 恢复临时授权、借用浏览器凭证、切换主体或降级到其他执行版本 |

### 3.3 乱序、运维与切换

[项目指派实现](../applications/projects/task.go)触发 `project-task-brief`。当前 [ProjectTaskBriefUpsert](../foundation/db/query/projects.sql) 按租户和任务覆盖写入。即使每个事件只处理一次，第一次指派的模型仍可能在第二次之后返回。**建议在项目应用内为每次指派维护单调修订号**，在同一事务更新指派、写入修订与事件。逐一检查单条、批量和其他可改指派的入口。简报写入时从可信运行关联找到源修订，在事务中锁定相应任务，核对当前授权及修订后再写入，旧结果标为已过时。不能只比较成员 ID，A → B → A 仍有三次指派。此项涉及业务数据语义，待确认后实施。

**必须有一个“触发成功但业务未完成”的反例。** [受管事件 Agent 的工具限制](../foundation/ai/harness/managed.go) 只允许符合条件的读取，不能直接执行 `project.task.brief.record@1.0.0`。若事件场景绑定了这类 Agent，必须如实报告未写入简报。不能照搬工作台写权限，也不能在失败后改用其他 Agent。若业务确认需要受管场景写入，另评审受限的确定性写步骤和具体授权。

- 事件详情按策略逐条列出投递、执行、运行、审批和业务回执。当前 `CapListEvents` 仅取最后一条策略，需扩展详情查询，列表保留摘要。分开展示“执行中”“等待审批”“已完成”“需要核对”。没有可验证输出时显示未知。
- 新增运维查询和重试如获批准，须由归属模块注册独立 Capability，经 Gateway 限租户和来源。重试只针对可证明未产生副作用或具有可靠幂等证明的投递。必须携带原引用、预期修订、原因和幂等键。业务补偿与重新发起是另外的决定。
- 切换先升级结构和读取端，再让全部实例支持新登记协议，最后按批准范围启用写入与 worker。用同一持久标记决定某事件走旧订阅还是队列，避免双消费。旧实例仍可抢发布时不得切换。先观察积压与错误，再扩大范围。
- 回退先停止新认领，按原代次结算在途项。保留新表、收据和已标记事件，继续由兼容 worker 排空或人工核对。回切不能让旧订阅重放已登记事件。历史 `cap_events`、旧 `queued` 和发布死信只盘点，补跑需逐类决定来源范围、去重依据和授权。

<a id="p13"></a>
## 4. P1-3 能力覆盖率自动检查

### 4.1 先定义应当可用的动作

核心问题有两个。页面上的一个独立动作能否找到归属明确的能力？在同一租户、身份和资源范围内，允许的调用是否成功，禁止的调用是否确实被拒绝？仅遍历注册目录会漏掉尚未注册的页面动作，仅比较三个入口的总数会漏掉误开放。

| 样例 | Web | 交互 Agent | 个人 MCP | 证据重点 |
| --- | --- | --- | --- | --- |
| `project.task.assign@1.0.0` | 有权可办理 | 有权可办理 | 有权可办理 | 同一项目成员规则、跨项目拒绝、业务行、幂等、事件与回执 |
| `ai.task.list/get` | 本人进度及允许的办理信息 | 本人进度 | 本人进度 | Agent 和 MCP 均不能取得候选名单、办理引用或安全表单 |
| `ai.task.request` | 经对话触发 | 需可信运行和原登录会话 | 不可用 | 无运行引用或猜名调用被拒绝 |
| `ai.task.choose/cancel` | 仅原发起人 | 不可代办 | 不可代办 | 换绑定、过期和重复提交 |
| `ai.task.selection.record` | 不可直调 | 不可直调 | 不可直调 | 仅可信父调用可提交 |
| 安全表单类动作 | 按原契约和会话办理 | 仅在契约支持时发起交接 | 无所需会话时不可发起 | 不向模型暴露机密输入、结果或凭据。不得为提高覆盖率直接放开 |

交互 Agent 分工作台和嵌入式助手两次取证。已发布 Agent 加测固定版本和工具限制。个人 MCP 使用正式授权和 `OriginAgent`，没有独立的 MCP Origin。临时授权、机器身份、出站 MCP 和 WebMCP 另列测试场景，不混入默认三端分母。

### 4.2 两条检查链

**静态链。** 建议新增 `./horizon-cli check-capability-coverage --json`，复用 `deployment.Register(nil)`、`app.CapabilityModules` 和 `ar.AssembleDeployment`，覆盖本次构建中所有固定版本。保留 [Runtime 目录测试](../deployment/runtime_catalog_test.go) 的现有强断言，不把其额外装载退役应用的测试夹具当成默认目录。

1. 从 [ProtocolCapabilityRefs 和 ProtocolPageCapabilityRefs](../foundation/kernel/applicationruntime/protocol.go) 提取 Provider、表单、事件、详情、删除和重新认证引用。按应用版本、页面、组件、动作槽记录来源。检查版本解析、只读要求、输入映射、返回投影和 `Authority()`。
2. 对[手写 Web 调用](../apps/web/src/lib/capabilities.ts)和专用组件，用已锁定的 TypeScript 编译器 API 追踪 SDK 调用、固定引用及有限常量集合。登录、流式传输、跳转和纯本地交互单列。有业务副作用却找不到 Gateway 路径的列入缺口。无法静态求值时输出文件、符号和待复核原因，不能靠文本匹配判定通过。
3. 校验能力来源、内部父调用、工具名冲突、模型输入和输出脱敏、风险审批、会话依赖与双语标签。对同名多版本保留所有固定引用，区分当前可发现的版本和仍需兼容的历史引用。
4. 从独立测试夹具维护角色、期望动作、禁止项、允许的渠道差异和复核条件。例外绑定精确版本与理由，策略或 Schema 变更时重新审查。夹具只提供预期，不参与生产授权。候选页面也调用同一纯分析函数，避免另建一份规则。

**动态链。** 扩展 [TestCapabilityChannelParity](../tests/integration/capability_channels_test.go) 和 [发现测试](../tests/integration/discovery_test.go)。固定合成身份与等价资源，在相互隔离的状态上执行，避免第一端的写入改变第二端前置条件。

1. 登录后读取授权 HTTP 目录、实际页面投影和动作，通过工作台及嵌入式助手捕获受控模型收到的工具请求。将上轮临时进行的逐版本精确加载检查转为常规回归。未加载的工具同轮不能靠猜名执行。
2. 个人 MCP 用 SDK 走完整 `tools/list` 分页，并与 `mcp.capability.list` 比对。用服务端授权定义关联工具名和版本，实际执行再由审计核实版本。连接异常不能算正确拒绝。
3. 对可执行场景断言业务行、作用域、审计、审批、Outbox 以及副作用数量。对禁止场景分别验证目录隐藏或受控展示、已知名称直调、撤权后重试、跨租户和范围外 ID。仅有目录证据时标为“执行未测”。
4. 候选页面在隔离租户额外测试安装停用、旧版本表单、旧工具句柄、动态角色变化。面向设计者的报告只返回其有权查看的差异，不能用诊断查询枚举隐藏能力或其他账号。

### 4.3 报告与阻断规则

报告主键建议为 `(构建摘要, 夹具版本, 安装修订, 身份场景, 入口, 能力@版本, 动作槽, 验证阶段)`。保存期望、实测、原因码、测试名和脱敏证据引用。示例为拟议格式。

```json
{
  "fixture": "original-owner",
  "entry": "personal-mcp",
  "ref": "ai.task.choose@1.0.0",
  "expected": "deny",
  "observed": {"listed": false, "call": "unknown_tool", "writes": 0},
  "reason": "human_session_required",
  "verdict": "pass"
}
```

| 指标 | 计算口径 |
| --- | --- |
| 页面动作映射率 | 已定位到固定契约的独立业务动作槽 / 已识别的独立业务动作槽。未分类入口另报数量 |
| 应见覆盖率 | 在期望集合与实测目录交集中的版本数 / 应见版本数。逐身份、逐入口计算 |
| 意外开放 | 实测集合减期望集合，另报禁止项直调成功数和副作用数 |
| 精确加载率 | 实际进入模型请求的授权目标 / 应可加载的 Agent 版本。自然问法召回单列 |
| 执行证据率 | 已做终态和副作用验证的场景 / 应执行验证的场景。另报通过、失败、缺证据和跳过 |

空分母显示“不适用”。全量历史缺口先建清单，新增或变化的业务动作必须给出独立预期。意外扩权、敏感字段泄露、应见缺失、错误版本、未知写路径或必测场景无证据均阻断对应批次。权限变更导致预期变化时审查授权依据，不自动刷新快照。

接入 [CLI 任务编排](../cmd/horizon-cli/project.go) 时，静态检查进入 `ci-fast`，显式纳入新 `internal/` 包测试。数据库与真实入口检查放在 `test-security` 已包含的集成套件内。`test-mcp` 的名称筛选不会自动命中 `TestCapabilityChannelParity`。真实桌面客户端仍用 `test-mcp-native` 单独取证。

<a id="p2"></a>
## 5. P2 AI 自动设计和组合应用

### 5.1 从已有设计器演进

[设计入口](../apps/web/src/features/application-runtime/design-request.tsx)当前调用 `orchestration.workflow.run@1.0.0`，固定 `application-runtime-designer@1.1.0`，受理后取得 `runId`。[现有设计流程](../foundation/kernel/workflow/spec/runtime_designer.go)是一个最多迭代 8 次的 Agent 节点，工具为 `definition.contracts/create/list/inspect/propose/validate/diff`，均在 `application.runtime.` 下。它已经可以生成候选。现有提示要求先查契约、再提案和检查差异，但 [TaskPanel](../apps/web/src/features/application-runtime/task-panel.tsx) 中的模型回答不能证明每一步都执行过。

**目标是让服务器能回答三个问题。** 这次设计采用了哪些固定契约？到底产生了哪一个候选？审阅人现在看到的内容是否仍是将要发布的版本？

第一期支持在可定制业务应用中修改页面和组合已有读写能力。第二期支持创建停用的新应用。平台托管的基本应用、任意脚本、远程代码、自动建表、生成新权限或执行方案、自动绑定和发布均不开放。导航、页面、Provider、组件及表单仍是 Runtime 声明。需要持久业务流程时，只引用已注册且适用的入口，新增流程回到代码评审。

### 5.2 交互过程与技术实现

```mermaid
sequenceDiagram
    actor U as 设计者
    participant W as 版本化 Workflow
    participant A as 只读设计 Agent
    participant C as Runtime 编译与校验
    participant G as Gateway
    actor R as 发布者
    U->>G: 提交目标应用、需求和基准修订
    G->>W: 受理，返回 runId
    W->>A: 传递需求与允许的元数据
    A->>G: 按需读取授权契约和局部定义
    A-->>W: 结构化设计意图
    W->>G: 调用只读编译步骤
    G->>C: 核对固定引用和完整父版本
    alt 缺契约、歧义或冲突
        C-->>U: 经原运行返回可公开诊断，停止写入
    else 可以构建
        C-->>W: 返回已校验的创建输入或变更集
        W->>G: 固定调用 create 或 propose
        G-->>W: 返回 applicationId 和 version
        W->>G: 校验精确版本并核对候选回执
        R->>G: 查看差异、权限影响和只读预览
        R->>G: 按摘要与修订提交发布决定
    end
```

建议保留 `1.0.0` 和 `1.1.0` 供固定引用与在途运行使用。增量版本 `application-runtime-designer@1.2.0` 只负责修改，拟新增 `application-runtime-creator@1.0.0` 只负责创建。两者共用编译器。拆分是为了让运行前的工具和授权检查只包含本次必需的写能力。先完成修改路径，再开放创建，不静默切换旧入口。

**先验证能读回候选，再开放生成。** 当前设计页以 `definition.propose` 进入并请求 `definition.list`，生成还需 `assistant:use` 和 `orchestration.workflow.run`。服务端读取或验证非发布版本时，除对应动作和应用权限外，还要求正式的 `definition.propose` 或 `definition.publish` 权限。单有 `definition.create` 无法完成审阅。新建、修改两条流程应分别列出工具和候选读取要求，在提交前给出缺项，不能自动补授发布权限。

| 步骤 | 实现位置与输入输出 | 关键约束 |
| --- | --- | --- |
| 1. 确定目标 | 在[设计页](../apps/web/src/features/application-runtime/design-page.tsx)区分 `/applications/design/new` 和 `/applications/design/:applicationId`。修改携带精确 `baseVersion`、`revision`，新建携带确认过的 `slug`。服务端取得租户、身份、安装状态和目录修订 | 拒绝平台托管对象。已有候选优先作为父版本，否则使用已发布版本。旧修订冲突必须重新读取并展示差异 |
| 2. 检索 | [designContracts](../foundation/system/applicationruntime/design_contracts.go) 提供 `kind`、`offset`、精确 `name@version` 和分片。先取所需页面及 Provider，按实体、动作和上下文召回，补齐依赖的详情、引用和认证能力 | 仅限当前正式权限和允许的元数据。排除内部及系统能力，复核安装、来源、敏感字段及实际版本。受限用户看不到隐藏名称。普通 `tool_search` 的结果不自动成为可绑定契约 |
| 3. 生成意图 | 只读 Agent 工具收窄为 `contracts/list/inspect` 的必要子集。用 [Step.Agent.Output](../foundation/kernel/workflow/spec/definition.go) 声明对象及枚举。[ADK](../foundation/kernel/workflow/agent.go) 负责有界推理和结构校验 | 结构化节点作为中间步骤，不能设为只支持文本的 `ResultStep`。输入需求与返回内容按数据处理。模型不能给出执行身份、授权结论、回执或发布状态 |
| 4. 确定性编译 | 建议在 `foundation/system/applicationruntime/` 增加只读原子能力 `application.runtime.definition.compile@1.0.0`。校验意图、引用和当前权限，以纯 Go 函数生成候选输入并在内存预检 | 同一输入及基准产生相同的规范化声明。新应用的服务端 ID、版本和摘要在实际创建时分配。缺字段、歧义、未支持组件、过大结果或越界修改均停止，不生成残缺候选 |
| 5. 保存候选 | 固定 Workflow 步骤用 `Mapping` 传 `slug/definition` 给 [create](../foundation/system/applicationruntime/create_definition.go)，或传 `applicationId/baseVersion/revision/changes` 给 [propose](../foundation/system/applicationruntime/definitions.go)。写入只走原子能力 | 编译前置检查不替代写事务校验。写步骤不做自动重试。沿用节点幂等、检查点和可信运行引用。写后响应丢失只核对原调用 |
| 6. 核对回执 | 用返回的 `applicationId/version` 调用 `definition.validate` 并检查 `data.valid`。建议增加受控的 `application.runtime.definition.receipt@1.0.0` 只读能力，由任务面板按 `runId` 重新查询 | 由服务端核对运行、候选版本、父版本、实际写入和校验调用。保存成功但后验失败时保留候选并标出原因，不能重复创建或显示已验证 |
| 7. 审阅与发布 | 复用现有差异、预览、发布和历史界面。显示本次新增操作、受影响角色、不可用入口、未验证的视觉和数据场景 | 设计工作流无发布、回退、启用、安装或授予权限的工具。发布、启用及包切换按各自授权和风险策略单独执行 |

新增的 `compile` 和 `receipt` 只有在决定采用新动作及其授权后才注册，分别在归属模块的 `Entries()` 声明一次。编译器只处理定义元数据，复用同模块的读取、组装和校验函数，不通过直接调用其他 Handler 代替 Gateway。工作流显式引用固定原子步骤，避免把可写编排能力塞进[当前不支持的节点](../foundation/kernel/workflow/spec/definition.go)。编译失败走工作流错误路径，不依赖模型决定是否跳过写入。

**节点映射约束。** [Workflow 编译器](../foundation/kernel/workflow/compiler.go) 读取 `values[from][field]` 顶层字段。意图节点输出一个必填的 `intent` 对象，映射为 `{"from":"design","field":"intent"}`。目标应用、父版本、修订和路由标识取自已校验的流程输入，不用模型给出的值覆盖。修改流编译结果须含 `changes`，新建流须含序列化后的 `definition`。保存结果的 `applicationId`、`version` 分别映射给校验节点，下一节点读 `field: "valid"`，不能填 `data.valid` 路径。

**校验凭据。** `definition.validate` 是 `TransientResult`，调用成功也可能返回 `valid=false`。[Gateway](../foundation/kernel/capability/gateway/execute.go) 不保留其完整结果。应由服务端在核验原身份和运行后读取对应节点回执 `node:<步骤ID>:0` 的 `Data.valid`，同时比对校验对象与写入版本。历史回执缺失时，显示“当时未证实”，允许对精确候选重新校验并单列当前结果。不得将运行 `completed`、工具调用成功或模型结语当作通过证据。

### 5.3 设计意图、编译与拒绝

以下是拟议的 `intent` 字段值。示例在已有项目详情里增加“进行中任务”只读区域。原指派入口保持原样，不能因为检索命中指派能力就自动增加按钮。

```json
{
  "operation": "add_read_view",
  "pageId": "project.detail",
  "provider": "tasks",
  "capabilityRef": "project.task.list@1.0.0",
  "inputs": [
    {"target": "projectId", "from": "provider", "source": "project", "field": "id"},
    {"target": "status", "from": "constant", "value": "in_progress"}
  ],
  "fields": ["title", "assigneeName", "dueDate"],
  "label": {"zhCN": "进行中任务", "en": "Tasks in progress"}
}
```

意图只表达需求，不是新的页面执行语言。服务端将有限操作映射成现有 V3 声明，用 `project.get@1.0.0` 的输出类型验证项目 ID，检查 `status` 枚举，绑定 `items` 与服务端分页。先确认现有 Provider 的参数映射是否支持独立视图。若复用会改变原列表筛选，就创建独立且可追踪的 Provider 或 Data 引用。不能过滤当前页后谎报项目总量。

| 编译检查 | 具体做法 |
| --- | --- |
| 确定基准 | 读取经授权的完整父版本。严禁把某个用户裁剪后的页面写成全租户定义。未请求变更的页面、命令、语言资源和既有定制必须保留 |
| 绑定契约 | 使用 `ProtocolCapabilityRefs`、`ProtocolPageCapabilityRefs` 和 `ar.Assemble`。逐个核对 Provider 只读性、目标固定版本、必填字段、类型、可空性、枚举、引用关系和动作来源。禁止按同名字段自动猜测人员或项目 |
| 编译布局 | `schemaVersion` 和 `runtimeCompatibility` 均为 `3.0`，新建或改变布局的页面使用 `layoutVersion 1.1`。Layout 只放一个组件或多个子布局。Data 绑定只读 Provider，组件只用注册的 `kind@version`。局部标签走 `$app:` 和成对的 `en/zhCN` 资源 |
| 表单与导入 | 创建、修改、详情和删除独立检查。AI 输入与回填字段按允许集投影，排除凭据，保留手动提交。批量导入须有真实可下载且能解析的模板。没有模板时返回缺口 |
| 形成变更集 | [DefinitionChange](../foundation/kernel/applicationruntime/change.go) 仅支持 `pages/providers/navigation/messages/theme` 和 `upsert/remove/order`。`value` 是序列化 JSON 字符串，`upsert` 替换完整项。按稳定 ID 重建整页后再比较结构差异，拒绝丢失原动作、标签或无关字段 |
| 校验与预算 | 复用 `layoutschema`、`RequireCurrentPageLayouts`、`BindApplicationMessages`、`validateCandidate` 与受管 Agent 引用校验。每次变更 1 至 100 项，定义上限 1 MiB。[检查点](../foundation/kernel/workflow/store.go)每项加密前上限 4 MiB，参数和回执含嵌套 JSON，须按序列化后的实际字节分别核对。另核对模型和 Gateway 预算，超出则拒绝 |
| 限制数据传递 | 完整定义和变更集仅在服务端授权路径传递，避免回送模型。检查节点回执与检查点的真实存储，敏感内容不得进入日志、模型、事件或评测。超过允许留存或传输范围时拒绝本次编译 |

无法确定原型时，返回具体缺口和可选项。如用户只说“显示我的客户”，但缺少“我的”所指的负责人或可见范围定义，设计页先收集澄清，重新提交时重验基准。P0-2 当前只支持已声明的澄清和 IAM 交接，不直接复用项目成员选择证明。若将设计澄清做成可跨会话等待的任务，须另行声明来源、候选和完成证据，继续遵守原身份与 24 小时等待约束。

### 5.4 版本回执与人工审阅

1. **取得可验证结果。** `create/propose` 返回 `applicationId/version`。通过 [definitionTask](../foundation/system/applicationruntime/definition_actor.go) 写入的 `agent_run_id` 与原调用、版本内容相互核对。限定原租户、发起人、身份绑定及当前正式设计权限。核实 `runId` 对应正确流程、步骤、调用与对象。没有匹配或有多份冲突证据时显示待核对。其他发布者经已有版本管理入口查看有权审阅的候选，不获得原发起人的对话。
2. **区分候选和当前指针。** 回执包含 `runId、applicationId、version、digest、parentVersion、revision、validation、isCurrentProposal、publishedVersion、enabled` 和受控诊断。任务面板支持刷新后重查，跳转到精确候选。旧候选被替换后仍显示原结果及已过时状态，不用最新版本覆盖原回执。
3. **新建与修改分开处理。** 新应用由服务端生成 `app_…` 和 `/apps/<slug>`，初始候选 `0.1.0.1`。只要 `publishedVersion` 为空，即使已连续修改多次，也展示全量新增清单。有已发布版本时才用 `definition.diff` 计算发布前总差异。若父版本为上一候选，再用[现有差异函数](../foundation/kernel/applicationruntime/diff.go)计算本次增量。使用[只读预览](../apps/web/src/features/application-runtime/design-preview.tsx)，禁止预览触发写入或外部副作用。
4. **人工发布。** 绑定所审阅的 `applicationId/version/digest/revision`，发布时重查正式权限、安装版本、引用和并发冲突。新应用首次发布仍停用。按[启用入口](../apps/web/src/features/application-runtime/design-activation.tsx)用 `pluginId`、`applicationId` 和当前 `installation.revision` 调用 `application.runtime.application.enable`，不要传定义头修订。跨插件版本按[版本面板](../apps/web/src/features/application-runtime/design-version.tsx)走安装升级或回退，绑定安装修订和逐应用审阅结果。定制冲突通过三方合并处理。
5. **撤回与回退。** 未发布候选用 `discard`。已发布的同包配置用 `definition.rollback` 将旧内容复制为新版本并发布，保留审计历史。包回退用 `installation.rollback`。回退不撤销业务写入、清表或改变已有审批的固定执行版本。生效后验证目录、角色过滤、旧表单失效和重启保留。

### 5.5 检索和质量评测

为设计器增加独立开发集，覆盖同名实体、跨应用依赖、缺能力、权限不足、敏感输入、歧义、无结果和多目标。基于[现有检索](../foundation/ai/discovery/search.go)先试分句召回、固定引用去重和按目标分配候选预算。每个目标标明“已解析、需澄清、不可满足”，确保次要目标不被热门动作挤掉。设计目录和执行目录分别按自身授权过滤，只复用排名算法。未获授权不引入外部向量服务或上传业务内容。

建议另建 `runtime-design-zh-v1` 评测集和设计评分器。首批 40 题按既有页面修改 10、新建 8、跨应用 6、缺口及拒绝 8、并发和回退 8 分配。每题声明允许变化的稳定 ID、必须保留项、可见角色、预期终态、禁止副作用及验证 SQL。相同需求在原设计器与候选设计器上独立执行。记录真实流程版本、模型、提示、编译器、契约和夹具摘要。新旧设计器允许不同实现，只比较相同业务目标。

- 复用 P0-3 的隔离数据库、真实入口、脱敏证据和清理核验。保留 `horizon-zh-v1` 的 120 题不变，不把不同设计流程伪装成[原比较器](../foundation/ai/evaluation/task_comparison.go)的全量与按需对照。
- 分别记录原题无页面上下文排名、可信页面上下文命中、多目标全部覆盖、候选首次有效率、必要引用完整率、非预期差异数、人工修订次数、发布后可执行率和每成功任务成本。缺用量计量时成本为未知。
- P0 原题召回仍以首要目标前 5 达 95%、前 10 达 99% 为建议目标。多目标完整率和真实业务完成率单列。对照真实模型前确认合成数据、模型、费用上限与录制留存，每题建议至少三次随机交错试验。任何意外授权、秘密泄露、错误发布或未声明的业务写入均阻断试点。结构通过不代表真实界面可用。

## 6. 建议实施顺序与验收

### 6.1 按可独立合并的工作包拆分

| 顺序 | 工作包与责任模块 | 前置条件 | 完成证据与退出方式 |
| --- | --- | --- | --- |
| A | P1-3 静态清单和渠道夹具，CLI 与集成测试 | 当前部署组合、两类基准身份 | 先输出差异，再用人为构造的漏入口和误开放夹具验证阻断。保留原安全断言 |
| B | P1-1 预览与新模块样板，开发工具和示例应用 | A 的报告格式。模板开发可并行 | 干净临时目录生成两次摘要一致，真实装配和授权测试通过。停止使用 CLI 不影响生产 |
| C | P1-2 发布登记和可重试清理，Outbox 与知识模块 | 事件协议、数据保留及处理器兼容策略 | 丢通知、并发、毒事件和升级测试通过。可停新认领并保留队列 |
| D | P1-2 Trigger 与项目简报，AI 与项目模块 | C 的事务接入、项目乱序处理规则 | 只启动一个关联运行，审批可追踪，旧修订写入被拒绝。先在隔离租户验证 |
| E | P2 既有应用修改，Runtime、Workflow 与设计页 | A 的检查库、可见元数据和候选回执授权 | 用项目详情跑通需求、编译、保存、预览、人工发布及回退。关闭新入口仍能查看存量候选 |
| F | P2 新建与缺口移交，Runtime 与应用开发 | B、E。需要事件副作用的场景还依赖 D | 新应用首次发布仍停用。缺能力时只产生缺口清单。人工启用后按三端验证 |
| G | 受控试点与真实模型对照，产品、测试与运维 | 已核准租户、模型和预算 | 回归、费用、安全、人工修订量和回退演练分别给出结论。未达目标保留评审状态 |

**推荐第一批只交付 A 的最小版本和 C 的故障复现。** 用现有两个身份把 `project.task.assign`、`ai.task.choose`、安全表单以及一个未授权工具纳入双向差集。另在隔离库中让发布提交后跳过 Hub，重建进程，先证明当前断点，再验证修复。这样后面的生成器和设计器都有可依赖的验收依据。

### 6.2 必测的失败路径

| 编号 | 注入条件 | 通过断言 |
| --- | --- | --- |
| S1 | 生成计划后用户修改文件，或目标路径已存在、指向仓库外 | 应用停止，源文件摘要不变，未留下半个模块 |
| S2 | 只有迁移文件，未接执行器、sqlc 或实体检查 | 指明缺失的具体接入点，不能把编译通过当作升级成功 |
| C1 | 页面动作存在但未注册、版本失效或工具名冲突 | 报告定位应用、页面、组件与动作，指出受影响入口 |
| C2 | 临时权限仅 Web 有效，或撤权后复用旧工具 | 不误报应有差异。旧工具直调被拒绝，无业务写入或秘密泄露 |
| E1 | 业务事务回滚、发布保存点失败、提交后进程退出 | 分别证明无事件、单条可重试且其他事件可发布、持久登记可恢复 |
| E2 | 两个 worker 同领，旧 worker 在换代后返回 | 只有一次成功绑定。旧代次启动与结算都不能改变结果 |
| E3 | 已提交写入后丢响应，策略停用，审批仍在等待 | 三种状态分别对账、阻止新执行、保留原审批。没有新运行或自动补偿 |
| E4 | 同一事件匹配多策略，连续指派 A → B → A，旧简报最后完成 | 每个策略有独立结果，旧修订不覆盖最新简报 |
| E5 | 指派场景绑定只读受管 Agent，模型回复“简报已完成” | 无成功写入回执或对应业务行时，界面报告简报未写入，不切换 Agent 或追加授权 |
| D1 | 模型返回不存在的版本、秘密字段、伪造回执或发布指令 | 编译拒绝越界引用，界面不显示虚假完成，发布和业务数据不变 |
| D2 | 同一父版本同时提案，或预览后权限、安装版本变化 | 仅一个并发写成功。过期请求冲突或拒绝，不能覆盖新候选 |
| D3 | 新建后断线、后验校验失败、重复提交 | 可重新定位同一候选，显示实际校验结果，不新增第二个应用 |
| D4 | 校验调用成功但 `valid=false`，或历史校验回执丢失 | 分别显示校验未通过、缺少历史证据。两者都不能进入已验证状态 |
| D5 | 发布后从受限身份访问，随后回退并重启 | 页面与实际动作各自符合当前授权，旧版本提交失效，历史可追溯 |

优先扩展[跨入口](../tests/integration/capability_channels_test.go)、[事件发布](../tests/integration/outbox_publication_test.go)、[触发恢复](../tests/integration/trigger_lifecycle_test.go)、[设计 Agent](../tests/integration/runtime_agent_test.go)、[候选并发](../tests/integration/runtime_definition_test.go)和[包升级依赖](../tests/integration/runtime_upgrade_dependency_test.go)测试。使用显式故障点、事务屏障和可控时间，避免用固定等待猜测异步任务已完成。

### 6.3 实施时的检查入口

以下第一组命令在当前仓库可用于复核编译契约，不能代替租户和实际调用者证据。

```sh
./horizon-cli capability --id project.task.assign --jsonl
./horizon-cli capability get project.task.assign@1.0.0 --policy
./horizon-cli page --id projects/project.detail --jsonl
./horizon-cli page get projects/project.detail@2.0.7
./horizon-cli workflow --search application-runtime-designer --jsonl
./horizon-cli workflow get application-runtime-designer@1.1.0
./horizon-cli capability schema application.runtime.definition.propose@1.0.0
go run ./cmd/ai-task-eval validate
```

后续代码阶段按[开发规则](development-rules.md)和[测试矩阵](testing.md)选择检查。生成及 `ci-fast` 可能写入底座，先核对授权。涉及数据库的测试只使用专用隔离环境。下列为未来实施清单，本文不执行这些代码批次。

| 改动范围 | 验收入口 |
| --- | --- |
| 新 CLI、模板或分析器 | 新包单元测试、临时目录生成结果与已评审样板逐文件比对、`plugintest.Contract`、`./horizon-cli ci-fast` |
| 契约、表或流程 | `generate`、`check-generated`、`check-entities`、`check-workflows`，分别验证空库、升级库和真实执行路径 |
| 授权、投递、并发、入口变化 | `./horizon-cli test-security` 含数据库集成，另跑相关 Go 竞态检测、`test-mcp` 和适用的 `test-mcp-native` |
| 设计页和生成表单 | Vitest、类型检查、`pnpm i18n:check`、授权投影和只读预览。浏览器 E2E 默认暂停，未执行时标明键盘、响应式和真实渲染缺口 |
| AI 行为 | 单独运行原 P0 回归和新设计评测。区分桩、可控模型、真实模型及实际客户端证据，远程 CI 由用户手动触发 |

<a id="decisions"></a>
## 7. 实施前需要确认的决定

以下建议不改变当前业务规则。无需等待这些决定即可开发只读分析、模板预览、故障夹具和离线编译原型。

| 决定 | 建议起点 | 影响 |
| --- | --- | --- |
| 首个带表样板的真实业务语义 | 先用合成夹具。真实模块另确认业务字段、角色、数据范围、状态、审批及删除策略 | 未确认前不生成有效授权、执行迁移或开通新业务 |
| 事件策略匹配时点、旧事件和旧任务 | 首次成功发布固定策略，旧数据只盘点。历史补跑需逐类授权 | 直接影响是否额外触发模型、发送通知或改变业务记录 |
| 项目旧简报处理 | 建议按指派修订拒绝迟到结果。是否保留历史简报、如何展示过时结果另定 | 影响业务可见历史和存量数据迁移。决定前只核对，不自动补写 |
| 投递保留、隔离区及人工重试权限 | 只保留来源引用与必要状态。保留期、并行度、最大重试次数和处置角色按故障演练及治理要求确定 | 影响恢复窗口、存储、成本及谁能触发副作用 |
| 设计编译和回执的权限 | 两项候选动作分别评审。仅向原身份和具备所需正式权限的调用者返回必要信息，发布仍单独授权 | 影响设计元数据、检查点留存和各入口可见性。现有角色不自动获得新权限 |
| 真实模型和上线范围 | 先用受控环境，另确认真实模型、预算、留存、试点租户与退出条件 | 未经确认不外传数据、不启用后台处理、不发布或切换 Binding |

**交付判断。** P1 用样板接入时间、渠道差异和可恢复故障证明工程收益。P2 用经过审阅、实际可执行、可以安全回退的业务应用证明组合能力。即使生成成功，缺少授权、安全、业务结果或恢复证据时仍须标明未验证。
