# `application/cancellation_contracts.go`

> 域：task · 角色：取消对账的端口与配置（application 层） · 迁移判断：收敛合并 · 代码量：约 81 行

## 1. 角色（承担什么）

旧 application 层“上游取消失败/待确认”对账的依赖声明与配置入口；不是业务实现（实现在 `provider_cancellation.go`）。

## 2. 业务逻辑（可验证的事实）

- ✅ `ConfigureCancellation`：store/billing 非 nil，effects 的 `RunLoop/Hydrate/Input/Context/Supports/Cancel/Query` 全部非 nil，否则 `ErrUnavailable`（`application/cancellation_contracts.go:37-48`）。
- ✅ `StartProviderCancellation` / `RequestProviderCancellation` 在未配置时返回 `ErrUnavailable`（`:49-60`）。
- ✅ `CancellationInput`：解密 InputJSON → 按 `generation.Input` 严格解码（`logicalmodel.DecodeStateJSON`）→ `resolve(Config)` → 重新 marshal；返回 wire 与 `InterfaceType`；nil 参数/失败返回错误（`:67-85`）。

## 3. 连接（谁用它 / 它用什么）

上游：`application/lifecycle.go` 的 CancelHost → `RequestProviderCancellation` 与 `StartProviderCancellation` 后台循环；下游：`task/runtime.BillingLifecycle`、generation、logicalmodel、provider（通过 effects）。跨域边：task → provider 取消协议、billing。

## 4. 反思（旧实现的反面教材或可复用内核）

问题：独立 `cancellationRuntime` 与主 worker/终态协调器并立，取消相关端口/效果在这里再定义一套；`CancellationEffects` 10 个函数字段（`RunLoop` 到 `Query`），由组合根全量装配，依赖袋偏大。内核：`CancellationInput` 强制复用任务创建时同一 wire 解码与 config 解析精度（trailing token 等），避免取消请求用另一套解析——这一点应保留。

## 5. 绿地重写落点（What if rewriting）

取消对账归 `capability/task/execution/internal/cancel`（与终态共用结果规则）；端口只保留 `CancelProvider(ctx, config, providerRequestID)` / `QueryProvider`，由 assembly 接 provider/protocol；`RunLoop` 由 assembly/worker runtime 提供，task 不持调度器。`CancellationInput` 的解密/解码属于适配，放 `taskadapters` 或 assembly。

## 6. 证据

`backend/internal/task/application/cancellation_contracts.go:13-48,49-60,67-85`；实现 `application/provider_cancellation.go:14-164`。
