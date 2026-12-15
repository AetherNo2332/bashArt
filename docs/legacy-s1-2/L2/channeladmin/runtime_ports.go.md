# `runtime_ports.go`

> 域：channeladmin · 角色：运行时端口定义与错误哨兵（StorePort / Pricing / ScreenSpec / Catalog / ModelTest / Routes） · 迁移判断：收敛合并（端口重整） · 代码量：约 87 行

## 1. 角色（承担什么）

旧 `Runtime` 的依赖声明：`StorePort`（12 个方法，全部以 `json.RawMessage` 交换快照）、`AuditRecord`、`RouteCatalogInvalidator`、`CatalogHTTPRequest/Port`、`PricingValidationPort`（3 个校验方法）、`ScreenSpecPort`、`RuntimeDependencies`（7 个端口字段）以及四个错误哨兵。它定义了 channeladmin 与 `cmd` 适配层（`channelstore`、`bootstrap`）之间的「wire 合同」，是旧桥接层的核心。

## 2. 业务逻辑（可验证的事实）

- ✅ 错误哨兵（15-18）：`ErrRuntimeUnavailable`（渠道管理运行时未配置）、`ErrChannelNotFound`（渠道不存在）、`ErrPriceConflict`（渠道模型价格版本冲突）、`ErrOrderChanged`（渠道排序已变化）。
- ✅ `StorePort`（22-35）：`NextPrefixedID`；`ChannelModels(id, all)` / `ChannelModelsByIDs` / `SystemChannels(all)` / `SystemChannelsByIDs` / `AdminSystemChannel` 返回 `json.RawMessage` 快照；`UpdateChannelModelSalePrices` / `UpdateChannelModelProtocols` / `CreateMissingChannelModels` 接收 raw；`SyncChannelModelNames`；`SaveChannelOrder`；`AppendChannelAudit`。注释明确快照**包含凭据与 JSON-hidden 持久字段**（20-21）。
- ✅ `AuditRecord`（37-44）：`ActorID/Action/TargetType/TargetID/Summary/Metadata json.RawMessage` —— 运行时审计不走 `audit.Event` 而是简化记录。
- ✅ `CatalogHTTPRequest{URL, Headers}` 与 `CatalogHTTPPort.FetchChannelCatalog`（48-55）：中性 HTTP 请求/响应体；`CatalogHTTPFunc`/`CatalogFetcher` 在 `runtime_adapters.go` 适配。
- ✅ `PricingValidationPort`（57-61）：`ValidateImagePriceSelector(schema, selector) (json.RawMessage, error)`、`ValidateCreditCostPricing(capability, mode, cost)`、`ValidateTokenPrices(capability, input, output, cached, write)`。
- ✅ `ScreenSpecPort.NormalizeVideoScreenSpec(raw, modelKey)`（63-65）：供 AutoDL 工作流规格（图片/视频固定屏幕规格）归一。
- ✅ `RuntimeDependencies`（67-75）：`ScreenSpec / Pricing / Store / Registry / Routes / ModelTests / Catalog` 七个端口；`nilRuntimePort`（77-87）用 `reflect` 同时判断 nil 接口与 typed-nil（pointer/interface/func/map/slice/chan），`NewRuntime` 缺任一即 `ErrRuntimeUnavailable`（`runtime.go:24-31`）。
- ✅ 合同方向：channeladmin 定义端口，`cmd`/`bootstrap` 提供实现（`channelstore.NewRuntimeStore`、`adapters.PricingValidator`、`adapters.ScreenSpecNormalizer`、`bootstrap.CatalogFetcher`），即**端口由被调用方定义、由组合根实现**——本身是合理的依赖倒置，但用 `json.RawMessage` 穿透导致领域类型被复制多份。

## 3. 连接（谁用它 / 它用什么）

- 上游：`runtime.go`（`NewRuntime` 校验端口）、`runtime_store.go`（实现 `StorePort` 的本地解码层）、`runtime_helpers.go`、`runtime_catalog.go`、`runtime_catalog_import.go`、`runtime_model_probe.go`、`runtime_tiers.go`、`runtime_reprice.go`、`runtime_protocol_batch.go`。
- 下游：`model`（`CreditCostPricing`、`ModelChannel` 等）、`outbound.OutboundHeader`、`protocol.ProtocolRegistryPort`、`time`。
- 实现侧：`backend/internal/repository/channelstore/runtime_store.go`（把 raw 编解码回 repository）、`backend/internal/channeladmin/adapters/adapters.go`、`backend/cmd/server/bootstrap/channel_runtime.go:11-20`。
- 02 边：`channeladmin ⇄ repository/channelstore`（旧 `StorePort`）；`channeladmin → protocol.Registry`（`ProtocolRegistryPort`）；这些 adapter 边在绿地由 `api.Deps` + `store/` 取代。

## 4. 反思（旧实现的反面教材或可复用内核）

- 病灶：`json.RawMessage` 端口把领域类型重新序列化/反序列化，迫使 `runtime_store.go` 复制 `modelSnapshot/channelSnapshot/tierSnapshot` 并显式携带 `APIKey/SecretKey`、`DeletedAt`、`CapabilityConfigJSON`、`CostPricing`、`SelectorJSON`——**凭据以 JSON 形态在端口间流转**，且任何新字段都要同步改两份结构（易漏）。绿地端口直接传 `api.ChannelWrite`/`Channel`/`PriceTier`，凭据只走单独的 `CredentialReader`。
- 病灶：7 个端口的依赖袋（`ScreenSpec`/`Pricing`/`Store`/`Registry`/`Routes`/`ModelTests`/`Catalog`）是 `Host` 式依赖袋的缩小版；G4 限制依赖袋 ≤4 个函数字段；绿地把可静态化规则收回本域，只留真正 IO 端口（store、audit）。
- 病灶：`reflect` 判 typed-nil 是运行时补漏，说明构造函数没有强制依赖；绿地在 `module.New(Deps)` 直接校验。
- 病灶：错误哨兵是 `errors.New` 而非带码错误；上游 `repository` 的 `ErrChannelModelPriceConflict`/`ErrChannelOrderChanged` 在 `channelstore` 手工映射；绿地把这些映射放在 store 内部并统一暴露 `api/errors.go` 的稳定错误。
- 可复用内核：端口由领域定义（依赖倒置）；失败关闭（缺端口返回 `ErrRuntimeUnavailable` 而非 panic/fail-open）；`PricingValidationPort` 明确分离三类校验；`CatalogHTTPPort` 只收中性请求。

## 5. 绿地重写落点（What if rewriting）

- 落点：删掉 `runtime_ports.go` 的 raw 端口与 `RuntimeDependencies` 袋。渠道/模型/价档的持久化端口放 `capability/channeladmin/api`（`Store` 或 `api.Deps` 内的窄接口，交给 `store/` 实现）；出站（若恢复目录/测模）用 `foundation/outbound` 的注入 `Fetch`；纯校验归 `pricingtier/internal` 与 `channels/internal`；不再有 `PricingValidationPort`/`ScreenSpecPort`（AutoDL 屏幕规格若仍需，归 `generation` 能力或 `protocol`）。
- 必须保留：依赖缺失即失败（503/错误），不静默；store 层错误哨兵映射（价格冲突、排序冲突、未找到）转成 api 错误。
- 必须改变：端口不使用 `json.RawMessage`；不携带明文凭据的通用端口；去掉 `Runtime`/`reflect` 判空。
- 最小测试点：store 实现满足接口；`PriceConflict`/`OrderChanged` 映射；凭据只经 `Credentials(ctx, id)` 返回且不出现在任何快照。

## 6. 证据

- `backend/internal/channeladmin/runtime_ports.go:15-18` — 四个错误哨兵。
- `backend/internal/channeladmin/runtime_ports.go:20-35` — `StorePort` 与 raw 快照注释。
- `backend/internal/channeladmin/runtime_ports.go:37-65` — 审计记录、目录/定价/屏幕规格端口。
- `backend/internal/channeladmin/runtime_ports.go:67-87` — `RuntimeDependencies` 与 typed-nil 检测。
- `backend/internal/channeladmin/runtime.go:17-41` — `NewRuntime` 端口校验与依赖后置注入。
- `backend/cmd/server/bootstrap/channel_runtime.go:11-20` — 组合根装配点。
