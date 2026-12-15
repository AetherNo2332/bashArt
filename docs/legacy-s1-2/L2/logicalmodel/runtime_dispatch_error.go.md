# `runtime_dispatch_error.go`

> 域：logicalmodel · 角色：`RouteDispatchUncertain` 错误构造器 · 迁移判断：收敛合并 · 代码量：约 5 行

## 1. 角色（承担什么）
导出一个构造器 `NewRouteDispatchUncertain(message)`，返回包内私有类型 `routeDispatchUncertainError`，使 `task` 等调用方能生成带同一错误身份的“派发结果不确定”错误，并用 `IsRouteDispatchUncertain` 判定。它承载 PR13 明文要求的 `RouteDispatchUncertain` 语义身份。

## 2. 业务逻辑（可验证的事实）
- `NewRouteDispatchUncertain(message)` → `routeDispatchUncertainError{message}`（`runtime_dispatch_error.go:4-5`）；`routeDispatchUncertainError.Error()` 返回 message（`runtime.go:174-176`）；`IsRouteDispatchUncertain` 用 `errors.As`（`runtime_attempts.go:101-104`、`runtime.go:178`）。
- 旧代码三个产生点：
  - `runtime_attempts.go:70` — accepted 但无可恢复 provider request id；
  - `runtime_attempts.go:72` — submission_unknown 且无 provider id；
  - `task/application/provider_submission.go:28-29` — **`Attempts > 1 && ProviderRequestID == ""`** 时构造“旧任务已尝试执行但缺少提交记录，为避免重复扣费已停止自动重发”。
- 判定被 `task/application/worker_execution.go:135-137` 用来把路由准备失败标为 uncertain（“上游请求未发出”）。
- 本文件无状态、无依赖。

## 3. 连接（谁用它 / 它用什么）
- 上游：`task/application/provider_submission.go`（直接调用构造器）、`logicalmodel` 内部恢复路径。
- 下游：无（仅返回私有类型）。
- 跨域边：`logicalmodel → task` 的错误身份契约；绿地应把它放进 `capability/logicalmodel/api/errors.go`，以 `ErrRouteDispatchUncertain` 哨兵或导出 typed error 让 `task` 用 `errors.Is` 判断，不再导出一个构造函数（G1 api 禁导出函数）。

## 4. 反思（旧实现的反面教材或可复用内核）
- 可复用内核：**不确定错误必须有独立身份且文案可解释**；调用方以 `errors.As` 而非字符串判断；把 `Attempts > 1 && ProviderRequestID == ""` 归为不确定而不是可重试。
- 反面 1：在 `api` 层要导出构造函数（旧包根导出 `NewRouteDispatchUncertain`）说明错误类型未作为数据暴露；绿地 `api` 禁止导出函数，应导出错误变量/类型。
- 反面 2：错误类型私有，跨包只能靠构造器 + 判定函数，API 面冗余；message 是字符串，没有 code/field。
- 反面 3：判定点散在 `task` 与 `logicalmodel` 两处（`provider_submission` + `runtime_attempts`），契约 owner 不清晰；绿地应把所有“何时返回不确定”收在 `logicalmodel/attempts` 的纯函数（消费 `Attempts/ProviderRequestID` 输入），`task` 只调它。

## 5. 绿地重写落点（What if rewriting）
- 落点：`capability/logicalmodel/api/errors.go` 定义 `ErrRouteDispatchUncertain`（哨兵）或 `RouteDispatchUncertainError{Message}`；`attempts/internal` 定义判定函数 `Uncertain(attempts int, providerRequestID string) error`（含 `Attempts>1 && ProviderRequestID==""`）；`attempts/attempts.go` 门面导出；`task` 经 api 判定，不再自己拼消息。
- 要保留的语义：错误身份稳定；`errors.Is/As` 可判；`Attempts>1 && ProviderRequestID==""` → uncertain；`accepted/submission_unknown` 无 provider id → uncertain；不得自动重发。
- 必须改变的做法：不导出构造函数（G1）；判定单点；消息可结构化（code + message）。
- 最小测试点：`errors.Is(err, api.ErrRouteDispatchUncertain)`；`Attempts=2/ProviderRequestID=""` 返回该错误；`Attempts=1` 不误判；`ProviderRequestID!=""` 不误判。

## 6. 证据
- `backend/internal/logicalmodel/runtime_dispatch_error.go:1-6` — 构造器。
- `backend/internal/logicalmodel/runtime.go:174-178` — 私有类型与判定导出。
- `backend/internal/logicalmodel/runtime_attempts.go:67-104` — 恢复中的两个 uncertain 分支。
- `backend/internal/task/application/provider_submission.go:28-29` — `Attempts > 1 && ProviderRequestID == ""` 判定调用。
- `backend/internal/task/application/worker_execution.go:135-137` — 调用方对 uncertain 的处理。
- `PR13 docs/greenfield/04-slice2-w1bc-spec.md` §1.2 — `RouteDispatchUncertain` 要求。
