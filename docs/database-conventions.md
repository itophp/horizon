# 数据库约定

PostgreSQL 18.6 开发容器仅绑定 127.0.0.1:54329；示例账号只用于本地。生产连接必须独立配置、启用 TLS 和最小权限。

## 先确认 SQL 由谁执行

| 场景 | 实际入口和证据 | 变更时核对 |
|---|---|---|
| 空库初始化 | `./horizon-cli bootstrap` 和 `migrate` 都调用 [cmd/bootstrap](../cmd/bootstrap/main.go)，进入 [database.Initialize](../deployment/database/initialize.go)。在同一事务持有 schema 级 advisory lock，执行 [init.sql](../deployment/database/init.sql) 和显式更新 | 结构、约束、模板、管理员配置和完成标记。已有 IAM 表但缺完成标记会拒绝初始化 |
| 已初始化的部署 | 再次调用上述命令时执行 `applySchemaUpdates`。只加载明确嵌入并列入执行顺序的文件。增量事务限定当前 schema，不能借用相邻部署的同名表。共享扩展对象需要明确限定来源 | 检查已有数据、重复执行、依赖顺序、锁、回填、事务失败及恢复。仅修改空库 SQL 不会更新存量库 |
| 应用自己的结构变更 | 业务 SQL 归 `applications/<module>/migrations/`。例如 [邮件升级](../applications/mail/migrate.go) 由插件 `Start` 显式调用，按 schema 加锁并核对现状 | 找到真实调用点及其执行时机，检查新旧库。不能假定创建文件就能执行，也不能照搬邮件的启动方案到每个模块 |
| 租户安装与升级 | [Runtime 生命周期](../foundation/system/applicationruntime/lifecycle.go) 管理安装状态、定义版本和历史。部署管理的基本应用按 reconcile 协调 | 新租户模板与存量安装分开验证，卸载保留业务数据和审计。应用版本回退不自动回滚表结构 |

应用负责业务表，禁止把业务迁移写入 `foundation/db/migrations/`。通用的 manifest 迁移执行器属于设计目标。当前 [manifest Schema](../foundation/kernel/plugin/manifest.schema.json) 没有迁移目录声明，`migrate` 也不会扫描目录或执行 Goose Up/Down。缺少执行入口时说明缺口和影响，在授权范围内补齐相应路径。不得由“卸载”推导删表、清理数据或跨租户回收。

升级到使用 [Memory 投影队列](../deployment/database/memory_projection_queue.sql) 的版本时，先用新版本执行 `./horizon-cli migrate`，再启动新版消费者。迁移会为历史事件和未完成投影补齐队列，保留已有重试和死信状态。大库应预留扫描历史数据和安装触发器所需的时间。此后，源事务写入事件收件箱或投影队列，消费者每秒只检查待处理项，每 15 分钟对账补漏。

## 生成与实体检查

- 检查实际生效的 sqlc 配置。[平台配置](../foundation/sqlc.yaml) 明列部署 SQL，查询源为 `foundation/db/query/`。应用可持有 `query/` 和 `sqlc.yaml`，例如[邮件配置](../applications/mail/sqlc.yaml)读取部署初始化 SQL。生成任务依次运行平台配置及各应用配置，产物在 `internal/repository/dbgen/` 及其子包。
- [实体检查器](../cmd/entitycheck/main.go) 调用 [metadata.Load](../foundation/kernel/metadata/schema.go)，先解析 `deployment/database.Files`，再按[插件顺序](../deployment/schema_sources.go)读取显式提供的 `SchemaSource() fs.FS`。每个来源内部按文件名字典序解析。实际迁移仍须显式执行。核对执行顺序、sqlc 输入和实体解析输入是否一致。
- [任务指派修订](../applications/projects/migrate.go)在项目插件启动时持有当前 schema 的事务锁，临时限定关系查找范围，避免缺表时命中相邻 schema。升级脚本、[应用 sqlc 输入](../applications/projects/sqlc.yaml)和实体检查使用同一份正向 SQL。平台[事件投递结构](../deployment/database/runtime_event_delivery.sql)由 `applySchemaUpdates` 执行，旧协议行保留原消费语义。
- 改结构同步[实体声明](entity-model.md)和受影响的查询、生成物。按[执行检查](development-rules.md#执行检查)确认写入路径和授权。用真实隔离库覆盖首次安装、升级、重复执行和实际事务回滚。有可逆脚本的路径再测正反向，明确不可逆影响。

## 数据访问与隔离

technical_demo_records 是显式技术演示表，不是正式业务实体。所有 list/get/update/delete SQL 共享租户条件及 scope 条件；更新删除在原子 SQL 中检查范围。查询只投影 id/label，不读取 internal_note。禁止通过客户端指定当前 tenant 或 scope。

技术演示的 ScopeResolver 只授予 OWN。应用目录使用 `identity_organizations`、`identity_departments` 和 `identity_department_memberships`。IAM 按租户成员关系、身份绑定和角色授予解析授权。会话仅存令牌摘要。

集成测试显式配置 `TEST_DATABASE_URL`，为每次测试创建唯一 schema，并让初始化和连接池使用相同的 search_path。测试结束时清理该 schema。数据库测试覆盖空库初始化、重复执行、授权范围、回滚、并发和约束。

RLS 当前未启用；启用前必须定义非 BYPASSRLS 应用角色、事务内上下文、连接池复用及完整 CRUD 负向测试。当前安全边界是可信身份、Casbin、Repository 约束与 SQL 投影，不能以管理员数据库账号的 RLS 测试代替实际角色验证。

临时访问表保存临时申请与审批/撤回/撤销审计。原始请求和最终授权分开保存，相对范围批准时固定解析，每次认证按数据库时钟排除到期记录。审批使用带 tenant、操作者与 pending 状态的原子更新，防止并发重复批准。申请人与审批人的可信来源、最小目录字段投影和批准范围的正式授权上限见 ADR 003。
