import { describe, expect, test } from 'bun:test'
import type { FetchLike } from '@/foundation/http'
import { createFeedbackAdapter } from './adapter'
import type { FeedbackDTO, FeedbackError, FeedbackErrorCode } from './contracts'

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

const ROW: FeedbackDTO = {
  id: 'fb-1',
  user_id: 'u-1',
  title: '导出失败',
  content: '点击导出没有反应',
  kind: 'bug',
  status: 'pending',
  attachment_resource_ids: ['res-1', 'res-2'],
  created_at: '2026-12-23T00:00:00Z',
  updated_at: '2026-12-23T00:00:00Z',
}

describe('capabilities/feedback adapter', () => {
  test('pageFeedbacks 只下发非空筛选，分页参数原样透传', async () => {
    const wire = { items: [ROW], total: 1, page: 2, page_size: 20 }
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, wire))
    const adapter = createFeedbackAdapter({ baseUrl: '/api', fetchImpl })

    const got = await adapter.pageFeedbacks({
      page: 2,
      page_size: 20,
      status: 'pending',
      kind: 'bug',
      q: ' 导出 ',
    })
    expect(got).toEqual(wire)
    expect(calls[0]?.input).toBe('/api/admin/feedback?page=2&page_size=20&status=pending&kind=bug&q=%E5%AF%BC%E5%87%BA')
    expect(calls[0]?.init.method).toBe('GET')
    expect(calls[0]?.init.credentials).toBe('include')
  })

  test('pageFeedbacks 空筛选不下发 status / kind（后端空串即不过滤）', async () => {
    const { fetchImpl, calls } = fakeFetch(() =>
      jsonResponse(200, { items: [], total: 0, page: 1, page_size: 20 }),
    )
    const adapter = createFeedbackAdapter({ fetchImpl })

    await adapter.pageFeedbacks({ page: 1, page_size: 20, status: '', kind: '', q: '   ' })
    expect(calls[0]?.input).toBe('/admin/feedback?page=1&page_size=20')
  })

  test('handleFeedback 发 PATCH，body 为 status + admin_note (+ reply)，返回整行', async () => {
    const updated: FeedbackDTO = { ...ROW, status: 'resolved', admin_note: '已修复', reply: '下一版上线' }
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, updated))
    const adapter = createFeedbackAdapter({ fetchImpl })

    const got = await adapter.handleFeedback('fb-1', {
      status: 'resolved',
      admin_note: '已修复',
      reply: '下一版上线',
    })
    expect(got).toEqual(updated)
    expect(calls[0]?.input).toBe('/admin/feedback/fb-1')
    expect(calls[0]?.init.method).toBe('PATCH')
    expect(JSON.parse(String(calls[0]?.init.body))).toEqual({
      status: 'resolved',
      admin_note: '已修复',
      reply: '下一版上线',
    })
  })

  test('deleteFeedback 发 DELETE /admin/feedback/{id}，204 成功，404 分类', async () => {
    const okFetch = fakeFetch(() => new Response(null, { status: 204 }))
    await createFeedbackAdapter({ fetchImpl: okFetch.fetchImpl }).deleteFeedback('fb/1')
    expect(okFetch.calls[0]?.input).toBe('/admin/feedback/fb%2F1')
    expect(okFetch.calls[0]?.init.method).toBe('DELETE')

    const errFetch = fakeFetch(() => jsonResponse(404, { code: 'feedback.not_found', message: 'missing' }))
    await expect(
      createFeedbackAdapter({ fetchImpl: errFetch.fetchImpl }).deleteFeedback('fb-404'),
    ).rejects.toMatchObject({ kind: 'not_found', status: 404, code: 'feedback.not_found' } satisfies Partial<FeedbackError>)
  })

  test('未知状态 400 / 非管理员 403 / 不存在 404 / 库不可用 503 分别分类', async () => {
    const cases: Array<[number, string, FeedbackErrorCode]> = [
      [400, 'feedback.invalid', 'invalid'],
      [403, 'feedback.forbidden', 'forbidden'],
      [404, 'feedback.not_found', 'not_found'],
      [503, 'feedback.unavailable', 'unavailable'],
    ]
    for (const [status, code, kind] of cases) {
      const { fetchImpl } = fakeFetch(() => jsonResponse(status, { code, message: 'm' }))
      const adapter = createFeedbackAdapter({ fetchImpl })
      await expect(
        adapter.handleFeedback('fb-1', { status: 'resolved', admin_note: '' }),
      ).rejects.toMatchObject({ kind, status, code } satisfies Partial<FeedbackError>)
    }
  })
})
