# 五类假勤申请、整单撤销与每日打卡记录实施设计

**状态**　开发评审稿，2026-12-31。适用于 HRM-AI 考勤应用。下文以“现状”标明已核对的代码及开发环境，其余为拟实施的设计。文中的版本、表名和能力名是开发建议，未发布到租户。

**交付目标**　员工在移动端核对自己的考勤。考勤管理员在 PC 查看申请对考勤的影响，按员工逐日核对打卡，必要时补录或撤销人工卡。有独立授权的管理员可以直接取消已通过申请在本地的考勤影响。每项更正均能追到原记录、操作人和影响日期。

**数据模型决定**　请假、加班、补卡、外出、出差各有一张考勤业务表。每张补卡申请另有 1 至 6 行时点明细，可跨日期，每行使用一个完整的日期时间值。无需填写打卡方向。审批通过并核实后，每个时点直接写入打卡记录表 `attendance_punches`，标注“补卡”。申请和撤销按整单处理，打卡和核算按实际时点处理。

[业务边界](#scope) · [现状与差距](#baseline) · [页面](#pages) · [状态与撤销](#states) · [六时点补卡](#six-points) · [审批接入](#source) · [五类申请表](#storage) · [补卡明细表](#point-storage) · [补卡写入打卡记录](#post-punches) · [能力与权限](#api) · [每日打卡](#punches) · [重算与关账](#compute) · [实施顺序](#rollout) · [验收](#tests)

<a id="scope"></a>

## 1. 已确认的业务边界

| 决定 | 落地行为 | 适用范围和排除项 |
| --- | --- | --- |
| 我的考勤只在移动端显示 | 手机显示本人日历、假勤记录、月报和已有异议入口。PC 菜单、应用入口和直接访问均不展示个人页 | PC 仍保留管理员的人员考勤、月度复核和设置 |
| 假勤来源为审批 | 请假、加班、补卡、外出、出差使用审批中心的原申请和结果。调休假按假别展示，提前返岗沿用销假登记 | 管理员不得手工新增假勤、导入虚拟审批或替他人填一张已通过的申请 |
| 申请分类落库 | 请假、加班、补卡、外出、出差五张独立业务表。已受理时建单，待批、驳回、通过、失效及本地撤销都可追溯 | 统一列表不承担主数据存储，不以审批原文、视图或通用类型字段替代业务表 |
| 一次补卡 1 至 6 个时点 | 每行填写一个日期时间，可跨日、跨月和跨年，一次提交、一次审批、整单撤销 | 日期和时间不拆成两个输入，不对某个时点单独撤销，不限制同日打卡总数 |
| 补卡完成直接写卡 | 只录日期时间，不填上班或下班。审批通过并核实后，N 个时点自动产生 N 条来源为“补卡”的打卡记录 | 无需管理员再次确认、手动生成或导入。待审批和驳回均不写卡 |
| 审批中不允许撤销 | 只查看进度。Horizon 不提供撤回、代撤、去企微撤销或新建撤销申请入口 | 员工、管理员都不能通过考勤调用企微撤销 |
| 已通过后允许本地撤销 | 仅有专门授权的考勤管理员操作，确认后直接生效，无二次业务审批。保留企微原单及其真实状态 | 不改原单、不发新审批、不回写企微打卡或假期余额 |
| 出差按公司规则 | 按人员及业务日期选择当时生效的公司规则，明示打卡要求与实际认定 | 不预设一律免卡、全天出勤或等同外出 |
| 增加打卡记录页面 | PC 每名员工每天一行，最多十个打卡时间列，当天全部记录可查 | 十列只限制列表展示，不能截断存储、明细或工时计算 |
| 允许人工打卡及纠错 | 有专门权限的管理员直接添加，录错后撤销该人工卡并留痕。新增、撤销分别授权 | 不修改设备和企微原卡，不通过人工卡生成“补卡审批通过” |

**三类经常混淆的操作**

- **审批补卡**只填 1 至 6 个完整日期时间。通过后逐点写入打卡表，打卡时间旁标注“补卡”，可追溯到原申请。管理员整单撤销后保留写入痕迹，所有关联卡同时退出有效集合。
- **人工打卡**由授权管理员直接登记一个时点，来源为人工。管理员从打卡明细撤销这一条人工卡。
- **提前返岗**保留已经休掉的时间，缩短原请假的有效结束时间。原有 `attendance.leave.shorten` 权限继续独立使用。整单撤销将整条请假从有效证据中移除，已登记的返岗证据仍可追溯。

本期整单撤销以考勤申请 ID 为单位。补卡的一至六个控件属于同一申请，跨日时一次覆盖全部有效时点。其他类别一次覆盖该单全部生效片段。原有提前返岗继续可用。任意切段撤销、撤销已登记的返岗、恢复已撤销记录、发薪补扣、调休额度发放与余额回写均未纳入本次确认范围。

<a id="baseline"></a>

## 2. 当前实现和必须补齐的缺口

### 2.1 核对依据

本地开发租户 `workspace-default` 的只读检查显示考勤、审批、企微分别启用 `1.2.0`、`1.7.3`、`1.1.0`，已发布考勤定义为 `1.2.0.0`。在匹配的有效发布中只查到“补卡申请”第 17 版，字段为补卡原因 `text`、补卡时间 `datetime`、证明附件 `file`。两个规则表 `attendance_policies`、`attendance_checkin_rules` 的行数均为 0。这是开发环境的时间点记录，不能推断其他租户的配置或某个账号可发起哪些审批。

| 当前入口 | 已有行为 | 开发处理 |
| --- | --- | --- |
| [部署装配](../deployment/register.go)和 [考勤插件](../applications/attendance/plugin.go) | 注册 1.0.0、1.1.0、1.2.0。新版从 [基础页签](../applications/attendance/runtime_tabs.go) 构建，再增加[本地规则页](../applications/attendance/runtime_checkin.go) | 从 1.2.0 的独立新对象构建候选，保留旧定义和已发布摘要 |
| [旧申请](../applications/attendance/request.go) 和 [回执匹配](../applications/attendance/request_read.go) | 1.0.0 的 `ATTENDANCE_REQUEST` 是单日、上午/下午/全天模型。旧列表只查本人 | 不直接恢复旧页，不把普通文本再次当作新版结构化审批，不破坏固定版本 |
| [审批到考勤](../applications/approval/port/attendance.go) | 仅已受理、同步成功、可核实的待批和通过单。识别顶层 `vacation/out/punch/overtime`，未识别出差 | 增加出差和全状态台账，分别处理历史展示、当前有效证据。保留原发布版本绑定 |
| [审批回读](../applications/approval/sync_worker.go) 和 [补偿查询](../applications/approval/query/sync.sql) | 刷新先改为 pending，部分同步也可能改写 detail。常规补偿主要覆盖未同步和待批 | 独立保存最近一次核实结果。刷新时不能让已生效记录暂时消失。补充历史已通过原单的定向复查 |
| [现有打卡表](../applications/attendance/migrations/00002_intake.sql) 和 [原流水查询](../applications/attendance/lists.go) | 只接受 device、wecom 且强制关联批次。`attendance.records.list@1.0.0` 按单卡分页 | 扩展打卡表，增加 correction 来源。人工卡保留独立审计。新员工日查询读取实际写入的补卡，旧版原流水接口仍限原有两种来源 |
| [日结果](../applications/attendance/result_data.go) 与 [考勤证据](../applications/attendance/result_facts.go) | 按整月计算，取相邻日卡，原卡和补卡分别拼成字符串，免卡外出会连接连续日期 | 使用统一的有效证据输入，逐日打卡直接读明细，禁止拆解已格式化的字符串 |
| [核算规则](../applications/attendance/work_policy.go) 与 [上下班规则](../applications/attendance/migrations/00005_checkin_rules.sql) | 两套存储独立，本地上下班规则尚未参与核算 | 出差配置进入已发布核算规则。名单、原卡、人工卡和申请记录可独立查询，无有效核算规则时明确提示待配置 |

**模板选择。** 现有普通 `datetime` 控件已能记录完整日期时间。新版复用它，最多配置六个补卡时间字段。按原发布版本和字段键明确映射，不能凭标题或字段类型把普通审批中的时间都识别为补卡。第 17 版已有的补卡时间在映射核准后可作为单时点来源，无需补方向。旧版在途审批沿用原契约，历史补写范围另行确认。

<a id="pages"></a>

## 3. 页面、导航与交互

### 3.1 入口矩阵

| 客户端 | 导航和候选路由 | 页面 ID | 数据和主操作 |
| --- | --- | --- | --- |
| PC | 考勤工作台 `/attendance/workbench` | `attendance.workbench` | 保留人员考勤、月度复核、提前返岗。日详情可按授权跳转当天打卡和假勤 |
| PC | 假勤记录 `/attendance/activities` | `attendance.activities` | 查询、查看生效明细、撤销本地考勤影响。已撤销作为状态筛选，详情展示撤销轨迹 |
| PC | 打卡记录 `/attendance/punches` | `attendance.punchDays` | 按日查询、添加打卡、查看全部时点、撤销人工卡 |
| PC | 考勤设置 `/attendance/settings` | `attendance.settings` | 保留已有规则和同步入口，在核算规则的新增/修订中配置出差 |
| 移动 | 我的考勤 `/attendance` | `attendance.self` | 考勤日历、我的假勤记录、我的月报。个人详情只读，保留本人月报确认和异议 |

**Runtime 组装。** 新候选保留 `attendance.self` 在 `Pages`，从 `Navigation` 去掉本人页，追加两个 PC 列表。重构新增版本的页签构建，按允许的页签数组计算首个可用项和 `query.tab`，未选中或无授权的 Provider 不取数。原 [addAttendancePage](../applications/attendance/runtime_tabs.go) 固定两个页签并同时写导航，不能直接给全部旧版本追加第三个页签。[菜单分组](../applications/attendance/menu_positions.go) 增加新键，保留旧键。检查根路由和页面路由唯一性。

**PC 入口控制。** [导航投影](../foundation/system/applicationruntime/navigation.go) 分别下发 routes 和 items，仅删除菜单仍可从 URL 直达。在 [Web 考勤插件](../apps/web/src/features/attendance/plugin.ts) 及 [PC 路由](../apps/web/src/app/router/router.tsx) 的桌面入口按已解析应用版本、页面 ID 和授权阻止加载新版 self。[导航 Route](../foundation/system/navigation/bootstrap.go) 不携带版本，须从已授权的 Runtime resolve 结果取得版本，不依据路径或菜单缺失猜版本。精确处理根路径、尾斜杠、查询参数、历史页签恢复和搜索入口，不拦截管理子路由。按授权定位到可访问的管理页，无可用页时显示无可用入口。不得在两端共享的路由目录中全局过滤 self。

**移动端。** [首页](../apps/mobile/src/platform.tsx) 当前只组装审批入口，[路由](../apps/mobile/src/router.tsx) 只单独挂载审批业务。新增独立考勤分支，从 `useRuntimeNavigation` 返回的授权 routes 匹配应用和 `attendance.self`，未授权、未安装或停用时不展示。复用 [移动端入口校验方式](../apps/mobile/src/layout.tsx)，限定本人页，不能使用审批应用是否存在来判断。个人页用移动端列表、日期选择和详情面板，遵循 [移动端 UI](../apps/mobile/UI.md)。不把 PC 管理页或撤销动作挂到移动端。客户端显示范围与服务端账号授权分别验证。

### 3.2 页面设计与组件映射

按照[页面模板](page-templates.md)和[设计规范](runtime-ui-generation.md)选型。默认使用 ApplicationRuntime 已有 `page-heading`、`layout-tabs`、`table-panel`、`detail-panel`、表格行操作和表单弹窗，复用 [resultTable](../applications/attendance/runtime_tabs.go)、[日结果页签](../applications/attendance/runtime_results.go)、[规则表单](../applications/attendance/runtime_policy.go)。按实际注册版本绑定，不手写页面接口。实施时先验证十个静态时间列、分页详情及移动渲染支持，若需混合或自定义区域，单列缺口及范围取得授权。

| 场景与使用者 | 模板、信息顺序 | 操作和状态 |
| --- | --- | --- |
| 考勤员核查假勤 | B1/L1 紧凑列表。日期、员工、部门、类型、假别、时间段或时点、申报时长、审批状态、本地状态、单号 | 按类型、员工工号/姓名、部门、日期相交、单号和状态筛选。无新建按钮。查看详情后按权限显示“撤销本地考勤影响” |
| 考勤员逐日比对 | B1/L1。日期、工号、姓名、部门、打卡次数、打卡 1 至打卡 10、更多、操作 | “添加打卡”为页面主操作。行内进入当日明细或预填该员工与日期。标出超过十次的数量 |
| 查原单或查当天 | B2/L1 详情弹窗或子页。先显示对象和状态，再列时段、来源、有效性、操作轨迹 | 只返回本人或管理授权内的摘要。原单链接另按审批权限校验。管理者不能因此获得申请事由、附件或审批意见 |
| 添加和撤销 | B4/EditorDialog。员工、完整打卡日期时间、备注，或原单、受影响日期、操作说明 | 人员远程搜索、分页、提交稳定 ID。撤销确认文案明确“仅撤销本地考勤影响，企微原单不变”。操作完成后刷新原筛选条件下的列表和详情 |
| 员工手机核对 | 单主区，页签上方选择日期或月份。先显示当日状态和时长，再列每次打卡、申请和来源 | 点击时点查看来源和有效性。仅本人数据。人工原因和管理员审计备注不对员工展开 |
| 员工发起补卡 | B4/L6，沿用审批表单。首行显示“补卡日期时间”，显示“已填写 n/6”，每个时点只用一个日期时间选择器 | “添加时点”至六行。可修改和移除未提交的行。正式预览列出全部日期时间和总数。详情按日期时间排序，只有整单撤销入口且仅管理员可见 |

筛选、页码、排序、页签进 URL，变更筛选回第一页，关闭详情恢复焦点和滚动位置。正文行高随内容撑开，仅表格内部横向滚动。按钮配图标和可访问名称，状态同时使用文字。覆盖加载、无数据、无记录但可添加、无权限、失效、网络失败和重试。移动端核对 320/390 px、横屏与触控区，双端覆盖中英文、浅暗主题、长工号和部门名称。

<a id="states"></a>

## 4. 状态、判定次序和撤销

### 4.1 分开记录四个维度

| 维度 | 来源 | 值或含义 |
| --- | --- | --- |
| 发送结果 | 审批实例与提交回执 | `accepted` 只证明渠道已受理。`unknown`、`failed` 留在审批查询，不能产生有效考勤 |
| 当前同步 | 审批同步器 | `pending / synced / partial / failed / denied`。独立展示“同步中、待核对、失败”等提示 |
| 最近核实的审批决定 | 最近一次完整核实值 | `pending / approved / rejected / canceled / revoked / deleted` 等，渠道编码见[映射代码](../applications/wecom/approval/detail.go)。即使收到外部取消结果，也不开放本地撤回操作 |
| 本地考勤影响 | 考勤撤销记录、规则、实际证据 | 未生效、已纳入核算、已缩短、本地已撤销、原单已失效、待核对。能否算出工时另看日结果 |

举例，同一条加班记录可以同时显示“审批已通过”“本地已撤销”“实际打卡仍保留”。不能以审批状态单独决定是否计入，也不能在本地撤销后把审批状态改为已撤销。

### 4.2 明细判定表

下表按从上到下匹配。同步状态是附加提示，不能覆盖“本地已撤销”。本人及管理权限检查始终在判定前执行。

| 条件 | 台账/详情 | 传给引擎 | 允许本地撤销 |
| --- | --- | --- | --- |
| 已有本地撤销记录 | 本地已撤销，另列最新原单状态 | 无 | 否 |
| 从未完整核实或人员、组织、控件不能唯一对应 | 待核对，缺少哪项就提示哪项 | 不构造虚假依据 | 否 |
| 已核实待审批 | 审批中、未生效 | 无 | 否 |
| 已核实驳回、外部取消、通过后撤销、删除 | 分开显示原状态，保留必要审计 | 无 | 否 |
| 已通过，后续刷新尚未完成或失败 | 上次核实结果及时间、当前同步异常 | 保留上次可信影响，禁止将查询缺行解释为撤销 | 建议先复核原单，避免对不确定版本操作 |
| 已通过且匹配，尚无适用规则 | 原单已通过，核算待配置 | 补卡仍写入并标注来源，可查打卡证据，不编造应出勤、免卡或已结算时长 | 可对可信原单取消本地影响 |
| 已通过且匹配，正常或提前返岗 | 有效或已缩短，显示生效日期和实际覆盖 | 仅有效时段或时点 | 有专门授权才可操作 |

对未识别的渠道新状态、隐藏控件和无法证明的时段单列异常，保留核对线索。不要把未知状态解释成已通过或管理员撤销。若本地撤销后原单又被外部取消，台账同时显示两项事实，不能再次扣减。

### 4.3 三项写操作

| 动作 | 服务端重新核对 | 同一事务写入 | 结果 |
| --- | --- | --- | --- |
| 撤销本地考勤影响 | 指定动作权限、组织、申请 ID、原实例、申请人对应员工、五类表中对应的业务行、完整明细、最新核实版本、未撤销 | 按申请 ID 追加一条本地撤销审计和 Outbox 事件 | 全部日期排除该单。补卡明细通过同一个主单判定失效，不逐条提交撤销。原申请、原卡、其他申请、原销假留痕不变 |
| 添加人工打卡 | 指定动作权限、业务日期员工范围、完整日期时间、幂等键 | 写人工卡及 Outbox 事件 | 立即成为打卡证据，列表和详情可见，不产生审批实例 |
| 撤销人工打卡 | 指定动作权限、同组织的人工卡、仍有效、预期版本 | 条件更新撤销信息及 Outbox 事件 | 从有效卡集合剔除该 ID，详情保留原卡和操作记录 |

操作确认只用于避免误点，不创建审批流。对话框显示目标员工、原时间、影响范围和不可直接恢复的提示。记录操作人、服务端时间、原始对象与备注，备注是否必填属于企业制度，未确认前不加必填限制。录错人工卡通过“撤销错误卡 → 添加正确卡”处理，两次独立操作分别给回执，不允许原地改时间。

<a id="source"></a>

## 5. 审批接入与可追溯取数

### 5.1 字段映射

识别依据固定在 [提交快照](../applications/approval/apply_submit.go) 的 `version_id`、原模板 `design.fields`、`snapshot.values[fieldKey]` 和 `fieldIds`，遵循[字段校验](../applications/approval/apply_extended.go)及[回读可见性](../applications/approval/form_detail.go)。不根据当前模板、标题、备注、附件或表格中的代办人识别考勤对象。

| 业务 | 控件与关键值 | 计算规则 |
| --- | --- | --- |
| 请假 | `vacation`，值中的 `leaveKey/unit/begin/end` 和原版本假别选项 | 保留假别键及原名称，沿用当前假别分类、日历及休息扣除。已登记销假时取实际有效结束时间 |
| 加班 | `overtime`，字段单位、起止、申报秒数或日分片 | 保留审批范围，按有效卡段及适用的免卡工作证据认定。审批时长与实际时长分别显示 |
| 补卡 | 已绑定补卡模板的 1 至 6 个 `datetime` 字符串，单个值为完整本地日期时间 | 受理时保存申请及明细，审批核实通过后每点写一条 `source=correction` 的实际打卡。无打卡方向参数 |
| 外出 | `out`，字段单位、起止、时长 | 沿用连续自然日计数和 `OutingDays`。只在符合规则的时段生成免卡工作证据 |
| 出差 | `business_trip`，字段单位、起止、时长 | 增入取数与台账，单独判定出差规则，不能混入连续外出计数 |

时间语义必须保留原精度。小时制使用 `[begin,end)`，日制的结束值表示最后一个半天的起点，沿用现有结束标记加 12 小时的转换，不能把同起止的半天当零时长。`seconds` 与 `days[{date,seconds}]` 为两种提交形态。按日值为零的日期不计，现有引擎使用正值判断日期是否参与；原始分片不能丢失。审批层现有按日校验使用 UTC+8，考勤按工作区时区划日，跨时区、跨午夜和半天需用固定样本对照。

分列保存申报秒数、渠道回读秒数（可缺）、生效片段、实际认定分钟。渠道只返回总秒数且与送审时段不一致时展示差异，不能反推具体哪一段被更改。多单交叠时显示单据的覆盖范围和关联的当日合计，禁止把同一日的总加班复制到每张申请再求和。

<a id="six-points"></a>

### 5.2 一张补卡申请的六个时点

**表单和模板。** 使用同一审批实例中一组顶层 `datetime` 控件，建议键为 `punch01` 至 `punch06`，标题“补卡时间 1”至“补卡时间 6”。首项必填，其余五项可选。原因及附件按模板在单据层填写。六个位置共享一个申请人、草稿、预览、渠道单号及审批决定。

- [Web 时间字段](../apps/web/src/features/approval/application-fields.tsx)和[移动日期时间选择器](../apps/mobile/src/approval/date-picker.tsx)使用同一字符串契约。每行只有一个完整日期时间选择器，如 `2026-12-31T22:00`。不拆分日期和时间，不要求选择上下班，不提交方向属性。预览、回显、详情和企微展示都以日期时间为准。
- 只对明确绑定的补卡模板版本启用六行组合展示。首行可编辑，其他行按需新增。移除可选行时从 values 删除整个键，草稿按键回显。正式预览和提交均在服务端校验 1 至 6 个完整日期时间。第七项、未声明键、缺少日期或时分的值均返回字段错误。允许不同日期和奇数个时点。
- 复用 [apply_values 的 datetime 分支](../applications/approval/apply_values.go)，按原工作区时区解析 `YYYY-MM-DDTHH:mm`。预览摘要包含全部有效字段键和时间值，增删改任一点后须重新预览。[原 punch 分支](../applications/approval/apply_extended.go)要求方向，保留给原固定模板使用，不把新表单送到该校验器，不伪造 in/out。
- [企微映射](../applications/wecom/channel/wecom.go)将 `datetime` 编为日期时间控件，按原键和外部控件 ID 核验年月日时分、时区、空可选项及六项回读。不得反解析自由文本。核实通过后仅写 Horizon 本地打卡表，不调用修改企微打卡的接口。

**示例**　下列为同一申请的 values 中六个补卡控件，跨年夜班和次日时点在同一张申请中提交。

```json
{
  "punch01":"2026-12-31T08:00",
  "punch02":"2026-12-31T12:00",
  "punch03":"2026-12-31T22:00",
  "punch04":"2027-01-01T02:00",
  "punch05":"2027-01-01T13:00",
  "punch06":"2027-01-01T17:00"
}
```

受理时写 1 张补卡申请和 6 条时点明细，待审批时打卡表新增 0 条。核实通过后在同一个考勤事务中写入 6 条“补卡”记录，两天各 3 条。按 12 月或 1 月筛选申请时都只命中这一张申请。按 1 月筛选后打开详情仍加载完整 6 条，整单撤销同时使两个月的 6 条打卡失效。

**数量口径。** 单次上限 6、每日展示上限 10、公司补卡额度是三个独立概念。[CheckCorrection](../applications/attendance/engine/correction.go) 已有按单或按时点的选项。若公司启用额度，按时点计使用实际可计明细数，按单计在同一额度周期内按申请 ID 去重。跨周期逐点匹配适用规则和期限，跨期按单额度归属未定时单列制度核对，不自动按首日扣六次。此次不附加新的月度限制。

### 5.3 从审批受理到五张业务表

审批应用持有原单、送审快照与渠道核实结果。考勤应用持有各类申请的业务记录。原单受理和考勤落库是两个可核对的提交点，不能把渠道已受理显示成考勤已生效。

1. **提交与核实。** [recordApplication](../applications/approval/apply_submit.go) 在回执事务写入 `accepted` 和 `approval.instance.submitted` 事件，后续 [applySync](../applications/approval/sync_worker.go) 写同步结果。建议在原实例 snapshot 内增加最小 `lastVerified` 对象，含决定、sequence、syncRevision、核实时间及按外部字段 ID 核实的隐藏标志和返回秒数。仅完整同步、原连接和回执匹配、序号有效时同事务更新。当前状态为 pending、partial、failed 或 denied 均保留上次完整值。
2. **领取与核对。** 在考勤插件增加后台任务，按租户、组织从[审批只读接口](../applications/approval/port/attendance.go)分批取得已受理原单和当前来源版本，包含待批及终态。以原实例稳定分页，周期性重新核对已受理存量，不能仅按提交时间向前扫。已发布事件可加速发现，不能依赖当前不存在的考勤消费者。按已安装状态、系统身份、动作授权和可信后台上下文经 Gateway 调用专用写入能力。页面不触发建单。
3. **路由和原子写。** 按原租户、实例、不可变模板版本和字段绑定选择唯一的业务表。普通单不落考勤表。受理时同事务写来源、主单、时点明细及 Outbox。审批通过并完成核实的那次 `attendance.activity.sync` 在事务内更新主单、批量写入全部补卡流水、核对条数并写 Outbox。如果首次读取已经通过，合在同一个事务完成。任何一步失败均回滚本次事务。未成功写齐打卡记录前只能显示“已通过，待写入”，不能显示“补卡完成”。
4. **推进状态。** 同一来源再次到达时，保留原申请及不可变明细，按来源修订推进相应业务表的审批状态。当前同步状态与最近完整核实值分开比较。`queueRefresh` 可先改同步状态而不增修订，`partial` 也可能推进 sequence，不能只监听 `approval.instance.statusChanged`。同状态重新核实后仍需处理新修订。原申请数据摘要冲突进入核对，不覆盖已存时间或把同一申请换表。
5. **补偿和一致性。** 后台重试必须从原单重读，使用来源版本派生幂等键，失败记录可定位到原实例及原因。只重试本地入账，禁止重发审批。未入账或版本落后时显示待同步。撤销、月报确认、关账及离职结算应在受影响范围内比对源版本和落库版本，存在缺口先补核，不将缺行作为零。原单终态变更可能发生在数月后，[后台扫描](../applications/approval/sync_scan.go)需结合定向复查，遵守[在途同步约定](../applications/approval/lifecycle.go)。
6. **读取。** 假勤台账和审批详情查询五张申请表及明细。打卡记录、日核算、月报和结算直接读取已写入的打卡流水，按关联主单和撤销状态选取有效卡。不得再从审批快照或申请明细额外生成同一张卡。后续同步不能恢复本地已撤销的卡。

### 5.4 身份和历史记录

申请人按原 `applicant_id`、原部门所属组织和 [HR 员工投影](../applications/hr/attendance.go) 核对。`People.Days` 可追溯当日任职，但 `e.account_id` 是当前绑定。建议在提交认领时通过部署层注入的最小 HR 只读接口捕获原员工 ID 和绑定依据，和原申请一起固定；五类申请落库只取该快照，不在后续同步时重新认领。接口由审批侧声明，HR 提供读取实现，不让审批直接写 HR 表。没有可核实的绑定也不能阻断普通审批。考勤查询用 `People.Days` 对应业务日期的任职核对原员工与部门。本人读取同时要求当前账号和员工绑定；管理员按当前组织及动作范围读取。人员解绑、改绑、跨组织或不能唯一确定历史归属时不把原记录转给新员工，交有权人员核对。无法证明历史映射时，不用姓名或工号猜测。

旧版 `attendance_requests` 的 `submission_key` 及 [BoundReceipts](../applications/approval/port/receipt.go) 是单独的来源依据。升级前盘点存量和在途数量，原版入口按固定版本工作。若在新版展示已能核实的旧单，用原回执实例及旧请求 ID 关联，标出“历史按日申请”，时间精度保持原值。不得同时从两个入口累加同一回执。无可靠指向的普通表单不自动转换成已通过假勤。

<a id="storage"></a>

## 6. PostgreSQL 数据模型

**考勤应用新增五张独立申请表、一张补卡时点表和三张配套表，共新增九张物理表，另扩展现有打卡记录表 `attendance_punches`。** 五类申请各自持有业务字段、员工、提交时间、审批核实状态和版本。统一台账是查询结果。单独建表后即可按类别直接对账，例如查加班申请只需读加班表，核对某次补卡则从补卡主单进入时点明细。

| 业务 | 独立申请表 | 每行代表 | 专属字段 |
| --- | --- | --- | --- |
| 请假 | `attendance_leave_requests` | 一次请假 | 假别键、原假别名、起止、申报时长和分片。实际返岗复用原销假表 |
| 加班 | `attendance_overtime_requests` | 一次加班申请 | 起止、申报时长、申报休息秒数、补偿方式 |
| 补卡 | `attendance_punch_correction_requests` | 一张补卡单 | 时点总数 1～6。六个时点仍是一张单 |
| 外出 | `attendance_outing_requests` | 一次外出申请 | 外出起止、地点、申请免卡标志 |
| 出差 | `attendance_business_trip_requests` | 一次出差申请 | 出差起止、目的地、行程引用，生效时按业务日期选取公司规则 |

| 明细及配套 | 粒度与职责 |
| --- | --- |
| `attendance_punch_correction_points` | 每个补卡时点一行，按主单外键关联 1～6 行。日期时间合为一列 |
| `attendance_punches`（扩展已有表） | 核实通过后按明细 ID 一对一写入打卡流水。来源代码 `correction`，中文“补卡”，英文“Punch correction” |
| `attendance_request_links` | 只分配全局申请 ID 并绑定原实例、模板及来源。用于跨表唯一性及统一撤销外键，不存各类申请内容或代替五张申请表 |
| `attendance_activity_revocations` | 每个被撤销的申请 ID 最多一行，作用于整个主单 |
| `attendance_manual_punches` | 每次人工登记一行，与申请、原卡独立 |

上述表归 `applications/attendance/migrations/00006_attendance_records.sql`，实施时按最大迁移号顺延。审批继续使用已有实例、回执、快照和同步能力。现有旧表 `attendance_requests` 保留用于旧版；设备、企微和补卡共用 `attendance_punches`，设备和企微原卡保留原关联和内容；已有 `attendance_leave_returns` 关联原请假来源。以下 SQL 供设计评审，未在业务库执行。

### 6.1 稳定来源与唯一性

```sql
CREATE TABLE IF NOT EXISTS attendance_request_links (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tenant_id text NOT NULL,
    organization_id bigint NOT NULL,
    instance_id text NOT NULL,
    template_version_id bigint NOT NULL,
    source_group text NOT NULL,
    kind text NOT NULL CHECK (kind IN ('leave','overtime','punch','outing','business_trip')),
    source_digest text NOT NULL,
    binding_basis text,
    input_zone text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, instance_id, source_group),
    UNIQUE (tenant_id, organization_id, id),
    UNIQUE (tenant_id, organization_id, id, kind),
    FOREIGN KEY (tenant_id, organization_id) REFERENCES identity_organizations(tenant_id,id)
);
```

- 普通时段类的 `source_group` 取 `field:<原控件键>`。新补卡模板固定为同一组 `punch-set`，六个控件键只进入明细表。已核实的旧单点补卡按原模板映射成一张主单和一条明细，重放时保持原来源键。来源身份不包含可变的同步序号、人员、日期、申请排序和本地状态。
- 分配主键后同事务插入唯一的分类行。各表用固定 kind 的 CHECK 和四列复合外键约束归属。相同 request_id 不能在两类申请表中同时成立。事务若未写入对应主行必须回滚。对账检查来源只有一张匹配主单，未匹配及多匹配均报错。
- `source_digest` 覆盖固定版本、申请人绑定、原字段和全部有效明细的规范化值。相同来源重复接入先比对摘要，原值不符时不删除重建。来源关联按租户通过审批 port 核验，不在审批应用中跨模块直接写考勤表。

### 6.2 五张申请业务表

共同字段在每张表中物理存在。所有时间点存 `timestamptz`，原始工作区时区存在来源关联中，原始本地值保留在不可变审批快照。时段为半开区间，申报总秒数与日分片二选一，日分片仅含日期和秒数。分片内容由已有审批契约核对。实际计薪、免卡、计工时由当日引擎计算，不能覆盖申报值。休息、地点、补偿方式等附加字段只有模板明确绑定且允许投影时才写，缺少来源应留空，不猜默认值。

`employee_id` 无法核实时允许空，保留原单待核查，无本人权限投影、无计算贡献。`verified_status / verified_revision / verified_at` 在首次完整核实前为空，完整核实后一起写入。审批 revision 与考勤本地 revision 分开，后者从 1 开始，影响状态的变更按预期版本推进。撤销状态从唯一撤销记录判定，避免覆盖审批决定。

```sql
-- 请假申请
CREATE TABLE IF NOT EXISTS attendance_leave_requests (
    request_id bigint PRIMARY KEY,
    tenant_id text NOT NULL,
    organization_id bigint NOT NULL,
    kind text NOT NULL CHECK (kind = 'leave'),
    employee_id bigint,
    applicant_id bigint NOT NULL,
    department_id bigint NOT NULL,
    submitted_at timestamptz NOT NULL,
    sync_status text NOT NULL,
    verified_status text,
    verified_revision bigint,
    verified_at timestamptz,
    revision bigint NOT NULL CHECK (revision > 0),
    starts_at timestamptz NOT NULL,
    ends_at timestamptz NOT NULL CHECK (ends_at > starts_at),
    unit text NOT NULL CHECK (unit IN ('hour','day')),
    submitted_seconds bigint,
    day_slices jsonb,
    channel_seconds bigint,
    CHECK ((submitted_seconds IS NOT NULL) <> (day_slices IS NOT NULL)),
    CHECK (day_slices IS NULL OR jsonb_typeof(day_slices) = 'array'),
    leave_key text NOT NULL,
    leave_label text NOT NULL,
    UNIQUE (tenant_id, organization_id, request_id),
    FOREIGN KEY (tenant_id, organization_id, request_id, kind)
        REFERENCES attendance_request_links(tenant_id, organization_id, id, kind),
    FOREIGN KEY (tenant_id, employee_id) REFERENCES hr_employees(tenant_id,id),
    FOREIGN KEY (tenant_id, applicant_id) REFERENCES iam_accounts(tenant_id,id)
);
CREATE INDEX IF NOT EXISTS attendance_leave_requests_staff
 ON attendance_leave_requests(tenant_id,organization_id,employee_id,starts_at,request_id);

-- 加班申请
CREATE TABLE IF NOT EXISTS attendance_overtime_requests (
    request_id bigint PRIMARY KEY,
    tenant_id text NOT NULL,
    organization_id bigint NOT NULL,
    kind text NOT NULL CHECK (kind = 'overtime'),
    employee_id bigint,
    applicant_id bigint NOT NULL,
    department_id bigint NOT NULL,
    submitted_at timestamptz NOT NULL,
    sync_status text NOT NULL,
    verified_status text,
    verified_revision bigint,
    verified_at timestamptz,
    revision bigint NOT NULL CHECK (revision > 0),
    starts_at timestamptz NOT NULL,
    ends_at timestamptz NOT NULL CHECK (ends_at > starts_at),
    unit text NOT NULL CHECK (unit IN ('hour','day')),
    submitted_seconds bigint,
    day_slices jsonb,
    channel_seconds bigint,
    CHECK ((submitted_seconds IS NOT NULL) <> (day_slices IS NOT NULL)),
    CHECK (day_slices IS NULL OR jsonb_typeof(day_slices) = 'array'),
    requested_break_seconds bigint CHECK (requested_break_seconds >= 0),
    compensation_method text,
    UNIQUE (tenant_id, organization_id, request_id),
    FOREIGN KEY (tenant_id, organization_id, request_id, kind)
        REFERENCES attendance_request_links(tenant_id, organization_id, id, kind),
    FOREIGN KEY (tenant_id, employee_id) REFERENCES hr_employees(tenant_id,id),
    FOREIGN KEY (tenant_id, applicant_id) REFERENCES iam_accounts(tenant_id,id)
);
CREATE INDEX IF NOT EXISTS attendance_overtime_requests_staff
 ON attendance_overtime_requests(tenant_id,organization_id,employee_id,starts_at,request_id);

-- 外出申请
CREATE TABLE IF NOT EXISTS attendance_outing_requests (
    request_id bigint PRIMARY KEY,
    tenant_id text NOT NULL,
    organization_id bigint NOT NULL,
    kind text NOT NULL CHECK (kind = 'outing'),
    employee_id bigint,
    applicant_id bigint NOT NULL,
    department_id bigint NOT NULL,
    submitted_at timestamptz NOT NULL,
    sync_status text NOT NULL,
    verified_status text,
    verified_revision bigint,
    verified_at timestamptz,
    revision bigint NOT NULL CHECK (revision > 0),
    starts_at timestamptz NOT NULL,
    ends_at timestamptz NOT NULL CHECK (ends_at > starts_at),
    unit text NOT NULL CHECK (unit IN ('hour','day')),
    submitted_seconds bigint,
    day_slices jsonb,
    channel_seconds bigint,
    CHECK ((submitted_seconds IS NOT NULL) <> (day_slices IS NOT NULL)),
    CHECK (day_slices IS NULL OR jsonb_typeof(day_slices) = 'array'),
    outing_location text,
    requested_exemption boolean,
    UNIQUE (tenant_id, organization_id, request_id),
    FOREIGN KEY (tenant_id, organization_id, request_id, kind)
        REFERENCES attendance_request_links(tenant_id, organization_id, id, kind),
    FOREIGN KEY (tenant_id, employee_id) REFERENCES hr_employees(tenant_id,id),
    FOREIGN KEY (tenant_id, applicant_id) REFERENCES iam_accounts(tenant_id,id)
);
CREATE INDEX IF NOT EXISTS attendance_outing_requests_staff
 ON attendance_outing_requests(tenant_id,organization_id,employee_id,starts_at,request_id);

-- 出差申请
CREATE TABLE IF NOT EXISTS attendance_business_trip_requests (
    request_id bigint PRIMARY KEY,
    tenant_id text NOT NULL,
    organization_id bigint NOT NULL,
    kind text NOT NULL CHECK (kind = 'business_trip'),
    employee_id bigint,
    applicant_id bigint NOT NULL,
    department_id bigint NOT NULL,
    submitted_at timestamptz NOT NULL,
    sync_status text NOT NULL,
    verified_status text,
    verified_revision bigint,
    verified_at timestamptz,
    revision bigint NOT NULL CHECK (revision > 0),
    starts_at timestamptz NOT NULL,
    ends_at timestamptz NOT NULL CHECK (ends_at > starts_at),
    unit text NOT NULL CHECK (unit IN ('hour','day')),
    submitted_seconds bigint,
    day_slices jsonb,
    channel_seconds bigint,
    CHECK ((submitted_seconds IS NOT NULL) <> (day_slices IS NOT NULL)),
    CHECK (day_slices IS NULL OR jsonb_typeof(day_slices) = 'array'),
    destination text,
    trip_reference text,
    UNIQUE (tenant_id, organization_id, request_id),
    FOREIGN KEY (tenant_id, organization_id, request_id, kind)
        REFERENCES attendance_request_links(tenant_id, organization_id, id, kind),
    FOREIGN KEY (tenant_id, employee_id) REFERENCES hr_employees(tenant_id,id),
    FOREIGN KEY (tenant_id, applicant_id) REFERENCES iam_accounts(tenant_id,id)
);
CREATE INDEX IF NOT EXISTS attendance_business_trip_requests_staff
 ON attendance_business_trip_requests(tenant_id,organization_id,employee_id,starts_at,request_id);

-- 补卡申请
CREATE TABLE IF NOT EXISTS attendance_punch_correction_requests (
    request_id bigint PRIMARY KEY,
    tenant_id text NOT NULL,
    organization_id bigint NOT NULL,
    kind text NOT NULL CHECK (kind = 'punch'),
    employee_id bigint,
    applicant_id bigint NOT NULL,
    department_id bigint NOT NULL,
    submitted_at timestamptz NOT NULL,
    sync_status text NOT NULL,
    verified_status text,
    verified_revision bigint,
    verified_at timestamptz,
    revision bigint NOT NULL CHECK (revision > 0),
    point_count smallint NOT NULL CHECK (point_count BETWEEN 1 AND 6),
    UNIQUE (tenant_id, organization_id, request_id),
    FOREIGN KEY (tenant_id, organization_id, request_id, kind)
        REFERENCES attendance_request_links(tenant_id, organization_id, id, kind),
    FOREIGN KEY (tenant_id, employee_id) REFERENCES hr_employees(tenant_id,id),
    FOREIGN KEY (tenant_id, applicant_id) REFERENCES iam_accounts(tenant_id,id)
);
CREATE INDEX IF NOT EXISTS attendance_punch_correction_requests_staff
 ON attendance_punch_correction_requests(tenant_id,organization_id,employee_id,submitted_at,request_id);
```

<a id="point-storage"></a>

### 6.3 补卡时点明细和整单约束

```sql
CREATE TABLE IF NOT EXISTS attendance_punch_correction_points (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tenant_id text NOT NULL,
    organization_id bigint NOT NULL,
    request_id bigint NOT NULL,
    slot smallint NOT NULL CHECK (slot BETWEEN 1 AND 6),
    field_key text NOT NULL,
    punched_at timestamptz NOT NULL,
    UNIQUE (tenant_id, organization_id, id),
    UNIQUE (tenant_id, organization_id, request_id, slot),
    UNIQUE (tenant_id, organization_id, request_id, field_key),
    FOREIGN KEY (tenant_id, organization_id, request_id)
        REFERENCES attendance_punch_correction_requests(tenant_id,organization_id,request_id)
);
CREATE INDEX IF NOT EXISTS attendance_correction_points_day
 ON attendance_punch_correction_points(tenant_id,organization_id,punched_at,request_id);
```

1. `slot` 是原模板位置，字段键稳定，不以列表排序当身份。可选位置允许空缺，实际录入多少点就插入多少行，不需要填满六个槽位。每一行只存一个完整的 `punched_at`，无方向列。禁止使用六个可空时间列、拼接字符串或仅存 JSON 数组替代明细。
2. 正式校验后，先写主单和 `point_count`，同一事务批量写入明细。数据库的槽位范围和唯一约束共同保证上限 6。提交前按来源锁定主单，断言明细行数等于 `point_count` 且为 1 至 6，数据库写入不全、日期时间无效、明细键重复或出现第七项均回滚整单。所有写入及历史任务复用同一逻辑。上限约束本身无法保证至少一条，不能只靠 CHECK。
3. 一个时点使用一个稳定的明细 ID，明细不设置审批状态、单点撤销状态或独立删除接口。撤销只在主单 ID 上写一次。本地生效判定统一关联主单与撤销表，明细不更新、不删。首次核实通过后从明细写入打卡流水，重放不能重新生成明细或流水。
4. `point_count` 记录原申请点数，撤销后仍为原值。页面分别显示“申请 6 个时点”和“有效 0 个时点”。时点来源均保留。与原始卡同一时刻的处理交给配对引擎，不以时间戳作为唯一键。

### 6.4 整单撤销与人工打卡

下列两表继续分开保存整单撤销审计和人工打卡。撤销外键指向全局申请 ID，无需客户端指定表名。

```sql
CREATE TABLE IF NOT EXISTS attendance_activity_revocations (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tenant_id text NOT NULL,
    organization_id bigint NOT NULL,
    employee_id bigint NOT NULL,
    request_id bigint NOT NULL,
    verified_revision bigint NOT NULL,
    basis text NOT NULL,
    affected_from date NOT NULL,
    affected_through date NOT NULL,
    note text,
    created_by bigint NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, organization_id, request_id),
    FOREIGN KEY (tenant_id, organization_id, request_id)
        REFERENCES attendance_request_links(tenant_id,organization_id,id),
    CHECK (affected_from <= affected_through),
    FOREIGN KEY (tenant_id, organization_id) REFERENCES identity_organizations(tenant_id,id),
    FOREIGN KEY (tenant_id, employee_id) REFERENCES hr_employees(tenant_id,id),
    FOREIGN KEY (tenant_id, created_by) REFERENCES iam_accounts(tenant_id,id)
);

CREATE INDEX IF NOT EXISTS attendance_revocations_period
 ON attendance_activity_revocations(tenant_id,organization_id,employee_id,affected_from);

CREATE TABLE IF NOT EXISTS attendance_manual_punches (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tenant_id text NOT NULL,
    organization_id bigint NOT NULL,
    employee_id bigint NOT NULL,
    punched_at timestamptz NOT NULL,
    input_zone text NOT NULL,
    note text,
    created_by bigint NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    revision bigint NOT NULL CHECK (revision > 0),
    revoked_by bigint,
    revoked_at timestamptz,
    revoke_note text,
    CHECK ((revoked_by IS NULL AND revoked_at IS NULL AND revoke_note IS NULL)
        OR (revoked_by IS NOT NULL AND revoked_at IS NOT NULL)),
    FOREIGN KEY (tenant_id, organization_id) REFERENCES identity_organizations(tenant_id,id),
    FOREIGN KEY (tenant_id, employee_id) REFERENCES hr_employees(tenant_id,id),
    FOREIGN KEY (tenant_id, created_by) REFERENCES iam_accounts(tenant_id,id),
    FOREIGN KEY (tenant_id, revoked_by) REFERENCES iam_accounts(tenant_id,id)
);

CREATE INDEX IF NOT EXISTS attendance_manual_punches_day
 ON attendance_manual_punches(tenant_id,organization_id,employee_id,punched_at,id);
```

- 整单撤销记录只追加。员工由原申请和可信绑定定位，不能作为多次撤销同一来源的依据。`affected_from / affected_through` 仅表示日期边界，准确影响日期从申请时段或全部明细计算。
- 人工卡仅允许一次从有效到已撤销的转换。撤销更新只能改 `revoked_by/revoked_at/revoke_note/revision`，保留录入人和原时刻。业务幂等由 Gateway 提供，不自设“同一秒禁止两张卡”的业务限制。
- 各申请表和人工卡均校验租户、组织、员工和历史归属。现有员工外键只验证同租户目标存在，不能替代组织范围检查。查询、计数、加锁和写入均应用服务端权限和 SQL 范围过滤。
- 九张表均在[考勤实体聚合](../applications/attendance/entity.go)分别声明相应实体及关联，按[实体约定](entity-model.md)区分业务、系统、状态与引用字段。补卡主单和明细为一对多，来源与分类主单一对一，撤销为零或一。验收同时核对主实体、关联 Entities、Reads/Writes 和实际 SQL。

<a id="post-punches"></a>

### 6.5 审批通过后直接写入打卡记录

**唯一写卡入口**为考勤侧 `attendance.activity.sync` 的核实通过分支。每条申请明细生成一条真实的 `attendance_punches` 流水，使用申请中的日期时间，写入时间只记入 `received_at`。写入不依赖打开页面、手工刷新或配置好班次。列表、手机日历和核算均消费这条流水。

| 时机 | 主单和申请明细 | 打卡记录 |
| --- | --- | --- |
| 草稿或预览 | 仅审批草稿 | 0 条 |
| 渠道已受理、尚未通过 | 1 张申请，N 个时点 | 0 条 |
| 首次完整核实通过且员工绑定可靠 | 1 张申请，N 个时点 | 同事务新增 N 条 `correction` 流水，全部标注“补卡” |
| 驳回、原单未通过即失效 | 保留原状态 | 0 条 |
| 同一原单重复同步或重放 | 复用原明细 ID | 每个明细始终只有一条流水 |
| 管理员整单撤销或原单已核实失效 | 整单失效 | 保留 N 条历史流水，退出有效集合，详情显示“补卡 · 已撤销”或“补卡 · 原单已失效” |

**存储变更。** [原表](../applications/attendance/migrations/00002_intake.sql)的来源限制及非空批次字段会阻止写入补卡。下列示意放在新增表及外键目标建立之后，实施时先核对现有约束名称、类型和旧数据。新迁移只在相应结构尚未升级时执行，利用当前 schema 的系统目录和约束定义判断，重启不能反复删建约束。原两种来源仍须满足原来的批次外键、非空条件和方向值域。补卡没有采集批次、设备信息和方向，不能伪造。

```sql
-- 一次升级的核心 DDL，实际迁移加 schema 检查和重入保护
ALTER TABLE attendance_punches
    ADD COLUMN correction_point_id bigint,
    ALTER COLUMN direction DROP NOT NULL,
    ALTER COLUMN batch_id DROP NOT NULL,
    ALTER COLUMN line_no DROP NOT NULL,
    ALTER COLUMN device_id DROP NOT NULL,
    ALTER COLUMN person_no DROP NOT NULL,
    ALTER COLUMN source_no DROP NOT NULL,
    DROP CONSTRAINT attendance_punches_source_check,
    ADD CONSTRAINT attendance_punches_origin_check CHECK (
      (source IN ('device','wecom') AND correction_point_id IS NULL
        AND direction IS NOT NULL AND batch_id IS NOT NULL AND line_no IS NOT NULL
        AND device_id IS NOT NULL AND person_no IS NOT NULL AND source_no IS NOT NULL)
      OR
      (source = 'correction' AND correction_point_id IS NOT NULL
        AND direction IS NULL AND batch_id IS NULL AND line_no IS NULL
        AND device_id IS NULL AND person_no IS NULL AND source_no IS NULL)
    ),
    ADD CONSTRAINT attendance_punches_correction_fk
      FOREIGN KEY (tenant_id, organization_id, correction_point_id)
      REFERENCES attendance_punch_correction_points(tenant_id, organization_id, id),
    ADD CONSTRAINT attendance_punches_correction_once
      UNIQUE (tenant_id, organization_id, correction_point_id);
```

**写入事务。** 组织锁、原单锁和主单版本校验完成后，从可信员工绑定及完整明细批量插入。来源值固定为 `correction`，保留原有 `source_key` 去重约束。补卡关联通过外键追溯，不复制申请事由、证明或账号信息。下例的参数依次为可信租户、组织、申请 ID。

```sql
INSERT INTO attendance_punches (
    tenant_id, organization_id, employee_id, punched_at,
    source, source_key, source_type, source_detail, correction_point_id
)
SELECT r.tenant_id, r.organization_id, r.employee_id, p.punched_at,
       'correction', 'correction:' || p.id::text, 'correction', '{}'::jsonb, p.id
FROM attendance_punch_correction_requests r
JOIN attendance_punch_correction_points p
  USING (tenant_id, organization_id, request_id)
WHERE r.tenant_id = $1 AND r.organization_id = $2 AND r.request_id = $3
  AND r.verified_status = 'approved' AND r.employee_id IS NOT NULL
  AND NOT EXISTS (
      SELECT 1 FROM attendance_activity_revocations v
      WHERE (v.tenant_id, v.organization_id, v.request_id)
          = (r.tenant_id, r.organization_id, r.request_id)
  )
ON CONFLICT (tenant_id, organization_id, correction_point_id) DO NOTHING
RETURNING id, correction_point_id;
```

- 重放时 `RETURNING` 可能为空。提交前逐点回查实际流水的员工、来源、原明细 ID 与时间，严格核对全部 N 个点。任一缺失或不符，回滚该次状态变化、写卡和成功事件，保留上次已提交结果。只重试本地入账。不得分六次调用用户新增人工卡能力。
- 有效卡查询对 `source='correction'` 经 `correction_point_id → request_id` 关联主单和整单撤销。条件为最近完整核实通过且无撤销记录。原卡不受该条件影响。已撤销补卡仍可追溯，正常卡数、缺卡判断和工时不再取它。设备、企微或另一张补卡单同一时刻的流水独立保留。
- [打卡实体](../applications/attendance/intake_entity.go)同步声明来源枚举、可空的导入字段和补卡明细关系。检查[批次写卡](../applications/attendance/intake_store.go)、[原始读卡](../applications/attendance/daily.go)、[日结果](../applications/attendance/result_facts.go)和[结算依据](../applications/attendance/port/settlement.go)的每条 SQL。原始来源专用查询显式限定 device/wecom。新查询对可空字段使用可空扫描类型，不向旧接口返回契约之外的来源。
- 录入端和补卡流水都不提供打卡方向。仅在现有引擎适配层将无方向值表示为 `unknown`，由[配对逻辑](../applications/attendance/engine/punches.go)按时间和工作窗口判断，不回填方向、不按槽位奇偶强行分配。无法确定时显示待复核。设备和企微已提供的真实采集属性保持不变。

<a id="api"></a>

## 7. 能力契约、权限和事务

### 7.1 候选能力清单

下面均拟为 `@1.0.0`，由[考勤 Entries](../applications/attendance/contract.go) 注册一次。读能力使用只读执行器和保密返回，三项用户写入使用原子 `ExecuteTx`。外部页面沿用 ApplicationRuntime → Gateway，不另开业务 HTTP 路由。

| 能力 | 访问方式 | 输入要点 | 输出或事件 |
| --- | --- | --- | --- |
| `attendance.activity.mine` | authenticated，本人 | filters、page、pageSize | 本人假勤列表 |
| `attendance.activity.mineGet` | authenticated，本人 | requestId | 本人原单及全部有效、已失效时点 |
| `attendance.activity.list` | authorized，read | 日期、员工、部门、类型、原单号、审批/本地状态 | 五表合并，按申请 ID 分页 |
| `attendance.activity.get` | authorized，read | requestId | 整单明细、影响日期、basis、撤销轨迹 |
| `attendance.activity.revoke` | authorized，review，独立授权 | requestId、basis、note?，无单点参数 | `attendance.activity.revoked` |
| `attendance.activity.sync` | system-only，OriginEvent，限可信后台 | instanceId、expectedSourceRevision、sourceDigest | 从审批 port 复核原单，写对应申请表和明细，补卡通过时直接批量写卡，变更时发布 `attendance.activity.synced` |
| `attendance.punchDay.list` | authorized，read | filters、page、pageSize | 按员工日分页及十个时间槽 |
| `attendance.punchDay.get` | authorized，read | employeeId、date、page、pageSize | 全来源明细及撤销状态，按卡分页 |
| `attendance.punchDay.mine` | authenticated，本人 | date、page、pageSize | 移动端当日打卡明细，服务端派生员工 |
| `attendance.manualPunch.people` | authorized，使用录入范围 | date、keyword、page、pageSize | 录入可选的员工 ID、姓名、工号、部门 |
| `attendance.manualPunch.create` | authorized，review，独立授权 | employeeId、punchedAt、note? | `attendance.manualPunch.created` |
| `attendance.manualPunch.revoke` | authorized，review，独立授权 | id、revision、note? | `attendance.manualPunch.revoked` |

`read/review` 为现有策略组后缀，授权点是具体能力全名。只有查看、工作台入口、提前返岗或审批模板权限的账号都不能新增或撤销。人员检索要求具备录入权限并受同一数据范围约束；若已有查询完全匹配则复用，不为了选人开放规则管理或全量 HR 档案权限。配置角色时组合必要的读取权限和对应操作权限，三项写入互不隐含。

`attendance.activity.sync` 为后台内部原子写，独立于三项用户操作，参照[审批同步能力](../applications/approval/sync.go)的系统身份、限定来源、单动作授权和私有上下文。按租户、原单、核实修订和来源摘要绑定任务，拒绝浏览器、Agent 或伪造参数直接调用。不能让提交者指定员工、申请类型、核实结果或生效状态。无变化的扫描不投递写任务。同事务内写来源、业务表、核实通过的补卡流水及事件，提交失败可按原幂等键重放。发现源版本变化时重新读取并以新版本排队。

- **本人**使用 [self](../applications/attendance/access.go) → `LinkedEmployee`，SQL 同时限制租户、组织、本人账号及员工。个人入口不接受外部指定的执行人或他人员工 ID。审批收件、抄送或部门负责人身份不授予代查本人记录的权利。
- **管理**沿用 `authorize(ctx, action)` 的完整组织范围，写入复用 [writeScope](../applications/attendance/policy.go) 的事务级组织锁。列表、总数、搜索、明细和直接 ID 请求独立检查。受限人员不能从总数、是否存在和错误文案探测越权记录。
- **调用来源**沿用 `TagPrivateContext` 和 Gateway 来源校验。该标签本身不能限定来源。结合 `AllowedOrigins`、[Runtime 调用](../foundation/system/applicationruntime/data.go) 的可信父调用及原始用户身份检查，既验证 Runtime 人工操作能成功，也要拒绝缺少可信父调用的越权请求。三项写操作按管理员明确交互设计，不额外开放 AI、自动化或机器凭据写入。风险确认与业务审批独立。备注、证明材料、申请原因、单号等敏感字段不进入通用日志、模型上下文和事件正文。支持表单助手时只允许经过授权的非敏感输入及回填，提交、撤销必须由人确认。

### 7.2 示例请求与结果

以下为合成数据。对象是能力 input，租户、操作者、权限范围及幂等键来自可信上下文或 Gateway 请求，不作为业务 input 自报。

```json
{
  "filters": [
    {"key":"date","condition":"gte","value":"2026-12-01"},
    {"key":"date","condition":"lte","value":"2026-12-31"},
    {"key":"keyword","condition":"contains","value":"E031"}
  ],
  "page":1,
  "pageSize":20
}
```

```json
{
  "items":[{
    "id":"307/2026-12-18","employeeId":307,"employeeNo":"E031",
    "displayName":"示例员工","department":"装配组","date":"2026-12-18",
    "punchCount":12,"overflowCount":2,
    "time01":"07:56:12","time02":"09:30:00","time03":"09:41:03",
    "time04":"11:58:22","time05":"12:55:00","time06":"14:05:08",
    "time07":"14:10:09","time08":"16:35:00","time09":"16:50:20",
    "time10":"18:02:01",
    "time01Source":"device","time02Source":"correction","time03Source":"device",
    "time04Source":"wecom","time05Source":"device","time06Source":"device",
    "time07Source":"device","time08Source":"manual","time09Source":"wecom",
    "time10Source":"correction"
  }],
  "page":1,"pageSize":20,"total":1
}
```

| 动作 | 输入示例 | 成功结果示例 |
| --- | --- | --- |
| 添加人工卡 | `{"employeeId":307,"punchedAt":"2026-12-18T18:32:09","note":"现场核对"}` | `{"id":"921","revision":1,"employeeId":307,"date":"2026-12-18","state":"active"}` |
| 撤销人工卡 | `{"id":"921","revision":1,"note":"录入时间有误"}` | `{"id":"921","revision":2,"employeeId":307,"date":"2026-12-18","state":"revoked"}` |
| 撤销假勤影响 | `{"requestId":"481","basis":"<整单详情返回的摘要>","note":"原申请有误"}` | `{"id":"95","requestId":"481","affectedDates":["2026-12-31","2027-01-01"],"revokedPointCount":6,"effect":"locally_revoked"}` |

列表沿用 `c.ListFilters` 白名单、`page>=1`、`pageSize=1..200`，参照[现有查询](../applications/attendance/lists.go)的默认页大小及日范围。扩展筛选器需分别解析枚举、人员、部门和时间，现有 `p.query` 对非 keyword 项按日期处理，不能把新枚举直接传进去。时段类假勤按查询窗口相交过滤，补卡以命中任一时点选出主单。跨月单按申请 ID 去重，员工日列表总数以员工和日期的不同组合计算。

**台账 SQL。** 指定类型只读对应申请表。“全部”用五条显式列投影的 `UNION ALL`，每支先按租户、组织、授权员工和日期筛选，统一排序 `submitted_at DESC, request_id DESC` 后再计数和分页。补卡使用以下条件筛选主单，不能直接关联所有明细后分页，也不能仅以最早和最晚时点推断中间日期有卡。

```sql
-- $1 租户，$2 组织，$3 经授权的员工集合，$4/$5 业务日查询窗口的起止时刻
SELECT r.request_id, r.submitted_at, r.point_count, r.verified_status
FROM attendance_punch_correction_requests r
WHERE r.tenant_id = $1 AND r.organization_id = $2
  AND r.employee_id = ANY($3::bigint[])
  AND EXISTS (
      SELECT 1 FROM attendance_punch_correction_points p
      WHERE (p.tenant_id,p.organization_id,p.request_id)
          = (r.tenant_id,r.organization_id,r.request_id)
        AND p.punched_at >= $4 AND p.punched_at < $5
  );
```

详情及撤销重新按授权主单加载所有时点，不能沿用列表日期筛选。返回 `points[]` 中每项含 `pointId / slot / punchedAt`，入账后可关联 `punchId`，`punchedAt` 为带时区偏移的完整时间。员工日与工时查询才按目标窗口裁剪时点。

### 7.3 撤销并发控制

1. 详情的 `basis` 覆盖租户、组织、员工、申请 ID、来源、模板版本、核实修订、业务决定、原始值摘要、已有销假和撤销状态。补卡还包含按 slot 排序的全部明细 ID、字段键、完整日期时间，不能只摘要当前页的某一天。该值用于乐观并发，不授予权限。
2. 写入先走 Gateway 权限、来源与幂等校验。事务内取得组织锁，再按统一次序锁定员工、审批原实例、考勤来源关联和相应分类主行。通过审批 port 重读原实例，验证已核实通过且落库版本一致。补卡按主单取齐 1 至 6 条明细和原始员工绑定，复核 basis。与后台同步和关账遵循相同锁序，禁止在 TxExecutor 内调 Gateway。
3. 撤销假勤时按 `(tenant_id, organization_id, request_id)` 插入一条撤销记录。补卡整单只发一个成功事件，拒绝 `pointId`、`slot`、`fieldKey` 或日期子集撤销。并发重复操作只允许一次成功。撤销人工卡使用下面的条件更新。零行时只在已授权范围内区分对象不存在、已撤销和版本变化。
4. 业务写与成功事件在同一事务。事件仅含对象 ID、版本、必要的非敏感范围标识。事件发布、读取刷新和月报计算各自可观察，写入成功不能声称月结已经完成。

```sql
UPDATE attendance_manual_punches
   SET revoked_by = $5, revoked_at = now(), revoke_note = $6,
       revision = revision + 1
 WHERE tenant_id = $1 AND organization_id = $2
   AND id = $3 AND revision = $4 AND revoked_at IS NULL
RETURNING id, revision, employee_id, punched_at;
```

三项写操作要求 `tenant+operation+key` 幂等。同一提交重试复用原键，改输入生成新键。相同请求回放沿用原回执，不能重复记卡或发事件。写入结果不明先核验回执及列表，禁止盲目换键重发。旧版本冲突提示刷新，错误使用项目的 `forbidden / not_found / conflict / unavailable` 及字段级可本地化原因，不回传数据库错误或渠道原文。

<a id="punches"></a>

## 8. 每日打卡页面与人工卡算法

### 8.1 查询粒度与十列显示

建议按工作区自然日、员工分组。采用两个不同的数据集合。

- **展示集合**读取 `attendance_punches` 中的设备卡、企微卡、已写入的补卡和 `attendance_manual_punches` 中的人工卡。表格时间旁、当天明细和移动端日历均将 `correction` 标注为“补卡”。已撤销的历史仍可查；有效次数为零时保留有历史的员工日。完全无卡时仍可从页头添加人工卡。
- **计算集合**以同一批有效证据作为时间配对输入。沿用 [pairCards](../applications/attendance/engine/punches.go) 对相同时刻去重、方向已知优先、方向冲突待复核的约定。原始来源行不合并删除。展示次数按有效来源记录计，详情可显示哪些时点合并参与了计算。

| 员工 | 日期 | 次数 | 打卡 1 | 打卡 2 | 打卡 3 | … | 打卡 10 | 更多 |
| --- | --- | ---: | --- | --- | --- | --- | --- | --- |
| 示例甲 | 12-18 | 2 | 08:45:12 | 18:02:15【补卡】 | — | … | — | 查看全部 |
| 示例乙 | 12-18 | 12 | 07:56:12 | 09:30:00【补卡】 | 09:41:03 | … | 18:02:01【补卡】 | 另有 2 次 |
| 示例丙 | 12-18 | 0 | — | — | — | … | — | 查看已撤销 |

实现步骤如下。

1. 使用服务端工作区时区，把含首尾日期的查询转换为 `[首日零点,末日次日零点)`。日期推进使用自然日加一，不能把相邻两次零点写死为相差 86400 秒。SQL 先按 `timestamptz` 范围过滤以利用索引，显示时转换为同一时区。
2. 在一致读视图中按权限读取已落库的打卡和人工卡。通过补卡来源外键查询有效性，不能再把申请明细追加为另一组卡。视图行统一为 `{employeeId, instant, localDate, source, sourceId, active}`。`sourceId` 取实际打卡或人工卡的主键，补卡可追溯 `requestId` 和 `pointId`。
3. 首先应用部门、人员、日期等筛选，再按 `(employeeId, localDate)` 分组，按日期倒序、工号和员工 ID 升序稳定分页。每组按实际时刻升序、来源代码、稳定来源键排序。每页只对选中的员工日读取详情所需字段；同一天多条记录不可被底层单卡分页拆开。
4. 输出 `time01…time10`，格式 `HH:mm:ss`，同槽位附 `time01Source…time10Source`，按来源在时间旁渲染本地化标记。来源字段不增加可见列。补卡显示如“09:30:00【补卡】”，不得只靠颜色或悬停提示。空槽位不显示来源。超出 10 次按 `overflowCount = max(punchCount - 10, 0)` 提示，明细中的第 11 次及后续补卡同样标注。
5. 批量按两张表取得员工日分组键和计数，合并后分页，按当页键取前十次。禁止对原流水先 LIMIT 10 再求总数或计算工时。人员历史范围通过 HR 只读投影批量限定。列表不加载整月 `Measure/Settle`，核算依旧使用全部有效记录。

```text
for each employeeDay in authorizedPage:
    active = stableSort(allSourceRows(employeeDay).where(active))
    punchCount = len(active)
    slots = active[0:min(10, punchCount)]
    overflowCount = max(0, punchCount - 10)
    render(slots, punchCount, overflowCount)
```

上述伪代码表达结果语义，数据按页批量加载。查询计划验收比对整月多人、跨月、多来源同日、末页不足一页及全部撤销五组数据，记录 SQL 次数、执行计划及总数，不以第一页结果推断全量性能。

### 8.2 添加人工打卡

1. 从页头或某日行操作进入。选择员工、完整打卡日期时间。提交精确到秒，展示工作区时区。行内打开时预填员工和日期，服务端仍按所选业务日验证人员映射。无考勤规则、当天无设备卡时仍可登记事实。
2. 服务端根据可信时区解析本地时间，拒绝不存在的时刻或无法确定的歧义，返回可修正的字段提示。保存 `punched_at` 及本次输入时区。不得沿用客户端系统时区或静默改成当前时间。人工卡的特殊日期限制、补录次数、必填事由不从审批补卡限额推导。
3. 权限、范围、幂等验证通过后写一行，`revision=1`。不伪造设备、批次、企业微信流水号、审批单、到齐确认或打卡定位。新增成功后重新请求该日列表、明细和相关考勤结果。
4. 人工卡详情展示来源、录入时间、操作人及状态。仅对有效人工卡展示“撤销人工打卡”。原卡无此按钮，审批补卡显示原单关联和假勤侧处理路径。后端写能力只按人工卡表和授权范围定位，拒绝用任意来源标识跨表操作。

**示例。** 员工只有 09:00 上班卡，管理员录入 18:00 下班卡。设备随后补传同一时刻的下班卡，详情显示两个来源，配对只使用一次 18:00。撤销人工卡后，设备卡仍在，不能直接写死为“下班缺卡”。若撤销后确实没有下班卡，则由原规则重新判断缺卡和待办。

<a id="compute"></a>

## 9. 考勤计算、出差配置与关账

### 9.1 共用证据处理

将“来源记录 → 当前有效证据”封装为考勤模块内部纯计算及参数化读取函数，复用于打卡页、日结果、月报、异议、关账和离职结算。无需为时间裁剪、排序、来源过滤分别注册 Capability。

```text
打卡记录表（设备、企微、已生效补卡） + 有效人工卡 → 当日和相邻日取卡、配对
请假、加班、外出和出差表 → 排除本地撤销及原单失效 → 应用销假、日分片和日历 → 有效时段
两路合并 → engine.Measure → 对整月 engine.Settle → 日明细、月报、确认版本、关账差异
```

- 在 [workEvidence / attach](../applications/attendance/result_facts.go) 中用实际打卡表的 `correction` 来源填充补卡集合，一张卡在原卡集合与补卡集合中只能出现一次。将有效卡和人工卡纳入当日及相邻日配对。移除同一来源的 `addFact(punch)` 二次组卡路径。按申请查询时仍可查主单及明细。
- 受影响日期按全部明细实际落日求不同值，每个日期向前向后各扩一天复核跨夜配对，再合并涉及的自然月。事件中仅放申请 ID 和版本，由服务端读取全量明细；失效后也能定位原时点。只在 1 日和 31 日补卡时，15 日筛选不能查到该单。撤销前的查询范围不能限制重算范围。
- 保留当前销假 `source_key` 算法，即员工、实例和字段共同生成的既有摘要。先排除本地整单撤销，再按最早有效 `end_time` 截短请假。新撤销表以实例和控件定位，不要重算或改写旧 `attendance_leave_returns` 的键。
- 在 `connectOutings` 之前剔除无效外出。连续外出单被撤销后可能改变后续各天是否免卡，重算原有和变更后的连续段直到断开，不能只刷新原单日期。跨夜卡至少复核前后各一天，跨月段触达的每个月分别重算。
- 保留[计算引擎](../applications/attendance/engine/measure.go)对工作窗口、休息、节假日、请假和重叠工时的处理。撤销一张单只撤掉该单的输入，重新求并集与交集，禁止从日结果简单扣减申报分钟。实际打卡不因加班单撤销而消失。
- [来源完整性](../applications/attendance/hrm.go)仍由两路批次和现有到齐证据确定。人工卡、补卡审批、假勤撤销均不标记设备数据已齐，避免用补录掩盖同步故障。
- [旧月结分支](../applications/attendance/period.go)仍可能通过 `loadDays` 调用[旧检查器](../applications/attendance/engine/check.go)。该检查器不能直接处理无方向卡，实施时应复用统一的配对结果，无法判定时保留待核实状态。原固定申请只在无同源已写入卡时使用原处理路径。确认旧版查询不会把已撤销补卡作为原卡计入，再开放写入。

### 9.2 出差按公司规则

在 [schedulePolicy](../applications/attendance/work_policy.go) 和相应的 `attendance_policies.config` 增加出差打卡配置，随作用域、生效日期和修订保存。沿用已生效规则选择顺序，个人优先，其次部门和岗位组合、岗位、部门、组织；先匹配薪制及业务日。工作区本地保存的上下班规则不自动转为核算规则。

**候选配置**为 `tripPunchMode`，建议包含以下两项，具体公司取值由规则维护人选择。未设置时不可推定哪一项生效。

| 候选值 | 打卡和缺卡 | 工时 |
| --- | --- | --- |
| `required` | 保留出差记录，按适用规则要求打卡 | 由真实有效卡段及其他独立有效依据计算 |
| `exempt` | 批准范围与应打卡时段重合部分免卡，未覆盖时段仍按规则 | 免卡与计入工作时长分开。若公司确认出差可认定工作，仅将核准范围与规定工作窗口的交集合入工作证据，并去重、扣休息、排除请假 |

建议将“免卡是否计工作”作为显式的独立规则语义。若只免卡，扩展 `engine.WorkInput` 的免卡检查区间，仅影响缺卡及迟早检查，不能直接写入 `ExemptWork` 产生工时。无配置、规则无法定位或自由打卡无法确定覆盖窗口时显示待核对，保留申请事实；不默认为全天免卡、整日出勤或加班。仅影响存在相关出差记录的日期。

规则读写应同步 [输入输出契约](../applications/attendance/result_contract.go)、[设置表单](../applications/attendance/runtime_policy.go)、实体字段和中英文标签。若新增字段会改变既有固定输入或结果，发布新能力版本并固定新 Provider/Action，保留老版本含义。旧客户端修订不能清空新版已有的出差配置。具体出差核算属于带日期和范围的业务规则，应用级连接等专属配置才由 `plugin.yaml` 在应用管理中声明。

### 9.3 月报、离职结算与并发

| 场景 | 技术处理 |
| --- | --- |
| 未关账 | 变更提交后失效人员日、打卡明细、假勤详情、相关月报缓存。继续按完整月份而非当前分页结果核算，保留确认前的试算结果可追溯 |
| 员工已确认 | 复用 [report / previousResults](../applications/attendance/result_report.go) 的按日差异和 basis 比对。影响实际结果才要求重新确认。仅同步时间变化、刷新和重放不应制造差额 |
| 已试算未关账 | [closePeriod](../applications/attendance/period.go) 在同一组织锁内按期次版本和最新摘要复核，过期试算返回冲突并要求重算，不允许用旧快照关账 |
| 已关账 | 保留原已关账快照和员工当时确认依据，单列受影响日期、前后值和差额。不自动重开或改写工资。已有确认缺失时须用对应关账快照取证，不能把实时计算值当历史值 |
| 离职结算 | [SettlementBasis](../applications/attendance/port/settlement.go) 与 [离职结算](../applications/hr/departure_settlement_basis.go) 一并使用有效打卡 ID、人工卡版本、撤销依据及有效时段。补卡仅计入已写入且仍有效的打卡流水，不再从审批或明细重复取卡。保留 HR 可独立部署时的边界和反向取锁冲突处理 |

结算摘要统一按来源键排序，使用稳定的业务值，排除查询时刻、同步尝试次数和无业务变化的刷新修订。新版计算前后对照节假日、事假抵扣、周六额度和跨薪制分段。日明细已经变化但汇总碰巧相同的情况也要比对日级依据。

**关账后录入政策需单列确认。** 现有提前返岗与政策生效日的关账校验并不相同。已确认的本地撤销应保留原关账结果和更正差异。是否允许直接补录已关账日期的人工卡，需按企业关账制度决定。技术上按动作分别处理。允许时追加证据并保留差额，禁止时写事务内调用 `openDate`，返回明确的已关账原因。不得因工程便利静默选定企业政策。

<a id="rollout"></a>

## 10. 开发拆分、迁移和发布

### 10.1 文件与依赖顺序

| 顺序 | 模块与主要修改位置 | 交付及退出条件 |
| --- | --- | --- |
| 1 | 审批 `apply_submit.go`、`apply_values.go` 的 datetime 分支、模板版本绑定、`sync_worker.go`、`port/attendance.go`、Web 与移动补卡表单 | 已受理原单和最近核实值可读。新模板端到端验证一单 1～6 个完整日期时间，单次预览、提交和回读 |
| 2 | 考勤 `migrations/`、`plugin.go`、`contract.go`、`entity.go`，建议增加 `activity_sync.go`、`activity.go`、`punch_correction.go`、`manual_punch.go`、`punch_day.go` | 五类主表独立记录。后台同步与三项用户操作授权分离。主单、明细、通过后的补卡流水、撤销、事件均有原子写与重放测试 |
| 3 | 考勤 `result_facts.go`、`result_data.go`、`daily.go`、`result_report.go`、`period.go`、`port/settlement.go`、`engine/` | 日、月、旧月结、离职结算均使用正确证据。跨天、十列溢出、销假及关账差额对照人工样本通过 |
| 4 | 考勤 `work_policy.go`、`result_contract.go`、`runtime_policy.go` | 出差跟随生效规则，未配置可识别，旧规则不被静默改写 |
| 5 | 考勤 `plugin.go`、`plugin.yaml`、`runtime_*.go`、`menu_positions.go`、Web 考勤插件与路由、移动首页和路由 | 建议新候选 `attendance@1.3.0`，实际版本以实施时未占用的下一版本为准。PC 两张管理表和移动个人页按身份可达，旧版回归通过 |
| 6 | 中英文资源、能力覆盖清单、部署模板、生成的契约及[集成测试](../tests/integration/attendance_approval_results_test.go) | 实体、版本、权限、错误文案、部署装配和隔离库验证通过后，按授权分租户发布 |

### 10.2 数据库和存量

1. **执行点。** [审批 Start](../applications/approval/plugin.go) 和 [考勤 Start](../applications/attendance/plugin.go) 分别嵌入本应用全部 SQL，按文件名顺序在事务中取得 schema 级应用锁并重放。空库和存量库走相同入口。迁移必须可重入，校验已存在表的约束和类型。应用安装、Runtime 版本切换、生成和 `migrate` 均不能代替这两个启动步骤。
2. **初始化。** 先建表和索引，再启用新写入路径。审批 [sqlc 输入](../applications/approval/sqlc.yaml) 覆盖本应用 migrations 和 query。考勤已有 pgx 查询风格可沿用。逐项核对 `SchemaSource`、实体加载、审批生成查询及部署依赖，不向内核迁移添加业务表。
3. **历史分类入账。** 由考勤应用通过审批 port 按租户、组织、原实例游标分批读取历史受理单，复用同一同步能力。按不可变模板版本和控件路由到五张申请表。可核实的旧单点补卡写一张主单及一行明细；多时点按原实例分组。第 17 版已授权的时间字段按单时点处理，不按方向筛除。历史补写按原单及明细 ID 对账，先排除已写入或已撤销的单。对照已扫描来源数、五表各自单数、补卡明细数、未映射、待核查及失败数。只在原核实状态可靠时初始化核实值，重跑不能覆盖更新的线上修订及本地撤销。历史处理需另行授权。
4. **切换对账。** 同一组人员和月份对照旧计算与新计算，逐项解释新增出差、模板不可映射和撤销造成的差异。已核实旧来源缺行、重复、串人、未解释的工时差异不得作为零处理。先完成来源核对再切换读取，不能因新表暂空而清空旧结果。
5. **候选和回退。** 新候选保留已发布 1.0.0、1.1.0 和 1.2.0 及其准确插件依赖。复核 [HR、审批、企微版本锁定](../applications/attendance/plugin.yaml) 及旧模板固定引用。定制租户先审查三方合并差异。菜单发布、数据库上线、模板发布、授予管理员动作和真实企微联调分别授权。回退界面不删除新增数据。若老计算版本不识别人工卡或本地撤销，不得直接回退计算并覆盖已确认月报，需先保留有效过滤能力或暂停受影响的结算。

### 10.3 验证命令与证据

以下为**后续功能开发**的验收清单，不代表本设计稿已执行功能上线。按项目固定工具链运行，在生成前核对产物范围与底座写入授权。

```powershell
go test ./applications/attendance/... ./applications/approval/... ./applications/wecom/... ./applications/hr ./deployment -count=1
./horizon-cli check-entities
./horizon-cli check-capability-coverage --json
./horizon-cli generate
./horizon-cli check-generated
pnpm --filter @baseline/mobile test
pnpm --filter @baseline/mobile typecheck
./horizon-cli test-security
./horizon-cli ci-fast
./horizon-cli check-change-scope
```

Web 按 [测试矩阵](testing.md) 对考勤协议、路由、权限及 i18n 跑定向 Vitest、类型和文案校验。隔离 PostgreSQL 分别验证空库、存量升级、重启、事务回滚、并发和越权；`test-security` 已包含集成。浏览器 E2E 默认暂停，真实企微仅在明确授权的测试企业操作。若生成涉及 `foundation/`，事前单独确认，不手改生成物。不得把静态目录检查写作租户上线验证。

<a id="tests"></a>

## 11. 验收用例与业务样本

### 11.1 必须通过的功能矩阵

| 编号 | 数据与操作 | 预期结果 |
| --- | --- | --- |
| UI-01 | 同一员工从 PC 菜单、搜索、收藏、历史页签及直接路径打开个人页，手机再访问 | PC 均不挂载本人页或发起本人 Provider。手机仅本人数据。没有审批入口时仍可单独访问已授权考勤 |
| UI-02 | 只有管理查看权限、只有录入权限、只有撤销权限、切换身份后重用旧弹窗 | 菜单、按钮、直接能力调用分别核对。无权动作拒绝，旧身份缓存不泄露数据 |
| AP-01 | 五类结构化单分别待批、通过、驳回 | 台账可查，只有通过且符合规则的证据参与核算。无手工新增假勤、审批中撤回和员工撤销入口 |
| AP-02 | 已确认映射的第 17 版和新版各提交一个完整日期时间 | 两种模板均不要求方向。受理时零打卡，核实通过后各写一条标有“补卡”的记录，无设备批次或企微写入 |
| AP-03 | 通过后手动刷新，依次得到 pending、partial、failed、synced | 原有效影响不闪断。相同业务序号的完整修复可生效，不重复生成申请 |
| RV-01 | 管理员撤销已通过的请假，原单再次同步为 approved | 原审批仍显示已通过，本地显示已撤销。无二次审批，无企微写请求，重复刷新不得恢复 |
| RV-02 | 对审批中、驳回、已撤销或他组织原单直接构造撤销请求 | 拒绝，数据库、审计成功事件和月报不产生伪变更 |
| RV-03 | 两名管理员同时撤同一来源，另模拟同幂等键重放与过期 basis | 库内仅一条撤销和一组成功事件。重放返回原回执，其他过期操作提示刷新 |
| RV-04 | 同日重叠两张外出单，撤销其中一张；另撤销跨月连续外出中间一单 | 保留另一单的覆盖，重新判断后续连续天数和跨月日期，不按整日清零 |
| RV-05 | 请假 09:00–12:00，10:00 返岗，再撤销原请假 | 返岗后保留 09:00–10:00。整单撤销后不计请假，保留销假历史，未打卡时间不自动变为工作 |
| PC-01 | 同一人同日分别 0、1、9、10、11、12 次，多员工多页 | 10 列上限，11 次显示另有 1 次，12 次显示另有 2 次。总数按员工日，最后一张卡参与配对。无卡可添加 |
| PC-02 | 人工录入后设备补传同一时刻，再撤销人工卡 | 展示两个来源，工时只计一次。撤销只影响人工卡，原卡仍在。来源未齐时仍待同步 |
| PC-03 | 页面连续点击、响应丢失后重试、同名员工、曾经离职、无登录账号员工 | 不重复写入，按稳定员工 ID 和业务日期任职定位。管理员可为范围内无账号员工登记，不能伪造申请人 |
| PC-04 | 人工卡 12 月 31 日 22:00 上班，1 月 1 日 02:00 下班，匹配跨夜工作规则 | 两个自然日分别可查。在无扣休且窗口覆盖时，测试样本两日各 120 分钟。撤销一端后两个月都更新 |
| TR-01 | 相同出差时段分别命中需打卡、免卡、未配置及中途切换规则 | 每个业务日取正确版本，不把免卡自动折成一整天。未配置有可见提示 |
| OT-01 | 休息日批准 19:00–21:00，仅有 19:10–20:40 有效打卡，规则按交集认定 | 申报 120 分钟，实际认定 90 分钟。撤销后保留打卡，按剩余证据复核加班 |
| CL-01 | 员工确认后更正、试算后更正、关账后撤销 | 依次核对重新确认、旧试算冲突、原封账值不变及差额可查，离职结算依据同步失效 |
| SEC-01 | 跨租户、同租户不同组织、原申请人改绑、收件人、旧链接、直接接口、非人工调用 | 列表、总数、详情、选人和写入均按授权隔离，不返回敏感资料或把旧单归给新人员 |
| DB-01 | 迁移执行两次、历史任务中断、投影写失败、Outbox 写失败 | 不重复建单，能从游标续跑。业务写及事件同时提交或回滚，失败能定位到原记录 |
| DB-02 | 同一员工分别申请请假、加班、补卡、外出、出差各一次，重复投递并模拟乱序 | 五张申请表各一行，五条稳定来源关联。待批即可查，后续状态在原行推进，驳回、撤销和重放均不删单或重复建单 |
| DB-03 | 同一来源改投另一类别，模拟插入第 4 条补卡明细失败再重试 | 跨表错误关联被复合外键拒绝。失败后无半张主单、残留明细或成功事件；重试仅产生一个完整主单 |
| MP-01 | 分别提交 0、1、3、6、7 个时点，构造仅含日期或仅含时间的请求 | 正式预览和提交接受 1～6 个完整值，拒绝 0、7 和残缺值。草稿可暂存；一个时点对应一个日期时间控件 |
| MP-02 | 一次选择第 5.2 节六个跨年时点，改第六项后使用旧预览号重提 | 旧预览拒绝。新预览只列完整日期时间，无方向。一次正式审批、1 张主单、6 条明细。核实通过后写 6 条标注“补卡”的流水，两个日期各 3 条 |
| MP-03 | 补卡只包含月初和月末两个时点，用月中、月末分别筛选 | 月中无命中，月末只返回一个主单，详情保留月初点。明细数量不放大列表总数 |
| MP-04 | 从 1 月结果撤销跨年六点单，尝试传单点 ID、重复撤销和审批状态重放 | 单点请求拒绝。正常撤销一次产生一条审计，两个自然月全部六点同时失效，明细仍在，其他单据与同一时刻原卡不受影响 |
| MP-05 | 已有 7 张有效卡的员工日再获批同日 6 个补卡时点 | 有效来源 13 条，列表展示 10 列并提示另有 3 次，详情 13 条。撤销后回到 7 条，所有核算均读取完整集合 |
| MP-06 | 模拟在第 4 条补卡流水处写入失败，随后恢复并重复投递同一核实结果 | 同一事务回滚，打卡表不留前 3 条。重试后恰好 6 条且逐条关联原明细，重复投递不增加行数，不能把申请明细再算一次 |
| MP-07 | 补卡和设备卡时刻相同，分别从 PC 时间列、溢出详情、移动日历和月报核对，再整单撤销 | 补卡旁明确显示“补卡”，原卡来源保持不变，工时不重复。撤销后保留补卡历史，原卡仍然有效 |
| MP-08 | 尝试写无批次设备卡、伪造方向的补卡、错误组织明细或同一明细第二张卡 | 原始来源约束和补卡来源约束均生效，不能跨组织挂接，旧版原卡接口不返回新增来源 |

既有测试可从[工时边界](../applications/attendance/engine/measure_test.go)、[跨月外出与补卡](../applications/attendance/result_projection_test.go)、[原申请绑定](../tests/integration/attendance_request_test.go)、[销假与封账差额](../tests/integration/attendance_approval_results_test.go)扩展。新增集成用例必须通过真实 Gateway 和模拟企微验证批准后本地撤销、刷新重放和零外部撤销请求；不能只改一行审批状态 SQL 就视为链路通过。

### 11.2 评审时只需补齐的制度参数

| 参数 | 为什么影响结果 | 文档采用的处理 |
| --- | --- | --- |
| 出差免卡时，是否及如何折算工作时长 | 影响迟早、出勤、月报工时和抵扣 | 公司规则显式选择，免卡检查与计工时分开测试 |
| 已关账日期是否接受新人工卡 | 影响历史更正入口 | 关账快照始终保留，按制度确定允许追加差额或明确拒绝 |
| 历史补卡补写范围 | 第 17 版已有完整日期时间，可按已核准的版本和字段键识别 | 明确历史起止日期及已关账范围，逐单对账，避免重复补写 |

以上参数不改变已明确的权限决定。员工不能自行撤销审批，管理员不能手工创建假勤，考勤管理员依据各自的独立授权直接撤销本地考勤影响、添加或撤销人工卡。整项开发完成的判据是每次操作均可从原始来源追到日结果、月报和更正记录，并能证明未修改企微原单及设备流水。
