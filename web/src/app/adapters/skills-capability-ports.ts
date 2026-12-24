import type {
  InstallSkillRequest,
  SkillFileInput,
  SkillPackageFileDTO,
  SkillQueryScope,
  SkillsAdapter,
  SkillSummaryDTO,
} from '@/capabilities/skills'
import {
  createUnavailableSkillsPorts,
  type SkillItem,
  type SkillLibraryCategory,
  type SkillPackageFile,
  type SkillScope,
  type SkillsPorts,
} from '@/features/skills'

type SkillInstallDraft = Parameters<SkillsPorts['installSkill']>[0]
type SkillEditorDraft = Parameters<SkillsPorts['updateSkill']>[1]

export interface SkillsCapabilityPortsOptions {
  /** 当前登录账号 user_id；用于派生 `isOwner` 并随账号切换重建端口。 */
  accountScope: string
  /** 插件中心等未纳入 capability/skills 的轴诚实回退到此端口。 */
  fallback?: SkillsPorts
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

const EXT_TO_LANGUAGE: Readonly<Record<string, string>> = {
  md: 'markdown',
  markdown: 'markdown',
  json: 'json',
  yaml: 'yaml',
  yml: 'yaml',
  js: 'javascript',
  mjs: 'javascript',
  cjs: 'javascript',
  jsx: 'javascript',
  ts: 'typescript',
  mts: 'typescript',
  cts: 'typescript',
  tsx: 'typescript',
  py: 'python',
  sh: 'shell',
  bash: 'shell',
  html: 'html',
  htm: 'html',
  css: 'css',
  xml: 'xml',
  csv: 'csv',
  txt: 'plaintext',
}

const LANGUAGE_TO_MIME: Readonly<Record<string, string>> = {
  markdown: 'text/markdown',
  json: 'application/json',
  yaml: 'application/yaml',
  javascript: 'text/javascript',
  typescript: 'text/typescript',
  python: 'text/x-python',
  shell: 'text/x-sh',
  html: 'text/html',
  css: 'text/css',
  xml: 'application/xml',
  csv: 'text/csv',
  plaintext: 'text/plain',
}

function toEpochMs(raw: string | undefined): number {
  if (!raw || raw.startsWith('0001-01-01')) return 0
  const parsed = Date.parse(raw)
  return Number.isFinite(parsed) ? parsed : 0
}

function extOf(path: string): string {
  const base = path.split('/').pop() ?? ''
  const dot = base.lastIndexOf('.')
  if (dot <= 0 || dot === base.length - 1) return ''
  return base.slice(dot + 1).toLowerCase()
}

function mimeTypeToLanguage(mimeType: string, path: string): string {
  const normalized = (mimeType.split(';')[0] ?? '').trim().toLowerCase()
  const byMime = MIME_TO_LANGUAGE[normalized]
  if (byMime) return byMime
  const byExt = EXT_TO_LANGUAGE[extOf(path)]
  if (byExt) return byExt
  return 'plaintext'
}

function languageToMimeType(language: string, path: string): string | undefined {
  const normalized = language.trim().toLowerCase()
  if (normalized.includes('/')) return normalized
  const byLanguage = LANGUAGE_TO_MIME[normalized]
  if (byLanguage) return byLanguage
  const byExt = EXT_TO_LANGUAGE[extOf(path)]
  return byExt ? LANGUAGE_TO_MIME[byExt] : undefined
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

function mapFileInput(file: SkillPackageFile): SkillFileInput {
  const mimeType = languageToMimeType(file.language, file.path)
  if (mimeType === undefined) return { path: file.path, content: file.content }
  return { path: file.path, content: file.content, mimeType }
}

function mapSkillDto(
  dto: SkillSummaryDTO,
  accountScope: string,
  files: readonly SkillPackageFileDTO[] = [],
): SkillItem {
  const mappedFiles = files.map(mapFileDto)
  const entry = mappedFiles.find((file) => file.path.toLowerCase() === 'skill.md') ?? null
  return {
    id: dto.id,
    name: dto.name,
    // 后端 SkillSummaryDTO 仅含 ownerUserId，无作者昵称投影。
    author: dto.ownerUserId,
    // 优先使用技能自身 categoryId（与 UpdateSkillRequest 对齐），缺失时回退个人 libraryCategoryId。
    category: dto.categoryId || dto.libraryCategoryId || '',
    libraryCategoryId: dto.libraryCategoryId,
    summary: dto.summary,
    description: entry ? entry.content : dto.summary,
    kind: dto.scope,
    isPrivate: dto.scope === 'user',
    isAdded: dto.isAdded,
    isFavorite: dto.isFavorite,
    // 后端列表/详情不返回全局点赞数与加入数，保持诚实 0。
    likeCount: 0,
    addedCount: 0,
    isOwner: accountScope !== '' && dto.ownerUserId === accountScope,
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
  } else if (draft.mode === 'github') {
    req.url = draft.githubUrl
    if (draft.githubRef) req.ref = draft.githubRef
    if (draft.githubSubdir) req.path = draft.githubSubdir
  }
  return req
}

/**
 * skills 能力包 → skills 域端口翻译（装配层薄转发）。
 *
 * 诚实口径与已记录缺口：
 * - `available: true` 仅覆盖技能库 / IDE 读写作轴；插件中心不属于 `capability/skills`，
 *   `listPlugins` / `setPluginEnabled` / `savePluginSettings` 原样委托给 `fallback`；
 * - `saveSkillFiles` 遇 409 / `kind: 'conflict'` 返回 `{ revision: '', conflict: true }`；
 *   遇 501 / `kind: 'unsupported'` 等其它错误原样抛出，不伪造成功；
 * - `saveSkillFiles` 返回的 `revision` 携带后端 `versionId`，以匹配 IDE 后续
 *   `base_version_id` 乐观并发检查；并在 `getSkillDetail` / `readSkillFiles` 读取时缓存
 *   最新 `versionId` 供首次未传 `baseVersionId` 的保存回落；
 * - `updateSkill` 仅提交元数据（`name` / `summary` / `categoryId`）；指令正文归技能包文件，
 *   需经 IDE `saveSkillFiles` 修改；
 * - `installSkill` 不透传 `visibility` / `autoSync`（后端 `InstallSkillInput` 无对应字段）。
 */
export function createSkillsCapabilityPorts(
  adapter: SkillsAdapter,
  options: SkillsCapabilityPortsOptions,
): SkillsPorts {
  const accountScope = options.accountScope
  const fallback = options.fallback ?? createUnavailableSkillsPorts()
  // 记录每个技能最近一次从服务端读到/写回的 versionId，供 IDE 首次空令牌保存对齐 base_version_id。
  const versionBySkill = new Map<string, string>()

  const rememberVersion = (skillId: string, versionId: string | undefined): void => {
    const trimmed = versionId?.trim() ?? ''
    if (trimmed !== '') versionBySkill.set(skillId, trimmed)
  }

  return {
    available: true,
    accountScope,

    async listSkills(scope: SkillScope, signal?: AbortSignal): Promise<SkillItem[]> {
      const page = await adapter.listSkills({ scope: SCOPE_TO_QUERY[scope] }, signal)
      for (const item of page.items) rememberVersion(item.id, item.currentVersionId)
      return page.items.map((item) => mapSkillDto(item, accountScope))
    },

    async getSkillDetail(skillId: string, signal?: AbortSignal): Promise<SkillItem | null> {
      try {
        const detail = await adapter.getSkill(skillId, signal)
        rememberVersion(detail.id, detail.currentVersionId)
        return mapSkillDto(detail, accountScope, detail.files)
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
      rememberVersion(detail.id, detail.currentVersionId)
      return { skillId: detail.id }
    },

    async updateSkill(
      skillId: string,
      draft: SkillEditorDraft,
      signal?: AbortSignal,
    ): Promise<boolean> {
      const detail = await adapter.updateSkill(
        skillId,
        {
          name: draft.name,
          summary: draft.summary,
          ...(draft.categoryId !== null ? { categoryId: draft.categoryId } : {}),
        },
        signal,
      )
      rememberVersion(detail.id, detail.currentVersionId)
      return true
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
          // 后端个人分类 DTO 不含计数列，保持诚实 0。
          count: 0,
        }))
    },

    async readSkillFiles(skillId: string, signal?: AbortSignal): Promise<SkillPackageFile[]> {
      const result = await adapter.readSkillFiles(skillId, signal)
      rememberVersion(skillId, result.versionId)
      return result.files.map(mapFileDto)
    },

    async saveSkillFiles(
      skillId: string,
      files: SkillPackageFile[],
      baseVersionId: string,
      signal?: AbortSignal,
    ): Promise<{ revision: string; conflict: boolean } | null> {
      const effectiveBaseVersionId = baseVersionId.trim() || versionBySkill.get(skillId) || ''
      try {
        const result = await adapter.saveSkillFiles(
          skillId,
          {
            baseVersionId: effectiveBaseVersionId,
            files: files.map(mapFileInput),
          },
          signal,
        )
        rememberVersion(skillId, result.versionId)
        return { revision: result.versionId, conflict: false }
      } catch (err) {
        if (isErrorWith(err, 'conflict', 409)) {
          return { revision: '', conflict: true }
        }
        throw err
      }
    },

    listPlugins: (signal) => fallback.listPlugins(signal),
    setPluginEnabled: (pluginId, enabled, signal) =>
      fallback.setPluginEnabled(pluginId, enabled, signal),
    savePluginSettings: (settings, signal) => fallback.savePluginSettings(settings, signal),
  }
}
