# `idempotency.go`

> 域：task · 角色：业务幂等键/指纹 · 迁移判断：保留并重写 · 代码量：约 74 行

## 1. 角色（承担什么）

任务业务幂等键解析与指纹生成；纯函数，不读数据库。与 `controlplane.go` 的 8 段控制面 KeyHash 是两套并存的键。

## 2. 业务逻辑（可验证的事实）

- ✅ `SubmissionKey`：显式 key → 请求级 `clientOperationID` → `input.metadata.clientOperationId`；trim 后长度 >160 runes 报错（`idempotency.go:17-31`）。
- ✅ `Fingerprint`：sha256 of JSON array `[ProjectID, Type, Operation, Prompt, Provider, Model, LogicalModelID, lower(RouteKind), Input]`（`:47-64`）。
- ✅ `EnsureInputClientOperationID`：只在 metadata 无值时补，不覆盖调用方显式值（`:68-81`）。
- ✅ `MaxIdempotencyKeyRunes = 160`（`:13`）。

## 3. 连接（谁用它 / 它用什么）

上游：`application/input_rules.go:126-139` → `taskmod.SubmissionKey/Fingerprint`；下游：旧版 import `creationplatform` 的 `cp.NewError` 构造 400 错误（`idempotency.go:9,28`）。跨域边：旧 task → creationplatform（将被拆除）。

## 4. 反思（旧实现的反面教材或可复用内核）

问题：一次幂等键校验耦合到将退役的 creationplatform，拆 CP 时 task 也被拖住；同时 task 自有两套键/表（本文件业务键 vs 控制面 8 段 KeyHash + `task_idempotency`），回放判定曾以 CP 的 `PlatformSubmission` 为准，形成双真相。内核：160 上限、优先级、指纹覆盖模型/路由相关字段（防同键改模型/输入）必须保留。

## 5. 绿地重写落点（What if rewriting）

落 `capability/task/intake/internal`：`KeyHash`、`Fingerprint`、长度/空值校验；错误用 task `api` 哨兵（`ErrInvalid` / `ErrFingerprintMismatch`），不 import 其他域。`store.CheckIdempotency/Submit` 同事务唯一约束。❓ 新仓 KeyHash 只含 `userID+idempotencyKey`（`intake/internal`），旧控制面把 consumer/target/subject/client/operation 都纳入哈希；需要确认是否保留旧的作用域语义，否则跨 consumer/target 复用同 key 的回放范围会变宽——在 L1 开放问题列出。

## 6. 证据

`backend/internal/task/idempotency.go:13-31,47-64,68-81`；控制面 hash `controlplane.go:465-473`；TSK-02 `PR13 docs/greenfield/04-slice2-w1bc-spec.md:101`、`creationplatform-decommission…:148,433-444`。
