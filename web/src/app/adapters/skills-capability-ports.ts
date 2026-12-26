import type {
  InstallSkillRequest,
  SkillFileInput,
  SkillPackageFileDTO,
  SkillQueryScope,
  SkillsAdapter,
  SkillSummaryDTO,
  SkillVersionDTO,
} from '@/capabilities/skills'
import { languageFromPath, mimeTypeFromLanguage } from '@/features/skills'
import type {
  SkillFilesSnapshot,
  SkillItem,
  SkillLibraryCategory,
  SkillListQuery,
  SkillListResult,
  SkillPackageFile,
  SkillScope,
  SkillStatusUpdateResult,
  SkillVersionSummary,
  SkillsPorts,
} from '@/features/skills'

type SkillInstallDraft = Parameters<SkillsPorts['installSkill']>[0]
type SkillEditorDraft = Parameters<SkillsPorts['updateSkill']>[1]
type SkillBundlePreview = Awaited<ReturnType<SkillsPorts['inspectSkillZipBundle']>>
type SkillBundleInstallResult = Awaited<ReturnType<SkillsPorts['installSkillZipBundle']>>

export interface SkillsCapabilityPortsOptions {
  /** 当前登录账号 user_id；用于派生 `isOwner` 并随账号切换重建端口。 */
  accountScope: string
}

const SCOPE_TO_QUERY: Readonly<Record<SkillScope, SkillQueryScope>> = {
  public: 'marketplace',
  mine: 'mine',
  created: 'created',
  favorites: 'favorites',
}

const MIME_TO_LANGUAGE: Readonly<Record<string, string>> = {
  'text/markdown': 'markdown',
  'text/x-markdown': 'markdown',
  'application/json': 'json',
  'text/json': 'json',
  'application/yaml': 'yaml',
  'application/x-yaml': 'yaml',
  'text/yaml': 'yaml',
  'text/x-yaml': 'yaml',
  'text/javascript': 'javascript',
  'application/javascript': 'javascript',
  'application/typescript': 'typescript',
  'text/typescript': 'typescript',
  'text/x-python': 'python',
  'application/x-python': 'python',
  'text/x-sh': 'shell',
  'application/x-sh': 'shell',
  'text/x-shellscript': 'shell',
  'text/html': 'html',
  'text/css': 'css',
  'application/xml': 'xml',
  'text/xml': 'xml',
  'text/csv': 'csv',
  'text/plain': 'plaintext',
}

function toEpochMs(raw: string | undefined): number {
  if (!raw || raw.startsWith('0001-01-01')) return 0
  const parsed = Date.parse(raw)
  return Number.isFinite(parsed) ? parsed : 0
}

function mimeTypeToLanguage(mimeType: string, path: string): string {
  const normalized = (mimeType.split(';')[0] ?? '').trim().toLowerCase()
  const byMime = MIME_TO_LANGUAGE[normalized]
  if (byMime) return byMime
  return languageFromPath(path)
}

function mapFileDto(file: SkillPackageFileDTO): SkillPackageFile {
  return {
    path: file.path,
    content: file.content,
    language: mimeTypeToLanguage(file.mimeType, file.path),
    sizeBytes: file.sizeBytes,
    modifiedAt: toEpochMs(file.updatedAt) || toEpochMs(file.createdAt),
  }
}

function mapVersionDto(version: SkillVersionDTO): SkillVersionSummary {
  return {
    id: version.id,
    versionLabel: version.versionLabel,
    summary: version.summary,
    createdAt: toEpochMs(version.createdAt),
  }
}

function mapFileInput(file: SkillPackageFile): SkillFileInput {
  const mimeType = mimeTypeFromLanguage(file.language, file.path)
  if (mimeType === undefined) return { path: file.path, content: file.content }
  return { path: file.path, content: file.content, mimeType }
}

function mapSkillDto(
  dto: SkillSummaryDTO,
  accountScope: string,
  files: readonly SkillPackageFileDTO[] = [],
  versions: readonly SkillVersionDTO[] = [],
): SkillItem {
  const mappedFiles = files.map(mapFileDto)
  const entry = mappedFiles.find((file) => file.path.toLowerCase() === 'skill.md') ?? null
  return {
    id: dto.id,
    name: dto.name,
    author: dto.authorName.trim(),
    category: dto.categoryId || dto.libraryCategoryId || '',
    libraryCategoryId: dto.libraryCategoryId,
    summary: dto.summary,
    description: entry ? entry.content : dto.summary,
    kind: dto.scope,
    status: dto.status,
    isPrivate: dto.scope === 'user',
    isAdded: dto.isAdded,
    isFavorite: dto.isFavorite,
    likeCount: 0,
    addedCount: 0,
    isOwner: accountScope !== '' && dto.ownerUserId === accountScope,
    revision: dto.revision,
    versions: versions.map(mapVersionDto),
    createdAt: toEpochMs(dto.createdAt),
    updatedAt: toEpochMs(dto.updatedAt),
    files: mappedFiles,
  }
}

function isErrorWith(err: unknown, kind: string, status: number): boolean {
  if (typeof err !== 'object' || err === null) return false
  const candidate = err as { kind?: unknown; status?: unknown }
  return candidate.kind === kind || candidate.status === status
}

function buildInstallRequest(draft: SkillInstallDraft): InstallSkillRequest {
  const req: InstallSkillRequest = { source: draft.mode }
  if (draft.categoryId) req.categoryId = draft.categoryId
  if (draft.mode === 'markdown') {
    req.content = draft.markdown
    if (draft.name.trim()) req.name = draft.name.trim()
    if (draft.summary.trim()) req.summary = draft.summary.trim()
  } else if (draft.mode === 'blank') {
    req.name = draft.name.trim()
    if (draft.summary.trim()) req.summary = draft.summary.trim()
  } else if (draft.mode === 'github') {
    req.url = draft.githubUrl.trim()
    if (draft.githubRef.trim()) req.ref = draft.githubRef.trim()
    if (draft.githubSubdir.trim()) req.path = draft.githubSubdir.trim()
  }
  return req
}

/**
 * skills 能力包 → skills 域端口翻译（装配层薄转发）。
 */
export function createSkillsCapabilityPorts(
  adapter: SkillsAdapter,
  options: SkillsCapabilityPortsOptions,
): SkillsPorts {
  const accountScope = options.accountScope

  return {
    available: true,
    accountScope,

    async listSkills(query: SkillListQuery, signal?: AbortSignal): Promise<SkillListResult> {
      const page = await adapter.listSkills(
        {
          scope: SCOPE_TO_QUERY[query.scope],
          ...(query.keyword?.trim() ? { keyword: query.keyword.trim() } : {}),
          ...(query.categoryId ? { categoryId: query.categoryId } : {}),
          ...(query.page !== undefined ? { page: query.page } : {}),
          ...(query.pageSize !== undefined ? { pageSize: query.pageSize } : {}),
        },
        signal,
      )
      return {
        items: page.items.map((item) => mapSkillDto(item, accountScope)),
        total: page.total,
        counts: {
          public: page.counts.marketplace,
          mine: page.counts.mine,
          created: page.counts.created,
          favorites: page.counts.favorites,
        },
      }
    },

    async getSkillDetail(skillId: string, signal?: AbortSignal): Promise<SkillItem | null> {
      try {
        const detail = await adapter.getSkill(skillId, signal)
        return mapSkillDto(detail, accountScope, detail.files, detail.versions)
      } catch (err) {
        if (isErrorWith(err, 'not_found', 404)) return null
        throw err
      }
    },

    async installSkill(
      draft: SkillInstallDraft,
      signal?: AbortSignal,
    ): Promise<{ skillId: string } | null> {
      const detail = await adapter.installSkill(buildInstallRequest(draft), signal)
      return { skillId: detail.id }
    },

    async installSkillZip(
      file: File,
      zipOptions?: { categoryId?: string | null; path?: string; name?: string; summary?: string; collection?: boolean },
      signal?: AbortSignal,
    ): Promise<{ skillId: string } | null> {
      const detail = await adapter.installSkillZip(
        {
          file,
          filename: file.name,
          ...(zipOptions?.collection ? { collection: true } : {}),
          ...(zipOptions?.categoryId ? { categoryId: zipOptions.categoryId } : {}),
          ...(zipOptions?.path?.trim() ? { path: zipOptions.path.trim() } : {}),
          ...(zipOptions?.name?.trim() ? { name: zipOptions.name.trim() } : {}),
          ...(zipOptions?.summary?.trim() ? { summary: zipOptions.summary.trim() } : {}),
        },
        signal,
      )
      return { skillId: detail.id }
    },

    async inspectSkillZipBundle(
      file: File,
      options?: { path?: string },
      signal?: AbortSignal,
    ): Promise<SkillBundlePreview> {
      const path = options?.path?.trim()
      return adapter.inspectSkillZipBundle(
        {
          file,
          filename: file.name,
          ...(path ? { path } : {}),
        },
        signal,
      )
    },

    async installSkillZipBundle(
      file: File,
      options: {
        paths: readonly string[]
        path?: string
        categoryId?: string | null
        tags?: readonly string[]
      },
      signal?: AbortSignal,
    ): Promise<SkillBundleInstallResult> {
      const path = options.path?.trim()
      return adapter.installSkillZipBundle(
        {
          file,
          filename: file.name,
          paths: [...options.paths],
          ...(path ? { path } : {}),
          ...(options.categoryId ? { categoryId: options.categoryId } : {}),
          ...(options.tags ? { tags: [...options.tags] } : {}),
        },
        signal,
      )
    },

    async updateSkill(
      skillId: string,
      draft: SkillEditorDraft,
      signal?: AbortSignal,
    ): Promise<boolean> {
      await adapter.updateSkill(
        skillId,
        {
          name: draft.name,
          summary: draft.summary,
          ...(draft.categoryId !== null ? { categoryId: draft.categoryId } : {}),
        },
        signal,
      )
      return true
    },

    async updateSkillStatus(
      skillId: string,
      status,
      expectedRevision: number,
      signal?: AbortSignal,
    ): Promise<SkillStatusUpdateResult> {
      const updated = await adapter.updateSkillStatus(
        skillId,
        { status, expectedRevision },
        signal,
      )
      return { status: updated.status, revision: updated.revision }
    },

    async deleteSkill(skillId: string, signal?: AbortSignal): Promise<void> {
      await adapter.deleteSkill(skillId, signal)
    },

    async toggleFavorite(
      skillId: string,
      favorite: boolean,
      signal?: AbortSignal,
    ): Promise<boolean> {
      const state = favorite
        ? await adapter.favoriteSkill(skillId, signal)
        : await adapter.unfavoriteSkill(skillId, signal)
      return state.isFavorite
    },

    async toggleAdded(skillId: string, added: boolean, signal?: AbortSignal): Promise<boolean> {
      const state = added
        ? await adapter.addSkill(skillId, signal)
        : await adapter.removeSkill(skillId, signal)
      return state.isAdded
    },

    async setLibraryCategory(
      skillId: string,
      categoryId: string,
      signal?: AbortSignal,
    ): Promise<{ libraryCategoryId: string }> {
      const state = await adapter.setLibraryCategory(
        skillId,
        { libraryCategoryId: categoryId },
        signal,
      )
      return { libraryCategoryId: state.libraryCategoryId }
    },

    async listCategories(
      scope: SkillScope,
      signal?: AbortSignal,
    ): Promise<SkillLibraryCategory[]> {
      if (scope === 'public') {
        const snapshot = await adapter.getCuration(signal)
        const counts = new Map<string, number>()
        for (const assignment of snapshot.assignments) {
          counts.set(assignment.categoryId, (counts.get(assignment.categoryId) ?? 0) + 1)
        }
        return [...snapshot.categories]
          .filter((category) => category.enabled)
          .sort((a, b) => a.sortOrder - b.sortOrder)
          .map((category) => ({
            id: category.id,
            name: category.name,
            scope: 'platform',
            count: counts.get(category.id) ?? 0,
          }))
      }
      const categories = await adapter.listCategories(signal)
      return [...categories]
        .sort((a, b) => a.sortOrder - b.sortOrder)
        .map((category) => ({
          id: category.id,
          name: category.name,
          scope: 'personal',
          count: 0,
        }))
    },

    async createCategory(name: string, signal?: AbortSignal): Promise<SkillLibraryCategory> {
      const created = await adapter.createCategory({ name: name.trim() }, signal)
      return {
        id: created.id,
        name: created.name,
        scope: 'personal',
        count: 0,
      }
    },

    async deleteCategory(categoryId: string, signal?: AbortSignal): Promise<void> {
      await adapter.deleteCategory(categoryId, signal)
    },

    async readSkillFiles(skillId: string, signal?: AbortSignal): Promise<SkillFilesSnapshot> {
      const result = await adapter.readSkillFiles(skillId, signal)
      return {
        files: result.files.map(mapFileDto),
        versionId: result.versionId,
      }
    },

    async readSkillVersionFiles(
      skillId: string,
      versionId: string,
      signal?: AbortSignal,
    ): Promise<SkillFilesSnapshot> {
      const result = await adapter.readSkillVersionFiles(skillId, versionId, signal)
      return {
        files: result.files.map(mapFileDto),
        versionId: result.versionId,
      }
    },

    async saveSkillFiles(
      skillId: string,
      files: SkillPackageFile[],
      baseVersionId: string,
      signal?: AbortSignal,
    ): Promise<{ revision: string; conflict: boolean } | null> {
      try {
        const result = await adapter.saveSkillFiles(
          skillId,
          {
            baseVersionId: baseVersionId.trim(),
            files: files.map(mapFileInput),
          },
          signal,
        )
        return { revision: result.versionId, conflict: false }
      } catch (err) {
        if (isErrorWith(err, 'conflict', 409)) {
          return { revision: '', conflict: true }
        }
        throw err
      }
    },
  }
}
