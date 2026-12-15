# `application/idempotency.go`

> 域：task · 角色：旧 application 提交/幂等/Commit 编排 · 迁移判断：改判修订 · 代码量：约 116 行

## 1. 角色（承担什么）

旧 application 的提交门：`SubmitTask` 解析业务键走 `submitResolved`（由组合根持有 `PlatformSubmission` 事务并回调 Prepare/Commit），`CommitTask` 负责配额/控制绑定写入；`resolvedEffect` 将 Control 转成 `NewControlBinding` 并包一层事务 effect。

## 2. 业务逻辑（可验证的事实）

- ✅ `SubmitTask`：`SubmissionKey(intent)` → `submitResolved`（`application/idempotency.go:13-22`）≈ 新仓 intake 的入口。
- ✅ `submitResolved`：先 Draining 503（在幂等检查前，避免维护期回放）；解析 input；非 Admission 下 cloud_agent 拒；Fingerprint；`effects.SubmitResolved(ResolvedSubmission{UserID, Key, Fingerprint, ObjectID=metadata.nodeId, Intent, Prepare: PrepareTask, Commit: CommitTask})`（`:23-46`）——**回放判定在组合根/`PlatformSubmission` 里**。
- ✅ `CommitTask`：`resolvedEffect` → 设 BillingOrderID → Policy → `createWithinQuota(t,order,policy,effect,record,CallerHoldsStorageMu)` → 错误 MapCreateError → `recordCreation`（`:50-73`）。
- ✅ `resolvedEffect`：`AfterTaskCreate` 为空用 `DefaultPlatformEffect`；`Control==nil` 直接返回 effect；否则需要 grants→TaskPrincipal→GrantForTarget（`context.Background()`！）→`NewControlBinding`→包 `effect + tx.CreateControlBinding`（`:74-112`）；`CanvasControl(id)` 空串→nil，否则 Target{canvas,id}/Consumer canvas（`:113-119`）。
- 🛠️ TSK-02：PR13 要求废除 `PlatformSubmission` 双表双真相，`task_idempotency` 为唯一幂等 + 授权上限表；同键同指纹回放原 Handle、异指纹 `ErrFingerprintMismatch`；并发/事务原子（04:101；decommission:433-444）。绿地 `intake.Submit` 先授权、`store.CheckIdempotency` 再 `store.Submit` 同事务。
- 🛠️ `Control` 可空（`a.Control==nil` 时无绑定直接提交）是 Legacy 无绑定路径的另一入口；新仓 Control/Target/Consumer 必填。

## 3. 连接（谁用它 / 它用什么）

上游：`application/creation.go:12-26`、`application/creation_preflight.go:157-163`（replay）、`application/local_submission.go:38-40`；下游：`effects.SubmitResolved`（组合根、billing/PlatformSubmission 事务）、`TaskStore.CreateAdmittedTask`、grants。跨域边：task 提交 → billing.Reserve/订单、PlatformSubmission（旧 CP 业务归属）。

## 4. 反思（旧实现的反面教材或可复用内核）

病灶：① 提交幂等回放与该由 task 自持的幂等表，实际由组合根以 `PlatformSubmission(user+application+key+objectID)` 判定，`task_idempotency` 是另一张表——双真相（CPDT-02）；② `CommitTask` 允许 `Control==nil`，绑定可缺；③ `resolvedEffect` 用 `context.Background()` 做授权，丢弃请求 ctx 的取消/超时；④ 授权放在 Commit 事务前（Prepare/Commit 之间还隔着调用方编排），不是“先授权后报价”的严格顺序——报价已在前面的 `createTask` 做了。做得好：业务键/指纹分离、Prepare 不落库、提交在一个 effect 里写 binding（同事务）。

## 5. 绿地重写落点（What if rewriting）

整体被 `SubmitForPrincipal` 取代（落 `capability/task/intake`）：validatePrincipal → Authorizer.Authorize（先授权，防越权探测价格）→ Preflight（路由+报价）→ ProtectTaskSecrets → 单事务（Reserve + tasks + binding + idempotency + Wake）。KeyHash 与 Fingerprint 归 intake/internal；`PlatformSubmission` 字段并入 `task_idempotency(max_charge_set/max_charge_microcredits/application/business_ref/actor/client_id/operation_id)`（04:92）。`CanvasControl` 这类消费域辅助应归消费域 adapter。

## 6. 证据

`backend/internal/task/application/idempotency.go:13-46,50-73,74-119`；TSK-01/02 `PR13 docs/greenfield/04-slice2-w1bc-spec.md:95-101`；双真相 `creationplatform-decommission…:433-444`。
