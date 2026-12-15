# `channel_capability_view.go`

> 域：logicalmodel · 角色：给公开渠道模型 JSON 补回 runtimeState 的运行时方法 · 迁移判断：仅作反例 · 代码量：约 25 行

## 1. 角色（承担什么）
`Runtime.ChannelCapabilityRecordRaw(record, state)`：把公开渠道模型的 JSON 字段（`record`）与显式 `state`（含 `CapabilityConfigJSON`、价格档 selector/cost、软删等）合并成一个带 `runtimeState` 字段的对象，再交给 `runtime.NormalizedChannelModelCapabilityRaw` 做能力归一。它是 `model_access.go` 为绕开“公开 JSON 丢字段”而设立的补丁。

## 2. 业务逻辑（可验证的事实）
- `Runtime == nil` → `ErrRuntimeUnavailable`；`record` 必须能解成非 nil 的 `map[string]json.RawMessage`，否则 `ErrRuntimeUnavailable`；`state` 必须 `json.Valid`，否则 `ErrRuntimeUnavailable`（`channel_capability_view.go:7-20`）。
- 把 `state` 原样写入 `fields["runtimeState"]`，重新序列化后调用 `runtime.NormalizedChannelModelCapabilityRaw(raw)`（`:21-27`）；返回归一化能力配置 JSON。
- 效果：`NormalizedChannelModelCapabilityRaw` 先用 `selectedModelFromState` 从 `runtimeState` 还原完整 `model.ChannelModel`（`runtime_state_wire.go:183-203`），再归一化；若没有 `runtimeState` 则退回公开字段（会丢隐藏字段）。

## 3. 连接（谁用它 / 它用什么）
- 上游：`model_access.go:32-53`（`NormalizedCapability`）。
- 下游：`runtime_exports.go:89-99`（`NormalizedChannelModelCapabilityRaw`）、`runtime_wire.go`（`decodeChannelModel`）、`runtime_state_wire.go`（`selectedModelFromState`）。
- 跨域边：Agent 运行时读渠道能力时走此补丁；绿地在 store/端口层直接返回完整 `ChannelModelSnapshot`，无需 `runtimeState` 包裹。

## 4. 反思（旧实现的反面教材或可复用内核）
- 可取：拒绝非法/不完整的 state（`ErrRuntimeUnavailable`）而不是静默降级；注释明确“两者都是内部 codec 快照，不是 HTTP DTO”，边界意识有。
- 反面 1：**为了绕过 DTO 丢字段而发明 `runtimeState` 嵌套字段**：同一个对象里既有平铺公开字段又有隐藏 state，读方要判断用哪一份；这是旧架构“公开 JSON 即存储格式”的直接后果。
- 反面 2：这个 `Runtime` 方法只为 `model_access` 服务，却挂在 god Runtime 上；调用链 `NormalizedCapability → EncodeChannelModelState → ChannelCapabilityRecordRaw → NormalizedChannelModelCapabilityRaw → selectedModelFromState → normalizedChannelModelCapability` 六跳只为“读回自己刚写的数据”。
- 反面 3：若调用方只给公开 `record`（state 无效/缺字段）会得到错误或降级，能力可能被误判“未声明”；绿地不应让用户可见 JSON 参与内部能力判定。
- 删除测试：绿地 typed `ChannelSnapshot` 直接含 `CapabilityConfig` 与价格档后，本文件与 `runtimeState` 一起消失，业务不丢。

## 5. 绿地重写落点（What if rewriting）
- 落点：**不迁移**。渠道能力归一化属 `channeladmin`（能力配置 owner）或 `provider` 适配；`logicalmodel` 需要渠道能力时经 `channeladmin/api.Directory` 拿 typed `CapabilitySpec/PriceTier`。若 Agent 需要能力画像，经 `logicalmodel/api` 或 `channeladmin/api` 的只读 typed 接口。
- 要保留的语义：不完整/非法能力配置明确失败；能力归一化不得从“丢了隐藏字段的公开 JSON”重建。
- 必须改变的做法：无 `runtimeState` 字段；无六跳补丁；不经 Runtime 读渠道能力。
- 最小测试点：完整 channelsnapshot 归一化成功；缺 capabilityConfig 时明确错误（非静默降级）；公开 API 不出现 `runtimeState`。

## 6. 证据
- `backend/internal/logicalmodel/channel_capability_view.go:5-27` — `runtimeState` 拼接与错误处理。
- `backend/internal/logicalmodel/model_access.go:32-53` — 唯一调用方。
- `backend/internal/logicalmodel/runtime_state_wire.go:183-203` — `selectedModelFromState` 依赖 `runtimeState`。
- `backend/internal/logicalmodel/runtime_exports.go:89-99` — 接收 raw 并归一。
