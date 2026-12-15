# `quota.go`

> 域：task · 角色：配额校验纯函数（结构化/任务/日志） · 迁移判断：保留并重写 · 代码量：约 69 行

## 1. 角色（承担什么）

把用户存储用量与 `platform.RuntimeResourcePolicy` 做比较的纯配额函数集合；旧 task 与 repository 共用。

## 2. 业务逻辑（可验证的事实）

- ✅ `StructuredBytes = AssetBytes + CanvasBytes`（`quota.go:12-14`）。
- ✅ `ValidateStructuredQuota`：`StructuredBytes+delta > StructuredDataMB` 则拒；仅 `creating` 时检查数量（asset→AssetCount，canvas→CanvasCount）（`:17-35`）。
- ✅ `ValidateTaskQuota`：`TaskCount >= TaskCount` 拒，再走 TaskDataGrowth；`ValidateTaskDataGrowthQuota`：`TaskBytes+incoming > TaskDataGB` 拒（`:38-51`）。
- ✅ `ValidateAPICallLogQuota`：`APICallCount >= APICallLogCount` 拒，再按 TaskDataGB 判增长（`:54-59`）。
- ✅ `ValidateStructuredReplacementQuota`：按覆盖后的新 count 与 `deltaBytes=bytes - 旧占用量` 校验（`:62-77`）。
- 单位：MB/GB 由 `kernel.Megabytes/Gigabytes` 换算；上限比较为严格 `>`（容量）与 `>=`（条数）。

## 3. 连接（谁用它 / 它用什么）

上游：`media_assets.go:150-156` 调 `ValidateStructuredQuota`；app `storage_admission.go` 有 `application` 内的平行实现（validateGrowth/validateStructured，`storage_admission.go:94-108`）；下游：`platform.RuntimeResourcePolicy`、`kernel`。跨域边：task → platform 配置类型。

## 4. 反思（旧实现的反面教材或可复用内核）

问题：同一套配额公式在 `task/quota.go`（顶层）与 `application/storage_admission.go` 各写一遍（比较符还不同：顶层 Stored `>=`、结构化 `>`），双轨实现容易漂移；policy 类型来自 platform，task 不能独立换配置源。内核：各上限与严格性、覆盖写按“新总量差值”计算，是边界精度，需保留。

## 5. 绿地重写落点（What if rewriting）

落 `capability/task/intake/internal/quota.go`：纯函数输入 `Usage + Limits`（由 api/capability 自己的结构体提供，不 import platform）；由 store/Policy 端口给当前值。统一一套公式（与 `assets` 的存储配额边界核对：`stored+pending >= limit` 与结构化 `>`，见 `application/storage_admission.go:77-107`）。最小测试：= 上限、= 上限-1、覆盖写 count/bytes。

## 6. 证据

`backend/internal/task/quota.go:12-77`；平行实现 `application/storage_admission.go:77-108`；`PR13 docs/distilled/02-task-generation-models.md:21-23`。
