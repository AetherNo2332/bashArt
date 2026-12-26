import { describe, expect, test } from 'bun:test'
import {
  createUnavailableAssetsPorts,
  UnavailablePortError,
  type AssetFilter,
  type AssetsPorts,
} from '@/features/assets'
import type { AssetsResource } from '@/capabilities/assets'
import type { StorageQuotaUserReadPort } from '@/capabilities/storage-quota'
import { createAssetsCapabilityPorts, type AssetsCapability } from './assets-capability-ports'

function resource(overrides: Partial<AssetsResource> = {}): AssetsResource {
  return {
    id: 'res1',
    user_id: 'u1',
    kind: 'image',
    object_key: 'objects/u1/res1.png',
    stored_bytes: 2048,
    mime_type: 'image/png',
    size_bytes: 2048,
    provider: 'local',
    bucket: '',
    public_url: '',
    status: 'ready',
    storage_loc_id: '',
    ingest_mode: 'direct',
    playback_status: '',
    playback_object_key: '',
    upload_key: 'key-1',
    created_at: '2026-12-20T00:00:00Z',
    storage_location: 'local',
    container: 'png',
    video_codec: '',
    audio_codec: '',
    width: 640,
    height: 480,
    duration_millis: 0,
    fast_start: false,
    needs_transcode: false,
    probed_at: '2026-12-20T00:01:00Z',
    probe_error: '',
    trashed_at: '0001-01-01T00:00:00Z',
    deletion_pending: false,
    deletion_error: '',
    ...overrides,
  }
}

function page(overrides: Partial<Awaited<ReturnType<AssetsCapability['listOwnResources']>>> = {}) {
  return { items: [resource()], total: 1, page: 1, page_size: 20, ...overrides }
}

function filter(patch: Partial<AssetFilter> = {}): AssetFilter {
  return {
    kind: null,
    category: null,
    folderId: null,
    keyword: '',
    trashed: false,
    sort: 'created_at_desc',
    page: 1,
    pageSize: 20,
    projectId: null,
    canvasId: null,
    scope: null,
    ...patch,
  }
}

const quotaStatus = {
  userId: 'u1',
  usedBytes: 10,
  reservedBytes: 2,
  effectiveBytes: 100,
  baseBytes: 200,
  dailyUsedBytes: 3,
  dailyBudgetBytes: 50,
  overLimitSince: null,
  overLimit: false,
  graceExpired: false,
  readOnly: false,
}

function fakeQuota(): StorageQuotaUserReadPort {
  return {
    status: async () => quotaStatus,
    listMyGrants: async () => [],
  }
}

function fakeCapability(overrides: Partial<AssetsCapability> = {}): AssetsCapability {
  return {
    resolve: async () => ({ url: 'https://files.example/x', expires_at: '2026-12-20T01:00:00Z' }),
    reserve: async () => ({
      id: 'r1',
      user_id: 'u1',
      upload_key: 'key-1',
      size: 42,
      day: '2026-12-20',
      expires_at: '',
      created_at: '',
    }),
    listOwnResources: async () => page(),
    listTrash: async () => page(),
    trash: async () => ({ trashed: [], failed: [], referenced: [], not_found: [], outcomes: [] }),
    restore: async () => ({ restored: [], failed: [], not_found: [], outcomes: [] }),
    purge: async () => ({
      deleted: [],
      failed: [],
      referenced: [],
      not_found: [],
      outcomes: [],
      references: [],
      reference_total: 0,
    }),
    listFolders: async () => ({ items: [], total: 0, page: 1, page_size: 20 }),
    bindScope: async (_id, scope) => scope,
    unbindScope: async () => undefined,
    ...overrides,
  }
}

function makePorts(
  overrides: Partial<AssetsCapability> = {},
  options?: { accountScope?: string; fallback?: AssetsPorts },
): { ports: AssetsPorts; fallback: AssetsPorts } {
  const fallback = options?.fallback ?? createUnavailableAssetsPorts()
  const ports = createAssetsCapabilityPorts(
    fakeCapability(overrides),
    fakeQuota(),
    fallback,
    { accountScope: options?.accountScope },
  )
  return { ports, fallback }
}

describe('assets capability → domain ports', () => {
  test('available=true 解除 fallback；真实轴 quota / access / reserve 映射为域形状', async () => {
    const { ports, fallback } = makePorts(undefined, { accountScope: 'u1' })
    expect(fallback.available).toBe(false)
    expect(ports.available).toBe(true)
    expect(ports.accountScope).toBe('u1')
    expect(ports.capabilities).toMatchObject({ library: true, lifecycle: true })

    expect(await ports.quota.status()).toEqual({
      known: true,
      usedBytes: 10,
      grantedBytes: 100,
      reservedBytes: 2,
      dailyUsedBytes: 3,
      dailyBudgetBytes: 50,
      overLimit: false,
      graceExpired: false,
    })
    expect(await ports.access.resolve({ resourceId: 'res1', version: null })).toEqual({
      url: 'https://files.example/x',
      expiresAt: Date.parse('2026-12-20T01:00:00Z'),
    })
    expect(
      await ports.ingest.reserve({
        uploadKey: 'key-1',
        fileName: 'a.png',
        sizeBytes: 42,
        kind: 'image',
        folderId: null,
        category: '',
        tags: [],
      }),
    ).toEqual({ uploadKey: 'key-1', sizeBytes: 42 })
  })

  test('access.resolve：legacy 直链 ExpiresAt=null 映射为 null；非法时间串 fail-safe 归 null（不回落 0 / 负 epoch）', async () => {
    const legacy = makePorts({
      resolve: async () => ({ url: 'https://cdn.example/legacy/obj', expires_at: null }),
    })
    await expect(
      legacy.ports.access.resolve({ resourceId: 'res1', version: null }),
    ).resolves.toEqual({
      url: 'https://cdn.example/legacy/obj',
      expiresAt: null,
    })

    const invalid = makePorts({
      resolve: async () => ({ url: 'https://cdn.example/bad', expires_at: 'not-a-timestamp' }),
    })
    await expect(
      invalid.ports.access.resolve({ resourceId: 'res1', version: null }),
    ).resolves.toEqual({
      url: 'https://cdn.example/bad',
      expiresAt: null,
    })
  })

  test('catalog.list 走 /assets/resources 并按真实 Resource 字段诚实映射；缺失字段为空 / null / 0', async () => {
    const calls: Array<{ filter?: Record<string, unknown> }> = []
    const { ports } = makePorts({
      listOwnResources: async (query) => {
        calls.push({ filter: query as Record<string, unknown> })
        return page({
          items: [
            resource({
              id: 'res-1',
              kind: 'video',
              stored_bytes: 4096,
              container: 'mp4',
              video_codec: 'h264',
              audio_codec: 'aac',
              width: 1920,
              height: 1080,
              duration_millis: 12_000,
              created_at: '2026-12-20T00:00:00Z',
            }),
          ],
          total: 1,
          page: 2,
          page_size: 10,
        })
      },
    })

    const result = await ports.catalog.list(
      filter({
        keyword: '  hero ',
        kind: 'video',
        sort: 'stored_bytes_desc',
        page: 2,
        pageSize: 10,
        projectId: 'p1',
        canvasId: 'c1',
        scope: { type: 'scene', id: 's1' },
      }),
    )

    // 后端真实解析的 query 字段才下发；category / folderId 无后端字段，不下发也不伪造。
    expect(calls[0]?.filter).toEqual({
      keyword: 'hero',
      kind: 'video',
      project_id: 'p1',
      canvas_id: 'c1',
      scope_type: 'scene',
      scope_id: 's1',
      sort: 'stored_bytes_desc',
      page: 2,
      page_size: 10,
    })
    expect(result.total).toBe(1)
    expect(result.page).toBe(2)
    expect(result.pageSize).toBe(10)
    expect(result.items).toHaveLength(1)
    const item = result.items[0]!
    expect(item).toMatchObject({
      id: 'res-1',
      ref: { resourceId: 'res-1', version: null },
      kind: 'video',
      // 后端 Resource 无这些字段：诚实空值，不拿 ID / objectKey 冒充名称。
      name: '',
      category: '',
      tags: [],
      folderId: null,
      source: '',
      note: '',
      arkAssetId: null,
      status: 'active',
      createdAt: Date.parse('2026-12-20T00:00:00Z'),
      updatedAt: 0,
      trashedAt: null,
      deletionPending: false,
      deletionError: '',
    })
    expect(item.facts).toEqual({
      width: 1920,
      height: 1080,
      durationMillis: 12_000,
      sizeBytes: 4096,
      container: 'mp4',
      codec: 'h264 / aac',
    })
  })

  test('未知 / 缺省 kind 映射为 file（不伪造成 image）；空事实数值为 null', async () => {
    const { ports } = makePorts({
      listOwnResources: async () =>
        page({
          items: [
            resource({ id: 'r-raw', kind: '', width: 0, height: 0, duration_millis: 0, container: '', video_codec: '', audio_codec: '', stored_bytes: 0 }),
          ],
        }),
    })
    const item = (await ports.catalog.list(filter())).items[0]!
    expect(item.kind).toBe('file')
    expect(item.facts).toEqual({
      width: null,
      height: null,
      durationMillis: null,
      sizeBytes: 0,
      container: null,
      codec: null,
    })
  })

  test('catalog.list(trashed=true) 走 /assets/trash，映射 trashedAt / deletionPending / deletionError 与 status=trash', async () => {
    const calls: string[] = []
    const { ports } = makePorts({
      listOwnResources: async () => {
        calls.push('own')
        return page()
      },
      listTrash: async (query) => {
        calls.push(`trash:${JSON.stringify(query)}`)
        return page({
          items: [
            resource({
              id: 'r-trash',
              kind: 'image',
              trashed_at: '2026-12-20T02:00:00Z',
              deletion_pending: true,
              deletion_error: 'store offline',
            }),
          ],
          total: 1,
        })
      },
    })

    const result = await ports.catalog.list(filter({ trashed: true, keyword: 'x', sort: 'created_at_asc', page: 1, pageSize: 50 }))
    expect(calls).toEqual(['trash:{"sort":"created_at_asc","page":1,"page_size":50,"keyword":"x"}'])
    const item = result.items[0]!
    expect(item).toMatchObject({
      id: 'r-trash',
      status: 'trash',
      trashedAt: Date.parse('2026-12-20T02:00:00Z'),
      deletionPending: true,
      deletionError: 'store offline',
    })
  })

  test('catalog.folders 映射真实文件夹；parentId 空串为 null、count 诚实为 null（不伪造 0）', async () => {
    const calls: unknown[] = []
    const { ports } = makePorts({
      listFolders: async (query) => {
        calls.push(query)
        return {
          items: [
            { id: 'f1', owner_user_id: 'u1', parent_id: '', name: 'Root', created_at: '2026-12-20T00:00:00Z' },
            { id: 'f2', owner_user_id: 'u1', parent_id: 'f1', name: 'Child', created_at: '2026-12-20T00:00:00Z' },
          ],
          total: 2,
          page: 1,
          page_size: 100,
        }
      },
    })

    const result = await ports.catalog.folders({ root: true, keyword: '  ref ', sort: 'name_asc', page: 1, pageSize: 100 })
    expect(calls[0]).toEqual({ root: true, keyword: 'ref', sort: 'name_asc', page: 1, page_size: 100 })
    expect(result).toEqual({
      items: [
        { id: 'f1', name: 'Root', parentId: null, count: null },
        { id: 'f2', name: 'Child', parentId: 'f1', count: null },
      ],
      total: 2,
      page: 1,
      pageSize: 100,
    })

    // 无 query 时原样转发 undefined，由后端分页兜底。
    await ports.catalog.folders()
    expect(calls[1]).toBeUndefined()
  })

  test('deletion.trash / restore / purge 映射逐 ID 分类结果（Outcomes / NotFound / 各组数组）', async () => {
    const trashCalls: string[][] = []
    const { ports } = makePorts({
      trash: async (ids) => {
        trashCalls.push(ids)
        return {
          trashed: ['r1'],
          failed: ['r2'],
          referenced: ['r3'],
          not_found: ['r4'],
          outcomes: [
            { resource_id: 'r1', outcome: 'trashed', reason: '' },
            { resource_id: 'r2', outcome: 'failed', reason: 'deletion_pending' },
            { resource_id: 'r3', outcome: 'referenced', reason: 'referenced' },
            { resource_id: 'r4', outcome: 'not_found', reason: 'not_found' },
          ],
        }
      },
      restore: async () => ({
        restored: ['r1'],
        failed: ['r2'],
        not_found: ['r4'],
        outcomes: [
          { resource_id: 'r1', outcome: 'restored', reason: '' },
          { resource_id: 'r2', outcome: 'failed', reason: 'deletion_pending' },
          { resource_id: 'r4', outcome: 'not_found', reason: 'not_found' },
        ],
      }),
      purge: async () => ({
        deleted: ['r1'],
        failed: ['r2'],
        referenced: ['r3'],
        not_found: ['r4'],
        outcomes: [
          { resource_id: 'r1', outcome: 'deleted', reason: '' },
          { resource_id: 'r2', outcome: 'failed', reason: 'delete_failed' },
          { resource_id: 'r3', outcome: 'referenced', reason: 'referenced' },
          { resource_id: 'r4', outcome: 'not_found', reason: 'not_found' },
        ],
        references: [],
        reference_total: 0,
      }),
    })

    expect(await ports.deletion.trash(['r1', 'r2', 'r3', 'r4'])).toEqual({
      trashed: ['r1'],
      failed: ['r2'],
      referenced: ['r3'],
      notFound: ['r4'],
      outcomes: [
        { resourceId: 'r1', outcome: 'trashed', reason: '' },
        { resourceId: 'r2', outcome: 'failed', reason: 'deletion_pending' },
        { resourceId: 'r3', outcome: 'referenced', reason: 'referenced' },
        { resourceId: 'r4', outcome: 'not_found', reason: 'not_found' },
      ],
    })
    expect(trashCalls).toEqual([['r1', 'r2', 'r3', 'r4']])
    expect(await ports.deletion.restore(['r1', 'r2', 'r4'])).toEqual({
      restored: ['r1'],
      failed: ['r2'],
      notFound: ['r4'],
      outcomes: [
        { resourceId: 'r1', outcome: 'restored', reason: '' },
        { resourceId: 'r2', outcome: 'failed', reason: 'deletion_pending' },
        { resourceId: 'r4', outcome: 'not_found', reason: 'not_found' },
      ],
    })
    expect(await ports.deletion.purge(['r1', 'r2', 'r3', 'r4'])).toEqual({
      deleted: ['r1'],
      failed: ['r2'],
      referenced: ['r3'],
      notFound: ['r4'],
      outcomes: [
        { resourceId: 'r1', outcome: 'deleted', reason: '' },
        { resourceId: 'r2', outcome: 'failed', reason: 'delete_failed' },
        { resourceId: 'r3', outcome: 'referenced', reason: 'referenced' },
        { resourceId: 'r4', outcome: 'not_found', reason: 'not_found' },
      ],
    })
  })

  test('scope.bind / unbind 映射为能力包 {Type,ID} 与域 {type,id}', async () => {
    const bindCalls: unknown[] = []
    const unbindCalls: unknown[] = []
    const { ports } = makePorts({
      bindScope: async (resourceId, scope) => {
        bindCalls.push([resourceId, scope])
        return { Type: scope.Type, ID: scope.ID }
      },
      unbindScope: async (resourceId, scope) => {
        unbindCalls.push([resourceId, scope])
      },
    })
    expect(await ports.scope.bind('r1', { type: 'project', id: 'p1' })).toEqual({ type: 'project', id: 'p1' })
    await ports.scope.unbind('r1', { type: 'canvas', id: 'c1' })
    expect(bindCalls).toEqual([['r1', { Type: 'project', ID: 'p1' }]])
    expect(unbindCalls).toEqual([['r1', { Type: 'canvas', ID: 'c1' }]])
  })

  test('未接轴诚实降级：probe/ark/external 为 null；upload/edit/fileOps/folderFilter 标记 false 且 ingest 写路径仍拒绝', async () => {
    const { ports, fallback } = makePorts()
    expect(ports.probe).toBeNull()
    expect(ports.ark).toBeNull()
    expect(ports.external).toBeNull()
    expect(ports.capabilities).toMatchObject({
      library: true,
      lifecycle: true,
      upload: false,
      edit: false,
      fileOps: false,
      folderFilter: false,
      folderManage: false,
      probe: false,
    })
    await expect(
      ports.ingest.uploadChunk(
        {
          uploadKey: 'k',
          fileName: 'a.png',
          sizeBytes: 1,
          kind: 'image',
          folderId: null,
          category: '',
          tags: [],
        },
        0,
        1,
      ),
    ).rejects.toBeInstanceOf(UnavailablePortError)
    await expect(
      ports.ingest.registerDirect({
        uploadKey: 'k',
        fileName: 'a.png',
        sizeBytes: 1,
        kind: 'image',
        folderId: null,
        category: '',
        tags: [],
      }),
    ).rejects.toBeInstanceOf(UnavailablePortError)
    // fallback 的 ark/external 能力声明不被本适配器私自开启。
    expect(ports.ark).toBe(fallback.ark)
    expect(ports.external).toBe(fallback.external)
  })

  test('guest / unauthorized / forbidden / network 错误原样传播，不吞成空列表或假成功', async () => {
    const unauthenticated = {
      kind: 'unauthenticated',
      status: 401,
      code: 'assets.unauthenticated',
      message: 'authentication is required',
    } as const
    const { ports } = makePorts({
      listOwnResources: async () => {
        throw unauthenticated
      },
      trash: async () => {
        throw { kind: 'forbidden', status: 403, code: 'assets.forbidden', message: 'nope' }
      },
      listFolders: async () => {
        throw { kind: 'network', status: 0, code: '', message: 'offline' }
      },
      restore: async () => {
        throw { kind: 'unavailable', status: 503, code: 'assets.unavailable', message: 'db down' }
      },
    })

    await expect(ports.catalog.list(filter())).rejects.toEqual(unauthenticated)
    await expect(ports.deletion.trash(['r1'])).rejects.toMatchObject({
      kind: 'forbidden',
      status: 403,
      code: 'assets.forbidden',
    })
    await expect(ports.catalog.folders()).rejects.toMatchObject({ kind: 'network', status: 0 })
    await expect(ports.deletion.restore(['r1'])).rejects.toMatchObject({
      kind: 'unavailable',
      status: 503,
    })
  })

  test('accountScope 缺省沿用 fallback（route-modules 未注入时为 unauthenticated），不伪造已登录账号', () => {
    const { ports, fallback } = makePorts()
    expect(ports.accountScope).toBe(fallback.accountScope)
    expect(ports.accountScope).toBe('unauthenticated')
  })

  test('空响应分页 items 缺失时归一为空数组（不把 null 当列表展示）', async () => {
    const { ports } = makePorts({
      listOwnResources: async () =>
        ({ items: null, total: 0, page: 1, page_size: 20 }) as unknown as Awaited<
          ReturnType<AssetsCapability['listOwnResources']>
        >,
      listFolders: async () =>
        ({ items: null, total: 0, page: 1, page_size: 20 }) as unknown as Awaited<
          ReturnType<AssetsCapability['listFolders']>
        >,
    })
    expect((await ports.catalog.list(filter())).items).toEqual([])
    expect((await ports.catalog.folders()).items).toEqual([])
  })
})
