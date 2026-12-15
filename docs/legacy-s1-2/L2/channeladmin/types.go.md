# `types.go`

> 域：channeladmin · 角色：渠道/模型/价档/导出/管理端 DTO 与常量（纯类型） · 迁移判断：保留并重写（拆分） · 代码量：约 217 行

## 1. 角色（承担什么）

旧包对外/对内请求响应与导出文件的类型集合：`ChannelInput`、`PublicChannel`、`PublicChannelPrice`、`ChannelPage`、`ChannelModelRequest`、`ChannelModelPriceTierRequest`、导入/拉取/测试/排序请求结果、系统渠道导出格式（格式名/版本/上限/`SystemChannelExport*`/`ImportResult`），以及混进来的管理端用户/任务/审计/账本/存储容量 DTO（`StorageUsage`、`AdminUserDetail`、`AdminTaskPage`、`AdminAuditPage`、`WalletSummary`）。纯类型文件，无独立业务逻辑，但承载了字段级合同（JSON 名、脱敏边界、上限值）。

## 2. 业务逻辑（可验证的事实）

- ✅ 常量（137-142）：`SystemChannelExportFormat = "yingce.system-channels"`；`SystemChannelExportVersion = 1`；`maxImportedSystemChannels = 200`；`maxImportedChannelModels = 500`。
- ✅ `ChannelInput`（13-26）：`mediaTransport`、`name`、`sortOrder`、`baseUrl`、`apiKey`、`secretKey`、`concurrencyLimit`、`useGlobalConcurrency`、`models`、`headers`、`enabled`、`proxyUrl`。所有可选字段用指针/切片 nil 区分「未传」与「传空」；`apiKey`/`secretKey` 在请求里可为空（不修改）。
- ✅ `PublicChannel`（28-49）：含 `apiKey` 字段（system 管理投影为空、公开投影为 `"system"`）、`hasApiKey`/`hasSecretKey`、`headers`、`proxyUrl`、`catalogProviderId`、`models`（只含启用模型）、`modelCosts`（只含 `priceConfigured` 的启用模型）。`PublicChannelPrice`（51-67）：模型展示字段 + 五项 `*Microcredits int64` + `CapabilityConfig`（`*generation.ModelCapabilityConfig`）；**售价单位是微积分（1 积分 = 1e6 微积分）**，`PriceCurrency` 不在该投影内。
- ✅ `ChannelModelRequest`（76-98）：`modelKey/providerModelKey/displayName/channelLabel/tags/description/icon/capability/protocol/billingMode/unitPriceMicrocredits/inputTokenPriceMicrocredits/outputTokenPriceMicrocredits/cachedTokenPriceMicrocredits/cacheWriteTokenPriceMicrocredits/priceConfigured/priceCurrency/enabled/capabilityConfig/priceTiers/referenceVideoBilling`。`PriceConfigured` 是显式 bool（不是指针）——缺省 false。
- ✅ `ChannelModelPriceTierRequest`（100-118）：`costPricing model.CreditCostPricing`（成本价，json 隐藏）、`selector map[string]string`、`resolution`、`videoSeconds`、`providerModelKey`、`billingMode`、五项售价、`tokenPriceRulesEnabled`、`tokenPriceRules []model.TokenPriceRule`、两项参考视频价、`priceConfigured`、`enabled *bool`。
- ✅ 导出结构（144-172）：`SystemChannelExport{Format, Version, ExportedAt, Channels}`；`SystemChannelExportChannel` 仅含 `MediaTransport/Name/BaseURL/SortOrder/Enabled/ConcurrencyLimit/CatalogProviderID/Models` —— **不含 APIKey/SecretKey/Headers/ProxyURL**；`SystemChannelExportModel` 内嵌 `ChannelModelRequest` + `SortOrder`；`SystemChannelImportResult{CreatedChannels, UpdatedChannels, SavedModels, Errors}`。
- ✅ 管理端混合 DTO：`StorageUsage`（174-184：`UsedBytes/TotalBytes/BaseBytes/PurchasedBytes/NextExpiresAt/OverLimit/OverLimitSince/ReadOnlyAt/ReadOnly`）；`AdminUserDetail`（186-195：`User/Account/Counts/StorageUsage/StoredFileBytes/DailyUploadBytes/Quota platform.RuntimeResourcePolicy/StorageCapacity`）；`AdminTaskPage`、`AdminAuditPage`、`WalletSummary`（197-217，账本分页 `Entries/Total/Page/Limit`）。
- ✅ `AdminChannelModelFetchResult{Models []string, Added int64}`、`AdminChannelModelImportRequest{Models []string}`、`AdminChannelModelTestResult{DurationMs int64}`、`ChannelModelSortRequest{SortOrder *int}`（120-135）。

## 3. 连接（谁用它 / 它用什么）

- 上游：`channels.go`、`models.go`、`transfer.go`、`audit.go`、`runtime_*`、`health/*`、`accounts/*`（通过 type alias 复用 `AdminUser` 等）、旧 handler 的请求绑定。
- 下游（import）：`generation.ReferenceMediaTransport`、`generation.ModelCapabilityConfig`、`model.*`（ChannelScope/ChannelModelTag/ChannelInterfaceType/TokenPriceRule/CreditCostPricing/User/Task/...）、`outbound.OutboundHeader`、`platform.RuntimeResourcePolicy`、`repository.AdminUserCounts/UserStorageUsage`。
- 02 边：说明 `channeladmin` 旧 DTO 已经越界承载了 identity（user）、billing（wallet/ledger）、task（AdminTaskPage）、assets（StorageUsage）的投影类型。

## 4. 反思（旧实现的反面教材或可复用内核）

- 病灶：**范围膨胀的物证**：一个「渠道管理」包的类型文件里定义了 `AdminUserDetail`、`WalletSummary`、`AdminTaskPage`、`AdminAuditPage`、`StorageUsage`、`CreateAdminUserRequest` 等，直接 import `repository`/`platform`；这是 `accounts`、`audit`、identity 的前端投影寄生在 channeladmin 的原因（`accounts` 通过 `type ... = channeladmin.X` 复用）。绿地按域拆：用户/账本/任务/审计 DTO 归各自 `api`。
- 病灶：`PublicChannel` 暴露 `APIKey` 字段；`PublicChannelPrice` 不含 `priceCurrency`（管理端无法从公共投影看到币种）；`ChannelModelRequest` 用同型请求承载创建与更新（空 key 语义靠约定）。
- 病灶：`ChannelModelPriceTierRequest.CostPricing` 标 `json:"costPricing"`（101）且 `model.CreditCostPricing` 的字段都有 JSON 标签（`model/credit_cost.go:5-15`），所以 `transfer.go:80` 的导出会把**成本价**写进导出文件；旧导出只排除了密钥/头/代理，没有排除成本。绿地导出若做，须明确成本是否随文件流转（建议不含，或仅管理员单独导出）。
- 可复用内核：导出常量 200/500、格式名/版本号；导出文件不含密钥；`*int`/`*bool` 区分未传；微积分 int64 字段与 camelCase 标签（若前端合同保留）。

## 5. 绿地重写落点（What if rewriting）

- 落点：`capability/channeladmin/api/contract.go` 只保留渠道/模型/价档/调用日志的类型（对照新仓已有 `Channel`/`ChannelSnapshot`/`ChannelWrite`/`ChannelCredentials`/`ChannelModel`/`PriceTier`/`ApiCallLog`）；管理端用户/账本/任务/审计/存储 DTO 移回 identity/billing/task/assets/audit 各自 `api`。导出文件类型（若后续保留）放 `surface/http` 或 `api` 的 `Export` 子集，不放密钥/头/代理。
- 必须保留：微积分 int64 单位；`*bool`/`*int` 的未传语义；导出 200/500 上限与格式版本；`PriceConfigured` 显式 bool。
- 必须改变：`PublicChannel` 无 `apiKey`/`secretKey` 字段（明文凭据只经 `Credentials`）；DTO 按域拆分；去掉 `repository`/`platform` import。
- 最小测试点：JSON 序列化字段名与缺省；导出文件无密钥字段；`Channel` 投影无任何 key 字段；`ChannelWrite` 才含凭据。

## 6. 证据

- `backend/internal/channeladmin/types.go:13-67` — `ChannelInput`、`PublicChannel`、`PublicChannelPrice`。
- `backend/internal/channeladmin/types.go:76-135` — 模型/价档/导入/测试/排序请求类型。
- `backend/internal/channeladmin/types.go:137-172` — 导出常量、格式与导入结果。
- `backend/internal/channeladmin/types.go:174-217` — 越界的管理端 DTO。
- `backend/internal/channeladmin/accounts/ports.go:13-22` — `accounts` 以 type alias 复用本文件 DTO。
