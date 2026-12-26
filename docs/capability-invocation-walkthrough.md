# 一次能力调用的逐层剖析

先用项目创建区分应用与能力版本、请求受理和业务完成，再用示例归档追踪授权、审批、直接执行及事件。示例指向源文件。查看具体租户时，还需要该租户的安装、授权与调用记录。

## 项目创建的两个版本

从仓库根进行只读查询。先看全部匹配版本，再读目标定义。二进制与源码不一致时按 [CLI 说明](local-development.md#查询开发契约)从源码运行。

```sh
./horizon-cli application --id projects --jsonl
./horizon-cli page --id projects/project.list --fields route,title --jsonl
./horizon-cli page get projects/project.list@2.0.7
./horizon-cli capability --id project.create --fields executor,permission --jsonl
./horizon-cli capability get project.create@2.0.0 --policy
./horizon-cli workflow get project-create@1.0.0
```

[插件版本](../applications/projects/plugin.go)与[表单绑定](../applications/projects/runtime_v3.go)给出以下编译候选。核对前端时也看[路由](../apps/web/src/app/router/router.tsx)和 [Web 插件](../apps/web/src/features/projects/plugin.tsx)，后者提供翻译与权限标签。不能只凭同名 React 目录判断表单定义位置。

| 应用版本 | 创建动作 | 该版本的默认执行 | 验证重点 |
|---|---|---|---|
| 2.0.0 到 2.0.6 | `project.create@1.0.0` | Go 处理器，Direct V1 | 写入端校验、事务、`project.created` |
| 2.0.7 | `project.create@2.0.0` | 自有 Workflow V1，引用 `project-create@1.0.0` | 受理、私有校验与写入、父调用终态及 `project.creation.completed` |

[安装模板更新](../deployment/database/runtime_project_create_workflow.sql)作用于新工作区的模板。存量安装通过 Runtime 升级。线上问题先查租户安装版本、发布快照、动作版本和实际执行方案。仅凭 CLI 的最新版本无法判定用户正在用哪个入口。

1. [新版流程](../applications/projects/workflows.go)依次使用 `project.create.validateCode` 与 `project.create.persist`。两者标记 `internal-only` 并固定父能力 `project.create@2.0.0`，仅接收可信的嵌套来源。写入步骤的策略组为空，直接猜名称调用仍应被拒。
2. 新版写入与旧版共用 [createProject](../applications/projects/project.go)。流程前置验证便于提前失败，写入函数的校验还保护另一条独立入口。清理重复代码前逐条核对入口、输入和边界。
3. 自有流程受理可返回 `executing` 和 `invocationId`。[waitForRuntimeResult](../apps/web/src/lib/runtime-result.ts)在受理后查询调用记录，`requested` 和 `executing` 继续等待。检查轮询、取消、超时、最终状态和可公开的失败原因。若入口是独立启动流程，按相应返回的 `runId` 查运行记录。
4. [项目创建集成用例](../tests/integration/project_create_workflow_test.go)可用于追踪旧版校验、私有步骤拒绝、幂等重放和事件。读测试可了解预期，实际行为仍需隔离库运行证据。

## 从调用入口到 Gateway

以已注册的 `example.record.archive@1.0.0` 为例。[示例流程](../applications/example/workflows.go)有实际调用。下面同时说明通过会话 HTTP 入口请求该动作的路径，不假设某个控制台页面提供归档按钮。

| 层次 | 核对位置与依据 |
|---|---|
| 装配 | [部署注册](../deployment/register.go)收集插件贡献。[治理装配](../foundation/runtime/transport/governance.go)发现能力目录或实体声明错误时启动失败。运行中未找到请求名称或版本是另一类问题。 |
| 传输 | [Goa DSL](../foundation/design/capability.go)区分会话、匿名、机器和审批入口。会话写操作核对可信会话、Origin 和 CSRF。`POST /api/capabilities/{name}` 的[适配器](../foundation/runtime/transport/capability.go)提取版本、对象输入、幂等键、关联标识及可选 Runtime 引用，设置 `OriginHumanUI`。 |
| 身份 | [Gateway.Invoke](../foundation/kernel/capability/gateway/gateway.go)从可信上下文取得 Principal。按实际入口核对机器凭证、委托、可用来源、固定父调用与资源范围，不能让输入指定本人或租户。 |
| 合约 | [注册表](../foundation/kernel/capability/registry/registry.go)解析名称和版本。检查 `MayInvoke` 及 `caller.Allowed(definition.Authority())`，再核对模型保密交换、Schema、入口约束、必需的幂等键和 Runtime 引用。 |
| 去重与策略 | 计算输入摘要，按已有调用的实际归属和幂等键检查重放。新调用由 [policy.Admit](../foundation/kernel/policy/policy.go)判断拒绝、待审批或可执行。相同已审阅请求可复用待处理卡片。 |
| 方案 | 新调用按当前 Binding 或[默认方案](../foundation/kernel/capability/contracts/execution_plan.go)解析，受理时记录方案身份。审批恢复读取原记录。在途任务不可因新版本发布改用另一份实现。 |

### 授权点与策略组

| 对象 | 归档 | 项目创建 |
|---|---|---|
| `Definition.Permission`、CLI 的 `permission` | `example:archive` | `projects:admin` |
| `Authority()`、CLI 的 `--policy` 中的 `authority`、HTTP 目录的 `permission` | `example.record.archive` | `project.create` |

给角色授权查第二行。第一行用于策略属性和插件声明。空组、内部标签和内核元权限见[权限决策](decisions/019-capability-permissions.md)。拥有动作权限仍须满足该次调用的身份、来源、字段、数据范围与审批条件。

### 风险与确认

- 归档定义为 high + confirm。通过其他检查的会话人工操作可直接执行。Agent、Workflow、嵌套能力、事件、自动化与 API 来源按自动化规则进入确认。自动化不能执行 critical 动作。具体入口还须满足对应允许集合。
- 需要确认时，`requestApproval` 在同一事务写调用、固定执行方案和审批卡，返回 `awaiting_approval`、`approvalId` 与 `invocationId`。相同权限上下文中，命中同一待审批动作时返回已有卡及原调用。并发竞争失败的申请回滚占位。过期卡不再参与复用。`confirm` 本身不要求异人审批。`four-eyes` 检查审批账号区别，部分动作另有主体分离标签。
- `Decide` 检查租户、审批者、有效期和重复决定。审批他人请求还要看 `tenantApprovalReviewer` 对租户级 `capability:approve`、身份绑定和机器凭证的条件。拒绝终止原调用，批准后恢复申请人并重新核权。审批人权限不授给申请人。

## 直接执行、事务与事件

1. [执行器](../foundation/kernel/capability/gateway/execute.go)为新调用建立执行记录。命中自有流程会进入流程路径。以下描述示例归档走默认 Direct 的情况。
2. [archive](../applications/example/module.go)接收 Gateway 的事务，从可信 Principal 检查 `p.Can("example.record.archive")`。机器调用还要满足该动作的租户级授权。核对正整数 `id`，以可信租户和记录 ID 执行 `ExampleRecordArchive`。当前实现将该查询错误映射为 `conflict`，排障时核实实际数据库原因。
3. 处理器返回结果和 `example.record.archived`。`appendEvents` 核对声明并写入 Outbox。事务执行器内禁止另调 Gateway。
4. `finish` 在同一事务写入成功回执。成功提交后，幂等键、业务行、事件和结果一起生效。普通业务错误回滚业务保存点并保留失败回执。事务提交结果不明时用原幂等键核对，避免重复发起。自持事务的处理器只能在业务提交后写事件和回执，需另行核对业务事实。
5. [Relay](../foundation/kernel/outbox/relay.go) 在持锁事务中认领待发布行、去重写入事件并更新发布状态，提交后才通知 [Hub](../foundation/kernel/eventhub/hub.go)。[Trigger](../foundation/ai/triggers/engine.go) 匹配策略后记录开始，按原身份启动 AI 任务。任务与触发记录关联后可按任务终态对账。`awaiting_approval` 表示还需人工决定。按租户、事件、策略和任务标识分别核实各阶段。
6. [初始化 SQL](../deployment/database/init.sql)中的 `example-record-review` 监听 `example.record.created`，与本次归档事件不同。判断实际是否触发 AI 仍须查运行环境的策略及处理结果。

## 响应和故障定位

| 观察 | 下一步 |
|---|---|
| 启动失败 | 查部署装配、重复版本、注册表与实体诊断 |
| 请求被拒或输入无效 | 查会话、来源、授权点、作用域、契约和公开的结构化校验原因 |
| 请求成功但 `status=failed` | 读取 `errorCode`、`issue` 和调用记录，不把 HTTP 200 当作业务完成 |
| `awaiting_approval` | 查审批卡、有效期、申请人当前权限和恢复记录 |
| `executing` 或等待超时 | 关联调用与固定方案，检查运行、节点、检查点及客户端查询 |
| 已写入却没有后续动作 | 分别查业务事实、调用收尾、Outbox、事件入库、订阅策略和消费者终态 |

按[错误契约](development-rules.md#错误契约与验收)保留可公开原因与关联标识。输入、模型材料、审批参数和检查点按各自边界处理，禁止为了复现把敏感内容写入普通日志。
