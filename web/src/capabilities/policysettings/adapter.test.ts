import { describe, expect, test } from 'bun:test'
import type { FetchLike } from '@/foundation/http'
import { createPolicySettingsAdapter, type PolicySettingsAdapter } from './adapter'
import type { PolicySettingsError, PolicySettingsErrorCode } from './contracts'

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

function makeAdapter(fetchImpl: FetchLike, baseUrl = ''): PolicySettingsAdapter {
  return createPolicySettingsAdapter({ baseUrl, fetchImpl })
}

describe('capabilities/policysettings adapter', () => {
  test('get 读取一条设置，snake_case wire 映射为端口类型', async () => {
    const wire = {
      key: 'storage.system',
      value: { bucket: 'bashart', endpoint: 's3.example.com', cdn_base_url: 'https://cdn.example.com' },
      updated_by: 'admin',
      created_at: '2026-12-18T00:00:00Z',
      updated_at: '2026-12-18T01:00:00Z',
      revision: 3,
    }
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, wire))
    const adapter = makeAdapter(fetchImpl)

    const got = await adapter.get('storage.system')
    expect(got).toEqual({
      key: 'storage.system',
      value: wire.value,
      updatedBy: 'admin',
      createdAt: '2026-12-18T00:00:00Z',
      updatedAt: '2026-12-18T01:00:00Z',
      revision: 3,
    })
    expect(calls[0]?.init.method).toBe('GET')
    expect(calls[0]?.input).toBe('/admin/settings?key=storage.system')
  })

  test('get 404 / missing 归一为 null（未设置是数据，不是失败）', async () => {
    const missing = fakeFetch(() => jsonResponse(404, { code: 'policysettings.missing', message: 'm' }))
    const missingAdapter = makeAdapter(missing.fetchImpl)
    await expect(missingAdapter.get('storage.system')).resolves.toBeNull()

    const plain404 = fakeFetch(() => new Response(null, { status: 404 }))
    const plainAdapter = makeAdapter(plain404.fetchImpl)
    await expect(plainAdapter.get('storage.system')).resolves.toBeNull()
  })

  test('set 以原始 JSON 值 PUT，携带 expected_revision，返回新 revision', async () => {
    const value = { bucket: 'bashart', endpoint: 's3.example.com', cdn_base_url: '' }
    const { fetchImpl, calls } = fakeFetch(() =>
      jsonResponse(200, { status: 'stored', key: 'storage.system', revision: 4 }),
    )
    const adapter = makeAdapter(fetchImpl)

    const got = await adapter.set('storage.system', value, 3)
    expect(got).toEqual({ key: 'storage.system', revision: 4 })
    expect(calls[0]?.init.method).toBe('PUT')
    expect(calls[0]?.input).toBe('/admin/settings/storage.system?expected_revision=3')
    expect(calls[0]?.init.body).toBe(JSON.stringify(value))
  })

  test('set 不传 expectedRevision 时不带 query 参数', async () => {
    const { fetchImpl, calls } = fakeFetch(() =>
      jsonResponse(200, { status: 'stored', key: 'storage.system', revision: 1 }),
    )
    const adapter = makeAdapter(fetchImpl)

    await adapter.set('storage.system', { bucket: 'x' })
    expect(calls[0]?.input).toBe('/admin/settings/storage.system')
  })

  test('冲突 / 禁止 / 不可用分别分类，保留 status 与原始 code', async () => {
    const cases: Array<[number, string, PolicySettingsErrorCode]> = [
      [409, 'policysettings.conflict', 'conflict'],
      [403, 'policysettings.forbidden', 'forbidden'],
      [503, 'policysettings.unavailable', 'unavailable'],
      [400, 'policysettings.value', 'invalid'],
      [405, 'policysettings.method', 'method'],
    ]
    for (const [status, code, kind] of cases) {
      const { fetchImpl } = fakeFetch(() => jsonResponse(status, { code, message: 'm' }))
      const adapter = makeAdapter(fetchImpl)
      await expect(adapter.get('storage.system')).rejects.toMatchObject({
        kind,
        status,
        code,
      } satisfies Partial<PolicySettingsError>)
    }
  })

  test('welcomeEnabled 读取公开门禁；body 非 true 或请求失败均 fail-closed 返回 false', async () => {
    const enabledFetch = fakeFetch(() => jsonResponse(200, { welcome_enabled: true }))
    const enabledAdapter = makeAdapter(enabledFetch.fetchImpl)
    await expect(enabledAdapter.welcomeEnabled()).resolves.toBe(true)
    expect(enabledFetch.calls[0]?.input).toBe('/public/welcome')

    const disabledFetch = fakeFetch(() => jsonResponse(200, { welcome_enabled: false }))
    await expect(makeAdapter(disabledFetch.fetchImpl).welcomeEnabled()).resolves.toBe(false)

    const brokenFetch = fakeFetch(() => {
      throw new Error('network down')
    })
    await expect(makeAdapter(brokenFetch.fetchImpl).welcomeEnabled()).resolves.toBe(false)

    const failedFetch = fakeFetch(() => jsonResponse(503, { code: 'policysettings.unavailable', message: 'm' }))
    await expect(makeAdapter(failedFetch.fetchImpl).welcomeEnabled()).resolves.toBe(false)
  })

  test('AbortSignal 透传；credentials include；baseUrl 拼接端点', async () => {
    const { fetchImpl, calls } = fakeFetch(() =>
      jsonResponse(200, {
        key: 'k',
        value: null,
        updated_by: '',
        created_at: '',
        updated_at: '',
        revision: 1,
      }),
    )
    const adapter = makeAdapter(fetchImpl, '/api')
    const controller = new AbortController()

    await adapter.get('k', controller.signal)
    expect(calls[0]?.input).toBe('/api/admin/settings?key=k')
    expect(calls[0]?.init.signal).toBe(controller.signal)
    expect(calls[0]?.init.credentials).toBe('include')
  })

  test('drawingEngine 读取公开引擎轴；未知值 / 坏值 / 请求失败均 fail-closed 回退 excalidraw', async () => {
    const tldrawFetch = fakeFetch(() => jsonResponse(200, { default_engine: 'tldraw' }))
    const tldrawAdapter = makeAdapter(tldrawFetch.fetchImpl)
    await expect(tldrawAdapter.drawingEngine()).resolves.toBe('tldraw')
    expect(tldrawFetch.calls[0]?.input).toBe('/public/drawing-engine')

    const unknownFetch = fakeFetch(() => jsonResponse(200, { default_engine: 'figma' }))
    await expect(makeAdapter(unknownFetch.fetchImpl).drawingEngine()).resolves.toBe('excalidraw')

    const brokenFetch = fakeFetch(() => {
      throw new Error('network down')
    })
    await expect(makeAdapter(brokenFetch.fetchImpl).drawingEngine()).resolves.toBe('excalidraw')

    const failedFetch = fakeFetch(() => jsonResponse(503, { code: 'policysettings.unavailable', message: 'm' }))
    await expect(makeAdapter(failedFetch.fetchImpl).drawingEngine()).resolves.toBe('excalidraw')
  })
})
