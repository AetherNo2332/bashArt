import { describe, expect, test } from 'bun:test'
import type {
  SaveSkillFilesResultDTO,
  SkillDetailDTO,
  SkillsAdapter,
  SkillsError,
  SkillSummaryDTO,
} from '@/capabilities/skills'
import { createSkillsCapabilityPorts } from './skills-capability-ports'

function makeSummary(overrides: Partial<SkillSummaryDTO> = {}): SkillSummaryDTO {
  return {
    id: 'skill-1',
    slug: 'writer',
    ownerUserId: 'user-1',
    authorName: 'Alice',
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
    installSkillZip: unused,
    inspectSkillZipBundle: unused,
    installSkillZipBundle: unused,
    readSkillFiles: unused,
    readSkillVersionFiles: unused,
    saveSkillFiles: unused,
    updateSkillStatus: unused,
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
            makeSummary({
              id: 's-own',
              ownerUserId: 'user-1',
              authorName: 'Alice',
              scope: 'user',
            }),
            makeSummary({
              id: 's-pub',
              ownerUserId: 'user-2',
              authorName: 'Bob',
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
    const result = await ports.listSkills({
      scope: 'public',
      keyword: 'draft',
      categoryId: 'cat-1',
      page: 2,
      pageSize: 40,
    })

    expect(queries).toEqual([
      { scope: 'marketplace', keyword: 'draft', categoryId: 'cat-1', page: 2, pageSize: 40 },
    ])
    expect(result.total).toBe(2)
    expect(result.counts).toEqual({ public: 1, mine: 1, created: 1, favorites: 1 })
    expect(result.items).toEqual([
      {
        id: 's-own',
        name: 'Writer',
        author: 'Alice',
        category: 'cat-1',
        libraryCategoryId: 'lib-1',
        summary: 'Draft scenes',
        description: 'Draft scenes',
        kind: 'user',
        status: 'published',
        isPrivate: true,
        isAdded: false,
        isFavorite: true,
        likeCount: 0,
        addedCount: 0,
        isOwner: true,
        revision: 3,
        versions: [],
        createdAt: Date.parse('2026-12-20T00:00:00Z'),
        updatedAt: Date.parse('2026-12-21T12:30:00Z'),
        files: [],
      },
      {
        id: 's-pub',
        name: 'Writer',
        author: 'Bob',
        category: 'lib-9',
        libraryCategoryId: 'lib-9',
        summary: 'Draft scenes',
        description: 'Draft scenes',
        kind: 'marketplace',
        status: 'published',
        isPrivate: false,
        isAdded: true,
        isFavorite: false,
        likeCount: 0,
        addedCount: 0,
        isOwner: false,
        revision: 3,
        versions: [],
        createdAt: 0,
        updatedAt: Date.parse('2026-12-21T12:30:00Z'),
        files: [],
      },
    ])

    await ports.listSkills({ scope: 'favorites' })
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
    const { items: [item] } = await ports.listSkills({ scope: 'mine' })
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

  test('installSkill 映射 markdown / blank / github 来源；installSkillZip 透传本地文件', async () => {
    const calls: unknown[] = []
    const zipCalls: unknown[] = []
    const adapter = makeAdapter({
      async installSkill(input) {
        calls.push(input)
        return makeDetail({ id: `installed-${input.source}` })
      },
      async installSkillZip(input) {
        zipCalls.push({ filename: input.filename, path: input.path, categoryId: input.categoryId })
        return makeDetail({ id: 'installed-zip' })
      },
    })
    const ports = createSkillsCapabilityPorts(adapter, { accountScope: 'user-1' })

    expect(
      await ports.installSkill({
        mode: 'markdown',
        categoryId: 'cat-2',
        name: '',
        summary: '',
        markdown: '# Demo',
        zipFile: null,
        zipSubdir: '',
        githubUrl: '',
        githubRef: '',
        githubSubdir: '',
      }),
    ).toEqual({ skillId: 'installed-markdown' })

    expect(
      await ports.installSkill({
        mode: 'blank',
        categoryId: null,
        name: 'Starter',
        summary: 'Short desc',
        markdown: '',
        zipFile: null,
        zipSubdir: '',
        githubUrl: '',
        githubRef: '',
        githubSubdir: '',
      }),
    ).toEqual({ skillId: 'installed-blank' })

    expect(
      await ports.installSkill({
        mode: 'github',
        categoryId: null,
        name: '',
        summary: '',
        markdown: '',
        zipFile: null,
        zipSubdir: '',
        githubUrl: 'https://github.com/org/repo',
        githubRef: 'main',
        githubSubdir: 'skills/demo',
      }),
    ).toEqual({ skillId: 'installed-github' })

    const archive = new File(['PK'], 'bundle.zip', { type: 'application/zip' })
    expect(
      await ports.installSkillZip(archive, { categoryId: 'cat-3', path: 'skills/sub' }),
    ).toEqual({ skillId: 'installed-zip' })

    expect(calls).toEqual([
      { source: 'markdown', categoryId: 'cat-2', content: '# Demo' },
      { source: 'blank', name: 'Starter', summary: 'Short desc' },
      {
        source: 'github',
        url: 'https://github.com/org/repo',
        ref: 'main',
        path: 'skills/demo',
      },
    ])
    expect(zipCalls).toEqual([
      { filename: 'bundle.zip', path: 'skills/sub', categoryId: 'cat-3' },
    ])
  })

  test('inspectSkillZipBundle / installSkillZipBundle 透传本地文件、路径与逐项结果', async () => {
    const inspectCalls: Array<{ file: string; filename?: string; path?: string }> = []
    const installCalls: Array<{
      file: string
      filename?: string
      path?: string
      paths: readonly string[]
      tags?: readonly string[]
      categoryId?: string
    }> = []
    const preview = {
      items: [
        {
          path: 'skills/alpha',
          name: 'Alpha',
          slug: 'alpha',
          summary: 'A',
          fileCount: 2,
          totalBytes: 128,
          valid: true,
          error: '',
        },
        {
          path: 'skills/beta',
          name: 'Beta',
          slug: 'beta',
          summary: 'B',
          fileCount: 1,
          totalBytes: 64,
          valid: false,
          error: 'too large',
        },
      ],
    }
    const result = {
      items: [
        { ...preview.items[0]!, skillId: 'sk-alpha', success: true },
        { ...preview.items[1]!, skillId: '', success: false },
      ],
      succeeded: 1,
      failed: 1,
    }
    const adapter = makeAdapter({
      async inspectSkillZipBundle(input) {
        inspectCalls.push({
          file: input.file instanceof File ? input.file.name : 'not-a-file',
          filename: input.filename,
          path: input.path,
        })
        return preview
      },
      async installSkillZipBundle(input) {
        installCalls.push({
          file: input.file instanceof File ? input.file.name : 'not-a-file',
          filename: input.filename,
          path: input.path,
          paths: [...input.paths],
          tags: input.tags ? [...input.tags] : undefined,
          categoryId: input.categoryId,
        })
        return result
      },
    })
    const ports = createSkillsCapabilityPorts(adapter, { accountScope: 'user-1' })
    const archive = new File(['PK'], 'bundle.zip', { type: 'application/zip' })
    const paths = ['skills/alpha', 'skills/beta']
    const tags = ['drama', 'storyboard']

    expect(await ports.inspectSkillZipBundle(archive, { path: '  skills/sub  ' })).toEqual(preview)
    expect(await ports.inspectSkillZipBundle(archive)).toEqual(preview)
    expect(
      await ports.installSkillZipBundle(archive, {
        paths,
        path: '  skills/sub  ',
        categoryId: 'cat-1',
        tags,
      }),
    ).toEqual(result)
    expect(await ports.installSkillZipBundle(archive, { paths, categoryId: null })).toEqual(result)

    expect(inspectCalls).toEqual([
      { file: 'bundle.zip', filename: 'bundle.zip', path: 'skills/sub' },
      { file: 'bundle.zip', filename: 'bundle.zip', path: undefined },
    ])
    expect(installCalls).toEqual([
      {
        file: 'bundle.zip',
        filename: 'bundle.zip',
        path: 'skills/sub',
        paths: ['skills/alpha', 'skills/beta'],
        tags: ['drama', 'storyboard'],
        categoryId: 'cat-1',
      },
      {
        file: 'bundle.zip',
        filename: 'bundle.zip',
        path: undefined,
        paths: ['skills/alpha', 'skills/beta'],
        tags: undefined,
        categoryId: undefined,
      },
    ])
    expect(installCalls[0]?.paths).not.toBe(paths)
    expect(installCalls[0]?.tags).not.toBe(tags)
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

  test('readSkillFiles 返回原子快照（files + versionId）；saveSkillFiles 直接使用传入的 baseVersionId；409 映射 conflict=true；501 原样抛出', async () => {
    const saveCalls: unknown[] = []
    let mode: 'ok' | 'conflict' | 'unsupported' = 'ok'
    const adapter = makeAdapter({
      async readSkillFiles(): Promise<SaveSkillFilesResultDTO> {
        return {
          skillId: 'skill-1',
          versionId: 'ver-10',
          versionLabel: 'v10',
          revision: 4,
          fileCount: 2,
          totalBytes: 15,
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
            {
              id: 'f2',
              skillId: 'skill-1',
              versionId: 'ver-10',
              path: 'styles/app.css',
              content: 'body{}',
              mimeType: '',
              sizeBytes: 6,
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

    const snapshot = await ports.readSkillFiles('skill-1')
    expect(snapshot.versionId).toBe('ver-10')
    expect(snapshot.files[0]?.language).toBe('markdown')
    expect(snapshot.files[1]?.language).toBe('css')

    const saved = await ports.saveSkillFiles('skill-1', snapshot.files, snapshot.versionId)
    expect(saved).toEqual({ revision: 'ver-11', conflict: false })
    expect(saveCalls[0]).toEqual({
      skillId: 'skill-1',
      input: {
        baseVersionId: 'ver-10',
        files: [
          { path: 'SKILL.md', content: 'hello', mimeType: 'text/markdown' },
          { path: 'styles/app.css', content: 'body{}', mimeType: 'text/css' },
        ],
      },
    })

    // 不再有可变缓存回退：空 baseVersionId 原样传空字符串
    await ports.saveSkillFiles('skill-1', snapshot.files, '')
    expect((saveCalls[1] as { input: { baseVersionId: string } }).input.baseVersionId).toBe('')

    mode = 'conflict'
    expect(await ports.saveSkillFiles('skill-1', snapshot.files, 'ver-stale')).toEqual({
      revision: '',
      conflict: true,
    })

    mode = 'unsupported'
    await expect(ports.saveSkillFiles('skill-1', snapshot.files, 'ver-11')).rejects.toMatchObject({
      kind: 'unsupported',
      status: 501,
    })
  })

  test('deleteSkill / createCategory / deleteCategory 真实转发', async () => {
    const calls: string[] = []
    const adapter = makeAdapter({
      async deleteSkill(skillId) {
        calls.push(`deleteSkill:${skillId}`)
      },
      async createCategory(input) {
        calls.push(`createCategory:${input.name}`)
        return {
          id: 'cat-new',
          userId: 'user-1',
          name: input.name,
          sortOrder: 0,
          createdAt: '2026-12-26T00:00:00Z',
          updatedAt: '2026-12-26T00:00:00Z',
        }
      },
      async deleteCategory(categoryId) {
        calls.push(`deleteCategory:${categoryId}`)
      },
    })
    const ports = createSkillsCapabilityPorts(adapter, { accountScope: 'user-1' })

    await ports.deleteSkill('skill-1')
    expect(await ports.createCategory('  Scripts  ')).toEqual({
      id: 'cat-new',
      name: 'Scripts',
      scope: 'personal',
      count: 0,
    })
    await ports.deleteCategory('cat-new')
    expect(calls).toEqual(['deleteSkill:skill-1', 'createCategory:Scripts', 'deleteCategory:cat-new'])
  })

  test('作者昵称投影、历史版本只读读取与状态 CAS 更新走真实能力包端口', async () => {
    const versionCalls: Array<{ skillId: string; versionId: string }> = []
    const statusCalls: Array<{ skillId: string; status: string; expectedRevision?: number }> = []
    const adapter = makeAdapter({
      async getSkill() {
        return makeDetail({
          authorName: 'Display Author',
          revision: 7,
          versions: [
            {
              id: 'ver-2',
              skillId: 'skill-1',
              versionLabel: 'v2',
              summary: 'latest',
              createdBy: 'user-1',
              createdAt: '2026-12-22T00:00:00Z',
            },
            {
              id: 'ver-1',
              skillId: 'skill-1',
              versionLabel: 'v1',
              summary: 'initial',
              createdBy: 'user-1',
              createdAt: '2026-12-20T00:00:00Z',
            },
          ],
        })
      },
      async readSkillVersionFiles(skillId, versionId) {
        versionCalls.push({ skillId, versionId })
        return {
          skillId,
          versionId,
          versionLabel: 'v1',
          revision: 1,
          fileCount: 1,
          totalBytes: 5,
          files: [
            {
              id: 'file-old',
              skillId,
              versionId,
              path: 'SKILL.md',
              content: 'old v1',
              mimeType: 'text/markdown',
              sizeBytes: 5,
              createdAt: '2026-12-20T00:00:00Z',
              updatedAt: '2026-12-20T00:00:00Z',
            },
          ],
        }
      },
      async updateSkillStatus(skillId, input) {
        statusCalls.push({
          skillId,
          status: input.status,
          ...(input.expectedRevision !== undefined
            ? { expectedRevision: input.expectedRevision }
            : {}),
        })
        return makeSummary({
          id: skillId,
          status: input.status,
          revision: (input.expectedRevision ?? 0) + 1,
        })
      },
    })
    const ports = createSkillsCapabilityPorts(adapter, { accountScope: 'user-1' })

    const detail = await ports.getSkillDetail('skill-1')
    expect(detail?.author).toBe('Display Author')
    expect(detail?.revision).toBe(7)
    expect(detail?.versions.map((version) => version.id)).toEqual(['ver-2', 'ver-1'])
    expect(detail?.versions[0]?.versionLabel).toBe('v2')

    const historical = await ports.readSkillVersionFiles('skill-1', 'ver-1')
    expect(versionCalls).toEqual([{ skillId: 'skill-1', versionId: 'ver-1' }])
    expect(historical).toEqual({
      versionId: 'ver-1',
      files: [
        {
          path: 'SKILL.md',
          content: 'old v1',
          language: 'markdown',
          sizeBytes: 5,
          modifiedAt: Date.parse('2026-12-20T00:00:00Z'),
        },
      ],
    })

    expect(await ports.updateSkillStatus('skill-1', 'published', 7)).toEqual({
      status: 'published',
      revision: 8,
    })
    expect(statusCalls).toEqual([
      { skillId: 'skill-1', status: 'published', expectedRevision: 7 },
    ])
  })
})
