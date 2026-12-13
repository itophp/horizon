---
name: baseline-ui-design
description: "设计或评审业务页面、布局、工具栏、间距与响应式表现。新建或重构页面按完整标准，局部视觉修复聚焦受影响区域。纯翻译、授权或后端变更无需整页评审。"
---

# 业务页面设计

先看目标路由、同类页面与[设计系统](../../../docs/design-system.md)，区分现有页面、已发布版本和待验证候选。

- **局部修复**。确认具体问题及受影响容器。按[间距规则](../../../docs/runtime-ui-generation.md#容器间距)核对父容器 gap、边界 padding、控件对齐和换行。检查相关断点、状态和复用方，保留原任务、字段、布局结构和 AI 数据流。
- **新建或重构**。按[生成标准](../../../docs/runtime-ui-generation.md)写六项设计说明，从用户任务排列字段。选[页面模板](../../../docs/page-templates.md)和[组件](../../../docs/ui-component-guidelines.md)，核实注册能力与固定引用。按八项规范实现，不为视觉填充添加业务动作、统计或权限。项目 tokens 优先。
- **按钮和交互**。每个按钮配语义匹配的图标。文字按钮保留动作文字，纯图标按钮提供可访问名称，加载时可换加载图标。核对焦点、键盘、长文案、表单错误和浅暗主题。
- **实景证据**。按[浏览器执行范围](../../../docs/testing.md#浏览器执行范围)和[评审标准](../../../docs/runtime-ui-generation.md#生成后评审与修正)核对目标路由及组件边界。已有页面尽量保留同视口前后证据。结构检查、组件测试和页面实景分开报告，未验证的状态明示。不得自行发布或把隔离预览当成线上验收。

路径和版本由 [Runtime 专项](../baseline-application-runtime/SKILL.md)处理，React 与 SDK 查 [Web 专项](../baseline-web-development/SKILL.md)。工程 Skill 不代表在线设计 Agent 已加载本规则。
