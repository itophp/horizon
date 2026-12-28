# 内置插件接入

当前宿主把可信的 Go 插件编译进服务。部署决定有哪些插件，租户安装及启停决定哪些应用可用。租户卸载不会热卸载 Go 代码。原始设计见 [AI-Native 插件接入方案](ai-native-plugin-integration.md)，接入时核对下列实现。

## 声明与装配

1. 模块在 `applications/<module>/` 维护 `Entries()`、`Entities()`、Runtime 贡献及流程。嵌入 `plugin.yaml`，遵循 [manifest Schema](../foundation/kernel/plugin/manifest.schema.json)。ID 唯一，版本和依赖精确匹配，`apiVersion` 为 `1.0`，模式为 `builtin`。缺失依赖、版本冲突及循环依赖都会导致注册失败。
2. [管理器](../foundation/kernel/plugin/plugin.go) 校验扩展类型，将清单中的权限策略组和设置注入 Registrar。`Register` 提交能力、实体、事件及应用，按需贡献 `Workflows()`、`Graphs()` 等。示例见[项目插件](../applications/projects/plugin.go)。校验策略组引用和事件声明，按 [ADR 019](decisions/019-capability-permissions.md) 区分策略与可授予的能力名。注册不授予权限。
3. 在 [deployment.BuiltinPlugins](../deployment/register.go) 确认实例及依赖。仅有模块或 manifest 不代表已装配。例如文章有独立测试夹具，默认部署验证其[旧入口失效](../tests/integration/application_runtime_test.go)。先查[编译目录](local-development.md#查询开发契约)，再核对当前租户的发布、启用和授权。
4. 需要前端翻译、权限标签或专用入口时检查 [Web 注册表](../apps/web/src/app/plugins/builtins.tsx)。翻译和标签须完整且无冲突。Runtime 页面由所属模块声明，同名 Web 插件可以没有路由。菜单过滤不能代替 Gateway 授权。

## 生命周期与验证

- 注册阶段保持无业务副作用。离线装配不调用 `Start`。进程启动按依赖顺序启动插件，失败时逆序停止已启动插件，关闭时逆序 `Stop`。
- `managed` 基本应用与可管理业务应用分别遵循 [Runtime 生命周期](application-runtime-database.md)。数据库执行点与 [SQL 归属](database-conventions.md#先确认-sql-由谁执行)单独核对。
- 新插件补 `plugintest.Contract` 和真实入口的权限、租户、失败及重放用例。按[测试矩阵](testing.md)覆盖插件包、业务包、实体、生成及相关数据库和安全检查。宿主与插件同进程运行，业务动作仍经 Gateway，不能用插件启动权限替调用者执行。
