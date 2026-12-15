# `runtime_state_wire.go`

> 域：logicalmodel · 角色：显式 state wire 编解码（保留 json:"-" 持久化字段） · 迁移判断：仅作反例 · 代码量：约 214 行

## 1. 角色（承担什么）
为跨进程/跨 Host 传递而显式定义“状态线格式”：把公共 JSON 丢弃的持久化字段（revision 序号、LegacyModelIDs、ArchivedAt、CapabilitySpecJSON、DefaultOptionsJSON、CapabilityConfigJSON、SelectorJSON、CostPricing、DeletedAt）单独列在 wire 结构里，保证 state 往返不丢字段。含逻辑模型/ReachedModel/渠道模型/价格档/目录/路由目录的编码与解码，以及 `ModelCatalogStateRaw`、`PublicLogicalModelsStateRaw`、`ResolveTaskLogicalModelStateRaw`、`RouteCatalogStateRaw`。

## 2. 业务逻辑（可验证的事实）
- Wire 定义（`:9-52`）：`logicalRecordWire{Record, RevisionSequence, LegacyModelIDsJSON, ArchivedAt}`；`revisionWire{Record, CapabilitySpecJSON, DefaultOptionsJSON}`；`routedStateWire{Record, Logical, Revision, Channel, PriceTier}`；`channelModelWire` 在 `runtime_wire.go:12-26`（Record, CapabilityJSON, Deleted, DeletedAt, Tiers）。
- 编码/解码（`:54-99`）：`routedState` 从 `RoutedModel` 拆出五部分；`routedFromState` 逐项还原 `LogicalModel.RevisionSequence/LegacyModelIDsJSON/ArchivedAt`、revision 两个 JSON 字段、渠道模型与价格档隐藏字段；`encodeRoutedState`/`decodeRoutedState`。
- 目录 state（`:101-124`）：`catalogState` = `{Record: ModelCatalogResponse, Hidden: [][]catalogModelHidden{ExplicitChannelLabel, CapabilitySpec}}`；`ModelCatalogStateRaw` 调 `modelCatalog` 后编码；`PublicLogicalModelsStateRaw` 走 `runtimeJSON`（不需要隐藏字段）。
- 选择 state（`:161-179`）：`ResolveTaskLogicalModelStateRaw` 与 raw 版同样支持 pinned，返回 `routedState` JSON。
- `selectedModelWire`（`:183-203`）：在渠道模型平铺 JSON 上附 `runtimeState` 字段；解码时优先用 `RuntimeState` 还原，否则退回公开字段（旧 Agent 合同兼容）。
- `RouteCatalogStateRaw`（`:226-243`）：把路由目录快照编码为 `{LoadedAt, CatalogVersion, Models map[id]{Model,Revision,ProductSpec,Defaults,Routes[]}, Ordered}`；`Default`/`ProductSpec` 直接以 Go 结构 JSON 输出（依赖 `CapabilitySpec` 可序列化）。
- `state_codec.go` 再把这些 wire 类型/解码函数以 `State*Wire`/`Cached*` alias 导出给其他域（如 drama、model_access）。

## 3. 连接（谁用它 / 它用什么）
- 上游：`runtime_exports.go`（State 版与 Raw 版并存）、`model_access.go`、`state_codec.go`、`drama/application_model_port.go`（用 `DecodeRouteCatalogState/DecodeCatalogState/DecodeRoutedState`）、旧 Agent 媒体读取。
- 下游：`RoutedModel`、`model`、`generation.CapabilitySpec`、`runtime_wire.go`。
- 跨域边：跨域（drama/agent/task）通过 state wire 读取逻辑模型运行时状态；绿地取消该做法，改由 `logicalmodel/api` 的 typed `ResolvedRoute`/`CatalogSnapshot` 等提供。

## 4. 反思（旧实现的反面教材或可复用内核）
- 可取：认识到“公共 JSON 投影 ≠ 持久化状态”，不允许从公共 DTO 反向重建能力/价格/软删；每个隐藏字段显式列出（注释 `:9`）。这个**原则**必须保留。
- 反面 1：用“状态线格式”绕过类型系统：每个持久化字段在 wire 里出现一次，加字段要改 `model`、`wire`、encode、decode、callers；`json:"-"` 越多，补丁越多。绿地 store 直接读 typed 行、api 给显式字段，根本不需要 wire。
- 反面 2：两套出口并存（`ResolveTaskLogicalModelRaw` vs `ResolveTaskLogicalModelStateRaw`），调用方必须选；`selectedModelWire` 的 `runtimeState` 兼容字段专为旧 Agent 合同，属于历史包袱。
- 反面 3：`capability.Spec` 直接以 Go 结构塞进 state JSON（`ProductSpec`/`Defaults`）→ 外部契约随内部类型变化；且 `CapabilitySpec` 来自 `generation` alias，跨域序列化耦合。
- 反面 4：`RouteCatalogStateRaw` 输出整个目录（含迁移/调试数据）给 drama；绿地应按用例提供窄读接口，避免全量快照外泄。
- 删除测试：绿地的 typed 读/写 API + store 行可完全替代；删除它业务不消失。

## 5. 绿地重写落点（What if rewriting）
- 落点：**不迁移**。原则保留：api 的读写类型显式包含业务必填字段；store 的行扫描包含所有持久化字段；不要从公开 DTO 反序列化回内部状态。实现上：
  - `api` 定义 `LogicalModel/Revision/Route/PriceSKU/ResolvedRoute/CatalogSnapshot` 等 typed 结构；
  - `store` 用 `SELECT` 显式列与 `Scan` 还原；
  - `surface/http` 从 typed 转响应 DTO；
  - 跨域消费者（task/generation/drama）经 `api` 获取所需字段。
- 要保留的语义：Revision 序号/ActiveRevisionID、LegacyModelIDs、ArchivedAt、能力 spec/defaults、价格档 selector/cost、DeletedAt 在读写路径不丢；软删/归档历史可读。
- 必须改变的做法：无 wire/state 别名、无 `runtimeState` 兼容、无全量目录 state 导出。
- 最小测试点：store 读回所有字段（含禁用/软删/归档）；api 序列化只输出应公开字段；`Resolve` 返回的 route/revision/priceTier 字段完整；契约测试。

## 6. 证据
- `backend/internal/logicalmodel/runtime_state_wire.go:9-99` — wire 结构、encode/decode、RoutedModel 还原。
- `backend/internal/logicalmodel/runtime_state_wire.go:101-179` — 目录/选择 state。
- `backend/internal/logicalmodel/runtime_state_wire.go:181-243` — 兼容 selected model 与路由目录 state。
- `backend/internal/logicalmodel/state_codec.go:9-89` — state 类型的跨域 alias 与解码导出。
- `backend/internal/logicalmodel/model_access.go:32-53` — 依赖 state wire 的实例。
