# API Design First

继承 [Go 底座规则](../AGENTS.md)，使用 [goa-service-designer](../../.agents/skills/goa-service-designer/SKILL.md)。按变更阅读其 modeling/transport/generated-code 参考，不必加载无关参考。

Payload、Result、Required、Validation、HTTP 映射、Error 和 Security 必须在 DSL 明确。按方法实际适用范围声明错误；不要为获得构造器把单方法错误提升到整个服务。

命名检查下游 TypeScript 内建类型冲突，例如使用 TechnicalRecord 而不是 Record。UTC 时间点用明确格式；租户/owner 不作为客户端可信授权来源。

按[生成范围](../../docs/development-rules.md#执行检查)核对授权后执行 `./horizon-cli generate`，更新手写实现与 SDK 消费者，再执行 `./horizon-cli check-generated`、两端类型或编译和 HTTP 测试。禁止手改产物。说明字段删除、收紧校验、状态或权限改变的兼容性影响。

## 契约边界

- 先核对现有服务、路由和实际适配器。会话、公开投影、能力调用信封、审批、事件和 AI 传输由 DSL 描述。新增业务动作修改所属模块的能力定义，复用 Gateway，避免为每个动作添加 Method。
- 已有专用入口与通用能力并存时，核对各自的输入、权限、幂等、审计及事件。历史路径不作为新增绕行的依据，删除前先核对消费者。

## 能力与 AI 契约

- capability 服务的 `CapabilityContract`、`CapabilityResult`、`CapabilityInvocation`、`CapabilityApproval`、`CapabilityEvent` 是平台公开契约；字段改名或状态枚举变化属于兼容性变更，必须同步生成 SDK、前端与测试。
- `CapabilityResult.status` 的取值以 [DSL](capability.go) 为准。区分 requested、executing、awaiting_approval、succeeded、failed 与 cancelled。请求级拒绝与成功传输中的失败结果均保留[可公开原因](../../docs/development-rules.md#错误契约与验收)。
- `Any` 只表达传输形状。执行输入按能力 Schema 和授权校验，调用历史与审批参数仅返回脱敏投影。公开目录的 `permission` 取 `Authority()`，见[权限语义](../../docs/decisions/019-capability-permissions.md)。
- ai 服务只包含任务入口与执行记录；能力目录、审批、事件属于 capability 服务，禁止在 ai 服务里复制。
