# 前端规则

继承[根规则](../../AGENTS.md)。改业务页面先沿[路由](src/app/router/router.tsx)、前端插件和发布快照定位实际入口。新增页面或改变 Runtime 组合用 [baseline-application-runtime](../../.agents/skills/baseline-application-runtime/SKILL.md)，布局设计用 [baseline-ui-design](../../.agents/skills/baseline-ui-design/SKILL.md)，React 和请求接入用 [baseline-web-development](../../.agents/skills/baseline-web-development/SKILL.md)。局部文案或间距只检查受影响部分。

## 代码和数据

- `src/app` 管路由、Provider 和布局，`features/<feature>` 管功能。真实跨功能复用才进 `components/shared`，原语遵守 [UI 规则](src/components/ui/AGENTS.md)。禁止显式 TypeScript `any`。
- React Router 管可分享的 URL 状态。TanStack Query 管远程数据、取消与缓存，临时交互留在组件，避免把接口结果再存 Zustand。调用现有生成 SDK 或[能力适配](src/lib/capabilities.ts)，不裸写 fetch、复制 DTO 或手改生成物。按接口契约使用幂等键，mutation 不默认重试，写后失效相关查询。
- 表单用 React Hook Form + Zod，以稳定翻译键保存错误，服务端仍校验和授权。Base UI 提交按钮明确 `type="submit"`，取消、预校验等用 `type="button"`。新建业务表单及 AI 变更按[表单规范](../../docs/application-feature-standards.md)核对投影、回填和手工提交。纯文案和布局改动保持原数据流。
- 常规表格用 TanStack Table 9 features API，保持 data 和 columns 引用稳定。Runtime 管理列默认个人范围，全局编辑入口取服务端投影。公式只读已授权数据，AI 结果按记录、列修订和身份隔离。
- [国际化规则](src/i18n/AGENTS.md)覆盖正文、辅助名称、占位、表头、提示、通知及加载、空、错误状态。格式化用项目 Intl 工具。错误保留[可公开原因](../../docs/development-rules.md#错误契约与验收)。

## 关联对象

- 账号、部门、组织、项目等可独立管理的对象在表单、筛选、批量及弹窗中一律用[远程搜索选择器](../../docs/ui-component-guidelines.md#关联对象选择强制规则)。候选少也由服务端按授权搜索，显示可区分的名称，提交稳定 ID。禁止手填 ID 或静态复制候选。固定枚举、布尔及纯静态选项除外。
- 编辑时按授权回显历史选项。区分无结果、加载、错误、失效和无权限。上游条件改变取消旧请求，清除或重新验证下游值。查询和提交都要检查租户、范围及关联关系。
- 列表、详情、审批等所有位置按[展示规则](../../docs/ui-component-guidelines.md#关联数据展示规则)显示授权名称和必要辅助信息。人物用头像与名称等组合。多值逐项显示，数量大时提供可访问的完整列表。读取失败、已删除或停用时给出安全的本地化状态，禁止以原始 ID 或未授权名称回退。

## 页面结构与交互密度

默认使用 ApplicationRuntime 和已有组件组合页面。若需局部自定义（混合页面）或完全自定义页面，先说明已有组件无法满足的需求和拟自定义的范围，获得用户明确授权后才能实施。仅复用现有注册组件或插槽无需另行授权。

新页面和更改空间布局的页面使用[容器布局 1.1](../../docs/application-runtime-development.md#容器布局-11)。先从 CLI 或设计器查对应版本的布局契约，再决定横向或纵向 Stack、网格和断点。
新建或重构页面按[页面模板](../../docs/page-templates.md)、[组件指南](../../docs/ui-component-guidelines.md)及[交互模式](../../docs/ui-interaction-patterns.md)确定任务、主操作、密度、URL 状态与复用清单。页面级组合用 [Runtime](../../docs/application-feature-standards.md#页面布局与组件)，画布、对话等专有交互用注册组件。登录沿用认证入口。已有手写路由先查消费者，局部修复不附带整页迁移。

新页面和更改空间布局的页面使用[容器布局 1.1](../../docs/application-runtime-development.md#容器布局-11)。先从 CLI 或设计器查对应版本的布局契约，再决定横向或纵向 Stack、网格和断点。 [区块间距](../../docs/runtime-ui-generation.md#容器间距)由排列它们的父容器设置 gap，边界容器设置 padding，复用组件只管内部布局。

- 一个页面聚焦一个对象的一个视图。普通列表用 `PageHeading`、工具栏和 `DataTable`，行命令放 `RowActions`，筛选搜索和分页接 URL 与 Query。卡片视图沿用 `role-card` 和相同命令。
- 详情独立路由，用面包屑、主操作、概览 Card 与子对象 Tabs。简单查看、增改复用 `EditorDialog`，复杂编辑用独立页或向导，连续处理可用列表预览。仅表单本身是主体时常驻，如设置、发送通知或登录。不得把列表、详情、常驻表单及多个对象面板纵向堆叠。
- 表单拆到 `forms.tsx`，列表与面板分文件。单组件文件接近 300 行或同时处理两个以上业务对象时拆分。[模板代码](../../docs/code-reference/README.md)不注册为演示菜单。

## 界面风格一致性

- 先对照已确认的同类页面与[设计系统](../../docs/design-system.md)。后台参考 `features/identity`，登录参考现有登录页，AI 查[交互样例](../../docs/ui-ai-patterns.md)。复用项目 shadcn 源码、语义 tokens 和图标。已有控件禁止换成仅仿外观的原生控件或 div 点击区，保留必要语义 HTML、Link 和底层文件输入。
- 后台保留侧栏底色包裹独立内容面板，面板持有边框和圆角，正文内部滚动，顶栏、页脚与圆角固定。不恢复外围留白、侧栏分隔边框或整页滚动。
- 保持浅暗主题、密度、排版、间距和状态一致。按钮有语义图标，纯图标按钮提供可访问名称。核对键盘、焦点、关闭策略、长文案和滚动。公共样式检查各调用方。用户明确改变视觉方向时同步受影响的设计规范和页面。

## 信息架构与菜单

- 顶栏「全部菜单」、搜索、面包屑、主页快捷入口及当前业务域侧栏共用[授权目录](../../foundation/system/navigation/directory.go)。业务页保留侧栏，按业务域、分组和菜单展示，跨应用归类不改变目标权限或 URL。保留[平台菜单](../../foundation/system/navigation/platform_menus.go)和应用的双语标签、图标和授权徽标。偏好与通知从顶栏进入，附件管理保留路由。临时访问入口用图标及 aria-label/title，不加装饰性标题。
- `/` 和 `/analytics` 优先使用会话应用入口，否则进入仅需登录的整宽主页 `/home`。保留登录时有效的站内回跳。组织与部门、权限与角色、设置与字典分别在相应页面分标签。账号角色绑定归账号管理。标签按正式读取权限和授权快照选择，保留其他 URL 参数。
- `/departments`、`/roles`、`/dictionaries`、`/webmcp`、`/mcp-settings` 沿用路由重定向。`/mcp` 承载协作工具，出站连接转到 AI 设置。`/applications` 仅管理业务应用，基本应用由平台托管，不提供租户生命周期和设计操作。
- `/notifications`、`/notifications/compose` 和 `/notifications/:id` 有显式路由。复用 NotificationComposer、NotificationMarkdown 和现有 MDXEditor 封装，禁止原始 HTML/MDX、任意文件 URL 及额外的上传、源码或差异工具栏。附件按消息绑定下载，预览后发送仍由后端重查受众。设置、字典与排期见[共享能力](../../docs/shared-capabilities.md)。

## 身份、审批和工具

- 合并页面用页内标签承载各自职责：组织管理 = 组织资料 / 部门，权限管理 = 角色授权 / 角色管理，系统设置 = 系统配置 / 字段管理，Agent 协作 = MCP Server / WebMCP / WebSkills 三个标签。账号角色绑定归账号管理。新增能力按归属追加标签，不要再起平行菜单项。
- 标签可见性与默认标签由正式读取权限决定（organizations:read 或 departments:read、access:manage 或 roles:read、settings:read 或 dictionaries:read），前端隐藏只是体验，服务端授权不变。搜索等页内状态更新保留 URL 其他参数，避免切换标签丢失。
- 旧路由 `/departments`、`/roles`、`/dictionaries`、`/webmcp`、`/mcp-settings` 只做重定向，不恢复页面组件；新增或调整入口时同步 WebMCP 路由清单与对应 E2E spec（只在授权范围内执行）。
- 应用管理页 `/applications` 展示当前租户的全部应用，含平台基本应用、托管应用及无配置项的应用。按应用展示，包级操作注明影响范围。依据服务端的 `base`、安装状态、版本与授权展示卸载能力和升级方式。基本应用始终启用、随部署升级，不提供手动生命周期或定义修改操作。服务端继续逐项鉴权。
- 应用专属设置只在「应用管理 → 对应应用 → 配置」维护，按服务端授权投影的插件声明渲染，不在前端按应用名或分组硬编码字段。系统设置只保留平台公共项。区分无配置项、无权访问与加载失败。详见[应用配置要求](../../docs/application-settings.md)。
- 配置与应用设计分开。设计入口只出现在可设计的业务应用行内，按 `/applications/design/:applicationId` 打开单应用设计页，设计页用「设计需求 + 候选与发布 + 版本历史/部署基线/组件契约」结构，不提供全局应用下拉或顶部独立设计入口。

## 验证

交互用 RTL + user-event，定向运行 `pnpm --filter @baseline/web exec vitest run <路径>`。按[测试矩阵](../../docs/testing.md)补类型、lint、i18n、构建和相关后端检查。实景验证遵守[浏览器执行范围](../../docs/testing.md#浏览器执行范围)，注明未覆盖的页面或状态。
