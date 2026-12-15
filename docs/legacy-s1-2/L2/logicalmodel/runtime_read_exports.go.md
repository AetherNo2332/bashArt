# `runtime_read_exports.go`

> 域：logicalmodel · 角色：读路径 State/Raw 出口与 bundle 预验证 · 迁移判断：仅作反例 · 代码量：约 117 行

## 1. 角色（承担什么）
一组只读/预验证的 Raw 出口：带意图的渠道报价 raw、系统渠道目录 state、渠道模型脱敏 state、渠道模型与意图匹配、按 tierID 取计费价格档、以及“不落库地准备逻辑模型 bundle”。与 `runtime_exports.go` 重叠，服务于旧 Host 的细粒度读需求。

## 2. 业务逻辑（可验证的事实）
- `PrepareChannelModelQuoteRaw`（`:11-21`）：解码 `ChannelModelQuoteRequest` → `prepareChannelModelQuote` → 返回 `{Intent, Quote}` JSON（保留解析后的 intent，供画布继续提交）。
- `PublicSystemChannelCatalogStateRaw`（`:23-41`）：用 `Access` + 可选 intent 调 `publicSystemChannelCatalog`，经 `catalogState` 编码（保留 `ExplicitChannelLabel` 与 `CapabilitySpec` 等公开 JSON 丢弃字段）；与 `ModelCatalogStateRaw` 的区别是不做可用性查询。
- `SanitizeChannelModelStateRaw`（`:43-59`）：“完整渠道 state 输入（含 capabilityConfig/selector/软删）” → `sanitizeChannelModel`（不做用户分组倍率）→ `catalogState` 单模型输出；复用目录投影。
- `ChannelModelMatchesIntentRaw`（`:61-74`）：解码渠道模型 state + 可选 intent → `channelModelMatchesIntent`。
- `ChannelModelPriceTierForBillingRaw`（`:76-99`）：按 tierID/capability/intent 调 `channelModelPriceTierForBilling`；无档返回 `null`，有档返回 `priceTierState`（保留 selector/cost/软删字段）。
- `PrepareLogicalModelBundleStateRaw`（`:101-124`）：actorID 空 → Unauthorized；解码 `LogicalModelRequest` → `domainService().PrepareBundle`（校验但**不保存**）；返回 `{Item, Revision, Routes, Creating}` 的 state wire（保留隐藏字段）。分配了 ID 但不落库。

## 3. 连接（谁用它 / 它用什么）
- 上游：旧 Host 的读 API、渠道模型编辑预览、计费取档、bundle 预校验。
- 下游：`runtime_quote.go`、`runtime_catalog.go`、`runtime_billing_orders.go:179-215`、`service.go:64-91`、`runtime_state_wire.go`、`runtime_wire.go`。
- 跨域边：绿地无对应出口；`SanitizeChannelModel` 应由 `channeladmin` 提供；`PrepareBundle` 应作为 `logicalmodel/api.Admin` 的 `Validate/Preview` 方法（若产品需要预览）；计费取档应在 billing 侧通过价格事实接口。

## 4. 反思（旧实现的反面教材或可复用内核）
- 反面 1：为保留 `json:"-"` 字段必须构造 state wire；`SanitizeChannelModelStateRaw` 又要求调用方先提供完整 state。**调用方必须自己“堆 state”再喂进来**，接口反直觉且易丢字段。
- 反面 2：读/校验/计费取档混在一个导出文件，且与 `runtime_exports.go`/`runtime_state_wire.go` 三方重叠；`PrepareLogicalModelBundleStateRaw` 已分配 ID 却不保存，调用方若误以为已创建会出问题（无幂等/无保留）。
- 反面 3：`ChannelModelPriceTierForBillingRaw` 把“计费取档”暴露成 raw，billing 与 logicalmodel 的边界再次模糊。
- 可复用内核：`PrepareBundle` 的“校验不落库”可用于管理员保存前预览/试算；但绿地应做成 typed `ValidateBundle` 且不产生可被误用的 ID。

## 5. 绿地重写落点（What if rewriting）
- 落点：不迁移。对应能力：
  - `channeladmin/api.Directory`（渠道模型 sanitize/读）；
  - `logicalmodel/catalog` 的 `ValidateBundle`（若保留预览）与 `Admin.Save`；
  - `logicalmodel/routing` 的 `Resolve`（返回价格档事实）供 `billing.Quoter` 使用；
  - `surface/http` 的读 DTO 直接由 typed 结构 marshal，不需要 state wire 补偿。
- 要保留的语义：渠道模型脱敏不改分组定价；系统渠道目录可不带可用性；bundle 预校验不写库；计费档按 tierID 校验 enabled/priceConfigured/图片 selector 一致。
- 必须改变的做法：删 Raw/state；预览不分配持久 ID 或明确临时 ID；读与写边界分开。
- 最小测试点：脱敏投影不泄漏敏感字段；bundle 校验失败不产生副作用；tierID 不存在返回明确 nil/错误；目录 state 不含公开 JSON 缺失字段（typed 字段齐全）。

## 6. 证据
- `backend/internal/logicalmodel/runtime_read_exports.go:11-41` — 报价 raw 与系统目录 state。
- `backend/internal/logicalmodel/runtime_read_exports.go:43-74` — 渠道模型脱敏/匹配 raw。
- `backend/internal/logicalmodel/runtime_read_exports.go:76-99` — 计费价格档 raw。
- `backend/internal/logicalmodel/runtime_read_exports.go:101-124` — bundle 预验证 state（分配 ID 不落库）。
- `backend/internal/logicalmodel/runtime_state_wire.go:101-124` — `catalogState` 隐藏字段补丁。
