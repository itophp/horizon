# 业务应用

继承根规则及 [Go 底座实现规则](../foundation/AGENTS.md) 中适用的能力、安全和数据访问约束。

新增或改造应用功能须按 [应用标准功能开发规范](../docs/application-feature-standards.md) 选择相关规则和验证证据。页面使用 Runtime 组合，专业工作区使用注册组件，登录页沿用认证入口。

- 新业务功能必须放在 `applications/<module>/`。已有业务在所属模块内扩展，新增独立业务在此创建模块。
- 网盘、项目、文章和示例分别维护各自的业务逻辑、能力 `Entries()` 和实体声明。顶层 `deployment/` 将应用贡献注册到 `foundation/runtime/app`。底座保持对应用包的零依赖。仅当改动触及底座装配、传输或存储时，继续读取底座对应子目录规则。
- Runtime 应用定义和内置插件贡献随所属应用维护。业务页面按 [Runtime 开发规范](../docs/application-runtime-development.md) 选型，前端专用组件在 `apps/web`。
- 业务表的 schema 变更归本应用：迁移随 `applications/<module>/migrations/`，由应用的安装、升级、卸载流程执行，不写入 `foundation/db/migrations/`（拆分执行链路落地前，新增业务表同样不得进入内核迁移）。
- 能力定义、实体、事件、Runtime 应用、可信组件、业务流程与业务设置都在本模块声明；manifest 用 `extensions` + `settings` + `managed` 表达，不在 `foundation/` 写业务名。
- 平台共享 schema 的 SQL 查询源仍在 `foundation/db`，数据访问复用根目录 `internal/repository/dbgen`。


## 身份应用与 IAM 的接口

- 身份应用位于 `applications/identity/`，前端位于 `apps/web/src/features/identity/`。应用提供用户登录与管理入口，持有管理员资料、部门、任职和职责范围。其表使用 `identity_`，迁移随应用生命周期执行。
- IAM 内核持有主体、登录账号、Credential、租户成员、授权、访问审查和审计，表使用 `iam_`。身份应用调用内部 IAM 接口，业务能力调用经 Gateway。应用提供可信业务属性并执行资源范围。
- 账号管理通过 `identity.roleGrant.create` 逐次绑定角色，角色列展示可见账号在租户基础身份下的有效角色。角色编辑、停用与多角色合并遵循[身份授权决策](../docs/decisions/002-identity-access.md)。
- 身份应用持有每个租户唯一的组织档案。租户初始化自动创建组织，部门归属由服务端根据当前租户确定。IAM 负责租户访问权限。部门主数据和职责属于应用。
- 账号与部门的任职由身份应用维护。账号详情和部门成员共用任职写能力，成员目录按可读账号与部门范围投影。应用在任职写事务内核对租户及目标账号、部门。任职关系供共享网盘等业务计算部门访问范围。
