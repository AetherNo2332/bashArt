# `runtime_tiers.go`

> 域：channeladmin · 角色：渠道模型价格档的规范化、能力校验、摘要回填（价格内核） · 迁移判断：保留并重写 · 代码量：约 354 行

## 1. 角色（承担什么）

渠道模型「价格档（`channel_model_price_tiers`）」的业务内核：把管理端提交的 `priceTiers` 规范化为按 `SelectorKey` 唯一的档位，校验计费方式、价格非负、Token 分时/上下文规则（≤48 条）、档位与模型能力（图片参数/分辨率/质量、视频分辨率/时长）匹配、参考视频计费必须成对配置，并把档位摘要回填到模型标量价格。属于「纯策略/不变量」层，但方法是 `*Runtime` 的，依赖 `ports.Pricing` 与本域 repo。

## 2. 业务逻辑（可验证的事实）

- ✅ **缺省档**：`PriceTiers` 为空等价于一个默认档（`Resolution="*"`、`VideoSeconds=0`、`BillingMode` 取模型标量、价格取模型标量字段、`Enabled=true`）——兼容旧管理 API（99-111）。
- ✅ **档位唯一性**：每个档经 `model.CanonicalSKUSelector(selector)` 得到 `SelectorKey`，同批 `seen[key]` 重复即 400「同一个操作和规格组合只能配置一个价格档」（123-130）；`SelectorJSON` 与 `SelectorKey` 同值存储（150-152）。
- ✅ **计费方式**：缺省 `fixed_request`；只允许 `fixed_request | per_second | token`（244-246）；`per_second` 仅 `video|audio`；`token` 仅 `text|video`（`supportsTokenBilling`，95-97、247-252）；全部价格字段必须 `>= 0`（253-257）；非 `video` 不得配置任何参考视频价格（含 `CostPricing` 里的字段）（258-261）；`token` 档走 `ValidateTokenPrices(capability, …)`，非 token 档用空 capability 再校验一次（262-265）。
- ✅ **Token 分时与上下文规则**（176-238）：规则只对 `text` + `token` 有意义；提交非空规则但非 `text`/`token` 直接 400；最多 `model.MaxTokenPriceRules = 48` 条（`model/token_price_rules.go:16`）；`weekdays` 只允许 1–7、去重并升序、至少一天；`Start` 只允许 `00:00–23:59`、`End` 只允许 `00:01–24:00`、且 `start < end`（跨零点必须拆两条）；`MinInputTokens`/`MaxInputTokens >= 0`，`Max > 0` 时必须 `Max > Min`；规则内逐项校验 Token 价格；规范化后再编码回 `HH:MM`。`TokenPriceRulesEnabled=true` 但无规则 → 400；最终落库的 `TokenPriceRulesEnabled = input.Enabled && len(rules) > 0`（162）。
- ✅ **选择器规范化**（见 `runtime_tier_selector.go`）：`operation` 小写；`quality|imageResolution|size` 小写并把 `auto|any → *`；错拼 `resoluton` 归一为 `imageResolution`；`vquality` 走分辨率别名归一；`resolution` 小写；`videoSeconds`/`imageCount` 必须非负整数（`0` 丢弃）；`videoGenerateAudio` 仅视频、`true|false|*`（`*` 丢弃）；`fpsBand` 仅视频、`le30|le60|le120|*`（`*` 丢弃）；未知字段仅 `image` 允许（走参数选择器）；字段值去空白、同名不同值报错；非视频不得写 `Resolution`/`VideoSeconds`；capability 白名单：`quality|size` 仅 image、`vquality` 仅 video、`resolution` 仅 image、`videoSeconds` 仅 video、`imageCount` 仅 video。
- ✅ **档位能力校验**（15-84、337-354）：`image` 走参数选择器校验（`Pricing.ValidateImagePriceSelector`）或旧分辨率/质量字段（分辨率必须在 `image.Resolution.Values`；`quality` 在支持的枚举内，旧协议下按分辨率值兜底）；`video` 档分辨率必须属于 `config.Video.Resolutions` **或** `FixedScreenSpec.Resolutions`（保留预设价格，任务只按所选值）；时长 `>0` 时：`Duration.Selection=="enum"` 必须属于 `Duration.Values`，`"range"` 必须在 `[Min,Max]` 且满足 `Step`；能力配置无效/缺失直接 400（图片/视频各自文案）。
- ✅ **摘要回填**（`applyChannelModelPriceTierSummary`，277-304）：先清空 `PriceConfigured=false`、`BillingMode="fixed_request"`、五项价格=0；遍历档位，任一「启用且 `PriceConfigured`」→ 模型 `PriceConfigured=true`；摘要档取「第一个 `Resolution=="*" && VideoSeconds==0` 的档」，否则第一个档；把摘要档的 `BillingMode` 与 `Unit/Input/Output/Cached/CacheWrite` 五个售价复制到模型（**不回填参考视频价与成本**）。倍率/微积分单位：所有价格字段为 `int64` **微积分**，1 积分 = 1,000,000 微积分。
- ✅ **参考视频计费**（`applyReferenceVideoBilling` 在 `runtime_capability.go:40-48`；`validateReferenceVideoTierPrices` 306-335）：非视频强制 `false`；开启后，对每个「启用且 `PriceConfigured`」的档：`per_second` 且 `UnitPrice>0` 必须 `ReferenceVideoUnitPrice>0`；`token` 且 `Output>0` 必须 `ReferenceVideoOutputTokenPrice>0`；`cost.Configured` 时成本价同样成对校验（`Cost.Unit/Output` 对 `Cost.ReferenceVideo*`），否则 400（防止挂参考视频的请求按 0 结算/0 成本）。
- ✅ **只失效目录**：`syncLogicalModelsFromChannelModel` 已退化为仅 `invalidateRouteCatalog()`，注释明确「保存渠道模型绝不能自动创建、覆盖或删除前台模型及其线路配置」（88-93）。这是旧仓已经修正过的边界，绿地必须沿用：**渠道模型 ≠ 前台逻辑模型**。
- ✅ 分辨率别名归一：空白/`*`/`any` → `*`；否则经 `generation.NormalizeModelRequestOption("vquality", value)` 后小写（268-275）。

## 3. 连接（谁用它 / 它用什么）

- 上游：`models.go` 保存模型（`deps.NormalizePriceTiers` / `ApplyPriceTierSummary` / `ValidateTierCapabilities` / `ApplyReferenceVideoBilling`）、`runtime_model_probe.go`、`runtime_protocol_batch.go`、`runtime_projection.go`、`catalog_application_1.go`、`runtime_exports.go`。
- 下游：`model.CanonicalSKUSelector`、`model.ParseTokenPriceClock`、`model.MaxTokenPriceRules`、`PricingValidationPort`（由 `adapters.PricingValidator` 委托给 `billing.Validate*` 与 `logicalmodel.ValidateImageParameterPriceSelector`）、`protocol.ImageParameter`、`generation.ModelCapabilityConfig`、`repo.NextPrefixedID("PTIER")`。
- 02 边：`channeladmin → billing`（成本/Token 价格校验规则）、`channeladmin → logicalmodel`（图片参数选择器校验）在旧仓是运行时函数委托；绿地这些纯校验应归 `pricingtier` 自己或由 `assembly` 注入纯接口，不应反向 import 上层域。

## 4. 反思（旧实现的反面教材或可复用内核）

- 病灶：价格规则本应是 `pricingtier/internal` 的纯函数，却散在 `Runtime` 方法里并依赖 `s.ports.Pricing`、`s.repo.NextPrefixedID`（142）、`s.invalidateRouteCatalog()`（148 经调用方），导致纯规则必须装配整个 runtime 才能测。绿地必须把「校验/归一/摘要」与「取 ID/落库/失效目录」分开。
- 病灶：`validateChannelModelTierPricing` 对非 token 档也用空 capability 调 `ValidateTokenPrices`（265）——规则含义不清（是否校验历史字段），保留前需确认 ❓。
- 病灶：`PriceTier` 同时存 `Selector` map、`SelectorJSON` 字符串、`SelectorKey` 字符串、`Resolution`/`VideoSeconds` 派生列，多处可漂移（`runtime_tiers.go:147-155`、`runtime_projection.go`、`transfer.go`）；绿地以 `selector_json`/`selector_key` 为唯一真相，派生列只做查询索引并在写时由同一函数生成。
- 病灶：`PriceConfigured` 与 `Enabled` 两个布尔叠加（摘要、参考视频、重定价各自解释）易出错；绿地应把「档位可售状态」定义成明确的纯函数并在 api 文档写清。
- 可复用内核：`SelectorKey` 唯一；计费方式-能力矩阵；价格非负；Token 规则 48 条与时间/上下文边界；视频能力枚举/范围/步长；参考视频成对价格（含成本）；「成交按档、模型标量只是默认档摘要」；渠道模型保存不碰逻辑模型目录。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/channeladmin/pricingtier/internal/`（纯函数：`NormalizeSelector`、`CanonicalSelectorKey`、`ValidateTier`、`NormalizeTokenPriceRules`、`ApplySummary`、`ValidateReferenceVideo`），`pricingtier/pricingtier.go` 仅暴露 `New` 与少量门面方法；`store/` 负责 ID 与落库；`module.go` 负责编排与失效目录。
- 必须保留：上面全部数值边界与错误语义（48、1–7、00:00–24:00、start<end、1..100 调价上限在 reprice）；默认档；`per_second` 仅视频/音频；`token` 仅文本/视频；参考视频四项成对规则；`video FixedScreenSpec` 保留预设；摘要取 `*`/0 档。
- 必须改变：`PricingValidationPort` 的 billing/logicalmodel 回调改为 `pricingtier` 内纯校验（若必须沿用 billing 的公式口径，则把纯校验函数抽到 foundation 或 `billing/api` 的纯包，由 assembly 注入）；不复制 `Runtime` 壳。
- 最小测试点：同 selector 重复；空 tiers → 默认档；billing mode/能力不匹配；负价；参考视频缺价（售价与成本分别）；token 规则跨零点/空星期/48/49 条；视频 duration enum 与 range+step；摘要选档；`PriceConfigured` 汇总。

## 6. 证据

- `backend/internal/channeladmin/runtime_tiers.go:15-84` — 档位能力校验入口（视频/图片）。
- `backend/internal/channeladmin/runtime_tiers.go:88-97` — 只失效目录、Token 计费支持能力。
- `backend/internal/channeladmin/runtime_tiers.go:99-172` — 默认档、唯一键、档位组装。
- `backend/internal/channeladmin/runtime_tiers.go:176-238` — Token 分时/上下文规则校验。
- `backend/internal/channeladmin/runtime_tiers.go:240-266` — 计费方式/价格/参考视频字段约束。
- `backend/internal/channeladmin/runtime_tiers.go:277-335` — 摘要回填与参考视频成对价格。
- `backend/internal/channeladmin/runtime_tiers.go:337-354` — 视频档分辨率/时长校验。
- `backend/internal/model/token_price_rules.go:16` — `MaxTokenPriceRules = 48`。
