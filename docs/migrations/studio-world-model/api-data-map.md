# API、数据与配置差异地图

本文件把「Studio 二开 + 官方 v1.8.6 上游缺口」两侧的接口、表、配置、插件与技能整理成可执行清单。取证方式与数字来源见 `source-baseline.md`；本文件只记录可从代码里点出来的事实，不把推测写成结论。

三个来源代词：

- **Studio**：交付 ZIP（`Studio/` 前缀）与文本提取树。
- **官方**：ddcat tag `v1.8.6`（`bce8afb6`）。
- **目标**：world-model 分支 `0fa00589e`（本工作区基线）。

## 1. 二开 API（28 条）

取证方法：`openapi.yaml` 三方比对证明 Studio 从未改动规范（官方 218 个操作与 Studio 完全相同，0 差异），因此二开接口只能从路由代码取。对 `backend/internal/handler` 的路由片段做差集，得到官方没有、Studio 有的 28 条。路径是片段，真实前缀由所属 router 文件拼装。

| 方法 | 路径 | 归属文件 | 功能组 |
| --- | --- | --- | --- |
| GET | `/abuse/contact` | `moderation.go` | 举报申诉 |
| GET | `/abuse/my` | `moderation.go` | 举报申诉 |
| POST | `/abuse/reports` | `moderation.go` | 举报申诉 |
| POST | `/abuse/evidence` | `moderation.go` | 举报申诉 |
| GET | `/admin/moderation/cases` | `moderation.go` | 审核后台 |
| GET | `/admin/moderation/cases/:id` | `moderation.go` | 审核后台 |
| GET | `/admin/moderation/cases/:id/resources/:resourceId` | `moderation.go` | 审核后台（隔离资源） |
| POST | `/admin/moderation/cases/:id/actions` | `moderation.go` | 审核后台（结案/隔离） |
| POST | `/admin/moderation/cases/:id/export` | `moderation.go` | 审核台账导出 |
| GET | `/admin/moderation/patrols` | `moderation.go` | 巡查 |
| POST | `/admin/moderation/patrols` | `moderation.go` | 巡查 |
| GET | `/admin/moderation/settings` | `moderation.go` | 审核设置 |
| PUT | `/admin/moderation/settings` | `moderation.go` | 审核设置 |
| GET | `/admin/invitations` | `invitations.go` | 邀请内测 |
| POST | `/admin/invitations` | `invitations.go` | 邀请内测 |
| POST | `/admin/invitations/:id/revoke` | `invitations.go` | 邀请内测（撤销） |
| GET | `/admin/invitations/:id/uses` | `invitations.go` | 邀请内测（使用记录） |
| GET | `/membership` | `membership.go` | 会员 |
| GET | `/membership/contents/:id` | `membership.go` | 会员内容 |
| POST | `/admin/membership/contents` | `membership.go` | 会员内容（草稿） |
| PUT | `/admin/membership/contents/:id` | `membership.go` | 会员内容（发布） |
| GET | `/admin/provider-balances` | `provider_balance_routes.go` | 上游余额看板 |
| PATCH | `/admin/provider-balances/:id` | `provider_balance_routes.go` | 手工余额记录 |
| POST | `/admin/provider-balances/:id/refresh` | `provider_balance_routes.go` | 余额刷新 |
| GET | `/image/super-resolution/capabilities` | `routes.go` | 图片超分（能力探测） |
| POST | `/image/super-resolution` | `routes.go` | 图片超分（提交） |
| GET | `/admin/api-logs/:id/supplier-bills` | `admin_api_log_supplier_bills.go` | 供应商对账（**已实现**） |
| POST | `/admin/api-logs/:id/supplier-bills` | `admin_api_log_supplier_bills.go` | 供应商对账（**已实现**，重复身份 409） |

落地要求（计划 §4、AGENTS §4/§5）：

- 新路由必须写进 `backend/internal/handler/openapi.yaml`，不得往 `openapi-route-baseline.txt` 加条目。
- 前端一律经 `web/src/services/api/request.ts` 的 `http`，返回类型由 API 模块导出。
- 权限与计价全部在 service/app 判定，前端只做展示。

## 2. 二开数据表

Studio 为二开插入 5 个迁移（相对官方 v1.8.6，官方 v72–v105 被整体后移为 v76–v81、v83–v110）：

| 账本版本 | 迁移名 | 主要模型（推断表名） | 用途 |
| --- | --- | --- | --- |
| v72 | `studio_membership` | `MembershipGrant`、`MembershipContent` | 会员等级与付费内容 |
| v73 | `studio_invitations` | `Invitation`、`InvitationUse` | 邀请码与使用记录 |
| v74 | `studio_special_invited_pricing` | 计价策略字段 | 特邀成本 × 1.25、向上 3 位小数 |
| v75 | `studio_content_moderation` | `ModerationCase`、`ModerationEvent` | 举报、巡查、隔离、结案 |
| v82 | `supplier_bill_reconciliation` | `SupplierBillReconciliation` | 供应商账单台账 |

`models_membership.go`、`invitation.go`、`moderation.go`、`models_supplier_bill.go` **没有** `TableName()` 方法，表名走 GORM 默认命名；P1 落表时必须显式确认最终表名，不能照抄本表的推断列。

上游缺口一侧的 12 个官方迁移（world-model 缺）：

| 官方版本 | 迁移名 | 影响的域 |
| --- | --- | --- |
| v94 | `drama_cast_styles_import` | 剧集演员造型导入 | 已落地（本仓库 v125） |
| v95 | `ark_private_asset_binding_identity` | 方舟私有资产绑定 | 已落地（本仓库 v126） |
| v96 | `canvas_unified_text_nodes` | 画布统一文本节点 |
| v97 | `channel_websites` | 渠道站点登记 | 已落地（本仓库 v118） |
| v98 | `api_log_generation_content` | API 日志内容留档 | 已落地（本仓库 v119） |
| v99 | `site_traffic_events` | 站点流量事件 | 已落地（本仓库 v120） |
| v100 | `agent_mcp_connections` | MCP 连接 | 已落地（本仓库 v123） |
| v101 | `creation_conversation_history` | 创作会话历史 | 已落地（本仓库 v121） |
| v102 | `wechat_oauth` | 微信登录 | 已落地（本仓库 v122） |
| v103 | `mcp_tenant_boundaries` | MCP 租户边界 | 已落地（本仓库 v124） |
| v104 | `agent_storage_limits` | Agent 存储限额 | 已落地（本仓库 v127） |
| v105 | `image_usage_billing` | 图片用量计费 | 已落地（本仓库 v128） |

独立账本 `yingce_schema_migrations`（官方 v1.8.6 已有 4 项，最大 v4；Studio 同官方 4 项；**world-model 完全没有这张表**）：真实名字已由生产副本核对，依次为 `official_assets`、`official_asset_recommendations`、`official_character_snapshots`、`official_recommendation_consent`（最后一项此前按代码推断误写为 `official_asset_recommendation_authorization`）。P1 必须为它设计显式归属——不能把 4 项塞进主账本冒充同一个 `schema_migrations`，也不能覆盖目标同名表。

### 2.1 字段级缺口（真实副本实测，2026-11-24）

把恢复后的 Studio 库与目标 v115 结构逐表比对：155 张同名表里有 12 张带 Studio 独有列，共 28 列。这些列不是"代码里有但没用"，而是真实库已经存在的结构：

| 表 | Studio 独有列 | 归属 | 处理 |
| --- | --- | --- | --- |
| `payment_orders`、`topup_products` | `membership_days`、`membership_tier` | 会员购买（S06/S27） | **已补（v116）**：v111 按「表已存在」跳过导致漏列，v116 用单独迁移补回 |
| `billing_orders` | `image_pricing`、`cost_image_pricing`、`image_usage`、`image_input_images`、`image_max_output_images` | 图片用量计费（v105） | **已补（v128）** |
| `channel_model_price_tiers`、`logical_models` | `image_pricing`（价目表） | 图片用量计费（v105） | **已补（v128）** |
| `api_call_logs` | `generation_content_json` | API 日志内容留档（v98，U06） | **已补（v119）** |
| `model_channels` | `website_id` | 渠道站点（v97，U05） | **已补（v118）** |
| `drama_casts` | `image_style_id`、`image_style_name`、`image_style_prompt`、`source_cast_id`、`source_project_id` | 剧集造型导入（v94，U07） | **已补（v125）** |
| `o_auth_states` | `client_id`、`profile_json`、`purpose` | 微信登录 / OAuth 状态（v102，U03） | **已补（v122）** |
| `agent_lessons` | `evidence_json`、`origin_run_id` | 二开 Agent 教训 | 随 P3 Agent 移植补列 |
| `agent_memory_settings` | `compact_cursor`、`compact_proposal_id` | 二开 Agent 记忆压缩 | 随 P3 Agent 移植补列 |
| `cloud_agent_pi_sessions` | `run_id`、`session_jsonl` | 上游旧 Pi 会话表 | **预期差异**：fork 用 `cloud_agent_pi_entries` 替代，旧表只保留为 `cloud_agent_pi_sessions_upstream_legacy`；不补列 |

结论：`v111` 的注释说"只建会员两表、不重复迁移既有表"是对的，但**不足以覆盖 Studio 对既有表的列扩展**。会员购买要真正可用，必须补 `membership_days`/`membership_tier`；其余列按上表随对应上游缺口一起补。追加迁移已从 v116 起，不改写 v111。

## 3. 配置差异

`.env.example` 变量名对比：Studio 19 项，目标 35 项。

| 只在 Studio | 含义 | 处理 |
| --- | --- | --- |
| `CANVAS_INVITATION_REQUIRED` | 注册是否强制邀请码 | 迁移；默认值按现网事实确认，不擅自放开 |
| `CANVAS_PUBLIC_SHARING_ENABLED` | 公开分享总开关 | 迁移；保持默认关闭 |
| `STUDIO_REALESRGAN_BINARY` | 超分可执行文件 | 迁移；缺引擎时禁止提交并显示真实状态 |
| `STUDIO_REALESRGAN_MODELS` | 超分模型目录 | 迁移；与二进制同源，缺目录时明确报错 |

| 只在目标（Studio 删掉了示例但代码仍在） | 含义 |
| --- | --- |
| `CANVAS_OIDC_ISSUER` / `_CLIENT_ID` / `_CLIENT_SECRET` / `_REDIRECT_URL` / `_ALLOWED_GROUP` | OIDC 登录 |
| `CANVAS_AGENT_CONCURRENCY`、`_INTERNAL_TOKEN`、`_WORKER_ID`、`_WORKER_TOKEN`、`_WORKER_USER_ID`、`_BUILD_COMMIT`、`_MAX_SESSIONS`、`_RESIDENT_LIMIT`、`_MEMORY_BUDGET_MB`、`_EVENT_LOOP_LIMIT_MS`、`_CONTAINER_MEMORY_LIMIT`、`_MAX_SESSIONS_PER_CANVAS`、`_MAX_SESSIONS_PER_USER` | 目标 Agent Worker 身份与容量 |
| `OTEL_EXPORTER_OTLP_TRACES_ENDPOINT` | 追踪导出 |

结论：**不采用** Studio 的 `.env.example`。Studio 的编排削掉了 `read_only`/`tmpfs`/`cap_drop`/`mem_limit`/`cpus`/`pids_limit`/`logging`，并把 agent 并发从 8 提到 30（计划 §功能矩阵与交付方自述一致）。目标编排是基线，容量按目标环境实测，不照搬 30。

## 4. 插件包

- Studio 自有 7 个：`studio-erchun-seedance-series`、`studio-erchun-video-upscale`、`studio-lxmone-midjourney`、`studio-lxmone-reviewed`、`studio-mj-proxy`、`studio-xc-seedance25`、`studio-xctokens-prepared`。
- Studio 引入但非 `studio-*` 命名的 7 个：`minimax-h3-image`、`muse2api-video`、`seedance-mini1`、`uberllm-chat`、`volcengine-ark-seedance-25`、`volcengine-mediakit-depth`、`wenew-h3-video`。
- 相对官方 v1.8.6，`plugin-packages` 新增 28 个文件、修改 11 个。
- 规则（计划 §4）：逐个登记包名/版本/依赖，**不覆盖目标同名官方包**；改工具合同后重导 `agent/harness`。

## 5. 技能

- `backend/builtin/` 下 Studio 新增 16 个技能目录：15 个 `studio-film-*`（adr、animatic、breakdown、card-design、cut-audit、foley、fountain、match-action、mouth-sheet、paper-edit、plate-track、reframe、shot-grade、subtitle、timeline）+ `Studio逐镜分镜`（`skillId: studio-panel-storyboards`）。
- 目标另有 4 个 Studio 没有的技能目录：`ai-short-film-order`、`canvas-tools-guide`、`previs-world-guide`、`storyboard-md` → **必须保留**，不得被同名覆盖。
- `.agents/skills/` 在交付里只有一个 `testskill` 夹具，计划/差异清单里“20 个 studio-film-*”与交付事实不符：实际可数的是 15 个。差异清单的“20 个”未复现，按证据记为 15。

## 6. 必须按行为融合的高度冲突文件

三方分类里 199 个文件双方都改过且内容不同。以下是与主链路直接相关、必须逐行读再改的（不是“选一边”）：

| 文件 | 冲突原因 |
| --- | --- |
| `backend/internal/database/migrations.go` | 双方都在官方 v72+ 之后插了自己的迁移，且 Studio 整体后移了官方编号 |
| `backend/internal/app/provider_*.go`（`provider_agent_protocol`、`provider_errors`、`provider_media_hydration`、`provider_protocol_request`、`provider_text_agent`） | Studio 改渠道兼容与错误分类，world-model 有声明式引用与协议重构 |
| `nginx.conf` | Studio 收紧 SPA 白名单/分享 503；目标有文档站与 SSE 代理规则 |
| `docker-compose.deploy.yml` | Studio 削掉安全选项与容量限制；目标有 Agent 服务与迁移服务 |
| `web/src/router.tsx` | Studio 新增路由（contact/safety/membership 等）；目标有预演、插件、电商等路由 |
| `web/src/pages/canvas/project.tsx` | 双方都改画布主壳；目标含世界层与时间线 |
| `web/src/styles/globals.css`、`web/src/lib/app-theme.ts` | 主题体系不同源 |
| `.env.example`、`.gitignore`、`Dockerfile` | 双方各自增删条目 |
| `web/src/i18n/messages/*`（12 个） | Studio 新增文案，目标也有新增文案 |

`web/src/components/canvas`（19）、`web/src/pages/canvas`（9）、`web/src/services/api`（8）、`web/src/lib/canvas`（5）是冲突最密集的目录，P5 需按行为而不是按文件胜负处理。

## 7. P1 迁移编号分配（已实现部分）

- 主账本原最大版本 v110，二开一律**追加**，不挪用、不改写 v1–v110。注意 fork 账本 **v102–v107 未使用**（没有对应迁移条目），所以版本号间距不能用来推断缺口，上游缺口按名称比对。已落地：
  - v111 `studio_membership` → `membership_grants`、`membership_contents`
  - v112 `studio_invitations` → `invitations`、`invitation_uses`
  - v113 `studio_special_invited_pricing` → `users`/`billing_orders`/`invitations`/`invitation_uses` 的 `pricing_tier` + 历史行归一到 `standard`
  - v114 `studio_content_moderation` → `resources` 的 `moderation_blocked`/`evidence_held` + `moderation_cases`/`moderation_events`
  - v115 `supplier_bill_reconciliation` → `supplier_bill_reconciliations`
  - v116 studio_membership_purchase_columns → 	opup_products/payment_orders 的会员权益列
  - v117 studio_migration_progress → studio_migration_runs/studio_migration_batches（导入进度，非业务表）
- `CurrentSchemaVersion` 110 → 115；迁移声明在 `backend/internal/database/migrations_zzzz_studio_port.go`（文件名决定 append 顺序，必须排在 `migrations_zzz_agent_wake.go` 之后）。
- Studio v72 的同名迁移顺带 AutoMigrate 了 `TopupProduct`/`PaymentOrder`；这两张表在本仓库由 v5 建立，v111 不重复迁移。
- `yingce_schema_migrations` **已落地**（4 项，见 §8）与官方 v94/v95/v97/v98/v99/v100/v101/v102/v103/v104/v105 十一项上游迁移（本仓库 v118–v128）。剩余 1 项上游缺口（`canvas_unified_text_nodes`）仍未实现，依赖官方 v94–v105 的功能代码，需与 P3/P4/P5 的能力移植一起落，避免只建空表。
- 迁移可重入：重复执行不重复登记、不改写已应用记录；缺失表跳过（部分升级库）。空库建库与重入已有测试覆盖。

## 8. 迁移工具现状

CLI 合同（执行补充任务 2 固定）：

```
migrate-studio inspect|plan|import|verify --source-config <path> --target-config <path> --report-dir <path>
```

| 子命令 | 状态 | 说明 |
| --- | --- | --- |
| `inspect` | 已实现 | `inspect.go`：识别来源形态、主账本指纹、独立素材账本、版本完整性；未知或不完整来源返回 `ErrUnsupportedSource`，不写任何数据 |
| `plan` | 已实现 | `plan.go`：对照源库与目标库表清单，逐表给出 `carry` / `need_model`，统计行数，明确列出不导入的表与原因 |
| `import` | 已实现 | `import.go`/`copy.go`：按批提交数据与进度、同 id 幂等续跑、拒绝非空目标与外部 id、缺表有数据整体失败 |
| `verify` | 已实现（部分） | `verify.go`：行数、主键身份集合、财务表金额合计三项核验；外键级引用与资源文件可读性未覆盖，报告中不冒充通过 |
| `cmd/migrate-studio` | 已实现（inspect/plan/import/verify） | 配置文件提供连接，连接串不进命令行/日志/报告；失败用退出码 1 表达 |

来源识别只认指纹、不认版本号：Studio 的 v72–v75/v82/v110 与 world-model 的 v72/v86/v110 名字完全不同，因此「最大版本同为 110」不会被当成同一形态。`yingce_schema_migrations` 缺失时 Studio 来源直接判为不可转换（官方素材与角色数据无法归属）。

配套文档：source-baseline.md（来源与基线）、unbook.md（执行与回退手册）、elease-readiness.md（就绪状态）、alidation-log.md（逐阶段验证）。

报告字段按执行补充要求保留：`sourceKind`、`sourceSchema`、`targetSchema`、`phase`、`status`、`counts`、`referenceErrors`、`financialErrors`、`unsupportedItems`。inspect 与 plan 都产出完整外壳；verify 填充 `countErrors`（行数/主键身份）、`financialErrors`（金额合计）；`referenceErrors` 留给外键级引用检查，当前未实现、恒为空。

## 9. 页面与路由对照（P2/P4 的入口清单）

取证：直接读两侧 `web/src/router.tsx` 的 `path:` 声明（Studio 93 条、目标 81 条），再逐条确认页面文件是否存在于对方树。**不能只按路由字符串判断能力**——见下面 `/welcome` 的反例。

Studio 有、目标 `router.tsx` 没有的 13 条：

| Studio 路由 | 页面模块 | 后端依赖 | 目标现状 | 归属 |
| --- | --- | --- | --- | --- |
| `/welcome` | `@/pages/home/studio-video-home` | `GET /public/welcome`（目标已有） | **已实现但不在 router**：`main.tsx` 用 `/^\/welcome\/?$/` 分流到 `welcome-application.tsx`，渲染 `@/pages/welcome` | 已在目标，改造而非新建 |
| `/` | `@/pages/home/studio-video-home` | 同上（`GET /public/welcome`） | 目标 `/` 是 `CreatePage` | 需产品决策：把 `/` 换成 Studio 首页会改变现有用户落地页 |
| `/contact` | `@/pages/contact` | 外观合同 `contactQrUrl`/`contactQrResourceId`（**目标无**，`contactQr` 全仓无匹配） | 无页面 | S04，需新增后端设置与上传 |
| `/safety` | `@/pages/safety/safety-page` | `GET /abuse/my`、`POST /abuse/reports`、`POST /abuse/evidence`（二开） | 无页面 | S05 + 二开 v114 |
| `/membership` | `@/pages/membership` | `GET /membership`、`GET /membership/contents/:id`（二开） | 无页面 | S06 + v111 |
| `membership`（后台） | `@/pages/admin/membership-page` | `POST/PUT /admin/membership/contents`（二开） | 无页面 | S26 + v111 |
| `moderation`（后台） | `@/pages/admin/moderation/moderation-page` | `/admin/moderation/*`（二开） | 无页面 | S35 + v114 |
| `provider-balances`（后台） | `@/pages/admin/provider-balances/provider-balances-page` | `/admin/provider-balances*`（二开） | 无页面 | S33 |
| `official-assets`（后台） | `@/pages/admin/official-assets-page` | `/api/admin/official-assets`（上游缺口 + yingce 账本） | 无页面 | U01 |
| `official-asset-recommendations`（后台） | `@/pages/admin/official-asset-recommendations-page` | 推荐审核（上游缺口） | 无页面 | U01 |
| `mcp`（后台） | `@/pages/admin/mcp/mcp-page` | `/admin/mcp/*`（上游缺口 v100/v103） | 无页面 | U02 |
| `traffic`（后台） | `@/pages/admin/traffic/traffic-page` | 站点流量（上游缺口 v99） | 无页面 | U04 |
| `settings/sms`（后台） | `@/pages/admin/settings/sms-settings-page` | 短信启用向导（二开/上游） | 无页面 | S29 |
| `/dev/studio-cover` | 开发预览页 | 无 | 无 | 不是产品路由，可不迁 |

目标有、Studio 没有：**只有 `settings/agent`**（目标 Agent 设置页）→ 必须保留，不能被 Studio 的后台导航覆盖。

两个必须先定的落地问题（本轮只记录，不擅自决定）：

1. **`/` 落地页**：Studio 的 `/` 是视频首页，目标是创作台。方案要求保留 Studio 页面与品牌，倾向把 `/` 换成 Studio 首页；但这会改变所有现有用户的默认落地页，需在 P2 实现时明确并在发布说明里登记。`/welcome` 的可用性开关（`welcomeEnabled`）目标已具备，不需要新增接口。
2. **`/welcome` 不在 router 的既有实现**：目标用独立入口渲染欢迎页，避免未登录时加载工作区依赖。迁 Studio 首页时要么沿用这个入口，要么把它挪进 router；两种都要保证 `welcomeEnabled=false` 时回落到创作台，且不加载工作区 chunk。

## 10. 待核实（不推断）
- 真实 Studio 库的实际账本（主 + yingce）逐项 (version, name, checksum)。
- 二开 5 张表的最终表名与真实列（当前只有模型结构推断）。
- 官方 78 个“规范有、目标规范没有”的操作里，哪些是真实实现缺口、哪些只是规范未同步。
- 14 个 Studio 引入插件的许可与运行依赖。
- `web/public` 1654 个静态资源的来源与许可（只核对了路径存在）。
