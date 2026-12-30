# 移动端开发规则

适用于 `apps/mobile/`，继承[根规则](../../AGENTS.md)。改界面先读同目录的 `UI.md`，按[任务矩阵](../../docs/agent-tooling.md)选择专项。下文文件路径相对本目录，命令从仓库根目录执行。

**移动端只对齐 PC 端的业务逻辑，界面按移动场景独立设计。** 业务页面默认由 ApplicationRuntime 编排。无需复用、改造或逐一适配 Web 页面组件。

- **逻辑对齐**。对移动端已开放的功能，沿用 PC 端的登录与会话、授权范围、字段语义、校验规则、数据来源、动作参数和状态流转。优先复用与界面无关的逻辑和服务端契约，避免在移动端另写一套业务规则。
- **界面独立**。按手机上的操作顺序选择布局、导航、控件和反馈方式。例如，PC 端在表格中选择人员，移动端可以用可搜索的底部面板，双方沿用相同的授权查询、选择约束和提交 ID。
- **改动范围**。移动端界面改动留在本目录，保留 PC 行为。需要修改 `apps/web` 时，按 [Web 规则](../web/AGENTS.md)确认已获明确授权。

## 先定位入口，再选改动位置

1. 从菜单或深链接找到实际路径。按 [baseline-application-runtime](../../.agents/skills/baseline-application-runtime/SKILL.md) 用 `./horizon-cli page --search <关键词> --fields route,title --jsonl` 找候选，已知标识用 `--id <app/page>` 列版本。用 `page get <app/page@版本>` 读完整页面树、Provider 和事件，按需用 `page schema <app/page@版本>`、`capability get <名称@版本>` 核对类型和绑定。区分编译候选、租户安装与发布版本、开发进程摘要和当前用户可见范围。
2. 沿 `src/main.tsx`、`src/router.tsx`、`src/platform.tsx` 核对移动入口。登录与联合认证保留会话检查和原回调。`/home`、`/me` 是移动外壳入口。排查现有 `/approval/*` 时沿 `ApprovalLayout` 和 `DynamicApplicationRoute` 查实际绑定。
3. 核对 `useRuntimeNavigation` 返回的菜单与路由、`src/destinations.ts` 支持的页面及 `src/layout.tsx` 的 `useVerifiedRuntimeTarget`。首页、搜索、快捷入口和底栏只展示当前可用目标。深链接也要验证，撤权或切换身份后不得靠旧缓存挂载页面。审批通配路由不代表开放模板设计和管理入口。

## ApplicationRuntime 组合与授权

- 按[页面组合规则](../../docs/application-feature-standards.md#页面布局与组件)优先使用适合移动端的已注册组件和插槽，已有组合无需另行申请自定义授权。需要新写专有交互、局部自定义或脱离 Runtime 实现整页时，先说明现有缺口、拟用方式、涉及区域及对两端的影响，取得用户明确授权后再实施。禁止用 `Custom-view` 或整页 React 封装绕过组合。
- 遵守 [Schema Protocol v3](../../docs/application-runtime-development.md#schema-protocol-v3)。Layout 排列区域，Data 引用只读 Provider，Component 绑定注册的 `kind@version`。新建页面或调整空间布局时，保留 `schemaVersion: "3.0"`，按[容器布局 1.1](../../docs/application-runtime-development.md#容器布局-11)在 PageV3 顶层声明 `layoutVersion: "1.1"`。根 Grid 用 12 或 24 列，子区域声明 `columnSpan` 和断点，窄屏优先单列。父容器设置 `gap`，Stack 控制方向和换行，边界容器设置 `padding`。局部文案修正保留原布局与数据流。
- 修改部署基线时，编辑[所属应用](../../applications/AGENTS.md)的页面声明并核对 PC 端影响。租户定制按[配置发布流程](../../docs/application-runtime-development.md#配置版本和发布)绑定父版本和修订，校验候选、展示差异并做只读预览，交由人工发布。禁止直接写版本表、手改生成物或自行发布。
- 移动控件优先从 `src/ui/` 相对导入。`@/` 指向 `../web/src`，引用共享逻辑时核对依赖，避免连带引入 Web 业务页面。`vite.config.ts` 中的 `mobileControls` 用于排查已有接入，新页面无需沿用导入替换机制。

## 数据与表单

- Provider 和 Action 绑定固定能力版本，创建与编辑独立绑定。按服务端投影分别核对列表、详情、关联选项、附件和写操作。Runtime 组件只触发已投影的事件，其他入口复用生成 SDK 或既有能力适配，业务动作经 Gateway 鉴权。禁止裸写 `fetch`、复制 DTO 或从菜单可见性推导操作权限。
- React Router 保留可分享的查询状态和返回路径。TanStack Query 按身份、授权上下文和查询参数隔离数据。切换上下文取消旧请求，写入成功刷新相关 Provider。区分加载、刷新、空列表、无匹配、无权限和失败，展示可公开的具体原因。
- 表单沿用 React Hook Form 和 Zod。关联对象用授权远程搜索，显示可区分的名称，提交稳定 ID。上游条件变化时取消旧查询并复核已选项。新业务表单按[内嵌 AI 规范](../../docs/application-runtime-development.md#内嵌-ai-组件)默认支持 AI，限定输入与回填字段，排除凭证等敏感数据，保留手工填写和用户确认提交。
- 以[审批申请](../../applications/approval/AGENTS.md)为例，编辑与选择只触发所需评估，允许保存未填完的草稿。用户点提交后等待最新评估，按需保存，按草稿修订预览再提交。处理中防重复点击，失败保留非敏感输入并定位错误。同一请求手动重试复用幂等键，输入变化后重新校验。受理、同步和审批结果分别展示，结果不明时禁止自动重发。

## 触控、布局与文案

- 新建或重构页面按 [baseline-ui-design](../../.agents/skills/baseline-ui-design/SKILL.md) 从用户任务确定主操作和信息顺序。沿用 `src/styles/` 下 `mobile-ui.css` 和 `mobile-navigation.css` 的尺寸和语义色。触控区至少 44 px，列表行用最小高度，长文本可换行撑高。固定导航和操作区预留安全区，软键盘弹出后仍能看到当前输入框、滚到末项并提交。透明效果集中在导航与悬浮操作区。
- 按 `UI.md` 选用 `MobileList`、`MobileCell`、`ChoiceSelect`、`MobileDatePicker` 等。选择面板复用 `MobilePanel` 和 Sheet，一次打开一层，正文独立滚动。单选按约定即时回填，需确认的选择保留临时值，取消时丢弃并恢复焦点。日期按工作区时区处理，保留字段约定的日期或本地时间格式。
- 手势保留可点击入口，避开输入控件、滚动和系统返回手势。保留键盘操作、可见焦点、按压与禁用反馈，尊重减少动态效果偏好。按钮配语义图标，纯图标按钮提供本地化名称。共享文案沿用原命名空间，移动专属文案和无障碍名称在 `src/locales/zh-CN.json`、`src/locales/en.json` 同步维护，使用 `mobile` 命名空间。

## 验证

- 用相同身份、权限和业务输入核对两端的可执行动作、请求参数、校验结果和最终业务状态。移动界面按 `UI.md` 验收，无需与 Web 组件树或布局一致。
- 按影响使用 `pnpm --filter @baseline/mobile exec vitest run <测试文件>`。导航、深链接、撤权和双语查 `src/layout.test.tsx`，登录查 `src/login.test.tsx`，控件查 `src/ui/`，审批挂载、动作参数、防重和失败恢复查 `src/approval-runtime.test.tsx`。
- 移动包可分别执行 `pnpm --filter @baseline/mobile test`、`typecheck`、`lint`、`build`、`format:check`，每项均保留包过滤器。根目录的 Web 检查不能证明移动包已通过。纯规则变更执行 `./horizon-cli check-rules` 和[场景复核](../../docs/testing.md#规则场景复核)，交付前执行 `./horizon-cli check-change-scope`。
- 界面验收关注 320 px、390 px、横屏短高度、软键盘、长名称、中英文和浅暗主题，检查横向溢出、末项可达及焦点恢复。**E2E 默认暂停**，遵守[浏览器执行范围](../../docs/testing.md#浏览器执行范围)。分别说明组件测试、实景检查、租户生效及未覆盖项。
