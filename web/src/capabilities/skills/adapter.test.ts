import { describe, expect, test } from 'bun:test'
import type { FetchLike } from '@/foundation/http'
import { createSkillsAdapter, type SkillsAdapter } from './adapter'
import type { SkillsError, SkillsErrorCode } from './contracts'

interface Call {
  input: string
  init: RequestInit
}

function fakeFetch(handler: (input: string, init: RequestInit) => Response) {
  const calls: Call[] = []
  const fetchImpl = (async (input: string, init: RequestInit) => {
    calls.push({ input, init })
    return handler(input, init)
  }) as unknown as FetchLike
  return { fetchImpl, calls }
}

function jsonResponse(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })
}

function makeAdapter(fetchImpl: FetchLike, baseUrl?: string): SkillsAdapter {
  return createSkillsAdapter(baseUrl !== undefined ? { baseUrl, fetchImpl } : { fetchImpl })
}

const FILE_WIRE = {
  id: 'sf-1',
  skill_id: 'sk/1',
  version_id: 'ver-1',
  path: 'SKILL.md',
  content: '# Alpha',
  mime_type: 'text/markdown',
  size_bytes: 7,
  created_at: '2026-12-22T00:00:00Z',
  updated_at: '2026-12-22T00:00:00Z',
}

const VERSION_WIRE = {
  id: 'ver-1',
  skill_id: 'sk/1',
  version_label: '1.0.0',
  summary: 'Initial',
  created_by: 'u-1',
  created_at: '2026-12-22T00:00:00Z',
}

const SUMMARY_WIRE = {
  id: 'sk/1',
  slug: 'alpha-skill',
  owner_user_id: 'u-1',
  author_name: 'Alice',
  scope: 'marketplace' as const,
  name: 'Alpha Skill',
  summary: 'Summary text',
  status: 'published' as const,
  tags: ['drama'],
  category_id: 'cat-1',
  current_version_id: 'ver-1',
  version_label: '1.0.0',
  file_count: 1,
  total_bytes: 7,
  revision: 2,
  is_favorite: true,
  is_added: true,
  created_at: '2026-12-22T00:00:00Z',
  updated_at: '2026-12-22T01:00:00Z',
}

const DETAIL_WIRE = {
  ...SUMMARY_WIRE,
  versions: [VERSION_WIRE],
  files: [FILE_WIRE],
}

const CURATION_WIRE = {
  revision: 4,
  roots: [{ id: 'r1', root_tag: 'video', label: 'Video', icon: 'film', sort_order: 1, enabled: true }],
  categories: [{ id: 'c1', root_tag: 'video', name: 'Script', sort_order: 1, enabled: true }],
  assignments: [{ skill_id: 'sk/1', root_tag: 'video', category_id: 'c1' }],
  updated_by: 'admin-1',
  updated_at: '2026-12-22T01:00:00Z',
}

const DEFAULTS_WIRE = {
  scope: 'canvas',
  revision: 3,
  items: [
    {
      scope: 'canvas',
      skill_id: 'sk/1',
      version_id: 'ver-1',
      sort_order: 1,
      enabled: true,
      revision: 3,
      skill_name: 'Alpha Skill',
      skill_status: 'published',
      file_count: 1,
      total_bytes: 7,
      estimated_tokens: 2,
      dangling: false,
    },
  ],
  total_bytes: 7,
  estimated_tokens: 2,
  dangling_count: 0,
  updated_by: 'admin-1',
  updated_at: '2026-12-22T01:00:00Z',
}

const SAVE_FILES_WIRE = {
  skill_id: 'sk/1',
  version_id: 'ver-2',
  version_label: '1.0.1',
  revision: 3,
  file_count: 1,
  total_bytes: 7,
  files: [FILE_WIRE],
}

describe('capabilities/skills adapter', () => {
  test('用户目录/详情/策划/解析接口对齐后端 wire 形状', async () => {
    const { fetchImpl, calls } = fakeFetch((input) => {
      if (input.startsWith('/api/skills?')) {
        return jsonResponse(200, {
          items: [SUMMARY_WIRE],
          counts: { marketplace: 5, mine: 2, created: 1, favorites: 1, added: 2 },
          total: 1,
          page: 2,
          page_size: 20,
        })
      }
      if (input === '/api/skills/sk%2F1') return jsonResponse(200, DETAIL_WIRE)
      if (input === '/api/skills/curation') return jsonResponse(200, CURATION_WIRE)
      return jsonResponse(200, {
        scope: 'canvas',
        items: [
          {
            skill_id: 'sk/1',
            slug: 'alpha-skill',
            name: 'Alpha Skill',
            summary: 'Summary text',
            category_id: 'cat-1',
            scope: 'marketplace',
            source: 'default',
            version_id: 'ver-1',
            version_label: '1.0.0',
            entry_path: 'SKILL.md',
            instructions: '# Alpha',
            bytes: 7,
            estimated_tokens: 2,
            sort_order: 1,
          },
        ],
        total_bytes: 7,
        estimated_tokens: 2,
      })
    })
    const adapter = makeAdapter(fetchImpl)

    const page = await adapter.listSkills({
      scope: 'marketplace',
      categoryId: 'cat-1',
      keyword: 'alpha',
      page: 2,
      pageSize: 20,
    })
    expect(page.counts.marketplace).toBe(5)
    expect(page.items[0]).toMatchObject({
      id: 'sk/1',
      slug: 'alpha-skill',
      status: 'published',
      revision: 2,
      authorName: 'Alice',
      isFavorite: true,
      isAdded: true,
    })
    expect(calls[0]?.input).toBe('/api/skills?scope=marketplace&q=alpha&category_id=cat-1&page=2&page_size=20')
    expect(calls[0]?.init.credentials).toBe('include')

    const detail = await adapter.getSkill('sk/1')
    expect(detail.versions).toHaveLength(1)
    expect(detail.files[0]?.mimeType).toBe('text/markdown')
    expect(calls[1]?.input).toBe('/api/skills/sk%2F1')

    const curation = await adapter.getCuration()
    expect(curation.revision).toBe(4)
    expect(curation.roots[0]?.rootTag).toBe('video')
    expect(calls[2]?.input).toBe('/api/skills/curation')

    const resolved = await adapter.resolveSkills('canvas')
    expect(resolved.scope).toBe('canvas')
    expect(resolved.items[0]?.instructions).toBe('# Alpha')
    expect(resolved.items[0]?.categoryId).toBe('cat-1')
    expect(calls[3]?.input).toBe('/api/skills/resolved?scope=canvas')
  })

  test('用户写操作、安装、收藏、加入、分类与文件读写对齐后端 wire 形状', async () => {
    const { fetchImpl, calls } = fakeFetch((input, init) => {
      if (init.method === 'DELETE' && !input.endsWith('/favorite') && !input.endsWith('/add')) {
        return jsonResponse(200, { deleted: true })
      }
      if (input.endsWith('/favorite') || input.endsWith('/add')) {
        return jsonResponse(200, {
          user_id: 'u-1',
          skill_id: 'sk-1',
          is_favorite: input.endsWith('/favorite') && init.method === 'POST',
          is_added: input.endsWith('/add') && init.method === 'POST',
          updated_at: '2026-12-22T01:00:00Z',
        })
      }
      if (input.endsWith('/library-category')) {
        const body = JSON.parse(String(init.body)) as { library_category_id: string }
        return jsonResponse(200, {
          user_id: 'u-1',
          skill_id: 'sk-1',
          is_favorite: true,
          is_added: false,
          library_category_id: body.library_category_id,
          updated_at: '2026-12-22T01:00:00Z',
        })
      }
      if (input === '/api/skills/categories') {
        if (init.method === 'GET') {
          return jsonResponse(200, {
            items: [{ id: 'c1', user_id: 'u-1', name: 'Drama', sort_order: 1, created_at: '2026-12-22T00:00:00Z', updated_at: '2026-12-22T00:00:00Z' }],
          })
        }
        return jsonResponse(201, { id: 'c2', user_id: 'u-1', name: 'Mine', sort_order: 2, created_at: '2026-12-22T00:00:00Z', updated_at: '2026-12-22T00:00:00Z' })
      }
      if (input.endsWith('/files')) return jsonResponse(200, SAVE_FILES_WIRE)
      return jsonResponse(init.method === 'POST' ? 201 : 200, DETAIL_WIRE)
    })
    const adapter = makeAdapter(fetchImpl)

    await adapter.createSkill({
      name: 'New Skill',
      summary: 'S',
      files: [{ path: 'SKILL.md', content: '# New', mimeType: 'text/markdown' }],
    })
    expect(JSON.parse(String(calls[0]?.init.body))).toEqual({
      name: 'New Skill',
      summary: 'S',
      files: [{ path: 'SKILL.md', content: '# New', mime_type: 'text/markdown' }],
    })

    await adapter.updateSkill('sk/1', { name: 'Updated', expectedRevision: 2 })
    expect(JSON.parse(String(calls[1]?.init.body))).toEqual({
      name: 'Updated',
      expected_revision: 2,
    })

    await adapter.deleteSkill('sk/1')
    expect(calls[2]?.init.method).toBe('DELETE')

    const installed = await adapter.installSkill({
      source: 'markdown',
      name: 'Installed',
      content: '# Body',
    })
    expect(installed.id).toBe('sk/1')
    expect(JSON.parse(String(calls[3]?.init.body))).toEqual({
      source: 'markdown',
      name: 'Installed',
      content: '# Body',
    })

    expect((await adapter.favoriteSkill('sk-1')).isFavorite).toBe(true)
    expect((await adapter.unfavoriteSkill('sk-1')).isFavorite).toBe(false)
    expect((await adapter.addSkill('sk-1')).isAdded).toBe(true)
    expect((await adapter.removeSkill('sk-1')).isAdded).toBe(false)

    const assigned = await adapter.setLibraryCategory('sk-1', { libraryCategoryId: 'c1' })
    expect(assigned.libraryCategoryId).toBe('c1')
    const assignCall = calls.find((call) => call.input.endsWith('/library-category'))
    expect(assignCall?.input).toBe('/api/skills/sk-1/library-category')
    expect(assignCall?.init.method).toBe('PUT')
    expect(JSON.parse(String(assignCall?.init.body))).toEqual({ library_category_id: 'c1' })

    const cats = await adapter.listCategories()
    expect(cats[0]?.name).toBe('Drama')
    expect((await adapter.createCategory({ name: 'Mine', sortOrder: 2 })).id).toBe('c2')
    await adapter.deleteCategory('c2')

    const files = await adapter.readSkillFiles('sk-1')
    expect(files.versionId).toBe('ver-2')
    const saved = await adapter.saveSkillFiles('sk-1', {
      baseVersionId: 'ver-1',
      files: [{ path: 'SKILL.md', content: '# Alpha' }],
    })
    expect(saved.revision).toBe(3)
    expect(JSON.parse(String(calls[13]?.init.body))).toEqual({
      base_version_id: 'ver-1',
      files: [{ path: 'SKILL.md', content: '# Alpha' }],
    })

    const historical = await adapter.readSkillVersionFiles('sk/1', 'ver-1')
    expect(historical.versionId).toBe('ver-2')
    expect(calls.at(-1)?.input).toBe('/api/skills/sk%2F1/versions/ver-1/files')

    const status = await adapter.updateSkillStatus('sk/1', {
      status: 'draft',
      expectedRevision: 4,
    })
    expect(status.status).toBe('published')
    expect(calls.at(-1)?.input).toBe('/api/skills/sk%2F1/status')
    expect(calls.at(-1)?.init.method).toBe('PUT')
    expect(JSON.parse(String(calls.at(-1)?.init.body))).toEqual({
      status: 'draft',
      expected_revision: 4,
    })
  })

  test('管理面 11 条路由覆盖列表/详情/编辑/状态/删除/文件/策划/默认配置', async () => {
    const { fetchImpl, calls } = fakeFetch((input, init) => {
      if (init.method === 'DELETE') return jsonResponse(200, { deleted: true })
      if (input.startsWith('/api/admin/skills?')) {
        return jsonResponse(200, { items: [SUMMARY_WIRE], total: 1, page: 1, page_size: 10 })
      }
      if (input.endsWith('/status')) return jsonResponse(200, { ...SUMMARY_WIRE, status: 'disabled', revision: 3 })
      if (input.endsWith('/files')) return jsonResponse(200, SAVE_FILES_WIRE)
      if (input === '/api/admin/skill-curation') return jsonResponse(200, CURATION_WIRE)
      if (input.startsWith('/api/admin/agent/skill-defaults')) return jsonResponse(200, DEFAULTS_WIRE)
      return jsonResponse(200, DETAIL_WIRE)
    })
    const adapter = makeAdapter(fetchImpl)

    const page = await adapter.listAdminSkills({
      keyword: 'alpha',
      status: 'published',
      scope: 'marketplace',
      tag: 'drama',
      page: 1,
      pageSize: 10,
    })
    expect(page.items[0]?.status).toBe('published')
    expect(calls[0]?.input).toBe(
      '/api/admin/skills?q=alpha&status=published&scope=marketplace&tag=drama&page=1&page_size=10',
    )

    await adapter.getAdminSkill('sk/1')
    await adapter.updateAdminSkill('sk/1', { summary: 'Edit', expectedRevision: 2 })
    const statusUpdated = await adapter.updateAdminSkillStatus('sk/1', {
      status: 'disabled',
      expectedRevision: 2,
    })
    expect(statusUpdated.status).toBe('disabled')
    await adapter.deleteAdminSkill('sk/1')
    await adapter.readAdminSkillFiles('sk/1')
    await adapter.saveAdminSkillFiles('sk/1', {
      baseVersionId: 'ver-1',
      files: [{ path: 'SKILL.md', content: '# Updated' }],
    })
    const cur = await adapter.getAdminCuration()
    await adapter.updateAdminCuration({
      expectedRevision: cur.revision,
      roots: cur.roots,
      categories: cur.categories,
      assignments: cur.assignments,
    })
    const defs = await adapter.getAgentSkillDefaults('canvas')
    expect(defs.items[0]?.skillName).toBe('Alpha Skill')
    await adapter.updateAgentSkillDefaults({
      scope: 'canvas',
      expectedRevision: defs.revision,
      items: [{ skillId: 'sk/1', versionId: 'ver-1', sortOrder: 1, enabled: true }],
    })
    expect(calls[9]?.input).toBe('/api/admin/agent/skill-defaults?scope=canvas')
    expect(JSON.parse(String(calls[10]?.init.body))).toEqual({
      scope: 'canvas',
      expected_revision: 3,
      items: [{ skill_id: 'sk/1', version_id: 'ver-1', sort_order: 1, enabled: true }],
    })
  })

  test('错误分类覆盖 400/401/403/404/409/501/503 并保留 status 与原始 code', async () => {
    const cases: Array<[number, string, SkillsErrorCode]> = [
      [400, 'skills.invalid', 'invalid'],
      [401, 'skills.unauthenticated', 'unauthenticated'],
      [403, 'skills.forbidden', 'forbidden'],
      [404, 'skills.not_found', 'not_found'],
      [409, 'skills.revision_conflict', 'conflict'],
      [501, 'skills.unsupported', 'unsupported'],
      [503, 'skills.unavailable', 'unavailable'],
      [501, '', 'unsupported'],
    ]
    for (const [status, code, kind] of cases) {
      const { fetchImpl } = fakeFetch(() => jsonResponse(status, { code, message: 'err' }))
      const adapter = makeAdapter(fetchImpl)
      await expect(adapter.getSkill('s1')).rejects.toMatchObject({
        kind,
        status,
        code,
      } satisfies Partial<SkillsError>)
    }
  })

  test('AbortSignal 透传且 aborted / network 错误归一', async () => {
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, DETAIL_WIRE))
    const adapter = makeAdapter(fetchImpl, '/custom')
    const controller = new AbortController()
    await adapter.getSkill('s1', controller.signal)
    expect(calls[0]?.input).toBe('/custom/skills/s1')
    expect(calls[0]?.init.signal).toBe(controller.signal)

    const abortErr = new Error('aborted')
    abortErr.name = 'AbortError'
    const abortAdapter = makeAdapter((async () => {
      throw abortErr
    }) as unknown as FetchLike)
    await expect(abortAdapter.getSkill('s1', controller.signal)).rejects.toMatchObject({
      kind: 'aborted',
      status: 0,
    })

    const netAdapter = makeAdapter((async () => {
      throw new Error('offline')
    }) as unknown as FetchLike)
    await expect(netAdapter.getSkill('s1')).rejects.toMatchObject({
      kind: 'network',
      status: 0,
      message: 'offline',
    })
  })

  test('ZIP 多技能包 inspect / install：multipart 字段、重复字段与 wire→DTO 映射', async () => {
    const { fetchImpl, calls } = fakeFetch((input, init) => {
      if (input === '/api/skills/install/zip/bundle/inspect') {
        const form = init.body as FormData
        if (form.get('path') === 'empty') return jsonResponse(200, { items: null })
        return jsonResponse(200, {
          items: [
            {
              path: 'skills/alpha',
              name: 'Alpha Skill',
              slug: 'alpha-skill',
              summary: 'Alpha summary',
              file_count: 3,
              total_bytes: 2048,
              valid: true,
            },
            {
              path: 'skills/beta',
              name: 'Beta Skill',
              slug: 'beta-skill',
              summary: 'Beta summary',
              file_count: 1,
              total_bytes: 64,
              valid: false,
              error: 'skill root exceeds the per-skill file limit',
            },
          ],
        })
      }
      if (input === '/api/skills/install/zip/bundle/install') {
        return jsonResponse(200, {
          items: [
            {
              path: 'skills/alpha',
              name: 'Alpha Skill',
              slug: 'alpha-skill',
              summary: 'Alpha summary',
              file_count: 3,
              total_bytes: 2048,
              valid: true,
              skill_id: 'sk-alpha',
              success: true,
            },
            {
              path: 'skills/beta',
              name: 'Beta Skill',
              slug: 'beta-skill',
              summary: 'Beta summary',
              file_count: 1,
              total_bytes: 64,
              valid: false,
              error: 'skill root exceeds the per-skill file limit',
              success: false,
            },
          ],
          succeeded: 1,
          failed: 1,
        })
      }
      return jsonResponse(404, { code: 'skills.not_found', message: 'missing' })
    })
    const adapter = makeAdapter(fetchImpl)
    const archive = new File(['PKzip-bytes'], 'bundle.zip', { type: 'application/zip' })

    const preview = await adapter.inspectSkillZipBundle({
      file: archive,
      filename: 'skills-bundle.zip',
      path: 'skills',
    })
    const inspectCall = calls[0]!
    expect(inspectCall.input).toBe('/api/skills/install/zip/bundle/inspect')
    expect(inspectCall.init.method).toBe('POST')
    expect(inspectCall.init.credentials).toBe('include')
    const inspectForm = inspectCall.init.body as FormData
    expect((inspectForm.get('file') as File).name).toBe('skills-bundle.zip')
    expect((inspectForm.get('file') as File).size).toBe(archive.size)
    expect(inspectForm.get('path')).toBe('skills')
    expect(inspectForm.getAll('paths')).toEqual([])
    expect(preview).toEqual({
      items: [
        {
          path: 'skills/alpha',
          name: 'Alpha Skill',
          slug: 'alpha-skill',
          summary: 'Alpha summary',
          fileCount: 3,
          totalBytes: 2048,
          valid: true,
          error: '',
        },
        {
          path: 'skills/beta',
          name: 'Beta Skill',
          slug: 'beta-skill',
          summary: 'Beta summary',
          fileCount: 1,
          totalBytes: 64,
          valid: false,
          error: 'skill root exceeds the per-skill file limit',
        },
      ],
    })

    const empty = await adapter.inspectSkillZipBundle({ file: archive, path: 'empty' })
    const emptyForm = calls[1]!.init.body as FormData
    expect((emptyForm.get('file') as File).name).toBe('skill.zip')
    expect(emptyForm.get('path')).toBe('empty')
    expect(empty).toEqual({ items: [] })

    const controller = new AbortController()
    const result = await adapter.installSkillZipBundle(
      {
        file: archive,
        filename: 'skills-bundle.zip',
        path: 'skills',
        paths: ['skills/alpha', 'skills/beta'],
        tags: ['drama', 'storyboard'],
        categoryId: 'cat-1',
      },
      controller.signal,
    )
    const installCall = calls[2]!
    expect(installCall.input).toBe('/api/skills/install/zip/bundle/install')
    expect(installCall.init.method).toBe('POST')
    expect(installCall.init.credentials).toBe('include')
    expect(installCall.init.signal).toBe(controller.signal)
    const installForm = installCall.init.body as FormData
    expect((installForm.get('file') as File).name).toBe('skills-bundle.zip')
    expect(installForm.getAll('paths')).toEqual(['skills/alpha', 'skills/beta'])
    expect(installForm.get('path')).toBe('skills')
    expect(installForm.get('category_id')).toBe('cat-1')
    expect(installForm.getAll('tags')).toEqual(['drama', 'storyboard'])
    expect(result).toEqual({
      items: [
        {
          path: 'skills/alpha',
          name: 'Alpha Skill',
          slug: 'alpha-skill',
          summary: 'Alpha summary',
          fileCount: 3,
          totalBytes: 2048,
          valid: true,
          error: '',
          skillId: 'sk-alpha',
          success: true,
        },
        {
          path: 'skills/beta',
          name: 'Beta Skill',
          slug: 'beta-skill',
          summary: 'Beta summary',
          fileCount: 1,
          totalBytes: 64,
          valid: false,
          error: 'skill root exceeds the per-skill file limit',
          skillId: '',
          success: false,
        },
      ],
      succeeded: 1,
      failed: 1,
    })

    await adapter.installSkillZipBundle({ file: archive, paths: ['skills/alpha'] })
    const minimalForm = calls[3]!.init.body as FormData
    expect((minimalForm.get('file') as File).name).toBe('skill.zip')
    expect(minimalForm.getAll('paths')).toEqual(['skills/alpha'])
    expect(minimalForm.get('path')).toBeNull()
    expect(minimalForm.get('category_id')).toBeNull()
    expect(minimalForm.getAll('tags')).toEqual([])
  })

  test('ZIP 多技能包请求错误归一：HTTP 分类、null 数组与 network', async () => {
    const invalid = makeAdapter(
      fakeFetch(() => jsonResponse(400, { code: 'skills.invalid', message: 'bad zip' })).fetchImpl,
    )
    await expect(
      invalid.inspectSkillZipBundle({ file: new File(['x'], 'a.zip') }),
    ).rejects.toMatchObject({
      kind: 'invalid',
      status: 400,
      code: 'skills.invalid',
      message: 'bad zip',
    })

    const conflict = makeAdapter(
      fakeFetch(() => jsonResponse(409, { code: 'skills.conflict', message: 'conflict' })).fetchImpl,
    )
    await expect(
      conflict.installSkillZipBundle({ file: new File(['x'], 'a.zip'), paths: ['skills/a'] }),
    ).rejects.toMatchObject({ kind: 'conflict', status: 409, code: 'skills.conflict' })

    const emptyResult = makeAdapter(
      fakeFetch(() => jsonResponse(200, { items: null, succeeded: 0, failed: 0 })).fetchImpl,
    )
    expect(
      await emptyResult.installSkillZipBundle({ file: new File(['x'], 'a.zip'), paths: [] }),
    ).toEqual({ items: [], succeeded: 0, failed: 0 })

    const network = makeAdapter((async () => {
      throw new Error('offline')
    }) as unknown as FetchLike)
    await expect(
      network.installSkillZipBundle({ file: new File(['x'], 'a.zip'), paths: ['skills/a'] }),
    ).rejects.toMatchObject({ kind: 'network', status: 0, message: 'offline' })
  })
})
