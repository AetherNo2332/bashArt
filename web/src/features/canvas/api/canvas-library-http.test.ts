import { describe, expect, test } from 'bun:test'
import { HttpError } from '@/services/api/http'
import { createCanvasHttpLibraryPorts } from './canvas-library-http'

function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'content-type': 'application/json' },
  })
}

function failingPorts(status: number) {
  const fetchImpl = (async () => jsonResponse({ code: 'canvas.error', message: 'failed' }, status)) as unknown as typeof fetch
  return createCanvasHttpLibraryPorts({ baseUrl: '/api', accountScope: 'u1', fetchImpl })
}

describe('canvas 目录 HTTP 适配器', () => {
  test.each([
    [401, 'unauthenticated'],
    [403, 'forbidden'],
    [400, 'invalid'],
    [422, 'invalid'],
    [404, 'not_found'],
    [409, 'conflict'],
    [503, 'unavailable'],
    [500, 'unknown'],
  ] as const)('写命令把 HTTP %i 映射为 %s，不吞进 unknown', async (status, reason) => {
    const ports = failingPorts(status)
    await expect(ports.command.create('画布')).resolves.toEqual({ ok: false, reason })
    await expect(ports.command.rename('c1', '新标题')).resolves.toEqual({ ok: false, reason })
    await expect(ports.command.remove('c1')).resolves.toEqual({ ok: false, reason })
  })

  test('list 成功映射摘要并保留真实 accountScope', async () => {
    const fetchImpl = (async () =>
      jsonResponse({
        data: {
          items: [
            {
              id: 'c1',
              title: '真实画布',
              nodeCount: 3,
              createdAt: '2026-12-20T00:00:00Z',
              updatedAt: '2026-12-20T01:00:00Z',
              projectId: 'p1',
            },
          ],
        },
      })) as unknown as typeof fetch
    const ports = createCanvasHttpLibraryPorts({ baseUrl: '/api', accountScope: 'u42', fetchImpl })
    expect(ports.accountScope).toBe('u42')
    await expect(ports.read.list()).resolves.toEqual([
      {
        id: 'c1',
        title: '真实画布',
        nodeCount: 3,
        createdAt: '2026-12-20T00:00:00Z',
        updatedAt: '2026-12-20T01:00:00Z',
        projectId: 'p1',
      },
    ])
  })

  test('list 的 401/403 保留为带状态码的 HttpError，不被伪装成空列表或成功', async () => {
    for (const status of [401, 403]) {
      let caught: unknown
      try {
        await failingPorts(status).read.list()
      } catch (error) {
        caught = error
      }
      expect(caught).toBeInstanceOf(HttpError)
      expect((caught as HttpError).status).toBe(status)
    }
  })
})
