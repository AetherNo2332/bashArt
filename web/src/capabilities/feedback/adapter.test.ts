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
  user_name: 'alice',
  user_email: 'alice@example.com',
  contact: 'alice@example.com',
  title: '导出失败',
  content: '点击导出没有反应',
  kind: 'bug',
  status: 'pending',
  attachment_resource_ids: ['res-1', 'res-2'],
  created_at: '2026-12-23T00:00:00Z',
  updated_at: '2026-12-23T00:00:00Z',
}

describe('capabilities/feedback adapter', () => {
  test('pageFeedbacks 只下发非空筛选，分页参数原样透传，关键字映射为 q', async () => {
    const wire = { items: [ROW], total: 1, page: 2, page_size: 20 }
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, wire))
    const adapter = createFeedbackAdapter({ baseUrl: '/api', fetchImpl })

    const got = await adapter.pageFeedbacks({
      page: 2,
      page_size: 20,
      status: 'pending',
      kind: 'bug',
      q: '导出',
    })
    expect(got).toEqual(wire)
    expect(calls[0]?.input).toBe('/api/admin/feedback?page=2&page_size=20&status=pending&kind=bug&q=%E5%AF%BC%E5%87%BA')
    expect(calls[0]?.init.method).toBe('GET')
    expect(calls[0]?.init.credentials).toBe('include')
  })

  test('pageFeedbacks 空筛选不下发 status / kind / q（后端空串即不过滤）', async () => {
    const { fetchImpl, calls } = fakeFetch(() =>
      jsonResponse(200, { items: [], total: 0, page: 1, page_size: 20 }),
    )
    const adapter = createFeedbackAdapter({ fetchImpl })

    await adapter.pageFeedbacks({ page: 1, page_size: 20, status: '', kind: '', q: '' })
    expect(calls[0]?.input).toBe('/admin/feedback?page=1&page_size=20')
  })

  test('pageFeedbacks 可选筛选键缺省不下发：只传分页参数时 URL 不含 status / kind / q', async () => {
    const { fetchImpl, calls } = fakeFetch(() =>
      jsonResponse(200, { items: [], total: 0, page: 1, page_size: 20 }),
    )
    const adapter = createFeedbackAdapter({ fetchImpl })

    await adapter.pageFeedbacks({ page: 1, page_size: 20 })
    expect(calls[0]?.input).toBe('/admin/feedback?page=1&page_size=20')
  })

  test('handleFeedback 发 PATCH，body 为 status + admin_note + reply，返回整行', async () => {
    const updated: FeedbackDTO = { ...ROW, status: 'resolved', admin_note: '已修复', reply: '已修复，请重试' }
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, updated))
    const adapter = createFeedbackAdapter({ fetchImpl })

    const got = await adapter.handleFeedback('fb-1', {
      status: 'resolved',
      admin_note: '已修复',
      reply: '已修复，请重试',
    })
    expect(got).toEqual(updated)
    expect(calls[0]?.input).toBe('/admin/feedback/fb-1')
    expect(calls[0]?.init.method).toBe('PATCH')
    expect(JSON.parse(String(calls[0]?.init.body))).toEqual({
      status: 'resolved',
      admin_note: '已修复',
      reply: '已修复，请重试',
    })
  })

  test('handleFeedback 传 reply: null 时 body 下发 JSON null（nil = 后端不改动既有回复）', async () => {
    const updated: FeedbackDTO = { ...ROW, status: 'processing', admin_note: '跟进中' }
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, updated))
    const adapter = createFeedbackAdapter({ fetchImpl })

    await adapter.handleFeedback('fb-1', {
      status: 'processing',
      admin_note: '跟进中',
      reply: null,
    })
    expect(calls[0]?.init.method).toBe('PATCH')
    expect(JSON.parse(String(calls[0]?.init.body))).toEqual({
      status: 'processing',
      admin_note: '跟进中',
      reply: null,
    })
  })

  test('deleteFeedback 发 DELETE，204 无 body 即成功', async () => {
    const { fetchImpl, calls } = fakeFetch(() =>
      new Response(null, { status: 204, headers: { 'Content-Type': 'application/json' } }),
    )
    const adapter = createFeedbackAdapter({ fetchImpl })

    await expect(adapter.deleteFeedback('fb-1')).resolves.toBeUndefined()
    expect(calls[0]?.input).toBe('/admin/feedback/fb-1')
    expect(calls[0]?.init.method).toBe('DELETE')
    expect(calls[0]?.init.credentials).toBe('include')
  })

  test('submitFeedback 发 POST /feedback，body 透传标题 / 类型 / 描述 / 联系方式 / 附件 id', async () => {
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(201, ROW))
    const adapter = createFeedbackAdapter({ baseUrl: '/api', fetchImpl })

    const got = await adapter.submitFeedback({
      title: '导出失败',
      content: '点击导出没有反应',
      kind: 'bug',
      contact: 'alice@example.com',
      attachment_resource_ids: ['res-1'],
    })
    expect(got.id).toBe('fb-1')
    expect(calls[0]?.input).toBe('/api/feedback')
    expect(calls[0]?.init.method).toBe('POST')
    expect(calls[0]?.init.credentials).toBe('include')
    expect(JSON.parse(String(calls[0]?.init.body))).toEqual({
      title: '导出失败',
      content: '点击导出没有反应',
      kind: 'bug',
      contact: 'alice@example.com',
      attachment_resource_ids: ['res-1'],
    })
  })

  test('myFeedbacks 分页读取本人反馈，分页参数原样透传', async () => {
    const wire = { items: [ROW], total: 1, page: 2, page_size: 20 }
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, wire))
    const adapter = createFeedbackAdapter({ baseUrl: '/api', fetchImpl })

    const got = await adapter.myFeedbacks({ page: 2, page_size: 20 })
    expect(got).toEqual(wire)
    expect(calls[0]?.input).toBe('/api/feedback?page=2&page_size=20')
    expect(calls[0]?.init.method).toBe('GET')
    expect(calls[0]?.init.credentials).toBe('include')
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
        adapter.handleFeedback('fb-1', { status: 'resolved', admin_note: '', reply: '' }),
      ).rejects.toMatchObject({ kind, status, code } satisfies Partial<FeedbackError>)
    }
  })
})
