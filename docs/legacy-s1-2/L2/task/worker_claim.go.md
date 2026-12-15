# `worker_claim.go`

> 域：task · 角色：worker 领取来源切换（control / legacy） · 迁移判断：改判修订 · 代码量：约 174 行

## 1. 角色（承担什么）

worker 领取任务的显式开关：`legacy` 只读旧轮询队列；`control` 走控制面（签名 worker grant），校验空结果后可回落 legacy 混合积压。`ClaimedWorkerTask{Task, Lease, Controlled}`。

## 2. 业务逻辑（可验证的事实）

- ✅ 模式二选一；legacy 必须有 Legacy claimer；control 必须有 Control/Grants/Tasks，缺任一构造失败（`worker_claim.go:102-122`）。
- ✅ control 领取：`WorkerGrantToken` 失败/空白→`ErrWorkerGrantRequired`（不回退）；`ClaimNext` 非 `ErrNoTaskAvailable` →直接报错；拿到 lease 后必须 `TaskForExecution` 且 execution.ID==lease.TaskID、consumer 非空；再 `Tasks.Task(lease.TaskID)` 且 `LeaseOwner==lease.WorkerID`（`:142-175`）。
- ✅ 仅当 control 明确 `ErrNoTaskAvailable` 才 `claimLegacyFallback`（legacy 可空；空则回 ErrNoTaskAvailable）（`:152-154,177-184`）。legacy 领取返回 `Controlled=false`（`:186-191`）。
- 🛠️ PR13 04:106 + distilled/02:78：**删除 Legacy 无绑定领取模式**；绿地的 `execution.ClaimNext` 只领取有 durable binding 的任务，无“无绑定也执行”的路径；不再需要 `WorkerClaimMode` 切换与混合积压回退。
- ❓ 旧注释“control 领取后 worker 必须不重算 lease”，但 `ClaimedWorkerTask.Lease` 由控制面返回、worker 仍要在执行前再 fence（见 worker_delivery.go）；绿地以 `FenceClaimed(taskID, workerID) (Lease,error)` 为唯一执行授权。

## 3. 连接（谁用它 / 它用什么）

上游：`application/worker.go:64-73`（type assert `WorkerClaimSource`）、`application/execution_contracts.go:114-119`；下游：`ExecutionControl`（ClaimNext/TaskForExecution）、`WorkerGrantProvider`、`WorkerTaskStore`、`LegacyTaskClaimer`（legacy）。跨域边：task execution → identity worker grant。

## 4. 反思（旧实现的反面教材或可复用内核）

问题：这套“可选 Legacy 回退”把两种领取权威并存，`Controlled=false` 的任务没有 control binding 也能执行，成为 FenceClaimed 放行漏洞的前提；`WorkerClaim` 需要三四个依赖，最危险的路径（无绑定）却是默认兜底。做得好：control 模式任何 grant/lease/任务不匹配都 fail-closed，只有明确的“无任务”才允许降级——这个错误分类本身对。

## 5. 绿地重写落点（What if rewriting）

绿地在 `capability/task/execution` 只保留一种领取：`ClaimNext(workerID, lease)` 仅从有 durable `task_control_bindings` 的任务队列取；worker 身份由 assembly/identity 的签名 grant 或受信任 worker 注册决定，不再有 `WorkerGrantToken` 透传到 task 内部或 legacy 队列。删除 `WorkerClaimMode`/`LegacyTaskClaimer`/`Controlled`。最小测试：未绑定任务永不被领取；过期/伪造 worker 拒绝。

## 6. 证据

`backend/internal/task/worker_claim.go:27-34,102-122,142-191`；改判 `PR13 docs/greenfield/04-slice2-w1bc-spec.md:106`、`PR13 docs/distilled/02-task-generation-models.md:78`。
