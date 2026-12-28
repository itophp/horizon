# 业务应用插件化与内核边界说明

## 目的

本文说明新增业务应用时应如何选择“应用插件贡献”和“底座核心变更”，避免每新增一个业务能力都修改 IAM、Runtime、文件、治理等核心目录。适用范围包括新业务模块、内置业务应用、外部协议集成，以及需要复用平台身份、权限、文件和 Runtime 的功能。

核心原则：

- **业务语义归应用**：能力定义、实体、事件、页面、菜单、文案、协议适配和业务配置由所属应用维护。
- **平台语义归底座**：身份认证、授权决策、Gateway、事件总线、存储抽象、Runtime 协议和通用扩展机制由底座维护。
- **应用通过扩展点贡献**：应用不直接改核心目录中的业务枚举或清单；应用插件声明权限、能力、实体、事件、应用、组件和文件用途。
- **核心只在缺扩展点时修改**：新增的必须是通用机制，不能是某个业务的专用硬编码。

## 推荐结构

```text
applications/<module>/
  plugin.go             # Plugin interface + Registrar 注册
  plugin.yaml           # builtin 插件 manifest
  module.go             # 模块与 Executor
  capability.go         # 能力契约
  entities.go           # 实体声明
  runtime_v3.go         # Runtime 应用贡献
  options.go            # 需要在启动时注入的部署参数

apps/web/src/features/<module>/
  plugin.tsx            # 前端插件贡献：路由、菜单、翻译、组件
  ...                   # 业务页面组件
```

示意目录按实际贡献取舍，文件名可随模块组织。按[内置插件接入](builtin-plugins.md)核对四处证据。

1. [部署装配](../deployment/register.go)创建插件实例，传入数据库、IAM 或经解析的模块配置，调用管理器注册。插件在仓库中有目录，并不代表它已进入部署。
2. [manifest Schema](../foundation/kernel/plugin/manifest.schema.json)规定可声明的扩展、依赖、策略组、设置等。查看对应版本的 `plugin.yaml`，按需声明。清单本身不能替代实现或启动逻辑。
3. [邮件插件](../applications/mail/plugin.go)在 `Register` 中提交能力、实体、事件与 Runtime 定义。流程和图等由[可选接口](../foundation/kernel/plugin/workflows.go)贡献。区分离线注册、插件进程启动和租户生命周期。
4. 需要前端贡献时核对 [Web 注册表](../apps/web/src/app/plugins/builtins.tsx)。页面定义、组件、路由、翻译及权限标签可以来自不同入口。

## 判断矩阵

| 变更 | 应放哪里 | 说明 |
|---|---|---|
| 业务能力契约 | 应用插件 | 能力归属业务模块，`Entries()` 由插件注册。 |
| 业务实体和状态机 | 应用插件 | 表和业务状态语义由应用维护。 |
| 业务事件 | 应用插件 | 事件名和 payload 语义由应用声明。 |
| 业务页面、菜单、文案 | 前端插件 / Runtime 应用贡献 | 不修改 core i18n 或 central navigation。 |
| 权限目录 | 插件策略组与能力声明 | IAM 按能力名派生授权点，注册不会自动给角色授权。 |
| 内置应用生命周期 | 部署贡献与 Runtime | 部署托管的基本应用由 reconcile 协调。租户可管理应用另查安装、启用与发布状态。 |
| 业务表迁移 | 应用包 `applications/<module>/migrations/` | 核对显式执行点和新旧库。租户生命周期的通用迁移执行器尚未落地。[数据库约定](database-conventions.md) |
| 平台共享 SQL | [部署数据库](../deployment/database/initialize.go)与[共享查询](../foundation/db/AGENTS.md) | 初始化和存量更新核对显式 SQL 输入，共享查询核对实际 sqlc 配置。 |
| sqlc / OpenAPI / Runtime 生成物 | 各生成器指定目录 | 查看配置和[生成范围](development-rules.md#执行检查)，从源生成，禁止手改。 |
| 新文件用途 | 插件声明 + 底座通用扩展点 | Files 提供通用 purpose 注册机制，不写死具体业务用途。 |
| 外部 endpoint 白名单 | 底座通用策略 | 与具体业务无关的 SSRF/TLS/超时策略属于平台能力。 |
| 业务大小、批次、重试配置 | 应用插件配置 | 不塞入 governance core。 |
| Runtime 协议缺陷 | 独立底座修复 | 不混入业务功能变更。 |

## 权限边界

以读取邮件为例，按三个环节核对。

1. [邮件清单](../applications/mail/plugin.yaml)声明 `mail:read` 等策略组。[插件管理器](../foundation/kernel/plugin/plugin.go)将清单权限交给 Registrar。已声明的组无需在 `Register` 里重复添加，也不在 IAM 中增加业务枚举。
2. [邮件能力](../applications/mail/capability.go)中 `mail.message.get` 的 `Definition.Permission` 引用 `mail:read`。[IAM 目录](../foundation/system/identity/catalog.go)用组策略确定范围配置和临时授权资格，以能力名 `mail.message.get` 作为授权点。空组和内核元权限按[授权语义](security.md#如何核对权限)另行检查。
3. 注册后还要验证正式授予、Gateway 检查和资源归属。允许读取本人邮件不能推导出读取他人正文、通用文件或执行其他邮件动作的权限。

## 文件用途边界

### 不应复用普通 attachment 的情况

如果一个业务附件必须满足以下条件，就不应简单使用通用 `attachment`：

- 只能通过业务对象绑定读取；
- 不能出现在通用文件列表；
- 授权语义比通用 `file.content.read` 更窄；
- 删除、保留或清理与业务生命周期绑定。

邮件附件就是这种情况：收件人可以下载某封邮件的附件，但不应因此获得全局文件读取权限。

### 正确扩展方式

不应在 Files 核心里硬编码：

```text
mail_attachment
```

而应提供通用插件扩展点，例如：

```yaml
extensions:
  - file-purpose
filePurposes:
  - mail_attachment
```

Files Service 启动时合并插件声明的可信用途，并统一处理：

- upload schema；
- 数据库约束；
- 实体/生成校验；
- 绑定式读取；
- 存储和清理。

这样 Mail、Drive、Knowledge 或后续应用都不需要修改 Files 核心枚举。

## 配置边界

### 平台通用配置

以下属于底座通用策略：

- 外部 endpoint 精确白名单；
- TLS 最低版本；
- 连接和读写超时；
- SSRF 防护；
- outbound request 统一预算；
- 存储根目录和密钥策略。

核对实际配置来源。[邮件 Options](../applications/mail/options.go)包含模块可访问的主机和端口。通用出站策略与应用允许的目标分别校验。

### 应用业务配置

新建或改造应用时，把租户管理员可调整的应用专属参数全部通过插件提供给「应用管理 → 对应应用 → 配置」。例如邮件大小、附件数、收件人数、同步批次、发送重试上限。系统设置只保留平台公共项。存量迁移和验收见[应用配置要求](application-settings.md)。

1. 按[插件清单 Schema](../foundation/kernel/plugin/manifest.schema.json)，在 `extensions` 中启用 `settings`，由顶层 `settings` 一次声明。键首段须与插件声明的权限模块一致。`group` 仅用于展示。只提供一个 Runtime 应用时，注册器自动绑定该应用。提供多个应用时，每个设置项用 `applicationId` 指定本插件提供的应用 ID。没有 Runtime 应用的插件无法提供应用管理入口。参见[邮件声明](../applications/mail/plugin.yaml)。
2. 用 `kind`、`scopes`、`default` 及适用的 `choices`、`min`、`max` 描述已明确的业务语义。`default` 是 JSON 编码的字符串，不放租户实际值或凭据。缺少业务依据时先确认，不为满足 Schema 自行补值。
3. 区分 `sensitive`（敏感操作）、`secret`（秘密保护）和 `ui`（普通运行时投影）。管理权限独立判断。提供中英文标签、说明和适用单位，复用现有类型与控件。
4. 插件注册后由部署层汇入共享治理服务。应用通过 `Core.Setting` 等已有接口读取当前租户已生效的值，验证所有消费者，包括后台任务。应用专属参数不写入内核 `governance.Options` 或平台键表。部署参数按部署安全边界注入。

## Runtime 边界

### 内置业务应用

对照[邮件清单](../applications/mail/plugin.yaml)与[注册代码](../applications/mail/plugin.go)检查 `installation`、`managed`、版本和页面贡献。保留已有安装键，变更前核实存量引用及升级路径。

部署基线应用在 manifest 声明 `managed: true`：reconcile 自动为其安装、升级并发布部署基线，租户生命周期和定义能力对它们返回 forbidden，无需为每个租户写种子迁移。示例应用的记录台与 workflow 演示就是这样从平台控制台迁回 `applications/example` 的。

`base_applications.go` 只列平台自有包；插件声明的托管包经 `Catalog.Managed` 合并进同一分类，业务插件 ID 不写死在那里。

### 前端组件

[项目页面](../applications/projects/runtime_v3.go)由 Go 贡献。[Web 项目插件](../apps/web/src/features/projects/plugin.tsx)提供翻译与权限标签。查页面路由时结合 [Router](../apps/web/src/app/router/router.tsx) 与租户已发布定义，避免为已有的 Runtime 页面重复建路由。

Runtime V3 组件的服务端契约由插件调用 `applicationruntime.RegisterUIContracts` 注册。参见[邮件组件契约](../applications/mail/ui_contract.go)中的 `mail-message-list` 和 `mail-message-content`。前端实现、页面引用与契约分别检查。

### Runtime 缺陷

先在已装配的真实入口复现，再区分应用声明、可信组件与公共协议。公共缺陷单独界定影响、授权和回归范围。涉及 `foundation/` 时遵守[底座授权](../AGENTS.md#决策与授权)。应用示例或夹具的结果不能代替当前部署的验证。修复公共协议时单独提交，并在邮件、项目等已装配的 V3 应用中分别回归，避免为单个应用添加专用分支。

## 数据库和生成物边界

按[数据库约定](database-conventions.md)分别核对部署初始化、存量更新、应用迁移执行点、sqlc 与实体检查。新业务迁移随应用维护，不进入内核。应用在 Runtime 中的安装和卸载只表达其生命周期，卸载保留业务记录。Runtime、OpenAPI、TS 和 sqlc 产物从各自的源重新生成。

判断标准是：

- 新表和查询是否由业务模块拥有；
- 生成输入是否来自业务模块契约；
- 生成物是否禁止手改；
- 底座代码是否没有解析业务专用语义。

## 新应用接入清单

新增应用时按顺序确认：

1. 是否可作为 builtin plugin？
2. 清单中的策略组、能力声明与实际授予的动作是否一致？
3. 应用、页面、菜单和翻译是否能由插件贡献？
4. 是否真的需要新平台扩展点？
5. 如果需要，扩展点是否对后续应用通用？
6. 文件用途是否需要插件式 purpose？
7. 外部网络访问是否复用平台 endpoint policy？
8. 应用专属参数是否由插件声明、只在对应应用配置，并由业务代码读取已生效的值？
9. 业务表迁移是否放在本应用包内并由安装/升级/卸载执行？平台表是否才进 `foundation/db`？
10. 底座缺陷是否拆成独立修复？

## 反模式

出现以下情况时说明边界已经失衡：

```text
新业务应用 -> 修改 IAM 权限枚举
新业务应用 -> 修改 base application 清单
新业务应用 -> 修改 core i18n
新业务应用 -> 修改 Files purpose 枚举
新业务应用 -> 修改 governance Options 字段
新业务应用 -> 修改 Runtime central component contract
新业务应用 -> 在 foundation/db/migrations 新增业务表
```

应替换为：

```text
新业务应用 -> 插件 manifest
新业务应用 -> Registrar 能力/实体/事件/应用及需要的可选接口
新业务应用 -> 前端插件注册
新业务应用 -> 平台通用扩展点（如确实缺失）
```

## 落地状态

按本文边界已完成的调整（新增同类应用不应再触碰这些底座清单）：

| 项目 | 状态 |
|---|---|
| 权限目录 | 清单与能力分别提供策略组和动作，IAM 派生权限目录。 |
| 业务设置 | manifest `settings` 声明，governance 经 `RegisterDefinitions` 聚合；内核无业务键。 |
| 业务工作流/图 | 由插件 `Workflows()`/`Graphs()` 贡献，内核只保留类型、校验与通用构造器。 |
| 内存实体作用域 | 部署经 `MemoryEntityScopes` 注入资源、权限与存在性校验能力。 |
| 记忆页面与项目作用域 | 页面行为采集保持暂停。[项目应用](../applications/projects/memory.go)贡献作用域能力与[查询](../applications/projects/query/memory.sql)，通过 `MemoryEntries()` 注册并复用平台记忆策略组。 |
| Runtime 页面业务区块 | 迁回所属应用（示例应用 playground）；控制台只保留平台视角。 |
| 可信 UI 组件 | 插件注册（`RegisterUIContracts`），内核无业务组件名。 |
| 文件用途 | 插件声明 purpose，Files 合并可信用途。 |

后续设计目标是让应用迁移有统一的执行机制。实际交付以已接通的执行入口和数据库回归为依据。
