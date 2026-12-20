# 01 · storage / OSS 对象存储：admin/settings 缺口侦察

> 侦察方式：只读静态代码分析（不改代码、不跑构建/测试、不 git 操作、不打开网页）。
> 旧仓 `F:\Trae projects\open-ai-canvas`（功能来源，只读）；当前仓 `F:\Trae projects\bashArt-greenfield`。
> 排除：drama / ecommerce / workbench 消费业务包及电商后台配置页。
> 已有裁决（不得与本报告冲突）：`docs/design/gen2/storage-s3-construction-2026-12-18.md:4,6-15`（不新建 `capability/storage`、驱动放 `cmd/server/infra/`、凭证只走 env、`storage.setting.*`/`storage.system` 仍由 policysettings 提供 `{bucket, endpoint, cdn_base_url}`）；`docs/build/storage-s3-debt-ledger-2026-12-18.md:37-43`（不建 storage capability、不双 SDK、不在该轮加表）。

---

## 0. 结论摘要（先看）

1. **当前仓 storage/OSS 的“底座”已经大幅建成**：`backend/capability/assets` 已含 quota / ingest（分片上传）/ catalog（素材/文件夹/版本/表示）/ deletion（封条+删除 outbox）/ offload（本地→对象存储卸载 outbox）/ probe（纯 Go 媒体探测）/ access（AES-GCM 密封读描述符）/ store / surface/http；`cmd/server/infra/{storage,s3,localfs}.go` 提供 `local | s3(minio-go)` 两种驱动；已挂载 `/assets/*` 与 `/assets/admin/*`（`assembly/slice1.go:262-272,450-504`）；前端 `capabilities/assets`（含 `AssetAdminPort`）、`capabilities/policysettings`、admin `storage` 表单与 `resources` 列表已接真实端口。
2. **但相对旧仓的“后台存储服务页 + 存储资源页 + 用户容量运营 + 用户自带 OSS”，当前仍是“只做了 S3 兼容主链路的最小闭环”**，主要缺口集中在 5 块：
   - **A. 后台存储服务配置页**：旧页有 6 种存储模式（local / 阿里云 OSS / 腾讯云 COS / 七牛 Kodo / 火山 TOS / S3 兼容）、完整表单模型、连接测试（PUT→Range GET→DELETE + testedDigest）、脏状态离开拦截、保存回读校验；当前只有 policysettings 的 `{bucket, endpoint, cdn_base_url}` 三个字段（`policysettings/module.go:529-560`），无连接测试端点（前端 probe 禁用，债务 S-01），无 mode/provider/region/pathPrefix/runtime 策略/`allow_user_s3` 表单字段，无测试/回读/离开拦截。
   - **B. 后台存储资源管理**：后端已有 `/assets/admin/resources`、`/assets/admin/resources/stats`、`/assets/admin/resources/delete`（`handler.go:210-215`，另有 `deletions/retry`、`offload/drain`、`probe/backfill` 运维入口 `handler.go:193-208`），宿端消费方有旧 `admin_storage.go` 的 4 个端点；但**缺管理面文件预览/下载端点**（旧 `GET /admin/resources/:id/file`，`admin_storage.go:71`），**缺按用户/状态/provider 的筛选与用户信息 join、缺 provider 维度统计、缺 oldestPendingOffload/lastDeletionError 等运营信息、缺任务列表 GET**；前端列表无统计卡片（`storageStats` 适配器已实现但管理面端口映射未消费）、无筛选/分页 UI、批量删除 UI 禁用（S-05）。
   - **C. 每用户容量配额体系**：旧仓 `user_storage_grants` 是**多行可追溯账本**（来源 payment/admin、订单/商品、时长、起止、撤销人/原因、referenceKey 幂等、备注），配 `GET /resources/storage-grants`、`GET /admin/users/:id/storage`、`POST /admin/users/:id/storage-grants`、`POST /admin/storage-grants/:id/revoke`；当前 `user_storage_grants` 被简化成 **每用户一行绝对值 `granted_bytes`**（`migrations/00004_assets.sql:104-109`、`store/sql.go:130-132`），只有 `GET /assets/admin/quota?user_id=`（`handler.go:189-190,654-673`）和 `POST /assets/admin/grants`（`handler.go:191-192,676-703`），**无历史/到期/撤销/支付订单关联、无撤销端点、无账单域/支付域自动发放对接、无 7 天宽限期管理读面**（quota 读模型有 `OverLimit`/`GraceExpired`，见 `app/adapters/assets-capability-ports.ts:31-42`、`quota/quota.go:88-96`）。
   - **D. 用户自带 OSS（user-owned object storage）与存储位置版本化**：旧仓有 `UserOSSSetting`、`StorageLocation`（platform/user 两 scope、凭证密文、testedDigest/testedAt、每次修改生成新版本并被资源固定引用）、`/settings/oss` GET/PATCH/test 与 `/admin/settings/oss` GET/PATCH/test；当前**完全没有**：无 `/settings/oss*` 路由/表/服务，`policysettings.KeyAllowUserS3`（`policysettings/api/contract.go:90-91`）只有 policysettings 自身与测试引用，assets 未消费；account `storage-pane` 只是带禁用输入框、保存/测试按钮的外壳（`web/src/features/account/ui/panes/storage-pane.tsx:14-82`），`AccountPorts` 无 storage 方法（`features/account/model/ports.ts:19-39`），`settings-sections.ts:18,36` 有 `storage` 入口但未门控。
   - **E. 多供应商驱动矩阵**：旧 `internal/storage` 直连 6 家（阿里云 OSS 原生请求签名、腾讯 COS SDK、七牛 Kodo/S3、火山 TOS SigV4 专有 region/内网端点、AWS S3、CDN 签名/公网源站/强制下载头、错误分类 `Failure{Retryable,Code,Label}`）；当前只有 `local` 与 `s3`（minio-go）两驱动（`cmd/server/infra/storage.go:37-58`），另有 `storage.system` 配置与 env 双源漂移债务 S-03（`docs/build/storage-s3-debt-ledger-2026-12-18.md:28`）。
3. **建议路线**：**不新建 `capability/storage`**，沿用 `capability/assets` 扩子包/合同 + `cmd/server/infra` 扩驱动；P0 先把“后台可用闭环”补完（连接测试端点、存储配置体检、资源列表运营 UI、删除可用）；P1 重做 grants 账本迁移并接支付/`billing` 域；P2 再做用户自带 OSS + 多供应商（必须先裁决“凭证入 DB 加密”与 2026-12-18 “凭证只走 env”裁决的冲突）；P3 处理流式端口/真实 S3 联调/PG 活库验证等存量债务。

---

## 1. 旧页面功能与行为清单（file:line / 符号证据）

### 1.1 后台「存储服务」配置页 `web/src/pages/admin/settings/storage-settings-page.tsx`

| 功能/行为 | 证据（file:line / 符号） |
| --- | --- |
| 6 种存储模式：`local` 服务器本地、`aliyun` 阿里云 OSS、`tencent` 腾讯云 COS、`qiniu` 七牛云 Kodo、`volcengine` 火山引擎 TOS、`s3` S3 兼容（AWS/R2/B2/RustFS/自定义） | `storage-settings-page.tsx:34-41`（`STORAGE_MODES`） |
| 页面状态：`setting/loading/refreshing/saving/testing/testResult/testStale/dirty/draftMode/loadError/saveError`，`requestVersionRef` 防竞态，`navigationConfirmOpenRef` 防重复弹窗 | `storage-settings-page.tsx:43-60` |
| 加载：`getAdminOSSSetting()`；`isAdminOSSSetting` 校验响应形状；`testedAt/testedDigest` 恢复“已测通”徽标；重新读取时提示「已重新读取当前平台存储配置」 | `storage-settings-page.tsx:62-91` |
| 表单与服务器值同步：`formValues(setting)` 回填并同步 `draftMode` | `storage-settings-page.tsx:100-105`、`storage-settings-model.ts:307-322` |
| 脏状态离开保护：`useBlocker(dirty && !saving)` + `beforeunload` + `modal.confirm("放弃存储服务调整？")`（放弃并离开 / 继续编辑，焦点回退） | `storage-settings-page.tsx:107-144` |
| 重置草稿 `resetDraft`：回填服务器值、清校验、恢复 testResult | `storage-settings-page.tsx:146-154` |
| 切换模式 `requestModeChange/applyMode`：保留公共字段、清不相关字段、标脏、`setTestStale(true)` | `storage-settings-page.tsx:157-193` |
| 一键把 `brandSlug` 填入 `pathPrefix`（`useBrandPathPrefix`） | `storage-settings-page.tsx:195-202` |
| 保存：`updateAdminOSSSetting(expected)`，用 `storageResponseMatches(setting, expected)` 校验服务端回读与提交一致；失败不自动重试、提示重新读取；成功刷新 `setting/dirty/testResult` 并提示「平台存储配置已保存」 | `storage-settings-page.tsx:204-228`、`storage-settings-model.ts:221-248` |
| 保存前校验：`form.validateFields()` + `validateStorageDraft(values, setting)` | `storage-settings-page.tsx:230-248`、`storage-settings-model.ts:188-215` |
| 连接测试：`testAdminOSSConnection(connectionInput(values))`；先跑同一套草稿校验；`local` 模式直接返回；结果写 `testResult` 并清 `testStale`，成功/失败 toast | `storage-settings-page.tsx:250-278`、`storage-settings-model.ts:279-295` |
| 表单模型：草稿类型 `OSSFormValues/StorageMode/StoragePayload`、归一化 `normalizeStoragePayload`（敏感字段掩码占位、未改密钥不回传/沿用旧值）、`hasStorageChanges`、`connectionInput`、`isAdminOSSSetting` | `storage-settings-model.ts:12-30,31-34,67-123,221-248,279-295,307-338` |
| 页面 UI 分区：加载骨架 / 加载失败重试 / 配置卡片（模式、接入参数、CDN、路径前缀、单次上传/代理超时/读 URL TTL 等运行策略、`allowUserS3` 用户自带 S3 开关、品牌前缀按钮、测试/重置/保存动作条） | `storage-settings-page.tsx:280-300,300-368,380-400,457-559`（grep 命中：`AdminPageFrame`、`Form`、`Switch`、`storage-settings-model.ts` 中 runtime 字段） |

> 说明：旧页 runtime 策略字段（`forceProxy`、`proxyTimeoutSeconds`、`providerAccessUrlTtlSeconds`、`transferTimeoutSeconds`、`accessUrlTtlSeconds`、`maxBufferedUploadMb`、`errorBodyLimitKb`、`allowUserS3` 等）在 `storage-settings-model.ts:12-30` 的 `OSSFormValues` 中定义，用于 `Settings.Runtime` 下发（旧 `backend/internal/storage/settings.go:18-51`）。

### 1.2 后台「存储资源」面板 `web/src/pages/admin/components/storage-resources-panel.tsx`

| 功能/行为 | 证据 |
| --- | --- |
| 资源页数据依赖：`listAdminResources / getAdminStorageStats / deleteAdminResources / fetchAdminResourceBlob / adminResourceFileUrl`；`AdminResourcePage / AdminStorageStats / DeleteAdminResourcesResult` 类型来自 `services/api/admin-storage.ts` | `storage-resources-panel.tsx:4-12`、`services/api/admin-storage.ts:9-114` |
| 默认筛选：`keyword/status/provider/bucket`，分页 `page=1, pageSize=20`；资源 kinds 选项 `image/video/audio/file` | `storage-resources-panel.tsx:22-24` |
| 状态：`page/loading/stats/filters/selected/deletePreview/preview/offload/deletionJobs` 等 | `storage-resources-panel.tsx:43-78` |
| 列表加载 `load`（带筛选、分页、竞态保护）与统计加载 `loadStats` | `storage-resources-panel.tsx:140-180`、`115-129` |
| 选择：`toggleSelect/toggleSelectPage/clearSelection` 与 `canDelete`（被封存/被引用/本地待卸载等不可删判定） | `storage-resources-panel.tsx:177-188,466-480` |
| 预览/下载：`fetchDownloadBlob` → `fetchAdminResourceBlob`（带鉴权 fetch 成 Blob 并生成 objectURL）；`adminResourceFileUrl` 供 `<img>/<video>` 直链；`ResourcePreview` 弹窗 | `storage-resources-panel.tsx:201-223,316-324`、`services/api/admin-storage.ts:92-110` |
| 批量删除：`deleteAdminResources({ids, force})` → `AdminDeleteResourcesResult{deleted, failed, referenced, blocked}`；清理选择、刷新列表与统计 | `storage-resources-panel.tsx:224-248` |
| 删除受阻明细：`DeleteBlockedSummary`（被引用 blocked 原因展示） | `storage-resources-panel.tsx:282-315` |
| 运营告警条：offload 待处理/失败提示、删除任务失败提示（只读展示） | `storage-resources-panel.tsx:405-430` |
| 分页条（上一页/下一页/总数） | `storage-resources-panel.tsx:431-444` |
| 删除确认弹窗（含 force 语义） | `storage-resources-panel.tsx:445-465` |

### 1.3 后台用户详情「用户存储」面板 `web/src/pages/admin/components/admin-user-storage-panel.tsx`

| 功能/行为 | 证据 |
| --- | --- |
| 默认容量策略常量 `DEFAULT_STORAGE_POLICY`（基础容量/单文件上限/24h 上传预算等，具体字段来自后端 `storageLimits`） | `admin-user-storage-panel.tsx:18-27` |
| 加载：`getAdminUserStorage(userId)` 返回 `{usage, grants, limits, allowUserS3}`；同时 `getStorageLimits()` | `admin-user-storage-panel.tsx:35-42`、`services/api/storage-grants.ts:23-33` |
| 授予扩容：表单选择容量/时长/备注 → `grantAdminUserStorage(userId, payload)`；撤销：`revokeAdminUserStorageGrant(grantId, {reason})` | `admin-user-storage-panel.tsx:70-86`、`:171-180` |
| 用量条与指标：used/granted/available/base、超限与宽限期提示（7 天） | `admin-user-storage-panel.tsx:88-112` |
| 扩容记录表 `UserStorageGrantsPanel`：来源（payment/admin）、订单/商品、容量、起止/到期、撤销人/原因、状态 | `admin-user-storage-panel.tsx:120-137`、`services/api/storage-grants.ts:9-18` |

### 1.4 用户侧设置页「我的 OSS 存储」 `web/src/components/layout/user-oss-settings-form.tsx`（经 `pages/settings/index.tsx:8` 挂载）

| 功能/行为 | 证据 |
| --- | --- |
| 模式集合同后台 6 种（local 不允许用户选；aliyun/tencent/qiniu/volcengine/s3） | `user-oss-settings-form.tsx:16-18` |
| 返回形状 `PublicOSSSetting`（含 `allowUserS3/mode/provider/...`，密钥掩码） | `user-oss-settings-form.tsx:20-27` |
| 加载 `getUserOSSSetting()` 回填；保存 `updateUserOSSSetting(payload)` 并校验响应匹配（未改密钥沿用旧值） | `user-oss-settings-form.tsx:44-70` |
| 校验：`s3` 模式必须平台 `allowUserS3` 才允许启用与测试 | `user-oss-settings-form.tsx:72-91` |
| 连接测试：`testUserOSSConnection(values)`（不落库，直接真实读写自检） | `user-oss-settings-form.tsx:93-111` |
| 渲染：模式选择 + 各供应商参数引导，`disabled` 依据 `modeAllowed`；`s3` 提示需管理员开启平台开关 | `user-oss-settings-form.tsx:168-183,203-216` |

### 1.5 前端 services（旧 API 客户端）

| 文件 | 行为 |
| --- | --- |
| `web/src/services/api/admin-storage.ts` | `normalizeAdminResource(:9-24)`、`normalizeAdminResourcePage(:27-37)`、`normalizeAdminStorageStats(:39-78)`、`listAdminResources(:80-82)`、`getAdminStorageStats(:84-86)`、`deleteAdminResources(:88-90)`、`adminResourceFileUrl(:92-94)`、`fetchAdminResourceBlob(:96-110)`、`getStorageLimits(:112-114)` |
| `web/src/services/api/storage-grants.ts` | `AdminUserStorage`、`AdminStorageGrantRequest`、`RevokeStorageGrantRequest` 类型（`:9-18`）；`getAdminUserStorage(:23-25)`、`grantAdminUserStorage(:27-29)`、`revokeAdminUserStorageGrant(:31-33)` |
| `web/src/services/api/resources.ts` | `fetchResourceBlob`（带鉴权 Blob 拉取，`:306-313`）、`waitForResourceReady` 轮询（`:315-337`）、`StorageUsage/ResourceItem` 类型（`:339-358`）、上传/导入资源（`:359-390`）、`ark` 绑定同步结果（`:129-139`）、`adminResourceFileUrl` 旧引用（`:395-405`） |
| `web/src/services/api/auth.ts` | `getAdminOSSSetting / updateAdminOSSSetting / testAdminOSSConnection / getUserOSSSetting / updateUserOSSSetting / testUserOSSConnection`（grep 命中于 auth.ts 的 `AdminOSS/oss/storage` 段） |

---

## 2. 旧后端 HTTP 端点 / 服务 / 表

### 2.1 HTTP 端点

| 方法与路径 | handler 位置 | service / 行为 |
| --- | --- | --- |
| `GET /api/admin/settings/oss` | `internal/handler/admin_setting_routes.go:16-28` | `svc.AdminOSSSetting(user)` → `{setting: PublicOSSSetting}`（密钥掩码、`testedAt/testedDigest`、runtime 策略、`allowUserS3`） |
| `PATCH /api/admin/settings/oss` | `admin_setting_routes.go:29-47` | `svc.UpdateOSSSetting(user, req)`；body 上限 64KB；返回 `{setting}` |
| `POST /api/admin/settings/oss/test` | `admin_setting_routes.go:48-69` | `svc.TestAdminOSSSetting(user, req)`；限流 `admin-storage-test:<uid>` 6 次/分钟 |
| `PATCH /api/admin/settings/oss`（同文件上方）| 同上 | 保存后 `StorageLocation` 版本更新 / `testedDigest` 失效（`app/storage_location.go` 的 upsert 路径） |
| `GET /api/settings/oss` | `user_data.go:123-135` | `svc.UserOSSSetting(user)` |
| `PATCH /api/settings/oss` | `user_data.go:136-154` | `svc.UpdateUserOSSSetting(user, req)`；读 `platform.AllowUserS3` 校验 |
| `POST /api/settings/oss/test` | `user_data.go:155-176` | `svc.TestUserOSSSetting(user, req)`；限流 `user-storage-test:<uid>` 6 次/分钟；`s3` 需平台允许 |
| `GET /api/resources/storage-usage` | `user_data.go:195-207` | `svc.AccountFileStorageUsage(user.ID)` |
| `GET /api/resources/storage-grants` | `storage_grants.go:12-24` | `svc.UserStorageGrants(user)`（当前有效+历史扩容记录） |
| `GET /api/resources` | `user_data.go:177-194` | `svc.Resources(user.ID, pageSize)` 用户资源列表 |
| `POST /api/resources/access` | `user_data.go:21-39` | 资源访问签名/投递（内部走 `app/resource_access.go`） |
| `GET /api/resources/:id/file` | `user_data.go:299-308` | `resourceFileHandler` 文件流（支持 Range/下载头） |
| `GET/HEAD /api/public/resources/:id/file[/:filename]` | `user_data.go:309-314` | 公开资源文件流 |
| `POST /api/resources`、`POST /api/resources/import`、`GET /api/resources/:id` | `user_data.go:225,257,286` | 资源登记/导入/详情 |
| `POST /api/resources/uploads` | `resource_upload_session.go:133` | 创建分片上传会话 |
| `PUT /api/resources/uploads/:id/chunks/:index` | `resource_upload_session.go:201` | 上传分片 |
| `POST /api/resources/uploads/:id/complete` | `resource_upload_session.go:253` | 合并并登记资源 |
| `GET /api/admin/resources` | `admin_storage.go:45-70` | `svc.AdminResourcePage(actor, query)`（keyword/status/provider/user/kind/分页/排序） |
| `GET /api/admin/storage/stats` | `admin_storage.go:31-44` | `svc.AdminStorageStats(actor)` |
| `POST /api/admin/resources/delete` | `admin_storage.go:12-30` | `svc.DeleteAdminResources(actor, req)`（批量删除仲裁） |
| `GET /api/admin/resources/:id/file` | `admin_storage.go:71-…` | `svc.PrepareResourceDeliveryAsAdmin(actor, id, options, range)`（后台预览/下载） |
| `GET /api/admin/users/:id/storage` | `storage_grants.go:25-37` | `svc.AdminUserStorage(actor, id)`（用量+扩容记录+限额+allowUserS3） |
| `POST /api/admin/users/:id/storage-grants` | `storage_grants.go:38-56` | `svc.AdminGrantUserStorage(actor, id, req)` |
| `POST /api/admin/storage-grants/:id/revoke` | `storage_grants.go:57-…` | `svc.AdminRevokeUserStorageGrant(actor, grantID, req)` |

路由注册：`handler/api.go:29` 调 `RegisterAdminStorageRoutes`，`api.go:65` 调 `RegisterStorageGrantRoutes`。

### 2.2 旧 service / storage 包

| 模块 | 关键符号与行为 | 证据 |
| --- | --- | --- |
| `internal/app/settings.go` | `AdminOSSSetting(:87)`、`UserOSSSetting(:167)`、`UpdateUserOSSSetting(:186)`、`UpdateOSSSetting`（读平台配置、屏蔽密钥、允许用户 S3 开关） | `app/settings.go:87,167,186` |
| `internal/app/storage_location.go` | `TestAdminOSSSetting(:32)`、`TestUserOSSSetting(:43)`、`testOSSSetting(:61)`：同一 actor/scope 并发锁 + `verifyOSSConnection`（PUT→读取校验→DELETE 临时 key，CDN 不参与）→ `upsertStorageLocation` 记录 `TestedDigest/TestedAt` | `app/storage_location.go:32-110` |
| `internal/app/storage_capacity.go` | `UserStorageGrants(:189)`、`AdminUserStorage(:201)`、`AdminGrantUserStorage(:220)`、`AdminRevokeUserStorageGrant(:251)`；账号容量=全局基础容量+未撤销未过期 grants 之和（见模型注释） | `app/storage_capacity.go:189-251`、`model/models_storage.go:12-13` |
| `internal/app/admin_storage.go` | `AdminResourcePage(:60)`、`AdminStorageStats(:99)`、`PrepareResourceDeliveryAsAdmin(:137)` | `app/admin_storage.go:60,99,137` |
| `internal/app/admin_storage_delete.go` | `DeleteAdminResources(:35)`：引用占用/物理删除失败的分类仲裁 | `app/admin_storage_delete.go:35` |
| `internal/app/resource_access.go` | `PrepareResourceDelivery(:90)`：按资源存储位置（local/用户 OSS/平台 OSS/CDN）选择投递方式 | `app/resource_access.go:90` |
| `internal/storage/settings.go` | `Settings/Credentials/RuntimePolicy`、`NormalizeSettings`（多 provider 默认值、Runtime TTL/缓冲上限等） | `storage/settings.go:8-110` |
| `internal/storage/objects.go` | 多供应商对象读写/删/签名：`PutOSSObject/PutAliyunOSSObject/PutCOSObject/PutQiniuObject`、`GetOSSObjectRange/GetAliyunOSSObjectRange/GetCOSObjectRange/GetQiniuObjectRange/getCDNObjectRange`、`SignedOSSObjectURL/SignedAliyunOSSObjectURL/SignedCOSObjectURL/SignedQiniuObjectURL/SignedOriginObject*`、`PublicCDNObjectDownloadURL` | `storage/objects.go:53-…,101,121,168,189,213,256,268,306,350,371,400,417,443,481,721-758` |
| `internal/storage/s3.go` | `NewS3Client`、`PutS3Object`、`GetS3ObjectRange`、`SignedS3ObjectURL`、`DeleteS3Object`、`ValidateStorageEndpoint` | `storage/s3.go:24-190` |
| `internal/storage/volcengine.go` | TOS region/endpoint 归一化、`ValidateVolcengineTOSLocation`、S3 协议适配 | `storage/volcengine.go:39-138` |
| `internal/storage/delivery.go` | `CDNEnabled`、`SignCDNURL`、`PublicOrigin`、`DeliveryRevision` | `storage/delivery.go:12-47` |
| `internal/storage/errors.go` | `HTTPStatusError`、`Failure{Retryable,Code,Label,...}`、`ClassifyError`（供 offload/删除任务重试分类） | `storage/errors.go:21-183` |
| `internal/assets` | `access/types.go`（AccessPurpose/ResourceVariant/DeliveryMode/AccessOptions/ResourceAccess/ResourceDelivery）、`access/access.go`（投递决策）、`urls.go`（FileURL/IsFileURL/IDFromFileURL/ResourceID）、`references.go`（文档资源引用扫描/校验）、`content_type.go` | `internal/assets/access/types.go:10-64`、`urls.go:5-38`、`references.go:12-91` |

### 2.3 旧数据表（GORM 模型）

| 表 | 模型位置 | 关键列 |
| --- | --- | --- |
| `resources` | `internal/model/models_project.go:31-65` | id/user_id/kind/status/provider/endpoint/bucket/storage_setting_id/object_key/public_url/mime_type/size/width/height/duration_ms/etag/playback_*/thumbnail_*/upload_key/error/created_at/updated_at |
| `resource_deletion_jobs` | `models_project.go:70-87` | 冻结 provider/endpoint/bucket/storage_setting_id/object_key、status/attempts/last_error/next_attempt_at/lease_* |
| `resource_offload_jobs` | `models_resource_offload.go:20` | 本地→对象存储卸载任务 |
| `upload_reservations` | `model/upload_reservation.go:7` | 上传预留 |
| `user_storage_states` | `model/models_storage.go:38-42` | `over_limit_since`（7 天宽限期起点） |
| `user_storage_grants` | `models_storage.go:14-34` | id/user_id/source(payment/admin)/payment_order_id/product_id/product_name/bytes/duration_days/starts_at/expires_at/revoked_at/revoked_by/revoke_reason/reference_key(unique)/note/created_by/created_at |
| `user_oss_settings` | `model/models_platform.go:122` | 用户级 OSS 配置（凭证密文、path_prefix、provider 等） |
| `storage_locations` | `models_platform.go:133` | scope(platform/user)/owner_user_id、版本化配置快照、`tested_digest/tested_at`、密钥密文 |
| `system_settings` | `models_platform.go:21-26` | `key/value_json/updated_by`（平台 OSS 与其它系统设置共用） |

---

## 3. 当前实现状态逐项对照（已实现 / 半实现 / 缺失）

| # | 能力项 | 当前状态 | 证据（当前仓） |
| --- | --- | --- | --- |
| 3.1 | 平台对象存储配置 **读取/保存**（policysettings `storage.system`，`{bucket, endpoint?, cdn_base_url?}` 严格校验） | **已实现（形态缩水）**：`GET/PUT /admin/settings/{key}` 通用 policysettings 端点；`storage.system` 为内置 `kind=storage` 键；`assembly` 的 `systemLookup`/`storageSettingByKey` 解码给 assets 签字面用 | `policysettings/module.go:30-38,102-110,529-560`；`policysettings/api/contract.go:57-77`；`assembly/slice1.go:1032-1066`；`assembly/slice1.go:209-210` |
| 3.2 | 配置形状覆盖旧页字段（mode/provider/region/accessKey/secretKey/pathPrefix/cdnBaseUrl/allowUserS3/runtime 策略） | **缺失**：只保留 bucket/endpoint/cdn_base_url；**凭证不入库**（裁决走 env）；`allow_user_s3` 是独立 bool 键（`KeyAllowUserS3`），但与 storage.system 无联动，也无消费方 | `policysettings/module.go:529-560`；`policysettings/api/contract.go:90-91`；`assembly/slice1.go:11-51`（Deps 只注入 s2+affiliate 等 key） |
| 3.3 | 平台存储**连接测试**（PUT→Range GET→DELETE 自检 + testedDigest/timestamp） | **缺失**：无任何 `/storage/test` 或 `/assets/admin/storage/test` 端点；`S3Store` 首次 IO 才暴露错误；前端 probe 按钮 `disabled: true` | `docs/build/storage-s3-debt-ledger-2026-12-18.md:26`（S-01）；`web/src/features/admin/model/configs/registry.ts:587-601`（`probe` 601 行 disabled）；`cmd/server/infra/s3.go`（无 verify 入口） |
| 3.4 | 存储驱动：`local` 与 `s3`（minio-go，Put/Delete/Join/Read/ReadHead，有界 ReadHead） | **已实现**（有 httptest 假端点单测） | `cmd/server/infra/storage.go:28-58`；`cmd/server/infra/s3.go`；`docs/build/storage-s3-debt-ledger-2026-12-18.md:15` |
| 3.5 | 存储驱动：阿里云 OSS / 腾讯 COS / 七牛 Kodo 原生协议、CDN 签名、公网源站、强制下载、火山 TOS 专有 region/内网端点 | **缺失**（当前仅 S3 兼容 + local；能否用 S3 兼容端点覆盖腾讯/七牛/火山需逐一实测，标注：**不确定/待确认**；阿里云 OSS 无原生 S3 协议） | `cmd/server/infra/storage.go:46-57`（仅 `local|s3`）；对照旧 `internal/storage/objects.go:53-758` |
| 3.6 | `storage.setting.*` / `storage.system` 与驱动 env 双源配置一致性 | **半实现/缺失**：两源未交叉校验（已登记 S-03） | `docs/build/storage-s3-debt-ledger-2026-12-18.md:28`；`assembly/slice1.go:1032-1066` vs `cmd/server/infra/config.go` |
| 3.7 | 上传：预留/分片/合并/直传登记/取消 + 配额与日预算预留 | **已实现**（能力包 `quota/ingest` + `/assets/uploads/{reserve,chunk,complete}`、`/assets/register`、`DELETE /assets/uploads/{uploadKey}`；`_test` 覆盖） | `capability/assets/api/contract.go:33-140`（`ResourceManager/ResourceReader/QuotaChecker` 合同）；`api/deps.go:20-182`（`Objects/KV/Reservations/Store` 端口）；`surface/http/handler.go:126-172`（caller 路由表）、`312-455`（upload handlers）；`assembly/assets_http_test.go` |
| 3.8 | 资源访问：密封读描述符 / `GET /assets/resolve?resource_id=&mode=file` / `?d=` 回读 / `access` TTL | **半实现**：只有 `file` 模式（`mode=playback` 被判非法）；无旧仓的 Range 流式直出 `/resources/:id/file`（由消费端 `ReadResource` 整包读字节）；无 CDN 签名/公网源站/强制下载头 | `capability/assets/module.go:411-434`（`ResolveURL/DecodeReadToken`）；`capability/assets/access/`（密封/验签/策略）；`surface/http/handler.go:280-310`（resolve）；`assembly/assets_http_test.go:790-791`（`mode=playback` 断言报错）；`module.go:282-310`（`ReadResource` 返回 `[]byte`） |
| 3.9 | 后台资源管理（列表/统计/批量删除）后端 | **已实现（能力子集）**：`GET /assets/admin/resources`、`GET /assets/admin/resources/stats`、`POST /assets/admin/resources/delete`（`AdminResources` 契约）；`store` 有 `ListResourcesAdmin/AdminStorageStats/ResourceByID` 等；SQLite 实测，PG 活库未测（S-04） | `surface/http/handler.go:210-215,709-785`；`capability/assets/api/contract.go:142-190`（`AdminResources/AdminResourceFilter/AdminResourcePage/AdminStorageStats`）；`capability/assets/store/`（`store.go`、`sql.go:27-39`）；`store/admin_resources_sqlite_test.go`；`docs/build/storage-s3-debt-ledger-2026-12-18.md:29` |
| 3.10 | 后台资源筛选/统计维度对齐旧仓（keyword/status/provider/user 名称、按 provider 聚合、待卸载最早时间、最后删除错误、ready/uploading 计数） | **半实现/缺失**：`AdminResources` 只支持 `keyword OR user_id OR kind OR storage_location OR ingest_mode` + limit/offset；统计只含 totalCount/totalBytes/byKind/byStorageLocation/pendingOffloadJobs/failedDeletionJobs；无 provider 维度、无用户邮箱/名称 join、无 oldestPendingOffloadAt/lastDeletionError、无 uploading 分类 | `capability/assets/api/contract.go:156-190`；`store/store.go`（Admin* 读面）与 `store/sql.go:27-39` |
| 3.11 | 后台资源**文件预览/下载** | **缺失**：无 `/assets/admin/resources/{id}/file` 或等效端点；`ReadResource` 仅按 owner 读（管理员读他人资源会被拒） | `surface/http/handler.go:126-219`（路由面无 admin file）；`module.go:282-310`（`ReadResource` 查 `user_id = caller`）；对照旧 `handler/admin_storage.go:71`、`app/admin_storage.go:137` |
| 3.12 | 资源删除：封条 + 引用账本 + 删除 outbox（lease/重试）+ 失败计数 | **已实现** | `migrations/00044_assets.sql:1-20`；`capability/assets/deletion/`；`store/sql.go:39,91,176-205`；`surface/http/handler.go:160-168`（`DELETE /assets/resources/{id}`）、`754-785`（admin 批量删除）；`docs/build/storage-s3-debt-ledger-2026-12-18.md:16` |
| 3.13 | 本地→对象存储 offload 任务（outbox/租约/probe 候选/回退预算） | **已实现**（后端）；后台运维入口：`POST /assets/admin/offload/drain`、`POST /assets/admin/deletions/retry`、`POST /assets/admin/probe/backfill`（`handler.go:193-208`），无任务列表 GET | `capability/assets/offload/`；`store/sql.go:37-38,150-176,207-213`；`migrations/00004_assets.sql:52-68`、`00010_assets.sql:1-30` |
| 3.14 | Probe（纯 Go 媒体探测、持久化 `container/video_codec/audio_codec/width/height/duration_ms/fast_start/needs_transcode/probed_at/probe_error`） | **已实现**（远端对象经 `Objects.ReadHead` 有界探测） | `capability/assets/probe/`（Probe/BackfillProbe）；`migrations/00010_assets.sql:11-22`；`assembly/slice1.go:465-478` |
| 3.15 | 配额读模型（used/granted/reserved/daily/overLimit/graceExpired） | **已实现**（后端 `GET /assets/quota`；前端 `AssetQuotaPort.status`；但账号设置页未接） | `capability/assets/quota/quota.go:66-213`（`New/Status/CanWrite/Reserve/Release`）、`module.go:435-446`（`Status`）；`store/sql.go:101-128`；`web/src/capabilities/assets/adapter.ts:252-256`（`status`）；`app/adapters/assets-capability-ports.ts:59-63` |
| 3.16 | 每用户容量扩容账本（多行、来源、时长/到期、撤销、付款单幂等、备注） | **缺失（被单行绝对值替代）**：`user_storage_grants(user_id PK, granted_bytes)` `upsertGrantSQL` 为绝对值覆盖；无 expiry/source/revoke/history | `migrations/00004_assets.sql:104-109`；`store/sql.go:130-132`；`capability/assets/module.go:448-470`（`GrantStorage(ctx, userID, grantedBytes)` 仅设置 granted_bytes）、`api/contract.go:108`；对照旧 `model/models_storage.go:14-34` |
| 3.17 | 后台用户存储面板 API（`GET /admin/users/:id/storage`、授予、撤销） | **半实现/缺失**：有 `GET /assets/admin/quota?user_id=`（含 granted/overLimit）+ `POST /assets/admin/grants`（绝对值 `{user_id, granted_bytes}`）；**无撤销、无历史列表、无 7 天宽限期/限额读模型**（旧 `AdminUserStorage` 返回 usage+grants+limits+allowUserS3） | `surface/http/handler.go:189-192,654-703`；`capability/assets/api/contract.go:108`；对照旧 `handler/storage_grants.go:25-71`、`app/storage_capacity.go:189-251` |
| 3.18 | 支付/计费域自动发放/回收容量 | **缺失/待确认**：当前仓 `billing`/`payment` 是否已有“存储容量商品→调 assets.GrantStorage”的编排未见代码证据；需结合 04-billing-payment 报告确认 | 本域仅见 `capability/assets/module.go:448` 的单点授予；`assembly/slice1.go:450-504` 未向 billing/payment 注入 assets 端口 |
| 3.19 | 用户自带 OSS（`/settings/oss` GET/PATCH/test、`user_oss_settings`、`allow_user_s3` 实际门控、凭证加密） | **缺失**：无路由/表/服务/前端接线；`KeyAllowUserS3` 只存在于 policysettings 与测试；`settings-sections.ts:18,36` 有 `storage` 设置入口但未门控、无端口 | `policysettings/api/contract.go:90-91`；`web/src/features/account/model/settings-sections.ts:18,36,41-45`；`web/src/features/account/ui/panes/storage-pane.tsx:14-82`；`features/account/model/ports.ts:19-39`；`app/adapters/account-capability-ports.ts:15-32` |
| 3.20 | 存储位置版本化（`storage_locations`，资源固定引用创建时存储与密钥） | **缺失**：当前资源表无 provider/bucket/endpoint/storage_setting_id 列（`resources` 仅 `object_key/storage_location/ingest_mode/stored_bytes/...`），`storage.setting.*` 只按 id 查当前值 | `migrations/00004_assets.sql:6-21`、`00010_assets.sql:11-23`；`assembly/slice1.go:1025-1058` |
| 3.21 | 资源媒体事实持久化（mime/size/width/height/duration/etag/public_url/status/error） | **半实现**：`resources` 有 `stored_bytes/width/height/duration_ms/playback_*/thumbnail_status`，但**无 mime_type、size（原始字节）、`provider/bucket/endpoint`、`public_url`、资源 state（uploading/ready/failed）**；mime/尺寸的完整媒体事实在 `probe` 结果里（`api.ProbeInfo`），是否已由 catalog/representation 侧承载需按调用方核实（标注：**部分待确认**） | `migrations/00004_assets.sql:6-21`、`00010_assets.sql:11-23`；`store/sql.go:6-14`（`resourceColumns`）；`api/contract.go:191-226`（`Resource` 字段缺少 mime/size） |
| 3.22 | 资源访问签名面：`?d=` 密封 token 之外，旧仓 `/resources/:id/file` 流式投递 / `Range` | **半实现**：当前 `ResolveURL` 返回带 `?d=` 的 URL（客户端再经 `ReadResource` 读整包），无 HTTP Range 流式端点 | `surface/http/handler.go:280-310`；`module.go:282-310,411-434`；`assembly/slice1.go:465-478` |
| 3.23 | 迁移与表：assets 域 5 张表 + `system_settings`；`storage.system` 由 policysettings 表承载 | **已实现**（无 storage 独立表；`user_storage_grants` 单行） | `migrations/00004_assets.sql`、`00008_assets.sql`、`00010_assets.sql`、`00044_assets.sql`；`migrations/00002_policysettings.sql` |
| 3.24 | 装配/路由：`/assets/`（guard 包裹）+ `/assets/admin/`（admin 鉴权，跳过写 guard）；`storage.system`/`storage.setting.*` 经 policysettings → assets `Deps` | **已实现** | `assembly/slice1.go:262-272,450-504,1032-1066` |
| 3.25 | 前端 admin 存储表单（`storage` 配置对象） | **半实现**：只渲染 3 个字段：`bucket`（必填）、`endpoint`、`cdn_base_url`（`registry.ts:112-117` STORAGE fields，entry `587-601`）；保存可用（`savePolicySetting`，带 revision），**probe 禁用**（`registry.ts:601`）、无 mode/provider/region/凭证/路径前缀/运行策略/allow_user_s3/品牌前缀；无脏状态离开确认/重置/回读一致性校验/testedDigest | `web/src/features/admin/model/configs/registry.ts:112-117,587-601`；`web/src/capabilities/policysettings/contracts.ts:5-35`、`adapter.ts:142-180`；`features/admin/ui/config-form.tsx:103-193`；`app/adapters/admin-capability-ports.ts:85-130` |
| 3.26 | 前端 admin 资源列表（`resources` 配置对象） | **半实现**：只读 `listStorageResources` → 表格 7 列（id/user_id/kind/storage_location/ingest_mode/stored_bytes/object_key，`registry.ts:712-725`），无统计卡片（`capabilities/assets/adapter.ts:372-379` 的 `storageStats` 已实现但 `admin-capability-ports.ts` 未映射）、无筛选/分页/排序/预览/下载/勾选；`deleteStorageResources` 已映射（`admin-capability-ports.ts:117-129`）但动作 `disabled: true`（`registry.ts:725`） | `registry.ts:712-725`；`features/admin/ui/config-list.tsx:14-112`；`app/adapters/admin-capability-ports.ts:117-129`；`capabilities/assets/adapter.ts:367-390`；`docs/build/storage-s3-debt-ledger-2026-12-18.md:30`（S-05） |
| 3.27 | 前端 account 设置页「存储」 | **缺失（外壳）**：`settings-sections.ts:18,36` 注册 `storage`；`storage-pane.tsx:14-82` 渲染 endpoint/bucket/region/prefix/accessKey/secretKey 输入框（禁用）+ 保存按钮与「未接线」提示；`AccountPorts` 无 storage 方法，`createUnavailableAccountPorts` 无 storage 回退 | `features/account/ui/panes/storage-pane.tsx:14-82`；`features/account/model/settings-sections.ts:10-45`；`features/account/model/ports.ts:19-39`；`features/account/api/unavailable.ts:22-52` |
| 3.28 | 前端 `capabilities/assets` 管理面端口/适配器 | **半实现**：`AssetAdminPort` 声明 listResources/storageStats/deleteResources（`ports.ts:100-111`），`adapter.ts:367-390` 已实现、`index.ts` 组合导出（`adapter.ts:422-424`）；缺 grants 读写、连接测试、admin file 预览、用户存储详情等端口 | `web/src/capabilities/assets/ports.ts:100-111`；`capabilities/assets/adapter.ts:367-390,422-424`；`capabilities/assets/index.ts` |
| 3.29 | 前端 `features/admin` 端口注入与数据加载 | **已实现（基础设施）**：`AdminPorts` 接口 + `useAdminConfigData`（支持 `getPolicySetting` 记录、`port` 方法列表）+ `ConfigForm`（保存）/`ConfigList`（未接通空态、意图动作）+ `unavailable-ports` 回退；`createAdminCapabilityPorts`（`admin-capability-ports.ts:85-130`）已映射 `getPolicySetting/savePolicySetting/listStorageResources/deleteStorageResources` | `features/admin/hooks/use-admin-data.ts:37-59`；`features/admin/ui/config-form.tsx:103-193`；`features/admin/ui/config-list.tsx:24-113`；`app/adapters/unavailable-ports.ts`；`app/adapters/admin-capability-ports.ts:85-130` |

---

## 4. 缺口明细：Go 缺失包 / 子包 / 合同 / 迁移 / 装配

> 路径纪律（按 gen2 与 2026-12-18 裁决）：**不新建 `capability/storage`**；后端缺口落在 `backend/capability/assets/<子包>` 与 `cmd/server/infra/`；HTTP 挂载在 `capability/assets/surface/http`；跨域只走 `api/`；schema 只动 `backend/migrations/` 且用 assets 域编号（下一条 `0005x_assets.sql`）。

### 4.1 `capability/assets/api`（合同扩面）

| 缺口 | 建议 |
| --- | --- |
| 管理面读模型字段不足（无 provider 维度、无 oldestPendingOffloadAt/lastDeletionError、无 uploading 状态、无用户展示名） | 扩 `AdminResources` 接口与 `AdminResourcePage/AdminStorageStats` DTO（`api/contract.go:142-190`：`AdminResources` 142、`AdminResourceFilter` 156、`AdminResourcePage` 166、`AdminStorageStats` 174），新增 `ByProvider`、`OldestPendingOffloadAt`、`LastDeletionError`、`ReadyCount/UploadingCount` 等；`AdminResourceFilter` 增 `Status/Provider/Bucket/UserQuery` 等 |
| 管理面文件预览/下载 | 增 `AdminResources.ReadResourceAsAdmin(ctx, actorID, resourceID, range…)` 合同（或复用 `ReadResource` 增加 `AdminRead` 变体，禁止把 admin 身份塞进 owner 参数） |
| 用户容量账本（多行/来源/到期/撤销） | 扩 `Quota` 合同或新增子端口 `api.UserStorage`：`Usage(userID)`、`ListGrants(userID)`、`Grant(userID, req{bytes, durationDays, note, source, paymentOrderID, productID, …})`、`Revoke(grantID, req{reason})`；`Quota.GrantStorage` 保留给旧/兼容调用但应改为“写账本”语义（或改名） |
| 存储连接测试（平台 + 用户级） | 新端口 `api.StorageProbe`（或 `api.StorageSettings`）：`TestPlatformStorage(ctx, draft) (TestResult{OK, Message, TestedAt, TestedDigest})`、`TestUserOSS(...)`、`GetUserOSS/UpdateUserOSS(...)`（若做用户 OSS） |
| 访问模式/播放变体 | 扩 `ResolveURL` 支持 `mode=playback|thumbnail|download`（当前 `mode=playback` 返回 invalid；见 `assembly/assets_http_test.go:790-791`）与签名 URL 的 CDN/公网/强制下载语义 |
| `Resource` DTO 缺 `mime/size/provider/bucket/public_url/status` 等事实 | 视 catalog 侧是否需要，在 `api/contract.go:191-226` 补字段（并同步 `store/sql.go` 的列与迁移） |

### 4.2 `capability/assets/<子包>` 缺口

| 子包 | 现状 | 缺口 / 建议 |
| --- | --- | --- |
| `quota`（`quota.go`） | 预留/消费/退款/用量/granted/over-limit/grace（`quota/quota.go:66-213`；`module.go:435-470` 的 `Status/GrantStorage`） | ① `GrantStorage` 由“绝对值 upsert”改为**账本模型**：有效容量 = 全局基础容量 + Σ(未撤销且未过期 grants)；② 读取 `policysettings` 的 `allow_user_s3`（或由 assembly 注入策略读取器）；③ 7 天宽限期清理/过期失效判定（`quota/quota.go:88-213` 已有 `overLimitSince` 读入，需扩到期判定）；④ 容量计算需与 `billing`/`payment` 的 storage 商品发放对接（跨域端口由 assembly 注入 `Quota` 给 billing/payment，或 billing 侧 `api` 调 `assets`） |
| `ingest`（`ingest/`） | 保留/分片/完成/直传登记/取消（`api/contract.go:33-85`；`surface/http/handler.go:133-140,312-455`） | ① 新资源写入走 `Objects`（S3/local）与旧仓“新增资源写入当前存储位置”一致（当前 `Objects` 已注入，见 assembly:466）；② 远端大对象上传需流式端口（S-06）与直传预签名（若裁决）；③ 缺资源完成时落 `resources` 的 `mime_type/size` 等元数据列（当前 `resources` 无 mime/size 列） |
| `catalog`（`catalog/`） | 素材/文件夹/版本/表示/钉版本（`api/contract.go:78-84`；`surface/http/handler.go:143-150`） | 基本成型；需要确认列表读端点（`catalog.list`/`catalog.folders` 无 GET 列表端点，见 `app/adapters/assets-capability-ports.ts:14-25` FE713 台账）是否要补；本域（admin 资源页）不依赖，列为后续 |
| `deletion`（`deletion/`） | 封条/删除 outbox/仲裁（`migrations/00044_assets.sql`；`module.go:326-375`；`surface/http/handler.go:193-196` retry） | 已够用；缺管理面“删除任务列表”HTTP（旧仓面板只有只读告警，无重试；当前有 `POST /assets/admin/deletions/retry` 但无 `GET /assets/admin/deletion-jobs` 列表/错误详情，若要做运营需补） |
| `offload`（`offload/`） | 本地→对象存储 outbox/租约/回退预算（`migrations/00004_assets.sql:52-68`、`00010_assets.sql:1-30`；`surface/http/handler.go:197-200` drain） | 已够用；缺后台“待卸载列表/重试详情”路由（当前有 `POST /assets/admin/offload/drain`，前端未接；旧仓只有告警条）；offload 目的地当前用 `storage.system` 的 bucket/endpoint，缺 `storage.setting.<id>` 多桶路由 |
| `probe`（`probe/`） | 纯 Go 媒体解析/持久化/回填（`surface/http/handler.go:141-142,201-209`；`migrations/00010_assets.sql:11-22`） | 已够用；旧仓 ffmpeg 转码（`needs_transcode`、playback H.264）在当前仓**未见转码管线**（`resources` 有 `playback_status/thumbnail_status` 列但无生成器写入方，标注：待确认是否由其他域承接） |
| `access`（`access/`） | AES-GCM 密封描述符、`?d=` 回读、TTL 策略（`module.go:411-434`；`surface/http/handler.go:280-310`） | 缺：① 多 provider 签名/直出语义（旧 `SignedOSSObjectURL`、CDN 签名、下载头）；② `mode=playback/thumbnail`；③ HTTP Range 流式 `/assets/resources/{id}/file`（当前整包读 `ReadResource`）；④ 用户自带 OSS 的密钥选择与固定引用（`storage_setting_id`） |
| `store`（`store/`） | 资源/上传会话/outbox/账本/资产 SQL（`store/store.go`、`store/sql.go`；`store/sql.go:1-270`） | 缺：① **新迁移**（见 4.4）；② 管理面查询补 `provider`/`status`/用户 join、按 provider 聚合、最早待卸载时间、最后删除错误；③ `AdminResourcePage` 返回的 Resource 行字段扩展；④ PG 活库验证（S-04） |
| **新子包 `storageprofile`（或 `oss`）**（建议 `capability/assets/storageprofile/`） | 不存在 | 承接旧 `app/settings.go` OSS + `app/storage_location.go` 连接测试 + `storage_locations/user_oss_settings` 表语义：`Settings` 结构（provider/endpoint/bucket/region/pathPrefix/cdnBaseUrl/runtime/allowUserS3）、凭证加解密（复用 `foundation/secret` 或 AES-GCM，待确认已有 cipher 基础设施）、profile 版本化、平台/用户连接测试（rate-limit/并发锁在 assembly/identity 侧或本子包）、`TestedDigest` 计算。**注意冲突**：2026-12-18 裁决“凭证只走 env、不入 policysettings DB”与“用户自带 OSS 必须存用户凭证”冲突 → 需先裁决（建议：平台凭证仍走 env；用户 OSS 凭证加密存 `user_oss_settings` 或仅存引用；或明确本轮不做用户 OSS） |
| `surface/http`（`handler.go`） | 已有 21 条 caller/admin 路由（`handler.go:126-219`） | 需新增：① `POST /assets/admin/storage/test`（或放到 policysettings 挂载面 `/admin/settings/oss/test`，二选一；按 2026-12-18 债务 S-01 建议 `/assets/admin/storage/test`）→ `assembly/slice1.go:271` 已挂 `/assets/admin/`，无需改路由挂载；② `GET /assets/admin/resources/{id}/file`（预览/下载，复用 `admin` 鉴权 `AdminActor`，注意 `ServeAdminHTTP` 的 switch 是精确匹配，需加 `strings.HasPrefix` 分支）；③ 用户容量账本路由：`GET /assets/admin/users/{id}/storage`（或扩 `GET /assets/admin/quota?user_id=` 返回 grants）、`POST /assets/admin/grants`（扩 duration/source/note）、`POST /assets/admin/grants/{id}/revoke`、用户侧 `GET /assets/grants`；④ 若做用户 OSS：`GET/PUT /assets/settings/oss`、`POST /assets/settings/oss/test`（挂到 `/assets/` 需评估 `Guard` 写拦截豁免）；⑤ 可选 `GET /assets/admin/deletion-jobs`、`GET /assets/admin/offload-jobs` 运营读面 |
| `module.go` / `facade.go` | `Module` 组合各子包（`module.go:27-70` `Module` 结构 + `New`） | 需新增对应方法：`GrantStorage` 改账本、`ListUserGrants`、`RevokeGrant`、`TestPlatformStorage`、`TestUserOSS`、`GetUserOSS/UpdateUserOSS`、`ReadResourceAsAdmin`；并把 `storage.setting.*`/`storage.system` 的 lookup 用于签名/写入目的地 |
| `assembly` | `wireAssets` 注入 Objects/Local/KV/Reservations/Store/Refs/Audit/StorageSetting/SystemStorageSetting/SealKey（`slice1.go:450-504`） | ① 注入新 `StorageProfile` 依赖（若做用户 OSS）；② 注入 `Policy` 读 `allow_user_s3`（已有 policyModule，可直接传）；③ `main.go` 已按 `BASHART_STORAGE_DRIVER` 选 `NewStorage`（债务台账 :17），需要加启动期 env↔policysettings 一致性校验（S-03）；④ 若 billing/payment 需自动发放容量，需在 `slice1.go` 把 assets 的 grant 端口注入 billing（当前 `wireBilling` 未依赖 assets，`slice1.go:623-660`）；⑤ 注意 `slice1.go:437` avatarStore 也依赖 `deps.Assets.Objects` |

### 4.3 `cmd/server/infra`（驱动层缺口）

- `s3.go`：补连接测试 `Probe(ctx, cfg)`（Put 小对象→Range GET 校验→Delete，返回 digest/错误分类）供 `assets/access` 或新子包调用；错误分类映射为可读消息（旧 `errors.go` 的 `Failure/ClassifyError` 语义）；补 `StorageConfig` 与 policysettings 一致性检查入口（S-03）。
- 多供应商：若产品要恢复旧仓 6 种模式，需在 `infra/` 增加阿里云 OSS 原生（V1/V4 请求签名 + CDN/公网投递）、腾讯 COS、七牛 Kodo、火山 TOS 适配实现（各自满足 `ObjectStore`）；但若接受只支持 S3 兼容（AWS/火山 TOS/七牛 S3/自定义）则只需在前端模式列表收口为 `local | s3` 并在 UI 说明，**需产品裁决**（标注：不确定/待确认）。
- 流式端口（S-06）：`ObjectStore.Put/Read` 为 `[]byte`，大对象风险；需裁决是否改 `io.Reader/Writer` 或预签名直传。
- `Join` 真实 multipart（S-02）。

### 4.4 迁移（建议：新 `backend/migrations/0005x_assets.sql`）

| 表 | 现状（当前仓） | 缺口 / 建议 |
| --- | --- | --- |
| `user_storage_grants` | 单行主键 `user_id` + `granted_bytes`（`00004_assets.sql:104-109`） | **重建为账本表**（对齐旧仓 `models_storage.go:14-34`）：`id PK, user_id, source('payment'|'admin'), payment_order_id, product_id, product_name, bytes, duration_days, starts_at, expires_at NULL, revoked_at, revoked_by, revoke_reason, reference_key UNIQUE, note, created_by, created_at`；迁移旧行→一条 `source='admin', bytes=granted_bytes, note='legacy'`；索引 `(user_id, expires_at)`；查询语义改为“有效容量 = 基础容量 + 未撤销未过期之和”（`store/sql.go:111,119` 现有子查询需同步改造） |
| `resources` | `id,user_id,kind,object_key,stored_bytes,ingest_mode,playback_status,playback_object_key,thumbnail_status,upload_key,created_at,updated_at` + 00010 的 `container,video_codec,audio_codec,width,height,duration_ms,fast_start,needs_transcode,probed_at,probe_error,storage_location` + 00044 `delete_sealed_at` | 若恢复旧仓资源事实：增 `mime_type, size, provider, endpoint, bucket, public_url, storage_setting_id, status, error, etag`（至少 mime_type/size/status/provider 供后台列表/预览）；注意 `storage_location` 当前是 `'local'|'object_storage'`（`store/sql.go:60`），与旧 `resources.storage_location`（平台/用户桶 id）语义不同，改造需迁移/兼容 |
| `storage_locations`（新） | 不存在 | 若做用户/平台 OSS 配置版本化：`id PK, scope('platform'|'user'), owner_user_id, provider, endpoint, bucket, region, path_prefix, cdn_base_url, public_url, runtime_json, credentials_cipher, tested_digest, tested_at, revision, created_at, updated_at`；平台级至少首行用于 `testedDigest`（旧仓 `models_platform.go:133`） |
| `user_oss_settings`（新） | 不存在 | 若做用户自带 OSS：`user_id PK, enabled, provider, endpoint, bucket, region, path_prefix, cdn_base_url, public_url, credentials_cipher, revision, created_at, updated_at`（旧仓 `models_platform.go:122`） |
| `system_settings` | 现有 `policysettings` 表（`00002_policysettings.sql`）存 `storage.system`/`storage.setting.*` | 若引入 `storage_locations`：裁决 `storage.system` 与 `storage_locations(platform)` 的真源（避免两处配置）；建议保留 policysettings 作平台桶/端点/CDN 的单一真源（URL 签发面），`storage_locations` 仅存测试 digest 或迁移到 profile 子包 |
| `resource_deletion_jobs`/`resource_offload_jobs`/`upload_reservations`/`chunk_upload_sessions`/`user_storage_states`/`assets/asset_folders/asset_versions/asset_representations/asset_references` | 已存在（`00004`、`00010`、`00044`） | 复用；不新增 |

---

## 5. 前端缺失实现与后端接线缺失

### 5.1 后台 storage 配置对象（`features/admin`）
- `registry.ts:112-117`（STORAGE fields）只有 `bucket/endpoint/cdn_base_url` 3 个字段，entry 在 `registry.ts:587-601`：缺 `mode`（local/s3 或 6 模式）、`provider`、`region`、`pathPrefix`、`publicUrl`、`allowUserS3`、runtime 策略字段（读 URL TTL、单次缓冲上限、传输超时、错误体上限、代理开关/超时、provider access URL TTL）；缺“品牌前缀 → pathPrefix”快捷按钮。
- `registry.ts:601` 的 `probe` 动作 `disabled: true`；缺连接测试动作及结果徽标（`testedAt/testedDigest`）；`ConfigForm`（`config-form.tsx:149-163`）只绑定 `save` 动作，其它动作 onclick 为 undefined，需要新增通用 `probe`/`reset`/`reload` 意图或专用 storage 表单组件。
- `ConfigForm` 只有草稿/保存/错误 Notice（`config-form.tsx:103-193`）：缺 dirty 离开确认、重置草稿、保存后回读一致校验（`storageResponseMatches`）、`testStale` 状态。
- 后端接线：`savePolicySetting` 已接 `PUT /admin/settings/{key}`（`capabilities/policysettings/adapter.ts:142-180`，带 `expected_revision`，见 `adapter.test.ts:67-88`）；**缺** `/assets/admin/storage/test` 与返回 `testedDigest/testedAt` 的读取（policysettings GET 只返回 `{key, value, updated_by, created_at, updated_at, revision}`，`contracts.ts:5-35`，无测试元数据）。

### 5.2 后台 resources 列表（`features/admin`）
- `registry.ts:712-725` 只有 7 列 + 2 动作（刷新、删除禁用）：缺统计卡片（`storageStats` 已在 `capabilities/assets/adapter.ts:372-379` 实现但 `admin-capability-ports.ts` 未映射）、缺筛选栏（keyword/status/provider）、分页控件、勾选/全选与批量删除 UI（`ConfigList` 无行选择）、资源预览/下载按钮、offload/deletion 告警条。
- `ConfigList`（`config-list.tsx:24-113`）是通用表格无选择/筛选/分页；`useAdminConfigData`（`use-admin-data.ts:61-123`）只接 `config.port` 无参数/分页/筛选入参；要支持资源面板的查询态需扩 `AdminPorts.listStorageResources(query)` 签名与 hook（或像旧仓一样为 storage 资源提供专用面板组件，同时保留 registry 外壳）。
- 后端接线缺口：`GET /assets/admin/resources` 只接 `limit/offset/keyword/user_id/kind/storage_location/ingest_mode`（`api/contract.go:156-165`、`adapter.ts:367-370`）；缺 `status/provider/bucket` 筛选与 `pageSize` 上限约定；缺 `GET /assets/admin/resources/{id}/file` 预览端点。

### 5.3 后台用户存储面板
- 当前 `features/admin` 无 users/user-detail 相关真实实现（本次仅核对 storage 接线）：缺 `GET /assets/admin/users/{id}/storage` 等价读面（当前只有 `GET /assets/admin/quota?user_id=`，`handler.go:654-673`，只返回配额读模型，无 grants 列表/limits/allowUserS3；前端 `capabilities/assets` 也未暴露 admin quota 方法）；缺 `POST /assets/admin/grants` 带 duration/source/note 的入参与 `POST /assets/admin/grants/{id}/revoke`；缺 `features/admin` 的 `user-storage` 面板组件/端口方法。
- 后端接线缺口：`ServeAdminHTTP` 已注入 `AdminActor`（`handler.go:177-187`、`assembly/slice1.go:492-494` `adminActor(auth)`），管理员鉴权已有；但 `api.AdminResources` 没有 grants 历史/撤销方法，且 `api.QuotaChecker.GrantStorage(ctx, userID, grantedBytes)` 只有绝对值入参（`api/contract.go:108`）。

### 5.4 用户侧 account「存储」
- `features/account/ui/panes/storage-pane.tsx:14-82`：渲染「存储」设置卡片：endpoint/bucket/region/Prefix/accessKey/secretKey 输入框（全部禁用）、保存按钮禁用 + 「未接线」Notice（`:78-81`）；无配额用量展示、无扩容记录、无模式选择/连接测试。
- `features/account/model/ports.ts:19-39`：`AccountPorts` 只有 getFeatureFlags/getProfile/getPreferences/getModelDefaults/getPromptTemplates/getAgentMemory/getFeedbacks/exportDiagnostics；**缺** `getStorageUsage()`、`getStorageGrants()`、`getOssSetting()`、`updateOssSetting()`、`testOssConnection()`；`createUnavailableAccountPorts()`（`api/unavailable.ts:22-52`）需同步补 fallback；`createAccountCapabilityPorts`（`app/adapters/account-capability-ports.ts:15-32`）只映射 `getProfile`，需接入 assets 配额/grants/OSS 端口（`capabilities/assets` 目前只有 `status()`→`GET /assets/quota`，缺 grants/OSS）。
- `features/account/model/settings-sections.ts:41-45` `GATED_SECTIONS` 里没有 `storage`（旧仓用户 OSS 入口按平台 `allowUserS3` 开关控制可见/可用，见 `user-oss-settings-form.tsx:168-183`）；`getFeatureFlags`（`unavailable.ts:11-15`）也无 `allowUserS3` 字段。
- 前端 backend 接线缺口：`web/src/app/adapters/account-capability-ports.ts` 未注入 assets 能力包（当前只有 identity）；`app/` 装配需把 `AssetsAdapter`（quota/grants/oss）注入 `AccountPorts`，并新增 `features/account` 的 storage 管理组件/端口。

### 5.5 `capabilities/assets` 端口/适配器缺口
- 已声明并实现：`AssetQuotaPort.status`、`AssetResourcePort.{resolve,resolveDescriptor,remove,releaseUpload}`、`AssetIngestPort.*`、`AssetCatalogPort.*`、`AssetProbePort.probe`、`AssetAdminPort.{listResources,storageStats,deleteResources}`（`ports.ts:42-111`、`adapter.ts:252-390`、`adapter.ts:422-424`）。
- 缺：`AssetAdminPort` 增 `testStorageConnection`、`getUserStorage`、`grantStorage`、`revokeStorageGrant`、`listGrants`、`readResourceFile`（预览/下载 blob URL）；`contracts.ts` 需补对应 DTO；`AssetAccountPort`（或扩 QuotaPort）加 `listGrants/usageDetail`；`AssetsAdapter` 组合（`index.ts`、`adapter.ts:422-424`）同步扩展。

---

## 6. 优先级 / 施工顺序与复用现有能力的判断

### P0（让后台存储页与资源页可用，全部复用现有 assets 底座）

1. **存储连接测试**（债务 S-01）：`infra/s3.go` 加 `Verify(ctx, cfg)`（Put→Range Read→Delete + digest），`capability/assets` 新子包或 `surface/http` 加 `POST /assets/admin/storage/test`（`assembly/slice1.go:271` 的 `/assets/admin/` 已挂，无需新挂载；需注入 `StorageConfig`/driver 工厂或由 `S3Store` 暴露）、前端 `AssetAdminPort.testStorageConnection` + registry probe 解除 disabled；测试结果不入库（若保 `testedAt` 需加 storage_locations 小表，先裁决）。
2. **配置页字段/form 完整度**：把 storage 配置对象从“3 字段通用表单”升级为专用 storage 表单（或扩配置驱动）：`mode(local|s3)`、`bucket/endpoint/cdn_base_url/pathPrefix/public_url`、`allow_user_s3`（独立 policysettings 键或并入 profile）、保存回读一致校验、重置/脏离开保护；**不做**凭证入 DB（遵守 2026-12-18 裁决），若产品要求 6 供应商模式则先在 P2 裁决。
3. **配置双源一致性（S-03）**：`main.go` 启动比对 `BASHART_STORAGE_DRIVER/S3_BUCKET/S3_ENDPOINT` 与 `storage.system`；不一致 fail-fast 或显式告警。
4. **后台资源页运营化**：`AdminStorageStats` 补 provider 聚合/待卸载最早时间/最后删除错误/ready/uploading 计数；`AdminResources` 补 `status/provider/bucket/user` 筛选与用户信息；`GET /assets/admin/resources/{id}/file` 预览；前端资源面板接 `storageStats` 卡片、筛选、分页、勾选+批量删除（解除 `disabled: true`）、预览/下载（Blob URL）、告警条。

### P1（容量运营闭环，需要迁移，影响支付/计费）

5. **容量账本迁移**：新迁移重建 `user_storage_grants` 为多行账本（含 source/payment_order_id/product/duration/expires/revoked/reference_key/note），迁移旧单行数据；`assets/quota` 改写有效容量查询（基础+有效账本之和）、Grace 7 天判定；`store/sql.go:101-132` 同步；补 PG 活库测试（S-04）。
6. **容量运营 API/UI**：`GET /assets/admin/users/{id}/storage`（或扩 quota 返回 `{usage, grants, limits, allowUserS3}`）、`POST /assets/admin/grants`（duration/source/note）、`POST /assets/admin/grants/{id}/revoke`、用户侧 `GET /assets/grants`；前端 `features/admin` 用户存储面板（旧 `admin-user-storage-panel.tsx` 等价物）+ `features/account` 用量/扩容记录（若 account 已有位置）。
7. **支付/计费发放接线**：`billing`/`payment` 的“存储容量商品”在订单完成后调 assets 账本 `Grant(...source=payment, referenceKey=...)`（幂等）；`assembly/slice1.go` 注入对应端口（当前 `wireBilling` 不依赖 assets，需新注入；本项与 04-billing-payment 报告对齐）。

### P2（用户自带 OSS 与多供应商，先裁决再动工）

8. **裁决点**：① 是否恢复“用户自带 OSS”（旧 `UserOSSSetting/StorageLocation` 版本化 + 凭证明文？密文？）——与 2026-12-18 “凭证只走 env 不入库”冲突；② 供应商矩阵是“只保留 S3 兼容（前端收口为 local|s3）”还是恢复旧 6 种（需在 `infra/` 分别实现 OSS/COS/Kodo 原生协议）；③ `storage.setting.*` 迁移到 `storage_locations` 还是保留 policysettings 为真源。
9. 若做用户 OSS：新迁移 `user_oss_settings`、`storage_locations`（见 §4.4）；`capability/assets/storageprofile` 子包（配置归一化/凭证加解密/连接测试/版本化）；`resources` 增 `storage_setting_id/provider/bucket/endpoint/public_url/status/error/mime_type/size`（并迁移 `storage_location` 语义）；`access` 按资源固定存储位置签名（当前 `access.go` 用单一 `StorageSetting` 查找，需扩为按资源绑定）；`surface/http` 加 `/assets/settings/oss`（GET/PUT/test）；前端 account `storage-pane` + `AccountPorts` + `account-capability-ports` 接线；`settings-sections` 加 `allowUserS3` 门控。
10. 多供应商接入 + CDN 签名/公网源站/强制下载/`mode=playback`/HTTP Range 流式 `/assets/resources/{id}/file`。

### P3（存量债务，视业务量裁决）

11. S-06 流式端口（`Objects.Put/Read` `[]byte`→流式/预签名直传）；S-02 `Join` 真 multipart；S-01/S-07 真实 S3 端点联调与故障注入（凭证错、缺桶、5xx、超时、取消）；S-04 PG 活库；S-05 前端真实联调与批量删除 UI；转码/缩略图/playback 管线（旧仓 ffmpeg 能力，当前 `resources` 有 `playback_status/thumbnail_status` 列但无生成器，需确认是否由其他域负责或另立子包）。

### 复用判断（明确）

- **复用，不重写**：`capability/assets` 的 `quota`（保留预留/日预算/宽限期骨架，仅改 grant 模型）、`ingest`（分片/合并/直传/取消已完备）、`catalog`（素材/文件夹/版本/表示）、`deletion`（封条+引用账本+outbox，直接支撑后台批量删除仲裁）、`offload`（outbox/租约/回退预算）、`probe`、`access`（密封描述符/`?d=`、TTL；扩 mode 与投递语义）、`store`（SQL 结构+contracttest）、`surface/http`（路由分发、admin 鉴权、写 guard 豁免 DELETE）、`cmd/server/infra/{storage,s3,localfs}`（`NewStorage` 工厂直接扩 `Verify`/一致性检查）。
- **复用 policysettings，不新造配置系统**：`storage.system`/`storage.setting.<id>` 继续作平台桶/端点/CDN 真源，`allow_user_s3` 作为独立 bool 键；新增加密凭证/测试元数据放 `storage_locations` 或 `storageprofile` 子包，不塞进 policysettings `validateStorage` 形状（它会拒未知字段，见 `policysettings/module.go:536-560`）。
- **不要复用/不要新建**：不建 `capability/storage`；不在 `foundation/` 放存储；不引入第二套 S3 SDK（aws-sdk-go-v2）；不把 `resources` 的 `storage_location` 与旧仓同名不同义字段混用——迁移与读面必须显式映射。
- **可参考但需重写语义**：旧 `internal/storage/objects.go` 的原生多供应商签名/CDN/错误分类仅作行为参照（当前仓不引入 legacy/兼容层）；旧 `resources.ts` 的 `fetchResourceBlob/waitForResourceReady` 轮询模式可作为前端预览/上传等待的行为参照。

---

## 7. 不确定 / 待确认项

1. 当前仓 `billing`/`payment` 是否已规划存储容量商品与 `assets.GrantStorage` 的跨域编排：本域代码未见调用方（`assembly/slice1.go:450-504,623-660`），需 04-billing-payment 报告交叉确认。
2. 腾讯 COS / 七牛 Kodo / 火山 TOS 是否可用 minio-go（S3 兼容）端点等价覆盖旧仓能力（尤其是 region/内网端点/原生签名/CDN）：需真实端点验证（S-01/S-07），本报告未实测。
3. `resources` 的 `mime_type/size/provider/bucket` 缺失是否由 `catalog`/`probe` 结果在其他读模型里补齐：`api.ProbeInfo` 存在、`catalog` 读面有限，需结合调用方（canvas/短剧等）确认，标注**部分待确认**。
4. `playback_status/thumbnail_status` 列当前是否有生成管线（旧仓 ffmpeg 转码/缩略图）：本域代码未见生成器；可能属于其他域/后续能力，需全局 grep `PlaybackStatus`/`ThumbnailStatus` 的写入方确认（本报告未逐域展开）。
5. 旧 `storage-settings-page.tsx` 中 `OPTION`/runtime 策略字段的精确 UI 文案与字段名以 `storage-settings-model.ts:12-30` 为准（本报告已按 grep 证据列出，未逐行展开 500+ 行 JSX 细节）。