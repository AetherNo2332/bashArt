# `control_binding.go`

> 域：task · 角色：控制绑定构造与授权校验 · 迁移判断：保留并重写 · 代码量：约 90 行

## 1. 角色（承担什么）

控制绑定行的唯一纯构造器 + `GrantForTarget` 重新授权入口。不持久化，由调用方在同一事务写。

## 2. 业务逻辑（可验证的事实）

- ✅ `NewControlBinding` 校验：task 非空且有 ID；`owner.Valid()`；`task.UserID` 非空时必须等于 `owner.ID`；`target.Valid()`；consumer 规范非空；clock 非零；`authz.ValidateGrant(grant, now)`；`grant.Owner==owner && grant.Target==target`；grant 必须同时含 read+write 能力；序列化 capabilities；`epoch=grant.Epoch`、`grantExpiresAt=grant.ExpiresAt`、`ResolutionVersion=1`（`control_binding.go:31-80`）。
- ✅ `GrantForTarget`：先 `ready` 与 `validatePrincipal`，再 `target.Valid()`，走 `authorizeIdentityTarget`（Authorize + verifyGrant），不落库（`control_binding.go:85-96`）。

## 3. 连接（谁用它 / 它用什么）

上游：`application/idempotency.go:97` 调 `NewControlBinding`；`ControlService.Submit` 自己另建 binding 而未复用（`controlplane.go:145-149`）。下游：`authz.ValidateGrant`、model.TaskControlBinding。跨域边：identity/authz → task 的 Grant 契约（由 api 适配）。

## 4. 反思（旧实现的反面教材或可复用内核）

问题：存在两条绑定构造路径——`ControlService.Submit` 直接 new struct（没有 grant 校验），本文件是带校验的纯构造器，二者并存意味着“能绕过校验”。`GrantForTarget` 又要求 `s.ready`（依赖 targets），把授权与读服务耦合。

## 5. 绿地重写落点（What if rewriting）

落 `capability/task/intake` 的 `internal/binding.go`（纯校验，无 DB）+ `store` 同事务写 `task_control_bindings`。grant 由 `identity/api.TargetAuthorizer` 产生、assembly 适配成 task api 的 `Grant`。所有提交路径（TSK-01 `SubmitForPrincipal`）必须只走这一构造器。最小测试：错 owner、错 target、缺 read/write、过期 grant、空 clock 全拒绝。

## 6. 证据

`backend/internal/task/control_binding.go:31-80,85-96`；旧绕过 `backend/internal/task/controlplane.go:145-155`。
