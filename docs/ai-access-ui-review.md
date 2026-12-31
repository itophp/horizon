# 前端入口与 AI 操作差异清单

> 此文保留整改前审查证据。八项决定、当前目录和复验方法见[同权整改记录](ai-access-review.md)。

本表核对主分支 `a269929` 的 Web 代码，以及人事分支 `77c2ed7` 的 Web 和移动端代码。**每一项均待用户确认。** 理由栏记录代码注释或现有行为能解释的作用，未见明确依据时标明待核实。历史实现、组件默认值和测试都不能作为例外授权。

判断同权时要追到同一租户、账号、有效身份和授权下实际执行的业务能力。控件隐藏、缺少页面工具、只能生成草稿和服务端拒绝会造成相似体验，处理方式各不相同。下表为静态核查，未验证特定租户的生效配置、授权或实际模型选择。服务端发现与执行见[平台审查](ai-access-platform-review.md)，整体处理按[同权验收](development-rules.md#人与-ai-同权验收)。

## 工作台、普通助手与页面工具

| 编号与入口 | 已观察到的条件和影响 | 理由及待确认事项 | 代码依据 |
| --- | --- | --- | --- |
| UI-01 工作台与浮窗 | 两者都检查 `assistant:use`。浮窗另按助手开关决定显示，并要求模型配置和 Agent 已启用才能发送。能在业务页执行某动作的人可能没有对话入口。 | 开关控制服务可用性。须区分入口未启用、模型未就绪与业务无权，逐项核对额外门槛。 | [工作台](../apps/web/src/features/ai/page.tsx#L73)、[浮窗状态](../apps/web/src/features/assistant/provider.tsx#L110)、[发送条件](../apps/web/src/features/assistant/widget.tsx#L100) |
| UI-02 自动化页面 | 任务列表、任务详情、运行详情均先要求 `assistant:use`，再分别检查对应的业务读取权限。只有读取权限时也会被页面拒绝。 | 同一页面组复用 AI 入口。只读任务记录是否还需助手权限，代码未说明。 | [页面准入](../apps/web/src/features/ai/automation-view.tsx#L36) |
| UI-03 页面连接 | WebMCP 对分析、AI 用量、账号安全、IAM 治理、知识详情、应用管理与设计、首页、能力详情、编排、自动化、文档下载、登录及部分示例路由关闭连接。未匹配路由也关闭。 | 认证和安全页面有避免暴露交互信息的需求。其他页面逐项关闭的原因待核实。这只反映页面桥接，Gateway 能力另查。 | [Runtime 覆盖](../apps/web/src/lib/webmcp/routes.ts#L4)、[独立路由](../apps/web/src/lib/webmcp/routes.ts#L41)、[当前页判定](../apps/web/src/features/webmcp/provider.tsx#L310) |
| UI-04 页面导航与工具 | 仅注册当前权限可用的工具。导航目录和跳转仅接受已连接、无路径参数的路由。执行前重验工具名和 Schema。用户能手动打开的动态详情页可能不能直接由页面导航工具跳转。 | 重验防止切页或撤权后复用旧工具。是否应支持经授权的参数化跳转需要单独确认。 | [注册与导航](../apps/web/src/features/webmcp/provider.tsx#L232)、[执行前核对](../apps/web/src/features/assistant/provider.tsx#L278) |
| UI-05 浮窗页面工具数量 | 每轮会话初始清单仅取页面注册表前 40 项。排序靠后的工具不会出现在此次页面清单里。 | 控制模型收到的页面工具规模。上限和截取顺序的依据待核实，不应据此断言业务能力不可用。 | [工具清单](../apps/web/src/features/assistant/provider.tsx#L174) |
| UI-06 浮窗轮数与结果 | 单次发送最多 13 轮。页面工具文本截到 8,000 个字符，续传序列化后超过 12,000 则返回 `result_too_large`。长链可能中断，长结果可能不完整。 | 控制循环和传输大小。需分别核对轮数、截断及是否能让用户察觉结果不完整。 | [上限](../apps/web/src/features/assistant/provider.tsx#L67)、[循环与续传](../apps/web/src/features/assistant/provider.tsx#L235)、[文本处理](../apps/web/src/features/assistant/provider.tsx#L383) |
| UI-07 确认卡与安全输入 | 浮窗只展示本次返回的审批 ID 对应的卡片。服务端要求安全输入时，由用户在确认表单单独提交。收到待确认回执不表示动作已完成。 | 关联原申请并避免将凭据交给模型。核对额外风险确认是否只针对 AI，保留原业务审批、审批人和敏感字段保护。 | [浮窗确认](../apps/web/src/features/assistant/secure-approvals.tsx#L59)、[安全输入](../apps/web/src/features/ai/secure-approval.tsx#L15) |

## 表单、设计和数字员工

| 编号与入口 | 已观察到的条件和影响 | 理由及待确认事项 | 代码依据 |
| --- | --- | --- | --- |
| UI-08 Runtime 表单 | 仅在已绑定建议动作、非只读的新建或编辑表单中显示。编辑需有效记录，输入字段须可见，目标字段须能找到。只发送声明的草稿字段，只回填声明的目标字段。 | 绑定实际记录和表单授权。需要逐表核查遗漏的合法字段，避免把建议字段范围当作 AI 可执行动作范围。 | [显示条件](../apps/web/src/features/application-runtime/protocol/admin-workbench.tsx#L2972)、[草稿输入](../apps/web/src/features/application-runtime/protocol/admin-workbench.tsx#L3187) |
| UI-09 表单采纳 | 目标值均通过当前字段校验且生成期间未变化时自动回填，否则显示建议，禁用项不能采纳。回填只更新表单值。 | 防止覆盖用户并行编辑。用户要求办理业务时，另验普通助手能否经同一能力执行和取得回执。 | [采纳判断](../apps/web/src/features/application-runtime/protocol/ai-form-assistant.tsx#L155)、[更新表单](../apps/web/src/features/application-runtime/protocol/admin-workbench.tsx#L3230) |
| UI-10 AI 附件 | 共用输入控件只接受 PNG、JPG、JPEG、WebP、DOCX、XLSX、PDF，文件名最多 255 个字符，文件须非空且不超过 2 MiB。表单有专用草稿字段时禁用附件。 | 约束解析和传输。普通业务表单可能支持不同格式或更大文件，需按场景核对差异和必要性。 | [格式及大小](../apps/web/src/components/shared/ai-composer.tsx#L13)、[表单附件](../apps/web/src/features/application-runtime/protocol/admin-workbench.tsx#L3189) |
| UI-11 邮件起草 | 收件人、抄送和主题只填空字段，正文通过编辑器插入。起草控件不直接发送。 | 防止覆盖收件人与主题。发送操作应核对独立发送能力及原有审批。 | [起草字段与采纳](../apps/web/src/features/application-runtime/protocol/mail-compose-assistant.tsx#L10) |
| UI-12 AI 列设置 | 仅编辑 AI 列且服务端返回 `canSuggest` 时提供建议。目标仅含名称、输出类型、提示词和标签，选择 Agent 和保存另行操作。 | 建议辅助编辑，避免替换执行 Agent。若需要 AI 完成配置，核对配置保存能力与版本权限。 | [入口](../apps/web/src/features/application-runtime/protocol/table-columns.tsx#L843)、[回填范围](../apps/web/src/features/application-runtime/protocol/table-column-assistant.tsx#L16) |
| UI-13 首页布局 | 助手已就绪、已配置且存在可用组件时才能提议。编辑中不接受新提议，提议形成预览，需另行应用。 | 防止覆盖旧草稿或误用不同修订。提议和布局保存需要分别核验。 | [建议开关](../apps/web/src/features/home/layout-suggestion.tsx#L24)、[预览与保存](../apps/web/src/features/home/dashboard.tsx#L44) |
| UI-14 应用设计 | 普通 AI 生成要求提议权限、`assistant:use` 和工作流执行权。受控生成另查编译、回执、契约、读取、预览、校验、创建或检查与提议等权限，视发布状态查差异权限。可进入设计页仍可能无法使用生成。 | 设计流程涉及多个实际动作和修订。逐项核实每个前置权限是否为本次操作必需，保留发布审批。 | [设计入口](../apps/web/src/features/application-runtime/design-page.tsx#L43)、[受控流程](../apps/web/src/features/application-runtime/design-request.tsx#L48) |
| UI-15 数字员工启用与运行 | 启用要求启用、运行及 `assistant:use`。列表的试运行和手动运行还查运行详情权限。暂停、移除走各自写权限。 | 运行依赖模型，结果页需要详情。需分开确认启动任务与查看详情是否必须捆绑。 | [权限组合](../apps/web/src/features/digitalemployees/workspace-api.ts#L19)、[行操作](../apps/web/src/features/digitalemployees/columns.tsx#L41)、[确认时重验](../apps/web/src/features/digitalemployees/launch.tsx#L42) |
| UI-16 数字员工快速发布 Agent | 快捷入口从授权工具目录中再排除写动作和 `digitalEmployee.*`，使用明确选择的工具、服务端数量上限和 5 次迭代。不能从此处为新 Agent 配置写动作。 | 该入口用于配置读取来源。逐项确认排除范围与迭代数。完整 Agent 发布、岗位动作约束和后台可执行性需分别检查。 | [工具筛选与发布参数](../apps/web/src/features/digitalemployees/publish.tsx#L71) |
| UI-17 模型交互明细 | 数字员工查看原始模型交互需运行详情、`assistant:use`、`ai.usage.list` 与 `ai.usage.get`。团队轨迹相关入口也检查助手与用量权限。 | 区分业务结果与可能含敏感内容的模型记录。需核对仅查看记录为何仍需助手使用权。 | [数字员工](../apps/web/src/features/digitalemployees/workspace-api.ts#L27)、[团队轨迹](../apps/web/src/features/ai/team-trace.tsx#L31) |

## 人事分支的 Web 和移动入口

以下路径相对人事分支 `77c2ed7` 根目录。该分支包含主分支没有的页面，不能从主分支文件是否存在推断部署状态。

| 编号与入口 | 已观察到的条件和影响 | 理由及待确认事项 | 分支代码依据 |
| --- | --- | --- | --- |
| UI-18 移动端外壳 | 提供首页、个人页和日常审批路由，未发现独立 AI 工作台、全局浮窗或 WebMCP 页面桥接。审批页仍能提供局部 AI 功能。 | 移动菜单按已开放场景裁剪。此处是入口覆盖差异，需要单独核对服务端权限。 | `apps/mobile/src/router.tsx:30–54`、`apps/mobile/src/destinations.ts:4–26`、`apps/mobile/vite.config.ts:34–37` |
| UI-19 审批建议、说明与摘要 | 审批页要求非只读状态、已开放对应事件和 `assistant:use`。模板建议与说明还须具有对应模板动作权限。 | 区分助手使用与审批操作。逐项核对仅获取说明或建议为何需要相应门槛。 | `apps/web/src/features/approval/runtime-actions.tsx:44–47,148–150`、`apps/web/src/features/approval/forms.tsx:87–92` |
| UI-20 申请表回填 | Web 与移动端均先校验候选模板版本，用户点击后只补缺失字段，排除文件和图片。提交遵循原有预检、提交和审批流程。 | 避免覆盖申请内容或捏造附件引用。核对用户明确要求提交时能否通过已有能力执行，审批流程须保留。 | `apps/web/src/features/approval/apply.tsx:354–374,416–462`、`apps/mobile/src/approval/apply.tsx:183,292–312,466–516` |
| UI-21 项目需求工作台 | “AI 辅助”按本地中文词表生成可编辑的步骤、对象、页面和字段。采纳后修改当前文档。该建议函数没有调用模型或项目写能力。 | 提供本地草稿。需确认是否继续以“AI”呈现，不能据此推断普通助手有无项目写权限。 | `apps/web/src/features/projects/requirements/studio/labels.ts:113`、`apps/web/src/features/projects/requirements/studio/suggest.ts:1–31`、`apps/web/src/features/projects/requirements/studio/assistant.tsx:47–52,159–170` |

## 确认和验证

每项可按编号记录保留、调整或移除的决定，以及适用入口、业务依据与影响。确认某项不自动批准其他项。核查差异时先以同一身份完成人工操作，再让 AI 检索、加载和调用同一业务能力，对照结果与字段范围。涉及审批时检查待批、驳回和通过后的业务状态。撤权后复用旧工具应被拒绝。页面控件测试、真实入口集成测试与在线租户验证分别记录。
