# `runtime_wire.go`

> 域：logicalmodel · 角色：渠道模型/价格档/图的 wire 解码与严格 JSON 解码器 · 迁移判断：仅作反例 · 代码量：约 102 行

## 1. 角色（承担什么）
为旧 store 返回的 JSON 定义 wire 结构与解码：`channelModelWire{Record, CapabilityJSON, Deleted, DeletedAt, Tiers}`、`priceTierWire{Record, SelectorJSON, Cost, Deleted, DeletedAt}`、`graphWire{Revision, RevisionState, Routes, Models}`；`decodeRuntimeJSON` 用 `UseNumber` 并拒绝尾随数据；`channelModelFromWire/decodeChannelModel/decodeChannelModels/decodeGraphs` 还原模型与图。它和 `runtime_state_wire.go` 一起构成 state wire 体系。

## 2. 业务逻辑（可验证的事实）
- Wire 字段（`:12-33`）：`channelModelWire` 保留 `CapabilityConfigJSON`（→`CapabilityJSON`）、软删 `Deleted/DeletedAt`、`Tiers []priceTierWire`；`priceTierWire` 保留 `SelectorJSON`、`CostPricing`、`Deleted/DeletedAt`；`graphWire` 的 revision 可带 `RevisionState *revisionWire`（若存在则覆盖 record 的 spec/defaults）。
- `decodeRuntimeJSON`（`:35-46`）：`json.Decoder.UseNumber()`（避免 float 精度损失/数字变 float64），`Decode(target)` 后必须 `Decode(&extra) == io.EOF`，否则“model runtime JSON has trailing data”。
- 还原（`:48-110`）：`channelModelFromWire` 还原 JSON 隐藏字段与各价格档隐藏字段；`decodeChannelModel` 允许 null（返回 nil,nil）；`decodeChannelModels` 逐项还原；`decodeGraphs` 按 map 还原，nil 图跳过，`RevisionState` 存在时覆盖 revision 的 `CapabilitySpecJSON/DefaultOptionsJSON`。
- 无业务决策；仅序列化语义。

## 3. 连接（谁用它 / 它用什么）
- 上游：`runtime_store.go`（解码 store 返回值）、`state_codec.go`（`channelModelFromWire`/`priceTierFromState`/`decodeRuntimeJSON` 被导出为别名/变量）、`runtime_state_wire.go`（`channelModelState/priceTierState/channelModelFromWire`）。
- 下游：`model.ChannelModel/ChannelModelPriceTier/LogicalModelRevision`、`encoding/json`、`io`、`time`。
- 跨域边：这些 wire 类型不应跨域；绿地的 store 行结构与 api 类型直接定义持久化字段，模型/价格档字段丢失问题不存在。

## 4. 反思（旧实现的反面教材或可复用内核）
- 可取：`UseNumber` 防数字精度丢失；严格拒绝尾随 JSON（`trailing data`）避免半解析；显式保留软删/selector/cost（不依赖公共 DTO）。
- 反面 1：为了“保留 `json:"-"` 字段”重复定义 wire，字段一旦在 `model` 变化就要同步三处（wire、encode、decode）；`runtime_state_wire.go` 已把 `channelModelWire` 的构造重复一遍。
- 反面 2：`decodeRuntimeJSON` 走 JSON 作为跨层数据格式，整数/浮点/时间仍可能因 wire 语义变化；旧 `priceTierWire.Cost` 是 `model.CreditCostPricing` 结构体，跨域序列化耦合。
- 反面 3：`decodeGraphs` 中 revision 的 record 与 state 二选一，隐藏字段优先级靠“若存在则覆盖”，隐式规则容易在新增字段时漏掉。
- 反面 4：`decodeChannelModel` 对 `null` 返回 `(nil,nil)`，调用方需额外判空；绿地在 store 层用 sql.ErrNoRows/typed not-found。

## 5. 绿地重写落点（What if rewriting）
- 落点：**不迁移**。`store/` 直接 `SELECT` 列并 `Scan` 到 `api.LogicalModel/Revision/Route/PriceSKU/ChannelModelSnapshot` 等；需要外部读的渠道事实由 `channeladmin/api` 提供 typed 结构；`logicalmodel` 不定义任何 wire。
- 要保留的语义：持久化字段（能力 spec/defaults、价格档 selector/cost、软删/归档时间）在 store 读路径完整；数字精度（金额用 int64/microcredits）；坏 JSON 明确失败。
- 必须改变的做法：无 wire 解码；无 `runtimeState`；不要在领域层用 JSON round-trip 传递结构化数据。
- 最小测试点：迁移后读写全部字段一致（含禁用/软删/归档）；金额精度；非法/截断 JSON 在 store 层报错；`sql.ErrNoRows` → `ErrNotFound`。

## 6. 证据
- `backend/internal/logicalmodel/runtime_wire.go:12-46` — wire 结构与严格解码。
- `backend/internal/logicalmodel/runtime_wire.go:48-110` — 渠道模型/价格档/图的还原。
- `backend/internal/logicalmodel/state_codec.go:12-49` — wire alias 导出与复用。
- `backend/internal/logicalmodel/runtime_state_wire.go:39-89` — 同一套 wire 的编码侧（重复定义）。
