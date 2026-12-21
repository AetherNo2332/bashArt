import { describe, expect, test } from 'bun:test'
import type { FetchLike } from '@/foundation/http'
import { createProtocolAdapter } from './adapter'
import type { ProtocolMetadataDTO } from './contracts'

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

const PROTOCOL: ProtocolMetadataDTO = {
  id: 'deepseek-chat',
  version: '1.0.0',
  name: 'DeepSeek Chat',
  vendor: 'deepseek',
  description: 'text chat protocol',
  categories: ['text'],
  scopes: ['admin.system-channel'],
  enabled: true,
}

const WITH_CAPABILITIES: ProtocolMetadataDTO = {
  ...PROTOCOL,
  capabilities: {
    ratios: { control: 'select', kind: 'ratio', values: ['16:9', '1:1'], default: '16:9' },
    maxOutputs: { control: 'number', kind: 'count', min: 1, max: 4, step: 1, default: 1 },
    parameters: {
      cfg: { control: 'number', kind: 'parameter', min: 0, max: 1, step: 0.1, default: 0.7 },
    },
  },
}

describe('capabilities/protocol adapter', () => {
  test('listProtocols decodes capabilities carried on a catalog row', async () => {
    const { fetchImpl } = fakeFetch(() => jsonResponse(200, [WITH_CAPABILITIES]))
    const adapter = createProtocolAdapter({ fetchImpl })

    const got = await adapter.listProtocols()

    expect(got).toEqual([WITH_CAPABILITIES])
    expect(got[0]?.capabilities?.ratios?.values).toEqual(['16:9', '1:1'])
    expect(got[0]?.capabilities?.parameters?.cfg?.kind).toBe('parameter')
  })

  test('listProtocols decodes the wire DTO array from GET /admin/protocols', async () => {
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, [PROTOCOL]))
    const adapter = createProtocolAdapter({ fetchImpl })

    const got = await adapter.listProtocols()

    expect(got).toEqual([PROTOCOL])
    expect(calls[0]?.init.method).toBe('GET')
    expect(calls[0]?.init.credentials).toBe('include')
    expect(calls[0]?.input).toBe('/admin/protocols')
  })

  test('listProtocols unwraps the { data } envelope and tolerates a null body', async () => {
    const wrapped = fakeFetch(() => jsonResponse(200, { data: [PROTOCOL] }))
    const adapterA = createProtocolAdapter({ fetchImpl: wrapped.fetchImpl })
    expect(await adapterA.listProtocols()).toEqual([PROTOCOL])

    const nulled = fakeFetch(() => jsonResponse(200, null))
    const adapterB = createProtocolAdapter({ fetchImpl: nulled.fetchImpl })
    expect(await adapterB.listProtocols()).toEqual([])
  })

  test('listProtocols appends surface and capability as query params', async () => {
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, []))
    const adapter = createProtocolAdapter({ fetchImpl })

    await adapter.listProtocols({ surface: 'admin.system-channel', capability: 'text' })

    expect(calls[0]?.input).toBe(
      '/admin/protocols?surface=admin.system-channel&capability=text',
    )
  })

  test('listProtocols omits empty query values and URL-encodes the rest', async () => {
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, []))
    const adapter = createProtocolAdapter({ fetchImpl })

    await adapter.listProtocols({ surface: '', capability: undefined })
    await adapter.listProtocols({ surface: 'a b', capability: 'text' })

    expect(calls[0]?.input).toBe('/admin/protocols')
    expect(calls[1]?.input).toBe('/admin/protocols?surface=a+b&capability=text')
  })

  test('listProtocols prefixes baseUrl onto the admin path', async () => {
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, []))
    const adapter = createProtocolAdapter({ baseUrl: '/api', fetchImpl })

    await adapter.listProtocols({ capability: 'image' })

    expect(calls[0]?.input).toBe('/api/admin/protocols?capability=image')
  })

  test('listProtocols classifies a 404 response as route', async () => {
    const { fetchImpl } = fakeFetch(() =>
      jsonResponse(404, { code: 'protocol.not_found', message: 'not found' }),
    )
    const adapter = createProtocolAdapter({ fetchImpl })

    const err = await adapter.listProtocols().catch((e) => e)
    expect(err.kind).toBe('route')
    expect(err.status).toBe(404)
    expect(err.code).toBe('protocol.not_found')
  })

  test('listProtocols classifies a 500 response as unknown with the status preserved', async () => {
    const { fetchImpl } = fakeFetch(() =>
      jsonResponse(500, { code: 'protocol.error', message: 'internal failure' }),
    )
    const adapter = createProtocolAdapter({ fetchImpl })

    const err = await adapter.listProtocols().catch((e) => e)
    expect(err.kind).toBe('unknown')
    expect(err.status).toBe(500)
    expect(err.code).toBe('protocol.error')
  })

  test('listProtocols classifies an aborted request as aborted', async () => {
    const { fetchImpl } = fakeFetch(() => {
      const err = new Error('aborted')
      err.name = 'AbortError'
      throw err
    })
    const adapter = createProtocolAdapter({ fetchImpl })

    const err = await adapter.listProtocols().catch((e) => e)
    expect(err.kind).toBe('aborted')
    expect(err.status).toBe(0)
  })
})
