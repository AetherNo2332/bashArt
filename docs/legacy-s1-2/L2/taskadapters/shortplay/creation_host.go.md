# `shortplay/creation_host.go`

> 域：taskadapters · 角色：shortplay 任务创建事务桥（CreateTaskWithCommit，历史） · 迁移判断：明确退役 · 代码量：约 45 行

## 1. 角色（承担什么）

把 shortplay 提交接到旧 `taskapp.Runtime.CreateTask`，并用 `SubmissionAuthority.AfterTaskCreate` 在任务创建同一事务内执行 `effect`（shortplay 的 job/资产状态）；`CreationTxBinder` 把 `taskapp.StoreTxPort` 转成 `CreationTxPort`，不匹配返回 false 并 fail-closed（`backend/internal/taskadapters/shortplay/creation_host.go:12-49`）。

## 2. 业务逻辑（可验证的事实——不迁入）

- ✅ `runtime/bind/effect` 任一 nil→`taskapp.ErrUnavailable`（`:21-24`）。
- ✅ 用 `logicalmodel.DecodeStateJSON(raw, &TaskIntent)` 解码客户端请求；失败上抛（`:25-28`）。
- ✅ `AfterTaskCreate`：binder 不认得该 port 或 tx nil→`ErrUnavailable`；执行 `effect(tx, task)`；成功后置局部 `applied=true`；`CreateTask` 返回后若 `!applied` 或 task nil→`ErrUnavailable`（不返回半成功）（`:29-48`）。
- 这是旧 task 运行时的 `SubmissionAuthority` 逆回调/闭包机制；PR13 `distilled/02` §四.3 要删除 `CreationGeneration` 回调闭包，TSK-01 统一 `SubmitForPrincipal` 单事务。
- 🛠️ 退役：shortplay 域退役（`distilled/04` §三.2），本桥不迁。

## 3. 连接（谁用它 / 它用什么）

- 历史上游：shortplay app 提交；`repository/taskstore/shortplay_tx.go:11` 实现 `ShortplayCreationTx` binder。
- 历史下游：`taskapp.Runtime.CreateTask`、`StoreTxPort`、`TaskIntent/TaskCreatedEffect`、`model.Task`；`repository` 的 `ShortplayCreationTx`。
- 绿地：无。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用：事务内 effect 的原子性、binder 不匹配即失败（不退回根 repo）、`applied` 断言防止“effect 没跑却成功”。
- 病灶：① 通用 task 借口为了 shortplay 开了一个 AfterTaskCreate 闭包，业务写库 hook 裸露在 task 事务内部，边界反了；② `applied` 用闭包副作用标记，无法处理重放/并发语义；③ adapter 直接组装 task runtime —— 提交编排放错层。

## 5. 绿地重写落点（What if rewriting）

- 驳回，不迁。
- 绿地：消费域只调 `task.SubmitForPrincipal`；需要与任务同事务写业务行的场景由 task 的单事务提交端口明确支持（PR13 TSK-01 仅列 tasks/bindings/idempotency + Reserve；shortplay/drama 的额外业务行需各自设计，且 shortplay 已退役）。

## 6. 证据

- `backend/internal/taskadapters/shortplay/creation_host.go:15-48` — 全文。
- `backend/internal/repository/taskstore/shortplay_tx.go:5-11` — binder 实现。
- PR13 `docs/greenfield/04-slice2-w1bc-spec.md` §2.1；`docs/distilled/02-task-generation-models.md` §四.3。
