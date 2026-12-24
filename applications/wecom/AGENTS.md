# 企业微信

继承[业务应用规则](../AGENTS.md)。`builtin:wecom` 独立安装，当前[插件](plugin.go)只贡献 Runtime 应用，[Web 插件](../../apps/web/src/features/wecom/plugin.ts)只提供翻译，无独立菜单、页面或审批能力。按[部署装配](../../deployment/register.go)追踪目录注入和回调接收。审批模板、人员路由、单据、收件去重及同步任务归[审批中心](../approval/AGENTS.md)，企微适配器不直接读写审批表。

## 连接与身份

- [连接配置](channel/config.go)由 `HORIZON_APPROVAL_CONFIG_FILE` 指定。未设置时不启动企微工作线程，指定后加载失败须报错。沿用文件凭据和每个连接独立的令牌缓存。日志和错误不得包含密钥、映射原文、带令牌的 URL 或上游原始响应。
- 新业务用 `ForOrganization` 按可信租户和组织选连接。历史单用 `ForKey` 按租户和原连接键读取，详情同步还核对原配置修订。切换组织映射时保留在途单所需的连接和回调路径。`organization_ids: []` 可保留旧连接而不接新单。账号和部门按连接显式映射，缺失时不得猜测或借用其他连接。
- 对照[应用启停规则](../approval/lifecycle.go)验证两个应用的状态。企微停用后发布目标不可用，已有预览也不能提交。停用任一应用仍可处理在途单，任一应用未安装或已卸载时停止收件与后台同步。

## 审批适配与回调

- [适配器](approval/adapter.go)实现[审批渠道契约](../approval/port/channel.go)。`Compile` 与 `Prepare` 只做本地转换，事务内不得请求企微。改控件时同时核对[模板编译与回读](approval/publish.go)、[企微协议](channel/wecom.go)、预览摘要和实际提单编码，覆盖明细子控件与选项键。
- 模板创建后须回读并匹配控件才能激活。新建已取得 ID 但回读失败或不匹配时保留 ID 和 `unknown`，禁止再次创建。复用已有 ID 时回读不匹配按失败处理。[HTTP 客户端](channel/client.go)区分明确拒绝与写入结果不明，后者禁止自动重试。提单取得非空单号后才能返回 `accepted`。
- [回调入口](plugin.go)仅用路径选择验签材料，禁止从查询参数指定租户或连接。GET 验证回显，POST 经[验签解密](channel/callback.go)并核对企业、应用和 `sys_approval_change` 后，从连接取租户。单号优先取 `SpNoStr`，保留前导零。`Receiver` 传递稳定事件键，审批侧收件成功才回复 `success`。回调只触发回读，禁止据此直接改审批状态。
- 回读时核对单号、原模板与申请人，再按[详情映射](approval/detail.go)转换节点、意见和附件。提单的 `approver.attr` 与回读的 `process_list.apv_rel` 分别映射，不可混用。保留附件来源，原始 `media_id` 仅供服务端使用。[补偿扫描](channel/sync.go)按企微返回的游标翻页，短页仍可能有下一页。

## 验证

按改动选 `go test ./applications/wecom/...`，用本地模拟服务覆盖连接隔离、错误签名、创建后回读不符、写入结果不明与错误脱敏。回调及启停联动另查[同步集成用例](../../tests/integration/approval_sync_test.go)。在真实企业中联调、创建模板或发单前核对授权，模拟结果与实单证据分开记录。
