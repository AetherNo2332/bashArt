# `persist.go`

> 域：task · 角色：准入后持久化（配额内创建 + 幂等回放） · 迁移判断：收敛合并 · 代码量：约 82 行

## 1. 角色（承担什么）

旧顶层兜底持久化：把已准入任务在配额内落库；处理“admission 已落库但检查点未落库”的幂等重投。

## 2. 业务逻辑（可验证的事实）

- ✅ `SerializeInput` 顺序：`EnsureInputClientOperationID` → `ProtectSecrets` → `json.Marshal`（`persist.go:33-45`）。密钥保护在序列化前，且 clientOperationID 先补再保护。
- ✅ `PersistAdmitted`：写 `InputJSON`/`BillingOrderID` → `CreateTaskWithinQuota(value, order, afterCreate)`；失败时先 `persistError` 映射（活跃上限/积分不足/模型不可用），未映射再看 `AdmissionTaskForID(userID, value.ID)`：若存在（确定性 ID 重投）返回既有任务，不报失败（`persist.go:48-76`）。
- ✅ `persistError`：`ErrActiveTaskLimit`→“最多 N 个”、`ErrInsufficientCredits`、`ErrLogicalModelUnavailable` 三类转 `LifecycleError` 400（`:78-89`）。
- ❓ `AdmissionTaskForID` 回放没有校验调用方是否 agent/admission 身份；若普通创建复用该 ID 也可能返回既有任务，依赖上层 ID 生成保证唯一。

## 3. 连接（谁用它 / 它用什么）

上游：旧 app 创建路径（composition root）与 app `application/creation.go:128-169` 的 `createWithinQuota` 是其等价体；下游：`PersistHost`（ProtectSecrets / CreateTaskWithinQuota / AdmissionTaskForID / RecordActivity / Log）。跨域边：task → 组合根效果，再落 billing/workspace。

## 4. 反思（旧实现的反面教材或可复用内核）

问题：`persist.go` 与 `application/creation.go`/`storage_admission.go`/`transaction_admission.go` 有 3 套“配额内创建任务”实现（旧顶层 PersistAdmitted、Runtime.createWithinQuota、CommitTransactionTask），对应两套叠层（顶层新控制面 + application 旧实现），错误映射与回放规则各写一遍，是 91 文件膨胀的直接来源。做得好：admission 幂等回放（确定性 ID）+ 错误分类。

## 5. 绿地重写落点（What if rewriting）

不保留独立 `persist.go`；归并到 `capability/task/intake` + `store.Submit` 单事务：Reserve+tasks+binding+idempotency+Wake。错误映射用 `api` 哨兵（`ErrActiveTaskLimit`/`ErrInsufficientCredits` 由 billing/调用方映射）或在 surface 做；幂等由 `CheckIdempotency/Submit` 唯一约束统一，不再有第二套 admission 回放。

## 6. 证据

`backend/internal/task/persist.go:33-89`；等价实现 `application/storage_admission.go:109-122`、`application/transaction_admission.go:19-34`、`application/creation.go:128-169`。
