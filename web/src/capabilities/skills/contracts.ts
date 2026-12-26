/**
 * skills 能力包对外合同（与后端 `capability/skills/api/contract.go` 逐字对齐）。
 *
 * 对齐口径：
 * - wire DTO 采用 snake_case JSON，适配器负责 wire ↔ camelCase 投影；
 * - 乐观并发版本令牌 `revision` / `expected_revision` 为数值；
 * - 列表搜索参数为 `q`，分类为 `category_id`；
 * - 时间戳为 RFC3339 字符串；
 * - 会话由 HttpOnly session cookie 维持，所有调用带 `credentials: 'include'`；
 * - 本文件只含纯类型与错误分类，不含 IO / React / feature 依赖。
 */

// ---------------------------------------------------------------------------
// 领域枚举词汇（对齐 capability/skills/api/contract.go）
// ---------------------------------------------------------------------------

export type SkillScope = 'system' | 'marketplace' | 'user'
export type SkillQueryScope = 'marketplace' | 'mine' | 'created' | 'favorites' | 'added'
export type SkillStatus = 'draft' | 'published' | 'disabled'
export type SkillInstallSource = 'markdown' | 'blank' | 'github' | 'zip'
export type SkillDefaultScope = 'global' | 'canvas' | 'drama' | 'platform'
export type SkillResolvedSource = 'default' | 'user'

// ---------------------------------------------------------------------------
// wire DTO（snake_case JSON）
// ---------------------------------------------------------------------------

export interface SkillSummaryWire {
  id: string
  slug: string
  owner_user_id: string
  author_name?: string
  scope: SkillScope
  name: string
  summary: string
  status: SkillStatus
  tags: string[] | null
  icon_resource_id?: string
  category_id?: string
  current_version_id: string
  version_label: string
  file_count: number
  total_bytes: number
  revision: number
  is_favorite: boolean
  is_added: boolean
  library_category_id?: string
  created_at: string
  updated_at: string
}

export interface SkillVersionWire {
  id: string
  skill_id: string
  version_label: string
  summary: string
  created_by: string
  created_at: string
}

export interface SkillPackageFileWire {
  id: string
  skill_id: string
  version_id: string
  path: string
  content: string
  mime_type: string
  size_bytes: number
  created_at: string
  updated_at: string
}

export interface SkillFileInputWire {
  path: string
  content: string
  mime_type?: string
}

export interface SkillDetailWire extends SkillSummaryWire {
  versions: SkillVersionWire[] | null
  files: SkillPackageFileWire[] | null
}

export interface SkillCountsWire {
  marketplace: number
  mine: number
  created: number
  favorites: number
  added: number
}

export interface SkillListPageWire {
  items: SkillSummaryWire[] | null
  counts?: SkillCountsWire
  total?: number
  page?: number
  page_size?: number
}

export interface AdminSkillPageWire {
  items: SkillSummaryWire[] | null
  total?: number
  page?: number
  page_size?: number
}

export interface UserSkillStateWire {
  user_id: string
  skill_id: string
  is_favorite: boolean
  is_added: boolean
  library_category_id?: string
  updated_at: string
}

export interface SkillLibraryCategoryWire {
  id: string
  user_id: string
  name: string
  sort_order: number
  created_at: string
  updated_at: string
}

export interface SkillCategoryListWire {
  items: SkillLibraryCategoryWire[] | null
}

export interface SaveSkillFilesResultWire {
  skill_id: string
  version_id: string
  version_label: string
  revision: number
  file_count: number
  total_bytes: number
  files: SkillPackageFileWire[] | null
}

export interface ResolvedSkillWire {
  skill_id: string
  slug: string
  name: string
  summary: string
  category_id?: string
  scope: string
  source: SkillResolvedSource | string
  version_id: string
  version_label: string
  entry_path: string
  instructions: string
  files?: string[] | null
  bytes: number
  estimated_tokens: number
  sort_order: number
}

export interface ResolvedSkillsSnapshotWire {
  scope: string
  items: ResolvedSkillWire[] | null
  total_bytes: number
  estimated_tokens: number
}

export interface SkillZipBundleItemWire {
  path: string
  name: string
  slug: string
  summary: string
  file_count: number
  total_bytes: number
  valid: boolean
  error?: string
}

export interface SkillZipBundlePreviewWire {
  items: SkillZipBundleItemWire[] | null
}

export interface SkillZipBundleInstallItemWire extends SkillZipBundleItemWire {
  skill_id?: string
  success: boolean
}

export interface InstallSkillZipBundleResultWire {
  items: SkillZipBundleInstallItemWire[] | null
  succeeded: number
  failed: number
}

export interface CurationRootWire {
  id: string
  root_tag: string
  label: string
  icon?: string
  sort_order: number
  enabled: boolean
}

export interface CurationCategoryWire {
  id: string
  root_tag: string
  name: string
  sort_order: number
  enabled: boolean
}

export interface CurationAssignmentWire {
  skill_id: string
  root_tag: string
  category_id: string
}

export interface CurationSnapshotWire {
  revision: number
  roots: CurationRootWire[] | null
  categories: CurationCategoryWire[] | null
  assignments: CurationAssignmentWire[] | null
  updated_by?: string
  updated_at?: string
}

export interface AgentSkillDefaultWire {
  scope: SkillDefaultScope | string
  skill_id: string
  version_id?: string
  sort_order: number
  enabled: boolean
  revision: number
  updated_by?: string
  updated_at?: string
  skill_name?: string
  skill_status?: SkillStatus | string
  file_count: number
  total_bytes: number
  estimated_tokens: number
  dangling: boolean
}

export interface AgentSkillDefaultInputWire {
  skill_id: string
  version_id?: string
  sort_order: number
  enabled: boolean
}

export interface AgentSkillDefaultsSnapshotWire {
  scope: SkillDefaultScope | string
  revision: number
  items: AgentSkillDefaultWire[] | null
  total_bytes: number
  estimated_tokens: number
  dangling_count: number
  updated_by?: string
  updated_at?: string
}

// ---------------------------------------------------------------------------
// 能力包投影 DTO（camelCase）
// ---------------------------------------------------------------------------

export interface SkillSummaryDTO {
  id: string
  slug: string
  ownerUserId: string
  authorName: string
  scope: SkillScope
  name: string
  summary: string
  status: SkillStatus
  tags: string[]
  iconResourceId: string
  categoryId: string
  currentVersionId: string
  versionLabel: string
  fileCount: number
  totalBytes: number
  revision: number
  isFavorite: boolean
  isAdded: boolean
  libraryCategoryId: string
  createdAt: string
  updatedAt: string
}

export interface SkillVersionDTO {
  id: string
  skillId: string
  versionLabel: string
  summary: string
  createdBy: string
  createdAt: string
}

export interface SkillPackageFileDTO {
  id: string
  skillId: string
  versionId: string
  path: string
  content: string
  mimeType: string
  sizeBytes: number
  createdAt: string
  updatedAt: string
}

export interface SkillFileInput {
  path: string
  content: string
  mimeType?: string
}

export interface SkillDetailDTO extends SkillSummaryDTO {
  versions: SkillVersionDTO[]
  files: SkillPackageFileDTO[]
}

export interface SkillCountsDTO {
  marketplace: number
  mine: number
  created: number
  favorites: number
  added: number
}

export interface SkillListPage {
  items: SkillSummaryDTO[]
  counts: SkillCountsDTO
  total: number
  page: number
  pageSize: number
}

export interface AdminSkillPage {
  items: SkillSummaryDTO[]
  total: number
  page: number
  pageSize: number
}

export interface UserSkillStateDTO {
  userId: string
  skillId: string
  isFavorite: boolean
  isAdded: boolean
  libraryCategoryId: string
  updatedAt: string
}

export interface SkillLibraryCategoryDTO {
  id: string
  userId: string
  name: string
  sortOrder: number
  createdAt: string
  updatedAt: string
}

export interface SaveSkillFilesResultDTO {
  skillId: string
  versionId: string
  versionLabel: string
  revision: number
  fileCount: number
  totalBytes: number
  files: SkillPackageFileDTO[]
}

export interface ResolvedSkillDTO {
  skillId: string
  slug: string
  name: string
  summary: string
  categoryId: string
  scope: string
  source: SkillResolvedSource | string
  versionId: string
  versionLabel: string
  entryPath: string
  instructions: string
  files: string[]
  bytes: number
  estimatedTokens: number
  sortOrder: number
}

export interface ResolvedSkillsSnapshotDTO {
  scope: string
  items: ResolvedSkillDTO[]
  totalBytes: number
  estimatedTokens: number
}

export interface SkillZipBundleItemDTO {
  path: string
  name: string
  slug: string
  summary: string
  fileCount: number
  totalBytes: number
  valid: boolean
  error: string
}

export interface SkillZipBundlePreviewDTO {
  items: SkillZipBundleItemDTO[]
}

export interface SkillZipBundleInstallItemDTO extends SkillZipBundleItemDTO {
  skillId: string
  success: boolean
}

export interface InstallSkillZipBundleResultDTO {
  items: SkillZipBundleInstallItemDTO[]
  succeeded: number
  failed: number
}

export interface CurationRootDTO {
  id: string
  rootTag: string
  label: string
  icon: string
  sortOrder: number
  enabled: boolean
}

export interface CurationCategoryDTO {
  id: string
  rootTag: string
  name: string
  sortOrder: number
  enabled: boolean
}

export interface CurationAssignmentDTO {
  skillId: string
  rootTag: string
  categoryId: string
}

export interface CurationSnapshotDTO {
  revision: number
  roots: CurationRootDTO[]
  categories: CurationCategoryDTO[]
  assignments: CurationAssignmentDTO[]
  updatedBy: string
  updatedAt: string
}

export interface AgentSkillDefaultDTO {
  scope: SkillDefaultScope | string
  skillId: string
  versionId: string
  sortOrder: number
  enabled: boolean
  revision: number
  updatedBy: string
  updatedAt: string
  skillName: string
  skillStatus: SkillStatus | string
  fileCount: number
  totalBytes: number
  estimatedTokens: number
  dangling: boolean
}

export interface AgentSkillDefaultInput {
  skillId: string
  versionId?: string
  sortOrder: number
  enabled: boolean
}

export interface AgentSkillDefaultsSnapshotDTO {
  scope: SkillDefaultScope | string
  revision: number
  items: AgentSkillDefaultDTO[]
  totalBytes: number
  estimatedTokens: number
  danglingCount: number
  updatedBy: string
  updatedAt: string
}

// ---------------------------------------------------------------------------
// 查询与请求 DTO
// ---------------------------------------------------------------------------

export interface ListSkillsQuery {
  scope?: SkillQueryScope
  keyword?: string
  categoryId?: string
  page?: number
  pageSize?: number
}

export interface ListAdminSkillsQuery {
  keyword?: string
  status?: SkillStatus
  scope?: SkillScope
  tag?: string
  page?: number
  pageSize?: number
}

export interface CreateSkillRequest {
  slug?: string
  scope?: SkillScope
  name: string
  summary?: string
  status?: SkillStatus
  tags?: readonly string[]
  iconResourceId?: string
  categoryId?: string
  versionLabel?: string
  files?: readonly SkillFileInput[]
}

export interface UpdateSkillRequest {
  name?: string
  summary?: string
  tags?: readonly string[]
  iconResourceId?: string
  categoryId?: string
  expectedRevision?: number
}

export interface InstallSkillRequest {
  source: SkillInstallSource
  name?: string
  summary?: string
  slug?: string
  content?: string
  url?: string
  ref?: string
  path?: string
  tags?: readonly string[]
  iconResourceId?: string
  categoryId?: string
  files?: readonly SkillFileInput[]
}

export interface InstallSkillZipRequest {
  collection?: boolean
  file: Blob
  filename?: string
  name?: string
  summary?: string
  slug?: string
  path?: string
  categoryId?: string
}

export interface InspectSkillZipBundleRequest {
  file: Blob
  filename?: string
  path?: string
}

export interface InstallSkillZipBundleRequest {
  file: Blob
  filename?: string
  path?: string
  paths: readonly string[]
  tags?: readonly string[]
  categoryId?: string
}

export interface SkillCategoryCreateRequest {
  name: string
  sortOrder?: number
}

export interface SetLibraryCategoryRequest {
  /** Personal library category id; empty string clears the assignment. */
  libraryCategoryId: string
}

export interface SaveSkillFilesRequest {
  baseVersionId: string
  versionLabel?: string
  summary?: string
  files: readonly SkillFileInput[]
}

export interface UpdateSkillStatusRequest {
  status: SkillStatus
  expectedRevision?: number
}

export interface UpdateCurationRequest {
  expectedRevision: number
  roots: readonly CurationRootDTO[]
  categories: readonly CurationCategoryDTO[]
  assignments: readonly CurationAssignmentDTO[]
}

export interface UpdateAgentSkillDefaultsRequest {
  scope: SkillDefaultScope | string
  expectedRevision: number
  items: readonly AgentSkillDefaultInput[]
}

// ---------------------------------------------------------------------------
// 错误分类
// ---------------------------------------------------------------------------

export type SkillsErrorCode =
  | 'invalid'
  | 'unauthenticated'
  | 'forbidden'
  | 'not_found'
  | 'conflict'
  | 'method'
  | 'unsupported'
  | 'unavailable'
  | 'aborted'
  | 'network'
  | 'unknown'

/** 能力包分类化失败：保留 HTTP 状态与后端原始 code，不解析 message 做分支。 */
export interface SkillsError {
  kind: SkillsErrorCode
  status: number
  code: string
  message: string
}
