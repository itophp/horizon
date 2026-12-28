---
name: baseline-application-runtime
description: "定位 Horizon 应用或页面的真实路由、版本、Provider、Action 与布局，选择 Runtime 贡献、在线配置、注册组件或原生入口。仅改现有翻译键时直接走 i18n。"
---

# Application Runtime 开发

固有功能按 [ADR 019](../../../docs/decisions/019-capability-permissions.md) 核对应用、页面、Provider 与动作。用显式成员能力声明和 `authenticated` 受众，无角色成员不依赖普通权限列表。受权动作继续按精确版本的能力名投影并通过 Gateway 验权。

分析应用或页面 Schema 时，必须先用 Horizon CLI。用 `./horizon-cli application` 或 `./horizon-cli page` 发现条目，批量读取完整定义时加 `--full`。用 `./horizon-cli application schema <app[@version]>` 或 `./horizon-cli page schema <app/page[@version]>` 读取具体协议、页面树、Provider 和动作绑定。分析动作引用时继续用 `./horizon-cli capability schema <name@version>`。二进制与工作树不一致时，从根目录用 `go run ./cmd/horizon-cli` 执行相同参数。
分析应用或页面前，先用 [Horizon CLI](../../../docs/local-development.md#查询开发契约) 的 `application` 或 `page` 命令，加 `--search <词> --fields route,title --jsonl` 查找路由。已知标识用 `--id` 列出各版本。按选定版本用 `application get <app@版本>` 或 `page get <app/page@版本>` 核对协议、页面树、Provider 和动作绑定。按动作引用用 `capability get <名称@版本>` 核对能力。需要类型或布局属性说明时用 `<类型> schema [标识@版本]`。二进制过期时用 `go run ./cmd/horizon-cli` 加相同参数。

CLI 展示当前部署编译候选。对照 `deployment/register.go`、插件构造、应用版本、页面定义、`apps/web/src/app/router/router.tsx` 和实际 Web 插件。先确认是 Runtime、专用组件还是原生路由。例如项目页面由 Go 贡献，Web 插件还负责翻译和权限标签。在线状态另查租户安装、已发布快照与当前用户权限。

先读 [Runtime 开发规范](../../../docs/application-runtime-development.md)、[数据库版本实施记录](../../../docs/application-runtime-database.md)及目标目录 AGENTS。业务贡献在 [applications](../../../applications/AGENTS.md)，底座协议、授权投影和装配见 [foundation](../../../foundation/AGENTS.md)，渲染和可信组件见 [apps/web](../../../apps/web/AGENTS.md)。通过 baseline-feature-development 路由其余涉及层。

1. 检查已有能力、实体、应用贡献及授权环境中的当前已发布定义。按[页面组合规则](../../../docs/application-feature-standards.md#页面布局与组件)核对目标路由、Schema 与受影响区域，优先复用 ApplicationRuntime 和已有组件。若需混合页面或完全自定义页面，先说明缺口和自定义范围，获得用户明确授权后才能实施。无数据库访问时区分离线定义与实际租户版本。
2. 新建页面或更改空间布局时，从 CLI 或设计器查看对应版本的 Grid/Stack 契约，按[容器布局协议](../../../docs/application-runtime-development.md#容器布局-11)声明父容器间距和断点。已有能力和可信组件足够时，贡献或修改声明；缺少能力或组件时回到所属模块开发。
3. 部署贡献以原模块手写源为准，Go 契约生成 TS/Zod 和示例；租户定制以数据库已发布不可变版本为准。禁止直接写版本表、手改生成产物或把定制自动反写部署基线。
4. Provider 和 Action 引用固定能力版本，执行经 Gateway。创建/编辑独立绑定，字段类型、授权投影、引用 Provider、输入映射及资源预算按实际契约核对；定义不能扩权。
5. 配置修改形成候选，绑定父版本与修订，校验后展示精确差异和只读预览。第四级版本由服务端分配；Agent 不自行发布，人工发布绑定版本/摘要/修订。业务应用的部署升级不得覆盖定制，先做兼容检查与三方合并；平台托管的基本应用（见 `foundation/runtime/app/base_applications.go`）不可由租户安装、停用、卸载、升级或定制，reconcile 自动对齐部署基线。
6. 生效验证覆盖安装/权限、旧表单和工具失效、资源释放及重启保留。

核对 [应用版本策略](../../../docs/application-runtime-database.md#应用版本策略) 时区分部署候选、租户实际安装、已发布版本和 [`./horizon-cli start`](../../../docs/local-development.md#本地启动) 启动的开发 API 进程内摘要。开发模式同号改动不会发布正式版本，验证授权和旧请求失效时使用页面实际摘要。

**默认所有的表单都需要支持 AI 表单组件。** 新建或修改表单时，Runtime 标准表单配置 `aiAssistant`，可信表单复用 Web 端 `AIFormAssistant`。为每个表单声明可送入模型的输入和可回填的字段，通过 Gateway 校验授权和回填内容。凭证等敏感字段排除在输入和回填范围之外。提交由用户触发，AI 不可用时仍可手工完成表单。详见 [内嵌 AI 组件](../../../docs/application-runtime-development.md#内嵌-ai-组件)。
新建业务表单默认支持 AI。变更 AI 输入、回填或相关字段时复核数据范围。仅修改现有翻译、间距或样式时保留原数据流，认证和专用入口先查自身契约。Runtime 标准表单配置 `aiAssistant`，可信表单复用 Web 端 `AIFormAssistant`。为每个表单声明可送入模型的输入和可回填的字段，通过 Gateway 校验授权和回填内容。凭证等敏感字段排除在输入和回填范围之外。提交由用户触发，AI 不可用时仍可手工完成表单。详见 [内嵌 AI 组件](../../../docs/application-runtime-development.md#内嵌-ai-组件)。

开发或生成任何使用 `batch-import` 的页面时，必须提供真实可下载的 Excel 模板，并在组件上配置必填的 `templatePath`。路径使用同站点绝对路径，模板表头与字段或表头映射一致。启用 AI 导入的页面同样需要模板。交付前验证该路径能下载并用标准模式解析。

只改规范执行 check-rules；在线纯配置使用候选校验和授权生效验证；引擎/契约/组件代码在阶段验收执行 ci-fast，按 SQL/安全影响追加检查。生成、离线通过、候选保存、发布及线上生效分别报告，浏览器沿用根规则。

涉及页面生成、布局或视觉优化时，使用 [baseline-ui-design](../baseline-ui-design/SKILL.md) 按改动范围评审。实景验证遵守[浏览器执行范围](../../../docs/testing.md#浏览器执行范围)，未执行时标明证据缺口。工程 Skill 不代表在线设计模型已加载规则。
