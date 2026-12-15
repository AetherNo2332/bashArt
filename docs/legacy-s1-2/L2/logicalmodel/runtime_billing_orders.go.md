# `runtime_billing_orders.go`

> 域：logicalmodel · 角色：任务账单构造、统一价/渠道价与代理/电商下单项 · 迁移判断：收敛合并 · 代码量：约 248 行

## 1. 角色（承担什么）
旧包把“任务对应账单”直接在这里创建：按 credits 功能开关、任务是否逻辑模型、pricePolicy 分派 channel/unified；代理计费预留；电商草稿；价格档选择与分组价格因子。它是 `logicalmodel` 与 `billing` 所有权重叠最严重的文件，绿地应把订单/金额/预留归 `billing`，这里只留“选哪个价格档”的规则。

## 2. 业务逻辑（可验证的事实）
- ✅ `taskBillingOrder`（`runtime_billing_orders.go:15-46`）：`FeatureEnabled("credits")` 关闭 → 返回 nil（不建单）；有 `LogicalModelID` → `newLogicalModelBillingOrder`；否则直连：从 `config.channelId`，缺失时由 `baseUrl` 反推系统渠道（`generation.SystemChannelIDFromBaseURL`）；无渠道 → nil；modelKey 去 `models/` 前缀；capability 取 mode 或任务类型；scene = `Operation` 优先，否则 `task.Type`；幂等键 `"task:"+taskID+":"+kernel.NewID()`；`newBillingOrderWithPriceTier`。
- ✅ 逻辑模型账单选择（`:48-79`）：`LogicalModel` 必须存在，且（enabled 或已归档）且 `ActiveRevisionID == task.LogicalModelRevisionID`，否则“所选模型计费配置已失效，请重新选择”；route 必须属于同 revision 且同 channel model，否则“所选模型供应线路已更新”；channel model 必须存在。结算用任务快照，不重新选路。
- ✅ `channel` 策略（`:89-99`）：按任务 config 的 `priceTierId`（可空，由 intent 选档）+ `RequestedBillingQuantity` + `EstimateTaskBilling` 构造渠道报价；**用户账单 `Model` 显示逻辑模型 code，渠道归属留在内部字段**（用户只看到前台模型）。
- ✅ `unified` 策略（`:101-137`）：
  - 要求 `access.requireChannel(channelModel.ChannelID)`（分组可见性）；
  - `access.pricing(credits, logicalModel.Code)` 取分组倍率（**注释：统一价以积分配置，只叠加分组倍率，不叠加全局积分策略倍率**）；
  - `BillingAmount(logicalModel, channelModel, capability, requested, estimate, multiplier)` 得金额/数量；
  - 取 revision 的 `Version` 写入 `RevisionVersion`；取对应 `CostTier`（渠道成本档，按 `priceTierId`/intent）；
  - `billing.QuoteUnified(UnifiedQuoteInput{...})` 构造账单（模型/渠道/定价/金额/用量/成本快照）。
- ✅ 渠道价构造（`:143-177`）：`ChannelModelByKey` 取渠道模型（不存在 → “当前模型暂时不可用，请重新选择”）；`channelModelPriceTierForBilling` 选档（无档 → “当前模型尚未配置所选规格的用户积分价格”）；`billing.QuoteChannel`；`Prices` 回调里再次 `access.requireChannel(channelID)` 并 `groupTierPrices`（`billing.TierPricesWithPolicy` + `CreditPolicy`）。
- ✅ 价格档选择（`:179-215`）：`priceTierID` 非空时只接受该 ID 且 `Enabled && PriceConfigured`；图片模型还须 selector 通过参数校验并 `MatchSKUSelector` 与 intent 一致，否则“价格档与实际图片参数不一致”；找不到返回 `(nil,nil)`（上层转“未配置…价格”）；空 ID 时 `PriceTierForIntent`。
- ✅ 代理计费（`:217-243`）：`FeatureEnabled("credits")` 关 → nil；幂等键空则 `kernel.NewID()`；键 `"proxy:"+idempotencyKey`；scene 空则 `system_proxy`；`EstimateProxyTokens(body)`；构造后 `ReserveBillingOrder` 预留，余额不足 → “积分不足，请先使用兑换码充值”。**用于旧 `/api/ai/custom` 的中转计费（W1 延后）**。
- ✅ 分组定价（`:245-259`）：`groupTierPrices` = `CreditPolicy()` + `access.pricing(item.PriceCurrency, modelKey)` + `billing.TierPricesWithPolicy(policy,...)`。
- 🛠️ `newEcommerceBillingDraft`（`:261-264`）：构造 `scene="ecommerce_agent"` 的图片草稿账单，仅电商遗留；`ecommerce` 已按 PR13 distilled/04 §三.1 彻底退役，不得迁入。

## 3. 连接（谁用它 / 它用什么）
- 上游：`runtime_billing_exports.go:10-65`（`TaskBillingOrderRaw`、`NewBillingOrder*`、`ReserveProxyBilling*`、`NewEcommerceBillingDraft`）；`task` 提交/执行路径经 `BillingOrders` 接口（旧 `task/application` ports）调用；`runtime_attempts.go:355-376` 切线时也调用 `newBillingOrderWithPriceTierAt`。
- 下游：`billing`（`QuoteChannel/QuoteUnified/ReserveBillingOrder/TierPricesWithPolicy/EstimateTaskBillingTokens/EstimateProxyTokens`）、`StorePort`（`ChannelModel*`、`BillingOrder`、`ReserveBillingOrder`）、`Access` 分组/倍率、`generation`、`task`（`CapabilityFromTaskType`）。
- 跨域边：`billing` 拥有金额/订单/预留/结算；`logicalmodel/routing` 只决定 `priceTierID` 与价格事实；`task` 的提交事务应组合 `Reserve` + `tasks` 等（PR13 TSK-01 单事务）。

## 4. 反思（旧实现的反面教材或可复用内核）
- 可复用内核：channel/unified 价格分支；统一价**只叠加分组倍率、不叠加全局策略倍率**（`:102`）；用户账单显示逻辑模型 code 而成本归属保留渠道；结算用任务快照并校验 revision/route/channel 未漂移；分组可见性在统一价与渠道价两条路径都校验；无 credits 功能返回 nil；价格档需图片参数一致。
- 反面 1：**越权拥有账单**：`logicalmodel` 直接调 `QuoteChannel/QuoteUnified/ReserveBillingOrder` 并决定金额，违反 doc.go 非目标；绿地 `billing.Quoter/OrderManager` 唯一拥有（PR13 §2.1）。
- 反面 2：`newChannelPricedLogicalModelOrder` 与 `newUnifiedLogicalModelOrder` 各自重复取 intent、quantity、estimate、`priceTierId`；`channelModelPriceTierForBilling` 与 `PriceTierForIntent` 部分重复。
- 反面 3：幂等键含 `kernel.NewID()`（`task:<id>:<rand>`）——**任务账单每次调用都生成新键**，并不幂等；防重复扣费依赖 task 只建一次/外部唯一约束，而非幂等键本身。绿地应使用确定性幂等键（如 taskID + purpose）并加唯一索引。
- 反面 4：`reserveProxyBilling` 的“构造即预留”与任务账单的“只构造待后续 Reserve”两种模式并存，容易误用；W1 不做 custom proxy，应延后或删。
- 反面 5：`ecommerce` 草稿必须删除（PR13 distilled/04 §三.1）。
- 反面 6：`runtime_billing_orders.go:12` 反向 import `internal/task`。

## 5. 绿地重写落点（What if rewriting）
- 落点：`capability/billing`（`Quoter`/`OrderManager`/`pricing`）：三种计费金额、分组/货币倍率、预留/结算/幂等；`capability/logicalmodel/routing`：返回 `ResolvedRoute{PriceTierID, PriceFacts}` 给 `task` 与 `billing`；`task` 的 `SubmitForPrincipal` 单事务组合 `Reserve + tasks + bindings + idempotency`。
- 要保留的语义：channel/unified 分支与“统一价只乘分组倍率”；结算快照校验 revision/route/channel 未漂移；用户账单 Model 显示逻辑模型；分组可见性；无 credits → 不收费；图片价格档与 intent 一致。
- 必须改变的做法：logicalmodel 不创建/预留/结算订单；不 import task；幂等键确定性；删除 ecommerce 与（W1）proxy 计费。
- 最小测试点：unified 仅乘分组倍率；channel 用渠道价×分组；价格档 ID 与图片参数不一致拒绝；任务快照 revision 变更拒绝；无 credits 不建单；同 task 重复调用不双扣（确定性幂等/唯一约束）。

## 6. 证据
- `backend/internal/logicalmodel/runtime_billing_orders.go:15-79` — 任务账单入口、快照校验。
- `backend/internal/logicalmodel/runtime_billing_orders.go:89-177` — channel/unified 账单与价格档。
- `backend/internal/logicalmodel/runtime_billing_orders.go:179-215` — 价格档选择与图片参数一致性。
- `backend/internal/logicalmodel/runtime_billing_orders.go:217-264` — 代理与电商遗留。
- `PR13 docs/greenfield/04-slice2-w1bc-spec.md` §2.1 TSK-01 第 5 步 — Reserve 与任务同事务。
- `PR13 docs/distilled/04-drama-workbench-ark-retired.md` §三.1 — ecommerce 彻底退役。
