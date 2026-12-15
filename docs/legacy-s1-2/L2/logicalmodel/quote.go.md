# `quote.go`

> 域：logicalmodel · 角色：报价公式、SKU 价格档匹配与图片分辨率归类 · 迁移判断：收敛合并 · 代码量：约 541 行

## 1. 角色（承担什么）
旧包最重的“钱”相关规则：报价入参校验、fixed/per_second/token 三种计费金额计算、参考视频用量回显、意图→SKU selector 推导、价格档选择、图片参数计价 selector 校验、图片像素→分辨率档位归类、展示价倍率。它横跨 `logicalmodel` 与 `billing` 的边界，是绿地必须拆分归属的文件。

## 2. 业务逻辑（可验证的事实）
- ✅ 报价入参（`quote.go:55-77`）：能力只能是 text/image/video/audio；`Inputs` 每个计数 `0..128`；`ReferenceVideoDurationsMs` 非空时数量必须等于 `Inputs["video"]`，每个时长 `(0, 3_600_000]` ms（1ms–1h）。
- ✅ 金额规则（`quote.go:81-128`）：
  - `fixed_request`：数量固定为 1；
  - `per_second`：仅 video/audio 且数量>0；
  - `token`：要求渠道模型能力等于请求能力且支持 token（旧实现 text/video 为支持）；video token 要求逻辑模型的 input/cached/cacheWrite 价格必须为 0（只按输出用量定价）；数量 = 输入 token + 输出 token。
  - `CreditAmount`（`quote.go:130-146`）：`unit < 0 || quantity <= 0 || multiplierBPS <= 0` 报错；先做乘法溢出检查，再算 `(base*multiplierBPS + 9_999) / 10_000`（BPS 向上取整），金额不得为负。
  - `TokenEstimateAmount`（`quote.go:148-166`）：输入价取 `max(inputPrice, cacheWritePrice)`；输出价独立；`estimate.OutputTokens <= 0` 视为无效；溢出返回“Token 计费金额溢出”。
- ✅ 参考视频回显（`quote.go:168-231`）：`per_second` 下计费秒数=`(order.ReferenceVideoMillis+999)/1000`，生成秒数=`order.Quantity-计费秒数`；`token` 下参考秒数取 `estimate.Video.ReferenceSeconds`，生成秒数取 `estimate.Video.OutputSeconds`；token 报价默认 `Estimated=true`；若订单未计参考视频，则从视频估算中去掉参考部分。
- ✅ 意图→selector（`quote.go:386-453`）：
  - video：默认操作由输入推导：有视频→`video_to_video`，有图→`image_to_video`，`enhance` 例外保留；追加 `imageCount`、非 `*` 的 `vquality`、正数 `videoSeconds`、`videoGenerateAudio=true/false`、`fpsBand∈{le30,le60,le120}`；
  - image：`operation=DeriveImageOperation(imageCount)`；质量/分辨率互推，`1.5k` 特别处理，`auto/any` 删除 quality；非 auto 的 size 归一化后加入 selector。
- ✅ 价格档选择（`quote.go:321-347,349-371`）：只考虑 `Enabled && PriceConfigured`；图片模型若声明 `ImageParameters`，档 selector 必须通过 `ValidateImageParameterPriceSelector`，并按声明参数重新构造 requested selector；`MatchSKUSelector` 命中键数最高者胜出（首见最高分保留）；`HasCompatiblePriceTier` 用较宽松的兼容判定（tier 每键若请求提供则必须相等）。
- ✅ 图片分辨率档（`quote.go:455-505`）：Seedream 1.5k 的 8 个固定尺寸映射 `1.5k`；否则按像素：`≤2,000,000→1k`、`≤5,000,000→2k`、`≤8,294,400→4k`，更大→空；尺寸字符串必须 `WxH`、正数、`width*height` 不溢出 `1<<32`。
- ✅ 图片参数计价 selector（`quote.go:516-560`）：只允许 `operation` 与 `Pricing=true` 且启用的参数；operation 仅 `text_to_image/image_to_image/""/*`；值必须 `Accepts`，并规范成 canonical；未知参数/越界报错（中文）。
- ✅ `RequestedBillingQuantity`（`quote.go:280-306`）：audio 取 `config.audioSeconds`，缺省 1；video 取 `videoSeconds`，非正整数→0；其他能力恒 1。
- ✅ `SupportsTokenBilling` 仅 `text|video`；`HasActivePriceTier` 任一 `Enabled && PriceConfigured`；`NormalizeTierResolution`：空/`*`/`any` → `*`，否则归一并小写。

## 3. 连接（谁用它 / 它用什么）
- 上游：`runtime_quote.go`、`runtime_billing_orders.go`、`runtime_router.go`、`catalog.go`、`source.go`、`runtime_selection.go`。
- 下游：`billing`（`CreditAmount`/`QuoteChannel`/`QuoteUnified`/`EstimateTaskBillingTokens`/`TokenEstimateWithoutReferences`）、`kernel.TokenBillingAmount`、`generation`（规范化/派生操作）、`model`（价格档/订单）、`protocol.ImageParameter`。
- 跨域边：`billing.Quoter` 是绿地的金额与订单边界；`logicalmodel` 只应提供“选中哪个价格档 + 单价/计费方式”的**价格事实**。本文件与 `runtime_billing_orders.go` 重复了 billing 的公式，是拆分重点。

## 4. 反思（旧实现的反面教材或可复用内核）
- 可复用内核：SKU selector 的推导、1.5k 兼容、像素→分辨率归类、图片参数计价白名单、BPS 向上取整；这些是线上打磨过的业务精度。
- 反面 1：金额公式在 `logicalmodel` 和 `billing` 各有一份（`CreditAmount` vs `billing.CreditAmount`；`EffectiveCatalogPrice` vs `billing` 倍率），极易漂移。绿地应只保留 `billing.Quoter/pricing` 一份实现。
- 反面 2：`EffectiveCatalogPrice` 吞掉计费错误返回原价（`quote.go:562-571`）；`CreditAmount` 错误用裸 `errors.New`，不是稳定哨兵。
- 反面 3：`quote.go` 与 `catalog.go` 都实现 SKU/分辨率规则，`quote.go` 与 `billing` 都实现金额；删除测试：删掉 `quote.go` 的金额部分，`billing` 仍可计算——所以它是重复实现，不是唯一不变量。
- 反面 4：依赖 `billing`、`generation`、`protocol` 的具体包而非接口，`logicalmodel` 变成“什么都懂”的层。

## 5. 绿地重写落点（What if rewriting）
- 落点拆分：
  - `capability/logicalmodel/routing/internal`：`SKUSelectorForIntent`、`PriceTierForIntent`、图片参数计价 selector 校验、分辨率归类、`HasActivePriceTier`（价格档匹配是选路不变量）；
  - `capability/billing`（`pricing`/Quoter）：fixed/per_second/token 金额、BPS 向上取整、token 估算、参考视频回显——由 `billing.Quoter` 对外；
  - `capability/logicalmodel/catalog`：展示价与倍率投影，不再自己算应付金额。
- 必须保留：`2.5%` 之外的这些精确规则——`(0,1h]` 参考视频、`0..128` 素材、`1.5k` 映射、像素阈值、图片参数只允许 Pricing 参数、`max(input,cacheWrite)`、token output>0。
- 必须改变：删除重复金额函数与裸错误；报价接口改经 `billing.Quoter`，`logicalmodel` api 只返回 `ResolvedRoute`（含 tier id/单价）。
- 最小测试点：三种计费模式金额与溢出；参考视频秒数向上取整；1.5k 匹配；像素边界 2,000,000/5,000,000/8,294,400；图片参数 selector 拒绝未知/禁用参数；auto/any 处理。

## 6. 证据
- `backend/internal/logicalmodel/quote.go:55-166` — 入参校验、金额与 token 公式。
- `backend/internal/logicalmodel/quote.go:168-231` — 参考视频回显。
- `backend/internal/logicalmodel/quote.go:280-306,321-371` — 数量、价格档匹配。
- `backend/internal/logicalmodel/quote.go:386-505` — intent selector 与分辨率归类。
- `backend/internal/logicalmodel/quote.go:516-571` — 图片参数 selector、倍率与错误吞掉。
- `backend/internal/logicalmodel/runtime_billing_orders.go:89-136` — 订单层再次拼装金额（重复边界）。
