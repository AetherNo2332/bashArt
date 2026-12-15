# `drama/materializer_lease.go`

> 域：taskadapters · 角色：drama 生产 materializer 适配（ResultApplier→task.Materializer） · 迁移判断：保留并重写 · 代码量：约 52 行

## 1. 角色（承担什么）

`LeaseMaterializer` 实现 sink 的 `Materializer` 接口：在已通过 sink 校验的 `task.ExecutionLease` 上再做一次形状复核，然后委托 drama 域的 `ResultApplier.ApplyTaskResult` 写结果。它不读结果信封里的 owner/target，不伪造成功。

## 2. 业务逻辑（可验证的事实）

- ✅ 构造：`applier==nil`→`ErrResultApplierMissing`；`NewMaterializer` 是唯一构造（`backend/internal/taskadapters/drama/materializer_lease.go:31-38`）。
- ✅ `MaterializeLeased`：自身/ applier 为空→`ErrMaterializerMissing`；ctx 空/已取消→`ErrLeaseInvalid`；`lease.TaskID` 去空后非空；`lease.Owner.Kind==user` 且 OwnerID 非空；`lease.Target.Kind==drama_project` 且 ID 非空；否则 `ErrLeaseMismatch`（`:41-57`）。
- ✅ 仅透传 `lease` 给 `ResultApplier`；接口契约要求 applier 从已验租约取 authority、按 task identity 幂等、复用既有 drama 结果路径（`:16-22`）。
- ⚠️ `ResultApplier` 本身不在本包；幂等与归属最终仍由 app 层实现保证（`doc.go:38-41` 提到它仍持 extract/image/audio 编排）。

## 3. 连接（谁用它 / 它用什么）

- 上游：`cmd/server/task_runtime.go` 装配 `LeaseMaterializer` 注入 `ResultSink`（`doc.go:24-28`）；测试 `materializer_lease_test.go` 3 个测试（nil applier / 委托 / fail-closed）。
- 下游：`task.ExecutionLease`、drama 域 `ResultApplier`（app 层 `dramaTaskResultApplier`）。
- 跨域边：`task → sink → LeaseMaterializer → drama ResultApplier → drama 表`。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用：materializer 之前再做 lease 形状自检、nil 依赖即错误构造、绝不读取 envelope 归属——fail-closed 且职责清楚。
- 病灶：与 shortplay 的 `materializer_lease.go` 近乎相同（两文件 52/51 行，仅常量与错误文案不同）；`ResultApplier` 语义靠注释约定（“must be idempotent”），没有类型/守卫强制；结果落库编排仍在 app 层而不是 drama 域。

## 5. 绿地重写落点（What if rewriting）

- 落点：Slice 4 `modules/drama` 的 result applier；`capability/taskadapters` 不再为每个域复制 materializer 壳，task 提供已验证的租约/完成事实，消费域幂等落库。
- 保留：nil fail-closed、lease 形状复核、authority 只来自 lease、按 task identity 幂等。
- 改变：幂等键（taskID + resolutionVersion）应在 store 层以唯一约束/条件更新强制，而非只靠注释；不要由 `taskadapters` 反向持有 app 层类型。
- 最小测试：nil applier、空/取消 ctx、空 taskID、非 user owner、错 target、applier 错误上抛；同 task 重放不重复写。

## 6. 证据

- `backend/internal/taskadapters/drama/materializer_lease.go:20-58` — 接口、构造、`MaterializeLeased`。
- `backend/internal/taskadapters/drama/materializer_lease_test.go` — 3 个测试。
- `backend/internal/taskadapters/drama/doc.go:12-14,24-41` — 装配与迁移债。
