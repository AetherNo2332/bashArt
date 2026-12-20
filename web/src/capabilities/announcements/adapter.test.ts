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
          revision: 1,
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
          revision: 1,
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
      [409, 'announcements.conflict', 'conflict'],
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

  test('公告写链路：创建 POST、更新 PATCH、关闭 POST，body 原样下发并返回 wire DTO', async () => {
    const announcement = {
      id: 'a1',
      title: '公告',
      content: '正文',
      image_resource_id: '',
      level: 'warning',
      pinned: true,
      status: 'active',
      created_by: 'admin',
      revision: 2,
      published_at: '2026-12-19T00:00:00Z',
      closed_at: null,
      created_at: '2026-12-19T00:00:00Z',
      updated_at: '2026-12-19T00:00:00Z',
    }
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, announcement))
    const adapter = makeAdapter(fetchImpl)

    const input = {
      title: '公告',
      content: '正文',
      image_resource_id: '',
      level: 'warning',
      pinned: true,
    }
    const created = await adapter.createAnnouncement(input)
    expect(created).toEqual(announcement)
    expect(calls[0]?.init.method).toBe('POST')
    expect(calls[0]?.input).toBe('/admin/announcements')
    expect(calls[0]?.init.body).toBe(JSON.stringify(input))
    expect(calls[0]?.init.credentials).toBe('include')

    await adapter.updateAnnouncement('a1', input, 2)
    expect(calls[1]?.init.method).toBe('PATCH')
    expect(calls[1]?.input).toBe('/admin/announcements/a1')
    expect(JSON.parse(String(calls[1]?.init.body))).toEqual({ ...input, expected_revision: 2 })

    await adapter.closeAnnouncement('a1', 2)
    expect(calls[2]?.init.method).toBe('POST')
    expect(calls[2]?.input).toBe('/admin/announcements/a1/close')
    expect(JSON.parse(String(calls[2]?.init.body))).toEqual({ expected_revision: 2 })
  })

  test('横幅写链路：新建 POST、更新 PUT、删除 DELETE', async () => {
    const banner = {
      id: 'b1',
      title: '横幅',
      title_runs: [{ text: '横幅', font_size: 0, font_weight: '', font_family: '', color: '' }],
      notice_type: 'activity',
      link: 'https://example.com',
      status: 'active',
      sort_order: 2,
      starts_at: null,
      ends_at: null,
      created_by: 'admin',
      revision: 2,
      created_at: '2026-12-19T00:00:00Z',
      updated_at: '2026-12-19T00:00:00Z',
    }
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, banner))
    const adapter = makeAdapter(fetchImpl)

    const input = {
      title: '横幅',
      title_runs: [{ text: '横幅', font_size: 0, font_weight: '', font_family: '', color: '' }],
      notice_type: 'activity',
      link: 'https://example.com',
      status: 'active',
      sort_order: 2,
      starts_at: null,
      ends_at: null,
    }
    const created = await adapter.createBanner(input)
    expect(created).toEqual(banner)
    expect(calls[0]?.init.method).toBe('POST')
    expect(calls[0]?.input).toBe('/admin/banner-announcements')

    await adapter.updateBanner('b1', input, 2)
    expect(calls[1]?.init.method).toBe('PUT')
    expect(calls[1]?.input).toBe('/admin/banner-announcements/b1')
    expect(JSON.parse(String(calls[1]?.init.body))).toEqual({ ...input, expected_revision: 2 })

    await adapter.deleteBanner('b1')
    expect(calls[2]?.init.method).toBe('DELETE')
    expect(calls[2]?.input).toBe('/admin/banner-announcements/b1')
  })

  test('写链路 403 分类为 forbidden，保留 status 与原始 code', async () => {
    const { fetchImpl } = fakeFetch(() => jsonResponse(403, { code: 'announcements.forbidden', message: 'm' }))
    const adapter = makeAdapter(fetchImpl)
    await expect(
      adapter.createAnnouncement({ title: 't', content: 'c', image_resource_id: '', level: 'info', pinned: false }),
    ).rejects.toMatchObject({ kind: 'forbidden', status: 403, code: 'announcements.forbidden' })
  })

  test('写链路 409 / announcements.conflict 分类为 conflict', async () => {
    const { fetchImpl } = fakeFetch(() =>
      jsonResponse(409, { code: 'announcements.conflict', message: 'announcement revision is stale' }),
    )
    const adapter = makeAdapter(fetchImpl)
    await expect(
      adapter.updateAnnouncement(
        'a1',
        { title: 't', content: 'c', image_resource_id: '', level: 'info', pinned: false },
        1,
      ),
    ).rejects.toMatchObject({ kind: 'conflict', status: 409, code: 'announcements.conflict' })
    await expect(adapter.closeAnnouncement('a1', 1)).rejects.toMatchObject({
      kind: 'conflict',
      status: 409,
      code: 'announcements.conflict',
    })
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

describe('capabilities/announcements public read axis', () => {
  const feedItem = {
    id: 'a1',
    title: '公告一',
    content: '正文',
    image_resource_id: '',
    level: 'info',
    pinned: true,
    status: 'active',
    created_by: 'admin',
    revision: 1,
    published_at: '2026-12-18T00:00:00Z',
    created_at: '2026-12-18T00:00:00Z',
    updated_at: '2026-12-18T00:00:00Z',
    read_at: '2026-12-19T00:00:00Z',
  }
  const banner = {
    id: 'b1',
    title: '横幅',
    title_runs: [{ text: '横幅', font_size: 16, font_weight: 'normal', font_family: '', color: '' }],
    notice_type: 'activity',
    link: 'https://example.com/notice',
    status: 'active',
    sort_order: 1,
    starts_at: null,
    ends_at: null,
    created_by: 'admin',
    revision: 1,
    created_at: '2026-12-18T00:00:00Z',
    updated_at: '2026-12-18T00:00:00Z',
  }

  test('getFeed 读取登录用户 feed（GET /announcements），无 query，wire 原样返回', async () => {
    const { read_at: _readAt, ...unreadItem } = feedItem
    const wire = { items: [unreadItem], unread_count: 1 }
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, wire))
    const adapter = makeAdapter(fetchImpl, '/api')

    const got = await adapter.getFeed()
    expect(got).toEqual({ items: [unreadItem], unread_count: 1 })
    expect(calls[0]?.init.method).toBe('GET')
    expect(calls[0]?.init.credentials).toBe('include')
    expect(calls[0]?.init.body).toBeUndefined()
    expect(calls[0]?.input).toBe('/api/announcements')
  })

  test('markRead 以真实 body `{ announcement_ids }` POST /announcements/read 并返回回执', async () => {
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, { marked_read: true }))
    const adapter = makeAdapter(fetchImpl, '/api')

    const got = await adapter.markRead(['a1', 'a2'])
    expect(got).toEqual({ marked_read: true })
    expect(calls[0]?.init.method).toBe('POST')
    expect(calls[0]?.init.credentials).toBe('include')
    expect(calls[0]?.init.body).toBe(JSON.stringify({ announcement_ids: ['a1', 'a2'] }))
    expect(calls[0]?.input).toBe('/api/announcements/read')
  })

  test('listActiveBanners 读取公开横幅（GET /banner-announcements），不要求分页 query', async () => {
    const wire = { items: [banner] }
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, wire))
    const adapter = makeAdapter(fetchImpl, '/api')

    const got = await adapter.listActiveBanners()
    expect(got).toEqual(wire)
    expect(calls[0]?.init.method).toBe('GET')
    expect(calls[0]?.init.credentials).toBe('include')
    expect(calls[0]?.input).toBe('/api/banner-announcements')
  })

  test('公开读 401 分类为 unauthenticated，不吞成 unknown', async () => {
    const { fetchImpl } = fakeFetch(() =>
      jsonResponse(401, { code: 'announcements.unauthenticated', message: 'authentication is required' }),
    )
    const adapter = makeAdapter(fetchImpl)

    await expect(adapter.getFeed()).rejects.toMatchObject({
      kind: 'unauthenticated',
      status: 401,
      code: 'announcements.unauthenticated',
    })
    await expect(adapter.markRead(['a1'])).rejects.toMatchObject({
      kind: 'unauthenticated',
      status: 401,
      code: 'announcements.unauthenticated',
    })
  })

  test('公开读 403 / 405 / 503 / 非法 body 分别分类，保留 status 与 code', async () => {
    const cases: Array<[number, string, AnnouncementsErrorCode]> = [
      [403, 'announcements.forbidden', 'forbidden'],
      [405, 'announcements.method', 'method'],
      [503, 'announcements.unavailable', 'unavailable'],
      [400, 'announcements.body', 'invalid'],
      [404, 'announcements.not_found', 'not_found'],
    ]
    for (const [status, code, kind] of cases) {
      const { fetchImpl } = fakeFetch(() => jsonResponse(status, { code, message: 'm' }))
      const adapter = makeAdapter(fetchImpl)
      await expect(adapter.getFeed()).rejects.toMatchObject({
        kind,
        status,
        code,
      } satisfies Partial<AnnouncementsError>)
    }
  })

  test('公开读 AbortSignal 透传到三项请求', async () => {
    const { fetchImpl, calls } = fakeFetch((input) =>
      input.endsWith('/banner-announcements')
        ? jsonResponse(200, { items: [] })
        : input.endsWith('/announcements/read')
          ? jsonResponse(200, { marked_read: true })
          : jsonResponse(200, { items: [], unread_count: 0 }),
    )
    const adapter = makeAdapter(fetchImpl)
    const controller = new AbortController()

    await adapter.getFeed(controller.signal)
    await adapter.markRead(['a1'], controller.signal)
    await adapter.listActiveBanners(controller.signal)
    for (const call of calls) expect(call.init.signal).toBe(controller.signal)
  })

  test('网络异常归为 network，保留错误消息', async () => {
    const fetchImpl = (async () => {
      throw new Error('offline')
    }) as unknown as FetchLike
    const adapter = makeAdapter(fetchImpl)
    await expect(adapter.getFeed()).rejects.toMatchObject({ kind: 'network', status: 0, message: 'offline' })
  })
})
