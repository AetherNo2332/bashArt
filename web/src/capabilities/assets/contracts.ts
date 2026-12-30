/**
 * assets 能力包对外合同（与后端 `capability/assets` HTTP 面对齐）。
 *
 * 对齐口径：
 * - wire DTO 由后端声明生成物提供，落点 `./generated/contracts.ts`（`// Code generated`
 *   标记，真源 `backend/capability/assets/api` DTO 与 `surface/http` 路由）；本文件以
 *   `*Wire` 别名转发，DTO 投影派生自 wire 别名，不再手写 wire 字段清单；
 * - 响应外层包装键为 snake_case（`reservation` / `session` / `resource` /
 *   `result` / `descriptor` / `folder` / `asset` / `version` / `representation` / `probe` /
 *   `scope`）；分页列表响应直接是 `{items,total,page,page_size}`，不再额外包一层；
 * - 配额 / 额度账本轴已迁出本包，归 `capabilities/storage-quota`（wire 见该包 contracts）；
 * - 错误体为 `{"code":"assets.xxx","message":"..."}`；
 * - 会话由 HttpOnly session cookie 维持，前端调用必须带 `credentials: 'include'`。
 *
 * 本文件只放纯类型 + 错误分类常量；不含 IO / 浏览器 API。
 */

// ---------------------------------------------------------------------------
// wire DTO（转发自生成物；字段名与后端 Go json tag 一致）
// ---------------------------------------------------------------------------

import type {
  AdminResourceFilter as AdminResourceFilterWire,
  AdminResourceItem as AdminResourceItemWire,
  AdminResourcePage as AdminResourcePageWire,
  AdminResourceStat as AdminResourceStatWire,
  AdminStorageStats as AdminStorageStatsWire,
  Asset as AssetWire,
  AssetFolder as AssetFolderWire,
  AssetFolderFilter as AssetFolderFilterWire,
  AssetFolderPage as AssetFolderPageWire,
  AssetRepresentation as AssetRepresentationWire,
  AssetVersion as AssetVersionWire,
  AssetsPolicy as AssetsPolicyWire,
  DeleteResult as DeleteResultWire,
  DeletionJob as AdminDeletionJobWire,
  DeletionJobPage as AdminDeletionJobPageWire,
  DeletionSummary as DeletionSummaryWire,
  JobFilter as JobFilterWire,
  MigrationFilter as MigrationFilterWire,
  MigrationJob as MigrationJobWire,
  MigrationPage as MigrationPageWire,
  OffloadJob as AdminOffloadJobWire,
  OffloadJobPage as AdminOffloadJobPageWire,
  OffloadSummary as OffloadSummaryWire,
  ProbeInfo as ProbeInfoWire,
  ResolvedURL as ResolvedURLWire,
  Reservation as ReservationWire,
  Resource as ResourceWire,
  ResourceOutcome as ResourceOutcomeWire,
  ResourceReference as ResourceReferenceWire,
  ResourceScope as ResourceScopeWire,
  RestoreResult as RestoreResultWire,
  SaveUserOSSRequest as SaveUserOSSRequestWire,
  StorageProbeResult as StorageProbeResultWire,
  TrashResult as TrashResultWire,
  UserOSSConfig as UserOSSConfigWire,
  UserOSSSettingsView as UserOSSSettingsViewWire,
  UserOSSTestResult as UserOSSTestResultWire,
  UserOSSVersionMeta as UserOSSVersionMetaWire,
} from './generated/contracts'

export type {
  AdminDeletionJobWire,
  AdminDeletionJobPageWire,
  AdminOffloadJobWire,
  AdminOffloadJobPageWire,
  AdminResourceFilterWire,
  AdminResourceItemWire,
  AdminResourcePageWire,
  AdminResourceStatWire,
  AdminStorageStatsWire,
  AssetWire,
  AssetFolderWire,
  AssetFolderFilterWire,
  AssetFolderPageWire,
  AssetRepresentationWire,
  AssetVersionWire,
  AssetsPolicyWire,
  DeleteResultWire,
  DeletionSummaryWire,
  JobFilterWire,
  MigrationFilterWire,
  MigrationJobWire,
  MigrationPageWire,
  OffloadSummaryWire,
  ProbeInfoWire,
  ResolvedURLWire,
  ReservationWire,
  ResourceWire,
  ResourceOutcomeWire,
  ResourceReferenceWire,
  ResourceScopeWire,
  RestoreResultWire,
  SaveUserOSSRequestWire,
  StorageProbeResultWire,
  TrashResultWire,
  UserOSSConfigWire,
  UserOSSSettingsViewWire,
  UserOSSTestResultWire,
  UserOSSVersionMetaWire,
}

// ---------------------------------------------------------------------------
// 调用方 / 目录轴 wire 投影（既有导出名保留，形状派生自生成物 wire 别名）
// ---------------------------------------------------------------------------

/** 一条资源行（生成物 `Resource`；后端 `api.Resource`）。 */
export type AssetsResource = ResourceWire

/** 上传预留（生成物 `Reservation`；后端 `api.Reservation`）。 */
export type AssetsReservation = ReservationWire

/** 一次批量生命周期调用里单个资源的分类结果（生成物 `ResourceOutcome`）。 */
export type AssetsResourceOutcome = ResourceOutcomeWire

/** 删除仲裁结果（生成物 `DeleteResult`）。 */
export type AssetsDeleteResult = DeleteResultWire

/** 引用方明细（生成物 `ResourceReference`）；取不到的字段留空，不编造。 */
export type AdminReference = ResourceReferenceWire

/** 移入回收站的分类结果（生成物 `TrashResult`）。 */
export type AssetsTrashResult = TrashResultWire

/** 还原的分类结果（生成物 `RestoreResult`）。 */
export type AssetsRestoreResult = RestoreResultWire

/**
 * 签出的稳定读 URL（生成物 `ResolvedURL`）。
 * `expires_at`：signed URL 为有效 RFC3339 时间串；legacy 直链兜底时为 `null`（无有效期 /
 * 永久）。后端不再下发零值时间串；不用 `0` 哨兵表达永久。
 */
export type AssetsResolvedURL = ResolvedURLWire

/** 目录条目（生成物 `Asset`）。 */
export type AssetsAsset = AssetWire

/** 素材版本（生成物 `AssetVersion`）。 */
export type AssetsAssetVersion = AssetVersionWire

/** 版本派生资源（生成物 `AssetRepresentation`）。 */
export type AssetsAssetRepresentation = AssetRepresentationWire

/** 目录节点（生成物 `AssetFolder`）。 */
export type AssetsAssetFolder = AssetFolderWire

/** 一页目录文件夹（生成物 `AssetFolderPage`）。 */
export type AssetsFolderPage = AssetFolderPageWire

/** 媒体探测结论（生成物 `ProbeInfo`）。 */
export type AssetsProbeInfo = ProbeInfoWire

/** 一页资源（后端 `AdminResourcePage`；调用方 `GET /assets/resources|/assets/trash` 与
 *  管理面 `GET /assets/admin/resources` 共用同一分页形状）。 */
export interface AssetsResourcePage {
  items: AssetsResource[]
  total: number
  page: number
  page_size: number
}

/** 资源归属作用域（生成物 `ResourceScope`；适配器按 `scope_type` / `scope_id` 编参）。 */
export interface AssetsResourceScope {
  Type: string
  ID: string
}

/**
 * 分片上传会话状态（手写 seam 镜像）。后端 `ChunkState.PartSizes` 是分片号 → 字节数的
 * `Record<number, number>` 索引；tsdeclgen（`backend/scripts/tsdeclgen/**`）当前只支持
 * string 键 map，不导出非字符串键映射，因此该会话状态不能进生成物合同，保留为本包手写
 * 投影。扩口点：生成器补齐非 string 键 map 支持后，再把本 seam 切生成物；在此之前不在
 * 生成物侧手写化或搬运字段。
 */
export interface AssetsChunkState {
  SessionID: string
  UserID: string
  UploadKey: string
  TotalSize: number
  ChunkSize: number
  Status: string
  Parts: number[]
  PartSizes: Record<number, number>
  ReceivedBytes: number
  ExpiresAt: string
}

/** 密封读描述符（后端 `access.Descriptor`，不在 assets api 生成物面内），经 `?d=` 回读。 */
export interface AssetsDescriptor {
  ResourceID: string
  UserID: string
  ObjectKey: string
  Mode: string
  ExpiresAt: string
}

// ---------------------------------------------------------------------------
// 列表查询（snake_case，与后端 handler 的 query 解析逐项对齐）
// ---------------------------------------------------------------------------

/**
 * 资源列表排序白名单：以后端 store `resourceOrderSQL` 实际接受的值集合为准
 * （`created_at_*` / `stored_bytes_*`）。`SortNameAsc/Desc` 只被文件夹排序接受，
 * 资源列表传 name 排序会被后端判 invalid_input，故不列入。
 */
export const ASSETS_RESOURCE_SORTS = [
  'created_at_desc',
  'created_at_asc',
  'stored_bytes_desc',
  'stored_bytes_asc',
] as const
export type AssetsResourceSort = (typeof ASSETS_RESOURCE_SORTS)[number]

/** 资源列表状态（后端 `ResourceState*`；`all` 仅作为 query 的 state 值）。 */
export const ASSETS_RESOURCE_STATES = ['active', 'trashed', 'all'] as const
export type AssetsResourceState = (typeof ASSETS_RESOURCE_STATES)[number]

/** 文件夹列表排序白名单（后端 `AssetFolderFilter.Sort`）。 */
export const ASSETS_FOLDER_SORTS = ['created_at_desc', 'created_at_asc', 'name_asc', 'name_desc'] as const
export type AssetsFolderSort = (typeof ASSETS_FOLDER_SORTS)[number]

/**
 * 调用方资源列表查询（`GET /assets/resources`、`GET /assets/trash`）。
 * 后端只接受这些 query 名；`state` / `trashed` 同时给出时后端按（冲突则 400）处理。
 * `scopes` 仅管理面过滤类型使用；这里保留给共享的编码器，调用方路由不接受它。
 */
export interface AssetsResourceFilter {
  keyword?: string
  kind?: string
  location?: string
  /** `"" | "active" | "trashed" | "all"`；`/assets/trash` 由后端强制 trashed。 */
  state?: AssetsResourceState | ''
  trashed?: boolean
  /** 等价于 Scope{Type:"project",ID}；可与其他 scope 条件同时给（AND）。 */
  project_id?: string
  canvas_id?: string
  scope_type?: string
  scope_id?: string
  sort?: AssetsResourceSort
  page?: number
  page_size?: number
}

/** 目录文件夹分页查询（`GET /assets/catalog/folders`）。 */
export interface AssetsFolderFilter {
  /** 非空时只列该文件夹直接子级；不能与 `root=true` 同时给（后端 400）。 */
  parent_id?: string
  /** 仅顶层文件夹；`true`/`false` 编码为 query 布尔。 */
  root?: boolean
  keyword?: string
  sort?: AssetsFolderSort
  page?: number
  page_size?: number
}

// ---------------------------------------------------------------------------
// 管理面 DTO（§3.3：`/assets/admin/resources` 端点）
// ---------------------------------------------------------------------------

/**
 * `GET /assets/admin/resources` 查询参数（snake_case，缺省由后端兜底）。
 * 在调用方过滤字段上增加 `user_id`（管理面可省略以跨用户）。
 *
 * `scopes` 是 `project_id` / `canvas_id` / `scope_type+scope_id` 的结构化写法：
 * 后端 query 只解析这三个槽位，因此适配器最多编码 project / canvas 各一个 + 一个
 * 任意类型 scope；无法表示的组合会在客户端抛 `invalid`（不静默丢过滤条件）。
 */
export interface AdminResourceFilter extends AssetsResourceFilter {
  user_id?: string
  /** 自由文本账号检索（wire `user_query`；后端经目录端口解析为 user_id IN (...)）。 */
  user_query?: string
  /** 已解析的用户 ID 清单（wire `user_ids`；一般由后端解析，前端仅透传）。 */
  user_ids?: string[]
  /** 结构化 ownership 过滤；与直接 scope 字段冲突时抛分类化 invalid。 */
  scopes?: AssetsResourceScope[]
  /** 派生事实过滤：供应商 / 桶（匹配快照派生值，未绑定回退事实列）；空串表示不筛选。 */
  provider?: string
  bucket?: string
  /** `ready` / `uploading` / `blocked`；空串表示不筛选。 */
  status?: string
}

/** 一条管理面资源行；对齐生成物 `AdminResourceItem`（带 `user_name` 投影）。 */
export type AdminResource = AdminResourceItemWire

/** `GET /assets/admin/resources` 分页响应（对齐生成物 `AdminResourcePage`）。 */
export type AdminResourcePage = AdminResourcePageWire

/** 按 kind / location 聚合的一条统计（生成物 `AdminResourceStat`）。 */
export type AdminResourceStat = AdminResourceStatWire

/** 卸载摘要（生成物 `OffloadSummary`）；无对应行时计数为 0、时间留空。 */
export type AdminOffloadSummary = OffloadSummaryWire

/** 删除摘要（生成物 `DeletionSummary`）。 */
export type AdminDeletionSummary = DeletionSummaryWire

/** `GET /assets/admin/resources/stats` 响应内的存储统计（生成物 `AdminStorageStats`）。 */
export type AdminStorageStats = AdminStorageStatsWire

/**
 * outbox 作业列表查询（`GET /assets/admin/offload-jobs`、`/deletion-jobs`）。
 * `status` 空串匹配全部；`page` / `page_size` 后端兜底 1 / 20。
 */
export type AdminJobFilter = JobFilterWire

/** 一条 OSS 卸载作业（生成物 `OffloadJob`）。 */
export type AdminOffloadJob = AdminOffloadJobWire

/** 一条删除作业（生成物 `DeletionJob`）。 */
export type AdminDeletionJob = AdminDeletionJobWire

/** 一页卸载作业（生成物 `OffloadJobPage`）。 */
export type AdminOffloadJobPage = AdminOffloadJobPageWire

/** 一页删除作业（生成物 `DeletionJobPage`）。 */
export type AdminDeletionJobPage = AdminDeletionJobPageWire

/** 管理面批量删除仲裁结果；复用本人删除的 `Deleted / Failed / Referenced` 形状。 */
export type AdminDeleteResult = AssetsDeleteResult

/** `POST /assets/admin/storage/test` 连接自检结论（生成物 `StorageProbeResult`）。 */
export type AdminStorageProbe = StorageProbeResultWire

/** `StorageProbeResult.Reason` 的成功值。 */
export const ASSETS_STORAGE_PROBE_OK = 'ok'
/** `StorageProbeResult.Reason` 的读回不一致值。 */
export const ASSETS_STORAGE_PROBE_READ_BACK_MISMATCH = 'read_back_mismatch'
/** 凭证被拒（AccessDenied / InvalidAccessKeyId 等）。 */
export const ASSETS_STORAGE_PROBE_CREDENTIALS_INVALID = 'credentials_invalid'
/** 桶不存在。 */
export const ASSETS_STORAGE_PROBE_BUCKET_NOT_FOUND = 'bucket_not_found'
/** 端点不可达（连接拒绝 / 超时 / 无主机）。 */
export const ASSETS_STORAGE_PROBE_ENDPOINT_UNREACHABLE = 'endpoint_unreachable'
/** 本地后端跳过远端往返（非成功也非失败）。 */
export const ASSETS_STORAGE_PROBE_SKIPPED = 'skipped'

/**
 * 用户自带 OSS 提供方枚举（后端 `UserOSSProvider*`；`local` 属平台侧放置，
 * 不在用户可选集合内，与库表 CHECK 约束一致）。
 */
export const USER_OSS_PROVIDERS = ['aliyun', 'tencent', 'qiniu', 'volcengine', 's3'] as const
export type UserOSSProvider = (typeof USER_OSS_PROVIDERS)[number]

/** 用户 OSS masked 读模型（生成物 `UserOSSConfig`；secret 不回显，只报是否已配置）。 */
export type UserOSSConfig = UserOSSConfigWire

/** 一条历史修订记录（生成物 `UserOSSVersionMeta`，非密历史）。 */
export type UserOSSVersionMeta = UserOSSVersionMetaWire

/** 当前生效 masked 配置 + 修订历史（生成物 `UserOSSSettingsView`；从未保存时 Config 为 null）。 */
export type UserOSSSettingsView = UserOSSSettingsViewWire

/** 保存用户 OSS 请求体（生成物 `SaveUserOSSRequest`；凭证成对留空保留既有密封凭证）。 */
export type SaveUserOSSRequest = SaveUserOSSRequestWire

/** 用户 OSS 连通性自检结论（生成物 `UserOSSTestResult`；`reason` 为稳定机器可读判定）。 */
export type UserOSSTestResult = UserOSSTestResultWire

// ---------------------------------------------------------------------------
// 请求体 DTO（外层 JSON 键为 snake_case，与后端 handler 解码标签一致）
// ---------------------------------------------------------------------------

/** POST `/assets/uploads/reserve` 请求体。 */
export interface ReserveUploadRequest {
  upload_key: string
  total_size: number
}

/** POST `/assets/uploads/complete` 请求体。 */
export interface CompleteUploadRequest {
  upload_key: string
  total_size: number
  kind: string
}

/** POST `/assets/register` 请求体；`mode` 为 `direct` 或 `store`。 */
export interface RegisterResourceRequest {
  upload_key: string
  total_size: number
  kind: string
  mode: string
}

/** POST `/assets/catalog/folders` 请求体。 */
export interface CreateFolderRequest {
  parent_id: string
  name: string
}

/** POST `/assets/catalog/assets` 请求体。 */
export interface CreateAssetRequest {
  folder_id: string
  name: string
  kind: string
}

/** POST `/assets/catalog/assets/{id}/versions` 请求体。 */
export interface AddVersionRequest {
  resource_id: string
}

/** POST `/assets/catalog/versions/{id}/representations` 请求体。 */
export interface AddRepresentationRequest {
  kind: string
  resource_id: string
}

/** 批量生命周期请求体（trash / restore / purge / admin delete 共用）。 */
export interface ResourceIDsRequest {
  resource_ids: string[]
}

/** `POST /assets/resources/{id}/scopes` 绑定请求体（`DELETE` 用同名 query 参数）。 */
export interface BindResourceScopeRequest {
  scope_type: string
  scope_id: string
}

// ---------------------------------------------------------------------------
// 错误分类
// ---------------------------------------------------------------------------

/**
 * 分类化失败的机器可读 kind。与后端 `WriteClassified` / handler 直接写入的 code 对齐：
 *
 * | 后端 sentinel / 来源 | HTTP | wire code | kind |
 * | --- | --- | --- | --- |
 * | ErrInvalidInput | 400 | assets.invalid_input | invalid |
 * | JSON 解码失败 | 400 | assets.invalid_request | invalid_request |
 * | 未认证 | 401 | assets.unauthenticated | unauthenticated |
 * | 越权 / 仅读本人 | 403 | assets.forbidden | forbidden |
 * | 缺失资源 / 资产 / 版本 / 会话 | 404 | assets.not_found | not_found |
 * | 未知路由 | 404 | assets.route | route |
 * | 资源仍被引用 | 409 | assets.referenced | referenced |
 * | 策略版本冲突 | 409 | assets.revision_conflict | conflict |
 * | 策略文档越界 / 非法 | 400 | assets.invalid_policy | invalid |
 * | 分片会话超限 | 429 | assets.too_many_sessions | too_many_sessions |
 * | 额度 / 日预算 / 宽限过期 | 507 | assets.over_limit | over_limit |
 * | 持久化 / 存储不可用 | 503 | assets.unavailable | unavailable |
 * | 方法不允许 | 405 | assets.method | method |
 */
export type AssetsErrorCode =
  | 'invalid'
  | 'invalid_request'
  | 'unauthenticated'
  | 'forbidden'
  | 'not_found'
  | 'route'
  | 'referenced'
  | 'conflict'
  | 'too_many_sessions'
  | 'over_limit'
  | 'unavailable'
  | 'method'
  | 'aborted'
  | 'network'
  | 'unknown'

/** 能力包分类化失败：保留 HTTP 状态与后端原始 code，不解析 message 做分支。 */
export interface AssetsError {
  kind: AssetsErrorCode
  status: number
  /** 后端原始 wire code（如 `assets.not_found`）；网络失败时为空串。 */
  code: string
  message: string
}
