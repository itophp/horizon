---
name: baseline-capability-composition
description: "设计、复用、拆分或排查独立业务动作、Gateway 嵌套调用、Workflow、Graph、ADK、执行方案与 Binding。纯内部计算、传输字段或界面文案调整无需新建能力或流程。"
---

# 能力拆分与组合

分析能力和编排契约前，先用 [Horizon CLI](../../../docs/local-development.md#查询开发契约) 按 `capability`、`workflow` 或 `graph` 查询。用 `--search <词> --jsonl` 发现候选，已知名称用 `--id <名称>`。例如 `./horizon-cli capability --id project.create --fields layer,executor --jsonl` 逐行保留版本和执行器。按明确版本用 `capability get <名称@版本>` 核对定义，可选 `--input`、`--output`、`--policy`。按执行器引用用 `workflow get <名称@版本> --steps` 查步骤，核对结果映射、事件时读完整定义。类型结构用 `schema [名称@版本]`。二进制过期时用 `go run ./cmd/horizon-cli` 加相同参数，再用源定义与候选校验确认业务语义。

## 确定动作和边界

1. 按[用例](../baseline-feature-development/SKILL.md#编码前的能力与完整流程确认)查[部署装配](../../../docs/builtin-plugins.md)、模块 `Entries()`、调用方和测试。对照版本、权限、范围、Schema、事务与事件。优先直接复用完整动作，已有原子动作能组合时经 Gateway。确有独立业务语义缺口时在所属模块注册一次。
2. 按[拆分规则](../../../docs/capability-composition.md)判断复用、权限差异和聚合。原子能力持有写入、范围和事件，编排能力只做投影与组合，禁止直接读写业务表。HTTP、页面、Agent、MCP 复用同一动作。纯计算和基础设施工具按现有接口复用，避免纯透传层。
3. 确定 `Layer`、`Kind`、`Reads/Writes`、`Effect`、实体和状态转移。明确读写依赖、重试条件与不可逆副作用。核对输入输出、`Authority()`、来源、风险审批、幂等、审计和中英文标签。策略组与实际授权点见[权限决策](../../../docs/decisions/019-capability-permissions.md)。
4. 默认与固定版本都由 Gateway 决定发现和调用，业务目录与数据范围差异必须为零。需要凭证时单独接入原会话，禁止隐藏业务工具。反向核对 AI 独有能力，再从人工可执行的业务动作反查 AI 入口的目录、工具加载和实际调用。按[同权验收](../../../docs/development-rules.md#人与-ai-同权验收)复用同一能力与授权点，保留资源、字段范围及原有业务审批。不得用来源、标签、工具过滤或独立能力额外限制 AI 或绕过授权。发现差异逐项说明理由和影响，取得用户明确确认。

## 能力互调

1. **身份**：用外层同一 `ctx` 调 `Invoke`，内层拿到同一 Principal；不提权、不换租户。
2. **来源**：内层 `Origin` 由 Gateway 强制 `OriginCapability`（按自动化处理：`high` 要确认、`critical` 被拒）。禁止传 `OriginHumanUI` 或 `OriginApproval` 逃过审批。
3. **深度**：`TriggerDepth + 1`、`CorrelationID` 透传、`CausationID` 指向父调用；超 `MaxDepth` 直接失败。
4. **幂等**：内层写能力的键由父能力/版本、父调用幂等键和动作槽确定性派生（`gateway.ChildKey(ctx, actionSlot)`），禁止随机值或时间戳。
5. **事务**：能力边界即事务边界。**`TxExecutor` 内禁止调 Gateway**（第二个事务 + 行锁交叉可死锁）；要组合就把编排能力写成非事务 `Executor`。
6. **事件**：内层产出的事件就是事实，外层不得重复声明同一事件类型；只读编排声明 `ReadOnly: true`。

私有步骤使用 `internal-only`、`parent:<能力名>@<版本>`。核对注册时父能力存在且为编排层，Gateway 运行时校验可信父调用和来源。人和 AI 均从授权的父动作进入。覆盖直接调用、冒用父版本、权限不足、跨租户、超深与重放。

## 选择执行方式

按[执行方案](../../../docs/agent-workflow.md#能力与执行方案开发闭环)和[引擎选型](../../../docs/agent-workflow.md#eino-选型与人工节点)区分四种路径。

- 处理器默认 Direct V1。同步无等待组合用非事务 Go Executor，不需要额外的租户方案。
- 具名能力声明 `workflow:<名称>@<版本>` 时由同一插件提供固定 Workflow，不再挂 Handler。默认方案随能力版本派生，受理后可返回 `executing` 与 `invocationId`。按调用记录查终态，参考 [project.create](../../../docs/capability-invocation-walkthrough.md)。
- 独立流程入口按其契约使用 `runId`。跨请求等待用 Eino Workflow，按引用或 DependsOn 定顺序，Reads/Writes 查冲突。循环或只读重试用有界 Graph，受限工具决策用 ADK Runner。模型输出先校验，确定性能力负责改状态。业务人工任务须核实决定者、权限、版本和恢复，区分 Gateway 风险审批。
- 替代 Workflow Plan 核对目标资格、同输入、Native 结果及模板限制。Graph Plan 仅用于契约完全一致的兼容只读能力。Native 和固定方案调用走 Gateway。发布与绑定分开，授权的 bind/rollback 使用当前 expectedRevision，进行中调用与审批保留原版本。

## 校验

运行源为部署注册的 Go 定义。候选文件用 `./scripts/go.sh run ../cmd/workflowcheck -file <文件>` 离线检查（工作目录 `foundation/`），无注册或执行效果。按[生成范围](../../../docs/development-rules.md#执行检查)从源生成，执行 `check-entities`、`check-workflows` 及受影响的生成检查。以真实入口、权限负例、失败恢复、重复事件和结果来源验证接入，见[测试矩阵](../../../docs/testing.md)。
