# `runtime.go`

> 域：logicalmodel · 角色：旧 Runtime 根对象（可变缓存/健康状态/别名） · 迁移判断：仅作反例 · 代码量：约 154 行

## 1. 角色（承担什么）
旧包运行时根：`Runtime` 结构聚合 `deps`（18 字段依赖袋）、`repo`（StorePort 适配）、`coordinator`、多个进程内可变状态（路由目录快照/版本/刷新错误/健康阻断 map/模型可用性缓存）及其锁；定义 `PinnedRoute`、`availabilityKey`、`RouteDispatchUncertain` 私有错误与判定函数；把 `providercatalog` 的目录/可用性类型 alias 进来。所有 `runtime_*` 文件的方法都挂在这个对象上。

## 2. 业务逻辑（可验证的事实）
- ✅ `Runtime` 字段（`runtime.go:14-46`）：`routeCatalogMu`（RWMutex）、`routeCatalogRefreshMu`（单飞）、`routeCatalog`、`routeCatalogVersion`、`routeCatalogTTL`、`routeCatalogMaxStale`、`routeCatalogRetryAt`、`routeCatalogRefreshError`、`routeHealthMu`、`routeHealthBlocked map[string]time.Time`、`modelAvailabilityMu`、`modelAvailabilityCache`、`modelAvailabilityAt`。
- ✅ `NewRuntime`（`:58-66`）：依赖校验（`validateDependencies`）；`repo = runtimeStore{port: d.Store, ctx: context.Background()}`（**构造时绑死 background ctx**）；默认 `TTL=30s`、`maxStale=5m`；健康 map 初始化。
- ✅ `Ready()`（`:68-73`）：nil 或依赖校验失败 → `ErrRuntimeUnavailable`；每次调用重新校验（`reflect` 判 nil）。
- ✅ `ClearModelCaches`（`:81-109`）：清版本缓存并计数，清健康 map 计数，清路由快照/版本/重试状态/刷新错误并计数；返回清掉的条目数。`InvalidateRouteCatalog` 转发。
- ✅ `PinnedRoute`（`:141-151`）：`LogicalModelID/LogicalModelRevisionID/RouteID/ChannelModelID/PriceTierID` 五个 JSON 字段（旧审批固定快照）。
- ✅ `publicModelAvailabilityMinimumSamples = 10`（`:167`）；`routeDispatchUncertainError{message}`（`:174-176`）与 `IsRouteDispatchUncertain`（`:178`）；`creationConflict(message)` → `kernel.AppError{Status:409, Code:409}`（`:180-182`）。
- ✅ 许多私有转发/适配：`runtimeString`、`tokenEstimateIdentity`、`runtimeQuoteEstimate`、`runtimeQuoteFromOrder`、`runtimeBillingAmount`、`snapshotCreditCost`（`:184-211`）；`providercatalog` 目录/可用性类型的 alias 与常量（`:213-235`）。
- ⚠️ 它还包含 `runtimeBillingAmount` 这类对 `billing` 的薄包；`snapshotCreditCost` 把视频公式 token 传给 `billing.SnapshotCreditCost`。

## 3. 连接（谁用它 / 它用什么）
- 上游：所有 `runtime_*.go` 方法接收者；`runtime_bridge.go`、`runtime_ports.go` 定义它的依赖；`management_runtime.go` 构造它。
- 下游：`billing`、`kernel`、`model`、`providercatalog`；`runtimeStore`、`CoordinatorPort`、`VersionCachePort`。
- 跨域边：旧 `Runtime` 是跨域调用的“万能容器”；绿地由 `capability/logicalmodel` 的 `module.go` + 各子包组成，无此对象，也不需要 alias `providercatalog`。

## 4. 反思（旧实现的反面教材或可复用内核）
- 可取：路由目录/健康/可用性缓存各自加锁；`PinnedRoute` 作为审批快照；`ClearModelCaches` 明确可清；`TTL 30s/maxStale 5m` 是业务可用性取舍的记录点。
- 反面 1：**这是绿地最典型的反例**：一个结构体把 18 个依赖函数、30 方法的 StorePort、Redis coordinator、四个缓存/两类状态、锁、错误构造、类型 alias 全部聚合；任何新功能都往 `Runtime` 上加方法（39 文件里 25+ 是方法），god object 不可拆测。
- 反面 2：进程内权威状态（route catalog 版本、健康 map、可用性缓存）不可多实例共享；目录版本靠外部 Redis 弥补，但失败回退/健康 fail-open 造成不一致（见 `runtime_router.go`）。
- 反面 3：`deps` 含 HTTP/任务/计费/审计/密钥/估费等跨域函数，违反 G4（≤4 func 字段）与 G2；`V` 依赖 `kernel.AppError` 做 409。
- 反面 4：`providercatalog` 类型 alias（目录/可用性）让 logicalmodel 跟随上游目录 DTO 变化；绿地 ABI 应稳定在 `logicalmodel/api`。
- 反面 5：`repo` 绑定 `context.Background()`，请求取消无法传播到查询；绿地 store 方法必须显式接 `ctx`。
- 删除测试：把本文件拆掉，业务规则分别还在 `catalog/quote/coverage/runtime_*` 中；它主要是“胶水 + 可变状态”。绿地的 holder 是 module/各子包，不是新的 god Runtime。

## 5. 绿地重写落点（What if rewriting）
- 落点：不迁移 `Runtime`。绿地 `capability/logicalmodel/module.go` 只做构造与用例编排（`api.Deps` 仅 Store/Audit/Now/NewID 等 ≤4 func 字段）；状态归属：
  - revision/route/attempt/group → `store`（DB）；
  - 目录版本/健康（若保留）→ `store`/Redis 端口；
  - 纯规则 → `catalog/internal`、`routing/internal`、`group/internal`、`attempts/internal`；
  - `PinnedRoute` → `api.Pin`；`ErrRouteDispatchUncertain` → `api/errors.go`。
- 要保留的语义：`PinnedRoute` 五字段；可用性 10 样本门槛；`30s/5m` 取舍若保留需显式配置；`409` 冲突语义由 surface 映射。
- 必须改变的做法：无 god struct、无 `reflect` 判空、无 background ctx、无 providercatalog alias；缓存通过端口而非包内 map。
- 最小测试点：模块构造缺依赖立即失败；两个模块实例（共享 store）并发读写一致性；无包级/全局可变状态（G4 守卫）。

## 6. 证据
- `backend/internal/logicalmodel/runtime.go:14-73` — Runtime 字段、构造、Ready。
- `backend/internal/logicalmodel/runtime.go:81-109` — ClearModelCaches。
- `backend/internal/logicalmodel/runtime.go:141-182` — PinnedRoute、错误/冲突。
- `backend/internal/logicalmodel/runtime.go:184-235` — 薄包与 providercatalog alias。
- `backend/internal/logicalmodel/runtime_ports.go:29-83,124-162` — StorePort 与 RuntimeDependencies。
