# `shortplay/materializer_lease.go`

> 域：taskadapters · 角色：shortplay 生产 materializer（ResultApplier→task.Materializer，历史） · 迁移判断：明确退役 · 代码量：约 51 行

## 1. 角色（承担什么）

`LeaseMaterializer` 实现 sink 的 `Materializer`：校验 lease 基本形状后委托 shortplay 域的 `ResultApplier.ApplyTaskResult`（`backend/internal/taskadapters/shortplay/materializer_lease.go:16-57`）。已退役。

## 2. 业务逻辑（可验证的事实——不迁入）

- 构造：`applier==nil`→`ErrResultApplierMissing`；`NewMaterializer` 唯一入口（`:32-38`）。
- `MaterializeLeased`：自身/applier nil→`ErrMaterializerMissing`；ctx 无效→`ErrLeaseInvalid`；TaskID 空→`ErrLeaseInvalid`；owner 非 user 或 ID 空→`ErrLeaseMismatch`；target kind=`shortplay` 或 ID 空→`ErrLeaseMismatch`；否则 `applier.ApplyTaskResult(ctx, lease)`（`:40-56`）。
- 与 drama 版本几乎逐行相同（51/52 行），仅 kind/错误文案/导入不同。
- 🛠️ 退役：PR13 `distilled/04` §三.2；`distilled/02` 只保留统一 ResultSink 写回，消费域 hook 由现存模块实现。

## 3. 连接（谁用它 / 它用什么）

- 历史上游：`cmd/server/task_runtime.go` 的 sink 装配；`materializer_lease_test.go` 4 个测试。
- 历史下游：`identity`、`task.ExecutionLease`、shortplay app 的 `ResultApplier`（extract/image/audio 落库编排，`doc.go:38-41`）。
- 绿地：无。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用：不得伪造成功、只能从已验 lease 取 authority、按 task identity 幂等。
- 病灶：为每个域复制 materializer；app 层结果编排（extract/image/audio）与适配器边界混乱；存在 `PendingMaterializer`/`LeaseMaterializer` 两套实现。

## 5. 绿地重写落点（What if rewriting）

- 驳回，不迁；结果写回只在现存消费域（W1 无 shortplay）的幂等 store 操作中实现。
- 保留通用原则：task 只交已验证的完成事实；消费方不得自行扩展 authority。

## 6. 证据

- `backend/internal/taskadapters/shortplay/materializer_lease.go:19-57` — 全文。
- `backend/internal/taskadapters/shortplay/doc.go:38-41` — `SHORTPLAY-RESULT-01`。
