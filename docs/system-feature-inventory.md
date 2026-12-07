# 系统功能清单（Capability-Centric 全量盘点）

> 生成依据：对仓库各模块能力注册源码（`Entries()`、`Definition`、`entity_*.go`、kernel 网关与策略、前端 features）的只读调研。
> 架构基线：**业务能力（Capability）是系统唯一契约**，所有可独立执行的动作（HTTP、页面按钮、定时任务、事件消费、Agent/MCP）都注册进模块 `Entries()`，经唯一入口 `POST /api/capabilities/{name}/invocations`（Capability Gateway）执行。
> 闭环模型：`业务能力 → 业务事件（Outbox）→ AI 行为（Trigger/Agent）→ 业务能力`。

---

## 0. 全局横切规则（适用于所有模块）

| 规则 | 说明 |
|---|---|
| 统一执行入口 | 所有业务写走 Gateway：身份 → 父能力/来源限制 → 权限 → Schema → 幂等去重 → 风险/审批策略 → 执行（TxExecutor 事务 + Outbox）→ 审计 |
| 风险分级（确定性代码，模型意见不可改变） | human（页面/API/审批恢复）调 high：直接执行；自动化来源（Agent/Workflow/Event/能力互调）调 high：强制人工确认；critical：自动化一律 forbidden，人类需第二人审批（四眼，禁自批） |
| 幂等 | 写能力统一 `Required`，Scope 为 `tenant+<操作/资源>+key`；重放比对账号/输入摘要/版本，不匹配即 `conflict` |
| 事件 | 业务成功事件与业务数据同事务写 `cap_outbox`（至少一次投递），消费端按 `(tenant_id, event_id)` 去重；事件带 `correlationId/causationId/triggerDepth`（MaxDepth=8）防循环 |
| 租户与范围 | 租户/账号/部门来自可信 Principal；查询强制租户条件，详情强制账号条件 |
| 敏感字段 | `cap_invocations.input` 只落 Loggable 白名单；凭证/正文/个人信息不进日志、错误、导出、trace；审批 API 只返回脱敏投影 |
| 审批不放大权限 | 审批通过后用 `PrincipalForTask` 重建申请人身份并重查权限；决策是条件更新，重复/过期/跨租户一律 conflict |
| AI 独立生命周期 | `ai_runs` 记 AI 任务，`cap_invocations` 记业务调用，correlation id 关联；AI 失败不回写已成功的业务动作 |

权限代号说明：`Risk`（low/medium/high/critical）+ `Approval`（Auto=自动放行 / Confirm=需人工确认，对自动化来源 high 必 Confirm / FourEyes=四眼双批）。

---

## 1. 平台内核（kernel）— Gateway、审批、事件、元数据、流程引擎

模块定位：能力 Gateway、注册中心、策略、事件、元数据与编排引擎，是所有模块的公共运行时。

### 1.1 Capability Gateway（kernel/capability/gateway）

| 功能 | 功能描述 | 权限/角色 | 依赖/规则 |
|---|---|---|---|
| 统一调用入口 | HTTP `POST /api/capabilities/{name}/invocations`，Origin=HumanUI；另有 Definitions / Entities / Invocations / Approvals / Events 只读投影接口 | 需已认证会话 | 纯投影适配层，不含业务逻辑；错误映射稳定 IAMProblem 码 |
| 身份校验 | `identity.Current` 从服务端会话取 Principal，缺失即 `unauthenticated`；客户端 tenant/部门参数不能决定身份 | 所有已认证账号 | — |
| 请求校验 | 校验能力名、Origin 枚举、TriggerDepth∈[0,8]、correlation/causation 长度与换行过滤 | — | MaxDepth=8 硬上限 |
| 父能力/来源限制 | `parent:` tag 仅接受网关注入的指定父能力；`manual-only` 仅接受 human_ui/api/approval；`internal-only` 仅接受 OriginCapability | — | 不信任客户端传入的父身份；拒绝记 observation |
| 权限校验 | Principal 权限 + Caller.Grants 双重检查，deny 优先 | 能力声明的 Permission | 拒绝记 observation、返回 forbidden |
| Schema 校验 | 按能力 `Input` JSON Schema 校验请求体 | — | 失败 `invalid`；幂等键缺失 `invalid` |
| 幂等去重 | 按 (tenant, capability, key) 查 `cap_invocations`，比对 account/digest/version；并发竞争短等待后返回胜者结果 | — | 账号/摘要/版本不匹配 → `conflict` |
| 风险策略 Admit | 确定性代码规则（见第 0 节）；high 即使漏声明 Confirm 也默认确认，不静默降级 | — | `ApprovalForbidden` 能力直接拒绝；OriginApproval 重入免审（前提是已重建并复检权限） |
| 审批受理 | requestApproval：同事务创建 `cap_invocations`（awaiting_approval）+ 审批卡（TTL 10 分钟，上限 1h）+ 状态回写 | — | 同 payload+actionKey 已有待审卡则复用；input 落 Redact/Loggable 白名单 |
| 执行 | 优先 TxExecutor：业务数据 + Outbox 同事务提交；非事务 Handler 成功后另起事务写 Outbox（已知 best-effort 边界）；TransientResult 不落结果 | — | 无事件的非只读能力报 `event_missing` |
| 调用审计 | `cap_invocations` 全生命周期状态（executing/succeeded/failed/cancelled/awaiting_approval）+ 时长 + trace | 查询强制 tenant+account（本人轨迹） | kernel/audit 提供只读投影 List/Get/ListByCorrelation |
| 能力目录与发现 | Definitions / Discover（按 caller 过滤）、AutomatedDefinitions（自动化目录，排除 manual-only/internal-only）、Entities 元数据投影 | 按 caller 权限过滤 | registry 启动校验版本/Handler/工具名冲突，失败即部署错误 |

### 1.2 审批工作流（kernel/approval + gateway.Decide）

| 功能 | 功能描述 | 权限/角色 | 依赖/规则 |
|---|---|---|---|
| 审批卡存储 | `cap_approvals`：pending/approved/rejected/expired/executed/failed；在调用方事务内创建 | 本人可见自己的卡；持 `capability:approve` 者可见全部（reviewer） | TTL 10 分钟 |
| 审批决策（Decide） | 条件更新精确一次：approve 后用 `PrincipalForTask` 重建申请人身份执行并重查权限；reject 则 invocation→cancelled | 本人可自审 Confirm 卡；FourEyes 禁自批；他人卡需 `capability:approve` | 重复/过期/跨租户一律 `conflict`；过期触发 Expire 清理；已取消 run 的卡不再执行 |
| 脱敏投影 | 审批 Arguments 持久化原输入，API 只返回脱敏投影 | — | 凭证不进日志/导出/trace |

### 1.3 事件 Outbox / Event Hub / AI Trigger 分发

| 功能 | 功能描述 | 权限/角色 | 依赖/规则 |
|---|---|---|---|
| 事务 Outbox（kernel/outbox） | `AppendTx` 业务事务内写 `cap_outbox`，带因果链字段；Relay 每 500ms 批量 20 条、最多重试 5 次发布进事件日志 | 系统内部 | 至少一次；消费端 (tenant_id,event_id) 去重 |
| Event Hub（kernel/eventhub） | 持久业务事件日志 + 进程内 fan-out，订阅者独立 goroutine 执行（panic 隔离） | 本人或 reviewer 可见 | 不假设顺序 |
| AI Trigger 引擎（ai/triggers） | 事件→Agent 策略分发，详见 §6.4 | 以事件账号重建的身份执行 | (policy+event) 唯一去重 + depth 限制 |

### 1.4 元数据与实体模型（kernel/metadata）

| 功能 | 功能描述 | 权限/角色 | 依赖/规则 |
|---|---|---|---|
| 实体模型校验 | 从迁移解析表/列/外键，对照能力目录派生实体视图，执行 E1–E10 校验（`make check-entities`）；状态转移 Transition 必须绑定能力 | 构建期/离线工具 | 声明与迁移漂移即失败 |

### 1.5 持久化流程引擎（kernel/workflow + system/orchestration）

| 功能 | 功能描述 | 权限/角色 | 依赖/规则 |
|---|---|---|---|
| 流程定义冻结与预编译 | 流程源为 Go `workflow.Definition`（Step 列表，≤64 步），启动时 JSON round-trip + hash 冻结并预编译 Eino 图 | 系统内部 | manifest hash 不匹配当前注册定义 → `version_mismatch` |
| 节点类型 | ① capability 步（固定 version，必须解析到 LayerAtomic 能力）；② poll 步（仅只读能力，MaxSteps≤100 有界轮询）；③ when 条件分支（同 from+field 互斥分支组，声明序首个匹配）；④ agent 步（instruction + 固定版本白名单工具 + MaxIterations≤20 + 可选结构化 Output）；⑤ compensation 补偿（仅 EffectCompensable 原子能力，只可引用 input 与自身前向结果） | — | 语义校验：依赖图无环；按能力 Reads/Writes 指纹检测未排序资源冲突；自动重试（≤5）仅限只读原子步 |
| 流程执行状态机 | ai_runs.status：running → awaiting_approval（Eino interrupt 且有 pending 审批）/ running / completed / cancelled / failed（forbidden、invalid、version_mismatch、unavailable、manual_recovery_required 等） | — | 执行时 `PrincipalForTask` 重建身份并复检 `orchestration:run`；60s 租约崩溃过期即重试；receipt 抑制已提交效果（至少一次+幂等恢复）；失败先跑补偿，补偿失败→manual_recovery_required |

---

## 2. 身份与治理（system/identity、governance、settings、dictionaries、files、notifications）

### 2.1 identity — 身份管理（v1.0.0）

统一模板：Layer=atomic、Risk=high、Approval=Confirm（人类可直接执行、自动化需人工确认）、幂等 tenant+operation+key，输出 `{id}`。

| 功能名称 | 功能描述 | 权限/角色 | 依赖/事件 |
|---|---|---|---|
| identity.account.create | 输入 username(3-80)/fullName/status(active,inactive)/organizationId/departmentId/roleIds(0-50)/overrides(显式授权 allow\|deny+scope)/password/多部门归属；一次调用同时写账号+角色分配+部门成员 | accounts:create | identity.account.created；Entities: account,role,department |
| identity.account.update | 同上 + id；更新账号、归属、角色与显式授权，含 active/inactive 状态流转 | accounts:update | identity.account.updated |
| identity.account.delete | 删除账号 | accounts:delete | identity.account.deleted |
| identity.organization.create | 建组织树节点：name/code(2-40)/kind(enterprise,company)/parentId(0=根)/status | organizations:create | identity.organization.created |
| identity.organization.update | 更新组织节点（active/inactive） | organizations:update | identity.organization.updated |
| identity.organization.delete | 删除组织节点及其空子节点，非空拒绝 | organizations:delete | identity.organization.deleted |
| identity.department.create | 在公司内建部门：name/code/organizationId/parentId/manager/status | departments:create | identity.department.created |
| identity.department.update | 更新部门、父级与负责人 | departments:update | identity.department.updated |
| identity.department.delete | 仅当部门下无账号才可删 | departments:delete | identity.department.deleted |
| identity.role.create | 创建角色及 grants(0-100 权限授予) | roles:create | identity.role.created |
| identity.role.update | 整体替换角色 grants（移动真实权限，高风险） | roles:update | identity.role.updated |
| identity.role.delete | 仅当无账号仍持有该角色才可删 | roles:delete | identity.role.deleted |

非能力支撑：会话/Casbin 策略、临时权限（temporary:approve 等）、多部门归属、密码策略、初始引导（bootstrap）、保留 worker（账号 0）；经 Goa 契约暴露为查询/会话端点。

### 2.2 governance — 共享治理核心（不注册能力）

settings/dictionaries/files/notifications 共用的基础设施 Core：

- **配置注册表**（~65 键）：branding.\*、display.\*（language/theme/timezone/pageSize 等）、security.\*（密码策略/锁定/会话时长）、temporary.\*、smtp.\*（password 为 secret）、notifications.\*、templates.\*（审批邮件模板，占位符白名单）、storage.\*、assistant.\*、agent.\*、knowledge.embedding/vector.\*、files.\*、drive.\*、articles.blockedWords、memory.activitySamplePercent。
- **严格 Validate**：JSON/枚举/分钟集校验；SMTP 字段禁 CR/LF/NUL（防头注入）；storage.directory 必须相对本地路径；baseUrl 仅 https（http 仅回环）；secret 值 AES-GCM 密封存储，不进 DTO/日志。
- **版本锁 + 同事务快照**（Lock/CommitVersion/Revision）、单次绑定重认证消费（Consume proof）、范围链解析（ALL/ORG/DEPT 树/OWN/CUSTOM）、密封秘钥、Audit(detail) 辅助。

### 2.3 settings — 系统设置（draft→publish→版本/回退 + 排期，v1.0.0）

| 功能名称 | 功能描述 | 权限/角色 | 依赖/事件 |
|---|---|---|---|
| settings.workspace.read | 读某作用域的定义、生效项、草稿与历史 revision | settings:read（只读） | — |
| settings.effective.read | 返回当前账号实际可见配置（含个人偏好） | 登录即可 | — |
| settings.preferences.update | 改本人展示与通知偏好；changes(1-20)：set/reset/clear | 仅本人 | settings.preferences_updated |
| settings.draft.create | 基于 baseRevision 锁建草稿（reason 5-500、changes 1-100），发布前不生效 | settings:update | settings.draft_created |
| settings.draft.publish | 应用草稿产生版本；需 proof（短期重认证凭证）；敏感变更可重绑文件并收缩在线会话 | settings:publish，high，Confirm | settings.published；Entities: settings_draft,settings_version,settings,file,session |
| settings.history.rollback | 从已发布版本生成新版本回退；需 proof | settings:rollback，high，Confirm | settings.rolled_back |
| settings.schedule.create | 未来时间发布草稿；到期 worker 重建原部门 Principal 并重查正式权限 | settings:publish，high，Confirm | settings.scheduled |
| settings.schedule.list / cancel | 列出/取消待执行排期 | settings:read / settings:publish | — / settings.schedule_cancelled |
| settings.export.read | 导出某作用域生效项为变更清单 | settings:export（只读） | — |
| settings.logo.read | 返回品牌 Logo（base64），公开投影来源 | 公开只读 | — |
| settings.password.verify | 校验密码并签发短期 proof（绑定操作+资源+版本，单次消费）；供 publish/schedule/rollback、dictionaries.rollback 使用 | 仅本人 | — |

后台任务：排期 worker（到期原子执行发布并保存失败码）。

### 2.4 dictionaries — 数据字典（draft→publish→版本 + 覆盖/导入导出，v1.0.0）

| 功能名称 | 功能描述 | 权限/角色 | 依赖/事件 |
|---|---|---|---|
| dictionary.list.read / detail.read | 列出/读取字典定义、草稿、历史与作用域覆盖 | dictionaries:read（只读） | — |
| dictionary.options.read | 按 code/language/ids/search 读已发布业务字典选项（供表单下拉） | dictionaries:use（只读） | — |
| dictionary.draft.create | 建完整字典文档草稿（模块自校验 item 树/coding/revision），发布前不生效 | dictionaries:update | dictionary.draft_created |
| dictionary.draft.publish | 应用草稿产生新版本；需 proof | dictionaries:publish，high，Confirm | dictionary.published |
| dictionary.history.rollback | 从已发布版本回退出新版本；需 proof | dictionaries:rollback，high，Confirm | dictionary.rolled_back |
| dictionary.delete | 仅删除从未发布过的字典；已发布须走草稿归档 | dictionaries:update，high，Confirm | dictionary.deleted |
| dictionary.override.save | 暂存作用域覆盖/扩展项（overrides 1-500、extensions 0-1000），发布时成新版本 | dictionaries:update | dictionary.overridden |
| dictionary.import.preview / import.draft | 解析 CSV/JSON（≤10MiB）先报告将新增/更新的行（不写库），再暂存为草稿 | dictionaries:import | dictionary.imported |
| dictionary.export.read | 导出字典为 CSV/JSON | dictionaries:read（只读） | — |

### 2.5 files — 文件（v1.0.0）

大小/扩展白名单来自 settings（files.maxBytes/extensions）；内容嗅探校验；字节永不入日志。

| 功能名称 | 功能描述 | 权限/角色 | 依赖/事件 |
|---|---|---|---|
| file.list.read | 按时间倒序列出调用者可见文件及存储链接 | files:read（只读） | — |
| file.drivers.read | 列出部署内编译的存储驱动及各自读取的设置键 | files:read（只读） | — |
| file.upload | 上传 name(≤200)+purpose(attachment,logo)+content(base64 ≤20MiB)；扩展白名单+大小限制+内容嗅探后入库；幂等 | files:create | file.uploaded |
| file.content.read | 返回校验过的文件内容（base64）+name/mime | files:read（只读） | — |
| file.delete | 删除文件记录并调度底层对象异步 purge | files:delete，high，Confirm | file.deleted |

后台任务：Storage Purge 清理（purgedAt 标记）；分片完整性校验支撑（chunk_integrity）。

### 2.6 notifications — 通知中心（v1.0.0）

发送要求组织成员全部范围校验 + 账号去重；announcement/快照/附件/投递同事务且幂等；正文不入日志。

| 功能名称 | 功能描述 | 权限/角色 | 依赖/事件 |
|---|---|---|---|
| notification.audience.read | 列出调用者可寻址的账号/部门/组织及人数 | notifications:send（只读） | — |
| notification.preview.read | 只数收件人不发送；越权目标拒绝 | notifications:send（只读） | — |
| notification.send | 发应用内公告：targets(1-200)、title(≤200)、markdown(≤50000)、fileIds(0-20 附件)、可选邮件复制、clientKey 幂等；收件人去重 | notifications:send，high，Confirm（广播需人工确认） | notification.sent；Entities: announcement,file,notification_delivery |
| notification.sent.read | 列本人已发公告 | notifications:send（只读） | — |
| notification.attachment.read | 读本人收到的消息附件（SQL 强制 recipient+绑定，不放大为 files:read） | notifications:read（只读） | — |
| notification.message.read / inbox.read | 读本人单条消息 / 站内通知列表与未读数 | notifications:read（只读） | — |
| notification.inbox.mark_read | 标记本人一条消息已读；幂等 | notifications:read | notification.read |
| notification.delivery.read / retry | 列出租户邮件投递尝试 / 失败投递重新入队 | notifications:send（只读） / notifications:retry | notification.retried |
| notification.smtp.test | 向本人发测试邮件验证 SMTP（send=false 仅验证连接） | notifications:test | notification.smtp_tested |

后台任务：邮件投递 worker（数据库 lease 租约认领，崩溃后恢复幂等）；投递前重查接收上下文与正式审批。

---

## 3. 记忆中心（system/memory）— 49 个能力

模块定位：个人/项目/部门/组织/业务实体五层作用域的记忆（memory_item）管理、活动事件采集与观察记录、摄取 inbox 失败检查与重放、分区保留策略。**全部能力 manual-only**（不向 Agent/MCP 暴露）；写能力 TxExecutor 同事务 Outbox + 乐观锁；读能力经 `auditedRead` 写 memory_access_audit 访问审计。

### 3.1 个人作用域（14 个）

| 功能名称 | 功能描述 | 权限/角色 | 依赖/事件 |
|---|---|---|---|
| memory.item.create | 建 partition(agent/activity/exception/business/knowledge/execution)+memoryType+title/summary+validFrom/To 记忆；validTo 须晚于当前/validFrom；sourceEventId 须命中本人事件；owner 固定当前账号 | memory:write，medium | memory.item.create.completed；Entities: memory_item+memory_source |
| memory.item.correct | 行锁后按 version 乐观锁修正 title/summary；仅 status=active 可修正；同事务写 memory_correction | memory:write，medium | …correct.completed；Entities: memory_item+memory_correction |
| memory.item.archive | active→archived 状态转移（乐观锁） | memory:write，medium | …archive.completed |
| memory.item.delete | active→deleted，级联删 sources/corrections/relations | memory:write，medium | …delete.completed；Entities: memory_item+memory_source+memory_relation+memory_correction |
| memory.item.get | 按 id 读本人记忆，强制 tenant+owner | memory:read（只读） | 读审计 |
| memory.item.list | partition/status（active 默认，永不返回 deleted）/时间窗/beforeId 游标分页（limit 1-100 默认 30） | memory:read（只读） | 读审计 |
| memory.item.sources | 列出记忆的来源事件（eventId/eventType/occurredAt/correlationId） | memory:read（只读） | 读审计 |
| memory.activity.collect | 批量采集前端行为事件（≤25 条）：id 白名单、page 必须在固定白名单（禁 URL 防敏感）、occurredAt 允许 now-24h~now+5min、kind/action 枚举映射；逐条入 memory_event 去重 | memory:collect，medium | memory.activity.collected；Entities: memory_event |
| memory.event.list | 查询本人观察记录，返回完整 envelope 投影 | memory:read（只读） | 读审计 |
| memory.ingestion.failures | 列本租户摄取死信（attempts/errorCode/deadAt） | memory:replay（只读） | — |
| memory.ingestion.replay | 按 eventId 重放失败事件（条件更新，找不到 not_found） | memory:replay，high，Confirm | memory.ingestion.requeued |
| memory.ingestion.replay_range | 按闭合 sourceId 区间重放（limit 1-100），返回 queued 数与游标 | memory:replay，high，Confirm | memory.ingestion.range_requeued |
| memory.policy.list | 列各 partition 保留策略（不做自动清理） | memory:manage（只读） | — |
| memory.policy.set | 写保留策略 retentionDays(0-36500)，revision 乐观版本 | memory:manage，high，Confirm | memory.policy.updated |

### 3.2 项目作用域（编排→数据双层，14 个）

外层 `memory.project.*` 编排门面：先 `identity.Current` 校验本人、写需 `projects:write`，再 `gateway.Invoke(project.get)` 验证项目授权（读返回前二次复检，防读取期间被移除），然后以 OriginCapability + 确定性子幂等键调内层 `memory.project.data.*`（internal-only，仅接受指定父能力，事务内行锁成员关系，SQL 强制 tenant+account+scope）。

| 功能名称 | 功能描述 | 权限/角色 | 依赖/事件 |
|---|---|---|---|
| memory.project.create/list/get/sources/correct/archive/delete | 项目记忆 CRUD 门面（逻辑同个人版：version 乐观锁、active-only 修正、delete 级联、来源归属校验） | 读 memory:read；写 memory:write+projects:write | gateway.Invoke→project.get、→memory.project.data.\*；写事件 `<name>.completed` |
| memory.project.data.\*（同名 7 个） | internal-only 内层数据能力 | 同上（执行端复检） | 事件 memory.project.data.<op>.completed；TxExecutor 同事务 Outbox |

### 3.3 部门/组织作用域（7 个）

| 功能名称 | 功能描述 | 权限/角色 | 依赖/事件 |
|---|---|---|---|
| memory.group.create/list/get/sources/correct/archive/delete | scopeType=department/organization 群组记忆 CRUD；写前经 identity.ScopeFor 解析可信范围（ALL/ORG/DEPT 树/OWN/CUSTOM），SQL 全程带范围谓词；先锁范围资源再行锁条目 | 读 memory:read；写 memory:write+departments/organizations:update | 事件 memory.group.<op>.completed |

### 3.4 业务实体作用域（编排→数据双层，14 个）

| 功能名称 | 功能描述 | 权限/角色 | 依赖/事件 |
|---|---|---|---|
| memory.entity.\* / memory.entity.data.\*（各 7 个） | scopeType=business_entity，resourceType 仅白名单 example_record；外层先 `gateway.Invoke(example.record.get)` 验证源实体授权（读返回前复检）再调内层 | 读 memory:read；写 memory:write（源实体需 example:read） | gateway.Invoke→example.record.get、→memory.entity.data.\*；事件 `<name>.completed` |

共性规则：status 仅经 archive/delete 流转 active→archived→deleted；correct 仅 active；list 默认 active 且永不返回 deleted；模块自身消费事件日志经 canonical Envelope 写 memory_event_inbox（按 event 去重），为 AI Trigger 与重放供数。

---

## 4. 流程编排（system/orchestration）— 5 个能力

模块定位：基于 Eino compose 的持久化编排引擎入口；运行记录复用 `ai_runs`（Agent=orchestration），检查点实体 orchestration_checkpoint（加密绑定 tenant/run/key）。

| 功能名称 | 功能描述 | 权限/角色 | 依赖/事件 |
|---|---|---|---|
| orchestration.workflow.run | 输入 flow/version/input（按 Definition.Input 校验）；**仅受理不执行**：事务内幂等锁+查重（重复受理返回原 runId），创建 ai_run，写加密检查点，事务提交后由后台队列泵执行（见 §1.5） | orchestration:run，high，Confirm | orchestration.workflow.accepted |
| orchestration.workflow.cancel | 按 runId（tenant+account 强制）置 cancelled，并撤销该 run 尚未执行的流程审批；已执行动作不回滚 | orchestration:cancel，high，Confirm | orchestration.workflow.cancelled |
| orchestration.workflow.get | 查询本人 run 的 flow/hash/status/errorCode/correlationId | orchestration:read（只读） | 读 ai_runs |
| orchestration.workflow.diagram | 只读返回编译后的 Eino 图结构（节点+依赖），供可视化 | orchestration:read（只读） | 依赖 registry 编译缓存 |
| orchestration.workflow.list | 列出全部已注册流程（name/version/hash/inputSchema） | orchestration:read（只读） | 读冻结 Definition 表 |

---

## 5. 业务应用（applications）

### 5.1 projects — 项目协作（项目/成员/计划/任务）

权限：projects:read / projects:write / projects:admin；成员关系即可见性边界；写统一 medium/Auto。

| 功能名称 | 功能描述 | 权限/角色 | 依赖/事件 |
|---|---|---|---|
| project.create | code(≤32)/name/priority/dueDate；创建者成为 owner+首个成员，初始 active | projects:admin | project.created；Entities: project+project_member |
| project.get / list | 读单项目+计数（非成员 not_found）/ 列我是成员的项目（可按 status/priority/keyword 过滤） | projects:read（只读） | — |
| project.update | 改 name/priority/dueDate；code 不可变 | projects:write | project.updated |
| project.status.change | 状态机 active→paused↔active→completed→archived（任意态可归档，归档为终态且需 owner） | projects:write | project.status.changed |
| project.member.list / search | 列项目成员（成员可见）/ 按姓名/邮箱搜租户目录选人 | projects:read（只读） | — |
| project.member.add / remove | 仅 owner 可加/移除成员；重复添加幂等；owner 本身不可移除 | projects:write | project.member.added / removed；Entities: project_member |
| project.owner.transfer | 仅当前 owner 可转移给已有成员；跨 project+member 两表 | projects:write | project.owner.transferred |
| project.plan.create/update/get/list | 计划（里程碑/阶段/交付物）CRUD，Markdown ≤20000，成员可见 | projects:write / read | plan.created / plan.updated |
| project.plan.status.change | pending→in_progress↔done；pending/in_progress→cancelled；from 条件更新 | projects:write | project.plan.status.changed |
| project.task.create/update/get/list | 任务 CRUD（可挂 planId/assignee/dueDate）；get 附最新 AI brief | projects:write / read | task.created / task.updated |
| project.task.status.change | todo→in_progress→done↔todo；→cancelled；done 写 completedAt，离开清除 | projects:write | project.task.status.changed |
| project.task.assign | 指派任务给项目成员；事件驱动 AI brief 生成 | projects:write | project.task.assigned（触发 AI） |
| project.task.brief.record | 落库 AI 交接 brief；仅 agent/workflow 来源可调（人工不能伪造模型结论）；summary 不进审计 | projects:write（执行端 Origin 校验） | project.task.brief.recorded；Entities: project_task_brief+project_task |

### 5.2 articles — 受审核的版本化发布

权限：articles:read / articles:write / articles:review（仅 decide）；所有写带乐观版本 revision。
状态机：draft→pending_ai→(publish/reject)；pending_review→(decide)。

| 功能名称 | 功能描述 | 权限/角色 | 依赖/事件 |
|---|---|---|---|
| article.list / get | 列/读文章；按作者可见，持 articles:review 者额外可见待审 | articles:read（只读） | — |
| article.create / update | 建稿（初始 draft）/ 作者改稿（draft/rejected→draft）；标题+正文 ≤20000 trim 非空 | articles:write | article.created / updated |
| article.submit | draft→pending_ai（pending_ai 可重提交），触发 AI 审核 workflow | articles:write | article.submitted |
| article.record-review | 落库 AI 审核结论 safe/blocked/suspected，归一化输出 decision；仅 OriginWorkflow；blockedWords 确定性策略优先于模型结论 | articles:write + OriginWorkflow | article.reviewed；依赖 settings articles.blockedWords |
| article.publish | pending_ai→published；自动化只能发起，发布须人工确认 | articles:write，high，Confirm；仅 OriginWorkflow/OriginApproval | article.published |
| article.reject | pending_ai→rejected | articles:write；仅 OriginWorkflow/OriginApproval | article.rejected |
| article.decide | pending_review→published/rejected；仅人工审核（OriginHumanUI） | articles:review | article.decided |

### 5.3 drive — 云盘（空间/成员/文件夹/文件/分块上传/回收站/保留清理）

权限：drive:use（交互，写一律 requireHuman=仅 OriginHumanUI，一期不给自动化）/ drive:cleanup（内部，仅 OriginEvent+系统 Principal）。

| 功能名称 | 功能描述 | 权限/角色 | 依赖/事件 |
|---|---|---|---|
| drive.space.personal.ensure | 幂等确保个人空间 | drive:use+human | drive.space.personal.ensured |
| drive.space.create / list / usage | 建共享空间（创建者成为成员）/ 列可访问空间及自身角色 / 空间用量 | drive:use | drive.space.created |
| drive.member.list / add / change / remove | 空间授权管理（account/department × admin/editor/viewer）；事务内 requireEffectiveAdmin 用 PrincipalForTaskInTx 重建候选身份校验 drive:use，保证"至少一名有效管理员"不变量 | drive:use+human（写） | drive.member.added/changed/removed；依赖 identity.PrincipalForTaskInTx |
| drive.folder.create/list/path/rename/move | 文件夹建/列/读授权父链/改名/移动 | drive:use（写需 human） | folder.created/renamed/moved；DriveSpaceWriteLock |
| drive.folder.trash | 文件夹整树入回收站：建 trash_batch→标记 folder→标记其文件 | drive:use+human | drive.folder.trashed；Entities: drive_folder+drive_file+drive_trash_batch |
| drive.trash.list / restore / file.restore | 列可恢复删除批次（含过期时间）/ 恢复整棵文件夹树或单文件到指定位置 | drive:use（恢复需 human） | drive.folder.restored / drive.file.restored |
| drive.upload.start / status / chunk / complete / cancel | 分块上传会话：≤1GB、drive.maxBytes/quotaBytes/blockedExtensions 配额校验；分块写临时对象校验 sha256；complete 复检设置/配额→拼装校验→GovCreateFile→置 completed；对象已存在可重试复用；cancel 调度临时对象清理 | drive:use+human | drive.upload.started / drive.file.uploaded / drive.upload.cancelled；Entities: drive_upload+drive_upload_chunk+drive_file+file；依赖 files.Service、governance 设置 |
| drive.file.list / chunk.read | 列文件 / 按偏移读有界区间（≤~5.3MB，base64） | drive:use（只读） | — |
| drive.file.rename / move / trash | 改名/移动/单文件入回收站批次 | drive:use+human（trash） | file.renamed/moved / drive.file.trashed |
| drive.trash.purge.request | 请求不可逆清除一个批次 | drive:use+human，high | drive.trash.purge.requested |
| drive.cleanup.claim / batch / upload | 事件驱动 worker：认领过期回收批次 / 逐个删存储对象+关联行（有剩余则部分完成，清完才 detach+删批次）/ 清理上传会话临时对象置 cleaned（终态） | drive:cleanup + OriginEvent（系统账号） | drive.cleanup.claim.completed / batch.processed / upload.completed |

上传会话状态机：open→completed/cancelled→cleaned（终态）。

### 5.4 example — 平台参考模块（最小闭环示例）

权限：example:read / example:create / example:archive；执行器内显式 p.Can 双重校验。

| 功能名称 | 功能描述 | 权限/角色 | 依赖/事件 |
|---|---|---|---|
| example.record.list / get | 列/读本租户记录；get 强制 tenant+createdBy 双重范围（管理员也不例外） | example:read（只读） | — |
| example.record.create | 建 draft 记录；事件触发异步 AI review | example:create | example.record.created（AI Trigger 消费） |
| example.record.archive | 归档（draft/active→archived 终态）；Agent 触发须人工确认 | example:archive，high，Confirm | example.record.archived |

---

## 6. AI 能力域（services/ai）

### 6.1 knowledge — 知识库（5 个能力）

租户隔离的知识检索层；检索面向 Agent+控制台共用，管理面向控制台；ingestion：内容 TrimSpace→重叠分块（窗口 600 rune、重叠 80、≤200 块）→落库→逐块向量嵌入。

| 功能名称 | 功能描述 | 权限/角色 | 依赖/事件 |
|---|---|---|---|
| knowledge.search | query(1-200)+limit(1-10 默认 6)；租户范围内向量检索，返回带 title 片段（content 截断 1200 rune）；Handler 内二次校验 assistant:use | assistant:use（双重校验，只读） | 被 harness.Answer 与 Agent 工具目录自动发现 |
| knowledge.list | 列租户知识文档（id/title/source/chunks/createdAt） | knowledge:read（只读） | — |
| knowledge.create | title(1-200)+content(1-100000)；分块+索引；幂等 tenant+title；content 不入审计 | knowledge:create，medium | knowledge.document_indexed |
| knowledge.delete | 删文档及其全部派生片段 | knowledge:delete，medium | knowledge.document_deleted |
| knowledge.reindex | 按存储文本重新嵌入全部文档（更换 embedding 模型/分块窗口后） | knowledge:create，medium | knowledge.document_indexed（aggregateID=all） |

### 6.2 tools — 能力→Eino 工具适配器（基础设施）

| 功能 | 功能描述 | 权限/角色 | 依赖/规则 |
|---|---|---|---|
| Adapter.Tools() | 按 Caller（RestrictAdmin）发现其可自动化调用的能力，逐个生成 Eino 工具；目录不含 manual-only/internal-only | 继承各能力 Permission（目录发现阶段过滤） | 依赖 registry.DiscoverAutomated |
| capabilityTool.InvokableRun | 参数反序列化→确定性幂等键 run:{runID}:{capability}:{digest}→Gateway.Invoke（Origin=Agent，correlation=run.TraceID，depth=run.Depth）；业务失败作为数据返回而非中断整轮；awaiting_approval→`approval_required`（模型须解释并等待人工确认、不得重试）；结果上限 12000 字节 | Origin=Agent：high 自动化须人工确认；critical 关闭 | 唯一业务执行入口是 Gateway；Observe 只投影能力名+状态 |

### 6.3 harness — Agent 运行时 / ai_runs 生命周期

| 功能 | 功能描述 | 权限/角色 | 依赖/规则 |
|---|---|---|---|
| Run（用户发起任务） | Question(≤4000)+SessionID+Page（对 EntitySet 校验）；组装 context block+会话历史（≤8 已完成轮次）；ai_runs Start→Agent 循环→Finish | assistant:use | 依赖 tools/Gateway/aicontext/Store |
| Agent 循环（loop） | Eino ADK ChatModelAgent + 模型 + adapter.Tools()；流式 answer_delta；结束后从审计关联本次能力调用，任一 awaiting_approval 则 run 置 awaiting_approval | 同上 | 客户端断连记 cancelled 而非模型失败 |
| RunTrigger（事件发起任务） | 校验事件 Type/EventID；depth≥MaxDepth 则 forbidden；depth+1、correlation/causation 继承事件；事件作为数据非指令注入 | 以事件账号 `PrincipalForTask` 重建身份 | 防循环：depth+1 + 因果链全继承 |
| RunStream / progress | 同一授权路径的 SSE 流式；Progress 只含公开阶段与能力名+状态，不含推理与原始工具数据 | assistant:use | 契约在 design/ai.go |
| Status | enabled/configured/model + 能力目录数 + evaluation 质量快照 | assistant:use | 依赖 runs.Summary→evaluation |
| Conversations / UpdateConversation / SessionRuns / Runs / RunDetail | 会话列表/重命名+归档/单会话明细（≤100 条）/任务列表/任务详情（含关联能力调用）——全部强制 tenant+account | assistant:use | 审批等待状态以最新业务调用投影为准 |
| Ask / Answer / AskBrowser | 内嵌助手兼容入口 / 有据问答工作流入口 / 浏览器页面工具往返（工具 ≤40、拒外部 $ref；tool.Interrupt 暂停+加密检查点+一次性 Token 恢复，回合上限 12；浏览器工具结果视为不可信数据，业务写仍走 Gateway） | assistant:use | 依赖 knowledge/workflow/AI page_tool 表/检查点基础设施 |
| WorkflowModel | 为编排工作流提供服务端模型实例，凭证不进定义/检查点/结果 | assistant:use | 依赖 governance 配置 |

### 6.4 triggers — 事件→AI 触发引擎

| 功能 | 功能描述 | 权限/角色 | 依赖/规则 |
|---|---|---|---|
| Engine.Handle | 订阅 eventhub；按 (tenant,eventType) 查策略（租户覆盖全局）；depth≥policy.MaxDepth 记 skipped/depth_exceeded；否则 Claim 后异步执行（超时 3 分钟） | 以事件账号身份执行 | 依赖 eventhub/harness |
| Store.Claim | (tenant, policyID+version, eventID) 唯一约束去重：已处理直接跳过 | — | Trigger 去重规则的实现 |
| Engine.run | PrincipalForTask 重建事件账号身份→RunTrigger；失败按错误码分 failed/skipped，不污染已成功业务动作 | — | 事件来源的 high 能力调用同样需人工确认 |

### 6.5 context — 模型业务上下文装配

| 功能 | 功能描述 | 权限/规则 |
|---|---|---|
| Page.Validate | 校验页面上下文：route/entity 正则、entity 须在实体集合内、entityID 配套；非法拒绝不进模型 | 依赖 registry.EntitySet |
| Context.Prompt / JSON | 渲染 `<workspace_context>`（账号/角色/权限/当前页，每行 ≤400 rune 防提示注入）+ `<entities>`（预算 2600 rune，当前页实体优先）+ `<business_event>`；JSON 持久化仅脱敏投影 | 实体投影经 gateway.Entities 按调用者过滤 |

### 6.6 evaluation — 运行质量评估

租户级聚合：Total/Completed/Failed/tokens/平均耗时；Rate=Completed/Total；无独立能力，经 harness.Status（assistant:use）暴露。

### 6.7 workflow — 确定性 Eino 图

| 功能 | 功能描述 | 权限/规则 |
|---|---|---|
| Answer（grounded answering） | retrieve（知识检索）→ prompt（只答检索片段、缺失明说、括号引用片段标题）→ chat model；无匹配提示 (no matching knowledge) | 经 harness.Answer（assistant:use）；纯只读 |

### 6.8 assistant — 内嵌轻量助手 Goa 服务（未注册能力，独立契约）

| 功能 | 功能描述 | 权限/规则 |
|---|---|---|
| Status | 投影 assistant.enabled/model/baseUrl/token + agent.enabled | assistant:use（双检）；秘密服务端解封 |
| Chat | 消息数组+页面工具清单→POST OpenAI Response 兼容端点（超时 100s、响应限 4MB）；上游错误体永不转发（防回显提示词/凭证），统一 unavailable；指令约束模型只请求工具、页面在自身权限检查下执行 | assistant:use；enabled+configured 双闸 |

---

## 7. 集成（integrations/mcp）— 账号级远程 MCP

| 功能名称 | 功能描述 | 权限/角色 | 依赖/规则 |
|---|---|---|---|
| MCP 协议端点 /mcp | GET/POST/DELETE MCP 协议入口：Token 认证后经 Gateway 调用能力（工具=能力） | APIKey Token（哈希存储、只一次显示） | 工具目录每次按当前正式权限动态重建，不信任历史固化集合 |
| mcp.token.create | 创建绑定部门+当前权限交集的 Token；上限 20 个活动 Token，有效期 1-90 天；需密码重认证 | mcp:create，high，Confirm | mcp.token.created |
| mcp.token.list / revoke / rotate / admin_revoke | 列出/吊销/轮换/管理员吊销 Token；revoke/rotate/admin_revoke 需密码重认证 | 相应 mcp 权限，high，Confirm（list 只读） | mcp.token.revoked / rotated |
| mcp.capability.list / context.get / audit.list | 列出该 Token 可见能力 / 读 MCP 上下文 / 查询 MCP 调用审计（tool/resultCode/duration） | 只读 | 审计租户范围 |
| 限流与维护 | 请求限流；过期 Token 清理 | 系统内部 | entity_mcp_audit / entity_mcp_tool 实体声明 |

---

## 8. 运行时（services/runtime）

| 层 | 功能 |
|---|---|
| 应用装配 | `CapabilityModules` 统一组合根：各模块 Entries() 汇聚成能力目录；零值可离线构建声明（不连库），运行时与离线工具共用同一装配；实体声明汇总接入；内置插件（projects）与插件权限目录装配 |
| 配置 | 集中校验 API_ADDR、DATABASE_URL、COOKIE_SECURE（非回环部署强制 secure cookie+HTTPS 否则启动失败）、FILE_STORAGE_ROOT、governance.Options |
| 传输 | Goa HTTP mux；统一请求 ID（req_ 前缀）、请求日志/时长/体积限制；identity 会话守卫（Origin/CSRF）；mountGovernance 装配 /mcp、branding、registry+实体校验、Gateway、AI harness、Trigger 引擎、Outbox relay、memory consumer 及后台启动器 |
| 服务器 | 连接池建立与 Ping、各服务生命周期（启动/有界关闭 5s）、HTTP 服务、后台 worker 取消 |

---

## 9. 前端（apps/web/src/features）

统一约束：所有写/受控读经 `apps/web/src/lib/capabilities.ts` → 生成的 capability SDK → `/api/capabilities/{name}/invocations`，禁止裸 fetch。

| 模块 | 页面/功能 | 说明 |
|---|---|---|
| administration | login / dashboard / pages（账号·组织·角色管理）/ permission-matrix / temporary-access / layout / activity-capture | 登录；统计看板；后台管理页（DataTable+EditorDialog 模式）；权限矩阵；临时权限申请/审批；行为采集（memory.activity.collect） |
| capabilities | 能力目录页 /capabilities | 能力目录列表、调用入口、事件流（含 AI 状态只读）、调用轨迹/审计、审批卡片 |
| orchestration | /orchestration | 运行目录、X6 编译图只读+本地草稿编辑（插节点/when 分支/撤销）、运行详情、运行/取消/审批 |
| ai | /ai（?tab=chat\|runs） | 对话 + 执行记录、AI 任务列表与控制、输入区 |
| assistant | 浮动工作区 | 内嵌 Agent 面板；页面只执行服务端返回的待处理调用 |
| governance | 系统治理 | 系统设置（发布/回退/重认证）、定时发布、字典管理、附件管理、通知中心+撰写页、品牌 Logo、运行时配置、变更历史 |
| mcp | /mcp（?tab=remote\|page\|skills） | 远程 MCP Token 管理、WebMCP 连接配对（显式开启、身份变化撤销）、WebSkills 白名单工具注册 |
| knowledge | /knowledge | 知识库页（路由保留，菜单暂隐藏） |
| projects | 项目列表/详情 | tasks/plans/members 子标签；项目作为内置插件接入路由/权限 |
| drive | 云盘页 | 文件列表、上传进度（分片）、回收站、成员管理、移动/改名对话框 |
| articles | 文章页 | 含审核流转（草稿→AI 审核→人工发布/驳回） |
| example | /foundation | 技术示例（不作视觉基准） |

---

## 10. 模块间依赖与调用关系总览

```
页面按钮 (features) ──capabilities.ts──▶ Gateway /api/capabilities/{name}/invocations ◀── Agent 工具 (ai/tools) ◀── MCP Token (/mcp) ◀── Workflow 节点 ◀── 事件消费 (OriginEvent)
                                              │
              ┌───────────────────────────────┼──────────────────────────────┐
        能力互调（OriginCapability）      Outbox 同事务               审批（ApprovalConfirm/FourEyes）
              │                               │                              │
   memory.project/entity → project.get   cap_outbox → Relay → Event Hub ──▶ ai/triggers → harness.RunTrigger
   memory.entity → example.record.get    (tenant,event 去重, depth≤8)          → ai_runs → tools → Gateway（回到入口）
   orchestration 步骤 → 原子能力          EventHub → drive.cleanup.*            → PrincipalForTask 重建身份执行
```

关键依赖链：
1. **记忆 ↔ 项目/示例**：memory.project.\* 依赖 project.get 授权；memory.entity.\* 依赖 example.record.get 授权（读取返回前二次复检）。
2. **AI 闭环**：project.task.assign / example.record.create / article.submit 等发事件 → Trigger/Workflow → Agent 经 tools.Adapter 回调 Gateway（如 project.task.brief.record、article.record-review）。
3. **云盘清理闭环**：drive.trash.purge.request / 过期批次 → 事件 → drive.cleanup.claim/batch/upload（系统账号）。
4. **设置/字典发布**：依赖 settings.password.verify 出具 proof（单次消费重认证）。
5. **知识检索**：harness.Answer 与 Agent 工具共用 knowledge.Store；控制台写入 Agent 立即可检索。
6. **审批**：所有自动化来源的 high 能力调用 → 审批卡 → 人工 Decide → PrincipalForTask 重建申请人身份 → 重查权限后执行。
7. **编排引擎**：依赖 registry 冻结 Definition 与编译缓存；运行记录复用 ai_runs；审批/取消与审批队列联动。

---

*统计：能力级功能约 49(memory)+12(identity)+11(settings)+11(dictionary)+5(files)+12(notifications)+5(orchestration)+24(projects)+9(articles)+33(drive)+4(example)+5(knowledge)+8(mcp) ≈ **190 个注册能力**，另有 kernel 审批/事件/策略、AI 运行时（tools/harness/triggers/context/evaluation/workflow/assistant）、runtime 装配与 12 个前端功能模块等平台级功能。*
