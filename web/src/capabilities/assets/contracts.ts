/**
 * assets 能力包对外合同（与后端 `capability/assets` HTTP 面逐条对齐）。
 *
 * 对齐口径（以后端源码为准，不凭想象改 wire）：
 * - 后端 api DTO **当前无 json tag**，`encoding/json` 按 Go 字段名序列化（PascalCase，
 *   如 `UsedBytes` / `ID` / `UserID`）；时间字段为 RFC3339 字符串；
 * - 响应外层包装键为 snake_case（`quota` / `reservation` / `session` / `resource` /
 *   `result` / `descriptor` / `folder` / `asset` / `version` / `representation` / `probe`）；
 * - 错误体为 `{"code":"assets.xxx","message":"..."}`；
 * - 会话由 HttpOnly session cookie 维持，前端调用必须带 `credentials: 'include'`。
 *
 * 后端侧契约风险（缺口，见最终报告）：api DTO 缺 json tag 导致 PascalCase wire；
 * 一旦后端补 tag，本包字段映射需同步。本文件只放纯类型 + 错误分类常量。
 */

// ---------------------------------------------------------------------------
// 响应 DTO（PascalCase wire，字段名与后端 Go 字段一致）
// ---------------------------------------------------------------------------

/** GET `/assets/quota` 外层 `{ quota: QuotaStatus }` 内的配额读模型。 */
export interface AssetsQuotaStatus {
  UserID: string
  UsedBytes: number
  ReservedBytes: number
  GrantedBytes: number
  DailyUsedBytes: number
  DailyBudgetBytes: number
  /** RFC3339 字符串；零值时为后端时间零值。 */
  OverLimitSince: string
  OverLimit: boolean
  GraceExpired: boolean
}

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

/** 删除仲裁结果（后端 `DeleteResult`）。 */
export interface AssetsDeleteResult {
  Deleted: string[]
  Failed: string[]
  Referenced: string[]
}

/** 签出的稳定读 URL（后端 `ResolvedURL`）。 */
export interface AssetsResolvedURL {
  URL: string
  ExpiresAt: string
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

// ---------------------------------------------------------------------------
// 管理面 DTO（§3.3：`/assets/admin/resources` 端点；PascalCase wire）
// ---------------------------------------------------------------------------

/** `GET /assets/admin/resources` 查询参数（snake_case，缺省由后端兜底）。 */
export interface AdminResourceFilter {
  user_id?: string
  /** 匹配资源 ID 或对象 key 子串。 */
  keyword?: string
  kind?: string
  /** `"local" | "object_storage" | ""`。 */
  location?: string
  page?: number
  page_size?: number
}

/** 一条管理面资源行；复用后端 `Resource` 形状（见上方 `AssetsResource`）。 */
export type AdminResource = AssetsResource

/** `GET /assets/admin/resources` 分页响应。 */
export interface AdminResourcePage {
  items: AdminResource[]
  total: number
  page: number
  page_size: number
}

/** 按 kind / location 聚合的一条统计（后端 `AdminResourceStat`）。 */
export interface AdminResourceStat {
  Key: string
  Resources: number
  StoredBytes: number
}

/** `GET /assets/admin/resources/stats` 响应内的存储统计（后端 `AdminStorageStats`）。 */
export interface AdminStorageStats {
  TotalResources: number
  TotalStoredBytes: number
  ByKind: AdminResourceStat[]
  ByLocation: AdminResourceStat[]
  PendingOffload: number
  FailedDeletion: number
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
