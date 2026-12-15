# `catalog_ports.go`

> 域：channeladmin · 角色：服务商目录服务的端口、构造与事务 wire（CatalogStore / CatalogService / catalogCreationWire） · 迁移判断：仅作反例（W1 不做目录接入；如恢复则重整） · 代码量：约 93 行

## 1. 角色（承担什么）

`CatalogService` 的依赖定义与构造：`CatalogStore`（`CatalogProviderChannelCounts`、`NextPrefixedID`、`CreateCatalogChannel(json.RawMessage)`、`ChannelModels(id, all) raw`）；`CatalogService{store, runtime *Runtime, source *providercatalog.Source}`；`NewCatalog(store, runtime, source)` 构造校验；`readyAdmin(actor)`；`catalogInstalledCount` 计数；`catalogCreationWire{Channel channelSnapshot, Models []modelSnapshot, Tiers []tierSnapshot}` 及 `snapshotModels/snapshotCatalogTiers`、`DecodeCatalogCreation`（还原为 `model.ModelChannel`/`[]model.ChannelModel`/`[]model.ChannelModelPriceTier`）、`EncodeCatalogModels`。它是目录接入把「凭据快照 + 模型 + 价格档」一次性写库的 raw 合同。

## 2. 业务逻辑（可验证的事实）

- ✅ `CatalogCount{ProviderID, Count}`、`CatalogStore`（9-18）：读取每服务商已接入渠道数、生成 ID、`CreateCatalogChannel(raw)` 单次事务创建、读渠道模型（raw）。
- ✅ `CatalogService`（19-23）：`store`、`runtime *Runtime`、`source *providercatalog.Source`；`NewCatalog`（25-30）：store typed-nil、runtime nil、runtime.Legacy nil、source nil → `ErrRuntimeUnavailable`。
- ✅ `readyAdmin`（31-39）：`RequireAdmin(actor)` 后同样四项检查，否则 `ErrRuntimeUnavailable`。
- ✅ `catalogInstalledCount(rows, id)`（40-47）：线性查找计数，无则 0。
- ✅ `catalogCreationWire`（49-53）：把 `channelSnapshot`（**含 `APIKey`/`SecretKey` 密文、`HeadersJSON`、`RetiredModelsJSON`、`DeletedAt`**）、`[]modelSnapshot`（含 `CapabilityConfigJSON`、`SelectorJSON`、`CostPricing`、软删）、`[]tierSnapshot` 组成一个 JSON 对象传给 `store.CreateCatalogChannel`；`snapshotModels`/`snapshotCatalogTiers` 手工转换（55-68）。
- ✅ `DecodeCatalogCreation(raw)`（70-90）：`decodeSnapshot` 严格解码 → 逐条 `record()` 还原为完整 `model` 记录（含隐藏字段与凭据）；`EncodeCatalogModels(rows)`（91-93）→ `encodeModels`。仓储侧 `CreateCatalogChannel` 用 `DecodeCatalogCreation` 后在同一事务写 channel/models/tiers（并应写审计，具体在 repo，需核对 ❓）。
- ✅ 该文件没有页面/HTTP；是目录接入的「内部事务载体 + 适配端口」。

## 3. 连接（谁用它 / 它用什么）

- 上游：`catalog_application_0.go`（`CatalogService` 构造与 `persistCatalogChannel`）、`catalog_application_1.go`（`InstallProviderCatalogRaw`）。
- 下游：`model`（`ModelChannel`/`ChannelModel`/`ChannelModelPriceTier`）、`providercatalog`（`Source`、`CatalogStore` 不直接依赖 providercatalog 类型仅 `Source`）、`runtimeStore` 的快照类型（`channelSnapshot`/`modelSnapshot`/`tierSnapshot`）、`decodeSnapshot`/`encodeModels`。
- 02 边：`channeladmin ⇄ repository`（`CreateCatalogChannel` 的 raw wire）；`channeladmin → providercatalog.Source`（外部目录）。

## 4. 反思（旧实现的反面教材或可复用内核）

- 病灶：**凭据进入跨层 raw wire**：`channelSnapshot` 携带 `APIKey`/`SecretKey` 密文（`runtime_store.go:13-22,59-72`），`catalogCreationWire` 把它当 JSON 传给 store；这与 PR13 §1.1 红线「ChannelSnapshot 出 store 后用于外部展示的 DTO 绝不携带 APIKey/SecretKey，只有内部受保护路由凭据读取接口返回给受信任 assembly」相悖——旧 `channelSnapshot` 不是展示 DTO，但仍是跨层携带明文/密文的通用结构，绿地不允许。
- 病灶：`CatalogService` 与 `Runtime` 强耦合（持有 `*Runtime` 并回调其 raw 方法），形成「目录接入 → Runtime → Legacy → Repository」长链；绿地用 `api.Deps` + `store` 直接完成。
- 病灶：`readyAdmin` 与构造校验重复，且 `RequireAdmin` 在该子包内又走 channeladmin 包级函数；`catalogInstalledCount` 线性扫描（服务商少时无妨）。
- 可复用内核：构造期依赖校验（fail-closed）；「渠道 + 模型 + 价格档 + 审计」单事务创建（若未来做目录接入）；事务 wire 里显式携带隐藏字段的思路（绿地改为 store 内的事务方法，不跨层）。

## 5. 绿地重写落点（What if rewriting）

- 落点：**W1 不做**（如恢复）：`store/` 提供 `CreateChannelWithModelsAndTiers(ctx, ChannelWrite, []ChannelModel, []PriceTier)` 事务方法，入参是 `api` 类型（不含通用快照）；`module.go` 编排；`providercatalog` 提供目录只读端口；不再有 `catalogCreationWire`/`DecodeCatalogCreation`/`EncodeCatalogModels`。
- 必须保留（若恢复）：事务原子（渠道+模型+价格档+审计）；服务商计数；管理员校验；失败关闭。
- 必须改变：凭据不随快照 wire 走；去 `Runtime` 依赖；去 raw 编解码导出。
- 最小测试点（若恢复）：事务失败全部回滚；`CatalogStore` 缺依赖构造失败；审计与创建同事务。

## 6. 证据

- `backend/internal/channeladmin/catalog_ports.go:9-47` — 端口/服务/构造/计数。
- `backend/internal/channeladmin/catalog_ports.go:49-68` — `catalogCreationWire` 与快照封装。
- `backend/internal/channeladmin/catalog_ports.go:70-93` — 解码回完整记录与编码导出。
- `backend/internal/channeladmin/runtime_store.go:13-36` — 快照含凭据与隐藏字段。
- `backend/internal/channeladmin/catalog_application_0.go:155-190` — 使用该 wire 的落库路径。
