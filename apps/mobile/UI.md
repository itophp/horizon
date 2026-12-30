# Horizon 移动端组件与交互规范

移动入口在 `apps/mobile`。首页负责找到应用和常用入口，个人中心负责账户与偏好，审批负责处理和发起申请。业务页面沿用 ApplicationRuntime 的路由、权限、数据和动作。页面只在用户能执行对应操作时提供入口。

## 从用户操作选择组件

| 场景                       | 组件                                                                                                       | 打开后如何操作                                                                               |
| -------------------------- | ---------------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------------- |
| 偏好设置、入口列表         | [MobileList、MobileCell](src/ui/list.tsx)                                                                  | 一行一个入口或控件。设置项的图标、文字和末端控件都能点。链接保留原有路由行为。               |
| 邮箱或手机号等短选项       | [SegmentedChoice](src/ui/segmented-choice.tsx)                                                             | 在当前面板内直接切换。保留原生表单的字段名和提交值。                                         |
| 语言、模板、草稿、审批单选 | [ChoiceSelect](src/ui/choice-select.tsx)                                                                   | 整行可选，右侧勾选当前值。点选即回填并关闭。纯文字选项超过 8 项时显示搜索框。                |
| 日期、日期时间             | [MobileDatePicker](src/ui/date-picker.tsx)                                                                 | 年月日三列，有时间时增加时分两列。滚动、点选和“现在”只改临时值。“确定”回填，“清除”直接清空。 |
| 姓名、账号或部门搜索       | [MobileSearch](src/ui/search.tsx)、[MobileOption](src/ui/option.tsx)                                       | 搜索固定在列表上方。输入法组词时等待输入完成。单选用对勾，多选用圆形勾选标记。               |
| 审批人、抄送人             | [DirectoryReference](src/approval/directory-reference.tsx)、[PeoplePicker](src/approval/people-picker.tsx) | 直接进入当前范围的人员列表。抄送可跨搜索勾选，顶部显示人数和可移除的临时项，底部一次确认。   |
| 验证、找回密码、确认抄送   | [MobileEditor](src/ui/editor.tsx)                                                                          | 保持标题、说明、表单和原有确认动作在同一层。提交中的禁用状态和关闭策略由调用方控制。         |

## 结构与反馈

- 选择面板使用 [MobilePanel](src/ui/panel.tsx) 和 shadcn Sheet。短列表随内容增高，人员目录使用 `full`，滚轮使用 `picker`。一次操作只打开一层面板。列表区域独立滚动，标题和操作保持可见。
- 单选立即生效。需要确认的操作以打开时的值开始，取消、轻触遮罩或按 Escape 时丢弃未确认的选择。没有选择时禁用“确认添加”。用户关闭后回到原来的位置。
- 申请页按事项、流程、抄送分组。短值与字段名同行，长文本和明细可换行。附件直接唤起系统文件选择器。底部固定「存草稿」「提交」。允许保存未填完的草稿。点一次提交，按需保存、校验当前版本的审批路径并发单，全程沿用 Runtime 授权。
- 缺项时保持提交按钮可点，用 [Toast](src/ui/toast.tsx) 明确提示字段、明细行或审批步骤，并定位到对应位置。操作期间锁定表单，出错时保留输入。重复提示重新计时，通知不拦截触摸。
- 远程搜索区分查询中、无结果、无权限、已选对象失效和请求失败。失败提供重试。目录选项来自当前会话和业务上下文授权的查询，提交稳定 ID。模板预设和已确认抄送人保留原有不可删除规则。
- 列表项有按压、已选、禁用和键盘焦点反馈。滚轮支持上下方向键、Page Up、Page Down、Home、End。搜索框有独立清空入口。新增文字和无障碍名称同步维护 [简体中文](src/locales/zh-CN.json) 和 [英文](src/locales/en.json)。

## 尺寸与主题

共用尺寸见 [mobile-ui.css](src/styles/mobile-ui.css)，外壳颜色与安全区见 [mobile-navigation.css](src/styles/mobile-navigation.css)。列表使用最小高度，长内容可以撑高。浅色和深色共用语义色。

| 用途                           | 取值                                                                                           |
| ------------------------------ | ---------------------------------------------------------------------------------------------- |
| 可点区域、每格滚轮高度         | 44 px                                                                                          |
| 列表行、底部编辑操作           | 至少 56 px、50 px                                                                              |
| 正文和输入、面板标题、辅助信息 | 16 px、18 px、13–14 px                                                                         |
| 内容间距、左右边距             | 12 px、至少 18 px，避开屏幕安全区                                                              |
| 输入框、分组、面板顶部圆角     | 14 px、20 px、28 px                                                                            |
| 应用与面板宽度                 | 占满可用宽度，最大 520 px，居中                                                                |
| 面板高度                       | 常规列表最大 86dvh 和 680 px 中的较小值，人员列表最高 720 px。短屏缩小间距并减少滚轮可见行数。 |

透明折射用于导航和悬浮操作区。信息密集的面板使用接近实色的背景，选中态同时提供形状或文字变化。面板底部预留系统手势区，尊重减少动态效果偏好。

## 接入与验证

移动页面按触控场景选用 `src/ui` 中的控件，沿用 PC 端的业务逻辑，无需适配 Web 页面组件。已有审批字段的导入映射见[移动构建配置](vite.config.ts)，审批字段转换放在 `src/approval`。保留原有凭据、校验、授权、目录来源及动作回调。日期按工作区时区取当前值，提交的本地时间保持 `YYYY-MM-DDTHH:mm`，纯日期保持 `YYYY-MM-DD`。

新增控件时检查 320 px、390 px、横屏短高度、键盘弹出、长名称、中英文和深浅色。在 [组件测试](src/ui/choice-select.test.tsx) 中验证触控与焦点，在 [Runtime 表单测试](src/approval-runtime.test.tsx) 中验证真实组件挂载和评估参数，在 [登录测试](src/login.test.tsx) 中验证认证流程。

交互设计参考 Ant Design Mobile 的 [Popup](https://mobile.ant.design/zh/components/popup/)、[Picker](https://mobile.ant.design/zh/components/picker/)、[CheckList](https://mobile.ant.design/zh/components/check-list/) 和 [Form](https://mobile.ant.design/zh/components/form/)。
