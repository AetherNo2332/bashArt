# `store/control.go`

> 域：creationplatform · 角色：`TaskControl` 端口适配（cancel/retry/recover-media + wake） · 迁移判断：收敛合并 · 代码量：约 47 行

## 1. 角色（承担什么）

把 CP 的 `TaskControl` 窄端口接到 task 的既有动作入口（`TaskActions`）：`CancelTask`、`RetryTask`、`RecoverTaskMedia`、`WakeTaskDispatcher`，并把错误统一成 CP 的 `action_not_allowed` 语义。

## 2. 业务逻辑（可验证的事实）

- ✅ `TaskActions` 端口（`store/control.go:13-18`）：`CancelTask(ctx,user,task)`、`RetryTask(user,task)`、`RecoverTaskMedia(user,task)` 都返回 `*model.Task`，`WakeTaskDispatcher()`；注释明确“实现仍负责最终状态校验与权限”（`:11-12`）。
- ✅ `Control` 实现 `cp.TaskControl`（`:23`）；`NewControl` 对 nil actions → `cpapp.ErrApplicationUnavailable`（`:25-30`）。
- ✅ `Cancel/Retry/RecoverMedia` 都调用对应动作并把 error 交给 `cpapp.PlatformActionError`（`:32-45`）：task 的 4xx `kernel.AppError` → `action_not_allowed`（`generation_errors.go:72-82`）；其它错误走 `PlatformError`（如 503 → unavailable、5xx 原样）。
- ✅ `WakeDispatcher` 直接转发（`:47`）；但**谁调用 Wake 由上层决定**——`service.go` 的 `Retry`/`RecoverMedia` 成功后调，`Cancel` 不调（`service.go:197-215`）。
- ⚠️ 错误映射在适配器里做：任务控制面的 4xx 被压成 `action_not_allowed`，丢失了具体原因（如“任务尚未终态”“已在取消中”）；只有上层拿 `PlatformActionError` 前保留原文 Message。绿地的 surface 应保留可区分错误。

## 3. 连接（谁用它 / 它用什么）

- 上游：`cmd/server/bootstrap/creation_runtime.go:28-31` `cpstore.NewControl(svc)`（`svc` 是 `Host`，满足 `TaskActions`）；`service.go:197-215` 调 `Cancel/Retry/RecoverMedia/WakeDispatcher`。
- 下游：task 控制面入口（旧 `TaskActions` 由组合根 `Host` 的方法实现：`CancelTask/RetryTask/RecoverTaskMedia/WakeTaskDispatcher`），最终进 `task.ControlService`/`task/application`。
- 跨域边：`creationplatform → task`（动作动词与唤醒）。绿地：`capability/task` 的 control/execution 动词即 `Cancel/Retry/RecoverMedia` 的本体；`service.go` 的门禁逻辑合入 `task`，不再需要 CP 的适配层。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用：动作入口“先门禁（`service.go` 快照允许）后转发”，适配器仍让 task 做最终校验；重试/恢复媒体成功后显式唤醒 worker。
- 问题：一个只有转发的薄适配器（4 个方法），每次加动作都要改 CP 接口 + 适配器 + 组合根；`TaskControl` 的窄端口没有带来真正解耦，因为实现仍是一个 `Host` 值。
- 问题：错误映射把控制面 4xx 统一成 `action_not_allowed`，调用方无法区分“状态不允许”与“参数/权限错误”。

## 5. 绿地重写落点（What if rewriting）

- 落点：删除本文件；`Cancel`/`Retry`/`RecoverMedia` 属 `capability/task` 自身（`execution`/`retry` 子包 + `api.ControlPlane` 或独立 action 接口）；`Wake` 在提交/重试事务后由 task 内部调用（新仓 `intake` 已有 `wake` 端口）。
- 保留：动作后的最终校验在 task；retry/recover 成功后唤醒；Cancel 不唤醒 worker 的语义。
- 改变：错误由 task api 的 `Err*` 表达，surface 映射 HTTP；不把 4xx 一律归一为 `action_not_allowed`。
- 最小测试：对终态/非终态任务调用 retry 的拒绝；`pending_review` 不 retry 的拒绝来源（旧在 `service.go:186-189` 与 `facts.go`）；成功后 `Wake` 调用次数。

## 6. 证据

- `backend/internal/creationplatform/store/control.go:11-30` — 端口与构造。
- `backend/internal/creationplatform/store/control.go:32-47` — 三个动作转发与唤醒。
- `backend/internal/creationplatform/application/generation_errors.go:72-82` — `PlatformActionError` 归一。
- `backend/internal/creationplatform/service.go:159-216` — 动作门禁、Wake 时机。
