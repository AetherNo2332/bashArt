# 支柱 1 业务逻辑蒸馏：身份、授权、计费、支付、资产与存储

> **旧仓坐标基线**：`D:/DevProjects/pr10-agent-sdk-v2`（HEAD `1b8377ae5`，只读查证）。  
> **新仓落点**：`capability/identity`、`capability/billing`、`capability/assets`、`capability/audit`、`capability/policysettings`（Slice 1 已实装）。

---

## 一、Identity & Auth & Authz（合并入 `capability/identity`）

**旧仓规模参考**：`auth`（19 文件 / 5,032 LOC）、`auth/loginadmin`（1 / 146 LOC）、`authz`（10 / 1,022 LOC）、`authz/taskprincipal`（1 / 28 LOC）、`identity`（4 / 239 LOC）、`identity/worker`（4 / 462 LOC）。

### ✅ 已验证的行为（默认沿用）

1. **边界条件**
   - Cookie：`SessionCookieName = "open_ai_canvas_session"`，`sessionMaxAge = 30 * 24 * time.Hour`（`internal/auth/auth.go:22,24`），`HttpOnly + SameSite=Lax`，TLS 或 `X-Forwarded-Proto: https` 置 `Secure`（`internal/handler/auth.go:479-502`）；OIDC state cookie `__Host-yingce-oidc-state` 为 `HttpOnly + Secure + SameSite=Lax`，`maxAge = 600s`（`internal/handler/auth_oidc.go:15,66-71`）。
   - 账号输入：用户名 `^[a-zA-Z0-9_-]{3,32}$`（`auth.go:26`）；显示名上限 `40` runes（`auth.go:536`）；密码下限 `8` runes（`auth.go:575`），`ChangeProfilePassword` 约束 `len([]byte(...)) <= 72` UTF-8 字节（`internal/auth/account.go:126-128`）。
   - 验证码与重认证：注册/登录/改邮/重置密码验证码 TTL 均 `10m`（`verification.go:142`、`account.go:183`、`password_reset.go:19`）；最大尝试 `5` 次（`repository/notifications.go:16,79`、`repository/account.go:120`）；发送频控 `auth-day:` 每日 `20` 次 + `60s` 冷却、`auth-hour:` 每小时 `5` 次（`verification.go:174`、`account.go:192`）；Linux.do 重认证 TTL `ProfileReauthenticationTTL = 5m`（`repository/account.go:16`）。
   - 邮箱域名白名单默认 `9` 个主流域名、上限 `100` 个（`email.go:31-41,380`）；邮件日志保留 `emailLogRetention = 90d`（`email_admin.go:15`）；日志分页 `limit <= 100`。
   - 头像：`MaxProfileAvatarBytes = 5 MiB`、`maxProfileAvatarPixels = 16M`（解码前校验，`avatar_test.go:252`）、裁剪缩放上限 `maxProfileAvatarSide = 512` 并重编码为 PNG（`avatar.go:24-26,146-191`）。
   - 出站传输：OIDC 强制 HTTPS + `outbound.ValidateOutboundURL` + 禁止重定向（`ErrUseLastResponse`）+ `1MB` 响应上限 + `15s` 超时 + PKCE S256（`oidc.go`）。
   - Worker Grant：run lease HMAC-SHA256 密钥 `>= 32B`、TTL `5m`、`body <= 2048`（`identity/worker/grants.go:41,48`）；task claim `key >= 32B`、`maxTaskGrantBody = 4096`、`TaskGrantSigner` 支持 `AcceptedKeys` 轮换重叠与 `TTL/2` 刷新（`identity/worker/task_grants.go:51`、`task_grant_service.go`）。
2. **数据含义**
   - `OwnerKind` 仅 `OwnerUser = "user"`（`identity/types.go`）；`ActorKind` 为 `user | agent | worker | system`；`Capability` 为 `read | write | manage | admin`；`authz` 账户状态 `active | disabled`，角色 `user | admin | agent`。
   - OIDC 身份映射：`subject = HashToken(issuer + "\x00" + sub)`（`oidc.go`），联合唯一绑定 `UserIdentity(provider, subject)`；资料变更验证绑定 `user_id`、`session_id`、`purpose`、`credential_hash = ProfileCredentialHash(passwordHash)`（`repository/account.go:18-21,120`）。
3. **权限与归属**
   - Fail-closed：`authz.Factory.User`/`Agent` 强制角色能力上限（`user`/`agent` 仅 `read,write`，`admin` 含 `read,write,manage,admin`，`authz/factory.go:11-24`）；`Registry.Authorize` 校验目标、subject/owner/target 匹配、能力子集与过期（`authz/registry.go:57-103`）；`ScopeRegistry` 拦截未注册 kind、跨 owner 伪造、提权及 panic，上限 `MaxResolvedOwners = 100`、`defaultPrincipalScopeTTL = 5m`（`authz/scope_registry.go:63-151`）。
   - 首个管理员与 OAuth 门禁：`Register` 将全站首个本地用户设为 `UserRoleAdmin`（`auth.go:261-263`）；首个管理员存在前拒绝 OIDC 与 Linux.do 登录/注册（`oidc.go:108-110`、`linuxdo.go:149-151`）；Linux.do 禁止按邮箱自动合并已有账号防接管（`linuxdo.go:380-383`）；`ProfileAvatarContent` 仅允许本人读取（`avatar.go:130-132`）。
   - 会话并发序列化：`CreateAuthSessionForUser` 与 `profileAuthorization` 对用户行加锁并比对 `Status`/`PasswordHash`/`Email` 快照（`repository/account.go:23-87`），改密/改邮/重置密码成功删除该用户全部 `AuthSession`（`account.go:104,134`）。
4. **定时任务与后台循环**：`email_logs` 超 `90d` 清理（新仓已迁回 `identity` 自管，不再挂靠 `billing` 日报）。
5. **失败处理**：防枚举假 ticket（`login` 验证码对未注册用户签发假 ticket，`verification.go`）；`password_reset` 对不存在邮箱静默跳过并记 `skipped` 邮件日志；`LinuxDO` 在 `SMSAndEmailRegistration` 开启时阻断新 OAuth 登录。

### ❓ 待确认的假设
1. `SMSAndEmailRegistration` 开关在旧仓未见真实短信供应商 adapter；新仓以 `verification` 单轴发送接口承载，后续对接实际渠道前需确认短信模板与供应商契约。
2. `verification.go:108-115` 在 `purpose == "bind"` 时仅做密码校验（阻断无密码 OAuth 用户），而 `account.go:94,113` 支持 `ReauthenticateLinuxDOSession`，后续接入绑定流时需确认是否放开 OIDC 重认证绑定。

### 🛠️ 明确改变与绿地重写结果
- **统一收编入 `capability/identity`**：`credentials/`、`session/`、`verification/`、`oauth/`、`avatar/`、`principal/`、`scopeauthz/`、`workergrant/` 平铺在域根。
- **已修复旧缺陷**：
  1. `ValidatePassword` 注册/改密/重置统一强制 `len([]byte(pw)) <= 72` UTF-8 字节；
  2. `PublicAuthUser` 返回真实绑定 `IdentityProvider`/`IdentityID`，消除硬编码 `"linuxdo"`；
  3. 合并双验证表（`EmailVerificationCode` + `AuthVerification`）为单一 `verification_codes`；
  4. `auth/libtv.go`、`auth/tapnow.go` 不进 `identity`（画布导入归画布域）；
  5. 首管理员竞态改用数据库锁/条件唯一而非单机 `registrationMu`；频控走 Redis 原子计数；`email_logs` 90 天清理归 `identity` 独立分布式循环。

---

## 二、Billing & Payment（合并入 `capability/billing`）

**旧仓规模参考**：`billing` + `{credit,order,video}`（28 文件 / 3,814 LOC）、`payment`（25 文件 / 4,107 LOC）。

### ✅ 已验证的行为（默认沿用）

1. **边界条件**
   - `CreditScale = 1_000_000`（`billing/facade.go:78`）；`DefaultMultiplierBPS = 10_000`（`credit/policy.go:39`）；`CombineMultiplierBPS` 上限 `1<<40`（`pricing.go:46`）；单价上限 `1_000_000 * CreditScale`；注册赠送上限 `1_000_000 * CreditScale`、签到上限 `100_000 * CreditScale`、全局倍率 `1..1_000_000` BPS。
   - 文本估算 `(runes+3)/4`，默认 `MaxOutputTokens = 4096` 上限 `131072`（`order/estimates.go`）；Seedance 视频公式 `(millis*pixels*24 + 1_023_999)/1_024_000` 加 `10%` 余量，未知参考时长回退 `15_000ms`、未知分辨率 `1024x1024`（`billing/video/`）；兑换码 `32` 字符、单批最多 `5000` 个（`credit/wallet.go:189-219`）；批量查单上限 `100`。
   - 支付：`MaxActiveOrdersPerUser = 5`（`payment/service.go:16`）；商品积分上限 `1_000_000_000 * CreditScale`、金额 `1..100_000_000` 分（`payment/products.go:15,140`）；汇率精度 `RateScale = 1_000_000` 上限 `10_000 * RateScale`；CSV 导出上限 `10_000` 行并防公式注入（`payment/export.go:16`）；回调请求体上限 `1MB`（`handler/payment.go:18`）。
   - 支付插件 ABI：`yingce.payment/v1` 进程 RPC 超时 `30s`、stdout 上限 `2MB`，校验 ELF/Mach-O/PE 并过滤 stderr（`payment/rpc.go`）。
2. **数据含义**
   - `BillingStatus`：`reserved | running | settled | refunded | uncertain`（`model/models.go:105-109`）。`Reserve` 原子扣减 `available_microcredits` 增记 `reserved_microcredits`、自增 `version` 并写 `CreditLedgerReserve`（`repository/finance_billing.go:26-71`）。Token 结算中 `video` 仅按 `OutputTokens` 计费，非视频拆分未命中输入/缓存命中/缓存写入（`finance_billing.go:664-695`），且受 `ChargeLimitMicrocredits` 截断。
   - 幂等键：注册 `signup:<userID>`、签到 `checkin:<userID>:<UTC-date>`、充值 `payment:<providerID>:<merchantOrderNo>`（`repository/payment.go:367`）。
   - 支付状态：`created | pending | closing | closed | credited | create_failed`；商品权益 `credits | storage`。
3. **权限与归属**：管理员独占计费策略、兑换码、人工裁决/调账、支付渠道/商品/导出；用户仅查自身流水、下单与订单，列表不暴露身份敏感字段。
4. **定时任务与后台循环**
   - 自动退款巡检：`30s` 总超时、单单 `5s`、退避 `2m..1h` 最多 `500/1000` 条；仅退还关联 `tasks` 为 `failed`/`cancelled`、无 `media_recovery_json` 与 `result_persistence_failed` 的卡死订单。
   - 日消费报表：`Asia/Shanghai` `23:59` 触发（默认配置化），租约 `"consumption-report:"+date`（TTL `10m`），每批 `200` 人。
   - 支付三循环（`payment/app_worker.go:10-56`）：每 `15s` 重试 `pending` 通知（上限 `20` 次）；每 `15s` 关过期单并查 `>30s` 的 `pending` 单；每 `30m` 检查并在 `Asia/Shanghai` `10:15` 后 T+1 对账。
5. **失败处理**：`CompletePaymentOrder` 以行锁 + `reference_key` 唯一索引防重放与篡改金额；`MarkPaymentOrderClosed` 在 `StockReserved` 为真时回退库存 `+1`。

### ❓ 待确认的假设
1. 生产时区配置化后（`policysettings` 注入默认 `Asia/Shanghai`），是否允许租户/环境切换其它结算时区。

### 🛠️ 明确改变与绿地重写结果
- **规则修复（已锁定）**：
  1. `"income"` 流水筛选补齐 `payment_topup` 与 `referral_commission`（连同既有 5 类共 7 类）；
  2. 统一超时门槛：`BillingReviewStaleAfter = 15m`（巡检告警）+ `AutoRefundRunningCutoff = 40m`（自动退款/管理核查，支持按能力配置）；
  3. 摘除日报 worker 对 `CleanupEmailLogs` 的跨界调用；
  4. 退款退避改落 Redis `SET EX` 淘汰单机 `FailureBackoff` map。
- **Slice 1 暂缓壳**：`yingce.payment/v1` 进程 RPC 适配（目前 `assembly/slice1.go` 注入 `noGateway{}`）与 `15s*20` 通知/关单轮询循环留待接入真实支付进程时激活。

---

## 三、Assets, Storage & Transcode（合并入 `capability/assets`）

**旧仓规模参考**：`assets`（53 文件 / 7,329 LOC）、`storage`（27 文件 / 3,800 LOC）、`transcode`（8 / 781 LOC）。

### ✅ 已验证的行为（默认沿用）

1. **边界条件**
   - `StorageOverLimitGracePeriod = 7*24h`、`StorageStatusCacheTTL = 15s`、`MaxUserStoredFileBytes = 1<<50`、`MaxStorageGrantBytes = 100_000<<30`、`MaxStorageGrantDays = 3650`（`storage/quota.go:13-19`）。
   - 分片上传：分片 `8MB` + `64KB` 容差、会话 TTL `90m`、单用户最多 `32` 个活跃分片会话（`handler/resource_upload_session.go:23-27`）；访问 URL 默认 TTL `4h`（`storage/settings.go:15`），签名窗口 `ttl/4`（`assets/access.go:187-194`），sealed descriptor 用 AES-256-GCM。
   - 批量删资产 `1..1000`（`assets/lifecycle.go:57-60`）；管理员删对象每次 `<= 100`；图片转码源上限 `32MB`；音视频探测 `ProbeTimeout = 20s`、`MaxDimension = 16384`、`RemoteHeadBytes = 8MB`、`RemoteReadTimeout = 60s`、`MaxMoovSize = 128MB`（`transcode/types.go:7-16`），纯 Go 解析 `moov`/`stsd` 仅对 `hvc1`/`hev1`/`mp4v` 转码 H.264/AAC faststart。
   - OSS 失败本地兜底：预算 `10GB`、最小磁盘剩余 `5GB`、`5m` 内失败 `3` 次熔断 `5m`（`assets/resource/generated_fallback.go:50-57`）。
2. **数据含义**
   - `MediaOrigin`：`direct | store | cleaned`（`cleaned` 禁带 `Sealed`，`assets/media_descriptor.go:10-36`）。
   - `OSSSettingForResource` 按 `StorageSettingID` -> `UserHistory` -> `System` 回退，存储位置不匹配时清空 `CDNBaseURL`（`assets/resource/oss.go:42-98`）。
   - 引用仲裁：事务统计跨消费域（`canvas`/`drama` 等通过 `RefChecker` 端口注入）引用，仅零引用写 outbox `resource_deletion_jobs`。
3. **定时任务与后台循环**：删除 Outbox（每 `15s` 抢 `32` 条、租约 `2m`、退避 `2^(min(attempts-1,8))*15s`）；本地转存 OSS（每 `30s` 拉 `10` 条、租约 `15m`、转存后留本地副本 `15m`）。
4. **失败处理**：**先删物理再删 DB**，物理删除失败保留 DB 记录并标 `failed` 待重试（`assets/resource/store_write.go:79-95`）。

### ❓ 待确认的假设
1. `StorageOverLimitGracePeriod`（7 天）到期后的读写精确放行列表（如仅阻断上传/生成，是否仍允许导出下载/清理删除）在对接前端提示时需复核。
2. 真实外部 ffmpeg 转码进程超时/缩略图并发预算在上线前需结合宿主机 CPU 规格校准。

### 🛠️ 明确改变与绿地重写结果
- **已改写完成/锁定**：
  1. 彻底不迁入 `MigrateLegacyStorage`；
  2. 消除 4 处进程内单机状态：`upload_reservations`、`chunk_upload_sessions`、Redis 滑窗熔断器、Redis/DB 配额缓存取代原进程内存 map；
  3. 强制修复 `storage_guard.go:54` 缺陷——只读保护绝不对 `route == ""` 或 `NoRoute` 代理豁免放行；
  4. 启动回填（尺寸/转码）必须持 Redis 分布式租约锁，禁止无锁全表扫描；
  5. 跨引用仲裁走 `api.RefChecker` 端口注入，禁止 `assets` 反向依赖 `canvas`/`drama`。
- **Slice 1 暂缓壳**：`probe` 远程 8MB head 拉取与实际转码驱动、`localfs.FreeBytes` 宿主机 `statfs` 采集留待后端全量接线补实。
