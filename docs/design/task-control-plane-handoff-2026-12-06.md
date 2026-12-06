# Task 控制面重构交接断点（2026-12-06）

本文件是 PR #3 系列重构的**交接断点**，只记录"做到哪、证据是什么、下一步谁做"。施工细节、契约语义与债务定义以 [task 控制面施工文档](task-control-plane-construction.md) 为准；app 拆空的总规划见 [app 组合根拆空规划](app-composition-root-cutover-plan.md)。

## 1. 断点坐标

| 项 | 值 |
| --- | --- |
| 分支 | `codex/pr3-takeover` |
| 断点 HEAD | `745959875`（`chore(version)`，代码冻结在 `ddd374111`） |
| 远端上游 | `bashart/pr-3` = `827416222`（PR #3 原 head） |
| 目标主干 | `bashart/main` = `6a19bbe6a` |
| 提交数 | 相对 `827416222` 共 50 个；相对 `main` 的 merge-base 恰为 `main` 顶端，无历史分叉 |
| 规模 | 140 文件，`+16345/-731`（不含本断点文档） |
| 状态 | Draft 可开；未 push、未建 PR |

**这轮只做到"控制面与查询面成立"，还没到"生产任务真的走控制面"。** 生产提交仍是 `app.CreateTask`，结果投递仍未接线。详见第 4 节。

## 2. 已落地能力

### 2.1 身份与授权基础层

- `internal/identity`：`Principal`（`Actor`/`Owner`/`Capabilities`，旧 `ID`/`Role`/`Scopes` 仅作别名）、`OwnerScope`、`ActorRef`、`CapabilitySet`、`ResourceRef`。
- `internal/authz`：`Factory.User`/`Factory.Agent` 铸造主体并按角色裁剪能力；`Registry` 做 target 授权；`ScopeRegistry` + `ScopeResolver` 做 scope 解析；`NarrowPrincipal` 是唯一允许的收窄入口。
- 硬约束：禁用账号、未知角色、空主体、未注册 target/scope、跨 owner 伪造 scope 全部 fail closed，有对应负例。

### 2.2 task 控制面核心

- `task.ControlPlane` / `ControlService`：`Submit`/`Get`/`List`/`Cancel`/`Retry` 全部以 `identity.Principal` 为入口；owner 只从 `Principal.Owner` 派生。
- target 授权在提交事务内执行，失败不留 task / binding / idempotency 行。
- 幂等指纹含 owner + consumer + target + actor + client + operation；同指纹重放、异指纹拒绝。
- `ExecutionLease` 类型化，`ClaimNext` → `TaskForExecution` 的领取面已存在。
- 新增 additive 列 `owner_kind` / `target_kind` / `target_id` / `consumer_kind` / `grant_id` / `control_epoch`，以及 `task_control_bindings`、`task_idempotency` 表；迁移 v118 只从 canvas 绑定回填 target，不认 `project_id = canvas_id`。

### 2.3 消费者适配器

| 适配器 | 已有 | 未接 |
| --- | --- | --- |
| `taskadapters/canvas` | `TargetAuthorizer`、`ResultSink`、lease-aware `MaterializeLeased`；生产 `CanvasCommandServices` 严格构造 | 旧空 options `commands.NewService` 调用点（`ADAPTER-01`） |
| `taskadapters/ecommerce` | authorizer + sink，严格注册，跨账号项目负例 | 生产 `Route` 调用与 lease-aware materializer（ecommerce 专项） |
| `taskadapters/drama` / `shortplay` | authorizer + sink + `PendingMaterializer`（恒定 fail closed） | 生产 materializer、组合根注册、旧直写迁移 |

### 2.4 查询面与任务中心

- `taskadapters/taskcenter`：`ScopeRegistry` 的第一个查询侧消费者；单 owner 直查控制面，多 owner 先解析再有界聚合，超限/截断显式报错。
- `internal/taskcenter`：域服务 `PrincipalForUser` / `ListSummaries` / `Detail`；owner fence 在摘要桥里二次校验，`projectId` 只做展示过滤。
- handler 走窄端口 `TaskCenterQuery`，适配器缺失返回 503，**不回退** `TasksWithOptions`。
- 装配在 `backend/cmd/server/task_runtime.go`：单一 `task.ControlService` 单例，`taskRuntime.Control` 供 R6d 复用。
- 前端任务中心列表/详情/轮询按 `SessionScope` 捕获与复核，切号后旧响应丢弃。

### 2.5 架构守卫

- `internal/app` 收缩棘轮：`internal/app:file:new`、`<file>:lines`、`<file>:exported_decls` 三档；清单 `architecture/app_shrink_baseline.json` 1780 条，冻结值取自已提交内容而非工作区。
- 改善不下调、文件删除不清理条目都会报 `stale_baseline`；新增或增长一律失败。
- 同轮把输出整形与用户可读错误分类下沉到 `internal/task`，`app` 两个文件净减约 450 行，作为"只减不增"的第一个真实样本。

## 3. 断点验证证据

在干净检出（`git worktree add --detach` 于 `745959875`）中执行：

| 命令 | 结果 |
| --- | --- |
| `go build ./...`（`backend/`） | 通过 |
| `go test -count=1 ./internal/architecture ./internal/task ./internal/taskcenter ./internal/taskadapters/... ./internal/authz ./internal/identity` | 全部 ok |
| `go test -count=1 ./internal/handler -run 'TaskCenter\|TaskMediaRecovery\|TaskIdempotency'` | ok |
| `node scripts/changelog.mjs --check` | 通过，`VERSION=v1.8.3(ddd3741)` |
| `go run ./cmd/check-architecture-baseline --base fb404e8fb` | unchanged or reduced |

**未跑**：全量 `go test ./...`、`verify-before-push.mjs` 全量计划、Web 全量测试与浏览器切号验收、Agent/部署/文档站检查、真实 PostgreSQL 集成。这些属于汇总收敛阶段，不作为本断点的完成证据。

**已知边界**：Web 线只跑了任务中心与 session-scope 专项（17 用例）；`TASKCENTER-08` 的真实浏览器切号验收未做。

## 4. 当前真实缺口（务必先读再派活）

1. **生产提交未走控制面。** `task.ControlService` 在 `cmd/server` 已构造，但 `POST /tasks` 仍走 `app.CreateTask`；`TASK-CONTROL-WIRING-01` 未关闭。
2. **结果投递未接线。** `SinkRouter` 在生产没有 `Route` 调用，任务终态不会自动投递到消费者；`TASK-DELIVERY-01`、`TASK-COMPOSEROOT-01` 未关闭。
3. **worker 身份未绑定 grant。** `ClaimNext` 仍收裸 worker 字符串，领取面不按 consumer/能力过滤；`TASK-WORKER-01/02` 未关闭。
4. **旧查询旁路仍在。** 生产代码还有多处 `TaskForUser(userID, ...)`，canvas 仍双写 `project_id = canvas_id`；`TASK-QUERY-01`、`TASK-TARGET-01`、`CANVAS-SUBMIT-01` 未关闭。
5. **ecommerce 未闭环。** authorizer/sink 已注册，但没有生产控制面消费它们，materializer 仍 fail closed；四条 ecommerce 债务移交专项。
6. **`app` 仍承载未迁移实现。** 收缩守卫已生效，但 `app` 只完成了"停止增长 + 首个减量样本"，离拆空还很远。

## 5. 下一阶段派发顺序

| 顺序 | 施工线 | 前置 | 关键点 |
| --- | --- | --- | --- |
| 1 | `R6d task_worker_delivery` | 本断点 | 复用 `cmd/server/task_runtime.go` 的 `taskRuntime.Control`；接 `ClaimNext` / `TaskForExecution` / `SinkRouter.Route`；补 worker 身份与 consumer 路由。**不得新建第二个 `ControlService` 或 registry。** |
| 2 | `R6e cleanup_and_guard` | R6d 落地 | 删除剩余 `OwnerScopes()` 自建、空 options `NewService` 调用点、`TaskForUser` 旁路、`project_id = canvas_id` 双写；baseline 只降不增。 |
| 3 | `R6f app_cutover` | R6e 后 | 把 `service` 别名逐个改指域包；`RegisterCanvasAPI` 显式接收依赖，去掉全局 `ConfigureRuntime` / `ConfigureTaskCenter`；`app` 继续净减。 |
| 4 | drama / shortplay 组合根接线 | R6d 形态确定后 | 避免按旧 app 组合根形态接一遍再改。 |
| 5 | ecommerce 专项 | 用户主导 | 四条 ecommerce 债务由专项定义退出条件；task 侧只保留"不伪造成功、不按 metadata 扩权"两条底线。 |

## 6. 协作与提交纪律

- 同一文件同一时间只有一个 owner；`cmd/server/main.go`、`handler/routes.go`、`docs/design/task-control-plane-construction.md` 是高频冲突点，派活前先声明写域。
- 只 `git add -- <精确路径>`，不 `git add -A`；本 worktree 长期有其他会话的未提交改动。
- 提交后立刻确认 `git show --stat` 只含声明文件；本轮就出现过"领域服务已提交、依赖方法漏提交"导致 HEAD 不能编译，已由 `ddd374111` 修复。
- 每个切片至少跑：本包 `go test`、`go build ./...`、`go test ./internal/architecture`。硬门禁（跨账号、空 principal、禁用账号、过期 lease、fail closed）不得红。
