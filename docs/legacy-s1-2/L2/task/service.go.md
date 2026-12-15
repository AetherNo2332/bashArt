# `service.go`

> 域：task · 角色：任务读查询门面 · 迁移判断：收敛合并 · 代码量：约 112 行

## 1. 角色（承担什么）

旧 task 对 app 暴露的最小查询门面：单任务读取（含上游请求 ID 补全）与列表（任务+订单 map）。

## 2. 业务逻辑（可验证的事实）

- ✅ `Query(userID, taskID)`：`TaskForUser` 归属读，`HydrateProviderRequestID` 只补空值（`service.go:23-36,106-122`）。
- ✅ `List(userID, filter)`：`TasksWithWorkbenchKind(userID, limit, projectID, activeOnly, workbenchKind)` → `BillingOrdersByTaskIDs` → `LatestProviderRequestIDsForTasks`；ProviderRequestID 补全优先级：任务行 → 订单 → 最新请求日志（`:54-88`）。
- ✅ `HydrateProviderRequestID`：只在该字段为空时从订单再日志补，不覆盖任务行（`:108-122`）。
- ❓ `limit` 由调用方分页校验，本层不设上限；`BillingOrdersByTaskIDs` 只按 taskID 查（`billingTaskIDs` 仅取有 BillingOrderID 的），无订单任务 billing 为空。

## 3. 连接（谁用它 / 它用什么）

上游：app 生命周期/任务中心/HTTP；下游：`TaskReadStore`（repository）、`CancellationStore`（`store.go`）、model。跨域边：task 读面 → billing（order map）与 provider 请求日志（补 ID）。

## 4. 反思（旧实现的反面教材或可复用内核）

问题：旧顶层 `Service` 与 `application/lifecycle.go` 的 Task/Tasks 是两套读面；`List` 要同时拿 billing 与 provider 日志补 ID，说明 task 行上的 ProviderRequestID 写回不及时、靠读时拼凑。绿地 `Snapshot` 统一读面 + `Billing` 从 billing api 重读，不再让 task 读 provider 日志表。

## 5. 绿地重写落点（What if rewriting）

`Query/List` 合入 `capability/task/view`：单任务走 `Snapshot`（含 billing 重读）；列表用 store 读模型 + billing 批量端口。`ProviderRequestID` 是执行事实，应由执行层写回任务行（MarkAccepted），读时不回填/不读 provider 日志。

## 6. 证据

`backend/internal/task/service.go:23-36,54-88,106-122`；`application/lifecycle.go:32-53` 为平行读面。
