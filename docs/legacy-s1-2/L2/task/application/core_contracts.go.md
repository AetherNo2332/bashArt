# `application/core_contracts.go`

> 域：task · 角色：application Runtime 依赖袋与组合契约 · 迁移判断：明确退役 · 代码量：约 176 行

## 1. 角色（承担什么）

旧版 application Runtime 的依赖与构造：一个 `Runtime` 聚合 store、models、lock、grants、27 字段 `CreationEffects`、terminal，并带 `activeCancels map`、worker/lifecycle/cancellation 四子运行时。是“顶层 task + application 旧实现”双轨的粘合剂。

## 2. 业务逻辑（可验证的事实）

- 契约：`Policy{ActiveTaskLimit, Resource{StoredFileGB, DailyUploadMB, GeneratedFileMB, StructuredDataMB, TaskDataGB, AssetCount, CanvasCount, TaskCount}, Timeouts{...}}`、`StorageUsage`（`core_contracts.go:17-31`）。
- ✅ `NewRuntime`：Store、Models、Lock、Terminal 必须非 nil；`CreationEffects.validate()` 要求 27 个函数字段全非 nil（含 `PrepareEcommerce`、`PrepareWorkbench`、`SubmitResolved` 等），否则 `ErrUnavailable`（`:118-142`）。Grants 可选，但受控提交时才要求（`:128-130,86`）。
- ✅ 终态方法全部委托 `Task TerminalCoordinator`（`MarkPreparationFailure/HandleExecutionFailure/…`，`:144-163`）。
- ⚠️ `activeCancels map[string]context.CancelFunc` + `sync.Mutex` 是进程内可变态：注册/注销/取消本地 worker context（`:104-116,165-182`）；多实例下取消只打到本进程 worker（跨实例靠 CAS+轮询），这是旧单机承载的典型病灶。
- ✅ `LeaseRenewContext`：以 `context.WithoutCancel(parent)` + 5s 超时做续租，避免任务 ctx 到期/取消连带续租失败（`:183-185`）。

## 3. 连接（谁用它 / 它用什么）

上游：bootstrap wiring 构造 `Runtime`；下游：repository/model（TaskStore/ModelPort）、billing、assets、logicalmodel、policysettings 等全部通过 `CreationEffects` 闭包进 Runtime。跨域边：整个 task application 是所有域的汇聚点。

## 4. 反思（旧实现的反面教材或可复用内核）

反例（最典型）：① 27 字段 `CreationEffects` 是教科书式依赖袋（G4 上限 4）；② `TaskStore`/`ModelPort`/`StorageLock` 都是多方法大接口，把 repository 形状搬进 task；③ `Runtime` 一个对象挂 worker/lifecycle/cancellation + 内存 cancel map；④ 与顶层 `task` 包职责重叠（Preflight/Lease/Retry/Cancel 双份）。做得好：终态统一委托一个 `TerminalCoordinator`（单一失败矩阵）；构造期校验所有依赖非空。

## 5. 绿地重写落点（What if rewriting）

整体退役 `application/` 叠层。绿地按 `capability/task` 已落形态：`api/deps.go` 仅 5 个窄端口（Store/Authorizer/Preparer/Billing/Wake）+ 2 函数字段（Now/NewID），`module.go` 唯一 `New`；不保留 `Runtime` 聚合、`activeCancels` 内存 map（取消通过 DB CAS + 执行端周期检查/租约 fencing）。可测性：规则子包纯函数化，IO 经端口。

## 6. 证据

`backend/internal/task/application/core_contracts.go:17-31,96-142,144-185`；对照新仓 `backend/capability/task/api/deps.go` 与 `module.go`。
