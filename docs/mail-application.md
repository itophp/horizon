# 个人邮箱与业务应用接入

个人邮箱在「邮箱」中维护。业务邮箱的配置入口、用途和角色权限由使用方负责。[邮箱服务](../applications/mail/application.go)负责通道、凭证、连接测试、同步、历史、附件和发送队列。当前正式接入的业务场景是通知中心的公司公告。下文的招聘邮箱用于说明扩展方法。

## 通知中心的公告邮箱

1. 进入「通知中心 → 通知设置」(`/notifications?tab=settings`)，接入公司邮箱。填写名称、发件地址、SMTP 主机、端口、加密方式、用户名和授权码。主机与端口须在部署的 `MAIL_ALLOWED_ENDPOINTS` 中。连接验证成功后启用，验证失败保留配置供修正。
2. 选中已启用的邮箱，确认绑定。每个租户的公告用途同时绑定一个发件箱。切换失败保留原绑定。可更新名称或 SMTP 参数、轮换凭证、测试、停用、启用和解绑。修改服务器或轮换凭证后需重新测试。已接入邮箱的地址固定。
3. 从「发布通知」勾选邮件，按原有受众、去重规则和个人偏好逐人投递。发布时没有绑定的公告沿用工作区 SMTP。已绑定的公告将邮箱 ID、地址随原投递任务保存。执行时重新检查原绑定、状态与已验证通道，遇到解绑、改绑或停用记为 `sender_unavailable`。SMTP 结果不明记为 `smtp_ambiguous`，停止自动重试。公告沿用原通知投递记录，登录验证码等其他邮件沿用原配置。
4. 获得直接发信权限后，进入「写业务邮件」(`/notifications?tab=write`) 自行填写收件人、主题和正文。发件人固定为当前可用的公告邮箱。缺少可用绑定时不能直接发送。进入「邮件发件箱」(`/notifications?tab=outbox`) 查看本人提交的投递状态。提交成功代表进入队列。此处不提供撤回或手工重试。

| 使用人 | 动作权限 |
| --- | --- |
| 配置人员 | 用 `notification.mailbox.list` 打开设置。按职责授予同前缀的 `onboard`、`update`、`credential.replace`、`connection.test`、`enable`、`disable`、`bind` |
| 公告发布者 | `notification.send` 和已有受众范围 |
| 直接写信者 | `notification.mailbox.send`。发件人选项按本人实际发信权过滤。上传附件另需 `notification.mailbox.attachment.upload` 和 `file.upload` |
| 查本人投递 | `notification.mailbox.delivery.list` |
| 查该用途的团队已发送历史 | `notification.mailbox.message.list`、`notification.mailbox.message.get`，已读和下载分别使用 `notification.mailbox.message.flag.update`、`notification.mailbox.attachment.read`。当前提供服务动作，通知中心的邮件发件箱只展示本人投递 |

## 其他应用如何接入

以招聘收件为例。业务应用提供自己的设置和收件页面，在[部署装配](../deployment/register.go)中使用当前邮箱插件实例注册动作。下面的安装标识和动作名称是示例，需换成实际安装和业务权限。

```go
intake := mail.Application{
    Installation: "builtin:recruitment",
    Purpose:      "intake",
    Prefix:       "recruitment.mailbox",
    Mode:         "receive",
}
registration.Entries = append(registration.Entries, sender.Module.ApplicationEntries(intake)...)
```

- `Installation` 对应本租户的运行时安装标识，`Purpose` 区分同应用的不同用途，`Prefix` 确定具体的可授权能力名。普通应用检查安装启用状态。仅没有 Runtime 安装的内建服务使用 `Platform: true`。客户端不传应用归属、用途、权限码或调用来源。
- 按需求选择 `receive`、`send` 或 `both`。接入、编辑、测试、启停、换密和绑定动作与上表同名。接收使用 IMAP 或 POP3，发送使用 SMTP。仅收件的应用没有发送动作。选定的活动绑定负责新邮件，解绑或切换后有权的使用者仍能查看同用途的历史。每人独立记录已读，无需另设邮箱成员。
- 收件页面通过 Gateway 调用前缀下的 `message.list`（传 `folder=inbox`）、`message.get`、`message.flag.update`、`message.unread.count` 和 `attachment.read`。发信页面使用 `options`、`attachment.upload`、`send` 和 `delivery.list`。发件箱也可传 `folder=sent` 查询已发送历史。界面可复用[连接、凭证与写信组件](../apps/web/src/components/shared/mail/)。
- 如果要在其他能力内部读取邮件，在声明的 `Callers` 列出允许的直接上级能力及版本，例如 `recruitment.application.open@1.0.0`。通过 Gateway 组合，调用者仍须具备相应子动作权限。事务执行器内不可互调。模型上下文和未登记的调用方不能读取业务邮件。
- 收件同步在事务中写入 `mail.message.received` 事件。应用邮箱事件包含 `ownerInstallation`、`purpose`、`mailboxId` 和 `messageId`。事件用于定位，消费方按自身业务权限读取详情。订阅事件与实际业务处理需要在使用方实现。
- 有独立受众和持久化投递任务的服务可参考[通知发布](../foundation/system/notifications/announcements.go)与[通知投递](../foundation/system/notifications/service.go)。通过[通用接口](../foundation/system/governance/mail_transport.go)在入队事务保存发件人快照，按当前绑定投递一次。调用方保留受众校验、幂等与重试职责。新应用按正常流程补权限、文案、目录生成和测试，无需在邮箱插件中添加业务分支。

## 启动升级和数据边界

[邮箱插件启动](../applications/mail/migrate.go)在当前 schema 的事务锁内顺序升级。按常规流程备份，启动账号需要相应 DDL 权限。核对已安装的邮箱版本、角色权限和在途投递。

- 个人邮箱保留原所有者、凭证、默认发件箱、邮件、已读和队列。相同地址可在独立用途下另行接入，系统不会读取个人凭证用于业务接入。多处接入同一个收件地址时应检查是否符合业务预期。
- [归属迁移](../applications/mail/migrations/00004_application_mailboxes.sql)把原公告绑定迁到通知中心，保留原 ID、通道、凭证、状态和历史。缺少部署归属时有存量绑定的升级会回滚。此前双向的公告箱保留收件数据，通知用途只开放 SMTP 和已发送历史。升级后按新业务动作授权，原成员资格不会自动转换为通知权限。
- 其他旧共享箱保留原归属和原有成员访问范围。个人邮箱仍可切换到已获授权的旧共享箱。旧管理接口仅操作未归属应用的共享资源，原 `/mail/shared` 页面和旧的公告绑定动作已移除。新的业务接入从业务应用发起。
- [应用邮件访问](../applications/mail/migrations/00005_application_access.sql)按租户、安装、用途、方向和实际账号隔离。直接写信的队列复核提交人的身份、当前权限与绑定。授权失效的待发任务在投递时失败。已被服务器接受的邮件无法撤回。未发送草稿的上传文件不会因离开页面自动清除。

## 个人邮箱与共用收发实现

- 业务模块位于 `applications/mail`。个人邮箱归 IAM 账号，使用 SMTP 发件，收件可选 POP3 或 IMAP。业务邮箱归租户，可以仅收件、仅发件或双向收发。
- `mail.mailbox.onboard` 在同一事务创建 mailbox、通道和密封凭证，并验证收发连接。双通道成功后自动激活，失败时保留 unverified 供修正。第一个邮箱自动成为默认发送邮箱。
- AI 工作台和内嵌助手可在对话内发起同一接入能力。待办卡先展示邮箱地址、协议及收发服务器，再收集授权码，主操作为连接邮箱，次操作为取消。两个入口复用确认卡、密码字段与 Gateway 确认接口，无需改变邮箱 Runtime 页面。卡片绑定开始调用的登录会话，只有该会话可填写并提交。Gateway 以原调用继续验证与保存，授权码由表单直达 Gateway 和邮箱执行器，模型、审批记录和审计仅接触脱敏内容。验收覆盖双入口、跨会话拒绝、缺失或额外字段、重复提交和双语状态提示。实际窄屏与浅暗主题验收遵循浏览器执行规则。
- 发送入口 `mail.message.send` 创建正文、收件人、附件绑定和 `mail_outbound_deliveries`。系统 worker 经 `mail.outbound.process` 执行已提交的投递，待确认的发送请求由提交能力处理。未到上限的失败自动回到 queued 并指数退避，超时标记 ambiguous。
- POP3S worker 经 `mail.inbox.sync` 按 UIDL 分批复制新邮件及附件，并保留原始远端邮件。导入过的 UID 在选取批次前过滤。
- IMAP worker 经系统专用能力 `mail.inbox.imap.sync` 只读打开 INBOX，按 UID 增量拉取。UIDVALIDITY 变化后重新定位，UID 游标和本地邮件随事务一起提交。收件同步保留远端邮件及已读状态。
- 入站 HTML 与出站 Markdown 生成的 HTML 均经 bluemonday allowlist 清理；可信正文组件使用 sandboxed iframe 展示 HTML，缺失时回退纯文本。
- 页面按邮箱域名及收件协议预填主机、默认端口和用户名。IMAP 可选 TLS（993）或 STARTTLS（143），POP3 使用 TLS（995），端口可自定义。邮箱编辑、凭证轮换、附件上传、发送重试/取消和连接测试均走对应 Gateway capability。

## 安全与一致性边界

- 按能力名授予权限，例如 `mail.message.get`、`mail.message.send` 和 `mail.mailbox.update`。`mail:read`、`mail:send`、`mail:configure` 与 `mail:sync` 是策略组。个人邮箱仍核对本人范围，应用邮箱按租户、安装、用途和具体动作过滤。后台同步和投递受系统来源及专用身份限制，详见[安全规则](security.md)。
- 凭证：AES-GCM 密文，AAD 绑定租户、邮箱、用途和版本；仅 fingerprint/版本可投影。
- 网络使用 `MAIL_ALLOWED_ENDPOINTS` 精确匹配主机和端口，并校验证书。SMTP 和 IMAP 支持 TLS/STARTTLS，POP3 使用直连 TLS。
- [自动领取](../foundation/db/query/mail.sql)同时核对租户、编号、`queued` 状态、到期时间和启用邮箱。旧扫描结果不能重新领取退避中、已失败或结果不明的投递。[用户重试](../applications/mail/delivery.go)独立检查提交人、状态和既有重试上限。
- SMTP 按至少一次处理。超时标记为 `ambiguous`。远端接收后本地事务仍可能失败，重发前需要核对供应商投递记录。POP3 和 IMAP 本地导入按远端 UID 去重。

## 界面实施

1. 账号持有人在邮箱配置中连接或维护自己的外部邮箱，在收件箱、已发送和发送队列中查看邮件状态。
2. 收件箱和已发送使用目录与列表两栏，窄屏时目录链接换行到列表上方。列表优先展示主题、发件人和日期，未读邮件同时使用圆点、加粗和文字。分页由 URL 参数控制。
3. 阅读使用独立详情页，正文按邮件格式展示，可切换至纯文本。发件人、收件人、抄送、时间、回复与附件在详情内。已导入邮件的 MIME 编码主题在读取时解码。
4. 配置页把「连接邮箱」放在标题行。邮箱信息排在下方紧凑列表中，编辑、凭证更新、连接测试和启停使用行菜单。短表单使用 EditorDialog，凭证更新单独提交，失败保留输入。
5. 写信采用 B4/L6 独立页面。发件账号、收件信息、Lexical HTML 编辑器和附件分组排列。编辑器输出 HTML，`mail.message.send` 清理 HTML 并生成纯文本备用正文。已有调用方可继续提交 Markdown。退出有修改的写信页时，页面取消按钮要求确认。
6. 六个 V3 页面由 `applications/mail` 装配。目录、Provider 和 Action 由 Runtime 声明，邮件摘要列表、写信、凭证输入与阅读使用可信组件。校验覆盖空列表、已读未读、打开详情、HTML 渲染切换、编辑提交、附件和连接失败。窄屏和浅暗主题的实际视觉验收遵循浏览器执行规则。

## 验证状态

业务邮箱回归见[公告箱升级](../tests/integration/mail_application_upgrade_test.go)、[应用收发及调用来源](../tests/integration/mail_application_dispatch_test.go)、[个人邮箱升级](../tests/integration/mail_personal_upgrade_test.go)、[授权及历史](../tests/integration/mail_shared_management_test.go)、[收发和附件](../tests/integration/mail_shared_dispatch_test.go)及[公告投递](../tests/integration/announcement_transport_test.go)。使用隔离 PostgreSQL，外部端点默认拒绝，公告成功和超时用可控传输替身验证。

已实现单元/组件测试覆盖凭证 AAD、HTML 清理、MIME 解析、endpoint 精确白名单、超时分类、自动表单、附件接线、发送重试与 sandbox 渲染；真实 PostgreSQL 集成覆盖迁移、多邮箱、失败保存在 unverified、发送事务/事件、审计脱敏与跨账号拒绝。真实外部 SMTP/POP3 服务器互通和浏览器验收须在独立环境中另行执行，不用单元测试代替。
