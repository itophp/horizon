# 人机协作与任务恢复

**P0-2 已实现。** 新建的工作台和嵌入式助手交互运行使用同一套任务投影。登录后可在 `/ai?view=tasks` 查看待办、原会话和后续运行。后台续跑按租户启用，默认关闭。没有启用它时，登录页面仍可继续办理。本文不代表任何环境已部署或启用。

以接入两个邮箱为例，用户在发起操作的同一登录会话分别提交安全表单。第一项接入成功，第二项被拒绝。两张卡片都结算后，Agent 可根据第一项的回执核对已保存的邮箱，逐项说明结果。权限不允许时只能报告已有事实。保存了未验证的配置不代表已经连通邮箱。

## 同一个动作如何跨入口使用

[任务模块](../foundation/ai/harness/task_capability.go)注册固定版本 `1.0.0`，通过现有 Capability Gateway 传输。发布目录、租户实际安装、当前身份授权和本轮可调用工具仍分别核验，详见[按需发现](agent-capability-discovery.md)。

| 动作 | 登录页面 | 工作台和嵌入式 Agent | 个人 MCP |
| --- | --- | --- | --- |
| `ai.task.list`、`ai.task.get` | 本人列表和详情，符合条件时给出可操作项 | 本人进度 | 本人进度 |
| `ai.task.request` | 由当前对话发起 | 仅持有可信运行引用和当前登录会话的 Agent，可请求澄清、退出其他设备、访问复核 | 不提供 |
| `ai.task.choose`、`ai.task.cancel` | 本人明确提交选择或停止剩余步骤 | 不提供 | 不提供 |
| `ai.task.selection.record` | 仅由已重新验证候选的父能力事务提交 | 不提供 | 不提供 |

- 读取和办理均要求 `assistant:use`。服务端固定原租户、账号、主体、身份绑定、部门、组织和入口。没有转交、代签或任意回调确认。机器凭证和被委托的执行者不能借用交互任务身份。
- [进度投影](../foundation/ai/harness/task_projection.go)只向原登录用户返回会话和办理信息。Agent 和个人 MCP 看不到办理引用、表单、候选名单、审批 ID、资源编号或证明。MCP 用户应回到登录后的工作台办理。原业务能力是否可以独立使用仍由各自的契约决定。
- 交接任务的详情、运行历史、会话标题和消息数遵循同一可见范围。纯普通对话保留原有的历史查看规则，附件仍单独校验。混合身份的会话只用可见运行生成标题，整段改名、归档和删除要求能够访问会话内全部交接任务。
- 审批决定沿用原审批入口和原审批人。双人复核要求保持不变。原发起人可以停止剩余步骤，不能借此代替审批人批准操作。安全表单固定到原登录会话。切换会话后，即使账号相同也不能补录。
- 页面只用服务端返回的不可推断引用打开 `/ai?handoff=<ref>`。引用只定位等待项。登录、权限、原资源、办理人、版本、有效期及修订号仍由服务端校验。客户端不能通过链接指定执行人、参数、工具范围或 Binding。

## 完成证据与时限

| 场景 | 完成证据 | 时间和处理方式 |
| --- | --- | --- |
| 澄清 | [源调用核验](../foundation/ai/harness/task_choices.go)确认同一运行的已成功、可重复授权读取。用固定版本经 Gateway 重查候选。选择和继续前都复核选项 | 从创建起 24 小时。只能选择实时结果中的 ID。当前由[项目成员搜索](../applications/projects/module.go)声明原项目及所选账号到添加成员的对应关系 |
| 退出设备、访问复核 | [IAM](../foundation/system/identity/task_handoff.go)执行原重新认证或复核动作，同一事务绑定任务证明。错误资源或旧修订导致事务回滚 | 24 小时。原登录用户处理，使用原 IAM 页面控件和原校验。没有通用的“我已完成”接口 |
| 确认和秘密补录 | [Gateway](../foundation/kernel/capability/gateway/gateway.go)更新原 invocation，执行终态才是业务结果 | 原 10 分钟。秘密通过[原安全表单](../foundation/kernel/capability/gateway/secure_input.go)提交，不进入模型或任务索引 |
| 浏览器 | [AskBrowser](../foundation/ai/harness/browser.go)验证原运行、工具调用 ID、单次令牌和加密检查点 | 原 15 分钟等待、2 分钟领取租约。在原 Runner 恢复。页面返回值不能证明后端已写入 |
| 持久化 Workflow | [Workflow 引擎](../foundation/kernel/workflow/engine.go)拥有其原运行、版本、检查点和审批。交互任务通过来源调用观察流程状态 | 流程运行或仍待审批时，Agent 等待。流程已入队不能计作完成。通用流程人工节点和任意外部信号不在本次范围内 |

[工作台待办](../apps/web/src/features/ai/task-inbox.tsx)、[交接目标](../apps/web/src/features/ai/task-target.tsx)和[会话回执](../apps/web/src/features/ai/approval-results.tsx)共用当前服务端状态。提交选择只填写已声明参数。后续写入仍要通过 Gateway，不能从选择取得新权限。

## 并发、部分成功与故障

1. [创建与结束运行](../foundation/db/query/ai.sql)时，同一 SQL 语句登记交互运行并按来源标注等待状态。`ai_runs`、原调用、审批、流程和页面检查点保留各自的事实。任务索引不复制表单、策略原文、密码、令牌或模型推理。
2. 原运行可有多张独立卡片。所有相关来源都结算后才允许继续。失败、拒绝和过期是独立结果。部分成功时只允许按已成功回执的记录 ID 读取，或使用已核实选择的精确目标和参数。不得重复提交已结算的写入，不自动补偿。新等待过期或主动停止后不继续，已提交的事实保留。
3. [继续入口](../foundation/ai/harness/approval_continuation.go)复用 `POST /api/ai/runs/{id}/continue-after-approvals`。前台和后台按[同一计划](../foundation/ai/harness/task_resume.go)复核当前身份、已固定的 Agent 和模型配置、重新授权的工具与依赖。锁定父运行后预留唯一子运行，重复请求返回同一子运行。只有一个已核实选择时，Eino 在目标工具返回后结束，服务端重新检查授权并展示完全匹配的调用回执。即使写入改变了资源范围，也不会带着原范围继续请求模型。
4. [后台协调器](../foundation/ai/harness/task_worker.go)按[来源记录](../foundation/db/query/ai_tasks.sql)对账。进程在预留子运行前中断，短租约到期后可重新认领。预留后已失联超过 3 分钟的子运行会转入需核对状态，不能据此重发业务写入。权限、主体、绑定或必要版本失效时停止。审批、事件发布和下游完成分别判断。
5. 新的澄清或人工交接到期时停止未执行部分。主动取消同时撤回尚未处理的审批。已经执行或已经交由独立引擎执行的动作不会回滚。关闭页面或断开 SSE 不代表取消。

## 数据与启用

[数据库增量](../deployment/database/workbench_tasks.sql)由[初始化和升级入口](../deployment/database/initialize.go)应用。`ai_task_turns` 记录根运行、父运行、归属、状态、修订与租约。`ai_task_waits` 只关联等待、选项、来源、到期和证明引用。数据库按租户及运行外键级联清理。删除会话后投影隐藏原任务。已有审计和凭据仍按原模块的生命周期处理。

- [入口约束测试](../deployment/runtime_catalog_test.go)逐一固定六个协作动作的版本、来源、会话和内部调用条件。原业务动作仍接受入口一致性检查。实体检查对运行登记、结算、超时、续跑和 IAM 事务回写等内部状态转换会给出 E8 提示。这些转换没有独立的客户端调用入口。
- 既有运行不回填缺失的身份信息，也不会被后台认领。旧审批继续使用原入口和原回执。
- `AI_TASK_RESUME_TENANTS` 读取逗号分隔的租户 ID。空值关闭自动续跑，`*` 表示全部租户。到期清理不依赖这个开关。后台只重建原绑定的当前正式授权，不恢复浏览器凭证、临时授权或代办令牌。
- 可先在隔离租户比对前台和后台回执，再按发布流程显式配置。停用自动续跑后，已预留的子运行仍按原计划结算，未确认副作用先核对。启用、部署与 Binding 变更需另行授权。

本地验收见[任务集成测试](../tests/integration/ai_tasks_test.go)、[安全表单与页面恢复](../tests/integration/assistant_browser_test.go)、[通道对照](../tests/integration/capability_channels_test.go)及[端到端评测](agent-task-evaluation-design.md)。
