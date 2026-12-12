# task 控制面接手单（2026-12-07）

> **现状校正（2026-12-11）**：本文是 2026-12-07 的接手单，「生产提交仍走 `app.Service.CreateTask`」是当时断点。
> `internal/app` 已于 step 18 删除，任务提交现走 `internal/task/application`；`TaskControlBinding` 缺失的兼容路径已由 `internal/task` 控制面收口。
> 文中「未跑 `go test ./internal/task ./internal/app`」的验证口径已失效（`./internal/app` 不存在），当前验证见 verification-playbook-2026-12-11.md。
> 当前权威描述见 [architecture-current-state-2026-12-11.md](./architecture-current-state-2026-12-11.md)。

> 性质：交接单。上游契约见 [task 控制面施工文档](task-control-plane-construction.md)，波次台账见 [app 拆解波次](app-dismantling-waves-2026-12-07.md) §8。
> 结论先行：W0b 的 worker/delivery 切片不是“注入缺失”，而是**提交侧还没接控制面**，导致没有 `TaskControlBinding`，围栏与投递在生产永远不会触发。

## 1. 交接坐标

| 项 | 值 |
| --- | --- |
| 分支 | `codex/w0b-task-worker` |
| worktree | `F:\Trae projects\.waves\w0b-task-worker` |
| 基线 | `251d3aec3` |
| 断点提交 | `59bf9dbf0` |
| 收尾提交 | `ade4126ad`（清理未提交改动，工作区干净） |
| 编译状态 | `cd backend; go build ./...` 通过（断点与收尾各一次） |
| 测试状态 | 未跑 `go test ./internal/task ./internal/app`（`./internal/app` 已于 step 18 删除），不要当成已验证 |
| 合并状态 | **不可直接合并**，只是断点 |

## 2. 已完成且可保留

- `internal/task/worker_delivery.go`：`WorkerDelivery`、`WorkerBindingRepository`、`LeaseFromTask`、`DeliveryLeaseFromTask`、`FenceTask`、`DeliverTerminal`、`FenceClaimed`、`FinishClaimed`。
- `internal/task/contract.go`：`IsTerminalStatus`、`ErrLeaseBinding`、`ErrWorkerRuntimeUnavailable`、`ErrResultNotTerminal`。
- `internal/task/worker_delivery_test.go`：围栏、终态投递、非 canvas 跳过、投递失败合并四类用例。
- `app/task_worker.go`：`processClaimedTask` 的终态统一走 `FinishClaimed`；`app.Service.SetTaskWorkerDelivery`。
- `cmd/server/task_runtime.go`：`TaskForExecution(ctx, lease)` 窄方法。
- `cmd/server/main.go`：`prepareTaskServices` 已调用 `svc.SetTaskWorkerDelivery(taskRuntime)`。

## 3. 真实缺口（按依赖顺序）

### 3.1 提交侧没有生成 binding

生产提交仍走 `app.Service.CreateTask(userID, ...)`（历史路径 `backend/internal/app/task_creation.go`，该目录已删除；现为 `internal/task/application`），只写 `tasks` 行，不写 `TaskControlBinding`。`FenceClaimed` 读不到 binding 时按兼容路径返回 `fenced=false`，所以：

- 围栏不生效；
- `FinishClaimed` 直接返回，`SinkRouter.Route` 不被调用；
- drama/shortplay/ecommerce 永远收不到终态。

根因条目：`TASK-CONTROL-WIRING-01`。

### 3.2 consumer 硬编码

`app/task_worker.go` 的 `FinishClaimed(..., ConsumerKind("canvas"), ...)` 把允许投递的 consumer 写死。正确形态是：binding 里有什么 consumer，就投什么 consumer；`allow` 参数应删除，而不是继续传常量。

根因条目：`TASK-DELIVERY-02`。

### 3.3 领取面没有 worker 身份与 consumer 过滤

`ControlService.ClaimNext(ctx, workerID)` 只收裸字符串，`ClaimNextControlTask` 也不按 worker 能力或 consumer 过滤。worker 身份未接 `internal/identity/worker`，grant 与 lease 的绑定关系仍不完整。

根因条目：`TASK-WORKER-01`、`TASK-WORKER-02`。

### 3.4 遗留任务会打断领取

`ClaimNextControlTask` 一旦选中没有完整 binding 的行，会返回 `ErrTaskControlBindingMissing`（`repository_task_controlplane.go:282`）。切到控制面领取前，必须二选一：

- 在查询里过滤掉无 binding 的遗留行（推荐，迁移期兼容路径继续由旧 worker 消化）；
- 或在领取循环里把该错误当作“跳过”，不能整轮中止。

这一条不登记为独立债务，但它会直接决定 3.5 能否安全上线。

### 3.5 删除旁路的顺序

`app.Service.ProcessNextTask` 已从 `app` 删除，生产无调用方；测试引用未全量复核。等控制面领取真正接管后，再删 `app/task_worker.go` 里的旧领取与 `finishClaimedTaskFunc` 常量，最后清 `TASK-COMPOSEROOT-02` 的私有 router。

## 4. 建议切片（一次只做一个，串行）

| 切片 | 范围 | 退出条件 |
| --- | --- | --- |
| T1 提交接线 | `app/task_creation.go`、`cmd/server` 注入 `ControlPlane`、`service` 别名 | 新任务同时写 `tasks` 与 `TaskControlBinding`；binding 含 owner/target/consumer/grant/epoch |
| T2 投递去硬编码 | `app/task_worker.go`、`internal/task/worker_delivery.go` | `FinishClaimed` 不再收 `allow`；四个 consumer 按 binding 投递；非终态与无 binding 仍 fail closed |
| T3 领取接管 | `internal/task/controlplane.go`、`repository_task_controlplane.go`、`app/task_worker.go` | `ClaimNext` 绑定 worker grant；遗留无 binding 行被跳过而非报错 |
| T4 清理 | `app/task_worker.go`、`app/canvas_task_result_sink` 访问器 | 旧领取/旧 router 删除；`TASK-COMPOSEROOT-02`、`TASK-WORKER-03` 关闭 |

## 5. 硬约束

- 不得新增 `backend/internal/app` 生产 `.go` 文件（该目录已于 step 18 删除，`app_shrink` 守卫现拦截其重现）；新实现进 `internal/task/**` 或对应适配器。
- 共享文件（`VERSION`、`CHANGELOG.md`、`docs/**`、`package_roles.go`、两份 baseline、`internal/service/**`、`go.mod`）由调度方合并时统一改。
- 只 `git add -- <精确路径>`，禁止 `git add -A`。
- 本片搬迁或改契约触及的测试同批迁移/改写并跑通专项（`AGENTS.md` §10.11），可单独派测试子 agent；其余未触及测试可以暂红。不得放宽守卫、不得往 `app_shrink_baseline.json` 加文件。
- 每次提交后可继续下一片；不要求全绿，但要求 `go build ./...` 与本片专项通过，失败项如实记录并登记债务。

## 6. 接手时的第一件事

W0b 的两个提交已移植到施工 worktree `F:\Trae projects\open-ai-canvas-pr3`（分支 `codex/pr3-takeover`）：

| 提交 | 内容 |
| --- | --- |
| `eb33754b9` | `worker_delivery.go` + 契约常量 + app 终态改走 `FinishClaimed` |
| `196907d15` | 断点整理，统一 consumer 字面量 |

移植后 `cd backend; go build ./...` 通过。`internal/task/worker_delivery.go`、`worker_delivery_test.go`、`app/task_worker.go` 的 `fenceClaimedTask`/`finishClaimedTaskFunc`、`cmd/server` 的 `TaskForExecution` 与 `SetTaskWorkerDelivery` 注入现在都在 pr3 worktree 里。原 `.waves/w0b-task-worker` 仅作历史存档，不再施工。

## 7. T1 的真实落点（侦察结论）

T1 不是“给 `POST /tasks` 加一个入口”，而是**在任务落库的同一个事务里补写 `TaskControlBinding`**，因为 `LeaseFromTask` 要求的字段全部来自 binding 行：

- 生产任务创建有三条落库路径：`taskmod.PersistAdmitted` → `CreateTaskWith*Hook`（通用任务，已有 `repository.TaskCreateHook` 可复用）、`canvasTaskSubmitter.Commit` → `tx.CommitPreparedTask`（画布任务，无 hook，需在同一 tx 内补写）、以及 cloud agent/ecommerce/shortplay 各自的 `CreateTask` 调用。
- `CreateTaskRequest` 目前没有任何 target/consumer 字段；`ProjectID` 是一字段多义的过渡列，**不能**用它反推 target，否则就是把错误编码固化进控制面。
- 正确形态：`CreateTaskRequest` 增加仅内部可见的 `control *taskControlSpec{Target, Consumer}`；为 nil 即 legacy 无 binding（不猜、不伪造）。首个接线消费者是 canvas，target 直接取 `req.Command.CanvasID`。
- grant 必须由 `authz` 铸造：`ControlService.authorizeTarget` 已做 `verifyGrant`（subject/owner/target/epoch/expiry/read+write 全等校验），T1 复用它暴露一个 `GrantForTarget`，app 侧只负责“取 principal + 建 binding + 落库”，不再自行拼 owner 权限。
- principal 复用 `EcommerceTaskPrincipal` 的映射方式（`authz.Factory().User` + DB 角色/状态），抽成 app 内单一 `TaskPrincipal(userID)`，不新增第二套身份拼装。

### 7.1 T1 与 T1b 的拆分

| 切片 | 消费者 | 说明 |
| --- | --- | --- |
| T1 | 无（只交付能力） | 在 `internal/task` 提供 binding 构造器与 `GrantForTarget`，在 `internal/repository` 提供同事务写入方法 |
| T1b | canvas、cloud agent、ecommerce、shortplay | 由 PR 合入后的主仓库维护者完成：各消费者在 `CreateTaskRequest` 声明真实 target/consumer 并落 binding |

**交付边界裁决（2026-12-07，测试口径按 2026-12-11 裁决更新）：** 建包批次只负责侦查、能力包创建、门面收窄和 DTO/公共协议定义；消费者行为迁移和行为验收留给后续消费者专项批次。搬迁或改契约触及的测试同批改（`AGENTS.md` §10.11），不留给后续维护者。因此 T1 不再接 canvas，只交付可被后续开发者直接使用的公共契约。台账见 `app-dismantling-waves-2026-12-07.md` §0。
