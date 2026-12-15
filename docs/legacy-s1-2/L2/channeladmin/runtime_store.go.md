# `runtime_store.go`

> 域：channeladmin · 角色：运行时快照 JSON 编解码与 StorePort 本地封装（wire 适配） · 迁移判断：仅作反例 · 代码量：约 235 行

## 1. 角色（承担什么）

`Runtime` 的持久化适配层：定义 `channelSnapshot` / `modelSnapshot` / `tierSnapshot` 三套「完整快照」结构（显式包含 GORM `json:"-"` 隐藏字段、软删状态与凭据），在 `json.RawMessage` 与 `model` 记录之间双向编解码，并把 `StorePort` 的 12 个方法包装成返回领域记录的 `runtimeStore`。它是旧包「raw JSON 穿越端口」的另一半。

## 2. 业务逻辑（可验证的事实）

- ✅ `decodeSnapshot`（38-52）：用 `json.Decoder` + `UseNumber()` 解码单个 JSON 值，再解码一次要求 `io.EOF`，否则报错「渠道快照包含多余 JSON」——拒绝尾随数据、避免大整数变 float64；`DecodeSnapshot` 导出给 `adapters`/`bootstrap` 复用以保持 wire 由本包拥有（54-58）。
- ✅ 快照字段（13-101）：
  - `channelSnapshot`：`Record model.ModelChannel` + `APIKey`、`SecretKey`、`HeadersJSON`、`RetiredModelsJSON`、`PublicAlias`、`DeletedAt`、`Deleted`；`snapshotChannel` 从记录抽取（含 `DeletedAt.Valid`），`record()` 回填。
  - `modelSnapshot`：`Record model.ChannelModel` + `CapabilityJSON`、`DeletedAt`、`Deleted`、`Tiers []tierSnapshot`；`record()` 回填 `CapabilityConfigJSON`、软删与 `PriceTiers`。
  - `tierSnapshot`：`Record model.ChannelModelPriceTier` + `SelectorJSON`、`Cost model.CreditCostPricing`、`DeletedAt`、`Deleted`；`record()` 回填 `SelectorJSON`、`CostPricing`、软删。
- ✅ 编解码函数：`encodeModels/decodeModels`、`encodeChannels/decodeChannels`（nil 保持 nil，空切片保持空）；导出 `DecodeChannelModels`、`EncodeCatalogModel`（给 drama 投影）、`EncodeChannelStates`、`EncodeChannelState`（169-178）。
- ✅ 包装方法（179-235）：`NextPrefixedID`；`ChannelModels` / `ChannelModelsByIDs` / `SystemChannels` / `SystemChannelsByIDs` 解码；`AdminSystemChannel` 解码单个快照，nil → `ErrChannelNotFound`；`UpdateChannelModelSalePrices` / `UpdateChannelModelProtocols` / `CreateMissingChannelModels` 先编码再调端口；`SyncChannelModelNames`、`SaveChannelOrder` 透传。
- ✅ 这意味着 `StorePort` 的边界上，**APIKey/SecretKey/HeadersJSON 以凭据原文（从 `AdminSystemChannel` 解密路径来的为明文，从 `SystemChannels` 来的为密文）参与 JSON 编解码**；任何调用 `EncodeChannelStates` 的地方都会把凭据字段写进 wire（171-178 注释直言 "with hidden credentials and soft-delete fields"）。

## 3. 连接（谁用它 / 它用什么）

- 上游：`runtime.go`（`repo: &runtimeStore{port: deps.Store}`）、`runtime_tiers.go`、`runtime_reprice.go`、`runtime_protocol_batch.go`、`runtime_catalog_import.go`、`runtime_order.go`、`runtime_projection.go`、`runtime_exports.go`、`runtime_catalog_plugin.go`、`catalog_ports.go`、`catalog_application_1.go`、`render`? 否；`runtime_capability.go`（syncChannelModelNames）。
- 下游：`model`、`StorePort`（实现见 `backend/internal/repository/channelstore/runtime_store.go`）、`encoding/json`。
- 02 边：旧 `channeladmin ⇄ repository/channelstore` 的 wire 合同；绿地移除整个 wire，store 直接读写表。

## 4. 反思（旧实现的反面教材或可复用内核）

- 病灶：这是「把 GORM 隐藏字段手工复制到 JSON 再解回」的典型补丁：`ApiKey`/`SecretKey`/`HeadersJSON`/`RetiredModelsJSON`/`CapabilityConfigJSON`/`SelectorJSON`/`CostPricing` 都在 `model` 上标 `json:"-"`，运行时需要完整数据，于是造出快照层并显式搬运。任何新增隐藏字段（如 `CapabilityVersion`、`PriceCurrency` 曾）都可能漏同步；绿地应让 store 直接返回领域类型 / 在 `api` 明确 `ChannelCredentials`，不需要影子结构。
- 病灶：凭据进入 JSON wire，扩大泄露面（日志、错误、转储）；`EncodeChannelStates` 被注释为「给 channel runtime store port」，却可被任意包解码。绿地：凭据只经窄接口 `Credentials(ctx, channelID)` 给受信任执行适配器；展示/快照类型无密钥字段（PR13 §1.1 红线）。
- 病灶：`decodeSnapshot` 的严格性（拒绝尾随 JSON、`UseNumber`）倒是可复用内核：边界 JSON 解码应防截断/数字精度问题；但绿地的 HTTP JSON 解析也应统一采用严格解码。
- 病灶：`AdminSystemChannel` 返回 `ErrChannelNotFound` 与 `adminSystemChannel`/`Legacy.AdminSystemChannel` 的 `gorm.ErrRecordNotFound` 混用（runtime 路径与 legacy 路径错误类型不同），调用方需两套判断（如 `runtime_order.go:34` vs `runtime_protocol_batch.go:22`）。绿地统一 `api.ErrNotFound`。

## 5. 绿地重写落点（What if rewriting）

- 落点：**删除**。`store/` 直接以 `api` 类型（`Channel` / `ChannelWrite` / `ChannelModel` / `PriceTier`）读写表；凭据列只在 `store` 的 `Credentials` 查询与写入中使用；不再有 `runtimeStore`/`snapshot`/`EncodeChannelStates`/`EncodeCatalogModel` 兼容导出。
- 必须保留：`UseNumber`/拒绝尾随 JSON 的严格解码（放到 `surface/http` 或 store 的边界解码）；软删与乐观锁字段由 store 自己管理，不暴露给领域。
- 必须改变：所有 raw wire 导出删除；凭据不进入跨层快照。
- 最小测试点：store 读回 `PriceTiers` 含 `Selector/Cost` 正确；软删后查询不到；凭据只在 `Credentials` 可读；严格 JSON 拒绝尾随。

## 6. 证据

- `backend/internal/channeladmin/runtime_store.go:13-36` — 三套快照字段（含凭据）。
- `backend/internal/channeladmin/runtime_store.go:38-58` — 严格 JSON 解码与导出。
- `backend/internal/channeladmin/runtime_store.go:59-101` — `record()` 回填隐藏字段。
- `backend/internal/channeladmin/runtime_store.go:158-178` — 面向外部的编解码导出（含凭据注释）。
- `backend/internal/channeladmin/runtime_store.go:179-235` — StorePort 包装方法。
- `backend/internal/repository/channelstore/runtime_store.go` — 端口实现侧（相邻证据）。
