# 第二分片施工规范（Slice 2：W1-B 生成引擎与任务控制面 + W1-C Workbench 端到端闭环）

> **2026-12-16 实施进度（Batch 2A + 2B 已在 `feat/s2b` 落地）**：PR19（W5-X）与 PR20（Batch 2A）已合并到 main `a34a36d`。Batch 2A 按当前 S1 落地：迁移编号为 `00015_channeladmin.sql` / `00016_logicalmodel.sql` / `00017_generation.sql`，三 store 按 PR18 onboarding 规范使用 `tx.DB/Atomic(tx.Tx)/WrapSQL/sqltext`。Batch 2B（分支 `feat/s2b`）已落地 `capability/{task,taskadapters}`、`modules/workbench`、`migrations/00018_task.sql` / `00019_workbench.sql`、`assembly/workbench*.go`、`cmd/server` W1 路由与 worker 启动：task 改走 `billing.Reserve` 的 `Then(tx.Tx)` 单事务，`Orders.Settle` 发送 usage 不发送金额，控制授权走 identity `IssueControlGrant`，worker 结果经 `assets.PutBytes` 登记并自动退款；worker 每次领取前 fail-closed 校验 `task.execution_timeout_seconds`（缺失/非法即不领取）与 `task.max_concurrency`，执行超时取该策略值；workbench Submit 校验 `workbench.enabled` + `workbench.image/video.enabled`；SQLite E2E、本地/VM full+race、VM PG17 live 见 `docs/superpowers/plans/2026-12-16-s2-batch2b-plan.md`。P1-3 短时 worker claim grant 仍延后。
>
> **执行方式（串行两独立会话，严禁一锅端）**：
> - **Batch 2A（本批先发，会话 A）**：`capability/{channeladmin,logicalmodel,protocol,provider,generation}` + `migrations/00006..00008` + `assembly/slice2a_wiring_test.go`。
> - **Batch 2B（Batch 2A 验收通过后另起全新会话 B）**：`capability/{task,taskadapters}` + `modules/workbench` + `migrations/00009..00010` + `migrations.Apply` PG `$n` 与启动接入 + `assembly/workbench.go` + `cmd/server` W1 全线 HTTP 与 E2E 闭环。
>
> **目标仓**：`D:\DevProjects\bashArt-greenfield`（`main` 分支）  
> **只读参考源码**：`D:/DevProjects/pr10-agent-sdk-v2`（严禁修改旧仓）  
> **既有规矩**：严格遵守 [ARCHITECTURE.md](../../backend/ARCHITECTURE.md) 的 `G1–G7` 零豁免守卫、PR12 `domain-package-discipline-2026-12-14.md`、以及 [00-overall-construction-map.md](00-overall-construction-map.md) 中的全部已锁定裁决。

---

## 零、先看 Slice 1 已有地基与守卫约束（防止返工）

1. **网络与日志铁律（G5 硬拦）**：所有子包 `internal/` 严禁 `import "net/http"`、`database/sql`、`os.Getenv` 或直接 `log.*`。上游 HTTP 调用（如 `provider` 适配器、`generation/polling`）必须通过 `Deps` 注入中性 `Fetch` 端口（在 `assembly/` 内用 `foundation/outbound.Client` 适配注入）。
2. **子包门面铁律（G1 + G4）**：每个不变量子包根目录所有非测试 `.go` 文件合计 `<= 10` 导出符号、`<= 3` 导出方法、`<= 1` interface、仅有 1 个 `New(Deps)`；除 `<sub>.go` 外其余文件只允许导出 `const` 与 `Err*`。
3. **`api/` 出口铁律（G1 + G3）**：每个包 `api/` `<= 40` 导出符号、`<= 12` interface、**禁止导出函数**（`api/contracttest` 除外）；`api/deps.go` 只允许 `assembly/`、本包 `module.go` 与本包 `api/**` 引用；每个包均必须自带 `api/contracttest.Run`。
4. **复用 Slice 1 现有接口（禁止自造第二份）**：
   - `capability/identity/api`：`PrincipalIssuer`、`TargetAuthorizer`、`WorkerGrantManager`
   - `capability/billing/api`：`Quoter`、`OrderManager`、`BillingReviewStaleAfter(15m)`、`AutoRefundRunningCutoff(40m)`
   - `capability/assets/api`：`ResourceManager`、`QuotaChecker`、`AssetCatalog`
   - `capability/audit/api`：`Recorder`
   - `capability/policysettings/api`：`Store`

---

## 第一部分：Batch 2A 施工规范（模型、渠道、协议与生成引擎）

> **Batch 2A 边界**：只做下面 5 个 `capability/` 包与 `00006`–`00008` 迁移及装配探针，**不写 `task`、`taskadapters`、`modules/workbench`、`cmd/server` 业务 HTTP 总装**。

### 1.1 `capability/channeladmin`（系统渠道与渠道模型目录，不含自定义中转）
- **W1 范围锁定**：只落 **System 渠道（`Scope = "system"`）**；**不做 `/api/ai/custom` 中转、`ModelProbe` 在线测模与用户自建渠道 API**。
- **表所有权（`migrations/00006_channeladmin.sql`）**：
  - `model_channels(id, user_id, scope, enabled, name, sort_order, base_url, api_key, secret_key, api_format, concurrency_limit, proxy_url, models_json, retired_models_json, headers_json, catalog_provider_id, created_at, updated_at, deleted_at)`
  - `channel_models(id, channel_id, model_key, provider_model_key, display_name, channel_label, tags_json, description, sort_order, icon, capability, protocol, billing_mode, unit_price_microcredits, input_token_price_microcredits, output_token_price_microcredits, cached_token_price_microcredits, cache_write_token_price_microcredits, price_configured, enabled, price_version, price_currency, capability_config_json, capability_version, catalog_model_key, reference_video_billing, created_at, updated_at, deleted_at)` — `(channel_id, model_key)` 活跃部分唯一索引 `WHERE deleted_at IS NULL`
  - `channel_model_price_tiers(id, channel_model_id, selector_key, selector_json, resolution, video_seconds, provider_model_key, billing_mode, unit_price_microcredits, input_token_price_microcredits, output_token_price_microcredits, cached_token_price_microcredits, cache_write_token_price_microcredits, token_price_rules_enabled, token_price_rules_json, reference_video_unit_price_microcredits, reference_video_output_token_price_microcredits, price_configured, enabled, price_version, created_at, updated_at, deleted_at)` — `(channel_model_id, selector_key)` 活跃部分唯一索引 `WHERE deleted_at IS NULL`
  - `api_call_logs(id, user_id, trace_id, request_id, channel_id, task_id, capability, protocol, model, status, http_status, latency_ms, error_summary, created_at)`
- **对外契约 `api/`**：
  - `Directory`：系统渠道 / 渠道模型 / 价格档位只读查询与解析（按 `ID`、按 `(channel_id, model_key)`、按 `SelectorKey` 匹配生效价格档）。
  - `Admin`：渠道与模型 CRUD、软删除、价格档管理、ConcurrencyLimit 读写（接管原 `platform.ChannelConcurrencyLimit`），所有管理写经 `audit` 记账。
  - `CallLogger`：记录 `ApiCallLog`（严格经 `foundation/redact` 脱敏，密钥/Cookie/URL query 禁入库）。
- **平铺子包**：
  - `channels/`（渠道验证、`BaseURL` 安全校验、`ProxyURL` 白名单、密钥不回显脱敏）
  - `pricingtier/`（`SelectorKey` 规范化 JSON、档位唯一性与参考视频计费规则匹配，纯 `math/big.Int` / `int64` 微积分表达）
  - `calllog/`（调用日志写入与脱敏）
  - `store/` + `surface/http/`（管理员读写接口，要求管理权鉴权与审计）。
- **硬红线**：任何 `ChannelSnapshot` 出 `store/` 后用于外部展示的 DTO 绝不携带 `APIKey`/`SecretKey`，只有内部受保护路由凭据读取接口返回给受信任的 `assembly` 执行适配器。

### 1.2 `capability/logicalmodel`（逻辑模型目录、分组折扣与路由尝试）
> **2026-12-26 后置注记**：迁移 `00092_logicalmodel.sql`（`ab848e55c`）已将 `logical_models` 四价格列 `input/output/cached/cache_write_price_microcredits` 改名为 `*_token_price_microcredits`（`unit_price_microcredits` 不变）；`*_json` 列名保留为存储列，wire DTO 不再以 JSON 字符串输出。以下为 2026-12-16 初始规范。
- **表所有权（`migrations/00007_logicalmodel.sql`）**：
  - `logical_models(id, code, name, icon, description, capability, enabled, sort_order, revision_sequence, active_revision_id, source_channel_model_id, price_policy, billing_mode, unit_price_microcredits, input_price_microcredits, output_price_microcredits, cached_price_microcredits, cache_write_price_microcredits, legacy_model_ids_json, archived_at, created_at, updated_at)` — `code` 部分唯一索引 `WHERE archived_at IS NULL`
  - `logical_model_revisions(id, logical_model_id, version, capability_spec_json, default_options_json, created_by, created_at)` — `(logical_model_id, version)` 唯一
  - `logical_model_routes(id, logical_model_revision_id, channel_model_id, enabled, priority, weight, created_at, updated_at)` — `(logical_model_revision_id, channel_model_id)` 唯一
  - `logical_model_price_skus(id, logical_model_revision_id, code, name, selector_key, selector_json, billing_mode, unit_price_microcredits, input_token_price_microcredits, output_token_price_microcredits, cached_token_price_microcredits, priority, enabled, version, created_at, updated_at, deleted_at)` — 活跃部分唯一
  - `route_attempts(id, task_id, route_run, attempt_number, logical_model_id, logical_model_revision_id, route_id, channel_model_id, channel_id, status, dispatch_state, provider_request_id, failure_code, failure_message, started_at, completed_at)` — `(task_id, route_run, attempt_number)` 唯一
  - `user_groups(id, code, name, description, badge_label, badge_style, sort_order, ratio_basis_points, points_per_usd, points_per_cny, all_channels, model_overrides_json, created_at, updated_at)` — `code` 唯一（`"default"` 不可删除）
  - `user_group_channels(group_id, channel_id, created_at)` — 复合主键
- **核心行为继承（只读参考旧仓 `logicalmodel/` + `access/modelaccess/`）**：
  - 前台模型发布不可变 `Revision`（原子递增 `revision_sequence`），旧任务锁定创建时的 `RevisionID` 快照，不受后续修改或归档影响；
  - 用户分组可见渠道判定 + 分组倍率 `(0, maxUserGroupRatioBPS]` + 币种（`credits`/`USD`/`CNY`）换算 + 综合倍率 `[1, 1<<40]`（不越界）；
  - `RouteAttempt`：`RouteRun` 仅用户主动重试递增（租约恢复不递增），`DispatchState` 枚举 `not_sent -> submission_unknown -> accepted | rejected_no_job`；若 `Attempts > 1 && ProviderRequestID == ""` 必须返回显式不确定错误（`RouteDispatchUncertain`），防过期 worker 重复派发。
- **平铺子包**：`catalog/`（目录、不可变 revision、`LegacyModelIDs` 映射）、`routing/`（按 priority + weighted 选择候选路线与分组权限校验）、`group/`（用户分组与覆盖率规则，禁删 `"default"`）、`attempts/`（`RouteAttempt` 并发写与不确定判定）、`store/` + `surface/http/`（前台 `/api/models` 只读目录与后台路由配置）。

### 1.3 `capability/protocol` & `capability/provider`（PR12 §6.2 单轴协议注册表与适配器）
- **`capability/protocol`**：
  - 继承旧仓 `backend/internal/protocol/{adapter.go,registry.go}` 成熟设计（**纯翻译层，不持有凭据/DB/计费/轮询租约**）：
  - `Adapter`（`Metadata`/`BuildCreate`/`ParseCreate`/`BuildPoll`/`ParsePoll`/`BuildCancel`）+ 可选能力 facet（`RequestAwareCreateParser`、`AgentAdapter`/`AgentCapability`、`ResultAdapter`/`ResultCapability`、`MediaUploadAdapter`）。
  - `Registry`：显式枚举加载（编译期注册 + 声明式 JSON manifest 加载），支持 `Resolve(id)`（含 `LegacyAliases`）、`List(surface, capability, includeUnavailable)`；**无运行时全局可变单例，每个 `Registry` 实例经 `module.New` 构造并冻结后只读消费**。
- **`capability/provider`**：
  - 子包按能力轴隔离且全部实现 `protocol.Adapter`：`text/`（统一 `chat-completion` / `openai-response` / `claude-api`，**严禁复刻旧仓 `provider/text/task.go` 遗留硬编码回退链**）、`image/`（OpenAI / Gemini / Ark / Grok / JiMeng 等常用内置适配器或 manifest）、`video/`（Ark / Veo / MiniMax / NewAPI 等）、`audio/`（OpenAI / AsyncAudio / Doubao TTS）、`transport/`（通过中性 `Fetch` 端口执行 `RequestSpec`，响应体限制 `64MB`、超时 `5m`、错误截断 `64KB`、安全头剥离与敏感词脱敏）。
  - 若不接外部真实 Key，每个 Builtin + Manifest Adapter 必须有完整的表驱动 `httptest`/假响应解析与状态机单测。

### 1.4 `capability/generation`（生成引擎：规格校验、载荷冻结、操作推导与轮询机）
- **表所有权（`migrations/00008_generation.sql`）**：如生成提交冻结快照需持久化扩展表（或随提交快照 DTO 交由 `task` 同事务落库），建议在 `00008_generation.sql` 保留轻量 `generation_capability_cache` 或纯无状态引擎表（若 `generation` 无独立表则 `00008_generation.sql` 可登记只读运行策略表或仅声明 `migrations/ownership.txt` 不含跨域 FK）。
- **必须落地的新增与修正合同（PR12 `creationplatform-decommission` §3.2 + `canvas2/08` 兼容性）**：
  - **GEN-01（参考角色感知的视频操作推导）**：导出 `ReferenceInput{Kind, Role, ID string}` 与 `DeriveVideoOperation(refs []ReferenceInput, allowed []string) (string, error)`（严格区分首帧 `first_frame` / 尾帧 `last_frame` / `reference`，不再把首尾帧错判为 `reference_to_video`）。
  - **GEN-02 / GEN-03（参考输入解析与去重键）**：`ParseTaskReferences(raw json.RawMessage) ([]ReferenceInput, error)`、`NormalizeReferenceRole(string) string`、`ReferenceGroupKey(ReferenceInput) string`。
  - **能力匹配与冻结 `submission/`**：分辨率与像素漂移容差 `<= 2.5%`；**禁止 fail-open**（未知模型/缺失 capability profile 必须显式报错 `ErrCapabilityUnsupported`/`ErrCapabilityUnavailable`，彻底清除旧仓 `task_capability.go:518-524` 等兜底放行）；提供纯冻结快照构建供消费域/`task` 使用。
  - **轮询状态机 `polling/`**：`30s` 默认轮询 / `1h` 超时、`MaxNotFoundMisses=3`、`MaxMalformedResponses=3`、`MaxDownloadTries=3`；非视频声明式 `2500ms` / `MaxNotFoundMisses=1`；断点恢复规则：`ProviderRequestID != ""` 时跳过创建直接进 `Poll`。
- **与 `assembly/` 联动验证**：`assembly/slice2a_wiring_test.go` 验证 `channeladmin → logicalmodel → protocol/provider → generation` 五包均可通过 `api/contracttest.Run` 联动跑通报价选择、路由解析、角色感知操作推导与模拟 `httptest` 异步创建/轮询闭环。

---

## 第二部分：Batch 2B 施工规范（任务控制面 + Workbench + W1 全线闭环）

> **Batch 2B 启动前提**：仅当 Batch 2A 经 `check.ps1` 与 `go test -count=1 -race` 复审通过后，**另开全新 `dsh` 会话**执行。

### 2.1 `capability/task` & `capability/taskadapters`（全局唯一任务控制面）
- **表所有权（`migrations/00009_task.sql`）**：
  - `tasks`（含 `owner_kind`, `user_id`, `target_kind`, `target_id`, `consumer_kind`, `grant_id`, `control_epoch`, `workbench_kind`, `application`, `business_ref`, `authorized_charge_microcredits`, `type`, `status`, `stage`, `progress`, `operation`, `logical_model_id`, `logical_model_revision_id`, `route_id`, `channel_model_id`, `route_run`, `billing_order_id`, `provider_request_id`, `provider_cancel_status`, `media_recovery_json`, `input_json`, `result_json`, `lease_owner`, `lease_expires_at`, `attempts`, ...）
  - `task_control_bindings`（控制权威绑定表：`task_id PK, owner_kind, owner_id, target_kind, target_id, consumer_kind, grant_id, grant_subject, capabilities_json, epoch, grant_expires_at, idempotency_key_hash, resolution_version`）
  - `task_idempotency`（**唯一幂等与授权上限表**，合并原 `PlatformSubmission` 有价值字段：`id, key_hash UNIQUE, fingerprint, task_id, owner_kind, owner_id, consumer_kind, target_kind, target_id, actor, client_id, operation_id, application, business_ref, max_charge_set, max_charge_microcredits, created_at`）
  - `task_text_deltas`（`(task_id, sequence)` 唯一）& `task_logs`
- **必须落地 PR12 `creationplatform` 拆除结论（TSK-01..05）与缺陷修复**：
  - **TSK-01（唯一消费者提交门面 `SubmitForPrincipal`）**：顺序**绝对不可调换**：
    1. `validatePrincipal`（要求 `Owner.Kind == "user"`，actor/owner 非空）
    2. `TargetAuthorizer.Authorize` / 铸控制 `Grant`（**授权必须先于路由与计价解析**，防越权探测价格）
    3. `Preflight`（`generation` 规格校验 + `logicalmodel` 路由 + `billing.Quoter` 报价与授权上限）
    4. `ProtectTaskSecrets`（脱敏入库文本）
    5. 单事务原子提交：`billing.OrderManager.Reserve` + 插 `tasks` + 插 `task_control_bindings` + 插 `task_idempotency`（并发/同键同指纹重放返原 `Handle`、同键异指纹返回 `ErrFingerprintMismatch`）+ `Wake`
  - **TSK-02 & 重试上限硬修**：废除 `PlatformSubmission` 双表双真相；**`ApplyRetryCap` 读不到记录、`MaxChargeSet == false` 或无有效账单时必须 fail closed（返回错误，严禁 `return nil` 静默放行无上限重试）**。
  - **TSK-03**：`TypeForCapability(capability string) string` 统一任务类型命名唯一来源。
  - **TSK-04**：统一快照读面 `Snapshot(ctx, principal, taskID) (TaskSnapshot, error)`，必含 `Execution{Status, Stage, Progress}`、`Billing{Status, Amount, Charged, Refunded}`、`Resources[]`、`Actions[]`。
  - **TSK-05**：`QuoteTask(ctx, principal, target, intent) (Quote, error)` 只报价不提交（供后续画布拆镜/预览消费）。
  - **修复 `FenceClaimed` 放行漏洞（旧仓 `worker.go:79,91-100`）**：Worker 领取任务后执行 `FenceClaimed` 校验绑定与租约，**校验失败时释放租约并直接中止返回错误，绝对不允许 `fenced=false` 继续执行**！
  - **彻底简化剔除**：只保留控制面领取与 `ResultSink` 统一写回；**取消 `Legacy` 无绑定领取模式与 `CreationGeneration` 回调闭包**；`media_recovery` 已退款任务禁止自动二次扣费。
- **`capability/taskadapters`**：
  - 按 PR12 §9.2，只作为消费域与 `task` 间的 `TargetAuthorizer` / `ResultSink` 适配器集合（如 `workbench`、`taskcenter`、`worker`），自身不另立 `api/`，不混入业务规则。

### 2.2 `modules/workbench`（首个垂直业务域：`modules/` 零豁免范本）
- **彻底清零电商**：严禁出现 `ecommerce`、`ecommerceProjectId`、`RequireOwnedEcommerceProject` 等任何电商字段或门面。
- **表所有权（`migrations/00010_workbench.sql`）**：
  - `workbench_tools(id, kind, category_id, name, subtitle, description, icon_resource_id, cover_resource_id, sort_order, capability_json, guide_json, enabled, version, created_by, updated_by, created_at, updated_at)`
  - `workbench_presets(id, tool_id, name, summary, prompt_template, default_params_json, sort_order, enabled, version, created_by, updated_by, created_at, updated_at)`
  - `workbench_submissions(id, user_id, batch_id, batch_index, batch_count, task_id, tool_id, preset_id, request_hash, created_at)` — `(user_id, batch_id, batch_index)` 唯一约束，保障同批同序重投回原任务、改内容报冲突（对应旧仓 `workbench/tasks.go` 语义）！
- **平铺子包（严格遵循 S1–S6 + §3.7 薄厚原则）**：
  - `catalog/`（工具与预设目录 CRUD、推荐序、输入合同与参考槽位 `ReferenceSlot` 验证，不自算价格）
  - `batch/`（批次规则验证 `8..64` 位 `[A-Za-z0-9_-]`、`1 <= count <= 20`、`0 <= index < count` 与同批同序幂等/冲突判定）
  - `views/`（画廊列表/项目视图投影，不反向拉写核）
  - `governance/`（仅通过 `api/deps.go` 消费 `audit.api`、`assets.api`、`policysettings.api`，**严禁自持 `AdminGate`/`ResourceAccessIssuer`/`FeatureGate` 实现**）
  - `store/` + `surface/http/`（`POST /api/workbench/tasks`、`GET /api/workbench/tools`、`GET /api/workbench/tasks`、管理端工具/预设维护）

### 2.3 `migrations.Apply` 升级与 `assembly/` + `cmd/server` W1 全线闭合
- **修复 Slice 1 留存基础设施项**：
  1. `backend/migrations/migrations.go` 升级支持 `postgres`（`$1, $2, $3`）与 `sqlite`（`?`）双占位符；
  2. `backend/cmd/server/main.go` 启动时显式执行 `migrations.Apply(ctx, db)`；
  3. 检查 `capability/assets/surface/http` 与 `capability/billing/surface/http` 路由按需挂载到 W1 HTTP Server。
- **独立 `assembly/workbench.go`**（一用例一文件，文件私有 `deps`）：将 `identity` + `assets` + `billing` + `audit` + `policysettings` + `channeladmin` + `logicalmodel` + `protocol/provider` + `generation` + `task` + `workbench` 装配成完整可启动路由与 worker runtime，严禁创建任何全局 `Host` 或共享 container！

---

## 第三部分：各批独立验收 Checklist

### Batch 2A 验收门禁
- `powershell -ExecutionPolicy Bypass -File .\scripts\arch\check.ps1`：`G1–G7` 全绿（0 findings，含 `channeladmin`, `logicalmodel`, `protocol`, `provider`, `generation` 5 个新包孤立 build + `-race`）。
- 5 个新包均各自通过 `go test -count=1 -race ./capability/<pkg>/...` 与 `migrations` 实库 SQLite 迁移/CRUD/部分唯一索引测试 + `api/contracttest.Run`。
- `GEN-01` 首帧/尾帧角色感知推导、`2.5%` 分辨率容差、能力缺失 fail-closed、`RouteAttempt` 防重复派发全部有表驱动负例测试。

### Batch 2B 验收门禁（Slice 2 封板标准）
- `powershell -ExecutionPolicy Bypass -File .\scripts\arch\check.ps1` 与 `go test -count=1 -race ./...` 全绿（0 findings, 0 skip）。
- **真实进程内 HTTP E2E 闭环测试**（SQLite `:memory:`/`t.TempDir()` + `migrations.Apply` + `httptest.Server` 模拟上游模型接口）：
  1. 注册登录 → 充值/兑换码入账 → `workbench` 提交生图与异步视频任务 → worker 领取加租约 → `provider` 调 mock 上游完成轮询 → `billing` 精确扣费结算 → 查询 `task.Snapshot` 验证账务/资产状态一致；
  2. 失败上游响应触发自动退款（与 `40m` 门槛协同），验证不超扣、不超退；
  3. **硬门禁负例全过**：`FenceClaimed` 失败中止执行（不带 `fenced=false` 跑）、`ApplyRetryCap` 缺记录拒重试、越权提交在路由/报价前被 `TargetAuthorizer` 拦截、同幂等键/同批次同序号重放与异指纹冲突、`workbench` 零电商字符串。
