---
name: baseline-internationalization
description: "新增或修改用户可见文案、辅助名称、校验和错误消息、语言偏好与本地化格式。适用于核心资源和插件自有翻译。内部标识符或不显示的字段无需新增文案。"
---

# 国际化变更

先读 [国际化规则](../../../apps/web/src/i18n/AGENTS.md) 和 [国际化约定](../../../docs/internationalization.md)。

先从实际页面和翻译键追到 [i18n 注册](../../../apps/web/src/i18n/config.ts)。若来自插件，直接改插件双语资源。例如项目文案在 [projects/translations.ts](../../../apps/web/src/features/projects/translations.ts)，勿复制一套到核心 locale。只修译文时保留原业务、模型输入和提交路径。

先搜索已有 key；按命名空间增补语义 key，同步 en / zh-CN 的叶子 key 集。公共文案用 common、导航用 navigation、校验/稳定错误码用 validation；功能规模需要时新建独立命名空间并同步加载配置，不把所有业务翻译塞入 common。

文本节点、placeholder、title、alt、aria-label、空状态、错误、通知、表格标题都要本地化。用插值和复数，不拼接句子，不动态拼未注册 key，不直接渲染翻译 HTML。开发 missing key 诊断不可关闭。

使用项目 changeLanguage 保持偏好、document.lang 和标题同步；不得直接调用 i18n.changeLanguage 绕过持久化入口。默认/fallback 为 en，浏览器语言不得覆盖用户设置。

时间点/业务日期/时区分开建模；Intl locale 不改变时间点，货币单位不由 locale 猜测。使用 lib/format，金额精确计算不靠格式化字符串。

按影响运行 `pnpm i18n:check`、lint 和相关 Vitest。检查插件资源时另验实际注册与两种语言，不能只看 JSON 键集合。新增语言覆盖 fallback、插值/复数与格式化。改变切换或存储时补刷新保持场景，执行按[浏览器范围](../../../docs/testing.md#浏览器执行范围)。仅改文案无需数据库验收。

## 系统治理能力

治理 UI 使用 governance 命名空间双语资源；配置默认语言/主题与本人偏好走统一入口，服务端值优先，避免初始化/同步造成写回循环。字典标签按当前语言解析、停用历史仍可显示，邮件双语模板只用受控纯文本占位符。时间/数字设置须接入 Intl 消费者，不提供无效开关。
