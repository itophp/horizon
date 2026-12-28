---
name: baseline-shared-capabilities
description: "接入或调整系统设置、本人偏好、字典与动态选项、受控文件、品牌 Logo、通知、业务邮箱及定时发布。先核实共享服务与消费者。纯技术枚举、部署密钥或普通列表样式无需新增治理能力。"
---

# 公共能力接入

先从[公共能力接入约定](../../../docs/shared-capabilities.md)找现有消费者、[Web 适配](../../../apps/web/src/lib/capabilities.ts)和原服务。按具体能力名检查[授权与范围](../../../docs/security.md#如何核对权限)。公共配置不意味着附件、来源数据和消息公开。

## 选择实现

- **设置与偏好**。先查 `foundation/system/governance/registry.go` 和使用点。仅新增有实际消费者的键，声明类型、已确定的默认行为、约束、敏感性和双语标签。后端复用共享 Core 的 Setting 和类型解码，前端用 useConfiguration。工作空间设置与本人白名单偏好分开。区分恢复默认、空字符串、false 与零。部署密钥和存储根目录留在部署层。排期核对[创建、取消与到期执行](../../../docs/shared-capabilities.md#设置定时发布)。
- **字典**。状态、权限等契约枚举由对应源维护。可配置选项使用静态字典或已有受控动态来源，核对 `dictionary.options.read`、消费者权限和实际资源范围。保存稳定 ID 或代码。停用项禁止新选，已授权的历史引用用明确 ids 解析。原业务事务中用 `dictionaries.Service.ReplaceReferences` 更新引用，从可信数据库读取旧值与资源标识。
- **文件**。使用 `filesUpload`、`filesContent` 或 `downloadFile`，业务记录只存文件 ID。验证租户、归属、用途、大小、真实内容、像素及失败清理，按原存储版本读取旧文件。私有附件按实体绑定再授权，公开品牌使用已发布绑定。严禁接受客户端磁盘路径或把私有链接当授权。
- **通知**。浏览器角标用 `notificationsUnreadCount`，打开收件箱再加载列表。复用受众、预览、发送及投递记录，按 `notification.send` 验证所有接收者范围，服务端展开、去重、幂等。正文用 NotificationMarkdown，拒绝原始 HTML、危险 URL、外部图片和未绑定文件。收件人按消息绑定下载。新增自动事件先核对事件契约、事务和持久化，禁止业务模块自行发送 SMTP。
- **业务邮箱**。在使用方维护设置和动作权限，按[接入步骤](../../../docs/mail-application.md#其他应用如何接入)从部署声明确定安装、用途和收发方向。复用邮箱服务的凭证、收发和附件校验。公告受众投递与直接写信分开授权。

## 观察实际效果

按[测试矩阵](../../../docs/testing.md#专项覆盖边界)选真实消费者用例。设置验证发布和个人覆盖，字典验证越权及历史，附件验证伪类型、跨租户和存储切换，通知验证受众、重放与绑定下载。SQL 用隔离 PostgreSQL，SMTP 使用隔离服务。按实际影响补[安全](../baseline-security/SKILL.md)、[数据库](../baseline-database-change/SKILL.md)和 Web 检查。
