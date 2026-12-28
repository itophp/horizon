<h1 align="center">
  <img src="docs/assets/horizon-cover-ai-native.png" alt="Horizon · AI-Native Application Framework" width="100%" />
</h1>

<p align="center">
  <strong>简体中文</strong> · <a href="README.en.md">English</a>
</p>
<p align="center">
  <a href="#系统架构">系统架构</a> ·
  <a href="#一次任务指派是怎么完成的">运行流程</a> ·
  <a href="#在本地跑起来">快速开始</a> ·
  <a href="#开发自己的应用">开发指南</a>
</p>

**Horizon 是一套用 Go 和 React 构建企业应用的 AI 原生框架。** 你可以把一项业务操作写一次，既让人在网页上完成，也让 Agent 在授权范围内代办。

仓库里有一套可以直接运行的多租户系统。登录后，你可以在同一个工作区里管理项目、收发邮件、查阅知识库、使用 AI 助手，管理员可以为不同团队配置应用和角色。

拿内置的项目管理应用来说。假设你负责一家新店的上线，明天就要验收，你想知道还有什么事会拖住进度。配置好模型后，打开项目详情里的 **任务阻塞**，AI 会根据项目状态和你有权查看的任务，列出最多三项风险并说明理由。

其中一项是「支付联调」。你可以打开任务，点 **指派**，选中项目成员小林。也可以直接在 AI 工作台里说一句。

> 把新店上线项目里的「支付联调」交给小林。

如果你习惯用自己的 AI 客户端，还可以通过模型上下文协议（MCP）发起指派。**这三个入口最终调用同一段项目代码。** 如果小林还没加入项目，换哪个入口都无法把任务指派给他。

Horizon 把「指派任务」这样的动作称为 **业务能力（Capability）**。项目应用声明它接受哪些参数、返回什么结果、需要什么权限。页面把能力绑定到按钮，Agent 把它当作工具，工作流也可以用它完成一个步骤。

## 系统架构

Horizon 的后端是一个 Go 服务。项目、邮箱等应用以插件形式编译进来，共用身份、权限、审批、事件和存储服务。前端用 React 渲染应用页面，Goa 负责 HTTP 接口，Eino 负责工作流和 Agent 的执行。

![Horizon 系统架构。业务页面、AI 工作台和远程 MCP 进入同一个能力网关，再由网关调用业务应用或启动编排。](docs/assets/horizon-capability-gateway.svg)

**「指派」按钮和助手的工具从哪里来？** 服务启动时，项目插件注册业务对象、能力和页面。打开任务页面时，应用运行时（Application Runtime）根据租户生效的页面定义展示字段和按钮。助手则从能力目录里获取当前身份和场景允许使用的工具。请求到达能力网关（Capability Gateway）后，网关查找对应版本，核对身份、参数和权限，决定执行、等待确认或拒绝。

**图里为什么有一条箭头指回网关？** 指派任务只需运行一个 Go 处理器。创建项目则可以由工作流分两步完成，先校验编号，再创建项目。流程负责安排顺序，每一步调用业务能力时都要重新经过网关。这样，即使流程暂停几天后才收到人工确认，继续执行时也会重新核对权限。

[查看完整分层架构](docs/architecture.md) · [实体、数据契约与能力](docs/assets/horizon-entity-schema-capability.svg) · [插件如何装配](docs/builtin-plugins.md)

## 一次任务指派是怎么完成的

回到「支付联调」。小林打开任务时，可能看到负责人已经是自己，下面却还写着「暂无任务简报」。这两个结果来自不同的处理过程。

![任务指派与交接简报的运行流程。指派提交后即可返回成功，后台再根据事件和当前权限尝试生成简报。](docs/assets/horizon-task-handover.svg)

### 什么时候算指派成功？

假设任务 ID 是 42，小林的账号 ID 是 7。页面上的「指派」动作绑定 `project.task.assign`，Agent 和远程 MCP 使用工具名 `project_task_assign`。传给项目应用的业务参数相同。

```json
{ "id": 42, "assigneeId": 7 }
```

网关先核对你有没有指派权限。[项目应用](applications/projects/task.go)再检查你能否访问这条任务，以及小林是否属于这个项目。通过后，系统把负责人改为小林，并把 `project.task.assigned` 写入待发布事件表（Outbox）。这两件事在同一个 PostgreSQL 事务中提交。

**提交成功，指派就已生效。** 此时用户可以离开页面。即使没有配置模型，团队也能继续管理项目和任务。

### 交接简报从哪里来？

后台的 [Relay](foundation/kernel/outbox/relay.go) 把事件写入日志并通知订阅者。系统预置的[任务简报策略](deployment/database/init.sql)会请 Agent 替小林整理三件事。

> 这项任务要达成什么目标？接手的第一步需要什么？最大的风险在哪里？

[触发器](foundation/ai/triggers/engine.go)按事件去重，重新检查**指派人**在当前租户的权限。模型可用且工具范围允许时，Agent 可以通过 `project.task.get` 读取任务，再通过 `project.task.brief.record` 保存简报。小林可以在任务详情的 **任务简报** 里查看。

如果给这个事件绑定了只读 Agent，它可以分析任务，却没有写入简报的权限。排查时可以分别查看指派记录、事件日志和 AI 运行记录。

## AI 能看到什么，又能替你做什么？

开发者可以为页面上的每个 AI 功能指定它能看什么、能做什么。以刚才的项目为例，三个位置用到的上下文各不相同。

| 在哪里使用 AI | 它能看到什么 | 谁决定下一步 |
|---|---|---|
| 项目列表的「AI 风险」 | 项目状态、截止日期、逾期任务数 | AI 标出风险和依据，项目经理选择要跟进的项目 |
| 项目详情的「任务阻塞」 | 当前项目状态和可见任务的标题、状态、截止日期 | AI 提出最多三项可能的阻塞，项目经理决定如何处理 |
| 任务表单的「起草任务描述」 | 标题、优先级、截止日期 | AI 提供可编辑的草稿，用户采纳、修改并保存 |

这些范围写在[项目页面定义](applications/projects/runtime_v3.go)里。在一个[隔离测试](tests/integration/runtime_managed_agent_test.go)中，我们让绑定到「任务阻塞」的 Agent 尝试读取另一项目。即使模型传入了另一个项目的 ID，服务端也只返回当前项目允许读取的任务信息，连任务的私有描述都没有发给模型。

**同一账号换个入口，可用的操作也会变。** 网页上的临时授权不会传给 Agent 或个人远程 MCP。需要本人补录密码的操作可以使用绑定当前会话的安全表单，远程客户端无法代填。

如果你准备接入外部工具，[个人远程 MCP](docs/mcp-operations.md) 让外部客户端调用 Horizon，[出站 MCP](docs/security.md#出站-mcp-连接) 让 Horizon 的助手调用已发布的外部工具。[WebMCP](docs/security.md#页面-webmcp) 则供配对的本机客户端与当前页面交互。

## 在本地跑起来

仓库自带一个可以逐步观察的流程。你可以先让它创建一条记录，在归档前停下来，等你确认后再继续。这个例子无需接入模型，也不用先准备项目成员。

在 macOS 或 Linux 上准备 Git、Go 1.27.3、Node.js ≥ 22.23.2、pnpm 10.14.0 和带 Compose 的 Docker。已有仓库可从根目录的 `go build` 开始。Windows 用户见[本地开发](docs/local-development.md#horizon-cli)。

```sh
git clone https://github.com/itophp/horizon.git
cd horizon
go build -trimpath -o horizon-cli ./cmd/horizon-cli
test -f .env || cp .env.example .env
```

**首次启动前，给工作区设置一把本地加密密钥。** 流程靠它加密保存进度。如果 `.env` 中的 `SETTINGS_ENCRYPTION_KEY` 为空，执行 `openssl rand -base64 32`，把输出填到等号后。已有密钥请保留，不要提交到 Git。

确认 `DATABASE_URL` 指向本地开发库。终端环境变量优先于 `.env`。`bootstrap` 会初始化空库，或对已有的 Horizon 库执行结构更新。

```sh
./horizon-cli install
./horizon-cli db-up
./horizon-cli bootstrap
./horizon-cli start
```

使用[示例配置](.env.example)初始化空库时，本机开发账号为 `admin`，初始密码为 `111111`。也可以在首次初始化前[自定义管理员凭据](docs/local-development.md#账号与权限)。

1. [登录工作区](http://127.0.0.1:5173/login)，打开[流程示例测试](http://127.0.0.1:5173/example)，点击 **一键运行基础测试**。
2. 等待「人工确认归档」。此时示例记录已经创建，归档操作还在等待你的决定。
3. 点击 **确认执行**，观察同一次运行继续并完成归档。取消流程会保留已创建的记录。

想看 Agent 加入这条流程，可以在 [AI 配置](http://127.0.0.1:5173/ai-settings) 中配置并启用模型，用具有助手权限的账号点击 **运行完整测试（含 Agent）**。评审节点只允许 Agent 读取示例记录。评审结束后，流程仍会等你确认归档。[查看这两个流程的源码](applications/example/workflows.go)

<details>
<summary>检查服务、查看日志或停止本地环境</summary>

`db-up` 启动 PostgreSQL 和 Redis Stack，`start` 在后台启动 Go API 和 Vite。以下命令从仓库根目录执行，停止容器会保留数据卷。

```sh
./horizon-cli status
./horizon-cli logs --tail 50
./horizon-cli stop
./horizon-cli db-down
```

</details>

## 开发自己的应用

如果你准备做工单系统，可以对照[项目应用](applications/projects/)的「指派任务」来实现「派发工单」。先想清楚谁能接单、接单后哪些字段发生变化，再决定哪些页面和 Agent 可以发起这个动作。

- **业务对象和规则**放在 `applications/`。用 [Entity](docs/entity-model.md) 描述对象、关系与状态，在[模块](applications/projects/module.go)的 `Entries()` 中声明动作的参数、结果、权限与事件。[插件](applications/projects/plugin.go)负责注册，[部署层](deployment/register.go)选择启用哪些插件。
- **页面**用 [Application Runtime](docs/application-runtime-development.md) 声明表单、数据来源和按钮绑定。React 组件在 [apps/web](apps/web/) 中实现。设置、字典、文件和通知可直接[复用平台服务](docs/shared-capabilities.md)。
- **跨步骤的工作**可以参考[创建项目的流程](applications/projects/workflows.go)。需要等待、恢复或组合多个动作时，再选择合适的[执行方案](docs/agent-workflow.md#能力与执行方案开发闭环)。

### 不启动服务也能查能力

只要构建了 CLI，就可以在仓库根目录对比任务指派和项目创建。

```sh
./horizon-cli capability get project.task.assign@1.0.0 --input --output --policy
./horizon-cli capability --id project.create --fields layer,executor --jsonl
./horizon-cli workflow get project-create@1.0.0 --steps
```

`project.create@1.0.0` 直接调用 Go 处理器。`project.create@2.0.0` 的默认工作流按顺序校验编号、创建项目。收到 `executing` 后，用 `invocationId` 跟踪这次能力调用。前面从示例页面独立启动的流程则使用 `runId`。

CLI 反映构建时注册的定义。排查线上行为还要核对租户已安装的应用、发布版本、执行方案绑定和当前账号的权限。详见[一次能力调用的逐层剖析](docs/capability-invocation-walkthrough.md)。

**深入阅读**　[安全与授权](docs/security.md) · [知识库](applications/knowledge/) · [记忆中心](docs/memory-center-development.md) · [测试与验收](docs/testing.md) · [编码 Agent 指南](AGENTS.md)

**架构图解**　[任务闭环](docs/assets/horizon-task-loop.svg) · [调用时序](docs/assets/horizon-harness-action.svg) · [人工审核分支](docs/assets/horizon-human-review.svg)

## 开源协议

Copyright (C) 2026 Horizon contributors

Horizon 采用 [GNU General Public License v3.0 or later](LICENSE)（`GPL-3.0-or-later`）。第三方依赖及随附内容保留各自的许可证与版权声明，见[第三方源码说明](docs/licenses/README.md)。
