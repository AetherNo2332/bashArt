# `controlplane.go`

> 域：task · 角色：控制面服务（读/授权/领取，旧版 Submit） · 迁移判断：保留并重写 · 代码量：约 530 行

## 1. 角色（承担什么）

旧 task 的控制面核心：Submit/Get/List/Cancel/Retry/Subscribe/ClaimNext/TaskForExecution。所有入口先校验 Principal，owner 只允许 user kind，跨 owner 统一按 not found 处理。

## 2. 业务逻辑（可验证的事实）

- ✅ Principal：ID 或 Subject 非空、Owner.Valid、Actor.Valid（`controlplane.go:443-451`）；`Owner.Kind` 必须是 user（`:126-128`）。
- ✅ 幂等 KeyHash = sha256(`ownerKind\0ownerID\0consumer\0targetKind\0targetID\0subject\0clientID\0operationID`)（`:465-473`）；Fingerprint 覆盖 owner/subject/kind/target/consumer/spec 各字段（`:475-486`）。同键异指纹经 repository `ErrTaskControlFingerprintMismatch` 拒收；并发竞态 `replayAfterRace` 读已存行，同指纹回放同 task、异指纹拒绝（`:159-171,420-432`）。
- ✅ `Submit`：ready→validatePrincipal→Submission.Validate→ownerKind→normalize→fingerprint→建 task/binding/idempotency→`SubmitTaskControlPlane(... authorize)`，authorize 在 repo 事务内执行（`:116-172`）。它**不做路由/报价/配额/扣费**。
- ✅ Get/List：owner-scoped；List limit ≤0 或 >100 回退 50；满页给 `NextCursor=最后 ID`（`:177-221`）。
- ✅ Cancel CAS→0 行时 `classifyWriteMiss` 区分 not found 与状态不允许（`:224-239,436-441`）。
- ✅ Retry：读 owner task→target 仍 Valid→重新 authorize→`RetryTaskForControlOwner` CAS（`:243-269`）。
- ✅ ClaimNext：必须 worker authorizer + 非空 token；验证 worker grant 且 consumers 非空；`ClaimNextControlTask(workerID, consumers, leaseTTL)`；租约 WorkerID 必须等于 grant worker；`lease.Validate(now)`；默认 leaseTTL=2m（`:101-104,287-327`）。
- ✅ TaskForExecution：只从 lease 读，按 owner/target/epoch/worker 查；binding 的 GrantID 与 capabilities 必须与 lease 完全一致（`:331-353`）。
- 🛠️ `Subscribe` 返回 `ErrSubscribeUnavailable`（`:271-281`）；TSK-04 只需统一 `Snapshot`，不保留空订阅壳。
- 🛠️ PR13 §8.7 已改判：所有消费者经 `Runtime.SubmitForPrincipal` 提交，`ControlService` 只留读/授权/领取（`creationplatform-decommission…:418-431`）；绿地把 `Submit` 从公共契约移除，不保留两条提交入口。

## 3. 连接（谁用它 / 它用什么）

上游：HTTP/app 适配、worker（ClaimNext/TaskForExecution）、消费者；下游：`ControlPlaneRepository`（8 方法，由 repository 实现）、`TargetResolver`（authz.TargetRegistry 窄切片）、`TaskWorkerAuthorizer`。跨域边：task → identity/authz、repository。

## 4. 反思（旧实现的反面教材或可复用内核）

旧架构病灶：① 单文件 530+ 行，提交/读/取消/重试/领取/授权全混，god service；② `Submit` 与 `Runtime.SubmitTask/CreateTask` 双提交轨（`application/creation.go:73-97`），前者能绕过路由/计费/配额直接创建 queued task；③ `ControlPlaneRepository` 塞了 8 个 SQL 式操作，`authorize func()` 回调穿过 repository，控制平面与存储强绑定；④ `Submit` 自建 binding 绕过 `NewControlBinding` 的 grant 校验；⑤ `Subscribe` 空实现。做得好（要保留）：owner 只从 principal 推导、跨 owner 统一 not found、KeyHash 8 段域隔离、租约返回前校验 grant→binding→lease 三层一致、claim 后强制 workerID 匹配。

## 5. 绿地重写落点（What if rewriting）

拆分：`api`（ControlPlane 四方法）；`intake`（SubmitForPrincipal/QuoteTask/幂等/授权前置）；`view`（Snapshot）；`retry`（ApplyRetryCap + RH 资格）；`execution`（ClaimNext/FenceClaimed/终态）。顺序固化：validatePrincipal → Authorizer.Authorize/铸 Grant → Preflight → ProtectTaskSecrets → 单事务（Reserve+tasks+binding+idempotency+Wake）（PR13 04:95-100）。写面由 `store` 持 `task_control_bindings`/`task_idempotency` 唯一约束与 CAS。不搬 530 行 god object。

## 6. 证据

`backend/internal/task/controlplane.go:93-105,116-173,177-269,287-353,383-407,443-486`；改判 `PR13 docs/design/gen2/creationplatform-decommission-decision-2026-12-12.md:377-431`、`PR13 docs/greenfield/04-slice2-w1bc-spec.md:94-105`。
