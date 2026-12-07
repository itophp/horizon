# 卡仕标EAP系统重构 — 第二部分：差距分析与功能映射矩阵（草案待确认）

> 依据《01-current-state-survey.md》调研结果。分类：**复用**（平台已有，仅配置/授权）、**适配**（功能等价但需按平台形态重写入口）、**新建**（EAP 特有，全新业务模块）、**舍弃**（被平台取代或无存在价值）。每项附旧系统证据路径。数据量与优先级待用户补充约束后细化。

## 1. 功能映射矩阵

### 1.1 可直接复用（旧功能由平台能力承接，不迁移代码）

| 旧功能 | 旧证据 | 平台承接物 |
|---|---|---|
| 配置中心 config_groups/config_items | platform/application/system/mod.rs:29 | settings + dictionaries（草稿/发布/回滚/审计齐全） |
| 平台策略中心 platform_strategies | platform/application/strategy/mod.rs:34 | dictionaries（策略键值）或新业务域配置能力，待决策 |
| 通知/消息 | —（旧系统未见通知模块） | notifications |
| 文件上传/下载/预览基础 | platform fs_preview | files（外部 SMB/UNC 场景需评估扩展，见 1.2） |
| 认证/用户/权限/审计 | 旧系统无（前端无登录，事实） | identity + Policy + cap_invocations 审计（补齐旧系统安全缺口） |
| 健康检查、数据导入导出 | platform handlers.rs:272、data/mod.rs:25 | 平台运维体系（导入导出可舍弃或后补） |
| 系统管理前端 4 页（Services/Config/PlatformStrategies/Data） | fronted/src/views/system/* | 平台治理/设置页面（舍弃旧页面） |

### 1.2 需适配（功能等价、按平台形态重写）

| 旧功能 | 旧证据 | 适配方案 |
|---|---|---|
| 一码通图纸查询（外部 SQL Server TDS） | integration/infrastructure/ymt_sqlserver.rs | 新 `integrations/` 只读集成能力 + 连接池化；契约经 Gateway |
| 文件预览外部 SMB/UNC 直连 | platform fs_preview file_reader.rs:228-340 | 扩展 files 或独立只读集成能力（保留 UNC 白名单安全控制） |
| CNC 机床控制口令三要素 | iot/mod.rs:19-20 verify_control_expect | 映射为能力 Risk=High + Approval；`cnc_control_actual_write_enabled` 演练开关映射为 Effect 控制或策略配置 |
| 旧各上下文 Facade/Port 跨域调用 | machining_context.rs:28-81 等 | 全部改为 `gateway.Invoke` 能力互调（架构规则，无功能损失） |
| 进程内 broadcast 事件总线 | resource/events/cnc_runtime.rs、transport/event.rs | Event Hub + cap_outbox（至少一次 + 去重；需为每个旧事件定义能力 SuccessEvents） |
| 定时轮询任务（调度 5s、PLC 200ms、监控 2s、预排程等） | 各 scheduler_job/polling/monitor | 编排能力 + 定时触发；高频 PLC 轮询保留在集成适配层（非能力粒度），变化事件才进能力边界——**架构决策点，需评审** |
| MES inbox/outbox 防腐（0055） | ksb_mes_* 5 表 | cap_outbox + 业务 mapping 表（business_mapping 保留语义） |
| 墨影回调收件箱（租约+nonce） | 0061 iot_moying_callback_inbox | 事件收件箱模式映射到平台去重 + 集成层幂等 |

### 1.3 需新建（EAP 特有业务域 → 新 applications/ 模块）

按建议模块划分（与旧 8 上下文对应，可合并）：

| 新模块（建议） | 承载旧上下文/功能 | 核心实体（旧表 → 新实体） | 证据 |
|---|---|---|---|
| applications/resource | resource | lines/loaders/cncs(+groups)/racks/locations/pallets(2 状态机)/material_cars/clamp_stations(+workstations/tray_points) | 0001:39-215 等 |
| applications/planning | planning | production_orders/materials/craft_routes/operations/batches/work_orders(+stages/links)/production_schedules/material_requisitions/finished_product_records | 0040-0048 |
| applications/dispatch | dispatch(v1+v3+fetch_tray) | dispatch_tasks/sub_tasks/trays/material_car_sub_tasks/upper_links/cavity_records/scheduler_runs/cnc_occupancy_reservations | 0001:272-556、0036、0038 |
| applications/machining | machining | cnc_machining_records/steps/events/action_configs/macro_bindings/fixture_configs/operations/claims | 0001:1031-1317、0060 |
| integrations/iot-cnc + applications/iot | iot | iot_cnc_connections/snapshots/alarms/commands/program_files/whitelists/tool_life 4 表 | 0054-0062 |
| applications/transport | transport | transport_tasks/agv_info/agv_alarm_records | 0001:771-790 |
| integrations/moying、integrations/hik-rcs、integrations/ymt、integrations/mes | 墨影/海康/一码通/MES 出入站 | 墨影 0061 表族按职责拆入 dispatch(moying_executions) 与集成层 | 0061 |

关键状态机必须绑定平台 `Transition`：pallet.status（4 态）、pallet.dispatch_status（9 态）、work_order + stage（多态）、production_batch（9 态）、machining record（9 态）、transport task（5 态）、cnc_command/租约。**每个状态字段需同步实体声明 + 能力绑定，是实体建模工作量的主体。**

### 1.4 可舍弃 / 待决策

| 项 | 说明 | 决策建议 |
|---|---|---|
| 调度 scheduler v1 vs v3 双轨 | v1 主任务链与 v3 料车调度并存 | 待确认：现场是否仍用 v1？若只跑 v3 可舍弃 v1 及 fetch_tray 旧链 |
| order/ 下 8 个未挂路由页面 | ScheduleTest/PreScheduleRecords 等 | 待确认后多半舍弃 |
| mock/调试类路由（mock-agv-task、debug-random、DispatchTest、mobile debug 页） | 开发遗留 | 舍弃，测试改为自动化用例 |
| ApiDocs/OpenObserve iframe 页 | 硬编码 localhost | 舍弃，用平台可观测性 |
| ServiceManager 受管 Java/EMQX/NC-Link 子进程 | hzcnc_process.rs | 待决策：平台无进程托管能力；建议保留为独立部署组件 + 集成适配，平台只管配置 |
| CNC Agent（Windows 常驻） | ffi 依赖 Windows | 保留为独立 Agent 组件（架构不变），仅契约对接平台 |
| 数据库备份/版本重启页 | platform server_process.rs | 舍弃（运维职责） |
| 中文状态串存库 | material_cars '暂停中' 等 | 必须转换，不可平移 |

## 2. 技术栈差距

| 维度 | 旧 | 新 | 影响 |
|---|---|---|---|
| 语言/框架 | Rust axum + SeaORM/sqlx | Go + Goa 契约 + sqlc/pgx | 业务逻辑逐条翻译，无平移 |
| 数据库 | MySQL | PostgreSQL | 全部 DDL/数据重写迁移（ETL） |
| 入口 | REST /api/<域>/* | 能力 Invocation（/api/capabilities/{name}/invocations） | 每个旧路由 → 能力定义 + Schema |
| 前端 | Vue3 + Element Plus | React + shadcn + TanStack + 生成 SDK | 全部重写 |
| 事件 | 进程内 broadcast | Outbox + Event Hub + AI Trigger | 事件语义需逐个定义 SuccessEvents |
| 认证 | 无 | 平台身份 + Policy + 审批 | 新增强化，需设计角色/权限映射（开放问题） |

## 3. 主要工作量分布（初步，待映射矩阵确认后细化）

1. **实体建模与迁移 SQL**（~60 张业务表 × 字段映射 + 状态机声明）——最大单项；
2. **能力定义**（旧 ~250 条 HTTP 路由归类为能力，估计 150-250 个能力，含 Schema/权限/幂等/事件）；
3. **集成适配**（FOCAS2 Agent 契约、PLC 寄存器、海康/墨影/MES/一码通 5 个外部协议）；
4. **前端**（~55 条路由 → React feature）；
5. **数据迁移 ETL**（MySQL→PostgreSQL，含中文状态串/枚举转换）；
6. **编排改造**（调度周期、事件链改写为编排能力 + 触发策略）。

## 4. 决策记录（2026-11-10 用户确认）

1. **调度 v1 与未挂路由页面：舍弃**。v1 主任务链、fetch_tray 旧链、order/ 8 个未挂路由页、mock/调试类路由全部不迁移；自动调度统一走 schedulerv3 形态。若后续发现现场仍依赖 v1 入口，从 git 历史与本文档证据可回溯。
2. **权限角色：操作工、车间管理员两级**。操作工 = 资源主数据只读 + 终端操作（装夹台终端/CNC 控制/扫码）；车间管理员 = 主数据与调度/工单/批次/设备接入管理 + 排除 critical 级人工第二人审批外的管理动作。映射到平台 identity role + capability Permission 声明。
3. **PLC/Agent 高频轮询：集成适配层内**。200ms PLC 轮询、Agent 心跳/长轮询、2s 监控轮询保留在 `integrations/` 适配层进程内；寄存器变化/状态收敛后才以能力或事件形式进平台边界（决策点 3 已关闭）。
4. **历史数据：不保留**。旧 MySQL 业务数据不做全量迁移；仅迁移必要主数据（资源/物料/工艺等基础数据如需冷启动可做一次性筛选导入，默认从零初始化）。ETL 降级为"主数据初始化脚本"，切换无并行对账负担。
5. **移动端：保留 CNC 控制、V3 任务控制两个调试页的移动形态**。其余 mobile 页舍弃。

## 5. 后续仍需确认（不阻塞方案产出）

- `D:\KSB\KSB_v2\data/`、`runtime/`、`deploy/` 目录用途（部署脚本可能需参考）；
- 迁移 0021/0022/0052 缺号原因（仅影响历史考古，不影响迁移建模）；
- FOCAS2/CNC Agent、PLC、海康、墨影、MES、一码通六个外部环境的可用性与联调窗口。
