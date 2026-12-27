import { describe, expect, test } from 'bun:test'
import { createElement, type ReactElement } from 'react'
import { Window } from 'happy-dom'
import type { AnnouncementsBannerPort, AnnouncementsFeedPort } from '../model/ports'
import type {
  AnnouncementBannersResult,
  AnnouncementFeedResult,
  AnnouncementItem,
  AnnouncementMarkReadResult,
} from '../model/types'

/**
 * announcements 外壳挂载回归：
 * - 游客态不请求 feed、不渲染错误；
 * - 已登录加载 feed / 公开横幅；
 * - 点击公告项与「全部标为已读」调用 markRead，仅在确认后更新未读 UI；
 * - 空列表 / 请求失败给温和空态，401 安静隐藏入口；
 * - 端口全部为 fake，不接触真实后端。
 */

const win = new Window({ url: 'http://localhost:5274/?lang=zh-CN' })
const scope = globalThis as unknown as Record<string, unknown>
scope.window = win
scope.document = win.document
scope.navigator = win.navigator
scope.HTMLElement = win.HTMLElement
scope.HTMLButtonElement = win.HTMLButtonElement
scope.SVGElement = win.SVGElement
scope.Element = win.Element
scope.Node = win.Node
scope.NodeFilter = win.NodeFilter
scope.Event = win.Event
scope.CustomEvent = win.CustomEvent
scope.EventTarget = win.EventTarget
scope.FocusEvent = win.FocusEvent
scope.PointerEvent = win.PointerEvent ?? win.MouseEvent
scope.MouseEvent = win.MouseEvent
scope.KeyboardEvent = win.KeyboardEvent
scope.DocumentFragment = win.DocumentFragment
scope.MutationObserver = win.MutationObserver
scope.getComputedStyle = win.getComputedStyle.bind(win)
scope.requestAnimationFrame = (callback: (time: number) => void) =>
  setTimeout(() => callback(Date.now()), 0)
scope.cancelAnimationFrame = (handle: number) => clearTimeout(handle)
scope.IS_REACT_ACT_ENVIRONMENT = true

class StubResizeObserver {
  observe() {}
  unobserve() {}
  disconnect() {}
}
scope.ResizeObserver = StubResizeObserver

const UNREAD: AnnouncementItem = {
  id: 'a1',
  title: '维护通知',
  content: '今晚进行例行维护',
  level: 'warning',
  pinned: true,
  readAt: null,
  publishedAt: '2026-12-18T00:00:00Z',
}

const READ: AnnouncementItem = {
  id: 'a2',
  title: '新功能上线',
  content: '新功能已经上线',
  level: 'info',
  pinned: false,
  readAt: '2026-12-19T00:00:00Z',
  publishedAt: '2026-12-19T00:00:00Z',
}

interface FeedSpy {
  loads: Array<AbortSignal | undefined>
  reads: string[][]
}

function makeFeedPort(
  result: AnnouncementFeedResult,
  markResult: AnnouncementMarkReadResult = { status: 'marked' },
): { port: AnnouncementsFeedPort; spy: FeedSpy } {
  const spy: FeedSpy = { loads: [], reads: [] }
  const port: AnnouncementsFeedPort = {
    loadFeed: async (signal) => {
      spy.loads.push(signal)
      return result
    },
    markRead: async (announcementIds) => {
      spy.reads.push(announcementIds)
      return markResult
    },
  }
  return { port, spy }
}

function makeBannerPort(result: AnnouncementBannersResult): {
  port: AnnouncementsBannerPort
  calls: Array<AbortSignal | undefined>
} {
  const calls: Array<AbortSignal | undefined> = []
  const port: AnnouncementsBannerPort = {
    loadActiveBanners: async (signal) => {
      calls.push(signal)
      return result
    },
  }
  return { port, calls }
}

async function mount(element: ReactElement) {
  const { act } = await import('react')
  const { createRoot } = await import('react-dom/client')
  const { initI18n, changeLocale } = await import('@/i18n')

  await initI18n()
  await changeLocale('zh-CN')
  const zh = (await import('../messages/zh-CN')).default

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

  const click = async (target: unknown) => {
    expect(target).not.toBeNull()
    await act(async () => {
      const sink = target as unknown as { dispatchEvent(event: Event): boolean }
      sink.dispatchEvent(new win.MouseEvent('pointerdown', { bubbles: true, button: 0 }) as unknown as Event)
      sink.dispatchEvent(new win.MouseEvent('click', { bubbles: true }) as unknown as Event)
    })
  }

  const cleanup = async () => {
    await act(async () => {
      root.unmount()
    })
    container.remove()
    host.remove()
    win.document.body.innerHTML = ''
  }

  return { container, act, click, flush, cleanup, zh }
}

describe('announcements 功能域挂载', () => {
  test('游客态：不渲染入口、不请求 feed、不出现错误文案；公开横幅照常展示', async () => {
    const { AnnouncementBanner, AnnouncementFeedEntry } = await import('..')
    const feed = makeFeedPort({ status: 'ok', feed: { items: [UNREAD], unreadCount: 1 } })
    const banner = makeBannerPort({
      status: 'ok',
      banners: [
        { id: 'b1', title: '双十二活动', titleRuns: [], link: 'https://example.com/promo', noticeType: 'activity', sortOrder: 0, startsAt: null, endsAt: null },
        { id: 'b2', title: '系统升级公告', titleRuns: [], link: '', noticeType: 'update', sortOrder: 0, startsAt: null, endsAt: null },
      ],
    })
    const { container, flush, cleanup } = await mount(
      createElement(
        'div',
        null,
        createElement(AnnouncementBanner, { port: banner.port }),
        createElement(AnnouncementFeedEntry, { session: 'guest', port: feed.port }),
      ),
    )
    try {
      await flush()
      expect(container.querySelector('[data-announcements-entry]')).toBeNull()
      expect(feed.spy.loads).toHaveLength(0)
      expect(container.textContent ?? '').not.toContain('无法加载')

      const strip = container.querySelector('[data-announcements-banner]')
      expect(strip).not.toBeNull()
      expect(strip?.textContent).toContain('双十二活动')
      expect(strip?.textContent).toContain('系统升级公告')
      const link = strip?.querySelector('a') as HTMLAnchorElement | null
      expect(link?.getAttribute('href')).toBe('https://example.com/promo')
      expect(link?.getAttribute('target')).toBe('_blank')
      expect(link?.getAttribute('rel')).toBe('noreferrer')
      expect(banner.calls).toHaveLength(1)
    } finally {
      await cleanup()
    }
  })

  test('加载中（会话未定）：同样不请求 feed', async () => {
    const { AnnouncementFeedEntry } = await import('..')
    const feed = makeFeedPort({ status: 'ok', feed: { items: [UNREAD], unreadCount: 1 } })
    const { container, flush, cleanup } = await mount(
      createElement(AnnouncementFeedEntry, { session: 'loading', port: feed.port }),
    )
    try {
      await flush()
      expect(container.querySelector('[data-announcements-entry]')).toBeNull()
      expect(feed.spy.loads).toHaveLength(0)
    } finally {
      await cleanup()
    }
  })

  test('已登录：展示未读数，点击公告项标记已读并更新本地 UI', async () => {
    const { AnnouncementFeedEntry } = await import('..')
    const feed = makeFeedPort(
      { status: 'ok', feed: { items: [UNREAD, READ], unreadCount: 1 } },
      { status: 'marked' },
    )
    const { container, flush, click, cleanup, zh } = await mount(
      createElement(AnnouncementFeedEntry, { session: 'user', port: feed.port }),
    )
    try {
      await flush()
      expect(feed.spy.loads).toHaveLength(1)
      const entry = container.querySelector('[data-announcements-entry]') as HTMLElement | null
      expect(entry).not.toBeNull()
      expect(entry?.getAttribute('aria-label')).toBe(zh['announcements.entry.unreadLabel'].replace('{count}', '1'))
      expect(container.querySelector('[data-announcements-unread]')?.textContent).toBe('1')

      await click(entry)
      await flush()
      const panel = win.document.querySelector('[data-announcements-panel]')
      expect(panel).not.toBeNull()
      expect(panel?.textContent).toContain('维护通知')
      expect(panel?.textContent).toContain('新功能上线')
      expect(panel?.textContent).toContain(zh['announcements.feed.level.warning'])
      expect(panel?.textContent).toContain(zh['announcements.feed.level.info'])

      const unreadArticle = win.document.querySelector('[data-announcement-id="a1"]')
      const readArticle = win.document.querySelector('[data-announcement-id="a2"]')
      expect(unreadArticle?.getAttribute('data-read')).toBe('false')
      expect(readArticle?.getAttribute('data-read')).toBe('true')
      expect(unreadArticle?.querySelector('time')?.getAttribute('dateTime')).toBe(
        '2026-12-18T00:00:00Z',
      )
      expect(readArticle?.querySelector('time')?.getAttribute('dateTime')).toBe(
        '2026-12-19T00:00:00Z',
      )

      await click(unreadArticle?.querySelector('button'))
      await flush()
      expect(feed.spy.reads).toEqual([['a1']])
      expect(win.document.querySelector('[data-announcement-id="a1"]')?.getAttribute('data-read')).toBe('true')
      expect(win.document.querySelector('[data-announcement-unread]')).toBeNull()
      expect(win.document.querySelector('[data-announcement-id="a1"]')?.textContent).toContain('今晚进行例行维护')
      expect(container.querySelector('[data-announcements-entry]')?.getAttribute('aria-label')).toBe(
        zh['announcements.entry.label'],
      )
    } finally {
      await cleanup()
    }
  })

  test('全部标为已读：一次提交全部未读 id，确认后未读徽标清零', async () => {
    const { AnnouncementFeedEntry } = await import('..')
    const secondUnread: AnnouncementItem = { ...UNREAD, id: 'a3', title: '第二条未读', pinned: false }
    const feed = makeFeedPort({ status: 'ok', feed: { items: [UNREAD, secondUnread, READ], unreadCount: 2 } })
    const { container, flush, click, cleanup, zh } = await mount(
      createElement(AnnouncementFeedEntry, { session: 'user', port: feed.port }),
    )
    try {
      await flush()
      expect(container.querySelector('[data-announcements-unread]')?.textContent).toBe('2')
      await click(container.querySelector('[data-announcements-entry]'))
      await flush()
      const markAll = [...win.document.querySelectorAll('[data-announcements-panel] button')].find(
        (button) => button.textContent?.includes(zh['announcements.feed.markAllRead']),
      )
      await click(markAll)
      await flush()
      expect(feed.spy.reads).toEqual([['a1', 'a3']])
      expect(container.querySelector('[data-announcements-unread]')).toBeNull()
      expect(win.document.querySelector('[data-announcement-id="a1"]')?.getAttribute('data-read')).toBe('true')
      expect(win.document.querySelector('[data-announcement-id="a3"]')?.getAttribute('data-read')).toBe('true')
    } finally {
      await cleanup()
    }
  })

  test('标记已读失败：不伪造已读，给出温和提示并保留未读数', async () => {
    const { AnnouncementFeedEntry } = await import('..')
    const feed = makeFeedPort(
      { status: 'ok', feed: { items: [UNREAD], unreadCount: 1 } },
      { status: 'unavailable' },
    )
    const { container, flush, click, cleanup, zh } = await mount(
      createElement(AnnouncementFeedEntry, { session: 'user', port: feed.port }),
    )
    try {
      await flush()
      await click(container.querySelector('[data-announcements-entry]'))
      await flush()
      await click(win.document.querySelector('[data-announcement-id="a1"] button'))
      await flush()
      expect(feed.spy.reads).toEqual([['a1']])
      expect(win.document.querySelector('[data-announcement-id="a1"]')?.getAttribute('data-read')).toBe('false')
      expect(container.querySelector('[data-announcements-unread]')?.textContent).toBe('1')
      expect(win.document.querySelector('[data-announcements-panel]')?.textContent).toContain(
        zh['announcements.feed.markReadFailed'],
      )
      expect(win.document.querySelector('[data-announcement-id="a1"] button')?.getAttribute('aria-expanded')).toBe(
        'true',
      )
    } finally {
      await cleanup()
    }
  })

  test('空列表：打开面板显示温和空态，不伪造公告', async () => {
    const { AnnouncementFeedEntry } = await import('..')
    const feed = makeFeedPort({ status: 'ok', feed: { items: [], unreadCount: 0 } })
    const { container, flush, click, cleanup, zh } = await mount(
      createElement(AnnouncementFeedEntry, { session: 'user', port: feed.port }),
    )
    try {
      await flush()
      expect(container.querySelector('[data-announcements-unread]')).toBeNull()
      await click(container.querySelector('[data-announcements-entry]'))
      await flush()
      const text = win.document.querySelector('[data-announcements-panel]')?.textContent ?? ''
      expect(text).toContain(zh['announcements.feed.empty'])
      expect(text).toContain(zh['announcements.feed.emptyHint'])
      expect(win.document.querySelector('[data-announcement-id]')).toBeNull()
    } finally {
      await cleanup()
    }
  })

  test('请求失败：温和不可用空态，不展示错误轰炸或假数据', async () => {
    const { AnnouncementFeedEntry } = await import('..')
    const feed = makeFeedPort({ status: 'unavailable' })
    const { container, flush, click, cleanup, zh } = await mount(
      createElement(AnnouncementFeedEntry, { session: 'user', port: feed.port }),
    )
    try {
      await flush()
      expect(container.querySelector('[data-announcements-entry]')).not.toBeNull()
      await click(container.querySelector('[data-announcements-entry]'))
      await flush()
      const text = win.document.querySelector('[data-announcements-panel]')?.textContent ?? ''
      expect(text).toContain(zh['announcements.feed.unavailable'])
      expect(text).toContain(zh['announcements.feed.unavailableHint'])
      expect(win.document.querySelector('[data-announcement-id]')).toBeNull()
    } finally {
      await cleanup()
    }
  })

  test('401（unauthenticated）：安静隐藏入口，不显示错误态', async () => {
    const { AnnouncementFeedEntry } = await import('..')
    const feed = makeFeedPort({ status: 'unauthenticated' })
    const { container, flush, cleanup } = await mount(
      createElement(AnnouncementFeedEntry, { session: 'user', port: feed.port }),
    )
    try {
      await flush()
      expect(feed.spy.loads).toHaveLength(1)
      expect(container.querySelector('[data-announcements-entry]')).toBeNull()
      expect(container.textContent ?? '').toBe('')
    } finally {
      await cleanup()
    }
  })

  test('公开横幅：空列表 / 失败均不渲染，不占位也不阻塞外壳', async () => {
    const { AnnouncementBanner } = await import('..')
    const empty = makeBannerPort({ status: 'ok', banners: [] })
    const failed = makeBannerPort({ status: 'unavailable' })
    const { container, flush, cleanup } = await mount(
      createElement(
        'div',
        null,
        createElement(AnnouncementBanner, { port: empty.port }),
        createElement(AnnouncementBanner, { port: failed.port }),
      ),
    )
    try {
      await flush()
      expect(container.querySelector('[data-announcements-banner]')).toBeNull()
      expect(container.textContent ?? '').toBe('')
      expect(empty.calls).toHaveLength(1)
      expect(failed.calls).toHaveLength(1)
    } finally {
      await cleanup()
    }
  })
})
