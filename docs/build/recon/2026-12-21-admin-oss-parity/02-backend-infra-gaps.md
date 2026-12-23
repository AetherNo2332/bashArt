# 02 · 后端 / 基础设施缺口台账（storage / OSS 对齐核查）

> 核查口径：只读当前 HEAD（分支 `feat/admin-settings-gap-integration`，86 commits ahead of origin/main）；老仓 `F:\Trae projects\open-ai-canvas-pr3` 只读参考行为，不抄实现。
> 前端页面 / 控件 / 校验 / 文案 / 空态错误态的完整盘点由同目录 `01-ui-parity.md` 承载；本报告只做「旧控件 → 旧接口清单 → 新项目前端承接点 → 新项目后端承接点」的倒推映射，再补后端支撑层缺口。
> 架构硬边界（`docs/design/gen2/storage-s3-construction-2026-12-18.md`、AGENTS.md）：不新建 `capability/storage`；供应商驱动只放 `backend/cmd/server/infra`；不在 `foundation/` 放存储；不引第二套 S3 SDK；不写 legacy 兼容层；凭证现行裁决只走 env。
> 证据格式：`文件:行`。本报告不改代码、不跑构建 / 测试。

---

## 0 结论摘要

### 0.1 已有底座（HEAD 现状，已核对代码）

- **资源主链路闭环**：assets 能力包已含 quota / ingest（分片上传）/ catalog / deletion（封条 + outbox）/ offload / probe / access（AES-GCM 密封读描述符）/ store / surface/http；`/assets/*` 与 `/assets/admin/*` 已挂载（`backend/assembly/slice1.go:606-608`）。
- **管理面资源三端点已落地**：`GET /assets/admin/resources`、`GET /assets/admin/resources/stats`、`POST /assets/admin/resources/delete`（`backend/capability/assets/surface/http/handler.go:297-302`）；另有 `deletions/retry`、`offload/drain`、`probe/backfill` 运维入口（`handler.go:280-296`）。
- **平台存储自检端点已落地并接线**：`POST /assets/admin/storage/test`（`handler.go:303-304`），返回 `StorageProbeResult`（`api/contract.go:200`）；前端 `AssetAdminPort.testPlatformStorage`（`web/src/capabilities/assets/ports.ts:164`）、adapter `testStorageConnection`（`web/src/app/adapters/admin-capability-ports.ts:1745-1752`）均已接通。
- **平台配置读 / 写**：`storage.system`（`{bucket, endpoint?, cdn_base_url?}`，严格未知字段拒绝）与 `allow_user_s3` 独立 bool 键已在 policysettings 注册（`backend/capability/policysettings/module.go:125-126`、`module.go:110`、`module.go:676-687`）；通用 `/admin/settings/{key}` 读写 + CAS revision 已可用。
- **启动一致性校验部分落地**：`main.go:196` 调 `checkStorageConsistency`，比对 env 驱动 / bucket / endpoint / CDN 与持久化 `storage.system`（`backend/cmd/server/main.go:300-329`）；driver=local 时持久化桶 / 端点 / CDN 必须为空。
- **凭据加密 codec 已落地**：`foundation/credential`（AES-256-GCM，`enc:v1:` 前缀，`backend/foundation/credential/credential.go:24,46,71`），当前供 `mail_config.password` 使用，可评估复用。
- **支付商品模型已预留存储容量字段**：`PaymentProduct.StorageBytes / StorageDays`（`backend/capability/payment/api/contract.go:250-251`）；但 checkout 对 `Kind=storage` 商品直接拒售，等待 assets 发放端口（`backend/capability/payment/checkout/checkout.go:150-157`）。

### 0.2 主要缺口（倒推结论，详见 §1–§3）

1. **后台 OSS 配置页大幅缩水**：旧页 6 种存储模式 + 20+ 表单字段 + 运行策略 + CDN 签名 / 公网源站 / 下载头 + 测试历史；当前只有 bucket / endpoint / cdn_base_url 三字段 + 一个未被消费的 `allow_user_s3` 开关。provider / region / 凭证 / pathPrefix / s3Preset / pathStyle / publicBaseUrl / sessionToken / CDN 鉴权模式 / 强制下载 / 代理开关等全部缺落点。
2. **用户自带 OSS（user-owned object storage）全链路缺失**：无路由、无表、无合同、无能力包子端口、无装配；`allow_user_s3` 在后端与前端均无消费点。
3. **容量账本仍是单行绝对额度**：`user_storage_grants(user_id PK, granted_bytes)` upsert 覆盖（`backend/migrations/00004_assets.sql:89-94`、`backend/capability/assets/store/sql.go:220-222`）；缺多行账本、来源、订单 / 商品关联、时长 / 起止、撤销、幂等键、备注；无列表 / 撤销端点；支付 / 计费域发放未对接。
4. **管理面读模型维度不足**：筛选缺 provider / bucket / status / 用户名称 join；统计缺 byProvider、physicalBytes、local/remote 拆分、ready/uploading/blocked 计数、offload 最早待处理时间 / 最后错误 / 待处理字节；`Resource` DTO 缺 provider / bucket / mimeType / size / publicUrl / status；被引用资源缺引用明细清单。
5. **驱动层缺口**：仅 `local` + `s3`（minio-go）；无重试 / 超时 / 故障分类注入测试；`Put/Read` 仍是整包 `[]byte`；admin 文件端点已有内存切片 Range（206/416），缺流式直出；`Join` 未升级为真实 multipart；CDN 签名、公网源站选择、强制下载头、内网端点排除均未实现。
6. **配置真源未裁决**：env（驱动 / 桶 / 端点 / 凭证）与 policysettings（桶 / 端点 / CDN）双源；CDN base URL 已纳入双侧非空比对，但投递参数（鉴权模式 / 强制 CDN / 私网代理）无比对落点；凭证是否允许加密入库与现行「凭证只走 env」裁决冲突，待裁决。
7. **驱动层多供应商通路未移植**：旧仓六厂商（local / aliyun / tencent / qiniu / volcengine / s3）均为**已上线验证**实现；新仓仅 local + s3（minio-go）。移植以旧仓 `backend/internal/storage` 为**只读参考**，按新仓架构重写为 `infra` 驱动 + 配置预设 / 校验声明，**不搬旧代码结构**；S3 兼容端点仅作通用兜底通路；原生签名 / SDK 适配、CDN 签名、公网源站、内网端点排除、pathStyle / sessionToken / 预设归一化的逐项依据见 §3.1。

### 0.3 批次建议（详见 §5）

- **P0**：管理面读模型补维度与文件预览 / 下载；配置双源一致性补全（CDN）；admin 绝对额度写端点补齐为可运营的最小闭环；故障分类与自检收口。
- **P1**：容量账本迁移（多行、来源、到期、撤销、幂等）；接 payment / billing 存储商品发放；管理面用户存储面板 + 用户侧用量 / 账本读面。
- **P2**：用户自带 OSS 全链路（先裁决凭证入库冲突）；多供应商驱动矩阵与 CDN / 投递语义；流式端口 / 真实 multipart（按业务量裁决）。

---

## 1 前端控件 → 接口 → 新项目后端 倒推映射总表

> 状态口径：**已有**＝前端承接点与后端承接点都在；**部分**＝一侧或字段 / 维度缺失；**缺**＝新项目无对应落点。
> 旧接口路径前缀在老仓为 `/api`，下表按老仓 handler 注册路径写；新项目前端承接点与后端承接点均给 `file:line`。

### 1.1 后台「存储服务」配置页（旧 `web/src/pages/admin/settings/storage-settings-page.tsx`）

| 旧界面控件 / 动作 | 旧接口（方法 + 路径 + 字段） | 新项目前端承接点 | 新项目后端承接点 | 状态 | 后端缺口 | 归属包 / 基础设施 |
| --- | --- | --- | --- | --- | --- | --- |
| 模式选择：local / aliyun / tencent / qiniu / volcengine / s3（`storage-settings-model.ts:11-28`） | `GET /admin/settings/oss` → `PublicOSSSetting.provider/enabled`（`internal/handler/admin_setting_routes.go:20`） | 无模式选择；`STORAGE_FIELDS` 仅 bucket/endpoint/cdnBaseUrl（`web/src/features/admin/model/configs/registry.ts:224-228`） | 无 provider 字段；`storage.system` 校验形状固定 `{bucket, endpoint?, cdn_base_url?}`（`policysettings/module.go:676-687`） | 缺 | ① 配置合同缺 provider/region/endpoint/bucket/pathPrefix/s3Preset/pathStyle/publicBaseUrl/sessionToken/CDN 鉴权等字段；② 驱动层无多供应商选择；③ 校验规则需按 provider 分支（旧 `rules.go:53-76`） | policysettings + assets + infra + web |
| 接入参数：endpoint / bucket / region / accessKeyId / accessKeySecret / sessionToken（`storage-settings-model.ts:13-24`） | `PATCH /admin/settings/oss` body `OSSSettingRequest`（`admin_setting_routes.go:33`）；密钥掩码回显 `HasAccessKeySecret`（`settingsapp/contracts.go:82-88`） | 仅 bucket/endpoint 输入；密钥字段不渲染（`registry.ts:224-228`）；`storage-access` 仅 `allowUserS3` 开关（`registry.ts:234-236`） | 凭证只走 env：`BASHART_STORAGE_S3_ACCESS_KEY_ID/SECRET_ACCESS_KEY`（`infra/config.go:123-124,360-365`）；policysettings 不存凭证 | 部分 | ① 凭证入库是否放开（加密）未裁决；② 平台凭证 env-only 与「后台可配置」产品预期冲突；③ 无密钥掩码 / 留空沿用旧值语义 | 裁决 + policysettings/infra |
| CDN / 投递：cdnBaseUrl / cdnAuthMode(public/qiniu) / requireCDN / allowPrivateProxy（`delivery.go:12-16`、`storage-settings-model.ts:17-19`） | `GET/PATCH /admin/settings/oss`（`delivery.go:12-16`、`contracts.go:95-97`） | 仅 cdnBaseUrl 输入；无鉴权模式 / 强制 CDN / 私网代理开关 | `storage.system` 仅 `cdn_base_url`；`access/internal/descriptor.go:200-215` 只拼 CDN 根 + objectKey，无签名 / 鉴权模式分支 | 部分 | ① CDN 签名（旧七牛 `SignCDNURL`）；② requireCDN / allowPrivateProxy 语义；③ 私网代理开关与代理读路径；④ 公网源站选择（旧 `PublicOrigin`） | assets/access + infra |
| 路径前缀 / S3 预设 / pathStyle / publicBaseUrl（`storage-settings-model.ts:13,21-26`） | `GET/PATCH /admin/settings/oss`（`contracts.go:84-87`） | 无 | 无对应字段；`S3Config` 有 PathStyle/Secure 但来自 env（`infra/config.go:65-73`） | 缺 | ① pathPrefix / s3Preset(aws/r2/b2/rustfs/custom) / publicBaseUrl 配置落点；② pathStyle 运行期可调；③ 前缀参与对象 key 拼接（旧默认 `open-ai-canvas`） | policysettings + infra |
| 用户自带 S3 开关 `allowUserS3`（`storage-settings-model.ts:27`） | `GET/PATCH /admin/settings/oss`（`contracts.go:94`） | 独立开关表单 `storage-access`（`registry.ts:845-855`） | 键已注册 `KeyAllowUserS3`（`policysettings/api/contract.go:91`、seed `module.go:110`）；**无消费点**：assets / account / 上传链路均未读取（全局 grep 仅命中 policysettings 自身与测试） | 部分 | ① 开关未被任何运行期链路读取；② 与用户 OSS 入口联动待用户 OSS 落地后接通 | assets/account + 裁决 |
| 连接测试（PUT→读回→DELETE，返回 testedAt/testedDigest；限流 6 次/分） | `POST /admin/settings/oss/test`（`admin_setting_routes.go:52`）；`TestAdminOSSSetting` 写 `TestedDigest/TestedAt`（`application_location.go:13-87`） | 自检动作已接：`testStorageConnection`（`admin-capability-ports.ts:1745`）；`AssetAdminPort.testPlatformStorage`（`ports.ts:164`） | 后端 `POST /assets/admin/storage/test`（`handler.go:303-304`）；`Verify` 写→读回→删（`infra/s3.go:208-225`、`infra/localfs.go:182-199`）；`StorageProbeResult` 含 TestedAt/Digest/Bytes/Reason（`api/contract.go:200-211`） | 部分 | ① 按设计口径（`storage-s3-construction-2026-12-18.md §3`）探测对象与结论不落库；旧仓加载态历史徽标（testedAt/testedDigest）是否回显属产品裁决（见 §6.4）；② 无按草稿（未落库配置）测试的能力——当前自检跑的是已装配驱动；③ 无限流 / 并发锁 | assets + 裁决 |
| 测试历史 / 引用计数 / 版本号（`HistoryCount`、`ReferencedResourceCount`、`testedAt`，`contracts.go:90-93`） | `GET /admin/settings/oss` | 无 | 无表、无读模型；`storage.setting.*` 前缀键虽在 catalog（`module.go:126`），但无管理面、无 digest、无测试历史 | 缺 | ① 存储位置版本化表（旧 `storage_locations`，`models_platform.go:133-145`）；② 资源固定引用创建时存储位置；③ 测试 digest 持久化 | assets + 裁决 |
| 脏状态离开保护 / 重置草稿 / 保存回读一致校验（`storage-settings-model.ts:136-142,181-187`） | 保存后 `storageResponseMatches` 比对服务端回读 | 通用 `ConfigForm` 仅草稿 / 保存 / 错误 Notice；无 dirty 离开拦截、重置、回读一致校验（旧 `storage-settings-page.tsx:107-154,204-228`） | 后端 CAS revision 已支持（policysettings `Set` expectedRevision）；无回读一致比对端点 | 部分 | 前端表单能力缺口为主；后端缺「按配置草稿发起测试」的合同 | web + assets |

### 1.2 后台「存储资源」面板（旧 `web/src/pages/admin/components/storage-resources-panel.tsx`）

| 旧界面控件 / 动作 | 旧接口（方法 + 路径 + 字段） | 新项目前端承接点 | 新项目后端承接点 | 状态 | 后端缺口 | 归属 |
| --- | --- | --- | --- | --- | --- | --- |
| 筛选：keyword / status / provider / bucket / user（`admin-storage.ts:56-65`、`storage-resources-panel.tsx:22-24`） | `GET /admin/resources?keyword&kind&status&provider&user&userId&page&pageSize`（`internal/handler/admin_storage.go:47-65`） | `AdminResourceFilter` 仅 user_id/keyword/kind/location/state/scopes/sort（`web/src/capabilities/assets/contracts.ts:279-283`）；后端 `AdminResourceFilter` 同形（`api/contract.go:281-291`） | 无 provider / bucket / status / 用户名称筛选；`adminResourceWhere` 仅 UserID/Keyword/Kind/Location/State/Scopes（`store/store.go:498-540`） | 部分 | ① 筛选条件扩 provider/bucket/status；② 用户 join（userId→userName）；③ 状态机 pending/ready/failed 区分 | assets/store |
| 列表列：id/userName/kind/status/provider/bucket/objectKey/mimeType/size/physicalBytes/width/height/durationMs/fileUrl/createdAt/updatedAt（`admin-storage.ts:3-21`） | `GET /admin/resources` | `AssetsResource` 字段：id/userID/kind/objectKey/storedBytes/ingestMode/playbackStatus/…/probe 事实/回收站标记（`contracts.ts:36-66`）；后端 `Resource` 同形（`api/contract.go:396-437`） | 缺 provider/bucket/mimeType/size(原始字节)/physicalBytes/fileUrl/status/etag；`resources` 表列见 §4 | 部分 | ① DTO 与表列补 provider/bucket/mime_type/size/status/public_url；② 与 probe/catalog 已有事实的归属待核实 | assets/store |
| 统计：resourceCount/readyCount/logicalBytes/physicalBytes/localBytes/remoteBytes/byKind/byProvider/offload{pending,pendingBytes,failed,oldestPending,lastErrorCode}（`admin-storage.ts:36-54`） | `GET /admin/storage/stats` → `{stats}`（`admin_storage.go:33-45`） | `storageStats` adapter 已接（`admin-capability-ports.ts:1754-1760`）；`AdminStorageStats`：TotalResources/TotalStoredBytes/ByKind/ByLocation/PendingOffload/FailedDeletion（`contracts.ts:299-306`；后端 `api/contract.go:357-375`） | 缺 byProvider、physicalBytes、local/remote 拆分、ready/uploading/blocked 计数、offload oldestPending/pendingBytes/lastErrorCode | 部分 | ① 统计 SQL 扩维度（`store/sql.go:40-47`）；② 资源状态机；③ offload/deletion 任务级摘要字段 | assets/store |
| 批量删除：`{resourceIds}` → `{deleted, blocked[{id,reason,references[]}]}`（`admin-storage.ts:73-82`） | `POST /admin/resources/delete`（`admin_storage.go:14-31`） | `deleteStorageResources` 已接（`admin-capability-ports.ts:1740-1742`）；`AssetAdminPort.deleteResources`（`ports.ts:159`） | `POST /assets/admin/resources/delete`（`handler.go:301`）；`DeleteResult`：Deleted/Failed/Referenced + `ResourceOutcomes`（`api/contract.go:497-506`）；**无 references 明细清单**（kind/id/title） | 部分 | ① 被引用资源返回占用引用清单（旧 `AdminResourceDeleteBlocked.references`）；② 当前 Referenced 仅 ID 列表，前端无法展示「被谁引用」 | assets |
| 资源预览 / 下载：`GET /admin/resources/:id/file?download=1`，支持 `Range` 头（`admin_storage.go:73-88`） | 同上；`PrepareResourceDeliveryAsAdmin(…, range)`（`admin_storage.go:79`） | `readResourceFile` → Blob（`admin-capability-ports.ts:1762-1768`；`ports.ts:166`） | `GET /assets/admin/resources/:id/file`（`handler.go:305-306`、`serveAdminResourceFile:1142-1186`）；Range 在内存切片（206/416，`1176-1185`），`download=1` → attachment（`1162-1163`），Content-Type / 文件名回写（`1159-1166`） | 部分 | ① 整包读入内存再切片，未走流式 / 有界读；② Range 响应上限 16 MiB（`maxAdminRangeBytes:1135`）；③ 大对象整包入内存风险 | assets + infra |
| offload / deletion 告警条（只读展示待处理 / 失败 / 最早时间 / 最后错误） | 统计接口 offload/deletion 摘要；旧面板 `storage-resources-panel.tsx:405-430` | 仅 PendingOffload/FailedDeletion 计数 | 后端仅有计数；无任务列表 GET、无 per-resource deletion/offload 任务明细（`handler.go:280-296` 为触发式运维动作） | 部分 | ① 运营读面：`GET /assets/admin/offload-jobs`、`GET /assets/admin/deletion-jobs`（含 status/attempts/last_error/next_attempt_at）；② 摘要字段 oldestPending/lastErrorCode | assets |

### 1.3 后台「用户存储」面板（旧 `web/src/pages/admin/components/admin-user-storage-panel.tsx`，`storage-grants.ts`）

| 旧界面控件 / 动作 | 旧接口（方法 + 路径 + 字段） | 新项目前端承接点 | 新项目后端承接点 | 状态 | 后端缺口 | 归属 |
| --- | --- | --- | --- | --- | --- | --- |
| 用户用量 + 扩容记录列表：`{usage, grants[]}`（`storage-grants.ts:24-27`） | `GET /admin/users/:id/storage`（`storage_grants.go:26-38`） | **无**：`admin-capability-ports.ts` 无 grant/quota/用户存储方法；registry 无用户存储面板 | `GET /assets/admin/quota?user_id=`（`handler.go:276-277,745-758`）；`POST /assets/admin/grants`（`handler.go:278-279,767-789`） | 部分 | ① 无 grants 列表读模型；② admin 写端点为单行绝对额度（`GrantStorage`，`api/contract.go:135`），无 source/时长/起止/撤销/幂等 | assets |
| 授予扩容：`{bytes, durationDays, note}` → `{grant}` | `POST /admin/users/:id/storage-grants`（`storage_grants.go:39-57`） | 无 | `POST /assets/admin/grants` body `{user_id, granted_bytes}`（`handler.go:760-763`）；无 durationDays/note/source | 部分 | 账本字段：source/paymentOrderId/productId/productName/bytes/durationDays/startsAt/expiresAt/revokedAt/revokedBy/revokeReason/referenceKey/note/createdBy（旧 `models_storage.go:15-33`） | assets |
| 撤销扩容：`{reason}` → `{grant}` | `POST /admin/storage-grants/:id/revoke`（`storage_grants.go:58-76`） | 无 | 无撤销端点、无 revoked 状态字段 | 缺 | ① 撤销端点；② 撤销人 / 原因落库；③ 有效容量重算（未撤销且未过期之和） | assets |
| 宽限期 / 超限只读提示（used/granted/available/base、7 天宽限、readOnlyAt） | `GET /admin/users/:id/storage` → `usage`（`resources.ts:65-75`） | 无 | `QuotaStatus`：UsedBytes/ReservedBytes/GrantedBytes/DailyUsedBytes/DailyBudgetBytes/OverLimitSince/OverLimit/GraceExpired（`api/contract.go:542-552`）；`user_storage_states.over_limit_since`（`00004_assets.sql:96-101`） | 部分 | ① 缺 base/purchased 拆分、nextExpiresAt、readOnlyAt/readOnly；② 前端 admin 未消费 | assets + web |

### 1.4 用户侧「我的 OSS 存储」与用量（旧 `web/src/components/layout/user-oss-settings-form.tsx`、`resources.ts`）

| 旧界面控件 / 动作 | 旧接口（方法 + 路径 + 字段） | 新项目前端承接点 | 新项目后端承接点 | 状态 | 后端缺口 | 归属 |
| --- | --- | --- | --- | --- | --- | --- |
| 用户 OSS 配置：模式（aliyun/tencent/qiniu/volcengine/s3，local 不允许用户选）+ 参数 + 掩码回显 | `GET /settings/oss`、`PATCH /settings/oss`（`internal/handler/user_data.go:55,68`） | `storage-pane.tsx:14-84` 全字段 disabled；`AccountPorts` 无 storage 方法（`features/account/model/ports.ts:29-88`） | 无路由 / 表 / 合同 / 子包；`allow_user_s3` 未消费 | 缺 | 全链路：表（`user_oss_settings`）、合同、能力包子端口、装配、前端端口、门控；与凭证入库裁决强相关 | assets/account/assembly/web + 裁决 |
| 用户 OSS 连接测试（不落库，真实读写自检） | `POST /settings/oss/test`（`user_data.go:87`）；s3 需平台 `allowUserS3` | 无 | 无 | 缺 | 同 1.1 自检缺口的用户级版本；草稿测试；平台开关校验 | assets |
| 用户存储用量：`{usedBytes,totalBytes,baseBytes,purchasedBytes,nextExpiresAt,overLimit,overLimitSince,readOnlyAt,readOnly}` | `GET /resources/storage-usage`（`user_data.go:130-142`；`resources.ts:65-75`） | account 未消费配额；`app/adapters/assets-capability-ports.ts:268-277` 已把 `QuotaStatus` 映射到本地类型，但 `AccountPorts` 未暴露 | `GET /assets/quota`（`handler.go:132-133`）；缺 base/purchased 拆分、nextExpiresAt、readOnlyAt/readOnly | 部分 | ① 用量读模型补字段；② account 端口接入；③ 账本有效容量求和后才能给出 purchasedBytes/nextExpiresAt | assets + account/web |
| 用户扩容记录列表 | `GET /resources/storage-grants`（`storage_grants.go:13-25`） | 无 | 无 | 缺 | 账本读模型（同 1.3） | assets |

### 1.5 存储位置版本化（旧 `StorageLocation`，跨后台 / 用户两侧）

| 旧界面 / 数据 | 旧接口 / 表 | 新项目承接点 | 状态 | 后端缺口 | 归属 |
| --- | --- | --- | --- | --- | --- |
| 不可变存储地址：scope(platform/user)、owner、provider、locationDigest、valueJSON、testedDigest、testedAt、active；凭证可轮换；资源固定引用位置 ID（`models_platform.go:133-145`） | `storage_locations` 表；`ActivateStorageLocation`（`settingsapp/contracts.go:20`） | `storage.setting.*` 前缀键已在 policysettings catalog（`module.go:126`），但无管理面、无选中态、无 digest、无测试历史；资源表无 `storage_setting_id/provider/bucket/endpoint` 列 | 缺（骨架预留） | ① 位置版本化模型与表；② 资源绑定创建时位置；③ 签名 / 卸载按资源绑定位置解析（当前 `access.resolve` 走 StorageSetting→System 两级，`access/access.go:176-194`）；④ 切换厂商后历史资源可读 | assets + 裁决 |

---

## 2 逐缺口明细（按包分组）

### 2.1 `capability/assets/api` 合同与 DTO

**证据**
- `Resource` DTO 字段：`api/contract.go:396-437`（id/userID/kind/objectKey/storedBytes/ingestMode/playbackStatus/playbackObjectKey/uploadKey/createdAt/storageLocation/container/videoCodec/audioCodec/width/height/durationMillis/fastStart/needsTranscode/probedAt/probeError/trashedAt/deletionPending/deletionError）。
- `AdminResourceFilter`：`api/contract.go:281-291`（UserID/Keyword/Kind/Location/State/Scopes/Sort/Page/PageSize）。
- `AdminStorageStats` / `AdminResourceStat`：`api/contract.go:357-383`。
- `DeleteResult` / `ResourceOutcome`：`api/contract.go:497-506`、`232`。
- `QuotaChecker.GrantStorage`：`api/contract.go:135`。
- 管理面跨用户读取：`AdminResources.ReadResourceAsAdmin(ctx, resourceID)` 已声明（`api/contract.go:193`），handler 已落地（`handler.go:305-306,1142-1186`）；Range / attachment / mime 回写已在 admin 端点落地，缺口在整包内存读取与流式直出，不在端点本身。

**缺什么**
1. `Resource` 缺 `Provider / Bucket / MimeType / Size(原始字节) / PhysicalBytes / PublicURL / Status / ETag`；管理面列表、预览、统计都依赖这些事实。
2. `AdminResourceFilter` 缺 `Provider / Bucket / Status / UserQuery`（用户名称 join 所需的查询条件）。
3. `AdminStorageStats` 缺 `ByProvider / PhysicalBytes / LocalBytes / RemoteBytes / ReadyCount / UploadingCount / BlockedCount / OldestPendingOffloadAt / LastDeletionError / PendingOffloadBytes`。
4. `DeleteResult` 缺被引用资源的引用明细（`[]Reference{Kind, ID, Title}`）；当前只有 ID 列表。
5. 容量合同缺账本读写：`ListGrants(userID)`、`Grant(userID, GrantRequest)`、`Revoke(grantID, RevokeRequest)`；`GrantStorage` 语义需从「单行绝对额度」改为账本模型（或保留旧方法给兼容调用，另立账本端口）。
6. 存储设置 / 自检合同缺：`TestPlatformStorage(draft)`、`GetUserOSS / UpdateUserOSS / TestUserOSS`（是否建取决于裁决，见 §6）。
7. 访问模式缺 `mode=playback/thumbnail/download`（当前 `normaliseMode` 仅 file/playback 中 playback 已可落到对象键查找，但无独立投递语义；`access/access.go:196-209`）。

**建议补法**：先扩 `api/contract.go` DTO 与端口（纯类型 + 错误分类），再落 store/子包/HTTP；跨域只走 `api/`，不泄 ORM/表模型。**是否需迁移**：见 §4（Resource 事实列、账本表需要迁移）。**是否需裁决**：账本模型归属、用户 OSS 是否做，见 §6。

### 2.2 `capability/assets/quota` 容量账本

**证据**
- 表：`user_storage_grants(user_id PK, granted_bytes, created_at, updated_at)`（`migrations/00004_assets.sql:89-94`）；`user_storage_states(user_id PK, used_bytes, over_limit_since, updated_at)`（`00004_assets.sql:96-101`）。
- 有效额度子查询：`store/sql.go:194-206`（`granted_bytes > 0` 否则回退基础额度 `DefaultStorageGrantBytes`，`api/contract.go:28`）；upsert：`store/sql.go:220-222`（绝对覆盖）。
- 合同：`GrantStorage(ctx, userID, grantedBytes)`（`api/contract.go:135`）；HTTP：`POST /assets/admin/grants`（`handler.go:760-789`）。
- 宽限期骨架已在：`markOverLimitSQL/clearOverLimitSQL`（`store/sql.go:194-206`）；`QuotaStatus.GraceExpired`（`api/contract.go:542-552`）。

**缺什么**
1. **单行 → 多行账本**：有效容量 = 全局基础容量 + Σ(未撤销且未过期 grants)；当前是单行绝对值覆盖，撤销 / 到期 / 多笔叠加均无法表达。
2. 账本字段（对齐旧 `models_storage.go:15-33`）：`source(payment|admin)`、`payment_order_id`、`product_id`、`product_name`、`bytes`、`duration_days`、`starts_at`、`expires_at(NULL=永久)`、`revoked_at`、`revoked_by`、`revoke_reason`、`reference_key(unique)`、`note`、`created_by`、`created_at`。
3. **幂等**：支付回调与主动查单并发不得重复发放；`reference_key` 唯一约束。
4. **撤销端点**与撤销人 / 原因落库；到期不需要后台任务，查询时按 `expires_at` 过滤（旧仓语义）。
5. 7 天宽限期起点已记 `over_limit_since`；缺 `readOnlyAt/readOnly` 读模型（超限到期后进入只读的时点）。
6. 支付 / 计费发放对接：当前 `payment/checkout/checkout.go:150-157` 对 storage 商品拒售，注释明确等待 assets 发放端口；`Product.StorageBytes/StorageDays` 已预留（`payment/api/contract.go:250-251`）。

**建议补法**：新迁移重建账本表（§4.2）；`quota` 子包改写有效容量查询；assembly 把 assets 账本端口注入 payment/billing；订单完成后按 `reference_key=payment:<orderID>` 幂等发放。**是否需迁移**：是。**是否需裁决**：容量商品归属与发放编排与 04-billing-payment 报告对齐。

### 2.3 `capability/assets` 其余子包（ingest / catalog / deletion / offload / access / probe / store）

**ingest**
- 现状：预留 / 分片 / 完成 / 直传登记 / 取消齐备（`api/contract.go:33-140`；`handler.go:133-172`）。
- 缺口：① 新资源完成时落 `resources` 的 mime_type/size 等事实列（当前表无列）；② 远端大对象上传依赖整包内存（见 §3.1）；③ 预签名直传未做（是否做待裁决）。

**catalog**
- 现状：素材 / 文件夹 / 版本 / 表示 / 钉版本成型。
- 缺口：管理面资源页不依赖；列表读面缺口（旧仓 catalog list 端点）按既有 FE713 台账跟进，本报告不展开。

**deletion**
- 现状：封条 + 引用账本 + 删除 outbox（`migrations/00044_assets.sql:10-25`）；`POST /assets/admin/deletions/retry`（`handler.go:280-283`）。
- 缺口：无删除任务列表 GET（status/attempts/last_error/next_attempt_at/lease）；旧仓面板也只有只读告警，运营读面优先级 P1。

**offload**
- 现状：本地→对象存储 outbox / 租约 / 回退预算（`migrations/00004_assets.sql:42-58`、`00010_assets.sql:23-29`）；`POST /assets/admin/offload/drain`（`handler.go:284-287`）。
- 缺口：① 无待卸载 / 失败任务列表与重试详情；② 目的地当前按 `storage.system` 解析（`access/access.go:176-194`），缺 `storage.setting.<id>` 多桶路由；③ offload 摘要缺 oldestPending/pendingBytes/lastErrorCode。

**access**
- 现状：AES-GCM 密封描述符、`?d=` 回读、签发窗口 TTL（`access/internal/descriptor.go:37-148`）；`file/playback` 模式（`access/access.go:111-117,196-209`）。
- 缺口：① 无 CDN 签名 / 公网源站选择 / 强制下载头（旧 `delivery.go:18-50`、`objects.go` 签名族）；② 用户侧仅有签名读 URL、无文件直出端点；admin 端点 Range 为内存切片、非流式（见 §3.6）；③ 用户自带 OSS 凭证选择与资源固定位置未接入；④ 签名 URL 未带 provider 特定参数（s3Preset/pathStyle 等）。

**probe**
- 现状：纯 Go 媒体解析、持久化 probe 事实、回填扫描（`probe/probe.go`；`00010_assets.sql:11-22`）；远端经 `ReadHead` 有界读。
- 缺口：`playback_status/thumbnail_status` 列的生成管线（转码 / 缩略图）在本仓未见写入方；归属需全局确认（可能属其他域或后续能力），不在本报告裁定。

**store**
- 现状：资源 / 上传会话 / outbox / 账本 / 资产 SQL 可移植 `?` 占位（`store/sql.go:1-47`）。
- 缺口：① 管理面查询补 provider/status/用户 join、byProvider 聚合、最早待卸载时间、最后删除错误；② `Resource` 行字段扩展；③ PG 活库验证（S-04，见 §4 核销）。

### 2.4 `policysettings` 配置真源与校验

**证据**
- 键目录：`storageSystemKey="storage.system"`、`storageSettingPrefix="storage.setting."`（`module.go:33-35`）；内置 spec `module.go:125-126`；`allow_user_s3` bool seed `module.go:110`。
- 校验：`validateStorage` 严格 `{bucket, endpoint?, cdn_base_url?}`，未知字段拒绝（`module.go:676-687`）。
- 装配读取：`assembly/slice1.go:606-607`（`lookupFromPolicy(policy, "storage.setting.")`、`systemLookup(policy)`）。

**缺什么 / 冲突点**
1. **真源未裁决**：env 提供驱动 / 桶 / 端点 / 凭证；policysettings 提供桶 / 端点 / CDN。两份配置目前靠启动一致性校验兜底（§2.6），运行期写入目的地（infra Objects）与签名目的地（access）是否同源需要裁决定调。
2. **校验形状过窄**：若产品恢复多供应商 / 多投递参数，`kindStorage` 需扩展；当前 `DisallowUnknownFields` 会拒绝任何新增字段，不能把凭证 / 模式塞进 `storage.system`。
3. **`allow_user_s3` 无消费方**：仅 policysettings 自身与测试引用（`policysettings/api/contract.go:91`）；assets/account 未读。
4. 无测试元数据（testedDigest/testedAt）存储位置；旧仓在 `storage_locations`，现无表可落。

**建议补法**：配置真源裁决后（§6.1），扩 `KeySpec` 与校验器；不要把凭证塞进 `validateStorage` 形状。**是否需裁决**：是。

### 2.5 `cmd/server/infra` 驱动层

**证据**
- 工厂：`infra.NewStorage(cfg.Storage, localRoot, freeBudget)`（`main.go:114`）；`StorageConfig{Driver, S3}`（`infra/config.go:58-61`）；`S3Config{Endpoint,Region,Bucket,AccessKeyID,SecretAccessKey,Secure,PathStyle}`（`config.go:65-73`）。
- env 白名单：`config.go:117-124,131-139`；local 驱动禁止残留 S3 变量（`config.go:355-361`）。
- S3 实现：`NewS3Store`（`s3.go:35-64`）、`Put`（`s3.go:67-80`）、`Delete`（`s3.go:84-96`）、`Join`（`s3.go:102-152`）、`Read`（`s3.go:155-172`）、`ReadHead` Range（`s3.go:178-202`）、`Verify`（`s3.go:208-225`）。
- 本地：`LocalStore` Put/Read/ReadHead/Verify（`localfs.go:48-78,143-181,182-203`）。

**缺什么**：见 §3.1 驱动矩阵与 §3.6 流式 / Range；错误分类、重试、超时、连通性检查见 §3.3。

### 2.6 `assembly` / `cmd/server/main.go` 装配与一致性

**证据**
- 装配注入：`Objects/Local/SealKey`（`main.go:163-166`）；策略查找接入（`slice1.go:606-607`）。
- 一致性校验：`main.go:196` 调用；`checkStorageConsistency`（`main.go:300-329`）：local 时持久化桶/端点/CDN 必须为空（`316-317`）；s3 时 bucket/endpoint/CDN 双侧非空且不一致时 fail-fast（`320-327`）。

**缺什么**
1. **CDN 比对未覆盖投递参数**：CDN base URL 已纳入双侧非空比对（`301,326-327`）；缺口在 env 缺 CDN 变量时 policy 侧 CDN 单边留存不做空值约束，且 CDN 鉴权模式 / 强制 CDN / 私网代理等投递参数（§3.1.2）无比对落点。
2. 凭证真源：env-only；若裁决允许凭证加密入库，assembly 需注入 codec 与存取端口（当前 `CredentialKey` 只用于 mail，`main.go:50-52`）。
3. billing/payment 未注入 assets 账本端口（旧仓发放编排的装配缺口，见 §2.2）。
4. 启动期无驱动连通性探测；`NewS3Store` 不发网络请求，端点 / 凭证错误首个 IO 才暴露（`s3.go:33-35` 注释）。

### 2.7 迁移与表结构

详见 §4。当前 next 迁移号：**00074**（最高已用 `00073_logicalmodel.sql`；`migrations/` 内嵌按文件名升序，`migrations.go:34-40`）。

### 2.8 `foundation/credential` 复用评估

**证据**：AES-256-GCM、随机 nonce、版本前缀 `enc:v1:`、关联数据绑定（`credential.go:24,46-66,71-98`）；无密钥管理 / 轮换，key 由装配根注入。

**可复用点**：若裁决允许用户 OSS 凭证（或平台凭证轮换）加密入库，可直接 `Seal(key, association, secret)` / `Open`；association 建议按域 + 字段绑定（如 `user_oss_settings:<userID>`）。**限制**：当前无密钥轮换流程；`mail_config.password` 旧明文首次读取原地重加密的模式可参照。**是否需裁决**：凭证入库是否放开，见 §6.2。

### 2.9 前端承接点缺口（映射视角，不展开 UI 盘点）

- **admin**：`AssetAdminPort` 已含 listResources/storageStats/deleteResources/testPlatformStorage/readResourceFile（`ports.ts:153-167`）；缺 grants 读写、用户存储详情、撤销端口；`AdminResourceFilter` 类型未带 provider/status/bucket（`contracts.ts:279-283`）。
- **account**：`AccountPorts` 无 storage 用量 / 账本 / OSS 设置方法（`features/account/model/ports.ts:29-88`）；`storage-pane` 全 disabled（`storage-pane.tsx:14-84`）；`app/adapters/assets-capability-ports.ts:268-277` 已映射配额但未接进 account 端口。
- **admin 配置表单**：`STORAGE_FIELDS` 三字段（`registry.ts:224-228`）；`storage-access` 单开关（`registry.ts:234-236,845-855`）；缺模式 / 厂商 / 凭证 / CDN / 前缀 / 运行策略字段与自检历史回显。

---

## 3 后端支撑层缺口（第二层）

### 3.1 驱动注册与多供应商覆盖矩阵

> 口径（2026-12-21 用户更正）：旧仓六厂商（local / aliyun / tencent / qiniu / volcengine / s3）实现均为**已上线验证**，本报告不再使用「不确定 / 需实测 / 实测前置门」表述。移植方式：以旧仓 `backend/internal/storage` 为**只读参考**，按新仓架构重写为 `backend/cmd/server/infra` 驱动 + 配置预设 / 校验声明；**不搬旧代码结构、不复制旧包布局**。S3 兼容端点仅作为通用兜底通路；各厂商原生签名 / SDK 适配依据见 §3.1.1–3.1.4。SDK 取舍（是否继续引入旧仓同款厂商 SDK）见 §6.4。

#### 3.1.1 供应商覆盖矩阵

| 供应商 | 旧仓 SDK / 签名族（已上线，file:line） | endpoint / region 规则（file:line） | 新仓现状 | 缺口落点 |
| --- | --- | --- | --- | --- |
| local 本地卷 | 未启用远端 OSS（`Enabled=false`）走本地卷投递，无对象存储签名；本地落盘由资产落盘层承担（旧仓 `storage` 包内无独立 localfs 驱动文件） | `publicBaseUrl` 为浏览器访问根地址，local 模式必填并过公网根地址校验（`settings.go:28`；`write.go:126-131`） | 已有 `LocalStore`（`infra/localfs.go`） | 补 publicBaseUrl 校验接入与本地链接签发语义；RuntimePolicy 联动见 §6.7 |
| aliyun 阿里云 OSS | 原生 OSS **V1 签名**（HMAC-SHA1 + Base64），手写 HTTP，无 SDK：Put `objects.go:77-99`；Get Range `168-187`；预签名 GET `310-348`；请求构造 `NewOSSRequest:655-686`；Delete `721-737` | `OssBucketBaseURL`：非 localhost / 非 IP 时 virtual-hosted 拼桶名（`objects.go:688-711`）；endpoint 必填 http/https；Region 参与签名作用域 | 缺：仅 minio-go S3 通路 | 移植 V1 签名族到 infra（或裁决经 S3 兼容端点走 minio-go，旧仓原生 V1 行为见 §3.1.3）；endpoint 校验、桶名拼接规则 |
| tencent 腾讯云 COS | 官方 `cos-go-sdk-v5 v0.7.75`（`go.mod:16`）：`NewCOSClient` AuthorizationTransport `objects.go:585-593`；Put `354-369`；Get Range `400-415`；预签名 GET `447-479`；Delete `739-756` | `CosBucketBaseURL` 校验 host、禁认证信息 / 路径 / 查询 / 片段；`.myqcloud.com` / `.tencentcos.cn` 按 `cos.` 前缀拼桶名，桶不一致报错（`595-623`）；Region 为空时 endpoint 由 Region 生成 `cos.<region>.myqcloud.com`（`settings.go:74-76`） | 缺 | 移植 COS SDK 适配（或 S3 兼容端点）；签名 / 错误码 / 桶名校验规则 |
| qiniu 七牛 Kodo | 双通道：上传走 `go-sdk/v7 v7.27.0`（`go.mod:14`）FormUploader + PutPolicy 上传 token `objects.go:375-398`；私有读两套签名——Kodo 私有域名 `MakePrivateURLv2` `481-498`、S3 兼容域名 AWS SigV4 预签名 `506-537`；Delete `758-775` | `QiniuRegion` 区域映射 `568-583`；`QiniuS3Region` 从 endpoint 反查区域 `539-566`；S3 兼容 host `bucket.s3.<region>.qiniucs.com` `512` | 缺 | 移植上传 token 签名、私有 URL 签名族、区域归一化；CDN 鉴权 `qiniu` 模式专属 |
| volcengine 火山 TOS | 复用 AWS SigV4 S3 通路（`aws-sdk-go v1.45.5`，`go.mod:6`），**不引 TOS SDK**（`volcengine.go:12-14` 注释）；上传 / Range / 预签名 / 删除走 `s3.go:86-199` | 域名正则 `^(?:bucket\.)?tos-(?:s3-)?<region>\.(volces.com\|ivolces.com)`（`volcengine.go:19`）；Region 正则 `^[a-z0-9]+(?:-[a-z0-9]+)+$`（`:22`）；原生 / 桶域名换算 S3 兼容域名 `normalizeVolcengineTOSLocation:50-77`；`ValidateVolcengineTOSLocation` 只认官方域名、拒绝自定义域名（`:82-105`）；`ivolces.com` 内网域名浏览器不可达，`PublicOrigin` 排除（`delivery.go:46-48`；`volcengine.go:125-132`）；TOS 固定 virtual-hosted、清掉 sessionToken、pathStyle=false（`s3.go:66-70`；`rules.go:39-43`） | 缺 | 移植域名 / 地域归一化、内网端点排除、官方域名白名单；TOS 专用 S3 客户端约束 |
| s3 通用 S3 兼容 | AWS SigV4（`aws-sdk-go v1.45.5`）：`NewS3Client` 校验 Region/Bucket/AK/SK，非 AWS 端点默认 path-style（`s3.go:55-84`）；Put `90-125`；Get Range `127-149`；预签名 GET `155-183`（对齐签名时间窗保证 URL 稳定、DisableURIPathEscaping）；Delete `185-199`；sessionToken 经 `NewStaticCredentials` 第三参透传（`s3.go:65,75`） | `StandardAWSS3Endpoint` 判定 AWS 官方域名（`s3.go:38-45`）；`ValidateStorageEndpoint` 拒绝认证信息 / 路径 / 查询 / 片段，HTTP 仅放行内网白名单主机（`s3.go:24-36`）；S3 预设枚举 aws/r2/b2/rustfs/custom（`rules.go:118-124`）；预设默认 endpoint/region 回填在前端（01 报告 §2.1） | 已有 minio-go 通路，但无预签名 URL、无 sessionToken、无预设 / region 归一化 | 补齐 SigV4 预签名 GET（展示窗稳定 + CacheControl / Disposition 覆盖）、sessionToken、预设映射、endpoint 校验族 |

#### 3.1.2 共性投递与签名规则（旧仓已上线依据）

- **CDN 鉴权模式**：`DeliverySettings{CDNAuthMode, RequireCDN, AllowPrivateProxy}`（`delivery.go:12-16`）；`CDNAuthMode` 取值 `""` / `public` / `qiniu`，枚举校验 `rules.go:112-114`；`CDNEnabled` = 配了 CDNBaseURL 且模式为 public/qiniu（`delivery.go:18-23`）；`SignCDNURL`：public 拼裸 CDN 直链，qiniu 且厂商为 Kodo 走私有签名，其余报错（`delivery.go:30-40`）；`SignedCDNEnabled` 仅 qiniu + Kodo（`delivery.go:26-28`）。
- **公网源站选择 `PublicOrigin`**：Kodo 恒真（SDK 签的是公网 Kodo S3 源站，非上传端点）；TOS 内网域名（ivolces.com）排除；其余要求公网 HTTPS 且不在内网白名单（`delivery.go:42-50`；`s3.go:47-53`）。
- **强制下载头 / 文件名**：旧 `SignedOriginObjectDownloadURL`（源站直连 + `response-content-disposition`）与 `PublicCDNObjectDownloadURL`（CDN 裸链 + 同名覆盖参数）（`objects.go:256-281`）；文件名净化：反斜杠 / 斜杠替下划线、控制字符剔除、空名回退对象键基名（`objects.go:283-304`）。新仓 admin 文件默认 `inline`，`download=1` 已切 attachment（`handler.go:1161-1163`）；旧仓源站 / CDN 下载 URL 覆盖参数族未移植。
- **预签名 GET 稳定性**：签名起始时间对齐固定时间窗，同一对象同一窗内逐字节同址（浏览器 / 多标签 / 多实例缓存复用）；CacheControl 按剩余有效期回写 `private, max-age=<s>, immutable`（`objects.go:207-219`；S3 侧 `s3.go:171-178`）。
- **会话令牌 sessionToken**：旧仓 S3 通路经静态凭证第三参透传临时令牌（`s3.go:65,75`）；TOS 强制清空、不保存 S3 专用选项（`s3.go:66-70`；`rules.go:39-43`）。新仓 `credentials.NewStaticV4(..., "")` 不支持临时令牌（`infra/s3.go:55`）。
- **路径风格 pathStyle**：旧仓非 AWS 端点默认 path-style，TOS 固定 virtual-hosted（`s3.go:64-70`）；新仓 PathStyle 仅来自 env（`infra/config.go:72`），无运行期按 provider 预设。
- **错误分类 `ClassifyError`**：覆盖 aws-sdk-go `RequestFailure` / `Error`、自签 `HTTPStatusError`、COS `ErrorResponse`、Kodo `ErrorInfo`；超时 / 取消 / 网络原因逐层 OrigErr 取因；`Failure{Code, StatusCode, Transient}`，Transient 用于重试判断，鉴权 / 签名 / 桶不存在为 false（`errors.go:43-127`）；`ConnectionTestError` 按厂商把失败翻译成管理员可执行提示（超时 / 鉴权 / 桶不存在 / 限流 / 读回不一致，`location.go:96-147`）。
- **连接测试探针**：`VerifyConnection` 绕过 CDN（`CDNBaseURL=""`）只看源站，写 → Range 读 → 删；接受 206 与 200 两种响应（`location.go:45-93`）；测试针对**请求草稿**构造（`StorageSettingFromRequest(req, current)`），按 scope+actor 并发锁互斥（`application_location.go:48-69`）；通过后 upsert 存储位置并持久化 `TestedDigest/TestedAt`（`application_location.go:76-86`）；S3 关键配置必须先测通，digest 变化需重测（`RequireTestedS3Location:138-153`）。
- **归档凭证**：切换厂商时旧厂商 AK/SK 归档到 `ArchivedCredentials`，历史资源按厂商还原访问密钥；不删归档、切回时清除（`rules.go:79-89`；`location.go:165-179`）。
- **预签名 / 直传边界**：旧仓只有**预签名 GET**（展示 / 下载 / 服务端读取），**无预签名 PUT**；浏览器直传仅 Kodo 通路（上传 token + FormUploader，`objects.go:375-398`），S3/OSS/COS 上传均经应用服务端；`Join` 服务端拼接走单次 `PutObject`（见 §3.6）。移植时预签名面是否补 PUT 直传属 §6.5 流式路线裁决。

#### 3.1.3 各家移植依据与特殊坑（旧仓只读参考）

**local**
- 文件：`settings.go`（PublicBaseURL、NormalizeSettings 默认值）；`write.go`（本地模式校验）。
- 规则：未启用远端 OSS 时必须填 `publicBaseUrl` 并通过 `assets.ValidatePublicResourceBaseURL` 校验（`write.go:126-131`）；无对象存储签名；本地落盘由资产落盘层承担。
- 坑 / 注意：本地签名链接的 TTL 走 RuntimePolicy（`ProviderAccessURLTTL` / `AccessURLTTL`，`settings.go:40-46`），不要把本地路径暴露成公网可遍历目录。
- 新仓落点：`infra/localfs.go` 已具备读写；补 publicBaseUrl 校验接入与本地链接签发语义。

**aliyun 阿里云 OSS（原生 V1 签名）**
- 文件：`objects.go`（Put/Get/预签名/请求构造/Delete/BaseURL）；`errors.go`（HTTPStatusError 解析 XML `Code`）。
- 签名方式：OSS V1（`Authorization: OSS <AK>:<Signature>`），stringToSign = `Method\n\nContent-Type\nDate\n/<Bucket>/<ObjectKey>`；预签名 GET 用 `OSSAccessKeyId/Expires/Signature` 查询参数；`response-cache-control` / `response-content-disposition` 覆盖参数按字典序进 CanonicalizedResource、值不转义（`objects.go:327-339,680-684`）。
- 规则：endpoint 缺省补 `https://`；非 localhost / 非 IP 主机 virtual-hosted 拼桶名（`objects.go:688-711`）；endpoint 必须是服务根 URL。
- 坑 / 注意：① 旧仓刻意沿用 V1 签名以保持已有部署行为不变（`objects.go:72` 注释），移植时不要直接换成 SigV4；② 请求体必须 NopCloser 包装，避免服务端提前返回时 Transport 关闭调用方持有的文件句柄导致降级本地存储重读失败（`objects.go:661-670` 注释）；③ 404 删除不报错；非 2xx 读取错误体有上限 `ErrorBodyLimit`。
- 新仓落点：infra 新增 OSS V1 驱动（或在 §6.4 裁决后经 S3 兼容端点统一走 minio-go）；endpoint 校验族与桶名拼接规则进配置预设。

**tencent 腾讯云 COS（官方 SDK）**
- 文件：`objects.go`（NewCOSClient / Put / Get / 预签名 / Delete / CosBucketBaseURL）；`errors.go`（cos.ErrorResponse 分类）。
- 签名方式：SDK `AuthorizationTransport` 注入 SecretID/SecretKey；预签名用 `PresignedURLOptions` 显式对齐 AuthTime 起止，保证同窗口 URL 稳定（`objects.go:464-474`）。
- 规则：endpoint 校验 host、禁认证信息 / 路径 / 查询 / 片段；`.myqcloud.com` / `.tencentcos.cn` 域名按 `cos.` / `cos-internal.` / `cos-website.` 前缀拼桶名，其他主机必须已是 `<bucket>.` 前缀，否则报桶不一致（`objects.go:608-621`）；Region 缺省由 endpoint 生成（`settings.go:74-76`）。
- 坑 / 注意：① Range 不满足时 SDK 返回 416，旧仓按空流 + 416 透传（`objects.go:409-411`）；② 删除 404 不报错；③ 错误文案按状态码细分（400/422 请求拒绝、401/403 鉴权、404 桶不存在、429 限流、5xx 暂不可用，`location.go:115-131`）。
- 新仓落点：infra COS 驱动（SDK 取舍见 §6.4）；桶名 / endpoint 校验规则进预设；错误分类对齐 `errors.go` COS 分支。

**qiniu 七牛 Kodo（上传 token + 私有 URL 双签名）**
- 文件：`objects.go`（putQiniu / GetQiniu / SignedQiniuObjectURL / signedQiniuS3ObjectURL / QiniuS3Region / QiniuRegion / Delete）；`errors.go`（qiniu.ErrorInfo 分类）。
- 签名方式：上传 = PutPolicy（`Scope: <bucket>:<key>`，Expires 3600）+ AK/SK 签发上传 token，FormUploader 直传（`objects.go:383-394`）；私有读 = 私有域名 `MakePrivateURLv2`（带 Deadline）或 S3 兼容域名 SigV4 预签名（`objects.go:496-497,506-537`）。
- 规则：区域枚举 z0/z1/z2/na0/as0/cn-east-1/cn-north-1/cn-south-1/us-north-1/ap-southeast-1/cn-east-2/zhejiang2，S3 区域与 SDK Zone 两套映射（`objects.go:539-583`）；S3 兼容 host 固定 `bucket.s3.<region>.qiniucs.com`。
- 坑 / 注意：① 上传密钥 / Bucket / 对象键为空即报错；② 私有域名未绑定时浏览器不直连 S3 兼容地址，由后端代理读取（`objects.go:500-502` 注释）；③ 删除错误含 "no such" / "not found" 视为幂等成功（`objects.go:769-771`）；④ CDN 鉴权 `qiniu` 模式仅对 Kodo 生效，其他厂商选该模式报错（`delivery.go:35-39`）。
- 新仓落点：infra Kodo 驱动；上传 token 签发与私有 URL 签名族；区域归一化映射表；CDN 鉴权模式分支。

**volcengine 火山 TOS（S3 兼容 + 域名/地域归一化，无独立 SDK）**
- 文件：`volcengine.go`（域名 / 地域正则、解析、归一化、校验、内网判定、Region 反查）；`s3.go`（客户端约束）；`rules.go`（TOS 专用字段清零）。
- 签名方式：复用 SigV4 S3 通路；TOS S3 兼容域名按 virtual-hosted 访问 Bucket，不跟随通用 S3 对非 AWS 端点的 path-style 默认（`volcengine.go:12-14`；`s3.go:66-70`）。
- 规则：控制台原生域名 `tos-<region>.volces.com` 与桶域名保存时换算同地域 S3 兼容域名 `tos-s3-<region>.volces.com`，避免原生域名被当 S3 Endpoint 导致签名失败（`volcengine.go:16-18,50-77`）；只认官方域名，拒绝自定义域名（否则可绕过个人 S3 开关接任意 S3 服务，`volcengine.go:79-94` 注释）；Region 与域名地域必须一致（`volcengine.go:98-103`）。
- 坑 / 注意：① `ivolces.com` 为内网域名，浏览器不可达，`PublicOrigin` 直接排除（`delivery.go:46-48`；`volcengine.go:125-132`）；② 历史资源只记 Endpoint + Bucket，配置换地域后必须按资源域名里的地域签名（`volcengine.go:107-122` 注释）；③ TOS 固定长期 AK/SK，sessionToken 与 pathStyle 不落库（`rules.go:39-43`）。
- 新仓落点：infra TOS 驱动（走 S3 兼容通路）；域名 / 地域归一化与内网排除规则；官方域名白名单校验。

**s3 通用 S3 兼容（AWS SigV4）**
- 文件：`s3.go`（客户端 / Put / Get Range / 预签名 / Delete / endpoint 校验 / AWS 域名判定）；`errors.go`（awserr 分类）。
- 签名方式：SigV4 预签名 GET；`SignSDKRequestWithCurrentTime` 对齐签名时间窗；`DisableURIPathEscaping` 与 SDK 默认签名器一致（`s3.go:171-178`）。
- 规则：Region / Bucket / AK / SK 缺一不可（`s3.go:61-63`）；非 AWS 官方端点默认 path-style（`s3.go:64`）；HTTP 端点仅放行内网白名单主机（`s3.go:32-34`）；预设枚举 aws/r2/b2/rustfs/custom（`rules.go:118-124`）。
- 坑 / 注意：① 临时令牌 sessionToken 走静态凭证第三参，旧仓已支持；② 上传非 Seekable Reader 时按 `MaxBufferedUploadSize` 有界读入内存，长度不符报错（`s3.go:96-112`）；③ 416 按空流 + 416 透传（`s3.go:139-141`）；④ 404 删除幂等（`s3.go:192-194`）。
- 新仓落点：补齐预签名 URL 签发（展示 / 下载 / CacheControl 覆盖）、sessionToken、预设映射、endpoint 校验族；流式与 multipart 见 §3.6。

#### 3.1.4 驱动层尚未实现的协议 / 投递能力（新仓现状）

- CDN 签名：旧 `SignCDNURL`（public 直链 / qiniu 私有签名）；当前 `descriptor.go:207-214` 仅拼 CDN 根，无鉴权模式分支。
- 公网源站选择：旧 `PublicOrigin`（Kodo 例外、TOS 内网排除、HTTPS 判定，`delivery.go:42-50`）；新仓无对应选择规则。
- 强制下载头 / 文件名：admin 文件默认 `inline`、`download=1` 已切 attachment（`handler.go:1161-1163`）；旧仓源站 / CDN 下载 URL 覆盖参数族（`SignedOriginObjectDownloadURL` / `PublicCDNObjectDownloadURL`）未移植。
- 会话令牌（sessionToken）：新仓 `credentials.NewStaticV4(..., "")` 不支持临时令牌（`infra/s3.go:55`）。
- 多路径风格：PathStyle 来自 env（`infra/config.go:72`），无运行期按 provider 预设；旧仓非 AWS 端点默认 path-style、TOS 固定 virtual-hosted。

### 3.2 密钥加密与配置真源

- **现状**：平台凭证 env-only（`config.go:117-124`）；`foundation/credential` 已可复用（§2.8）；policysettings 不存任何密钥。
- **冲突**：用户自带 OSS 必须把用户凭证落到某处（旧仓 `user_oss_settings.ValueJSON` + 密文，`models_platform.go:122-129`；`settingsapp/contracts.go:22-25` SecretPort 加解密）；这与 2026-12-18「凭证只走 env」裁决直接冲突，必须先裁决（§6.2）。
- **配置真源**：桶 / 端点 / CDN 在 policysettings，驱动 / 凭证在 env；当前启动校验覆盖 driver/bucket/endpoint/CDN 双侧非空比对（§2.6），投递参数无比对落点。需裁决：驱动是否直接消费 policysettings 的 bucket/endpoint，env 只留凭证（旧建议路线）；或保持双源并补全比对与告警。

### 3.3 健康检查 / 自检

- **已有**：`Verify` 写→读回→删（`s3.go:208-225`、`localfs.go:182-199`）；HTTP `POST /assets/admin/storage/test`（`handler.go:303`）；按设计口径（`storage-s3-construction-2026-12-18.md §3`）探测对象与结论不落库。
- **缺口 / 待裁决**：① 旧仓加载态历史徽标（testedAt/testedDigest）是否回显——设计口径当前不持久化，回显历史属产品裁决（§6.4）；② 无按未落库草稿配置发起测试；③ 无启动期连通性探测；④ 自检错误未细分「凭证错 / 桶不存在 / 端点不可达 / 读回不一致」；⑤ 无并发锁与限流（旧仓 6 次/分 + 同一 actor 并发锁）。

### 3.4 配额与发放

- **已有**：预留 / 消费 / 日预算 / 超限宽限骨架（`store/sql.go:187-218`；`api/contract.go:542-552`）。
- **缺口**：单行绝对额度 → 多行账本（§2.2）；payment 存储商品拒售（`checkout.go:150-157`）；发放端口、幂等键、订单 / 商品关联、撤销 / 到期回收均未接。

### 3.5 迁移号段

- 已用：`00001`–`00073`（`migrations/` 47 个 .sql）；**下一可用迁移号 `00074`**。
- 建议编号归属：assets 域新迁移 `00074_assets.sql`（账本重建）；如位置版本化 / 用户 OSS 落地，顺延 `00075_assets.sql` 等；`ownership.txt` 同步登记。

### 3.6 流式 / Range / 预签名

- **现状**：`Put`/`Read` 整包 `[]byte`（`s3.go:67,155`；`localfs.go:48,143`）；`ReadHead` 有界 Range（`s3.go:178-202`）；`Join` 流式拼接但最终 `PutObject` 由 minio-go 内部分段（`s3.go:145-147`）。
- **缺口**：① 大对象整包入内存（数百 MB～GB 级 OOM/超时风险）；② admin 端点 Range 在内存切片（非流式，上限 16 MiB），用户文件端点无直出；③ 无预签名直传 / 直读；④ `Join` 未升级为真实 multipart（`CreateMultipartUpload` + `UploadPartCopy` 或等价服务端拼接）；⑤ 错误分类 / 重试次数 / 等待时间无可控注入测试，5xx/超时/取消路径未覆盖（S-07）。

---

## 4 旧债务 / 缺口现状核销表

### 4.1 债务台账 S-01 … S-08（`storage-s3-debt-ledger-2026-12-18.md`）

| ID | 原描述 | 当前状态 | 证据（HEAD） | 结论 |
| --- | --- | --- | --- | --- |
| **S-01** | 真实 S3 端点未联调；S3 连接测试端点未实现，前端 probe 禁用 | **部分关闭** | 后端自检端点 `POST /assets/admin/storage/test` 已落地（`handler.go:303-304`）；`Verify` 写读回删（`s3.go:208-225`）；前端 `testPlatformStorage`/`testStorageConnection` 已接线（`ports.ts:164`、`admin-capability-ports.ts:1745`）。S3Store 仍只在 httptest 假端点验证（不校验 SigV4）；无真实 provider 联调；结论按设计 §3 不落库，历史徽标回显待裁决（§6.4） | 后端自检闭环已建；真端点联调、草稿测试未做；历史持久化属设计裁决 |
| **S-02** | `Join` 未升级为真实 S3 multipart 会话 | **未动** | `Join` 仍 StatObject 求总长 → 顺序 Get → 单次 `PutObject`（`s3.go:102-152`）；无 `CreateMultipartUpload`/`UploadPartCopy`；超大对象分段失败重试 / 服务端 copy 未设计 | 未动 |
| **S-03** | `storage.setting.*`/`storage.system` 与驱动 env 双源缺启动期交叉校验 | **部分关闭** | `checkStorageConsistency` 已落地（`main.go:196,300-329`）：driver/bucket/endpoint/CDN 双向非空比对，local 禁止持久化远端桶/端点/CDN（`316-317`）。投递参数（鉴权模式/requireCDN/代理）无比对落点；凭证仍 env-only；配置真源未裁决 | 启动校验部分落地；投递参数比对/凭证/真源裁决未做 |
| **S-04** | PG 实库未跑（admin 新 SQL 仅 SQLite 验证） | **未动** | 本环境无 `BASHART_TEST_PG_DSN`/Docker；`pg_live` 标签用例未执行（沿用台账证据；closure 文档 `2026-12-21-admin-wiring-closure.md:42` B22 同口径） | 未动，需 PG 环境 |
| **S-05** | 前端未与真实后端联调；admin 资源列表批量删除 UI 禁用 | **部分关闭** | 批量删除已接真实端口 + 行选择 / 全选 / 二次确认 / 仲裁摘要（`admin-capability-ports.ts:1740-1742`；`registry.ts:1003-1007`；`docs/build/impl/2026-12-19-admin-settings-wiring/assets.md:14-23`）。项目规则不做 E2E（AGENTS §1.3）；真实信封 / 鉴权 / 错误分类仅单测假数据覆盖 | UI 闭环已建；真实联调按规则不做 |
| **S-06** | 对象写入仍是 `[]byte` 整包端口形状 | **未动** | `Put(ctx, key, data []byte)`（`s3.go:67`）；`Read` 返回 `[]byte`（`s3.go:155`）；`localfs.go:48,143` 同形；未扩流式 / 预签名 | 未动 |
| **S-07** | 真实 provider 差异与故障路径未覆盖（重试/超时/5xx/慢端点/取消）；假端点不校验 SigV4 与权限 | **未动** | `NewS3Store` 不做连通性检查（`s3.go:33-35`）；错误仅包 `ErrObjectStorage`（`s3.go:19,77,93,125,140,164,169,194,199`）；无可控重试 / 故障注入测试；minio-go 自带重试未注入验证 | 未动 |
| **S-08** | 其它 admin 配置对象与浏览器端到端未接通 / 未验证 | **部分关闭** | storage 表单 + resources 列表 / 自检已接真实端口（§0.1）；其余 admin 配置对象仍按各 lane 状态；项目规则不做浏览器 E2E；storage revision 冲突分支仅 adapter 单测覆盖 | 存储相关接线已收口；其余配置对象与 E2E 不在本轮 |

### 4.2 旧 recon P0/P1/P2 项核销（`01-storage-oss.md` §3.1–3.29）

> 状态：已有 / 部分 / 缺。证据为 HEAD 当前代码。

| recon 项 | 能力项 | 当前状态 | 证据 | 备注 |
| --- | --- | --- | --- | --- |
| 3.1 | 平台存储配置读取/保存（`storage.system` 严格校验） | 已有（形态缩水） | `policysettings/module.go:125,676-687`；装配 `slice1.go:606-607` | 仅 bucket/endpoint/cdn |
| 3.2 | 配置形状覆盖旧页全字段 | 缺 | 仅三字段；凭证 env-only；`allow_user_s3` 独立键无消费（`policysettings/api/contract.go:91`） | 见 §2.4 |
| 3.3 | 平台连接测试（PUT→Range GET→DELETE + testedDigest/timestamp） | 部分 | 自检端点 + 接线已有（S-01）；无 digest/time 持久化、无草稿测试 | §3.3 |
| 3.4 | 驱动 local + s3(minio-go) | 已有 | `infra/s3.go`、`localfs.go`；`config.go:58-73` | httptest 假端点 |
| 3.5 | 阿里云/腾讯/七牛/火山原生协议、CDN 签名、公网源站、下载头、TOS 专有 | 缺 | 旧仓六厂商为已上线验证实现，逐项依据见 §3.1.1–3.1.3；新仓仅 local/s3(minio-go)，原生签名族、CDN 签名、公网源站选择、内网端点排除、pathStyle/sessionToken/预设归一化均未移植 | §3.1 |
| 3.6 | 双源配置一致性 | 部分 | `main.go:300-329` | CDN 已双侧非空比对；投递参数未比对 |
| 3.7 | 上传预留/分片/合并/直传/取消 + 配额日预算 | 已有 | `handler.go:133-172`；`api/contract.go:33-140` | — |
| 3.8 | 资源访问：密封描述符 / resolve / 回读 / TTL；Range 流式 | 部分 | `access/access.go:94-139`；`descriptor.go:200-215`；admin 内存切片 Range 已有；CDN 签名 / 下载头缺 | playback 模式可落到对象键查找（`access.go:111-117`），投递语义仍缺 |
| 3.9 | 后台资源管理（列表/统计/删除）后端 | 部分 | `handler.go:297-302`；`api/contract.go:281-291,357-383` | 维度不足 |
| 3.10 | 筛选/统计维度对齐旧仓（provider/用户名/byProvider/oldestPending/lastError/uploading） | 部分 | `store/store.go:498-540`；`sql.go:40-47` | 缺 provider/用户 join/byProvider/任务级摘要 |
| 3.11 | 后台资源文件预览/下载 | 部分 | `handler.go:305-306,1142-1186` | Range 内存切片 / attachment / mime 已落地；缺流式与有界读 |
| 3.12 | 删除封条 + 引用账本 + outbox | 已有 | `00044_assets.sql:10-25`；`handler.go:280-283` | — |
| 3.13 | offload outbox/租约/探针候选/回退预算 | 已有（后端） | `00004_assets.sql:42-58`、`00010_assets.sql:23-29`；`handler.go:284-287` | 无任务列表 GET |
| 3.14 | Probe 纯 Go 解析 + 持久化 + 回填 | 已有 | `probe/probe.go`；`00010_assets.sql:11-22` | 转码/缩略图生成管线不在本域 |
| 3.15 | 配额读模型（used/granted/reserved/daily/overLimit/grace） | 已有（后端）；前端 account 未接 | `api/contract.go:542-552`；`app/adapters/assets-capability-ports.ts:268-277`；`AccountPorts` 未暴露 | §1.4 |
| 3.16 | 多行容量账本（来源/时长/到期/撤销/幂等/备注） | 缺 | 单行 upsert（`00004_assets.sql:89-94`；`sql.go:220-222`） | §2.2 |
| 3.17 | 后台用户存储面板 API（用量+grants+授予+撤销） | 部分 | `GET /assets/admin/quota`、`POST /assets/admin/grants`（`handler.go:276-279,745-789`） | 无列表/撤销/账本字段 |
| 3.18 | 支付/计费自动发放/回收容量 | 缺 | payment storage 商品拒售（`checkout.go:150-157`）；无 assets 发放端口注入 | §2.2 |
| 3.19 | 用户自带 OSS（路由/表/服务/门控/凭证加密） | 缺 | 无 `/settings/oss*`；`allow_user_s3` 无消费；`storage-pane` disabled；`AccountPorts` 无方法 | §1.4、§6.2 |
| 3.20 | 存储位置版本化（资源固定引用创建时位置） | 缺 | `storage.setting.*` 仅 catalog 骨架（`module.go:126`）；资源表无位置列 | §1.5 |
| 3.21 | 资源媒体事实持久化（mime/size/provider/bucket/public_url/status/error） | 部分 | probe 事实已落（`00010_assets.sql:11-22`）；缺 mime_type/size/provider/bucket/public_url/status | §2.1 |
| 3.22 | 访问签名面：`?d=` 之外的 Range 流式投递 | 部分 | 整包读 `ReadResource`；admin 有内存切片 Range，用户侧无直出端点 | §3.6 |
| 3.23 | 迁移与表 | 已有（单行 grants） | `00004/00008/00010/00044`；policysettings `00002` | 账本/事实列需新迁移 |
| 3.24 | 装配/路由：`/assets/` + `/assets/admin/`，策略接入 | 已有 | `slice1.go:606-608` | — |
| 3.25 | 前端 admin 存储表单 | 部分 | 三字段 + 自检已接；缺模式/厂商/凭证/前缀/策略/历史/回读校验 | §2.9 |
| 3.26 | 前端 admin 资源列表 | 部分 | list/stats/delete 已接；筛选/分页/预览/下载/统计卡片按 B10 部分透传；缺维度与文件预览闭环 | §1.2 |
| 3.27 | 前端 account 存储页 | 缺（外壳） | `storage-pane.tsx:14-84`；`ports.ts:29-88`；`unavailable` 回退无 storage | §1.4 |
| 3.28 | 前端 `capabilities/assets` 管理端口/适配器 | 部分 | `ports.ts:153-167`；缺 grants/用户存储/撤销/文件预览端口 | §2.9 |
| 3.29 | 前端 admin 端口注入与数据加载基础设施 | 已有 | `admin-capability-ports.ts`；`use-admin-data`；ConfigForm/ConfigList | 资源面板查询态需扩入参 |

---

## 5 补齐批次建议（P0/P1/P2，文件级、验收方式、依赖裁决）

### 5.1 P0 — 后台可用闭环（复用现有 assets 底座，不建 capability/storage）

| # | 缺口 | 归属 | 改动文件 | 迁移 | 风险 | 验收 | 裁决依赖 |
| --- | --- | --- | --- | --- | --- | --- |
| P0-1 | 管理面资源筛选/统计维度补齐：provider/bucket/status/用户查询；byProvider、ready/uploading/blocked、offload 摘要字段 | assets | `api/contract.go`（Filter/Stats/Resource DTO）；`store/store.go`（where/聚合）；`store/sql.go`（统计 SQL）；`surface/http/handler.go`（query 解析）；前端 `contracts.ts`/`ports.ts`/adapter | 否（纯读面，列引用先不扩表；缺事实列走 P1） | 低：只读查询，注意 SQL 可移植 `?` 占位与 PG 方言 | SQLite 实库 + 单测覆盖筛选/分页/聚合空表；admin 面板可按 provider/status 过滤、看到分组统计 | 无 |
| P0-2 | admin 文件预览/下载：Range 已内存切片、attachment 与 mime 回写已落地；残留缺口为整包入内存 → 流式 / 有界读 | assets + infra | `surface/http/handler.go`（`serveAdminResourceFile`）；`api.Objects`/store 读面按需要补有界读；infra 驱动补 Range 读（`ReadHead` 已具雏形） | 否 | 中：大对象不能整包入内存；先接有界读 + 206 | 窄测：预览图片/视频 206 分段；`download=1` 响应头 `attachment`；缺资源 404；大对象不整包入内存 | 无 |
| P0-3 | 配置双源一致性补全：CDN 双侧非空比对已落地；补单边留存约束与投递参数（鉴权模式/requireCDN/代理）比对；错误信息命名 env/policy 两侧 | assembly/main.go | `cmd/server/main.go:300-329`；`infra/config.go`（如需投递参数 env 占位，先裁决真源） | 否 | 低 | 启动分支：两源一致通过；bucket/endpoint/CDN 不一致 fail-fast；local 配持久化远端报错 | §6.1 真源裁决 |
| P0-4 | 自检收口：错误细分（凭证/桶/端点/读回不一致）、并发锁与限流；结论按设计 §3 不落库（历史徽标回显属 §6.4 裁决） | assets + infra | `infra/s3.go`/`localfs.go` 错误分类；`assets` 自检子包或 maintenance 接线；HTTP 响应分类化 | 否 | 低 | 假端点注入：凭证错/缺桶/500/读回不一致分别返回可读 reason；并发重复触发不写残留 | §6.4 |
| P0-5 | 被引用资源返回引用明细（kind/id/title） | assets | `api/contract.go`（Outcome/Reference）；`deletion`/`refs` 读取占用清单；handler 仲裁结果 | 否 | 低：引用账本已有（`00044_assets.sql:10-19`） | 删除受阻资源展示引用来源；与旧仓 blocked 明细等价 | 无 |

### 5.2 P1 — 容量运营闭环（需要迁移，影响支付/计费）

| # | 缺口 | 归属 | 改动文件 | 迁移 | 风险 | 验收 | 裁决依赖 |
| --- | --- | --- | --- | --- | --- | --- |
| P1-1 | 重建 `user_storage_grants` 为多行账本（字段见 §2.2）；旧单行数据迁一条 `source=admin` 记录；有效容量 = 基础 + 未撤销未过期之和 | assets | `migrations/00074_assets.sql`；`store/sql.go`（额度/账本 SQL）；`quota` 子包；`api/contract.go`；`handler.go`（admin grants 路由） | 是 | 中：额度计算改写，需防重复发放 / 超额；PG 活库验证 | 账本单测：多笔叠加、过期失效、撤销后重算；支付回调幂等（同 reference_key 不重复加额）；旧数据迁移正确 | §6.1 容量商品归属 |
| P1-2 | 容量运营 API/UI：`GET /assets/admin/users/{id}/storage`（usage+grants）、`POST /assets/admin/grants`（duration/source/note）、`POST /assets/admin/grants/{id}/revoke`；用户侧 `GET /assets/grants` | assets + web | `api/contract.go`；`surface/http/handler.go`；`quota`/新账本子包；前端 `AssetAdminPort`/account 端口 + 面板 | 随 P1-1 | 中：admin 鉴权已有（`AdminActor`）；撤销语义需二次确认 | admin 面板看到用量+记录、授予/撤销；用户侧看到自己的扩容记录 | 无 |
| P1-3 | 支付/计费发放对接：storage 商品订单完成后按 `reference_key` 幂等写入 assets 账本；assembly 注入端口 | payment/billing + assets + assembly | `payment/checkout` 解除 storage 拒售条件；`payment/api` 发放入口；`assembly/slice1.go` 注入 assets 账本端口；assets 账本 `Grant/Revoke` | 否（复用 P1-1 表） | 中：跨域编排需事务/幂等边界；退款回收规则需裁决 | 订单完成 → 账本出现 `source=payment` 记录；重复回调不重复加额；退款/回收路径可追溯 | §6.1 发放与回收边界 |
| P1-4 | 资源事实列补齐：mime_type/size/provider/bucket/public_url/status（至少后台列表/预览所需） | assets + store | 新迁移 `00075_assets.sql`；`resourceColumns`；ingest/catalog 写入方；DTO 透出 | 是 | 中：`storage_location` 语义与旧仓不同名，迁移需显式映射，不混用 | 列表展示 mime/大小/位置；预览取到正确对象 | 无 |
| P1-5 | 运营读面：offload/deletion 任务列表（status/attempts/last_error/next_attempt_at） | assets | `api/contract.go`；store 查询；`handler.go` 新增 GET；前端告警条接线 | 否 | 低 | 后台查看待卸载/失败任务与最后错误；重试走既有 drain/retry | 无 |

### 5.3 P2 — 用户自带 OSS、多供应商与流式（配置 / 凭证裁决先行；多供应商驱动为明确施工项）

| # | 缺口 | 归属 | 改动文件 | 迁移 | 风险 | 验收 | 裁决依赖 |
| --- | --- | --- | --- | --- | --- | --- |
| P2-1 | 用户自带 OSS 全链路：`user_oss_settings` 表、合同、子包/端口、装配、前端 account 端口与门控、`allow_user_s3` 消费 | assets/account/assembly/web | 新迁移；`capability/assets/` 新子包（建议 `storageprofile` 或 `oss`，遵守平铺 S1）；`surface/http` `/assets/settings/oss` GET/PATCH/POST test；`AccountPorts` + adapter | 是 | 高：凭证入库冲突；多位置签名；旧仓行为仅作参照 | 用户可保存/测试自己的 OSS；平台开关关闭时不可用；资源按绑定位置读写 | §6.2 凭证入库；§6.3 位置版本化 |
| P2-2 | 存储位置版本化：`storage_locations`（scope/owner/provider/digest/valueJSON/testedDigest/testedAt/active）；资源绑定创建位置；签名/卸载按位置解析 | assets | 新迁移；子包；access 解析改写；资源表位置列 | 是 | 高：影响签名/卸载/删除全链路；切换厂商历史资源可读 | 位置轮换不影响旧资源；测试 digest 可回显 | §6.3 |
| P2-3 | **多供应商驱动移植（明确施工项，非「实测后再定」）**：以旧仓已上线实现为只读参考，在 `infra` 落地 local/aliyun/tencent/qiniu/volcengine/s3 六通路；补齐签名族（OSS V1 / COS SDK / Kodo 上传 token + 私有 URL / TOS SigV4 / S3 SigV4）、region/endpoint 归一化、内网端点排除、pathStyle/sessionToken/s3Preset；CDN 签名 / 公网源站 / 强制下载头 | infra + assets | `infra/` 新驱动文件（按厂商或协议族拆分，遵守 S1 一轴一文件）；`ObjectStore` 端口扩展；access 投递语义；配置预设 / 校验声明（声明单一真源，不另写第二份映射） | 否 | 高：协议差异、凭证与错误码；SDK 取舍（旧仓 aws-sdk-go v1 + qiniu go-sdk v7 + cos-go-sdk-v5，新仓当前仅 minio-go，是否引入厂商 SDK 见 §6.4）；配置形状依赖 §6.1 真源裁决与 §6.2 凭证裁决 | 每家通路读写 / Range / 预签名 / 删除通过窄测；故障分类可读；旧仓已知坑（ivolces 内网、TOS 域名换算、Kodo 双签名、OSS V1 覆盖参数字典序、COS 416 透传）在测试夹具覆盖 | §6.1 配置真源；§6.2 凭证入库；§6.4 SDK 取舍 |
| P2-4 | 流式端口 / 真实 multipart / 预签名直传 | assets + infra | `api.Objects` 流式化（`io.Reader`+size 或分片 API）；`Join` multipart；预签名端点；LocalStore/S3Store 同步 | 否 | 高：端口形状变更面广；先按真实大对象占比裁决必要性 | 100MB+ 级内存基准不 OOM；分片失败可中止清理；context 取消可中断 | §6.5 流式路线 |
| P2-5 | PG 活库验证（S-04）；S-07 故障注入（凭证错/缺桶/5xx/超时/取消） | assets + infra | `pg_live` 用例；驱动错误分类与重试注入测试 | 否 | 低 | PG 全绿；故障路径分类与日志可观测 | PG 环境 |

---

## 6 待裁决事项

### 6.1 存储配置真源与发放编排
- **问题**：桶/端点/CDN 留在 policysettings，驱动/凭证在 env；运行期写入目的地（infra Objects）与签名目的地（access）是否必须同源？建议路线：驱动直接消费 policysettings 的 bucket/endpoint，env 只留凭证；或保持双源并补全比对/告警。
- **连带**：容量商品归属、发放与退款回收边界（payment 完成 → assets 账本；退款/过期是否回收、如何回收）需与 04-billing-payment 报告对齐。
- **需要输出**：真源选型结论；env/policy 字段归属表；发放/回收状态机。

### 6.2 凭证加密入库（与 2026-12-18「凭证只走 env」裁决冲突）
- **问题**：平台凭证可维持 env-only；但用户自带 OSS 必须落用户凭证（旧仓密文存 `user_oss_settings`）。`foundation/credential` 已具备复用条件（§2.8），但密钥轮换流程缺失。
- **选项**：① 本轮不做用户 OSS，维持 env-only；② 用户 OSS 凭证加密入库（`enc:v1:` + association 绑定），平台凭证仍 env；③ 平台凭证也允许加密入库并轮换。
- **需要输出**：哪些凭证可入库、加密/轮换/撤销方案、association 绑定口径、密钥来源。

### 6.3 存储位置版本化是否落地
- **问题**：旧仓 `storage_locations` 不可变地址 + 资源固定引用；当前 `storage.setting.*` 仅骨架。是否恢复多位置（平台多桶 / 用户自带 / 厂商切换历史可读）？`storage.system` 与位置表的真源关系如何避免两处配置？
- **需要输出**：位置模型、资源绑定字段、签名/卸载解析规则、迁移策略。

### 6.4 供应商驱动范围、SDK 取舍与探测历史回显
- **背景口径**：旧仓六厂商实现均为已上线验证（依据见 §3.1.1–3.1.3）。新仓移植以旧仓为只读参考，按 `infra` 驱动 + 配置预设 / 校验声明重写，不搬旧代码结构；S3 兼容端点作为通用兜底通路，不以真实端点联调作为施工前置门。
- **待裁决 1：SDK 取舍**。旧仓引入三家 SDK——`aws-sdk-go v1.45.5`（S3/TOS SigV4）、`qiniu/go-sdk/v7 v7.27.0`（Kodo 上传 token + 私有 URL）、`cos-go-sdk-v5 v0.7.75`（COS）；新仓当前仅 `minio-go v7.4.1`。移植时各厂商原生协议是继续引入旧仓同款 SDK，还是在 minio-go 之上以 HTTP 直签补齐原生签名（OSS V1 / COS 签名 / Kodo 私有 URL），需给出结论；不引第二套 S3 SDK 的既有纪律如何适用于厂商 SDK 一并明确。
- **待裁决 2：前端支持清单**。恢复旧仓六模式（local/aliyun/tencent/qiniu/volcengine/s3），还是收口 `local | s3`（TOS/COS/Kodo/OSS 走 S3 兼容端点）；与 §6.1 配置真源、§6.2 凭证入库结论联动。
- **待裁决 3：探测历史**。按设计 §3 探测对象与结论不落库；旧仓加载态 `testedAt/testedDigest` 徽标是否回显？选项：不展示 / 后端补存测试摘要 / 前端只展示本次会话结论。需要输出：历史结论存储口径与回显形态。
- **需要输出**：支持清单、SDK 取舍结论、每家驱动落点文件、历史结论存储口径与回显形态。

### 6.5 流式端口与大对象路线
- **问题**：`Put/Read` 整包 `[]byte`；大对象是走流式端口、真实 multipart，还是预签名直传（不经应用内存）？是否需要服务端 copy 拼接降低出流量？
- **需要输出**：端口形状（`io.Reader`/分片/预签名）、阈值与基准、Local/S3 同步范围。

### 6.6 `allowUserS3` 页面归属与读取出口策略
- **问题**：旧仓开关合并在 OSS 配置页同一表单；新仓拆为 `storage` / `storage-access` 两个菜单对象（`registry.ts:829-855`），验收形态是维持两对象还是合并回一页两分区？
- **连带**：旧 `cdnAuthMode`（public/qiniu）、`requireCDN`（严格不回源）、`allowPrivateProxy`（模型输入代理读私有源站）属读取出口策略；新仓设置形状无对应字段，需裁决归读取出口合同还是平台策略键。

### 6.7 RuntimePolicy 设置族是否保留
- **问题**：旧仓 `RuntimePolicy`（传输超时 / 访问 URL TTL / 厂商访问 URL TTL / 最大缓冲上传 / 错误体上限）独立于 OSS 表单；新仓注册表有 `RUNTIME_POLICY_FIELDS`（JSON 文本字段）。需裁决该设置族是否在本轮存储范围内补齐，还是另立条目（旧 OSS 页面本身未暴露这些字段）。

### 6.8 转码 / 缩略图 / playback 管线归属
- **问题**：`resources.playback_status/thumbnail_status` 列存在，但本仓未见生成写入方；旧仓 ffmpeg 转码 / 缩略图能力由哪侧承接（本域子包 / 其他域 / 后续能力）需全局确认。
- **需要输出**：管线归属、触发时机、与 probe 事实的边界。
