---
name: baseline-entity-model
description: "新增或修改业务实体、物理字段、关系、状态转移、能力引用的对象，或排查 check-entities 诊断。纯展示文案、DTO 名称调整不自动改变实体。"
---

# 实体模型

先查[实体模型](../../../docs/entity-model.md)和所属模块，沿 `entity_<name>.go`、`Entities()`、插件或平台装配核对声明。聚合器只汇总。改表、列或查询时配合[数据库流程](../baseline-database-change/SKILL.md)。

- 按实际业务操作确定主 `Entity` 和涉及的 `Entities`，后者非空时必须含主实体。业务对象不能按输出形状猜测。没有持久对象的技术操作先核对现有契约，不为消除诊断虚构实体。
- 字段区分 `business`、`system`、`state` 和 `reference`。对照列、空值、枚举、JSON 形状和复合外键方向。作用域守卫列与对象引用分开。授权、输入校验和 SQL 过滤各自保留。
- 只有受限状态变化才声明状态机。能力驱动的转移绑定真实能力，worker 独立驱动的转移留空并解释提示。可自由更新的有限取值用业务枚举。新实体同步 [i18n 标签](../../../apps/web/src/i18n/AGENTS.md)。
- 在仓库根运行 `./horizon-cli check-entities`。对照[诊断分类](../../../docs/entity-model.md#12-验证)区分阻断错误、提示、未声明项和已解释缺口。它只核对加载到的 SQL，不能证明真实升级、状态条件或越权隔离。
- 负例用 [metadata 校验测试](../../../foundation/kernel/metadata/validate_test.go)及[转移测试](../../../foundation/kernel/metadata/transitions_test.go)的隔离夹具，按需补受影响场景。不要临时破坏工作树中的真实声明、迁移或生成物。
