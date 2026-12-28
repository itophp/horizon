# 本地开发与工程说明

## 本地启动

需要 Node.js ≥22.23.2、pnpm 10.14.0、Go 1.27.3 和可运行 Compose 的 Docker。Go 可安装在系统；`scripts/go.sh` 会优先使用项目内 `.tools/go`，不会修改系统 Go。精确版本和官方链接见 [版本记录](versions.md)。

```sh
cp .env.example .env
./scripts/go.sh run ../cmd/horizon-cli build-cli
./horizon-cli install
./horizon-cli tools
./horizon-cli db-up
./horizon-cli bootstrap
./horizon-cli start
./horizon-cli status
```

已有工作区升级到本版时，先用旧 CLI 执行 `./horizon-cli stop`，再[重新构建 CLI](#horizon-cli)。首次使用版本策略前执行一次 `./horizon-cli migrate`，为开发库中的安装记录添加版本策略。确认 API 和 Web 端口空闲后执行 `./horizon-cli start`。

`start` 在后台启动 Vite 和 Go API，关闭终端后服务继续运行。日常开发只需启动一次。前端由 Vite 热更新。保存 API 相关 Go 源码、插件清单或嵌入的迁移 SQL 后，后端合并连续保存并自动编译。编译失败时旧 API 继续运行，错误写入后端日志。编译成功后切换进程，期间请求可能短暂中断。新 API 健康检查通过后，Vite 通知页面重新获取数据。用 `./horizon-cli stop` 停止服务。

`start` 启动后端时自动注入 `HORIZON_RUNTIME_DEV=true`。请将 `API_ADDR` 设为回环地址（如 `127.0.0.1:8080`），并将 `DATABASE_URL` 指向开发库。开发模式使用与登录相同的租户。跟随最新版的应用跨版本升级会写入安装历史，同版本开发定义只保留在当前进程内。普通部署按已发布快照运行。详见[应用版本策略](application-runtime-database.md#应用版本策略)。

访问 http://127.0.0.1:5173。API 为 http://127.0.0.1:8080/api/health。Vite 将同源 /api 代理给 Go；不需要开放 CORS。

访问 `/login` 登录。后台提供概览、账号、企业/公司组织、树状部门、角色和权限管理，可新增、编辑、停用和删除（有引用的结构禁止直接删除）。账号支持多角色、独立允许/拒绝与六类数据范围。界面默认暗色，支持浅色切换、中英文及刷新保持；概览统计来自授权范围内的实际数据。

技术验收示例保留在 `/foundation`，架构说明在 `/architecture`。登录与后台的生成 SDK、Query、表单、表格均沿用项目框架。

数据库并非运行公共 health/echo 的必要条件：不设置 DATABASE_URL 时 API 仍可启动；受保护的持久化接口不会假装成功。health 是进程存活检查，不表示数据库 readiness。

## Horizon CLI

从仓库根目录用 Go 构建本机可执行文件。

```sh
go build -trimpath -o horizon-cli ./cmd/horizon-cli
```

Windows PowerShell 使用 `go build -trimpath -o horizon-cli.exe ./cmd/horizon-cli`，执行命令时使用 `.\horizon-cli.exe`。目录查询可在前后端和 PostgreSQL 均停止时执行。二进制读取构建时注册的能力、流程、Graph 和 Runtime 页面。修改定义后重新构建，或用 `./scripts/go.sh run ../cmd/horizon-cli` 加命令参数直接读取当前工作树的定义。

### 克隆新项目

将 Horizon CLI 放到 PATH，然后在希望创建项目的父目录执行。机器需要安装 Git。

```sh
horizon-cli init
horizon-cli init my-project
horizon-cli init --repo git@github.com:itophp/horizon.git my-project
```

`init` 默认从 `https://github.com/itophp/horizon.git` 克隆到当前目录下的 `horizon/`。可指定新目录名，也可通过 `--repo` 使用镜像、分叉或本地 Git 仓库。目标目录必须不存在，父目录必须已存在。克隆完成后进入项目，按[本地启动](#本地启动)配置环境和依赖。

### 查询开发契约

在终端中，`capability`、`workflow`、`graph`、`application`、`page`、`catalog`、`search` 和 `refs` 默认显示表格。管道和重定向保留原 JSON 结构。格式参数可以放在命令前或末尾。自动化调用建议显式指定格式，避免运行环境是否分配终端影响输出。

| 格式 | 适用场景 | 标准输出 |
|---|---|---|
| `--jsonl` | Agent 发现候选、逐条解析和过滤 | 每行一个完整 JSON 对象，无表头和目录外层。没有匹配时输出零行 |
| `--json` | 脚本一次读取整个结果或核对构建信息 | 目录和搜索返回含 `schemaVersion`、`source`、可用的版本控制信息及 `items` 的对象。引用返回数组。无匹配时数组为空 |
| `--table` | 人工浏览或保存表格 | 表头和对齐的列 |

#### 让 Agent 按版本读取契约

先缩小范围，再按版本取所需内容。多行 JSON 要用 JSON 解析器读取，不要把文本匹配的几行当作完整定义。JSONL 可逐行解析，进一步筛选时按对象字段判断。

```sh
./horizon-cli capability --search project.create --fields id,version,layer,executor --jsonl
./horizon-cli capability --id project.create --fields layer,executor --jsonl
```

第一条按关键词搜索，也会匹配子步骤。第二条精确匹配标识，在当前目录中保留同一能力的两个版本。

```jsonl
{"executor":"go:projects.project.create","id":"project.create","kind":"capability","layer":"atomic","version":"1.0.0"}
{"executor":"workflow:project-create@1.0.0","id":"project.create","kind":"capability","layer":"orchestration","version":"2.0.0"}
```

```sh
./horizon-cli capability get project.create@2.0.0 --input --output
./horizon-cli capability get project.create@2.0.0 --policy
./horizon-cli workflow get project-create@1.0.0 --steps
./horizon-cli workflow get project-create@1.0.0
./horizon-cli refs capability:project.get@1.0.0 --jsonl
```

`get` 始终返回一个 JSON 对象。省略选项时 `definition` 包含完整定义。能力的 `--input`、`--output`、`--policy` 可组合，所选内容位于顶层同名字段。CLI 列表与策略里的 `permission` 表示策略组，`authority` 是能力声明的授权点。HTTP 能力目录的同名 `permission` 字段由 [Authority()](../foundation/runtime/transport/capability.go) 填充。以 `project.create@2.0.0` 为例，CLI 的组是 `projects:admin`，授权点是 `project.create`。空组与内核元权限另见[授权决策](decisions/019-capability-permissions.md)。策略同时列出副作用、重试安全性和已声明的资源与委托约束，不能据此判断当前账号已获授权。

流程的 `--steps` 保留每步的版本、依赖、输入映射、补偿等原始声明。核对结果映射或成功事件时读完整流程。多版本对象须用 `id@version` 消除歧义，CLI 不代选版本。

#### 目录筛选和输出字段

```sh
./horizon-cli capability --domain projects --layer orchestration --read-only --jsonl
./horizon-cli capability --risk high --fields title,risk,approval --jsonl
./horizon-cli workflow --search project --jsonl
./horizon-cli graph --jsonl
./horizon-cli application --id projects --fields route,title --jsonl
./horizon-cli page --id projects/project.detail --fields route,title --jsonl
./horizon-cli page get projects/project.detail@2.0.3
./horizon-cli search project --jsonl
./horizon-cli catalog --json
./horizon-cli capability --domain projects --full --jsonl
```

- `--search` 按类型、标识、标题、描述、路由和标签做不区分大小写的子串匹配。`--id` 精确匹配标识，不带版本。`search <关键词>` 跨类型搜索。
- `--domain`、`--layer`、`--risk` 精确匹配能力声明，`--read-only` 只选只读能力。多个条件须同时满足。在 `catalog` 或 `search` 上使用这些条件时只返回能力。
- `--fields` 用逗号分隔，始终保留 `kind,id,version`。可选 `title,description,route,tags`，能力还可选 `domain,layer,risk,readOnly,executor,permission,approval`。条目没有的可选字段会省略。JSONL 默认展示摘要和能力的这些属性。原 `--json` 目录摘要保留原字段，指定 `--fields` 时仅投影 `items`。
- `--full` 批量读取完整定义，默认 JSON，也可用 JSONL。它与 `--fields`、`--table` 互斥。`refs` 每条引用保留 `kind,owner,location,target`。

#### 查看类型结构与校验流程

```sh
./horizon-cli capability schema project.get@1.0.0
./horizon-cli workflow schema project-analysis@1.0.0
./horizon-cli graph schema
./horizon-cli application schema projects@2.0.3
./horizon-cli page schema projects/project.detail@2.0.3
./horizon-cli validate workflow docs/generated/workflows/project-analysis.workflow.json --json
```

`schema` 始终返回单个 JSON 对象。`schema` 字段描述类型，传入标识时 `entry.definition` 包含对应注册定义。Workflow 结构来自现有 Workflow 规格，其余类型由注册使用的 Go 类型推导。源定义缺少字段说明时以所属模块源码为准。运行时仍会检查引用、权限和业务语义。目录反映构建时配置，租户发布版本、执行方案绑定与账号权限以运行环境为准。

### 管理本地服务

### 管理开发服务

Windows、macOS 和 Linux 上使用以下三个命令管理后台开发进程。每个命令都可指定 `all`、`backend` 或 `frontend`，省略目标等同于 `all`。

| 命令 | 用途 |
|---|---|
| `./horizon-cli start` | 启动前后端并开启热更新 |
| `./horizon-cli status` | 查看前后端进程状态 |
| `./horizon-cli stop` | 停止 CLI 启动的前后端进程 |

例如，只重新加载后端的环境变量时执行以下命令。

```sh
./horizon-cli stop backend
./horizon-cli start backend
./horizon-cli status backend
```

`start` 返回后，后端首次编译或切换 API 时，`status` 显示 `starting`，健康检查通过后显示 `running`。首次编译失败时显示 `build_failed`，修复并保存后会自动重试。已有 API 可用时，编译失败保留 `running`。重复执行 `start` 只启动尚未运行的一端。

后端编译和运行日志位于 `.local/horizon-cli/backend.log`，前端日志位于 `.local/horizon-cli/frontend.log`。`stop` 只停止当前工作区由 CLI 启动的服务，保留日志。Windows 上启动和重载使用无窗口子进程，停止时清理整个服务进程树。

以下变化需要手动处理。

- 修改 `.env` 后，对受影响的服务依次执行 `stop`、`start`。调整 API 地址时也要让前端重新读取代理配置。
- 修改 CLI 源码后，先 `stop`，再[重建 CLI](#horizon-cli) 并 `start`。
- 改动契约或生成输入后，按[生成和验证](#生成和验证)执行 `./horizon-cli generate` 和 `./horizon-cli check-generated`。
- 平台数据库迁移需手动执行 `./horizon-cli migrate`。应用自有迁移沿用应用安装、升级和卸载流程。

### 检查本地环境

第一次启动前运行 `pnpm install --frozen-lockfile`，并准备已迁移的 PostgreSQL。Docker Compose 仅用于需要它来运行本地依赖的环境，例如 `docker compose up -d --wait postgres`。

```sh
./horizon-cli env check
./horizon-cli env configure
./horizon-cli start                     # 后台启动，等 HTTP 可访问后返回
./horizon-cli status                    # 分别显示进程、HTTP、PID、运行时长及监听地址
./horizon-cli start backend -v          # 实时查看本次启动日志
./horizon-cli start frontend --timeout 90s
./horizon-cli logs backend --tail 50
./horizon-cli logs -f                   # 跟踪前后端，Ctrl+C 仅退出查看
./horizon-cli logs frontend --previous  # 上一次归档
./horizon-cli stop
```

CLI 直接启动 Go API 和本地 Vite。第一次启动前运行 `pnpm install --frozen-lockfile`，并准备已迁移的 PostgreSQL。Docker Compose 仅用于需要它来运行本地依赖的环境，例如 `docker compose up -d --wait postgres`。

`env check` 检查 Go、Node.js、前端依赖、端口配置和数据库连通性。可用 `env check backend` 或 `env check frontend` 只检查一端。启动后端发现 `DATABASE_URL` 缺失时，交互终端会提示输入，并将配置保存在根目录 `.env`。显式 `--json` 启动或标准输入非终端时，缺少数据库配置直接报错。自动化调用可以通过进程环境或 `.env` 提供配置。进程环境优先，连接字符串输入时隐藏，检测结果只显示状态。

`REDIS_URL` 可选。配置后，CLI 会检查 Redis 连通性，API 知识库向量检索会使用该地址。留空时 API 使用系统设置的 `knowledge.vector.url`，基础前后端可以启动。前端默认监听 `127.0.0.1:5173`，可通过 `WEB_PORT` 调整。代理默认使用 `API_ADDR`，也可显式配置 `API_PROXY_TARGET`。

### 启动与排障

`start` 先检查环境。CLI 启动前检查监听地址，启动后核对受管进程身份、后端 `/api/health` 的请求 ID 与本次日志，或前端首页响应与本次 Vite 公布的 URL。HTTP 可访问不代表数据库、登录或所有业务接口可用。服务命令只管理 CLI 启动的进程。停止 Windows 服务会终止整个服务进程树。

每个新进程默认最多等待两分钟，可用 `--timeout 90s` 指定时长。子进程提前退出时命令返回非零，展示本次日志末尾最多 20 行和后续排查命令。超时或中断等待后，仍存活的进程保持受管，可用 `status` 检查或 `stop` 停止。部分失败时其他服务保留其实际状态。旧记录缺少启动地址和时间时，状态表显示未知，下一次启动会记录这些信息。

`logs [all|frontend|backend]` 默认显示每个服务最近 100 行。`--tail N` 指定行数，`-f` 或 `--follow` 跟踪新输出及重启后的新日志，`--tail 0 -f` 只看新行。`--previous` 读取上一次归档，不能同时跟踪。当前日志保存在 `.local/horizon-cli/<service>.log`，启动新进程前按 UTC 时间轮转至 `.local/horizon-cli/logs/<service>/`，不自动删除历史。首次升级时归档可能包含旧版累计的多次启动记录。CLI 查看和故障摘要会遮蔽常见凭证、连接串和认证头，磁盘文件保留子进程原始输出，分享前请检查敏感信息。

### 终端与脚本输出

服务、环境和 `commands` 在终端使用可读格式，重定向、管道或显式 `--json` 时保留原 JSON 结构。契约目录支持表格、JSON 和 JSONL，详见[查询开发契约](#查询开发契约)。日志默认为文本，`logs --json` 每行一个 JSON 对象。进度和错误写入标准错误，显式 `--json` 关闭进度。脚本应检查退出码，预检失败时可能没有标准输出，进程启动失败时仍可能返回服务状态数组。

`-v` 或 `--verbose` 展开启动日志和嵌套任务，`-q` 或 `--quiet` 隐藏 CLI 进度，`--no-color` 或 `NO_COLOR=1` 关闭 CLI 颜色。工程任务沿用子工具的输出和退出码，组合任务报告步骤、耗时和失败位置。向 `ci`、`test-e2e` 等透传参数的命令传入 CLI 选项时，将选项放在命令名前。

```sh
./horizon-cli status --json
./horizon-cli env check backend --json
./horizon-cli logs backend --tail 20 --json
./horizon-cli --verbose build
```

## 生成和验证

开发内置应用时先用 `./horizon-cli scaffold plan --spec internal/scaffold/testdata/readonly.json` 在标准输出审阅只读样例。指定 `--out` 时只创建新计划文件。`scaffold apply --plan <文件>` 只写新模块，跨目录补丁单独评审。`scaffold verify --plan <文件> [--evidence <文件>]` 读取当前部署和测试声明，缺接入或证据会非零退出。详见[脚手架与覆盖检查](ai-native-p1-p2-implementation.md)。

下列命令按需选择。先读[测试执行节奏](testing.md#测试执行节奏)及[生成范围](development-rules.md#执行检查)。`generate`、`check-generated`、`ci-fast` 和 `ci` 会在当前目录写文件，包括 `foundation/gen`。

```sh
./horizon-cli generate           # 按当前生成器处理 Goa、sqlc、Orval、能力、Runtime 与流程
./horizon-cli check-generated    # 重新生成并比较前后文件摘要
./horizon-cli check-capability-coverage --json  # 静态目录、固定动作槽和 Web 调用差异
./horizon-cli format
./horizon-cli format-check
pnpm lint
pnpm typecheck
pnpm test
pnpm build
pnpm i18n:check
./horizon-cli lint               # 前端 ESLint + Go vet
./horizon-cli test               # 前端 + Go 单元/HTTP + 翻译 key
./horizon-cli build              # 前端 + Go 构建
./horizon-cli test-integration   # 独立 PostgreSQL schema，缺少测试 URL 则失败
./horizon-cli test-e2e-changed --dry-run  # 只打印整个工作树的映射
./horizon-cli check-rules       # 项目规则、Skills、引用与门禁路由
./horizon-cli check-change-scope # 当前 Git 改动是否涉及 foundation/
./horizon-cli check-badge-providers # 菜单徽标的部署契约与计数能力来源资格
./horizon-cli ci-fast           # 无需 DB/浏览器的完整快速门禁
./horizon-cli test-security     # 认证/授权/配置 + 真实数据库范围负向用例
```

浏览器默认暂停。只有需要并符合[浏览器执行范围](testing.md#浏览器执行范围)时才安装 Chromium（`pnpm --filter @baseline/web exec playwright install chromium`）并运行单个命中 spec。完整 `./horizon-cli ci` 含数据库、WebMCP 及浏览器集合，需当轮明确授权。

Go 模块位于仓库根目录，平台代码在 `foundation/`，业务模块在 `applications/`，是否参与默认部署查[应用装配](builtin-plugins.md)。`scripts/go.sh` 从 `foundation/` 执行，工具链与缓存隔离在 `.tools/`。同时检查平台和应用可运行 `./scripts/go.sh test ./... ../applications/...`，或使用系统 Go 从仓库根目录运行 `go test ./foundation/... ./applications/...`。

`./horizon-cli commands` 列出工程子命令。`./horizon-cli build-cli` 重新构建当前平台的可执行文件；没有二进制时，从仓库根用 `go run ./cmd/horizon-cli build-cli` 构建。

按提交范围检查时，使用 `check-change-scope --staged` 或 `check-change-scope --base <ref>`。独立脚本和授权参数见 [开发与验收规则](development-rules.md#执行检查)。

需要本地环境的工程任务读取仓库根的 `.env` 并传给子进程，终端环境变量优先。CI 显式配置测试环境变量。`./horizon-cli db-down` 只停止容器；开发数据卷不会被删除。

## 账号与权限

`./horizon-cli bootstrap` 和 `./horizon-cli migrate` 共用空库初始化入口。默认账号为 `admin`，初始密码为 `111111`。首次执行可使用 `BOOTSTRAP_USERNAME` 和 `BOOTSTRAP_PASSWORD` 覆盖。部署如使用自定义 IAM 租户标识，设置相同的 `BOOTSTRAP_TENANT` 和 `PUBLIC_TENANT_ID`。登录后直接进入管理界面。

IAM 根据部署租户中的有效成员关系和角色授权建立会话。业务查询使用可信租户及账号限制数据范围。详见 [身份应用与 IAM 边界](iam-application-boundary.md)和[授权决策](decisions/019-capability-permissions.md)。

会话为 8 小时 HttpOnly cookie，写请求校验 Origin + CSRF。密码使用 Argon2id，停用账号、重置密码会撤销会话；角色变更在下一个请求生效。公网部署要求 HTTPS 和 COOKIE_SECURE=true。

## 独立技术权限示例

仅为本地验证，可在 `.env` 设置任意非空 `DEMO_AUTH_TOKEN` 后启动 API。身份固定由后端解析为 `demo-user / demo-tenant`，不能通过请求头选择租户。此模式限制为数字形式的 loopback 监听地址。默认 token 为空，受保护接口全部拒绝。

```sh
# TOKEN 为自己本地配置的演示凭证，不要提交它
curl -H "Authorization: Bearer $TOKEN" http://127.0.0.1:8080/api/demo/records
```

演示表初始为空，集成测试在独立 schema 中创建并清理测试数据。GET /records、GET /records/{id}、PATCH /records/{id}、DELETE /records/{id} 均应用操作授权及可信 SQL 数据范围。字段 internal_note 从不进入响应类型。该技术示例与正式账号后台隔离，不为其开启浏览器凭证。导出和批量操作尚未提供，后续新增时必须同等保护。

## 工程文档

- [架构与模块边界](architecture.md)
- [编码约定](coding-conventions.md)
- [API 契约流程](api-contracts.md)
- [数据库约定](database-conventions.md)
- [设计系统](design-system.md)
- [国际化](internationalization.md)
- [Agent 工作流](agent-workflow.md)
- [任务与工具矩阵](agent-tooling.md)
- [测试和质量门禁](testing.md)
- [基础安全规则](security.md)
- [基础框架决策](decisions/001-foundation.md)
- [身份与权限决策](decisions/002-identity-access.md)
- [两级目录与临时权限](decisions/003-temporary-access.md)
- [验收记录](verification.md)

开发功能前从 [AGENTS.md](../AGENTS.md) 和 [任务工具矩阵](agent-tooling.md) 进入：按目标路径读取子目录规则，按任务加载 Skill，并执行相应门禁。

本机已安装 Chrome 时，可用 `PLAYWRIGHT_CHANNEL=chrome ./horizon-cli test-e2e e2e/foundation.spec.ts` 运行所选 spec；否则按上文安装配套 Chromium。

临时权限入口为 `/temporary-access`，所有已登录账号可申请缺失功能或提升数据范围，选择 30 分钟至 7 天的时效；独立 `temporary:approve` 权限控制审批工作台。审批人可修改最终权限/时效/范围，服务端自动处理到期，支持撤回和撤销。默认仅内置管理员可审批；目录和安全边界详见 ADR 003。

系统设置、字典、附件和消息中心的产品与操作约定见 [正式方案](system-settings-and-dictionaries-plan.md) 和 [ADR 005](decisions/005-system-governance.md)。启用秘密配置前提供 SETTINGS_ENCRYPTION_KEY；附件目录受 FILE_STORAGE_ROOT 限制，SMTP 主机须加入 SMTP_ALLOWED_HOSTS。真实邮件凭证在设置页面输入并重新认证发布，不写入环境示例或仓库。数据库、存储目录及加密根密钥须配套备份；切换存储位置不搬迁旧文件。

新业务接入配置、字典、附件或通知前使用 [baseline-shared-capabilities](../.agents/skills/baseline-shared-capabilities/SKILL.md)，调用约定见 [公共能力接入](shared-capabilities.md)。设置与字典按最新 [ADR 007](decisions/007-global-governance.md) 统一管理，不关联组织配置范围。

## WebMCP 与 WebSkills

在仓库根运行 `pnpm webmcp`（默认 `127.0.0.1:18793`），登录应用进入侧栏「MCP 与 WebSkills」，切到 WebMCP 标签：开发服务器会读取 `.local/webmcp/connection.json`，自动把端口和配对密钥填进表单，直接点「连接页面」即可；未启动服务或读取失败时表单为空，再从终端复制密钥手动填写。端口由 `WEBMCP_PORT` 配置，页面端口须一致（自动填入时已对齐）。点击 Codex 或 WorkBuddy 的「一键设置 MCP + Skills」安装当前页面连接和三套技能，重启客户端后使用；Codex CLI 需在 PATH 或通过 `CODEX_BIN` 指定绝对路径。其他客户端配置 Node + `scripts/webmcp-stdio.mjs` 的绝对路径 stdio 启动即可。

连接跨应用路由保留，刷新、断开、退出或切换身份后清理；重新连接或选择另一个标签页后再次设置客户端。安装在运行本地服务的电脑上，先备份并合并已有配置；密钥只存忽略提交的 `.local/webmcp/connection.json`，请勿分享。可手动执行 `pnpm webmcp:setup workbuddy` / `pnpm webmcp:setup codex` 安装配置（仍须先在 WebMCP 标签连接并绑定页面）。工具能力、安全边界与未来助手预留见 [ADR 009](decisions/009-webmcp.md)。
