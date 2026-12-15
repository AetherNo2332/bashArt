# `runtime_quote.go`

> 域：logicalmodel · 角色：渠道/逻辑模型报价用例编排 · 迁移判断：收敛合并 · 代码量：约 137 行

## 1. 角色（承担什么）
旧报价 API 的用例编排：渠道模型报价（`prepareChannelModelQuote/quoteChannelModel`）与逻辑模型报价（`quoteLogicalModel`）。负责校验意图、取用户访问上下文、必要时走系统渠道选择解析、能力校验、token 估算、按 pricePolicy 选择渠道价或统一价、返回 `LogicalModelQuote`。金额与订单仍由 `quote.go`/`billing` 承担。

## 2. 业务逻辑（可验证的事实）
- ✅ 渠道报价（`runtime_quote.go:12-56`）：`ChannelID`/`ModelKey` 去空白后必须非空（否则 `InvalidModelSelection`“报价必须指定系统渠道和模型”）；`ValidateQuoteIntent`；取 `UserAccess`；`QuoteInput(intent, modelKey)` 构造 `{mode, config}` 再补 `channelId`；`resolveSystemChannelModelSelection(access, input, "canvas_"+capability, operation)`；`validateTaskCapability`（能力参数错误 → 转 `kernel.NewModelError` 带 field/issue/message）；`SyncResolvedCapabilityOptions`；`billing.EstimateTaskBillingTokens`；`IntentFromTaskInput`；`newBillingOrderWithPriceTier(..., idempotencyKey="quote", scene="model_quote", ...)`；`QuoteFromOrder("", order, estimate)`。
- ✅ 逻辑模型报价（`:58-121`）：`ValidateQuoteIntent` → `UserAccess` → `resolveLogicalModel(access, id, intent)`（分组可见性、能力匹配、最高优先级、加权、价格档）→ capability 归一非空 → 合并默认值 → 构造 `QuoteInput` 并覆盖 `providerModelKey`（tier 优于 channel model）；数量：非 video/audio 恒 1，video/audio 用 `RequestedBillingQuantity`；`EstimateTaskBillingTokens`；
  - `channel` 策略：用选中价格档 ID 调 `newBillingOrderWithPriceTier`（`QuoteChannel`）→ `QuoteFromOrder(logicalModelID, ...)`（含参考视频/视频 token 估算）；
  - `unified` 策略：`access.pricing(credits, logicalModel.Code)` 取分组倍率；`BillingAmount(logicalModel, channelModel, capability, quantity, estimate, multiplier)` 得金额；返回 `LogicalModelQuote{BillingMode, Quantity, Amount, Estimated=mode=="token"}`；token+video 附 `tokenEstimate.Video`。
  - 其他 pricePolicy → “当前模型价格策略无效”。
- ✅ 报价**不落库**：幂等键固定 `"quote"`，仓旧实现仍调用 `newBillingOrderWithPriceTier` 但未调用 Reserve（只是构造报价订单对象），`QuoteFromOrder` 只是投影；绿地应确保 Quoter 无副作用。
- 说明：`prepareChannelModelQuote` 会做渠道选择解析（`ResolveSelection`）与任务能力校验，可能改写 config（补 providerModelKey/默认值）；`quoteLogicalModel` 也调 `ResolveIntent/MatchCapability` 选路，因此同一报价在不同时间线路变化时结果可能不同。

## 3. 连接（谁用它 / 它用什么）
- 上游：`runtime_exports.go:162-184`（`QuoteChannelModelRaw/QuoteLogicalModelRaw`）、`runtime_read_exports.go:11-21`（`PrepareChannelModelQuoteRaw`）；HTTP 报价路由、Agent 媒体/画布、`drama` 的成本预估（`drama/application_models.go:455-464` 经旧 port）。
- 下游：`resolveLogicalModel`、`resolveSystemChannelModelSelection`、`validateTaskCapability`、`billing.EstimateTaskBillingTokens`、`newBillingOrderWithPriceTier`、`BillingAmount`、`QuoteFromOrder`、`SyncResolvedCapabilityOptions`。
- 跨域边：绿地报价入口应归 `billing.Quoter`（PR13 §2.1 TSK-01：Preflight 用 `billing.Quoter` 报价与授权上限）；`logicalmodel` 提供 `Resolve`（价格事实），不再自建 `QuoteChannel/QuoteUnified` 订单对象与 raw 报价出口。

## 4. 反思（旧实现的反面教材或可复用内核）
- 可复用内核：报价必须复用与真实提交相同的解析链（分组可见性、能力校验、默认值、价格档/倍率、token 估算、参考视频估算）；渠道报价返回“解析后的 intent + quote”供画布继续提交；`Estimated` 对 token 为 true。
- 反面 1：报价与下单共享 `newBillingOrderWithPriceTier`/`QuoteChannel`，把“构造订单”当“计算报价”，边界模糊；绿地应由 `billing.Quoter.Quote` 纯计算，Reserve 只在提交事务里。
- 反面 2：报价路径依赖 `ResolveSelection`（旧 `task` 回调，`bootstrap/foundation_bootstrap.go:35-39`）——一次报价可能跨到 task application，形成 logicalmodel→selection→task 的环形调用；绿地应由调用方提供渠道/模型选择，不经 task。
- 反面 3：`quoteChannelModel` 与 `quoteLogicalModel` 两套逻辑、`Access` 闭包、`kernel` 错误与 HTTP 状态混用；报价错误文案中文散落。
- 反面 4：渠道报价的 `quote` 幂等键与 `quote` 场景是字符串魔法值；报价无副作用没有测试断言（若旧实现被误用为“预留”会重复扣费）。
- 删掉本文件业务不会消失？报价是核心能力，但实现应改为 `billing.Quoter` + `routing.Resolve`，本文件是旧编排壳。

## 5. 绿地重写落点（What if rewriting）
- 落点：`capability/billing`（Quoter：按 route 价格事实算 fixed/per_second/token 金额、参考视频回显、授权上限）；`capability/logicalmodel/routing`（`Resolve` 返回 revision/route/priceTier/price facts）；`capability/logicalmodel/module.go` 若需保留 `QuoteModel(ctx, principal, modelID, intent)` 作为便利入口，只做“Resolve + 调 billing.Quoter”的薄编排并返回 typed Quote。
- 要保留的语义：报价与提交同解析链；渠道/逻辑两种入口；token `Estimated`；非 video/audio 数量 1；默认值合并；`providerModelKey` tier 优先。
- 必须改变的做法：不构造 BillingOrder 作为报价；不通过 `ResolveSelection` 回调 task；不导出 Raw；错误 typed/由 surface 映射。
- 最小测试点：渠道报价与逻辑报价（channel/unified/token）；数量规则；分组倍率后金额；参考视频估算；报价不产生订单/预留；选路变化后报价按当前路由（与提交一致性由 `Preflight` 测试保证）。

## 6. 证据
- `backend/internal/logicalmodel/runtime_quote.go:12-56` — 渠道报价全流程。
- `backend/internal/logicalmodel/runtime_quote.go:58-121` — 逻辑模型报价全流程。
- `backend/internal/logicalmodel/quote.go:209-231,280-306` — 报价投影与数量。
- `backend/internal/logicalmodel/runtime_quote.go:43,93` — 用“构造订单”承载报价。
- `backend/cmd/server/bootstrap/foundation_bootstrap.go:35-40` — 报价依赖 `ResolveSelection` 回调 task。
- `PR13 docs/greenfield/04-slice2-w1bc-spec.md` §2.1 TSK-01 第 3 步 — Preflight 用 `billing.Quoter` 报价。
