import { describe, expect, test } from 'bun:test'
import { createAnnouncementsAdapter } from '@/capabilities/announcements'
import type {
  AnnouncementsError,
  AnnouncementWriteInput,
  BannerWriteInput,
} from '@/capabilities/announcements'
import type { FetchLike } from '@/foundation/http'
import {
  createAnnouncementsBannerPort,
  createAnnouncementsFeedPort,
} from '../adapters/announcements-runtime'
import type { AnnouncementsFeedPort } from '@/features/announcements'

/**
 * app 适配层回归：能力包 wire DTO / 分类错误 → announcements 域端口模型。
 * 覆盖真实 HTTP 适配器（fake fetch）到域端口的完整链路，确认 401 不被吞成 unknown / unavailable。
 */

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

function announcementDTO(id: string, extra: Record<string, unknown> = {}) {
  return {
    id,
    title: `Title ${id}`,
    content: `Content ${id}`,
    level: 'info',
    pinned: false,
    status: 'active',
    created_by: 'admin',
    revision: 1,
    published_at: '2026-12-18T00:00:00Z',
    created_at: '2026-12-18T00:00:00Z',
    updated_at: '2026-12-18T00:00:00Z',
    ...extra,
  }
}

function bannerDTO(id: string, extra: Record<string, unknown> = {}) {
  return {
    id,
    title: `Banner ${id}`,
    title_runs: [{ text: `Banner ${id}`, font_size: 16, font_weight: 'normal', font_family: '', color: '' }],
    notice_type: 'activity',
    link: `https://example.com/${id}`,
    status: 'active',
    sort_order: 1,
    created_at: '2026-12-18T00:00:00Z',
    updated_at: '2026-12-18T00:00:00Z',
    ...extra,
  }
}

function classifiedError(kind: AnnouncementsError['kind'], status: number, code: string): AnnouncementsError {
  return { kind, status, code, message: 'classified' }
}

describe('announcements runtime public ports', () => {
  test('feed：wire item → 域模型（read_at 缺失 = 未读；保留顺序与未读数）', async () => {
    const { fetchImpl, calls } = fakeFetch(() =>
      jsonResponse(200, {
        items: [
          announcementDTO('a1', { pinned: true, level: 'warning' }),
          announcementDTO('a2', { read_at: '2026-12-19T01:02:03Z' }),
        ],
        unread_count: 1,
      }),
    )
    const port = createAnnouncementsFeedPort(createAnnouncementsAdapter({ baseUrl: '/api', fetchImpl }))
    const result = await port.loadFeed()
    expect(result).toEqual({
      status: 'ok',
      feed: {
        items: [
          {
            id: 'a1',
            title: 'Title a1',
            content: 'Content a1',
            level: 'warning',
            pinned: true,
            readAt: null,
            publishedAt: '2026-12-18T00:00:00Z',
          },
          {
            id: 'a2',
            title: 'Title a2',
            content: 'Content a2',
            level: 'info',
            pinned: false,
            readAt: '2026-12-19T01:02:03Z',
            publishedAt: '2026-12-18T00:00:00Z',
          },
        ],
        unreadCount: 1,
      },
    })
    expect(calls[0]?.input).toBe('/api/announcements')
    expect(calls[0]?.init.credentials).toBe('include')
  })

  test('feed 401（HTTP 分类链路）→ unauthenticated，不被吞成 unavailable/unknown', async () => {
    const { fetchImpl } = fakeFetch(() =>
      jsonResponse(401, {
        code: 'announcements.unauthenticated',
        message: 'authentication is required',
      }),
    )
    const port = createAnnouncementsFeedPort(createAnnouncementsAdapter({ baseUrl: '/api', fetchImpl }))
    await expect(port.loadFeed()).resolves.toEqual({ status: 'unauthenticated' })
  })

  test('feed 403 / 503 / 网络错误 → unavailable，不伪造空 feed', async () => {
    for (const [status, code] of [
      [403, 'announcements.forbidden'],
      [503, 'announcements.unavailable'],
    ] as const) {
      const { fetchImpl } = fakeFetch(() => jsonResponse(status, { code, message: 'm' }))
      const port = createAnnouncementsFeedPort(createAnnouncementsAdapter({ baseUrl: '/api', fetchImpl }))
      await expect(port.loadFeed()).resolves.toEqual({ status: 'unavailable' })
    }
    const throwing = (async () => {
      throw new Error('offline')
    }) as unknown as FetchLike
    const port = createAnnouncementsFeedPort(createAnnouncementsAdapter({ baseUrl: '/api', fetchImpl: throwing }))
    await expect(port.loadFeed()).resolves.toEqual({ status: 'unavailable' })
  })

  test('markRead：POST /announcements/read，真实 body `announcement_ids`，marked_read=true 才算 marked', async () => {
    const { fetchImpl, calls } = fakeFetch(() => jsonResponse(200, { marked_read: true }))
    const port = createAnnouncementsFeedPort(createAnnouncementsAdapter({ baseUrl: '/api', fetchImpl }))
    await expect(port.markRead(['a1', 'a2'])).resolves.toEqual({ status: 'marked' })
    expect(calls[0]?.input).toBe('/api/announcements/read')
    expect(calls[0]?.init.method).toBe('POST')
    expect(calls[0]?.init.credentials).toBe('include')
    expect(calls[0]?.init.body).toBe(JSON.stringify({ announcement_ids: ['a1', 'a2'] }))
  })

  test('markRead：marked_read=false / 403 → unavailable；401 → unauthenticated', async () => {
    const falseReceipt = fakeFetch(() => jsonResponse(200, { marked_read: false }))
    const falsePort = createAnnouncementsFeedPort(
      createAnnouncementsAdapter({ baseUrl: '/api', fetchImpl: falseReceipt.fetchImpl }),
    )
    await expect(falsePort.markRead(['a1'])).resolves.toEqual({ status: 'unavailable' })

    const forbidden = fakeFetch(() =>
      jsonResponse(403, { code: 'announcements.forbidden', message: 'm' }),
    )
    const forbiddenPort = createAnnouncementsFeedPort(
      createAnnouncementsAdapter({ baseUrl: '/api', fetchImpl: forbidden.fetchImpl }),
    )
    await expect(forbiddenPort.markRead(['a1'])).resolves.toEqual({ status: 'unavailable' })

    const unauthenticated = fakeFetch(() =>
      jsonResponse(401, { code: 'announcements.unauthenticated', message: 'm' }),
    )
    const unauthenticatedPort = createAnnouncementsFeedPort(
      createAnnouncementsAdapter({ baseUrl: '/api', fetchImpl: unauthenticated.fetchImpl }),
    )
    await expect(unauthenticatedPort.markRead(['a1'])).resolves.toEqual({ status: 'unauthenticated' })
  })

  test('分类错误对象（能力包直接抛出）也按 kind 翻译：unauthenticated → unauthenticated，其它 → unavailable', async () => {
    const source = (kind: AnnouncementsError['kind']): AnnouncementsFeedPort =>
      createAnnouncementsFeedPort({
        getFeed: async () => {
          throw classifiedError(kind, 401, 'announcements.unauthenticated')
        },
        markRead: async () => {
          throw classifiedError(kind, 403, 'announcements.forbidden')
        },
        listActiveBanners: async () => ({ items: [] }),
      })

    await expect(source('unauthenticated').loadFeed()).resolves.toEqual({ status: 'unauthenticated' })
    await expect(source('forbidden').loadFeed()).resolves.toEqual({ status: 'unavailable' })
    await expect(source('unauthenticated').markRead(['a1'])).resolves.toEqual({ status: 'unauthenticated' })
    await expect(source('forbidden').markRead(['a1'])).resolves.toEqual({ status: 'unavailable' })
  })

  test('banner：GET /banner-announcements 映射域模型；空/失败安静降级', async () => {
    const { fetchImpl, calls } = fakeFetch(() =>
      jsonResponse(200, {
        items: [
          bannerDTO('b1'),
          bannerDTO('b2', { link: '', notice_type: 'update' }),
        ],
      }),
    )
    const port = createAnnouncementsBannerPort(
      createAnnouncementsAdapter({ baseUrl: '/api', fetchImpl }),
    )
    await expect(port.loadActiveBanners()).resolves.toEqual({
      status: 'ok',
      banners: [
        {
          id: 'b1',
          title: 'Banner b1',
          titleRuns: [{ text: 'Banner b1', font_size: 16, font_weight: 'normal', font_family: '', color: '' }],
          link: 'https://example.com/b1',
          noticeType: 'activity',
          sortOrder: 1,
          startsAt: null,
          endsAt: null,
        },
        {
          id: 'b2',
          title: 'Banner b2',
          titleRuns: [{ text: 'Banner b2', font_size: 16, font_weight: 'normal', font_family: '', color: '' }],
          link: '',
          noticeType: 'update',
          sortOrder: 1,
          startsAt: null,
          endsAt: null,
        },
      ],
    })
    expect(calls[0]?.input).toBe('/api/banner-announcements')
    expect(calls[0]?.init.credentials).toBe('include')

    const empty = fakeFetch(() => jsonResponse(200, { items: [] }))
    const emptyPort = createAnnouncementsBannerPort(
      createAnnouncementsAdapter({ baseUrl: '/api', fetchImpl: empty.fetchImpl }),
    )
    await expect(emptyPort.loadActiveBanners()).resolves.toEqual({ status: 'ok', banners: [] })

    const failing = fakeFetch(() =>
      jsonResponse(503, { code: 'announcements.unavailable', message: 'm' }),
    )
    const failingPort = createAnnouncementsBannerPort(
      createAnnouncementsAdapter({ baseUrl: '/api', fetchImpl: failing.fetchImpl }),
    )
    await expect(failingPort.loadActiveBanners()).resolves.toEqual({ status: 'unavailable' })
  })

  test('createAnnouncementsFeedPort / BannerPort 透传 AbortSignal 到 HTTP 请求', async () => {
    const { fetchImpl, calls } = fakeFetch((input) =>
      input.endsWith('/banner-announcements')
        ? jsonResponse(200, { items: [] })
        : input.endsWith('/announcements/read')
          ? jsonResponse(200, { marked_read: true })
          : jsonResponse(200, { items: [], unread_count: 0 }),
    )
    const adapter = createAnnouncementsAdapter({ baseUrl: '/api', fetchImpl })
    const feed = createAnnouncementsFeedPort(adapter)
    const banner = createAnnouncementsBannerPort(adapter)
    const controller = new AbortController()
    await feed.loadFeed(controller.signal)
    await feed.markRead(['a1'], controller.signal)
    await banner.loadActiveBanners(controller.signal)
    for (const call of calls) expect(call.init.signal).toBe(controller.signal)
  })

  test('既有 admin 方法仍可用：管理单例兼容（mock 导出的 adapter 形状不变）', async () => {
    // Compile-time compatibility: the admin port type is satisfied by the shared adapter factory.
    const { fetchImpl } = fakeFetch(() => jsonResponse(200, { items: [], total: 0, page: 1, page_size: 20 }))
    const adapter = createAnnouncementsAdapter({ baseUrl: '/api', fetchImpl })
    await expect(adapter.listAnnouncements()).resolves.toEqual({ items: [], total: 0, page: 1, page_size: 20 })
    const _write: AnnouncementWriteInput = {
      title: 't',
      content: 'c',
      image_resource_id: '',
      level: 'info',
      pinned: false,
    }
    const _banner: BannerWriteInput = {
      title: 'b',
      title_runs: [],
      notice_type: 'notice',
      link: '',
      status: 'active',
      sort_order: 0,
      starts_at: null,
      ends_at: null,
    }
    expect(_write.title).toBe('t')
    expect(_banner.title).toBe('b')
  })
})
