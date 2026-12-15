# `application/lifecycle.go`

> 域：task · 角色：application 生命周期读/重试/取消门面 · 迁移判断：收敛合并 · 代码量：约 90 行

## 1. 角色（承担什么）

旧 application 对生命周期用例的薄门面：把 `LifecyclePort`（Retry/Cancel/Query/List/TaskLogs/HydrateProviderRequestID）转给组合根实现，返回 publicTask。

## 2. 业务逻辑（可验证的事实）

- ✅ `ConfigureLifecycle`：port 非 nil（typed-nil 检查），否则 ErrUnavailable（`application/lifecycle.go:25-31`）。
- ✅ `Task(user,id)`：未配置→ErrUnavailable；port.Query 返回 nil→ErrUnavailable；输出 publicTask（`:32-44`）；`Tasks/TasksWithOptions` 直接 port.List（`:45-53`）。
- ✅ `RetryTask`：port.Retry→不同错误→`ruleError`；nil→ErrUnavailable；publicTask（`:54-66`）。
- ✅ `CancelTask` 构造 `TaskCancellationIntent{Source:user_request, ActorID:user}` → `CancelTaskWithIntent`；错误 ruleError（`:67-82`）；`TaskLogs` 直接透传（`:83-88`）；`HydrateTaskProviderRequestID` 可选。
- 旧取消/重试实现仍在顶层 `cancel.go`/`retry.go`，由组合根 `LifecyclePort` 接到 `Canceller`/`Retryer`。

## 3. 连接（谁用它 / 它用什么）

上游：app/handler 调用（旧）；下游：`LifecyclePort`（组合根，实际接 task.Canceller/Retryer/Service）、`ruleError`、publicTask。跨域边：task 生命周期门面 → 历史 app service。

## 4. 反思（旧实现的反面教材或可复用内核）

问题：`task` 已有 `service.go` 的 Query/List 与顶层 `cancel.go/retry.go`，application 再包一层 `lifecycleRuntime` 只是把“用哪个实现”留给组合根；`ruleError` 在此、`LifecycleError` 在顶层、`kernel.AppError` 又在中层，三层错误转换。绿地直接由 `view.Snapshot`、`execution`（取消）、`retry`（重试）各自暴露统一 api；无需 LifecyclePort 万能口。

## 5. 绿地重写落点（What if rewriting）

读：`view.Snapshot/List`；写：取消→`execution`（与 provider 取消对账同属终态），重试→`retry`（新授权后重新 `SubmitForPrincipal`）；日志读→store 读模型。task 不依赖 app service；旧 LifecyclePort 删。

## 6. 证据

`backend/internal/task/application/lifecycle.go:9-93`；并列读面 `backend/internal/task/service.go:23-88`。
