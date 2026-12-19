import { describe, expect, test } from 'bun:test'
import type { FetchLike } from '@/foundation/http'
import { createLogicalModelAdapter } from './adapter'
import type { AdminModelDTO } from './contracts'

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

describe('capabilities/logicalmodel adapter', () => {
  test('listModels 读取后台模型投影并保留 wire 字段', async () => {
    const model: AdminModelDTO = {
      id: 'lm1',
      code: 'hero-video',
      name: 'Hero Video',
      capability: 'video',
      enabled: true,
      revision_sequence: 3,
      updated_at: '2026-12-14T12:00:00Z',
    }
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, [model]))
    const adapter = createLogicalModelAdapter({ fetchImpl })

    const got = await adapter.listModels()
    expect(got).toEqual([model])
    expect(calls[0]?.init.method).toBe('GET')
    expect(calls[0]?.init.credentials).toBe('include')
    expect(calls[0]?.input).toBe('/admin/logical-models')
  })
})
