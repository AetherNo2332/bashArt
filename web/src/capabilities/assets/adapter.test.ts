import { describe, expect, test } from 'bun:test'
import type { FetchLike } from '@/foundation/http'
import { createAssetsAdapter, type AssetsAdapter } from './adapter'
import type { AssetsError, AssetsErrorCode } from './contracts'
import { ASSETS_POLICY_FIELDS } from './policy'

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
  test('resolve 按 resource_id + mode 签出 URL；resolveDescriptor 按 d 回读描述符', async () => {
    const resolved = { url: 'https://cdn.example/obj?d=tok', expires_at: '2026-12-17T01:00:00Z' }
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

  test('resolve 对 legacy 直链兜底原样返回 ExpiresAt: null（无有效期 / 永久）', async () => {
    const resolved = { url: 'https://cdn.example/legacy/obj', expires_at: null }
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, resolved))
    const adapter = makeAdapter(fetchImpl)

    await expect(adapter.resolve('r1', 'file')).resolves.toEqual(resolved)
    expect(calls[0]?.input).toContain('resource_id=r1')
    expect(calls[0]?.input).toContain('mode=file')
  })

  test('reserve 预留上传额度，201 解包 {reservation}', async () => {
    const reservation = {
      id: 'rs1',
      user_id: 'u1',
      upload_key: 'key-1',
      size: 2048,
      day: '2026-12-17',
      expires_at: '2026-12-17T01:00:00Z',
      created_at: '2026-12-17T00:00:00Z',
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
      id: 'res1',
      user_id: 'u1',
      kind: 'image',
      object_key: 'obj-1',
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
      created_at: '2026-12-17T00:00:00Z',
      storage_location: 'local',
      container: '',
      video_codec: '',
      audio_codec: '',
      width: 0,
      height: 0,
      duration_millis: 0,
      fast_start: false,
      needs_transcode: false,
      probed_at: '0001-01-01T00:00:00Z',
      probe_error: '',
      trashed_at: '0001-01-01T00:00:00Z',
      deletion_pending: false,
      deletion_error: '',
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
      container: 'mp4',
      video_codec: 'h264',
      audio_codec: 'aac',
      width: 1920,
      height: 1080,
      duration_millis: 12_000,
      fast_start: true,
      needs_transcode: false,
    }
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, { probe }))
    const adapter = makeAdapter(fetchImpl)

    const got = await adapter.probe(new Uint8Array([9, 8, 7]))
    expect(got).toEqual(probe)
    expect(calls[0]?.input).toBe('/assets/probe')
  })

  test('目录轴：建文件夹 / 建素材 / 读素材 / 加版本 / 钉版本 / 加派生资源', async () => {
    const folder = { id: 'f1', owner_user_id: 'u1', parent_id: '', name: 'Root', created_at: '2026-12-17T00:00:00Z' }
    const asset = { id: 'a1', owner_user_id: 'u1', folder_id: 'f1', name: 'cat', kind: 'image', status: 'active', created_at: '2026-12-17T00:00:00Z' }
    const version = {
      id: 'v1',
      asset_id: 'a1',
      version: 1,
      resource_id: 'res1',
      created_at: '2026-12-17T00:00:00Z',
      representations: [],
    }
    const representation = { id: 'rp1', asset_version_id: 'v1', kind: 'thumbnail', resource_id: 'res2', created_at: '2026-12-17T00:00:00Z' }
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
    const result = {
      deleted: ['res1'],
      failed: [],
      referenced: [],
      not_found: [],
      outcomes: [],
      references: [],
      reference_total: 0,
    }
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
      await expect(adapter.listOwnResources()).rejects.toMatchObject({ kind, status, code })
    }
  })

  test('管理面 listResources 按筛选条件拼 query，解包分页响应', async () => {
    const item = {
      id: 'res1',
      user_id: 'u1',
      kind: 'image',
      object_key: 'obj-1',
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
      upload_key: '',
      created_at: '2026-12-18T00:00:00Z',
      storage_location: 'local',
      container: '',
      video_codec: '',
      audio_codec: '',
      width: 0,
      height: 0,
      duration_millis: 0,
      fast_start: false,
      needs_transcode: false,
      probed_at: '0001-01-01T00:00:00Z',
      probe_error: '',
      trashed_at: '0001-01-01T00:00:00Z',
      deletion_pending: false,
      deletion_error: '',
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
      total_resources: 12,
      total_stored_bytes: 4096,
      by_kind: [{ key: 'image', resources: 10, stored_bytes: 3000 }],
      by_location: [{ key: 'local', resources: 12, stored_bytes: 4096 }],
      by_provider: [{ key: 'local', resources: 12, stored_bytes: 4096 }],
      ready_resources: 10,
      uploading_resources: 1,
      blocked_resources: 1,
      ready_count: 10,
      logical_bytes: 4096,
      physical_bytes: 4096,
      local_bytes: 4096,
      remote_bytes: 0,
      offload: { pending: 1, failed: 1, pending_bytes: 1024, oldest_pending: '2026-12-18T00:00:00Z', last_error_code: 'boom' },
      deletion: { pending: 1, failed: 1, oldest_pending: '2026-12-18T00:00:00Z', last_error_code: 'del boom' },
      pending_offload: 2,
      failed_deletion: 1,
    }
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, { stats }))
    const adapter = makeAdapter(fetchImpl)

    const got = await adapter.storageStats()
    expect(got).toEqual(stats)
    expect(calls[0]?.input).toBe('/assets/admin/resources/stats')
  })

  test('管理面 deleteResources POST {resource_ids}，解包 {result} 仲裁结果', async () => {
    const result = {
      deleted: ['res1'],
      failed: [],
      referenced: ['res2'],
      not_found: [],
      outcomes: [],
      references: [],
      reference_total: 0,
    }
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
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, { items: [], total: 0, page: 1, page_size: 20 }))
    const adapter = makeAdapter(fetchImpl, '/api')
    const controller = new AbortController()

    await adapter.listOwnResources(undefined, controller.signal)
    expect(calls[0]?.input).toBe('/api/assets/resources')
    expect(calls[0]?.init.signal).toBe(controller.signal)
    expect(calls[0]?.init.credentials).toBe('include')
  })
})

describe('capabilities/assets PR#40 资源列表 / 回收站 / 文件夹 / scope', () => {
  const resource = {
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
    upload_key: '',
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
  }

  test('listOwnResources 编码调用方资源过滤 query 并直接解包分页', async () => {
    const page = { items: [resource], total: 1, page: 2, page_size: 10 }
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, page))
    const adapter = makeAdapter(fetchImpl)

    const got = await adapter.listOwnResources({
      keyword: 'hero',
      kind: 'image',
      state: 'active',
      trashed: false,
      project_id: 'p1',
      canvas_id: 'c1',
      scope_type: 'scene',
      scope_id: 's1',
      sort: 'stored_bytes_desc',
      page: 2,
      page_size: 10,
    })
    expect(got).toEqual(page)
    expect(calls[0]?.init.method).toBe('GET')
    expect(calls[0]?.init.credentials).toBe('include')
    expect(calls[0]?.input).toBe(
      '/assets/resources?keyword=hero&kind=image&state=active&trashed=false&project_id=p1&canvas_id=c1&scope_type=scene&scope_id=s1&sort=stored_bytes_desc&page=2&page_size=10',
    )
  })

  test('listTrash 走 /assets/trash，未给过滤时不带 query', async () => {
    const page = { items: [{ ...resource, TrashedAt: '2026-12-20T02:00:00Z' }], total: 1, page: 1, page_size: 20 }
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, page))
    const adapter = makeAdapter(fetchImpl)

    await expect(adapter.listTrash()).resolves.toEqual(page)
    expect(calls[0]?.input).toBe('/assets/trash')

    await adapter.listTrash({ sort: 'created_at_asc', page: 1, page_size: 20 })
    expect(calls[1]?.input).toBe('/assets/trash?sort=created_at_asc&page=1&page_size=20')
  })

  test('trash / restore / purge 批处理 body 为 {resource_ids}，逐 ID 分类原样映射', async () => {
    const trashResult = {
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
    const restoreResult = {
      restored: ['r1'],
      failed: ['r2'],
      not_found: ['r4'],
      outcomes: [
        { resource_id: 'r1', outcome: 'restored', reason: '' },
        { resource_id: 'r2', outcome: 'failed', reason: 'deletion_pending' },
        { resource_id: 'r4', outcome: 'not_found', reason: 'not_found' },
      ],
    }
    const purgeResult = {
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
    }
    const { fetchImpl, calls } = fakeFetch((input) => {
      if (input === '/assets/resources/trash') return jsonResponse(200, { result: trashResult })
      if (input === '/assets/resources/restore') return jsonResponse(200, { result: restoreResult })
      return jsonResponse(200, { result: purgeResult })
    })
    const adapter = makeAdapter(fetchImpl)

    await expect(adapter.trash(['r1', 'r2', 'r3', 'r4'])).resolves.toEqual(trashResult)
    await expect(adapter.restore(['r1', 'r2', 'r4'])).resolves.toEqual(restoreResult)
    await expect(adapter.purge(['r1', 'r2', 'r3', 'r4'])).resolves.toEqual(purgeResult)

    expect(calls[0]?.init.method).toBe('POST')
    expect(calls[0]?.input).toBe('/assets/resources/trash')
    expect(calls[0]?.init.body).toBe(JSON.stringify({ resource_ids: ['r1', 'r2', 'r3', 'r4'] }))
    expect(calls[1]?.init.method).toBe('POST')
    expect(calls[1]?.input).toBe('/assets/resources/restore')
    // purge 用 DELETE（配额守卫显式豁免通道），仍带 JSON body。
    expect(calls[2]?.init.method).toBe('DELETE')
    expect(calls[2]?.input).toBe('/assets/resources/purge')
    expect(calls[2]?.init.body).toBe(JSON.stringify({ resource_ids: ['r1', 'r2', 'r3', 'r4'] }))
  })

  test('listFolders 编码 parent_id / root / keyword / sort / 分页并直接解包', async () => {
    const folder = {
      id: 'f1',
      owner_user_id: 'u1',
      parent_id: '',
      name: 'Reference',
      created_at: '2026-12-20T00:00:00Z',
    }
    const page = { items: [folder], total: 1, page: 1, page_size: 50 }
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, page))
    const adapter = makeAdapter(fetchImpl)

    const got = await adapter.listFolders({
      parent_id: 'f0',
      root: false,
      keyword: 'ref',
      sort: 'name_asc',
      page: 1,
      page_size: 50,
    })
    expect(got).toEqual(page)
    expect(calls[0]?.input).toBe(
      '/assets/catalog/folders?parent_id=f0&root=false&keyword=ref&sort=name_asc&page=1&page_size=50',
    )

    await adapter.listFolders({ root: true })
    expect(calls[1]?.input).toBe('/assets/catalog/folders?root=true')
  })

  test('bindScope 201 解包 {scope}；unbindScope DELETE 以 query 传 scope 并接受 204', async () => {
    const scope = { Type: 'project', ID: 'p1' }
    const { fetchImpl, calls } = fakeFetch((input, init) =>
      init.method === 'DELETE' ? new Response(null, { status: 204 }) : jsonResponse(201, { scope }),
    )
    const adapter = makeAdapter(fetchImpl)

    await expect(adapter.bindScope('res 1', scope)).resolves.toEqual(scope)
    await expect(adapter.unbindScope('res 1', { Type: 'project', ID: 'p1' })).resolves.toBeUndefined()

    expect(calls[0]?.input).toBe('/assets/resources/res%201/scopes')
    expect(calls[0]?.init.method).toBe('POST')
    expect(calls[0]?.init.body).toBe(JSON.stringify({ scope_type: 'project', scope_id: 'p1' }))
    expect(calls[1]?.input).toBe('/assets/resources/res%201/scopes?scope_type=project&scope_id=p1')
    expect(calls[1]?.init.method).toBe('DELETE')
  })

  test('管理面 filter 的 scopes 映射到 project_id / canvas_id / 单一通用 scope；冲突组合抛 invalid', async () => {
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, { items: [], total: 0, page: 1, page_size: 20 }))
    const adapter = makeAdapter(fetchImpl)

    await adapter.listResources({
      scopes: [
        { Type: 'project', ID: 'p1' },
        { Type: 'canvas', ID: 'c1' },
        { Type: 'scene', ID: 's1' },
      ],
      state: 'trashed',
      sort: 'stored_bytes_desc',
      page: 1,
      page_size: 20,
    })
    expect(calls[0]?.input).toBe(
      '/assets/admin/resources?state=trashed&project_id=p1&canvas_id=c1&scope_type=scene&scope_id=s1&sort=stored_bytes_desc&page=1&page_size=20',
    )

    await expect(
      adapter.listResources({ scopes: [{ Type: 'project', ID: 'p1' }, { Type: 'project', ID: 'p2' }] }),
    ).rejects.toMatchObject({ kind: 'invalid', status: 400, code: 'assets.invalid_input' })
    await expect(
      adapter.listResources({ scopes: [{ Type: 'scene', ID: 's1' }, { Type: 'shot', ID: 'x1' }] }),
    ).rejects.toMatchObject({ kind: 'invalid', status: 400, code: 'assets.invalid_input' })
    await expect(
      adapter.listResources({ project_id: 'p1', scopes: [{ Type: 'project', ID: 'p2' }] }),
    ).rejects.toMatchObject({ kind: 'invalid', status: 400, code: 'assets.invalid_input' })
    // 直接字段与 scopes 相同值去重。
    await adapter.listResources({ project_id: 'p1', scopes: [{ Type: 'project', ID: 'p1' }] })
    expect(calls.at(-1)?.input).toBe('/assets/admin/resources?project_id=p1')
  })

  test('新路由错误分类：未认证 401 / 越权 403 / 无效输入 400 保留 code；trash 传输失败抛分类错误', async () => {
    const cases: Array<[number, string, AssetsErrorCode]> = [
      [400, 'assets.invalid_input', 'invalid'],
      [401, 'assets.unauthenticated', 'unauthenticated'],
      [403, 'assets.forbidden', 'forbidden'],
      [503, 'assets.unavailable', 'unavailable'],
    ]
    for (const [status, code, kind] of cases) {
      const { fetchImpl } = fakeFetch(() => jsonResponse(status, { code, message: 'm' }))
      const adapter = makeAdapter(fetchImpl)
      await expect(adapter.listOwnResources()).rejects.toMatchObject({ kind, status, code })
      await expect(adapter.trash(['r1'])).rejects.toMatchObject({ kind, status, code })
      await expect(adapter.listFolders()).rejects.toMatchObject({ kind, status, code })
      await expect(adapter.bindScope('r1', { Type: 'project', ID: 'p1' })).rejects.toMatchObject({
        kind,
        status,
        code,
      })
    }
  })

  test('管理面 storage probe 解包 {probe} 并保留 Reason', async () => {
    const probe = {
      ok: true,
      message: '',
      tested_at: '2026-12-20T00:00:00Z',
      digest: 'abc',
      bytes: 8,
      reason: 'ok',
    }
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, { probe }))
    const adapter = makeAdapter(fetchImpl)
    await expect(adapter.testPlatformStorage()).resolves.toEqual(probe)
    expect(calls[0]?.input).toBe('/assets/admin/storage/test')
    expect(calls[0]?.init.method).toBe('POST')
  })

  test('getSettings 解包 {settings}：config 为 null 保留 null；history 逐条映射', async () => {
    const view = {
      config: {
        provider: 'aliyun',
        enabled: true,
        bucket: 'bashart',
        endpoint: 'oss-cn.example.com',
        region: 'cn-hangzhou',
        path_prefix: 'media/',
        public_base_url: 'https://pub.example.com',
        cdn_base_url: 'https://cdn.example.com',
        s3_preset: '',
        path_style: false,
        credential_configured: true,
        location_id: 'loc-1',
        version: 3,
        created_at: '2026-12-21T00:00:00Z',
        tested_at: '',
        tested_digest: '',
      },
      history: [
        {
          version: 3,
          provider: 'aliyun',
          enabled: true,
          location_id: 'loc-1',
          created_at: '2026-12-21T00:00:00Z',
        },
        {
          version: 2,
          provider: 'tencent',
          enabled: false,
          location_id: 'loc-2',
          created_at: '2026-12-20T00:00:00Z',
        },
      ],
      allow_user_s3: true,
    }
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, { settings: view }))
    const adapter = makeAdapter(fetchImpl)

    const got = await adapter.getSettings()
    expect(got).toEqual(view)
    expect(calls[0]?.init.method).toBe('GET')
    expect(calls[0]?.input).toBe('/assets/settings/oss')

    const emptyFetch = fakeFetch(() => jsonResponse(200, { settings: { config: null, history: [] } }))
    const empty = await makeAdapter(emptyFetch.fetchImpl).getSettings()
    expect(empty.config).toBeNull()
    expect(empty.history).toEqual([])
  })

  test('saveSettings 以 snake_case 草稿 PUT，回投保存后的 Config', async () => {
    const req = {
      provider: 's3',
      enabled: true,
      bucket: 'r2-bucket',
      endpoint: 'https://r2.example.com',
      region: '',
      path_prefix: 'assets/',
      public_base_url: '',
      cdn_base_url: '',
      s3_preset: 'r2',
      path_style: true,
      access_key_id: 'ak-id',
      secret_access_key: 'ak-secret',
      session_token: '',
    }
    const stored = {
      provider: 's3',
      enabled: true,
      bucket: 'r2-bucket',
      endpoint: 'https://r2.example.com',
      region: '',
      path_prefix: 'assets/',
      public_base_url: '',
      cdn_base_url: '',
      s3_preset: 'r2',
      path_style: true,
      credential_configured: true,
      location_id: 'loc-9',
      version: 4,
      created_at: '2026-12-22T00:00:00Z',
      tested_at: '',
      tested_digest: '',
    }
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, { settings: stored }))
    const adapter = makeAdapter(fetchImpl)

    const got = await adapter.saveSettings(req)
    expect(got).toEqual(stored)
    expect(calls[0]?.init.method).toBe('PUT')
    expect(calls[0]?.input).toBe('/assets/settings/oss')
    expect(calls[0]?.init.body).toBe(JSON.stringify(req))
  })

  test('testConnection 对已保存配置自检 POST 到 /test，解包 {probe} 并保留 Reason', async () => {
    const probe = {
      ok: true,
      message: '',
      reason: 'ok',
      tested_at: '2026-12-22T01:00:00Z',
      digest: '',
    }
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, { probe }))
    const adapter = makeAdapter(fetchImpl)

    const got = await adapter.testConnection()
    expect(got).toEqual(probe)
    expect(calls[0]?.init.method).toBe('POST')
    expect(calls[0]?.input).toBe('/assets/settings/oss/test')
  })
})

const POLICY_WIRE = {
  transfer_timeout_seconds: 120,
  access_url_ttl_seconds: 14_400,
  provider_access_url_ttl_seconds: 14_400,
  non_seekable_buffer_mb: 64,
  error_body_kb: 1,
  recycle_bin_retention_days: 30,
}

const POLICY = {
  transferTimeoutSeconds: 120,
  accessUrlTtlSeconds: 14_400,
  providerAccessUrlTtlSeconds: 14_400,
  nonSeekableBufferMb: 64,
  errorBodyKb: 1,
  recycleBinRetentionDays: 30,
}

describe('assets.policy 管理员策略轴', () => {
  test('getPolicy 调 GET /assets/admin/policy 并把 {policy, revision} 投影为 camelCase 快照', async () => {
    const signal = new AbortController().signal
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, { policy: POLICY_WIRE, revision: 3 }))
    const adapter = makeAdapter(fetchImpl, '/api')

    const snapshot = await adapter.getPolicy(signal)
    expect(snapshot).toEqual({ policy: POLICY, revision: 3 })
    expect(calls[0]?.input).toBe('/api/assets/admin/policy')
    expect(calls[0]?.init.method).toBe('GET')
    expect(calls[0]?.init.credentials).toBe('include')
    expect(calls[0]?.init.signal).toBe(signal)
  })

  test('getPolicy 把缺失（omitempty）/ null 的可空叶子回收站保留期归一为 null', async () => {
    const absent = fakeFetch(() =>
      jsonResponse(200, {
        policy: {
          transfer_timeout_seconds: 120,
          access_url_ttl_seconds: 14_400,
          provider_access_url_ttl_seconds: 14_400,
          non_seekable_buffer_mb: 64,
          error_body_kb: 1,
        },
        revision: 0,
      }),
    )
    expect((await makeAdapter(absent.fetchImpl).getPolicy()).policy.recycleBinRetentionDays).toBeNull()

    const explicitNull = fakeFetch(() =>
      jsonResponse(200, { policy: { ...POLICY_WIRE, recycle_bin_retention_days: null }, revision: 1 }),
    )
    expect(
      (await makeAdapter(explicitNull.fetchImpl).getPolicy()).policy.recycleBinRetentionDays,
    ).toBeNull()

    const explicitZero = fakeFetch(() =>
      jsonResponse(200, { policy: { ...POLICY_WIRE, recycle_bin_retention_days: 0 }, revision: 1 }),
    )
    expect(
      (await makeAdapter(explicitZero.fetchImpl).getPolicy()).policy.recycleBinRetentionDays,
    ).toBe(0)
  })

  test('savePolicy 用 PUT 下发 snake_case 文档 + expected_revision；留空叶子以 null 下发，显式 0 原样保留', async () => {
    const { fetchImpl, calls } = fakeFetch(() =>
      jsonResponse(200, { policy: { ...POLICY_WIRE, recycle_bin_retention_days: 0 }, revision: 4 }),
    )
    const adapter = makeAdapter(fetchImpl)

    const snapshot = await adapter.savePolicy(
      { ...POLICY, transferTimeoutSeconds: 300, recycleBinRetentionDays: null },
      3,
    )
    expect(calls[0]?.input).toBe('/assets/admin/policy')
    expect(calls[0]?.init.method).toBe('PUT')
    expect(calls[0]?.init.headers).toEqual({ 'Content-Type': 'application/json' })
    expect(JSON.parse(String(calls[0]?.init.body))).toEqual({
      policy: { ...POLICY_WIRE, transfer_timeout_seconds: 300, recycle_bin_retention_days: null },
      expected_revision: 3,
    })
    expect(snapshot.revision).toBe(4)
    expect(snapshot.policy.recycleBinRetentionDays).toBe(0)

    await adapter.savePolicy({ ...POLICY, recycleBinRetentionDays: 0 }, 4)
    expect(JSON.parse(String(calls[1]?.init.body))).toEqual({
      policy: { ...POLICY_WIRE, recycle_bin_retention_days: 0 },
      expected_revision: 4,
    })
  })

  test('resetPolicy 用 POST /assets/admin/policy/reset 携带 expected_revision', async () => {
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, { policy: POLICY_WIRE, revision: 5 }))
    const adapter = makeAdapter(fetchImpl)

    const snapshot = await adapter.resetPolicy(4)
    expect(calls[0]?.input).toBe('/assets/admin/policy/reset')
    expect(calls[0]?.init.method).toBe('POST')
    expect(JSON.parse(String(calls[0]?.init.body))).toEqual({ expected_revision: 4 })
    expect(snapshot.revision).toBe(5)
  })

  test('策略面错误分类：invalid_policy → invalid、revision_conflict → conflict、unavailable / forbidden 如实保留', async () => {
    const cases: Array<[string, number, string]> = [
      ['assets.invalid_policy', 400, 'invalid'],
      ['assets.revision_conflict', 409, 'conflict'],
      ['assets.unavailable', 503, 'unavailable'],
      ['assets.forbidden', 403, 'forbidden'],
    ]
    for (const [code, status, kind] of cases) {
      const { fetchImpl } = fakeFetch(() => jsonResponse(status, { code, message: code }))
      const adapter = makeAdapter(fetchImpl)
      await expect(adapter.getPolicy()).rejects.toMatchObject({ kind, status, code })
    }
  })

  test('getPolicy 忽略未知 wire 键；缺失标量叶子与旧字面量行为一致（投影键齐全、缺省叶子为 undefined）', async () => {
    const { fetchImpl } = fakeFetch(() =>
      jsonResponse(200, {
        policy: {
          transfer_timeout_seconds: 120,
          access_url_ttl_seconds: 14_400,
          provider_access_url_ttl_seconds: 14_400,
          error_body_kb: 1,
          unknown_future_field: 999,
        },
        revision: 0,
      }),
    )
    const snapshot = await makeAdapter(fetchImpl).getPolicy()

    expect(Object.keys(snapshot.policy).sort()).toEqual(
      ASSETS_POLICY_FIELDS.map((field) => field.key).sort(),
    )
    expect((snapshot.policy as unknown as Record<string, unknown>).unknownFutureField).toBeUndefined()
    // 未下发的非空标量叶子：旧手写字面量投影为 undefined，派生映射保持等价。
    expect(snapshot.policy.nonSeekableBufferMb).toBeUndefined()
    // 可空叶子缺省仍归一为 null。
    expect(snapshot.policy.recycleBinRetentionDays).toBeNull()
  })

  test('savePolicy 下发的 wire 键集合与声明 `ASSETS_POLICY_FIELDS` 一致，不另写字段清单', async () => {
    const { fetchImpl, calls } = fakeFetch(() =>
      jsonResponse(200, { policy: POLICY_WIRE, revision: 7 }),
    )
    const adapter = makeAdapter(fetchImpl)

    await adapter.savePolicy(POLICY, 6)

    const body = JSON.parse(String(calls[0]?.init.body))
    expect(Object.keys(body.policy).sort()).toEqual(
      ASSETS_POLICY_FIELDS.map((field) => field.wireKey).sort(),
    )
    expect(body.policy).toEqual(POLICY_WIRE)
  })
})
