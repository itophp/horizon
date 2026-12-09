# IAM 子账号

在工作台进入「个人安全 → IAM 子账号」，为每个接入来源创建独立的调用身份。先选择权限模式，再登记来源公钥。登记时会执行当前密码复验，或检查最近五分钟内完成的 OIDC/SAML 登录会话。权限扩展适用同样的复验规则。

| 权限模式 | 实际授权 |
| --- | --- |
| 继承账号权限 | 父账号当前正式权限与已开放子账号签名调用的能力版本取交集。 |
| 手动选择权限 | 在继承模式的基础上与勾选的具体能力版本再取交集。 |

两种模式都使用父账号当前的数据范围。停用子账号、撤销公钥或收回父账号授权后，后续调用会重新检查。首版验收能力是 `example.record.create@1.0.0`。其余能力由各自模块逐版本声明接入。

## 公钥登记与轮换

在子账号行点击「管理公钥 → 登记公钥」，可直接导入 PEM 公钥，也可点击「生成密钥对」在当前浏览器生成 Ed25519 密钥。生成后，页面自动填入公钥并提供私钥下载。接入方保管私钥，服务端只接收登记的公钥。[Web Crypto Ed25519](https://www.w3.org/TR/webcrypto-2/#ed25519)

登记后，公钥表格显示调用时填写的密钥 ID。默认有效期为 30 天，支持自定义未来时间和永不过期。同一个子账号可登记多把公钥。轮换时先登记新公钥并验证调用，再撤销旧公钥。

也可在接入端预先生成 Ed25519 密钥对。

```bash
openssl genpkey -algorithm Ed25519 -out integration-private.pem
openssl pkey -in integration-private.pem -pubout -out integration-public.pem
```

## HTTP 调用

向配置的公开地址发送 `POST /api/capabilities/signed/{name}`。代理须保留公开 Host、路径、查询字符串及正文。请求使用 `Content-Type: application/json`，例如可签名的正文如下。

```json
{"version":"1.0.0","idempotencyKey":"create-example-001","input":{"title":"Signed example"}}
```

服务签名配置使用 [RFC 9421](https://www.rfc-editor.org/rfc/rfc9421.html) 的固定 `sig1` 配置和 [RFC 9530](https://www.rfc-editor.org/rfc/rfc9530.html) 的 SHA-256 `Content-Digest`。依次准备以下字段。

1. 对实际发送的原始正文计算 SHA-256，填入 `Content-Digest`。格式为 `sha-256=:<标准 Base64 摘要>:`。
2. 生成签名参数。`created` 和 `expires` 为 Unix 秒，`expires` 在 `created` 之后且间隔至多五分钟。`keyid` 使用 IAM 返回的小写 UUID。`nonce` 使用每次请求独立生成的随机 URL 安全字符串。
3. 根据下方顺序组成四行签名原文，行间使用 LF，末尾无需换行。使用 Ed25519 私钥签名原文。
4. 将签名参数前加 `sig1=` 作为 `Signature-Input`。签名结果作为 `Signature`，格式为 `sig1=:<标准 Base64 签名>:`。

```text
"@method": POST
"@target-uri": https://api.example.com/api/capabilities/signed/example.record.create
"content-digest": sha-256=:<标准 Base64 摘要>:
"@signature-params": ("@method" "@target-uri" "content-digest");created=<Unix 秒>;expires=<Unix 秒>;keyid="<密钥 ID>";nonce="<随机值>";alg="ed25519"
```

网络超时后，用新 nonce 签名同一业务请求，保留原幂等键。切换子账号会使用独立的幂等空间，轮换同一个子账号的公钥则共用原幂等空间。

## 授权与审计

签名入口只接收标记 `signed-subaccount` 的固定能力版本。Gateway 在进入原子事务前刷新授权，事务内重新核对父账号、子账号、密钥以及能力许可。签名业务调用使用 Direct 执行，写入和成功审计在同一事务提交。个人安全页可按子账号查询父账号、密钥 ID、能力、结果与关联 ID。
