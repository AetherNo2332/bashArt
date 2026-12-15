# `runtime_exports.go`

> 域：channeladmin · 角色：供 cmd/适配层使用的 raw 导出桥（Normalize*Raw / *FromRequest / var 别名） · 迁移判断：仅作反例 · 代码量：约 124 行

## 1. 角色（承担什么）

旧架构的「导出桥」：把域内用例以 `json.RawMessage` 形态暴露给 `cmd/server` 的适配器（例如引导/迁移工具、目录接入、历史命令），包括 `SyncChannelModelNames`、`NormalizeChannelModelPriceTiersRaw`、`ValidateChannelModelTierCapabilitiesRaw`、`NormalizedChannelModelCapabilityRaw`、`NormalizeCapabilityRaw`、`NormalizeTierSelectorRaw`，以及一组直接导出的函数/变量别名（`ChannelFromRequest`、`MergeChannelRequest`、`ValidateChannelSortOrder`、`ChannelModelCatalogKey`、`ProtocolCapabilityFromMetadata`、`SupportsTokenBilling`、`NormalizeChannelModelTierResolution`、`DecodeCapability`、`ValidateReferenceVideoTierPrices`）和出站工具（`ValidateChannelOutboundURL`、`OutboundHTTPClientForChannel`）。

## 2. 业务逻辑（可验证的事实）

- ✅ `SyncChannelModelNames(channelID)`（14-19）：nil/repo nil → `ErrRuntimeUnavailable`；否则 `repo.SyncChannelModelNames(channelID, time.Now())`。
- ✅ `NormalizeChannelModelPriceTiersRaw(raw, capability, protocolID, fallback)`（21-36）：把 raw 解成 `ChannelModelRequest` → `normalizeChannelModelPriceTiers(...)` → 用 `encodeModels([]model.ChannelModel{{PriceTiers: tiers}})` 把档位包成「仅含 PriceTiers 的模型快照」返回（保持隐藏 `SelectorJSON/CostPricing` 不丢）。
- ✅ `ValidateChannelModelTierCapabilitiesRaw(raw, config, capability, protocolID)`（38-50）：解出 `[]model.ChannelModel`，必须恰好 1 条，否则 `ErrRuntimeUnavailable`；再调 `validateChannelModelTierCapabilities`。
- ✅ `NormalizedChannelModelCapabilityRaw(raw, registry)`（52-70）：解快照（可为 nil）→ 转 `model.ChannelModel` → `normalizedChannelModelCapability(item, registry)` → marshal 能力配置。
- ✅ `ValidateChannelOutboundURL` → `outbound.ValidateOutboundURLForAPI`；`OutboundHTTPClientForChannel(timeout, _, proxyURL)` → `outbound.OutboundHTTPClientWithProxy(timeout, proxyURL)`（72-78）——**直接暴露 HTTP 客户端构造**给外部。
- ✅ `ChannelFromRequest(req, channel)` = `(&Service{}).channelFromRequest(req, channel)`（80-82）：在零值 Service 上调用纯校验函数（不依赖 deps，可工作）。
- ✅ 变量别名（84-93）：`MergeChannelRequest`、`ValidateChannelSortOrder`、`ChannelModelCatalogKey`、`ProtocolCapabilityFromMetadata`、`SupportsTokenBilling`、`NormalizeChannelModelTierResolution`、`DecodeCapability`、`ValidateReferenceVideoTierPrices`——把内部函数/依赖函数以 `var` 导出（函数值），供外部直接引用（如 `channelstore`/bootstrap 复用）。
- ✅ `NormalizeCapabilityRaw`（95-108）：解 `ModelCapabilityConfig` → `normalizeModelCapabilityConfigForModel` → marshal。
- ✅ `NormalizeTierSelectorRaw`（110-124）：解 `ChannelModelPriceTierRequest` → `normalizeChannelModelTierSelector` → 返回 `{Selector, Resolution, VideoSeconds}`。

## 3. 连接（谁用它 / 它用什么）

- 上游：`cmd/server/bootstrap`（`provider_catalog_runtime.go`、`model_bootstrap.go`、`channel_runtime.go` 等）与 `catalog_application_1.go`。
- 下游：`runtime_capability.go`、`runtime_tiers.go`、`runtime_tier_selector.go`、`runtime_store.go`、`outbound`（ForAPI 包装）、`generation`、`protocol`。
- 02 边：`cmd → channeladmin` 的旧导出面；绿地 `cmd` 只 import `assembly`，不直接触达 capability 内部（G2）。

## 4. 反思（旧实现的反面教材或可复用内核）

- 病灶：`*Raw` 系列把领域入参/出参全部 JSON 化，令调用方需要知道 `encodeModels([]model.ChannelModel{{PriceTiers: tiers}})` 这种「包裹一个假模型」的隐藏约定（34-35）；绿地不应存在任何 `*Raw` 导出。
- 病灶：导出 `OutboundHTTPClientForChannel` 与 `ValidateChannelOutboundURL` 让 channeladmin 承担出站基础设施职责；PR13 §1.1 把 SSRF/出站归 `foundation/outbound`；`internal/` 禁 `net/http`。
- 病灶：`var` 别名导出（函数值）无法被接口替代、不可 mock，且绕过 G1 导出面纪律；`ChannelFromRequest` 在零值 `Service` 上调用也说明校验函数本应是纯函数而非方法。
- 可复用内核：这些函数背后确有真规则（价档归一/能力归一/选择器归一/SSRF 校验），绿地应把规则放到 `pricingtier/internal`、`channels/internal` 作为纯函数，由 `module`/`surface` 调，不经 raw 桥。
- 删除测试：删掉此文件，能力不消失——只是外部适配器需要改为调用新的 `api` 门面或由 `assembly` 注入。

## 5. 绿地重写落点（What if rewriting）

- 落点：**删除**。等价的纯规则由 `capability/channeladmin/pricingtier`、`channels` 门面暴露（≤3 导出方法）；出站校验移 `foundation/outbound`；`cmd` 不直接引用本域内部。
- 必须保留：价档/选择器/能力规范化与 SSRF 规则本身（搬去各自 internal）。
- 必须改变：去所有 `*Raw`、去 `var` 别名、去 `OutboundHTTPClientForChannel`、去 `ChannelFromRequest` 这种「零值 Service 方法」。
- 最小测试点：纯函数表驱动（selector/档位/能力）；包外调用只需 `api` + `pricingtier` 门面即可完成等价操作。

## 6. 证据

- `backend/internal/channeladmin/runtime_exports.go:14-50` — raw 导出（同步、价档、档位能力）。
- `backend/internal/channeladmin/runtime_exports.go:52-93` — 能力 raw、出站工具、函数/变量别名。
- `backend/internal/channeladmin/runtime_exports.go:95-124` — 能力/选择器 raw 归一。
- `backend/internal/channeladmin/runtime_helpers.go:20-35` — 别名来源（outbound/generation/provider）。
- `backend/cmd/server/bootstrap/channel_runtime.go:11-20` — 组合根装配。
