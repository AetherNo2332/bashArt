# `runtime_store.go`

> 域：logicalmodel · 角色：StorePort 的 Runtime 内部适配（raw JSON 解码 + ctx 包装） · 迁移判断：仅作反例 · 代码量：约 116 行

## 1. 角色（承担什么）
`Runtime` 的存储适配器：`runtimeStore{port StorePort, ctx context.Context}`，对所有 StorePort 方法加 `s.ctx` 转发；对以 `json.RawMessage` 返回的渠道模型/图数据调用 `decodeChannelModels/decodeChannelModel/decodeGraphs` 转成 `model` 结构；写方法直接转发。它是旧“store 返回 JSON、领域层解码”的胶水层。

## 2. 业务逻辑（可验证的事实）
- `WithContext(ctx)`（`runtime_store.go:14`）：返回复制体，替换 ctx（不改原值）。
- 读取适配：
  - `ChannelModels` → `decodeChannelModels(raw)`（`:28-34`）；`ChannelModelByID` → `decodeChannelModel`（`:36-42`）；`ChannelModelByKey` → 同（`:44-50`）；`ChannelModelsByIDs` → `decodeChannelModels`（`:72-78`）；`ChannelModel` → `decodeChannelModel`（`:84-90`）；`LogicalModelGraphs` → `decodeGraphs`（`:92-98`）。
  - 逻辑模型/revision/线路/系统渠道/尝试/账单/可用性日志直接返回 `model` 结构（StorePort 已是 typed）。
- 写入转发：`ReserveBillingOrder`、`CreateRouteAttempt`、`SaveRouteAttempt`、`MarkRouteAttemptDispatching`、`SwitchTaskLogicalRoute`、`SaveLogicalModelBundle`、`ArchiveLogicalModel`、`UpdateTaskProviderState`、`NextPrefixedID`。
- 无业务规则；但它决定 `Runtime` 方法用哪个 `ctx`：构造时 `context.Background()`，只有 `loadRouteCatalog` 用 `WithContext(5s)`；其余方法都没有请求级取消。

## 3. 连接（谁用它 / 它用什么）
- 上游：`Runtime` 的 `repo` 字段（所有 `runtime_*.go` 方法的 `s.repo.*` 调用）；`management_runtime.go` 也构造它。
- 下游：`StorePort`（实际登记 `repository/modelstore`），`runtime_wire.go` 的解码函数。
- 跨域边：旧 `store` 由 `repository/modelstore` 适配到 StorePort（`repository/modelstore/store.go:141-167`）；绿地 `capability/logicalmodel/store` 直接实现域内窄端口，按 `ctx` 查询，返回 typed 结果。

## 4. 反思（旧实现的反面教材或可复用内核）
- 可取：`WithContext` 返回副本而不是改共享对象，方向对；store 对 JSON 解码集中在一处。
- 反面 1：**ctx 通过结构体字段携带**（`runtimeStore{ctx}`），构造时 `context.Background()` 长期持有；请求取消/超时无法传到大多数查询，后台 goroutine 可能无限等待；绿地 store 方法必须显式 `ctx` 参数（G5/一般工程规范）。
- 反面 2：Repository 返回 JSON，领域适配再解码（`decodeChannelModels` 等）；说明旧 store 层用 JSON 作为跨层格式，字段丢失靠 state wire 补。绿地 store 用 SQL 行 → typed 结构。
- 反面 3：这个文件 116 行全是无业务转发，增加一层但没有隔离任何依赖；`StorePort` 30 方法都能被 Runtime 直接调。绿地没有“port adapter of port”的必要。
- 反面 4：`runtimeStore.WithContext` 仅目录加载用；其他写路径没有事务意识（事务在 repository 方法内部），领域层不知道哪些写会一起提交，事务边界不可见。

## 5. 绿地重写落点（What if rewriting）
- 落点：**不迁移**。`capability/logicalmodel/store` 实现各子包窄端口：如 `CatalogStore`（模型/revision/线路/SKU 读、bundle 事务、归档）、`GroupStore`、`AttemptStore`（CAS 派发、attempt 列表）、`RouteSource`；所有方法 `ctx context.Context` 显式传入；写事务在 store 内、以方法语义命名（如 `PublishRevision`、`ArchiveModel`、`MarkDispatching`、`SwitchRoute`）。
- 要保留的语义：store 返回完整持久化字段（含禁用/软删/归档）；`MarkDispatching` 条件更新；`PublishRevision` 原子序号；`SwitchRoute` 事务；写失败语义明确。
- 必须改变的做法：不在结构体里带 ctx；不做 JSON→model 中转；不再复制一层 StorePort。
- 最小测试点：真实 SQLite 迁移后 CRUD/部分唯一索引/条件更新行数/事务回滚；ctx 取消可传到查询；两实例共享 DB 的 CAS 正确性。

## 6. 证据
- `backend/internal/logicalmodel/runtime_store.go:9-14` — runtimeStore 与 ctx 字段。
- `backend/internal/logicalmodel/runtime_store.go:16-98` — 读适配/解码。
- `backend/internal/logicalmodel/runtime_store.go:100-146` — 写转发。
- `backend/internal/logicalmodel/runtime_router.go:193-196` — 唯一 `WithContext(5s)` 使用点。
- `backend/internal/modelstore/store.go:141-167` — 旧 repository 适配 StorePort 的对应方法。
