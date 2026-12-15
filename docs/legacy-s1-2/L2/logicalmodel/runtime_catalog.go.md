# `runtime_catalog.go`

> 域：logicalmodel · 角色：系统渠道目录读模型、渠道模型脱敏投影与分组定价 · 迁移判断：保留并重写 · 代码量：约 233 行

## 1. 角色（承担什么）
构建面向用户的“系统渠道模型目录”：只列启用系统渠道、按分组可见性过滤；对每个渠道模型做能力归一、价格档校验、展示价/可用性投影、分组倍率换算；隐藏渠道真实名称；单模型损坏只隔离该模型；附加 7 天可用性指标（additive）。也是旧下发给 Agent 的 model catalog 组装点。

## 2. 业务逻辑（可验证的事实）
- ✅ `modelCatalog`（`runtime_catalog.go:15-32`）：响应初始化 `Models: []`、`Channels: []`（空目录也返回 `[]` 而非 nil）；`Source="system"`；`publicSystemChannelCatalog`；可用性查询失败只 `slog.Warn`，不影响目录（历史指标是 additive）。
- ✅ `publicSystemChannelCatalog`（`:34-69`）：`access==nil` → Unauthorized；取 `CreditPolicy`；`SystemChannels(true)` 后过滤 `channel.Enabled && access.allowsChannel(channel.ID)`；取该渠道启用模型（`ChannelModels(channel.ID,false)`）；只有非空模型才输出渠道；**渠道 `Name/DisplayName` 强制为空**（系统渠道真实名称是内部部署信息，不得泄漏给普通用户）；`ID/SortOrder` 保留。
- ✅ `sanitizeChannelModel`（`:71-155`）：
  - 先归一能力配置（`normalizedChannelModelCapability`）；
  - 价格档只发布 `tier.Enabled && tier.PriceConfigured && billing.ValidatePriceTierPrice(&tier, capability, protocol)` 的档；图片模型若有 `ImageParameters`，档 selector 需通过 `ValidateImageParameterPriceSelector`；
  - 视频且 `ReferenceVideoBilling` 时附加参考视频单价/输出 token 单价；
  - `PricingMode/DisplayPrice/PriceLabel` 用**公开有效档位**计算（`computeChannelModelPriceDisplay`），不回退旧标量价；`Available = len(publicTiers) > 0`；
  - 能力配置转 `CapabilityConfig` map、`CapabilitySpec`、`DefaultOptions`（`channelModelDefaultOptions`）；
  - 输出字段：ID、ModelKey、ChannelLabel（`ChannelLabel || ProviderModelKey || ModelKey`）、`ExplicitChannelLabel`（`json:"-"`，仅在 state 中保留）、Tags/Description/DisplayName/SortOrder/Icon/Capability/Protocol/`TextWire(...)`/CapabilityConfig/CapabilitySpec/DefaultOptions/PriceTiers/PricingMode/DisplayPrice/PriceLabel/Available/ReferenceVideoBilling。
- ✅ `publicModelsForChannel`（`:206-241`）：逐模型跳过未启用；带 intent 时：能力匹配失败/错误 → 跳过（每模型 10 分钟去重 warn）；`sanitizeChannelModel` → `applyGroupCatalogPricing`；任一步失败 → 跳过并节流 warn；返回成功投影。读路径隔离损坏模型，写路径仍 fail-closed（注释 `:206-207,214-215`）。
- ✅ `applyGroupCatalogPricing`（`runtime_catalog_pricing.go:8-50`）：对每条公开档，构造临时 tier 调 `groupTierPricesWithPolicy`（分组倍率 + 货币换算 + 模型覆盖 + 全局策略）；把 `Unit/Input/Output/Cached/CacheWrite` 用 `effectiveCatalogPrice(..., pricing.MultiplierBPS)` 重算；参考视频单价与输出 token 同法重算；`TokenPriceRules` 逐条重算；最后用新档重新 `computeChannelModelPriceDisplay`。
- ✅ `publicTokenPriceRules`（`runtime_catalog_pricing.go:52-67`）：仅 `capability=="text" && billingMode=="token" && TokenPriceRulesEnabled`；只暴露 `Enabled` 规则，复制 `Weekdays`；空规则返回 nil。
- ✅ `channelModelMatchesIntent`（`:169-189`）：能力都能归一且不等 → false；audio 直接 true；否则归一能力配置→spec→`MatchCapability`。`ecommerceChannelModelMatchesIntent`（`:157-167`）构造 text(+可选 image) 意图，属于电商遗留，🛠️ 随 `ecommerce` 退役（PR13 distilled/04 §三.1）。

## 3. 连接（谁用它 / 它用什么）
- 上游：`runtime_exports.go:108-129,154-160`（`ModelCatalogForUserRaw/PublicLogicalModelsForUserRaw/PublicSystemLogicalModelsRaw`）；`runtime_state_wire.go:126-143`（`ModelCatalogStateRaw`）；Agent/drama 经旧 raw 端口读。
- 下游：`StorePort`（系统渠道/渠道模型/渠道模型列表）、`Access`（可见性/定价）、`CreditPolicy`、`billing`（价格校验/分组价格）、`generation`（能力归一/规格/默认值）、`logging`（节流告警）、`providercatalog` 响应类型（`runtime.go:213-235`）。
- 跨域边：渠道模型/价格档属于 `channeladmin`；绿地的 `/api/models` 投影应通过 `channeladmin/api.Directory` 取渠道事实，`logicalmodel/catalog` 负责组合与分组可见性/定价投影，`surface/http` 输出；`api_call_logs` 指标不归 logicalmodel。

## 4. 反思（旧实现的反面教材或可复用内核）
- 可复用内核：渠道名脱敏；有效档位与展示价/可用性同源；只发布通过能力与价格校验的档；单模型损坏隔离且节流告警；空目录返回空数组；分组定价覆盖所有价格字段（含参考视频与 TokenPriceRules）。
- 反面 1：一个“目录读模型”同时读渠道、渠道模型、价格档、能力配置、分组策略、API 调用日志（可用性）→ 横跨 `channeladmin`/`group`/`billing`/`analytics` 五域，绿地必须拆 owner；`logicalmodel` 不应查询 `api_call_logs`。
- 反面 2：`TextWire(cm.Capability, cm.Protocol)` 是供应商/协议投影，channel 域应提供，不属于逻辑目录；`providercatalog` 类型别名让 logicalmodel 依赖上游目录包。
- 反面 3：`Available = len(publicTiers)>0` 与逻辑模型 `Available`（覆盖+健康）同名不同义；绿地 API 字段应改名/文档化（如 `PriceConfigured`）。
- 反面 4：`logging.Every` 进程内节流（`runtime_catalog.go:219`）属于旧 logging 设施；G4/G5 禁 `log.`，告警应经注入 logger/观测端口或 surface。
- 反面 5：`sanitizeChannelModel` 内部再算 `CapabilitySpec` 与默认值，与 `catalog.go`/`source.go` 重复；渠道事实应由 channeladmin 归一后提供。

## 5. 绿地重写落点（What if rewriting）
- 落点：`capability/logicalmodel/surface/http` 的 `/api/models` 读投影 + `catalog/internal` 的“分组可见性 + 价格投影 + 渠道名脱敏”；渠道/价格档/能力事实来自 `channeladmin/api.Directory`（类型化 `ChannelSnapshot`/`PriceTier`）；分组定价用 `group` 快照 + `billing` 定价 api；可用性指标若保留，由 `channeladmin/calllog` 读模型提供并标注 additive。
- 要保留的语义：启用渠道+分组过滤；名称脱敏；有效档校验；展示价同源；分组倍率全字段重算；单模型隔离；空数组；TokenPriceRules 仅启用规则。
- 必须改变的做法：不读 `api_call_logs`；不别名 `providercatalog` 类型；不做进程内节流日志；不重复计算 CapabilitySpec（由 channeladmin 归一）。
- 最小测试点：禁用渠道/分组无权隐藏；渠道名不泄漏；无效价格档不展示且 `Available=false`；分组倍率后展示价变化；参考视频与 TokenPriceRules 倍率；单模型损坏不拖垮列表；空目录 `[]`。

## 6. 证据
- `backend/internal/logicalmodel/runtime_catalog.go:15-69` — 目录组装与渠道名脱敏。
- `backend/internal/logicalmodel/runtime_catalog.go:71-155` — 渠道模型脱敏/价格档/展示价/Available。
- `backend/internal/logicalmodel/runtime_catalog.go:206-241` — 单模型隔离与分组定价调用。
- `backend/internal/logicalmodel/runtime_catalog_pricing.go:8-67` — 分组定价覆盖与 TokenPriceRules。
- `backend/internal/logicalmodel/runtime_catalog.go:157-167` — ecommerce 遗留入口（🛠️ 退役）。
