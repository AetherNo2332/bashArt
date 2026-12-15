# `application/worker.go`

> 域：task · 角色：worker 调度循环与 finisher（FenceClaimed 放行点） · 迁移判断：改判修订 · 代码量：约 105 行

## 1. 角色（承担什么）

旧 worker 调度器：反复取全局并发槽、claim 任务、带槽启动 goroutine 执行；finisher 在非 Controlled 领取时尝试把旧任务升级为控制面租约并投递终态。

## 2. 业务逻辑（可验证的事实）

- ✅ `start`：`slots` 容量 maxSlots；先 dispatch；`2s` ticker + `WakeChannel` 触发 dispatch；ctx 结束返回（`application/worker.go:12-27`）。
- ✅ `dispatch`：ctx 结束/Draining→return；`host.Concurrency()` 出错打日志；`for len(slots)<concurrency`：`AcquireSlot(ctx,concurrency)`（非 acquired 返回）；nil slot 返回；claim ctx 5s 超时；`claim(claimCtx, slot.Token())`；失败/空任务：释放槽；非 ErrNoTaskAvailable 打日志；return；`startClaim`（`:28-63`）。
- ✅ `claim`：若 delivery 实现 `WorkerClaimSource` 则 `ClaimWorkerTask(ctx,owner,45s)`；否则 `store.ClaimNextTask(ctx,owner,45s)` → `ClaimedWorkerTask{Task:t}`（Controlled=false）（`:64-73`）。
- ✅ `startClaim`：占 slot→host.RunTask(func)；defer 释放槽/释放全局 slot/wake；processClaimedTask；失败 Log；结束后 `WakeAfterTask(taskID,input)`；RunTask 未启动→还槽+释放任务租约（`:74-90`）。
- 🛠️ **finisher 漏洞**：`lease, fenced := claim.Lease, claim.Controlled`；非 Controlled 时 `FenceClaimed(...)`；**err != nil 只 `ReleaseTaskLease` + Log，不返回也不阻止执行**；返回闭包调 `FinishClaimed(..., fenced, cause)`（fenced=false 就只回 cause、不投递）→任务照常执行完（`:91-107`）。这正对应圣经“FenceClaimed 失败必须释放租约并直接中止返回错误”的改判点（04:105；distilled/02:75）。

## 3. 连接（谁用它 / 它用什么）

上游：`execution_contracts.go:91-99`（Runtime.Start）、`worker.go` 自身；下游：`WorkerHost`（Concurrency/AcquireSlot/RunTask/WakeChannel…）、`WorkerStore`、`worker_execution.go`、`worker_delivery.go`（FenceClaimed/FinishClaimed）。跨域边：task execution → worker runtime 宿主、consumer sink。

## 4. 反思（旧实现的反面教材或可复用内核）

病灶：finisher 把“围栏失败”当“旧任务无绑定”处理，继续执行（安全漏洞）；`!claim.Controlled` 的 legacy 路径本就不该存在；`claim` 的 fallback 到 `store.ClaimNextTask` 绕过控制面；调度逻辑（2s ticker、槽、goroutine）在 task application 里绑定旧 worker 生命周期；`WakeAfterTask` 依赖 input JSON。做得好：全局槽+任务租约同时续；RunTask 拒启动时归还槽与租约；任务结束唤醒以尽快消费。

## 5. 绿地重写落点（What if rewriting）

绿地：worker 调度循环在 `taskadapters`/assembly 的 worker runtime；它调 `capability/task/execution` 的 `ClaimNext`→`FenceClaimed`（失败即释放、返回错误、本任务结束）→执行→`MarkAccepted`/`CompleteClaimed`/`FailClaimed`。删除 legacy `ClaimNextTask` 回退与 `Controlled` 布尔；`Slot` 只作并发治理（不再作为租约身份）。保留 15s 续租 45s、2s 轮询+Wake、失败还槽等；`FenceClaimed` 失败后不得继续执行（最小测试：伪造/缺失 binding 直接 error）。

## 6. 证据

`backend/internal/task/application/worker.go:12-27,28-63,64-73,74-90,91-107`；漏洞改判 `PR13 docs/greenfield/04-slice2-w1bc-spec.md:105`、`PR13 docs/distilled/02-task-generation-models.md:75`；旧 `FenceClaimed` `worker_delivery.go:129-148`。
