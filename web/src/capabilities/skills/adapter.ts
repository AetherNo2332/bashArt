/**
 * skills 能力包真实 HTTP 适配器（与后端 `capability/skills/surface/http` 逐字对齐）。
 *
 * 职责边界：
 * - 调后端 `/skills/*`、`/admin/skills/*`、`/admin/skill-curation`、`/admin/agent/skill-defaults` 端点，
 *   完成 wire DTO ↔ 端口类型与错误分类映射；
 * - 不含 React / feature 依赖；不重算权限、版本冲突或默认规则；
 * - `baseUrl` 由装配层单一 `createCapabilityRuntime()` 注入（缺省 `''`）；所有请求带 `credentials: 'include'`；
 * - `AbortSignal` 原样透传给注入的 `fetchImpl`。
 */

import { HttpError, joinUrl, requestJson, type FetchLike } from '@/foundation/http'
import type {
  AdminSkillPage,
  AdminSkillPageWire,
  AgentSkillDefaultDTO,
  AgentSkillDefaultInput,
  AgentSkillDefaultInputWire,
  AgentSkillDefaultsSnapshotDTO,
  AgentSkillDefaultsSnapshotWire,
  AgentSkillDefaultWire,
  CreateSkillRequest,
  CurationAssignmentDTO,
  CurationAssignmentWire,
  CurationCategoryDTO,
  CurationCategoryWire,
  CurationRootDTO,
  CurationRootWire,
  CurationSnapshotDTO,
  CurationSnapshotWire,
  InspectSkillZipBundleRequest,
  InstallSkillRequest,
  InstallSkillZipBundleRequest,
  InstallSkillZipBundleResultDTO,
  InstallSkillZipBundleResultWire,
  InstallSkillZipRequest,
  ListAdminSkillsQuery,
  ListSkillsQuery,
  ResolvedSkillDTO,
  ResolvedSkillsSnapshotDTO,
  ResolvedSkillsSnapshotWire,
  ResolvedSkillWire,
  SaveSkillFilesRequest,
  SaveSkillFilesResultDTO,
  SaveSkillFilesResultWire,
  SetLibraryCategoryRequest,
  SkillCategoryCreateRequest,
  SkillCategoryListWire,
  SkillCountsDTO,
  SkillCountsWire,
  SkillDetailDTO,
  SkillDetailWire,
  SkillFileInput,
  SkillFileInputWire,
  SkillLibraryCategoryDTO,
  SkillLibraryCategoryWire,
  SkillListPage,
  SkillListPageWire,
  SkillPackageFileDTO,
  SkillPackageFileWire,
  SkillsError,
  SkillsErrorCode,
  SkillSummaryDTO,
  SkillSummaryWire,
  SkillVersionDTO,
  SkillVersionWire,
  SkillZipBundleInstallItemDTO,
  SkillZipBundleInstallItemWire,
  SkillZipBundleItemDTO,
  SkillZipBundleItemWire,
  SkillZipBundlePreviewDTO,
  SkillZipBundlePreviewWire,
  UpdateAgentSkillDefaultsRequest,
  UpdateCurationRequest,
  UpdateSkillRequest,
  UpdateSkillStatusRequest,
  UserSkillStateDTO,
  UserSkillStateWire,
} from './contracts'
import type {
  SkillsAdminConfigPort,
  SkillsAdminPort,
  SkillsAuthoringPort,
  SkillsCatalogPort,
  SkillsLibraryPort,
} from './ports'

export interface SkillsAdapterDeps {
  baseUrl?: string
  fetchImpl: FetchLike
}

export interface SkillsAdapter
  extends SkillsCatalogPort,
    SkillsAuthoringPort,
    SkillsLibraryPort,
    SkillsAdminPort,
    SkillsAdminConfigPort {}

function classify(code: string, status: number, message: string): SkillsError {
  let kind: SkillsErrorCode
  switch (code) {
    case 'skills.invalid':
    case 'skills.body':
    case 'skills.revision':
    case 'skills.too_large':
      kind = 'invalid'
      break
    case 'skills.unauthenticated':
      kind = 'unauthenticated'
      break
    case 'skills.forbidden':
      kind = 'forbidden'
      break
    case 'skills.not_found':
    case 'skills.route':
      kind = 'not_found'
      break
    case 'skills.conflict':
    case 'skills.revision_conflict':
      kind = 'conflict'
      break
    case 'skills.method':
      kind = 'method'
      break
    case 'skills.unsupported':
      kind = 'unsupported'
      break
    case 'skills.unavailable':
      kind = 'unavailable'
      break
    default:
      switch (status) {
        case 400:
        case 413:
          kind = 'invalid'
          break
        case 401:
          kind = 'unauthenticated'
          break
        case 403:
          kind = 'forbidden'
          break
        case 404:
          kind = 'not_found'
          break
        case 405:
          kind = 'method'
          break
        case 409:
          kind = 'conflict'
          break
        case 501:
          kind = 'unsupported'
          break
        case 503:
          kind = 'unavailable'
          break
        default:
          kind = 'unknown'
      }
  }
  return { kind, status, code, message }
}

function isSkillsError(err: unknown): err is SkillsError {
  return (
    typeof err === 'object' &&
    err !== null &&
    typeof (err as SkillsError).kind === 'string' &&
    typeof (err as SkillsError).status === 'number' &&
    typeof (err as SkillsError).code === 'string'
  )
}

function normalize(err: unknown): SkillsError {
  if (isSkillsError(err)) return err
  if (err instanceof HttpError) {
    return classify(err.code ?? '', err.status, err.message)
  }
  if (err instanceof Error && err.name === 'AbortError') {
    return { kind: 'aborted', status: 0, code: '', message: err.message }
  }
  const message = err instanceof Error ? err.message : String(err)
  return { kind: 'network', status: 0, code: '', message }
}

function summaryFromWire(wire: SkillSummaryWire): SkillSummaryDTO {
  return {
    id: wire.id,
    slug: wire.slug,
    ownerUserId: wire.owner_user_id,
    authorName: wire.author_name ?? '',
    scope: wire.scope,
    name: wire.name,
    summary: wire.summary,
    status: wire.status,
    tags: [...(wire.tags ?? [])],
    iconResourceId: wire.icon_resource_id ?? '',
    categoryId: wire.category_id ?? '',
    currentVersionId: wire.current_version_id,
    versionLabel: wire.version_label,
    fileCount: wire.file_count,
    totalBytes: wire.total_bytes,
    revision: wire.revision,
    isFavorite: wire.is_favorite === true,
    isAdded: wire.is_added === true,
    libraryCategoryId: wire.library_category_id ?? '',
    createdAt: wire.created_at,
    updatedAt: wire.updated_at,
  }
}

function versionFromWire(wire: SkillVersionWire): SkillVersionDTO {
  return {
    id: wire.id,
    skillId: wire.skill_id,
    versionLabel: wire.version_label,
    summary: wire.summary,
    createdBy: wire.created_by,
    createdAt: wire.created_at,
  }
}

function fileFromWire(wire: SkillPackageFileWire): SkillPackageFileDTO {
  return {
    id: wire.id,
    skillId: wire.skill_id,
    versionId: wire.version_id,
    path: wire.path,
    content: wire.content,
    mimeType: wire.mime_type,
    sizeBytes: wire.size_bytes,
    createdAt: wire.created_at,
    updatedAt: wire.updated_at,
  }
}

function fileInputToWire(file: SkillFileInput): SkillFileInputWire {
  const wire: SkillFileInputWire = { path: file.path, content: file.content }
  if (file.mimeType !== undefined) wire.mime_type = file.mimeType
  return wire
}

function detailFromWire(wire: SkillDetailWire): SkillDetailDTO {
  return {
    ...summaryFromWire(wire),
    versions: (wire.versions ?? []).map(versionFromWire),
    files: (wire.files ?? []).map(fileFromWire),
  }
}

function countsFromWire(wire: SkillCountsWire | undefined): SkillCountsDTO {
  return {
    marketplace: wire?.marketplace ?? 0,
    mine: wire?.mine ?? 0,
    created: wire?.created ?? 0,
    favorites: wire?.favorites ?? 0,
    added: wire?.added ?? 0,
  }
}

function stateFromWire(wire: UserSkillStateWire): UserSkillStateDTO {
  return {
    userId: wire.user_id,
    skillId: wire.skill_id,
    isFavorite: wire.is_favorite === true,
    isAdded: wire.is_added === true,
    libraryCategoryId: wire.library_category_id ?? '',
    updatedAt: wire.updated_at,
  }
}

function categoryFromWire(wire: SkillLibraryCategoryWire): SkillLibraryCategoryDTO {
  return {
    id: wire.id,
    userId: wire.user_id,
    name: wire.name,
    sortOrder: wire.sort_order,
    createdAt: wire.created_at,
    updatedAt: wire.updated_at,
  }
}

function saveFilesResultFromWire(wire: SaveSkillFilesResultWire): SaveSkillFilesResultDTO {
  return {
    skillId: wire.skill_id,
    versionId: wire.version_id,
    versionLabel: wire.version_label,
    revision: wire.revision,
    fileCount: wire.file_count,
    totalBytes: wire.total_bytes,
    files: (wire.files ?? []).map(fileFromWire),
  }
}

function resolvedFromWire(wire: ResolvedSkillWire): ResolvedSkillDTO {
  return {
    skillId: wire.skill_id,
    slug: wire.slug,
    name: wire.name,
    summary: wire.summary,
    categoryId: wire.category_id ?? '',
    scope: wire.scope,
    source: wire.source,
    versionId: wire.version_id,
    versionLabel: wire.version_label,
    entryPath: wire.entry_path,
    instructions: wire.instructions,
    files: wire.files ?? [],
    bytes: wire.bytes,
    estimatedTokens: wire.estimated_tokens,
    sortOrder: wire.sort_order,
  }
}

function resolvedSnapshotFromWire(wire: ResolvedSkillsSnapshotWire): ResolvedSkillsSnapshotDTO {
  return {
    scope: wire.scope,
    items: (wire.items ?? []).map(resolvedFromWire),
    totalBytes: wire.total_bytes,
    estimatedTokens: wire.estimated_tokens,
  }
}

function zipBundleItemFromWire(wire: SkillZipBundleItemWire): SkillZipBundleItemDTO {
  return {
    path: wire.path,
    name: wire.name,
    slug: wire.slug,
    summary: wire.summary,
    fileCount: wire.file_count,
    totalBytes: wire.total_bytes,
    valid: wire.valid === true,
    error: wire.error ?? '',
  }
}

function zipBundlePreviewFromWire(wire: SkillZipBundlePreviewWire): SkillZipBundlePreviewDTO {
  return { items: (wire.items ?? []).map(zipBundleItemFromWire) }
}

function zipBundleInstallItemFromWire(
  wire: SkillZipBundleInstallItemWire,
): SkillZipBundleInstallItemDTO {
  return {
    ...zipBundleItemFromWire(wire),
    skillId: wire.skill_id ?? '',
    success: wire.success === true,
  }
}

function zipBundleInstallResultFromWire(
  wire: InstallSkillZipBundleResultWire,
): InstallSkillZipBundleResultDTO {
  return {
    items: (wire.items ?? []).map(zipBundleInstallItemFromWire),
    succeeded: wire.succeeded,
    failed: wire.failed,
  }
}

function rootFromWire(wire: CurationRootWire): CurationRootDTO {
  return {
    id: wire.id,
    rootTag: wire.root_tag,
    label: wire.label,
    icon: wire.icon ?? '',
    sortOrder: wire.sort_order,
    enabled: wire.enabled === true,
  }
}

function rootToWire(root: CurationRootDTO): CurationRootWire {
  const wire: CurationRootWire = {
    id: root.id,
    root_tag: root.rootTag,
    label: root.label,
    sort_order: root.sortOrder,
    enabled: root.enabled,
  }
  if (root.icon !== '') wire.icon = root.icon
  return wire
}

function curationCategoryFromWire(wire: CurationCategoryWire): CurationCategoryDTO {
  return {
    id: wire.id,
    rootTag: wire.root_tag,
    name: wire.name,
    sortOrder: wire.sort_order,
    enabled: wire.enabled === true,
  }
}

function curationCategoryToWire(cat: CurationCategoryDTO): CurationCategoryWire {
  return {
    id: cat.id,
    root_tag: cat.rootTag,
    name: cat.name,
    sort_order: cat.sortOrder,
    enabled: cat.enabled,
  }
}

function assignmentFromWire(wire: CurationAssignmentWire): CurationAssignmentDTO {
  return {
    skillId: wire.skill_id,
    rootTag: wire.root_tag,
    categoryId: wire.category_id,
  }
}

function assignmentToWire(a: CurationAssignmentDTO): CurationAssignmentWire {
  return {
    skill_id: a.skillId,
    root_tag: a.rootTag,
    category_id: a.categoryId,
  }
}

function curationFromWire(wire: CurationSnapshotWire): CurationSnapshotDTO {
  return {
    revision: wire.revision,
    roots: (wire.roots ?? []).map(rootFromWire),
    categories: (wire.categories ?? []).map(curationCategoryFromWire),
    assignments: (wire.assignments ?? []).map(assignmentFromWire),
    updatedBy: wire.updated_by ?? '',
    updatedAt: wire.updated_at ?? '',
  }
}

function defaultFromWire(wire: AgentSkillDefaultWire): AgentSkillDefaultDTO {
  return {
    scope: wire.scope,
    skillId: wire.skill_id,
    versionId: wire.version_id ?? '',
    sortOrder: wire.sort_order,
    enabled: wire.enabled === true,
    revision: wire.revision,
    updatedBy: wire.updated_by ?? '',
    updatedAt: wire.updated_at ?? '',
    skillName: wire.skill_name ?? '',
    skillStatus: wire.skill_status ?? '',
    fileCount: wire.file_count,
    totalBytes: wire.total_bytes,
    estimatedTokens: wire.estimated_tokens,
    dangling: wire.dangling === true,
  }
}

function defaultInputToWire(item: AgentSkillDefaultInput): AgentSkillDefaultInputWire {
  const wire: AgentSkillDefaultInputWire = {
    skill_id: item.skillId,
    sort_order: item.sortOrder,
    enabled: item.enabled,
  }
  if (item.versionId !== undefined) wire.version_id = item.versionId
  return wire
}

function defaultsSnapshotFromWire(
  wire: AgentSkillDefaultsSnapshotWire,
): AgentSkillDefaultsSnapshotDTO {
  return {
    scope: wire.scope,
    revision: wire.revision,
    items: (wire.items ?? []).map(defaultFromWire),
    totalBytes: wire.total_bytes,
    estimatedTokens: wire.estimated_tokens,
    danglingCount: wire.dangling_count,
    updatedBy: wire.updated_by ?? '',
    updatedAt: wire.updated_at ?? '',
  }
}

function buildQuery(entries: Record<string, string | number | null | undefined>): string {
  const params = new URLSearchParams()
  for (const [key, value] of Object.entries(entries)) {
    if (value === undefined || value === null || value === '') continue
    params.set(key, String(value))
  }
  return params.size > 0 ? `?${params.toString()}` : ''
}

function createBody(input: CreateSkillRequest): Record<string, unknown> {
  const body: Record<string, unknown> = { name: input.name }
  if (input.slug !== undefined) body.slug = input.slug
  if (input.scope !== undefined) body.scope = input.scope
  if (input.summary !== undefined) body.summary = input.summary
  if (input.status !== undefined) body.status = input.status
  if (input.tags !== undefined) body.tags = [...input.tags]
  if (input.iconResourceId !== undefined) body.icon_resource_id = input.iconResourceId
  if (input.categoryId !== undefined) body.category_id = input.categoryId
  if (input.versionLabel !== undefined) body.version_label = input.versionLabel
  if (input.files !== undefined) body.files = input.files.map(fileInputToWire)
  return body
}

function updateBody(input: UpdateSkillRequest): Record<string, unknown> {
  const body: Record<string, unknown> = {}
  if (input.name !== undefined) body.name = input.name
  if (input.summary !== undefined) body.summary = input.summary
  if (input.tags !== undefined) body.tags = [...input.tags]
  if (input.iconResourceId !== undefined) body.icon_resource_id = input.iconResourceId
  if (input.categoryId !== undefined) body.category_id = input.categoryId
  if (input.expectedRevision !== undefined) body.expected_revision = input.expectedRevision
  return body
}

function installBody(input: InstallSkillRequest): Record<string, unknown> {
  const body: Record<string, unknown> = { source: input.source }
  if (input.name !== undefined) body.name = input.name
  if (input.summary !== undefined) body.summary = input.summary
  if (input.slug !== undefined) body.slug = input.slug
  if (input.content !== undefined) body.content = input.content
  if (input.url !== undefined) body.url = input.url
  if (input.ref !== undefined) body.ref = input.ref
  if (input.path !== undefined) body.path = input.path
  if (input.tags !== undefined) body.tags = [...input.tags]
  if (input.iconResourceId !== undefined) body.icon_resource_id = input.iconResourceId
  if (input.categoryId !== undefined) body.category_id = input.categoryId
  if (input.files !== undefined) body.files = input.files.map(fileInputToWire)
  return body
}

function saveFilesBody(input: SaveSkillFilesRequest): Record<string, unknown> {
  const body: Record<string, unknown> = {
    base_version_id: input.baseVersionId,
    files: input.files.map(fileInputToWire),
  }
  if (input.versionLabel !== undefined) body.version_label = input.versionLabel
  if (input.summary !== undefined) body.summary = input.summary
  return body
}

export function createSkillsAdapter(deps: SkillsAdapterDeps): SkillsAdapter {
  const fetchImpl = deps.fetchImpl
  const baseUrl = deps.baseUrl ?? ''

  async function run<T>(fn: () => Promise<T>): Promise<T> {
    try {
      return await fn()
    } catch (err) {
      throw normalize(err)
    }
  }

  async function getJson<T>(path: string, signal?: AbortSignal): Promise<T> {
    return requestJson<T>(
      joinUrl(baseUrl, path),
      { method: 'GET', credentials: 'include', signal },
      fetchImpl,
    )
  }

  async function sendJson<T>(
    method: 'POST' | 'PUT' | 'PATCH',
    path: string,
    body?: unknown,
    signal?: AbortSignal,
  ): Promise<T> {
    const init: RequestInit =
      body === undefined
        ? { method, credentials: 'include', signal }
        : {
            method,
            headers: { 'Content-Type': 'application/json' },
            credentials: 'include',
            body: JSON.stringify(body),
            signal,
          }
    return requestJson<T>(joinUrl(baseUrl, path), init, fetchImpl)
  }

  async function deleteJson<T>(path: string, signal?: AbortSignal): Promise<T> {
    return requestJson<T>(
      joinUrl(baseUrl, path),
      { method: 'DELETE', credentials: 'include', signal },
      fetchImpl,
    )
  }

  return {
    listSkills(query?: ListSkillsQuery, signal?: AbortSignal): Promise<SkillListPage> {
      const qs = buildQuery({
        scope: query?.scope,
        q: query?.keyword,
        category_id: query?.categoryId,
        page: query?.page,
        page_size: query?.pageSize,
      })
      return run(async () => {
        const wire = await getJson<SkillListPageWire>(`/skills${qs}`, signal)
        const items = (wire.items ?? []).map(summaryFromWire)
        return {
          items,
          counts: countsFromWire(wire.counts),
          total: wire.total ?? items.length,
          page: wire.page ?? query?.page ?? 1,
          pageSize: wire.page_size ?? query?.pageSize ?? items.length,
        }
      })
    },

    getSkill(skillId: string, signal?: AbortSignal): Promise<SkillDetailDTO> {
      return run(async () => {
        const wire = await getJson<SkillDetailWire>(`/skills/${encodeURIComponent(skillId)}`, signal)
        return detailFromWire(wire)
      })
    },

    createSkill(input: CreateSkillRequest, signal?: AbortSignal): Promise<SkillDetailDTO> {
      return run(async () => {
        const wire = await sendJson<SkillDetailWire>('POST', '/skills', createBody(input), signal)
        return detailFromWire(wire)
      })
    },

    updateSkill(
      skillId: string,
      input: UpdateSkillRequest,
      signal?: AbortSignal,
    ): Promise<SkillDetailDTO> {
      return run(async () => {
        const wire = await sendJson<SkillDetailWire>(
          'PUT',
          `/skills/${encodeURIComponent(skillId)}`,
          updateBody(input),
          signal,
        )
        return detailFromWire(wire)
      })
    },

    deleteSkill(skillId: string, signal?: AbortSignal): Promise<void> {
      return run(async () => {
        await deleteJson<unknown>(`/skills/${encodeURIComponent(skillId)}`, signal)
      })
    },

    installSkill(input: InstallSkillRequest, signal?: AbortSignal): Promise<SkillDetailDTO> {
      return run(async () => {
        const wire = await sendJson<SkillDetailWire>(
          'POST',
          '/skills/install',
          installBody(input),
          signal,
        )
        return detailFromWire(wire)
      })
    },

    installSkillZip(input: InstallSkillZipRequest, signal?: AbortSignal): Promise<SkillDetailDTO> {
      return run(async () => {
        const form = new FormData()
        form.append('file', input.file, input.filename ?? 'skill.zip')
        if (input.name) form.append('name', input.name)
        if (input.summary) form.append('summary', input.summary)
        if (input.collection) form.append('collection', 'true')
        if (input.slug) form.append('slug', input.slug)
        if (input.path) form.append('path', input.path)
        if (input.categoryId) form.append('category_id', input.categoryId)
        const wire = await requestJson<SkillDetailWire>(
          joinUrl(baseUrl, '/skills/install/zip'),
          { method: 'POST', credentials: 'include', body: form, signal },
          fetchImpl,
        )
        return detailFromWire(wire)
      })
    },

    inspectSkillZipBundle(
      input: InspectSkillZipBundleRequest,
      signal?: AbortSignal,
    ): Promise<SkillZipBundlePreviewDTO> {
      return run(async () => {
        const form = new FormData()
        form.append('file', input.file, input.filename ?? 'skill.zip')
        if (input.path) form.append('path', input.path)
        const wire = await requestJson<SkillZipBundlePreviewWire>(
          joinUrl(baseUrl, '/skills/install/zip/bundle/inspect'),
          { method: 'POST', credentials: 'include', body: form, signal },
          fetchImpl,
        )
        return zipBundlePreviewFromWire(wire)
      })
    },

    installSkillZipBundle(
      input: InstallSkillZipBundleRequest,
      signal?: AbortSignal,
    ): Promise<InstallSkillZipBundleResultDTO> {
      return run(async () => {
        const form = new FormData()
        form.append('file', input.file, input.filename ?? 'skill.zip')
        for (const path of input.paths) form.append('paths', path)
        if (input.path) form.append('path', input.path)
        if (input.categoryId) form.append('category_id', input.categoryId)
        for (const tag of input.tags ?? []) form.append('tags', tag)
        const wire = await requestJson<InstallSkillZipBundleResultWire>(
          joinUrl(baseUrl, '/skills/install/zip/bundle/install'),
          { method: 'POST', credentials: 'include', body: form, signal },
          fetchImpl,
        )
        return zipBundleInstallResultFromWire(wire)
      })
    },

    favoriteSkill(skillId: string, signal?: AbortSignal): Promise<UserSkillStateDTO> {
      return run(async () => {
        const wire = await sendJson<UserSkillStateWire>(
          'POST',
          `/skills/${encodeURIComponent(skillId)}/favorite`,
          undefined,
          signal,
        )
        return stateFromWire(wire)
      })
    },

    unfavoriteSkill(skillId: string, signal?: AbortSignal): Promise<UserSkillStateDTO> {
      return run(async () => {
        const wire = await deleteJson<UserSkillStateWire>(
          `/skills/${encodeURIComponent(skillId)}/favorite`,
          signal,
        )
        return stateFromWire(wire)
      })
    },

    addSkill(skillId: string, signal?: AbortSignal): Promise<UserSkillStateDTO> {
      return run(async () => {
        const wire = await sendJson<UserSkillStateWire>(
          'POST',
          `/skills/${encodeURIComponent(skillId)}/add`,
          undefined,
          signal,
        )
        return stateFromWire(wire)
      })
    },

    removeSkill(skillId: string, signal?: AbortSignal): Promise<UserSkillStateDTO> {
      return run(async () => {
        const wire = await deleteJson<UserSkillStateWire>(
          `/skills/${encodeURIComponent(skillId)}/add`,
          signal,
        )
        return stateFromWire(wire)
      })
    },

    setLibraryCategory(
      skillId: string,
      input: SetLibraryCategoryRequest,
      signal?: AbortSignal,
    ): Promise<UserSkillStateDTO> {
      return run(async () => {
        const wire = await sendJson<UserSkillStateWire>(
          'PUT',
          `/skills/${encodeURIComponent(skillId)}/library-category`,
          { library_category_id: input.libraryCategoryId },
          signal,
        )
        return stateFromWire(wire)
      })
    },

    listCategories(signal?: AbortSignal): Promise<SkillLibraryCategoryDTO[]> {
      return run(async () => {
        const wire = await getJson<SkillCategoryListWire>('/skills/categories', signal)
        return (wire.items ?? []).map(categoryFromWire)
      })
    },

    createCategory(
      input: SkillCategoryCreateRequest,
      signal?: AbortSignal,
    ): Promise<SkillLibraryCategoryDTO> {
      const body: Record<string, unknown> = { name: input.name }
      if (input.sortOrder !== undefined) body.sort_order = input.sortOrder
      return run(async () => {
        const wire = await sendJson<SkillLibraryCategoryWire>(
          'POST',
          '/skills/categories',
          body,
          signal,
        )
        return categoryFromWire(wire)
      })
    },

    deleteCategory(categoryId: string, signal?: AbortSignal): Promise<void> {
      return run(async () => {
        await deleteJson<unknown>(`/skills/categories/${encodeURIComponent(categoryId)}`, signal)
      })
    },

    readSkillFiles(skillId: string, signal?: AbortSignal): Promise<SaveSkillFilesResultDTO> {
      return run(async () => {
        const wire = await getJson<SaveSkillFilesResultWire>(
          `/skills/${encodeURIComponent(skillId)}/files`,
          signal,
        )
        return saveFilesResultFromWire(wire)
      })
    },

    readSkillVersionFiles(
      skillId: string,
      versionId: string,
      signal?: AbortSignal,
    ): Promise<SaveSkillFilesResultDTO> {
      return run(async () => {
        const wire = await getJson<SaveSkillFilesResultWire>(
          `/skills/${encodeURIComponent(skillId)}/versions/${encodeURIComponent(versionId)}/files`,
          signal,
        )
        return saveFilesResultFromWire(wire)
      })
    },

    saveSkillFiles(
      skillId: string,
      input: SaveSkillFilesRequest,
      signal?: AbortSignal,
    ): Promise<SaveSkillFilesResultDTO> {
      return run(async () => {
        const wire = await sendJson<SaveSkillFilesResultWire>(
          'PUT',
          `/skills/${encodeURIComponent(skillId)}/files`,
          saveFilesBody(input),
          signal,
        )
        return saveFilesResultFromWire(wire)
      })
    },

    updateSkillStatus(
      skillId: string,
      input: UpdateSkillStatusRequest,
      signal?: AbortSignal,
    ): Promise<SkillSummaryDTO> {
      const body: Record<string, unknown> = { status: input.status }
      if (input.expectedRevision !== undefined) body.expected_revision = input.expectedRevision
      return run(async () => {
        const wire = await sendJson<SkillSummaryWire>(
          'PUT',
          `/skills/${encodeURIComponent(skillId)}/status`,
          body,
          signal,
        )
        return summaryFromWire(wire)
      })
    },

    getCuration(signal?: AbortSignal): Promise<CurationSnapshotDTO> {
      return run(async () => {
        const wire = await getJson<CurationSnapshotWire>('/skills/curation', signal)
        return curationFromWire(wire)
      })
    },

    resolveSkills(scope?: string, signal?: AbortSignal): Promise<ResolvedSkillsSnapshotDTO> {
      const qs = buildQuery({ scope })
      return run(async () => {
        const wire = await getJson<ResolvedSkillsSnapshotWire>(`/skills/resolved${qs}`, signal)
        return resolvedSnapshotFromWire(wire)
      })
    },

    listAdminSkills(query?: ListAdminSkillsQuery, signal?: AbortSignal): Promise<AdminSkillPage> {
      const qs = buildQuery({
        q: query?.keyword,
        status: query?.status,
        scope: query?.scope,
        tag: query?.tag,
        page: query?.page,
        page_size: query?.pageSize,
      })
      return run(async () => {
        const wire = await getJson<AdminSkillPageWire>(`/admin/skills${qs}`, signal)
        const items = (wire.items ?? []).map(summaryFromWire)
        return {
          items,
          total: wire.total ?? items.length,
          page: wire.page ?? query?.page ?? 1,
          pageSize: wire.page_size ?? query?.pageSize ?? items.length,
        }
      })
    },

    getAdminSkill(skillId: string, signal?: AbortSignal): Promise<SkillDetailDTO> {
      return run(async () => {
        const wire = await getJson<SkillDetailWire>(
          `/admin/skills/${encodeURIComponent(skillId)}`,
          signal,
        )
        return detailFromWire(wire)
      })
    },

    updateAdminSkill(
      skillId: string,
      input: UpdateSkillRequest,
      signal?: AbortSignal,
    ): Promise<SkillDetailDTO> {
      return run(async () => {
        const wire = await sendJson<SkillDetailWire>(
          'PUT',
          `/admin/skills/${encodeURIComponent(skillId)}`,
          updateBody(input),
          signal,
        )
        return detailFromWire(wire)
      })
    },

    updateAdminSkillStatus(
      skillId: string,
      input: UpdateSkillStatusRequest,
      signal?: AbortSignal,
    ): Promise<SkillSummaryDTO> {
      const body: Record<string, unknown> = { status: input.status }
      if (input.expectedRevision !== undefined) body.expected_revision = input.expectedRevision
      return run(async () => {
        const wire = await sendJson<SkillSummaryWire>(
          'PATCH',
          `/admin/skills/${encodeURIComponent(skillId)}/status`,
          body,
          signal,
        )
        return summaryFromWire(wire)
      })
    },

    deleteAdminSkill(skillId: string, signal?: AbortSignal): Promise<void> {
      return run(async () => {
        await deleteJson<unknown>(`/admin/skills/${encodeURIComponent(skillId)}`, signal)
      })
    },

    readAdminSkillFiles(skillId: string, signal?: AbortSignal): Promise<SaveSkillFilesResultDTO> {
      return run(async () => {
        const wire = await getJson<SaveSkillFilesResultWire>(
          `/admin/skills/${encodeURIComponent(skillId)}/files`,
          signal,
        )
        return saveFilesResultFromWire(wire)
      })
    },

    saveAdminSkillFiles(
      skillId: string,
      input: SaveSkillFilesRequest,
      signal?: AbortSignal,
    ): Promise<SaveSkillFilesResultDTO> {
      return run(async () => {
        const wire = await sendJson<SaveSkillFilesResultWire>(
          'PUT',
          `/admin/skills/${encodeURIComponent(skillId)}/files`,
          saveFilesBody(input),
          signal,
        )
        return saveFilesResultFromWire(wire)
      })
    },

    getAdminCuration(signal?: AbortSignal): Promise<CurationSnapshotDTO> {
      return run(async () => {
        const wire = await getJson<CurationSnapshotWire>('/admin/skill-curation', signal)
        return curationFromWire(wire)
      })
    },

    updateAdminCuration(
      input: UpdateCurationRequest,
      signal?: AbortSignal,
    ): Promise<CurationSnapshotDTO> {
      const body = {
        expected_revision: input.expectedRevision,
        roots: input.roots.map(rootToWire),
        categories: input.categories.map(curationCategoryToWire),
        assignments: input.assignments.map(assignmentToWire),
      }
      return run(async () => {
        const wire = await sendJson<CurationSnapshotWire>(
          'PUT',
          '/admin/skill-curation',
          body,
          signal,
        )
        return curationFromWire(wire)
      })
    },

    getAgentSkillDefaults(
      scope?: string,
      signal?: AbortSignal,
    ): Promise<AgentSkillDefaultsSnapshotDTO> {
      const qs = buildQuery({ scope })
      return run(async () => {
        const wire = await getJson<AgentSkillDefaultsSnapshotWire>(
          `/admin/agent/skill-defaults${qs}`,
          signal,
        )
        return defaultsSnapshotFromWire(wire)
      })
    },

    updateAgentSkillDefaults(
      input: UpdateAgentSkillDefaultsRequest,
      signal?: AbortSignal,
    ): Promise<AgentSkillDefaultsSnapshotDTO> {
      const body = {
        scope: input.scope,
        expected_revision: input.expectedRevision,
        items: input.items.map(defaultInputToWire),
      }
      return run(async () => {
        const wire = await sendJson<AgentSkillDefaultsSnapshotWire>(
          'PUT',
          '/admin/agent/skill-defaults',
          body,
          signal,
        )
        return defaultsSnapshotFromWire(wire)
      })
    },
  }
}
