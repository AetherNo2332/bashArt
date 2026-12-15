# L1 · channeladmin（绿地 `capability/channeladmin`）

> 映射：`internal/channeladmin` + 映射表点名门面 `platform.ChannelConcurrencyLimit` ｜ 旧源码：`backend/internal/channeladmin/**`（40 个非测试 `.go`，5,773 非空行 / 6,178 物理行）｜ 基线：pr10@1b8377ae5 ｜ 圣经：PR13 `docs/README.md` 三节、`docs/greenfield/04-slice2-w1bc-spec.md` §1.1、`docs/distilled/02-task-generation-models.md` 二/四、`docs/design/gen2/domain-package-discipline-2026-12-14.md`（platform 三分）
>
> 附加 L2：旧门面 `platform.ChannelConcurrencyLimit` → [`_seam-platform.ChannelConcurrencyLimit.md`](../L2/channeladmin/_seam-platform.ChannelConcurrencyLimit.md)（不计入 40 文件清单，见 §7.5「绿地接管」）。

## 0. 结论卡

- **它是什么**：管理员维护「系统渠道 → 渠道模型 → 价格档」的配置域，加上调用日志读侧（旧仓只读）、模型健康/在线探测、渠道导出导入、目录接入、以及被塞进来的用户管理/审计查看。它是「供应商侧配置」的唯一管理入口：渠道参数（BaseURL、密钥、代理、并发上限、请求头）、模型协议/能力/能力配置、按规格选择器（`SelectorKey`）定价。
- **它不是什么**：不是逻辑模型目录（`logicalmodel` 的 `Revision`/`Route`/分组倍率），不是协议适配器/生成引擎（`protocol`/`provider`/`generation`），不是计费订单/钱包（`billing`），不是任务控制面（`task`）。**W1 只做 System 渠道**，不做用户自建渠道、`/api/ai/custom` 中转、`ModelProbe` 在线测模、服务商目录接入。
- **最重要的业务不变量（必须保留）**：
  1. **凭据不回显**：`api_key`/`secret_key` 写库前加密、管理员展示只给 `hasApiKey/hasSecretKey`（system 渠道 `apiKey` 留空），导出文件不含任何密钥/头/代理；删除时先清空密钥再软删（`channels.go:95-140,451-512`；`repository_channels_settings.go:101-119`；`types.go:151-165`）。
  2. **并发上限**：渠道 `concurrency_limit` 取 `1..999`，`0` = 使用全局；平台取槽时只有 `>0` 的渠道值覆盖全局（默认 `CANVAS_CHANNEL_CONCURRENCY=8`）；同步代理与后台任务共享同一 `channel:<id>` 槽（`channels.go:406-415`；`platform/coordination.go:388-432`；`handler/auth.go:338-347`）。
  3. **价格档是价格真相**：`(channel_model_id, selector_key)` 唯一；`SelectorKey = CanonicalSKUSelector(selector)`；`fixed_request | per_second(仅视频/音频) | token(仅文本/视频)`；价格非负、int64 微积分；Token 分时/上下文规则 ≤48 条、`weekday 1..7`、`start<end` 不跨零点、`max>min`；参考视频售价与成本价必须成对；模型标量价格只是「默认档（`*`/0 秒）」摘要（`runtime_tiers.go:99-172,176-238,277-335`；`runtime_tier_selector.go:10-122`）。
  4. **渠道模型 ≠ 逻辑模型**：保存渠道模型只能失效路由目录，绝不能自动创建/覆盖/删除前台 `logicalmodel` 及其线路（`runtime_tiers.go:86-93`）；被前台线路或进行中任务引用的模型不可删除（`models.go:358-361`）。
  5. **新模型默认「禁用 + 未定价」**：手动保存 `Enabled` 缺省 true 但自动发现/初始同步/目录导入建出的模型一律 `enabled=false, price_configured=false, fixed_request, price_version=1`；`RetiredModelsJSON` 里的 SKU 不得复活（`models.go:395-437`；`runtime_catalog_import.go:41-53`）。
  6. **管理写必须可审计**：旧仓「渠道增删改/复制/仅排序/批量协议/启停模型」记 `admin_audit_events`，summary 500 rune + metadata 脱敏；但**调价、保存/删除渠道模型、单模型排序、排序保存、目录导入没有审计**，批量协议审计在提交之后写——绿地按 PR13 §1.1「所有管理写经 audit 记账」补齐（§6/§8）。
- **最危险的旧病**：`runtime_*` 桥层 **17 文件 / 2,540 物理行（约 41%）**：两套实现（`Service`/`Runtime`）、构造后改写 `legacy.deps`、方法遮蔽、`*Raw` JSON 端口、带明文凭据的快照、重复 DTO；`Deps` 13 个函数字段 + 直接 `*repository.Repository`；进程内 30s 缓存；audit 缺口；范围膨胀（accounts/auditview/health/catalog 都挂在 channeladmin）。
- **第一优先落地切片**：`channels`（系统渠道 CRUD + 凭据不回显 + URL/代理/并发校验 + 审计）→ `pricingtier`（Selector/Pricing/ReferenceVideo 纯规则）→ `store`（00006 四表 + 部分唯一索引 + 乐观版本）→ `calllog`（PR13 新增的写入 + 脱敏）→ `surface/http`（Admin 鉴权 + DTO）→ `module.go` 装配。`ModelProbe`、目录、自定义渠道、健康、accounts、auditview 均不进 W1。

## 1. 业务域与边界（Purpose & Boundary）

**为谁解决什么问题**：管理员配置「系统渠道」（上游供应商账号：BaseURL、加密 APIKey/SecretKey、代理、请求头、并发上限、启用的模型列表）以及每个渠道下的「渠道模型」（对外模型 key、上游 model key、能力、协议、能力配置、价格档与成本/售价）；执行侧按渠道读凭据与并发上限；前台/逻辑模型侧读取系统渠道模型目录与价格档。W1 把这套能力收进 `capability/channeladmin`，并显式**只支持 System 渠道**。

**入口**：
- 管理 API（旧 `handler` 的财务/渠道模型/排序/导入/调价/协议切换/健康路由，经 `channeladmin.Service`/`Runtime`）；
- 被 `logicalmodel`/`generation`/`consistency` 读：渠道与模型目录、价格档、凭据、并发上限（旧仓经 repository/`AdminSystemChannel`/`PlatformAccess`）；
- 被 `health`/`auditview`/`accounts` 当数据源或门禁。

**包内子域/子目录分工**（旧 40 文件）：
- **渠道配置**（`channels.go`、`models.go`、`presentation.go`、`transfer.go`、`media_transport_read.go`、`types.go`、`service.go`）：渠道/模型 CRUD、复制、导出导入、排序、凭据加解密、投影。
- **价格内核**（`runtime_tiers.go`、`runtime_tier_selector.go`、`runtime_reprice.go`）：选择器规范化、档位/能力/Token 规则校验、摘要回填、批量调价。
- **模型管理扩展**（`runtime_protocol_batch.go`、`runtime_capability.go`、`runtime_order.go`、`runtime_catalog*.go`、`runtime_model_probe.go`、`model_test_port.go`、`catalog_*.go`）：批量协议切换、能力规范化、排序、上游目录拉取/导入、服务商目录接入、在线测模。
- **调用日志与健康**（旧仓只有 `health/` 读 `api_call_logs`；写日志在 `handler/system_proxy` + `analytics/recording`）：`health/{report,service,channel_admin}.go` 做 7 天窗口统计/健康缓存/启停模型。
- **越界管理后台**（`audit.go`、`admin_user_contract.go`、`admin_pagination.go`、`accounts/`、`auditview/`）：管理审计、用户详情/账本/任务查看、用户 CRUD/批量停用、审计查看薄壳。
- **桥接/适配**（`runtime.go`、`runtime_ports.go`、`runtime_store.go`、`runtime_projection.go`、`runtime_exports.go`、`runtime_helpers.go`、`runtime_adapters.go`、`runtime_catalog_plugin.go`、`adapters/adapters.go`）：旧结构核心病灶（§6）。

**不在本域（只在连接里出现）**：逻辑模型/线路/分组；协议适配器与注册表实现；生成执行与轮询；计费公式/订单/退款；任务控制面；资产存储；身份/会话；审计持久化模型；出站 SSRF 实现（`outbound`）。

## 2. 业务对象、术语与不变量（Domain Model）

| 对象 | 关键字段/术语 | 真实语义与边界 |
|---|---|---|
| 系统渠道 `model_channels` | `id`（`CHANNEL` 前缀）、`user_id`（创建者/所有者）、`scope`（W1 仅 `system`）、`enabled`、`name`、`sort_order`、`base_url`、`api_key`/`secret_key`（密文）、`api_format`（旧代码强制 `openai`）、`concurrency_limit`、`proxy_url`、`models_json`、`retired_models_json`、`headers_json`、`catalog_provider_id`、`deleted_at` | `sort_order` 0..999999；`concurrency_limit` 0=全局 / 1..999；名称 ≤80（复制时截断）且去空白非空；`base_url` 非空、去尾 `/`、改动时过 `outbound.ValidateOutboundURL`（SSRF）；`proxy_url` 过 `outbound.ValidateProxyURL`；`headers_json` 经 `outbound.EncodeOutboundHeadersJSON`；软删时清空密钥 |
| 渠道模型 `channel_models` | `model_key`、`provider_model_key`、`display_name`（缺省「未分类」）、`channel_label`（≤80，等于 provider 时归一为空）、`tags`（≤5；文字 1–12 rune 不重复；颜色 `purple/blue/green/gold/orange/pink`）、`description`（≤500 rune）、`icon`、`capability`（`text/image/video/audio`）、`protocol`、`billing_mode`、`unit/input/output/cached/cache_write` 价格、`price_configured`、`enabled`、`price_version`、`price_currency`（`credits|USD|CNY`）、`capability_config_json`/`capability_version`、`catalog_model_key`、`reference_video_billing` | 模型唯一性：`(channel_id, model_key) WHERE deleted_at IS NULL` 部分唯一索引（含禁用记录查重）；`model_key`/`provider_model_key` 去 `models/` 前缀、provider 缺省=modelKey；协议必须 `registry.Resolve` 到**启用** adapter 且能力等于 `Categories[0]`；需要 SecretKey 的协议必须同时配置 APIKey+SecretKey；更新时 `price_version++`；能力配置变化才 `capability_version++`；删除 1..100 且被引用的模型整批拒 |
| 价格档 `channel_model_price_tiers` | `selector_key`/`selector_json`（规范 JSON）、`selector` map、`resolution`、`video_seconds`、`provider_model_key`、`billing_mode`、五项售价、`token_price_rules_enabled`/`token_price_rules`、`reference_video_unit_price`/`reference_video_output_token_price`、`price_configured`、`enabled`、`price_version`、成本 `cost_*`（`json:"-"`）、软删 | `(channel_model_id, selector_key) WHERE deleted_at IS NULL` 唯一；档位是售价真相，模型标量是默认档摘要；计费模式-能力矩阵见 §0；参考视频价成对；调价只写售价列且按模型 `price_version+updated_at` 与档位 `price_version+updated_at` 乐观锁整批提交；每种计费模式可提交的价格键集合固定，值 `0..2^53−1` |
| 调用日志 `api_call_logs` | `user_id/trace_id/request_id/channel_id/task_id/capability/protocol/model/status/http_status/latency_ms/error_summary/created_at` | **旧 channeladmin 只读**（health 报告）；写入在旧 `handler`（system proxy）+ `analytics/recording.LogAPICall`（`cmd/server/bootstrap/resource_runtime.go:53`）；PR13 §1.1 把 `CallLogger`（写入+脱敏）划归 channeladmin，是**新归属**而非旧事实；脱敏规则见 `docs/distilled/02` 三.3：外发与 `api_call_logs` 严禁密钥/query token、`NormalizeOutboundHeaders` 剥离 `authorization/cookie/x-goog-api-key/x-canvas-*/x-forwarded-*`（上限 32 头/16KB） |
| 健康报告（旧只读模型） | `requests24h/succeeded24h/failed24h/successRate24h/requests7d/successRate7d/p95DurationMs24h/recentResults(≤10)/lastErrorCode/lastFailedAt/lastCalledAt` | 输入日志按时间倒序；7 天窗口 ≤50,000 条，触顶置 `truncated`；成功率无样本为 `nil`；最近 10 条输出为时间正序；`lastErrorCode` 回退 `"HTTP <code>"`；30s 进程内缓存（多实例不一致） |
| 导出文件 `yingce.system-channels` | `format/version/exportedAt/channels[]`；渠道不含 `apiKey/secretKey/headers/proxyUrl`；模型含 `ChannelModelRequest`+`sortOrder`（**价档含 `costPricing` 成本**，`transfer.go:80`、`types.go:100-118`、`model/credit_cost.go:5-15`） | 仅 v1；渠道 ≤200；每渠道模型 ≤500；同名 upsert；新渠道默认禁用；导入后需人工补密钥；导出不含密钥但含成本，绿地要裁定是否保留成本 |

**硬阈值/枚举速查**（均带证据，L2 逐条展开）：

- 分页：`page<=0→1`；`limit<=0||>100→20`（`service.go:53-61`）。
- 渠道并发：`1..999`，0=全局；全局默认 8（`channels.go:406-415`、`platform/coordination.go:24-28,388-397`）。
- 渠道/模型排序值：`0..999999`；全量排序 `ids/expectedIds` 长度 ≤10,000，冲突 409（`presentation.go:56-61`、`runtime_order.go:48-62`）。
- 模型：标签 5/12、描述 500、channelLabel 80、批量删 100（`models.go:17-42,132-149,371-389`）。
- 价档：Token 规则 48、星期 1..7、时间 00:00–24:00、`start<end`、`max>min`；`per_second` 仅视频/音频；`token` 仅文本/视频；批量调价 1..100；价格上限 2^53−1（`runtime_tiers.go:176-238`、`runtime_reprice.go:83-96,152-177`）。
- 批量切协议：1..100（`runtime_protocol_batch.go:13,67-77`）。
- 审计：summary ≤500 rune；metadata 经 `redact.BodyString`（`audit.go:23-39`）。
- 导入导出：渠道 200、模型 500（`types.go:137-142`）。
- 健康：7 天日志 50,000 上限、最近 10 条、缓存 30s（`health/service.go:14-15`、`health/report.go:12`）。

## 3. 文件地图（按角色聚类，全部 40 文件 + 门面）

| 角色簇 | 文件（L2 链接） | 判定要点 |
|---|---|---|
| **A. 渠道核心用例** | [`channels.go`](../L2/channeladmin/channels.go.md)、[`models.go`](../L2/channeladmin/models.go.md)、[`presentation.go`](../L2/channeladmin/presentation.go.md)、[`transfer.go`](../L2/channeladmin/transfer.go.md)、[`media_transport_read.go`](../L2/channeladmin/media_transport_read.go.md)、[`service.go`](../L2/channeladmin/service.go.md)、[`types.go`](../L2/channeladmin/types.go.md) | 保留并重写；`transfer` 改判后续切片；`media_transport` 若 W1 不需要则删；`service`/`types` 拆分 |
| **B. 价档与调价内核** | [`runtime_tiers.go`](../L2/channeladmin/runtime_tiers.go.md)、[`runtime_tier_selector.go`](../L2/channeladmin/runtime_tier_selector.go.md)、[`runtime_reprice.go`](../L2/channeladmin/runtime_reprice.go.md) | **保留并重写**：业务精度最高，落 `pricingtier/internal` 纯函数 + `store` 乐观锁 |
| **C. 模型管理扩展** | [`runtime_protocol_batch.go`](../L2/channeladmin/runtime_protocol_batch.go.md)、[`runtime_capability.go`](../L2/channeladmin/runtime_capability.go.md)、[`runtime_order.go`](../L2/channeladmin/runtime_order.go.md)、[`platform_access.go`](../L2/channeladmin/platform_access.go.md) | 保留重写/收敛；`platform_access` 拆归三域（并发读 → channeladmin；RequireAdmin → identity；审计 → audit） |
| **D. 探测 / 目录 / 导入（W1 延后/退役）** | [`runtime_model_probe.go`](../L2/channeladmin/runtime_model_probe.go.md)、[`model_test_port.go`](../L2/channeladmin/model_test_port.go.md)、[`runtime_catalog.go`](../L2/channeladmin/runtime_catalog.go.md)、[`runtime_catalog_import.go`](../L2/channeladmin/runtime_catalog_import.go.md)、[`runtime_catalog_plugin.go`](../L2/channeladmin/runtime_catalog_plugin.go.md)、[`catalog_application_0.go`](../L2/channeladmin/catalog_application_0.go.md)、[`catalog_application_1.go`](../L2/channeladmin/catalog_application_1.go.md)、[`catalog_ports.go`](../L2/channeladmin/catalog_ports.go.md) | 🛠️ W1 不做自定义渠道/目录/ModelProbe；旧行为标 ❓/🛠️，不建议恢复 |
| **E. 桥接 / 适配（仅反例）** | [`runtime.go`](../L2/channeladmin/runtime.go.md)、[`runtime_ports.go`](../L2/channeladmin/runtime_ports.go.md)、[`runtime_store.go`](../L2/channeladmin/runtime_store.go.md)、[`runtime_projection.go`](../L2/channeladmin/runtime_projection.go.md)、[`runtime_exports.go`](../L2/channeladmin/runtime_exports.go.md)、[`runtime_helpers.go`](../L2/channeladmin/runtime_helpers.go.md)、[`runtime_adapters.go`](../L2/channeladmin/runtime_adapters.go.md)、[`adapters/adapters.go`](../L2/channeladmin/adapters/adapters.go.md) | 仅作反例：绿地去 `Runtime`/raw/快照/绕环 adapter |
| **F. 审计 / 用户 / 审计查看（越界，收敛回各域）** | [`audit.go`](../L2/channeladmin/audit.go.md)、[`admin_user_contract.go`](../L2/channeladmin/admin_user_contract.go.md)、[`admin_pagination.go`](../L2/channeladmin/admin_pagination.go.md)、[`accounts/ports.go`](../L2/channeladmin/accounts/ports.go.md)、[`accounts/service.go`](../L2/channeladmin/accounts/service.go.md)、[`auditview/adapter.go`](../L2/channeladmin/auditview/adapter.go.md)、[`auditview/service.go`](../L2/channeladmin/auditview/service.go.md) | 审计→`audit`；用户→`identity`（+`billing` 赠送/`modelaccess` 分组）；审计查看→`audit`/各域；删 adapter/view 薄壳 |
| **G. 健康读模型** | [`health/report.go`](../L2/channeladmin/health/report.go.md)、[`health/service.go`](../L2/channeladmin/health/service.go.md)、[`health/channel_admin.go`](../L2/channeladmin/health/channel_admin.go.md) | 非 W1；若保留作独立读模型；启停模型归 `channeladmin` Admin；缓存去进程内 |
| **门面（附加）** | [`_seam-platform.ChannelConcurrencyLimit.md`](../L2/channeladmin/_seam-platform.ChannelConcurrencyLimit.md) | 并发上限读取的旧 `platform.Host` 门面；绿地由 channeladmin 只读接口接管 |

## 4. 主要业务流程

### 4.1 系统渠道创建 → 校验 → 加密 → 事务 → 审计 → 目录失效（正常路径）
1. 入口 `CreateSystemChannel(ctx, actor, req)`；`RequireAdmin`（nil→401，非 admin→403）。证据：`channels.go:87-98`、`service.go:43-51`。
2. `NextPrefixedID("CHANNEL")`；构造 `ModelChannel{ID, UserID: actor.ID, Scope: system, Enabled: true}`，`channelFromRequest` 校验：名称/BaseURL 必填；只在 URL 归一后变化时 `outbound.ValidateOutboundURL`；`models` 去重；`headers` 编码；`sortOrder` 0..999999；并发 0 或 1..999；`proxyUrl` 校验；`apiFormat="openai"`。证据：`channels.go:99-106,367-430`。
3. `encryptSystemChannelSecrets`：`APIKey`、`SecretKey` 各自 `deps.EncryptSecret`。证据：`channels.go:107-109,331-343`。
4. 审计事件 `channel.create`（`CreateImportedSystemChannel` 为 `channel.import`），带 request/trace correlation 与 metadata `{name, provider, enabled, modelCount}`。证据：`channels.go:110-118`。
5. 单事务：保存渠道 → 保存 `channel_media_transport:<id>`（若有）→ `syncInitialChannelModels`（按 `ModelsJSON` 建禁用/未定价模型，跳过 retired）→ `audit.WithAudit` 写审计。证据：`channels.go:119-129`、`models.go:395-437`。
6. 提交后 `invalidateRouteCatalog()`；读回启用模型 → `publicChannel(channel, admin=true, items)`（不含明文 `APIKey`；只给 `hasApiKey/hasSecretKey`）→ decorate 媒体传输 → 返回。证据：`channels.go:130-139,451-512`。
7. **失败路径**：事务内任一步（加密除外，加密在事务前）失败 → 全部回滚，不失效目录；URL/代理/并发非法在事务前 400；非管理员 403 不落库。审计写入在事务内，失败则渠道也不落库。

### 4.2 渠道模型保存：draft 校验 → 价档规范化 → 能力配置 → 摘要 → 落库（正常 + 失败）
1. `SaveAdminChannelModel(actor, channelID, id, req)`：`RequireAdmin`；`prepareChannelModelDraft`：标签 ≤5/1–12/颜色；描述 ≤500；渠道必须存在；`normalizeChannelModelContract`（modelKey/协议启用/能力匹配/SecretKey 协议双密钥）；channelLabel 归一与 ≤80；同渠道未删除模型 key 冲突（含禁用，排除自身）；`text|image|video` 能力配置 `NormalizeCapabilityForModel`（text thinking、video 屏幕规格等）；`NormalizePriceTiers`；`PriceCurrency` 白名单。证据：`models.go:126-185,284-309`；`service.go:82-93`。
2. `applyChannelModelDraft`：新建 `PriceVersion=1, Enabled=true, PriceCurrency=credits`；更新则 `PriceVersion++`；`followChannelModelPriceTierKeys` 迁移旧 provider 价档；`DisplayName` 空 → 「未分类」；`applyCapabilityConfig`（非 text/image/video 清空配置并 `CapabilityVersion=0`；变化才 `++`）；`ApplyPriceTierSummary`；`ApplyReferenceVideoBilling`；`ValidateTierCapabilities`；`SaveChannelModelWithPriceTiers`。证据：`models.go:187-271`；`runtime_tiers.go:277-335`。
3. 成功后 `invalidateRouteCatalog()` + `syncChannelModelNames`（把启用模型 key 回写 `ModelsJSON`）；返回模型。证据：`models.go:238-246`。
4. **失败/回滚**：draft 任一校验失败都在落库前返回；`SaveChannelModelWithPriceTiers` 事务失败回滚（模型 + 档位）；**注意旧码此处无审计、无目录失效（失败无需失效）**。批量删除的失败路径：任一 ID 不属于该渠道/已删 → 整批 400 不删；被引用（`ErrChannelModelInUse`）→ 整批 400 不删；仓储 `DeleteChannelModels` 以引用检查 + 软删为事务（`models.go:327-369`）。

### 4.3 批量调价（正常 → 版本冲突/失败）
1. `RepriceAdminChannelModels(actor, channelID, requests)`：`RequireAdmin` → 渠道存在 → 规范化（1..100，ID 非空唯一，`PriceVersion>=1`）→ 取渠道全部模型 → `applyChannelModelReprice`。证据：`runtime_reprice.go:26-42,83-96`。
2. 跨渠道 `RepriceAdminAllChannelModels`：取模型 → 所属渠道 → 只保留系统渠道模型 → 同一应用函数。证据：`runtime_reprice.go:46-81`。
3. 逐模型：模型 `PriceVersion` 必须相等；遍历启用档，提交的档 ID 必须齐全且档 `PriceVersion` 相等；每个启用档按计费模式取价格键白名单（`token`：视频仅 `output`，非视频 4 项；其它仅 `unit`），值 `0..2^53−1`；先校验 `CostPricing.Configured` 与成本价；写售价后再次校验计费规则；重算摘要；要求 `active>0 && active==len(submitted)`；模型必须全部命中；按 `ID` 升序；`UpdateChannelModelSalePrices` 单事务乐观更新（模型 + 启用档 `price_version+1`）。证据：`runtime_reprice.go:99-182`；`repository/channel_model_pricing.go:13-58`。
4. **失败路径**：任一版本过期/价格缺键/超界/成本未配置 → 返回 400 文案带「本次未修改任何价格」；仓储任一行 `RowsAffected!=1` → `ErrChannelModelPriceConflict` → `ErrPriceConflict` → 400「模型价格已被其他操作修改…」→ 事务回滚；成功后 `invalidateRouteCatalog`。**旧码无审计**（§6/§8）。

### 4.4 批量切换协议（整批原子 → 失败整批拒绝）
1. 入口 `UpdateAdminChannelModelsProtocol(actor, channelID, ids, protocolID)` 或 `UpdateAdminAllChannelModelsProtocol(actor, ids, protocolID)`：`RequireAdmin`；系统渠道集合（全渠道入口只收系统渠道）；ID 去重 1..100；按 ID 排序。证据：`runtime_protocol_batch.go:16-86`。
2. 每模型：目标协议必须启用、能力匹配、SecretKey 协议要渠道双密钥；能力配置按新协议重规范化（变化才 `CapabilityVersion++`）；价格档在新协议下仍合法（图片参数/视频分辨率/时长）；保留原能力配置与价格档内容（仅重规范化）。证据：`runtime_protocol_batch.go:90-128`。
3. 全部通过才按 `ID` 排序调用 `UpdateChannelModelProtocols`（`updated_at` 乐观锁事务）；冲突 → 400「模型配置已被其他操作修改…；本次未修改任何模型」；成功后 `invalidateRouteCatalog`，再按渠道分组写 `channel_model.batch_protocol` 审计。证据：`runtime_protocol_batch.go:129-148`。
4. **失败路径**：任一模型不适用 → 整批 400，文案要求单独编辑；`updates != selected` → 400；**审计后置**：审计失败返回错误但协议已改（见 §6）。

### 4.5 删除 / 停用 / 补偿边界
- **删除渠道**：`DeleteSystemChannel` 单事务：`api_key=""`、`secret_key=""`、`enabled=false` → 禁用全部模型 → 软删模型 → 软删渠道（`repository_channels_settings.go:101-119`）+ 审计 `channel.delete`；不存在/已删 → 400；提交后失效目录。**未清理 `channel_media_transport:<id>`** ❓（`channels.go:514-542` 与删除事务对比）。
- **删除模型**：1..100 且全属于该渠道；引用保护（前台线路/进行中任务）→ 整批拒；成功后失效目录（`models.go:327-369`）。
- **启停模型（旧 health）**：状态相同幂等返回；启用要求 `Protocol`/`Capability` 非空；`SetEnabled` → 失效目录 → 同步模型名 → 再失效 → 审计 `channel_model.enable|disable`；任一步失败无回滚/无补偿，缓存 30s 不失效（`health/service.go:171-214`）。绿地把它并入 `channeladmin` Admin 并事务化。
- **导入**：渠道级/模型级不在一事务；单条失败累计 `Errors` 继续；新渠道默认禁用；同名已存在只更新基础字段；失败不回滚已成功项（`transfer.go:105-168`）。

## 5. 包与包之间的连接（Connections）

**入边（谁调用 / 从哪进入）**
- 旧 `handler`（管理端渠道、模型、排序、调价、批量协议、导入导出、目录、健康路由）与 `cmd/server/bootstrap`（`channel_runtime.go`、`admin_bootstrap.go`、`provider_catalog_runtime.go`、`host_1.go`）：管理写与读。
- `logicalmodel` / `generation` / `provider` 执行侧：读系统渠道、渠道模型、价格档、凭据（`AdminSystemChannel`/`SystemChannel`）与并发上限（旧 `platform.AcquireChannelSlot` → `PlatformAccess.ChannelConcurrencyLimit`）。
- `health`、`auditview`、`accounts`、`appearance`、`modelaccess/groups`、`plugincenter`、`storage` 等：借 `channeladmin.RequireAdmin`、`PlatformAccess.AppendAdminAudit`、`AdminUserDetail` 等（旧仓越界耦合）。
- 测试：`platform_access_test.go`、`runtime_defaults_test.go`、`state_codec_test.go`、`reference_video_prices_migration_test.go`、`health/wire_test.go`（5 个）。

**出边（它依赖什么）**
- 持久化表：`model_channels`、`channel_models`、`channel_model_price_tiers`、`api_call_logs`（读）、`system_settings`（`channel_media_transport:<id>`）、`admin_audit_events`（写）、以及旧越界查询的 `users/credit_accounts/credit_ledger_entries/tasks/files` 等。
- `audit` + `correlation` + `redact`（审计事件、脱敏）。
- `outbound`：`ValidateOutboundURL`（SSRF）、`ValidateProxyURL`、`Encode/Parse/Normalize/Apply OutboundHeaders`、`OutboundHTTPClientWithProxy`。
- `generation`：`ModelCapabilityConfig`/`ReferenceMediaTransport`、能力规范化、默认能力配置、图片参数工具；`protocol`：`Registry`/`ImageParameter`/`RequestSpec`（经 runtime）；`provider/text`：思考 wire 归一。
- `billing`（成本/Token 价格校验）、`logicalmodel`（图片参数选择器校验）——**旧仓经 adapters 回调**。
- `providercatalog`（服务商目录）+ `plugincenter`（AutoDL 插件包）；`kernel`/`model`。
- `repository` 直连（旧 Service 持有 `*repository.Repository`）。

**数据所有权与跨界载体（02 连接图可用的边）**
- `channeladmin → audit`：所有管理写（旧仓仅部分）写 `admin_audit_events`；绿地 `audit.Recorder`。
- `channeladmin → outbound`：BaseURL/proxy 必须过 SSRF 校验；出站头规范化（旧 `channeladmin` 直接 import）。
- `channeladmin → logicalmodel`（旧反向）：`channel_model` 不可删若被前台线路引用；新仓由 `logicalmodel` 校验/引用查询或由 `channeladmin` 的 `api.Deps` 注入引用检查端口。
- `logicalmodel → channeladmin`：读系统渠道模型与价格档（`Directory`：按 ID、`(channelID, modelKey)`、`SelectorKey` 匹配生效档）。
- `generation/provider → channeladmin`：读 `ChannelCredentials`（仅受信任执行适配器）与 `concurrency_limit`（0=全局）。
- `channeladmin → calllog/analytics`：`api_call_logs` 写入（PR13 新增归属）；旧仓为 `handler/analytics/recording` 写、health 读。
- `channeladmin ⇄ repository`：旧 `StorePort`/`runtime_store` 的 raw JSON 合同；绿地 `store/` 直接拥有四表。
- `channeladmin → protocol`/`generation`：能力校验、默认能力、协议能力匹配；绿地能力规范化归 `generation/api`，协议能力元数据归 `protocol/api`。
- `platform → channeladmin`（旧）：`ChannelConcurrencyLimit` 读 `model_channels.concurrency_limit`；绿地执行侧并发槽读 channeladmin `Directory`/窄端口。

## 6. 旧实现的架构病灶（反面教材 / 反思，逐条证据）

1. **`runtime_*` 桥接层膨胀（17 文件 / 2,540 物理行，约 41%）**：同一域两套实现——legacy `Service` 与 `Runtime` 嵌入它并保留 `Legacy` 同指针；`NewRuntime` **构造后改写 `legacy.deps` 9 个回调**；`Runtime` 遮蔽 `RequireAdmin/protocolRegistry/invalidateRouteCatalog/adminSystemChannel` 等方法。证据：`runtime.go:10-49`。为什么危险：方法集取决于是否包装、deps 无同步写、两套行为漂移、测试互相污染、README/推演极难；绿地只能是 `module.New(api.Deps)` 一次构造。
2. **`*Raw` / 快照 wire 穿透**：`StorePort` 全部 `json.RawMessage`；`runtime_store.go` 复制 `modelSnapshot/channelSnapshot/tierSnapshot` 并显式携带 `APIKey/SecretKey/HeadersJSON/RetiredModelsJSON/CapabilityConfigJSON/SelectorJSON/CostPricing/DeletedAt`；`runtime_exports.go` 导出 `*Raw` 与 `var` 函数别名；`catalogCreationWire` 同样把凭据快照传给 store；`runtime_projection.go` 重复一套 `PublicChannel` DTO。证据：`runtime_ports.go:20-35`、`runtime_store.go:13-36,158-178`、`runtime_exports.go:21-50,95-124`、`runtime_projection.go:11-50`、`catalog_ports.go:49-68`。危险：凭据进入 JSON 边界、隐藏字段漏同步、改字段要改多处、外部可绕过展示 DTO 读凭据；绿地 `Channel`/`ChannelWrite`/`ChannelCredentials` 三分，展示 DTO 绝无密钥（PR13 §1.1 硬红线）。
3. **`Deps` 依赖袋 + `*repository.Repository` 直连**：`Service` 持 13 个函数字段（加密、失效目录、能力、价档、策略、存储用量、任务备注脱敏等）且直接 `*repository.Repository`；`New` 不校验，缺失时运行期 500/静默跳过（`invalidateRouteCatalog` 为空则 no-op；`protocolRegistry` 回退全局 `protocol.Builtins()`）。证据：`service.go:18-41,95-106`、`models.go:158-160,222-224`、`adapters/adapters.go:1-4`（为绕 import cycle 建 adapter 子包）。危险：边界失守、失败开放、无法单测、循环依赖；绿地按 G2/G3/G4 只留 ≤4 函数字段/窄端口，构造期校验。
4. **审计不一致/缺口**：存在两套审计构造（`audit.go:23-39` 脱敏+500 截断；`runtime_helpers.go:36-45` 不脱敏）；`SaveAdminChannelModel`、`DeleteAdminChannelModels`、`RepriceAdminChannelModels`/`RepriceAdminAllChannelModels`、`UpdateAdminChannelModelSort`、`SaveAdminChannelOrder`、目录导入、导出/导入都**不写审计**；`applyChannelModelsProtocol` 审计在提交之后（`runtime_protocol_batch.go:139-148`）——失败回滚不了；`PlatformAccess`/`auditview` 又各一层。危险：PR13 §1.1 明确「所有管理写经 audit 记账」；缺审计=无法追责调价/删除/导入；后置审计=假失败真变更。绿地：Admin 用例必须注入 `audit.Recorder`，与写同事务或至少可补偿，调价记前后值。
5. **`platform.Host` 三职责门面 + fail-open 默认**：`PlatformAccess` 同时实现 `RequireAdmin`（转发 channeladmin）、`AppendAudit`、`ChannelConcurrencyLimit`；`nopHost.ChannelConcurrencyLimit` 返回 `(0,nil)`（=用全局）、`RequireAdmin`/`AppendAudit` 恒 nil。证据：`platform_access.go:22-67`、`platform/host.go:14-28,39-42`；discipline 文档点名拆三。危险：权限/审计/并发耦合，默认宿主放行；绿地拆归 `identity`/`audit`/`channeladmin` + 执行侧并发槽，禁 fail-open。
6. **进程内缓存 + 进程内失效回调**：`health` 30s 缓存（`sync.Mutex` 持锁做 DB 查询）、启停后不失效；目录失效依赖 `deps.InvalidateRouteCatalog`/`Ports.Routes` 回调（`runtime.go:34,51`），多实例其他进程不失效。证据：`health/service.go:47-52,148-170`、`channels.go:95-99,130`。危险：多实例读陈旧、无法水平扩展；绿地缓存落共享/短 TTL 或直接查询，价格变更用 `price_version` 共享语义。
7. **范围膨胀（一个域吃掉管理后台）**：`accounts/*`（用户 CRUD/批量停用，还反向依赖 channeladmin 的 DTO/RequireAdmin）、`auditview/*`（审计查看+用户/账本/任务查询）、`audit.go`（聚合查 10 张表）、`health/*`（模型启停+健康）、`catalog_*`（服务商目录一键接入）、`transfer`（导出导入）、`runtime_model_probe`（在线测模）。证据：`accounts/service.go:17-256`、`audit.go:45-139`、`health/service.go:171-214`、`catalog_application_0.go:107-153`、`runtime_model_probe.go:19-131`。危险：职责/表/依赖全混，`channeladmin` 成为第二个 god package；绿地按 PR13 §1.1 只留 channels/pricingtier/calllog/store/surface/http，其余归各域或 W1 不做。
8. **价档/能力规则倒挂与多份表示**：价格校验依赖 `billing`/`logicalmodel`、能力规范化依赖 `generation`/`provider/text`/`plugincenter`（`adapters/adapters.go`、`runtime_capability.go`）；`PriceTier` 同时有 `Selector` map/`SelectorJSON`/`SelectorKey`/`Resolution`/`VideoSeconds` 多份派生（`runtime_tiers.go:147-155`）；`PriceConfigured`/`Enabled` 语义分散在摘要/参考视频/重定价三处。危险：跨域往返、校验漂移、历史拼写兼容长在写路径；绿地 `pricingtier/internal` 纯函数 + 单一 selector 真相 + 派生列写时生成。
9. **错误语义/状态边界不统一**：同一「渠道不存在」在 legacy 路径返回 `gorm.ErrRecordNotFound`、runtime 路径返回 `ErrChannelNotFound`；冲突用 400（旧码）而非 409（仅排序用 409）；错误文案直接拼中文 `err.Error()`；`firstNonEmpty`/`channelModelNames` 吞错。证据：`runtime_store.go:194-208`、`runtime_protocol_batch.go:21-25`、`runtime_reprice.go:106-108,143-145`、`service.go:63-76`。危险：调用方分支困难、无法稳定映射前端；绿地 `api/errors.go` 稳定错误码（not_found/conflict/invalid/...）。
10. **小数据生命周期不闭合**：删除渠道不清理 `channel_media_transport:<id>`；启停/删除/批量协议/导入都是「写后无补偿」；`channel_models` 删除引用保护做得好，但软删模型后同名重建依赖部分唯一索引——旧应用层查重含禁用，行为可解释但文档缺失。证据：`channels.go:514-542`、`repository_channels_settings.go:101-119`、`health/service.go:189-212`。危险：孤儿配置、假失败、数据漂移；绿地聚合内聚 + 事务边界明确。

**旧仓做对了什么（可复用内核）**：凭据写时加密、展示不回显（system 渠道 `apiKey` 留空）、导出不含密钥；渠道删除先清密钥再软删；模型删除引用保护整批拒；价格变更用 `price_version + updated_at` 双乐观锁、按 ID 排序固定锁序、全或无；`SelectorKey` 唯一；新模型默认禁用未定价 + `RetiredModelsJSON`；`ModelProbe` 不带任务/订单（语义正确但缺配额审计）；`ChannelSlotFailureDetails` 错误码；渠道并发 0=全局/1..999 边界；审计 summary 500 rune + redact；用户停用保留主体、最后管理员保护；排序旧快照比对 409。

## 7. 绿地怎么落地（按圣经 + ARCHITECTURE.md）

### 7.1 目录形状（PR13 §1.1 锁定的子包）
```text
capability/channeladmin/
  api/contract.go   Directory / Admin / CallLogger / CredentialReader / Store 接口 + Channel/ChannelSnapshot/ChannelWrite/ChannelCredentials/ChannelModel/PriceTier/PriceTierSelector/ApiCallLog
  api/deps.go       assembly 注入：DB/store 依赖、audit.Recorder、allow-insecure/允许代理 hosts、可选 generation 能力规范化端口
  api/errors.go     稳定错误（not_found/conflict/invalid/...）
  api/contracttest/ Run
  facade.go         only aliases/consts
  module.go         唯一 New(api.Deps)（G1）：构造 channels/pricingtier/calllog/store/surface 子包，编排 Admin 用例 + 审计
  channels/         channels.go + internal/：渠道/模型校验（URL/proxy/并发/标签/名称/密钥不回显规则）、模型契约
  pricingtier/      pricingtier.go + internal/：Selector/SelectorKey、计费方式矩阵、Token 规则、参考视频成对价、摘要、调价价格键白名单（纯函数）
  calllog/          calllog.go + internal/：ApiCallLog 写入 + 脱敏（经 foundation/redact；禁 cookie/query/头/密钥）
  store/            SQL 适配（model_channels / channel_models / channel_model_price_tiers / api_call_logs）；乐观版本、软删、部分唯一索引；真 SQLite 测试
  surface/http/     管理员读写接口（admin gate + audit + DTO 投影；不含密钥）
```
**不做/不进 W1**：`runtime_*` 桥、`Runtime` 二态、`*Raw` 导出、`PublicChannelProjection` 重复 DTO、`accounts/`、`auditview/`、`health/`、`catalog*`、`ModelProbe`、`transfer`（导出导入）、自定义渠道/`/api/ai/custom`、媒体传输策略（若 W1 不需要；PR13 §1.1 表无此列）。

### 7.2 表与所有权（`migrations/00006_channeladmin.sql`）
- PR13 §1.1 已锁定：`model_channels`、`channel_models`、`channel_model_price_tiers`、`api_call_logs`（见圣经字段清单）；本域独占所有权，`migrations/ownership.txt` 登记，跨域不建 FK。
- 必须保留的索引/约束：`channel_models (channel_id, model_key) WHERE deleted_at IS NULL` 活跃唯一；`channel_model_price_tiers (channel_model_id, selector_key) WHERE deleted_at IS NULL` 活跃唯一；`api_call_logs` 的 `(user_id, created_at)`、`(channel_id, created_at)`、`(model, created_at)`、`(status, created_at)` 查询索引（旧 model 标签 `model/models_channel.go:121-160`）。
- 旧 `model_channels` 的 `retired_models_json/headers_json/models_json/proxy_url/catalog_provider_id`、旧 `channel_models` 的 `tags_json/description/icon/sort_order/capability_version/price_version/price_currency/catalog_model_key/reference_video_billing` 均在 PR13 表里；**旧成本列（`cost_*`）未出现在 PR13 表清单**，若绿地不做成本/毛利，调价用例的「成本必须配置」前提要重新裁定 ❓；若保留成本，需在 00006 声明归属（仅本域可见，不进展示 DTO）。
- `PriceCurrency` 单位：`credits` 直接微积分；`USD/CNY` 为「百万分之一货币单位」，下单时按用户分组兑换比例换算（旧 `model/models_channel.go:65-67`）——绿地 `pricingtier` 只产微积分/带币种的价格，换算归 billing/逻辑模型报价。

### 7.3 业务内核：保留 / 重写 / 丢弃（三分法汇总）
- **✅ 沿用 + 🔁 结构重写**：渠道凭据加密/不回显/导出无密钥；URL/proxy 校验与变更才重校验；`concurrency_limit` 0/1..999；价档 `SelectorKey` 唯一、计费方式-能力矩阵、Token 规则 48/1–7/00:00–24:00/`start<end`/`max>min`、参考视频成对价、摘要默认档；模型标签/描述/展示名边界；协议启用+能力匹配+SecretKey 双密钥；新模型默认禁用未定价 + retired 跳过；删除 1..100 + 引用保护；排序全量旧快照 409；批量协议整批原子；调价 1..100 双版本 + 字段白名单 + 2^53−1 + 只改售价；180+ 边界值全部落 `pricingtier/internal` / `channels/internal` 表驱动测试。
- **🛠️ 改判/退役**：`/api/ai/system/*` 同步代理与自定义渠道；`ModelProbe`；服务商目录接入/`ai.yingce.tv`；`runtime_catalog*` 与 `runtime_catalog_plugin`；`transfer` 导出导入（后续）；媒体传输策略（W1 不需要则删）；`Runtime`/`StorePort`/raw/快照/`PublicChannelProjection`/`*Raw`/`var` 别名；`accounts`/`auditview`/`audit` 聚合/`health`（迁出或延后）；`platform.Host`/`PlatformAccess` 三职责门面；进程内 30s 缓存与 `InvalidateRouteCatalog` 回调（换共享版本/短 TTL）。
- **❓ 待确认**：成本价是否进绿地（PR13 表无 cost 列）；`ReferenceVideoBilling` 旧为 bool、新 API 草案为 string 的迁移口径；`enabled=true` 过滤对并发上限读取的影响；调价冲突 400→409；`channel_media_transport` 是否 W1 保留；导出/导入是否 W1 做；旧账号（user 自建）数据迁移策略（W1 无 custom 渠道，旧 `scope=user` 数据如何处理）。
- **必须丢弃**：任何把 `APIKey`/`SecretKey` 放进展示 DTO/快照/通用端口的做法；`Runtime` 后置改写 deps；`protocol.Builtins()` 全局兜底；`nopHost` fail-open；`adapters` 绕环子包；`audit` 后置写。

### 7.4 接入 `assembly` 的窄注入
- `assembly` 构造一次 `channeladmin.New(api.Deps{...})`：`store`（真实 SQL/DB）、`audit.Recorder`、`allow-insecure`/代理白名单（来自配置/policysettings）、可选 `CapabilityNormalizer`（调 `generation/api` 的纯规范化）、`ReferenceChecker`（查 `logicalmodel` 路由/进行中任务引用，用于删除保护——或由 store 查询 `route_attempts`/任务表？**跨域只能经对方 `api`**，绿地由 `logicalmodel/api` 提供引用检查端口注入）。
- `CredentialReader` 只给 `assembly` 装配的执行适配器（provider/generation），不经 HTTP surface；`Directory` 给 logicalmodel/generation；`CallLogger` 给执行/代理路径；`Audit` 由 `module.go` 写；`ConcurrencyLimit` 读取由执行侧并发槽经 `Directory.Channel` 或窄只读端口（见 7.5）。
- 不使用任何全局 registry/`init`/包级可变态；子包 `internal/` 不 import `net/http`/`database/sql`/`os.Getenv`；`store/` 是真库测试（00006 迁移 + CRUD + 部分唯一索引 + 乐观锁）；`api/contracttest.Run` 每个域必跑。
- 最小验收：`check.ps1` G1–G7 全绿；`go test -race ./capability/channeladmin/...`；SQLite 实库迁移/CRUD/唯一索引/版本冲突/软删；contracttest；凭据不回显负例；审计写入（含失败回滚语义）测试。

### 7.5 绿地接管：旧门面 `platform.ChannelConcurrencyLimit`（必读）
> 完整拆解见附加 L2：[`_seam-platform.ChannelConcurrencyLimit.md`](../L2/channeladmin/_seam-platform.ChannelConcurrencyLimit.md)。

- **旧定义/实现**：`platform.Host.ChannelConcurrencyLimit(channelID string) (int, error)`（`platform/host.go:11-18`）；真实实现在 `channeladmin.PlatformAccess.ChannelConcurrencyLimit`（`platform_access.go:56-67`）：`SystemChannel(id)`（只查启用的 system 渠道）→ 返回 `concurrency_limit`；`0` = 用全局；null 渠道 → `ErrChannelNotFound`；Store 空 → 503。`nopHost` 返回 `(0,nil)`（fail-open，`host.go:26-28`）。
- **旧消费**：`platform.Service.AcquireChannelSlot`（`platform/coordination.go:399-432`）：全局默认 `CANVAS_CHANNEL_CONCURRENCY=8`（`coordination.go:27,388-397`、`runtime_policy.go:211`）；`channelLimit>0` 时校验 `1..999`（`min=1,max=999`，`coordination.go:24-26`、`runtime_policy.go:23`）并覆盖全局；随后 `Coordinator.AcquireWithWait(ctx, "channel:"+scope, limit, ttl)`（Redis ZSET 过期槽 / 本地 map 兜底）。调用点：同步代理 `handler/auth.go:338-347`（36m TTL）、生成传输 `provider/transport/client.go:133-141`（`requestTimeout+1m`）、任务 worker `task/application/generation_ports.go:188-216`（`timeout+1m`）；错误码 `ChannelSlotFailureDetails`（`coordination.go:48-60`：`channel_concurrency_wait_timeout` / `wait_cancelled` / `unavailable`）。装配：`cmd/server/bootstrap/host_1.go:69`、`host_adapter_0.go:86`。
- **绿地接管**：① `capability/channeladmin` 只拥有**上限值**（`model_channels.concurrency_limit`，0=全局；1..999；接管的对外形式是 `Directory.Channel(id).ConcurrencyLimit` 或 `Admin.UpdateConcurrencyLimit`，PR13 §1.1 `Admin` 已列「ConcurrencyLimit 读写」）；② 执行侧的**并发槽/租约**（Redis ZSET + TTL、等待超时、错误码、同步代理与 worker 共享同一 `channel:<id>` 槽）归 `capability/generation`/worker 的并发设施，经 `api.Deps` 注入只读渠道上限端口，**不再有 `platform.Host`/`PlatformAccess`/`nopHost`**；③ 默认全局并发 8 迁到 `policysettings`/assembly 配置（不读 env 于 capability）；④ 已禁用/不存在渠道的语义要在新口径中定清（旧 `SystemChannel` 过滤 `enabled=true`，在途任务可能取不到上限 → `channel_concurrency_unavailable`，❓ 建议：并发上限读取与 enabled 解耦，是否可执行由调度前校验决定）；⑤ 测试：0→全局、1/999 覆盖、1000 拒绝、两实例共享槽不超限、租约过期自愈、超时/取消错误码、同步代理+worker 合计 ≤ 渠道上限。

### 7.6 推荐实现顺序（切片）与必须回归的用例
1. **S1 渠道与凭据**：`api` 类型（`Channel`/`ChannelWrite`/`ChannelCredentials`/`ChannelSnapshot=Channel`）+ `channels` 校验 + `store`（`model_channels`）+ `module.New` + `surface/http` 的渠道 CRUD/仅排序/并发上限；审计 `Recorder`；测试：401/403、密文落库、响应无密钥、空 key 不覆盖、URL/proxy/并发边界、删除清密钥、审计与写同事务/失败回滚。
2. **S2 模型**：`channel_models` 保存/删除/批量删、标签/展示名/协议契约/能力版本；`ModelsJSON` 同步语义（新建禁用、移出禁用、retired 跳过）；引用保护（注入端口）；测试：冲突、未启用协议、SecretKey 双密钥、100/101、引用拒绝、能力变化才升版本。
3. **S3 价格档与调价**：`pricingtier/internal` 全套纯函数 + `store` 档位保存/摘要/乐观版本；调价 1..100 双版本 + 字段白名单 + 2^53−1 + 只改售价 + 审计（前后值）；测试：表驱动边界、禁用档不计、全量启用档必填、并发冲突、成本语义（按新裁决）。
4. **S4 批量协议 + 排序**：能力/价档随协议重校验、整批原子、审计同事务；`sort_order` 全量旧快照 409（若保留单条排序则只保留一种）；测试：跨渠道、非系统、能力不适用、并发。
5. **S5 调用日志 + 脱敏**：`calllog`（`api_call_logs` 写入 + `foundation/redact`；不含 headers/cookie/query/key）；在代理/生成/健康路径接入；测试：密钥样式串被脱敏、URL query 不落库、错误摘要截断。
6. **S6 可选/后续**：导出导入（无密钥 + 禁用导入 + 审计）、健康报告（独立读模型）、服务商目录/ModelProbe（需重新立项，不 W1 恢复）。
- **必须回归的负例**：非管理员/未登录；优惠期/隐藏成本不外泄；带 `apiKey/secretKey` 字段的响应不存在；`concurrency_limit` 0/1/999/1000；URL 私网/重定向/用户信息；`useGlobalConcurrency=true`；删除被引用模型整批拒；同渠道模型 key 冲突（含禁用）；价档重复 selector / 负价 / 非法计费组合 / 参考视频缺价 / Token 规则跨零点 / 48+1；调价版本过期/漏档/多键/超 2^53；批量协议能力不适用整批拒；排序过期 409；审计失败时的写语义。

## 8. 开放问题 / 冲突 / legacy-main 对照

1. **legacy-main 无 `channeladmin` 包**（00 §3.1）：等价职责散在旧 `app/`、`repository/`、`handler/`、`platform/`，较旧形态；本 L1 全部证据取 pr10@1b8377ae5 快照，**不得**用 legacy-main 行号/名字互证，也不得把「legacy-main 没有」当「旧仓没有」。绿地不按 legacy-main 回补。
2. **W1 范围与旧功能面冲突（需主控/用户裁定）**：PR13 §1.1 只列 System 渠道 + `channels/pricingtier/calllog/store/surface/http`；旧 channeladmin 还含用户自建渠道、`/api/ai/custom` 中转、`ModelProbe`、服务商目录一键接入、健康报告、模型启停、导出导入、accounts（用户管理）、auditview、审计聚合。除已明确的延后项（自定义渠道/ModelProbe/目录）外，**健康/导出导入/媒体传输策略是否 W1 要做**在本域无裁决——建议全部延后，不塞进 `capability/channeladmin`；`accounts/auditview/audit 聚合` 归各自域。若主控决定 W1 需模型启停，应并入 `Admin` 用例（旧在 health，属错位）。
3. **审计缺口**：PR13 §1.1「所有管理写经 audit 记账」与旧码 `SaveAdminChannelModel`/`DeleteAdminChannelModels`/`Reprice*`/`UpdateAdminChannelModelSort`/`SaveAdminChannelOrder`/目录导入/导出导入**无审计**冲突（本域以圣经为准：补齐）；`applyChannelModelsProtocol` 审计后置失败不回滚（`runtime_protocol_batch.go:139-148`），绿地需同事务或 outbox。调价审计应记录模型/档位前后价与版本。
4. **成本列去留**：旧 `channel_model_price_tiers` 有 `cost_*` 嵌入列（`model/models_channel.go:90`，`json:"-"`），调价要求 `CostPricing.Configured`（`runtime_reprice.go:153-156`）；**导出文件实际包含 `costPricing`**（`transfer.go:80`、`types.go:100-118`、`model/credit_cost.go:5-15`）；而 PR13 §1.1 的 `channel_model_price_tiers` 字段清单没有 cost 列。若绿地丢弃成本，则 `PriceConfigured` 与调价校验须删掉成本前提、导出也不得带成本；若保留，须在 00006 补列且禁止进展示 DTO。**编码前必须裁定**。
5. **`ReferenceVideoBilling` 类型漂移**：旧 `ChannelModel.ReferenceVideoBilling bool`（`model/models_channel.go:73-75`），PR13 §1.1 的 `channel_models` 列同名字段（无类型）；新仓 `api.ChannelModel` 现为 `ReferenceVideoBilling string`。迁移/导入导出与 JSON 合同需统一；旧语义「仅视频生效；开启后按档位的带参考视频价」必须保留。
6. **`PriceCurrency` 单位与档位**：旧 `PriceCurrency` 在模型级（credits/USD/CNY），档位表无币种；PR13 `channel_model_price_tiers` 也无 `price_currency`。旧调价不校验币种；绿地要么沿用「模型级币种作用全档」，要么明确币种在报价时由 billing 处理（`model/models_channel.go:65-67`）；需在 `pricingtier`/`billing` 边界写清。
7. **`api_call_logs` 写入归属是新归属**：旧 channeladmin **不写**日志（仅 `health/report.go` 读），写在 `handler/system_proxy` + `analytics/recording.LogAPICall`（`cmd/server/bootstrap/resource_runtime.go:50-53`）；PR13 §1.1 新增 `CallLogger`（redact 后写）。绿地需把旧写入侧字段语义（含 `source/request_kind/billable/operation/poll_count/usage/tokens` 等，`model/models_channel.go:121-160`）与脱敏规则（`docs/distilled/02` 三.3）迁进 `calllog`；`ApiCallLog` 表字段 PR13 清单更精简（无 `source/request_kind/operation/tokens` 等），需确认是否只保留清单字段、其余丢弃。
8. **并发上限语义**：`ChannelConcurrencyLimit` 只查启用 system 渠道（`repository_channels_settings.go:78-84`），禁用渠道/空 ID 返回 `ErrChannelNotFound` 并使 `AcquireChannelSlot` 报错；是否应为「读取与 enabled 解耦」或「禁用渠道在途任务回退全局」需裁定 ❓；`nopHost` 返回 `(0,nil)` 的 fail-open 必须删。`Admin.UpdateConcurrencyLimit` 的边界 1..999（0 另由「用全局」开关处理）需在 API 定清。
9. **`channel_media_transport` 是否保留**：旧表结构无列、存 `system_settings` 键；PR13 00006 无该字段；删除渠道不清理（孤儿）。W1 若不需要，直接删除 `ChannelInput.MediaTransport`/`ChannelMediaTransport`/设置读写；若需要，归入 `channels` 表/同事务删除。
10. **健康/导出导入/账户管理的边缘细节**：健康报告依赖日志按时间倒序（隐式契约）、`requests7d` 实为输入条数、缓存 30s 且不失效（`health/service.go:148-170`）；导出/导入 `enabled` 对已存在渠道被忽略、`CatalogProviderID` 错误被吞（`transfer.go:178-192`）——若后续实现需修；accounts 单条更新/删除的最后管理员保护非事务（`accounts/service.go:315-347`），并发下可能失守，需在 identity store 事务内做。
11. **测试与证据缺口**：channeladmin 只有 5 个测试文件（`platform_access_test.go` 290 行、`runtime_defaults_test.go` 127、`state_codec_test.go` 64、`reference_video_prices_migration_test.go` 43、`health/wire_test.go` 25）；**没有**价档/调价/批量协议/渠道 CRUD 的旧单测，L2 的数值边界均来自源码静态核实（标注行号），绿地必须补表驱动测试；`reference_video_prices_migration_test.go` 的迁移断言未细读，需在价格切片前补读。
12. **旧仓依赖 `docs/design/gen2/domain-package-discipline` 的裁决**（platform 三分）高于旧码结构；本 L1 的绿地方案遵循 PR13 greenfield + ARCHITECTURE，不新立裁决。
