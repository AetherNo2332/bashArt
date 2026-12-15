# `state_codec.go`

> 域：logicalmodel · 角色：state wire 的跨域类型别名与编解码导出 · 迁移判断：仅作反例 · 代码量：约 81 行

## 1. 角色（承担什么）
把内部 state wire 类型与解码函数以稳定名字导出给其他域/运行时：`StateLogicalWire/StateRevisionWire/StateRoutedWire/StateChannelWire/StateTierWire/StateGraphWire`、`CachedLogicalModel/CachedLogicalRoute/CatalogSnapshot` 等别名；`DecodeStateJSON/DecodeRoutedState/RoutedFromState/ChannelModelFromState/PriceTierFromState` 变量；并新增 `EncodeRoutedState`、`EncodeChannelModelState`、`DecodeCatalogState`、`DecodeRouteCatalogState` 四个编解码函数。它是 `drama`、`model_access` 等跨域消费 state 的公开入口。

## 2. 业务逻辑（可验证的事实）
- 别名（`:12-20`）：`StateLogicalWire = logicalRecordWire` 等 6 个；`CachedLogicalModel = cachedLogicalModel`、`CachedLogicalRoute`、`CatalogSnapshot = routeCatalogSnapshot`（**把进程内缓存类型暴露给其他域**）。
- 变量导出（`:22-26`）：`DecodeStateJSON = decodeRuntimeJSON`；`DecodeRoutedState = decodeRoutedState`；`RoutedFromState = routedFromState`；`ChannelModelFromState = channelModelFromWire`；`PriceTierFromState = priceTierFromState`。
- `EncodeRoutedState`（`:28-35`）：nil → nil；否则 `encodeRoutedState`。
- `EncodeChannelModelState`（`:37-49`）：构造 `StateChannelWire{Record, CapabilityJSON, Deleted, DeletedAt}`，价格档逐个带 `SelectorJSON/Cost/Deleted/DeletedAt`；序列化。
- `DecodeCatalogState`（`:51-72`）：解 `catalogStateWire`；校验 `len(Hidden)==len(Channels)` 否则 “catalog state channel length mismatch”；逐渠道校验 `len(Hidden[i])==len(Models)` 否则 “catalog state model length mismatch”；把 `ExplicitChannelLabel` 与隐藏的 `CapabilitySpec` 填回公开记录（spec 用 `decodeRuntimeJSON` 解）。
- `DecodeRouteCatalogState`（`:74-89`）：解 `routeCatalogStateWire`，还原 `routeCatalogSnapshot`（含 `Models` map、Ordered、每个 cachedLogicalModel 的 Model/Revision/ProductSpec/Defaults/Routes/ChannelModel），供 `drama`、`model_access` 等直接读缓存快照。
- 外部使用：`drama/application_model_port.go` 调 `DecodeCatalogState/DecodeRoutedState/DecodeRouteCatalogState`；`model_access.go` 用 `EncodeChannelModelState` + `DecodeStateJSON`。

## 3. 连接（谁用它 / 它用什么）
- 上游：`model_access.go`、`channel_capability_view.go`（经 `Runtime`）、`drama`（`application_model_port.go:40-85`）、旧 Agent 媒体运行时。
- 下游：`runtime_wire.go`、`runtime_state_wire.go`、`runtime.go`（`cachedLogicalModel`/`routeCatalogSnapshot`）、`model`。
- 跨域边：**把内部缓存结构当跨域合同**（`CatalogSnapshot`/`CachedLogicalModel` 被 drama 使用）；绿地取消，改由 `logicalmodel/api` 的 `CatalogSnapshot`/`ResolvedRoute` typed 读接口（若 drama 需要）。

## 4. 反思（旧实现的反面教材或可复用内核）
- 可取：明确区分“对外公共 JSON”与“内部状态线”，并在长度不匹配时拒绝（`catalog channel/model length mismatch`），避免静默错位；`EncodeChannelModelState` 显式保留隐藏字段的原则正确。
- 反面 1：**把进程内缓存类型（`cachedLogicalModel`、`routeCatalogSnapshot`）导出成跨域 API**，其他域（drama）直接依赖缓存布局；任何缓存字段调整都破坏调用方。绿地绝不能把内部 cache 类型放进 api。
- 反面 2：用“变量导出函数”（`var DecodeStateJSON = ...`）绕过 G1（api 禁导出函数/只留 const/Err*），也绕过编译期引用检查；绿地不这么做。
- 反面 3：`DecodeCatalogState` 通过“隐藏字段数组与公开记录按下标对齐”还原，单独使用公开目录 JSON 无法恢复；这种双轨编码脆弱。
- 反面 4：跨域只需 `ResolvedRoute`/目录项的几个字段，却把整张图（含 revision/defaults/multi-route）序列化给 drama，信息过宽。
- 删除测试：绿地 typed api 替代后此文件不需要。

## 5. 绿地重写落点（What if rewriting）
- 落点：**不迁移**。`capability/logicalmodel/api` 提供 typed 读接口（`Directory`/`Router`）与 `ResolvedRoute`、`CatalogSnapshot` 等显式 DTO；`drama` 等经 `api` 获取需要的字段，不读内部缓存。内部 cache（若保留）只在 `routing/internal` 或 `store`，不导出。
- 要保留的语义：隐藏持久化字段不丢（由 store 显式列保证）；状态数组长度不匹配要拒绝（绿地通过 typed 结构天然保证）；跨域消费只给必要字段。
- 必须改变的做法：不导出 cache 类型/函数变量；不做下标对齐的 hidden 数组；不把 `generation` 结构塞进 state。
- 最小测试点：跨域消费者只通过 api 取 `ResolvedRoute`/目录项且字段完整；store 往返隐藏字段一致；缓存实现变化不破坏 api 契约（contracttest）。

## 6. 证据
- `backend/internal/logicalmodel/state_codec.go:12-49` — 类型 alias 与导出；`EncodeRoutedState/EncodeChannelModelState`。
- `backend/internal/logicalmodel/state_codec.go:51-89` — 目录/路由目录 state 解码与长度校验。
- `backend/internal/logicalmodel/model_access.go:36-50` — 依赖 `EncodeChannelModelState` + `DecodeStateJSON`。
- `backend/internal/drama/application_model_port.go:40-85` — 跨域直接消费 `DecodeRouteCatalogState/DecodeRoutedState`。
