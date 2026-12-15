# `application/grantor_func.go`

> 域：task · 角色：控制授权者函数适配器 · 迁移判断：收敛合并 · 代码量：约 26 行

## 1. 角色（承担什么）

把组合根的 principal 铸造与 target 授权能力适配成 task 的 `ControlGrantor` 接口；两个函数任一缺失即不可用。

## 2. 业务逻辑（可验证的事实）

- ✅ `TaskPrincipal`：`Principal==nil`→`ErrUnavailable`，否则回调（`grantor_func.go:20-25`）。
- ✅ `GrantForTarget`：`Target==nil`→`ErrUnavailable`，否则回调（`:27-32`）。
- ✅ 编译期断言实现 `ControlGrantor`（`:18`）。无业务决策。

## 3. 连接（谁用它 / 它用什么）

上游：`application/idempotency.go:86-97` 在 `Control!=nil` 时用 grants.TaskPrincipal/GrantForTarget 铸 binding；下游：identity/authz（组合根）。跨域边：task ↔ identity 的授权边（绿地为 `api.Authorizer`）。

## 4. 反思（旧实现的反面教材或可复用内核）

函数式适配避免 task 直接 import identity/worker，本身没错；问题在于它属于旧 `ControlGrantor`（要求 userID→principal 的“按用户铸造”）这套逻辑，新仓 TSK-01 要求提交入口就带 authz-minted `Principal`（`ValidatePrincipal` `Owner.Kind=="user"`），不应再由 task 内部 `TaskPrincipal(userID)` 反铸身份——那会绕过认证会话。绿地的 `api.Authorizer.Authorize(ctx, principal, taskID, target, consumerKind, workbenchKind, capability)` 直接接已解析 principal。

## 5. 绿地重写落点（What if rewriting）

该适配归 assembly/taskadapters：identity `TargetAuthorizer` → `task api.Authorizer`；task 不再有 `TaskPrincipal(userID)` 能力。保留“任一回调/端口缺失即 fail-closed”。

## 6. 证据

`backend/internal/task/application/grantor_func.go:13-32`；调用 `application/idempotency.go:86-97`；对照新仓 `capability/task/api/deps.go` 的 `Authorizer`。
