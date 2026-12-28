# 公共能力接入约定

业务功能需要设置项、可维护选项、附件上传/读取/下载或通知时，先加载 [baseline-shared-capabilities](../.agents/skills/baseline-shared-capabilities/SKILL.md)。配置和字典统一共享；身份授权、动态选项、文件和消息的数据权限仍按当前可信上下文执行。范围决策见 [ADR 007](decisions/007-global-governance.md)。

| 能力 | 前端消费入口 | 后端/扩展源 |
|---|---|---|
| 平台公共设置 | 系统设置维护公共项，普通页面用 `useConfiguration` 读取允许展示的值 | `system/governance/registry.go` 注册平台键，复用 `Core.Setting` 及相应解码器 |
| 应用专属设置 | 只在「应用管理 → 对应应用 → 配置」维护，见[接入目标和现状](application-settings.md) | 所属插件 `plugin.yaml` 的 `settings` 扩展声明，注册到共享服务，按租户读取生效值 |
| 本人偏好 | 生成 settingsPreferences，统一 changeLanguage / ThemeProvider | settings.Preferences，注册项的 account 白名单 |
| 选项与历史解析 | 生成 dictionariesOptions；DictionaryOptions 组件；历史 ids 参数 | dictionaries.Options；受控来源复用 identity.ReferenceOptions |
| 持久化字典引用 | 业务表单保存稳定 ID/代码，不保存临时显示标签作为身份 | 原业务范围查询 → 同事务 ReplaceReferences；旧引用从数据库获得 |
| 上传 | `filesUpload`；有界 JSON base64，当前 SDK content 为 string | files.Upload / detect / 注册式 Driver；租户、用途、实际大小和类型验证 |
| 读取/下载 | `filesContent` 或 downloadFile；只存 file ID | files.Content 及业务绑定授权，不暴露磁盘路径；旧文件用上传时 profile |
| 品牌 Logo | brandingLogo（部署绑定公开）/ settingsLogo（本人有效品牌） | 已发布品牌绑定，不能公开任意上传文件 |
| 通知 | notificationsUnreadCount / notificationsInbox / notificationsMessage / notificationsRead / 本人偏好 | notifications.Service、事务事件及持久化投递。新事件类型需扩展受控契约 |
| 业务邮箱 | 业务设置、收件和写信页面复用[邮箱组件](../apps/web/src/components/shared/mail/) | [应用接入声明](mail-application.md#其他应用如何接入)与邮箱插件，按租户、安装和用途隔离 |

上表的能力调用适配见 [Web 能力客户端](../apps/web/src/lib/capabilities.ts)。Goa 描述传输，业务 Definition 定义动作，部分领域 SDK 从注册目录生成，部分函数由开发者维护。`brandingLogo` 等传输客户端见 `apps/web/src/api/generated`。改查询或结构时查[空库和存量升级执行点](database-conventions.md)。生成物从源更新。页面和业务服务不得绕开共享服务写设置表、裸 fetch 上传、公开文件目录或自行发送 SMTP。

新增参数必须有后端真实消费者、受控默认值/验证和双语文案；敏感值仅服务端读取。静态字典与受控动态实体选项分开，关键状态/权限枚举保留契约。文件关联如果需要业务实体级权限，先扩展统一绑定和授权 SQL，不能只隐藏链接。

公共能力变更同时维护对应 Skill、接口/消费者、权限、文档和测试。设置要测发布生效与个人默认；字典要测来源越权与历史；文件要测实际限额、伪类型、路径、范围外下载及旧配置读取。命令和交付门禁见 [testing.md](testing.md)。

人工通知使用 `notificationsAudience` → `notificationsPreview` → `notificationsSend`，再通过 `notificationsSent` 查看。分别核对 `notification.audience.read`、`notification.preview.read`、`notification.send` 和 `notification.sent.read`。[服务内部](../foundation/system/notifications/announcements.go)另校验正式 `notification.send` 及受众范围。通知中心管理站内及 SMTP 投递，SMTP 参数仍在系统设置。Markdown 用 `NotificationMarkdown`，上传后保存附件 ID 并插入 `file:ID`。收件人经 `notificationsAttachment` 读取绑定附件，不要求全局文件管理权。见 [ADR 008](decisions/008-notification-center.md)。

通知角标经 `notificationsUnreadCount` 调用 `notification.inbox.unread.count`，沿用 `notification.inbox.read` 的调用来源和授权范围。服务端按租户、本人、部门和审批权限选出最近 500 条记录，再统计其中未读的站内消息。响应只含 `count`，打开收件箱时再读取消息列表。

## 选项与文件读取

`dictionary.options.read` 使用当前身份的消费授权。没有部门任职时，以工作空间核对范围，不能因此把受限授权扩大到租户全量。读取已发布字典时识别当前定义的 `visibility` 与历史 Goa 定义的 `Visibility`。共享定义仍检查消费者权限，动态选项另查来源资源权限与范围。

`file.content.read`、`settings.logo.read`、`notification.attachment.read`、`mail.attachment.read` 和 `document.artifact.download` 默认返回完整文件。文档的 `metadataOnly` 仍只返回元数据。工具需要小份内容时，在原参数中加 `"contentPage":{"bytes":6000}`。分别解码每页的 Base64 `content`，按顺序拼接字节。后续请求将 `nextContentPage` 作为 `contentPage` 传回同一资源，直至没有下一页。每次都按原入口重新授权并校验完整文件，游标只记录内容摘要与字节偏移。文件内容变化时返回 `conflict`，从头读取。

## 设置定时发布

前端复用 `settingsSchedules`、`settingsSchedule`、`settingsCancelSchedule` 和现有草稿。消费者只读取已发布设置。按[排期实现](../foundation/system/settings/schedules.go)区分下列步骤。

1. 查看、创建、取消分别检查正式 `settings.schedule.list`、`settings.schedule.create`、`settings.schedule.cancel` 与工作空间范围。敏感项经 `settingsReauthenticate` 取得 `settings.schedule` 单次证明，绑定租户、会话、CSRF、资源及版本，创建事务内消费。
2. 到期由 worker 从原租户、账号和可选身份绑定重建 Principal。复查 `settings.schedule.create`、`settings.draft.publish`，重新验证正式授权、范围、草稿摘要、依赖和版本。过期网页会话不能代替重建，临时权限不能替代正式授权。
3. 复用发布逻辑，发布与排期完成同事务。验证未到期、取消、并发、授权撤销和版本冲突，敏感信息不得外泄。设计背景见 [ADR 010](decisions/010-settings-schedules.md)，历史权限名按[现行授权规则](security.md#如何核对权限)解释。

## AI 模型管理

「AI 配置」由平台托管的 [AI 设置应用](../foundation/runtime/app/ai_settings_page.go) 提供，入口为 `/ai-settings`。模型、AI 开关和知识库相关配置由 AI 应用管理。`ai_configuration` 按租户存储配置与修订号。核实具体版本和存量数据时查看实际部署与升级记录。

- AI 配置通过 `ai.config.read@1.0.0` 和 `ai.config.save@1.0.0` 读取及保存。保存经 Gateway 使用事务修订校验，提交后供下一次 AI 调用读取。按[实现](../foundation/ai/configuration/capability.go)分别检查正式 `ai.config.read` 和 `ai.config.save`，均要求租户 ALL。
- AI 配置保存只接受注册的 AI 键，系统设置保存和回退只处理系统键。凭证在服务器加密保存，读取只返回配置状态，能力调用记录和变更事件不记录值。
- 所有模型使用同一个新增和编辑表单。DeepSeek、GLM、OpenAI 兼容向量模型和阿里云百炼是预填条目。字段的适用性由模型类型和协议决定，GLM 的旧页面聊天地址通过可选的 Responses 地址保留。纯文本及多模态模型可用于默认模型和业务分配，向量模型可用于知识检索。
- 模型管理复用 DataTable、URL 类型筛选和 EditorDialog。默认模型、业务分配和 AI 服务有各自的 URL 标签。

### 知识检索向量模型

模型管理提供 OpenAI 兼容向量模型和阿里云百炼 `qwen3-vl-embedding`。原有 OpenAI 兼容连接字段在模型管理中使用原配置键。「AI 服务 → 知识检索」选择向量模型并管理 Redis 连接和索引名。百炼预置北京 DashScope API 基础地址，允许改用与密钥地域匹配的百炼业务空间地址。DashScope 协议按 [百炼多模态向量 API](https://docs.bailian.console.aliyun.com/zh/model-studio/multimodal-embedding-api-reference) 验证模型、地址和向量维度。百炼预填 2560 维，使用其他受支持的维度时生成匹配的独立索引。

更改选型后，下一次请求读取已提交的配置。不同向量连接使用独立的 Redis 索引与键前缀。原有 OpenAI 兼容与百炼默认配置可继续读取原索引。已有文档通过知识库的重建向量操作写入新索引。API 密钥复用 AI 配置的按租户密封和脱敏，重定向响应不转发凭证。检索命中由 PostgreSQL 批量复核文档在当前租户是否仍存在。
