# 影策当前架构（2026-12-11 实测）

> 性质：**权威现状快照**。所有条目以仓库当前代码、守卫与 baseline 为准，不引用历史波次结论。
> 用途：AGENTS.md 的规范摘要指向这里；docs/design 下其他文档若与本文冲突，以本文 + 代码为准。
> 复核命令见 §10。本文只描述“现在是什么”，不描述“曾经是什么”。

## 1. 权威顺序

1. 代码与守卫：`backend/internal/architecture`、`web/scripts/architecture-guard.mjs`、各 baseline JSON。
2. 本文。
3. `AGENTS.md`（规范摘要与工作约定）。
4. `docs/design` 下的施工台账、提案与复盘（**历史快照**，可能整体过时）。

## 2. 后端总览：四类语义角色 + 五类技术角色

角色在 `backend/internal/architecture/package_roles.go` 显式登记，子包继承顶层角色；未登记的新顶层包直接失败（`package_classification`）。

| 角色 | 包数 | 生产文件 | 职责 |
| --- | ---: | ---: | --- |
| `foundation` | 13 | 115 | 无业务语义的共享基础设施、错误、协议、构建合同 |
| `capability` | 43 | 700 | 平台级能力：一条规则、一个来源、多消费方 |
| `business_domain` | 11 | 730 | 垂直产品域，拥有该域的数据语义与写路径 |
| `agent` | 5（根+4） | 247 | Agent 运行时第三根：端口、上下文、记忆、画像、回执 |
| `handler` | 1 | 174 | HTTP 入参、鉴权上下文、调用窄端口、统一响应 |
| `service` | 1 | 16 | 纯别名层：只允许别名、常量、直接再导出 |
| `repository` | 1 | 133 | GORM 查询与持久化 |
| `model` | 1 | 72 | 结构、枚举、简单模型方法（不得 GORM 写） |
| `database` | 1 | 36 | 连接、迁移、连接池 |

调用链：`HTTP -> handler -> 窄端口 -> 域包 -> repository/model`；需要模型上游时由域包进入 `protocol` / `generation` / `outbound`。
组合根唯一：`backend/cmd/server`（`bootstrap` 子包受 G5–G8 棘轮约束）。

`internal/app` **已不存在**（step 18，提交 `9aada8da2`）：`app_shrink_baseline.json` 为 `target: 0`、`files: []`，语义是“不得再出现该目录的生产文件”。
`internal/service` 已直接别名到域包与能力包门面（`aliases_*.go` 共 16 个文件），不再经 `app` 转一次。

### 2.1 能力包与消费域包的划分依据

- **capability**：规则只有一个来源，且被多个产品线共用（`task` 控制面、`authz` 授权、`billing` 计费、`assets` 资源生命周期、`eventbus`/`eventsync` 事件层、`generation`/`provider` 模型上游）。
- **business_domain**：拥有垂直产品的数据结构与写路径（`canvas`、`drama`、`shortplay`、`ecommerce*`、`project`、`creationplatform`、`platform`、`canvascommand`）。
- 判据不是“被几个人用”，而是“这条规则/不变式的唯一来源在哪”：协议缺口回流通用层，领域语义留在域包。

## 3. 依赖方向守卫（`backend/internal/architecture`）

AST 扫描全部后端生产 Go 代码（排除 `_test.go`、`testdata`、`third_party`）。规则 ID 与语义：

| 规则 | 拦截的接线错误 |
| --- | --- |
| `dependency` | handler 直连 repository/database；repository、model、域包回头 import handler/service |
| `capability_dependency` / `_new` / `_stale` / `_target*` | capability 与 agent 包 import business_domain、`agent` 根或持久化层；债务基线只能降 |
| `agent_domain_dependency` | Agent 包 import 业务域 |
| `package_classification` | 新增 internal 顶层包未登记角色 |
| `model_gorm_write` | `internal/model` 生产代码通过 GORM 写库（含别名与链式 builder） |
| `facade_declaration` | 登记的门面文件出现业务实现（只允许别名、字面量、单 return 透传） |
| `handler_monolith_service` | handler 经 `service` 反向构造具体服务（Service/Engine/Hub/Store/Coordinator） |
| `untyped_protocol_map` | 云端 Agent 相关包的导出 API 暴露非类型化 map |
| `function_lines` / `complexity` | 函数（含闭包）> 120 行、圈复杂度 > 20 |
| `cmd_god_struct` / `cmd_receiver_methods` / `cmd_mixed_domains` / `cmd_persistence_boundary` | `cmd/server` 巨型结构体、bootstrap 巨型接收者、混合多业务域仓储、bootstrap 持久化越界 |
| `cmd_bootstrap_shrink_*` | `cmd/server/bootstrap` 文件清单与总行数只减不增；禁止新增 `stepXX` 文件；终态 20 文件 / 2,500 行 |
| `app_shrink_file_new` / `app_shrink_target` | 重新出现 `internal/app` 生产文件 |
| `media.ingest` / `media.deliver` / `media.url-rewrite` | 绕过 `assets` 的媒体入库、投递与 URL 改写边界 |
| `baseline_change` / `stale_baseline` | 跨版本基线被放宽，或改善后未收紧 |

所有 baseline（`baseline.json`、`capability_dependency_baseline.json`、`cmd_bootstrap_shrink_baseline.json`、`cmd_composition_ratchet.json`、`app_shrink_baseline.json`、`handler_service_ratchet.json`、`media_ingest_baseline.json`、`baseline-moves.json`）**只能下调或删除**；新代码按上限写，不往基线里加条目。

## 4. 能力包内部分层：不同包采用不同模式

没有全仓统一的子包模板。子包划分由该包的不变式决定，顶层角色仍由 `package_roles.go` 继承。

| 包 | 内部子包 | 分层模式 |
| --- | --- | --- |
| `eventbus` | `bus` / `contract` / `frame` / `transport` | **竖切四层**，按不变式归属：状态 → 编码原语 → 帧字节 → 传输 |
| `eventsync` | 无子包（contract / cursor / classify / facade 共 9 文件） | **读侧对齐门面**：head/cursor/gap/snapshot，不发布、不写库、不解释 payload |
| `task` | `application` / `runtime` / `canvasbinding` | **编排 / 运行时 / 消费域绑定**三段；`application` 含 lifecycle、execution、media、replay、worker、creation route |
| `canvascommand` | `execute` / `facade` / `gate` / `plan` | **命令四段**：计划 → 闸门 → 执行 → 门面 |
| `generation` | `imageop` / `polling` | **协议子能力 + 根编排**；根 49 文件负责 text/image/video/audio 声明式执行与恢复取消 |
| `provider` | `bailian` / `legacymedia` / `text` / `transport` / `videoprocessing` | **供应商适配竖切**，根放 registry/rules/protocol/media |
| `assets` | `adminstorage` / `eagle` / `library` / `resource` | **存储后端竖切**，根放 access/ingest/delivery/lifecycle |
| `taskadapters` | `canvas` / `drama` / `ecommerce` / `shortplay` / `taskcenter` / `workergrant` | **每消费域一个适配器包**：authorizer / sink / target / materializer |
| `database` | `agentwake` | 迁移与连接，子包按运行域切 |
| `auth` | `loginadmin` | 登录域，子包按管理面切 |
| `authz` | `taskprincipal` | 主体铸造 + target 授权；子包按 target 类型切 |
| `billing` | `credit` / `order` / `video` | 计费按账务对象切 |
| `channeladmin` | `accounts` / `auditview` / `health` | 渠道管理按视图切 |
| `policysettings` | `responseinterception` / `secret` / `websearch` | 运行时策略按策略域切 |
| `skills` | `defaults` / `seed` | 能力库：默认集与种子 |
| `tools` | `seed` / `workflow` | 工具目录与工作流 |
| `observability` | `persistence` | 观测事件 + 持久化端口 |
| `creationplatform` | `application` / `store` | 创作平台：应用编排 + 存储 |
| `plugincenter` | `application` | 插件中心应用层 |
| `project` | `agentadapter` / `application` | 项目域：Agent 适配 + 应用编排 |
| `timeline` | `application` | 时间线应用层 |
| `identity` | `worker` | 身份纯类型 + Worker 身份 |
| `hostupdate` | `admin` | 宿主机更新 + 管理面 |
| `analytics` | `recording` | 分析 + 埋点记录 |
| `agentmemory` | `document` | 根包纯规则，`document` 放持久化文档 |
| `ecommercecatalog` | `application` / `data` | 电商目录：应用层 + 版本化词典数据 |
| `ecommerceknowledge` | `bundle` | 知识包 |
| `ecommerceskills` | `licenses` / `packages` | 技能授权与包 |
| `access` | `modelaccess` | 模型访问控制 |
| `storage` | `settingsapp` | 存储设置应用 |
| `outbound` | `outboundtest` | 出站 SSRF + 测试替身 |

## 5. 消费域包内部分层

| 包 | 生产文件 | 内部分层 |
| --- | ---: | --- |
| `canvas` | 29 根 + 20 子包 | `commands`（命令、版本、回执、`events_public` 读面）/ `application`（跨域编排契约、文档操作端口、storyboard/emotion 合同、task 准入）/ `capability`（能力清单、字段契约、冲突与合并策略、投影）/ `contract` / `document` / `fieldsource` / `snapshots` / `mediaversions` / `references` / `relation` / `connection` / `layout` / `previs` / `storyboard` / `submappreset` / `submapworkflow` / `materializer` / `legacymigrate` / `agentadapter` |
| `drama` | 95 根 | 无子包，单包内按文件前缀分面（project/settings/episode…） |
| `shortplay` | 46 根 + `persistence` | 根放域规则，`persistence` 放仓储适配 |
| `ecommerceagent` | 74 根 + `application` | 根放 Agent 运行时规则，`application` 放应用编排 |
| `creationplatform` | 14 根 + `application` / `store` | 创作平台合同 + 应用 + 存储 |
| `platform` | 24 根 | 运行时策略、限流、worker、Host 端口、特性开关 |
| `canvascommand` | 12 根 + 4 子包 | 命令计划/闸门/执行/门面 |

**画布写路径**：整份保存、operations、历史恢复、删除在同一事务里由 `repository/canvas_command_projection.go` 的 `projectCanvasWrite` 投影为 Agent 命令事件与实体版本。入口是 `Repository.UpsertCanvasDocument` / `DeleteCanvasProject`；除 Agent 命令服务自身（直接维护版本与事件）外，新增画布写路径必须走这两个入口，不得直接改 `canvas_projects`。

## 6. Agent 第三根（`backend/internal/agent`）

根包只有 `doc.go` + `ports.go`（3 个生产文件），放跨子包共享端口与最小身份类型；**45 个直接子包**（`profiles/` 下另有 `fragments`、`profiles` 两个二级子包，目录总数 47）按职责分：

| 分组 | 子包 |
| --- | --- |
| 运行时与调度 | `runtime` / `runlife` / `scheduler` / `queue` / `prewarm` / `watchdog` / `worker` / `limits` / `budget` |
| 上下文与记忆 | `context` / `memory` / `scopememory` / `sessionmemory` / `checkpointpatch` / `promptcontract` |
| 会话与消息 | `conversation` / `sessionconversation` / `sessionevent` / `sessioncontrol` / `sessionprincipal` / `sessionpresence` / `sessiontask` / `sessionpreset` / `sessionprewarm` / `sessionskill` / `sessiontools` / `message` / `interjection` |
| 模型与工具 | `pi` / `tool` / `modelview` / `capability` / `capabilitiesview` / `registry` / `skill` / `vision` / `websearch` / `stream` |
| 身份与回执 | `scope` / `receipt` / `profiles` / `preset` / `workspace` / `read` / `wake` |

根包与全部子包**不得 import 任何 business_domain 包**（`canvas`、`drama`、`shortplay`、`ecommerce*`、`platform`、`creationplatform`）；业务适配器在 `canvas/agentadapter`、`project/agentadapter`、`taskadapters/*` 侧实现端口。

## 7. 前端分层

依赖方向由 `web/scripts/architecture-guard.mjs` 守卫（存量冻结在 `web/scripts/architecture-baseline.json`，只降不升）：

| 从 | 禁止 import |
| --- | --- |
| `lib/**` | `components/**`、`pages/**`、`stores/**` |
| `services/**` | `components/**`、`pages/**`、`stores/**` |
| `components/**` | `pages/**` |

前端能力包与消费域层：

| 目录 | 角色 |
| --- | --- |
| `lib/event-bus/` | 帧类型、游标、去重、scope 的纯规则 |
| `lib/event-sync/` | `createEventSync` 工厂与游标推进不变式（唯一判定点） |
| `services/event-bus/` | SSE / WS transport、parser、local bus（业务代码不得直接 import 内部路径） |
| `services/canvas-event-consumer.ts` | 画布 L4 消费端状态机（约 870 行；权威游标判定与写回编排） |
| `services/canvas-event-sync/` | 画布消费域适配器（`adapter.ts` + `contracts.ts`） |
| `lib/agent/agent-event-cursor.ts` | Agent 事件帧判定与游标推进（唯一判定点） |
| `sdk/agent/` | Agent 客户端合同与 HTTP transport |
| `components/agent/agent-panel.tsx` | 唯一完整 Agent 面板 UI；画布/短剧/平台经 `services/agent/panel-config.ts` + `configs/*` + `panel-adapters.ts` 声明 |

`web/eslint.config.js` 的守卫：`no-restricted-imports` 拦 `services/event-bus` 内部路径；`no-restricted-syntax` 拦 `EventSource`、`WebSocket`、`Accept: text/event-stream`、antd `Empty`、静态 `Modal.confirm`。

## 8. Agent Worker（`agent/`，Node 22）

`server.ts`（入口，不对外监听）→ `worker-runtime.ts` / `runner.ts`（运行循环）→ `pi-stream.ts`、`session-*.ts`、`tool-disclosure.ts`、`native-*.ts`（Pi SDK 适配）→ `harness/`（由后端 `go run ./cmd/export-agent-tool-schema` 生成的合同制品，CI 比对）。
Worker 只经后端 `/internal-agent` 领取 `engine=pi` 运行；不连数据库、不持有业务密钥。

## 9. 已废弃的过时叙述（不要再写）

| 旧说法 | 现状 | 证据 |
| --- | --- | --- |
| `internal/app` 是迁移债务容器、待清零 | 目录已删除 | `9aada8da2`；`app_shrink_baseline.json` = target:0, files:[] |
| `service` 是 `app` 的别名层 | 直接别名到域包与能力包门面 | `internal/service/aliases_types.go` 的 import 列表 |
| 云端 Agent 在 `internal/app/cloud_agent_*.go` | 在 `internal/agent/**`（45 个直接子包） | `internal/agent/doc.go` |
| Agent 画布任务绑定在 `internal/canvas/tasks` | 该路径不存在；用 `canvas/commands` + `canvas/application` + `task/canvasbinding` | 目录实测 |
| Agent 表统一在 schema v75 | fork 运行时为 **v78**（`migrations_agent.go`），上游到 v77，新迁移各自编号 | `forkAgentRuntimeMigrationVersion = 78` |
| 画布写入必须走 `UpsertCanvasProject` / `DeleteCanvasProject` | 实际入口是 `UpsertCanvasDocument` / `DeleteCanvasProject`，投影函数 `projectCanvasWrite` | `repository_assets_canvases.go:130`、`canvas_command_projection.go` |
| 后端全量测试含四个 `internal/app` 分片 | 无 app 分片：全量由 `rest` 的 `go list ./...` 覆盖（实测 229 个包，已含 `cmd/server/bootstrap`）；四个 `backend-app-1..4` 分片恒红但覆盖贡献为 0 | `go-test-shard.mjs:14-19`；`go list ./...` 实测 |
| `backend:app:<group>` 定向检查仍在生效 | `verification-plan.mjs:260` 的 `internal/app` 特判永不命中，改为对 bootstrap 跑整包；每个后端 PR 因此整包重跑 2343 个测试 | 实跑 `buildVerificationPlan`：`backend:app:` 计数 0 |
| 依赖门禁按包名 `app` 登记用例 | `check-dependency-tests.py:11` 应改为 `bootstrap`；`fullBackend` 时当前门禁恒失败 | `legacy_admin_system_performance_test.go:128` |
| `bootstrap` 测试全绿 | 两个用例在 HEAD 上即 panic（夹具漏注入 `ExecuteCachedAgent` 与 `canvas` 字段）；`Host` 143 字段、116 处 `&Host{...}` 字面量 | `task_declarative_agent.go:52`、`host_1.go:176` |
| `eventbus/frame` 有 4 个生产消费者 | 6 个 handler 文件 import，另 `ecommerce_agent_stream_routes.go` 仍手写帧 | `Select-String "eventbus/frame"` |
| `docs/content/docs/progress/todo.mdx` 按 §9 维护 | 该文件不存在（只有 `pending-test.mdx` 与 `admin-ui-capability-audit.mdx`） | 文件实测 |
| `batch-table` 是正式节点类型，需维护专属行/列模型 | 已废弃，正在退役：`batch-table` 已降为 `VisualOnly`，行表统一由 `script` 承担，`batch-table` 全链（前端 13 文件 + 后端 7 面 + 工具面）按 P3 删除 | `docs/design/script-row-table-consolidation-2026-12-11.md` §0、§10 |
| `script` 有 19 个固定语义列，与 `batch-table` 并列两套行表 | 已废弃，正在收敛为单一行表：列集 19 → 10（shot 模式并集；image 5 列 / video 8 列），语义列并入提示词自由文本，行槽位是字段而非句柄 | `docs/design/script-row-table-consolidation-2026-12-11.md` §4.2、§4.3 |

## 10. 复核命令

```powershell
Get-ChildItem backend/internal -Directory | Select-Object -ExpandProperty Name
Test-Path backend/internal/app        # 期望 False
Get-Content backend/internal/architecture/app_shrink_baseline.json
Get-Content backend/internal/architecture/capability_dependency_baseline.json
Select-String -Path backend/internal/database/migrations_agent.go -Pattern "forkAgentRuntimeMigrationVersion"
cd backend; go test -count=1 ./internal/architecture
cd web; node scripts/architecture-guard.mjs
```

## 11. 文档权威顺序

1. 本文 + 代码 + 守卫。
2. `event-layer-contract.md`：事件层唯一真相（分层、水位、游标、准入判据）。
3. `capability-layering-and-wiring-lessons-2026-12-11.md`：分层判据与守卫固化（含原 AGENTS.md §11.1）。
4. `refactor-doctrine-2026-12-11.md`：重构纲领全文（原 AGENTS.md §10）。
5. `verification-playbook-2026-12-11.md`：验证与推送全文（原 AGENTS.md §8）。
6. 其余 `docs/design/*`：施工台账与提案，**历史快照**；引用前先核对本文 §9。

