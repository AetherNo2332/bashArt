# 架构裁决：存储配额独立能力包 `capability/storagequota`（2026-12-22）

> 性质：架构裁决（替代 2026-12-21 Q8「配额/账本留在 `capability/assets`」的结论）。上游设计：`admin-storage-oss-parity-and-extension-2026-12-21.md` §5 Q8、§8.1；真相以本文件 + 代码为准。

## 1. 背景与触发

2026-12-21 原裁决把容量账本（`user_storage_grants` 多行账本、`user_storage_states` 宽限期、`upload_reservations` 预约）留在 `capability/assets`（`assets/quota` 子包 + `assets/store`）。2026-12-22 用户裁决**变更 Q8**：**用户存储配额必须脱离 assets，独立成一个能力包并独立演进**。理由：assets 代表多媒体资产域；存储容量/配额是横切能力轴，后续 billing / payment / account / admin（以及其它写对象的域）都会消费，不应让它们依赖资产域。

配套口径（同日已拍板）：用户自有 OSS 位置落盘资源**不计入账号配额**；账号已用容量 / 超额判定 / 宽限期只读门槛只统计落在平台位置的 `ready` 资源；管理面总量指标（逻辑字节、byProvider）仍含用户 OSS 资源。

## 2. 裁决

1. **新建独立能力包 `backend/capability/storagequota/`**（Go import path `bashart/backend/capability/storagequota`）。
   - 命名取舍：选 `storagequota` 而非 `quota`——「quota」过泛（积分/并发/模型配额等均可叫 quota，会诱发跨轴堆积）；`storagequota` 精确表达唯一能力轴「存储容量配额」，且避免与已否决的 `capability/storage`（对象存储驱动/服务）混淆。禁止再建 `capability/storage`。
2. **唯一能力轴与不变量**：存储容量这一条轴的合同与唯一账本——
   - 基础容量（全局基础 + 生效 grants 之和：`source=payment|admin`、订单/商品快照、bytes、durationDays、startsAt、expiresAt（NULL=永久）、撤销人/原因、幂等 `reference_key` UNIQUE）；
   - 有效容量 / 已用容量计算（已用只统计平台位置 `ready` 资源；排除 `storage_locations.scope='user'` 绑定的资源；历史空 `storage_location_id` 计入平台）；
   - 预约 / 确认 / 释放（upload reserve / complete / delete 的用量口径、日上传预算 `DailyUploadMB`、单文件上限 `ResourceUploadMB`、上传准入 `stored + pending < limit`）；
   - 超额标记 `overLimitSince`、7×24h 宽限期、`graceExpired` / 只读判定（判定结果由调用方/HTTP 中间件消费，本包不依赖 HTTP 框架）；
   - 管理面读模型（`AdminStorageOverview`：已用/预留/有效/基础/账本）与用户面读模型（`GET` 自己账本）。
   - 不拥有：对象字节本体、资源元数据/mime/位置（assets）；价格/订单/支付（payment/billing）；策略键存储（policysettings，经窄端口注入）。
3. **表所有权随包迁移**（项目未上线、无存量，按「未发布迁移可直接改」处理，不留 legacy 兼容层）：
   - `user_storage_grants`、`user_storage_states`、`upload_reservations` → owner `storagequota`；
   - 迁移文件按 G6 口径（文件名 owner 必须等于表 owner）：从 `00004_assets.sql` 移除上述三张表的建表；`00074_assets.sql` 改名为 `00074_storagequota.sql`（直接建最终多行账本 + states + reservations，不再做旧单行 COPY）；`00074` 的 legacy 单行迁移语义随未上线无存量取消；
   - `resources`、`resource_deletion_jobs`、`resource_offload_jobs`、`chunk_upload_sessions`、`assets`、`storage_locations`、`user_oss_settings`、`storage_migration_jobs` 仍归 `assets`。
   - `migrations/ownership.txt` 同步改属主。
4. **依赖方向（§3.3 对齐优先）**：
   - `storagequota` **不 import assets**（也不 import payment/account/admin 实现）；仅可 import `foundation/*` 与（如需）`policysettings/api` 合同；默认实现通过 `api/deps.go` 的窄端口注入（基础容量读取、时钟、ID）。
   - `assets` 在自己的 `api/deps.go` 声明窄端口（或直接别名 `storagequota/api` 合同，按 §3.3）：ingest/deletion/offload 上报字节变化（reserve/commit/release/reconcile）并查询是否超额/只读；由 `assembly/` 注入。`assets` 不再持有 grants 表 SQL、状态表 SQL、reservation SQL 与 `quota` 业务规则。
   - `payment` 的发放端口从「assets 账本」改指向 `storagequota` 合同（`IssueGrant`；`reference_key=payment:<orderID>` 幂等；退款回收调用 `RevokeGrant`），assembly 只做 DTO 映射 + 单行转发；`payment/api/deps.go` 仍只声明支付域自有类型。
   - `account` 用量读模型、`admin` 存储面板改为对接 `storagequota` 的读面（HTTP/端口）。
   - 跨域装配只在 `assembly/`；不允许 `assets ↔ storagequota` 互相 import 实现。
5. **HTTP 归属**：配额/账本的 HTTP 端点由 `storagequota/surface/http` 提供，路由前缀 `/storage-quota`：
   - 用户：`GET /storage-quota/grants`（自己账本）、`GET /storage-quota/status`（用量/额度/只读态，可选）；
   - 管理：`GET /storage-quota/admin/users/{id}/storage`、`POST /storage-quota/admin/users/{id}/storage-grants`、`POST /storage-quota/admin/users/{id}/storage-grants/{grantId}/revoke`；
   - 原 `/assets/grants`、`/assets/admin/users/{id}/storage*` 端点移除（未上线无兼容层）；前端 `web/src/capabilities/assets/*` 里的配额/账本合同迁移到新前端能力包 `web/src/capabilities/storage-quota/`（或按现有前端能力包组织约定命名），`features/admin` 用户存储面板、`account`/`StoragePane` 只换端口与路由，页面保持可用。
6. **quota 判定口径（随包落地）**：
   - 有效容量 = 基础容量（默认值 + policysettings 注入策略值，按现有基础容量来源迁移）+ 生效账本行 bytes 之和；
   - 已用 = 该用户 `ready` 且 `ingest_mode IN ('store','direct_mirror','')` 的资源，按物理对象去重，**且仅统计落在平台位置的资源**（`storage_location_id` 为空或指向 `storage_locations.scope='platform'`）；指向 `scope='user'` 的资源不计入配额；
   - 超额 → 记录 `over_limit_since`（首次观察，管理端 observe=false 不写）；`graceExpired = now - overLimitSince >= 7d`；`readOnly` 由调用方决定拦截语义（GET/HEAD/OPTIONS/DELETE 与豁免路径放行由 HTTP 层/装配处理）；
   - `overLimit` 标记/清除 SQL 也必须走净口径（不得用含用户 OSS 的 gross used 比较）。

## 3. 结构（目标态）

```text
backend/capability/storagequota/
├── api/                 # contract.go / deps.go / errors.go / contracttest/
├── facade.go 或 <sub>.go # 唯一 New(deps)；门面只别名/单行转发
├── module.go            # New(deps) (*Module, error)
├── quota/               # 有效额度/宽限/只读判定（原 assets/quota 迁入，纯求值 + internal）
├── ledger/              # grants 账本 + 状态/预约 store（平铺子包，或 store/ 承载 SQL）
├── store/               # 持久适配（user_storage_grants / user_storage_states / upload_reservations）
└── surface/http/        # /storage-quota 路由（admin + 用户）
```

（具体子包切分由施工批按 S1–S6 落定；不得建 `domain/application/adapters` 分层目录。）

## 4. 消费方接线矩阵

| 消费方 | 原来 | 现在 |
| --- | --- | --- |
| assets ingest | 调本包 quota.Reserve/Commit + store 写 reservations | 经 `assets/api/deps.go` 窄端口 `StorageQuota` 调 `storagequota` 合同；assembly 注入 |
| assets deletion / offload | 更新 states/账本 | 经窄端口上报 release/reconcile |
| payment | 注入 assets 账本端口（`paymentStorageGrant`） | 注入 `storagequota.IssueGrant`（adapter 在 assembly；`payment_order_id/product_id/product_name` 回填保留） |
| account 用量 | assets API | `storagequota` 读面 |
| admin 存储面板 | `/assets/admin/users/{id}/storage*` | `/storage-quota/admin/users/{id}/storage*` |
| 前端 | `capabilities/assets` 合同 + admin 面板 | 新前端能力包合同/适配器；页面不改业务语义 |

## 5. 后果与债务

- 原 2026-12-21 Q8 结论作废；`AGENTS.md` §2 能力包清单后续需要新增 `storagequota`（由集成者在合并时同步）。
- 迁移表数量与文件名变化：`00074_storagequota.sql`；`cmd/server` 启动迁移校验、migrations 测试清单、`ownership.txt` 同步更新。
- 遗留：退款/过期回收链路（payment 无退款路径）、PG 活库验证（无 DSN）、前端 StoragePane 用户 OSS 设置（另批）。