# 前端基础包 / 能力包对齐只读侦察与落地设计（2026-12-17）

> 定位：**只读侦察 + 落地设计**。回答"后端能力包对外合同哪些已可被前端对接、缺口在哪；前端现状（基础层、各域端口轴、名册外 IO、http/storage 归属）；按 §7.13 怎么切 `web/src/foundation/` 与 `web/src/capabilities/<name>/`，守卫怎么补，债务怎么登，后续并行实施怎么分写域"。
> 口径：本轮未修改任何其它文件，未执行 git 写命令；未触碰 `backend/**`、`web/src/features/canvas/**`、`web/dist/**`、`.codegraph/**`、`docs/design/gen2/canvas-generation-camera-module-2026-12-17.md`。证据以当前磁盘代码为准，符号名优先，行号供追溯。
> 依据：`AGENTS.md` §2.1（按性质判不按数字判）、§7（前端纪律）、§7.12（前端域包与能力包同等解耦）、§7.13（前端基础包 / 能力包与后端对齐）、§10（施工纪律）；前序报告 `docs/build/frontend-guard-recon-2026-12-17.md`、`docs/build/frontend-decoupling-debt-ledger-2026-12-17.md`。

---

## 0. 一页结论

| # | 问 | 答 | 主要证据 |
| --- | --- | --- | --- |
| 1 | 后端哪些能力包已有 HTTP 面可对接前端？ | **7 个有 HTTP 面**：identity、assets、billing、audit、policysettings、channeladmin、logicalmodel；**3 个仅内部 Go 合同、无 HTTP 面**：generation、provider、protocol。另：AGENTS.md 列举的 `task` / `eventbus` / `storage` / `authz` / `skills` / `tools` 能力包**当前后端目录尚不存在**（见 §2.13 缺口登记）。 | `backend/capability/*/surface/http/`；`backend/assembly/slice1.go:175–215`、`slice2a_wiring_test.go` |
| 2 | 前端基础层现状？ | `web/src/` 下无 `foundation/`、无 `capabilities/`。HTTP 信封解包在 `services/api/http.ts`；浏览器存储 / 下载适配在 `services/storage/*`；纯函数在 `lib/markdown.ts`；共享 UI 与一个通用 hook 在 `shared/`。`services/api/canvas.ts` 是 canvas 域既有 wire 合同落点（G25 已放行）。 | §3.1 文件清单 |
| 3 | 三域重构后的端口接线现状？ | ecommerce / drama / workbench 端口轴已拆分、写结果已判别联合；但 **app 路由尚未注入真实适配器**：除 canvas 经 `app/providers/canvas-session.tsx` 接真实 transport 外，其余域页面缺省走不可用占位。`features/*/api/unavailable*.ts` 仍留在未重构域内。 | §3.2；`app/routes/ecommerce-route.tsx:21–27`、`drama-route.tsx:36–79`；台账 AP-4 |
| 4 | 名册外设备 IO（G26/G27）存量？ | 生产代码直读点 11 处：clipboard 4、对象 URL/`createElement` 下载 1 组、视口尺寸/dpr/`getComputedStyle` 3、`MutationObserver`/主题 class 直读 1、`visibilityState` 1。其余命中均在 `*.test.tsx` 夹具。 | §3.3 逐条清单 |
| 5 | 落地总包形状？ | `web/src/foundation/`：`result/`（判别联合纯类型，已落地）、`http/`（信封解包 + `HttpError`，已落地；`services/api/http.ts` 保留唯一转发门面，未碰 `features/canvas/**`）、`device/`（跨域同源设备原语端口 + 唯一浏览器适配器 + fake，四轴：clipboard / download+objectUrl / visibility / viewport，待 F1）、`clock-id/`（待 F1）；`storage/` 暂缓（见 §4.1.5）。`web/src/capabilities/<name>/`：`contracts.ts`（DTO/错误分类）、`ports.ts`（客户端端口轴）、`adapter.ts`（真实 HTTP 适配）、`adapter.test.ts`；无 JSX、无 feature 依赖。 | §4 |
| 6 | 首批落地哪些能力包？ | **identity、assets**（后端 HTTP 面齐备、前端消费方明确）。billing 第二批只读脚手架；logicalmodel 目录读可接；policysettings / audit / channeladmin 暂缓；generation / provider / protocol / task 前端不建包，记后端缺口。 | §4.2 |
| 7 | 守卫新增什么？ | G28 foundation 方向、G29 capabilities 方向 + 包间禁互引实现、G30 capabilities 禁 JSX、G31 feature 禁直连能力包实现（仅 `import type`）、G32 浏览器/设备 API 只允许落在 `foundation/device` 唯一适配器与已登记的单域私有观测适配点（IO 名册）。全部按性质判，无数量闸门；G26/G27 在存量清零后由 advisory 转硬判。 | §4.4 |
| 8 | 债务口径？ | 沿用 FE712-01…11（软门禁），本轮新增 FE713-01…05：foundation 设备/结果/时钟包未建、capabilities 未建且适配器未接线、后端缺失能力包导致前端端口无合同可对接、canvas 私有观测与既有 IO 直读留 owner 清理。 | §5 |

---

## 1. 侦察范围与方法

### 1.1 扫描面

- 后端：`backend/capability/{identity,assets,billing,generation,logicalmodel,provider,policysettings,audit,channeladmin,protocol}/api/{contract.go,deps.go,errors.go}`；`backend/foundation/*` 纯包；`backend/assembly/slice1.go`、`slice2a_wiring_test.go` 装配与路由挂载；`backend/capability/*/surface/http/handler.go` 路由面。
- 前端：`web/src/{shared,services,lib,i18n,app}` 全量；`web/src/features/*/model/ports.ts`（agent 为 `api/ports.ts`）；G26/G27 名册外符号全量扫描；`web/scripts/guard.mjs` 现有 G1–G27 判定与夹具组织。
- 手段：静态 import/导出规范扫描、正则符号扫描、读接口签名与错误哨兵；未运行 build/test/守卫（存量以源码静态证据为准）。

### 1.2 判定口径（沿用 §2.1）

- **硬判**：规则失败即退出非零，CI 红。
- **advisory / 观测**：只出报告或 warning，不判红。
- 结构问题只按**性质 / 依赖方向 / 轴归属**判；方法数、符号数、接口数、文件数、行数本身不作准入条件。
- 可机械判定：import 规范、路径白名单、类型签名、符号词表；需评审：轴归属、函数纯度、失败语义是否分类化。

---

## 2. 后端能力包 ↔ 前端可用面映射表

### 2.1 表例与图例

- **合同文件**：`backend/capability/<name>/api/` 下 `contract.go`（接口 + DTO）、`deps.go`（能力自身依赖端口）、`errors.go`（错误分类哨兵）。
- **HTTP 面**：`surface/http/handler.go` 实际挂载的路径；"仅内部"表示该包只被 Go 进程内调用，前端无对应端点。
- **前端可对接 / 缺口**：指当前前端端口能否落到该后端面；缺口分"后端缺合同/端点"与"前端消费端口未定型"两类，只记录不改 backend。

### 2.2 identity

| 项 | 内容 |
| --- | --- |
| 对外合同文件 | `backend/capability/identity/api/contract.go`、`deps.go`、`errors.go` |
| 关键接口 | `PrincipalIssuer`（`ResolveSession`/`TaskPrincipal`）；`TargetAuthorizer`（`Authorize`/`IssueControlGrant`/`VerifyControlGrant`/`RevokeControlGrant`）；`WorkerGrantManager`（`IssueRunLease`/`VerifyRunLease`/`IssueTaskGrant`/`VerifyTaskGrant`）；`Authenticator`（`Register`/`RegisterVerified`/`Login`/`RequestCode`/`RequestAccountCode`/`LoginWithCode`/`ChangePassword`/`ChangeEmail`/`VerifyEmail`/`ResetPassword`/`BeginOAuth`/`CompleteOAuth`/`PublicAuthUser`/`Profile`/`UpdateAvatar`/`Logout`） |
| 关键 DTO | `Principal`、`AccessRequest`、`Grant`、`Claims`、`User`、`Session`、`Cookie`、`Identity`、`Code`、`Challenge`、`OAuthState`、`Provider`、`OAuthBegin`/`AuthURL`/`OAuthComplete`、`PublicAuthUser`、`Profile`（`contract.go:168–422`） |
| 错误分类 | `ErrInvalid`、`ErrUnauthenticated`、`ErrDenied`、`ErrConflict`、`ErrRateLimited`、`ErrUnavailable`（`errors.go:9–26`） |
| HTTP 面 | **有**。挂载前缀 `/identity/`（`slice1.go:190`）；路由：`/identity/register`、`/login`、`/logout`、`/password`、`/email`、`/email/verify`、`/reset`、`/codes`、`/codes/login`、`/profile`、`/avatar`、`/oauth/begin`、`/oauth/complete`（`surface/http/handler.go`） |
| 前端可对接 | **可对接**。`features/account` 的 `getProfile`/`getPreferences`/头像与 `app/auth-scene` 的登录 / 验证码 / 找回密码 / OAuth 摘要，均落此包 HTTP 面。注意：`TargetAuthorizer`/`WorkerGrantManager`/控制授权是进程内服务端合同，前端不直接调用；前端能力包只暴露账号工作流读 / 写端口。 |
| 缺口 | ① `account` 的 `getModelDefaults`/`getPromptTemplates`/`getAgentMemory`/`getFeedbacks` 在 identity 合同内无对应方法（属业务模块或其它能力包，见 §2.13）；② 前端会话态读取当前经 `app/auth-scene` 自管，尚未经统一 identity 能力包端口。 |

### 2.3 assets

| 项 | 内容 |
| --- | --- |
| 对外合同文件 | `backend/capability/assets/api/contract.go`、`deps.go`、`errors.go` |
| 关键接口 | `ResourceManager`（`ReserveUpload`/`ReleaseUpload`/`UploadChunk`/`CompleteChunk`/`RegisterDirect`/`RegisterStore`/`Resource`/`PutBytes`/`DeleteResources`/`ResolveURL`）；`QuotaChecker`（`Status`/`CanWrite`/`GrantStorage`）；`AssetCatalog`（`Create`/`CreateFolder`/`Get`/`AddVersion`/`AddRepresentation`/`Pin`）；`MediaProber`（`Probe`） |
| 关键 DTO | `Resource`、`UploadRequest`、`ChunkRequest`、`ChunkState`、`Reservation`、`DeleteResult`、`ResolvedURL`、`QuotaStatus`、`Asset`、`AssetVersion`、`AssetRepresentation`、`AssetFolder`、`ProbeInfo`（`contract.go:127–290`）；常量 `StorageOverLimitGracePeriod`、`DefaultStorageGrantBytes` |
| 错误分类 | `ErrInvalidInput`、`ErrQuotaExceeded`、`ErrDailyBudgetExceeded`、`ErrOverLimit`、`ErrReferenced`、`ErrNotFound`、`ErrStoreUnavailable`、`ErrTooManySessions`（`errors.go:9–29`） |
| HTTP 面 | **有**。挂载 `/assets/`（`slice1.go:215`）与 `/assets/admin/`（`:214`）；路由：`/assets/quota`、`/assets/resolve`、`/assets/uploads/reserve`、`/uploads/chunk`、`/uploads/complete`、`/register`、`/probe`、`/catalog/folders`、`/catalog/assets`、`/catalog/assets/{id}`、`/catalog/versions/{id}`、`/resources/{id}`；admin：`/assets/admin/quota`、`/grants`、`/deletions/retry`、`/offload/drain`、`/probe/backfill`（`surface/http/handler.go`） |
| 前端可对接 | **可对接**。`features/assets` 全部端口轴（catalog / quota / ingest / access / deletion / probe）一一对应；`features/ecommerce`、`workbench` 的 `pickRefs` 经此包访问解析后的素材引用。 |
| 缺口 | ① `ArkCertifyPort`（ARK 分组 / 提交）与 `ExternalSourcePort`（外部素材源）在 assets 合同内无对应端点，后端属外部集成缺口；② `GrantStorage` 是 admin 额度写路径，前端普通用户侧不暴露。 |

### 2.4 billing

| 项 | 内容 |
| --- | --- |
| 对外合同文件 | `backend/capability/billing/api/contract.go`、`deps.go`、`errors.go` |
| 关键接口 | `Quoter`（`Quote`）；`OrderManager`（`Reserve`/`AdminReserve`/`MarkRunning`/`AdminMarkRunning`/`Order`/`Settle`/`AdminSettle`/`Refund`/`MarkUncertain`/`AdminMarkUncertain`/`Restore`/`AdminResolve`）；`Wallet`（`Account`/`Ledger`/`Redeem`/`CreateRedeemBatch`/`AdminGrant`/`BindReferral`）；`Pay`（`CreateOrder`/`HandleNotify`/`Reconcile`/`ExportCSV`） |
| 关键 DTO | `QuoteRequest`、`Quote`、`QuoteLine`、`Order`、`ReserveRequest`、`SettleRequest`、`Account`、`LedgerEntry`、`WalletCommand`、`RedeemBatch`、`Incident`、`PaymentOrder`、`Product`、`Notification`、`Thresholds`、`ReconcileReport`、`CommissionRequest`（`contract.go:232–676`）。金额为整数 microcredits（`math/big.Int`），前端不出现 float64 金额 |
| 错误分类 | `ErrInvalidRequest`、`ErrInsufficientCredits`、`ErrRefundExceeds`、`ErrIllegalTransition`、`ErrNotFound`、`ErrLimitExceeded`、`ErrSignatureInvalid`、`ErrStoreUnavailable`（`errors.go`） |
| HTTP 面 | **有**。挂载 `/billing/`（`slice1.go:203`）；路由：`/billing/ledger`、`/account`、`/redeem`、`/admin/grant`、`/admin/redeem-batches`、`/referral/bind`、`/orders`、`/orders/{id}`、`/pay/notify`、`/recon/export`（`surface/http/handler.go`） |
| 前端可对接 | **部分可对接（只读优先）**。钱包余额 / 流水 / 推广概览与记录（`features/account`）、报价预估（`features/creation`/`drama`/`ecommerce`/`workbench` 的 `QuotePort`）可落此包。`Reserve`/`Settle`/`Refund` 是服务端受信链路（任务装配内部调用），前端不直接发起写订单。 |
| 缺口 | ① 报价输入所需模型单价 / 能力矩阵在前端侧尚未定型（依赖 logicalmodel 目录）；② 推广记录分页合同需与 `Wallet.BindReferral`/流水端点对齐；③ 充值 `Pay` 链路前端仅做跳转回跳，订单创建由服务端装配。 |

### 2.5 generation

| 项 | 内容 |
| --- | --- |
| 对外合同文件 | `backend/capability/generation/api/contract.go`、`deps.go`、`errors.go` |
| 关键接口 | `Engine`（`ParseReferences`/`NormalizeReferenceRole`/`ReferenceGroupKey`/`DeriveVideoOperation`/`Freeze`/`StartPolling`/`ObservePolling`/`ShouldCreate`）；`ProfileCache`（可选持久化端口） |
| 关键 DTO | `ReferenceInput`、`ResolutionPreset`、`CapabilitySpec`、`SubmissionRequest`、`FrozenSubmission`、`PollState`、`PollObservation`、`CachedProfile`（`contract.go:23–124`） |
| 错误分类 | `ErrCapabilityUnsupported`、`ErrCapabilityUnavailable` |
| HTTP 面 | **无**。`backend/capability/generation/` 下不存在 `surface/` 目录；`Engine` 是 task/assembly 进程内消费的纯生成门面（`slice2a_wiring_test.go:123–124`） |
| 前端可对接 | **不可直接对接**。前端"提交生成 / 轮次 / 重试 / 取消"应走 **task 能力包**链路（提交冻结快照 → worker → `Engine.Execute`），不是直连 generation。当前后端 task 能力包未建（§2.13），对应前端端口（creation `submitGeneration`、drama/ecommerce/workbench `GenerationPort`、tasks 全轴）无合同可接。 |
| 缺口 | 后端缺口：task 能力包 + 提交/进度/产物回填 HTTP 面；前端在该面落地前只保留占位与判别联合，不造本地假成功链路。 |

### 2.6 logicalmodel

| 项 | 内容 |
| --- | --- |
| 对外合同文件 | `backend/capability/logicalmodel/api/contract.go`、`deps.go`、`errors.go` |
| 关键接口 | `Directory`（`Model`/`ModelByCode`/`Models`/`Revision`/`Routes`/`PriceSKUs`）；`Admin`（`CreateModel`/`UpdateModel`/`ArchiveModel`/`PublishRevision`/`SaveRoute`/`DeleteRoute`/`SavePriceSKU`/`DeletePriceSKU`）；`Router`（`Candidates`/`Select`/`Resolve`）；`Groups`（`Create`/`Update`/`Delete`/`Group`/`List`/`Policy`/`EffectiveMultiplier`/`ConvertPrice`/`UpdateChannels`）；`Attempts`（`Start`/`Advance`/`Recover`）；`Audit`（`Record`） |
| 关键 DTO | `LogicalModel`、`Revision`、`PriceSKU`、`RouteAttempt`、`RouteCandidate`、`ResolvedRoute`、`GroupOverride`、`UserGroup`、`GroupPolicy`、`DispatchState`（`contract.go`） |
| 错误分类 | `ErrRouteDispatchUncertain` |
| HTTP 面 | **有（读目录为主）**。`/api/models/` GET 目录读；`/admin/logical-models`、`/admin/logical-routes`、`/admin/logical-price-skus`、`/admin/user-groups` 为管理写面（`surface/http/handler.go`） |
| 前端可对接 | **目录读可对接**。各域 `ModelCatalogPort` / `listModels`（agent、creation、drama、ecommerce、shortplay、workbench、tasks）落 `/api/models/` 目录读。管理写面（模型 / 路由 / SKU / 分组）只服务 admin 后台，普通创作流不调用。 |
| 缺口 | ① 前端模型候选形状（能力、比例、价格快照）需与 `LogicalModel`/`Revision`/`PriceSKU` 投影对齐；② 路由解析 `Router.Resolve` 是服务端选路合同，前端不调用。 |

### 2.7 provider

| 项 | 内容 |
| --- | --- |
| 对外合同文件 | `backend/capability/provider/api/contract.go`、`deps.go`、`errors.go` |
| 关键接口 | `Executor`（`Execute`） |
| 关键 DTO | `Capability`、`Surface`、`Status`、`MediaReference`、`OutputOptions`、`Message`、`GenerationRequest`、`RequestContext`、`PollContext`、`RequestSpec`、`Result`、`CreateResult`、`PollResult`、`AgentRequestContext`、`AgentResult`、`FetchRequest`、`FetchResponse`、`ExecuteRequest`、`ExecuteResult`（`contract.go`） |
| 错误分类 | `ErrResponseTooLarge` |
| HTTP 面 | **无**。provider 是上游协议执行器，进程内被 generation/task 调用；无 `surface/` 目录 |
| 前端可对接 | **不可对接**。前端不持有 provider 执行合同；上游能力探测 / 调用经 task → generation → provider 链路上行。 |
| 缺口 | 后端缺口同上（task 链路未建）。 |

### 2.8 policysettings

| 项 | 内容 |
| --- | --- |
| 对外合同文件 | `backend/capability/policysettings/api/contract.go`、`deps.go`、`errors.go` |
| 关键接口 | `Store`（`Get`/`Set`/`Snapshot`） |
| 关键 DTO | `Setting`、`Snapshot`、`KeySpec`（不可变 key 目录） |
| 错误分类 | `ErrInvalidKey`、`ErrUnknownKey`、`ErrMissingKey`、`ErrInvalidValue`、`ErrInvalidActor`、`ErrStoreUnavailable`、`ErrRevisionConflict` |
| HTTP 面 | **有（管理面）**。`/admin/settings` 与 `/admin/settings/{key}`（`surface/http/handler.go`；`slice1.go:182–183`） |
| 前端可对接 | **有限**。`features/account` 的 `getFeatureFlags`（策略快照）与 `features/creation` 的 `welcomeEnabled` 理论上落此包；但当前前端消费端口未定型，且该面是 admin 受信配置面。普通用户侧策略读取应经后端装配投影，不直连设置表。 |
| 缺口 | 后端缺口：面向用户的策略快照读端点（哪些开关对当前可见）；前端缺口：featureFlags DTO 与 `KeySpec` 目录的对齐。 |

### 2.9 audit

| 项 | 内容 |
| --- | --- |
| 对外合同文件 | `backend/capability/audit/api/contract.go`、`deps.go`、`errors.go` |
| 关键接口 | `Recorder`（`Append`/`AppendTx`/`Query`） |
| 关键 DTO | `Entry`、`Filter`（读侧查询）、`MaxPageLimit`、`DefaultPageLimit` |
| 错误分类 | `ErrAppendOnlyLedger`、`ErrStoreUnavailable` |
| HTTP 面 | **有（管理面）**。`/admin/audit` GET 列表 / POST 追加（`surface/http/handler.go`；`slice1.go:175`） |
| 前端可对接 | **当前无消费方**。admin 后台日志视图（`features/admin` 中 A 轴登录日志、G 轴公告/资源/记忆）未来可落此包，但前端 admin 端口尚未按能力轴定型。 |
| 缺口 | 前端缺口：admin 端口拆分后再对接；本轮不建前端 audit 能力包。 |

### 2.10 channeladmin

| 项 | 内容 |
| --- | --- |
| 对外合同文件 | `backend/capability/channeladmin/api/contract.go`、`deps.go`、`errors.go` |
| 关键接口 | `Directory`（`Channel`/`Channels`/`ChannelModel`/`ChannelModelByID`/`ChannelModels`/`PriceTier`/`PriceTiers`/`MatchPriceTier`）；`Admin`（`CreateChannel`/`UpdateChannel`/`DeleteChannel`/`UpdateChannelEnabled`/`UpdateConcurrencyLimit`/`SaveChannelModel`/`DeleteChannelModel`/`SavePriceTier`/`DeletePriceTier`）；`CallLogger`（`Log`/`InsertCallLog`）；`CredentialReader`（`Credentials`）；`Store`；`Audit`（`Record`） |
| 关键 DTO | `Channel`、`ChannelSnapshot`、`ChannelWrite`、`ChannelCredentials`、`ChannelModel`、`PriceTier`、`PriceTierSelector`、`ApiCallLog`（`contract.go`） |
| 错误分类 | `ErrPriceTierNotFound` |
| HTTP 面 | **有（管理面）**。`/admin/channels`、`/admin/channels/{id}/concurrency`、`/admin/channels/{id}`（PUT/DELETE）、`/admin/channel-models`、`/admin/channel-models/{id}`（DELETE）、`/admin/price-tiers`、`/admin/price-tiers/{id}`（DELETE）（`surface/http/handler.go`） |
| 前端可对接 | **当前无消费方**。admin 后台渠道 / 模型管理（`features/admin` B 轴）未来可落此包；前端 admin 端口未定型。 |
| 缺口 | 前端缺口：admin 端口拆分后再对接；本轮不建前端 channeladmin 能力包。 |

### 2.11 protocol

| 项 | 内容 |
| --- | --- |
| 对外合同文件 | `backend/capability/protocol/api/contract.go`、`deps.go`、`errors.go` |
| 关键接口 | `Adapter`、`RequestAwareCreateParser`、`AgentAdapter`、`AgentCapability`、`OptionCapability`、`ResultAdapter`、`ResultCapability`、`MediaUploadAdapter`、`Registry` |
| 关键 DTO | 与 provider 同形的中性请求 / 结果投影（`GenerationRequest`/`Result`/`CreateResult`/`PollResult` 等） |
| 错误分类 | `ErrInvalidMetadata`、`ErrDuplicateAdapter`、`ErrInvalidManifest` |
| HTTP 面 | **无**。protocol 是协议适配器注册表，进程内被 provider/generation 消费；无 `surface/` 目录 |
| 前端可对接 | **不可对接**。纯服务端协议层，前端不建对应包。 |
| 缺口 | 无前端缺口。 |

### 2.12 foundation（后端纯包）↔ 前端基础包对照

| 后端 `foundation/*` | 职责 | 前端对应落点（§4.1） |
| --- | --- | --- |
| `foundation/identity` | 纯值类型：`Principal`/`AccessRequest`/`Capability`（无端口、无 IO、无策略判定） | 前端不复制 `Principal` 敏感主体；账号显示 DTO 归 `capabilities/identity/contracts.ts`。前端无 Go 式 api→api 边，不需要共享基础身份类型 |
| `foundation/errclass` | 错误分类 → HTTP 状态映射 | 前端 `foundation/result/`：判别联合 + 机器可读 reason；`HttpError` 带 status/reason（由 `services/api/http.ts` 迁入） |
| `foundation/outbound` | SSRF 加固出站客户端（唯一 HTTP egress 合同） | 前端 `foundation/http/`（已落地）：信封解包纯函数；fetch 实现由 app 注入（`FetchLike`）；`services/api/http.ts` 为转发门面 |
| `foundation/sseframe` | 帧 / 协议基础件 | 前端 SSE 帧解析现于 `services/api/canvas.ts:168–181`；归 canvas 域 wire 合同，不进 foundation |
| `foundation/toolapi` | 工具合同 | 前端 agent 工具契约（缺口，B-05/B-06），落地时归 `capabilities/agent` 或 agent SDK 适配 |
| `foundation/tx` / `sqltext` | 事务 / 方言纯层 | 前端无对应（无数据库访问） |
| `foundation/clock` / `id` / `redact` | 时钟 / ID / 脱敏 | 前端 `foundation/clock-id/`：`newOpId()`（`crypto.randomUUID` 封装）、`now()`；客户端日志脱敏不进 foundation，归 i18n/上报层 |

### 2.13 后端缺失能力包登记（前端无合同可对接，只记不改 backend）

AGENTS.md §2 列举、但当前 `backend/capability/` 目录**尚不存在**的能力包：

| 能力包 | 前端依赖它的端口轴（现状证据） | 后端缺口性质 |
| --- | --- | --- |
| `task`（幂等键 / 租约 / 状态机 / 重试取消 / 结果路由） | tasks 全轴（`features/tasks/model/ports.ts:20–45`）；creation `submitGeneration`；drama/ecommerce/workbench `GenerationPort`；shortplay 提取 / 出图出音 | 提交冻结快照、worker 轮询、进度订阅、产物回填、重试/取消的服务端合同与 HTTP 面未建 |
| `eventbus`（发布订阅 / `Event` 信封 / 游标） | drama `DramaInboxReadPort`（收件箱）；agent `subscribeEvents`；tasks 状态同步 | 事件订阅游标、唤醒通知的服务端总线合同未建 |
| `storage`（对象存储 / 版本钉住的落库侧） | 与 assets 合并现状：assets `ResourceManager` 已含对象生命周期；独立 storage 包未拆 | 边界待后端裁决；前端不预判 |
| `authz`（判权限 / owner-tenant 归属 / target 授权） | 后端当前由 identity `TargetAuthorizer` 承担；前端各域不做权限判定 | 前端无直接缺口；服务端授权面收敛在 identity |
| `skills` / `tools`（skill 目录、工具契约与调用、catalog 制品） | skills 全轴（`features/skills/model/ports.ts:20–63`）；agent `listSkills`；admin D 轴插件 / 工具 / 技能目录 | 技能目录、安装 / IDE 文件读写、插件目录、工具注册表的服务端合同未建 |

---

## 3. 前端现状盘点

### 3.1 基础层文件清单与归属

| 路径 | 职责 | 现状归属 | 处置（§4.1.5） |
| --- | --- | --- | --- |
| `services/api/http.ts` | 唯一 HTTP 门面：`HttpError`（status/reason）、`FetchLike`、`requestJson` 信封解包（`data` 解包、reason 提取、AbortSignal 透传） | services（转发门面） | **实现已归 `foundation/http/`**；本文件保留唯一转发门面（`export { HttpError, requestJson }`），供 `features/canvas/api/http-transport.ts` 既有导入路径继续引用，本轮不动 `features/canvas/**`；canvas owner 迁移导入后删除本门面（FE713-01） |
| `services/api/canvas.ts` | canvas wire 合同：zod schema（view/command/receipt/change frame/head）、`createCanvasHttpClient`、SSE 帧解析、`WireProtocolError` | services（域 wire 落点，G25 例外放行） | 保留；属 canvas 域 api 线合同，不进 foundation |
| `services/storage/file-download.ts` | 浏览器文件下载：Blob → `createObjectURL` → `createElement('a')` → click → `revokeObjectURL` | services | 可迁入 `foundation/device/`（`download+objectUrl` 轴浏览器适配器）；消费方仅 `app/providers/canvas-session.tsx`，不触碰 `features/canvas/**` |
| `services/storage/projection-localforage.ts` | 视觉边本地投影（localforage，按 scope+canvasId 隔离） | services（canvas 专属形状） | **本轮暂缓迁 foundation**：投影形状 / key 组合是 canvas 私有；通用 localforage 适配留待后续批次，记债（FE713-01） |
| `services/storage/viewport-preference-local.ts` | 视口相机本机偏好（localStorage，按 scope+canvasId 隔离，静默降级） | services（canvas 专属形状） | **本轮暂缓迁 foundation**：偏好形状 / key 组合是 canvas 私有；同步 kv 适配留待后续批次，记债（FE713-01） |
| `lib/markdown.ts` | Markdown 纯函数解析（`markdown.test.ts` 同测） | lib（纯函数） | 保留 `lib/`；纯函数不进 foundation |
| `shared/ui/*` | Radix + shadcn 风格共享组件（button/dialog/dropdown/select/tooltip…） | shared | 保留 `shared/` |
| `shared/hooks/use-dismiss-on-outside.ts` | 浮层"点外面收起"唯一 hook（§7.11），`data-*` 标记 + Radix portal 并入 | shared | 保留 `shared/` |
| `i18n/index.ts` | 唯一 i18n 内核：locale 状态、`changeLocale`、chunk 加载、`t()` 出口、格式化 | i18n | 保留 `i18n/`；属运行时内核，不进 foundation |

**调用方清单（迁移点）**：

| 被调文件 | 调用方 | 证据 |
| --- | --- | --- |
| `services/storage/file-download.ts`（`createBrowserFileSink`） | `app/providers/canvas-session.tsx:3,48` | 装配注入 `files` 端口 |
| `services/storage/projection-localforage.ts`（`createLocalforageProjectionStore`） | `app/providers/canvas-session.tsx:4,47` | 装配注入 `projection` 端口 |
| `services/storage/viewport-preference-local.ts`（`createLocalViewportPreferenceStore`） | `app/providers/canvas-session.tsx:5,49` | 装配注入 `viewportPreference` 端口 |
| `services/api/http.ts`（转发门面，`HttpError`） | `features/canvas/api/http-transport.ts:12`；`features/canvas/api/http-transport.test.ts:2` | canvas wire 适配；门面实现来自 `foundation/http` |
| `services/api/canvas.ts`（HTTP 客户端 / schema） | `features/canvas/api/http-transport.ts:2,11`；`http-transport.test.ts:3` | 同上 |
| `services/storage/viewport-preference-local.ts`（注释引用） | `features/canvas/model/viewport-preference.ts:9` | 仅注释，无代码依赖 |

### 3.2 各域端口轴现状（§7.12 对齐核查）

> 端口文件位置：除 agent 在 `api/ports.ts`（G20 观测项）外，其余均在 `model/ports.ts`。下表"后端对齐"列对应 §2 映射表。

| 域 | 端口轴（接口） | 写结果现状 | 后端对齐 | 残留问题 |
| --- | --- | --- | --- | --- |
| account | `AccountPorts` 单接口聚合 10 方法（featureFlags / profile / preferences / modelDefaults / promptTemplates / agentMemory / feedbacks / referralOverview / referralRecords / exportDiagnostics） | `exportDiagnostics` 返 `Promise<{bundleId}\|null>`；多个读返 `T\|null` | featureFlags→policysettings；profile/偏好/头像→identity；referral→billing；modelDefaults/templates/memory/feedbacks→后端模块缺口 | 依赖袋（FE712-02）；写返回未分类；clipboard 直连；feature 内缺省工厂 `api/unavailable.ts` |
| admin | `AdminPorts` 单接口 30 方法，A–H 八轴 | 全部读返 `AdminListPage\|null` / `AdminRow\|null` | A→identity；B→channeladmin+logicalmodel；C→billing；D→skills/tools（缺口）；E→电商模块缺口；F→policysettings/assets；G→audit/模块缺口；H→分析模块缺口 | 依赖袋（FE712-03）；路由耦合 `useLocation`/`Link`；读 null 未区分；缺省工厂 `api/unavailable-ports.ts` |
| agent | `AgentTransport` 8 轴 + `AgentPorts`（transport + accountScope） | `decideApproval` 返 `Promise<void>`；其余返回快照 / 列表 /  receipt | 会话/消息/订阅/审批→agent SDK（后端缺口）；`listModels`→logicalmodel；`listSkills`→skills（缺口）；`listSessions`→agent SDK | 端口落点偏离（FE712-04）；依赖袋；设备 IO（对象 URL/下载/clipboard/视口）；缺省工厂 `api/unavailable-ports.ts` |
| assets | 轴分组：`AssetCatalogPort`/`AssetQuotaPort`/`AssetIngestPort`/`AssetAccessPort`/`AssetDeletionPort`/`AssetProbePort`/`ArkCertifyPort`/`ExternalSourcePort`；聚合 `AssetsPorts` | 删除/还原/净化返 `DeleteResult`/`void`；上传返 DTO | 六轴→assets 包；ark/external→外部集成缺口 | 整域 `available` 布尔（FE712-05）；轴级 null 与整域布尔模式混用；缺省工厂 `api/unavailable-ports.ts` |
| creation | `CreationPorts` 单接口 10 轴 | `submitGeneration` 返 `{taskId}\|null`；`rename/delete` 返 `boolean`；`export`/`handoff` 返 `string\|null`/`CanvasHandoff\|null`；`welcomeEnabled` 返 `boolean` | templates→模块缺口；models→logicalmodel；submit→generation+task（缺口）；history→模块缺口；quote→billing；handoff→canvas 回调；welcome→policysettings | 整域 `available`；依赖袋；写返回含糊；跨域交接混端口；hook 层传播；缺省工厂 `api/unavailable-ports.ts` |
| drama | 9 读/写轴：`DramaProjectReadPort`/`EpisodeReadPort`/`CastReadPort`/`InboxReadPort`/`QueueReadPort`/`ModelCatalogPort`/`QuotePort`/`ProjectCommandPort`/`EpisodeCommandPort`；页面 DI `DramaWorkspacePorts`；回调 `DramaCanvasHandoff` | 命令返判别联合（`CreateProjectResult` 等）；`getProject` 仍返 `DramaProject\|null` | 读轴→模块缺口；models→logicalmodel；quote→billing；命令→模块缺口 | 读 null 残项（FE712-10）；`handoffToCanvas` 已移出端口改 `onHandoff` 回调；`onNavigate` 由 app 注入 |
| ecommerce | 7 轴：`EcommerceCatalogPort`/`AssetPort`/`GenerationPort`/`ProjectPort`/`QuotePort`/`DeliveryPort`/`NavigationPort`；`accountScope` 独立 | 写/动作统一 `EcommerceResult<T>`（reason ∈ unavailable/validation/conflict/notFound/unknown） | catalog→模块/logicalmodel；pick→assets；generation→generation+task（缺口）；project→模块缺口；quote→billing；delivery→assets/本地；navigation→app 回调 | 已收口；无 advisory 命中 |
| shortplay | 5 轴：`ShortplayProjectPort`/`AssetPort`/`SettingsPort`/`VocabPort`/`CanvasPort` | `createProject`/`saveSettings` 返 DTO；删除/提取/出图出音返 `void` | projects/assets/settings/vocab→模块缺口；models→logicalmodel；canvas→canvas 回调 | 整域 `available`；hook 写返回 boolean/null；跨域画布动作混端口；缺省工厂 `api/unavailable-ports.ts` |
| skills | `SkillsPorts` 单接口 11 轴 | `installSkill` 返 `{skillId}\|null`；`update/toggle*/setPluginEnabled/savePluginSettings` 返 `boolean`；`saveSkillFiles` 返 `{revision,conflict}\|null`；`getSkillDetail` 返 `SkillItem\|null` | 技能/详情/安装/IDE→skills（缺口）；插件→模块缺口；分类→模块缺口 | 整域 `available`；依赖袋；写返回含糊并传播 hook；缺省工厂 `api/unavailable.ts` |
| tasks | 4 轴：`TaskCatalogPort`/`TaskActionPort`/`TaskSyncPort`/`TaskCatalogMetaPort`；聚合 `TasksPorts` | `retry`/`recoverMedia` 返 `TaskItem`；`cancel`/`setSync` 返 `void`/DTO；`exportDiagnostics` 返 `{bundleId}\|null` | 全轴→task（后端缺口）；models/canvases 目录→logicalmodel/模块 | 整域 `available`；写返回未完全分类；clipboard + visibilityState 直连；缺省工厂 `api/unavailable-ports.ts` |
| workbench | 7 轴：`WorkbenchCatalogPort`/`AssetsPort`/`GenerationPort`/`QuotePort`/`OutputPort`/`ReferencePort`/`NavigationPort`；`accountScope` 独立 | 判别联合 `WorkbenchActionOutcome`/`SubmitOutcome`/`ReferenceOutcome` | catalog→模块/logicalmodel；pick→assets；generation→generation+task（缺口）；quote→billing；output→assets；reference→assets；navigation→app 回调 | 已收口；无 advisory 命中 |
| canvas（只读不改） | `CanvasTransport`/`CanvasClock`/`CanvasProjectionStore`/`CanvasFileSink`/`CanvasViewportPreferenceStore`；聚合 `CanvasSessionPorts` | `apply` 返分类化 `Receipt` | canvas 域 wire（`services/api/canvas.ts`）；运行态回写 Surface=program | 既有 IO 直读留 owner 清理（FE712-11）；本报告不触碰 |

**装配现状**：`app/providers/app-providers.tsx:23–32` 挂 Theme → Tooltip → QueryClient → CanvasSession；仅 canvas 接真实 transport（`canvas-session.tsx:30–51`，DEV 可切 fake）。其余域路由文件只传初始参数 / `onNavigate`（`ecommerce-route.tsx:25`、`drama-route.tsx:40,49,61,75`），尚未注入能力包适配器。

### 3.3 G26/G27 名册外 IO 直读点（生产代码，剔除测试夹具）

按收紧后 §7.13 分两类：**跨域同源原语**进 `foundation/device`；**单域私有观测**留所属域自己的端口 / 模块，不塞进通用端口。

#### 3.3.1 跨域同源原语 → 迁移点（非 canvas，本轮可改）

| 域 | 文件:行 | 符号 / 行为 | 目标设备轴 |
| --- | --- | --- | --- |
| account | `hooks/use-copy-text.ts:14` | `navigator.clipboard` | clipboard |
| agent | `hooks/use-agent-panel-layout.ts:53` | `window.innerWidth` / `innerHeight` 读视口尺寸 | viewport（窗口尺寸） |
| agent | `hooks/use-copy-text.ts:21–22` | `navigator.clipboard` 写文本 | clipboard |
| agent | `hooks/use-debug-export.ts:16,17,21` | `URL.createObjectURL`、`document.createElement('a')`、`URL.revokeObjectURL`（导出文件） | download+objectUrl |
| tasks | `hooks/use-copy-text.ts:14` | `navigator.clipboard` | clipboard |
| tasks | `hooks/use-visibility-refresh.ts:16` | `document.visibilityState === 'visible'` | visibility |

#### 3.3.2 单域私有观测 → 留 canvas 域内（本轮不动，记 FE712-11 / FE713-05）

| 域 | 文件:行 | 符号 / 行为 | 归类 |
| --- | --- | --- | --- |
| canvas | `hooks/use-canvas-clipboard.ts:10` | `navigator.clipboard.writeText` | clipboard 属通用原语；canvas 处随 owner 批次改走 device 端口，本轮不改 |
| canvas | `hooks/use-theme-signature.ts:14,16,25` | `MutationObserver` 观察 documentElement class；`classList.contains('dark')` 直读主题态 | 单域私有观测；主题态由 theme provider 订阅下发，不直接读 `classList`（G27） |
| canvas | `ui/canvas-mini-map.tsx:50,164` | `getComputedStyle(document.documentElement)` 读 CSS 变量；`window.devicePixelRatio` | 单域私有帧探针观测，留 canvas 域内端口 / 模块，不进 foundation/device |

- 扫描口径：`navigator.clipboard`、`URL.createObjectURL/revokeObjectURL`、`document.createElement`、`innerWidth/innerHeight`、`devicePixelRatio`、`getComputedStyle`、`MutationObserver`、`visibilityState`、`classList.contains/add/toggle/remove`；命中于 `*.test.tsx` 的均为夹具（happy-dom / 桩对象），不计入存量。
- 设备端口只收 I/O 原语：不含 toast / i18n 文案 / 重试 / 权限提示；"何时复制、何时 revoke、复制后提示什么"等编排与生命周期留在各 feature hook。
- `web/src/services/api/http.ts` 与 `services/storage/*` 是既有 IO 适配落点（G4/G25 名册内），不属于 §7.13 所指"散落在 feature 的设备 IO"；其迁 foundation 事宜见 §4.1.5。

---

## 4. 落地设计

### 4.1 基础包 `web/src/foundation/`

#### 4.1.1 目录形状

现状：`result/`、`http/` 已落地；`device/`、`clock-id/` 待 F1 补建；`storage/` 口径上归 foundation，但迁移受本轮禁碰边界约束，暂缓并记债（§4.1.5、FE713-01）。

```text
web/src/foundation/
├── result/                # 已落地：判别联合纯类型 Result<T,E> + ok/err 辅助函数
├── http/                  # 已落地：信封解包 + HttpError + FetchLike；services/api/http.ts 转发门面
├── device/                # 待 F1：跨域同源设备原语端口 + 浏览器唯一适配器 + fake
│   ├── ports.ts           #   纯类型，无浏览器 API 引用
│   ├── browser-device.ts  #   浏览器唯一适配器实现（浏览器 API 只允许出现在此文件）
│   └── fake-device.ts     #   测试 fake（可伪造剪贴板 / 下载 / 视口 / 可见性）
├── clock-id/              # 待 F1：now()、newOpId()（crypto.randomUUID 封装）纯函数
└── （暂缓）storage/       # 本地存储适配；待 canvas 边界放开后迁入，见 §4.1.5
```

#### 4.1.2 设备 IO 端口轴设计（跨域同源原语，按轴拆窄接口）

按 §7.12 ② 一条能力轴一个接口；**不做万能 `Device` 服务**。设备端口只收本包自有原始类型（`string`/`Blob`/`number`/`boolean`），不引用任何 feature / 能力包类型。入 `foundation/device` 的仅限**被多个域以相同形状消费、无业务私有语义**的宿主原语。

| 端口轴 | 接口签名（草案） | 覆盖的存量 IO（非 canvas） |
| --- | --- | --- |
| 剪贴板 `ClipboardPort` | `writeText(text: string): Promise<Result<void, ClipboardFailure>>`；`readText(): Promise<Result<string, ClipboardFailure>>` | account / agent / tasks clipboard |
| 下载 + 对象 URL `DownloadObjectUrlPort` | `saveBlob(filename: string, blob: Blob): void`；`saveText(filename: string, content: string, mime: string): void`（封装 `createObjectURL`/`createElement`/`revokeObjectURL`） | agent `use-debug-export` |
| 可见性 `VisibilityPort` | `visibility(): 'visible' \| 'hidden'`；`subscribeVisibility(listener: (v: 'visible' \| 'hidden') => void): () => void` | tasks `use-visibility-refresh` |
| 视口 `ViewportPort` | `viewportSize(): { width: number; height: number }`；`devicePixelRatio(): number` | agent 窗口尺寸 / dpr |

设计约束：
- `device/ports.ts` 只含类型与方法签名，**不出现** `window`/`document`/`navigator`/`URL` 引用；浏览器 API 只在 `browser-device.ts` 实现内。
- 端口轴按需注入：消费方只拿自己需要的那个端口，不接收整包设备依赖袋（与 §7.12 ② 同口径）。
- **只收原语，不收业务动作**：端口不含 toast / i18n 文案 / 重试 / 权限提示；"何时复制、何时 revoke、复制后提示什么"等编排与生命周期留在各 feature hook。
- **不进通用端口的单域私有观测**：canvas 帧探针的 dpr / `getComputedStyle` / `MutationObserver`、主题态 `classList` 读取，留在所属域自己的端口 / 模块，不塞进 foundation/device；主题态由 theme provider 订阅下发。
- **热路径约束**：canvas 等逐帧阶段禁止每帧调 hook / 读 context；基础数据在初始化或 resize 边界读一次并缓存，或由运行时装配时一次性注入。

#### 4.1.3 存储端口轴（暂缓迁入，口径预留）

| 端口轴 | 签名（草案） | 说明 |
| --- | --- | --- |
| `LocalKvPort`（同步偏好） | `load(scope: string, key: string): string \| null`；`save(scope: string, key: string, raw: string): void` | localStorage 封装；隐私模式 / 配额满静默降级为 null / 不抛错；对应 `viewport-preference-local.ts` |
| `LocalForagePort`（异步大对象 / 草稿 / 投影） | `load<T>(scope: string, key: string): Promise<T \| null>`；`save<T>(scope: string, key: string, value: T): Promise<void>` | localforage 封装；对应 `projection-localforage.ts` |

- 按 `(scope, key)` 组合 key 的薄适配器（canvas 投影边、视口偏好形状）落 **app/ 装配层**，不进 foundation；foundation 不认识 `canvasId`/投影 DTO。
- 草稿 / 大对象归 localforage，小配置归 localStorage（§7.5 状态三分），端口实现内部分流，消费方不选介质。
- 本轮存储适配仍留在 `services/storage/*`；迁入时机与条件见 §4.1.5。

#### 4.1.4 app 注入方式

- 单一 `DeviceProvider`（落 `app/providers/`，集成者独占）：启动时构造浏览器适配器实例，经 React Context 下发；feature 在 hook 内经 `useDevice()`（或等价注入点）取用所需轴端口。
- **不做 prop drilling / 全局 mock**：跨组件不逐层透传端口实例；测试替换 provider 即可伪造设备，不在 hook 内挂全局 mock 对象。
- 注入边界：feature 只消费端口回调 / 接口实例，不在 hook 内 import 浏览器适配器实现；适配器实现的 import 只出现在 `app/` 与 foundation 内部（G32）。
- 存储适配后续由 app 装配实例化，按域端口注入（canvas `projection`/`viewportPreference`）。
- 时钟 / ID：`now()`/`newOpId()` 为纯函数，可直接由消费方调用；`crypto.randomUUID` 不直进 feature（G4 名册）。

#### 4.1.5 http / storage 归位处置（受本轮禁碰边界约束）

本轮严禁修改 `web/src/features/canvas/**`。`services/api/http.ts` 的唯一消费方是 `features/canvas/api/http-transport.ts`（含测试）；`services/storage/projection-localforage.ts`、`viewport-preference-local.ts` 携带 canvas 私有形状 / key 组合。据此给出独立可行处置：http 采用"实现归 foundation + services 转发门面"的双落点，不触碰 canvas 导入；storage 暂缓。

| 旧文件（现 services/） | 本轮处置 | 迁向 / 条件 | 调用方迁移点 |
| --- | --- | --- | --- |
| `services/api/http.ts` | **实现已归 `foundation/http/`**；本文件保留唯一转发门面，不删；不在门面内复制解包逻辑 | `@/foundation/http`；后续 canvas owner 批次把 `features/canvas/api/http-transport.ts`、`http-transport.test.ts` 导入改指 foundation 后，删除本门面 | 迁移时 `features/canvas/api/http-transport.ts:12`、`http-transport.test.ts:2` 改导入路径（本轮不动） |
| `services/storage/file-download.ts` | **可迁入** `foundation/device/browser-device.ts`（`DownloadObjectUrlPort` 实现）；消费方仅 `app/providers/canvas-session.tsx`，不触碰 `features/canvas/**` | `@/foundation/device` | `app/providers/canvas-session.tsx:3,48` 改导入；canvas `CanvasFileSink` 端口形状不变 |
| `services/storage/projection-localforage.ts` | **暂缓迁移**：投影边形状 / key 组合是 canvas 私有；通用 localforage 适配留待后续批次 | `@/foundation/storage` + `app/` 薄适配（后续） | `app/providers/canvas-session.tsx:4,47`（后续改导入） |
| `services/storage/viewport-preference-local.ts` | **暂缓迁移**：偏好形状 / key 组合是 canvas 私有；同步 kv 适配留待后续批次 | `@/foundation/storage` + `app/` 薄适配（后续） | `app/providers/canvas-session.tsx:5,49`；`features/canvas/model/viewport-preference.ts:9` 注释（后续同步，本轮不动） |
| `services/api/canvas.ts` | **保留**为 canvas 域 wire 合同（G25 例外）；不迁 foundation | `@/services/api/canvas` | 无（现有 import 不变） |
| `lib/markdown.ts` | 保留纯函数于 `lib/` | `@/lib` | 无 |

**推荐**：http 已按"实现归 `foundation/http`、`services/api/http.ts` 保留转发门面"落地，不碰 canvas 导入；storage 暂缓，随 canvas owner 批次一并迁入。F1 先把 `foundation/device` + `clock-id` 落地并接通非 canvas 直连点；避免在禁碰边界内留半迁移状态。归位后 `services/` 职责收敛为后端能力包 HTTP 适配器落点（§7.12 ⑤）；foundation 不反向 import services。

### 4.2 能力包 `web/src/capabilities/<name>/`

#### 4.2.1 包模板（每个能力包固定四件套）

```text
web/src/capabilities/<name>/
├── contracts.ts    # 与后端能力面一致的 DTO / 错误分类（reason 词表）；纯类型 + 常量
├── ports.ts        # 客户端端口接口（按能力轴；只收本包自有原始类型）
├── adapter.ts      # 真实 HTTP 适配器：调后端端点，做 DTO ↔ 端口类型、错误分类翻译
└── adapter.test.ts # 窄测：信封解包、reason 映射、缺字段/畸形响应分类化；fake fetch 注入
```

包纪律（§7.13 + §7.12）：
- **不含 JSX**：无 `.tsx`、无 React import、无组件 / 状态仓创建。
- **不 import features**：不引用 `@/features/*` 任何层；不夹带业务域语义（顺序、补偿、域词汇表）。
- **合同不造第二套**：DTO 字段名 / reason 取值对齐后端 `api/contract.go`/`errors.go`；后端缺合同或端点时，在包内标注缺口，**不**前端自拟后端合同。
- **端口只收自有类型**：端口参数 / 返回值不用别域 DTO、不用后端能力包具名类型的直引；跨域引用经 app 注入的本域端口（§7.12 ②）。
- **适配器只做翻译**：DTO 与错误分类映射；不在能力包内重算单价 / 判权限 / 拼资源 URL / 做幂等键（§3.1 越界判据同口径）。
- 能力包之间**不互相 import 实现**；跨能力协作经 `app/` 装配注入。
- **HTTP 底座**：适配器的信封解包 / `HttpError` 依赖 `foundation/http`；`services/api/http.ts` 是其转发门面（FE713-01）；能力包内不复制解包逻辑，不直连门面以外的实现。

#### 4.2.2 首批落地清单

| 能力包 | 后端合同成熟度 | 前端消费方 | 本轮动作 | 理由 / 暂缓项 |
| --- | --- | --- | --- | --- |
| `identity` | HTTP 面齐备（§2.2）；`Authenticator` 账号工作流 DTO 完整 | `app/auth-scene`（登录 / 验证码 / 找回 / OAuth 摘要）；`features/account`（profile / 偏好 / 头像） | 建 `contracts.ts`（会话 / 资料 / 验证码 / OAuth DTO + reason 词表，对齐 identity 错误哨兵）、`ports.ts`（账号工作流端口轴）、`adapter.ts`（`/identity/*` 适配）、窄测 | 首批。`TargetAuthorizer`/`WorkerGrantManager` 是服务端合同，前端端口不暴露；profile/偏好之外的模块缺口（模板 / 记忆 / 反馈）不在本包 |
| `assets` | HTTP 面齐备（§2.3）；六轴 DTO 完整 | `features/assets` 全轴；`features/ecommerce`/`workbench` `pickRefs` | 建 `contracts.ts`（Resource/Asset/QuotaStatus/Reservation/ProbeInfo 等 + reason）、`ports.ts`（catalog/quota/ingest/access/deletion/probe 轴）、`adapter.ts`（`/assets/*` 适配）、窄测 | 首批。ARK 认证 / 外部素材源属后端外部集成缺口，本包留端口形状不接实现 |
| `billing` | HTTP 面齐备（§2.4）；钱包 / 流水 / 报价 DTO 完整 | `features/account`（余额 / 流水 / 推广）；creation/drama/ecommerce/workbench `QuotePort` | **第二批只读脚手架**：`contracts.ts` + 只读端口 + 只读 adapter（钱包账户 / 流水 / 报价）；写订单 / 退款不暴露 | 报价输入依赖 logicalmodel 目录定型；写链路是服务端受信装配，前端不发起。本轮先留包结构与只读面，不接创作流 |
| `logicalmodel` | 目录读 HTTP 面有（§2.6）；模型 / 修订 / SKU DTO 完整 | 各域 `listModels` / `ModelCatalogPort` | **第二批只读脚手架**：目录读端口 + adapter；管理写面不进前端包 | 路由解析 `Router.Resolve` 是服务端选路合同；前端只消费目录投影 |
| `policysettings` | 管理面 HTTP 有（§2.8）；面向用户快照读端点缺 | `features/account` featureFlags；`features/creation` welcomeEnabled | **暂缓**：只登记缺口；待后端用户侧策略快照读面落地后建包 | 前端消费端口未定型；管理面不直连 feature |
| `audit` | 管理面 HTTP 有（§2.9）；前端无消费方 | admin 日志视图（未来） | **暂缓**：不建前端包 | 待 admin 端口按轴拆分后对接 |
| `channeladmin` | 管理面 HTTP 有（§2.10）；前端无消费方 | admin 渠道 / 模型管理（未来） | **暂缓**：不建前端包 | 同上 |
| `generation` | 无 HTTP 面（§2.5），内部 Engine 合同 | 经 task 链路，不直连 | **前端不建包**；记后端缺口（task 能力包 + 提交/进度/产物回填面） | 前端不持有 Engine 合同 |
| `provider` | 无 HTTP 面（§2.7） | 上行链路内部 | **前端不建包** | 纯服务端执行器 |
| `protocol` | 无 HTTP 面（§2.11） | 上行链路内部 | **前端不建包** | 纯服务端注册表 |
| `task` / `eventbus` / `skills` / `tools` | 后端能力包未建（§2.13） | tasks / agent / skills 等 | **前端不建包**；端口保留占位与判别联合；待后端合同落地后再建对应 capability 包 | 后端缺口先行登记，前端不预制假链路 |

### 4.3 域端口轴 ↔ 后端能力包对齐表与迁移顺序

#### 4.3.1 逐条对齐

| 域端口轴 | 后端能力包 / 端点 | 对接状态 | 备注 |
| --- | --- | --- | --- |
| account `getFeatureFlags` | policysettings（用户侧快照读面，后端缺口） | 待后端面 | 不直连设置表 |
| account `getProfile` / `getPreferences` / 头像更新 | identity `/identity/profile`、`/identity/avatar` | 可对接 | 经 `capabilities/identity` adapter |
| account `getModelDefaults` / `getPromptTemplates` / `getAgentMemory` / `getFeedbacks` | 后端业务模块 / 未建能力包 | 缺口 | 不在 identity 包内编造 |
| account `getReferralOverview` / `getReferralRecords` / `exportDiagnostics` | billing `/billing/referral/*`、`/billing/ledger`；诊断包缺口 | 部分对接 | 推广绑定经 billing `BindReferral` |
| admin A 轴（users/groups/loginLogs/emailLogs/feedbacks） | identity；audit | 待 admin 端口拆轴 | 日志读经 audit `Recorder.Query` |
| admin B 轴（channels/models） | channeladmin；logicalmodel | 待对接 | 管理写面仅 admin |
| admin C 轴（payments/creditOperations/redeemCodes/referral） | billing | 待对接 | 只读为主 |
| admin D 轴（plugins/tools/pose/skills/categories/prompts） | skills/tools（后端缺口） | 缺口 | 待后端能力包 |
| admin E 轴（电商配置 / 知识 / 技能 / 分类） | 电商业务模块（缺口） | 缺口 | — |
| admin F 轴（policySetting/storageResources） | policysettings；assets | 待对接 | — |
| admin G 轴（announcements/banner/lessons） | 业务模块 / audit（缺口） | 缺口 | — |
| admin H 轴（分析看板） | 业务模块（缺口） | 缺口 | — |
| agent 会话 / 消息 / 订阅 / 审批 | agent SDK（后端缺口 B-02/B-04/B-06） | 缺口 | 端口保留 |
| agent `listModels` | logicalmodel `/api/models` | 可对接 | 目录读 |
| agent `listSkills` | skills（后端缺口） | 缺口 | — |
| agent `listSessions` | agent SDK（缺口） | 缺口 | — |
| assets 六轴（catalog/quota/ingest/access/deletion/probe） | assets `/assets/*` | 可对接 | 经 `capabilities/assets` adapter |
| assets ark / external | 外部集成（后端缺口） | 缺口 | 端口形状保留 |
| creation `listTemplates` | 业务模块（缺口） | 缺口 | — |
| creation `listModels` | logicalmodel | 可对接 | 目录读 |
| creation `submitGeneration` | generation + task（缺口） | 缺口 | 经 task 链路，不直连 generation |
| creation `listHistory` / `renameConversation` / `deleteConversation` / `exportConversation` | 业务模块（缺口） | 缺口 | — |
| creation `estimateQuote` | billing `Quoter.Quote` | 可对接（第二批） | 报价只读 |
| creation `handoffToCanvas` | canvas 回调（app 注入） | 跨域动作 | 不在生成端口 |
| creation `welcomeEnabled` | policysettings（用户侧面缺口） | 待对接 | — |
| drama 读轴（project/episode/cast/inbox/queue） | 业务模块（缺口）；inbox 未来 eventbus | 缺口 | — |
| drama `listModels` | logicalmodel | 可对接 | 目录读 |
| drama `estimateQuote` | billing | 可对接（第二批） | — |
| drama 命令轴（project/episode 写） | 业务模块（缺口） | 缺口 | — |
| ecommerce `list*` catalog | 业务模块 / logicalmodel | 部分对接 | — |
| ecommerce `pickRefs` | assets | 可对接 | — |
| ecommerce `GenerationPort` | generation + task（缺口） | 缺口 | — |
| ecommerce `ProjectPort` | 业务模块（缺口） | 缺口 | — |
| ecommerce `QuotePort` | billing | 可对接（第二批） | — |
| ecommerce `DeliveryPort` | assets / 本地下载 | 部分对接 | 下载经 device 端口 |
| ecommerce `NavigationPort` | app 回调（跨域导航） | 装配注入 | 非能力端口 |
| shortplay 项目 / 资产 / 设置 / 词汇轴 | 业务模块（缺口） | 缺口 | — |
| shortplay 模型槽目录 | logicalmodel | 可对接 | 目录读 |
| shortplay `ensureEpisodeCanvas` | canvas 回调（app 注入） | 跨域动作 | — |
| skills 全轴 | skills/tools（后端缺口） | 缺口 | — |
| tasks 全轴 | task（后端缺口）；目录元信息 logicalmodel | 缺口 | — |
| workbench catalog | 业务模块 / logicalmodel | 部分对接 | — |
| workbench `pickRefs` | assets | 可对接 | — |
| workbench `GenerationPort` | generation + task（缺口） | 缺口 | — |
| workbench `QuotePort` | billing | 可对接（第二批） | — |
| workbench `OutputPort` / `ReferencePort` | assets | 部分对接 | 产物下载经 device 端口 |
| workbench `NavigationPort` | app 回调 | 装配注入 | — |

#### 4.3.2 迁移顺序（批次）

1. **批次 F1：foundation 落地（非 canvas 范围）**。`device/`、`clock-id/` 补建（`result/`、`http/` 已落地）；非 canvas 直连点（account/agent/tasks）改走 device 端口；`file-download.ts` 迁入 device 适配器。`storage/` 暂缓迁移（§4.1.5，FE713-01）；不触碰 `features/canvas/**`。窄测 + 守卫绿。
2. **批次 F2：首批能力包**。`capabilities/identity`、`capabilities/assets` 四件套；app 装配接 identity 账号工作流与 assets 六轴适配器；三域（ecommerce/drama/workbench）已重构端口经 app 适配器接到对应能力包；窄测覆盖 reason 映射。
3. **批次 F3：只读脚手架**。`capabilities/billing`、`capabilities/logicalmodel` 只读端口 + adapter；不接创作流写链路。
4. **批次 F4：域端口整形**（按域串行，见 §7 分包）。account / admin / agent / creation / shortplay / skills / tasks 去整域 `available`、拆依赖袋、写返回判别联合、设备 IO 改走 foundation 端口；未重构域的 feature 内缺省工厂迁出 app 或删除。
5. **批次 F5：守卫加固**。G28–G33 落地；G26/G27 存量清零后升硬判；复核 adapter 落点。

### 4.4 依赖方向守卫规则（按性质，不设数量闸门）

#### 4.4.1 规则清单

| 编号 | 规则（性质） | 机械判定逻辑 | 级别 | 夹具方案 |
| --- | --- | --- | --- | --- |
| G28 | **foundation 不反向依赖**：`foundation/**` 不得 import `@/features/*`、`@/capabilities/*`、`@/app/*`，也不得 import `@/services/*` 实现 | 扫 `foundation/**` import 规范；命中上述前缀即红；foundation 内部相对互引放行 | 硬判 | 临时目录负例：`foundation/x.ts` 内 `import { … } from '@/features/account'` → 非零；删除该 import → 零 |
| G29 | **capabilities 方向 + 包间禁互引实现**：`capabilities/**` 不得 import `@/features/*`、`@/app/*`；能力包之间不得 import 实现（`@/capabilities/<other>`）；只允许 `@/foundation/*` 与本包内相对路径 | 扫 import 前缀：跨 capability 包实现引用即红；`import type` 引用同族类型放行（与 G19 同口径） | 硬判 | 负例：`capabilities/assets/adapter.ts` import `@/capabilities/identity/…` → 非零；改为经 app 注入或删除 → 零 |
| G30 | **capabilities 禁 JSX / 业务语义**：`capabilities/**` 不得含 `.tsx`、不得 import `react`、不得出现组件 / 仓创建 | 扩展名 + `react` import 扫描；含 JSX 语法即红 | 硬判 | 负例：`capabilities/identity/ui.tsx` → 非零；移除 JSX / 迁出 → 零 |
| G31 | **feature 不直连能力包实现**：`features/**` 不得 import `@/capabilities/*` 实现；仅允许 `import type` 引用能力包契约 / 端口类型 | 扫 feature import：值导入 `@/capabilities/…` 即红；`import type` 放行 | 硬判 | 负例：`features/account/hooks/use-x.ts` 值导入 `@/capabilities/identity/adapter` → 非零；改 `import type` 或经 app 注入 → 零 |
| G32 | **浏览器/设备 API 白名单落点**：`window`/`document`/`navigator`/`URL`/`Blob`/`MutationObserver`/`getComputedStyle` 等浏览器符号只允许出现在 ① `foundation/device` 唯一浏览器适配器实现文件，或 ② 已登记的**单域私有观测适配点**（IO 名册，按域登记）；端口声明文件（`ports.ts`）与纯类型文件零浏览器 API | 按文件路径白名单 + 名册校验：`*/ports.ts`、`*/result.ts`、`contracts.ts` 内出现浏览器符号即红；未登记落点的 feature/hook 直连即红；名册内单域适配点放行 | 硬判（起步可先 advisory 一轮，随存量清零转硬） | 负例：`foundation/device/ports.ts` 内引用 `window` → 非零；移到 `browser-device.ts` → 零。负例：未登记的 feature hook 直连 `navigator.clipboard` → 非零；改走 device 端口或登记进名册 → 零 |
| G33 | **适配器落点复核**：真实 HTTP / IO 适配器只允许落在 `app/`、`capabilities/<name>/adapter.ts`、`services/api/*` 线合同；feature `api/` 仅可导入 `services/api` 线合同（沿用 G25 例外） | 沿用 G25 子层 × import 前缀白名单；补充 `capabilities/*/adapter.ts` 为合法落点 | 硬判 | 复用 G25 夹具；负例 feature hooks 直连 services 实现 → 非零 |

#### 4.4.2 与现有规则的衔接

- G19（跨域门面纯度）、G21（端口类型纯洁）、G25（适配器落点）已硬判；G28–G33 是 §7.13 包边界在新目录上的同向延伸，不重复造判据。
- G20（端口落点）、G22a（整域 available）、G22b（轴混合）、G23（路由耦合）、G24（写返回）、G24b（读 null）、G26（名册外 IO）、G27（主题态直读）维持 advisory；对应存量清零后逐项升硬判（§4.4.3）。
- 所有新规则**不设**端口数 / 接口数 / 文件数 / 行数闸门；词表命中只进观测。

#### 4.4.3 G26 / G27 转硬判条件

- **G26 转硬判**：① §3.3.1 跨域同源原语直连点（account/agent/tasks）全部改走 `foundation/device` 端口；② device 四轴（clipboard / download+objectUrl / visibility / viewport）补齐；③ 守卫 G32 落地并绿。满足后 G26 由 advisory 升硬判，名册外符号出现即红。
- **单域私有观测不阻塞 G26**：canvas 帧探针 dpr / `getComputedStyle` / `MutationObserver` 留域内端口 / 模块，登记进 IO 名册后不在 G26 判红；canvas 侧 clipboard 直连随 owner 批次改走 device 端口（FE712-11）。
- **G27 转硬判**：① canvas `use-theme-signature.ts` 的 `MutationObserver` + `classList.contains` 直读改为 theme-provider 订阅下发；② 全 feature 扫描无 `classList` 主题态直读；③ G14 既有主题单一实现规则保持。满足后 G27 升硬判。
- canvas 域在其 owner 批次自行清理（FE712-11）；其余域随 F4 批次清零。

### 4.5 夹具机制（沿用 `web/scripts/guard.test.ts`）

- 静态方向规则（G28/G29/G31/G33）：复用 `guard.mjs --root <dir>` 临时目录 + 单文件负例；先写违规断言非零，删除违规导入断言零。
- 纯签名 / 端口规则（G30/G32）：内联源码字符串走纯解析函数（仿 `design-tokens.test.ts`），断言扩展名 / 浏览器符号 / react import 命中。
- 共享违规树 `web/scripts/fixtures/violations/src/features/{alpha,beta}/**` 可增补 foundation/capabilities 负例目录；负例符号不复用生产域真实名；测试不读真实源码断言业务内容（真实源码只跑零违规基线）。
- 每条新规则至少一条"写错就红、删掉即绿"夹具；advisory 规则夹具要求"出现 → 清理后消失且始终退出 0"。

---

## 5. 债务台账（FE712 续 + FE713 新增）

> 级别：除标注硬门禁外均为**软门禁**（不阻塞当前 `guard`/`verify`；advisory 只进观测清单）。端口未分类、适配器未接线属软门禁，**接线真实适配器前必须清零或逐项评审**。安全边界 / owner 归属 / 计费退款 / 幂等 / 数据完整性等硬门禁不适用本批前端结构项。

### 5.1 FE712 现有条目更新口径

| ID | 归属 | 更新要点 |
| --- | --- | --- |
| FE712-01 | account | 路由耦合（`useSearchParams`）待 F4 改 app 注入 `section` 初始值 + `onSelectSection` 回调；G23 转硬条件之一 |
| FE712-02 | account | 依赖袋 + 写返回含糊 + 读 null + clipboard；F4 拆账号 / 偏好 / 模型默认 / 模板 / 记忆 / 反馈 / 推广 / 诊断轴；adapter 移 app 或 `capabilities/identity`、`billing` |
| FE712-03 | admin | 路由耦合 + 依赖袋 + 读 null；F4 按配置域 / 能力轴拆；pathname 与导航由 app 注入；adapter 移 app |
| FE712-04 | agent | 端口落点 `api/ports.ts` → `model/ports.ts`；transport 8 轴拆分；设备 IO 按 F1 端口化；adapter 移 app |
| FE712-05 | assets | 去整域 `available`，轴级可选端口；统一 ark/external 轴级 null 模式；adapter 移 `capabilities/assets` |
| FE712-06 | creation | 去 `available`；拆目录 / 生成 / 会话 / 历史 / 欢迎门禁轴；写返回判别联合；handoff 改 app 回调；adapter 移 app |
| FE712-07 | skills | 去 `available`；拆技能目录 / 详情 / 安装 / IDE / 插件轴；写返回判别联合；adapter 移 app（后端 skills 包落地后） |
| FE712-08 | tasks | 去 `available`；拆目录 / 动作 / 同步 / 元信息轴；写返回判别联合；clipboard / visibilityState 走 foundation 端口；adapter 移 app（后端 task 包落地后） |
| FE712-09 | shortplay | 去 `available`；拆项目 / 素材 / 设置 / 词汇 / 画布轴；跨域动作改 app 回调；hook 写结果分类化；adapter 移 app |
| FE712-10 | drama | 读 null 残项：`getProject` 合同定型后改分类读结果或明确 null 仅表"不存在" |
| FE712-11 | canvas（只读不改） | G23/G26/G27 既有 IO 直读留 canvas owner 自身批次清理；其中帧探针 dpr/`getComputedStyle`/`MutationObserver` 与主题态 `classList` 属单域私有观测，留域内端口/模块（登记 IO 名册）；clipboard 属通用原语，随 owner 批次改走 device 端口；不阻塞其它域；本报告不触碰 `features/canvas/**` |

### 5.2 本轮新缺口条目（FE713）

| ID | 证据路径 | 根因 | 归属 | 影响路径 | 临时方案 | 硬/软门禁 | 退出条件 | 负责人 |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| FE713-01 | `web/src/services/api/http.ts`、`web/src/services/storage/*`（§3.1）；`web/src/foundation/{result,http}/**`（已落地） | 基础包按 §7.13 切分中：设备原语 / 时钟 ID 底座尚缺；浏览器存储适配留在 services。http 已用"实现归 foundation + services 转发门面"双落点；storage 迁移受禁碰 `features/canvas/**` 边界约束暂缓 | foundation 包 owner | 后续能力包适配器经转发门面暂用既有 HTTP 解包；feature 设备 IO 无端口可注；storage 形状未归一 | F1 补 `foundation/device`+`clock-id` 并接通非 canvas 直连点；storage 保留 services；不造半迁移状态 | 软门禁 | ① F1：`foundation/{device,clock-id}` 建包，非 canvas 直连点端口化；② canvas 边界放开后：`foundation/storage` 迁入，storage 旧文件删并，`features/canvas/api/http-transport.ts`、`viewport-preference.ts` 导入 / 注释迁移；③ 删除 `services/api/http.ts` 转发门面；`bun run guard`/`typecheck`/窄测绿 | foundation 包 owner |
| FE713-02 | `app/routes/ecommerce-route.tsx:21–27`、`drama-route.tsx:36–79`；`features/*/api/unavailable*.ts`（§3.2） | 能力包未建；三域重构端口尚无真实适配器接线；未重构域缺省工厂留在 feature 内 | app 装配 + 各域 owner | 页面只能走不可用占位；真实后端能力接不上；feature 夹带缺省实现 | 保留不可用占位与缺口文案；不造本地假成功链路 | 软门禁（接线前必须清零） | identity/assets 能力包 adapter 落 app；未重构域缺省工厂迁出 app 或删除；三域端口经 app 适配器接通 | app 装配 owner |
| FE713-03 | `backend/capability/` 缺 task/eventbus/skills/tools 目录（§2.13）；前端对应端口：`features/tasks/model/ports.ts:20–45`、`features/skills/model/ports.ts:20–63`、agent `subscribeEvents`/`listSkills` | 后端能力包未建，前端端口无合同 / 端点可对接 | 后端能力包 owner（前端登记） | tasks/skills/agent 订阅与目录链路无法落地；前端只能占位 | 端口保留判别联合与空态；不预制假提交链路 | 软门禁（后端缺口） | 后端 task/eventbus/skills/tools 合同 + HTTP 面落地；前端再建对应 `capabilities/*` 包并接通 | 后端能力包 owner |
| FE713-04 | `features/agent/api/ports.ts:51–75`；`features/agent/hooks/use-debug-export.ts:16,17,21`、`use-agent-panel-layout.ts:53`、`use-copy-text.ts:21–22` | 端口落点偏离约定；设备 IO 直连 hook；transport 多轴混合 | agent 域 owner | agent 面板多适配器接入被单 transport 绑定；设备 IO 无法单测伪造 | 现有 unavailable 语义保持 | 软门禁 | 端口归位 `model/ports.ts`；按会话 / 消息 / 订阅 / 审批 / 目录拆轴；设备 IO 走 foundation 端口；adapter 移 app | agent 域 owner |
| FE713-05 | canvas `hooks/use-canvas-clipboard.ts:10`、`use-theme-signature.ts:14,16,25`、`ui/canvas-mini-map.tsx:50,164`（§3.3.2） | canvas 并发会话既有实现早于 §7.12/§7.13 收紧口径；本轮约束禁止触碰 `features/canvas/**` | canvas 并发改动 owner | 帧探针观测 / 主题观测 / 剪贴板直读；单域私有观测需登记 IO 名册 | 保持现状，仅 G26/G27 观测；私有观测点进 G32 名册登记 | 软门禁 | canvas owner 自身批次：帧探针 dpr/`getComputedStyle`/`MutationObserver` 收敛到域内端口/模块并登记名册；主题态改 theme provider 订阅；clipboard 改走 device 端口；评估 G23/G26/G27 转硬判；不阻塞其它域 | canvas 并发改动 owner |

### 5.3 后端缺口备注（只记不改 backend）

- generation / provider / protocol 无 HTTP 面，前端不建包；上行链路待 task 能力包落地后贯通。
- policysettings / audit / channeladmin 前端消费端口未定型，能力包暂缓；不提前预留式建抽象（§3.1 准入判据：无自有不变量、单消费者私有语义、只增不删的抽象拒绝）。

---

## 6. 并行实施分包方案（写域零重叠）

> 粒度：4 个施工包 + 1 个集成者独占面。每包只在自己写域内改文件；共享文件（app 装配、i18n registry、守卫脚本、债务台账）由集成者独占或串行交接。

### 6.1 施工包 F1：foundation 设备 / 结果 / 时钟包（非 canvas 范围）

| 项 | 内容 |
| --- | --- |
| 写域目录 / 文件 | 新增 `web/src/foundation/device/**`、`web/src/foundation/clock-id/**`（`result/`、`http/` 已存在）；`services/storage/file-download.ts` 迁入 `foundation/device/` 适配器；调用方 `app/providers/canvas-session.tsx` 导入路径更新。**不动** `projection-localforage.ts`、`viewport-preference-local.ts`（暂缓，FE713-01）；`services/api/http.ts` 转发门面保持现状；**不动** `features/canvas/**` 任何文件 |
| 交付物 | foundation 设备 / 时钟包 + 浏览器设备适配器 + fake 测试；非 canvas 直连点（account/agent/tasks）改走 device 端口。守卫规则（G28/G32 骨架 + IO 名册机制）归 F4 统一落地，本包不并行改 `guard.mjs` |
| 验证命令（窄测） | `bun run typecheck`；`bun test foundation`（按包名过滤）；`bun run guard`；`bun run build` |
| 不允许 | 不改任何 `features/*/model/ports.ts` 签名；不接真实后端能力；不新增 feature 内设备 IO；不迁 storage；不碰 `features/canvas/**` |

### 6.2 施工包 F2：首批能力包（identity / assets）

| 项 | 内容 |
| --- | --- |
| 写域目录 / 文件 | 新增 `web/src/capabilities/identity/**`、`web/src/capabilities/assets/**`；app 装配接线 `web/src/app/providers/`（identity 会话 / 账号工作流、assets 六轴适配器）；三域既有端口消费方对接（ecommerce/drama/workbench 经 app 适配器） |
| 交付物 | 两包四件套（contracts/ports/adapter/adapter.test）；app 适配器实例化与注入；窄测覆盖信封解包与 reason 映射 |
| 验证命令（窄测） | `bun run typecheck`；`bun test capabilities`；`bun run guard`；`bun run build` |
| 不允许 | 不在能力包写 JSX / 业务编排；不复制后端单价 / 权限 / 幂等规则；不改后端合同 |

### 6.3 施工包 F3：域端口整形（按域串行，子包 F3-a…F3-g）

| 子包 | 域 | 写域 |
| --- | --- | --- |
| F3-a | account | `features/account/**`（ports/hooks/ui/unavailable 工厂） |
| F3-b | admin | `features/admin/**` |
| F3-c | agent | `features/agent/**`（含端口归位 `model/ports.ts`） |
| F3-d | creation | `features/creation/**` |
| F3-e | shortplay | `features/shortplay/**` |
| F3-f | skills | `features/skills/**` |
| F3-g | tasks | `features/tasks/**` |

- 每子包交付：去整域 `available`、拆轴、写返回判别联合、设备 IO 改走 foundation 端口、缺省工厂迁出；同批更新 hook / ui / 测试断言（测试是交付一部分，不用 skip / 放宽断言转绿）。
- 验证：`bun run typecheck`；`bun test features/<域>`；`bun run guard`。
- 串行约束：同域一次只改一个子包；blast radius 命中兄弟子包 = 0（S6）；`api/` DTO 变更需标注"契约变更"。
- drama / ecommerce / workbench 已收口，不在 F3 范围；仅在 F2 接线时核对端口轴。

### 6.4 施工包 F4：守卫补口与加固

| 项 | 内容 |
| --- | --- |
| 写域目录 / 文件 | `web/scripts/guard.mjs`（G28–G33 规则）、`web/scripts/guard.test.ts`（夹具）、`web/scripts/fixtures/violations/**`（负例）；F1/F3 存量清零后 G26/G27 升硬判 |
| 交付物 | 新规则判定 + 夹具；advisory → 硬判升级记录；守卫基线零违规 |
| 验证命令 | `bun run guard`；`bun test scripts`；`bun run verify` 串联 |
| 约束 | 守卫脚本与 F1/F3 有写冲突时由集成者串行交接；不同时改规则与生产语义 |

### 6.5 集成者独占的共享文件

| 文件 / 目录 | 独占理由 |
| --- | --- |
| `web/src/app/**`（providers / routes / layout / auth-scene 装配） | 唯一认识全世界的装配层；跨包接线集中，避免并行改路由 / provider 冲突 |
| `web/src/i18n/generated/registry.ts` 与 `web/scripts/gen-i18n.mjs` | 跨端清单生成物；新文案 key 由集成者运行 `i18n:gen` 入注册表 |
| `web/scripts/guard.mjs` / `guard.test.ts` / fixtures | 守卫脚本全局共享；规则与夹具集中维护 |
| `docs/build/frontend-decoupling-debt-ledger-2026-12-17.md`、本报告 | 债务台账与侦察记录；条目增改由集成者归口 |
| `web/src/services/api/canvas.ts` | canvas 域 wire 合同既有落点；F1 不迁，改动归 canvas owner |
| `web/src/services/api/http.ts`（转发门面）、`web/src/services/storage/projection-localforage.ts`、`viewport-preference-local.ts` | http 门面保留至 canvas 导入迁移后删除；storage 暂缓迁 foundation（FE713-01）；迁移与导入变更随 canvas owner 批次，不属 F1 写域 |
| `backend/**` | 本轮只读；后端合同 / 缺口由后端能力包 owner 另批处理 |

---

## 7. 未决事项（需集成者 / 设计裁定）

1. **storage 迁 foundation 时点**：http 已用"实现归 foundation/http + services 转发门面"双落点；storage 暂缓，确认随 canvas owner 批次一并迁入，还是另立独立批次（迁入时需改 `features/canvas/api/http-transport.ts` 导入与 `viewport-preference.ts` 注释，并删除 `services/api/http.ts` 门面）。
2. **billing 只读脚手架范围**：报价端口先接 `Quoter.Quote`，还是钱包 / 流水读先行；写订单链路确认不暴露前端。
3. **policysettings 用户侧快照读面**：后端是否提供面向当前用户的策略投影端点；前端 featureFlags DTO 与之对齐。
4. **缺省工厂归属**：未重构域 feature 内 `unavailable*.ts` 迁出 app 后，是删空实现还是保留"未接入"占位适配器；三域现状是不造空实现对象（台账 §2 集成裁决），其余域对齐口径。
5. **task / eventbus / skills 后端排程**：2026-12-20 复核：`task` / `eventbus` 能力包已落盘（合同见 `backend/capability/task/api/contract.go`、`backend/capability/eventbus/api/contract.go`），`skills` 仍未落盘；前端占位端口对这两包可保留至前端完成对接，后端合同已就绪、前端对接状态待前端 owner 复核（不预设已接）；`skills` 能力包创建时点以后端面就绪为准，不提前预留抽象。
6. **canvas 清理批次**：FE712-11 / FE713-05 由 canvas owner 自排；私有观测点进 G32 IO 名册登记；G26/G27 转硬判以其清零为前提之一。

---

## 8. 附：本轮未改动声明

- 未修改 `backend/**`、`web/src/features/canvas/**`、`web/dist/**`、`.codegraph/**`、`docs/design/gen2/canvas-generation-camera-module-2026-12-17.md`。
- 未执行任何 git 写命令（add / commit / push / tag / 等）。
- 未运行全量 `go test ./...` / `bun test` 全量；结论基于静态源码证据与既有守卫 / 台账记录。

---

## 9. 实施后记（集成者，2026-12-17）

> 以下为按本报告 + 收紧后的 §7.13 落地后的实际状态；与上文设计稿的差异以本节为准，债务明细见 `docs/build/frontend-decoupling-debt-ledger-2026-12-17.md` §5–§6。

- **foundation**：`result/`、`http/`、`device/`（四轴端口 + 唯一浏览器适配器 + fake）、`storage/`（`LocalKvPort` / `AsyncKvPort` + 浏览器适配器 + fake）均已落地；`shared/device` 提供 `DeviceProvider` + `useDevice()`；`services/storage/*` 已删除，`app/providers/canvas-session.tsx` 改接 `useDevice()` 的 download 轴与 foundation/storage 组合 key（设计稿原「storage 暂缓」已改为随 F1 一并落地）。
- **capabilities**：`identity`、`assets` 两包（`contracts.ts` / `ports.ts` / `adapter.ts` / `adapter.test.ts` / `index.ts`）已落地，无 JSX / React、不 import features / app / services / shared / 其它能力包实现；端点为 `/identity/*` 与 `/assets/*` caller 路由。
- **app 装配**：`app/providers/app-providers.tsx` 挂 `DeviceProvider`；`app/adapters/` 新增 capability runtime 与 identity→auth-scene / identity→account / assets→assets 翻译（只翻译真实接口、缺面 fallback 拒绝）；`account-route` / `assets-route` / `auth-scene-route` / `app.tsx` AuthDialogHost 已注入（lazy 内组合 fallback，保留路由分包）。`assets` 域因缺 catalog 列表等后端端点且仍整域 `available` 门控，`available` 暂沿用 false；`auth-scene` 因缺公开登录配置端点，`loadSettings` 延续 unavailable。
- **设备 IO 迁移**：account / agent / tasks 的 clipboard、agent 的对象 URL+下载、agent 布局视口、tasks 可见性刷新均已改走 `foundation/device`；未触碰 `features/canvas/**`，canvas 私有观测保留在 G32 显式 IO 名册（FE712-11 / FE713-07）。
- **守卫**：G28–G32 硬判 + G33 对照说明已落地，夹具「写错就红 / 删掉即绿」；G26/G27 保持 advisory，仅剩 canvas 名册命中；`node scripts/guard.mjs` 通过（677 文件）。
- **后端缺口**：后端 HTTP 面与缺失能力包清单见上文 §2；本批未改 `backend/**`，前端未伪造端点。FE713-01…08 已登记（http 转发门面、后端能力包缺口、identity 缺配置/分享面、auth-scene 缺 register 端口、assets 合同错位与 PascalCase wire、storage 旧本地投影 re-key、G26/G27 升硬判依赖 canvas、后续能力包批次）。
- **验证**：typecheck 通过；窄测 `foundation + capabilities + shared/device + app/adapters` 43 pass，`features/{account,agent,tasks}` 81 pass，`scripts/guard.test.ts` 23 pass；guard 通过；`bun run build` / `bun run size` 结果由集成批次记录。
