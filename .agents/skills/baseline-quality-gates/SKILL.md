---
name: baseline-quality-gates
description: "选择并执行 Horizon 规则、生成、Web、Go、数据库、安全和浏览器检查，诊断失败或核对交付证据。依据任务范围和执行时机选检查，验证请求本身不授权发布、全量 E2E 或外部写操作。"
---

# 测试与交付门禁

先按[测试执行节奏](../../../docs/testing.md#测试执行节奏)判断是普通开发、故障复现、高风险改动还是批次验收。核对任务开始与当前的 Git 差异，记录实际受验输入，复用未受影响的可靠结果。

## 选最小有效证据

- 纯文档和规则跑 `./horizon-cli check-rules` 并做[场景复核](../../../docs/testing.md#规则场景复核)。项目 Skill 用可用的 `quick_validate.py` 另做作者校验，仓库 CI 不依赖个人全局工具。
- Web 选相关 Vitest、RTL + user-event、类型和翻译键。Go 选受影响包和 httptest。SQL、事务和迁移使用隔离 PostgreSQL，安全边界覆盖允许、拒绝、范围外 ID、跨租户、撤权和脱敏。`test-security` 已含 `test-integration`。
- 契约源改动按[生成与写入范围](../../../docs/development-rules.md#执行检查)核对生成器和消费者。`check-generated` 与 `ci-fast` 会写文件。纯在线配置按 [Runtime 验收](../../../docs/application-runtime-development.md#验证与交付)记录精确候选、差异、预览、授权发布和实际生效，不能凭离线目录推断。
- **E2E 默认暂停**。按[浏览器执行范围](../../../docs/testing.md#浏览器执行范围)以 `./horizon-cli test-e2e-changed --dry-run` 核对候选与任务差集。生成和浏览器串行。缺少环境时报告缺口。
- 定向调试优先用已暴露、可用且授权的真实入口。通过 MCP 写入须有相应授权、隔离测试数据并遵守 Gateway、审批和幂等约束。未接通时用隔离测试覆盖能验证的部分，单列未验证渠道。

## 跨层行为

能力、入口和授权变化按[人与 AI 同权验收](../../../docs/development-rules.md#人与-ai-同权验收)补自动化对照。用 `go test ./deployment -run '^TestAIAccess' -count=1` 核对部署目录，再按[测试矩阵](../../../docs/testing.md)用隔离 PostgreSQL 跑相关 `TestAIAccess` 集成用例。核对同一身份的实际发现、调用、资源和字段范围、原有业务审批，并验证无权及撤权后旧工具调用失败。不要为通过检查把新增差异写入历史预期。

按[工作流验收](../../../docs/agent-workflow.md#交付前需要证明的行为)跟踪真实入口、能力版本、执行方案和终态。绑定切换验证旧修订拒绝、在途调用版本固定与回滚。对等待和恢复重建引擎，验证同一运行、重复决定和撤权。事件按写入、发布、认领、去重与消费结果分层取证。

涉及 AI 时区分用桩验证分支、实际 Eino 引擎配可控模型、真实模型与外部客户端。核对结构化结果、失败及不确定分支、工具权限、检查点与输出脱敏。Memory 另查[来源与生命周期](../../../docs/memory-center-development.md#验证与交付)。

## 失败与交付

保留退出码、断言、日志和脱敏后的诊断。先复现最小失败集，修源或夹具，再跑受影响集合。禁止弱化断言、关闭检查、固定 sleep 和无限重试。同一根因三轮未解时报告证据与选项。用 `./horizon-cli check-change-scope` 核对交付范围，按[交付记录](../../../docs/development-rules.md#agent-交付记录)区分本地与远程、通过、失败、跳过和未覆盖。
