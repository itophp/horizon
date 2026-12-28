# 国际化规范

项目使用 i18next 与 react-i18next，支持 `en` 和 `zh-CN`。按[前端规则](../apps/web/src/i18n/AGENTS.md)维护所有可见文案、表单反馈和辅助名称。

## 先找到资源所有者

[资源注册](../apps/web/src/i18n/config.ts)合并核心命名空间和前端插件翻译。先按路由与实际翻译键定位来源。

- 核心资源在 `apps/web/src/i18n/locales/{language}/{namespace}.json`。通用 UI 用 `common`，导航用 `navigation`，校验及稳定错误用 `validation`，实体名和状态用 `entity`。新增命名空间要同步注册。
- 插件资源由所属应用贡献。例如项目页的 [plugin.tsx](../apps/web/src/features/projects/plugin.tsx) 注册 [translations.ts](../apps/web/src/features/projects/translations.ts)。复用现有键，修改所属资源，避免在核心目录重复声明。仅改译文无需调整表单数据流或调用模型。
- 采用语义层级和 camelCase。所有语言保持键集合、插值变量和复数形式一致。句子使用插值与复数规则，禁止拼接句子、直接渲染翻译 HTML 或关闭开发期缺键诊断。

## 切换、格式化与错误

- [初始化](../apps/web/src/i18n/index.ts)默认和回退语言均为 `en`，优先保留显式选择，不依赖浏览器语言覆盖。用户切换使用项目 `changeLanguage`，同步文档语言、`baseline.language` 与偏好事件。[配置消费者](../apps/web/src/features/governance/runtime.tsx)应用服务端偏好时避免循环写回。检查标题和当前错误提示随语言变化。
- 日期、数值和货币用 `lib/format.ts` 及 Intl。区分时间点、时区和业务日期，货币单位独立于 locale，格式化字符串不参与精确计算。
- Zod 错误使用稳定资源键。按[错误契约](development-rules.md#错误契约与验收)保留可公开的字段路径、条件和原因，兼顾 HTTP 失败与成功信封内的业务失败。不得展示原始内部异常或把不同原因压成通用错误。

## 验证

`pnpm i18n:check` 通过[校验脚本](../scripts/check-i18n.mjs)对比核心 JSON 命名空间和叶子键。插件资源另测实际注册与两种语言的解析，例如[项目插件测试](../apps/web/src/features/projects/plugin.test.ts)。按影响检查 ESLint、插值、复数、格式化、切换与偏好保持。涉及刷新保持时补真实 API 场景，执行遵守[浏览器范围](testing.md#浏览器执行范围)。
