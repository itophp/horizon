# 企业微信

继承[业务应用规则](../AGENTS.md)。`builtin:wecom` 独立安装，当前[插件](plugin.go)贡献 Runtime 应用、工作区设置和 `wecom.configuration.check`，[Web 插件](../../apps/web/src/features/wecom/plugin.ts)只提供翻译，无独立菜单、页面或审批能力。按[部署装配](../../deployment/register.go)追踪目录注入和后台查询。审批模板、人员路由、单据、收件去重及同步任务归[审批中心](../approval/AGENTS.md)，企微适配器不直接读写审批表。

## 连接与身份

- [连接配置](channel/store.go)由企微插件声明，在应用管理维护。读取可信租户已发布的设置，凭据复用平台加密，缓存按租户、配置值与连接隔离。日志和错误不得包含密钥、身份原文、带令牌的 URL 或上游原始响应。
- 当前每租户使用一组 CorpID、AgentId 和 Secret，所有已授权组织共享该应用。内部绑定按租户和应用身份生成，轮换 Secret 不改变绑定。历史单须按原连接读取，避免改指其他应用。成员身份未接入前禁止提单，不从登录名或本地 ID 推测。部门编号在本地部门资料维护。
- 对照[应用启停规则](../approval/lifecycle.go)验证两个应用的状态。企微停用后发布目标不可用，已有预览也不能提交。停用任一应用仍可处理在途单，任一应用未安装或已卸载时停止收件与后台同步。

## 审批适配与查询

- [适配器](approval/adapter.go)实现[审批渠道契约](../approval/port/channel.go)。`Compile` 与 `Prepare` 只做本地转换，事务内不得请求企微。改控件时同时核对[模板编译与回读](approval/publish.go)、[企微协议](channel/wecom.go)、预览摘要和实际提单编码，覆盖明细子控件与选项键。
- 模板创建后须回读并匹配控件才能激活。新建已取得 ID 但回读失败或不匹配时保留 ID 和 `unknown`，禁止再次创建。复用已有 ID 时回读不匹配按失败处理。[HTTP 客户端](channel/client.go)区分明确拒绝与写入结果不明，后者禁止自动重试。提单取得非空单号后才能返回 `accepted`。
- 只使用后台主动查询和手动刷新，不挂载回调接口。旧回调与 YAML 测试夹具不参与生产配置。扫描只同步本地已受理的单号。
- 回读时核对单号、原模板与申请人，再按[详情映射](approval/detail.go)转换节点、意见和附件。提单的 `approver.attr` 与回读的 `process_list.apv_rel` 分别映射，不可混用。保留附件来源，原始 `media_id` 仅供服务端使用。[补偿扫描](channel/sync.go)按企微返回的游标翻页，短页仍可能有下一页。

## 验证

按改动选 `go test ./applications/wecom/...`，用本地模拟服务覆盖连接隔离、错误签名、创建后回读不符、写入结果不明与错误脱敏。查询及启停联动另查[同步集成用例](../../tests/integration/approval_sync_test.go)。在真实企业中联调、创建模板或发单前核对授权，模拟结果与实单证据分开记录。
