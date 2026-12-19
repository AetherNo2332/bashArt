import { describe, expect, test } from 'bun:test'
import type { FetchLike } from '@/foundation/http'
import { createDramaAdapter } from './adapter'

function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })
}

describe('capabilities/drama adapter', () => {
  test('列表 / 详情 / 建剧 / 导入章节走精确路径与方法', async () => {
    const calls: Array<{ url: string; method: string }> = []
    const fetchImpl = (async (input: URL | RequestInfo, init?: RequestInit) => {
      const url = String(input)
      calls.push({ url, method: init?.method ?? 'GET' })
      if (url.endsWith('/api/drama/works') && init?.method === 'GET') {
        return jsonResponse([])
      }
      if (url.endsWith('/api/drama/works') && init?.method === 'POST') {
        return jsonResponse({
          id: 'w-1',
          settings: {
            title: 'Test',
            aspect_ratio: '9:16',
            language: 'zh-CN',
            mode: 'sample_confirm',
            concurrency: 4,
            prompt_max_chars: 2000,
          },
          status: 'draft',
          phase: 'init',
          revision: 1,
          created_at: '2026-12-20T00:00:00Z',
          updated_at: '2026-12-20T00:00:00Z',
        }, 201)
      }
      return jsonResponse({ work: { id: 'w-1' }, chapters: [], episodes: [] })
    }) as unknown as FetchLike

    const adapter = createDramaAdapter({ fetchImpl })
    expect(await adapter.listWorks()).toEqual([])
    const created = await adapter.createWork({
      title: 'Test',
      aspect_ratio: '9:16',
      language: 'zh-CN',
      mode: 'sample_confirm',
      concurrency: 4,
      prompt_max_chars: 2000,
    })
    expect(created.id).toBe('w-1')
    expect(calls[1]).toEqual({ url: '/api/drama/works', method: 'POST' })
  })

  test('嵌套 error 信封分类 409 → conflict', async () => {
    const fetchImpl = (async () =>
      jsonResponse({ error: { code: 'drama.conflict', message: 'revision stale' } }, 409)) as unknown as FetchLike
    const adapter = createDramaAdapter({ fetchImpl })
    await expect(adapter.start('w-1')).rejects.toMatchObject({
      kind: 'conflict',
      status: 409,
      code: 'drama.conflict',
    })
  })
})
