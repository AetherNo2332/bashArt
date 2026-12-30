# 03 渠道与模型（channels / models）缺口侦察

- 侦察日期：2026-12-19
- 旧仓（只读参考）：`F:\Trae projects\open-ai-canvas`
- 当前仓：`F:\Trae projects\bashArt-greenfield`
- 侦察方式：静态只读代码核对；未跑构建/测试/install，未做 git 操作，未打开浏览器。
- 本报告覆盖：后台系统渠道、渠道模型（定价档/协议/token 规则/标签/健康）、前台逻辑模型（修订/供应线路/价格 SKU/用户分组）、服务商目录向导、协议 adapter 注册表、公共模型目录与报价投影；以及用户侧自定义渠道/模型偏好的对照结论。
- 排除范围：drama / ecommerce / workbench 消费业务包与电商后台配置页不纳入缺口结论；旧仓 SMS 渠道、支付服务商配置不属于本域，仅在边界处注明。
- 状态判据：「已实现」以当前仓代码 + 路由/测试证据为准；宣传文档不算证据。不确定处明确标注「不确定/待确认」。

---

## 1 旧页面功能与行为清单（file:line / 符号证据）

### 1.1 渠道列表与编辑 —— `web/src/pages/admin/channels/channels-page.tsx`

- 渠道分页列表、关键字/状态筛选、URL 状态同步：`ChannelsPage`（`channels-page.tsx:53`）；`loadChannels` 经 `listAdminChannels`（`channels-page.tsx:10` 导入）；健康数据经 `useChannelModelHealth`（`channels-page.tsx:17,61`）聚合为渠道级 24h 请求/成功数（`:63-66`）。
- 渠道新建/编辑对话框：表单值组装 `adminChannelSavePayload`（`:38`），提交经 `createAdminChannel` / `updateAdminChannel`（`:10`）。
- 渠道复制：`duplicateChannel`（`:211-216`）调用 `duplicateAdminChannel(channel.id)`（`:10`），复制后把新渠道插入列表并更新 URL。
- 渠道导出：`exportChannels`（`:228-240`）调用 `exportAdminChannels(ids)`（`:10`），导出 JSON 不含密钥（文案 `:240`）；入口按钮 `:325`（行内「导出」）、`:379`（顶部「导出全部」）。
- 渠道导入：`importChannels`（`:248-276`）读取本地文件，经 `importAdminChannels(payload)`（`:10`）提交；文件选择器 `:384-392`，顶部上传按钮 `:376`。
- 渠道启停、并发、代理、自定义请求头、模型清单/退役清单：表单区（`:418` 起）；头部编辑器 `ChannelHeadersEditor`（`:8`）；传输/媒体字段 `MediaTransportFields`（`:15`）。
- 渠道排序对话框：`ChannelOrderDialog`（`:19` 导入，`:452` 渲染），见 1.5。
- 渠道内模型管理：`ChannelModelManager`（`:16` 导入，`:480` 渲染），见 1.6。
- 全渠道模型面板：`AllChannelModelsPanel`（`:18` 导入，`:363` 渲染），见 1.2。
- 服务商目录向导：`ProviderCatalogWizard`（`:21` 导入，`:571` 渲染），见 1.3。
- 健康徽章：`ChannelHealthBadge`（`:589-597`），展示近 24 小时请求数/成功数与音色；`healthTone` 来自 `channel-model-health`（`:17`）。

### 1.2 全渠道模型面板 —— `web/src/pages/admin/channels/all-channel-models-panel.tsx`

- 筛选维度：关键字、能力（文本/图片/视频/音频）、状态（全部/启用/停用/不健康）、渠道过滤，全部落 URL query（`:50-53`；状态枚举 `:21`）。
- 模型启停：`applyEnabled`（`:135-141`）调用 `setAdminChannelModelEnabled(channelId, id, enabled)`；`toggleEnabled`（`:149-150`）；行内启停按钮 `:216-217`。
- 模型编辑：`openEditor`（`:164`）打开渠道模型编辑器（1.6）。
- 协议目录读取：`loadProtocols`（`:97-106`）调用 `fetchPluginProviderCatalog("admin.system-channel")`（`:9,101`），失败态 `:104-106`。
- 批量改价：选中行 `selectedIds`（`:62`）；批量改价对话框 `ChannelModelRepriceDialog`（`:18`，`:339` 渲染）；入口按钮 `:272`。
- 批量协议：`ChannelModelProtocolDialog`（`:19`，`:325` 渲染）；入口按钮 `:275`。
- 分页/计数：`page/pageSize`（`:58-59`）；可用计数 `enabledCount`（`:133`）；页脚 `:269`。
- 数据来源：`listAdminAllChannelModels`（服务层 `services/api/wallet.ts:361-362`）；健康列由 `health` map 按 `channelModelHealthKey` 取数（`:124`）。

### 1.3 服务商目录向导 —— `web/src/pages/admin/channels/provider-catalog-wizard.tsx`、`provider-catalog-pricing.ts`

- 三步向导：`Step = "pick" | "connect" | "pricing"`（`:20`）；步骤标签 `:23-26`；当前步骤 `step`（`:38`）。
- 目录加载：`load(refresh)`（`:55`），刷新走 `refreshProviderCatalog()`，否则 `getProviderCatalog()`（`:7-10,59`）；关键字/标签过滤 `visibleProviders`（`:76`）、`usedTags`（`:78`）。
- 选择服务商：`choose`（`:80-88`）进入连接步。
- Key 校验：`verify(skip)`（`:100`）；实际校验 `verifyProviderCatalogKey(provider.id, apiKey)`（`:9,114`）；校验结果 `verified`（`:49`）；可跳过校验进入定价步（`:108`）。
- 模型与定价：选中模型 `selected`（`:52`）；默认加价率 `markup = 30`（`:50`）；逐模型加价覆盖 `overrides`（`:51`）；定价合法性 `validMarkup`（`:126`，导入自 `provider-catalog-pricing.ts:17`）；可安装判定 `canInstall`（`:127`）。
- 一键安装：`install`（`:129`）调用 `installProviderCatalog(provider.id, input)`（`:7,133`），安装成功回调 `onInstalled`。
- 定价换算工具（`provider-catalog-pricing.ts`）：`formatCredits / formatWindow / promotionExpiry / matchesProvider / tierPriceLines / tierSpecLabel / validMarkup`（`:17` 导入）；目录模型的人民币成本 → 积分成本与加价售价换算在旧后端 `providercatalog/catalog.go`（见 2.3）。

### 1.4 前台逻辑模型页 —— `web/src/pages/admin/logical-models/logical-models-page.tsx`、`model-routing-capabilities.tsx`

- 模型列表：`models` 经 `listAdminLogicalModels` 读取（服务层 `services/api/logical-models.ts:263-264`）；关键字过滤 `filteredModels`（`:117`）。
- 编辑器标签页：`editorTab`（`:66`），身份 / 能力规格 / 线路 分区（保存失败按字段跳步 `:168`）。
- 能力规格与来源线路：`modelChannelModels`（`:119`）、`modelSourceSpecs`（`:120-125`）；由已启用且权重 > 0 的线路反查渠道模型能力规格；`capabilitySourceError`（`:36,179`）计算配置/可用性错误。
- 保存校验：启用模型必须至少一条供应线路（`:173-175`）；能力规格来源冲突报错并切到能力步（`:178-182`）；提交载荷 `logicalModelPayload`（`:187`），经 `createAdminLogicalModel` / `updateAdminLogicalModel`（服务层 `:269-274`）。
- 启停/归档：`toggleEnabled`（`:204` 区）、归档（`:216-218`）；删除经 `deleteAdminLogicalModel`（服务层 `:277-278`）。
- 线路模拟：`openSimulation`（`:226-241`）组装 `simulationIntent`（能力/操作/输入），调用 `simulateAdminLogicalModel(id, intent)`（服务层 `:281-282`）；行内「模拟线路」按钮 `:284`。
- 列表投影：能力摘要 `CapabilitySummary`（`:262`）；线路可用数 `routes[].available`（`:268-269`）。
- 能力规格纯逻辑：`model-routing-capabilities.tsx`（同目录），提供 `capabilitySpecFromChannelModel / normalizeCapabilitySpecForSources / capabilitySourceError` 等（`logical-models-page.tsx:35-39` 导入）。

### 1.5 渠道排序对话框 —— `web/src/pages/admin/components/channel-order-dialog.tsx`

- 两条排序轴：全局渠道顺序、单渠道内模型顺序（服务层 `channel-order.ts:4-5`：`getChannelOrder(channelId?)`、`saveChannelOrder(channelId?, ids, expectedIds)`）。
- 对话框内拖拽/上下移动重排，提交携带当前 `ids` 与 `expectedIds` 做乐观并发校验（`channel-order-dialog.tsx` 整体；后端端点见 2.1）。

### 1.6 渠道/模型配套组件（`web/src/pages/admin/components/`）

| 文件 | 职责 |
| --- | --- |
| `channel-model-manager.tsx` | 渠道抽屉内模型管理器：模型列表、新增/编辑/删除、启停、定价档与协议入口。 |
| `channel-model-editor.tsx` / `channel-model-editor-form.ts` | 模型编辑表单骨架与表单形状（模型 key、上游 key、展示名、标签、描述、能力、协议、计费模式、图标、能力配置）。 |
| `channel-model-price-tier-fields.tsx` / `channel-model-price-tier-form.ts`（含 `channel-model-price-tier-form.test.ts`） | 定价档字段与表单：选择器（分辨率/视频秒数/上游模型/计费模式/参考视频）、单价与 token 价格、token 价格规则开关、参考视频单价/输出 token 价、启用态、价格版本。 |
| `channel-model-pricing.ts` | 模型价格展示/汇总派生（ scalar 价格 vs 定价档）。 |
| `channel-model-protocol-dialog.tsx` | 批量协议选择对话框（接协议目录）。 |
| `channel-model-reprice-dialog.tsx` | 批量改价对话框（按模型逐档调价）。 |
| `channel-model-tags-editor.tsx` | 模型标签编辑（文本 + 颜色）。 |
| `channel-model-token-rules.tsx` | token 价格规则编辑器（输入/输出/缓存/缓存写入 token 价规则）。 |
| `channel-model-cost-summary.tsx` | 成本摘要展示。 |
| `channel-model-import-selection.ts` | 上游模型拉取后的勾选导入选择形状。 |
| `media-transport-fields.tsx` | 渠道传输/媒体字段（代理、请求头、模型清单等）。 |

### 1.7 用户侧设置页（非后台，旧仓 `web/src/pages/settings/`）

- `channel-settings-pane.tsx`：个人自定义渠道（`scope !== "system"`，`:35`）的新建/编辑/删除、上游模型拉取合并（`mergeFetchedChannelModelCosts`，`:12`）、连接错误判定（`:29`）；配置存本地 config store（`use-config-store`，`:14`），不走后台管理接口。
- `channel-video-pricing.tsx`：个人渠道模型的成本/定价编辑（`ModelCost`，`:17`），协议浏览器 `ModelProtocolBrowser`（`:8`）、连接测试 `testChannelModelConnection`（`:9`）、能力编辑 `ModelCapabilityEditor`（`:10`）；协议目录经 `fetchPluginProviderCatalog("user.custom-channel")`（`:14,31`）。
- `model-default-grid.tsx`：按能力分组展示可用模型并设置个人默认模型（`model-default-grid.tsx` 整体；`ModelOption` 来自目录端口）。
- 边界判断：这一组是用户个人偏好配置，与后台系统渠道/模型管理是两套读写路径；当前仓 account 侧未实现等价物（见 3.F）。

### 1.8 前端 service 模块清单（旧仓 `web/src/services/api/`）

| 模块 | 端点/职责 |
| --- | --- |
| `auth.ts` | 后台系统渠道 CRUD/复制/导入导出（`createAdminChannel` 等，见 1.1）；`GET /channels/system`（`auth.go:118` 对应）。 |
| `wallet.ts` | 渠道模型读/写/启停/排序/上游拉取/导入/连接测试/批量改价/批量协议/批量删除（`:354-446`，端点见 2.1）；定价档内嵌在模型写载荷（`:146,161`）。 |
| `logical-models.ts` | 前台逻辑模型管理 CRUD、单模型报价 `quoteLogicalModel`（`:253-254`）、渠道模型报价 `quoteModel`（`:257-260`）、后台列表/新建/更新/删除（`:263-278`）、线路模拟 `simulateAdminLogicalModel`（`:281-282`）；公共目录 `getModelCatalog`（`:249-250`）。 |
| `provider-catalog.ts` | 目录浏览 `getProviderCatalog`（`:67-68`）、刷新 `refreshProviderCatalog`（`:71-72`）、Key 校验 `verifyProviderCatalogKey`（`:75-76`）、一键安装 `installProviderCatalog`（`:79-80`）。 |
| `channel-order.ts` | 全局/渠道内模型排序读写（`:4-5`）。 |
| `channel-transport.ts` | 渠道传输构造（`:31`）。 |
| `custom-channel-relay.ts` | 自定义渠道中继请求构造（`:13`）。 |
| `image-models.ts` | 上游模型拉取 `fetchImageModels`（`:19`）、渠道模型拉取 `fetchChannelModels`（`:42`，经 `POST /ai/models` `:49`）。 |
| `image-protocols.ts` / `image-transport.ts` / `image-streaming.ts` | 各协议请求体构造、渠道出站 JSON 调用、流式响应解析（协议适配前端镜像）。 |
| `video-transport.ts` 及 `video-provider-*.ts` | 视频渠道传输与各上游（agnes/gemini/minimax/newapi/novita/openai/seedance 等）协议适配。 |

---

## 2 旧后端 HTTP 端点 / 服务 / 表

### 2.1 端点注册表

路由注册位置：旧仓 `backend/internal/handler/` 各文件内直接挂到 `gin.RouterGroup`；服务方法在 `backend/internal/service/`（别名层），实现落在 `backend/internal/app/`。

#### 2.1.1 系统渠道（`handler/admin_channel_routes.go`）

| 方法 | 路径 | handler:line | service 方法 | app 实现 |
| --- | --- | --- | --- | --- |
| GET | `/admin/channels` | `admin_channel_routes.go:14` | `AdminSystemChannelPage` | `app/admin_channels.go` |
| POST | `/admin/channels` | `:32` | `CreateSystemChannel` | `app/admin_channels.go` |
| POST | `/admin/channels/:id/duplicate` | `:50` | `DuplicateSystemChannel` | `app/admin_channels.go` |
| PATCH | `/admin/channels/:id` | `:63` | `UpdateSystemChannel` | `app/admin_channels.go` |
| DELETE | `/admin/channels/:id` | `:81` | `DeleteSystemChannel` | `app/admin_channels.go` |
| POST | `/admin/channels/export` | `:94` | `ExportSystemChannels` | `app/admin_channels.go`（导出不含密钥，`:93` 注释） |
| POST | `/admin/channels/import` | `:117` | `ImportSystemChannels` | `app/admin_channels.go` |
| GET | `/admin/provider-catalog` | `:136` | `AdminProviderCatalog(ctx, user, false)` | `app/provider_catalog.go` + `internal/providercatalog/catalog.go` |
| POST | `/admin/provider-catalog/refresh` | `:149` | `AdminProviderCatalog(ctx, user, true)` | 同上 |
| POST | `/admin/provider-catalog/:id/verify` | `:162` | `VerifyProviderCatalogKey` | `app/provider_catalog.go` |
| POST | `/admin/provider-catalog/:id/install` | `:181` | `InstallProviderCatalog` | `app/provider_catalog.go` |

#### 2.1.2 渠道模型（`handler/finance_model_read_routes.go` / `finance_model_mutation_routes.go` / `finance_model_import_routes.go` / `finance_model_batch_routes.go` / `channel_order.go`）

| 方法 | 路径 | handler:line | service 方法 / 备注 |
| --- | --- | --- | --- |
| GET | `/admin/channels/:id/models` | `finance_model_read_routes.go:11` | 单渠道模型列表 |
| GET | `/admin/channel-models` | `:29` | 跨渠道模型聚合列表 |
| GET | `/admin/channel-models/health` | `:46` | 健康探测聚合（24h/7d 成功率、P95，见 2.4） |
| PATCH | `/admin/channels/:id/models/:modelId/enabled` | `:59` | 模型启停 |
| PATCH | `/admin/channels/:id/models/:modelId/sort` | `finance_model_mutation_routes.go:10` | 模型排序写入 |
| DELETE | `/admin/channels/:id/models/:modelId` | `finance_model_mutation_routes.go:27` | 删除模型 |
| POST | `/admin/channels/:id/models/fetch` | `finance_model_import_routes.go:11` | 拉取上游模型清单 |
| POST | `/admin/channels/:id/models/import` | `:28` | 勾选导入上游模型 |
| POST | `/admin/channels/:id/models/test` | `:50` | 连接/模型探测（10 分钟超时，前端 `wallet.ts:400-401`） |
| POST | `/admin/channels/:id/models` | `:72` | 新建渠道模型（定价档内嵌载荷） |
| POST | `/admin/channels/:id/models/batch-delete` | `:75` | 批量删除 |
| POST | `/admin/channels/:id/models/batch-reprice` | `finance_model_batch_routes.go:10` | 单渠道批量改价 |
| POST | `/admin/channels/:id/models/batch-protocol` | `:31` | 单渠道批量协议 |
| POST | `/admin/channel-models/batch-protocol` | `:54` | 跨渠道批量协议 |
| POST | `/admin/channel-models/batch-reprice` | `:77` | 跨渠道批量改价 |
| PATCH | `/admin/channels/:id/models/:modelId` | `:98` | 更新渠道模型 |
| GET/PUT | `/admin/channels/order` | `channel_order.go:10-42` | 全局渠道顺序读写（`AdminChannelOrder` / `SaveAdminChannelOrder`） |
| GET/PUT | `/admin/channels/:id/models/order` | `channel_order.go:10-42` | 渠道内模型顺序读写 |

#### 2.1.3 前台逻辑模型（`handler/logical_models.go`）

| 方法 | 路径 | handler:line | service 方法 | app 实现 |
| --- | --- | --- | --- | --- |
| GET | `/models` | `logical_models.go:13` | `PublicLogicalModelsForUser` | `app/logical_models.go` |
| POST | `/models/available` | `:26` | `PublicLogicalModelsForUser(intent)` | 同上（按能力意图过滤） |
| POST | `/models/:id/quote` | `:44` | `QuoteLogicalModel` | `app/logical_model_quote.go` |
| GET | `/admin/logical-models` | `:62` | `AdminLogicalModels` | `app/logical_models.go` / `logical_models_catalog.go` / `logical_models_coverage.go` |
| POST | `/admin/logical-models` | `:75` | `SaveAdminLogicalModel` | `app/logical_models.go` |
| PATCH | `/admin/logical-models/:id` | `:78` | `SaveAdminLogicalModel` | 同上 |
| DELETE | `/admin/logical-models/:id` | `:81` | `DeleteAdminLogicalModel` | 同上 |
| POST | `/admin/logical-models/:id/simulate` | `:93` | `SimulateLogicalModelRoute` | `app/model_router.go` / `logical_model_source.go` |

#### 2.1.4 公共渠道模型目录与上游代理（`handler/model_catalog.go`、`channel_models.go`、`auth.go`）

| 方法 | 路径 | handler:line | service 方法 / 备注 |
| --- | --- | --- | --- |
| GET | `/model-catalog` | `model_catalog.go:32` | `ModelCatalogForUser(nil)`：公共渠道模型目录投影 |
| POST | `/model-catalog/available` | `:46` | `ModelCatalogForUser(intent)`：按能力意图过滤 |
| POST | `/model-catalog/quote` | `:14` | `QuoteChannelModel`：渠道模型报价 |
| POST | `/ai/models` | `channel_models.go:14` | 上游模型清单拉取代理（经后端转发） |
| GET | `/channels/system` | `auth.go:118` | 前台可见系统渠道清单（脱敏投影） |

### 2.2 数据表清单

模型定义在旧仓 `backend/internal/model/`；建表/迁移在 `backend/internal/database/`（`schema.go`、`schema_models.go`、`migrations.go` 及各 `migrations_*.go`）。

| 表名 | 模型定义:line | 用途 |
| --- | --- | --- |
| `model_channels` | `model/models_channel.go:9` | 系统/个人渠道：启用态、排序、Base URL、密钥、协议格式、并发上限、代理、模型清单/退役清单、请求头、目录服务商来源。 |
| `channel_models` | `model/models_channel.go:42` | 渠道模型：模型 key/上游 key、展示名、标签 JSON、描述、排序、图标、能力、协议、计费模式、scalar 单价与 token 价、价格配置标记、启用态、价格版本/币种、能力配置 JSON/版本、目录模型 key、参考视频计费。 |
| `channel_model_price_tiers` | `model/models_channel.go:89` | 定价档：选择器 key/JSON、分辨率、视频秒数、上游模型 key、计费模式、单价与 token 价、token 价格规则开关/JSON、参考视频单价/输出 token 价、价格配置标记、启用态、价格版本。 |
| `api_call_logs` | `model/models_channel.go:121` | 脱敏上游调用日志：用户/追踪/请求/渠道/任务、能力、协议、模型、状态、HTTP 状态、延迟、错误摘要、时间戳。 |
| `logical_models` | `model/models_logical_model.go:13` | 前台逻辑模型：编码/名称/图标/描述/能力/启用态/排序、修订序列、当前修订、来源渠道模型、价格策略/计费模式与单价/输入输出/缓存/缓存写入价、遗留模型 ID JSON、归档时间。 |
| `logical_model_revisions` | `model/models_logical_model.go:45` | 不可变已发布修订：能力规格 JSON、默认选项 JSON、创建人、创建时间。 |
| `logical_model_routes` | `model/models_logical_model.go:55` | 修订 → 渠道模型线路：启用态、优先级、权重。 |
| `route_attempts` | `model/models_logical_model.go:66` | 线路派发留痕：任务/线路轮次/尝试序号、逻辑模型/修订/线路/渠道模型/渠道、状态、派发状态、上游请求 ID、失败码/信息、起止时间。 |
| `logical_model_price_skus` | `model/models_logical_model.go:88` | 修订内价格 SKU：编码/名称、选择器 key/JSON、计费模式、单价与 token 价、优先级、启用态、版本。 |
| `user_groups` | `model/models_user_group.go:26` | 用户分组：编码/名称/描述/徽章/排序、倍率基点、USD/CNY 兑换积分比例、是否全渠道、模型覆盖 JSON。 |
| `user_group_channels` | `model/models_user_group.go:44` | 分组可见渠道绑定（`AllChannels=true` 时不读本表）。 |
| `user_group_model_overrides` | `model/models_user_group.go:52` | 分组内单模型倍率/兑换比例覆盖（JSON 形状，随 `user_groups.model_overrides_json` 存储）。 |

补充：旧仓 `model/model_sku.go`、`model/token_price_rules.go:21/83/105` 定义 SKU 与 token 价格规则形状；`model/models_finance.go:135` 另有历史 `ModelPricing` 表（旧兼容路径，新后台界面只提交定价档，见 `wallet.ts:146` 注释）。

### 2.3 服务商目录来源（无持久表）

- 目录解析包：`backend/internal/providercatalog/catalog.go:1-6`——解析托管静态 JSON 目录，按推广期过滤，并把推荐模型人民币成本换算为积分成本与加价售价。
- 常量：`SchemaVersion=1`、`MaxRecommendedModels=5`、`MaxProviders=200`、`MaxCatalogBytes=2MiB`、`MicrocreditsPerYuan=1_000_000`、`MaxMarkupPercent=1000`（`catalog.go:20-28`）。
- 视图结构：`Catalog / Tag / Provider`（`catalog.go:36-60`），Provider 含连接信息、推广起止、永久标记、推荐模型与加价配置。
- 校验：只接受 https Base URL，逐字段长度/取值校验（`catalog.go:4-5`）；协议是否被当前版本支持由调用方判断。

### 2.4 关键服务域说明（旧后端）

- **健康探测**：`app/admin_channel_model_health.go:78` `AdminChannelModelHealth(actor, channelID)`；30 秒内存缓存（`:22,102-103`）；日志上限 50,000 条（`:21,118`）；统计窗口 24h 与 7d（`:29-35,131,140-167`）；指标含请求数、成功/失败数、成功率、7d 成功率、24h P95 延迟、最近 10 次成功/失败、最后失败时间（`:26-40,148-151,173-175`）。
- **定价档匹配**：`app/channel_model_pricing.go`、`app/channel_models_pricing.go` 按选择器解析定价档；token 价格规则在定价档内开关（`channel_model_price_tiers.token_price_rules_*`）。
- **线路模拟与可用性**：`app/model_router.go`、`app/model_router_capability.go`、`app/logical_model_source.go`、`app/logical_models_coverage.go`、`app/model_availability.go` 负责候选解析、权重/优先级、能力规格覆盖与配置/可用性错误投影。
- **分组倍率与货币换算**：`app/logical_model_billing.go`、`app/logical_model_quote.go` 按分组倍率基点与 USD/CNY 兑换积分比例折算报价；模型级覆盖优先于分组默认。
- **协议批量与标签**：`app/channel_model_protocol_batch.go`（批量协议写入）、`app/channel_model_tags.go`（标签规范化）、`app/channel_model_catalog.go`（目录模型标签/描述派生）。
- **渠道复制/导入导出/传输**：`app/admin_channels.go`、`app/channel_transfer.go`、`app/channel_outbound.go`、`app/channel_presentation.go`。

---

## 3 当前实现状态逐项对照

当前仓后端能力：`backend/capability/{channeladmin, logicalmodel, provider, protocol, generation, agentgateway, ...}`；装配在 `backend/assembly/workbench.go`；迁移 `backend/migrations/00015_channeladmin.sql`、`00016_logicalmodel.sql`。前端：`web/src/features/admin`（配置对象注册表 + 端口）、`web/src/capabilities`（无渠道/模型包）、`web/src/app/adapters`、`web/src/services/api`（仅 `canvas.ts`、`http.ts`）。

### 3.A 渠道：CRUD / 复制 / 导入导出 / 排序 / 连接 / 健康

| 旧功能 | 状态 | 当前仓证据 | 差距说明 |
| --- | --- | --- | --- |
| 渠道创建 / 更新 / 删除 | **已实现** | `channeladmin/api/contract.go:191-193`（`CreateChannel/UpdateChannel/DeleteChannel`）；store `contract.go:215-219,227`；HTTP `channeladmin/surface/http/handler.go:53-86`；装配 `assembly/workbench.go:153-160,268-269`；表 `migrations/00015_channeladmin.sql:5-25` | 端点形态为 RESTful `/admin/channels`、`/admin/channels/:id`（PUT/DELETE），旧仓为 POST/PATCH/DELETE，语义对齐。 |
| 渠道启停 | **半实现** | `Admin.UpdateChannelEnabled`（`api/contract.go:194`）与 store 方法（`:220`）具备；HTTP 路由表（`handler.go:49-120`）未挂独立启停端点，只能经通用 `PUT /admin/channels/:id` 载荷 `enabled`（`ChannelWrite.Enabled`，`:45`）翻转 | 旧仓有独立 `PATCH .../enabled`；当前仓方法/存储已有，HTTP 未单列启停路由。 |
| 渠道并发上限 | **已实现** | `api/contract.go:195` `UpdateConcurrencyLimit`；store `:221`；HTTP `handler.go:60-69`（`PUT /admin/channels/:id/concurrency`） | — |
| 渠道排序（全局顺序） | **半实现** | 表有 `sort_order`（`00015_channeladmin.sql:11`）；DTO 有 `SortOrder`（`api/contract.go:23,47`） | 无重排端点、无批量排序写入；旧仓 `GET/PUT /admin/channels/order` 缺失。 |
| 渠道复制 duplicate | **缺失** | 当前仓 `channeladmin` api/HTTP 无 duplicate 方法/路由（`api/contract.go:190-200`；`handler.go:49-120`） | 需新增 Admin 方法 + 端点；复制不含密钥的规则沿用旧仓口径。 |
| 渠道导入 / 导出 | **缺失** | 同上，无 export/import 方法与路由；web services 无对应客户端 | 需新增服务端序列化/校验/导入聚合与 HTTP 端点；导出脱敏规则沿用旧仓。 |
| 渠道排序对话框（前端） | **缺失** | 前端注册表 `features/admin/model/configs/registry.ts:245-260` 渠道页为占位；动作全部 `disabled: true`（`:256-259`） | 见 5.A。 |
| 连接/健康探测聚合 | **半实现** | 表 `api_call_logs` 存在（`00015_channeladmin.sql:97-112`）；写入端口 `CallLogger.Log`（`api/contract.go:203-205`）；store `InsertCallLog`（`store/store.go:567-568`） | 无健康聚合读端口/端点：旧仓 24h/7d 成功率、P95、最近结果、最后失败时间均无对应实现；HTTP 无 `/admin/channel-models/health`。 |
| 渠道出站凭证读取（执行侧） | **已实现** | `CredentialReader.Credentials`（`api/contract.go:209-211`）；store `:222`；装配 `NewLogicalModelChannelAccess` 之外，执行适配器经凭证端口取数（`workbench.go:167,304`） | 凭证不进展示 DTO（`api/contract.go:15-17,62-71`）。 |

### 3.B 渠道模型：启停 / 定价档 / 协议 / 改价 / token 规则 / 标签 / 批量

| 旧功能 | 状态 | 当前仓证据 | 差距说明 |
| --- | --- | --- | --- |
| 渠道模型保存（新建/更新） | **已实现** | `Admin.SaveChannelModel`（`api/contract.go:196`）；store `:223`；HTTP `POST /admin/channel-models`（`handler.go:87-93`）；表 `channel_models`（`00015_channeladmin.sql:30-60`） | DTO 覆盖模型 key/上游 key、展示名/渠道名、标签 JSON、描述、排序、图标、能力、协议、计费模式、scalar 价格、价格配置标记、启用态、价格版本/币种、能力配置 JSON/版本、目录模型 key、参考视频计费（`api/contract.go:74-103`）。 |
| 渠道模型删除 | **已实现** | `Admin.DeleteChannelModel`（`api/contract.go:197`）；store `:227`；HTTP `DELETE /admin/channel-models/:id`（`handler.go:94-100`） | — |
| 定价档保存 / 删除 | **已实现** | `Admin.SavePriceTier/DeletePriceTier`（`api/contract.go:198-199`）；store `:228,230-231`；HTTP `POST /admin/price-tiers`、`DELETE /admin/price-tiers/:id`（`handler.go:101-114`）；表 `channel_model_price_tiers`（`00015:67-91`） | 定价档 DTO 覆盖选择器、分辨率、视频秒数、上游模型、计费模式、单价/token 价、token 规则开关/JSON、参考视频单价/输出 token 价、启用态、价格版本（`api/contract.go:115-138`）。 |
| 定价档匹配（选择器解析） | **已实现** | `Directory.MatchPriceTier`（`api/contract.go:179`）；选择器形状 `PriceTierSelector`（`:141-149`） | 供计费/报价侧解析定价档。 |
| 模型启停（独立端点） | **半实现** | `ChannelModel.Enabled` 字段在保存合同中（`api/contract.go:94`）；无独立 toggle 方法/端点 | 旧仓 `PATCH /admin/channels/:id/models/:modelId/enabled` 缺失；当前只能整模型载荷保存。 |
| 模型排序写入 | **半实现** | 表/DTO 有 `SortOrder`（`00015:39`；`api/contract.go:83`） | 旧仓 `PATCH .../sort` 与渠道内模型顺序读写缺失。 |
| 跨渠道模型聚合列表（读） | **半实现** | `Directory.ChannelModels(channelID)`、`ChannelModelByID`、`PriceTiers`（`api/contract.go:174-178`）；store 对应方法（`:224-226,229-230`） | HTTP 未暴露列表：无 `GET /admin/channel-models`、无 `GET /admin/channels/:id/models` 面板聚合；前端占位（见 5.A）。 |
| 上游模型拉取 fetch / 勾选导入 import | **缺失** | `channeladmin` 无上游清单拉取/导入端口（`api/contract.go:171-200`） | 旧仓 `POST .../models/fetch`、`POST .../models/import` 缺失；需要出站端口 + 上游模型清单解析。 |
| 连接/模型测试 test | **缺失** | 同上，无 test 探测端口 | 旧仓 `POST .../models/test` 缺失；执行探测需复用 provider/protocol 中立执行传输。 |
| 批量改价 / 批量协议 | **缺失** | 无批量 Admin 方法（`api/contract.go:190-200`） | 旧仓单渠道/跨渠道 `batch-reprice`、`batch-protocol` 四个端点缺失。 |
| 批量删除模型 | **缺失** | 无批量删除方法 | 旧仓 `POST .../models/batch-delete` 缺失。 |
| 模型标签编辑器（前端） | **缺失** | DTO `TagsJSON` 已存在（`api/contract.go:81`）；前端无标签编辑组件 | 旧仓 `channel-model-tags-editor.tsx` 等价物缺失。 |
| token 价格规则编辑（前端） | **缺失** | 定价档 DTO `TokenPriceRulesEnabled/JSON` 已存在（`api/contract.go:129-130`） | 旧仓 `channel-model-token-rules.tsx` 等价物缺失；规则形状已落库。 |
| 模型协议选择（前端） | **缺失** | 后端协议注册表已具备（见 3.E）；前端无协议选择对话框 | 旧仓 `channel-model-protocol-dialog.tsx` 等价物缺失。 |

### 3.C 前台逻辑模型：CRUD / 修订 / 线路 / 价格 SKU / 分组 / 模拟 / 报价 / 目录投影

| 旧功能 | 状态 | 当前仓证据 | 差距说明 |
| --- | --- | --- | --- |
| 逻辑模型创建 / 更新 / 归档 | **已实现** | `Admin.CreateModel/UpdateModel/ArchiveModel`（`logicalmodel/api/contract.go:206-208`）；HTTP `POST /admin/logical-models`、`PUT/DELETE /admin/logical-models/:id`（`logicalmodel/surface/http/handler.go:88-130`）；表 `logical_models`（`00016:5-28`） | 删除为归档语义（`handler.go:120-122`）。 |
| 不可变修订发布 | **已实现** | `Admin.PublishRevision`（`contract.go:209`）；HTTP `POST /admin/logical-models/:id/revisions`（`handler.go:95-113`）；表 `logical_model_revisions`（`00016:35-43`） | 能力规格/默认选项 JSON 落修订。 |
| 供应线路保存 / 删除 | **已实现** | `Admin.SaveRoute/DeleteRoute`（`contract.go:210-211`）；HTTP `POST /admin/logical-routes`、`DELETE /admin/logical-routes/:id`（`handler.go:131-144`）；表 `logical_model_routes`（`00016:50-59`） | 线路含启用态、优先级、权重（`contract.go:74-83`）。 |
| 价格 SKU 保存 / 删除 | **已实现** | `Admin.SavePriceSKU/DeletePriceSKU`（`contract.go:212-213`）；HTTP `POST /admin/logical-price-skus`、`DELETE /admin/logical-price-skus/:id`（`handler.go:145-158`）；表 `logical_model_price_skus`（`00016:66-84`） | SKU 含选择器、计费模式、单价/token 价、优先级、启用态、版本（`contract.go:86-103`）。 |
| 用户分组 CRUD / 渠道范围 | **已实现** | `Groups.Create/Update/Delete/Group/List/Policy/UpdateChannels`（`contract.go:225-233`）；HTTP `POST /admin/user-groups`、`PUT /admin/user-groups/:id/channels`、`PUT/DELETE /admin/user-groups/:id`（`handler.go:159-192`）；表 `user_groups`、`user_group_channels`（`00016:115-142`） | 分组倍率基点、USD/CNY 兑换积分比例、模型覆盖 JSON（`contract.go:166-181`）。 |
| 分组倍率 / 货币换算 | **已实现** | `Groups.EffectiveMultiplier/ConvertPrice`（`contract.go:231-232`） | 供报价侧折算；计费落账边界归 billing。 |
| 路由候选解析 / 锁定 | **已实现** | `Router.Candidates/Select/Resolve`（`contract.go:218-220`）；线路派发留痕 `Attempts.Start/Advance/Recover`（`:238-240`）；表 `route_attempts`（`00016:91-108`） | 任务锁定修订快照，后续目录编辑不改已提交任务（`contract.go:106-124`）。 |
| 后台逻辑模型聚合列表（含线路可用态/分组/定价档/错误） | **半实现** | 目录读 `Directory.Models/Model/ModelByCode/Revision/Routes/PriceSKUs`（`contract.go:196-202`）；HTTP 公开读 `GET /api/models`、`GET /api/models/:code`（`handler.go:46-73`） | HTTP admin 无 `GET /admin/logical-models`；旧仓后台投影（线路 `available`、可用分组、定价档、配置/可用性错误分类）缺失；公开单模型读只回 model+revision+routes，不含定价档/分组/错误。 |
| 线路模拟 simulate | **缺失** | `Router` 有候选解析，但无模拟端点/服务方法；HTTP 无 `POST /admin/logical-models/:id/simulate` | 旧仓 `SimulateLogicalModelRoute` 缺失；可复用 `Router.Candidates/Select` + 意图过滤实现。 |
| 逻辑模型报价 quote | **缺失** | 分组换算端口存在（`Groups.ConvertPrice`），但无 Quote 服务方法与端点；HTTP 无 `POST /models/:id/quote` | 旧仓 `QuoteLogicalModel` 缺失；报价组合价格 SKU + 分组倍率/货币换算，计费口径归 billing。 |
| 公共渠道模型目录投影（`/model-catalog`、`/model-catalog/available`、`/model-catalog/quote`） | **缺失** | 当前公开目录只读逻辑模型（`handler.go:46-73`）；无渠道模型目录投影端点 | 旧仓 `ModelCatalogForUser`、`QuoteChannelModel` 缺失；归属渠道模型读轴还是逻辑模型投影，**不确定/待确认**（设计定稿裁决）。 |
| 能力规格来源冲突 / 可用性错误投影 | **半实现** | 修订 `CapabilitySpecJSON` 已落库；`RouteCandidate` 携带渠道/模型启用态与能力规格（`contract.go:127-136`） | 旧仓前端 `capabilitySourceError` 式的配置/可用性错误分类聚合与后台展示缺失；后端无对应错误投影端口。 |

### 3.D 服务商目录向导

| 旧功能 | 状态 | 当前仓证据 | 差距说明 |
| --- | --- | --- | --- |
| 目录浏览 / 刷新 | **缺失** | `provider` 能力为内置 adapter 注册表 + 中立传输（`provider/module.go:17-57`）；无远程目录拉取/缓存；`channeladmin` 无目录端口 | 旧仓 `GET/POST /admin/provider-catalog(/refresh)` 缺失；目录来源解析（推广期过滤、成本→积分/加价换算）无对应实现。 |
| Key 校验 verify | **缺失** | 无校验端口；执行传输可复用 `provider.Execute`（`module.go:66-68`） | 旧仓 `POST /admin/provider-catalog/:id/verify` 缺失；校验只接受 https、逐字段校验规则沿用旧仓。 |
| 一键安装 install | **缺失** | 无安装命令端口；渠道写入已由 `channeladmin.Admin.CreateChannel` 具备 | 旧仓 `POST /admin/provider-catalog/:id/install` 缺失；安装=按目录模型创建渠道 + 渠道模型/定价档，复用现有写端口。 |
| 前端三步向导 | **缺失** | 前端无目录向导组件；注册表无对应配置项 | 见 5.A。 |

### 3.E 协议 adapter 注册表与上游执行

| 旧功能 | 状态 | 当前仓证据 | 差距说明 |
| --- | --- | --- | --- |
| 协议 adapter 注册表（解析/列表/能力判定） | **已实现** | `protocol/api/contract.go:246-250`（`Resolve/List/IsCapability`）；`provider/module.go:28-56` 注册 text（chat-completion/openai-response/claude-api）、image（openai/gemini/ark/grok/jimeng）、video（ark/veo/minimax/newapi）、audio（openai/async/doubao-tts） | 注册表为内存冻结表，无 DB 表。 |
| 中立执行传输（凭证注入、脱敏响应） | **已实现** | `provider/api/contract.go:199-225`（`FetchRequest/Response`、`ExecuteRequest/Result`）；`provider/module.go:66-74`；装配 `workbench.go:178-182` | 凭证由受信宿主注入，adapter 不接触密钥（`contract.go:123-124`）。 |
| 协议元数据后台浏览（协议浏览器/选择器数据源） | **半实现** | `Registry.List(surface, capability, includeUnavailable)` 已具备（`contract.go:248`）；HTTP 未暴露协议目录读端点 | 旧仓前端 `ModelProtocolBrowser`/协议对话框经目录拉取元数据；当前无对应 HTTP 面。 |
| 生成冻结 / 轮询引擎 | **已实现** | `generation/api/contract.go:50-58`（`CapabilitySpec`）、`:74-87`（`FrozenSubmission`）、`:90-106`（`PollState`）；子包 `operation/ polling/ reference/ submission/ store/`（`capability/generation/` 目录） | 纯引擎，无 surface/http；供 task/assembly 消费。 |

### 3.F 用户侧自定义渠道 / 模型偏好

| 旧功能 | 状态 | 当前仓证据 | 差距说明 |
| --- | --- | --- | --- |
| 个人自定义渠道配置（前端本地 config store） | **缺失** | 当前 `web/src/app/adapters/account-capability-ports.ts` 无渠道/模型端口；`web/src/capabilities` 无渠道/模型包 | 旧仓 `channel-settings-pane.tsx` 等价物未实现；是否在新仓保留个人渠道配置，**不确定/待确认**（可能归 account 能力或按新设计裁剪）。 |
| 个人渠道模型定价/连接测试/协议选择 | **缺失** | 同上 | 旧仓 `channel-video-pricing.tsx` 等价物未实现。 |
| 个人默认模型网格 | **缺失** | creation/workbench/drama/agent/tasks 的 `listModels` 端口均为 unavailable 回退（如 `features/creation/api/unavailable-ports.ts:27`、`features/workbench/hooks/use-workbench-catalog.ts:58`） | 模型选择器候选目录未接；依赖 3.C 公开目录投影落地。 |

---

## 4 缺口明细：Go 缺失包与子包（gen2 建议路径）

> 架构判据（`AGENTS.md` §3、`backend/ARCHITECTURE.md`）：能力包 `api/` 只导出接口/DTO/常量/错误分类；外部能力经 `api/deps.go` 端口由 `assembly/` 注入；跨域只发只读快照 DTO；迁移按域前缀集中；不在域内重算价格/权限/目录。

### 4.1 `capability/channeladmin` 增补管理面读与运维写（半实现收口）

**现状**：渠道 CRUD、渠道模型/定价档保存删除、调用日志写入端口已具备；管理面读聚合、启停/排序写、上游拉取/导入/测试、批量操作、健康探测聚合缺失。

**建议增补**：

- `api/contract.go`（或 `api/deps.go` 端口分组）
  - `Directory` 增补跨渠道模型聚合读：`ListChannelModels(ctx, includeDisabled) ([]ChannelModelSnapshot, error)`（含渠道启用态、模型启用态、能力、协议、计费模式、价格配置标记、健康摘要引用）；单渠道列表与按 ID 读已存在（`contract.go:174-176`）。
  - `Admin` 增补：`ToggleChannelModelEnabled(ctx, actor, id, enabled)`、`ReorderChannels(ctx, actor, ids)`、`ReorderChannelModels(ctx, channelID, ids)`、`DuplicateChannel(ctx, actor, id)`、`ExportChannels(ctx, ids) ([]ChannelExport, error)`、`ImportChannels(ctx, ChannelImport) (ImportResult, error)`、`FetchUpstreamModels(ctx, actor, channelID)`、`ImportUpstreamModels(ctx, actor, channelID, modelKeys)`、`TestChannelModel(ctx, actor, TestRequest) (TestResult, error)`、`BatchRepriceChannelModels(ctx, actor, BatchRepriceInput)`、`BatchProtocolChannelModels(ctx, actor, BatchProtocolInput)`、`BatchDeleteChannelModels(ctx, actor, ids)`。
  - 错误分类沿用现有 `api/errors.go` 口径；新增 not-found/conflict/upstream-unavailable 分类时在 api 内定义。
- `store/`
  - 增补聚合查询（跨渠道模型 join 渠道启用态）、排序事务（单事务更新 `sort_order`）、导入校验与冲突判定；沿用 `store.go:567-568` 同款 `Atomic` 模板，不引入共享 repository。
- `surface/http/`
  - 增补路由：`GET /admin/channel-models`、`GET /admin/channels/:id/models`、`PATCH /admin/channels/:id/models/:modelId/enabled`、`PATCH /admin/channels/:id/models/:modelId/sort`、`POST /admin/channels/:id/duplicate`、`POST /admin/channels/export`、`POST /admin/channels/import`、`POST /admin/channels/:id/models/fetch`、`POST /admin/channels/:id/models/import`、`POST /admin/channels/:id/models/test`、`POST /admin/channels/:id/models/batch-delete`、`POST .../batch-reprice`、`POST .../batch-protocol`、`POST /admin/channel-models/batch-reprice`、`POST /admin/channel-models/batch-protocol`。
- 健康探测子包：`capability/channeladmin/health/`（或 `app/` 内 health 子目录）
  - 输入：`api_call_logs` 只读查询端口；输出：24h/7d 请求/成功/失败、成功率、P95、最近 N 次结果、最后失败时间、计算时间、是否截断。
  - `api` 暴露 `HealthDirectory` 端口；`surface/http` 增补 `GET /admin/channel-models/health`。
  - 缓存口径（30s TTL、50k 条上限）可在能力内声明；是否物化健康表按性能需要再定，**不确定/待确认**。
- 迁移：`00015_channeladmin.sql` 表结构已覆盖渠道/模型/定价档/日志；除健康物化表外预计无需新表。**2026-12-26 列口径**：领域状态 / 类别可结构化列与物化表，按 §11.3 边界；归属与 owner 域前缀迁移待裁决。

### 4.2 服务商目录能力（远程目录解析 + 校验 + 安装）

**归属判断**：目录是「模型内容唯一来源」的读轴，旧仓为独立 `providercatalog` 包（纯解析 + 远程拉取，无业务规则）。建议二选一，**不确定/待确认**：

- 方案 A（推荐）：新能力包 `capability/providercatalog/`
  - `api/`：`CatalogView / ProviderView / CatalogModelView` DTO；`CatalogReader`（浏览/刷新）、`Verifier`（Key 校验）、`Installer`（一键安装）端口；错误分类（catalog-unavailable / invalid-credentials / invalid-input）。
  - `source/`：远程静态 JSON 拉取、schema 版本校验、推广期过滤、成本→积分/加价换算规则（常量沿用旧仓 `catalog.go:20-28`）；出站经 `api/deps.go` 声明的 Fetch 端口，装配层注入 `foundation/outbound` 客户端（复用 `assembly/workbench.go:174-182` 既有 outbound）。
  - `store/`：目录快照缓存表（可选；若纯远程则无表）。
  - `surface/http/`：`GET /admin/provider-catalog`、`POST /admin/provider-catalog/refresh`、`POST /admin/provider-catalog/:id/verify`、`POST /admin/provider-catalog/:id/install`。
  - 装配：`assembly/` 新增目录能力接线，Installer 内部调用 `channeladmin.Admin.CreateChannel/SaveChannelModel/SavePriceTier`（跨域只走对方 api 端口，不读对方表）。
- 方案 B：作为 `capability/channeladmin/providercatalog/` 子包，与渠道运维同包；适合目录规则较薄、安装完全依附渠道写端口的情况。

**复用**：协议/执行能力复用现有 `provider`/`protocol`；审计复用 `channeladmin.Audit` 适配（`api/contract.go:236-238` 同款）；目录快照若落库，迁移按 `providercatalog` 前缀新增。

### 4.3 `capability/logicalmodel` 增补管理面读、模拟与报价

**现状**：模型/修订/线路/SKU/分组/路由解析/派发留痕已具备；后台聚合读、线路模拟、模型报价、公共渠道模型目录投影缺失。

**建议增补**：

- `api/contract.go`
  - `Directory` 增补 `AdminModelProjection(ctx, includeArchived) ([]AdminModelProjection, error)`：模型 + 当前修订 + 线路（含渠道/模型启用态、优先级/权重）+ SKU + 分组可见性 + 配置/可用性错误分类。
  - 新增 `Simulator` 端口：`Simulate(ctx, modelID, intent ModelIntent) (SimulationResult, error)`，内部复用 `Router.Candidates/Select` 与能力规格匹配；返回候选线路、命中/未命中原因、渠道模型事实快照。
  - 新增 `Quoter` 端口：`Quote(ctx, modelID, intent ModelIntent) (Quote, error)`，组合价格 SKU 选择 + `Groups.EffectiveMultiplier/ConvertPrice`；报价 DTO 区分计价模式、单价、token 价、币种与换算积分。计费落账与扣减归 billing，不在本域重算。
- `surface/http/`
  - `GET /admin/logical-models`（后台聚合列表）。
  - `POST /admin/logical-models/:id/simulate`。
  - `POST /models/:id/quote`。
  - 公共目录投影：`GET /model-catalog`、`POST /model-catalog/available`、`POST /model-catalog/quote`（归属见 3.C 备注，待裁决）。
- `store/`：聚合查询（模型 + 修订 + 线路 + SKU 一次读出投影）；不跨域 join 渠道表，渠道事实经 `channeladmin` 只读快照端口获取（现有装配适配 `assembly/logicalmodel_channel_access_test.go` 同款）。
- 迁移：`00016_logicalmodel.sql` 表已覆盖；预计无需新表。

### 4.4 协议目录读面（薄缺口）

- `protocol` 注册表已具备 `List`（`protocol/api/contract.go:248`）；`surface/http` 增补 `GET /admin/protocols?surface=&capability=`（或并入渠道模型编辑器数据源），返回 adapter 元数据（ID/名称/厂商/类别/作用域/启用态/不可用原因）。
- 无需新表；装配在现有 `workbench.go:183-187` 协议模块上补 HTTP 挂载。

### 4.5 明确不建 / 待裁决

- 不新建第二份渠道清单或模型价格映射：渠道/模型事实唯一来源为 `channeladmin`，逻辑模型事实唯一来源为 `logicalmodel`（`AGENTS.md` §3.1 能力包族表）。
- 个人自定义渠道配置是否保留（3.F）：**不确定/待确认**，先不建能力包；待 account 设计定稿后再定归属。
- 健康探测是否物化聚合表：**不确定/待确认**，先以日志只读查询 + 短 TTL 缓存实现。

---

## 5 前端缺失实现与后端接线缺失

### 5.A 前端缺失实现

**现状证据**：

- 后台注册表仅两条占位：渠道 `registry.ts:245-260`、模型 `registry.ts:261-273`；缺口标注 `B-03`（`registry.ts:11,251,268`）。
- 端口仅 `listChannels/listModels`（`features/admin/model/ports.ts:53-54`），无写端口、无详情/编辑端口、无健康/目录/模拟/报价端口。
- 动作全部禁用：渠道新建/导入/导出（`registry.ts:256-259`）、模型新建（`registry.ts:272`）。
- 未接入回退端口 `createUnavailableAdminPorts`：`listChannels/listModels` 返回空页（`features/admin/api/unavailable-ports.ts:30-42`）。
- 装配层 `app/adapters/admin-capability-ports.ts` 只接通 policy/assets/affiliate（`:85-142`），渠道/模型走 `fallback` 透传（`:91-92`），无适配实现。
- `web/src/services/api` 仅有 `canvas.ts`、`http.ts`，无渠道/模型/目录/报价客户端。

**待补实现（对齐旧仓页面）**：

1. **渠道列表与编辑**：渠道表格（名称/协议/状态/时间/健康）、新建/编辑对话框（Base URL、密钥、协议格式、并发、代理、请求头、模型清单/退役清单）、渠道启停、并发调整、复制、导入/导出入口。
2. **渠道模型管理器**：按渠道模型列表、模型编辑表单（模型 key/上游 key、展示名/渠道名、标签、描述、图标、能力、协议、计费模式、scalar 价格、能力配置）、定价档编辑器（选择器/分辨率/视频秒数/上游模型/计费模式/token 价/token 规则/参考视频价/启用态）、token 规则编辑器、标签编辑器、成本摘要。
3. **全渠道模型面板**：关键字/能力/状态/渠道筛选、分页、健康列、模型启停、批量改价、批量协议、批量删除、上游拉取与勾选导入、连接/模型测试入口。
4. **服务商目录向导**：三步（选服务商 → 连接校验 → 模型与定价）、目录关键字/标签过滤、Key 校验、默认加价率与逐模型覆盖、一键安装。
5. **逻辑模型管理页**：身份/能力规格/线路/价格 SKU 标签页；线路选择（渠道模型 + 优先级/权重/启用态）；SKU 选择器与价格；可用分组投影；线路模拟结果展示；配置/可用性错误提示；模型启停/归档。
6. **渠道排序对话框**：全局渠道拖拽排序、渠道内模型排序。
7. **消费端模型选择器接通**：creation / workbench / drama / agent / tasks 的 `listModels` 端口当前均 unavailable 回退；待公开目录投影（3.C）落地后接通模型候选、能力选项（比例/时长/数量/分辨率）与报价展示。

### 5.B 后端接线缺失（assembly / HTTP 挂载 / 适配器）

- **渠道管理面 HTTP 未挂全**：`assembly/workbench.go:268-273` 已挂 `/admin/channels`、`/admin/channel-models`、`/admin/price-tiers`；但读聚合、启停/排序写、复制/导入导出、上游拉取/测试、批量操作、健康端点均未挂（对应 4.1）。
- **逻辑模型管理面 HTTP 未挂读**：`workbench.go:274-283` 已挂逻辑模型/线路/SKU/分组写端点与公开 `/api/models`、`/api/models/:code`；后台聚合列表、模拟、报价、公共渠道模型目录投影未挂（对应 4.3）。
- **目录能力未接线**：无 `providercatalog` 模块构造、Fetch 端口注入、目录 HTTP 挂载（对应 4.2）。
- **协议目录读未暴露**：`workbench.go:183-187` 协议模块已构造，但无协议元数据 HTTP 面（对应 4.4）。
- **前端适配器缺失**：`app/adapters` 无 channeladmin/logicalmodel 端口适配器；`web/services/api` 无对应客户端；公开 `/api/models` 未被任何前端消费（`web/src` 内检索无 `/api/models` 调用，仅路由测试命中 `/admin/channels` 路径解析）。
- **审计接线**：渠道/模型/目录写操作应经现有 `auditSink`（`workbench.go:148`）记录 actor/action/target/summary；新增写端口需在装配层接入同一审计适配。

---

## 6 优先级 / 施工顺序与复用判断

### 6.1 优先级建议

**P0 — 收口半实现，打通后台读链路**
1. `channeladmin` 管理面读聚合：跨渠道模型列表 + 单渠道模型列表 + 定价档读取（4.1 Directory 增补 + HTTP 读路由）。
2. 模型启停与排序写入：`ToggleChannelModelEnabled`、渠道/模型重排端点（4.1）。
3. `logicalmodel` 后台聚合列表：模型 + 修订 + 线路 + SKU + 分组可见性投影（4.3）。
4. 前端接通占位列表：渠道页/模型页从 unavailable 回退切到真实端口，先读后写。

**P1 — 渠道运维能力补齐**
5. 渠道复制、导入/导出；上游模型拉取与勾选导入；连接/模型测试（4.1）。
6. 批量改价、批量协议、批量删除（4.1）。
7. 健康探测聚合：24h/7d 成功率、P95、最近结果、最后失败时间 + 后台健康列（4.1 health 子包）。

**P2 — 服务商目录向导**
8. 目录远程解析、浏览/刷新、Key 校验、一键安装（4.2）；前端三步向导（5.A.4）。

**P3 — 逻辑模型模拟/报价与公共目录投影**
9. 线路模拟端点与结果展示；模型报价端点；公共渠道模型目录投影（4.3）。
10. 消费端模型选择器接通（5.A.7）；协议目录读面（4.4）。

### 6.2 复用判断

- **复用现有能力包**：渠道/模型事实读写复用 `channeladmin`；逻辑模型/线路/SKU/分组/路由解析复用 `logicalmodel`；上游执行与协议适配复用 `provider`/`protocol`；生成冻结/轮询复用 `generation`；审计复用 `audit` 经装配适配；出站拉取复用 `foundation/outbound`。
- **不重复造**：不在前端或业务域内维护第二份渠道清单/模型价格映射；分组倍率与货币换算只走 `logicalmodel.Groups`；计费落账与扣减归 `billing`，渠道/模型域不重算价格。
- **迁移复用**：`00015_channeladmin.sql`、`00016_logicalmodel.sql` 已覆盖核心表；除健康物化表/目录快照表待裁决外，预计无需新迁移。**2026-12-26 列口径**：领域状态 / 类别可结构化列与物化表，按 §11.3 边界；归属与 owner 域前缀迁移待裁决。
- **设计待裁决项**：① 公共渠道模型目录投影归属 `channeladmin` 还是 `logicalmodel`；② 个人自定义渠道配置是否保留及归属；③ 健康探测是否物化聚合表；④ 目录能力独立成包还是作为 `channeladmin` 子包。
