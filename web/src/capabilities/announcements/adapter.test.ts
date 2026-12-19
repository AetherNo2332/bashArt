import { describe, expect, test } from 'bun:test'
import type { FetchLike } from '@/foundation/http'
import { createAnnouncementsAdapter, type AnnouncementsAdapter } from './adapter'
import type { AnnouncementsError, AnnouncementsErrorCode } from './contracts'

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

function makeAdapter(fetchImpl: FetchLike, baseUrl = ''): AnnouncementsAdapter {
  return createAnnouncementsAdapter({ baseUrl, fetchImpl })
}

describe('capabilities/announcements adapter', () => {
  test('listAnnouncements 分页读取，query 参数透传，wire 原样返回', async () => {
    const wire = {
      items: [
        {
          id: 'a1',
          title: '公告一',
          content: '正文',
          image_resource_id: '',
          level: 'info',
          pinned: true,
          status: 'active',
          created_by: 'admin',
          published_at: '2026-12-18T00:00:00Z',
          closed_at: null,
          created_at: '2026-12-18T00:00:00Z',
          updated_at: '2026-12-18T00:00:00Z',
        },
      ],
      total: 1,
      page: 1,
      page_size: 20,
    }
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, wire))
    const adapter = makeAdapter(fetchImpl)

    const got = await adapter.listAnnouncements({ page: 2, status: 'active' })
    expect(got).toEqual(wire)
    expect(calls[0]?.init.method).toBe('GET')
    expect(calls[0]?.init.credentials).toBe('include')
    expect(calls[0]?.input).toBe('/admin/announcements?page=2&status=active')
  })

  test('listBanners 分页读取常驻横幅', async () => {
    const wire = {
      items: [
        {
          id: 'b1',
          title: '横幅',
          title_runs: [{ text: '横幅', font_size: 16, font_weight: 'normal', font_family: '', color: '' }],
          notice_type: 'notice',
          link: '',
          status: 'active',
          sort_order: 0,
          starts_at: null,
          ends_at: null,
          created_by: 'admin',
          created_at: '2026-12-18T00:00:00Z',
          updated_at: '2026-12-18T00:00:00Z',
        },
      ],
      total: 1,
      page: 1,
      page_size: 20,
    }
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, wire))
    const adapter = makeAdapter(fetchImpl, '/api')

    const got = await adapter.listBanners()
    expect(got).toEqual(wire)
    expect(calls[0]?.input).toBe('/api/admin/banner-announcements')
  })

  test('403 / 401 / 503 分别分类，保留 status 与原始 code', async () => {
    const cases: Array<[number, string, AnnouncementsErrorCode]> = [
      [403, 'announcements.forbidden', 'forbidden'],
      [401, 'announcements.unauthenticated', 'unauthenticated'],
      [503, 'announcements.unavailable', 'unavailable'],
      [400, 'announcements.body', 'invalid'],
      [404, 'announcements.route', 'not_found'],
    ]
    for (const [status, code, kind] of cases) {
      const { fetchImpl } = fakeFetch(() => jsonResponse(status, { code, message: 'm' }))
      const adapter = makeAdapter(fetchImpl)
      await expect(adapter.listAnnouncements()).rejects.toMatchObject({
        kind,
        status,
        code,
      } satisfies Partial<AnnouncementsError>)
    }
  })

  test('AbortSignal 透传', async () => {
    const { fetchImpl, calls } = fakeFetch(() =>
      jsonResponse(200, { items: [], total: 0, page: 1, page_size: 20 }),
    )
    const adapter = makeAdapter(fetchImpl)
    const controller = new AbortController()

    await adapter.listBanners(undefined, controller.signal)
    expect(calls[0]?.init.signal).toBe(controller.signal)
  })
})
