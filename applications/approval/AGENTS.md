# 审批中心

继承[业务应用规则](../AGENTS.md)。本应用管理审批模板、发起、单据和同步。审批人在企微办理，Gateway 的操作风险确认与业务审批分开处理。渠道接口由[审批中心](port/channel.go)定义，[企业微信](../wecom/AGENTS.md)实现，[部署层](../../deployment/register.go)注入。企微报文、凭据和外部身份映射留在渠道侧。

## 模板与路由

- 用户能力从 [Plugin.Entries](templates.go) 查起。日常审批只要求已登录的工作区成员，模板管理保留细分授权。单一审批入口及内部页面对照 [Runtime 定义](runtime.go)、[工作区](runtime_workspace.go)与 [Web 插件](../../apps/web/src/features/approval/plugin.ts)。区分应用版本、模板发布版本和草稿修订号。
- 修改条件时一并核对[条件判定](routing/rules.go)和[必填规则](rules.go)。设计试算可用样例申请人。正式申请由 [ResolveApplication](routing/routing.go) 从当前账号和所选部门的有效任职确定申请人和组织。分支必须唯一命中，先筛选节点再按顺序解析人员，抄送只取命中分支。
- 仅在服务端查不到上级或部门负责人时默认跳过缺失位置，允许申请人补选一名本组织有效成员。保留已解析的上级，不能替换已有人员。审批与抄送允许同一人重复出现，按各自顺序保留每次选择。路径为空、汇报成环、人员失效或自批时仍返回具体原因。抄送异常在抄送区提示。
- 排查[可发起模板](available.go)时，先查渠道是否启用，再按任职组织核对各模板最新的有效发布、连接键和配置修订。向申请人展示条件命中结果和实际必填项，不下发条件名单。[内嵌 AI](inline_ai.go)保留页面与权限检查，按用途提供字段和流程事实，禁止将整单或附件引用送入模型。

## 发布、提交与回流

- [发布](publish.go)通过 Gateway 调用私有步骤 `reserve` 和 `activate`，按连接合并发布请求，按组织返回结果。核对每个目标的 `active`、`failed` 或 `unknown`，不能仅凭父调用成功判定已发布。
- [预览](apply_draft.go)与[提交](apply_submit.go)共用 `planApplication`。认领时按租户、本人、草稿修订和预览 ID 重算摘要，覆盖模板、路由、映射、实际发送内容和附件。摘要变化须重新预览。附件校验所有者和 `approval_attachment` 用途，含条件的模板还要求上传时绑定版本与字段。已有绑定不得跨版本或跨栏使用。
- 提交经 Gateway 调用私有步骤 `claim` 和 `receipt`。先在事务内记录快照和 `unknown`，提交事务后才上传和发单，再保存回执。重放发布或发单请求时只读已有结果，结果不明时禁止自动重发。`submissionStatus=accepted` 只表示受理，分别核对同步状态 `syncStatus` 和业务结果 `businessStatus`。
- [已提交](query/sync.sql)按租户和申请人限定列表、详情与附件。历史路径沿用提交快照。[附件下载](sync.go)只允许申请人读取本人单据中可见的附件。上传沿用文件服务的用途、所有权和文件校验，不授予通用文件权限。
- [我收到的](query/inbox.sql)只认本地已受理单据的企微实际参与记录。分别核验列表、人员搜索和详情，预选人员不能授权。收件人仅看[版本摘要](summary_fields.go)及本人处理记录，原申请详情、附件、刷新与 AI 摘要仍限本人。首次同步时间仅表示系统首次观测，不补造历史到达时间。
- [SyncPlugin](sync.go) 的 `approval.sync.*` 仅供系统事件，保留系统身份、单动作授权和私有上下文检查。先于回执到达的通知留在收件箱。[同步任务](sync_worker.go)按租户、原连接和单号匹配本地单据后才回读详情，写回前核对原快照。按[安装状态](lifecycle.go)区分停用与卸载。停用任一应用后仍可同步在途单，任一应用未安装或已卸载时停止同步。

## 验证

按改动选 `go test ./applications/approval/...`。路由覆盖零命中、多命中和人员冲突。涉及数据库时用隔离 PostgreSQL 和模拟企微，按[发起用例](../../tests/integration/approval_journey_test.go)核对错栏附件、预览失效与历史快照，按[同步用例](../../tests/integration/approval_sync_test.go)核对重复通知、乱序写回和越权读取。表变更另查 [Plugin.Start](plugin.go) 对嵌入迁移的重复执行。
