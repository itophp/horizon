# 上下班规则字段对照与测试样例

[返回第一层实施计划](attendance-rule-editor-plan.md)

本附表用于开发前设计和后续测试。接口依据为企微[管理打卡规则](https://developer.work.weixin.qq.com/document/path/98041)的字段表和错误说明，辅以[企业规则读取](https://developer.work.weixin.qq.com/document/path/93384)、[员工当日规则读取](https://developer.work.weixin.qq.com/document/path/90263)。这些资料用于确定本地规则能表达什么。本期不生成远端请求、不持有企业凭据、不运行企微接口。

## 1. 对照方式

- 按本次核对的管理文档，`group` 表中有 **33 条一级路径、132 条下级路径，共 165 条显式字段路径**。计数包含容器、旧项和远端标识。文档用同一结构简写的分支不重复计数，实施和测试仍须覆盖每个具体分支。
- 下表第二列以 `group` 为根，子项省略这一前缀。第三列列出直接子项，数组按元素理解。例如 `checkindate.checkintime` 下的 `work_sec` 对应每一工作日组里每一时段的上班时刻。
- 按业务含义建类型。每个路径都要有处理结论，区分本地输入、由页面值换算、引用待映射、旧项停用及远端专用。不能依据表里存在某个键就增加一个输入框。
- `groupid` 是企微端标识，第一层使用本地独立 ID。`flex_time` 是旧字段，不用于新增。`access_token`、`effective_now` 和 `clear_field` 属于接口调用参数，均不进入本地编辑模型。规则使用 `ot_info_v2`，不能从读取文档中的 `ot_info` 猜填新版参数。

## 2. 字段索引

| 对应项 | 所属对象 | 对应字段 |
| --- | --- | --- |
| 标识与规则类型 | `group` | `groupid`、`grouptype`、`groupname` |
| 对象与汇报 | `group` | `range`、`white_users`、`reporterinfo` |
| 打卡日与时间 | `group` | `checkindate`、`schedulelist`、`spe_workdays`、`spe_offdays`、`sync_holidays`、`allow_checkin_offworkday` |
| 自由工时与交替 | `group` | `span_day_time`、`standard_work_duration`、`checkin_method_type`、`offwork_interval_time` |
| 设备与地点 | `group` | `type`、`wifimac_infos`、`loc_infos`、`option_out_range`、`sync_out_checkin` |
| 图片与识别 | `group` | `need_photo`、`note_can_use_local_pic`、`use_face_detect`、`open_face_live_detect` |
| 补卡申请和审批 | `group` | `allow_apply_offworkday`、`allow_apply_bk_cnt`、`allow_apply_bk_day_limit`、`buka_limit_next_month`、`buka_remind`、`buka_restriction`、`open_sp_checkin` |
| 加班 | `group` | `ot_info_v2` |
| 固定工作日组、时段及两类弹性。flex_time 只作旧字段识别 | `checkindate` | `workdays`、`checkintime`、`flex_time`、`allow_flex`、`flex_on_duty_time`、`flex_off_duty_time`、`max_allow_arrive_early`、`max_allow_arrive_late`、`late_rule` |
| 固定班起止、提醒、可打卡窗口、休息、免卡 | `checkindate.checkintime` | `time_id`、`work_sec`、`off_work_sec`、`remind_work_sec`、`remind_off_work_sec`、`allow_rest`、`rest_begin_time`、`rest_end_time`、`earliest_work_sec`、`latest_work_sec`、`earliest_off_work_sec`、`latest_off_work_sec`、`no_need_checkon`、`no_need_checkoff`、`rest_times` |
| 多段休息区间 | `checkindate.checkintime.rest_times` | `rest_begin_time`、`rest_end_time` |
| 晚走次日可晚到开关、单档及分档 | `checkindate.late_rule` | `offwork_after_time`、`onwork_flex_time`、`allow_offwork_after_time`、`timerules` |
| 阶梯晚走与次日宽限 | `checkindate.late_rule.timerules` | `offwork_after_time`、`onwork_flex_time` |
| 是否启用及两周工作日 | `checkindate.biweekly` | `enable_weekday_recurrence`、`odd_workdays`、`even_workdays` |
| 指定工作日期、备注与时段 | `spe_workdays` | `timestamp`、`notes`、`checkintime`、`type`、`begtime`、`endtime` |
| 指定工作日的独立班点及提醒 | `spe_workdays.checkintime` | `time_id`、`work_sec`、`off_work_sec`、`remind_work_sec`、`remind_off_work_sec` |
| 免打卡日期及备注 | `spe_offdays` | `timestamp`、`notes`、`type`、`begtime`、`endtime` |
| Wi-Fi 展示名称和路由器地址 | `wifimac_infos` | `wifiname`、`wifimac` |
| 位置坐标、名称、详情、半径 | `loc_infos` | `lat`、`lng`、`loc_title`、`loc_detail`、`distance` |
| 打卡部门、成员、标签 | `range` | `party_id`、`userid`、`tagid` |
| 汇报对象集合 | `reporterinfo` | `reporters` |
| 成员或标签引用 | `reporterinfo.reporters` | `userid`、`tagid` |
| 班次标识、名称、时段、弹性及晚走 | `schedulelist` | `schedule_id`、`schedule_name`、`time_section`、`allow_flex`、`flex_on_duty_time`、`flex_off_duty_time`、`late_rule`、`max_allow_arrive_early`、`max_allow_arrive_late` |
| 每班起止、提醒、可打卡窗口、休息、免卡 | `schedulelist.time_section` | `time_id`、`work_sec`、`off_work_sec`、`remind_work_sec`、`remind_off_work_sec`、`allow_rest`、`rest_begin_time`、`rest_end_time`、`earliest_work_sec`、`latest_work_sec`、`earliest_off_work_sec`、`latest_off_work_sec`、`no_need_checkon`、`no_need_checkoff`、`rest_times` |
| 班次多段休息区间 | `schedulelist.time_section.rest_times` | `rest_begin_time`、`rest_end_time` |
| 班次晚走次日可晚到开关、单档及分档 | `schedulelist.late_rule` | `offwork_after_time`、`onwork_flex_time`、`allow_offwork_after_time`、`timerules` |
| 班次阶梯晚走与次日宽限 | `schedulelist.late_rule.timerules` | `offwork_after_time`、`onwork_flex_time` |
| 三类日分别设置，加班计量共用 | `ot_info_v2` | `workdayconf`、`restdayconf`、`holidayconf` |
| 计算方式、适用时段、扣休和结转 | `ot_info_v2.workdayconf` | `allow_ot`、`type`、`apply`、`checkin`、`applycheckin`、`ot_trans_enable`、`ot_trans_type`、`vacation`、`ot_time_range` |
| 按审批计算的扣休 | `ot_info_v2.workdayconf.apply` | `restinfo` |
| 不扣、指定时段、按累计时长三种 | `ot_info_v2.workdayconf.apply.restinfo` | `type`、`fix_time_rule_list`、`cal_ottime_rule` |
| 逐个扣休区间 | `ot_info_v2.workdayconf.apply.restinfo.fix_time_rule_list` | `fix_time_begin_sec`、`fix_time_end_sec` |
| 累计时长的扣休阶梯 | `ot_info_v2.workdayconf.apply.restinfo.cal_ottime_rule` | `items` |
| 门槛与对应扣除时长 | `ot_info_v2.workdayconf.apply.restinfo.cal_ottime_rule.items` | `ot_time`、`rest_time` |
| 按打卡计算的起算、最短、最长和扣休 | `ot_info_v2.workdayconf.checkin` | `ot_time_start`、`ot_time_min`、`ot_time_max`、`restinfo` |
| 审批与打卡交集的扣休 | `ot_info_v2.workdayconf.applycheckin` | `restinfo` |
| 调休比例与关联假勤 | `ot_info_v2.workdayconf.vacation` | `trans_ratio`、`sync_vacation` |
| 单位、天时折算、方向、精度与步长 | `ot_info_v2.time_unit_config` | `ot_time_unit`、`perday_duration_secs`、`rounding_method`、`rounding_precision`、`step_size` |
| 补卡提醒开关、日期与月份 | `buka_remind` | `open_remind`、`buka_remind_day`、`buka_remind_month` |

**复用关系。** 三类日的 `workdayconf`、`restdayconf`、`holidayconf` 分别实例化计算配置，各自保存、各自切换。每种计算依据下的 `restinfo` 复用扣休结构。共用实现不共用状态。自由模式使用 `checkindate.workdays` 描述星期，不提交固定班点。排班使用 `schedulelist` 描述可选班次，实际某人某日安排哪个班另存，参考[获取人员排班](https://developer.work.weixin.qq.com/document/path/93380)与[为人员排班](https://developer.work.weixin.qq.com/document/path/93385)的区分。

## 3. 页面值与接口语义

| 页面操作 | 本地表示与换算样例 | 需避免的错误 |
| --- | --- | --- |
| 选择固定、按排班、自由 | `grouptype` 分别为 1、2、3 | 把打卡方式的 `type` 当成规则类型，或在排班中携带固定工作日组 |
| 选择工作日、双周模式 | 周日为 0，周一至六为 1 至 6。以 2024-01-01 所在周为第一周，按连续周数区分奇偶周 | 按每月第一个周一重新开始，按年重置，或把星期日存为 7 |
| 当日 09:00 上班，提前 10 分钟提醒 | 当天上班为 32400 秒，提醒为 31800 秒。保留用户选择的提醒相对关系供重算 | 把提醒记录为 600 秒，或把修改上班时间前的绝对提醒直接复用 |
| 晚班 16:00 至次日 00:00 | 从当日零点起为 57600 和 86400 秒。可打卡到次日 03:59 对应 100740 秒 | 取模后把次日误作当天，或以浏览器时区替代规则时区 |
| 允许迟到 10 分钟，或允许晚到晚走 20 分钟 | 前者对应 `flex_on_duty_time` 为 600 秒，后者对应 `max_allow_arrive_late` 为 1200 秒。两组互斥 | 用过时的毫秒字段或一个宽限分钟数压缩两种语义 |
| 设定自由工时与换日 | 不限为 -1，1.5 小时为 5400 秒，24 小时为 86400 秒。05:00 换日为 18000 秒 | 将不限、零、未填混为一项，或对工作时长应用换日上限 |
| 特殊日期 | 0 为单日，1 为含两端的区间，2 为从起始日期每两周重复。以规则时区的自然日记录，按对应边界生成零点时间戳的测试值 | 把本地日期按 UTC 零点换算、用固定秒数推跨夏令时日期，或漏掉区间最后一天 |
| 位置及半径 | 按 GCJ-02 坐标约定保留百万分之一度整数，半径为米。经度 113.123456 对应 113123456 | 把不同坐标系的经纬度直接混用、交换经纬度、再次乘一百万 |
| 打卡方式与范围外处理 | 手机、设备、组合分别存语义。范围外异常、正常外勤、禁止分别对应 `option_out_range` 的 0、1、2 | 将设备枚举与外勤选项混用，忽略审批打卡例外 |
| 选择交替方式 | 多组、单组、仅记录依次为 0、1、2。默认样本的 5 分钟打卡间隔为 300 秒 | 在固定工作时段套用仅休息日的交替设置，或给固定和排班启用仅记录 |
| 备注仅允许拍照 | 选中时 `note_can_use_local_pic` 为 false | 直接按复选框的同向值保存 |
| 加班依据和扣休 | 交集、打卡、审批分别对应 0、1、2。扣休另用 0 无、1 固定休息时段、2 时长阶梯。适用时段另有全天、班前和班后 | 将三个不同的枚举合并，或在单一依据下混入其他依据的参数 |
| 调休 1.5 倍或加班费 | 调休和费用为 1、2。调休比例以百分数计，1.5 倍为 150 | 把比例 150 当作工时或工资直接入账 |
| 小时、天与取整 | 单位小时为 2、天为 3。四舍五入、向上、向下分别为 1、2、3。1 天折 8 小时为 28800 秒；以天为单位按半天取整时步长为 43200 秒 | 用 8 小时的一半替代半天步长，或把精度 0 当成未填 |
| 限制补卡类型 | 低四位为缺卡、迟到、早退、其他异常。置 1 表示关闭。只禁迟到为 2，四类都允许为 0 | 使用反向掩码，或凭空定义「正常」的第五位 |
| 补卡时限与截止 | 时限 1 表示当天，2 表示当日及前一天。不限和不设截止按对应项的 -1 语义。次月 5 日截止指当天 00:00 起不可再补上月 | 把当天算成往前一天，按 24 小时滚动或将截止日算到当天结束 |
| 补卡提醒 | 区分是否开启、当月 0 或次月 1、日期。关闭后不让旧日期参与当前配置 | 因为月份取值为 0 而遗漏当月，或把提醒日当作截止日 |

## 4. 校验设计与边界用例

下面列的是开发和测试依据，区分页面业务规则与远端调用限制。明确的类型、单位和组合约束进入本地模型及保存校验。仅对发往企微的请求有意义的限制留作对照，不为本地保存强加远端前置条件。若实页与接口冲突，按第 5 节处理。

| 校验点 | 依据和边界测试 |
| --- | --- |
| 名称和人员 | 规则名称必填，接口上限 40 字符。打卡范围至少一种有效对象。人员、部门、标签分别去重核对，不能自动选全员。未明确的跨规则重叠处理需核对先后顺序与提示，不能自动从其他组移除 |
| 工作日组和班次 | 固定 1–7 个组，每组按适用周次校验星期。排班最多 50 个班次，含 ID 为 0 且无时段的休息班和至少一个工作班。班次名及对应 ID 唯一。班次名称不超过 40 字符 |
| 工作时段 | 每个有效工作组或工作班 1–4 段。时段 ID 为 1 至 99998 的整数，按适用作用域唯一。时间整分钟，起止有序，单段跨度大于 1 分钟且小于 24 小时。不同工作段和对应打卡窗口不得重叠。覆盖当日、跨夜和次日上限 |
| 打卡窗口 | 上班和下班分别有最早、最晚两项及提醒。对照班点验证上下限、次日标识、相邻时段交叉。排班首段最早打卡相对上班不可提前超过 4 小时，不能套用到固定班的 04:00 示例 |
| 休息段 | 开启休息才填对应区间。休息须位于工作时段内、有序且互不交叉。多组休息最多 5 组。首组单独表达与数组表达不能重复计入。测试空组、边界重合和扣除后剩余工时 |
| 弹性与晚走 | 弹性两套数值互斥，按 5 分钟步进、上限 360 分钟。晚走和次日宽限按 15 分钟步进、上限 600 分钟。启用分档时按分档优先的语义处理，不同时叠加单档 |
| 自由规则 | 时长为不限或 1 至 24 小时，步长 0.5 小时。换日时间为 0 至 86340 的整分钟秒数。上下班间隔按 5 分钟递增，接口上限 1435 分钟。测试 00:00、23:59、24:00 三个换日输入 |
| 日期例外 | 仅固定可配特殊工作日且需时段。免卡日不能含班点。接口列有未来日期、最多 366 项和区间不超过一年的要求。特殊工作日备注上限 40 字节。验证新增、重开旧日期、跨闰年、交叠及中文多字节边界 |
| 定位和 Wi-Fi | 手机方式检查范围。经纬度按实际有效范围，名称和详细地址各最多 40 字符。允许半径为 100 至 1000 米每 100 米一级，另有 1500、2000、2500、3000 米。按接口核对各列表 500 项上限和 MAC 去重。纯设备见第 5 节 |
| 加班时限和扣休 | 三类日独立。按打卡计算时，起算、最短、最长各上限 720 分钟，最短小于最长。扣休指定区间 1–10 项，整分钟、不重叠；时长阶梯 1–5 档，门槛递增、按 15 分钟校验，扣除不超过对应门槛且不超过 360 分钟 |
| 加班单位和换算 | 四舍五入保留 0 或 1 位。以小时计向上步长为 0.5 或 1 小时，向下另可选 2、3、4 小时。以天计向上、向下均可选半天或一天。每天折算 1–24 小时，步长 0.1 小时。调休比例上限 3000% |
| 补卡设置 | 仅开启时提交适用参数。接口时限上限 180 天、月次数上限 99、次月截止可选 1–28 日。提醒当月 15–30 日、次月 1–26 日。测试关闭、无限制、边界、月末与周末展示。不得把接口接受的零值擅自加进下拉选项 |

## 5. 需要单独取证的差异

| 项目 | 已知差异 | 本地设计与核实办法 |
| --- | --- | --- |
| 晚走次日可晚到 | 页面把它单列，文档存在弹性前置条件，两条错误说明对时长大小关系不一致 | 观察未开弹性时能否选中及两组不同大小关系的提示。保留独立配置，不猜测约束方向 |
| 纯考勤机 | 方式枚举的参数表与错误说明分别出现 2 和 1，地点与 Wi-Fi 非空要求也须核实 | 按真实设备种类和页面选择保存，不硬编码未核准的设备值，不伪造地点 |
| 排班法定节假日 | 写入表标适用全部，读取文档注明排班暂不支持，实页排班未显示该开关 | 按排班实页显隐。排班日表和特殊免卡日期单独保存 |
| 半天与请假时打卡 | 半天界线和请假离返岗在后台可配置，管理接口无明确对应路径 | 按时间组或班次记录半天区间，按请假类别记录要求。核对粒度和是否允许单独配置离岗、返岗 |
| 补卡「正常」 | 页面五项，公开位定义仅四类异常 | 本地存第五个独立布尔值。验证只切换正常项时其他四项和值都不变 |
| 规则时区、协助管理及排班偏好 | 未见对应管理字段，汇报对象与协管含义不同 | 独立保存，时区首次保存后锁定。核对协管可选对象、范围和周期，自选与自动对班的依赖关系 |
| 休息和日期例外 | 首组休息可能独立于其余数组，免卡备注的必填说明和错误表有差异 | 使用明确有序的本地时段集合，覆盖一组和多组回显。免卡备注按实页校验核准 |
| 新建默认与读取缺省 | 法定节假日、补卡、审批打卡、换日及交替间隔的页面初值与接口省略语义可能不一致 | 新建采用核实后的页面初值。编辑按完整本地版本回显，不能用接口省略语义覆盖显式值 |
| 规则选择器和数据来源 | 企微人员、部门、标签、协管、设备和 HRM 的岗位及账号并非一一对应 | 先核对授权目录及对象类型。缺少真实来源时保留未完成标记，不将岗位强转为标签或要求用户填写接口 ID |

## 6. 测试样本交付

- **固定样本**　两组工作日、奇偶周、多个上下班段、独立免卡、休息、多档晚走、特殊工作日、免卡日和可编辑的半天分界。两种弹性分别成样本，防止把互斥值拼在一起。
- **排班样本**　休息、早班、跨日晚班、未排班人员、不同月份、周期配置及协管引用。核验更改班次后的历史版本可重现，跨页保存不漏人。
- **自由样本**　时长不限和定额各一组，含 05:00 换日、交替间隔、外勤、补卡正常项和独立的审批打卡开关。
- **共用样本**　三类加班日使用三种不同依据，切换三种扣休模式与取整方式。人员、地点、设备均用隔离测试数据，拒绝跨租户引用。对照页面输入、保存前对象、数据库修订、重开表单及摘要五处，分别断言缺省、零值和显式关闭。
