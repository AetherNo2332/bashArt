# `drama/doc.go`

> 域：taskadapters · 角色：包边界 + 装配/迁移债说明 · 迁移判断：收敛合并 · 代码量：约 43 行

## 1. 角色（承担什么）

纯注释的包说明：drama 适配器负责 `drama_project` 目标授权、`Submission/Binding` 形状、`ResultSink` 与 materializer；记录装配位置（`cmd/server/task_runtime.go` 的 registry/sink）、已接通路径（`app.persistDramaTask`）与两笔迁移债 `DRAMA-ADAPTER-02`、`DRAMA-MATERIALIZER-01`（`backend/internal/taskadapters/drama/doc.go:1-43`）。

## 2. 业务逻辑（可验证的事实）

- 无运行时代码。
- ✅ 文档写明：legacy drama 提交仍可能走 `CreateTask(userID, ...)` 无绑定旁路（DRAMA-ADAPTER-02，`:34-38`）；`PendingMaterializer` 是 fail-closed 默认，组合根必须保持接 `LeaseMaterializer`（DRAMA-MATERIALIZER-01，`:39-42`）。
- ✅ 文档写出“Production 路径在同一任务事务写 TaskControlBinding”是已知目标，而非所有路径已达成——这正对应绿地 TSK-01“取消 Legacy 无绑定领取模式”的要求。

## 3. 连接（谁用它 / 它用什么）

- 不被代码 import；仅说明 `taskadapters/drama → task + authz + identity + kernel + model` 的依赖方向。
- 与 `internal/drama/target.go:13` 的注释互相引用（同一 kind/consumer 字面量双边声明）。

## 4. 反思（旧实现的反面教材或可复用内核）

- 把迁移债写在 doc.go 里是诚实记录，但没有守卫阻止新增无绑定路径；`DRAMA-ADAPTER-02` 的存在说明“adapter 已适配”不能当作“控制面已单一权威”。
- 依赖方向还漏了 `repository`（authorizer 用其 `Repository` 接口但由 `*repository.Repository` 实现）、`generation` 等实际反向边。

## 5. 绿地重写落点（What if rewriting）

- 不迁该文件；其有效信息（装配位置、fail-closed 默认、无绑定旁路必须消除）进入 Slice 4 `modules/drama` 的施工单与 `assembly`。
- 绿地只保留 `task.SubmitForPrincipal` 唯一提交门面与 `ResultSink` 统一写回（PR13 greenfield 04 §2.1）；`PendingMaterializer` 的 fail-closed 思想可由测试 fake 继承，生产不留占位实现。

## 6. 证据

- `backend/internal/taskadapters/drama/doc.go:1-43` — 全文。
- `backend/internal/drama/target.go:13` — 双边常量声明说明。
- PR13 `docs/greenfield/04-slice2-w1bc-spec.md` §2.1（取消 Legacy 无绑定领取、仅留 ResultSink 统一写回）。
