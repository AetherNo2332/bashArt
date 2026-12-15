# `catalog_application_1.go`

> 域：channeladmin · 角色：服务商目录模型的定价构建（成本×(1+markup) → 售价、能力配置规范化、参考视频价） · 迁移判断：改判修订（W1 不做服务商目录接入） · 代码量：约 163 行

## 1. 角色（承担什么）

`CatalogService` 的模型构建部分：`buildCatalogChannelModel` 根据目录里的 `providercatalog.Model`（含能力、协议、推荐模型、价格档、能力配置、标签）构造一条可落库的 `ChannelModel` + 价格档列表；`prepareCatalogModelPricing` 把目录成本价按 markup 换算为售价、规范化能力配置与价格档、并校验档位能力；`catalogCapabilityConfig` 在目录未给能力配置时按协议默认值补齐；`InstallProviderCatalogRaw` 是返回 raw JSON 的封装（供 cmd 适配层）。W1 不做。

## 2. 业务逻辑（可验证的事实）

- ✅ `buildCatalogChannelModel(channel, entry, markup, sortOrder)`（14-68）：依赖检查（store/runtime/channel）；`catalogModelProtocol(entry)` 取协议与不支持原因（见 `catalog_application_0.go:51-68`）；`prepareCatalogModelPricing` 得 `capabilityJSON`、`tiersRaw`、`tiers`；`NextPrefixedID("MODEL")`；标签转 `model.ChannelModelTag{Text, Color}` 再 `providercatalog.NormalizeChannelModelTags`；`ChannelLabel` ≤80 rune；构造 `ChannelModel{ID, ChannelID, ModelKey, ProviderModelKey, DisplayName, ChannelLabel, Tags, Description, Icon, SortOrder, Capability, Protocol, Enabled: true, PriceVersion: 1, CapabilityConfigJSON: capabilityJSON, CatalogModelKey: entry.ModelKey}`；`capabilityJSON != ""` 时 `CapabilityVersion=1`；**每个档 `ChannelModelID = item.ID`**；把 item 包成 `modelSnapshot` JSON → `runtime.ApplyChannelModelPriceTierSummaryRaw(itemRaw, tiersRaw)` 回填摘要 → 解码回 `modelSnapshot` → `record()` 返回。
- ✅ `prepareCatalogModelPricing(entry, protocolID, markup)`（70-125）：
  1. `catalogCapabilityConfig(entry, protocolID)`：目录带 `CapabilityConfig` 且非 `null` → 解为 `ModelCapabilityConfig`（解析失败 400「目录中的能力配置无效」）；否则按协议/模型名取 `generation.DefaultModelCapabilityConfigForModel(protocolID, entry.ProviderModelKey)`，并按 `entry.Capability` 只保留对应能力分支（text/image/video）构造 `Version:1` 配置；其它 capability 返回 `(nil,nil)`。
  2. `NormalizeCapabilityRaw(entry.Capability, protocolID, entry.ProviderModelKey, capabilityRaw)` 规范化。
  3. 遍历 `entry.PriceTiers`：`providercatalog.PriceFor(entry.Capability, tier, markup)` 计算 `Cost*` 与 `Sale*`：成本按 `YuanToMicrocredits`（1 元 = 1 积分，`math.Round(yuan*1e6)`）；`token` 档只取输出价（视频连输入/缓存都强制 0），否则取 `CostUnit`；售价 `ApplyMarkup = ceil(cost × (10000+bp) / 10000)`（`providercatalog/pricing.go:15-63`）；markup 必须 0%–1000% 且最多两位小数（`MarkupBasisPoints`，`pricing.go:20-30`）。每个档构造 `ChannelModelPriceTierRequest{CostPricing{Configured:true, Unit/Input/Output/Cached 成本}, Selector, ProviderModelKey, BillingMode, Unit/Input/Output/Cached 售价, PriceConfigured: true, Enabled: true}`。**注意没填参考视频价、TokenPriceRules、CacheWrite**（按目录模型支持范围）。
  4. `NormalizeChannelModelPriceTiersRaw(requestRaw, entry.Capability, protocolType, entry.ProviderModelKey)` 规范化（走 `runtime_tiers.go` 同一套校验）→ 解码回 `tiers`。
  5. `ValidateChannelModelTierCapabilitiesRaw(tiersRaw, capabilityJSON, entry.Capability, protocolID)` 校验档位与新能力匹配。
  6. 返回 `capabilityJSON`、`tiersRaw`、`tiers`。
- ✅ `catalogCapabilityConfig`（127-146）：见上；默认配置来自 `generation.DefaultModelCapabilityConfigForModel(protocolID, entry.ProviderModelKey)`（按协议+模型名的内置默认）。
- ✅ `prefixAppError`（148-155）：`*kernel.AppError` 且 Status < 500 时复制并给 Message 加「<DisplayName>：」前缀；5xx 不动。
- ✅ `InstallProviderCatalogRaw`（157-163）：调 `installProviderCatalog` 后 `json.Marshal` 返回 raw。
- ✅ 价格单位：`PriceFor` 输出 `int64` 售价（微积分）；markup 为基点（`MarkupBasisPoints` 把百分比转基点）。成本与售价都由目录定价计算，管理员只选模型和 markup。

## 3. 连接（谁用它 / 它用什么）

- 上游：`catalog_application_0.go:148,152`（`installCatalogProvider` → `buildCatalogSelection` → `buildCatalogChannelModel`）；`InstallProviderCatalogRaw`（cmd 适配器）。
- 下游：`providercatalog.PriceFor / NormalizeChannelModelTags / Model / ModelCapabilityConfig`、`generation.DefaultModelCapabilityConfigForModel / ModelCapabilityConfig / VideoCapabilityConfig`、`runtime.ApplyChannelModelPriceTierSummaryRaw / NormalizeCapabilityRaw / NormalizeChannelModelPriceTiersRaw / ValidateChannelModelTierCapabilitiesRaw`（`runtime_exports.go`）、`runtime.PublicChannel`（上游使用）、`store.NextPrefixedID`。
- 02 边：`channeladmin → providercatalog`（目录定价）、`channeladmin → generation`（默认能力配置）。

## 4. 反思（旧实现的反面教材或可复用内核）

- 病灶：这一整套「目录成本 → markup → 售价」逻辑只在服务商目录接入时用，却放在 channeladmin 并与 runtime 的 Raw 桥、snapshot 编解码层层往返（`ApplyChannelModelPriceTierSummaryRaw` 要包一个 `modelSnapshot` 再解回）；绿地若做目录接入应把「成本/售价换算」做成纯函数（pricingtier/internal）并由 `providercatalog` 提供定价输入。
- 病灶：目录模型**默认启用**（`Enabled: true`）且自动按 markup 定价，绕过管理员逐模型定价确认；参考视频价/TokenPriceRules 未从目录填充（若目录有这些字段会丢失）——❓ 与旧 `runtime_tiers` 的参考视频成对校验结合，若 `ReferenceVideoBilling` 开了但目录没给参考视频价会保存失败。
- 病灶：`catalogCapabilityConfig` 用协议默认值补齐能力配置（`DefaultModelCapabilityConfigForModel`）——默认能力可能与真实模型不符，靠后续管理员编辑；绿地不沿用「自动启用 + 默认能力」的弱校验。
- 可复用内核：markup 基点整数；目录能力配置优先/默认兜底；能力/价档必须走同一套 `pricingtier` 校验；标签与 ChannelLabel 边界；`PriceConfigured=true`；成本与售价分列。

## 5. 绿地重写落点（What if rewriting）

- 落点：**W1 不做**。若未来做服务商目录接入：`providercatalog` 拥有目录与成本价；`channeladmin/pricingtier/internal` 提供 `PriceFor(cost, markupBps)` 与档位规范化纯函数；`Admin` 用例落库；不经过 Raw 桥与 `modelSnapshot`。
- 必须保留（若恢复）：markup 基点整数、成本/售价分列、能力/档位校验、标签/展示名边界、价格摘要回填。
- 必须改变：不自动启用未经管理员确认的模型；默认能力配置需显式确认；支持参考视频价/TokenRules（若目录提供）；去 raw/snapshot 往返。
- 最小测试点（若恢复）：markup 0%/10%/负值/超大；目录带/不带能力配置；档位能力不匹配拒绝；参考视频成对校验；汇总价格 = 默认档。

## 6. 证据

- `backend/internal/channeladmin/catalog_application_1.go:14-68` — 目录模型构建与摘要回填。
- `backend/internal/channeladmin/catalog_application_1.go:70-125` — 成本/售价换算、能力规范化、档位校验。
- `backend/internal/channeladmin/catalog_application_1.go:127-146` — 能力配置默认兜底。
- `backend/internal/channeladmin/catalog_application_1.go:148-163` — 错误前缀与 raw 导出。
- `backend/internal/channeladmin/catalog_application_0.go:148-153` — 调用点。
- `backend/internal/channeladmin/runtime_exports.go:21-50` — raw 桥实现。
