# assets 能力包定位裁决（2026-12-22，Q8 配套）

> 背景：2026-12-22 用户裁决把存储配额从 `capability/assets` 拆出为独立能力包 `capability/storagequota`（见 `storage-quota-capability-2026-12-22.md`）。本文件固定拆分后 `assets` 的定位与边界，供后续域包/能力包/前端消费方对照。代码依据（现状复核）：
> - `backend/capability/assets/api/contract.go` / `api/deps.go`：已无配额账本 DTO（Grant/IssueGrantRequest/AdminStorageOverview/DefaultStorageGrantBytes 等已删除），保留资源、catalog、上传/ingest、访问、位置、OSS 设置合同；`Deps` 新增窄端口 `StorageQuota`（Status/ReserveUpload/ReleaseUpload/CommitUpload/ReclaimUsed，本地镜像 DTO，assets/api 不 import 兄弟 api）。
> - `backend/capability/assets/module.go`：`New(assetsapi.Deps)` 缺 `StorageQuota` 即 fail-closed；导出 `UserScopeBoundBytes(ctx,userID)` 供 storagequota 净口径排除。
> - `backend/assembly/slice1.go`：`assetsQuotaAdapter`（storagequota.Module → assetsapi.StorageQuota + guard Quota，单行转发）、`storageExclusionAdapter`（assets.UserScopeBoundBytes → storagequotaapi.UsageExclusion）、`paymentStorageGrant`（payment → storagequota.IssueGrant）。
> - `backend/capability/storagequota/**`：不 import assets，只读 `user_storage_grants`/`user_storage_states`/`upload_reservations` 三表；对 assets 的资源事实经注入的 `UsageExclusion` 端口询问。

## 1. 定位

**`assets` 是「业务域包」与「基础/底层能力包」之间的媒体资产能力层（能力概念中间层）**：它是跨业务域复用的**媒体资产能力包**，不是在业务域。

- 上承业务域（`modules/canvas`、`drama`、`ecommerce`、`workbench`、agent 等）：业务域只经 `assets/api` 使用媒体资产；业务语义、顺序与补偿留在业务域。
- 下接基础/底层能力：对象存储驱动与厂商协议在 `cmd/server/infra`；容量/配额在 `capability/storagequota`；价格/订单/退款在 `billing`/`payment`；鉴权在 `authz`/`identity`；任务幂等在 `task`。`assets` 通过自身 `api/deps.go` 窄端口消费这些底层能力，由 `assembly/` 注入实现，不 import 兄弟 capability 实现。

**一句话**：媒体资产「有什么、放哪、怎么取、何时删/迁」归 assets；「对象存储协议怎么写、容量够不够、钱怎么算、谁能看」不归 assets。

## 2. 职责边界（核对代码后定稿）

### 2.1 assets 拥有
- **媒体文件生命周期与业务表达**：上传/ingest（分片会话、`uploads/reserve|chunk|complete`、取消释放）、register、probe 元数据（尺寸/时长/mime/媒体事实列）、资源状态（ready/uploading/blocked）。
- **catalog / 版本 / pin**：资产（asset）、版本（version）、representation（缩略图/派生表示）与 pin 语义。
- **引用校验与删除保护**：资源被引用不可删、待重试删除保护、删除审计与回收。
- **deletion / offload 任务**：`resource_deletion_jobs`、`resource_offload_jobs` 与运营读面（offload-jobs/deletion-jobs）。
- **访问 URL 签发与投递**：读/下载/投递（attachment、Content-Type、Range 切片、强制下载头）与本地/远程对象读取；只经注入的 `ObjectStore`/`LocationResolver` 端口拿字节，不碰具体厂商 SDK/签名实现。
- **存储位置快照与写入路由/按位置解析**：`storage_locations` 不可变快照、`resources.storage_location_id` 绑定、位置激活/引用保护；平台位置与用户 OSS 位置（`user_oss_settings` append-only 版本）→ 写入路由 `RouteDecision`（user OSS → platform → local，启用不完整 fail-closed 不回落）；位置解析器按资源绑定位置解析、缺凭证分类错误不静默回落；纯口径读取 `UserScopeBoundBytes`（本域表）供 quota 排除。
- **格式与媒体事实列**：`mime_type/size_bytes/provider/bucket/public_url/status` 事实列与 admin 资源总量统计（含全部位置）。

### 2.2 assets 不拥有
- **对象存储协议/驱动与厂商签名**（`cmd/server/infra`：local、S3 兼容、阿里云 OSS V1 签名、腾讯 COS、火山 TOS、七牛 Kodo 及内网端点/区域归一化/预设）。
- **存储容量、配额账本、有效容量、宽限期只读与容量策略**（`capability/storagequota`：基础容量+grants 账本+容量策略+预约/确认/释放+宽限只读+管理/用户读模型）。
- **价格 / 订单 / 退款**（`billing` / `payment`）；payment 经 assembly 注入端口在订单完成后按 `reference_key=payment:<orderID>` 幂等发放 grant，不直接调 assets。
- **鉴权与身份**（`authz` / `identity`）：assets 端口只收调用方/权限结果，不自造 owner/tenant 判定。
- **工具/任务幂等/上游模型**（`task` / `generation` / `logicalmodel` 等）。

## 3. 依赖方向（硬约束）

```text
业务域 modules/{canvas,drama,ecommerce,workbench,...}  ──▶  assets/api         （契约边）
业务域 / assets / storagequota / payment                ──▶  assembly 注入      （注入边，实现只在 assembly/surface/store）
assets ──▶ 仅经自身 api/deps.go 窄端口消费 storagequota / task / authz / ...（由 assembly 注入；不 import 兄弟 capability 实现）
assets ──▶ 仅经注入的 ObjectStore / LocationBackendResolver 端口拿/发对象（不直接碰 cmd/server/infra 驱动实现）
storagequota ──✕──▶ assets        （禁止；净口径排除经 storagequotaapi.UsageExclusion 端口由 assembly 注入 assets.UserScopeBoundBytes）
payment ──▶ 仅经自身 StorageGrant 端口（字段对齐 storagequota IssueGrantRequest，assembly 映射转发）
```

禁止事项（评审即拒）：
1. **禁止把业务编排放进 assets**：多步业务流程、跨能力顺序/补偿（先 A 后 B、B 失败退 A）归业务域。
2. **禁止把存储基础设施语义塞回 assets**：容量/配额/账本/宽限期只读/容量策略（归 storagequota），驱动/厂商签名/端点规则（归 infra），价格/订单/退款（归 billing/payment），鉴权判定（归 authz/identity）。
3. **禁止第二条账/第二份策略**：assets 不缓存/不重算上上限、宽限、日预算、准入规则；只把端口返回的分类错误映射为对外 HTTP 状态（业务表面口径）。
4. **禁止反向依赖与表越权**：assets store 不读写 quota 三表（守卫 G6-sql-owner）；storagequota 不读 `resources`/`storage_locations`（经注入端口）。
5. **禁止在 assets 内 import 兄弟 capability 实现或 `cmd/server/infra` 具体驱动**；DTO 不下沉 `foundation/`。

## 4. 与相邻能力包的接缝

| 消费方 | 接缝 | 说明 |
| --- | --- | --- |
| 业务域（canvas/drama/...） | `assets/api` | 只调用资源/上传/catalog/访问等资产能力；不直接调 storagequota |
| `storagequota` | `storagequota/api` 合同 + 注入 `UsageExclusion` | 配额是独立能力轴；`assets.UserScopeBoundBytes` 只提供净口径排除的只读事实 |
| `payment` | payment 自有 `StorageGrant` 端口 → assembly `paymentStorageGrant` → storagequota `GrantAdmin.IssueGrant` | `reference_key=payment:<orderID>` 幂等；重复发放归一为已发放成功；不经过 assets |
| `admin`（前端/后端） | assets HTTP（资源/统计/位置/OSS 设置/任务）；storagequota HTTP `/storage-quota/**`（配额概览/发放/撤销/容量策略） | 管理面按归属拆面，不混路由 |
| `cmd/server/infra` | assembly 注入的 `Objects`/`Local`/`ActiveStorageBuilder`/`LocationDriverBuilder` | 驱动只落 infra；assets 只见端口 |

## 5. 守卫锚点
- `backend/scripts/arch/g6_migration_ownership.go`：迁移文件名 owner=表 owner、跨域 SQL 读写即红（assets store 触配额三表曾 19 条，Q3a 清零）。
- G2 依赖方向：capability `api/` 不 import 兄弟 `api/`；实现不跨域直连；`assembly/` 为唯一接线点，带 `var _` 编译期断言（`assetsapi.StorageQuota`、`assetssurface.Quota`、`storagequotaapi.UsageExclusion`、`paymentapi.StorageGrant`）。
- `go run ./scripts/arch --quiet` 需 `arch: OK (0 findings, no baseline, no exemptions)`。