# `catalog_application_0.go`

> 域：channeladmin · 角色：服务商目录查看、验证 Key、一键接入渠道（应用服务层） · 迁移判断：改判修订（W1 不做服务商目录接入） · 代码量：约 227 行

## 1. 角色（承担什么）

`CatalogService` 的应用服务：`AdminProviderCatalog(ctx, actor, refresh)` 读取「服务商目录」（远程 `ai.yingce.tv` 目录，带本地缓存/不可用状态）并投影成 `CatalogView`（含各服务商已接入渠道数）；`VerifyProviderCatalogKey` 用候选 API Key 拉上游 `/models` 校验 Key 可用并返回匹配结果；`installProviderCatalog` 用服务商目录的推荐模型 + markup 一键创建系统渠道（含渠道模型、价格档、能力配置、加密凭据、审计/事务由底层 `CreateCatalogChannel` 完成）。属于「目录渠道一键接入」的运营能力，W1 不做。

## 2. 业务逻辑（可验证的事实）

- ✅ `AdminProviderCatalog`（12-44）：`readyAdmin(actor)`（= `RequireAdmin` + `CatalogService` 依赖就绪；`catalog_ports.go:31-39`）；`refresh` 真 → `source.Refresh(ctx)`，否则 `source.Get(ctx)`；构造 `CatalogView{Source: snapshot.State, Tags: [], Providers: []}`；`State==SourceUnavailable` → Notice「无法访问 ai.yingce.tv 服务商目录…可继续使用自定义配置」；`State==SourceCache` → Notice「远程目录暂不可用，正在使用本地缓存」；`snapshot.Catalog == nil` 返回空 view；否则填 `FetchedAt/UpdatedAt/Tags`；`store.CatalogProviderChannelCounts()` 得每服务商已接入数；遍历 `snapshot.Catalog.Active(source.Now())` 的服务商 → `BuildCatalogItem(provider, installed, s.catalogModelProtocol)`；返回。
- ✅ `catalogModelProtocol(entry)`（51-68）：取 registry（nil → 「当前版本不支持该模型协议」）；`Resolve(entry.Protocol)` 必须启用且无 `UnavailableReason`；`Categories[0]` 若存在须等于 `entry.Capability`，否则「模型能力与协议不匹配」；**JiMeng 图片/视频协议**（`ChannelInterfaceVolcengineJiMengImage/Video`）需 AK/SK → 返回不支持原因「该协议需要 AK/SK，请使用自定义配置」；否则返回 `(protocolID, "")`。
- ✅ `activeCatalogProvider(ctx, id)`（70-81）：`source.Get(ctx)`；无 catalog 或找不到 `FindActive(id, source.Now())` → 404「服务商不存在或推广期已结束」。
- ✅ `VerifyProviderCatalogKey`（83-105）：`readyAdmin`；取活跃服务商；`apiKey` trim 非空（400「请填写 API Key」）；用 `provider.Connection.BaseURL`、`apiKey`、`apiFormat=openai` 调 `runtime.FetchChannelModels` 拉上游目录；构建 `upstream[ChannelModelCatalogKey(name)] = true`；返回 `providercatalog.BuildVerifyResult(provider, upstream, ChannelModelCatalogKey)`。
- ✅ `installProviderCatalog`（107-130）：`RequireAdmin`；依赖检查（store/runtime/legacy/source）；取活跃服务商；`apiKey` 非空；`providercatalog.MarkupBasisPoints(req.MarkupPercent)`（加价百分比 → 基点，非法 400）；`req.Models` 非空（400「请至少选择一个推荐模型」）；调 `installCatalogProvider(provider, actor.ID, apiKey, markup, req)`。
- ✅ `installCatalogProvider`（132-153）：`name` 缺省用 `provider.Name`；`useGlobal=true`、`enabled = req.Enabled == nil || *req.Enabled`；`NextPrefixedID("CHANNEL")`；`ChannelFromRequest(ChannelInput{Name, BaseURL: provider.Connection.BaseURL, APIKey: apiKey, UseGlobalConcurrency: &useGlobal, Enabled: &enabled}, ModelChannel{ID, UserID: actorID, Scope: system, Enabled: true})`；`channel.CatalogProviderID = provider.ID`；`buildCatalogSelection`（见 `catalog_application_1.go`）构造模型/价格档/模型 key 列表；`persistCatalogChannel` 落库。
- ✅ `persistCatalogChannel`（155-190）：`ModelsJSON = json.Marshal(modelKeys)`；`EncryptSystemChannelSecrets(&channel)`；把 `{Channel: snapshotChannel(channel), Models: snapshotModels(...), Tiers: snapshotCatalogTiers(...)}` 编码成 `catalogCreationWire`（`catalog_ports.go:49-68`）；`store.CreateCatalogChannel(raw)`（仓储侧解码并事务创建渠道+模型+价格档+审计）；`invalidateRouteCatalog`；读回渠道模型 → `runtime.PublicChannel(channel, true, raw)` → 解码为 `PublicChannel` 返回。
- ✅ `buildCatalogSelection`（192-227）：`byKey = provider.Models` 按 `ModelKey` 建索引；遍历 `choices`（`InstallModel{ModelKey, MarkupPercent *float64}`）：找不到 → 400「所选模型不在该服务商的推荐列表中：<key>」；去重；每模型 markup = 默认 markup 或单独指定（`MarkupBasisPoints` 非法 → 400 `<DisplayName>：<err>`）；`buildCatalogChannelModel`（`catalog_application_1.go`）构造模型/价格档；错误加 `DisplayName` 前缀；累计 modelKeys。
- ✅ 这里体现「目录接入 = 服务商推荐模型 + 成本价 × (1+markup) → 售价」，并**自动启用**模型（`catalog_application_1.go:46` `Enabled: true`）——与手动目录导入（默认禁用未定价）不同；W1 不做该自动接入。

## 3. 连接（谁用它 / 它用什么）

- 上游：旧 handler 的服务商目录管理路由（`CatalogView`、`VerifyRequest/Result`、`InstallRequest`、`InstallProviderCatalogRaw`）；`cmd/server/bootstrap/provider_catalog_runtime.go`（构造 `providercatalog.Source` 与 `CatalogService`）。
- 下游：`providercatalog.Source`（远程/缓存目录）、`providercatalog.BuildCatalogItem / BuildVerifyResult / MarkupBasisPoints / InstallRequest / Model`、`runtime.FetchChannelModels`、`runtime.PublicChannel / EncryptSystemChannelSecrets / invalidateRouteCatalog`、`store.CatalogProviderChannelCounts / NextPrefixedID / CreateCatalogChannel / ChannelModels`、`repository`（经 `CatalogStore`）。
- 02 边：`channeladmin → providercatalog`（远程服务商目录，外部依赖 `ai.yingce.tv`）、`channeladmin → generation/protocol`（协议能力判定）、`channeladmin → outbound`（拉目录）。

## 4. 反思（旧实现的反面教材或可复用内核）

- 病灶：`CatalogService` 把「远程目录读取 + Key 校验 + 渠道/模型/价格档构建 + 事务写入」都放进 channeladmin，且用 `runtime.PublicChannel` 把结果再 JSON 编解码一次（177-189）；目录来源是外部 HTTP（`ai.yingce.tv`），可用性/缓存状态被写进业务 Notice；W1 明确 `ai.yingce.tv` 服务商目录不属 system 渠道管理范围。
- 病灶：目录接入会自动启用模型（`Enabled: true`）、自动定价（成本×(1+markup)），与「新模型默认禁用未定价」的手动边界不一致——是绕过定价审核的旁路 ❓（是否允许由产品决定；W1 不落）。
- 病灶：`installCatalogProvider` 与 `persistCatalogChannel` 之间把 `channelSnapshot`（含 APIKey/SecretKey 密文）编码进 `catalogCreationWire` 传给 store——又是凭据 raw wire（`catalog_ports.go:49-68`）。
- 可复用内核（若未来做目录接入）：目录项必须校验协议启用/能力匹配/不支持 AK-SK 协议；markup 用基点（BasisPoints）整数表达避免浮点；所选模型必须在推荐列表内；去重；Key 校验走同一出站通道；渠道创建走事务。

## 5. 绿地重写落点（What if rewriting）

- 落点：**W1 不做**（PR13 §1.1 只做 system 渠道手动管理；服务商目录接入属外部目录生态，不在 W1 子包清单）。若未来恢复：目录聚合/缓存归 `providercatalog`（独立能力或 provider 侧），`channeladmin` 只经 `Admin` 创建渠道；不把远程目录状态塞进渠道域。
- 必须保留（若恢复）：协议能力匹配、不支持 AK/SK 协议提示、markup 基点整数、推荐模型校验、事务、管理员权限、审计。
- 必须改变：凭据不经 raw wire；不自动启用未审核模型（或显式产品裁定）；目录归独立能力。
- 最小测试点（若恢复）：未登录/非管理员；无效服务商；Key 校验 401/404/429；markup 非法；模型不在推荐列表；创建后渠道/模型/价档一致；审计。

## 6. 证据

- `backend/internal/channeladmin/catalog_application_0.go:12-44` — 目录视图与状态 Notice。
- `backend/internal/channeladmin/catalog_application_0.go:46-81` — 协议判定与活跃服务商。
- `backend/internal/channeladmin/catalog_application_0.go:83-153` — Key 校验、安装入口与渠道构造。
- `backend/internal/channeladmin/catalog_application_0.go:155-227` — 事务落库、公开投影、模型选择与 markup。
- `backend/internal/channeladmin/catalog_ports.go:13-68` — `CatalogStore`、`CatalogService` 与 `catalogCreationWire`。
- `backend/internal/channeladmin/catalog_application_1.go` — 目录模型定价构建（见该文件 L2）。
