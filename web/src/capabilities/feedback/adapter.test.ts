import { describe, expect, test } from 'bun:test'
import type { FetchLike } from '@/foundation/http'
import { createFeedbackAdapter, type FeedbackAdapter } from './adapter'
import type { FeedbackError, FeedbackErrorCode } from './contracts'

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

function makeAdapter(fetchImpl: FetchLike, baseUrl?: string): FeedbackAdapter {
  return createFeedbackAdapter(baseUrl !== undefined ? { baseUrl, fetchImpl } : { fetchImpl })
}

const FEEDBACK_WIRE = {
  id: 'fb/1',
  user_id: 'u-1',
  category: 'bug',
  title: 'Crash on export',
  content: 'Steps to reproduce...',
  status: 'open' as const,
  admin_reply: 'Investigating',
  replied_by: 'admin-1',
  replied_at: '2026-12-22T01:00:00Z',
  archived_at: null,
  revision: 3,
  created_at: '2026-12-22T00:00:00Z',
  updated_at: '2026-12-22T01:00:00Z',
}

describe('capabilities/feedback adapter', () => {
  test('用户接口：createFeedback 与 listMyFeedbacks 对齐后端 wire 形状', async () => {
    const { fetchImpl, calls } = fakeFetch((input) => {
      if (input === '/api/feedbacks') return jsonResponse(201, FEEDBACK_WIRE)
      return jsonResponse(200, { items: [FEEDBACK_WIRE], total: 1, page: 1, page_size: 20 })
    })
    const adapter = makeAdapter(fetchImpl)

    const created = await adapter.createFeedback({
      category: 'bug',
      title: 'Crash on export',
      content: 'Steps to reproduce...',
    })
    expect(created).toEqual({
      id: 'fb/1',
      userId: 'u-1',
      category: 'bug',
      title: 'Crash on export',
      content: 'Steps to reproduce...',
      status: 'open',
      adminReply: 'Investigating',
      repliedBy: 'admin-1',
      repliedAt: '2026-12-22T01:00:00Z',
      archivedAt: null,
      revision: 3,
      createdAt: '2026-12-22T00:00:00Z',
      updatedAt: '2026-12-22T01:00:00Z',
    })
    expect(calls[0]?.input).toBe('/api/feedbacks')
    expect(calls[0]?.init.method).toBe('POST')
    expect(calls[0]?.init.credentials).toBe('include')
    expect(JSON.parse(String(calls[0]?.init.body))).toEqual({
      category: 'bug',
      title: 'Crash on export',
      content: 'Steps to reproduce...',
    })

    const mine = await adapter.listMyFeedbacks({ page: 1, pageSize: 20, status: 'open' })
    expect(mine.items).toHaveLength(1)
    expect(mine.total).toBe(1)
    expect(calls[1]?.input).toBe('/api/feedbacks/mine?page=1&page_size=20&status=open')
    expect(calls[1]?.init.method).toBe('GET')
    expect(calls[1]?.init.credentials).toBe('include')
  })

  test('管理面接口：列表/详情/CAS 更新/归档/删除覆盖请求形状与 ID 编码', async () => {
    const { fetchImpl, calls } = fakeFetch((_input, init) => {
      if (init.method === 'DELETE') return jsonResponse(200, { deleted: true })
      if (_input.startsWith('/api/admin/feedbacks?')) {
        return jsonResponse(200, { items: [FEEDBACK_WIRE], total: 1, page: 2, page_size: 10 })
      }
      if (_input.endsWith('/archive')) {
        return jsonResponse(200, {
          ...FEEDBACK_WIRE,
          status: 'archived',
          archived_at: '2026-12-22T02:00:00Z',
          revision: 5,
        })
      }
      if (init.method === 'PATCH') {
        return jsonResponse(200, {
          ...FEEDBACK_WIRE,
          status: 'resolved',
          admin_reply: 'Fixed',
          revision: 4,
        })
      }
      return jsonResponse(200, FEEDBACK_WIRE)
    })
    const adapter = makeAdapter(fetchImpl)

    const page = await adapter.listAdminFeedbacks({
      page: 2,
      pageSize: 10,
      status: 'open',
      category: 'bug',
      userId: 'u-1',
      keyword: 'crash',
    })
    expect(page.total).toBe(1)
    expect(calls[0]?.input).toBe(
      '/api/admin/feedbacks?page=2&page_size=10&status=open&category=bug&user_id=u-1&keyword=crash',
    )

    const detail = await adapter.getFeedback('fb/1')
    expect(detail.id).toBe('fb/1')
    expect(calls[1]?.input).toBe('/api/admin/feedbacks/fb%2F1')

    const updated = await adapter.updateFeedback(
      'fb/1',
      { status: 'resolved', adminReply: 'Fixed' },
      3,
    )
    expect(updated.revision).toBe(4)
    expect(updated.adminReply).toBe('Fixed')
    expect(calls[2]?.input).toBe('/api/admin/feedbacks/fb%2F1')
    expect(calls[2]?.init.method).toBe('PATCH')
    expect(JSON.parse(String(calls[2]?.init.body))).toEqual({
      status: 'resolved',
      admin_reply: 'Fixed',
      expected_revision: 3,
    })

    const archived = await adapter.archiveFeedback('fb/1', 4)
    expect(archived.status).toBe('archived')
    expect(archived.archivedAt).toBe('2026-12-22T02:00:00Z')
    expect(archived.revision).toBe(5)
    expect(calls[3]?.input).toBe('/api/admin/feedbacks/fb%2F1/archive')
    expect(calls[3]?.init.method).toBe('POST')
    expect(JSON.parse(String(calls[3]?.init.body))).toEqual({ expected_revision: 4 })

    await adapter.deleteFeedback('fb/1')
    expect(calls[4]?.input).toBe('/api/admin/feedbacks/fb%2F1')
    expect(calls[4]?.init.method).toBe('DELETE')
  })

  test('CAS 409 冲突与鉴权/校验/不可用错误分类准确', async () => {
    const cases: Array<[number, string, FeedbackErrorCode]> = [
      [409, 'feedback.conflict', 'conflict'],
      [409, '', 'conflict'],
      [401, 'feedback.unauthenticated', 'unauthenticated'],
      [403, 'feedback.forbidden', 'forbidden'],
      [404, 'feedback.not_found', 'not_found'],
      [400, 'feedback.invalid', 'invalid'],
      [400, 'feedback.revision', 'invalid'],
      [503, 'feedback.unavailable', 'unavailable'],
    ]
    for (const [status, code, kind] of cases) {
      const { fetchImpl } = fakeFetch(() => jsonResponse(status, { code, message: 'boom' }))
      const adapter = makeAdapter(fetchImpl)
      await expect(adapter.updateFeedback('fb-1', { status: 'resolved' }, 1)).rejects.toMatchObject({
        kind,
        status,
        code,
      } satisfies Partial<FeedbackError>)
    }
  })

  test('AbortSignal 透传；aborted 与 network 错误归一', async () => {
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, FEEDBACK_WIRE))
    const adapter = makeAdapter(fetchImpl, '/custom')
    const controller = new AbortController()
    await adapter.getFeedback('fb-1', controller.signal)
    expect(calls[0]?.input).toBe('/custom/admin/feedbacks/fb-1')
    expect(calls[0]?.init.signal).toBe(controller.signal)

    const abortErr = new Error('aborted')
    abortErr.name = 'AbortError'
    const abortAdapter = makeAdapter((async () => {
      throw abortErr
    }) as unknown as FetchLike)
    await expect(abortAdapter.listMyFeedbacks(undefined, controller.signal)).rejects.toMatchObject({
      kind: 'aborted',
      status: 0,
    })

    const netAdapter = makeAdapter((async () => {
      throw new Error('reset')
    }) as unknown as FetchLike)
    await expect(netAdapter.createFeedback({ category: 'other', title: 't', content: 'c' })).rejects.toMatchObject({
      kind: 'network',
      status: 0,
      message: 'reset',
    })
  })
})
