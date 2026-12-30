# 10 · analytics / logs / feedback / diagnostics：看板、请求日志、反馈收件箱、诊断包缺口侦察

> 侦察方式：只读静态代码分析（不改代码、不跑构建/测试/install、不 git 操作、不打开网页）。
> 旧仓 `F:\Trae projects\open-ai-canvas`（功能来源，只读）；当前仓 `F:\Trae projects\bashArt-greenfield`。
> 排除：drama / ecommerce / workbench 消费业务包及电商后台配置页，本报告不展开。
> 判据：“已实现”以代码 + 路由/测试证据为准；宣传文档不算；不确定处标注“待确认”。

---

## 0. 结论摘要（先看）

1. **后端没有独立的分析看板 / 反馈 / 诊断能力包**：当前仓 `backend/capability/` 16 个能力包（affiliate、agentgateway、assets、audit、billing、channeladmin、eventbus、generation、identity、logicalmodel、mail、payment、policysettings、protocol、provider、task）中，**没有** analytics / feedback / diagnostics / observability 包；`backend/migrations/ownership.txt` 与全部迁移 SQL 中**不存在** feedback / diagnostics / analytics 表（grep 0 命中）。
2. **最接近“日志”的现成件是 `capability/audit`**：append-only 管理审计台账，含 `Append / AppendTx / Query` 端口、store、`/admin/audit` HTTP 面（`audit/api/contract.go:14-22`、`audit/surface/http/handler.go:66-96`、`assembly/slice1.go:197-202`）。但它只记录“谁对哪个对象做了什么动作”，**不做聚合看板、不含上游调用明细、不含媒体/用量/成本字段**，不能直接充当旧仓的请求明细或运营总览。
3. **上游调用日志底座在 `capability/channeladmin`，但只做了“写”的一半**：表 `api_call_logs`（`migrations/00015_channeladmin.sql:97-116`，归属 `channeladmin`，`ownership.txt:54`）、脱敏子包 `calllog`（`calllog/calllog.go:26-31`）、写端口 `CallLogger.Log` 与 store `InsertCallLog`（`api/contract.go:202-205,232`、`store/store.go:567-572`）。**缺**：管理读面（列表/筛选/详情/报文）、媒体预览/下载、失败任务恢复（查询上游 / URL 转存 / 媒体重排 / 批量）、CSV 导出；且当前执行链路（task/generation）是否调用 `CallLogger.Log` 落库，**待确认**（仓内除 channeladmin 自身与测试外未检索到调用点）。
4. **前端壳子已声明，端口全部回退**：
   - admin 侧：`getAnalyticsOverview / listAnalyticsLogs / listFeedbacks` 已在 `AdminPorts` 声明（`features/admin/model/ports.ts:50,100-101`），注册表有 H 组“运行总览 / 请求明细”与 A 组“反馈收件箱”三条声明（`features/admin/model/configs/registry.ts:152-174,231-241`），但装配层注入的是 `createUnavailableAdminPorts()` 空态回退（`features/admin/api/unavailable-ports.ts:19-23,39,72-73`）；`app/adapters/admin-capability-ports.ts:16-24` 只接了 policy/storage/affiliate。
   - account 侧：`getFeedbacks / exportDiagnostics` 已在 `AccountPorts` 声明（`features/account/model/ports.ts:33,35-38`），`feedbacks` / `diagnostics` 两个 pane 已挂导航（`features/account/model/settings-sections.ts:20-21,37`），但回退返回空数组 / `null`（`features/account/api/unavailable.ts:43-48`）；`app/adapters/account-capability-ports.ts:16-33` 只接了 identity `getProfile`。
5. **缺口归属（对齐既有 backlog 口径）**：分析看板聚合/导出 → **B-06**（无对应 capability，先占位）；请求明细的任务恢复/媒体回填 → **B-04**（task 合同缺）；反馈收件箱（用户提交 + 管理答复 + 附件归档）→ **B-06**；诊断包预览/导出 → **B-06**（task/audit 明细合同未对齐，account pane 注释即如此标注，`features/account/ui/panes/diagnostics-pane.tsx:27-29`）。

---

## 1. 旧页面功能与行为清单（file:line / 符号证据）

### 1.1 后台「运行总览 / 分析看板」`web/src/pages/admin/components/analytics-panel.tsx`

| 功能 / 行为 | 证据（file:line / 符号） |
| --- | --- |
| 筛选条件：日期范围（7d/30d/60d 预设 + 自定义 RangePicker）、用户、模型、渠道、能力（text/image/video/audio）；筛选态写入 URL query | `analytics-panel.tsx:26-33`（`RangePreset/AnalysisTab/capabilityOptions`）；`:37-43`（searchParams）；`:57-67`（`filters`）；`:88-101`（URL 回写 + reload） |
| 数据加载：`getAdminAnalytics(filters)`，竞态保护（`requestSequence`），加载/错误/空态三态 | `analytics-panel.tsx:44-47,69-86`；service `web/src/services/api/auth.ts:736-739`（`getAdminAnalytics`） |
| 健康指标卡（8 张）：活跃用户（含 DAU/WAU/MAU 明细 + 环比）、用户总余额、范围消耗（已结算订单实收）、生成任务（+ 上游请求数 + 环比）、服务质量（成功率 + 环比 + 阈值配色）、P95 请求耗时、当前排队、成本与利润（成本/利润/利润率 + 成本覆盖订单） | `analytics-panel.tsx:296-327`（`AnalyticsHealthCard`）；KPI 字段引用 `data.kpi.*`；财务列辅助 `analytics-finance.ts:8-21`（`formatFinanceCost/formatFinanceMargin/analyticsFinanceColumns`）；环比辅助 `analytics-trend-delta.ts:8,17`（`formatCountDelta/formatRateDelta`） |
| 趋势图：用量（任务/请求面积图）、质量（成功率折线）、活跃（活跃用户面积）三档指标；按自然日；无数据空态 | `analytics-panel.tsx:376-390`（`ComposedChart` 三档） |
| “需要关注”侧栏：异常请求总数 + 首选失败项、当前队列、成本覆盖订单；点击跳失败/模型 tab | `analytics-panel.tsx:413-428`（`AnalyticsAttentionItem`） |
| 深度分析三 tab：**模型分析**（模型/能力、任务·请求数、唯一用户、任务成功率、请求成功率、P50/P95、Token 入/出/缓存、媒体/视频秒、成本利润）、**用户活动**（活跃天数、任务、Agent 消息、画布活跃天数、素材/资源、常用模型）、**异常定位**（错误类型、模型、次数、最近错误、最近发生）；前端分页 20/页 | 模型列 `analytics-panel.tsx:132-155`；用户列 `:157-175`；失败列 `:177-183`；分页 `:197,464-493` |
| 导出 CSV：按当前筛选导出 `usage-<from>-<to>.csv` | `analytics-panel.tsx:248`（`AdminExportButton` → `exportAdminAnalytics`）；service `auth.ts:740-741` |
| 财务缺失告警：后端未返回完整财务统计时顶部 Alert（缺失金额显示 `--`） | `analytics-panel.tsx:280` |

### 1.2 后台「请求明细」`web/src/pages/admin/logs/logs-page.tsx` + `components/api-log-detail-drawer.tsx`

| 功能 / 行为 | 证据 |
| --- | --- |
| 筛选：关键词（防抖搜索用户/渠道/模型/路径/请求号）、结果（成功/失败）、能力（text/image/video/audio）、明细类型（仅请求/仅下载/全部）、用户、模型、渠道、UTC 日期范围（默认近 30 个 UTC 日，单次 ≤366 天前端拒绝） | `logs-page.tsx:27-28`（`MAX_RANGE_DAYS`）；`:35-45`（query 归一化）；`:55-69`（`queryFilters`）；`:376-457`（筛选控件） |
| 三种视图：排障 / 计费 / 全部字段；全字段列含时间、用户、渠道/模型、能力、结果媒体、阶段/状态、错误信息、耗时、积分计算、Tokens（入/出/缓存/缓存写）；紧凑列含身份 + 阶段/耗时/错误摘要或预授权/实收/成本积分/账务状态/用量 | 视图 `logs-page.tsx:350-355`；全字段列 `:119-196`；紧凑列 `:198-238`；计费汇总 `:575-588` |
| 行点击 / 时间列打开详情抽屉；行选择（批量条）；分页 | 抽屉 `logs-page.tsx:76,124-127,485-491,501`；批量 `:75,462-477,484`；分页 `:499` |
| 媒体预览：图片缩略图/视频封面弹窗，下载原文件；素材可能已删除时预览禁用 | `logs-page.tsx:78,152,503-520`（`MediaPreview` 弹窗）；`:590-606`（`MediaResult`，`onUnavailable` 置灰）；下载 `:509` |
| 详情抽屉：请求概览（能力类型、请求阶段、模型/渠道、用户、任务状态、计费、请求 ID、任务 ID、供应商任务 ID、耗时、HTTP 状态、请求地址、上游渠道 URL）、错误块、请求/响应报文 Tabs（可复制原始内容） | `api-log-detail-drawer.tsx:172-184`（`InfoItem` 概览 + 错误块）；`:272`（报文 Tabs）；`:296`（`PayloadPanel`） |
| 作品保存恢复（媒体交付恢复）：任务失败且媒体阶段未完成时出现；原订单未退回按原订单结算；已退回时二选一“恢复不扣费 / 恢复并补扣”，二次确认弹窗说明余额可被扣成负数 | `api-log-detail-drawer.tsx:90`（媒体重排动作）；确认弹窗 `:108`；旧后端服务 `task_media_recovery.go:392`（`AdminRecoverTaskMedia`） |
| 视频任务恢复（失败视频生成）：按供应商任务 ID 查询上游任务（可手动覆盖 ID）；或按公网视频 URL 转存并回写；结果回写日志并刷新计费状态 | 查询上游 `api-log-detail-drawer.tsx:52`；URL 转存 `:73`；旧后端 `provider_task_recovery.go:49,106,201` |
| 批量恢复：勾选可恢复失败视频任务，批量查询上游；结果弹窗列出成功/失败/跳过逐条明细；成功后广播 `wallet:updated` | `logs-page.tsx:266-300`；service `auth.ts:727-729`（`batchRecoverAdminApiLogs`） |
| 导出：按当前筛选导出 CSV；按勾选导出已选 CSV | `logs-page.tsx:321,470-473`；service `auth.ts:731-733`（`exportAdminApiLogs`） |
| 状态/计费/可恢复判定纯规则：`logStatus`（失败/处理中/成功）、`logBillingLabel`、`videoRecoveryAvailable`（仅 video 且有 taskId，任务失败或日志失败且无任务状态） | `logs/log-view.ts:9-14,16-21,25-28` |
| service 端点集合：`listAdminApiLogs / getAdminApiLog / queryAdminApiLogTask / recoverAdminApiLogVideoByURL / recoverAdminApiLogTaskMedia / batchRecoverAdminApiLogs / exportAdminApiLogs` | `web/src/services/api/auth.ts:707-733` |

### 1.3 后台「用户反馈收件箱」`web/src/pages/admin/feedbacks/feedbacks-page.tsx`

| 功能 / 行为 | 证据 |
| --- | --- |
| 指标卡：当前列表数、待处理、处理中、已解决/采纳（按当前列表 + 未归档口径计数） | `feedbacks-page.tsx:101-104,261-290` |
| 筛选：归档页签（进行中/历史归档/全部）、关键词（标题/内容/用户/联系方式）、类型（bug/feature/improvement/other）、状态（pending/processing/resolved/closed）；分页 15/30/50 | `feedbacks-page.tsx:22-25,295-349`；分页 `:375-385` |
| 列表列：类型标签（Bug 缺陷/功能提议/体验建议/其他）、标题与说明（附件数、已归档、已答复标记）、提交用户（姓名 + 联系方式）、状态、提交时间、操作（详情回复 / 归档·移出归档） | `feedbacks-page.tsx:121-245`；类型/状态映射 `:106-119` |
| 详情答复抽屉：标题/状态/归档标记、提交用户/联系方式/类型/时间、反馈内容、附件清单（图片缩略图 / 视频播放按钮 + 文件名 + 大小）、客户端诊断环境快照（details 折叠）、处理状态下拉、官方答复文本域、归档/移出归档 + 保存答复 | `feedbacks-page.tsx:391-520`；附件 `:438-465`；环境快照 `:467-480`；答复区 `:482-517` |
| 附件视频预览弹窗 | `feedbacks-page.tsx:35,523-529` |
| 归档 / 取消归档 / 删除：`archiveAdminFeedback(id, archive)`；删除为独立管理员端点 | `feedbacks-page.tsx:87-98`；service `web/src/services/api/feedback.ts:92-95,97-99` |
| service 端点集合：`submitFeedback / getMyFeedbacks / uploadFeedbackAttachment / getAdminFeedbacks / updateAdminFeedback / archiveAdminFeedback / deleteAdminFeedback` | `feedback.ts:60-99` |

### 1.4 用户侧「反馈收件箱 + 提交弹窗」`web/src/pages/settings/feedback-inbox-pane.tsx` + `components/feedback/feedback-modal.tsx`

| 功能 / 行为 | 证据 |
| --- | --- |
| 我的反馈列表：进行中 / 归档两段；卡片含类型标签、状态标签、时间、标题、内容、附件（图片/视频 + 文件名 + 大小）、官方答复（含答复时间） | `feedback-inbox-pane.tsx:35-37,113-117`；卡片 `:138-241`；答复块 `:227-238` |
| 提交入口：打开 `FeedbackModal`；提交后刷新列表；空态引导首次提交 | `feedback-inbox-pane.tsx:51-53,119-125,78-88` |
| 提交表单：类型（bug/feature/improvement/other，各带引导说明与模板）、标题、内容、联系方式、附件上传（图片/视频，含上传中状态）；调用 `submitFeedback / uploadFeedbackAttachment / getMyFeedbacks` | `feedback-modal.tsx:83-89`（表单态）；类型配置 `:41-68`；service 引用 `:10`；提交/上传逻辑见同文件 `:10` 导入 |

### 1.5 「诊断面板」`web/src/pages/settings/diagnostics-panel.tsx` + `services/diagnostics/{diagnostics-api,client-diagnostics}.ts`

| 功能 / 行为 | 证据 |
| --- | --- |
| 时间窗：15m / 30m / 1h / 24h；问题描述上限 1000 字；客户端事件上限 500 | `diagnostics-panel.tsx:15,17,143`；常量 `client-diagnostics.ts:5-32`（`maxEvents=500`）；当前仓对应常量 `features/account/model/diagnostics.ts:6-10` |
| 预览：按时间窗 + 任务/项目上下文请求 `POST /diagnostics/preview`，返回客户端事件上限、任务数、任务日志数、上游调用数、预估字节、是否截断；页面展示任务/API 计数 | `diagnostics-panel.tsx:30-46,118-125`；合同 `diagnostics-api.ts:21-28,36-38` |
| 导出：`POST /diagnostics/export`，返回 zip blob + `X-Diagnostic-Bundle-ID` 头 + 文件名；触发浏览器下载；记录 bundleId | `diagnostics-panel.tsx:48-60,151-159`；下载 `diagnostics-api.ts:40-70,85-95`；响应头 `:45-46` |
| 客户端事件采集：navigation/action/request/runtime/task/plugin 分类，含 level/code/message/route/durationMs/httpStatus/requestId/traceId/taskId/projectId/canvasId/stack；错误与未处理 Promise rejection 监听；请求拦截器挂 traceId | `client-diagnostics.ts:5-36,38-60` |
| 脱敏常驻说明：诊断包内容经服务端脱敏后导出 | `diagnostics-panel.tsx:80-83,86` |

> 备注：任务提示中 `pages/admin/settings/diagnostics-panel.tsx` 路径在旧仓不存在；旧仓诊断面板实际位于 `pages/settings/diagnostics-panel.tsx`（已核对）。

---

## 2. 旧后端 HTTP 端点 / 服务 / 表

### 2.1 路由注册位置（旧仓 `backend/internal/handler/`）

| 模块 | 注册函数 / 位置 | 说明 |
| --- | --- | --- |
| 管理分析看板 | `RegisterAdminAnalyticsRoutes(api, svc)` — `api.go:26`；实现 `admin_analytics.go:13` | 挂在 admin API 路由组，管理员鉴权走 `currentUser` |
| 管理请求日志 | `registerAdminAPILogRoutes(r, svc)` — `auth.go:179`；实现 `admin_api_log_routes.go:16` | 挂在管理端路由组 |
| 反馈 | `RegisterFeedbackRoutes(api, svc)` — `api.go:64`；实现 `feedback_routes.go:11` | 用户端点与管理员端点同组 |
| 诊断 | `RegisterDiagnosticsRoutes(api, svc)` — `api.go:61`；实现 `diagnostics.go:12` | 用户身份端点 |

### 2.2 HTTP 端点清单（旧仓）

**A. 管理分析看板（`admin_analytics.go`）**

| 方法 | 路径 | 服务方法 | 证据 |
| --- | --- | --- | --- |
| GET | `/admin/analytics/overview` | `AdminAnalytics(user, query)` | `admin_analytics.go:14-26`；service `app/analytics.go:123` |
| GET | `/admin/analytics/models` | `AdminAnalytics(...)`（投影 `Models`） | `admin_analytics.go:27-39` |
| GET | `/admin/analytics/users` | `AdminAnalytics(...)`（投影 `Users/DAU/WAU/MAU`） | `admin_analytics.go:40-52` |
| GET | `/admin/analytics/export.csv` | `AdminAnalyticsCSV(user, query)` | `admin_analytics.go:53-66`；service `app/analytics_api_logs.go:271` |
| GET/POST/PATCH/DELETE | `/admin/model-pricings`、`/admin/model-pricings/:id` | `AdminModelPricings / SaveModelPricing / DeleteModelPricing` | `admin_analytics.go:67-97`；service `app/analytics.go:190,197,238` |

> 模型定价 CRUD 属渠道/定价域，不在本报告缺口结论内，仅作端点归属标注。

**B. 管理请求日志（`admin_api_log_routes.go`）**

| 方法 | 路径 | 服务方法 | 证据 |
| --- | --- | --- | --- |
| GET | `/admin/api-logs` | `AdminAPICallLogs(user, query)` | `admin_api_log_routes.go:17-34`；service `app/analytics_api_logs.go:19` |
| GET | `/admin/api-logs/:id` | `AdminAPICallLog(user, id)` | `admin_api_log_routes.go:52-64`；service `app/analytics_api_logs.go:200` |
| GET | `/admin/api-logs/:id/media` | `PrepareAdminAPICallLogMediaDelivery(...)`（媒体预览/下载，支持 Range） | `admin_api_log_routes.go:35-51` |
| POST | `/admin/api-logs/:id/query-task` | `AdminQueryFailedVideoTask(ctx, user, logID, providerRequestID)` | `admin_api_log_routes.go:65-86`；service `app/provider_task_recovery.go:49` |
| POST | `/admin/api-logs/:id/recover-url` | `AdminRecoverVideoByURL(ctx, user, logID, url, providerRequestID)` | `admin_api_log_routes.go:87-107`；service `app/provider_task_recovery.go:106` |
| POST | `/admin/api-logs/:id/recover-media` | `AdminRecoverTaskMedia(user, logID, refundedBilling)`（charge/waive） | `admin_api_log_routes.go:108-130`；service `app/task_media_recovery.go:392` |
| POST | `/admin/api-logs/recover-batch` | `AdminBatchQueryFailedVideoTasks(ctx, user, ids)` | `admin_api_log_routes.go:131-150`；service `app/provider_task_recovery.go:201` |
| GET | `/admin/api-logs-export.csv` | `AdminAPICallLogsCSV(user, query)`（支持勾选 IDs） | `admin_api_log_routes.go:151-168`；service `app/analytics_api_logs.go:215` |

**C. 反馈（`feedback_routes.go`）**

| 方法 | 路径 | 服务方法 | 证据 |
| --- | --- | --- | --- |
| POST | `/feedbacks` | `SubmitFeedback(actor, req)` | `feedback_routes.go:13-33`；service `app/feedback.go:39` |
| GET | `/feedbacks/my` | `MyFeedbacks(actor)` | `feedback_routes.go:36-50`；service `app/feedback.go:116` |
| POST | `/feedbacks/attachments` | `UploadFeedbackAttachment(actor, header)`（55MB 上限，图片/视频） | `feedback_routes.go:53-75`；service `app/feedback.go:123` |
| GET | `/admin/feedbacks` | `AdminListFeedbacks(actor, filter)`（type/status/keyword/archived/分页） | `feedback_routes.go:78-114`；service `app/feedback.go:164` |
| PATCH | `/admin/feedbacks/:id` | `AdminUpdateFeedback(actor, id, req)`（状态 + 答复） | `feedback_routes.go:117-137`；service `app/feedback.go:191` |
| POST | `/admin/feedbacks/:id/archive` | `AdminArchiveFeedback(actor, id, true)` | `feedback_routes.go:140-154`；service `app/feedback.go:232` |
| POST | `/admin/feedbacks/:id/unarchive` | `AdminArchiveFeedback(actor, id, false)` | `feedback_routes.go:157-171`；service `app/feedback.go:232` |
| DELETE | `/admin/feedbacks/:id` | `AdminDeleteFeedback(actor, id)` | `feedback_routes.go:174-187`；service `app/feedback.go:258` |

**D. 诊断（`diagnostics.go`）**

| 方法 | 路径 | 服务方法 | 证据 |
| --- | --- | --- | --- |
| POST | `/diagnostics/preview` | `PreviewDiagnosticBundle(userID, req)` | `diagnostics.go:13-31`；service `app/diagnostics.go:210` |
| POST | `/diagnostics/export` | `ExportDiagnosticBundle(userID, req)`（zip + `X-Diagnostic-Bundle-ID` / `X-Diagnostic-Schema-Version` 头） | `diagnostics.go:33-55`；service `app/diagnostics.go:226` |

### 2.3 service / repository / model 文件（旧仓 `backend/internal/`）

| 域 | service（app） | repository | model |
| --- | --- | --- | --- |
| 分析看板 | `app/analytics.go`（`AdminAnalytics` :123、定价 CRUD :190-238）、`analytics_api_logs.go`（API 日志聚合/CSV :19,200,215,271）、`analytics_build.go`、`analytics_enrich.go`、`analytics_finance.go`（+ 测试） | `repository/analytics.go`（任务/活动/API 日志/定价/排队计数查询 :42-430） | `model/models_channel.go`（`ApiCallLog` :121-166）、`model/models_feedback.go`（`UserFeedback` :33-51） |
| 请求日志恢复 | `app/provider_task_recovery.go`（查询上游/URL 转存/批量 :49,106,201）、`app/task_media_recovery.go`（媒体重排 :392）、`app/task_api_call_log.go`、`app/admin_api_call_log.go` | 同上 `analytics.go`（`QueryAPICallLogs/ExportAPICallLogs/APICallLogTasks/LatestProviderRequestID*` :174-275） | `ApiCallLog` 字段含 requestKind/usage/billing/media 投影（`models_channel.go:130-165`） |
| 反馈 | `app/feedback.go`（提交/我的/附件/管理列表/答复/归档/删除 :39-258） | `repository/repository_feedback.go`（`CreateFeedback/ListFeedbacksByUser/GetFeedback/ListAllFeedbacks/UpdateFeedback/DeleteFeedback` :21-83） | `model/models_feedback.go`：类型 `bug/feature/improvement/other` :6-12；状态 `pending/processing/resolved/closed/archived` :14-22；`FeedbackAttachment` :24-31；`UserFeedback` :33-51 |
| 诊断 | `app/diagnostics.go`（预览 :210、导出 :226；采集任务/任务日志/API 调用记录 + 请求体客户端事件）、`diagnostics_headers.go`、`diagnostics_test.go`、`diagnostics_redaction_test.go`、`task_diagnostic.go` | 复用任务/任务日志/API 日志仓储查询 | 诊断记录形状 `diagnostics.go:124-181`（`diagnosticTaskRecord/taskLogRecord/apiCallRecord`、manifest、counts） |

### 2.4 表与迁移（旧仓）

旧仓用 GORM `AutoMigrate` 建表，基线模型在 `internal/database/schema.go:42-162`。相关表名（GORM 默认蛇形复数）与用途：

| 表 | 来源模型 / 证据 | 用途 |
| --- | --- | --- |
| `api_call_logs` | `model/models_channel.go:121`；`schema.go:60`；仓储查询 `repository/analytics.go:119,135,187` 等 | 上游调用明细（含任务/渠道/用量/计费/媒体投影字段） |
| `tasks` | `model.Task`；`schema.go:156`；`repository/analytics.go:88` | 任务状态/模型/时间，分析与恢复关联 |
| `task_logs` | `model.TaskLog`；`schema.go:160` | 任务执行日志，诊断包采集 |
| `user_daily_activities` | `model.UserDailyActivity`；`schema.go:79`；`repository/analytics.go:50,166` | 日活/任务/Agent 消息/画布/素材/资源活动计数 |
| `user_feedbacks` | `model.UserFeedback`；`schema.go:162`；`repository/repository_feedback.go:21-83` | 反馈主表（附件/环境以 JSON 文本存于行内） |
| `model_pricings` | `model.ModelPricing`；`schema.go:61`；`repository/analytics.go:394-423` | 模型定价（渠道/能力维度成本定价，分析成本利润口径来源） |
| （诊断无独立持久化表） | 诊断包为按需聚合生成，manifest 含 schemaVersion/bundleID/时间窗/脱敏版本/截断标记；未见诊断表 | `diagnostics.go:183-208` |

> 旧仓 `api_call_logs` 报文字段（`RequestBody/ResponseBody`）在列表查询时被 `Omit`（`repository/analytics.go:108,187,200`），详情单条读取；当前仓 `api_call_logs` 表结构（`migrations/00015_channeladmin.sql:97-111`）**没有**报文/用量/媒体/计费字段，仅保留 trace/request/channel/task/capability/protocol/model/status/http_status/latency_ms/error_summary/created_at。

---

## 3. 当前实现状态逐项对照

> 状态口径：**已实现**＝代码 + 路由/测试证据齐备；**半实现**＝合同/写端口/表/壳子存在，但读面/接线/行为缺失；**缺失**＝仓内无对应代码、表、路由、前端适配。

### 3.1 分析看板（运行总览 / KPI / 趋势 / 模型·用户·失败 tab / 导出）

| 旧功能项 | 状态 | 当前仓证据 |
| --- | --- | --- |
| 总览 KPI（活跃用户/DAU·WAU·MAU/余额/任务/请求/成功率/P95/排队/成本利润） | **缺失** | 无 analytics 聚合能力包；`AdminPorts.getAnalyticsOverview()` 回退为 `{quality:null,queueSize:null,cost:null}`（`features/admin/api/unavailable-ports.ts:19-23`）；注册表单卡仅三张占位（`features/admin/ui/panes/overview-pane.tsx:12-44`，无旧仓 8 卡与财务口径） |
| 趋势图（用量/质量/活跃，按自然日） | **缺失** | 无趋势聚合查询；前端 `overview-pane` 无图表实现 |
| 模型分析 / 用户活动 / 异常定位三 tab 及列 | **缺失** | 无对应聚合读模型；注册表 H 组仅 `overview` + `logs` 两条（`registry.ts:152-174`），无模型/用户/失败 tab 声明 |
| 分析 CSV 导出 | **缺失** | `AdminPorts` 无 analytics 导出方法；旧仓 `exportAdminAnalytics` 无对应适配 |
| 可复用底座 | **半实现** | `audit` 台账可提供动作事件流水（`audit/api/contract.go:14-22`）；`billing` 账本可提供成本/实收口径（`billing/api/contract.go` Ledger，属另一域）；`channeladmin.api_call_logs` 是请求量/成功率/耗时的潜在来源，但当前无聚合读面 |

### 3.2 请求明细（列表 / 详情 / 媒体预览 / 失败恢复 / 导出）

| 旧功能项 | 状态 | 当前仓证据 |
| --- | --- | --- |
| 调用日志表 + 写端口 + 脱敏 | **半实现** | 表 `api_call_logs`（`migrations/00015_channeladmin.sql:97-116`，归属 `ownership.txt:54`）；DTO `ApiCallLog`（`channeladmin/api/contract.go:151-168`）；脱敏 `calllog/calllog.go:26-31`；写端口 `CallLogger.Log`（`api/contract.go:202-205`）、store `InsertCallLog`（`store/store.go:567-572`）。**缺**：执行链路落库调用点待确认；表结构缺报文/用量/媒体/计费/任务状态等投影字段 |
| 管理列表（筛选：关键词/状态/能力/类型/用户/模型/渠道/日期，分页） | **缺失** | channeladmin HTTP 面仅挂渠道/模型/定价档（`assembly/workbench.go:268-273`）；无 api-logs 路由；store 无日志读查询（`channeladmin/store/store.go` 仅有 `InsertCallLog` 写方法）；前端 `listAnalyticsLogs` 回退空页（`unavailable-ports.ts:73`、`ports.ts:101`） |
| 日志详情抽屉（概览 + 报文 Tabs + 计费/任务/供应商 ID） | **缺失** | 无详情端点；前端 `logs-pane.tsx:10-12` 仅包 `ConfigList`，无抽屉/报文预览组件 |
| 媒体预览 / 下载（图片/视频，删除兜底） | **缺失** | 旧仓走 `/admin/api-logs/:id/media`；当前仓无对应端点；附件类媒体可部分复用 `assets` 访问面（见 3.5），但日志媒体投影字段不存在 |
| 失败视频恢复：查询上游 / URL 转存 | **缺失** | task 能力包仅有 `SubmitForPrincipal/SubmitControlLease/QuoteTask/Snapshot/CancelTask/TypeForCapability`（`task/api/contract.go:17-23`）；无查询上游、URL 转存端点；`retry/retry.go:43-88` 只是重试额度校验（`ApplyRetryCap`），`renew/renew.go:44-52` 只是租约续期，均非恢复动作 |
| 作品保存恢复（媒体重排，charge/waive 二次确认） | **缺失** | 无媒体重排端点；task 域无 recoverMedia HTTP 面（前端 tasks 端口已声明 `recoverMedia/queryProvider`，但后端未接，`features/tasks/model/ports.ts:27-33`） |
| 批量恢复（勾选批量查询上游 + 逐条结果） | **缺失** | 无批量端点；前端无批量选择 UI（admin `logs` 列声明 `COL_TIME/COL_MODEL/COL_USER/COL_STATUS/COL_KIND`，`registry.ts:173`） |
| 请求明细 CSV 导出（按筛选 / 按勾选） | **缺失** | 无导出端点与前端动作 |

> 范围说明：管理端「登录日志 / 邮件日志」（旧 `services/api/login-logs.ts`、admin `listLoginLogs/listEmailLogs` 端口）归 identity / audit / mail 域，不在本报告缺口结论内，由对应域侦察报告覆盖。

### 3.3 反馈（用户提交 / 我的收件箱 / 附件 / 管理列表 / 答复 / 归档 / 删除）

| 旧功能项 | 状态 | 当前仓证据 |
| --- | --- | --- |
| 反馈主表与迁移 | **缺失** | `migrations/` 全量 grep `feedback` 0 命中；`ownership.txt` 无反馈表 |
| 用户提交反馈（类型/标题/内容/联系方式/环境） | **缺失** | 后端无反馈服务；account 端口 `getFeedbacks` 回退空数组（`account/api/unavailable.ts:43-45`、`ports.ts:33`）；提交按钮 disabled（`account/ui/panes/feedbacks-pane.tsx:31-33`） |
| 我的反馈列表（进行中/归档，附件 + 官方答复） | **半实现（仅前端壳）** | 前端 pane 与 `FeedbackItem{id,type,status,title,createdAt}` 类型已声明（`account/model/types.ts:71-79`、`feedbacks-pane.tsx:16-54`）；无后端合同、无附件/答复字段、无 wire 适配 |
| 附件上传（图片/视频，≤50MB） | **缺失** | 无反馈附件端点；可复用 `assets` 上传/访问面承载文件，但反馈行内 JSON 附件结构未建 |
| 管理员反馈列表（类型/状态/关键词/归档筛选，分页 + 指标卡） | **缺失** | admin 端口 `listFeedbacks` 回退空页（`admin/api/unavailable-ports.ts:39`、`ports.ts:50`）；注册表 A 组 `feedbacks` 声明占位（`registry.ts:231-241`），无管理读面 |
| 管理答复（状态 + 官方回复）/ 归档 · 移出归档 / 删除 | **缺失** | 后端无对应端点；前端无答复抽屉/归档动作（`AdminActionIntent` 仅 `exportPaymentReconciliation`，`admin/model/types.ts:54`） |

### 3.4 诊断（预览 / 导出 / 客户端事件 / 任务·API 计数 / 脱敏包）

| 旧功能项 | 状态 | 当前仓证据 |
| --- | --- | --- |
| 诊断预览端点（事件上限/任务/日志/API 计数/预估字节/截断） | **缺失** | 后端无诊断服务；account 端口 `exportDiagnostics` 回退 `null`（`account/api/unavailable.ts:46-48`、`ports.ts:35-38`）；前端计数占位 `—`（`diagnostics-pane.tsx:64-67`），导出按钮 disabled（`:97`） |
| 诊断导出端点（zip + bundleID 头 + 文件名） | **缺失** | 无 `/diagnostics/preview`、`/diagnostics/export` 路由；后端 grep `diagnostic` 仅命中 `foundation/sqltext/sqltext.go` 注释与一处测试，无实现 |
| 客户端事件采集（分类/级别/路由/trace·request·task 关联/stack） | **缺失（前端采集层未建）** | 当前仓仅有纯规则常量（`account/model/diagnostics.ts:6-20`：时间窗 4 档、事件上限 500、描述上限 1000）；无事件缓冲、无拦截器、无错误监听 |
| 服务端聚合任务 / 任务日志 / API 调用记录并脱敏打包 | **缺失** | 无诊断聚合服务；可复用 `task` 快照、`task_logs`、`channeladmin.api_call_logs` 作为数据源，但合同与脱敏打包未建 |
| 任务级诊断导出（tasks 端口 `exportDiagnostics(taskId)`） | **半实现（仅前端端口声明）** | `features/tasks/model/ports.ts:32` 声明 `exportDiagnostics(taskId)`；后端无对应端点 |

### 3.5 可复用的现有能力（避免重复造件）

| 现有能力 | 证据 | 可承接的缺口 |
| --- | --- | --- |
| `capability/audit` 台账 + `/admin/audit` HTTP | `audit/api/contract.go:14-22`；`audit/surface/http/handler.go:31-45,66-96`；`assembly/slice1.go:197-202`；表 `admin_audit_events`（`migrations/00001_audit.sql:4-22`） | 管理动作审计；分析看板的“操作事件”维度；诊断包的服务端动作记录来源 |
| `capability/channeladmin` 日志底座 | `api/contract.go:151-168,202-205,232`；`calllog/calllog.go:26-31`；`store/store.go:567-572`；表 `api_call_logs`（`00015_channeladmin.sql:97-116`） | 请求明细列表/详情/成功率/耗时/用量聚合的数据源；脱敏子包可直接复用 |
| `capability/assets` 上传 / 资源访问 / 管理资源面 | 装配 `/assets/admin/`、`/assets/`（`assembly/slice1.go:271-272`）；前端 `capabilities/assets`（`AdminResource`/`AssetAdminPort`） | 反馈附件的文件存储与预览下载；诊断包媒体引用 |
| `capability/billing` 账本 / 订单 | `billing/api/contract.go` Ledger/Order；旧分析成本利润口径可回溯到账本 | 分析看板成本/实收/订单覆盖口径；日志计费投影的来源域 |
| `capability/identity` 身份与管理员鉴权 | admin 鉴权闭包 `assembly/slice1.go:193-195`；诊断/反馈端点需复用同一鉴权 | 新管理面与用户面端点的鉴权底座 |
| `foundation/redact`、`foundation/sqltext` | 目录存在（`foundation/redact`、`foundation/sqltext/sqltext.go:1-6`） | 诊断/日志脱敏与 SQL 方言拼接复用件 |

---

## 4. 缺口明细：Go 缺失包与子包（按 gen2 架构建议路径）

> 架构判据见 `AGENTS.md` 与 `backend/ARCHITECTURE.md`：`capability/<x>/{api,<sub>,store,surface/http,module.go,facade.go}`；跨域只走 `api/`；迁移按域前缀并登记 `ownership.txt`；`internal/` 禁 `database/sql`/`net/http`；子包必须有 `<sub>_test.go`。
> 旧仓 `model_pricings` 归渠道/定价域，本报告不建议在以下新包内重建。

### 4.1 建议新增 `capability/feedback`（反馈域）

| 层 | 建议路径 | 缺什么 |
| --- | --- | --- |
| api 合同 | `capability/feedback/api/contract.go`、`deps.go`、`errors.go` | DTO：`Feedback{ID,UserID,UserName,Contact,Type,Title,Content,Attachments[]Attachment,Environment,Status,AdminReply,RepliedAt,Archived,ArchivedAt,CreatedAt,UpdatedAt}`；端口：`Submit(actor, SubmitRequest) (Feedback,error)`、`Mine(actor) ([]Feedback,error)`、`AdminList(actor, Filter) (Page,error)`、`AdminUpdate(actor,id, UpdateRequest) (Feedback,error)`、`AdminArchive(actor,id,archive bool) (Feedback,error)`、`AdminDelete(actor,id) error`；错误分类 `ErrInvalid/ErrNotFound/ErrForbidden` |
| 子包 | `capability/feedback/feedback.go`（门面）、`capability/feedback/internal/`（校验/状态机/附件 JSON 序列化纯规则） | 类型/标题/内容/联系方式/环境校验；状态流转；附件与环境 JSON 编解码；规则必须有单测 |
| store | `capability/feedback/store/store.go`（+ sqlite 测试） | 反馈行插入/按用户读/管理分页筛选（type/status/keyword/archived）/更新/归档/删除；`Insert` 经幂等或 ID 生成；不暴露 GORM 类型 |
| surface/http | `capability/feedback/surface/http/handler.go` | 用户面：`POST /feedbacks`、`GET /feedbacks/my`、`POST /feedbacks/attachments`；管理面：`GET /admin/feedbacks`、`PATCH /admin/feedbacks/:id`、`POST /admin/feedbacks/:id/archive`、`POST /admin/feedbacks/:id/unarchive`、`DELETE /admin/feedbacks/:id`；鉴权复用 identity admin 闭包；附件上传大小/类型限制复用旧口径（50MB、图片/视频） |
| 迁移 | `backend/migrations/000XX_feedback.sql` + `ownership.txt` 登记 `user_feedbacks feedback` | 表结构对齐旧 `UserFeedback`（类型/状态/标题/内容/附件 JSON/环境 JSON/答复/归档/时间戳 + 索引）；附件二进制不落本表，走 assets |
| 端口/装配 | `assembly/` 新增 feedback 模块装配；挂用户面与管理面路由 | Deps：Store、Audit  sinks、Now、NewID、附件上传端口（assets）；管理面动作写 audit |

### 4.2 建议扩展 `capability/channeladmin`（请求日志管理读面，不新建独立 analytics 包）

| 层 | 建议路径 | 缺什么 |
| --- | --- | --- |
| api 合同 | `channeladmin/api/contract.go` 增补 | 读端口：`CallLog(ctx, filter CallLogFilter) ([]ApiCallLog, int64, error)`、`CallLogByID(ctx, id) (ApiCallLog,error)`；筛选：时间窗/用户/模型/渠道/能力/状态/关键词/请求类型；DTO 投影字段需补齐（requestKind、usage 入/出/缓存、mediaCount、taskStatus、billing 投影、providerRequestID、path/method、上游 URL、报文摘要）——字段取舍需与 task/billing 域合同对齐 |
| 子包 | `channeladmin/calllog/` 增补读模型；`internal/` 纯规则 | 日志状态归一化、可恢复判定规则（对齐旧 `log-view.ts:9-28`）；脱敏复用现有 `Sanitize/Summary` |
| store | `channeladmin/store/store.go` 增补 | 日志分页查询、按 ID 读、关键词 join（用户/渠道名/模型/路径/请求号/错误）；报文列如保留需在详情读取时投影 |
| surface/http | `channeladmin/surface/http/handler.go` 增补 | `GET /admin/api-logs`、`GET /admin/api-logs/:id`；媒体/下载端点视媒体投影字段落库情况再定；CSV 导出可放本子包或后续 analytics 包 |
| 迁移 | 视字段缺口增补 `api_call_logs` 列（usage/media/task/billing/requestKind/providerRequestID/path 等）；`ownership.txt` 归属不变 | 注意旧仓报文 `RequestBody/ResponseBody` 在列表 Omit、详情单读；当前仓表结构无报文列，需先裁决是否落库 |
| 执行链路接线 | 确认 task/generation 执行适配器在成功/失败后调用 `CallLogger.Log` 落库 | 旧仓日志由执行链路写入；当前仓除 channeladmin 与测试外未检索到调用点，**待确认**并补装配 |

### 4.3 建议新增 `capability/analytics`（运营聚合看板，B-06）

| 层 | 建议路径 | 缺什么 |
| --- | --- | --- |
| api 合同 | `capability/analytics/api/contract.go` | 读端口：`Overview(ctx, query AnalyticsQuery) (AnalyticsOverview,error)`；投影：KPI（活跃用户/DAU/WAU/MAU/余额/任务/请求/成功率/P95/排队/财务）、`Models`、`Users`、`Failures`、`Trend`；筛选：时间窗/用户/模型/渠道/能力；导出合同 `ExportCSV(ctx, query) ([]byte,error)` |
| 子包 | `analytics/analytics.go` + `internal/`（聚合拼装/环比/趋势纯规则） | 聚合口径对齐旧 `analytics.go`/`analytics_finance.go`；趋势按自然日；失败项按类型+模型归并 |
| store | `analytics/store/store.go` | 跨域只读投影：聚合 `api_call_logs`、`tasks`、活动计数、`billing` 账本；**跨域只经各域 api 端口**，不直连他域表 |
| surface/http | `analytics/surface/http/handler.go` | `GET /admin/analytics/overview`、`/models`、`/users`、`/export.csv`；管理员鉴权 |
| 迁移 | 原则上不新建分析快照表（旧仓亦无）；如需日活/趋势物化，再按域前缀立项并登记 `ownership.txt`。**2026-12-26 列口径**：必要统计辅助列 / 索引或领域模型明确时的物化 / 结构化列按 §11.3 与模块解耦口径评审；不建 analytics 包与活动业务事件 KPI 不补裁定不变。 | 旧仓 `user_daily_activities` 活动计数来源需在新架构重新归属（identity 或 analytics），**待裁决** |
| 依赖装配 | 注入 channeladmin 日志读口、task 快照、billing 账本、audit | 跨域引用在 `scripts/arch/dag.txt` 登记 |

### 4.4 建议新增 `capability/diagnostics`（诊断包预览/导出，B-06）

| 层 | 建议路径 | 缺什么 |
| --- | --- | --- |
| api 合同 | `capability/diagnostics/api/contract.go` | 端口：`Preview(ctx, principal, req DiagnosticRequest) (DiagnosticPreview,error)`、`Export(ctx, principal, req) (DiagnosticBundle,error)`；请求：时间窗/任务 ID/项目 ID/描述/runtime/客户端事件；预览：事件上限/任务数/日志数/API 调用数/预估字节/截断；导出：zip + bundleID + schemaVersion |
| 子包 | `diagnostics/diagnostics.go` + `internal/`（采集拼装/截断/脱敏纯规则） | 对齐旧 `diagnostics.go:124-208` 记录形状与 manifest；客户端事件 ≤500、描述 ≤1000；脱敏复用 `foundation/redact` 与 channeladmin 日志脱敏口径 |
| store | `diagnostics/store/store.go`（只读投影，不建诊断持久化表）。**2026-12-26 列口径**：若诊断包立项，bundleID / 申请人 / 时间窗 / 计数等结构化列或留存表按 §11.3 边界评审；现状不落表。 | 经 task / task_logs / api_call_logs 各域 api 端口读取任务、日志、上游调用；不在 diagnostics 内直连他域表 |
| surface/http | `diagnostics/surface/http/handler.go` | `POST /diagnostics/preview`、`POST /diagnostics/export`；响应头 `X-Diagnostic-Bundle-ID`、`X-Diagnostic-Schema-Version`；请求体大小限制（旧 4MB） |
| 端口/装配 | 注入 task 快照、日志读口、audit、Now、NewID、Redact | 任务级诊断（旧 taskId 上下文）由同一合同按 taskId 过滤 |

### 4.5 明确不建 / 待裁决事项

- **不新建 `capability/observability`**：当前仓无此包；日志/审计/诊断分别归 channeladmin / audit / diagnostics，避免第四个并列流水包。
- **旧仓 `model_pricings` 定价 CRUD**：归渠道/定价域（channeladmin/logicalmodel 方向），不在本域重建。
- **诊断包是否持久化**：旧仓按需聚合不落表；新架构是否留存 bundle 元数据（bundleID/申请人/时间窗/计数）供审计追溯，**待裁决**。**2026-12-26 列口径**：若诊断包立项，bundleID / 申请人 / 时间窗 / 计数等结构化列或留存表按 §11.3 边界评审；现状不落表。
- **活动计数表归属**：旧 `user_daily_activities` 在新架构归 identity 还是 analytics，**待裁决**。

---

## 5. 前端缺失实现与后端接线缺失

### 5.1 admin 后台（`web/src/features/admin/`）

| 项 | 现状 | 缺什么 |
| --- | --- | --- |
| 端口声明 | `AdminPorts` 已含 `listFeedbacks / getAnalyticsOverview / listAnalyticsLogs`（`ports.ts:50,100-101`） | 缺：分析模型/用户/失败读口、分析 CSV 导出、反馈管理答复/归档/删除动作端口、日志详情/媒体预览/恢复动作端口 |
| 回退装配 | `createUnavailableAdminPorts()` 全部空态/不可用（`api/unavailable-ports.ts:27-76`） | 后端合同到位后，在 `app/adapters/admin-capability-ports.ts` 增补适配：DTO ↔ `AdminRow` 投影；当前该适配器仅接 policy/storage/affiliate（`:16-24`） |
| 注册表 | H 组 `overview`/`logs`、A 组 `feedbacks` 三条占位（`registry.ts:152-174,231-241`） | 缺：分析三 tab 配置对象、日志详情抽屉、媒体预览、恢复动作、反馈答复抽屉；`AdminActionIntent` 需随动作扩充（当前仅 `exportPaymentReconciliation`，`types.ts:54`） |
| 视图组件 | `overview-pane.tsx`（三统计卡空态）、`logs-pane.tsx`（包 `ConfigList`） | 缺：KPI 卡组与财务口径、趋势图、模型/用户/失败表、日志详情抽屉、报文 Tabs、媒体预览弹窗、批量恢复条、CSV 导出按钮 |
| 数据接线 | `use-admin-data.ts` 按端口名投影 overview/list/record（`hooks/use-admin-data.ts:42-59`） | 端口未接前保持空态；不造本地假数据/假成功回执（既有纪律） |

### 5.2 account 用户侧（`web/src/features/account/`）

| 项 | 现状 | 缺什么 |
| --- | --- | --- |
| 端口声明 | `AccountPorts` 已含 `getFeedbacks / exportDiagnostics`（`ports.ts:33,35-38`） | 缺：反馈提交/附件上传端口、诊断预览端口、任务级诊断导出端口（tasks 侧 `exportDiagnostics(taskId)` 见 `features/tasks/model/ports.ts:32`） |
| 回退装配 | `createUnavailableAccountPorts()` 反馈空数组、诊断 `null`（`api/unavailable.ts:43-48`） | 后端合同到位后，在 `app/adapters/account-capability-ports.ts` 增补适配；当前仅接 identity `getProfile`（`:16-33`） |
| 反馈 pane | `feedbacks-pane.tsx`：进行中/归档筛选、类型标签、提交按钮 disabled（`:16-54`） | 缺：提交表单（类型/标题/内容/联系方式/附件）、附件预览、官方答复展示、提交后刷新链路；`FeedbackItem` 需补附件/答复/时间字段（当前 `types.ts:73-79` 仅 id/type/status/title/createdAt） |
| 诊断 pane | `diagnostics-pane.tsx`：时间窗/描述/计数占位/导出 disabled（`:30-106`） | 缺：客户端事件采集层（缓冲/拦截器/错误监听，对齐旧 `client-diagnostics.ts`）、预览计数、导出下载与 bundleId 展示；纯规则常量已就位（`model/diagnostics.ts:6-20`） |
| 导航注册 | `feedbacks`/`diagnostics` 已挂 support 组（`model/settings-sections.ts:20-21,37`） | 无需补导航；后续若加功能开关门控再挂 `GATED_SECTIONS`（`:41-45`） |

### 5.3 后端接线缺失（装配层）

- **无 feedback 模块装配**：`assembly/` 未构造反馈能力、未挂 `/feedbacks` 与 `/admin/feedbacks` 路由。
- **无 analytics 模块装配**：未挂 `/admin/analytics/*` 路由。
- **无 diagnostics 模块装配**：未挂 `/diagnostics/preview`、`/diagnostics/export` 路由。
- **日志写链路未确认落库**：channeladmin `CallLogger.Log` 已实现，但 task/generation 执行适配器是否调用待确认；管理读面（`/admin/api-logs*`）未挂载。
- **跨域 audit 接入**：feedback 管理动作、日志恢复动作需写 audit（复用 `audit.Recorder` 注入模式，参考 channeladmin `Audit` 口 `api/contract.go:235-238`）。

---

## 6. 优先级 / 施工顺序 / 复用判断

### 6.1 建议优先级

| 优先级 | 内容 | 依据 |
| --- | --- | --- |
| **P0** | 补齐 `channeladmin` 日志管理读面（列表/筛选/详情）+ 确认执行链路日志落库；先打通“请求明细可看”的最小闭环 | 表与写端口/脱敏已存在（半实现），缺口集中在读面与接线；前端 `logs` 壳子已占位；旧仓该页是排障主入口 |
| **P1** | 新建 `capability/feedback`（用户提交 + 我的收件箱 + 管理列表/答复/归档/附件），后端合同 → store → surface → 前端端口适配 | 反馈域完全空白；用户侧与管理侧同域一套合同；附件文件可复用 assets |
| **P1** | 诊断包预览/导出 `capability/diagnostics`（只读 task/logs/api_call_logs 投影 + 脱敏 zip） | account 诊断 pane 已占位；依赖 task/日志读面，与 P0 读面同源 |
| **P2** | 新建 `capability/analytics` 聚合看板（KPI/趋势/模型·用户·失败/CSV 导出） | 聚合口径跨日志/任务/账本/活动，合同面最大；旧仓 B-06，待前述读面稳定后再做 |
| **P2** | 失败任务恢复链路（查询上游 / URL 转存 / 媒体重排 / 批量） | 强依赖 task 执行域与 billing 重试/退款规则；当前 task 仅 cancel/重试额度校验/租约续期；前端 tasks 端口已预留 `recoverMedia/queryProvider` |

### 6.2 施工顺序建议（闭环优先，不按包平铺）

1. **先定日志读合同**：在 channeladmin `api/contract.go` 补齐 `CallLog` 读口与投影字段清单，字段取舍与 task/billing 对齐；store 分页/详情查询 + 单测；surface 挂 `/admin/api-logs`、`/admin/api-logs/:id`；装配接入。
2. **接通日志写链路**：确认/补齐执行适配器调用 `CallLogger.Log`；核对脱敏落库；旧仓“列表 Omit 报文、详情单读”的口径在新架构重新裁决（报文是否落库）。
3. **feedback 域落地**：api 合同 → store → 迁移 + `ownership.txt` 登记 → surface（用户面/管理面）→ admin/account 两端端口适配；附件走 assets，反馈行内只存附件元数据 JSON。
4. **diagnostics 域落地**：复用 task/日志读口做预览与导出；脱敏打包；前端补客户端事件采集层与预览/导出链路。
5. **analytics 聚合收尾**：基于已落地的日志/任务/账本投影拼 KPI、趋势、失败定位；导出 CSV；活动计数表归属先行裁决。
6. **恢复链路最后做**：在 task 执行域明确上游查询、URL 转存、媒体重排的计费与退款约束后，再开放管理恢复动作与批量恢复。

### 6.3 复用判断小结

- **直接复用**：audit 台账与 HTTP 面、channeladmin 日志脱敏子包、assets 上传/访问面、identity 管理员鉴权闭包、`foundation/redact`/`sqltext`。
- **扩展而非新建**：请求日志读面落在 channeladmin（不另起 observability 包）；反馈/诊断/分析各自独立成 capability，合同经 api 端口跨域引用。
- **待裁决**：诊断包元数据是否持久化、活动计数表归属、日志报文是否落库、模型定价 CRUD 在新架构的归属域。
- **排除项**：drama / ecommerce / workbench 消费业务包与电商后台配置页，本报告不纳入缺口结论。

---

## 附：证据索引（当前仓）

- audit：`backend/capability/audit/api/contract.go:14-22`；`audit/journal/journal.go:17-30`；`audit/store/store.go`；`audit/surface/http/handler.go:31-45,48-96`；`backend/migrations/00001_audit.sql:4-22`；`backend/assembly/slice1.go:197-202`。
- channeladmin 日志底座：`backend/capability/channeladmin/api/contract.go:151-168,202-205,232`；`calllog/calllog.go:26-31`；`store/store.go:567-572`；`backend/migrations/00015_channeladmin.sql:97-116`；`backend/migrations/ownership.txt:54`；装配 `backend/assembly/workbench.go:149-160,250-273`。
- task 现有动作：`backend/capability/task/api/contract.go:17-23`；`retry/retry.go:43-88`；`renew/renew.go:44-52`。
- admin 前端：`web/src/features/admin/model/ports.ts:44-102`；`model/configs/registry.ts:152-174,231-241`；`api/unavailable-ports.ts:19-23,39,72-73`；`ui/panes/overview-pane.tsx:12-44`；`ui/panes/logs-pane.tsx:10-12`；`hooks/use-admin-data.ts:42-59`；`app/adapters/admin-capability-ports.ts:16-24`。
- account 前端：`web/src/features/account/model/ports.ts:19-39`；`model/diagnostics.ts:6-20`；`model/types.ts:71-79`；`model/settings-sections.ts:20-21,37`；`api/unavailable.ts:43-48`；`ui/panes/feedbacks-pane.tsx:16-54`；`ui/panes/diagnostics-pane.tsx:30-106`；`app/adapters/account-capability-ports.ts:16-33`。
- tasks 预留端口：`web/src/features/tasks/model/ports.ts:30-32`（`recoverMedia/queryProvider/exportDiagnostics`）。
- 迁移/归属扫描：`backend/migrations/ownership.txt` 全文（无 feedback/diagnostics/analytics 登记）；`backend/migrations/*.sql` grep `feedback|diagnostic|analytics` 0 命中。
