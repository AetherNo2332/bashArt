import { describe, expect, test } from 'bun:test'
import type {
  SaveSkillFilesResultDTO,
  SkillDetailDTO,
  SkillsAdapter,
  SkillsError,
  SkillSummaryDTO,
} from '@/capabilities/skills'
import type { PluginItem, SkillsPorts } from '@/features/skills'
import { createSkillsCapabilityPorts } from './skills-capability-ports'

function makeSummary(overrides: Partial<SkillSummaryDTO> = {}): SkillSummaryDTO {
  return {
    id: 'skill-1',
    slug: 'writer',
    ownerUserId: 'user-1',
    scope: 'user',
    name: 'Writer',
    summary: 'Draft scenes',
    status: 'published',
    tags: ['writing'],
    iconResourceId: '',
    categoryId: 'cat-1',
    currentVersionId: 'ver-1',
    versionLabel: 'v1',
    fileCount: 1,
    totalBytes: 42,
    revision: 3,
    isFavorite: true,
    isAdded: false,
    libraryCategoryId: 'lib-1',
    createdAt: '2026-12-20T00:00:00Z',
    updatedAt: '2026-12-21T12:30:00Z',
    ...overrides,
  }
}

function makeDetail(overrides: Partial<SkillDetailDTO> = {}): SkillDetailDTO {
  return {
    ...makeSummary(),
    versions: [
      {
        id: 'ver-1',
        skillId: 'skill-1',
        versionLabel: 'v1',
        summary: 'initial',
        createdBy: 'user-1',
        createdAt: '2026-12-20T00:00:00Z',
      },
    ],
    files: [
      {
        id: 'file-1',
        skillId: 'skill-1',
        versionId: 'ver-1',
        path: 'SKILL.md',
        content: '# Writer instructions',
        mimeType: 'text/markdown; charset=utf-8',
        sizeBytes: 21,
        createdAt: '2026-12-20T00:00:00Z',
        updatedAt: '2026-12-21T12:30:00Z',
      },
      {
        id: 'file-2',
        skillId: 'skill-1',
        versionId: 'ver-1',
        path: 'meta/config.yaml',
        content: 'name: writer\n',
        mimeType: 'application/x-yaml',
        sizeBytes: 13,
        createdAt: '2026-12-20T00:00:00Z',
        updatedAt: '0001-01-01T00:00:00Z',
      },
    ],
    ...overrides,
  }
}

function makeAdapter(overrides: Partial<SkillsAdapter> = {}): SkillsAdapter {
  const unused = async (): Promise<never> => {
    throw new Error('unexpected adapter call')
  }
  return {
    listSkills: unused,
    getSkill: unused,
    getCuration: unused,
    resolveSkills: unused,
    createSkill: unused,
    updateSkill: unused,
    deleteSkill: unused,
    installSkill: unused,
    readSkillFiles: unused,
    saveSkillFiles: unused,
    favoriteSkill: unused,
    unfavoriteSkill: unused,
    addSkill: unused,
    removeSkill: unused,
    setLibraryCategory: unused,
    listCategories: unused,
    createCategory: unused,
    deleteCategory: unused,
    listAdminSkills: unused,
    getAdminSkill: unused,
    updateAdminSkill: unused,
    updateAdminSkillStatus: unused,
    deleteAdminSkill: unused,
    readAdminSkillFiles: unused,
    saveAdminSkillFiles: unused,
    getAdminCuration: unused,
    updateAdminCuration: unused,
    getAgentSkillDefaults: unused,
    updateAgentSkillDefaults: unused,
    ...overrides,
  }
}

function makeSkillsError(kind: SkillsError['kind'], status: number, code: string): SkillsError {
  return { kind, status, code, message: `${kind} error` }
}

describe('createSkillsCapabilityPorts', () => {
  test('available=true 并透传 accountScope', () => {
    const ports = createSkillsCapabilityPorts(makeAdapter(), { accountScope: 'user-1' })
    expect(ports.available).toBe(true)
    expect(ports.accountScope).toBe('user-1')
  })

  test('listSkills 映射 scope=public→marketplace 并转换时间戳 / isPrivate / isOwner', async () => {
    const queries: unknown[] = []
    const adapter = makeAdapter({
      async listSkills(query) {
        queries.push(query)
        return {
          items: [
            makeSummary({ id: 's-own', ownerUserId: 'user-1', scope: 'user' }),
            makeSummary({
              id: 's-pub',
              ownerUserId: 'user-2',
              scope: 'marketplace',
              categoryId: '',
              libraryCategoryId: 'lib-9',
              isFavorite: false,
              isAdded: true,
              createdAt: '0001-01-01T00:00:00Z',
            }),
          ],
          counts: { marketplace: 1, mine: 1, created: 1, favorites: 1, added: 1 },
          total: 2,
          page: 1,
          pageSize: 20,
        }
      },
    })

    const ports = createSkillsCapabilityPorts(adapter, { accountScope: 'user-1' })
    const items = await ports.listSkills('public')

    expect(queries).toEqual([{ scope: 'marketplace' }])
    expect(items).toEqual([
      {
        id: 's-own',
        name: 'Writer',
        author: 'user-1',
        category: 'cat-1',
        libraryCategoryId: 'lib-1',
        summary: 'Draft scenes',
        description: 'Draft scenes',
        kind: 'user',
        isPrivate: true,
        isAdded: false,
        isFavorite: true,
        likeCount: 0,
        addedCount: 0,
        isOwner: true,
        createdAt: Date.parse('2026-12-20T00:00:00Z'),
        updatedAt: Date.parse('2026-12-21T12:30:00Z'),
        files: [],
      },
      {
        id: 's-pub',
        name: 'Writer',
        author: 'user-2',
        category: 'lib-9',
        libraryCategoryId: 'lib-9',
        summary: 'Draft scenes',
        description: 'Draft scenes',
        kind: 'marketplace',
        isPrivate: false,
        isAdded: true,
        isFavorite: false,
        likeCount: 0,
        addedCount: 0,
        isOwner: false,
        createdAt: 0,
        updatedAt: Date.parse('2026-12-21T12:30:00Z'),
        files: [],
      },
    ])

    await ports.listSkills('favorites')
    expect(queries[1]).toEqual({ scope: 'favorites' })
  })

  test('空 accountScope 不会把空 ownerUserId 误判为 isOwner', async () => {
    const adapter = makeAdapter({
      async listSkills() {
        return {
          items: [makeSummary({ ownerUserId: '' })],
          counts: { marketplace: 0, mine: 0, created: 0, favorites: 0, added: 0 },
          total: 1,
          page: 1,
          pageSize: 20,
        }
      },
    })
    const ports = createSkillsCapabilityPorts(adapter, { accountScope: '' })
    const [item] = await ports.listSkills('mine')
    expect(item?.isOwner).toBe(false)
  })

  test('getSkillDetail 转换文件 mimeType→language、时间戳与 SKILL.md description；404 返回 null', async () => {
    const adapter = makeAdapter({
      async getSkill(skillId) {
        if (skillId === 'missing') throw makeSkillsError('not_found', 404, 'skills.not_found')
        return makeDetail()
      },
    })
    const ports = createSkillsCapabilityPorts(adapter, { accountScope: 'user-1' })

    const detail = await ports.getSkillDetail('skill-1')
    expect(detail?.description).toBe('# Writer instructions')
    expect(detail?.files).toEqual([
      {
        path: 'SKILL.md',
        content: '# Writer instructions',
        language: 'markdown',
        sizeBytes: 21,
        modifiedAt: Date.parse('2026-12-21T12:30:00Z'),
      },
      {
        path: 'meta/config.yaml',
        content: 'name: writer\n',
        language: 'yaml',
        sizeBytes: 13,
        modifiedAt: Date.parse('2026-12-20T00:00:00Z'),
      },
    ])

    expect(await ports.getSkillDetail('missing')).toBeNull()
  })

  test('installSkill 映射 markdown 与 github 来源；501 unsupported 原样抛出不伪造成功', async () => {
    const calls: unknown[] = []
    const adapter = makeAdapter({
      async installSkill(input) {
        calls.push(input)
        if (input.source === 'zip') {
          throw makeSkillsError('unsupported', 501, 'skills.unsupported')
        }
        return makeDetail({ id: `installed-${input.source}` })
      },
    })
    const ports = createSkillsCapabilityPorts(adapter, { accountScope: 'user-1' })

    expect(
      await ports.installSkill({
        mode: 'markdown',
        categoryId: 'cat-2',
        visibility: 'private',
        markdown: '# Demo',
        githubUrl: '',
        githubRef: '',
        githubSubdir: '',
        autoSync: false,
      }),
    ).toEqual({ skillId: 'installed-markdown' })

    expect(
      await ports.installSkill({
        mode: 'github',
        categoryId: null,
        visibility: 'public',
        markdown: '',
        githubUrl: 'https://github.com/org/repo',
        githubRef: 'main',
        githubSubdir: 'skills/demo',
        autoSync: true,
      }),
    ).toEqual({ skillId: 'installed-github' })

    expect(calls).toEqual([
      { source: 'markdown', categoryId: 'cat-2', content: '# Demo' },
      {
        source: 'github',
        url: 'https://github.com/org/repo',
        ref: 'main',
        path: 'skills/demo',
      },
    ])

    await expect(
      ports.installSkill({
        mode: 'zip',
        categoryId: null,
        visibility: 'private',
        markdown: '',
        githubUrl: '',
        githubRef: '',
        githubSubdir: '',
        autoSync: false,
      }),
    ).rejects.toMatchObject({ kind: 'unsupported', status: 501 })
  })

  test('updateSkill / toggleFavorite / toggleAdded 真实转发并返回服务端状态', async () => {
    const updateCalls: unknown[] = []
    const adapter = makeAdapter({
      async updateSkill(skillId, input) {
        updateCalls.push({ skillId, input })
        return makeDetail({ id: skillId, name: input.name ?? '' })
      },
      async favoriteSkill() {
        return {
          userId: 'user-1',
          skillId: 'skill-1',
          isFavorite: true,
          isAdded: false,
          libraryCategoryId: '',
          updatedAt: '2026-12-21T00:00:00Z',
        }
      },
      async unfavoriteSkill() {
        return {
          userId: 'user-1',
          skillId: 'skill-1',
          isFavorite: false,
          isAdded: false,
          libraryCategoryId: '',
          updatedAt: '2026-12-21T00:00:00Z',
        }
      },
      async addSkill() {
        return {
          userId: 'user-1',
          skillId: 'skill-1',
          isFavorite: false,
          isAdded: true,
          libraryCategoryId: '',
          updatedAt: '2026-12-21T00:00:00Z',
        }
      },
      async removeSkill() {
        return {
          userId: 'user-1',
          skillId: 'skill-1',
          isFavorite: false,
          isAdded: false,
          libraryCategoryId: '',
          updatedAt: '2026-12-21T00:00:00Z',
        }
      },
    })
    const ports = createSkillsCapabilityPorts(adapter, { accountScope: 'user-1' })

    expect(
      await ports.updateSkill('skill-1', {
        name: 'Renamed',
        categoryId: 'cat-9',
        summary: 'Updated',
        instructions: '# Ignored by metadata endpoint',
      }),
    ).toBe(true)
    expect(updateCalls).toEqual([
      { skillId: 'skill-1', input: { name: 'Renamed', summary: 'Updated', categoryId: 'cat-9' } },
    ])

    expect(await ports.toggleFavorite('skill-1', true)).toBe(true)
    expect(await ports.toggleFavorite('skill-1', false)).toBe(false)
    expect(await ports.toggleAdded('skill-1', true)).toBe(true)
    expect(await ports.toggleAdded('skill-1', false)).toBe(false)
  })

  test('setLibraryCategory 真实转发并返回服务端分类归属', async () => {
    const calls: Array<{ skillId: string; input: { libraryCategoryId: string } }> = []
    const adapter = makeAdapter({
      async setLibraryCategory(skillId, input) {
        calls.push({ skillId, input })
        return {
          userId: 'user-1',
          skillId,
          isFavorite: true,
          isAdded: false,
          libraryCategoryId: input.libraryCategoryId,
          updatedAt: '2026-12-24T00:00:00Z',
        }
      },
    })
    const ports = createSkillsCapabilityPorts(adapter, { accountScope: 'user-1' })
    expect(await ports.setLibraryCategory('skill-1', 'cat-9')).toEqual({ libraryCategoryId: 'cat-9' })
    expect(await ports.setLibraryCategory('skill-1', '')).toEqual({ libraryCategoryId: '' })
    expect(calls).toEqual([
      { skillId: 'skill-1', input: { libraryCategoryId: 'cat-9' } },
      { skillId: 'skill-1', input: { libraryCategoryId: '' } },
    ])
  })

  test('listCategories 按 public 取平台策划分类、其余范围取个人分类', async () => {
    const adapter = makeAdapter({
      async getCuration() {
        return {
          revision: 2,
          roots: [],
          categories: [
            { id: 'p-2', rootTag: 'media', name: 'Video', sortOrder: 2, enabled: true },
            { id: 'p-off', rootTag: 'media', name: 'Hidden', sortOrder: 0, enabled: false },
            { id: 'p-1', rootTag: 'text', name: 'Story', sortOrder: 1, enabled: true },
          ],
          assignments: [
            { skillId: 's1', rootTag: 'text', categoryId: 'p-1' },
            { skillId: 's2', rootTag: 'text', categoryId: 'p-1' },
          ],
          updatedBy: 'admin-1',
          updatedAt: '2026-12-21T00:00:00Z',
        }
      },
      async listCategories() {
        return [
          {
            id: 'c-2',
            userId: 'user-1',
            name: 'Later',
            sortOrder: 20,
            createdAt: '2026-12-20T00:00:00Z',
            updatedAt: '2026-12-20T00:00:00Z',
          },
          {
            id: 'c-1',
            userId: 'user-1',
            name: 'First',
            sortOrder: 10,
            createdAt: '2026-12-20T00:00:00Z',
            updatedAt: '2026-12-20T00:00:00Z',
          },
        ]
      },
    })
    const ports = createSkillsCapabilityPorts(adapter, { accountScope: 'user-1' })

    expect(await ports.listCategories('public')).toEqual([
      { id: 'p-1', name: 'Story', scope: 'platform', count: 2 },
      { id: 'p-2', name: 'Video', scope: 'platform', count: 0 },
    ])
    expect(await ports.listCategories('mine')).toEqual([
      { id: 'c-1', name: 'First', scope: 'personal', count: 0 },
      { id: 'c-2', name: 'Later', scope: 'personal', count: 0 },
    ])
  })

  test('readSkillFiles 缓存 versionId 供首次 saveSkillFiles；409 映射 conflict=true；501 原样抛出', async () => {
    const saveCalls: unknown[] = []
    let mode: 'ok' | 'conflict' | 'unsupported' = 'ok'
    const adapter = makeAdapter({
      async readSkillFiles(): Promise<SaveSkillFilesResultDTO> {
        return {
          skillId: 'skill-1',
          versionId: 'ver-10',
          versionLabel: 'v10',
          revision: 4,
          fileCount: 1,
          totalBytes: 5,
          files: [
            {
              id: 'f1',
              skillId: 'skill-1',
              versionId: 'ver-10',
              path: 'SKILL.md',
              content: 'hello',
              mimeType: 'text/markdown',
              sizeBytes: 5,
              createdAt: '2026-12-20T00:00:00Z',
              updatedAt: '2026-12-21T00:00:00Z',
            },
          ],
        }
      },
      async saveSkillFiles(skillId, input) {
        saveCalls.push({ skillId, input })
        if (mode === 'conflict') throw makeSkillsError('conflict', 409, 'skills.revision_conflict')
        if (mode === 'unsupported') throw makeSkillsError('unsupported', 501, 'skills.unsupported')
        return {
          skillId,
          versionId: 'ver-11',
          versionLabel: 'v11',
          revision: 5,
          fileCount: input.files.length,
          totalBytes: 10,
          files: [],
        }
      },
    })
    const ports = createSkillsCapabilityPorts(adapter, { accountScope: 'user-1' })

    const files = await ports.readSkillFiles('skill-1')
    expect(files[0]?.language).toBe('markdown')

    const saved = await ports.saveSkillFiles('skill-1', files, '')
    expect(saved).toEqual({ revision: 'ver-11', conflict: false })
    expect(saveCalls[0]).toEqual({
      skillId: 'skill-1',
      input: {
        baseVersionId: 'ver-10',
        files: [{ path: 'SKILL.md', content: 'hello', mimeType: 'text/markdown' }],
      },
    })

    // 显式 baseVersionId 优先于缓存
    await ports.saveSkillFiles('skill-1', files, 'ver-explicit')
    expect((saveCalls[1] as { input: { baseVersionId: string } }).input.baseVersionId).toBe(
      'ver-explicit',
    )

    mode = 'conflict'
    expect(await ports.saveSkillFiles('skill-1', files, 'ver-stale')).toEqual({
      revision: '',
      conflict: true,
    })

    mode = 'unsupported'
    await expect(ports.saveSkillFiles('skill-1', files, 'ver-11')).rejects.toMatchObject({
      kind: 'unsupported',
      status: 501,
    })
  })

  test('插件方法诚实委托给 fallback', async () => {
    const samplePlugin: PluginItem = {
      id: 'pl-1',
      name: 'Demo',
      version: '1.0.0',
      description: 'demo',
      source: 'official',
      trusted: true,
      status: 'enabled',
      categories: ['text'],
      contributionType: 'panel',
      entryPosition: 'sidebar',
      capabilityTags: [],
      publishedAt: null,
      updatedAt: null,
      blockedReason: null,
      manifestFields: [],
    }
    const calls: string[] = []
    const fallback: SkillsPorts = {
      available: false,
      accountScope: 'fallback',
      listSkills: async () => [],
      getSkillDetail: async () => null,
      installSkill: async () => null,
      updateSkill: async () => false,
      toggleFavorite: async (_id, fav) => fav,
      toggleAdded: async (_id, added) => added,
      setLibraryCategory: async (_skillId, categoryId) => ({ libraryCategoryId: categoryId }),
      listCategories: async () => [],
      readSkillFiles: async () => [],
      saveSkillFiles: async () => null,
      async listPlugins() {
        calls.push('listPlugins')
        return [samplePlugin]
      },
      async setPluginEnabled(pluginId, enabled) {
        calls.push(`setPluginEnabled:${pluginId}:${String(enabled)}`)
        return !enabled
      },
      async savePluginSettings(settings) {
        calls.push(`savePluginSettings:${settings.pluginId}`)
        return true
      },
    }

    const ports = createSkillsCapabilityPorts(makeAdapter(), {
      accountScope: 'user-1',
      fallback,
    })

    expect(await ports.listPlugins()).toEqual([samplePlugin])
    expect(await ports.setPluginEnabled('pl-1', true)).toBe(false)
    expect(await ports.savePluginSettings({ pluginId: 'pl-1', values: {} })).toBe(true)
    expect(calls).toEqual(['listPlugins', 'setPluginEnabled:pl-1:true', 'savePluginSettings:pl-1'])
  })
})
