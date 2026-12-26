# ADR 019：能力即权限点

日期：2026-11-26。状态：已采纳（直接切换，无兼容期）。

原权限目录以 `resource:action` 表达：账号、组织、部门、角色按「查询/新增/修改/删除」网格声明，业务应用用 `projects:read/write/admin` 一类的粗粒度码，一个码覆盖多个能力（`projects:write` 覆盖 14 个能力，`access:manage` 覆盖 50 个）。权限矩阵按「模块 × 功能 × 查增改查」展示，管理员无法只授予"创建计划"而不授予"删除任务"，也无法看出一个权限码实际放行了哪些能力。

## 成员固有能力（2026-12-26）

同一租户中的成员可以使用个人设置、本人消息等基础功能。管理员无需为这些操作创建角色，也无需在新增功能后补发权限。开发者在每个能力版本的 `contracts.Definition` 上声明访问方式，注册表校验并向 CLI 和能力目录提供结果。

| 访问方式 | 声明 | 执行与授权目录 |
| --- | --- | --- |
| `authorized` | 提供 `Permission` 策略组 | Gateway 要求同名能力授权。多个受权版本共用权限点 |
| `authenticated` | 设置 `Authorization: contracts.AuthorizationAuthenticated`，不填策略组 | 已建立工作区身份的有效成员可调用。不生成角色、临时或委托授权项 |
| `anonymous` | 独立版本仅允许 `OriginAnonymous` | 经公开入口校验部署租户、低风险、输入与公开输出，不使用成员身份 |

内部步骤与系统任务沿用固定父调用和系统来源限制。注册时拒绝遗漏访问声明、未知模式、成员模式附带策略组或匿名来源等冲突。保留工作流执行器对授权策略组和目标资源范围的要求。

成员在登录后可使用租户基身份。撤销最后一个角色会移除角色授权，保留有效成员的基础访问。终止基础访问应停用账号或成员关系。切换绑定身份仍需该绑定的有效角色，不合并基身份权限。个人数据在执行器和 SQL 中从可信身份取得租户、账号与目标范围，成员身份不会生成 ALL 范围。

普通插件用上述声明注册固有能力，免填对应的 manifest 权限组。应用、页面和 Provider 可以使用 `authenticated`，页面引用的每个 Provider 和动作仍由服务端鉴权。应用启停、字段投影、风险审批、幂等、审计和来源约束仍然生效。个人会话的 `permissions` 保持授予项语义，不用字符串 `authenticated` 充当授权。

## 能力名授权决策

- **权限点就是能力。** 需授权的版本用自身名字（`contracts.Definition.Authority()`）作为授权项。角色、账号覆盖、临时授权、Agent 委托和机器凭据的 grant 都写能力名，例如 `project.plan.create`。其他版本按上表和专用调用约束执行。
- **`Definition.Permission` 降为策略组。** 它只决定该组能力的 `scopeConfigurable` / `temporaryEligible`，并作为插件 manifest `permissions` 声明必须引用的键；它不再可授予，也不出现在权限目录中。
- **内核元权限保留四个不是单一能力的权限：** `access:manage`（访问授权管理）、`temporary:approve`（审批临时访问）、`capability:approve`（审批高风险能力）、`assistant:use`（使用 AI 助手）。
- **目录按「应用 → 模块 → 能力」三级派生。** 绑定能力注册表时（`BindAuthorizationCatalog`）每个受权能力生成一条 `PermissionDefinition{code, application, applicationLabelKey, module, action, title, description, scopeConfigurable, temporaryEligible}`。应用来自框架域表（身份与访问 / 系统治理 / AI 与知识 / 应用管理 / 流程编排 / Agent 协作 / 自动化 / 记忆中心）或插件 Application 的 LabelKey；模块按能力命名约定 `<domain>.<object>.<action>` 推导：域名之后的首段是对象，`<domain>.<action>` 归根模块，`accounts→account`、`roles→role` 合并别名，设置/字典/文件/通知/知识/配置/文档/方案/工作流等单模块域折叠为一个模块。业务名称不出现在内核目录表中。
- **鉴权链路统一。** Gateway、Policy、Workflow、Registry、Application Runtime 内核与治理模块的 `Check` 都检查执行能力的名字；Runtime 页面、Provider 和动作的 `permission` 声明必须是能力名（或 `authenticated`），`validateReferences` 拒绝其它值；会话 `permissions` 列表因此包含能力名和四个元权限。
- **直接切换。** 旧 `resource:action` 码立即失效、不再展示或可授予；`validateTenantGrants` 拒绝写入。租户管理员由 `is_admin` 动态持有目录内全部权限，不受影响；自定义角色、账号覆盖和委托需重新勾选能力；存量配置中引用旧码的数据（如字典 `consumerPermission`、已保存的角色 grants）需重新保存。

## 后果

- 授权目录随注册表自动派生，只纳入存在受权版本的能力名。不同版本的访问方式可以不同。
- 一个策略组内的能力不再同进同退，角色编辑需要按模块全选等交互补偿（权限表格在合并后的模块单元格提供全选）。
- 旧权限码从所有检查点移除；仍以 `Permission` 字段出现的字符串只是策略组名，不能作为授权依据。
