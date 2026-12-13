# IAM 与应用边界

## 责任划分

身份应用提供登录、组织、部门和账号管理入口，维护组织档案、账号资料、部门、任职与职责。每个租户自动建立一个组织。应用入口使用部署声明的应用 ID 解析受信任的凭据命名空间，再把用户名、密码和 MFA 数据交给 IAM。应用不能自行判断租户、角色或数据范围。

IAM 提供主体、登录凭据、租户成员、登录身份、会话、授权决策、资源目录、审计、MFA 和恢复证明。登录后所有业务应用仍通过 Capability Gateway 使用 IAM 的 Principal 和授权结果。

## 应用登录命名空间

用户名在应用命名空间内唯一。部署注册中的 signIn.id 和 signIn.namespace 确定应用入口，命名入口为 /sign-in/<id>。默认管理应用的[清单](../applications/identity/plugin.yaml)声明入口 `identity` 与命名空间 `local`，[部署装配](../deployment/register.go)登记 `administration` 别名。二者的登录行为参见[应用登录用例](../tests/integration/iam_application_sign_in_test.go)。前端不要求用户填写认证域。应用命名空间来自服务端部署注册，客户端不能通过请求字段覆盖。

注册和密码找回复用应用登录入口。应用路由固定命名空间后，IAM 只按该命名空间查找登录账号。OIDC/SAML 入口和回调目前归默认管理应用使用，完成后的会话和授权由 IAM 管理。

组织、部门和账号 Runtime 页面由托管的 `com.horizon.identity` 应用贡献。登录账号、租户成员关系、可选身份绑定与有效授予由 IAM 校验。部门任职可以决定应用内的资源范围，不能用来选择 IAM 登录身份。核对[身份接口](api-contracts.md#会话与身份)和[任职用例](../tests/integration/identity_department_memberships_test.go)。

## 约束

- 不接受客户端提交的 realm 作为认证边界。
- 应用登录 ID、命名空间和默认入口由部署清单校验唯一性。
- 不同应用允许同名账号。密码、注册证明和重置证明均按所属应用校验。
- 认证和凭据生命周期沿用 IAM 现有审计事件。
- 登录成功后应用只读取 IAM 返回的会话和授权上下文，不复制权限或审计实现。
