# ADR 019：能力即权限点

日期：2026-11-26。状态：已采纳（直接切换，无兼容期）。

原权限目录以 `resource:action` 表达：账号、组织、部门、角色按「查询/新增/修改/删除」网格声明，业务应用用 `projects:read/write/admin` 一类的粗粒度码，一个码覆盖多个能力（`projects:write` 覆盖 14 个能力，`access:manage` 覆盖 50 个）。权限矩阵按「模块 × 功能 × 查增改查」展示，管理员无法只授予"创建计划"而不授予"删除任务"，也无法看出一个权限码实际放行了哪些能力。

## 决策

- **权限点就是能力。** 调用一个能力所需的授权是其自身名字（`contracts.Definition.Authority()`）。角色、账号覆盖、临时授权、Agent 委托和机器凭据的 grant 都写能力名，例如 `project.plan.create`；`Principal.MayInvoke(definition)` 与 Gateway 的全部检查点只认这个授权。`Permission == ""` 的能力由标签、绑定或调用方范围门禁，不构成权限点。
- **`Definition.Permission` 降为策略组。** 它只决定该组能力的 `scopeConfigurable` / `temporaryEligible`，并作为插件 manifest `permissions` 声明必须引用的键；它不再可授予，也不出现在权限目录中。
- **内核元权限保留四个不是单一能力的权限：** `access:manage`（访问授权管理）、`temporary:approve`（审批临时访问）、`capability:approve`（审批高风险能力）、`assistant:use`（使用 AI 助手）。
- **目录按「应用 → 模块 → 能力」三级派生。** 绑定能力注册表时（`BindAuthorizationCatalog`）每个受权能力生成一条 `PermissionDefinition{code, application, applicationLabelKey, module, action, title, description, scopeConfigurable, temporaryEligible}`。应用来自框架域表（身份与访问 / 系统治理 / AI 与知识 / 应用管理 / 流程编排 / Agent 协作 / 自动化 / 记忆中心）或插件 Application 的 LabelKey；模块按能力命名约定 `<domain>.<object>.<action>` 推导：域名之后的首段是对象，`<domain>.<action>` 归根模块，`accounts→account`、`roles→role` 合并别名，设置/字典/文件/通知/知识/配置/文档/方案/工作流等单模块域折叠为一个模块。业务名称不出现在内核目录表中。
- **鉴权链路统一。** Gateway、Policy、Workflow、Registry、Application Runtime 内核与治理模块的 `Check` 都检查执行能力的名字；Runtime 页面、Provider 和动作的 `permission` 声明必须是能力名（或 `authenticated`），`validateReferences` 拒绝其它值；会话 `permissions` 列表因此包含能力名和四个元权限。
- **直接切换。** 旧 `resource:action` 码立即失效、不再展示或可授予；`validateTenantGrants` 拒绝写入。租户管理员由 `is_admin` 动态持有目录内全部权限，不受影响；自定义角色、账号覆盖和委托需重新勾选能力；存量配置中引用旧码的数据（如字典 `consumerPermission`、已保存的角色 grants）需重新保存。

## 后果

- 最小粒度授权成为可能，目录随能力注册表自动派生，不再手工维护权限码；新增能力即新增权限点。
- 一个策略组内的能力不再同进同退，角色编辑需要按模块全选等交互补偿（权限表格在合并后的模块单元格提供全选）。
- 旧权限码从所有检查点移除；仍以 `Permission` 字段出现的字符串只是策略组名，不能作为授权依据。
