# `runtime_catalog_pricing.go`

> 域：logicalmodel · 角色：目录价格的分组倍率/货币换算与展示价 · 迁移判断：保留并重写 · 代码量：约 100 行

## 1. 角色（承担什么）
把公开渠道价格档按当前用户分组的定价因子做换算并重算展示价：单位价、Token 四价、参考视频单价、Token 时段规则全部乘分组倍率；货币（USD/CNY）通过 `billing.TierPricesWithPolicy` 的货币换算系数转成微积分；最后用换算后的档位重算 `PricingMode/DisplayPrice/PriceLabel`。

## 2. 业务逻辑（可验证的事实）
- ✅ `applyGroupCatalogPricing`（`runtime_catalog_pricing.go:8-50`）：对 `publicModel.PriceTiers` 每档：
  - 用公开档的五项价格构造 `ChannelModelPriceTier`，调 `groupTierPricesWithPolicy(policy, access, cm, tier, cm.ModelKey)`；
  - `prices = billing.TierPricesWithPolicy` 输出（Unit/Input/Output/Cached/CacheWrite），再用 `effectiveCatalogPrice(price, pricing.MultiplierBPS)` 乘倍率；
  - 参考视频：`ReferenceVideoUnitPriceMicrocredits` 与 `ReferenceVideoOutputTokenPriceMicrocredits` 走同一分组换算函数（以 Unit/Output 两个槽位）；再乘倍率写回；
  - `TokenPriceRules` 每条规则的四个 token 价同法换算、乘倍率；
  - 全部完成后重算 `computeChannelModelPriceDisplay(cm, publicModel.PriceTiers)`。
- ✅ `effectiveCatalogPrice`（`:69-78`）：`price<=0` 原样；`billing.CreditAmount(price,1,multiplierBPS)` 出错则**返回原价**（吞错，❓价格可能被低估）。
- ✅ `computeChannelModelPriceDisplay`（`:80-93`）：0 档 → `("provider",nil,"未配置")`；1 档且 `getChannelTierDisplayPrice>0` → `("provider",&price,"")`；否则 `("provider",nil,"按渠道规格计费")`。
- ✅ `getChannelTierDisplayPrice`（`:95-106`）：fixed_request/per_second → `UnitPriceMicrocredits`；token → Output 若>0，其次 Input 若>0，否则 0。
- ✅ `publicTokenPriceRules`（`:52-67`）：只对 text + token + 启用规则开关；只返回 `Enabled` 的规则（复制 Weekdays）；没有启用规则 → nil。

## 3. 连接（谁用它 / 它用什么）
- 上游：`runtime_catalog.go:228-231`（`publicModelsForChannel` 在 sanitize 之后调用）。
- 下游：`billing`（`TierPricesWithPolicy`/`CreditAmount`/`CreditPolicy`/`Pricing`）、`model`（价格档/TokenPriceRule）、`group` 的 `Access.Pricing`（旧 `Access` 闭包）。
- 跨域边：定价因子的 owner 是 `billing`（`GroupPricing`、`CombineMultiplierBPS`）与 `group`；`logicalmodel/catalog` 只做展示投影；绿地展示价换算应调用 `billing` 的定价 api，而不是再实现一份 `effectiveCatalogPrice`。

## 4. 反思（旧实现的反面教材或可复用内核）
- 可复用内核：**展示价必须与对应分组/货币一致**；参考视频价与 TokenPriceRules 也要同步换算（容易漏）；用换算后的档位重算展示价，避免“标价未打折、实扣打折”。
- 反面 1：`effectiveCatalogPrice` 与 `quote.go:562-571` 完全重复，且都吞掉 `CreditAmount` 错误返回原价；绿地应让 `billing` 提供唯一 `ConvertPrice`/`EffectivePrice`，错误显式。
- 反面 2：`billing.TierPricesWithPolicy` 已经产出 `prices`（可能已含倍率），这里又乘一次 `pricing.MultiplierBPS`。需确认 `prices.Unit` 是“原始/换算后未乘倍率”的语义，否则会双乘——这是 ❓ 必须核对的高风险点（旧测试 `groups_snapshot_test.go` 只覆盖 selection legacy pricing）。绿地把“货币换算”和“倍率应用”拆成两个显式步骤并测试。
- 反面 3：`computeChannelModelPriceDisplay(cm, ...)` 的 `cm` 参数未使用（仅签名占位），代码噪声。
- 反面 4：多档时只能显示“按渠道规格计费”，前端需要自己从 `PriceTiers` 选；展示策略是产品口径，应保留但文档化。

## 5. 绿地重写落点（What if rewriting）
- 落点：`capability/logicalmodel/catalog/internal/display.go`（展示价/标签/单档判定，纯函数）+ 调用 `billing` 的 `Quoter`/定价 api 做分组与货币换算；`group` 提供分组倍率/货币因子。
- 要保留的语义：所有价格字段（含参考视频、TokenPriceRules）都按同倍率换算；0/1/多档展示文案；token 展示价取 output 优先 input；空规则 nil。
- 必须改变的做法：不复制 `effectiveCatalogPrice`；不吞错误；明确换算一次还是两次；`TokenPriceRules` 只发布启用项。
- 最小测试点：credits 分组倍率后各字段变化；USD/CNY 换算；参考视频价/Token 规则同步；0/1/多档展示文案；`CreditAmount` 溢出时显式错误或标记不可用。

## 6. 证据
- `backend/internal/logicalmodel/runtime_catalog_pricing.go:8-50` — 分组定价应用与展示价重算。
- `backend/internal/logicalmodel/runtime_catalog_pricing.go:52-106` — 规则过滤、倍率函数、展示价。
- `backend/internal/logicalmodel/quote.go:562-571` — 重复的 `EffectiveCatalogPrice`（同样吞错）。
- `backend/internal/logicalmodel/groups_read.go:257-275` — `GroupAccess.Pricing` 与 `billing.GroupPricing`（另一条定价路径）。
- `backend/internal/logicalmodel/runtime_catalog.go:104-111,228-231` — 调用点与“展示价同源”注释。
