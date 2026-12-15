# `runtime_helpers.go`

> 域：channeladmin · 角色：类型/函数别名转发与 runtime 侧小工具（审计、定价校验、图片选择器） · 迁移判断：仅作反例 · 代码量：约 82 行

## 1. 角色（承担什么）

给 `Runtime` 文件组提供「跨包符号转发」：把 `outbound.OutboundHeader`、`kernel.AppError`、`provider.HTTPError`/`UpstreamError`、`generation.ImageCapabilityConfig`/`VideoCapabilityConfig` 定义成本包别名；用 `var` 把 `kernel.UniqueNonEmpty`、`generation.DecodeModelCapabilityConfig`、`outbound.ParseOutboundHeadersJSONForAPI`/`NormalizeOutboundHeadersForAPI`/`ApplyOutboundHeaders`/`ValidateOutboundURLForAPI`、`provider.APIURL`、`provider.UserFacingErrorMessage`、若干 `generation.*` 工具转发成本包符号；并提供 `appendAdminAudit`、`validateCreditCostPricing`、`validateTokenPrices`、`validateImageParameterPriceSelector` 三个 runtime 方法。

## 2. 业务逻辑（可验证的事实）

- ✅ 别名（13-34）：`OutboundHeader = outbound.OutboundHeader`；`AuthError = kernel.AppError`；`providerHTTPError = provider.HTTPError`；`providerError = provider.UpstreamError`；`ImageCapabilityConfig = generation.ImageCapabilityConfig`；`VideoCapabilityConfig = generation.VideoCapabilityConfig`。
- ✅ 变量转发（20-34）：`uniqueNonEmpty`、`DecodeModelCapabilityConfig`、`ParseOutboundHeadersJSON`（= `outbound.*ForAPI`）、`NormalizeOutboundHeaders`（= `outbound.*ForAPI`）、`ApplyOutboundHeaders`、`ValidateOutboundURL`（= `ForAPI`）、`apiURL`（`provider.APIURL`）、`providerUserFacingErrorMessage`、`imageParameterDefaults`、`applyImageParameterValues`、`videoDurationSupported`、`normalizeLegacyImageResolutionConfig`、`containsCapabilityString`、`legacyImageResolutionProtocol`、`normalizeModelRequestOption`。
- ✅ `appendAdminAudit(actor, action, targetType, targetID, summary, metadata)`（36-45）：actor 为 nil → 401「请先登录」；metadata 经 `json.Marshal`；调用 `StorePort.AppendChannelAudit(AuditRecord{...})`。**不脱敏/不截断**（对比 `audit.go:23-39` 的 `redact.BodyString` + 500 rune 截断），runtime 审计与 legacy 审计两套语义。
- ✅ `jsonMarshalMetadata(value)`（46-51）：nil → nil；否则 `json.Marshal`。
- ✅ `validateCreditCostPricing(capability, mode, cost)`（53-55）→ `ports.Pricing.ValidateCreditCostPricing`；`validateTokenPrices(capability, input, output, cached, write)`（56-58）→ `ports.Pricing.ValidateTokenPrices`。
- ✅ `validateImageParameterPriceSelector(parameters, selector)`（60-81）：`json.Marshal(selector)` 与 `json.Marshal(parameters)` → `ports.Pricing.ValidateImagePriceSelector(schema, raw)` → 严格解码为 `map[string]string` → **清空入参 selector 后把返回值写回**（回写语义是 `runtime_tier_selector.go:100` 的参数模式生效关键）。

## 3. 连接（谁用它 / 它用什么）

- 上游：`runtime_tiers.go`、`runtime_tier_selector.go`、`runtime_capability.go`、`runtime_catalog.go`、`runtime_catalog_import.go`、`runtime_protocol_batch.go`、`runtime_order.go`、`runtime_reprice.go`、`runtime_model_probe.go`、`runtime_adapters.go`。
- 下游：`outbound`、`kernel`、`generation`、`provider`、`protocol` 的符号（很多是 `ForAPI` 包装）。
- 02 边：`channeladmin → outbound/generation/provider` 的编译期直接依赖；绿地把这些 edge 改为 `api.Deps` 端口或去掉。

## 4. 反思（旧实现的反面教材或可复用内核）

- 病灶：用 `var` 把外部函数复制成本包变量（`uniqueNonEmpty = kernel.UniqueNonEmpty`），只为在 `Runtime` 方法里少写包名；这会让测试无法替换（除非改包级变量，且并发不安全）、并隐藏真实依赖图；绿地直接 import `foundation`/`api` 或注入端口。
- 病灶：别名把 `provider.HTTPError`/`UpstreamError` 带进 channeladmin 的类型空间（`runtime_catalog.go:144-163` 依赖它们分类错误），使 channeladmin 与 provider 传输层耦合；绿地出站错误用中性 `foundation/outbound` 错误类型。
- 病灶：两套审计构造并存（`audit.go` 有脱敏截断；此处没有），runtime 批量操作审计可能把敏感 metadata 写库；绿地统一 `audit.Recorder` + `foundation/redact`。
- 病灶：`validateImageParameterPriceSelector` 在调用前清空 map 再回填（77-80）——副作用式入参改写，失败时已清空？实际先完成端口调用再 clear，失败直接返回保留旧值；但语义隐晦。绿地返回新 map。
- 可复用内核：图片参数选择器校验后要用规范化结果（而不是原 map）作为 selector 真相；错误分类前先 `errors.As` 到具体类型。

## 5. 绿地重写落点（What if rewriting）

- 落点：**删除**。需要的工具函数直接 import `foundation/outbound`、`foundation/redact` 或通过 `api.Deps` 端口；图片参数选择器校验归 `pricingtier/internal`（纯函数，返回新 map）；审计统一 `audit.Recorder`。
- 必须保留：规范化后的 selector 回写为真相；审计 metadata 必须脱敏 + 截断；actor nil → 401。
- 必须改变：去 `var` 转发、去 provider 错误类型透传、去双轨审计。
- 最小测试点：图片选择器返回规范化 map；审计 metadata 含 token/密钥样式串时被 redact；nil actor 401。

## 6. 证据

- `backend/internal/channeladmin/runtime_helpers.go:13-34` — 类型与 `var` 转发清单。
- `backend/internal/channeladmin/runtime_helpers.go:36-51` — runtime 审计构造（无脱敏）。
- `backend/internal/channeladmin/runtime_helpers.go:53-81` — 定价校验端口与图片选择器回写。
- `backend/internal/channeladmin/audit.go:23-39` — 另一套（脱敏+截断的）审计构造，对照。
