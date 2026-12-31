# 旧 HRM 考勤机打卡记录同步实施方案

**本地实现只新增一个只读能力 `legacyHrm.attLog.list`。** 手动和定时同步都调用现有 `attendance.hrm.sync`，按工号读取旧 HRM 的打卡记录，去重后写入现有考勤批次和打卡表。已使用本地模拟 HTTP 服务和隔离数据库验证，未向真实旧 HRM 发送请求。

## 1. 改动范围

| 所属应用 | 能力 | 处理方式 |
|---|---|---|
| 旧 HRM 接入 | `legacyHrm.attLog.list@1.0.0` | **新增**。按一个工号查询原始打卡记录，解析并返回标准化数据 |
| 考勤管理 | `attendance.hrm.sync@1.0.0` | 复用公开入口。按日期范围组织查询，汇总成功后调用入库能力 |
| 考勤管理 | `attendance.hrm.fetch@1.0.0` | 改造现有私有读取能力。取有效员工清单和查询日期，移除视图查询 |
| 考勤管理 | `attendance.hrm.record@1.0.0` | 复用现有私有写入能力。核对员工、去重、记录冲突、提交批次和打卡流水 |

新旧系统工号一致，直接使用 HR 工号。原数据库视图未使用，删除代码对 `attendance_hrm_punch_feed_v1` 的依赖，不保留视图回退，不对外部数据库执行删视图操作。

沿用[考勤设置的数据同步页签](../applications/attendance/runtime_sync.go)、批次列表和明细。无需新增业务表、任务管理系统、进度或重试能力、授权页面和 Workflow。

```mermaid
flowchart TD
    M[手动选择日期] --> S[attendance.hrm.sync]
    T[考勤插件定时触发] --> S
    S --> F[attendance.hrm.fetch 读取有效员工]
    F --> Q[按工号调用 legacyHrm.attLog.list]
    Q --> H[旧 HRM HTTP 接口]
    H --> C{全部工号查询成功}
    C -->|是| R[attendance.hrm.record 去重并提交]
    C -->|否| E[报告失败，重新同步日期范围]
    R --> B[现有批次和打卡记录]
```

图中顺序由 `sync` 控制。三个子能力均由它直接经 Gateway 调用，`fetch` 只负责读取员工，`record` 的写事务内不调用其他能力。

## 2. 旧 HRM 接入应用

新建 `applications/legacyhrm/`，应用 ID 为 `legacyhrm`，插件 ID 为 `com.horizon.legacyhrm`，安装标识为 `builtin:legacyhrm`。参考[企业微信插件](../applications/wecom/plugin.go)注册无独立业务菜单的应用，在[部署层](../deployment/register.go)装配。考勤应用通过能力契约使用它，不直接依赖 HTTP 客户端。

### 2.1 查询契约

接口依据为用户提供的《考勤机打卡记录查询接口文档.md》第 1–6 节。服务端发起 UTF-8 编码的 `GET /api/attendance/att-log/list`，参数由 `net/url` 编码。示例查询工号 000123 在 12 月 1 日全天的打卡。

```http
GET /api/attendance/att-log/list?no=000123&startTime=2026-12-01&endTime=2026-12-01
```

| 输入 | 契约 |
|---|---|
| `no` | 必填、非空字符串，保留前导零 |
| `startTime` | 可选，日期按当天 00:00:00 展开 |
| `endTime` | 可选，日期按当天 23:59:59 展开 |

时间支持 `yyyy-MM-dd` 和 `yyyy-MM-dd HH:mm:ss`，两端均包含，开始不得晚于结束。适配器保留上游无时间、单端及双端查询语义。考勤同步始终传两端，避免误拉全部历史。接口一次只能查一个工号，未声明分页或增量游标。

**成功条件**为 HTTP 2xx、`success=true`、`code="SUCCESS"` 且 `data` 为数组。空数组表示该工号查询成功且无打卡。超时、非成功响应、无效 JSON、`data=null`、返回别人的工号或区间外的记录，都要返回可定位的错误。不能把失败转换成空数组。

能力返回 `{total,items}`，总数取数组长度。以下为标准化结果示例。

```json
{
  "total": 1,
  "items": [{
    "id": "1002",
    "employeeNo": "000123",
    "punchedAt": "2026-12-01T08:01:03+08:00",
    "deviceSn": "TEST-SN-01",
    "verify": "15",
    "workCode": "0"
  }]
}
```

### 2.2 字段和时间

| 接口字段 | 写入考勤的规则 |
|---|---|
| `id` | 上游唯一记录 ID。用 `json.Number` 等无损方式解码整数，转十进制字符串写入 `source_no` |
| `no` | 精确匹配工号并按打卡日确定 `employee_id`，原工号保留在 `person_no` |
| `time` | 固定使用 `Asia/Shanghai` 解析，写入 `punched_at` 时间点，不使用服务器本地时区 |
| `sn` | 写入 `device_id`，缺失按现有设备异常处理 |
| `verify`、`workCode` | 保存至现有 `source_detail`。验证方式和工作码均不代表上下班方向 |
| 无方向字段 | `direction=unknown`，由[现有打卡配对逻辑](../applications/attendance/engine/punches.go)处理 |

来源沿用 `source=device`、`source_type=hrm`。不采集体温、口罩和保留字段，不根据未定义的 `status` 过滤记录。

考勤日期沿用[工作区自然日窗口](../applications/attendance/intake.go)。先与员工有效任职日期求交集，再把起点和次日零点前一秒转成北京时间传给接口。返回时间转回工作区时区后匹配打卡日。相邻日期不会重复包含次日零点。

### 2.3 调用边界

在旧 HRM 接入插件的 `Entries()` 注册只读原子能力，设置临时结果、敏感输入输出、`internal-only`、`parent:attendance.hrm.sync@1.0.0` 和 `OriginCapability`。查询权限点为 `legacyHrm.attLog.list`，策略组为 `legacyhrm:read`，与 `attendance.hrm.sync` 分别授权。仅同步父能力可调用。普通页面、Agent 和 MCP 不能任意指定工号查询。

上游免登录，不发送 `AppDataAuthorization` 或本系统登录凭据。服务地址仅从当前租户生效配置读取，请求路径固定，禁止调用者传入目标地址。复用 HTTP 客户端，禁止跟随重定向，单次请求超时 30 秒，响应不能静默截断。日志不记录原始 URL、完整工号清单或响应正文。

## 3. 手动与定时同步

### 3.1 配置和触发

应用专属设置均由所属插件的 `plugin.yaml` 声明，在「应用管理 → 对应应用 → 配置」维护。

| 应用 | 配置项 | 消费方式 |
|---|---|---|
| 旧 HRM 接入 | 服务地址 | 接入应用拼接固定查询路径 |
| 考勤管理 | 定时同步开关、北京时间执行时刻、回看天数 | 考勤插件按已发布的配置计算日期范围 |

**手动同步**沿用「考勤设置 → 数据同步 → 旧 HRM」。用户选择 `from`、`until`，页面通过现有 ApplicationRuntime 动作调用 `attendance.hrm.sync`。提交成功后直接显示批次和统计，不引入任务号。

**定时同步**由考勤插件通过 [PluginWorkers](../deployment/register.go) 注册定时检查。到达配置时刻时，以该时刻最近一个已结束的工作区自然日为结束日，按回看天数倒推开始日，调用同一同步能力。定时开关只控制自动触发。

例如工作区为北京时间，12 月 31 日 02:00 执行且回看 2 天，则查询 12 月 29 日至 30 日。时刻和天数仅为示例，实际值由应用配置确定。超出回看范围的迟到记录可手动补同步。

**执行权限**沿用 [attendance.hrm.sync 授权检查](../applications/attendance/access.go)。手动使用当前身份。定时仅使用当前租户用户名为 `admin` 的有效系统管理员基础身份，通过 [PrincipalForBoundTask](../foundation/system/identity/governance.go) 重建身份，按可信后台事件来源调用 Gateway。两种入口都必须核实租户、组织完整范围和应用启用状态。账号失效、撤权或缺少可信执行身份时停止执行并报告原因，禁止使用账号 0 或复用浏览器会话。通过 `iam_active_account_subjects` 查找唯一有效账号，重建后检查当前管理员身份。匹配不到、匹配多条或已失去管理员身份均不切换至其他账号。

### 3.2 同一次同步的处理顺序

1. **读取员工。** `fetch` 通过 [AttendancePeople.List](../applications/hr/attendance.go) 读取查询期间与当前组织有有效任职交集的员工，返回员工 ID、工号、有效日期和工作区时区。覆盖期间已离职人员。缺少工号或无法唯一匹配时明确报错。
2. **获取原卡。** `sync` 按工号调用查询能力，每组最多并发查询 4 人，在内存汇总结果。即使返回零条也要记为已查。所有 HTTP 请求在写入事务外完成。
3. **处理失败。** 任一工号查询失败，本次不提交部分批次。手动入口返回具体原因，定时入口记录失败。修复后重新同步整个日期范围，成功项无需单独暂存。例：500 人中 2 人超时，不将其余 498 人认作全员到齐。
4. **一次入库。** 全部查询成功后，将员工清单、查询窗口与标准化记录通过现有机密 `snapshot` 交给 `record`。在原事务中复核身份、组织、时区与有效员工范围，锁定组织，执行匹配、分类、批次写入和插卡。人员范围发生变化时返回冲突并重新同步。
5. **返回批次。** 沿用 `{id,status,total,matched,duplicates,conflicts,errors}`，其中 `id` 是批次号。保留现有入库和同步完成事件，写入失败回滚。查询失败与已提交批次中的行异常分别展示。

## 4. 去重与数据到齐

**同一次调用防重。** 手动沿用 Gateway 请求幂等键。定时根据租户、同步能力名和计划触发分钟生成稳定键，避免同一时刻重复触发。重新发起一次同步使用新的请求键，流水仍按原始 ID 去重。

**同一张卡防重。** 复用 [attendance_punches 的唯一约束](../applications/attendance/migrations/00002_intake.sql) 和[现有分类代码](../applications/attendance/intake.go)。旧 HRM 批次使用固定连接标识 `legacyhrm.att_log`，该分支的来源键为 `sourceDigest("legacyhrm.att_log", id)`。设备号参与事实比较，CSV 和企微沿用各自的来源键。

| 情况 | 结果 |
|---|---|
| 同 ID、相同事实 | 记为重复，不再次插卡 |
| 同 ID、工号、设备或时刻等事实变化 | 记为冲突，原卡保留供核对 |
| 同一秒、不同 ID | 分别保存原始证据，工时仍按现有规则核算 |
| 旧卡未出现在本次响应 | 不自动删除或撤销历史记录 |

**到齐判断。** 将 [coverageForDates](../applications/attendance/hrm.go) 的视图连接条件替换为正式 HTTP 同步批次。只有完成范围内全部工号查询的批次才可作为设备侧证据。同步跨过工作区午夜且包含刚结束的日期时，本次不提交，提示在日终后重新查询该日，避免把午夜前读取的结果当成全天记录。

继续要求设备和企微两路最新有效批次覆盖当天、时区一致、日终后提交且无错误或冲突。先取最新批次再查异常，不能跳过有冲突的批次。保留[人工确认与待同步规则](../applications/attendance/result_data.go)。批次提交成功不代表考勤核算已完成。

## 5. 实施与验收

1. 新建 `applications/legacyhrm/` 并在部署层装配，完成配置、只读能力及模拟 HTTP 测试。
2. 修改[考勤读取和编排](../applications/attendance/hrm.go)、[能力描述](../applications/attendance/intake_contract.go)、[分类逻辑](../applications/attendance/intake.go)与[批次入库](../applications/attendance/intake_store.go)。移除旧视图依赖，保留公开输入输出和历史页面引用。
3. 在考勤插件接入定时触发，补充配置与错误提示的中英文文案。核实两应用安装、授权及实际配置。
4. 用隔离 HTTP 服务替换[双来源测试](../tests/integration/attendance_source_v2_test.go)和[核算测试](../tests/integration/attendance_results_test.go)中的视图夹具，保留原有权限、来源隔离、重复和冲突断言。实现后更新[现行接入说明](attendance-integration.md)。

| 验收场景 | 预期结果 |
|---|---|
| 无旧视图，手动选择一天 | 正常查询并返回现有批次统计，页面可查打卡明细 |
| 前导零工号、大整数 ID、北京时间 23:59:59 及次日零点 | 工号及 ID 无损，日期边界正确 |
| 零条、超时、业务错误、返回其他工号 | 仅合法空数组视为成功零条，任一查询失败不提交部分批次 |
| 同一日期重复同步、同 ID 修改设备、不同 ID 同秒打卡 | 分别验证重复、冲突和原始证据保留 |
| 定时开关、回看窗口、多实例同时触发、手动补查 | 开关不影响手动入口，日期正确，同一计划时刻不重复执行 |
| 直接调用私有能力、跨租户、定时执行账号撤权 | 拒绝越权读取或写入，错误可追踪 |
| 仅设备成功、两路均成功、跨午夜、批次有冲突 | 仅满足到齐条件时进入正常核算，人工确认规则不变 |

代码阶段执行专项单测、隔离集成及安全检查，核对实体与生成范围。上线前用已授权的小日期范围核对旧 HRM 原始 ID、工号、时间和本地记录，并验证实际人数下的请求耗时与内存占用。本地测试使用 `httptest.Server` 与独立 PostgreSQL。实际服务地址、执行时间和回看天数通过应用配置发布后生效。定时检查按分钟运行，不提供停机期间的自动追补。
