/**
 * project 能力包对外合同（对齐 `backend/modules/project/surface/http`）。
 * 挂载在 `/api/projects` 与 `/api/admin/projects/summary`。
 */

export interface ProjectDTO {
  id: string
  owner_user_id: string
  name: string
  status: 'active' | 'archived'
  revision: number
  created_at: string
  updated_at: string
  archived_at?: string
}

export interface ProjectFolderDTO {
  id: string
  project_id: string
  owner_user_id: string
  parent_id?: string
  name: string
  created_at: string
  updated_at: string
}

export interface ProjectAssetLinkDTO {
  id: string
  project_id: string
  owner_user_id: string
  folder_id?: string
  asset_id: string
  asset_version_id: string
  version: number
  resource_id: string
  created_at: string
  updated_at: string
}

export interface ProjectHistoryEntryDTO {
  id: string
  project_id: string
  revision: number
  actor_user_id: string
  action: string
  target_type?: string
  target_id?: string
  summary?: string
  metadata?: Record<string, string>
  created_at: string
}

export interface ProjectPageDTO {
  items: ProjectDTO[]
  next_cursor?: string
}

export interface ProjectDetailDTO {
  project: ProjectDTO
  folders: ProjectFolderDTO[]
  asset_links: ProjectAssetLinkDTO[]
}

export interface CreateProjectRequest {
  name: string
  idempotency_key: string
}

export interface CreateProjectResultDTO {
  project: ProjectDTO
  replayed: boolean
}

export interface CreateFolderRequest {
  parent_id?: string
  name: string
}

export interface LinkAssetRequest {
  folder_id?: string
  asset_id: string
  version: number
}

export interface ProjectAdminSummaryDTO {
  projects: number
  active_projects: number
  archived_projects: number
  folders: number
  asset_links: number
  history_entries: number
  pending_reference_releases: number
}

export type ProjectErrorCode =
  | 'unauthenticated'
  | 'invalid'
  | 'denied'
  | 'not_found'
  | 'conflict'
  | 'unavailable'
  | 'aborted'
  | 'network'
  | 'unknown'

export interface ProjectError {
  kind: ProjectErrorCode
  status: number
  code: string
  message: string
}
