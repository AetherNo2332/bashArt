# `rules.go`

> 域：creationplatform · 角色：报价规则、application 白名单、幂等比对与费用上限纯函数 · 迁移判断：收敛合并 · 代码量：约 88 行

## 1. 角色（承担什么）

旧壳的纯规则文件：报价有效期、允许写入提交记录的业务白名单、调用者校验、幂等指纹比对、报价规格指纹与价格签名绑定（`QuoteHash`）、报价构造与费用上限判断。没有 IO，被 `gateway.go`/`service.go`/`generation_runtime_rules.go` 共用。

## 2. 业务逻辑（可验证的事实）

- ✅ `QuoteTTL = 10 * time.Minute`（`rules.go:11-12`）：平台报价 10 分钟有效；`BuildQuote` 用 `ExpiresAt = now + QuoteTTL`（`:72`）。
- ⚠️ 另有第二套报价有效期：CreationRun 的提交项报价是 **5 分钟**（`application_legacy_2.go:114` `expires := time.Now().Add(5 * time.Minute)`，并在 `creationQuoteFor` 写入）。两处 TTL 不同，互不引用——CPDT/漂移类问题；绿地 `QuoteTask` 需要定一个口径（或由调用方传 TTL）。❓
- ✅ `registeredApplications = {canvas, drama, ecommerce, test}`（`:14-17`）：`NormalizeApplication` 去空白后不在表内 → `invalid_request`。🛠️ **`ecommerce` 已彻底退役**（PR13 `distilled/04-drama-workbench-ark-retired.md §3.1`），绿地里不应再有 ecommerce application 或该白名单；`test` 也不应进生产契约。
- ⚠️ 白名单存在两套：`Platform.Submit/Quote` 走 `NormalizeApplication`（只允许 `canvas/drama/ecommerce/test`，`gateway.go:29,65`）；`GenerationRuntime.SubmitResolved` 走 `adapterApplication`（额外允许 `"tasks"`，`generation_runtime_rules.go:65-70`）。同一 application 字符串在两条路径一个收一个拒 → 漂移（CPDT-03 的同类）。
- ✅ `RequireCaller`：`Caller.UserID` 去空白后为空 → `unauthorized`（`:19-25`）。
- ✅ `IdempotencyReplay(existingFingerprint, fingerprint)`：不同 → `idempotency_conflict`；相同 → nil（`:36-42`）。
- ✅ `QuoteSpecFingerprint(req)`：复制请求后把 `IdempotencyKey="quote"`、`TraceID=""`、`Cost` 清空、`Business` 清空，再调 `Fingerprint()`（`:44-50`）——**报价与提交两次计算得到同一规格签名**，不受幂等键/费用授权/业务标签/追踪 ID 影响。
- ✅ `QuoteHash(priceSignature, specFingerprint) = sha256(json([priceSignature, specFingerprint]))`（`:52-57`）：绑定价格签名与生成规格；价格、分组或规格变化后签名不同。
- ✅ `PricingFacts{HasOrder, ModelLabel, BillingMode, Quantity, AmountMicrocredits}`；`BuildQuote`（`:59-83`）：默认 `BillingMode="free"`、`Quantity=1`、金额 0；`HasOrder` 时采用订单的 mode/quantity/amount，`Estimated = (BillingMode=="token")`；`QuoteHash` 始终计算；注释明确“报价签名覆盖全部线路的计费配置，随机选线的金额/模式/数量不能成为报价身份，单次扣费仍由 `MaxMicrocredits` 独立约束”（`:79-81`）。
- ✅ `WithinCostLimit(amount, limit)`：`limit == nil || amount <= *limit`（`:85-88`）；上限为空表示按报价冻结、不额外设限。
- ✅ 报价签名来源：`PlatformPriceSignature`——逻辑模型对**整个逻辑模型**签名（当前修订、全部启用线路、渠道模型、渠道、价格档、`credit_policy`/`feature_availability`），不含本次随机选中的线路，因此同价多线路下换线路不会误判过期（`repository/creation_platform.go:92-141`）；系统渠道沿用 `CreationPriceSignature`。绿地里价格签名/报价归 `billing.Quoter`（纯函数 + 调用方传价格档），路由归 `logicalmodel`（见 ARCHITECTURE 取舍 6）。
- ❓ `QuoteHash` 是否还需要：decommission §7.5 指出对外“先报价再提交”随 S8 消失，但画布故事板拆镜的 `QuoteOnly + quoteHash` 是产品内在环节（`canvas/application/storyboard.go:42-47,90-98`），因此 TSK-05 报价必须保留。绿地新口径：报价不落库、`QuoteTask` 只报价不提交；`QuoteHash` 签名在 `task` 的 `QuoteTask`/`Submission` 里如何承载由 task 决定（**编码前确认**）。

## 3. 连接（谁用它 / 它用什么）

- 上游：`gateway.go:34,43,65`（幂等/fingerprint/application）；`service.go:36,43,106,140,231`；`generation_runtime_rules.go:92-100,152,197`（BuildQuote/QuoteSpecFingerprint/Fingerprint）；`handler/creation_platform.go:56` 通过 `Validate` 间接使用。
- 下游：`contract.go` 的 `GenerationRequest.Fingerprint`、`errors.go` 的 `NewError`；`json`/`sha256`。
- 跨域边：application 白名单/幂等比对属 `task` 提交面；报价与价格签名属 `billing`（金额/计费模式/预估）+ `logicalmodel`（价格档/路由）；绿地 `billing.Quoter` 是纯函数，输入由调用方（task 预检）解析后传入。

## 4. 反思（旧实现的反面教材或可复用内核）

- 可复用：报价规格指纹剔除幂等键/费用授权/业务标签的思路；“价格签名 + 规格指纹”共同决定报价身份；`Estimated` 只对 token；`WithinCostLimit` 含边界（≤）；上限 nil 的明确语义；并发同键回放判定。
- 问题：价格签名计算写在 `repository`（读库、加 SHARE 锁、拼 JSON 哈希），是“事实 + 实现”混在持久层；绿地把价格档解析放 `logicalmodel`、纯计算放 `billing/pricing/internal`。
- 问题：两套 application 白名单、两套 quote TTL、两个报价哈希算法（`QuoteHash(priceSignature, specFingerprint)` 与 `creationQuoteFor` 的 `creationHash([signature, mode, quantity, amount, options])`，`application_legacy_1.go:274-293`）——同一个词“QuoteHash”在旧壳有两种算法，**不可互认**。
- 问题：`ecommerce` 白名单与 `test` 应用是历史包袱；`tasks` 仅适配器路径可用，无注释解释。

## 5. 绿地重写落点（What if rewriting）

- 落点：application 白名单 → 删除（`task` 以 `ConsumerKind`/`Target` 表达归属，不再用 application 字符串做门禁）；`RequireCaller`/幂等比对 → `task/intake`（`principal` 校验与 `CheckIdempotency`）；报价 → `task.QuoteTask` + `billing.Quoter` 纯函数（金额 `big.Int`/微积分）。
- 保留：`Estimated` 语义、`WithinCostLimit` 边界、报价规格指纹的“去掉幂等/费用/业务/追踪”思想、`QuoteHash` 绑定价格+规格的防过期目的（若保留 quote 校验）。
- 改变：统一 TTL 口径（旧 10m/5m 二选一，写入 L1 §8 ❓）；不把 `ecommerce`/`test`/`tasks` 放入任何生产白名单；delete 第二套哈希。
- 最小测试：同规格不同幂等键/上限得到同一 `QuoteSpecFingerprint`；价格签名变化→ `QuoteHash` 不同；`amount == limit` 允许、`amount == limit+1` 拒；token 模式 `Estimated=true`、固定价 false；免费任务 `BillingMode=free`。

## 6. 证据

- `backend/internal/creationplatform/rules.go:11-34` — TTL、application 白名单、Caller/归一。
- `backend/internal/creationplatform/rules.go:36-57` — 幂等比对、规格指纹、报价哈希。
- `backend/internal/creationplatform/rules.go:59-88` — BuildQuote 与上限判断。
- `backend/internal/creationplatform/application_legacy_2.go:114-118` — 另一套 5 分钟报价与 `creationQuoteFor` 哈希。
- `backend/internal/creationplatform/generation_runtime_rules.go:65-70` — 适配器路径额外允许 `tasks`。
- `backend/internal/repository/creation_platform.go:92-141` — 平台价格签名（全逻辑模型）。
