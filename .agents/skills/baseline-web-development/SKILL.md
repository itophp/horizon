---
name: baseline-web-development
description: "在 apps/web 实现或排查 React 路由、Runtime 渲染器、可信组件、表单、表格、请求和缓存。只调整已有翻译用国际化专项，只改在线页面声明用 Runtime 专项。"
---

# 前端功能开发

成员固有功能按服务端 [Runtime 访问方式](../../../docs/decisions/019-capability-permissions.md) 渲染。会话权限列表为空的有效成员仍可进入工作区，不在客户端构造角色或补发权限。

先读 [前端规则](../../../apps/web/AGENTS.md)，公共 UI 变更再读 [组件规则](../../../apps/web/src/components/ui/AGENTS.md)。

- 涉及业务界面先按 [baseline-application-runtime](../baseline-application-runtime/SKILL.md) 核对目标路由和页面 Schema；列表、详情、表单和统计页由声明组合，专用交互复用已注册的局部组件或插槽。实施混合页面或完全自定义页面前，须按[页面组合规则](../../../docs/application-feature-standards.md#页面布局与组件)获得用户明确授权。在线配置按精确候选校验/预览/人工发布，不复制通用页面或手改生成定义。
先读[前端规则](../../../apps/web/AGENTS.md)，改基础控件再读[组件规则](../../../apps/web/src/components/ui/AGENTS.md)。

## 先找真实入口

1. 从 URL、[路由](../../../apps/web/src/app/router/router.tsx)、插件与当前发布定义定位渲染者。项目 Web 插件贡献翻译和权限标签，项目页由 Go 提供。通知中心有显式路由。核对版本后再决定改声明、共享组件还是原生路由。
2. 新增或改造业务页面按 [Runtime](../baseline-application-runtime/SKILL.md) 选布局、Provider、Action 和注册组件。复杂局部交互留在组件。只改某应用时，先检查是否能在应用贡献内完成，避免影响其他页面。
3. 涉及[页面与交互](../../../apps/web/AGENTS.md#页面结构与交互密度)时，按[设计专项](../baseline-ui-design/SKILL.md)复用同类模板、shadcn 原语和 tokens，先核对本地库存与锁定版本。新增可见文案和辅助名称按[国际化专项](../baseline-internationalization/SKILL.md)处理。

## 核对数据流

- 看真实导入和生成器输入。传输优先用 Orval SDK，业务动作复用现有能力客户端和 `src/lib/capabilities.ts`。Memory 有专用生成类型。不得裸写 fetch、复制 DTO 或手改生成物。
- Router 管 URL，Query 管服务端状态与请求取消，组件管交互。按租户、账号、可信上下文、授权版本及影响结果的参数隔离缓存。写操作区分等待、审批、终态，保留幂等和可公开错误。Runtime 自有流程检查 [waitForRuntimeResult](../../../apps/web/src/lib/runtime-result.ts)。
- 表单使用 React Hook Form、Zod 和有明确 type 的按钮，表格沿用 TanStack Table 9 的 features。关联对象远程搜索并提交稳定 ID，授权回显名称。新建业务表单或 AI 字段变更核对[模型输入和回填](../../../docs/application-runtime-development.md#内嵌-ai-组件)，局部样式修复不改变传输。
- 涉及业务动作或工具入口时，按[人与 AI 同权](../../../docs/development-rules.md#人与-ai-同权验收)对照人工请求与 AI 实际调用的能力、参数、字段和审批。页面导航、草稿回填、工具可见均不能证明已执行。排查按钮、权限判断和工具过滤造成的额外限制，逐项说明理由和影响并取得用户确认。
- 需要治理服务时用[共享能力](../baseline-shared-capabilities/SKILL.md)。身份、授权、MCP 或敏感数据查[安全专项](../baseline-security/SKILL.md)。涉及 Memory 采集时只发送允许的页面与动作，排除 URL 参数、表单和正文，身份变化停止采集并清空旧队列。

## 验证

用 RTL 和 user-event 覆盖实际操作、权限投影、加载、空、错误与成功，表单验证真实点击和请求。核对键盘、焦点、翻译及身份变化后的缓存失效。按[测试矩阵](../../../docs/testing.md)选择 Vitest、lint、类型、i18n、构建和浏览器证据，页面显示不能证明服务端授权。
