/**
 * assets 能力包对外合同（与后端 `capability/assets` HTTP 面逐条对齐）。
 *
 * 对齐口径（以后端源码为准，不凭想象改 wire）：
 * - 后端 api DTO **当前无 json tag**，`encoding/json` 按 Go 字段名序列化（PascalCase，
 *   如 `UsedBytes` / `ID` / `UserID`）；时间字段为 RFC3339 字符串；
 * - 响应外层包装键为 snake_case（`reservation` / `session` / `resource` /
 *   `result` / `descriptor` / `folder` / `asset` / `version` / `representation` / `probe` /
 *   `scope`）；分页列表响应直接是 `{items,total,page,page_size}`，不再额外包一层。
 * - 配额 / 额度账本轴已迁出本包，归 `capabilities/storage-quota`（wire 见该包 contracts）。
 * - 错误体为 `{"code":"assets.xxx","message":"..."}`；
 * - 会话由 HttpOnly session cookie 维持，前端调用必须带 `credentials: 'include'`。
 *
 * 后端侧契约风险（缺口，见最终报告）：api DTO 缺 json tag 导致 PascalCase wire；
 * 一旦后端补 tag，本包字段映射需同步。本文件只放纯类型 + 错误分类常量。
 */

// ---------------------------------------------------------------------------
// 响应 DTO（PascalCase wire，字段名与后端 Go 字段一致）
// ---------------------------------------------------------------------------

/** 一条资源行（后端 `Resource`）。 */
export interface AssetsResource {
  ID: string
  UserID: string
  Kind: string
  ObjectKey: string
  StoredBytes: number
  IngestMode: string
  PlaybackStatus: string
  PlaybackObjectKey: string
  UploadKey: string
  CreatedAt: string
  StorageLocation: string
  Container: string
  VideoCodec: string
  AudioCodec: string
  Width: number
  Height: number
  DurationMillis: number
  FastStart: boolean
  NeedsTranscode: boolean
  ProbedAt: string
  ProbeError: string
  /**
   * PR#40 回收站字段（后端 `Resource.TrashedAt / DeletionPending / DeletionError`）。
   * 零值时间为 `0001-01-01T00:00:00Z`；`DeletionPending` 表示失败的硬删除 outbox
   * 仍持有该行，`DeletionError` 是最近一次失败原因。
   */
  TrashedAt: string
  DeletionPending: boolean
  DeletionError: string

  // 事实列（00075/00076）。admin 读面的 Provider / Bucket 由绑定的
  // storage_locations 快照派生；未绑定旧资源回退记录事实列，前端不推断、不补空。
  // PublicURL 是冻结事实直链，读面原样保留。
  MimeType: string
  SizeBytes: number
  Provider: string
  Bucket: string
  PublicURL: string
  /** `ready` / `uploading` / `blocked`；未知事实为空串。 */
  Status: string
  StorageLocID: string
  /** 目录端口读时投影的显示名；端口缺失或账号未知时省略，不回落编造。 */
  UserName?: string
}

/** 上传预留（后端 `Reservation`）。 */
export interface AssetsReservation {
  ID: string
  UserID: string
  UploadKey: string
  Size: number
  Day: string
  ExpiresAt: string
  CreatedAt: string
}

/** 分片上传会话状态（后端 `ChunkState`）。 */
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

/** 一次批量生命周期调用里单个资源的分类结果（后端 `ResourceOutcome`）。 */
export interface AssetsResourceOutcome {
  ResourceID: string
  /** `deleted` / `trashed` / `restored` / `failed` / `referenced` / `not_found`。 */
  Outcome: string
  /** 稳定机器可读原因：`referenced` / `not_found` / `delete_failed` / `delete_commit_failed` /
   *  `deletion_pending` / `already_trashed` / `already_active`；普通成功为空串。 */
  Reason: string
}

/** 删除仲裁结果（后端 `DeleteResult`）。 */
export interface AssetsDeleteResult {
  Deleted: string[]
  Failed: string[]
  Referenced: string[]
  /** 缺失或不属于调用方的 ID（不确认存在性）。 */
  NotFound: string[]
  /** 按请求顺序逐 ID 分类。 */
  Outcomes: AssetsResourceOutcome[]
  /** 被引用资源的引用方明细（后端截断前 N 条，`ReferenceTotal` 为全量条数）。 */
  References: AdminReference[]
  ReferenceTotal: number
}

/** 引用方明细（后端 `ResourceReference`）；取不到的字段留空，不编造。 */
export interface AdminReference {
  ResourceID: string
  Kind: string
  ID: string
  Title: string
}

/** 移入回收站的分类结果（后端 `TrashResult`）。 */
export interface AssetsTrashResult {
  Trashed: string[]
  Failed: string[]
  Referenced: string[]
  NotFound: string[]
  Outcomes: AssetsResourceOutcome[]
}

/** 还原的分类结果（后端 `RestoreResult`）。 */
export interface AssetsRestoreResult {
  Restored: string[]
  Failed: string[]
  NotFound: string[]
  Outcomes: AssetsResourceOutcome[]
}

/** 资源归属作用域（后端 `ResourceScope`）；由调用域决定语义，assets 只校验 token 形状。 */
export interface AssetsResourceScope {
  Type: string
  ID: string
}

/**
 * 签出的稳定读 URL（后端 `ResolvedURL`）。
 * `ExpiresAt`：signed URL 为有效 RFC3339 时间串；legacy 直链兜底时为 `null`（无有效期 / 永久）。
 * 后端不再下发零值时间串；不用 `0` 哨兵表达永久。
 */
export interface AssetsResolvedURL {
  URL: string
  ExpiresAt: string | null
}

/** 密封读描述符（后端 `access.Descriptor`），经 `?d=` 回读。 */
export interface AssetsDescriptor {
  ResourceID: string
  UserID: string
  ObjectKey: string
  Mode: string
  ExpiresAt: string
}

/** 目录条目（后端 `Asset`）。 */
export interface AssetsAsset {
  ID: string
  OwnerUserID: string
  FolderID: string
  Name: string
  Kind: string
  Status: string
  CreatedAt: string
}

/** 素材版本（后端 `AssetVersion`）。 */
export interface AssetsAssetVersion {
  ID: string
  AssetID: string
  Version: number
  ResourceID: string
  CreatedAt: string
  Representations: AssetsAssetRepresentation[]
}

/** 版本派生资源（后端 `AssetRepresentation`）。 */
export interface AssetsAssetRepresentation {
  ID: string
  AssetVersionID: string
  Kind: string
  ResourceID: string
  CreatedAt: string
}

/** 目录节点（后端 `AssetFolder`）。 */
export interface AssetsAssetFolder {
  ID: string
  OwnerUserID: string
  ParentID: string
  Name: string
  CreatedAt: string
}

/** 一页资源（后端 `AdminResourcePage`；调用方 `GET /assets/resources|/assets/trash` 与
 *  管理面 `GET /assets/admin/resources` 共用同一分页形状）。 */
export interface AssetsResourcePage {
  items: AssetsResource[]
  total: number
  page: number
  page_size: number
}

/** 一页目录文件夹（后端 `AssetFolderPage`）。 */
export interface AssetsFolderPage {
  items: AssetsAssetFolder[]
  total: number
  page: number
  page_size: number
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
// 管理面 DTO（§3.3：`/assets/admin/resources` 端点；PascalCase wire）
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
  /** 结构化 ownership 过滤；与直接 scope 字段冲突时抛分类化 invalid。 */
  scopes?: AssetsResourceScope[]
  /** 派生事实过滤：供应商 / 桶（匹配快照派生值，未绑定回退事实列）；空串表示不筛选。 */
  provider?: string
  bucket?: string
  /** `ready` / `uploading` / `blocked`；空串表示不筛选。 */
  status?: string
}

/** 一条管理面资源行；复用后端 `Resource` 形状（见上方 `AssetsResource`）。 */
export type AdminResource = AssetsResource

/** `GET /assets/admin/resources` 分页响应（与调用方资源页同形状）。 */
export type AdminResourcePage = AssetsResourcePage

/** 按 kind / location 聚合的一条统计（后端 `AdminResourceStat`）。 */
export interface AdminResourceStat {
  Key: string
  Resources: number
  StoredBytes: number
}

/** 卸载摘要（后端 `AdminStorageStats.Offload`）；无对应行时计数为 0、时间留空。 */
export interface AdminOffloadSummary {
  Pending: number
  Failed: number
  PendingBytes: number
  OldestPending: string
  LastErrorCode: string
}

/** 删除摘要（后端 `AdminStorageStats.Deletion`）。 */
export interface AdminDeletionSummary {
  Pending: number
  Failed: number
  OldestPending: string
  LastErrorCode: string
}

/** `GET /assets/admin/resources/stats` 响应内的存储统计（后端 `AdminStorageStats`）。 */
export interface AdminStorageStats {
  TotalResources: number
  TotalStoredBytes: number
  ByKind: AdminResourceStat[]
  ByLocation: AdminResourceStat[]
  /** 按快照派生（未绑定回退事实列）的供应商口径；空 provider 归 local / remote。 */
  ByProvider: AdminResourceStat[]
  ReadyResources: number
  UploadingResources: number
  BlockedResources: number
  Offload: AdminOffloadSummary
  Deletion: AdminDeletionSummary
  /** 旧字段别名：待卸载 = 待处理 + 失败；删除失败沿用失败计数。 */
  PendingOffload: number
  FailedDeletion: number
  /** ready 状态头计数（与 ReadyResources 同口径）。 */
  ReadyCount: number
  /** Q7 口径：资源声明字节（size_bytes，未知 0 退化为持久化字节）。 */
  LogicalBytes: number
  /** 实际占用后端存储的持久化字节（SUM(stored_bytes)）。 */
  PhysicalBytes: number
  /** 物理字节按记录位置拆分：本地 / 远端。 */
  LocalBytes: number
  RemoteBytes: number
}

/**
 * outbox 作业列表查询（`GET /assets/admin/offload-jobs`、`/deletion-jobs`）。
 * `status` 空串匹配全部；`page` / `page_size` 后端兜底 1 / 20。
 */
export interface AdminJobFilter {
  status?: string
  page?: number
  page_size?: number
}

/** 一条 OSS 卸载作业（后端 `OffloadJob`）。 */
export interface AdminOffloadJob {
  ID: string
  ResourceID: string
  UserID: string
  LocalPath: string
  Size: number
  Status: string
  Attempts: number
  NextAttemptAt: string
  LastError: string
  LeaseOwner: string
  LeaseExpiresAt: string
  CreatedAt: string
  UpdatedAt: string
}

/** 一条删除作业（后端 `DeletionJob`）。 */
export interface AdminDeletionJob {
  ID: string
  ResourceID: string
  UserID: string
  ObjectKey: string
  Status: string
  Attempts: number
  NextAttemptAt: string
  LastError: string
  LeaseOwner: string
  LeaseExpiresAt: string
  CreatedAt: string
  UpdatedAt: string
}

/** 一页卸载作业。 */
export interface AdminOffloadJobPage {
  items: AdminOffloadJob[]
  total: number
  page: number
  page_size: number
}

/** 一页删除作业。 */
export interface AdminDeletionJobPage {
  items: AdminDeletionJob[]
  total: number
  page: number
  page_size: number
}

/** 管理面批量删除仲裁结果；复用本人删除的 `Deleted / Failed / Referenced` 形状。 */
export type AdminDeleteResult = AssetsDeleteResult

/** `POST /assets/admin/storage/test` 连接自检结论（后端 `StorageProbeResult`）。 */
export interface AdminStorageProbe {
  OK: boolean
  Message: string
  /** RFC3339 字符串；零值时为后端时间零值。 */
  TestedAt: string
  Digest: string
  Bytes: number
  /** 机器可读结论：`ok` / `read_back_mismatch` / `credentials_invalid` / `bucket_not_found` /
   *  `endpoint_unreachable` / `skipped`（见 `ASSETS_STORAGE_PROBE_*`）。 */
  Reason: string
}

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

/** 用户 OSS masked 读模型（后端 `UserOSSConfig`；secret 不回显，只报是否已配置）。 */
export interface UserOSSConfig {
  Provider: string
  Enabled: boolean
  Bucket: string
  Endpoint: string
  Region: string
  PathPrefix: string
  PublicBaseURL: string
  CDNBaseURL: string
  S3Preset: string
  PathStyle: boolean
  CredentialConfigured: boolean
  LocationID: string
  Version: number
  CreatedAt: string
}

/** 一条历史修订记录（后端 `UserOSSVersionMeta`，非密历史）。 */
export interface UserOSSVersionMeta {
  Version: number
  Provider: string
  Enabled: boolean
  LocationID: string
  CreatedAt: string
}

/** 当前生效 masked 配置 + 修订历史（后端 `UserOSSSettingsView`；从未保存时 Config 为 null）。 */
export interface UserOSSSettingsView {
  Config: UserOSSConfig | null
  History: UserOSSVersionMeta[]
}

/** 保存用户 OSS 请求体（后端 `SaveUserOSSRequest`；凭证成对留空保留既有密封凭证）。 */
export interface SaveUserOSSRequest {
  Provider: string
  Enabled: boolean
  Bucket: string
  Endpoint: string
  Region: string
  PathPrefix: string
  PublicBaseURL: string
  CDNBaseURL: string
  S3Preset: string
  PathStyle: boolean
  AccessKeyID: string
  SecretAccessKey: string
  SessionToken: string
}

/** 用户 OSS 连通性自检结论（后端 `UserOSSTestResult`；`Reason` 为稳定机器可读判定）。 */
export interface UserOSSTestResult {
  OK: boolean
  Message: string
  Reason: string
  TestedAt: string
}

/** 媒体探测结论（后端 `ProbeInfo`）。 */
export interface AssetsProbeInfo {
  Container: string
  VideoCodec: string
  AudioCodec: string
  Width: number
  Height: number
  DurationMillis: number
  FastStart: boolean
  NeedsTranscode: boolean
}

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
