# 远程业务 MCP 接入与恢复

> 现行身份与目录见[远程 MCP 安全边界](security.md#远程-mcp-动态能力目录现行)。每次请求按租户、账号、可选身份绑定和当前正式权限生成工具目录。业务调用经 Gateway 核对范围、来源、风险和审批。写入重试复用稳定的 `_meta.idempotencyKey`。


## 服务与账号

部署现有 Go 服务并执行新增迁移，前端代理精确 `/mcp` 至 Go。生产使用 HTTPS、COOKIE_SECURE=true 和 HTTPS PUBLIC_APP_URL，代理保留原 Host 与 Authorization；不要记录请求正文/Authorization。开发使用 `./horizon-cli migrate` 与既有启动命令；测试使用隔离 schema，不迁移开发库代替验收。

登录并切换到所需身份后，进入“远程 MCP”，填写名称、有效期和当前密码创建。默认 30 天，最大 90 天，最多 20 个有效 Token。完整值仅显示一次，请保存到客户端的凭证存储。轮换立即撤销旧值并显示新值，保留原到期时间。撤销也需要当前密码。工具目录按该身份的当前正式权限动态计算。

配对用 `mcp_context_get` 核对租户、账号和可选身份绑定。通过标准 `tools/list` 发现当前可用工具。字典选项按 `dictionary.options.read` 及来源权限核对，通知收件范围限本人。MCP 不继承临时授权。验证失效时检查 Token、账号和绑定的实际状态，网页退出与显式撤销分开处理。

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
