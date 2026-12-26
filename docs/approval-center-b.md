# 审批中心 B 阶段实施与验收

对应[开发计划 A02–A05](approval-center-agent-development-plan.md)和 [A01 契约](approval-center-a01/contract.md)。当前支持在同一页设计采购模板、保存模板草稿、重新编辑和采纳 AI 建议。真实发布、发起申请、回调入库与主动刷新由 C 阶段接入。

## 编辑器更新 1.0.1

模板信息、表单字段和审批路径在同页从上到下排列，编辑区最大宽度为 980 像素。控件库按基础、更多、假勤和企微预置模板分组，共 26 个设计入口。选择类保留有序选项和稳定标识，支持填写提示、打印设置、联系人多选、时长单位与公式文本。补卡和调班属于预置模板项。此次范围是模板设计与草稿读写，企微端创建、赋值和回显仍按 [A08](approval-center-agent-development-plan.md) 分项联调。配置参考[企微创建模板接口](https://developer.work.weixin.qq.com/document/path/97437)和[控件参数示例](https://qiyeweixin.apifox.cn/api-52945018)。

每个分支使用流程编排的 [WorkflowGraph](../apps/web/src/features/orchestration/graph.tsx) 绘制。选中节点在设置区修改，也可从连线中插入节点。指定多名成员支持或签、会签和按显式顺序逐人审批。自选审批人从 1.5.0 开始支持，模板指定或签或会签，申请人填写时选人。选择器缺失或不受支持时，人员解析拒绝执行。

本地开发租户已通过安装升级动作启用 1.0.1，确认生效定义包含新增的控件和人员配置。模板保存、重开、并发更新、事件数量及身份目录两项 PostgreSQL 测试通过。编辑器、编排、语言资源与插件共 46 项前端测试通过。浏览器 E2E 按当前指示暂停，未验证实景。

## 本地接入

1. [部署层](../deployment/register.go)装配 `com.horizon.approval`，安装标识为 `builtin:approval`，包版本为 `1.0.1`。租户需安装并启用应用包才可访问 `/approval`。这一步是 Horizon 的应用安装，模板发布后无需另外启用。
2. [插件启动](../applications/approval/plugin.go)在平台初始化之后，用事务和按 schema 隔离的锁执行[业务迁移](../applications/approval/migrations/00001_approval.sql)。模板、历史版本、逐目标发布、申请草稿、实例、提交记录、附件和收件箱共八张表。模板设计草稿与申请草稿分开保存。B 阶段仅开放设计草稿的读写。
3. 在[应用管理 → 企业微信 → 配置](approval-wecom-setup.md)维护租户连接。未配置时可设计模板和试算，无法向企微发布或提交。
4. 同一租户内，管理员按实际动作授权。列出模板、读取设计、创建、更新、发布分别使用 `approval.template.list`、`approval.template.get`、`approval.template.create`、`approval.template.update`、`approval.template.publish`，可按授权操作其他人创建的模板。申请草稿仍限申请人本人访问。
   模板编辑器通过 `approval.template.references` 的 `purpose=design` 查询组织和成员。该动作范围为 `ALL` 且具有创建、更新或发布模板权限时，仅返回本租户有效组织和有效成员的编号、编码及显示名。试算和发布按各自动作范围验证引用。范围受限的查询、部门、角色和申请详情中的人员回显继续遵循身份目录权限。正式发起时仍按申请人所属组织和有效任职解析审批人。
5. 模板 AI 功能需要租户工作区模型、有效的编辑器 Runtime 上下文和 `assistant:use`。设计建议还需 `approval.template.suggest` 和创建或更新权。发布说明仍限原创建人使用，需 `approval.template.describe` 和发布权。

## 已实现的边界

| 范围 | 行为与验收入口 |
| --- | --- |
| A02 | [模板能力](../applications/approval/templates.go)经 Gateway 进入。租户内编码唯一，原创建人保持不变。创建请求键与幂等键相同，更新要求匹配草稿修订，同事务产生事件。列表按最近一次发布回执显示状态，另列最近有目标发布成功的版本。当前设计与该版本快照不同时标记未发布修改。[数据库测试](../tests/integration/approval_test.go)覆盖重复启动、并发、回滚、外部单号、跨租户引用和权限拒绝。 |
| A03 | [企微适配](../applications/wecom/channel/wecom.go)支持采购示例的文本、数字、金额、日期、文件和明细。按租户和组织选择连接，旧单按原连接键读取。手动节点采用 approver 与 notifyer 请求结构，抄送时点由调用方显式提供。覆盖模板创建和读取、提单、详情、附件与回调验签解密。业务拒绝、限流、凭据错误和写入结果未知分别处理。 |
| A04 | [路径解析](../applications/approval/routing/routing.go)和[身份目录](../applications/identity/participants.go)依据可信主体和有效任职匹配组织及部门。角色按当前组织的基础有效授权展开，排除已撤销、过期和仅绑定特定身份的授权。[集成测试](../tests/integration/approval_routing_test.go)包含超过 100 条历史记录和跨租户同名部门。 |
| A05 | [统一编辑器](../apps/web/src/features/approval/forms.tsx)提供简要字段列表、明细子项和审批路径。重排保留字段键。[建议能力](../applications/approval/suggest.go)只对本次输入的目录引用建立临时编号，拒绝无法解析的编号。仅生成局部分支时不传其他分支，返回时只替换选中的分支。采纳只更新编辑区，人工修改后旧建议失效。 |

## 待接入与限制

- 主管和各级负责人需权威账号关系。现有部门负责人文本不能确定账号，尚无权威来源时返回未决错误。当前身份模型仅能验证同租户多部门和跨租户隔离。同租户多组织及人员冲突仍按 A01 待决项处理。
- 企微通过本地模拟服务验证，未接触真实企业或生产密钥。回调解析尚未挂载 HTTP 入口，详情保留原始渠道结构。C 阶段完成审批单投影、幂等收件、状态同步与附件授权。其他控件按 A08 扩展。
- 编辑器已测试直接发布的事件契约。当前 Runtime 未绑定发布动作，按钮不可用。C 阶段绑定完整设计的一次发布，成功即生效，无需先保存、预检或核对。AI 使用本地样例验证建议边界，未调用真实模型。

## 本地验证

- 临时 PostgreSQL 17 的 TestApprovalTemplateWorkspace 和 TestApprovalRoutingDirectory 联合运行通过。测试租户安装并启用应用后，经 Gateway 验证了权限、草稿读写、并发和 Outbox 事件数量。限定身份场景用测试数据建立绑定及授权，未运行交互式身份认领。
- 编译目录可检索六个模板能力。实体检查共 110 项声明，声明、契约和结构错误均为零。审批、渠道、路径和身份 Go 单测通过。Web 编辑器、插件与语言资源共 20 项测试通过，中英文资源检查通过。
- 隔离副本 `.local/approval-design/check-b` 包含工作区源码、未提交输入、生成物与锁定版本工具。生成与复现检查通过。核对差异后仅纳入三个 Runtime JSON 和 Web runtime.ts，sqlc 在工作区按应用生成。后续测试夹具、语言资源和格式调整未改变生成输入。工作区底座未改动。
- 全仓验证仍有失败。隔离副本 ci-fast 停在 546 个文件的格式检查，本次涉及的 Web 文件定向格式检查通过。Web 类型检查在 dashboard、mail-workspace 和 protocol 的既有测试夹具出现五处错误。部署套件的 TestRegisteredBusinessCapabilitiesShareInvocationOrigins 报告 navigation.menu.read 的调用来源不一致。未运行浏览器 E2E、远程 CI 或生产发布。
