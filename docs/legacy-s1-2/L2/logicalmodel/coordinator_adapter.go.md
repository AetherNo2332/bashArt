# `coordinator_adapter.go`

> 域：logicalmodel · 角色：平台 coordinator → CoordinatorPort 适配器 · 迁移判断：收敛合并 · 代码量：约 37 行

## 1. 角色（承担什么）
把平台侧的 `PlatformCoordinator`（用 `HasRedis()` 表示可用）适配成包内 `CoordinatorPort`（用 `Enabled()`）：转发路由目录版本读/递增与路由健康阻断的读/写；`nil` 端口 → `nil` 结果，便于组合根无条件赋值。属于纯适配壳，无业务规则。

## 2. 业务逻辑（可验证的事实）
- `PlatformCoordinator`（`coordinator_adapter.go:11-17`）：`HasRedis()`；`RouteCatalogVersion(ctx) (int64,error)`；`BumpRouteCatalogVersion(ctx) error`；`RouteBlockedUntil(ctx, key) (time.Time,error)`；`BlockRoute(ctx, key, until) error`。
- `NewPlatformCoordinator(port)`（`:21-26`）：`missingDependency(port)`（nil 或 typed nil）→ nil；否则包装。
- `Enabled()` = `port.HasRedis()`（`:30`）；其余四个方法直接转发，不改语义（`:32-46`）。
- 语义承担方：`Runtime` 用 `CoordinatorPort.Enabled()` 决定是否读写分布式版本/健康；读取失败的处理在 `runtime_router.go`（版本回退本地、健康 fail-open），不在本文件。

## 3. 连接（谁用它 / 它用什么）
- 上游：组合根（bootstrap）创建平台 coordinator 后调用 `NewPlatformCoordinator` 注入 `RuntimeDependencies.Coordinator`。
- 下游：平台 `infrastructure` coordinator（Redis）；包内 `CoordinatorPort`。
- 跨域边：绿地路由目录版本与路由健康若保留，应由 `assembly` 注入一个窄端口（例如 `RouteCoordination`）或由 store/Redis 适配；本适配器可并入 `assembly` 的 wiring，不应作为 `logicalmodel` 导出 API。

## 4. 反思（旧实现的反面教材或可复用内核）
- 可取：`nil → nil` 的适配让“未启用 Redis 的单机部署”与“启用 Redis 的多实例部署”共用一套调用；`HasRedis` 与 `Enabled` 命名分离是为了兼容平台接口。
- 反面 1：`Enabled()` 把 `HasRedis()` 当能力开关；Redis 客户端“存在但故障”仍返回 true，于是每个路由请求都尝试 Redis（200ms 超时）并 fail-open；能力存在 ≠ 健康可用，绿地应把它变成绩效/熔断端口而非布尔。
- 反面 2：`RouteCatalogVersion` 等分布式不一致语义被藏在这个薄适配后面，容易误以为“有 Redis 就强一致”；实际版本读取失败回退本地、健康读失败放行。
- 反面 3：接口在包内导出（`PlatformCoordinator` / `NewPlatformCoordinator`），属于旧 Host 边；绿地不导出适配器函数（G1：api 禁导出函数，子包根仅一个 `New`）。
- 删除测试：删掉本文件无业务损失；职责只是接线。

## 5. 绿地重写落点（What if rewriting）
- 落点：不迁移为 `logicalmodel` 文件。若 W1 需要目录版本/健康共享，在 `capability/logicalmodel/api/deps.go` 声明窄 `RouteCoordination` 端口（或让 `store` 以 DB 行实现版本/健康），在 `assembly` 用 Redis/DB 适配。
- 要保留的语义：单机无 Redis 也能工作；多实例失效通过版本；健康阻断支持 TTL；写失败不影响业务主路径（但需可观测）。
- 必须改变的做法：不导出 `PlatformCoordinator` 接口；不做“存在即启用”的布尔；读失败策略要显式（见 L1 §8）。
- 最小测试点：无 coordinator 时选路仍工作；启用时版本变化可见；健康读写 TTL；读错误时的显式行为。

## 6. 证据
- `backend/internal/logicalmodel/coordinator_adapter.go:11-46` — 端口定义、nil 适配与转发。
- `backend/internal/logicalmodel/runtime_ports.go:85-91` — 包内 `CoordinatorPort`。
- `backend/internal/logicalmodel/runtime_router.go:143-189,439-507` — 版本/健康读取与失败处理。
