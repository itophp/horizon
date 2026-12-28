# 浏览器验收规则

继承根和 Web 规则。按 [baseline-quality-gates](../../../.agents/skills/baseline-quality-gates/SKILL.md) 和[浏览器执行范围](../../../docs/testing.md#浏览器执行范围)选用例。E2E 默认暂停，映射只用 `./horizon-cli test-e2e-changed --dry-run`，核对本次任务实际命中的文件。

- 使用可提交的 Playwright 测试、真实 Go 服务与生产构建 preview。MCP 点击或截图只作旁证。生成检查与浏览器串行。默认端口 5179/8099，新增 spec 先核对 Origin、分组和隔离端口，禁止为测试停止用户已有服务。
- 优先按 role、label、name 定位。仅缺少稳定可访问定位时用 test ID。数据、上下文、语言和时区独立，等待明确的 UI 或请求状态，避免固定 sleep 和跨用例前置状态。
- 保留断言、console/page/network 诊断及失败 screenshot/trace。刷新和路由取消的请求按预期行为逐项核实，禁止统一屏蔽 ERR_ABORTED。预算不足需有证据和有界等待。服务或浏览器缺失报告失败，不能靠重试或弱化断言过关。
