# Application Runtime 开发规范

## 职责与触发场景

Application Runtime 负责应用、导航、页面、布局、表单、表格、Provider、Action 和可信组件的声明、解释及生命周期。定位业务页面、改变声明或配置生命周期时用 baseline-application-runtime。已有翻译资源的局部修正按实际入口检查。

代码契约、可信组件、业务能力和部署基线由 Git 管理；租户当前菜单、页面和交互以数据库已发布不可变应用版本为准。Runtime 不接管业务数据规则、IAM 或 Gateway，也不根据实体表声明自动生成 SQL。

先查[部署装配](builtin-plugins.md)与[路由](../apps/web/src/app/router/router.tsx)。从 [CLI 目录](local-development.md#查询开发契约)按 application、page 和 capability 列候选，以 `get` 核实固定版本，必要时用 `schema` 查类型。项目页由插件贡献，通知等入口仍有显式路由，登录沿用认证流程。核对租户安装、发布指针、当前权限及入口投影，不能从编译候选推定生效。

## 先选配置、代码或混合路径

先按[页面实现授权规则](application-feature-standards.md#页面布局与组件)核对 ApplicationRuntime 和已有组件能否满足需求。采用混合页面或完全自定义页面必须事先获得用户明确授权。代码开发路径本身不授予页面自定义权限。

| 路径 | 选择条件 | 交付内容 |
|---|---|---|
| 配置开发 | 已有 Entity、Capability、Provider 和可信组件足以表达需求 | 配置候选、校验/差异/预览证据、精确版本及发布状态 |
| 代码开发 | 缺少业务语义、表结构、能力或可信组件实现 | 原模块源代码、生成产物、部署基线及行为测试 |
| 配置与组件代码 | 页面需要现有组件尚未支持的专有交互 | Runtime 定义装配已注册的可信组件，组件处理其局部交互 |

应用页面通过 Runtime 组合声明实现，登录页沿用认证入口。流程画布、对话工作区和专用编辑器按注册组件接入，由组件维护局部交互及自身样式。页面的布局、数据和业务动作继续由 Runtime 声明，禁止用 `Custom-view` 或整页封装绕过组合。缺少业务能力时回到所属模块开发。[应用标准功能](application-feature-standards.md#页面布局与组件)

## 定义与绑定

开发前核对实际能力目录、实体、当前贡献和已有组件。Provider、创建/编辑命令及 Action 分别绑定固定能力版本；保留真实输入类型，检查派生字段、引用 Provider、输入映射、字段投影及预算。展示条件不替代服务端授权，所有业务调用继续经 Gateway。

### Schema Protocol v3

V3 应用以 `ApplicationV2.protocol: ApplicationV3` 随部署定义发布，外层元数据必须与内层 `ApplicationV3` 一致，`schemaVersion` / `runtimeCompatibility` 均为 `3.0`。页面由 Layout、Data、Component 三类声明组成：Layout 可嵌套并映射 CSS Grid；Data 绑定只读 Provider 并以 `$id` 供后代引用；Component 只能引用 `kind@version` 注册组件。一个 Layout 下最多一个 Component，或任意多个子 Layout。

装配时 V3 Provider 使用同一能力目录绑定权限、输入/输出 Schema 和版本；事件里的 Capability 调用同样必须是已注册版本。目录投影按应用、页面、Provider 和事件权限移除不可见声明，前端只做展示控制，实际读写仍由 Gateway 授权。`schemaVersion` / `runtimeCompatibility` 不是 `3.0` 或缺少 `protocol` 的页面定义会被装配与前端校验拒绝，不再提供 V2 页面兼容路径。当前内置 `/runtime-protocol` 是使用真实 `identity.accounts.admin.read` 的 V3 冒烟页，用于验证目录、路由、Schema 渲染与授权数据链路。

应用候选校验与页面引用查询共用[能力引用解析](../foundation/kernel/applicationruntime/protocol.go)。除 Provider、表单和事件目标外，还需核对表格的 `detailCapability` 与 `detailVersion`、删除配置的 `capability` 与 `version`。重新认证证明由使用它的动作校验，页面调用保留证明的固定引用。[用户投影](../foundation/system/applicationruntime/protocol_projection.go)按能力授权点筛选命令。编辑需要详情时，无详情读取权限的账号不会收到这项编辑入口。

### 菜单数量徽标

全局菜单可通过 `navigation[].badge` 声明数量徽标。`provider` 引用本应用的 Provider，并绑定固定版本的**低风险、只读、自动审批**能力，输入使用空对象或静态映射。浏览器可按当前会话权限调用该能力，已授权 Agent 等入口也可经 Gateway 复用同一计数能力。

`field` 指向 Provider 结果对象里的必填、非敏感、非负整数。`labelKey` 指定读出数量的双语文案，`refreshAfter` 声明触发重新取数的能力名称。徽标权限单独投影，菜单可见性仍按关联页面判断。改动徽标时执行 `./horizon-cli check-badge-providers` 核对编入部署目录的组装约束与 Agent 来源资格，实际权限和数据范围按对应行为用例验证。

### 列表筛选

只读列表能力可声明 `input.filters`，每项含 `key`、`condition` 和类型化的 `value`。同一次查询的条件按 AND 组合，业务能力按自身白名单验证字段与条件并在分页前筛选。页码、游标、排序和资源范围参数沿用能力契约。项目的服务端页大小和总数、知识库的游标语义均由原能力负责。

在 Provider 的 `filters` 中声明筛选项。下面的示例将项目名称收进「更多筛选」，打开时默认选择「包含」。

```json
{
  "key": "name",
  "labelKey": "projects:name",
  "valueType": "string",
  "conditions": ["eq", "ne", "contains", "notContains"],
  "defaultCondition": "contains",
  "defaultVisible": false
}
```

`valueType` 支持 `string`、`enum`、`number`、`date` 和 `boolean`。枚举使用 `options: [{ value, labelKey }]` 声明可选项。可选的 `defaultValue` 在首次打开时生效，已生效条件始终显示在查询工具栏。清除筛选会记下明确的空数组。改动条件回到第一页或首个游标。已有 URL 参数可用 `legacyQuery` 迁入新结构。历史条件可用 `legacyCondition` 指定，缺省时文本优先用 `contains`，其余用 `eq`。组件用 `listFilters: false` 隐藏同一数据源的重复筛选工具栏。

### 布局、容器与事件

布局节点只负责排列、尺寸、间距和响应式。需要边框、背景、标题或内容容器时，在布局中放置 `card@1.0`，用组件的 `content` 插槽承载下一层布局及内部组件。卡片插槽参与作用域、深度与权限校验。

### 容器布局 1.1

V3 应用继续使用 `schemaVersion: "3.0"`。新建页面和改变空间布局的页面在 **PageV3 顶层**声明 `"layoutVersion": "1.1"`。未声明的历史页面沿用原布局语义。修改已有翻译、Provider 绑定或事件可以保留原布局。更改布局属性、子项顺序、组件种类、组件根部静态类名或内容插槽结构时，将受影响页面迁入 1.1。

| 属性 | 用法 |
| --- | --- |
| `gap` | 所有布局通用。取 1 或 2 个刻度，两个值依 CSS 顺序指定行距和列距。两个及以上直接子布局需指定基础 gap，贴边或互斥内容用 `"0"`。 |
| `padding` | 到容器自身边缘的距离，支持 1 至 4 个刻度的 CSS 简写。gap 和 padding 共用 `0 / 4 / 8 / 12 / 16 / 20 / 24 / 32px`，非零值带 `px`，零可写 `0` 或 `0px`。 |
| `direction`、`wrap` | `stack` 的 Flex 方向与换行。`direction` 接受 `row`、`column`，默认 `column`。`wrap` 接受 `wrap`、`nowrap`，默认 `nowrap`。 |
| `justifyContent`、`align` | Stack 主轴对齐可取 `start / center / end / space-between / space-around / space-evenly`。交叉轴 `align` 可取 `start / center / end / stretch`。Grid 的 `justify` 和 `align` 控制网格项对齐。 |
| `responsive` | 在 `sm / md / lg / xl` 中为相应布局覆盖基础属性。宽度分别对应小于 768px、至少 768px、至少 1024px、至少 1181px。选取当前宽度匹配的最具体已声明覆盖，与基础值合并。 |

向在线设计器描述 Space 组合时，它使用 Stack 和 gap 表达同组控件。`/example` 的工作流按钮组使用下面的属性。窄屏保留换行能力，控件之间缩到 8px。页面外壳、面板和控件各自的边界见[容器间距](runtime-ui-generation.md#容器间距)。

```json
{
  "direction": "row",
  "wrap": "wrap",
  "justifyContent": "start",
  "align": "center",
  "gap": "12px",
  "responsive": { "sm": { "gap": "8px" } }
}
```

代码 Agent 通过 `horizon-cli page schema` 查看属性，在线设计器通过 `application.runtime.definition.contracts` 查询 `kind=layout` 和精确名称 `stack@1.1` 或 `grid@1.1`。在应用设计页也可打开「界面契约」，将契约类型切换为「布局」后查看属性与示例。声明中的 `kind` 仍写 `stack` 或 `grid`，布局版本由页面选择。部署包在新版本迁移布局，旧包和已发布快照保持可读取。[历史部署布局指纹](../deployment/legacy_page_layouts.json)记录启用 1.1 时已经存在的结构。

变更布局协议时，用同一个示例贯穿 Go 校验、设计器返回的属性说明、生成的 TS/Zod 契约和浏览器渲染，并验证旧发布版本。若属性允许断点覆盖，示例应同时给出基础值和覆盖值。运行时能够解析、作者能够发现、最终 DOM 符合预期，是三个独立的验收结果。

等宽栅格在父 `grid` 的 `props.gridColumns` 声明 `12` 或 `24`，在每个子布局的 `props.columnSpan` 声明占用列数。组件放在对应子布局内。例如，父布局设 `{"gridColumns":12,"responsive":{"lg":{"gridColumns":24}}}`，子布局设 `{"columnSpan":6,"responsive":{"lg":{"columnSpan":12}}}`，即可在两个尺寸下都占半行。省略 `columnSpan` 的子项占一列，当前行列数不足时后续子项顺序换行。每个断点的跨列数必须在 1 到父栅格总列数之间。使用 `gridColumns` 的布局不能同时配置 `columns` 或 `areas`。既有 `columns` 布局继续支持自定义列宽。

页面级栅格是平台默认布局。新页面应在根布局声明 `gridColumns`，并为主要区域声明 `columnSpan`。缺少根栅格的既有定义在 Runtime 解析、预览和 CLI 中默认采用 12 列，原有区块占满一行，自定义根布局作为一个完整区块排入栅格。此布局在读取时应用，发布快照及其摘要保持原值。页头按钮组等紧凑区域在各自区块内按内容宽度排列。

`dialog@1.0` 使用 `content` 插槽编排弹窗正文。通过组件绑定将页面局部布尔值映射到 `open`，并用 `close` 事件将其设回 false。按需读取弹窗数据时，Provider 的 Data 声明应通过 `enabledWhen` 引用同一状态。只读预览不打开交互弹窗。

调用声明了 `TransientResult` 的人工写入能力时，事件可用 `disclosure` 显示一个契约中声明的字符串字段。此字段只出现在首次成功响应的弹窗中，关闭后清除。瞬时结果禁止绑定到 `resultTarget`，也不进入页面表达式或缓存。

`action-form@1.0` 按 Schema 渲染动作输入。一个表单只允许一个 `submit` 调用，提交值用于构造该次调用的输入。失败后的重试由表单发起，输入未改动时复用操作键，Runtime 的通用错误弹窗不保存提交值。成功或取消事件没有表单值，可用于关闭弹窗。

历史 MCP 凭据表单存在 `context.activeDepartmentId` 和 `context.departmentOptions` 绑定，查[构造条件](../foundation/runtime/app/mcp_credentials_page.go)及生效版本。当前账号远程 MCP 按[可信租户、账号和可选身份绑定](security.md#远程-mcp-动态能力目录现行)执行，不能从旧页面字段推导登录身份或 Token 范围。

`change-list-form@1.0` 从 Schema 读取分组、字段和选项，从绑定数据读取键、JSON 值与覆盖状态。它只发出实际发生的 `set` 或 `reset`，由页面的 `submit` 事件将变更映射到目标能力。个人偏好在 `builtin:personal-preferences@1.0.1` 使用该组件；它是平台基本应用，定义随部署版本由 reconcile 自动升级。

`/capabilities` 由 `builtin:capabilities@1.1.1` 的 V3 定义提供。能力目录分别显示授权方式和所需权限。平台基本应用随部署由 reconcile 自动对齐，系统 Provider 只接受固定适配器，复用现有 SDK 和 Gateway 的授权投影。调用记录、审批和事件绑定只保留显示所需字段。

插件提供成员功能时，在对应能力上设置 `Authorization: contracts.AuthorizationAuthenticated` 并省略 `Permission`。应用与页面可以声明 `ar.AuthenticatedPermission`。Provider 和动作按注册版本分别鉴权，引用需要授权的能力时继续检查同名权限，页面可见不会扩大数据范围。见 [ADR 019](decisions/019-capability-permissions.md)。


账号、组织和权限管理页由 `system.identity` 的 V3 定义提供，通过通用 `table-panel`、`page-tabs`、`tree-table-panel`、`cards-panel`、`master-detail-panel` 与表单 Workbench 渲染。账号角色绑定在账号管理页维护。权限管理页通过 `identity.roles.read` 加载角色列表和权限矩阵，提供角色授权与角色管理两个标签。旧的账号独立授权链接转到账号管理页。

项目应用使用 V3，由 `com.horizon.projects` 提供项目、计划、任务和成员页面。前端复用通用详情、表单、关联选择和分页表格，Provider、表单命令与事件调用在装配时绑定能力 Schema，执行经 Gateway。文章和网盘已移除，保留历史数据及发布记录。

`builtin:knowledge@1.0.0` 由部署托管，沿用 `/knowledge` 列表和 `/knowledge/:id` 详情。知识库管理者从列表搜索标题和正文，先看标题，再看来源、片段数和创建时间。新增是主操作，重建索引是次操作，删除前需要确认。列表和详情使用标准表格与详情模板，新增和编辑使用标准弹窗表单。专用组件处理游标分页、重建反馈和保留换行的纯文本正文。

Provider、表单和动作复用固定版本的知识库能力，各入口按原能力授权。Runtime 1.0.1 将筛选条件和分页游标保存在页面 URL，修改筛选后从头查询。编辑使用打开表单时的文档版本。新增表单可主动请求 AI 建议标题。详情阅读能力限定直接调用来源，编辑继续使用手工表单。部署启动为现有租户补齐安装，新租户按部署模板启用。验收覆盖长标题和正文、跨页搜索、空态、错误重试、读写权限、窄屏以及两种语言和主题。

Web 控制台已移除数据统计页面，旧地址 `/analytics` 走默认入口逻辑。`builtin:analytics@1.0.1` 仍由部署提供，统计数据通过 `identity.analytics.read@1.0.0` 按原授权范围读取。

`/settings`、`/preferences` 和 `/mcp` 分别由 `builtin:system-settings@1.0.0`、`builtin:personal-preferences@1.0.0` 和 `builtin:agent-collaboration@1.0.0` 提供。迁移 00035 为现有租户登记安装并提供新租户默认模板；三者都是平台基本应用，后续版本由 reconcile 自动推进。设置保留侧栏入口，个人偏好和 Agent 协作保留顶栏入口。原标签深链接继续映射到 V3 页面。

字段、Token 和审计列表复用 Runtime 表格，WebSkills 使用声明式内容。可信组件复用既有设置发布、字典编辑、凭据管理和本机连接流程。表格刷新由 V3 事件触发，业务写入仍走既有 Gateway 能力。只读预览允许查看已授权设置和列表，禁用变更及本机连接操作。

## 应用管理与基本应用

管理入口见[应用管理与应用配置](application-settings.md)。`/applications` 按应用 ID 列出全部应用，包括基本应用、插件托管应用、可安装应用和租户创建的应用。无配置项的应用也在列表中。基本应用分类来自部署装配，始终启用并由部署自动升级。服务端继续拒绝租户对其安装、停用、卸载、手动升级、回退和定义提案。可安装业务应用保留原有生命周期、卸载数据保留、兼容检查与三方合并流程。

应用专属参数由插件声明，只在该应用的「配置」中维护。系统设置只保留平台公共项。参数生效沿用所属设置服务的修订与发布机制。下节的候选、四级版本及定义发布适用于 Runtime 页面与应用定义，修改业务参数无需重新发布页面。

Go Runtime 契约通过现有生成器输出 TS/Zod 和示例；修改手写源后生成，禁止手改生成结果。部署贡献是可信基线，数据库保存已发布定制；不能直接改版本表、用重启/部署覆盖定制，或把单租户配置自动反写为公共部署默认值。无授权运行环境时可分析离线定义，但不能宣称已读取当前租户版本。

## 配置版本和发布

配置工作流：授权读取精确当前版本 → 提案 → 结构/引用/类型/权限校验 → 差异及隔离预览 → 人工发布精确候选 → 验证实际生效。

- 区分 schemaVersion、三级部署包版本、四级应用配置版本、内容摘要和运行修订。第四级由服务端分配，Agent 与人工在线修改共用序列，不能指定前三位。
- 提案绑定父版本与修订；发布绑定已审查的候选版本、摘要和修订。Agent 只形成候选，不能自行发布、回退或扩权。
- 带定制的业务应用部署升级先做三方合并和兼容检查；回退按现有规则形成新版本，不倒退配置修订。平台托管的基本应用由 reconcile 自动对齐部署基线，不接受租户定制。
- 预览不执行写副作用，候选不混入普通导航。验证发布后的菜单/页面、旧表单及工具失效、资源释放、安装状态和重启保留。
- 代码交付继续走修改唯一源、生成、测试、提交及按授权部署；代码提交/推送授权不代替配置发布授权。

## 验证与交付

在线纯配置修改使用精确候选校验、差异、预览和授权生效验证，不因菜单调整自动执行代码生成或全量 CI；受影响动作与权限仍需相应行为证据。引擎、组件、贡献和契约代码在阶段验收按[生成写入范围](development-rules.md#执行检查)执行 `ci-fast`，按 SQL/权限影响追加集成或安全检查。

交付分别报告 Git revision、应用配置版本/摘要及“候选已保存、已发布、生效已验证”。离线结构校验不能代替业务行为或线上生效。仅规范/Skill 修改执行 check-rules 与作者校验，浏览器及远程交付沿用根规则。

实际实现和历史验证见 [数据库定义实施记录](application-runtime-database.md)。维护本规范不意味着新增能力、权限、迁移或业务页面。

## UI 生成质量

新建或重构业务页面先执行 [UI 设计标准](runtime-ui-generation.md) 的设计说明，再选择已注册布局与组件。工程 Agent 使用 baseline-ui-design；在线 Agent 通过工作流指令获得精简约束，不假设能读取仓库 Skill。局部修改按受影响区域复核，不扩成整页重做。结构校验与视觉验收分别报告。

## shadcn/ui 组件

组件清单以已注册契约为准，选型参考[组件指南](ui-component-guidelines.md)。[管理页](../apps/web/src/features/application-runtime/installations.tsx)按 `application.runtime.definition.propose` 显示业务应用设计入口，创建、校验、发布等操作各查对应的[正式权限](security.md#数据库应用定义)。从业务应用行进入 `/applications/design/:applicationId`，页面按单应用组织设计需求、候选与发布、版本历史、部署基线和组件契约；基本应用不提供设计入口，旧 `/applications/design` 只做重定向。Runtime 设计 Agent 通过 `application.runtime.definition.contracts` 读取同一目录，先用 `kind: "element"` 分页查询，再用 `name: "<组件>@<版本>"` 查询属性、插槽和事件。页面声明使用 `kind` 和 `version` 固定版本。完整属性、内容插槽、数据绑定与事件见[生成的 UI 契约](generated/runtime/ui-contracts.json)。运行时组件复用仓库的 Base Nova 和主题 tokens。

| 用途 | Runtime 组件 |
| --- | --- |
| 内容与状态 | `alert`、`avatar`、`badge`、`card`、`empty`、`item`、`kbd`、`label`、`progress`、`skeleton`、`spinner`、`typography` |
| 内容布局 | `accordion`、`aspect-ratio`、`button-group`、`carousel`、`collapsible`、`resizable`、`scroll-area`、`separator`、`sidebar`、`tabs` |
| 操作与导航 | `breadcrumb`、`button`、`command`、`context-menu`、`dropdown-menu`、`menubar`、`navigation-menu`、`pagination` |
| 浮层与反馈 | `alert-dialog`、`dialog`、`drawer`、`hover-card`、`popover`、`sheet`、`sonner`、`toast`、`tooltip` |
| 输入 | `calendar`、`checkbox`、`combobox`、`date-picker`、`field`、`input`、`input-group`、`input-otp`、`native-select`、`radio-group`、`select`、`slider`、`switch`、`textarea`、`toggle`、`toggle-group` |
| 表单与数据 | Form 用 `action-form` 或 `record-form-panel`；表格与图表用 `table`、`data-table`、`chart` |

`content` 是嵌套布局。Carousel 在其内容布局下为每张卡片声明一个包含 `carousel-slide` 的布局，Resizable 同样使用包含 `resizable-panel` 和 `resizable-handle` 的布局，并按面板、手柄、面板的顺序声明。两者的内容根及直接子布局只提供声明和作用域，尺寸由组件管理。Accordion 可设置 `group: true`，并在内容布局内声明多个 `accordion-item`。Tabs 的内容包含对应 `options[].value` 的 `layout-tab-panel`。

`labelKey`、`titleKey`、`descriptionKey` 使用翻译键。固定枚举的 `options` 由 `{ value, labelKey }` 组成，业务对象选择使用带授权查询的 `search-picker-panel`。Calendar 和 Date Picker 支持单选、多选和范围选择，`change` 分别返回 `YYYY-MM-DD` 字符串、日期数组或含 `from` 和可选 `to` 的对象。常规输入控件的 `change` 返回标量值。Slider 的范围模式返回两个数字，Toggle Group 的多选模式返回选中值数组。绑定值更新后控件同步显示。固定枚举选项可用 `disabled` 禁用单项。分页链接保留现有查询参数，可在 Provider 映射中读取页面参数。设置 `numbered: true` 可直接跳到首页、末页或当前页附近的页面。Chart 使用 Provider 返回的行数据，支持柱状图、折线图、面积图和饼图。用 `series: [{ field, labelKey }]` 指定多系列，柱状图和面积图可用 `stacked: true` 堆叠。饼图读取第一组系列的正数数据。图表附可展开的数据表。Menubar 可用 `menus: [{ value, labelKey, options }]` 声明多组菜单，此时 `select` 返回 `{ menu, value }`。单组 `options` 仍返回字符串。Navigation Menu 可设置 `group: true`，通过子布局编排多个 `navigation-menu-item`。Drawer、Popover 和 Sheet 支持绑定 `open`、设置 `side`，并通过 `openChange` 返回打开状态。Toast 和 Sonner 提供由按钮触发的本地反馈。

事件通过现有 Runtime Action 分发，业务写入使用 Gateway。Input OTP 的 `complete` 只允许绑定一次已声明的能力调用，并走临时参数路径。只读预览禁用编辑和业务事件，保留展开、查看内容等本地操作。

菜单的 `options` 支持 `kind: "checkbox"`、`"radio"` 和 `"submenu"`。勾选事件返回 `{ value, checked }`，单选事件返回 `{ group, value }`，普通动作返回字符串。Menubar 分组时事件同时包含 `menu`。Combobox 多选用 `multiple: true` 和 `values`，显示选中项标签并返回选中值数组。

Avatar 支持同源图片路径 `src`、尺寸及缩写回退，多个头像可放在 `avatar-group` 的内容布局。Sidebar 设置 `sections: true` 后使用 `sidebar-header`、`sidebar-content` 和 `sidebar-footer` 组织内容，`sidebar-group` 提供带标题的分组。Resizable Panel 的 `defaultSize`、`minSize`、`maxSize` 以百分比声明。

Badge 支持六种样式，Skeleton 支持线条、圆形及块状占位，Progress 支持自定义量程和数值或百分比。Toast 和 Sonner 设置 `mode: "action"` 后通过 `click` 绑定 Runtime Action，用 `successKey` 和 `errorKey` 配置结果反馈。等待审批时不显示成功提示。

Command 支持内嵌和弹窗模式。使用 `mode: "dialog"`、`open` 和 `openChange` 绑定弹窗状态，选项使用 `groupKey` 分组，`shortcutKey` 显示快捷键提示。Carousel 使用零起点的 `startIndex` 和 `change`，`autoplayMs` 配置轮播间隔。自动轮播可暂停，并在鼠标悬停、键盘焦点进入或启用减少动态效果时停止。

Input 和 Input Group 支持输入类型，Textarea 支持行数。三者可声明必填、长度限制和错误状态，并通过 `describedBy` 关联 Field 的描述及错误。用同一 Runtime 数据绑定控件和 Field 的 `invalid` 状态，业务提交验证继续由现有表单和能力契约执行。Typography 支持一到六级标题、引用、行内代码和有序或无序列表。Tooltip 和 Hover Card 可设置方位与开关延迟，Collapsible 支持绑定展开状态并发出 `openChange`。

## 表格列管理

Runtime 标准表格默认显示「管理列」。入口覆盖 `table-panel`、`tree-table-panel`、`data-table`、`content-table`、`table`，以及卡片面板的列表视图、搜索选择和页签面板内的表格。更新 Runtime 后，已发布的页面定义会自动获得入口。

列管理提供公式列和 AI 列。默认可隐藏已声明的列，公式和 AI 从表格 Provider 契约确认已展示的标量字段。只读 Provider 提供稳定的数字行标识时，AI 列自动使用该数据源，包括带查询条件或服务端分页的列表。插件自行渲染的列表可通过 `NativeTableProvider` 声明已有只读能力和查询参数映射。浏览器传递记录标识、当前页和筛选条件，服务端核对行归属，模型不接收浏览器提交的行内容。`columnManagement` 可指定列、公式字段和专用 AI 数据绑定，例如用父子 Provider 验证项目与任务的关系。发布时校验显式声明的字段和 Provider 契约。

列配置在应用定义之外保存。工作空间共享修订和账号个人修订都以应用、页面和组件 ID 标识；个人层可以隐藏共享列。全局编辑要求 `application.runtime.tableColumns.saveGlobal` 的正式工作空间权限。保存按修订号追加，变更事件只包含作用域和修订信息。已下线的字段会使对应列进入待修复状态。

公式使用 `[field]` 引用当前行，支持四则运算、比较、布尔条件以及 `IF`、`COALESCE`、`ROUND`、`CONCAT`。服务端检查允许的字段、函数和结果类型，浏览器对已授权行自动求值。AI 列使用已发布的 Agent，支持短文本和预设标签。点击单元格可以用一行验证列配置，或勾选多行后从列头生成。服务端通过 Gateway 重读已授权行，关联表还校验父子关系。新建 AI 列时选择已发布的 Agent 或使用场景绑定，填写提示词并指定输出格式。系统自动提供授权的当前行字段及应用声明的字段语义。Agent 按需调用页面声明、Agent 授权和当前用户权限共同允许的只读工具。已有列中的 `fields` 和 `related` 不再参与读取、执行或保存。历史修订保留原始配置，用户无需重新保存。结果保留在当前页面。

在「管理列」中新建或编辑 AI 列时，展开「AI 填写列配置」，描述希望每行显示的内容。表单助手可填写列名、输出类型、提示词和分类标签。生成期间手动修改过目标字段时，助手展示建议供逐项采纳。检查草稿并点击「保存列配置」后，才会更新列修订。列使用的 Agent 仍由用户选择或由场景绑定决定。

此入口通过 Gateway 调用只读能力 `application.runtime.tableColumns.suggest@1.0.0`，使用 `component:form-assistant` 绑定。服务端校验当前页面、表格和 AI 权限，只向助手提供用户描述、授权字段名及字段说明，不读取业务行或调用关联工具。未绑定行数据源的表格可使用公式字段名起草配置，单元格生成仍要求有效的行数据源。

首次使用列配置的现有部署执行 `./horizon-cli migrate` 创建存储。项目应用 2.0.4 提供显式 AI 列绑定，升级时已有发布定制沿用合并和审查流程。

## 内嵌 AI 组件

新建业务表单按[业务表单标准](application-feature-standards.md)接入。涉及 AI 输入、可填写字段或绑定变化时，核对模型投影、人工检查与提交、AI 不可用时的手工路径。局部文案或布局修复不增加模型接入和字段传输。

### Agent 消耗统计

`/ai/usage` 是部署托管的 Runtime 分析页面。工作台和 Agent 管理可进入该页。总览、排行、运行与请求明细使用同一服务端筛选；近况、趋势、明细按模型请求开始时间统计。已知请求明细通过 `ai.usage.*` 能力授权，普通成员查询本人当前身份上下文，工作空间汇总要求正式 ALL，导出另有权限。运行数统计在范围内至少产生一次模型请求的运行。

上线时先按项目标准执行 `./horizon-cli migrate`，再启用包含采集器的后端。模型客户端在发送前记录请求，收到终态后按原 ID 幂等完成记录。流式响应不逐片累计；未返回的用量保持未知。历史运行级与组件级已知汇总独立展示，不写成逐请求明细。配置、模型、Agent 和业务运行引用用于对账，提示词正文、结果和凭证不进入用量表。

在「运行明细」点击开始时间，按请求顺序查看这次运行。点击「模型请求明细」中的开始时间，详情抽屉会按当前身份读取本次发送的消息和模型回复，工具调用可展开查看。每次模型请求对应独立记录。流式回复按消息合并，提前结束时标记为不完整。未采集的历史请求无法补录。

后端默认保存工作台和人工触发的 Runtime 组件收发记录，无需设置开关或指定目录。本机默认目录为项目下的 `.local/ai-traces`，非回环部署为 `FILE_STORAGE_ROOT` 下的 `ai-traces`。如需改用其他目录，可将 `HORIZON_AI_TRACE_DIR` 设为服务账号专用的绝对路径，并提供 `SETTINGS_ENCRYPTION_KEY`。该变量留空时使用默认目录。文件名包含 UTC 请求时间与请求 ID，正文加密保存 30 天。多实例须共用目录与密钥。修改目录前处理旧目录的保留和清理，服务仅清理当前目录。详见[模型收发记录](security.md#模型收发记录)。

### 绑定已发布的 Agent

「AI 配置 → Agent」按 Agent 展示列表与版本记录。新建时填写名称，由服务端生成 ID。发布新版本沿用该 ID，已发布版本保持固定。Agent 可引用已有对话模型或继承场景的模型路由。允许的能力可设置为无、搜索选择固定版本，或使用当前身份获准且场景允许的全部能力。人工在工作台运行已发布的 Agent 时，手动选择与「全部」模式均可使用声明支持工作台的写能力，经人工确认后执行。管理写入复用 AI 配置修订锁。

`AIAnalysisSpec` 和 `aiAssistant` 可声明 `agentSlot` 或 `agentRef`。场景键以 `component:` 开头，管理员在「AI 配置 → 业务模型分配 → 场景绑定」搜索并选择已发布的 Agent 版本。固定引用随应用定义发布，并校验本租户存在该版本。未绑定返回 `ai_agent_unbound`，不会调用普通模型。项目应用 `2.0.5` 的「任务阻塞」使用 `component:projects.task-blockers`，绑定的 Agent 应允许 `project.task.list@1.0.0`。项目应用 `2.0.8` 为风险列和自定义列提供关联任务查询。新安装使用此模板，已有安装通过 Runtime 升级入口审查并采用新版本。

| 组件 | 未指定专用引用时使用的场景 |
| --- | --- |
| 预设与自定义 AI 列 | `component:table-column` |
| 详情分析 | `component:detail-analysis` |
| Runtime 表单助手 | `component:form-assistant` |
| Excel 草稿提取 | `component:batch-import` |
| 邮件推荐、分析、翻译和写作 | `component:mail-analysis` |

上线前先在各租户发布 Agent 并绑定所用场景，保留专用场景的独立绑定。应用可通过 `columnManagement.ai` 固定 `agentSlot` 或 `agentRef`。未固定时，管理列可以选用已发布版本或场景绑定。`fieldDefinitions` 提供字段含义。应用通过 `related` 声明关联数据源与字段，自定义列只能从中勾选。预设列与详情使用 `analysis.input` 的首项作为主记录，其余项作为关联查询。表单 `related` 仅可用于已授权业务记录，纯草稿不提供记录查询。邮件和 Excel 入口只处理已提供的材料。

单行传 `recordId`，表格批量传 `recordIds`（1–20 个不同的正整数）。两者互斥。批量生成能力 `application.runtime.tableColumns.generate@1.0.0` 与预设列 `application.runtime.ai.analyze@1.0.0` 每次提交各运行一次 ADK。列表来源只重读一次当前页，单记录来源按 ID 分别鉴权。工具和模型可能执行多轮。返回 `results[]`，每项携带 `recordId`、`agentRef`、状态及实际查询的工具引用。`succeeded` 项包含原列结果，`insufficient` 项提供 `reason`。漏行、重复、越界或字段校验失败时整批失败。反馈按调用 ID 和行 ID 记录。

分析组件的关联查询锁定已授权记录 ID、分页和配置字段。Agent 可以请求查询，Gateway 按当前权限执行。表单 Agent 只收到已允许的字段与本次来源，结构化建议通过原有校验后供用户采纳。组件运行在 AI 观察记录中关联实际 Agent 版本与模型配置。

事件策略与 AI 定时任务分别使用 `event:<策略 ID>` 和 `automation:<任务 ID>`。后台运行按触发身份重新授权，应用已发布版本及其上下文来源。事件模型输入仅取类型、聚合引用和深度；需要业务数据时由 Agent 通过授权能力读取。


项目应用自 `com.horizon.projects@2.0.1` 起提供 AI 风险列、详情分析面板和任务表单助手。组件共用 AI 结果视图，结果保留在当前页面，重新加载页面时清空。

| 配置位置 | Schema 结构 |
| --- | --- |
| `table-panel.props.columns[]` | `{ name, labelKey, display: "ai", analysis: AIAnalysisSpec }` |
| `ai-analysis-panel@1.0` | `data` 绑定主记录，`props.scenarios` 为 1–3 个 `{ id, labelKey, analysis: AIAnalysisSpec }` |
| `ai-result@1.0` | `data` 绑定 `AIResult`，`props.variant` 为 `compact` 或 `detail` |
| Runtime 表单 | `aiAssistant: { labelKey, action, inputFields, targetFields, prompt, createScope?, editScope? }` |

`AIAnalysisSpec` 包含 `action`、`prompt` 和 `input: [{ source, fields }]`。表格列使用一个单记录 Provider，详情场景使用主记录和可选的关联分页 Provider。数据引用从组件所在布局作用域解析。每个 Provider 通过 `route.id` 映射当前记录 ID。关联来源返回 `items` 和 `total`，固定读取首页最多 20 条。表单用对应模式的 scope Provider 校验记录权限。纯按需绑定可配置 `enabledWhen: { kind: literal, literal: "false" }`。

```yaml
# 项目列表的列
name: aiRisk
labelKey: projects:ai.risk
display: ai
analysis:
  action: analyze-risk-column
  input:
    - source: $_aiProject
      fields: [status, dueDate, taskOverdueCount]
  prompt: 根据项目状态、截止日期和逾期任务数判断风险，返回风险标签和一句话依据。
```

```yaml
id: project-ai-analysis
kind: ai-analysis-panel
version: "1.0"
data: $project
props:
  scenarios:
    - id: schedule-risk
      labelKey: projects:ai.scheduleRisk
      analysis:
        action: analyze-schedule
        input:
          - source: $project
            fields: [status, dueDate, taskOverdueCount]
        prompt: 说明项目是否存在延期风险并列出依据。
    - id: task-blockers
      labelKey: projects:ai.taskBlockers
      analysis:
        action: analyze-blockers
        input:
          - source: $project
            fields: [status]
          - source: $_tasks
            fields: [title, status, dueDate]
        prompt: 找出最多三项可能阻塞项目的任务并说明理由。
events:
  - { event: analyze-schedule, action: invoke, target: application.runtime.ai.analyze@1.0.0 }
  - { event: analyze-blockers, action: invoke, target: application.runtime.ai.analyze@1.0.0 }
```

```yaml
# 独立结果视图的配置。项目列表和详情已内嵌同一视图。
id: project-ai-result
kind: ai-result
version: "1.0"
data: $analysisResult
props:
  variant: detail
```

```yaml
aiAssistant:
  labelKey: projects:ai.draftTaskDescription
  action: suggest-task-description
  createScope: $_aiProject
  editScope: $_aiTask
  inputFields: [title, priority, dueDate]
  targetFields: [description]
  prompt: 根据任务标题、优先级和截止日期起草简短的描述。信息不足时返回空建议。
```

列和表单所在组件分别声明 `analyze-risk-column → application.runtime.ai.analyze@1.0.0` 和 `suggest-task-description → application.runtime.ai.suggest@1.0.0` 的 `invoke` 事件。AI 事件使用组件提供的调用载荷。分析返回 `{ status, summary, label?, evidence?, coverage? }`，列标签为 `high | medium | low | insufficient`。表单返回 `{ suggestions: [{ field, value }] }`，建议值可逐项采纳到表单草稿。

表单目标字段可以是 `string`、`enum`、`date`、`time` 或 `datetime`，并允许带 `visibleWhen`：排期表单由 `scheduleKind` 决定哪个时间字段生效，助手要在同一句话里一并给出名称、周期与具体时间，因此条件字段也必须能被建议。目标字段的类型、枚举、长度和默认值随请求的 `targetFields` 元数据交给模型；建议值按同一套规则校验，`now`（可选，RFC3339 设备时间）只作为解析「明天」等相对日期的 `currentTime` 上下文，建议值不合法时整次请求失败，不写入草稿；最终提交仍由表单能力和 Gateway 重新校验。

两个能力沿用 `assistant:use`、Runtime 发布版本校验及原 Provider/表单权限。服务端按 Schema 裁剪数据并运行 Eino ADK，工具由场景声明与当前授权共同决定。提示词、草稿和结果内容不写入能力审计。状态及记录标识可用于定位调用。模型生成不可用或结果校验失败时，原业务表单和页面数据仍可使用。

Button 和 Data Table 的契约描述了渲染器支持的属性。Button 的 `click` 可携带 `payload`，也可使用已有的 `action` 描述。Data Table 可从 `data` 或 `items` 读取行，通过 `columns` 配置字段和显示格式。声明 `rowEvent: "rowClick"` 并绑定同名事件即可接收行数据。设为 `serverPage: true` 时由外部 Provider 和分页控件驱动翻页。

`batch-import` 用于 Excel 批量录入。必须通过 `templatePath` 配置同站点可下载的静态 `.xlsx` 路径。模板表头须与导入字段或表头映射一致。页面通过 `fields` 声明可导入的字段，可用 `headers` 将工作表表头映射到字段名，也可配置 `uniqueField`、`maxRows` 和 `maxFileBytes`。绑定 `parse` 读取工作簿，绑定可选的 `extract` 提供 AI 草稿。组件通过 `submit` 发送校对后的 `rows` 和 `operationKey`，由应用绑定的能力负责权限、业务校验及事务。应用可用 `commitHintKey` 和 `conflictKey` 说明提交行为和冲突原因。

Card 的内容可组合 `card-footer`。Alert、Empty、Item 可用 `sections: true` 组合 `alert-action`、`empty-media`、`item-media`、`item-actions` 和 `item-footer` 等区域。Tabs 可设置方向、自动或手动键盘激活和线条样式。Scroll Area 可配置滚动轴和保留滚动条。Alert Dialog 支持外部 `open` 绑定和 `confirm`、`cancel`、`openChange`，Dialog 关闭时仍发出 `close`，也可绑定 `openChange`。Chart 另支持环形图、雷达图和径向条形图。

## AI 组件运行与反馈

AI 工作台中的「AI 组件运行」按组件类型、应用、页面、组件、场景及配置版本筛选当前身份最近 100 条运行。列表关联 Gateway 调用 ID 与追踪 ID，展示结果、模型、失败阶段和部署时可取得的用量。管理员和普通账号均从当前身份读取自己的记录。工作流的运行轨迹继续从流程编排查看。

标准表单和采用共享表单助手的写信组件区分手动应用、自动填充及保存时的保留状态。详情结果可选「有帮助」或「有问题」。预设 AI 列可以从展开结果纠错，所有列都支持查看批量生成结果。采纳和反馈是产品使用信号，业务质量由独立用例评测。

使用项目应用中的合成样例验证离线比较命令：

```bash
./scripts/go.sh run ../cmd/ai-component-eval \
  -suite ../applications/projects/testdata/ai-evaluation/suite.json \
  -baseline ../applications/projects/testdata/ai-evaluation/fixture.json \
  -candidate ../applications/projects/testdata/ai-evaluation/fixture.json
```

模型或提示词变更时，在隔离环境用同一批合成或授权脱敏数据通过原组件运行，将两组输出写成相同格式的记录文件。记录文件填版本、用例 ID、结果及可选的耗时和 token。报告逐例比较断言并保留用量，退出码 1 表示存在回归，2 表示输入或配置有误。报告只输出断言路径与计量，不复制模型原文。
