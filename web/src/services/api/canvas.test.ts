import { describe, expect, test } from 'bun:test'
import { createCanvasHttpClient, WireProtocolError } from './canvas'
import { HttpError } from './http'

function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'content-type': 'application/json' },
  })
}

describe('canvas HTTP 客户端：目录 / 生命周期端点', () => {
  test('list / create / rename / remove 的路径、方法与形状', async () => {
    const calls: Array<{ url: string; method: string; body?: string }> = []
    const fetchImpl = (async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input)
      const method = init?.method ?? 'GET'
      calls.push({ url, method, ...(typeof init?.body === 'string' ? { body: init.body } : {}) })
      if (method === 'GET') {
        return jsonResponse({
          items: [
            {
              id: 'c1',
              title: '画布一',
              nodeCount: 2,
              createdAt: '2026-12-17T00:00:00Z',
              updatedAt: '2026-12-17T00:00:01Z',
            },
          ],
        })
      }
      if (method === 'POST') return jsonResponse({ canvasId: 'c-new', revision: 0 }, 201)
      if (method === 'PATCH') {
        return jsonResponse({
          id: 'c1',
          title: '改名',
          nodeCount: 2,
          createdAt: '2026-12-17T00:00:00Z',
          updatedAt: '2026-12-17T00:00:02Z',
        })
      }
      return new Response(null, { status: 204 })
    }) as unknown as typeof fetch
    const client = createCanvasHttpClient({ baseUrl: '/api', fetchImpl, headers: () => ({ 'x-session': 's' }) })

    const list = await client.list()
    expect(list.items[0]?.id).toBe('c1')

    const created = await client.create('我的画布')
    expect(created.canvasId).toBe('c-new')

    const renamed = await client.rename('c1', '改名')
    expect(renamed.title).toBe('改名')

    await client.remove('c1')

    expect(calls.map((call) => `${call.method} ${call.url}`)).toEqual([
      'GET /api/canvases',
      'POST /api/canvases',
      'PATCH /api/canvases/c1',
      'DELETE /api/canvases/c1',
    ])
    expect(JSON.parse(calls[1]?.body ?? '{}')).toEqual({ title: '我的画布' })
    expect(JSON.parse(calls[2]?.body ?? '{}')).toEqual({ title: '改名' })
  })

  test('错误信封保留机器可读 reason（如 entity_deleted / not_supported）', async () => {
    const fetchImpl = (async () =>
      jsonResponse(
        { code: 'canvas.entity_deleted', reason: 'entity_deleted', message: 'gone' },
        404,
      )) as unknown as typeof fetch
    const client = createCanvasHttpClient({ baseUrl: '/api', fetchImpl })
    let caught: unknown
    try {
      await client.read('gone')
    } catch (error) {
      caught = error
    }
    expect(caught).toBeInstanceOf(HttpError)
    expect((caught as HttpError).reason).toBe('entity_deleted')
  })

  test('形状不符抛 WireProtocolError', async () => {
    const fetchImpl = (async () => jsonResponse({ items: [{ id: 1 }] })) as unknown as typeof fetch
    const client = createCanvasHttpClient({ baseUrl: '/api', fetchImpl })
    let caught: unknown
    try {
      await client.list()
    } catch (error) {
      caught = error
    }
    expect(caught).toBeInstanceOf(WireProtocolError)
  })
})