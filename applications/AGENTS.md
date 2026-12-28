# 业务应用

继承[根规则](../AGENTS.md)。涉及平台装配、安全或共享存储时再读[底座规则](../foundation/AGENTS.md)的相关部分。

新增或改造应用功能须按 [应用标准功能开发规范](../docs/application-feature-standards.md) 选择相关规则和验证证据。页面使用 Runtime 组合，专业工作区使用注册组件，登录页沿用认证入口。

- 新业务功能必须放在 `applications/<module>/`。已有业务在所属模块内扩展，新增独立业务在此创建模块。
- 模块维护自己的业务逻辑、`Entries()`、实体和事件。按[内置插件接入](../docs/builtin-plugins.md)在 `deployment/` 装配，保持底座对应用包零依赖。模块存在不代表已注册或当前租户已启用。
- Runtime 应用定义和内置插件贡献随所属应用维护。业务页面按 [Runtime 开发规范](../docs/application-runtime-development.md) 选型，前端专用组件在 `apps/web`。
- 业务表变更随应用维护，先核对[空库、存量升级与 SQL 执行点](../docs/database-conventions.md)。Runtime 启停或升级不负责自动运行目录中的 SQL，卸载保留数据。
- manifest 声明扩展通道、策略组、设置和托管属性。`managed` 只描述部署托管策略，不决定应用或配置是否展示。由 Registrar 与可选接口贡献实际能力、实体、事件、Runtime、可信组件和流程。禁止在底座新增业务名或按应用特判。
- 先查本模块 `sqlc.yaml` 和 `query/`，已有共享查询按 [SQL 规则](../foundation/db/AGENTS.md)维护。生成物在 `internal/repository/dbgen/`。

## 应用配置

- 新建或改造应用时，逐项核对前台操作和后台任务读取的配置。应用专属的租户可调参数全部由 `applications/<module>/plugin.yaml` 在 `extensions` 启用 `settings` 并在顶层 `settings` 声明，统一交给「应用管理 → 对应应用 → 配置」维护。系统设置只保留平台公共项。共享项直接引用，部署安全策略、个人偏好和个人连接凭据沿用各自的管理边界。
- 按[插件配置约定](../docs/application-plugin-boundaries.md#应用业务配置)声明稳定键、类型、范围、已确认的默认值和约束、敏感性与投影，提供中英文文案。清单只放定义。按插件与应用的注册关系确认归属，区分一包多应用和同一应用多版本。不能表达归属或缺少通用能力时，先说明缺口，不在内核、前端或系统设置另建业务键表。
- 复用配置服务和 Gateway，业务代码按可信租户读取生效值。交付要验证插件已装配、配置归属正确、系统设置无重复入口、发布后真实消费者生效以及越权拒绝和秘密脱敏。已有配置迁移须核对存量值和使用方，避免并行维护两份值。详见[需求与验收](../docs/application-settings.md)。

## 身份应用与 IAM 的接口

- 身份应用位于 `applications/identity/`，前端位于 `apps/web/src/features/identity/`。应用提供用户登录与管理入口，持有管理员资料、部门、任职和职责范围。其表使用 `identity_`。部门任职不参与登录身份选择，详见 [IAM 与应用边界](../docs/iam-application-boundary.md)。
- IAM 内核持有主体、登录账号、Credential、租户成员、授权、访问审查和审计，表使用 `iam_`。身份应用调用内部 IAM 接口，业务能力调用经 Gateway。应用提供可信业务属性并执行资源范围。
- 账号管理通过 `identity.roleGrant.create` 逐次绑定角色，角色列展示可见账号在租户基础身份下的有效角色。角色编辑、停用与多角色合并按[现行授权规则](../docs/security.md#临时授权与角色合并)核实。
- 身份应用持有每个租户唯一的组织档案。租户初始化自动创建组织，部门归属由服务端根据当前租户确定。IAM 负责租户访问权限。部门主数据和职责属于应用。
- 账号与部门的任职由身份应用维护。账号详情和部门成员共用任职写能力，成员目录按可读账号与部门范围投影。应用在任职写事务内核对租户及目标账号、部门。任职关系供其他业务计算部门访问范围。
