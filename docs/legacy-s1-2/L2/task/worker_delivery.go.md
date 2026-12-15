# `worker_delivery.go`

> 域：task · 角色：worker 租约围栏与终态结果投递 · 迁移判断：改判修订 · 代码量：约 179 行

## 1. 角色（承担什么）

worker 侧的围栏与投递工具：从 task+control binding 推导 `ExecutionLease`；终态后路由给 consumer sink；旧领取升级为受控租约。

## 2. 业务逻辑（可验证的事实）

- ✅ `LeaseFromTask`：task/binding 非空且 binding.TaskID 匹配；owner/target/grantID 非空、epoch>0、GrantExpiresAt 非零；CapabilitiesJSON 必须能解且 Valid；expiresAt 取分钟级 `min(GrantExpiresAt, task.LeaseExpiresAt)`；最终 `lease.Validate(now)`（`worker_delivery.go:34-68`）。
- ✅ `DeliveryLeaseFromTask`：终态写后 worker 租约已清，用 grant 过期时间；复制 task、强制 LeaseOwner=workerID、清 LeaseExpiresAt 后复用 LeaseFromTask（`:74-82`）。
- ✅ `FenceTask`：runtime nil→`ErrWorkerRuntimeUnavailable`；租约有效后再 `TaskForExecution` 验证（`:86-98`）。
- ✅ `DeliverTerminal`：仅终态可投；consumer 必须非空；envelope 用 binding.ConsumerKind + `ResultRef{Target: lease.Target, Version: binding.ResolutionVersion}`（`:103-124`）。
- 🛠️ **漏洞**：`FenceClaimed` 返回 `(lease, fenced bool, err)`；无 runtime/repo/task、`IsMissing(binding)`、`binding==nil` 都返回 `(zero,false,nil)`（`worker_delivery.go:129-148`）；调用方 `application/worker.go:92-105` 收到 `fenced=false` 后仍继续执行任务，只在 `FinishClaimed` 里跳过投递。PR13 04:105 锁定：**失败必须释放租约并直接返回错误，绝不允许 `fenced=false` 继续执行**；绿地 `execution.FenceClaimed` 已改为 `(Lease,error)`（`capability/task/execution/execution.go`）。
- ✅ `FinishClaimed`：未 fenced 就只回 terminalErr；重读 task 必须仍是终态，重读 binding，生成 delivery lease，30s 超时投递；投递失败 `errors.Join` 不改终态、只记日志（`:155-189`）。

## 3. 连接（谁用它 / 它用什么）

上游：`application/worker.go:91-106`（finisher）、`application/execution_contracts.go`；下游：`WorkerDelivery`（TaskForExecution/Route）、`WorkerBindingRepository`（Task/TaskControlBindingForTask/IsMissing）、model。跨域边：task execution → consumer sink（经 SinkRouter / taskadapters）。

## 4. 反思（旧实现的反面教材或可复用内核）

严重问题：`FenceClaimed` 的 `(bool,error)` 契约让“围栏失败”与“无绑定旧任务”混为一谈并静默继续执行——正是圣经点名的 `fenced=false` 放行漏洞，旧仓还把释放租约做成仅记日志、依赖调用方自觉；`WorkerBindingRepository` 直接暴露 repository 语义给 worker。做得好：`LeaseFromTask` 的所有字段都 fail-closed、Delivery 用 min 过期、DeliveryLease 区分“执行租约”与“投递权限”、投递失败不回滚终态。

## 5. 绿地重写落点（What if rewriting）

落 `capability/task/execution`：`FenceClaimed(ctx, taskID, workerID) (api.Lease, error)`——任务/binding/epoch/grant/lease 任一无效即 `ReleaseLease` 并返回 error（释放失败 join 进 error，仍不回成功）；删除 `bool`/legacy 分支。`FinishClaimed` 改为 `CompleteClaimed/FailClaimed` 终态 + `ResultSink`（由 taskadapters 注册 consumer sink，sink 自己再验 lease/epoch/owner）。最小测试：无绑定、过期、epoch 不符、worker 不符都返回 error 且租约被清。

## 6. 证据

`backend/internal/task/worker_delivery.go:34-82,86-98,103-148,155-189`；漏洞 `application/worker.go:92-105`；改判 `PR13 docs/greenfield/04-slice2-w1bc-spec.md:105`、`PR13 docs/distilled/02-task-generation-models.md:75`；新仓 `capability/task/execution/execution.go` FenceClaimed。
