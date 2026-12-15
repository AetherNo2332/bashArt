# `runtime_projection.go`

> 域：channeladmin · 角色：公共渠道投影副本 + 原始 JSON 价格摘要桥 · 迁移判断：仅作反例 · 代码量：约 106 行

## 1. 角色（承担什么）

给 `cmd`/适配层用的第二套 `PublicChannel` 投影（`PublicChannelProjection` / `PublicChannelPriceProjection`，把 `CapabilityConfig` 从具名类型改成 `json.RawMessage`），以及 `ApplyChannelModelPriceTierSummaryRaw`——用原始 JSON 调 `applyChannelModelPriceTierSummary` 后回写快照。属于旧桥接层的「重复 DTO + raw 出口」。

## 2. 业务逻辑（可验证的事实）

- ✅ `PublicChannel`（54-81）：`Runtime.PublicChannel(channel, admin, models json.RawMessage)` 解码 `models` 为 `[]model.ChannelModel` → 调 `Legacy.publicChannel(channel, admin, rows)` → 逐字段复制到 `PublicChannelProjection`；`ModelCosts` 的 `CapabilityConfig` 由具名结构 `json.Marshal` 成 `json.RawMessage`（仅非 nil 时给值）；`ModelCosts` 初始化为空切片。语义与 `channels.go:451-512` 的投影完全一致（同一实现委托），只是类型不同。
- ✅ `ApplyChannelModelPriceTierSummaryRaw`（83-106）：解码 `item`（单个 `modelSnapshot`，nil → `ErrRuntimeUnavailable`）与 `tiers`（`[]modelSnapshot`，必须恰好 1 条，否则 `ErrRuntimeUnavailable`）→ 取 `record` 与 `PriceTiers` → `s.applyChannelModelPriceTierSummary(&record, source[0].PriceTiers)` → `json.Marshal(snapshotModel(record))` 返回快照。供 `catalog_application_1.go:59` 使用。
- ✅ 投影脱敏沿用旧 `publicChannel` 规则：system + 非 admin → `apiKey="system"`、`baseUrl="/api/ai/system/<id>"`；system + admin → `apiKey=""`、展示 `headers/proxyUrl/catalogProviderId`；不出现 `SecretKey`（`channels.go:482-511`）。
- ✅ 类型定义（11-50）与 `PublicChannel`/`PublicChannelPrice`（`types.go:28-67`）逐字段镜像，只把 `CapabilityConfig` 改成 raw；字段标签保持 camelCase（前端合同）。

## 3. 连接（谁用它 / 它用什么）

- 上游：`catalog_application_0.go:172-189`（`persistCatalogChannel` 调 `PublicChannel` 并把 projection 再解回 `PublicChannel`）、`catalog_application_1.go`（`ApplyChannelModelPriceTierSummaryRaw`）。
- 下游：`Legacy.publicChannel`、`decodeModels`/`decodeSnapshot`/`snapshotModel`（`runtime_store.go`）、`applyChannelModelPriceTierSummary`（`runtime_tiers.go`）。
- 02 边：这是 `channeladmin ⇄ cmd` 的兼容出口；W1 不应存在。

## 4. 反思（旧实现的反面教材或可复用内核）

- 病灶：同一业务投影存在两份结构（`PublicChannel` 与 `PublicChannelProjection`），靠「projection → JSON → 再解码回 PublicChannel」在 `catalog_application_0.go:177-189` 来回转换；改一个字段要改两处，极易漂移。绿地只保留 `api.Channel`（展示）一份。
- 病灶：`ApplyChannelModelPriceTierSummaryRaw` 以「item 快照 + tiers 快照」作为入参，必须构造假的 `ChannelModel` 包裹 `PriceTiers`，再把结果 marshal 回快照——纯粹因为 raw 端口而存在；绿地 `pricingtier` 的纯函数直接接收 `(priceTiers) → summary`。
- 可复用内核：投影必须显式构造、不直接 marshal `model.ModelChannel`（否则隐藏字段/新字段可能泄露）；`CapabilityConfig` 为空时省略（`omitempty`）。

## 5. 绿地重写落点（What if rewriting）

- 落点：**删除**。`api.Channel` / `api.ChannelModel` 作为唯一投影；若某执行适配器需要能力配置 JSON，由 `api` 的读取方法返回明确字段，不再复制类型；价格摘要由 `pricingtier/internal` 纯函数产出（`ApplySummary(tiers) Summary`），由 `store`/`module` 写回。
- 必须保留：展示投影不 marshal 内部 model；`omitempty`；system 渠道掩码（若保留 `/api/ai/system` 中转，否则通道展示只需要名称/启用/模型等）。
- 必须改变：去重复 DTO、去 raw 桥。
- 最小测试点：投影 JSON 不含 `secretKey`/`apiKey`（system 管理投影）；`capabilityConfig` 空时缺省；摘要纯函数输入输出。

## 6. 证据

- `backend/internal/channeladmin/runtime_projection.go:11-50` — 重复的投影类型。
- `backend/internal/channeladmin/runtime_projection.go:52-81` — 委托 `Legacy.publicChannel` 并复制字段。
- `backend/internal/channeladmin/runtime_projection.go:83-106` — raw 摘要桥。
- `backend/internal/channeladmin/catalog_application_0.go:172-189` — projection 被 JSON 往返使用。
- `backend/internal/channeladmin/channels.go:451-512` — 投影真相实现。
