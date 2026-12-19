import { HttpError, requestJson, type FetchLike } from '@/foundation/http'
import type {
  ProjectAdminSummaryDTO,
  ProjectAssetLinkDTO,
  ProjectDetailDTO,
  ProjectDTO,
  ProjectError,
  ProjectErrorCode,
  ProjectFolderDTO,
  ProjectHistoryEntryDTO,
  ProjectPageDTO,
  CreateProjectResultDTO,
} from './contracts'
import type { ProjectPort } from './ports'

export interface ProjectAdapterDeps {
  baseUrl?: string
  fetchImpl: FetchLike
}

export interface ProjectAdapter extends ProjectPort {}

function joinUrl(baseUrl: string, path: string): string {
  return `${baseUrl.replace(/\/$/, '')}${path}`
}

function classify(code: string, status: number, message: string): ProjectError {
  let kind: ProjectErrorCode = 'unknown'
  if (code === 'project.unauthenticated' || status === 401) kind = 'unauthenticated'
  else if (code === 'project.denied' || status === 403) kind = 'denied'
  else if (code === 'project.not_found' || code === 'project.route' || status === 404) {
    kind = 'not_found'
  } else if (status === 409) kind = 'conflict'
  else if (code === 'project.unavailable' || status === 503) kind = 'unavailable'
  else if (code === 'project.invalid' || code === 'project.json' || status === 400) kind = 'invalid'
  return { kind, status, code, message }
}

function normalize(err: unknown): ProjectError {
  if (err instanceof HttpError) return classify(err.code ?? '', err.status, err.message)
  if (err instanceof Error && err.name === 'AbortError') {
    return { kind: 'aborted', status: 0, code: '', message: err.message }
  }
  return {
    kind: 'network',
    status: 0,
    code: '',
    message: err instanceof Error ? err.message : String(err),
  }
}

export function createProjectAdapter(deps: ProjectAdapterDeps): ProjectAdapter {
  const baseUrl = deps.baseUrl ?? ''
  const fetchImpl = deps.fetchImpl

  const run = <T>(fn: () => Promise<T>): Promise<T> =>
    fn().catch((err) => {
      throw normalize(err)
    })

  const send = <T>(
    method: 'GET' | 'POST' | 'PATCH' | 'DELETE',
    path: string,
    body?: unknown,
    signal?: AbortSignal,
  ): Promise<T> =>
    run(() =>
      requestJson<T>(
        joinUrl(baseUrl, path),
        {
          method,
          credentials: 'include',
          ...(body === undefined
            ? {}
            : { headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) }),
          signal,
        },
        fetchImpl,
      ),
    )

  const projectPath = (id: string, suffix = ''): string =>
    `/api/projects/${encodeURIComponent(id)}${suffix}`

  return {
    list(params = {}, signal) {
      const qs = new URLSearchParams()
      if (params.limit !== undefined) qs.set('limit', String(params.limit))
      if (params.cursor) qs.set('cursor', params.cursor)
      const suffix = qs.toString()
      return send<ProjectPageDTO>('GET', `/api/projects${suffix ? `?${suffix}` : ''}`, undefined, signal)
    },
    createProject: (req, signal) => send<CreateProjectResultDTO>('POST', '/api/projects', req, signal),
    get: (id, signal) => send<ProjectDetailDTO>('GET', projectPath(id), undefined, signal),
    async rename(id, name, expectedRevision, signal) {
      const res = await send<{ project: ProjectDTO }>(
        'PATCH',
        projectPath(id),
        {
          name,
          ...(expectedRevision !== undefined ? { expected_revision: expectedRevision } : {}),
        },
        signal,
      )
      return res.project
    },
    remove: (id, signal) =>
      send<{ deleted: true; id: string }>('DELETE', projectPath(id), undefined, signal),
    async archive(id, expectedRevision, signal) {
      const res = await send<{ project: ProjectDTO }>(
        'POST',
        projectPath(id, '/archive'),
        expectedRevision !== undefined ? { expected_revision: expectedRevision } : {},
        signal,
      )
      return res.project
    },
    async listFolders(projectId, signal) {
      const res = await send<{ folders: ProjectFolderDTO[] }>(
        'GET',
        projectPath(projectId, '/folders'),
        undefined,
        signal,
      )
      return res.folders ?? []
    },
    async createFolder(projectId, req, signal) {
      const res = await send<{ folder: ProjectFolderDTO }>(
        'POST',
        projectPath(projectId, '/folders'),
        req,
        signal,
      )
      return res.folder
    },
    async renameFolder(projectId, folderId, name, signal) {
      const res = await send<{ folder: ProjectFolderDTO }>(
        'PATCH',
        projectPath(projectId, `/folders/${encodeURIComponent(folderId)}`),
        { name },
        signal,
      )
      return res.folder
    },
    deleteFolder: (projectId, folderId, signal) =>
      send<{ deleted: true }>(
        'DELETE',
        projectPath(projectId, `/folders/${encodeURIComponent(folderId)}`),
        undefined,
        signal,
      ),
    async moveFolder(projectId, folderId, parentId, signal) {
      const res = await send<{ folder: ProjectFolderDTO }>(
        'POST',
        projectPath(projectId, `/folders/${encodeURIComponent(folderId)}/move`),
        parentId !== undefined ? { parent_id: parentId } : {},
        signal,
      )
      return res.folder
    },
    async listAssets(projectId, signal) {
      const res = await send<{ asset_links: ProjectAssetLinkDTO[] }>(
        'GET',
        projectPath(projectId, '/assets'),
        undefined,
        signal,
      )
      return res.asset_links ?? []
    },
    async linkAsset(projectId, req, signal) {
      const res = await send<{ asset_link: ProjectAssetLinkDTO }>(
        'POST',
        projectPath(projectId, '/assets'),
        req,
        signal,
      )
      return res.asset_link
    },
    unlinkAsset: (projectId, linkId, signal) =>
      send<{ asset_link: ProjectAssetLinkDTO; unlinked: true }>(
        'DELETE',
        projectPath(projectId, `/assets/${encodeURIComponent(linkId)}`),
        undefined,
        signal,
      ),
    async moveAsset(projectId, linkId, folderId, signal) {
      const res = await send<{ asset_link: ProjectAssetLinkDTO }>(
        'POST',
        projectPath(projectId, `/assets/${encodeURIComponent(linkId)}/move`),
        folderId !== undefined ? { folder_id: folderId } : {},
        signal,
      )
      return res.asset_link
    },
    async listHistory(projectId, limit, signal) {
      const qs = limit !== undefined ? `?limit=${encodeURIComponent(String(limit))}` : ''
      const res = await send<{ entries: ProjectHistoryEntryDTO[] }>(
        'GET',
        projectPath(projectId, `/history${qs}`),
        undefined,
        signal,
      )
      return res.entries ?? []
    },
    async getAdminSummary(signal) {
      const res = await send<{ summary: ProjectAdminSummaryDTO }>(
        'GET',
        '/api/admin/projects/summary',
        undefined,
        signal,
      )
      return res.summary
    },
  }
}
