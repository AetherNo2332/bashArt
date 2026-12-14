# 第一分片施工规范（Slice 1：Day 0 骨架 + 零豁免守卫 + W1-A 基础能力层）

> **执行方**：`dsh`（DeepSeek Harness）  
> **目标仓库**：`D:\DevProjects\bashArt-greenfield`（全新绿地建设；`D:/DevProjects/pr10-agent-sdk-v2` 为只读参考源码库）  
> **上游总图**：[00-overall-construction-map.md](docs/greenfield/00-overall-construction-map.md)  
> **约束来源**：`D:/DevProjects/pr10-agent-sdk-v2` 远端分支 `origin/codex/greenfield-design-docs-pr12` 中的 `docs/design/domain-package-discipline-2026-12-14.md`（§0–§10）及本地已确认的用户裁决。

---

## 一、本分片精确范围（In Scope vs Out of Scope）

### 1.1 本分片必须交付
1. **Day 0 仓结构与构建底座**：`D:\DevProjects\bashArt-greenfield\backend\go.mod`、`D:\DevProjects\bashArt-greenfield\backend\cmd\server\main.go`（启动与优雅排空骨架，无业务容器）、`D:\DevProjects\bashArt-greenfield\backend\cmd\server\infra\`（Postgres/SQLite 与 Redis 连接工厂，业务包禁止 import）、`D:\DevProjects\bashArt-greenfield\backend\migrations\`。
2. **零豁免架构守卫脚本 + 守卫自测**：`D:\DevProjects\bashArt-greenfield\backend\scripts\arch\`，覆盖全部 PR12 §4A / §7 / §7.1 规则，提供一键运行脚本并在本分片合流前 100% 绿灯。
3. **纯协议底座 `backend/foundation/`**：`errclass`、`id`、`redact`、`outbound`、`sseframe`、`toolapi`、`clock`。
4. **W1-A 第一批能力包 `backend/capability/`（5 个）**：
   - `capability/audit`
   - `capability/policysettings`
   - `capability/identity`
   - `capability/assets`
   - `capability/billing`
5. **独立表迁移**：`backend/migrations/00001_audit.sql` ～ `00005_billing.sql`（PostgreSQL 主兼容 SQLite 内存/文件测试；**零跨域外键**）。
6. **装配探针验证**：`backend/assembly/slice1_wiring_test.go`（验证在不用任何全局 `Host` 或 `init()` 的前提下，可通过纯构造与窄适配把 5 个能力包的 `contracttest.Run` 与跨包协调串联跑通）。

### 1.2 本分片明确不做（留待 Slice 2+）
- 不写 `logicalmodel`、`channeladmin`、`protocol`、`provider`、`generation`、`task`、`taskadapters`、`workbench`、`project`、`canvas`、`drama`、`agent`、`web`。
- 不恢复 `platform` 治理壳、`creationplatform`、`ecommerce*`、`shortplay`、`internal/service`、`bootstrap.Host`。

---

## 二、Day 0：`scripts/arch/` 零豁免机械守卫规范

放在 `D:\DevProjects\bashArt-greenfield\backend\scripts\arch\`（建议用 Go AST 工具链 `cmd/archcheck` 或 Node AST 脚本均可——推荐 **直接用 Go 原生 `go/parser` + `go/types` 编写 CLI `backend/scripts/arch/` 下的 Go 守卫程序 + 单测**，零外部运行时依赖、在 Windows/Linux CI 表现完全一致！）。

必须实现的 **7 类检查规则（零 baseline 豁免，全部带正例/负例单测）**：

| # | 守卫名 | 精确判定逻辑（参考 PR12 §4A / §7 / §7.1） |
| --- | --- | --- |
| G1 | `export-surface` | ① 每个 `capability/<p>/api` 与 `modules/<m>/api` 顶层导出符号 **≤ 40**，其中 `interface` **≤ 12**；`api/` 只允许导出接口、DTO 值类型、常量、error sentinel，禁止 GORM struct tag / `*gorm.DB` / `repository`。② 每个不变量子包 `<sub>/<sub>.go` 导出符号 **≤ 10**、导出方法 **≤ 3**、导出 `interface` **≤ 1**、仅 1 个 `New(Deps)`。 |
| G2 | `import-graph` | ① 跨包边只允许 `→ .../api`（`capability` 不得 import 任何 `modules/`；`foundation/` 不得 import 任何 `capability/`、`modules/`、`assembly/`、`cmd/`、`gorm`、`redis`）。② 任何包禁止 import 他包的 `internal/`、`store/`、`surface/` 或非 `api/` 业务子包。③ `modules/` 与 `capability/` 不得 import `assembly/` 或 `cmd/`。 |
| G3 | `deps-refs` | `*/api/deps.go` 中声明的接口只允许 `assembly/`、该包自身的 `module.go` 与 `api/contracttest` 引用；禁止外部包引用。 |
| G4 | `no-global-state` | 禁止 `modules/`、`capability/`、`foundation/`、`assembly/` 出现：`func init()`、包级可变 `var`（仅允许 `var Err... = errors.New(...)` 常量化错误与包级编译期只读常量表，禁止可变 slice/map/指针单例）、`sync.Once`、`Option` 变参依赖注入、`SetXxx()` 后置注入、`context.WithValue` 传依赖、≥5 个 `func` 字段的依赖袋、或 `New` 签名参数 ≠ 1 个 `Deps` struct。 |
| G5 | `subpackage-discipline` | ① **目录黑名单**：域根与能力包根禁止出现 `domain/`、`application/`、`adapters/`、`ports/`、`shared/`、`common/`、`pkg/`、`utils/`；子包 `internal/` 内禁止出现 `shared/`/`common/`/`pkg/`/`utils/`。② **`facade.go` 纯度**：禁止出现 `if`/`switch`/`for`/结构体字段声明。③ **子包红线 AST**：非 `<sub>.go` 禁出现导出函数；`<sub>.go` 门面文件**零兄弟子包 import**；`T` struct 字段禁持有兄弟包具名类型；`Deps` 字段禁为兄弟包纯值类型（纯值应走门面边）；维护**显式 IO 能力名册**（`store`、`billing`、`assets`、`task`、`generation`、`audit`、`eventbus`、`policysettings`、`identity` 等），若 `internal/` 直接 import 名册内兄弟而不走 `Deps` → 失败；禁类型断言穿透 `x.(*sibling.T)`。④ 非 `store/`（且非显式 `Atomic/Tx` 端口封装）禁出现 `Begin`/`Commit`/`Rollback`/`Transaction(` 与 `*gorm.DB`；非 `surface/`/`store/` 禁出现 `log.`/`fmt.Print`；`capability/`/`modules/` 禁出现 `os.Getenv`/`os.ReadFile`/`viper.`/`flag.`；`<sub>_test.go` 禁出现 `sql.Open`/`httptest`/`net.` 及未登记的 `t.Skip`。 |
| G6 | `migration-ownership` | `backend/migrations/*.sql` 必须按包名前缀组织；AST/SQL 正则检查严禁出现跨包表之间的 `REFERENCES` / `FOREIGN KEY`。 |
| G7 | `isolated-build` | 脚本遍历所有 `foundation/*`、`capability/*`、`modules/*`，逐包独立执行 `go build ./...` 与 `go test -race ./...`（而非混跑单一 `./...` 掩盖隐式耦合）。 |

---

## 三、`foundation/` 纯协议底座详细规格

所有包 **零全局可变态、零 DB/Redis、零业务域 import**：

| 包 | 职责与公开契约 | 旧仓行为来源（只读参考） |
| --- | --- | --- |
| `foundation/errclass` | 统一错误分类：`Class`（`Invalid` / `Unauthenticated` / `Denied` / `NotFound` / `Conflict` / `QuotaExceeded` / `RateLimited` / `Unavailable` / `Internal`）、`ClassifiedError{Class, Code, Message, Retryable, Cause}`、`AsClass(err)`、`Wrap(class, code, msg, err)`；支持 HTTP 状态码稳定映射。 | `backend/internal/apierr/` |
| `foundation/id` | UUIDv7/v4 生成器接口（可注入固定 Clock/Rand 供单测）与 ID 格式校验；UploadKey/Idempotency 规范哈希工具（SHA-256 hex）。 | `backend/internal/kernel/` |
| `foundation/redact` | 日志与错误脱敏：`Secret(string)`、`URL(string)`（剥离 query token/userinfo）、固定日志字段检验器（强制 `domain`/`sub`/`op`/`owner_scope`/`result`/`dur_ms` 键集）。 | `backend/internal/redact/` |
| `foundation/outbound` | SSRF 防护与安全 HTTP 客户端：IPv4/IPv6 私网/环回/保留网段拦截、DNS 二次校验 `DialContext` 防 DNS Rebinding、`MaxBodyBytes` 限制、默认禁止重定向（`ErrUseLastResponse`）或逐跳复检、TLS 校验。 | `backend/internal/outbound/` |
| `foundation/sseframe` | SSE 帧布局编码器（`Event{ID, Event, Data, Retry}`）+ 单调递增游标校验器（不耦合业务逻辑）。 | `backend/internal/eventbus/{frame,contract}` |
| `foundation/toolapi` | 先占位定义 PR12 §6.4.3 纯类型：`Name`、`Approval`、`Spec`、`RunRef`、`PrincipalView`、`Call`、`Content`、`CostRecord`、`Result`、`ErrorClass`、`Provider` 接口 + wire 编解码结构（为 Slice 4 提前固化跨端契约）。 | PR12 `domain-package-discipline` §6.4.3 |
| `foundation/clock` | `type NowFunc func() time.Time` 及标准时区安全工具（不硬编码单例）。 | — |

---

## 四、W1-A 五大核心能力包详细规格

> 公共准则：每个能力包均包含 `api/{contract,deps,dto,errors}.go`、`api/contracttest/`、`facade.go`、`module.go`、`store/`、`surface/http/`（如需 HTTP 暴露）及平铺不变量子包。以下按包逐一给出职责边界、子包划分、继承规则及**必修旧仓缺陷**。

### 4.1 `capability/audit`（从原 `platform` 拆出，append-only 审计账本）
- **表所有权（`00001_audit.sql`）**：`admin_audit_events(id PK, actor_user_id, action, target_type, target_id, summary, metadata_json, created_at)`。
- **对外契约 `api/`**：
  - `Recorder`：`Append(ctx, Entry) error`、`Query(ctx, Filter) ([]Entry, int64, error)`。
  - 红线：**仅允许追加与分页只读查询，严禁提供 Update/Delete 写入接口**（对应旧仓 `AdminAuditEvent` 注释约定）。
- **子包**：
  - `journal/`（门面 ≤3 方法：`Append` / `Query`）：校验必填 `ActorUserID`/`Action`/`TargetType`，metadata 过脱敏后落 `store`。
  - `store/`：实现追加写入与分页查询（`limit <= 100`）。
- **必须修复旧缺陷**：摘除 `log.Printf` 伪审计；所有管理员/治理操作（封号、调账、改配置、删资产等）强制通过此端口记录。

### 4.2 `capability/policysettings`（从原 `platform` 拆出，运行策略与限额配置中心）
- **表所有权（`00002_policysettings.sql`）**：`system_settings(key PK, value_json, updated_by, created_at, updated_at)` + 可选 Redis PubSub 版本号广播（键如 `bashart:policysettings:ver`）。
- **对外契约 `api/`**：
  - `Store`：`Get(ctx, key) (Setting, bool, error)`、`Set(ctx, actorID, key, rawJSON) error`、`Snapshot(ctx, keys []string) (Snapshot, error)`。
- **子包**：
  - `snapshot/`：按 key 读取与强类型解析，缺失或非法 JSON 按调用方约定 **fail-closed**；多实例通过 DB + 短周期/版本校验刷新（不依赖进程重启或本地文件热加载）。
  - `store/`：读写 `system_settings` 并发布版本号变更通知（注入可测试端口）。
- **必须修复旧缺陷**：彻底消除业务/能力包直接 `os.Getenv` 判限额或散落 `feature_flags` 自建表；所有动态开关（如 `auto_refund_enabled`、`email_domain_whitelist`、`allow_user_s3`、`sms_email_registration`）统一托管于此。

### 4.3 `capability/identity`（整合原 `identity` + `auth` + `authz` + `identity/worker`）
- **表所有权（`00003_identity.sql`）**：
  - `users(id, username, email, phone, email_verified_at, phone_verified_at, display_name, avatar_mode, avatar_preset, avatar_version, avatar_blob/key, role, status, is_promoter, user_group, password_hash, last_login_at, created_at, updated_at)`
  - `auth_sessions(id, user_id, token_hash, reauthenticated_at, expires_at, created_at, updated_at)`
  - `user_identities(id, user_id, provider, subject, provider_username, avatar_url, created_at, updated_at)` — `(provider, subject)` 唯一索引
  - `oauth_states(id, provider, state_hash, code_verifier, reauth_user_id, reauth_session_id, next_path, accepted_terms, expires_at, used_at, created_at)`
  - `verification_codes(id, user_id, session_id, target, channel, purpose, code_hash, credential_hash, attempts, expires_at, used_at, created_at)` — **合并旧仓 `EmailVerificationCode` 与 `AuthVerification` 双表为单表**
  - `email_logs(...)`（90 天保留清理迁移到 `identity` 自有后台循环，**不再挂靠 billing 消费报表**！）
- **对外契约 `api/`（严格控制在 ≤40 符号 / ≤12 interface）**：
  - `PrincipalIssuer`：`ResolveSession(ctx, rawToken) (Principal, error)`、`TaskPrincipal(ctx, userID) (Principal, error)`
  - `TargetAuthorizer`：`Authorize(ctx, p Principal, req AccessRequest) error`（支持 `ScopeRegistry`：Kind 白名单、Owner 一致性、Capability 子集、`authz` 账户 `active` 核查、`MaxResolvedOwners = 100`、`TTL = 5m`）
  - `WorkerGrantManager`：`IssueRunLease(...)` / `VerifyRunLease(...)`、`IssueTaskGrant(...)` / `VerifyTaskGrant(...)`（HMAC-SHA256 密钥 `>= 32B`，支持 `AcceptedKeys` 平滑轮换、`body <= 2048/4096`、`TTL = 5m`）
  - `Authenticator`：本地注册/登录、验证码登录/改邮/改密/重置、OIDC（PKCE S256）、Linux.do OAuth、资料/头像管理。
- **不变量子包划分（平铺在 `capability/identity/`，每包 ≤3 方法）**：
  - `principal/`（纯类型与构造器：`OwnerKind="user"`, `ActorKind=user|agent|worker|system`, `Capability=read|write|manage|admin`；`Factory` 强制角色能力封顶，零端口依赖）
  - `scopeauthz/`（`ScopeRegistry` + `TargetAuthorizer`：fail-closed，未注册 kind/跨 owner/提权/panic 全部拦截）
  - `credentials/`（密码规则 `>=8 runes` **+ 必须校验 UTF-8 字节长度 `<= 72`**、用户名 `^[a-zA-Z0-9_-]{3,32}$`、bcrypt/argon 哈希、防枚举假 ticket）
  - `session/`（行锁序列化会话签发；改密/改邮/重置密码**原子废除该用户全部 `AuthSession`**；Cookie 参数与 `Secure`/`HttpOnly`/`SameSite=Lax` 策略）
  - `verification/`（10m TTL、最大 5 次尝试、`auth-day: 20/日 + 60s 冷却`、`auth-hour: 5/小时` 频控走 **Redis 原子计数器**；邮箱白名单从 `policysettings` 读；SMS 抽成单轴发送接口）
  - `oauth/`（PKCE S256、强制 HTTPS + `foundation/outbound` SSRF 防护 + 禁重定向 + 1MB/15s；首个管理员创建前拒绝对外 OAuth 登录；Linux.do 禁按邮箱自动合并防账号接管）
  - `avatar/`（`MaxProfileAvatarBytes = 5MiB`、`maxProfileAvatarPixels = 16M` 解码前校验、缩放到 `<=512px` 重编码 PNG、仅本人可读接口）
  - `workergrant/`（RunLease & TaskClaim HMAC 签名、防重放、密钥轮换）
  - `store/` + `surface/http/`
- **必须删除与修复**：
  1. **严禁迁入**旧仓 `auth/libtv.go`、`auth/tapnow.go`（不属于身份域）。
  2. **修复 `ValidatePassword` 缺口**：注册与改密统一执行 `len([]byte(pw)) <= 72`（原 `auth.go:574-579` 遗漏）。
  3. **修复 `PublicAuthUser` 硬编码 `"linuxdo"`**：从 `user_identities` 返回用户真实绑定的 `IdentityProvider` 与 `IdentityID`。
  4. **首个管理员并发安全**：`Register` 首管理员判断在 DB 唯一/锁事务内完成（多实例下不可仅靠进程内 `sync.Mutex`！可用 PG advisory lock / `SELECT FOR UPDATE` 或条件唯一部分索引），不依靠进程内存锁。
  5. **日志清理**：`email_logs` 超 `90d` 清理归属 `identity` 自有定时调度（使用 Redis 分布式锁）。

### 4.4 `capability/assets`（整合原 `assets` + `storage` + `transcode`）
- **表所有权（`00004_assets.sql`）**：
  - `resources`（含 `stored_bytes`、`ingest_mode`、`playback_status`、`playback_object_key`、`thumbnail_status`、`upload_key` 与 `(user_id, upload_key)` 唯一索引）
  - `resource_deletion_jobs`（删除 outbox：先删物理、成功后再清 DB 行或失败退避，带多实例 `lease_owner`/`lease_expires_at` 抢占字段）
  - `resource_offload_jobs`（本地兜底转存 OSS 任务表）
  - `upload_reservations`（`id, user_id, size, day, expires_at` — 容量/日配额预留落地 DB+Redis）
  - `chunk_upload_sessions`（**新增表/Redis 哈希：消除旧仓进程内 `chunkUploadSessions` map**！记录 `id, user_id, upload_key, total_size, chunk_size, status, parts_json, expires_at`；分片临时块可存共享对象存储多段上传或共享卷，禁止绑定单机内存态）
  - `user_storage_grants` + `user_storage_states`（7 天超容宽限期 `over_limit_since`）
  - `assets`、`asset_folders`、`asset_versions`、`asset_representations`
- **对外契约 `api/`**：
  - `ResourceManager`：`ReserveUpload`、`UploadChunk`/`CompleteChunk`、`RegisterDirect`/`RegisterStore`、`DeleteResourcesWithRefCheck`、`ResolveURL(ctx, resourceID, mode)`（含 `FileURL` 单一签名窗口 `ttl/4`、AES-256-GCM sealed descriptor）
  - `QuotaChecker`：`Status(ctx, userID)`、`CanWrite(ctx, userID, bytes)`（强制 `StorageOverLimitGracePeriod = 7*24h` 校验）
  - `AssetCatalog`：`Asset` / `AssetVersion` CRUD、版本钉住校验 `Pin(assetID, version)`（**供 `canvas2` `refs` 提交期核对用**）、跨引用登记回调端口 `RefChecker`（由 `assembly` 注入 `canvas`/`drama` 引用检查，禁止 `assets` 反过来 import 业务域！）
  - `MediaProber`：`ProbeAndTranscode`（纯 Go `moov`/`stsd` 解析，仅对 `hvc1`/`hev1`/`mp4v` 转码 H.264/AAC faststart；`ProbeTimeout=20s`、`MaxDimension=16384`、`MaxMoovSize=128MB`、`RemoteHeadBytes=8MB`、`RemoteReadTimeout=60s`、`MaxImageBytes=32MB`）。
- **不变量子包划分**：
  - `quota/`（容量、日上传预算与 7 天超容门限；**全部走 DB `upload_reservations` + Redis 原子缓存/失效通知**，消除旧仓 `ReservationState` 与进程内 `capacity.cache`）
  - `ingest/`（直传/代存/分片 `8MB ± 64KB`、TTL `90m`、单用户最多 `32` 个活跃分片会话，会话态全部存 DB/Redis）
  - `access/`（`FileURL()` 签发与校验、sealed descriptor AES-256-GCM、`OSSSetting` 三级回退 `StorageSettingID → UserHistory → System`、位置不一致清空 `CDNBaseURL`）
  - `deletion/`（跨引用仲裁 + **先删物理再删 DB** + `resource_deletion_jobs` Outbox Worker：每 `15s` 最多抢 `32` 条、租约 `2m`、退避 `2^(min(attempts-1,8))*15s`）
  - `offload/`（OSS 故障本地兜底：预算 `10GB`、最小磁盘剩余 `5GB`、**Redis 共享滑窗熔断器**取代进程内 `storageBreaker`——`5m` 内失败 `3` 次熔断 `5m`；转存后保留本地副本 `15m`）
  - `probe/`（纯 Go `moov` 解析与音视频探测/转码调用）
  - `catalog/`（`Asset`、`AssetFolder`、`AssetVersion`、`AssetRepresentation` 与版本钉住）
  - `store/`（含多种物理对象存储单轴后端驱动：Local / S3 / COS / Qiniu / Volcengine，以及 DB + Redis 适配器）
  - `surface/http/`（**必须显式修复 `storage_guard.go:54` 缺陷**：只读保护中间件绝对不允许对 `route == ""` 或 `NoRoute` 代理请求豁免放行！）
- **必须删除与修复**：
  1. **彻底不迁入 `MigrateLegacyStorage`**。
  2. 所有启动回填任务（如 `BackfillVideoResourceDimensions`、`BackfillPlaybackTranscodes`）必须持有 **Redis 分布式租约锁**，不允许每次重启多实例无锁重扫。
  3. 消除上述 4 处进程内状态，实现真正多实例无状态。

### 4.5 `capability/billing`（整合原 `billing/{credit,order,video}` + `payment` + `referral`）
- **表所有权（`00005_billing.sql`）**：
  - `credit_accounts`（`user_id PK, available_microcredits, reserved_microcredits, version`）
  - `credit_ledger_entries`（含防重防篡改唯一键 `reference_key`）
  - `billing_orders`（完整价格与配额快照：`price_tier_id/version`、`price_selector_json`、`multiplier_basis_points`、`user_group`、`price_currency`、`currency_rate_microcredits`、`charge_limit_set/microcredits`、`token_price_rules_json`、`video_formula_tokens`、`reference_video_*`、`status`、`started_at/settled_at/refunded_at`）
  - `redeem_batches`、`redeem_codes`（32 字符，单批 ≤ 5000）
  - `model_pricings`
  - `topup_products`、`payment_provider_configs`、`payment_orders`、`payment_notifications`、`payment_reconciliation_runs`、`payment_reconciliation_items`
  - `referral_profiles`、`referral_bindings`、`referral_commissions`
  - （可选 Redis Key：`bashart:billing:refund_backoff:<order_id>` 替代进程内 `FailureBackoff`）
- **对外契约 `api/`**：
  - `Quoter`：`Quote(ctx, QuoteRequest) (Quote, error)`（支持文本 `(runes+3)/4`、默认 `MaxOutputTokens=4096` 上限 `131072`；Seedance 视频公式 `(millis*pixels*24 + 1_023_999)/1_024_000` + `10%` 余量，未知参考时长默认 `15_000ms`；**这是全仓唯一的计价实现，业务域禁止自算**）
  - `OrderManager`：`Reserve(ctx, ReserveRequest)`（原子扣 `available` 增 `reserved` 并记 `CreditLedgerReserve`）、`MarkRunning(ctx, orderID, providerReqID)`、`Settle(ctx, SettleRequest)`（`video` 按 `OutputTokens`，非视频按普通输入/缓存命中/缓存写入分档扣减并受 `ChargeLimitMicrocredits` 截断）、`Refund(ctx, RefundRequest)`、`MarkUncertain(ctx, orderID, reason)`、`AdminResolve(ctx, actor, req)`
  - `Wallet`：`Account(ctx, userID)`、`Ledger(ctx, userID, entryType, limit, offset)`、`Redeem(ctx, userID, code, ip)`、`CreateRedeemBatch`、`AdminGrant`
  - `Pay`：`CreateOrder(ctx, userID, productID)`（`MaxActiveOrdersPerUser = 5`）、`HandleNotify`（回调上限 1MB，`SELECT FOR UPDATE` + `reference_key` 幂等落账，`StockReserved` 关单回退库存 +1）、`Reconcile`（T+1 对账）、`ExportCSV`（`<= 10000` 行，防 CSV 公式注入）。
- **不变量子包划分**：
  - `pricing/`（纯函数：`big.Int` 微积分 `CreditScale=1_000_000`、倍率融合 `CombineMultiplierBPS <= 1<<40`、分时上下文规则、Seedance 视频公式、文本 token 估算）
  - `wallet/`（账户余额变动、账本防篡改双平衡校验、兑换码、**`"income"` 过滤口径修正**）
  - `order/`（订单状态机 `reserved | running | settled | refunded | uncertain` 合法迁移矩阵；**`BillingReviewStaleAfter = 15 * time.Minute` 运维巡检告警 + `AutoRefundRunningCutoff = 40 * time.Minute` 自动退款/管理核查门槛**，均做成可按能力/任务类型配置）
  - `refund/`（自动退款扫描与退避：**退避状态落 Redis `SET EX` 或有序键，淘汰单机 `FailureBackoff` map**；仅退关联已失败/取消且无媒体恢复证据的订单）
  - `payment/`（商品/下单/通知重试 `15s * 20次`/关单/T+1 对账/`yingce.payment/v1` 进程插件 ABI：`30s` 超时、`2MB` stdout、ELF/Mach-O/PE 校验与 stderr 过滤）
  - `referral/`（推广绑定与返佣发放，写同一账本流水 `CreditLedgerReferral`）
  - `store/` + `surface/http/`
- **必须修复与核验的硬门禁点**：
  1. **`"income"` 流水补齐**：`Ledger(..., entryType: "income")` 必须包含 `redeem`、`admin_grant`、`admin_adjustment`、`signup_bonus`、`checkin_bonus`、`payment_topup`、`referral_commission`。
  2. **超额截断与退款上限不变量**：任意结算 `ActualAmountMicrocredits <= ReservedAmountMicrocredits`（若带上限则 `<= ChargeLimitMicrocredits`）；任意累计退款 `<= ReservedAmountMicrocredits - ActualAmountMicrocredits`。
  3. **摘除跨界调用**：严禁在日报 Worker 里调用 `CleanupEmailLogs`；时区配置化（默认 `Asia/Shanghai` 由 `policysettings`/config 注入，不硬编码死）。

---

## 五、`D:\DevProjects\bashArt-greenfield\backend\migrations\` 分片 1 约定

1. 每个能力包对应一张或一组独立前缀文件：
   - `00001_audit.sql`
   - `00002_policysettings.sql`
   - `00003_identity.sql`
   - `00004_assets.sql`
   - `00005_billing.sql`
2. 允许使用纯 SQL（如 `CREATE TABLE IF NOT EXISTS ...`）配合迁移运行器 + 各包 `store` 的 `AutoMigrate` 校验一致性；**绝对禁止出现跨能力域的外键 `REFERENCES`**（例如 `billing_orders.user_id` 存字符串 ID 并加索引，禁止 `REFERENCES users(id)`）。

---

## 六、第一分片验收 Checklist（全部必须有实测命令行输出证明）

1. **守卫门禁**：
   - 运行 `scripts/arch/` 检查 `D:\DevProjects\bashArt-greenfield\backend`：7 条守卫 **0 finding**，无任何 `baseline` 文件。
   - 守卫自身负例单测全绿（模拟在 `<sub>.go` import 兄弟、在业务子包调 `Begin()` / `os.Getenv()`、在 `Deps` 放纯值类型、导出超 40/10 符号、迁移加跨域 FK → 守卫必须报错退出非 0）。
2. **逐包独立构建与竞态测试**：
   - `go build ./foundation/... && go test -race ./foundation/...` 全部 PASS
   - `go build ./capability/audit/... && go test -race ./capability/audit/...` 全部 PASS
   - `go build ./capability/policysettings/... && go test -race ./capability/policysettings/...` 全部 PASS
   - `go build ./capability/identity/... && go test -race ./capability/identity/...` 全部 PASS
   - `go build ./capability/assets/... && go test -race ./capability/assets/...` 全部 PASS
   - `go build ./capability/billing/... && go test -race ./capability/billing/...` 全部 PASS
   - `go test -race ./assembly/...`（消费 `api/contracttest.Run`）全部 PASS
3. **关键行为与安全负例全覆盖**：
   - `identity`：72B UTF-8 超长密码被拒绝；改密后旧 Session 全部失效；非 `user` owner / 越权 target 被 `TargetAuthorizer` 拒之门外；`PublicAuthUser` 对 OIDC/Linux.do 均返回正确 `Provider`；首个管理员并发注册仅成功 1 个 admin。
   - `assets`：`NoRoute`/空路由在只读超容宽限过期后**依然被拒**；物理删除失败时不删 DB 行且生成 `failed` 态重试记录；引用的资产不可删；分片上传与配额预留全部可跨两套独立实例化 `assets.Module`（共享同一 Store/Redis fake）一致读写。
   - `billing`：`entryType="income"` 能查出 `payment_topup` 与 `referral_commission`；`15m` 巡检统计命中但 `40m` 前不进入自动退款筛选，`>=40m` 进入；相同 `IdempotencyKey` / `reference_key` 并发重放只记账 1 次；超扣/超退请求报错阻断。
