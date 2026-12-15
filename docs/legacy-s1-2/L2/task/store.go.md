# `store.go`

> 域：task · 角色：task 读/取消窄端口定义 · 迁移判断：收敛合并 · 代码量：约 33 行

## 1. 角色（承担什么）

顶层核心的窄持久化端口声明；由 `*repository.Repository` 结构满足，组合根注入。

## 2. 业务逻辑（可验证的事实）

- ✅ `ProviderRequestIDStore`：BillingOrder(id)、LatestProviderRequestIDForTask(taskID)（`store.go:18-21`）。
- ✅ `TaskReadStore`：TaskForUser、TasksWithWorkbenchKind、BillingOrdersByTaskIDs、LatestProviderRequestIDsForTasks（`:24-30`）。
- ✅ `CancellationStore`：TaskForUser、`CancelTaskIfStatus(user,id,expected,now,intents...)` CAS（`:35-39`）。
- 无独立业务规则；语义重点在“按 user 归属、CAS 期望状态、只补空值”。

## 3. 连接（谁用它 / 它用什么）

上游：`service.go`、`cancel.go`；实现：`repository.Repository`（隐式结构满足）。跨域边：读面跨 billing/provider 日志。

## 4. 反思（旧实现的反面教材或可复用内核）

问题：虽然注释强调“不 import repository”，但端口方法名/返回类型来自 `model` 与 repository 语义（WorkbenchKind 过滤、订单 map、请求日志），本质上把 repository 的读法抄进 task；与 G1 的“api ≤12 interface / ≤40 符号”相比，这些细碎接口应合并进一个 task Store 端口。做得好：用端口而不是具体 repo，方向是对的。

## 5. 绿地重写落点（What if rewriting）

落 `capability/task/api/deps.go` 的单 `Store`（CheckIdempotency/Submit/ReadTask/ClaimNext/LoadExecution/MarkAccepted/FinishTask/ReleaseLease/LoadRetry/TaskFactForOrder，见新仓）与 `capability/task/store` 的 SQL 适配；不再拆三个读/取消小接口，不暴露 provider 日志查询。

## 6. 证据

`backend/internal/task/store.go:18-39`；对照新仓 `capability/task/api/deps.go` 的 `Store`。
