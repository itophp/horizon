# 真实数据库与集成测试

使用 [baseline-quality-gates](../../.agents/skills/baseline-quality-gates/SKILL.md)。`./horizon-cli test-integration` 使用显式 `TEST_DATABASE_URL` 和隔离 PostgreSQL，`test-security` 已包含它。缺失或不可用明确失败。每次测试创建唯一 schema 或数据库，初始化和连接池使用相同 search_path，结束清理。不得连接生产服务。

- 按[数据库约定](../../docs/database-conventions.md)验证空库、存量更新、重复执行与实际适用的回滚、并发、幂等。插件启动补丁需覆盖其真实启动入口。仅调用部署初始化不能证明它已执行。
- 使用真实 SQL 断言约束和字段投影。每个受影响的入口验证允许、拒绝、跨租户和范围外直接 ID，列表通过不能推断详情、写入、导出或批量安全。区分默认部署与专用插件夹具。
- 权限场景按[授权点](../../docs/decisions/019-capability-permissions.md)配置授予，分别验证临时授予、身份绑定、撤权及重新认证。远程 MCP 覆盖[动态发现](../../docs/security.md#远程-mcp-动态能力目录现行)、猜测调用和撤销后的拒绝。
- 生成代码验证可重复生成、编译及真实手写调用链，不逐行镜像。专用夹具或可控模型的结果需注明验证范围。
