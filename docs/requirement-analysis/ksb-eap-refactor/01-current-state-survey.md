# 卡仕标EAP系统（KSB_v2）重构需求分析报告 — 第一部分：现状调研（进行中）

> 状态：P0 调研进行中。本文档随各并行调研子任务结果持续更新。事实均带代码证据；推断单独标注。

## 1. 需求概述

将「卡仕标EAP系统」（D:\KSB\KSB_v2，Rust + Vue 的 CNC 机加工 EAP）的功能重构迁移到当前系统（D:\horizon，Go Capability-Centric AI-Native 底座）。目标：把旧系统每个功能点翻译为当前平台的「能力（Capability）+ 实体声明 + 事件 + 前端消费」标准形态，并完成数据迁移与切换。

## 2. 旧系统总体架构（已确认）

- 纯 B/S 架构：Vue3 + TS + Vite 前端（`fronted/src`），Rust/Axum HTTP 后端（`backend/src/bin/server.rs` 为主入口），网关与 CNC Agent 为独立二进制（证据：`D:\KSB\KSB_v2\README.md`）。
- 后端 DDD：8 个限界上下文同进程运行——Planning、Resource、Dispatch、Machining、IoT、Transport、Integration、Platform（证据：`backend/src/contexts.rs`、`docs/platform/architecture/overview.md:5`）。
- 每上下文固定分层 interfaces/application/domain/infrastructure/contracts（证据：`D:\KSB\KSB_v2\AGENTS.md` 规则 19-27）。
- 数据库：MySQL 唯一目标（SeaORM 标准 + 存量 sqlx 兼容），迁移目录 `backend/migrations/mysql/`，基线 `0001_sqlite_schema_baseline.sql`（36 张业务表）+ `0002`（71 条索引），启动时 `sqlx::migrate!` 自动执行（证据：`backend/migrations/README.md`、`AGENTS.md` 规则 14-17）。迁移文件共 62 个（0001–0062，编号有跳号）。
- 跨域协作：Facade / Query Contract / Port / 进程内事件中心（发布订阅，非持久消息队列）（证据：`docs/platform/architecture/overview.md:23-29`）。
- 设备链路：Dispatch → IoT Port（PLC 寄存器/上位机/CNC Agent，Agent HTTP 拉命令+上报，厂商驱动连 CNC，FOCAS2）/ Transport Facade（海康 AGV HTTP+回调）；Machining 做直控机台门控；Integration 经 TDS 读外部 SQL Server 图纸/零件（证据：`docs/platform/architecture/overview.md:17-19`）。
- PLC 交互：Modbus 寄存器地址表（RFID 绑定/解绑、料架上下料信号、机器人询问等，MW500 起）（证据：`D:\KSB\KSB_v2\PLC.md`）。
- 外部集成：Moying MCR（`AI_HANDOFF_MOYING_MCR.md`）、MES（`docs/iot/moying/MES提供接口接入文档.md`）、SMB 文件预览、NCLink（`docs/iot/cnc/hnc-nclink.md`）、工具寿命台账、机床直控（`docs/iot/cnc/`）。
- 部署配置：单库/读写分离可配，`config.json` 指向 MySQL；`develop` 模式跳过 PLC 服务与部分调度监听（证据：`config.json`、`docs/platform/architecture/overview.md:31`）。

## 3. 业务域地图（按 docs 与 views 对照，待 subagent 证据补充）

| 后端上下文 | docs 证据 | 前端 views 对应 | 业务域 |
|---|---|---|---|
| planning | docs/planning/{order,work_order,production,production_batch,craft,schedule,material_req,facade} | order, production, mom | 订单/工单/批次/工艺/排产 |
| resource | docs/resource/{line,cnc,cnc_group,rack,pallet,material_car,loader,clamp_terminal,scanner_agent} | resource, pallet, Racks.vue | 产线/CNC/料架/托盘/料车/夹具工位 |
| dispatch | docs/dispatch/{fetch_tray,scheduler,schedulerv3}（自动派工 v3 方案集） | dispatch, automation | 调度派工/自动上下料 |
| machining | docs/machining | — | 加工监控与门控 |
| iot | docs/iot/{cnc,plc,automation,upper,ultra,moying} | iot, dashboard, debug, OpenObserve.vue | 设备采集/PLC/机床控制/MES |
| transport | docs/transport/{agv,call_car,transport} | TransportTasks.vue | AGV/叫料/搬运任务 |
| integration | docs/integration/{http,internal_mom_yelink_removal} | mom | MOM/MES/外部 MOM 移除改造 |
| platform | docs/platform/{auth,database,gateway,fs_preview,process_control,service_manager,strategy,system} | system | 认证/策略/文件预览/系统管理 |

## 4. 核心业务机制补充（已读文档证据）

### 4.1 工单生命周期（planning/work_order）
- 工单状态机：阶段实例默认 `clamp → process → unclamp`；工单状态表整体生命周期，`current_stage/current_stage_status` 表现场执行位置；阶段完成自动推进，末阶段完成工单才完成（证据：`docs/planning/work_order/overview.md:8-10`）。
- 二夹关联：`ksb_work_order_links.link_type=second_clamp`，一夹拆夹完成后激活二夹工单首阶段（证据：overview.md:11）。
- 表：`ksb_work_orders`、`ksb_work_order_stages`、`ksb_work_order_events`、`ksb_work_order_links`；跨上下文只经 `WorkOrderCommandContract` 推进阶段（证据：overview.md:16-21）。
- 扫码补单：物料码 → 生产订单 → 唯一扫码生产批次 → 一夹/待激活二夹工单与关系绑定（证据：overview.md:22-23）。

### 4.2 v3 自动调度引擎（dispatch/schedulerv3）
- 职责：料车自动排产、CNC/装夹台送取料、运输、补位、占位迁出；料车级 `auto_dispatch_enabled` 开关（证据：`docs/dispatch/schedulerv3/overview.md:3-5`）。
- 周期主流程 8 步：全局轮次锁 → 候选料车合并 → 稳定排序 → 单车锁 → 事实快照 → 领域策略选动作 → 动作账本认领写权限执行 → 单车结束；每车每轮至多一个业务写动作（证据：overview.md:21-32,46）。
- 并发与幂等：单车锁键 `schedulerv3:material_car:<code>`；点位预约、原子锁、终态幂等回调（证据：overview.md:55-59）。
- 外部事实同步：CNC/PLC/运输回调只更新 Resource 事实，不排产不建单（CQRS 式分离，证据：overview.md:49-51）。
- 墨影 MCR 渠道：运输/机台上下料经 `MoyingTaskCommandContract`，厂商协议归 IoT；含渠道执行失败/结果待核实/完工同步中三个非终态（证据：overview.md:7-13）。
- 海康 AGV 回调：`POST /api/hikAgvCallback`、`POST /api/agvCallback`（证据：overview.md:55）。
- **对重构的启示**：调度周期、动作账本、单车锁这套机制在当前平台应映射为「编排能力 + Workflow/定时触发 + 幂等键」；回调幂等对应 Outbox 至少一次 + 消费端去重。

## 5. 调研子任务结果

### 5.1 platform + integration（已完成）

**重要纠偏（事实）**：integration 上下文仅含「一码通图纸（YMT）SQL Server 只读查询」一个集成；SMB 文件预览属 platform；MOM/MES 主数据与执行表（迁移 0040/0041/0043/0055）由 planning 上下文使用（证据 `backend/src/contexts/planning/interfaces/http/router.rs:137-381`、`planning/contracts/mod.rs:15`）；墨影 MCR 集成代码在 iot/dispatch 上下文（证据 `AI_HANDOFF_MOYING_MCR.md:78-105`）。→ 第 3 章业务域地图需按此修正：MOM/MES 归 planning，MCR 归 iot/dispatch。

**platform 基础能力（事实，均有代码证据）**：配置中心（config_groups/config_items + PlatformConfigFacade）、策略中心（platform_strategies + PlatformStrategyFacade，如 MATERIAL_CAR_MOYING_MCR）、ServiceManager 受管服务（http/polling/plc/java/EMQX Edge/NC-Link API 六类）、版本重启、MySQL 表级导入导出、文件预览（UNC/SMB 直连 + 路径白名单安全控制）。
**可映射到当前平台**：配置中心 → system/settings；策略中心 → 新业务域配置能力或字典；ServiceManager → 需适配为平台受管进程能力（新建）；数据导入导出 → 新建；文件预览 → system/files 需评估扩展（外部 SMB/UNC 场景）。
**关键缺口（待确认）**：两上下文内未见 auth/user/permission/notification 模块，系统疑似无登录态——认证鉴权将完全由当前平台身份体系承接（复用，非迁移）。

**integration（事实）**：POST /api/integration/ymt-docs/detail → tiberius/TDS 连外部 SQL Server plmcbiz.ymt_doc JOIN part_base，每请求新建连接无池。→ 当前系统新建 `integrations/` 只读集成能力（TDS/外部 SQL Server 适配）。

**外部集成表清单（事实，迁移文件）**：
- MOM/MES：0040 core（production_orders/materials/craft_routes/versions/operations/stages/parameters/io_rules/work_orders…）、0041 execution（stages/inputs/outputs/reports/piece_bindings/links/events）、0055（mes_dispatch_inbox 幂等接收、work_order_revision、business_mapping 防腐映射、execution_outbox、command_inbox 暂停/取消）——**旧系统已有 inbox/outbox 防腐模式，与当前平台 Outbox 架构同构，迁移时映射为能力 + cap_outbox**。
- 墨影 MCR：0061（iot_moying_instances/robot_commands 幂等/callback_inbox 租约+nonce 防重放/robot_claims、dispatch_moying_executions/effects、resource_task_effect_receipts、cnc_fixture_configs/operations/claims）。
- 受管边缘：Java SpringBoot 子服务（8080）、EMQX MQTT（1883/8083/8081）、NC-Link API（8009）、PLC 采集 192.168.180.203:502。

### 5.2 machining + resource（已完成）

**machining（CNC 加工单执行）**：
- 核心：加工单"一单一件"驱动机台步骤链（开门/关门确认/吸气/写宏变量/传 NC 程序/选程序/启动/清理/释放，14 种 StepType），每步落 executing 经 `CncControlPort` 下发（幂等键+口令），失败停在当前步可重试；2s 监控轮询做报警联动与运行态回退自动判定单件完成；`occupies_machine` + `cnc_operation_claims`（cnc_code 唯一）实现机台互斥（证据：`machining/domain/enums.rs:10-203`、`application/monitoring/monitor.rs:24-100`、`application/machining_context.rs:28-81`、迁移 0001:1031-1129）。
- 状态机：created/preparing/prepare_failed/running/machined/cleaning/released/aborted/cancelled，六活动态占机、三终态（enums.rs:10-96）。
- 治具：fixture_configs/operations/claims，墨影管理授权头保护（fixture_http.rs:39-141）。
- 跨域依赖全部经 Port/Gateway 适配器（CncControlPort←iot、WorkOrderGateway←planning、FileContentGateway←platform 等，machining_context.rs:28-81）——与当前平台"能力间只经 Gateway"原则同构。

**resource（产线资源主数据 + 现场轮询）**：
- 主数据实体：lines/loaders/cncs(+runtime_status/cnc_groups)/racks+locations/pallets/material_cars/clamp_stations+workstations+tray_points/cnc_occupancy_reservations，枚举齐全（PalletStatus 4 态、PalletDispatchStatus 9 态含 pending_scheduling/pending_unclamp、pallet location_type 6 类）（证据：`resource/domain/enums/pallet_enum.rs:10-176`、迁移 0001:39-215/487-501/636-683/741-754、0015-0053 系列演进）。
- 后台任务：装夹台 PLC 逐台轮询协程（寄存器→实时数据→四类事件 RfidChanged/EntryRequestChanged/ButtonPressed/PalletArrived→事件分发子模块）+ 心跳健康自愈重启；上位机回调订阅→sync_upper_cnc_runtime→发布 CncRuntimeStatusChangedEvent 进程内 broadcast（证据：`facade/runtime/commands/polling.rs:90-186,526-689,938-1001`、`upper_callback_listener.rs:300-387`、`infrastructure/events/cnc_runtime.rs:17-60`）。
- 终端操作面：装夹台工位机 20+ 条操作路由（扫码匹配/订单候选/换单/二夹切换/报废/图纸错误/锁定加工/直释等，router/clamp_terminal.rs:50-136）。
- **对重构的启示**：PLC 轮询/健康自愈 → 平台定时触发能力 + 事件；broadcast 总线 → Event Hub/Outbox；cnc_occupancy_reservations 预约表 → 带状态机的能力实体。

**待确认（后续 dispatch/iot 报告可能补齐）**：托盘 dispatch_status 完整跳转触发代码、RFID 绑定/解绑联动链路细节、预约创建/释放流程、machining monitor 装配点、0042/0044-0048 归属 planning 确认。

### 5.3 planning + dispatch（已完成）

**planning（MOM/MES 计划域）**：生产订单/物料/工艺路线-工序-参数/治具主数据；生产批次全生命周期（draft→planned→released→running→paused→completed→closed_with_variance，含 9 个命令）；工单一码通创建、工位分派、阶段（clamp/process/unclamp）启停/报工/阻塞/二夹激活；排产（production_schedules + pre_schedule_records + 工位转移）；物料需求单；成品记录/追溯（证据：`planning/interfaces/http/router.rs:19-383`、迁移 0040/0041/0043-0048、`domain/enums/work_order_stage.rs:10-183`）。
- 关键实体：ksb_production_orders/materials(+documents/piece_codes)/craft_routes(+versions/operations/stages/parameters/io_rules/resource_requirements)/production_batches(+operations/processes/resource_plans/trace_links)/work_orders(+stages/inputs/outputs/reports/piece_bindings/links/events)/production_schedules/material_requisitions。
- 后台任务：设备状态缓存轮询、节拍控制轮询、预排程轮询（schedule_device_cache.rs:58、beat_control.rs:5、pre_schedule.rs:5）。
- MES 集成表（0055）：dispatch_inbox/work_order_revision/business_mapping/execution_outbox/command_inbox——防腐映射 + inbox/outbox 模式，与当前平台 cap_outbox 同构。

**dispatch（物流与上下料执行调度）**：三套调度子系统并存——
1. **scheduler v1**：dispatch_tasks/sub_tasks/trays 主任务链（DispatchType send/fetch_tray、send/fetch_empty_rack；TaskStatus waiting→in_progress→fetching_finished→arrived→completed），A-D 腔体分配方案，5s 轮询（0001:272-407、task.rs:6-190、0003:9-27）。
2. **schedulerv3**：料车运输调度（见 4.2 节），material_car_sub_tasks + upper_link_records（幂等键）+ logs/alerts + cnc_occupancy_reservations。
3. **fetch_tray**：取料盘评分选取轮询服务。
- 事件消费面：TransportTaskStatusChangedEvent（transport_listener.rs:139）、PlcRuntimeEvent（tray_point_listener.rs:43、qiangrui_plc_listener.rs:34）、MaterialCarSubTaskStatusChangedEvent（upper_linkage.rs:93、machining fetch_listener.rs:32）。
- 中文状态串存库（material_cars 默认'暂停中'、sub_task 默认'等待机台授权'）——迁移时必须转为枚举键值。

### 5.4 iot + transport（已完成）

**iot（设备接入与控制）**：
- CNC Agent 架构：Windows Agent 经 HTTP 心跳/长轮询 pull 命令/上报遥测（非 WebSocket），驱动 mock|fanuc_focas|hnc_nclink 三种；FOCAS2 仅 Windows（失败关闭），NC-Link 走 HTTP+EMQX（证据：`iot/interfaces/http/router.rs:19-53`、`infrastructure/drivers/`、`ffi.rs:260-283`）。
- 表族：iot_cnc_connections（连接态/数据质量/capabilities）、runtime_snapshots（快照版本+乐观锁）、alarm_events（唯一键去重）、commands（幂等键+租约+expected_snapshot_version+看门狗回收）、program_files（sha256）、macro/block 白名单、刀具寿命 4 表（0054/0056/0057/0058/0059/0062）。
- 安全机制：机床控制需操作人+控制口令+确认文案；`cnc_control_actual_write_enabled` 演练模式开关（0057:14-29）——与当前平台 Policy（自动化调 high 须人工确认、critical 对自动化关闭）高度契合。
- PLC：tokio_modbus 200ms 轮询 4 寄存器块，寄存器地址硬编码于 `domain/entities/plc.rs:46-613`；写命令队列 2s 超时。
- 上位机/EAP：HTTP GET+body 调外部上位机、统一消息 Port、回调路由 /api/upper-computers/notify。
- 墨影/超能：回调收件箱（租约+nonce 防重放）、机器人命令幂等、治具控制。

**transport（搬运）**：TransportTask 全生命周期（initiated→started→transporting→arrived/cancelled）+ 三种叫车策略（海康 RCS/超能/单料架）+ AGV 状态告警 + 出站海康 HTTP 客户端；回调 /api/agvCallback、/api/hikAgvCallback（`transport/interfaces/http/http/router.rs:15-61`、`domain/enums/transport_task_status.rs:7-38`）。

### 5.5 前端页面清单（已完成）

- 路由约 55 条，分 7 组：资源设备（resource/*）、自动化调度（automation/*、dispatch/*、debug/*）、设备 IoT（iot/*、含移动端 fullscreen 页）、系统（system/* 4 页）、MOM 订单（mom/* 7 页）、首页 Dashboard（证据：`fronted/src/router/index.ts:7-385`、`config/appNavigation.ts:33-146`）。
- 技术栈：Vue3 + Element Plus + Pinia（引入未使用）+ Axios；无登录/路由守卫/角色控制；CNC 控制凭据三要素（操作人+口令+确认文本）；移动端硬编码默认口令（credentialDefaults.ts:12-15，安全风险）；ApiDocs/OpenObserve 硬编码 localhost。
- order/ 下 8 个页面未挂路由（待确认是否废弃）。
- 对重构的启示：所有页面在当前平台重写为 React + capability SDK；旧"系统管理 4 页"大部分被平台治理/设置/字典取代；无认证体系意味着身份/权限完全由平台承接。

### 5.6 当前系统（D:\horizon）既有能力盘点（已完成）

- 能力装配：`services/runtime/app/capabilities.go:64-85`，13 个模块；写能力普遍 Medium/High + 幂等 + SuccessEvents；业务模块（example/articles/projects/drive）用 ExecuteTx（事务内含 Outbox）。
- 可直接复用：identity（身份/组织/角色）、settings、dictionaries、files、notifications、orchestration（workflow）、cap_outbox/cap_events、ai_trigger_policies、mcp、审计（cap_invocations Loggable 白名单）。
- 业务实体模式参照：example/projects 模块展示了新业务域标准工件清单（module.go Entries + entity_*.go + 迁移 + sqlc query + runtime 装配 + 前端 feature + i18n）。
- 数据库 26 个迁移、71 张表（iam_/gov_/cap_/ai_/orch_/kb_/mcp_/业务表）。
- 前端 15 个 feature 目录 + 16 个 i18n 命名空间（en/zh-CN 键集合一致）。
- EAP 需要的编排/定时/事件消费形态均已有承载：编排能力（orchestration.workflow.*）、Outbox 至少一次 + (tenant,event) 去重、AI Trigger 去重/深度限制。

## 6. 开放问题

- 旧系统与当前系统的用户/权限模型对应关系待 platform 调研确认。
- 旧 MySQL 数据规模与历史数据保留要求待用户提供。
- 迁移编号 0021、0022、0052 缺失，需确认是否废弃或合并。
- `.tmp-nclink-manual.pdf`、`data/`、`runtime/`、`deploy/` 目录作用待确认。
