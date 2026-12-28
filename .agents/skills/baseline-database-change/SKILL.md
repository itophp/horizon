---
name: baseline-database-change
description: "修改 PostgreSQL 结构、升级 SQL、sqlc 查询、pgx 事务或行级数据范围，核对空库、存量库与真实执行入口。仅改页面投影或阅读目录时无需数据库工作流。"
---

# 数据库变更

IAM 基身份准入依赖活跃成员和账号，绑定身份仍核验对应有效角色。涉及角色查询时检查撤销最后一项授权后的访问范围，见 [ADR 019](../../../docs/decisions/019-capability-permissions.md)。

先读 [数据库目录规则](../../../foundation/db/AGENTS.md) 和 [数据库约定](../../../docs/database-conventions.md)。
按[数据库约定](../../../docs/database-conventions.md)先判断改动属于结构、查询还是事务。涉及底座文件时先核对[写入授权](../../../AGENTS.md#决策与授权)。

## 改结构

- 从已有表、部署 SQL 和应用代码追溯执行点。分别说明空库怎样创建、已有库怎样升级、谁调用、重复运行会发生什么。区分部署初始化、插件进程启动和租户 Runtime 生命周期。仅放迁移文件不会触发执行。
- 业务迁移随所属应用维护。检查锁、回填、默认值与已有数据兼容性，保留已应用历史。新旧库路径一致后再验证约束和失败恢复。卸载保留数据，破坏性操作需单独授权。
- 对照实际执行 SQL、各级 sqlc 配置和 `metadata.Load` 的输入。同步[实体](../baseline-entity-model/SKILL.md)和消费方。若缺少执行链或生成输入，指出具体缺口，不能以静态检查代替实际升级。

## 改查询或事务

定位所属模块的 `query/` 和 `sqlc.yaml`，平台查询见 [SQL 规则](../../../foundation/db/AGENTS.md)。外部值参数化，列表、详情、关联、聚合、批量、导出和写入都在 SQL 按可信租户与范围过滤。写入带原子条件，字段按需投影。多步操作共用事务 Queries，不跨池取连接。权限改变时按[安全流程](../baseline-security/SKILL.md)验证。

## 验证

生成输入变化时按[生成范围](../../../docs/development-rules.md#执行检查)执行 `generate`、`check-generated`，不手改 dbgen。结构和实体变化运行 `check-entities`。按[真实数据库规则](../../../tests/integration/AGENTS.md)用隔离 PostgreSQL 做 `test-integration`，覆盖允许、跨租户、范围外 ID、实际约束及相关回滚、并发和重试。`test-security` 已包含集成集合。
