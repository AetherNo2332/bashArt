import type {
  CreateFolderRequest,
  CreateProjectRequest,
  CreateProjectResultDTO,
  LinkAssetRequest,
  ProjectAdminSummaryDTO,
  ProjectAssetLinkDTO,
  ProjectDetailDTO,
  ProjectDTO,
  ProjectFolderDTO,
  ProjectHistoryEntryDTO,
  ProjectPageDTO,
} from './contracts'

export interface ProjectPort {
  list(params?: { limit?: number; cursor?: string }, signal?: AbortSignal): Promise<ProjectPageDTO>
  createProject(req: CreateProjectRequest, signal?: AbortSignal): Promise<CreateProjectResultDTO>
  get(id: string, signal?: AbortSignal): Promise<ProjectDetailDTO>
  rename(
    id: string,
    name: string,
    expectedRevision?: number,
    signal?: AbortSignal,
  ): Promise<ProjectDTO>
  remove(id: string, signal?: AbortSignal): Promise<{ deleted: true; id: string }>
  archive(id: string, expectedRevision?: number, signal?: AbortSignal): Promise<ProjectDTO>
  listFolders(projectId: string, signal?: AbortSignal): Promise<ProjectFolderDTO[]>
  createFolder(
    projectId: string,
    req: CreateFolderRequest,
    signal?: AbortSignal,
  ): Promise<ProjectFolderDTO>
  renameFolder(
    projectId: string,
    folderId: string,
    name: string,
    signal?: AbortSignal,
  ): Promise<ProjectFolderDTO>
  deleteFolder(projectId: string, folderId: string, signal?: AbortSignal): Promise<{ deleted: true }>
  moveFolder(
    projectId: string,
    folderId: string,
    parentId?: string,
    signal?: AbortSignal,
  ): Promise<ProjectFolderDTO>
  listAssets(projectId: string, signal?: AbortSignal): Promise<ProjectAssetLinkDTO[]>
  linkAsset(
    projectId: string,
    req: LinkAssetRequest,
    signal?: AbortSignal,
  ): Promise<ProjectAssetLinkDTO>
  unlinkAsset(
    projectId: string,
    linkId: string,
    signal?: AbortSignal,
  ): Promise<{ asset_link: ProjectAssetLinkDTO; unlinked: true }>
  moveAsset(
    projectId: string,
    linkId: string,
    folderId?: string,
    signal?: AbortSignal,
  ): Promise<ProjectAssetLinkDTO>
  listHistory(
    projectId: string,
    limit?: number,
    signal?: AbortSignal,
  ): Promise<ProjectHistoryEntryDTO[]>
  getAdminSummary(signal?: AbortSignal): Promise<ProjectAdminSummaryDTO>
}
