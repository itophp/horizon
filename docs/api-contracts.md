# API 契约

## 变更入口

1. 先区分传输与业务动作。HTTP 服务、路由、请求与响应查 [Goa 设计](../foundation/design/AGENTS.md)、生成接口和 [transport](../foundation/runtime/transport/)。独立业务动作查所属模块的 `Entries()` 和 [Gateway 调用链](capability-invocation-walkthrough.md)，复用现有调用信封。
2. 变更传输时在 DSL 明确 Payload、Result、Required、Validation、HTTP、错误与安全映射。核对[底座写入授权](development-rules.md#执行检查)后运行 `./horizon-cli generate`，检查 Goa、OpenAPI、Orval 的相关输出和手写适配，禁止手改生成物。
3. 同步服务实现、调用方和测试。运行 `./horizon-cli check-generated`，按[测试矩阵](testing.md)验证编译、类型、HTTP 成败路径及受影响的专项。说明字段删除、校验收紧、状态或授权调整对存量调用方的影响。浏览器按[执行范围](testing.md#浏览器执行范围)处理。

[系统演示](../foundation/design/design.go)中，`GET /api/health` 返回存活状态，`GET /api/echo?name=…` 接受 1–80 个字符的名称，返回名称和时间点。这些接口不代表业务请求的鉴权方式。

## 会话与身份

- [身份 DSL](../foundation/design/identity.go)定义 `POST /api/auth/login`，通过 `Set-Cookie` 建立会话。登录、注册和密码找回使用默认入口，或由[命名入口](../foundation/runtime/transport/application_sign_in.go)将 `/api/auth/applications/{application}/…` 映射到同一组凭据接口。应用命名空间来自部署注册，交互租户由服务端确定。详见 [IAM 与应用边界](iam-application-boundary.md)。
- `GET /api/auth/me` 获取当前会话，`GET /api/auth/identities` 列出可用身份，`POST /api/auth/identity` 选择身份，`POST /api/auth/logout` 退出。部门任职由身份应用管理。受限登录会话只允许 [unscopedLoginPath](../foundation/runtime/transport/identity.go) 列出的操作，不能用于业务访问。
- 浏览器凭据入口校验同源 Origin，受保护的会话写请求还校验 `X-CSRF-Token`。已携带的 `X-Horizon-Context` 须匹配当前上下文。机器能力调用和 SAML 回调有各自的协议校验，按[实际路由保护](../foundation/runtime/transport/identity.go)核实。新增路径要检查是否进入预期的中间件。
- `GET /api/admin/snapshot` 返回管理投影。账号、组织、部门与角色的变更按实际注册能力检查授权和 SQL 范围。前端不得从页面可见、客户端字段或快照推导写权限。

## 授权与错误

[IAM 权限目录](../foundation/system/identity/catalog.go)按应用、模块和动作组织。普通可授予能力的公开 `permission` 取 `Authority()`，CLI 列表 `permission` 表示策略组。核对 `capability get <名称@版本> --policy` 与[授权语义](security.md#如何核对权限)，区分内核元权限、私有步骤和普通业务动作。

[临时授权接口](../foundation/design/temporary_access.go)包括 `GET/POST /api/admin/temporary-access` 和该路径下的 `POST /{id}/review`、`/{id}/cancel`、`/{id}/revoke`。申请使用有效会话，审批要求正式 `temporary:approve`。分别保存原始申请和最终决定，批准内容受审批人的正式授权与范围约束。见[临时授权实现](../foundation/system/identity/temporary.go)。

前端 [request](../apps/web/src/api/client/request.ts) 统一处理同源凭据、超时和 AbortSignal，保留 data、status 和 headers。会话令牌不写入 localStorage。[默认查询](../apps/web/src/app/providers/providers.tsx)至多重试一次，写操作不自动重试。HTTP 拒绝和能力结果中的失败都应保留可公开的错误码、字段、原因与关联标识，按[错误契约](development-rules.md#错误契约与验收)渲染中英文反馈。
