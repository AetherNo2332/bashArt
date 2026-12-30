import { describe, expect, test } from 'bun:test'
import { createElement } from 'react'
import { Window } from 'happy-dom'
import type { AnnouncementsBannerPort, AnnouncementsFeedPort } from '../model/ports'
import type {
  AnnouncementBannerItem,
  AnnouncementBannersResult,
  AnnouncementFeedResult,
  AnnouncementItem,
  AnnouncementMarkReadResult,
} from '../model/types'
import { useAnnouncementBanners } from './use-announcement-banners'
import { useAnnouncementFeed } from './use-announcement-feed'

/**
 * Hook 级挂载回归：不经过 UI 断言状态机与端口契约（未启用不发请求、401 落 guest、
 * 已读成功才更新本地状态、失败保留未读、卸载中止在途请求）。
 */

const win = new Window({ url: 'http://localhost:5274/' })
const scope = globalThis as unknown as Record<string, unknown>
scope.window = win
scope.document = win.document
scope.navigator = win.navigator
scope.HTMLElement = win.HTMLElement
scope.Element = win.Element
scope.Node = win.Node
scope.Event = win.Event
scope.MouseEvent = win.MouseEvent
scope.requestAnimationFrame = (callback: (time: number) => void) =>
  setTimeout(() => callback(Date.now()), 0)
scope.cancelAnimationFrame = (handle: number) => clearTimeout(handle)
scope.IS_REACT_ACT_ENVIRONMENT = true

const UNREAD: AnnouncementItem = {
  id: 'a1',
  title: '维护通知',
  content: '今晚维护',
  level: 'warning',
  pinned: true,
  readAt: null,
  publishedAt: '2026-12-18T00:00:00Z',
}
const UNREAD_SECOND: AnnouncementItem = { ...UNREAD, id: 'a2', title: '第二条', pinned: false }

async function renderProbe(element: ReturnType<typeof createElement>) {
  const { act } = await import('react')
  const { createRoot } = await import('react-dom/client')
  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const container = host as unknown as HTMLDivElement
  const root = createRoot(container)
  await act(async () => {
    root.render(element)
  })
  const flush = async () => {
    await act(async () => {
      await Promise.resolve()
      await new Promise((resolve) => setTimeout(resolve, 0))
    })
  }
  const cleanup = async () => {
    await act(async () => {
      root.unmount()
    })
    container.remove()
    host.remove()
  }
  return { container, act, flush, cleanup }
}

interface FeedHolder {
  current: ReturnType<typeof useAnnouncementFeed> | null
}

function FeedProbe(props: { port: AnnouncementsFeedPort | undefined; enabled: boolean; holder: FeedHolder }) {
  const state = useAnnouncementFeed(props.port, props.enabled)
  props.holder.current = state
  return createElement(
    'div',
    {
      'data-status': state.status,
      'data-unread': String(state.unreadCount),
      'data-failed': state.markReadFailed ? '1' : '0',
      'data-marking': state.marking ? '1' : '0',
      'data-items': state.items.map((item) => `${item.id}:${item.readAt === null ? 'u' : 'r'}`).join(','),
    },
    'probe',
  )
}

function feedPort(
  result: AnnouncementFeedResult,
  markResult: AnnouncementMarkReadResult = { status: 'marked' },
  signalSink?: Array<AbortSignal | undefined>,
): { port: AnnouncementsFeedPort; reads: string[][] } {
  const reads: string[][] = []
  const port: AnnouncementsFeedPort = {
    loadFeed: async (signal) => {
      signalSink?.push(signal)
      return result
    },
    markRead: async (ids) => {
      reads.push(ids)
      return markResult
    },
  }
  return { port, reads }
}

describe('useAnnouncementFeed', () => {
  test('enabled=false：不调用端口，保持 idle', async () => {
    const holder: FeedHolder = { current: null }
    const signals: Array<AbortSignal | undefined> = []
    const calls = feedPort({ status: 'ok', feed: { items: [UNREAD], unreadCount: 1 } }, undefined, signals)
    const { container, flush, cleanup } = await renderProbe(
      createElement(FeedProbe, { port: calls.port, enabled: false, holder }),
    )
    try {
      await flush()
      expect(signals).toHaveLength(0)
      expect(container.querySelector('[data-status]')?.getAttribute('data-status')).toBe('idle')
      expect(holder.current?.unreadCount).toBe(0)
    } finally {
      await cleanup()
    }
  })

  test('已登录：加载 feed；markRead 成功后本地更新已读与未读数', async () => {
    const { port, reads } = feedPort({
      status: 'ok',
      feed: { items: [UNREAD, UNREAD_SECOND], unreadCount: 2 },
    })
    const holder: FeedHolder = { current: null }
    const { container, act, flush, cleanup } = await renderProbe(
      createElement(FeedProbe, { port, enabled: true, holder }),
    )
    try {
      await flush()
      expect(container.querySelector('[data-status]')?.getAttribute('data-status')).toBe('ready')
      expect(container.querySelector('[data-items]')?.getAttribute('data-items')).toBe('a1:u,a2:u')
      expect(container.querySelector('[data-unread]')?.getAttribute('data-unread')).toBe('2')

      let ok = false
      await act(async () => {
        ok = (await holder.current?.markRead(['a1'])) ?? false
      })
      expect(ok).toBe(true)
      expect(reads).toEqual([['a1']])
      expect(container.querySelector('[data-items]')?.getAttribute('data-items')).toBe('a1:r,a2:u')
      expect(container.querySelector('[data-unread]')?.getAttribute('data-unread')).toBe('1')
      expect(container.querySelector('[data-failed]')?.getAttribute('data-failed')).toBe('0')
    } finally {
      await cleanup()
    }
  })

  test('markRead 失败：不伪造已读、保留未读数并标记 markReadFailed', async () => {
    const { port } = feedPort(
      { status: 'ok', feed: { items: [UNREAD], unreadCount: 1 } },
      { status: 'unavailable' },
    )
    const holder: FeedHolder = { current: null }
    const { container, act, flush, cleanup } = await renderProbe(
      createElement(FeedProbe, { port, enabled: true, holder }),
    )
    try {
      await flush()
      let ok = true
      await act(async () => {
        ok = (await holder.current?.markRead(['a1'])) ?? true
      })
      expect(ok).toBe(false)
      expect(container.querySelector('[data-items]')?.getAttribute('data-items')).toBe('a1:u')
      expect(container.querySelector('[data-unread]')?.getAttribute('data-unread')).toBe('1')
      expect(container.querySelector('[data-failed]')?.getAttribute('data-failed')).toBe('1')
    } finally {
      await cleanup()
    }
  })

  test('loadFeed 返回 unauthenticated：落到 guest，不展示错误态', async () => {
    const { port } = feedPort({ status: 'unauthenticated' })
    const holder: FeedHolder = { current: null }
    const { container, flush, cleanup } = await renderProbe(
      createElement(FeedProbe, { port, enabled: true, holder }),
    )
    try {
      await flush()
      expect(container.querySelector('[data-status]')?.getAttribute('data-status')).toBe('guest')
      expect(container.querySelector('[data-unread]')?.getAttribute('data-unread')).toBe('0')
    } finally {
      await cleanup()
    }
  })

  test('loadFeed 返回 unavailable：落到 unavailable，不伪造条目', async () => {
    const { port } = feedPort({ status: 'unavailable' })
    const holder: FeedHolder = { current: null }
    const { container, flush, cleanup } = await renderProbe(
      createElement(FeedProbe, { port, enabled: true, holder }),
    )
    try {
      await flush()
      expect(container.querySelector('[data-status]')?.getAttribute('data-status')).toBe('unavailable')
      expect(container.querySelector('[data-items]')?.getAttribute('data-items')).toBe('')
    } finally {
      await cleanup()
    }
  })

  test('卸载时中止在途加载请求', async () => {
    const signals: Array<AbortSignal | undefined> = []
    const port: AnnouncementsFeedPort = {
      loadFeed: (signal) => {
        signals.push(signal)
        return new Promise<AnnouncementFeedResult>(() => undefined)
      },
      markRead: async () => ({ status: 'marked' }),
    }
    const holder: FeedHolder = { current: null }
    const { flush, cleanup } = await renderProbe(
      createElement(FeedProbe, { port, enabled: true, holder }),
    )
    await flush()
    expect(signals).toHaveLength(1)
    expect(signals[0]?.aborted).toBe(false)
    await cleanup()
    expect(signals[0]?.aborted).toBe(true)
  })
})

interface BannerHolder {
  current: ReturnType<typeof useAnnouncementBanners> | null
}

function BannerProbe(props: { port: AnnouncementsBannerPort | undefined; holder: BannerHolder }) {
  const state = useAnnouncementBanners(props.port)
  props.holder.current = state
  return createElement(
    'div',
    { 'data-status': state.status, 'data-count': String(state.banners.length) },
    'probe',
  )
}

const BANNER: AnnouncementBannerItem = {
  id: 'b1',
  title: '双十二活动',
  titleRuns: [{ text: '双十二活动' }],
  link: 'https://example.com/promo',
  noticeType: 'activity',
  sortOrder: 0,
  startsAt: null,
  endsAt: null,
}

describe('useAnnouncementBanners', () => {
  test('未注入端口：保持 idle，不发起请求', async () => {
    const holder: BannerHolder = { current: null }
    const { container, flush, cleanup } = await renderProbe(
      createElement(BannerProbe, { port: undefined, holder }),
    )
    try {
      await flush()
      expect(container.querySelector('[data-status]')?.getAttribute('data-status')).toBe('idle')
    } finally {
      await cleanup()
    }
  })

  test('加载成功 / 失败 / 抛错分别落 ready / unavailable，不阻塞外壳', async () => {
    const ok: AnnouncementsBannerPort = {
      loadActiveBanners: async (): Promise<AnnouncementBannersResult> => ({ status: 'ok', banners: [BANNER] }),
    }
    const holder: BannerHolder = { current: null }
    const first = await renderProbe(createElement(BannerProbe, { port: ok, holder }))
    try {
      await first.flush()
      expect(first.container.querySelector('[data-status]')?.getAttribute('data-status')).toBe('ready')
      expect(first.container.querySelector('[data-count]')?.getAttribute('data-count')).toBe('1')
    } finally {
      await first.cleanup()
    }

    const unavailable: AnnouncementsBannerPort = {
      loadActiveBanners: async () => ({ status: 'unavailable' }),
    }
    const second = await renderProbe(createElement(BannerProbe, { port: unavailable, holder }))
    try {
      await second.flush()
      expect(second.container.querySelector('[data-status]')?.getAttribute('data-status')).toBe('unavailable')
      expect(second.container.querySelector('[data-count]')?.getAttribute('data-count')).toBe('0')
    } finally {
      await second.cleanup()
    }

    const thrown: AnnouncementsBannerPort = {
      loadActiveBanners: async () => {
        throw new Error('offline')
      },
    }
    const third = await renderProbe(createElement(BannerProbe, { port: thrown, holder }))
    try {
      await third.flush()
      expect(third.container.querySelector('[data-status]')?.getAttribute('data-status')).toBe('unavailable')
    } finally {
      await third.cleanup()
    }
  })

  test('卸载时中止在途横幅请求', async () => {
    const signals: Array<AbortSignal | undefined> = []
    const port: AnnouncementsBannerPort = {
      loadActiveBanners: (signal) => {
        signals.push(signal)
        return new Promise<AnnouncementBannersResult>(() => undefined)
      },
    }
    const holder: BannerHolder = { current: null }
    const { flush, cleanup } = await renderProbe(createElement(BannerProbe, { port, holder }))
    await flush()
    expect(signals).toHaveLength(1)
    expect(signals[0]?.aborted).toBe(false)
    await cleanup()
    expect(signals[0]?.aborted).toBe(true)
  })
})
