# `cancel.go`

> 域：task · 角色：用户取消写命令（终态 CAS + 计费收尾） · 迁移判断：保留并重写 · 代码量：约 131 行

## 1. 角色（承担什么）

旧顶层 `Canceller` 是生命周期写入口：读任务→条件写终态→取消收尾。依赖 `CancellationStore` 与 `CancelHost`（组合根适配），并用 `task/runtime` 写诊断。

## 2. 业务逻辑（可验证的事实）

- ✅ 来源只许 `user_request / parent_cancelled / parent_failed / worker_context`（`cancel.go:40-44`）。
- ✅ 状态只解读 queued/running；已 cancelled 幂等返回原任务；其余状态报错（`cancel.go:49-54`）。
- ✅ 先 `HydrateProviderRequestID` 补上游 ID；用户主动取消且 `UpstreamSubmitted`（有 ProviderRequestID，或 MediaStage 非空，或 stage 不允许取消）则拒绝（`cancel.go:56-64`、`lifecycle_rules.go:23-39`）。
- ✅ CAS `CancelTaskIfStatus(user,id,expectedStatus,now,intent)` 成功后写 cancelled/CompletedAt/来源；`CancelActiveTask` 停 worker；回放归并、日志失败只记日志，不让已落库 cancelled 回退为“取消失败”（`cancel.go:73-103`）。
- ✅ 计费：有 `ProviderRequestID` → 后台请求上游取消；无且原状态 queued → 立即退款；无且原状态 running → `MarkBillingUncertain`（可能已发上游），不直接退款（`cancel.go:108-124`）。
- ✅ 上游取消不阻塞响应：`RunWorkerTask` 失败（drain）时当前请求同步执行首次取消，30s 超时（`cancel.go:126-142`）。

## 3. 连接（谁用它 / 它用什么）

上游：`application/lifecycle.go:67-81` → LifecyclePort.Cancel；下游：repository CAS、`task/runtime` 诊断、计费（Refund / MarkUncertain）、provider 取消（`application/provider_cancellation.go`）。跨域边：task → billing、provider。

## 4. 反思（旧实现的反面教材或可复用内核）

问题：顶层 `Canceller`、`application/lifecycle.go`、`application/provider_cancellation.go` 三处都能触发取消/终态收尾，策略分散；`CancelHost` 8 个函数是反向依赖袋。做得好：CAS-first（先落终态再收尾）、已提交上游不可硬取消、区分“未执行立即退款 / 可能已提交待核对”。

## 5. 绿地重写落点（What if rewriting）

落 `capability/task/execution`（与 terminal 共用 `internal/outcome` 纯规则）：CAS 写 + provider cancel 端口 + billing api；取消规则（status/stage/providerRequestID/refund→uncertain）做成纯函数。按 PR13 04:106 取消 Legacy 无绑定领取与回调，但取消接口与终态语义保留。最小测试：queued 无上游→退款；running 无 ID→uncertain；有 ID 已提交用户取消失败；重复取消幂等。

## 6. 证据

`backend/internal/task/cancel.go:36-124`、`lifecycle_rules.go:23-39`、`application/provider_cancellation.go:14-15,104-145`；旧回调债务 `PR13 docs/greenfield/04-slice2-w1bc-spec.md:106`。
