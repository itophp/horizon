# 审批中心接入企业微信

## 配置位置

API 服务启动时由 [wecom.FromEnv](../applications/wecom/plugin.go) 读取环境变量 `HORIZON_APPROVAL_CONFIG_FILE`。企业微信插件没有独立设置页。复制[完整示例](approval-center-a01/connections.example.yaml)到仓库外的受限目录，仅保留实际使用的连接。Windows 下可在启动 API 的 PowerShell 里设置

```powershell
$env:HORIZON_APPROVAL_CONFIG_FILE = 'D:\HorizonConfig\approval.yaml'
```

如果由 Windows 服务或容器启动，在对应的 API 服务进程设置这个变量并挂载文件。重启 API 后生效。未配置时可设计表单和试算，无法向企微发布或提单。设置了路径但读不到文件、包含未知键或映射冲突会导致加载失败。

## 单企业示例

下列 ID 和路径是示例。左侧数字是 Horizon 内部 ID，右侧是对应的企微标识。

```yaml
approval:
  timezone: Asia/Shanghai
  callback_addr: "127.0.0.1:18082"
  connections:
    - key: company-a
      revision: 1
      provider: wecom
      tenant: tenant-demo
      organization_ids: [11]
      corp_id: "ww-example"
      agent_id: "1000011"
      secret_file: 'D:\HorizonConfig\app-secret.txt'
      callback:
        path: /callbacks/approval/company-a
        token_file: 'D:\HorizonConfig\callback-token.txt'
        encoding_aes_key_file: 'D:\HorizonConfig\callback-aes.txt'
      account_userids:
        "201": "zhangsan"
        "202": "lisi"
      department_ids:
        "101": "5"
```

| 项目 | 到哪里找、怎样填写 |
| --- | --- |
| `corp_id`、`agent_id`、`secret_file` | 企微管理后台的企业 ID、自建应用 AgentId 和应用 Secret。Secret 单独存成纯文本文件，YAML 只写文件路径。 |
| 审批权限 | 将自建应用加入企业微信「审批 → 可调用接口的应用」，核对可见范围、审批数据权限和应用要求的可信 IP。 |
| 回调 | 在同一应用配置接收审批状态变化事件。把 Token 和 EncodingAESKey 各存一个纯文本文件。示例外部 URL 为 `https://企业域名/callbacks/approval/company-a`，反向代理到上述回环监听地址，完整保留路径、查询参数和请求体。必须能通过企微 GET 验证，并收到 POST 通知。 |
| `tenant`、`organization_ids` | Horizon 租户标识和组织 ID。同一租户、同一组织只能命中一个连接。 |
| `account_userids` | 申请人、审批人、抄送人以及表单中的成员分别映射到该企业内的 UserID。 |
| `department_ids` | 发起部门、表单所选部门分别映射到企微数字部门 ID。 |
| `key`、`revision` | 连接键长期保持稳定，配置变更递增正整数修订号并重新发布受影响模板。旧连接仍有在途单时，保留原连接、修订和回调路径，按需用空组织列表停止接新单。 |
| `timezone` | 使用实际业务时区。日期、日期时间及起止时间依此转换。假勤每日分片按企微要求使用东八区零点。 |

三个凭据文件均由 API 服务账号读取，勿提交仓库或粘贴到聊天。即使不启用回调监听，[配置加载器](../applications/wecom/channel/config.go)也要求提供回调路径和两个凭据文件。

## 启用和验收

1. 在应用管理核对当前租户的企业微信和审批中心均已安装启用。审批中心新部署版本为 `1.4.0`，已有安装先查看升级差异，保留租户定制。旧页面快照可能拒绝新字段。
2. 给设计者配置模板编辑、试算、发布及引用目录的权限。申请人需要可发起模板、草稿、预览、提交、本人单据等相应权限。成员选择使用 `identity.account.options` 和 `identity.accounts.read`，部门使用 `identity.departments.read`，关联单使用 `approval.instance.list`。附件另查上传权限和文件策略。
3. 试算只检查本地表单和路由。正式发布会在企业中真实创建模板，回读匹配才激活。模板名称在企微不能重名。仅流程变动可复用原表单。新建成功但回读不匹配时保留远端 ID 和未知状态，先人工核对，不要重复创建。
4. 在获授权的测试企业核验发布、申请预览、提交回执、企微审批和详情回流。核对正式单号、流程、附件与回调签名。受理不等于审批通过。模拟测试不能确认企业权限、出口 IP、真实模板限制或回调可达性。

## 对接范围

- [创建模板](https://developer.work.weixin.qq.com/document/path/97437)和[模板详情](https://developer.work.weixin.qq.com/document/path/91982)分别处理创建配置与回读。支持单行、多行、数字、金额、日期、日期时间、单选、多选、成员、部门、说明、附件、图片、明细、位置、关联审批单、时长、请假、出差、外出、加班和收款账户。图片走 File 的仅拍照配置。说明使用提示内容和可选链接。明细不嵌套假勤和明细。
- [提单](https://developer.work.weixin.qq.com/document/path/91853)时明细中的附件也计入整单 6 件限制。关联审批单使用同连接本人有权查看的已受理申请。位置由申请人输入地点、地址和经纬度。时长和假勤需明确秒数或允许的每日分片，假期选项由企微回读。收款账户按提单文档引用的[详情](https://developer.work.weixin.qq.com/document/path/91983)中 `bank_account` 结构编码，仍需真实企业验收。
- 详情展示已提交快照，回读时应用企微隐藏标记和计算时长，收款账号仅展示尾号。电话本次未接入。公式、补卡、调班未列入 97437 的创建控件清单，保留草稿设计入口并说明发布限制。

