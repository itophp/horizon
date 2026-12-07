# 卡仕标EAP系统重构 — 第三部分：重构方案与实施计划

> 依据《01-current-state-survey.md》（现状）与《02-gap-analysis.md》（映射矩阵 + 2026-11-10 决策记录）。所有范围裁剪以决策记录为准：舍弃调度 v1/fetch_tray 旧链/未挂路由页/mock 调试路由；历史数据不迁移；保留 CNC 控制与 V3 任务控制两个移动端调试页。

## 1. 目标架构

```
apps/web (React, capability SDK)
   │  /api/capabilities/{name}/invocations
services/ kernel Gateway（身份/权限/Schema/风险/审批/幂等/Outbox/审计）
   ├── applications/resource      （产线资源主数据 + 现场）
   ├── applications/planning      （订单/工艺/批次/工单/排产）
   ├── applications/dispatch      （v3 料车调度 + 子任务 + 预约）
   ├── applications/machining     （加工单步骤链 + 治具）
   ├── applications/transport     （运输任务 + AGV）
   ├── applications/iotops        （CNC 接入管理/看板/刀具/白名单等管理面）
   └── integrations/
        ├── cnc-agent   （Agent HTTP 心跳/命令收发，对接 Windows Agent + FOCAS2）
        ├── plc-modbus  （200ms 轮询/寄存器表/写队列，变化事件进平台）
        ├── hik-rcs     （海康 RCS 出站 + 回调）
        ├── moying-mcr  （墨影机器人/FMS 出站 + 回调收件箱）
        ├── mes         （MES 下发 inbox / 执行 outbox）
        └── ymt-doc     （一码通 SQL Server 只读查询）
```

**分层规则**：
- 高频设备循环（PLC 200ms、Agent 轮询、监控 2s、调度周期）运行在集成适配层；对外只以两种形式进平台：① 查询/命令能力（Schema 声明、权限、审计），② 状态收敛事件（SuccessEvents → cap_outbox）。
- 所有业务写动作（含适配层触发的自动动作）统一注册 `Entries()`；自动化触发 high 风险动作必须人工确认（机床控制映射 critical/high + 审批，替代旧"操作人+口令+确认文案"三要素，另保留确认文案输入参数）。
- 旧进程内 broadcast 事件 → 能力 SuccessEvents；旧事件消费者 → AI Trigger/编排订阅（带 correlationId/去重/深度限制）。
- CNC Agent 与 NC-Link API/EMQX Edge/Java 子进程保留为独立部署组件（平台不托管进程，配置经 settings）。

## 2. 模块划分与能力清单（首批估算）

| 模块 | 实体（新） | 能力数估算 | 说明 |
|---|---|---|---|
| resource | lines, loaders, cncs, cnc_groups, racks, locations, pallets, material_cars, clamp_stations, clamp_workstations, clamp_station_tray_points | ~45 | 主数据 CRUD + 终端操作（扫码/换绑/报废/锁定等 ~20 动作）+ 状态变更能力 |
| planning | production_orders, materials, material_documents, material_piece_codes, craft_routes, craft_route_versions, craft_operations, craft_stages, craft_parameters, craft_io_rules, craft_fixtures, production_batches(+operations/processes), work_orders, work_order_stages, work_order_links, work_order_reports, production_schedules, material_requisitions, finished_product_records | ~60 | 批次 9 命令、工单 ~12 命令、排产/工位转移、MOM 查询套件 |
| dispatch | dispatch_sub_tasks(合并 v3), material_car_sub_tasks, upper_link_records, cavity_records, scheduler_runs, cnc_occupancy_reservations, moying_executions | ~30 | 调度周期触发、人工建单、子任务状态推进、预约管理、调试触发（v3） |
| machining | cnc_machining_records, steps, events, action_configs, macro_bindings, fixture_configs, fixture_operations, operation_claims | ~25 | 建单/启动/重试/跳步/完成确认/中止 + 步骤链编排（编排能力）+ 治具 |
| transport | transport_tasks, agv_info, agv_alarm_records | ~12 | 任务生命周期 5 态 + 叫车策略 + 回调受理 |
| iotops | cnc_connections, cnc_agents, runtime_snapshots, alarm_events, cnc_commands, program_files, macro/block_whitelists, tool_life 4 表 | ~35 | 连接/Agent 管理、快照查询、命令提交（high+审批）、程序上下传、白名单、刀具台账、看板 |
| 集成层 6 个 | （内部表：回调收件箱、命令队列等） | ~15 | 每个集成：配置能力 + 回调受理能力 + 健康查询 |

合计估算 **~220 个能力、~55 个实体、~40 张业务表**。每模块按 example/projects 模式交付完整工件链（Definition/Entries + entity 声明 + 迁移 + sqlc query + 装配 + 前端 feature + i18n）。

## 3. 数据迁移策略（按决策：历史数据不保留）

1. **不做全量 ETL**；切换日只做**主数据初始化**：lines/cncs/racks/locations/material_cars/pallets 物理台账、materials/craft_routes 主数据（可选，从旧库一次性筛选导出为种子 SQL 或人工录入）。
2. 主数据初始化脚本要求：幂等（可重跑）、字段映射表逐条评审（中文状态串 → 枚举键）、不迁移任何运行中状态（托盘 dispatch_status、工单阶段等全部按初始态落库）。
3. **切换前提：旧系统停产窗口内清空现场在制**（在制托盘/料车/加工单走完旧流程或人工复位），避免两系统状态分歧——这是"不迁移数据"方案的关键约束，需与车间确认可行。
4. 旧 MySQL 只读归档保留（满足追溯需要时提供只读查询通道，不在本期范围）。

## 4. 接口对接方案

| 对接方 | 协议 | 方案 |
|---|---|---|
| CNC Agent（FOCAS2） | HTTP 心跳/长轮询 pull/上报 | 保留 Agent 二进制与协议不变；服务端实现在 integrations/cnc-agent，命令表映射 iot_cnc_commands 模型（幂等键+租约+看门狗） |
| 华中 NC-Link | HTTP + EMQX Edge | 同上，驱动留 Agent 侧；NC-Link API/EMQX 独立部署，地址经 settings |
| PLC Modbus-TCP | 寄存器读写 | integrations/plc-modbus；寄存器地址表从硬编码改为配置（dictionary/settings），逻辑地址键名保留旧语义（MW500 系列映射不变） |
| 海康 RCS | HTTP + 回调 | integrations/hik-rcs；回调路由保留旧路径（/api/agvCallback 等）为集成层入口，转能力受理 |
| 墨影 MCR | HTTP openAPI + 回调（nonce） | integrations/moying-mcr；密钥走平台 secret/环境引用不落库 |
| 外部 MES | inbox/outbox | integrations/mes；业务映射表保留 ksb_mes_business_mapping 语义 |
| 一码通 | TDS 只读 | integrations/ymt-doc 能力，连接池化 + 凭据环境变量 |
| 机台上位机 | HTTP GET+body | integrations 内出站客户端 + upper_link 幂等记录 |

## 5. 前端方案

- 页面映射（~55 → 保留约 35）：resource/*、automation+dispatch 调度控制（V3 主控）、mom/*（订单/工单/工艺/物料/追溯）、iot/*（连接/控制/刀具/墨影/治具）、transport、dashboard 大屏、system 管理页由平台治理取代；舍弃 v1 调度与调试页、mock 页。
- **保留移动端：CNC 控制（/mobile/cnc-control）、V3 任务控制（/dispatch/material-car-control 移动形态）**，React 响应式实现，凭据三要素替换为平台登录 + 审批。
- 所有按钮走生成 capability SDK；装夹台终端（全屏终端页）为独立 feature。

## 6. 分阶段实施计划

| 阶段 | 内容 | 估算 | 出口标准 |
|---|---|---|---|
| P1 骨架 | resource 模块全链（实体/迁移/能力/前端/i18n）打通样板 | 2-3 周 | resource 模块 ci-fast 通过，样板评审 |
| P2 主数据与管理面 | planning 主数据（订单/物料/工艺/治具）、iotops 管理面、transport 主任务 | 4-6 周 | 各模块能力+页面交付，权限两级角色生效 |
| P3 调度与执行闭环 | dispatch v3 + machining 步骤链 + 集成层（PLC/Agent/海康/墨影） | 6-8 周 | 仿真环境（mock 驱动 + PLC 模拟）全链路：工单→排产→调度→上下料→加工单→运输 |
| P4 真机联调 | FOCAS2/PLC/海康/墨影/MES 真实环境联调，演练模式开关验证 | 3-4 周 | 真机跑通完整生产循环；机床控制审批链生效 |
| P5 验收与切换 | 功能验证清单全过、主数据初始化、旧系统停产清空在制、切换 | 2-3 周 | 见第 7 节验证方案 |

**总计约 17-24 周**（1-2 名全栈 + 集成支持；精确到人日需 P1 后按能力粒度盘点，估算公式：新建能力 ~3-10 人日/个，前端 ~1-3 人日/页）。

阶段间依赖：P3 依赖 P2 的主数据与设备接入配置；P4 依赖外部环境可用（见 02 文档第 5 节待确认项）。每阶段按变更批次集中跑测试，阶段验收 `make ci-fast`，触及表结构加 `make test-integration`；浏览器验收按现行暂停指令只跑对应模块 spec 并如实报告未覆盖集。

## 7. 验证与迁移（切换/回滚）

**功能验证**：按旧功能点 ↔ 新能力 ↔ 测试用例三方对照表逐项验收（来源：01 文档各上下文动作清单，扣除舍弃项）；重点专项——①调度周期决策正确性（对照 schedulerv3 overview 规则逐条）；②加工单步骤链与监控判定；③回调幂等（重复/乱序/迟到回调）；④机床控制审批与演练模式；⑤两级权限的允许/拒绝/跨租户用例。

**切换步骤**（建议一个停产周末窗口）：
1. 旧系统停写、清空在制（约束见第 3 节）；
2. 主数据初始化脚本执行 + 抽样人工核对；
3. 新系统冒烟（调度周期空转、Agent/PLC 连接、看板数据）；
4. 开启生产，旧 MySQL 转只读归档。

**回滚**：切换窗口内新系统出现阻断缺陷 → 停新系统、旧系统恢复写（因历史数据未迁移，回滚前提是**当班新增业务数据废弃重做**——须在切换方案中向车间明示）；P4 真机联调期即以演练模式+仿真压测降低此风险。触发条件：冒烟失败、首日 P0 缺陷、数据核对差异超阈值。

## 8. 风险清单

| 风险 | 应对 |
|---|---|
| 调度 v3 规则细节（锁/预约/门控）翻译失真 | 以 schedulerv3 overview 文档 + 代码为规格，行为测试逐规则覆盖 |
| PLC 寄存器语义/时序现场差异 | P3 仿真 + P4 真机；寄存器表配置化便于现场调整 |
| FOCAS2 仅 Windows，Agent 部署环境依赖 | Agent 架构不变，仅换服务端；提前确认车间 Windows 环境与 DLL 分发授权 |
| 机床控制自动化风险（平台 critical 策略对自动化关闭） | 演练开关保留；审批链在 P4 真机前完成验证 |
| ~220 能力规模的工作量膨胀 | P1 样板评审后按能力粒度重估；查询类能力可批量套模板 |
| 无并行对账，切换风险集中 | 验证清单全过 + 冒烟门槛 + 明确回滚代价 |
