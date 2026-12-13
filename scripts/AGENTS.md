# 工程脚本与门禁

继承根规则；修改门禁使用 baseline-quality-gates。

脚本默认从自身位置解析仓库根，不依赖用户终端 cwd。成功/失败用正确退出码，保留子进程退出码和可读诊断；禁止吞异常、静默跳过工具/数据库/浏览器缺失。

规则清单在 docs/agent-policy.json；新增/移动 Skill、子目录规则或检查命令时同步清单和任务矩阵。check-rules 验证结构、元数据与本地链接，不能声称它证明自然语言合规或业务安全。

`check-agent-rules.mjs` 委托 `check-rule-inventory` 单独核对清单，实现与回归位于 `internal/agentrules`。规则清单从 Git 工作树发现，Markdown 和 Skill YAML 分别使用已有解析器。临时约束是否适合长期规则由审查判断。

`check-change-scope` 按 Git 范围检查 `foundation/` 改动，由调用者按实际交付范围运行；`--allow-foundation` 仅用于所选范围已有用户明确授权的情况。脚本保持只读，规则检查套件在临时 Git 仓库验证允许与拒绝路径。详见 [开发与验收规则](../docs/development-rules.md#执行检查)。

生成只写约定目录；源 DSL/SQL 不被生成脚本覆盖。生成一致性检查与 E2E 串行。安全检查不能用容易绕过的 grep 扫描冒充完整安全审计；优先复用真实静态规则和负向行为测试。

新/改脚本先运行自身及有意义的失败路径；不要添加只比对说明文字的测试。脚本/Skill 的语义仍需按具体开发任务审核。

WebMCP 本机服务与安装器按 [ADR 009](../docs/decisions/009-webmcp.md) 运行：默认 18793 loopback，配对密钥只在受限文件与 Authorization，Host/Origin 精确校验。setup 仅 allowlist 客户端与有效已连页面，不能接收任意命令/路径。全局配置只在显式安装时备份并合并；坏配置拒绝覆盖，失败正确报告，不能将部分写入宣称安装成功。新传输/安装入口须补真实成功和拒绝测试。

账号远程 MCP 的身份、发现与撤权按[动态能力目录](../docs/security.md#远程-mcp-动态能力目录现行)和 [ADR 011](../docs/decisions/011-remote-mcp.md)核对。安装、真实连接、协议调用及撤销拒绝分别留证。修改浏览器映射时补充多命中、未映射和无关文件用例，遵守[浏览器执行范围](../docs/testing.md#浏览器执行范围)。
