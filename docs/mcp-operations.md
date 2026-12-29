# 远程业务 MCP 接入与恢复

> 现行身份与目录见[远程 MCP 安全边界](security.md#远程-mcp-动态能力目录现行)。每次请求按租户、账号、可选身份绑定和当前正式权限生成工具目录。业务调用经 Gateway 核对范围、来源、风险和审批。写入重试复用稳定的 `_meta.idempotencyKey`。


## 服务与账号

部署现有 Go 服务并执行新增迁移，前端代理精确 `/mcp` 至 Go。生产使用 HTTPS、COOKIE_SECURE=true 和 HTTPS PUBLIC_APP_URL，代理保留原 Host 与 Authorization；不要记录请求正文/Authorization。开发使用 `./horizon-cli migrate` 与既有启动命令；测试使用隔离 schema，不迁移开发库代替验收。

登录并切换到所需身份后，进入“远程 MCP”，填写名称、有效期和当前密码创建。默认 30 天，最大 90 天，最多 20 个有效 Token。完整值仅显示一次，请保存到客户端的凭证存储。轮换立即撤销旧值并显示新值，保留原到期时间。撤销也需要当前密码。工具目录按该身份的当前正式权限动态计算。

配对用 `mcp_context_get` 核对租户、账号和可选身份绑定。通过标准 `tools/list` 发现当前可用工具。字典选项按 `dictionary.options.read` 及来源权限核对，通知收件范围限本人。MCP 不继承临时授权。验证失效时检查 Token、账号和绑定的实际状态，网页退出与显式撤销分开处理。

## Horizon App

把 `horizon-app.exe` 放入项目目录，打开 PowerShell 7。Linux 和 macOS 使用对应平台的 `./horizon-app`。客户端不需要本地 Horizon 源码或数据库。源码构建可在仓库根执行 `go build -trimpath -o horizon-app.exe ./cmd/horizon-app`。

服务端需先部署带有应用 CLI 协议的版本，并通过既有数据库初始化链执行 [凭据升级](../deployment/database/mcp_app_tokens.sql)。反向代理保留精确 `/mcp`、Host、Authorization 和 `X-Horizon-App: 1`。客户端会拒绝未返回版本化契约的服务。仅数字回环地址允许 HTTP。

### 首次连接

在远程站点切换到目标身份，打开「Agent 协作」中的「MCP Server」。使用「添加应用专用 Token」选择所需的能力版本，例如 `project.list@1.0.0` 和 `project.create@2.0.0`，完成当前密码验证。在可信终端中把一次性显示的 Token 输入隐藏提示。个人 Token 也可连接，其目录随账号正式权限变化。专用 Token 保留选定的精确版本上限。授权组合入口时应了解其内部动作。若需用 Runtime 动态指定 Provider 或 Action，还要选中具体目标版本。

```powershell
.\horizon-app.exe init --profile dev --endpoint https://dev.example.com/mcp
.\horizon-app.exe whoami
.\horizon-app.exe doctor
.\horizon-app.exe application list
.\horizon-app.exe capability list --app projects --read-only --jsonl
.\horizon-app.exe capability get project.create@2.0.0 --json
.\horizon-app.exe capability schema project.list
.\horizon-app.exe call project.list --input '{"page":1,"pageSize":20}' --json
```

初始化在当前目录写入 `horizon-app.yaml`，自动记录租户、账号和可选的身份绑定。每次业务调用前都会重新比对。Windows 默认使用当前用户的 DPAPI 保护令牌。Linux 和 macOS 初始化须指定凭据来源，可按下节使用环境变量，或执行 `./horizon-app init --profile dev --endpoint https://dev.example.com/mcp --store file`。各平台的 `--store file` 都会将令牌存入用户配置目录下的独立明文文件，请限制本机目录访问。

移动配置文件后用 `auth login` 重新绑定。`auth logout` 删除该项目的本地凭据，远程撤销仍在页面完成。为同一文件增加新连接时用新的 `--profile` 执行 `init`。用 `profile list` 查看连接，`profile use dev` 切换默认连接，或用 `--profile dev` 指定单次请求。用 `--config` 显式选择配置文件。

### 脚本和无人值守

CI 密钥服务可注入 `HORIZON_DEV_TOKEN` 及独立可信变量 `HORIZON_DEV_TOKEN_ENDPOINT`，后者必须与完整服务 URL 相同。用 `init --endpoint https://dev.example.com/mcp --profile dev --token-env HORIZON_DEV_TOKEN` 验证并生成配置，或按实际身份填写以下示例。若使用身份绑定，需要把 `identityBindingId` 也写入 profile。不要把真实 Token 放入项目 YAML、URL、日志或命令参数。也可以在初始化或本地重新登录时同时提供 `--token-stdin` 和可信 `--endpoint`，通过管道一次性传入密钥。

```yaml
version: 1
default: dev
profiles:
  dev:
    endpoint: https://dev.example.com/mcp
    tenantId: tenant-a
    accountId: 42
    tokenEnv: HORIZON_DEV_TOKEN
```

能力目录支持 `--search`、`--risk`、`--app`、`--read-only`。应用列表按可见能力的应用标识汇总，平台级无应用标识的能力仍可通过能力列表查找。`get` 提供当前身份可见的输入、输出、风险、审批声明和幂等要求。实际审批以执行回执为准。可使用能力原名或目录的工具别名，如 `project_list`。只授权了非默认版本时须显式传 `@版本`。

### 写入和异步回执

以下命令会创建真实项目，请仅在获得授权的环境中执行。一次业务操作使用一个稳定的 `--key`，最多 128 字节。支持 `--input`、`--file` 或 `--stdin` 三选一传入 JSON 对象。未传时输入为空对象。

```powershell
$receipt = .\horizon-app.exe call project.create@2.0.0 --input '{"code":"P001","name":"测试项目"}' --key project-P001 --json | ConvertFrom-Json
if ($LASTEXITCODE -eq 3) {
  .\horizon-app.exe invocation wait $receipt.invocationId --timeout 2m --json
}
.\horizon-app.exe invocation list --limit 10 --jsonl
```

默认输出可读表格或缩进 JSON。`--json` 输出单个 JSON，列表的 `--jsonl` 逐条输出。诊断写入标准错误。退出码 0 表示成功，1 表示错误、失败或取消，2 表示参数错误，3 表示已请求或执行中，4 表示等待网页审批。等待到期返回最近状态，停止等待不会取消业务。

`invocation get <ID>`、`wait` 和 `list` 仅返回当前凭据仍有权查询的状态回执。查询不包含原始参数或结果正文。若需要取回可重放写入的结果，保持同一凭据、版本、输入和键重放。写入超时、结果超限或审计失败均可能发生在业务提交后，不要更换幂等键直接重试。专用 Token 轮换后保留授权和到期时间，但不继承旧 Token 的幂等键和历史记录，先核实在途业务。详细边界见[远程 CLI 授权](security.md#远程应用-cli-的授权)。

## 点击安装

在需要接入客户端的电脑、仓库根启动：

```sh
MCP_BUSINESS_URL=https://YOUR_HOST/mcp pnpm mcp:helper
```

本机开发可用 loopback HTTP，远程地址要求 HTTPS。助手监听 127.0.0.1:18796，终端打印配对码。在页面“安装与连接诊断”输入配对码和 Token，核对 Token 身份与当前可信上下文一致。点击目标客户端，核对地址与平台后确认。部门任职不作为配对凭证。

Codex 通过本机官方 CLI 配置；可用 CODEX_BIN 指定已有 CLI 路径。WorkBuddy 合并本机 `.workbuddy/mcp.json`。两者安装同一个受限 stdio 桥与 baseline-business 使用指南。安装完成后按客户端要求重启/刷新 MCP，不能把“已安装”当成“已连接”。

助手不运行时可复制页面中的无秘密配置，按客户端规则提供 Token。不要把真实 Token 写进共享配置、分享链接或命令参数。Codex 环境变量方式须确保实际 GUI/CLI 进程能获取变量；使用助手安装的本地凭证文件方式可避开 GUI 环境继承差异。

## 测试连接

独立诊断不要求启动助手。输入 Token 后点击“测试远程连接”，只有远程初始化、工具发现和 `mcp_context_get` 都成功才显示成功；结束后清空输入。失败时检查有效期、撤销、账号、身份绑定和代理。此诊断证明当前浏览器至远程服务可用，真实 Codex/WorkBuddy 仍须各自调用一次工具确认。

## 恢复与卸载

安装只修改目标客户端的 baseline-business 配置、同名使用指南和独立凭证文件，不覆盖其他服务。修改前的文件带 `.backup-时间戳` 后缀。失败可能已经保存了凭证或部分配置，先停止助手，再在本机恢复相应备份；备份凭证同样属于秘密，限制访问并按需安全移除。

- Codex 配置：`~/.codex/config.toml`，通过官方 `codex mcp remove baseline-business` 移除该条配置，或恢复完整备份。
- WorkBuddy 配置：`~/.workbuddy/mcp.json`，仅移除 mcpServers.baseline-business 或恢复备份，保留其他条目。
- 凭证：`~/.local/share/baseline-mcp/codex.json` 或 `workbuddy.json`；不再使用时移除文件及其秘密备份，并在网页撤销 Token。
- 使用指南：Codex 的 `~/.agents/skills/baseline-business` 或 WorkBuddy 的 `~/.workbuddy/skills/baseline-business`，需要恢复旧版本时使用同名备份。

MCP_CLIENT_HOME 仅用于独立测试客户端配置，正常安装应省略。移动仓库或 Node 路径后重新安装。助手关闭不影响已安装 stdio 桥直接连接远程服务。

本轮实现及已执行验证见 [验证记录](mcp-verification.md)。WorkBuddy 桌面端最终调用由用户选择自行完成，步骤见该记录；助手和原生 CLI 通过不代替此项。

## 为工作台和 AI 助手接入外部 MCP

在左侧「AI 配置 → 外部 MCP 连接」添加连接。个人连接归本人。具有租户范围权限的管理员可以管理组织连接并按账号授予使用权。平台操作员可发布全局模板，租户管理员从模板创建本租户的连接，并配置该连接自己的凭证和授权。

1. 保存 HTTPS 端点以及传输和版本策略。如果该端点需要 Bearer Token，在连接的凭证操作中录入。
2. 测试连接，确认协商版本、会话模式和远端工具。测试只列出工具。
3. 审核输入 Schema 并逐个允许只读工具，再发布该修订。没有只读标记的旧工具需由发布者依据服务行为确认。明确声明会写入的工具不可发布。
4. 具有 `mcp.connection.tools` 和 `mcp.connection.invokeRead` 正式权限的账号，可以在工作台和 AI 助手里发现并调用同一批已发布工具。组织和全局实例还需授予该账号连接使用权。

`mcp.connection.tools` 返回连接 ID、当前发布修订、工具名称、摘要和输入 Schema。通过 Gateway 调用 `mcp.connection.invokeRead` 时提交该工具的引用和参数。每次调用都会重新校验连接授权、当前发布修订及工具摘要。Agent 发起凭证变更时，使用对话中的安全表单提交凭证。

更新时创建候选修订并重新测试。恢复旧修订要求它与当前凭证版本匹配。更换或清除租户连接凭证会停用该连接，重新探测并发布后可继续使用。全局模板的探测凭证独立轮换，原已发布的模板版本仍可供租户使用。当前支持旧 HTTP+SSE、旧 Streamable HTTP 的有会话和无会话模式，以及 `2026-07-28` 无状态 Streamable HTTP。已有出站连接的后续调用仍受停用和授权撤销约束。
