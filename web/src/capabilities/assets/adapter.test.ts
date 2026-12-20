import { describe, expect, test } from 'bun:test'
import type { FetchLike } from '@/foundation/http'
import { createAssetsAdapter, type AssetsAdapter } from './adapter'
import type { AssetsError, AssetsErrorCode } from './contracts'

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

function makeAdapter(fetchImpl: FetchLike, baseUrl = ''): AssetsAdapter {
  return createAssetsAdapter({ baseUrl, fetchImpl })
}

describe('capabilities/assets adapter', () => {
  test('status 读取配额读模型，外层 {quota} 解包，PascalCase 字段保留', async () => {
    const quota = {
      UserID: 'u1',
      UsedBytes: 1024,
      ReservedBytes: 256,
      GrantedBytes: 20_000_000_000,
      DailyUsedBytes: 512,
      DailyBudgetBytes: 1_000_000_000,
      OverLimitSince: '0001-01-01T00:00:00Z',
      OverLimit: false,
      GraceExpired: false,
    }
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, { quota }))
    const adapter = makeAdapter(fetchImpl)

    const got = await adapter.status()
    expect(got).toEqual(quota)
    expect(calls[0]?.init.method).toBe('GET')
    expect(calls[0]?.input).toBe('/assets/quota')
  })

  test('resolve 按 resource_id + mode 签出 URL；resolveDescriptor 按 d 回读描述符', async () => {
    const resolved = { URL: 'https://cdn.example/obj?d=tok', ExpiresAt: '2026-12-17T01:00:00Z' }
    const descriptor = {
      ResourceID: 'r1',
      UserID: 'u1',
      ObjectKey: 'obj',
      Mode: 'file',
      ExpiresAt: '2026-12-17T01:00:00Z',
    }
    const { fetchImpl, calls } = fakeFetch((input) => {
      const params = new URL(input, 'http://localhost').searchParams
      return params.get('d') != null
        ? jsonResponse(200, { descriptor })
        : jsonResponse(200, resolved)
    })
    const adapter = makeAdapter(fetchImpl)

    const url = await adapter.resolve('r1', 'file')
    expect(url).toEqual(resolved)
    expect(calls[0]?.input).toContain('resource_id=r1')
    expect(calls[0]?.input).toContain('mode=file')

    const desc = await adapter.resolveDescriptor('tok')
    expect(desc).toEqual(descriptor)
    expect(calls[1]?.input).toContain('d=tok')
  })

  test('reserve 预留上传额度，201 解包 {reservation}', async () => {
    const reservation = {
      ID: 'rs1',
      UserID: 'u1',
      UploadKey: 'key-1',
      Size: 2048,
      Day: '2026-12-17',
      ExpiresAt: '2026-12-17T01:00:00Z',
      CreatedAt: '2026-12-17T00:00:00Z',
    }
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(201, { reservation }))
    const adapter = makeAdapter(fetchImpl)

    const got = await adapter.reserve({ upload_key: 'key-1', total_size: 2048 })
    expect(got).toEqual(reservation)
    expect(calls[0]?.init.body).toBe(JSON.stringify({ upload_key: 'key-1', total_size: 2048 }))
  })

  test('uploadChunk 以原始字节 POST，query 携带 upload_key / index / total_size', async () => {
    const state = {
      SessionID: 'sess1',
      UserID: 'u1',
      UploadKey: 'key-1',
      TotalSize: 2048,
      ChunkSize: 8_388_608,
      Status: 'open',
      Parts: [0],
      PartSizes: { 0: 1024 },
      ReceivedBytes: 1024,
      ExpiresAt: '2026-12-17T01:00:00Z',
    }
    const body = new Uint8Array([1, 2, 3, 4])
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, { session: state }))
    const adapter = makeAdapter(fetchImpl)

    const got = await adapter.uploadChunk({ uploadKey: 'key-1', totalSize: 2048 }, 0, body)
    expect(got).toEqual(state)

    const call = calls[0]
    expect(call?.input).toContain('/assets/uploads/chunk?')
    expect(call?.input).toContain('upload_key=key-1')
    expect(call?.input).toContain('index=0')
    expect(call?.input).toContain('total_size=2048')
    expect(call?.init.method).toBe('POST')
    expect(call?.init.headers).toEqual({ 'Content-Type': 'application/octet-stream' })
    expect(new Uint8Array(call?.init.body as ArrayBuffer)).toEqual(body)
  })

  test('complete / register 201 解包 {resource}', async () => {
    const resource = {
      ID: 'res1',
      UserID: 'u1',
      Kind: 'image',
      ObjectKey: 'obj-1',
      StoredBytes: 2048,
      IngestMode: 'direct',
      PlaybackStatus: '',
      PlaybackObjectKey: '',
      UploadKey: 'key-1',
      CreatedAt: '2026-12-17T00:00:00Z',
      StorageLocation: 'local',
      Container: '',
      VideoCodec: '',
      AudioCodec: '',
      Width: 0,
      Height: 0,
      DurationMillis: 0,
      FastStart: false,
      NeedsTranscode: false,
      ProbedAt: '0001-01-01T00:00:00Z',
      ProbeError: '',
    }
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(201, { resource }))
    const adapter = makeAdapter(fetchImpl)

    const completed = await adapter.complete({ upload_key: 'key-1', total_size: 2048, kind: 'image' })
    expect(completed).toEqual(resource)

    const registered = await adapter.register({
      upload_key: 'key-1',
      total_size: 2048,
      kind: 'image',
      mode: 'direct',
    })
    expect(registered).toEqual(resource)
    expect(calls[1]?.input).toBe('/assets/register')
  })

  test('probe 以原始媒体字节 POST，200 解包 {probe}', async () => {
    const probe = {
      Container: 'mp4',
      VideoCodec: 'h264',
      AudioCodec: 'aac',
      Width: 1920,
      Height: 1080,
      DurationMillis: 12_000,
      FastStart: true,
      NeedsTranscode: false,
    }
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, { probe }))
    const adapter = makeAdapter(fetchImpl)

    const got = await adapter.probe(new Uint8Array([9, 8, 7]))
    expect(got).toEqual(probe)
    expect(calls[0]?.input).toBe('/assets/probe')
  })

  test('目录轴：建文件夹 / 建素材 / 读素材 / 加版本 / 钉版本 / 加派生资源', async () => {
    const folder = { ID: 'f1', OwnerUserID: 'u1', ParentID: '', Name: 'Root', CreatedAt: '2026-12-17T00:00:00Z' }
    const asset = { ID: 'a1', OwnerUserID: 'u1', FolderID: 'f1', Name: 'cat', Kind: 'image', Status: 'active', CreatedAt: '2026-12-17T00:00:00Z' }
    const version = {
      ID: 'v1',
      AssetID: 'a1',
      Version: 1,
      ResourceID: 'res1',
      CreatedAt: '2026-12-17T00:00:00Z',
      Representations: [],
    }
    const representation = { ID: 'rp1', AssetVersionID: 'v1', Kind: 'thumbnail', ResourceID: 'res2', CreatedAt: '2026-12-17T00:00:00Z' }
    const { fetchImpl, calls } = fakeFetch((input) => {
      if (input === '/assets/catalog/folders') return jsonResponse(201, { folder })
      if (input === '/assets/catalog/assets') return jsonResponse(201, { asset })
      if (input === '/assets/catalog/assets/a1') return jsonResponse(200, { asset })
      if (input === '/assets/catalog/assets/a1/versions') return jsonResponse(201, { version })
      if (input === '/assets/catalog/assets/a1/versions/1') return jsonResponse(200, { version })
      return jsonResponse(201, { representation })
    })
    const adapter = makeAdapter(fetchImpl)

    await expect(adapter.createFolder({ parent_id: '', name: 'Root' })).resolves.toEqual(folder)
    await expect(adapter.createAsset({ folder_id: 'f1', name: 'cat', kind: 'image' })).resolves.toEqual(asset)
    await expect(adapter.getAsset('a1')).resolves.toEqual(asset)
    await expect(adapter.addVersion('a1', { resource_id: 'res1' })).resolves.toEqual(version)
    await expect(adapter.pinVersion('a1', 1)).resolves.toEqual(version)
    await expect(adapter.addRepresentation('v1', { kind: 'thumbnail', resource_id: 'res2' })).resolves.toEqual(representation)

    expect(calls.map((c) => c.input)).toEqual([
      '/assets/catalog/folders',
      '/assets/catalog/assets',
      '/assets/catalog/assets/a1',
      '/assets/catalog/assets/a1/versions',
      '/assets/catalog/assets/a1/versions/1',
      '/assets/catalog/versions/v1/representations',
    ])
  })

  test('remove 200 解包 {result}；referenced / not_found / unavailable 分别分类', async () => {
    const result = { Deleted: ['res1'], Failed: [], Referenced: [] }
    const ok = fakeFetch(() => jsonResponse(200, { result }))
    const okAdapter = makeAdapter(ok.fetchImpl)
    await expect(okAdapter.remove('res1')).resolves.toEqual(result)

    const cases: Array<[number, string, AssetsErrorCode]> = [
      [409, 'assets.referenced', 'referenced'],
      [404, 'assets.not_found', 'not_found'],
      [503, 'assets.unavailable', 'unavailable'],
    ]
    for (const [status, code, kind] of cases) {
      const { fetchImpl } = fakeFetch(() => jsonResponse(status, { code, message: 'm' }))
      const adapter = makeAdapter(fetchImpl)
      await expect(adapter.remove('res1')).rejects.toMatchObject({
        kind,
        status,
        code,
      } satisfies Partial<AssetsError>)
    }
  })

  test('releaseUpload 取消上传，204 完成', async () => {
    const { fetchImpl, calls } = fakeFetch(() => new Response(null, { status: 204 }))
    const adapter = makeAdapter(fetchImpl)
    await expect(adapter.releaseUpload('key-1')).resolves.toBeUndefined()
    expect(calls[0]?.init.method).toBe('DELETE')
    expect(calls[0]?.input).toBe('/assets/uploads/key-1')
  })

  test('错误 code → 分类 kind 映射，保留 status 与原始 code', async () => {
    const cases: Array<[number, string, AssetsErrorCode]> = [
      [400, 'assets.invalid_input', 'invalid'],
      [400, 'assets.invalid_request', 'invalid_request'],
      [401, 'assets.unauthenticated', 'unauthenticated'],
      [403, 'assets.forbidden', 'forbidden'],
      [429, 'assets.too_many_sessions', 'too_many_sessions'],
      [507, 'assets.over_limit', 'over_limit'],
    ]
    for (const [status, code, kind] of cases) {
      const { fetchImpl } = fakeFetch(() => jsonResponse(status, { code, message: 'm' }))
      const adapter = makeAdapter(fetchImpl)
      await expect(adapter.status()).rejects.toMatchObject({ kind, status, code })
    }
  })

  test('管理面 listResources 按筛选条件拼 query，解包分页响应', async () => {
    const item = {
      ID: 'res1',
      UserID: 'u1',
      Kind: 'image',
      ObjectKey: 'obj-1',
      StoredBytes: 2048,
      IngestMode: 'direct',
      PlaybackStatus: '',
      PlaybackObjectKey: '',
      UploadKey: '',
      CreatedAt: '2026-12-18T00:00:00Z',
      StorageLocation: 'local',
      Container: '',
      VideoCodec: '',
      AudioCodec: '',
      Width: 0,
      Height: 0,
      DurationMillis: 0,
      FastStart: false,
      NeedsTranscode: false,
      ProbedAt: '0001-01-01T00:00:00Z',
      ProbeError: '',
    }
    const page = { items: [item], total: 1, page: 1, page_size: 20 }
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, page))
    const adapter = makeAdapter(fetchImpl)

    const got = await adapter.listResources({ user_id: 'u1', kind: 'image', page: 1, page_size: 20 })
    expect(got).toEqual(page)
    expect(calls[0]?.input).toBe(
      '/assets/admin/resources?user_id=u1&kind=image&page=1&page_size=20',
    )
  })

  test('管理面 storageStats 解包 {stats}', async () => {
    const stats = {
      TotalResources: 12,
      TotalStoredBytes: 4096,
      ByKind: [{ Key: 'image', Resources: 10, StoredBytes: 3000 }],
      ByLocation: [{ Key: 'local', Resources: 12, StoredBytes: 4096 }],
      PendingOffload: 2,
      FailedDeletion: 1,
    }
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, { stats }))
    const adapter = makeAdapter(fetchImpl)

    const got = await adapter.storageStats()
    expect(got).toEqual(stats)
    expect(calls[0]?.input).toBe('/assets/admin/resources/stats')
  })

  test('管理面 deleteResources POST {resource_ids}，解包 {result} 仲裁结果', async () => {
    const result = { Deleted: ['res1'], Failed: [], Referenced: ['res2'] }
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, { result }))
    const adapter = makeAdapter(fetchImpl)

    const got = await adapter.deleteResources(['res1', 'res2'])
    expect(got).toEqual(result)
    expect(calls[0]?.init.method).toBe('POST')
    expect(calls[0]?.init.body).toBe(JSON.stringify({ resource_ids: ['res1', 'res2'] }))
  })

  test('管理面删除空列表 / 非法输入按 400 invalid 分类', async () => {
    const { fetchImpl } = fakeFetch(() =>
      jsonResponse(400, { code: 'assets.invalid_input', message: 'm' }),
    )
    const adapter = makeAdapter(fetchImpl)
    await expect(adapter.deleteResources([])).rejects.toMatchObject({
      kind: 'invalid',
      status: 400,
      code: 'assets.invalid_input',
    } satisfies Partial<AssetsError>)
  })

  test('AbortSignal 透传；credentials include；baseUrl 拼接端点', async () => {
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, { quota: { UserID: 'u1' } }))
    const adapter = makeAdapter(fetchImpl, '/api')
    const controller = new AbortController()

    await adapter.status(controller.signal)
    expect(calls[0]?.input).toBe('/api/assets/quota')
    expect(calls[0]?.init.signal).toBe(controller.signal)
    expect(calls[0]?.init.credentials).toBe('include')
  })
})
