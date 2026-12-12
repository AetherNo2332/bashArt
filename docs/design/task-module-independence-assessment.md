# task 系统独立模块评估：分散耦合现状、边界建议与迁移风险

> **现状校正（2026-12-11）**：本文是 task 独立化之前的评估，「`canvas/tasks` 任务画布适配核 + `taskruntime` 低层协调器 + `app` 大量任务生命周期」是当时结构。
> 现状：`backend/internal/canvas/tasks` 与 `taskruntime` 均已不存在，分别归位到 `internal/task/canvasbinding` 与 `internal/task/runtime`，编排在 `internal/task/application`；`internal/app` 已删除。
> 「task 不进 canvas 门面」的裁决仍然有效；task 现为 capability 包，各消费域经 `internal/taskadapters/*` 绑定。
> 当前权威描述见 [architecture-current-state-2026-12-11.md](./architecture-current-state-2026-12-11.md)。

> 只读侦察 + 设计建议，供上游评议。本文为设计提案，不含生产代码改动。文中路径与行号以评测时工作树为准，落地前请按当时代码复核。
> 标注约定：`[事实]` = 代码/文档可核验证据；`[建议]` = 基于证据的设计判断。路径相对仓库根。
> 前提（不推翻）：canvas 门面只保留 `Read / Mutate / Subscribe`（`docs/design/canvas-unified-crud-facade-plan.md:46`）；task 独立于画布 CRUD（`docs/design/canvas-crud-kernel-final-decisions.md:11,87,94`）；内核不承载 task/agent 语义（同文件 `:100-101`）。

## 0. 结论先行

| # | 结论 | 判定与证据 |
|---|---|---|
| 1 | task 目前不是单模块，而是「`canvas/tasks` 任务画布适配核 + `taskruntime` 低层协调器 + `app` 大量任务生命周期（2026-12-11 补记：前者归 `task/canvasbinding`、后者归 `task/runtime`，`app` 已删除） + repository/model/database 持久化 + agent/handler/web 多消费面」的组合。 | `[事实]` `backend/internal/canvas/tasks/` 共 30 个 `.go`（其中生产文件 11 个），依赖 `commands(21) / model(24) / repository(15) / identity(11) / mediaversions(6) / assets(3) / database(1)`（含测试）；生产文件依赖为 `commands(10) / repository(8) / identity(8) / model(6) / mediaversions(3) / assets(3)`，证据 `backend/internal/canvas/tasks/service.go:10-15`、`contracts.go:6-9`、`materializer.go:11-16`；`app` 下文件名含 task 的 Go 文件 59 个，核心入口 `app/task_creation.go:28-33`、`app/service.go:308-403`。 |
| 2 | task→generation 的**包级方向已经单向**：generation 不回依赖 task/app/service/handler/repository；但工程化尚未完成，Generation Engine 未进入生产组合根。 | `[事实]` generation 包 import 仅 `protocol / model / outbound`：`generation/deps.go:6`、`engine.go:4`、`registry.go:11-12`、`types.go:8`、`terminal_error.go:6`；`generation/deps.go:39-48` 明确禁止回环到 service；`taskruntime/billing.go:8,129` 由 taskruntime 使用 `generation.TerminalError`；`generation.NewEngine` 仅见 `generation/engine.go:12` 与 `generation/engine_test.go:10`。 |
| 3 | `canvas/tasks` 与 `commands` **包方向单向，但语义边界未干净**：tasks 持有 `*commands.Service` 并复用 `Command/Receipt`；commands 反向无 tasks import，却仍有 task 专用方法、domain 字符串和绑定读取。 | `[事实]` `tasks/service.go:18-33,71,191,196`、`contracts.go:29-40`；`commands/task_references.go:9-35`、`commands/host_mutation.go:16-29,73-76,102-105`、`commands/service.go:463-491`；既有侦察亦记录 commands 不 import tasks（`docs/design/canvas-crud-kernel-final-decisions.md:81-83`）。 |
| 4 | app 层查询、Agent `task_get`、前端任务中心都直接吃 app/repository，而非 task 自己的门面；这是收敛的最主要面。 | `[事实]` `app/service.go:308-344,346-403`；`handler/routes.go:116-149`；`web/src/services/api/task-center.ts:229,388`；`app/cloud_agent_read_tool.go:272-290`；`app/cloud_agent_task_facts.go:13-15,64-141`。 |
| 5 | 建议新建 `backend/internal/task` 作为独立 domain 模块（已落地为 capability 包）；`canvas/tasks` 逐步退为其中的 canvas 适配核或被其包装（已归位到 `task/canvasbinding`）；`taskruntime` 作为其内部 runtime 子域保留；task 门面不进 canvas 门面。 | `[建议]` 依据：`architecture/package_roles.go:19` 只登记 `taskruntime`，新顶层包须显式登记（`:3-5,27-35`）；`architecture/check.go:140-155` 禁止 domain 回 import app/service/handler；`docs/design/canvas-crud-kernel-final-decisions.md:94` 已要求 task 独立。 |

## 1. task 系统当前「分散耦合」文件级清单

### 1.1 task 本体 / 准本体（应收敛进独立模块）

| 归类 | 文件/目录 | 代码事实 | 建议 |
|---|---|---|---|
| 任务画布提交与回执核 | `backend/internal/canvas/tasks/contracts.go`, `service.go`, `structured.go`, `active_target.go`, `emotion.go`, `emotion_context.go`, `materialization_status.go` | `[事实]` `contracts.go:12-59` 定义 `TaskRequest/SubmitRequest/TaskHandle/TaskSubmitter`；`service.go:18-38` 持有 repo、commands、submitter；`service.go:39-53` 读回执；`service.go:54-291` 提交；`materialization_status.go:10-36` 读写回写状态。 | `[建议]` 迁到 `internal/task`，保留 `TaskHandle/Receipt` 的 wire 兼容；`TaskSubmitter` 改为模块内部端口。 |
| 结果与版本写回 | `backend/internal/canvas/tasks/materializer.go`, `media_versions.go`, `previs.go`, `uncertainty.go` | `[事实]` `materializer.go:21-76` 走 `ExecuteHost("task_result")`；`media_versions.go:27-29` 写 `mediaVersions`；`previs.go:13-88` 走 `ExecuteHost("task_submit")`；`uncertainty.go:12-31` 处理接单不确定核销。 | `[建议]` 成为 task 模块的 `canvasbinding` 适配器；只通过通用 `CanvasMutator` 端口写画布。 |
| 低层任务运行时 | `backend/internal/taskruntime/billing.go`, `terminal.go`, `diagnostic.go`, `redaction.go` | `[事实]` `billing.go:13-34` 定义窄 BillingRepository/Coordinator；`terminal.go:14-86` 定义终态协调器与端口；`diagnostic.go:15-44` 诊断事实；`redaction.go:35` 脱敏。 | `[建议]` 保留为 `internal/task/runtime` 或短期保留路径；禁止其 import app。 |
| 持久化模型 | `backend/internal/model/models_task.go`, `models_canvas_task_binding.go`, `agent_task_status.go`, `task_execution.go` 等 | `[事实]` `models_task.go:9-70` 定义 `Task`；`models_canvas_task_binding.go:7-22` 定义绑定，`:9-14` 有 `idx_canvas_task_operation` 唯一索引；`:25-52` 定义 materialization/output/resource。 | `[建议]` model 仍是共享数据层，但字段语义由 task 模块拥有；拆分 `ProjectID` 与 `CanvasID`。 |
| 仓储 / schema | `backend/internal/repository/repository_tasks.go`, `canvas_task_binding.go`, `task_media_recovery.go`, `workbench_tasks.go`；`backend/internal/database/migrations_agent.go`, `migrations_media_versions.go` | `[事实]` `repository/canvas_task_binding.go:11-25,68-85` 读写绑定与活跃任务；`:89-115` 入队 materialization；`database/migrations_agent.go:37,112` 迁移这些表；`migrations_media_versions.go:342-345` 加列。 | `[建议]` repository 暴露窄端口给 task；schema 短期不动，避免双写。 |

### 1.2 消费方 / 适配层（不应继续承载 task 本体）

| 消费面 | 文件/目录 | 代码事实 | 建议 |
|---|---|---|---|
| app 任务生命周期（最大散点） | `app/task_creation.go`, `task_execution.go`, `task_lifecycle.go`, `task_worker.go`, `task_terminal.go`, `task_billing.go`, `task_idempotency.go`, `provider_task_dispatch.go`, `provider_task_recovery.go`, `provider_task_cancellation.go`, `task_media_*.go`, `task_output.go`, `task_text_stream.go`, `task_timeline.go` | `[事实]` `task_creation.go:28-33` 注释自称 admission 收敛点；`task_idempotency.go:45` 有 `SubmitTask`；`service.go:394-408` 暴露 retry/cancel/process；`service.go:47-62` 聚合多个 task coordinator。 | `[建议]` 将通用准入、调度、终态、计费、重试、日志迁入 `internal/task`；app 只保留 host/port 实现与组合。 |
| app 查询面 | `app/service.go`, `handler/routes.go`, `web/src/services/api/task-center.ts` | `[事实]` `service.go:308-344` 列表、`:346-369` 单任务、`:402-403` 日志；`handler/routes.go:116-149` 路由直连 app；前端 `task-center.ts:229,388` 调 `/tasks/:id`。 | `[建议]` handler 改调 task Facade，URL 与响应结构先不动；前端不感知包迁移。 |
| canvas 提交适配 | `app/canvas_task_submitter.go`, `app/canvas_command_runtime.go`, `app/canvas_emotion_output.go`, `app/canvas_storyboard_split.go` | `[事实]` `canvas_task_submitter.go:22,57-157` 实现 `tasks.TaskSubmitter` 的 Prepare/Commit/Wake；`canvas_command_runtime.go:11-18` 组合 commands+tasks；`canvas_emotion_output.go:20-27,61` 复用 `tasks.EmotionContext/CompositeEmotion`；`canvas_storyboard_split.go:96-137,180-195` 构造并提交 task。 | `[建议]` 保留为 app/canvas adapter，但改为实现 task 模块端口；`EmotionContext` 归 task 模块。 |
| Agent 提交与事实读取 | `app/agent_task_admission.go`, `cloud_agent_task_enqueue.go`, `cloud_agent_generations.go`, `cloud_agent_task_facts.go`, `cloud_agent_read_tool.go`, `cloud_agent_context_frame.go` | `[事实]` `agent_task_admission.go:7-21` 校验 admission ID；`cloud_agent_task_enqueue.go:15-18,35-62,113-155` 完成预算/准入/事务；`cloud_agent_generations.go:17-20,176-181` 管理异步生成回写；`cloud_agent_task_facts.go:13-15` 明确要求统一 typed projection；`cloud_agent_read_tool.go:272-290` 直接 repo + projection。 | `[建议]` Agent 编排留 app；task 事实投影与查询走 task Facade；`task_get` 不直接拼字符串合同。 |
| 业务归属面 | `app/project_workflow.go`, `app/ecommerce_workbench_task.go`, `backend/internal/workbench/tasks.go`, `handler/ecommerce_agent_task_routes.go` | `[事实]` `project_workflow.go:45-58` 用 TaskID/CanvasID 注册工作流产物；`ecommerce_workbench_task.go:11-27` 依据 ecommerce project 改写 prompt；`workbench/tasks.go:15-38` 定义工作台任务输入与批次。 | `[建议]` 通过 task Facade 关联/查询；project/ecommerce 继续拥有业务归属，不反向进入 task 内核。 |
| 契约生成 / 架构元数据 | `backend/internal/canvas/commands/generate/main.go`, `backend/internal/architecture/package_roles.go`, `backend/internal/architecture/backend_scope_test.go` | `[事实]` `generate/main.go:91-100` 把 tasks 契约生成到前端 TS；`package_roles.go:19` 仅登记 `taskruntime`；`backend_scope_test.go:34-47` 已对 `canvas/tasks` 的越层 import 建规则。 | `[建议]` 生成源改指 task 模块并保留旧导出路径；新顶层 `task` 必须登记 domain 角色。 |

### 1.3 跨层穿层 / 语义泄漏

| 穿层点 | 代码事实 | 建议 |
|---|---|---|
| task 语义进入 commands | `[事实]` `commands/task_references.go:9-35` 提供 task 专用引用校验；`commands/host_mutation.go:27-29` 限制 `task_submit/task_result`，`:73-76` 做 `references.Enabled` task 门禁，`:102-105` 区分 task 版本检查；`commands/service.go:463-491` 为 occupancy 复制 consumer 形状并直读绑定。 | `[建议]` 改为通用 `ExecuteMutator` + 注入 `TaskBindingReader`；task 专用规则移到 task 模块/适配器。 |
| task 服务直接持有 commands 内核 | `[事实]` `tasks/service.go:18-33` 持有 `*commands.Service`；`:71` 直接 `ExecuteHost("task_submit")`；`:191` 把 `prepared.Task.ProjectID = req.Command.CanvasID`；`:196-239` 同事务写绑定；`previs.go:58` 同样写入。 | `[建议]` 用 `CanvasMutator` 端口替换具体指针；修正 `ProjectID` 语义，避免 canvas id 伪装 project id。 |
| app 包成 taskruntime/generation 适配层 | `[事实]` `app/task_diagnostic.go:9-11` 同时 import generation 与 taskruntime；`:23-30` 只是转发；`:86-91` 识别 `generation.HTTPError`。 | `[建议]` 这些稳定错误/诊断归 task 域；app 只做错误映射。 |
| generation 暴露 task 语义端口 | `[事实]` `generation/deps.go:14-18` 有 `TaskProgress`，`:39-48` 定义 Deps；但 `NewEngine` 生产未用（`engine.go:12`、`engine_test.go:10`）。 | `[建议]` task 侧定义所需 `GenerationPort`，由组合根注入 generation Engine；继续禁止 generation 反向 import task。 |

## 2. task 与 generation 的耦合点核实

| 问题 | 判定 | 证据 |
|---|---|---|
| 现状是否 task→generation 单向？ | `[事实]` **基本成立，但入口在 taskruntime/app，不在 `canvas/tasks`。** `canvas/tasks` 无 generation import；`taskruntime/billing.go:8,129` 使用 `generation.TerminalError`；`app/task_diagnostic.go:9,86-91` 使用 `generation.HTTPError`；`app/generation_registry_bridge.go:6,16-52` 是 app→generation 适配。 | 上述文件行号。 |
| generation 是否回依赖 task？ | `[事实]` **没有。** generation 包 import 仅 `protocol/model/outbound`：`deps.go:6`、`engine.go:4`、`registry.go:11-12`、`types.go:8`、`terminal_error.go:6`；`deps.go:39` 写明禁止持有组合根或回环到 service。 | 上述文件行号。 |
| 依赖是否工程化？ | `[事实]` **尚未。** `generation.NewEngine` 定义于 `engine.go:12`，唯一调用见 `engine_test.go:10`；`Deps` 的 5 个端口虽已定义（`deps.go:9-48`），生产路径仍主要由 app 直接调用协议/轮询桥（`app/generation_registry_bridge.go:6,16-52`、`app/provider_video_polling.go:12`）。 | 上述文件行号。 |
| 建议边界 | `[建议]` task 模块只依赖窄 `GenerationPort`（如 `ResolveAdapter/ClassifyTerminalError/HydrateMedia`），由组合根注入 generation Engine；generation 继续不 import task。 | `[事实]` 依据 `generation/deps.go:39-48` 与 `taskruntime/billing.go:8,129`。 |

## 3. task 与 canvas 的耦合点核实

| 问题 | 判定与证据 | 建议 |
|---|---|---|
| 包边界是否清晰？ | `[事实]` 方向清晰：`tasks` import `commands`（`tasks/service.go:11,20`、`contracts.go:6,31,39,42`），`commands` 不 import tasks（既有审计 `docs/design/canvas-crud-kernel-final-decisions.md:81`；`commands/service.go:463-464` 注释明确为避免依赖而复制形状）。 | `[建议]` 保留单向，最终把具体 `*commands.Service` 换成端口。 |
| 语义边界是否清晰？ | `[事实]` 不清晰：`commands/task_references.go:9-35` 是 task 专用；`host_mutation.go:27-29,73-76,102-105` 硬编码 task domain；`commands/service.go:491` 直读 task 绑定。 | `[建议]` commands 只保留通用 `Command/Document/Receipt/CAS/Mutate`；task 规则搬走。 |
| 回执边界 | `[事实]` `TaskHandle` 内嵌 `commands.Receipt`（`tasks/contracts.go:36-40`）；`ReadSubmission` 先读 command receipt 再读 binding（`service.go:39-53`）；重放靠 binding+receipt（`service.go:280-290`）。 | `[建议]` task 模块拥有统一 `ReceiptKey` 与回执读模型，canvas receipt 只作为其中一段。 |
| app 散点应收敛哪些？ | `[事实]` 通用生命周期在 `app/task_creation.go:28-33`、`task_idempotency.go:45`、`service.go:394-408`；canvas 适配在 `canvas_task_submitter.go:22,57-157`；agent 适配在 `cloud_agent_task_enqueue.go:15-18,113-155`。 | `[建议]` 前两者进 task 模块；后两者留适配层，通过端口/Facade 调用。 |
| 与既定三件套关系 | `[事实]` canvas 门面定稿为 `Read/Mutate/Subscribe`（`docs/design/canvas-unified-crud-facade-plan.md:46`），不含 TaskQuery。 | `[建议]` **明确：task 查询不进 canvas 门面。** canvas 只见注入的窄绑定读取端口，前端/Agent 直接走 task Facade。 |

## 4. task 独立模块边界建议

### 4.1 模块名与归属

| 项 | 建议 | 依据 |
|---|---|---|
| 顶层模块 | `backend/internal/task`，domain 角色；包名 `task`（调用处可 alias `taskmod`）。 | `[事实]` `architecture/package_roles.go:19` 当前仅 `taskruntime`；`:3-5,27-35` 要求新包登记角色；`check.go:140-155` domain 不得回 upper layer。 |
| 内部结构 | `task`（门面+服务+合同）、`task/canvasbinding`（原 `canvas/tasks` 结果写回/版本）、`task/runtime`（原 `taskruntime`，可两步迁移）。 | `[事实]` `tasks/service.go:18-33`、`materializer.go:21-76`；`taskruntime/billing.go:13-34`、`terminal.go:14-86`。 |
| canvas 位置 | `canvas/tasks` 作为过渡兼容包短期保留类型别名；最终删除或只留 generated contract 引用。 | `[事实]` `commands/generate/main.go:91-100` 仍从 tasks 生成 TS；`app/canvas_task_submitter.go:22,57` 等仍 import tasks。 |

### 4.2 对外门面（查询 / 提交 / 回执）

```go
// [建议] 概念签名，非本文落地代码
type Facade interface {
    Submit(ctx context.Context, p identity.Principal, req SubmitRequest) (Receipt, error)
    Query(ctx context.Context, p identity.Principal, q Query) (TaskView, error)
    List(ctx context.Context, p identity.Principal, f Filter) ([]TaskView, error)
    Receipt(ctx context.Context, p identity.Principal, key ReceiptKey) (Receipt, error)
}
```

| 门面项 | 建议语义 | 依据 |
|---|---|---|
| Submit | 承接 `canvas_task_submitter.go:57-157` 的 Prepare/Commit/Wake 与 `app/task_creation.go:33` 的 admission；返回 task-owned `Receipt`，保留现有 `TaskHandle.TaskID/VersionID` 字段兼容。 | `[事实]` `tasks/contracts.go:36-40,55-59`；`app/task_creation.go:28-33`。 |
| Query / List | 统一替代 `app/service.go:308-369`、`cloud_agent_task_facts.go:64-141`、`cloud_agent_read_tool.go:272-290` 的重复读取；按 owner + scope 过滤。 | `[事实]` 上述行号；`cloud_agent_task_facts.go:13-15` 已要求 typed 单一合同。 |
| Receipt | 以 `(ownerID, canvasID?, epoch?, actorID, clientID, operationID)` 为幂等键，兼容 `idx_canvas_task_operation`。 | `[事实]` `models_canvas_task_binding.go:9-14`；`repository/canvas_task_binding.go:81-84`；`commands/host_mutation.go:38,56-61`。 |
| 生命周期命令 | cancel/retry/text-delta 等先保持现有 handler URL，经 task Facade 的 `Operate` 或兼容 adapter 转发。 | `[事实]` `handler/routes.go:151-289`、`service.go:394-408`。 |
| 明确禁止 | **task 查询不进 `canvas/commands` 门面**；canvas 只允许注入窄 `TaskBindingReader/CanvasMutator`。 | `[事实]` 三件套定稿 `docs/design/canvas-unified-crud-facade-plan.md:46`；`commands/service.go:463-491`。 |

### 4.3 注入端口

| 端口 | 方向 | 现状锚点 / 依据 |
|---|---|---|
| `CanvasMutator`（通用 `ExecuteMutator`） | task → port ← canvas commands adapter | `[事实]` `tasks/service.go:20,71`、`materializer.go:76`、`previs.go:21` 现直连 `ExecuteHost`；`host_mutation.go:14` 已是可复用 seam。 |
| `TaskStore / TaskBindingReader` | task → port ← repository | `[事实]` `tasks/service.go:19,39-44,196-239`；`repository/canvas_task_binding.go:11-25,68-85`。 |
| `Admission / ModelRouter / Billing / Quota / Dispatcher` | task → port ← app host | `[事实]` `canvas_task_submitter.go:57-157` 当前由 app 提供 Prepare/Commit/Wake；`task_creation.go:28-33,151-160`。 |
| `GenerationPort` | task → generation（单向） | `[事实]` `taskruntime/billing.go:8,129`；`generation/deps.go:9-48`；`generation/engine.go:7-13`。 |
| `BusinessScope / ProjectOwnership` | task → port ← app/project/workbench | `[事实]` `project.go:647-672` 允许空 project；`cloud_agent_sdk.go:96-98` 把 agent scope id 当 task project；`workbench/tasks.go:15-38`。 |
| `EventPublisher / TaskLogger` | task → port ← app/agent | `[事实]` `cloud_agent_generations.go:148-173` 合并通知；`app/task_diagnostic.go:23-30` 转发诊断。 |

### 4.4 `projectId`（可选）+ `canvasId` 关联方式

| 规则 | 建议 | 依据 |
|---|---|---|
| 统一 scope | `TaskScope{OwnerID, ProjectID?, CanvasID?, Epoch?, ClientID?, OperationID?, AgentRunID?, GenerationID?}`；两个 ID 都可为空，但不能互相冒充。 | `[事实]` `models_task.go:12-23,29` 已有 AgentRunID/GenerationID/ApprovalID/ProjectID；`models_canvas_task_binding.go:7-22` 有 CanvasID/Epoch/Actor/Client/Operation。 |
| 临时 canvas | 允许无 project 的 canvas 独立存在：`ProjectID=""` 且 `CanvasID` 存在；`Task.ProjectID` 不再写 canvas id。 | `[事实]` `project.go:647-655` 对空 id 与 `Canvas.ProjectID==""` 直接放行；反例 `tasks/service.go:191`、`previs.go:58`。 |
| 幂等 | 保留 `idx_canvas_task_operation` 的 owner+canvas+epoch+actor+client+op 语义，作为 ReceiptKey 的一部分。 | `[事实]` `models_canvas_task_binding.go:9-14`；`repository/canvas_task_binding.go:81-84`。 |
| 列表兼容 | `/tasks?projectId=` 短期继续按 `Task.ProjectID` 过滤；迁移期双读（真 project + legacy canvas-as-project），完成后清理。 | `[事实]` `handler/routes.go:127-131`、`service.go:312-343`。 |
| 业务归属 | project/ecommerce/workbench 只作为可空归属与权限面，不进入 task 准入内核。 | `[事实]` `ecommerce_workbench_task.go:11-27` 是 prompt 适配；`workbench/tasks.go:15-38` 是输入合同。 |

## 5. 迁移步骤与风险

### 5.1 迁移步骤（建议）

| 步 | 动作 | 证据 / 验收 |
|---|---|---|
| 0 | 登记 `task` domain 角色，加架构守卫：task 不 import app/handler/service；commands 不 import task；generation 不 import task。 | `[事实]` `package_roles.go:3-5,19,27-35`、`check.go:140-155`、`backend_scope_test.go:34-47`。 |
| 1 | 先迁查询：把 `service.go:308-403` + `cloud_agent_task_facts.go:64-141` 合成 task Facade Query/List；handler 与 `task_get` 改调 Facade，URL/响应不变。 | `[事实]` `handler/routes.go:116-149`、`cloud_agent_read_tool.go:272-290`、`web/src/services/api/task-center.ts:229,388`。 |
| 2 | 迁通用生命周期：`task_creation.go`、`task_idempotency.go`、`task_execution.go`、`task_worker.go`、`task_lifecycle.go`、`task_terminal.go`、`task_billing.go`、`provider_task_*`、`task_media_*` 移入 task，app 保留 host 实现。 | `[事实]` `task_creation.go:28-33`、`task_idempotency.go:45`、`service.go:47-62,394-408`。 |
| 3 | 迁 canvas 适配：`canvas/tasks` 变 `task/canvasbinding`，引入 `CanvasMutator`；移除 `commands/task_references.go` 与 `ExecuteHost` 的 task 硬编码。 | `[事实]` `tasks/service.go:18-33,71`、`materializer.go:21-76`、`host_mutation.go:27-29,102-105`、`commands/service.go:463-491`。 |
| 4 | 收敛 generation：组合根构造 `generation.Engine` 并注入 `GenerationPort`；taskruntime 只保留通过端口的错误分类。 | `[事实]` `engine.go:12`、`engine_test.go:10`、`deps.go:39-48`、`taskruntime/billing.go:8,129`。 |
| 5 | 关联迁移：新增 `TaskScope`，`ProjectID` 与 `CanvasID` 分离，双读/回填 legacy `task.project_id=canvasId` 后再清理。 | `[事实]` `tasks/service.go:191`、`previs.go:58`、`project.go:647-672`。 |
| 6 | 契约生成器改指 task 合同，保留 TS 输出路径；最后删除别名包。 | `[事实]` `generate/main.go:87-100`。 |

### 5.2 风险与回归面

| 风险 | 依据 | 缓解 |
|---|---|---|
| 幂等/回执回归 | `[事实]` `host_mutation.go:38,56-61` canonical body 决定 replay；`tasks/service.go:280-290` 重放读 binding；`models_canvas_task_binding.go:9-14` 唯一索引。 | 保留 ReceiptKey 与 canonical 输入，先双写/双读再切。 |
| 迟到结果与世代 | `[事实]` `host_mutation.go:73-76` task_result 故意跳过部分版本门禁；`reference_lifecycle_test.go:269-590` 覆盖删除/撤销/迟到结果。 | 不迁就先改语义；整组测试随包迁移。 |
| 事务顺序/死锁 | `[事实]` `canvas_task_submitter.go:98-100` 明确 storageMu 与 DB 写锁顺序；`tasks/service.go:23` 与 `materializer.go:22-23` 有 mutex。 | 迁移期间保持同事务与锁顺序，不做跨事务拆分。 |
| 计费/终态不确定 | `[事实]` `taskruntime/billing.go:99-117`（uncertain 不放行重试）、`terminal.go:105-329`、`repository/canvas_task_binding.go:33-47`。 | 计费协调器最后迁；保留 refund/settle 幂等和测试。 |
| Agent 事实合同漂移 | `[事实]` `cloud_agent_task_facts.go:13-15` 要求 canvas reads/task_get/context frame 共用一个 typed 合同；`:64-141` 目前直接读 repo。 | Query 投影先原样搬运，再收紧字段；不要复制第二套 map 合同。 |
| generation 组合根缺口 | `[事实]` `Engine` 生产未注入（`engine.go:12`、`engine_test.go:10`）。 | 先补 wiring 与端口测试，再切 task 依赖。 |
| 测试影响 | `[事实]` `canvas/tasks` 19 个测试文件，关键 `service_test.go:75-234`、`reference_lifecycle_test.go:269-590`、`materializer_recovery_race_test.go:12-30`；app 侧 `task_idempotency_test.go`、`task_execution_test.go`、`task_worker_test.go`、`cloud_agent_task_facts_test.go:39-111`；架构基线 `architecture/baseline.json:322-333`。 | 按包平移测试；函数迁走后同步更新复杂度基线，不放宽规则。 |
| 迁移作业纪律 | `[建议]` 迁移按「一个包一个原子提交」落地，提交前重新检查工作树状态并核对冲突文件。 | 每步保持可回退；协议/响应结构在切换前保持不变。 |

## 6. 代码事实 vs 建议索引

- `[事实]` 依赖方向、import 清单、函数定义、唯一索引、路由与前端 URL、测试与基线：均以上文 `file:line` 为准。
- `[事实]` 既有定稿边界：三件套 `docs/design/canvas-unified-crud-facade-plan.md:46`；task 独立/commands 无 task 语义 `docs/design/canvas-crud-kernel-final-decisions.md:11,81,87,94,100-101`。
- `[建议]` 模块名 `internal/task`、Facade 签名、端口集合、`TaskScope` 字段拆分、迁移顺序与风险缓解：为本文设计建议，不代表现状已实现。
- `[非目标]` 不改变现有 HTTP/WS 协议、不重写 generation 协议栈、不把 task 查询塞进 canvas 的 `Read/Mutate/Subscribe`（`docs/design/canvas-unified-crud-facade-plan.md:46`）。
