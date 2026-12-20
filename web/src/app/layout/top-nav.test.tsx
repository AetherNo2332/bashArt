import { describe, expect, test } from 'bun:test'
import type { ReactElement } from 'react'
import { createElement } from 'react'
import { Window } from 'happy-dom'
import type { IdentityProfile } from '@/capabilities/identity'
import type { AnnouncementsBannerPort, AnnouncementsFeedPort } from '@/features/announcements'
import type {
  AnnouncementBannersResult,
  AnnouncementFeedResult,
  AnnouncementItem,
} from '@/features/announcements'

/**
 * Workspace top-nav regression:
 * - public active banners render below the header for guests and signed-in users;
 * - the announcements entry only loads its feed for a signed-in session;
 * - account menu keeps Avatar / theme / language / settings / logout and adds
 *   real Wallet (`/settings`) and Referral (`/referral`) navigation entries;
 * - negative: guests get no feed request and no wallet/referral menu.
 */

const win = new Window({ url: 'http://localhost:5274/?lang=zh-CN' })
const scope = globalThis as unknown as Record<string, unknown>
scope.window = win
scope.document = win.document
scope.navigator = win.navigator
scope.localStorage = win.localStorage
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

function profile(role: 'viewer' | 'admin'): IdentityProfile {
  return {
    user_id: 'u-1',
    username: 'tester',
    email: 'tester@example.com',
    email_verified: true,
    display_name: 'Tester',
    role,
    status: 'active',
    avatar_mode: 'preset',
    avatar_preset: 'default',
    avatar_version: 1,
    created_at: '2026-01-01T00:00:00Z',
  }
}

const UNREAD: AnnouncementItem = {
  id: 'a1',
  title: '维护通知',
  content: '今晚进行例行维护',
  level: 'warning',
  pinned: true,
  readAt: null,
}

interface FeedSpy {
  loads: number
  reads: string[][]
}

function makeFeedPort(result: AnnouncementFeedResult): { port: AnnouncementsFeedPort; spy: FeedSpy } {
  const spy: FeedSpy = { loads: 0, reads: [] }
  const port: AnnouncementsFeedPort = {
    loadFeed: async () => {
      spy.loads += 1
      return result
    },
    markRead: async (ids) => {
      spy.reads.push(ids)
      return { status: 'marked' }
    },
  }
  return { port, spy }
}

function makeBannerPort(result: AnnouncementBannersResult): {
  port: AnnouncementsBannerPort
  calls: () => number
} {
  let calls = 0
  const port: AnnouncementsBannerPort = {
    loadActiveBanners: async () => {
      calls += 1
      return result
    },
  }
  return { port, calls: () => calls }
}

async function renderTopNav(options: {
  profile: IdentityProfile | null
  feedPort: AnnouncementsFeedPort
  bannerPort: AnnouncementsBannerPort
}) {
  const { act } = await import('react')
  const { createRoot } = await import('react-dom/client')
  const { QueryClient, QueryClientProvider } = await import('@tanstack/react-query')
  const { MemoryRouter, useLocation } = await import('react-router-dom')
  const { initI18n, changeLocale } = await import('@/i18n')
  const { TooltipProvider } = await import('@/shared/ui/tooltip')
  const { ThemeProvider } = await import('../providers/theme-provider')
  const { IdentitySessionProvider } = await import('../providers/identity-session')
  const { AppTopNav } = await import('./app-top-nav')

  await initI18n()
  await changeLocale('zh-CN')
  const zh = (await import('../messages/zh-CN')).default
  const featureZh = (await import('../../features/announcements/messages/zh-CN')).default

  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  function LocationProbe() {
    const location = useLocation()
    return createElement('output', { 'data-path': location.pathname }, location.pathname)
  }
  const element: ReactElement = createElement(
    ThemeProvider,
    null,
    createElement(
      TooltipProvider,
      null,
      createElement(
        QueryClientProvider,
        { client: queryClient },
        createElement(
          IdentitySessionProvider,
          {
            loadProfile: async () => options.profile,
            children: createElement(
              MemoryRouter,
              { initialEntries: ['/'] },
              createElement(LocationProbe),
              createElement(AppTopNav, {
                scrolled: false,
                announcements: { feedPort: options.feedPort, bannerPort: options.bannerPort },
              }),
            ),
          },
        ),
      ),
    ),
  )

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

  const waitFor = async (predicate: () => boolean, label: string) => {
    const started = Date.now()
    while (Date.now() - started < 4000) {
      await flush()
      if (predicate()) return
    }
    throw new Error(`waitFor timeout: ${label}`)
  }

  const click = async (target: unknown) => {
    expect(target).not.toBeNull()
    await act(async () => {
      const sink = target as unknown as { dispatchEvent(event: Event): boolean }
      sink.dispatchEvent(new win.MouseEvent('pointerdown', { bubbles: true, button: 0 }) as unknown as Event)
      sink.dispatchEvent(new win.MouseEvent('click', { bubbles: true }) as unknown as Event)
    })
  }

  const menuItem = (text: string): unknown =>
    [...win.document.querySelectorAll('[role="menuitem"]')].find((item) =>
      (item.textContent ?? '').includes(text),
    )

  const cleanup = async () => {
    await act(async () => {
      root.unmount()
    })
    queryClient.clear()
    container.remove()
    host.remove()
    win.document.body.innerHTML = ''
  }

  return { container, queryClient, act, flush, waitFor, click, menuItem, cleanup, zh, featureZh }
}

describe('workspace top-nav announcements + account menu', () => {
  test('已登录：横幅/公告入口渲染，账户菜单含钱包与推广中心并真实跳转', async () => {
    const feed = makeFeedPort({ status: 'ok', feed: { items: [UNREAD], unreadCount: 1 } })
    const banner = makeBannerPort({
      status: 'ok',
      banners: [{ id: 'b1', title: '双十二活动', link: 'https://example.com/promo', noticeType: 'activity' }],
    })
    const view = await renderTopNav({ profile: profile('viewer'), feedPort: feed.port, bannerPort: banner.port })
    try {
      await view.waitFor(
        () =>
          view.container.querySelector('[data-announcements-entry]') !== null &&
          view.container.querySelector('[data-announcements-banner]') !== null,
        'announcements entry + banner',
      )

      // public banner below the header
      const strip = view.container.querySelector('[data-announcements-banner]')
      expect(strip?.textContent).toContain('双十二活动')
      expect(view.container.querySelector('header.studio-navigation')?.nextElementSibling).toBe(strip)

      // signed-in feed loaded once, entry shows unread count
      expect(feed.spy.loads).toBe(1)
      const entry = view.container.querySelector('[data-announcements-entry]') as HTMLElement | null
      expect(entry?.getAttribute('aria-label')).toBe(
        view.featureZh['announcements.entry.unreadLabel'].replace('{count}', '1'),
      )
      expect(view.container.querySelector('[data-announcements-unread]')?.textContent).toBe('1')

      // existing theme / language controls and Avatar survive
      const menuTriggers = [...view.container.querySelectorAll('button[aria-haspopup="menu"]')]
      const labels = menuTriggers.map((node) => node.getAttribute('aria-label'))
      expect(labels).toContain('外观')
      expect(labels).toContain('语言')
      const accountTrigger = view.container.querySelector('button[aria-label="账号菜单"]') as HTMLElement | null
      expect(accountTrigger).not.toBeNull()
      expect(accountTrigger?.textContent).toContain('T')
      expect(accountTrigger?.getAttribute('title')).toBe('Tester')

      // account dropdown: settings / wallet / referral / logout present, no admin for viewer
      await view.click(accountTrigger)
      await view.waitFor(() => win.document.querySelectorAll('[role="menuitem"]').length > 0, 'account menu')
      const itemTexts = [...win.document.querySelectorAll('[role="menuitem"]')].map((item) => item.textContent ?? '')
      expect(itemTexts.some((text) => text.includes('设置'))).toBe(true)
      expect(itemTexts.some((text) => text.includes('钱包'))).toBe(true)
      expect(itemTexts.some((text) => text.includes('推广中心'))).toBe(true)
      expect(itemTexts.some((text) => text.includes('退出登录'))).toBe(true)
      expect(itemTexts.some((text) => text.includes('后台'))).toBe(false)
      expect(itemTexts.join(' ')).not.toMatch(/\d/)

      // wallet -> /settings
      await view.click(view.menuItem('钱包'))
      await view.waitFor(
        () => view.container.querySelector('output[data-path]')?.getAttribute('data-path') === '/settings',
        'wallet navigates to /settings',
      )
      expect(view.container.querySelector('output[data-path]')?.textContent).toBe('/settings')

      // reopen -> referral -> /referral
      await view.click(view.container.querySelector('button[aria-label="账号菜单"]'))
      await view.waitFor(() => view.menuItem('推广中心') !== undefined, 'reopen account menu')
      await view.click(view.menuItem('推广中心'))
      await view.waitFor(
        () => view.container.querySelector('output[data-path]')?.getAttribute('data-path') === '/referral',
        'referral navigates to /referral',
      )
      expect(view.container.querySelector('output[data-path]')?.textContent).toBe('/referral')
    } finally {
      await view.cleanup()
    }
  })

  test('管理员账户：保留后台入口并可跳转 /admin', async () => {
    const feed = makeFeedPort({ status: 'ok', feed: { items: [], unreadCount: 0 } })
    const banner = makeBannerPort({ status: 'ok', banners: [] })
    const view = await renderTopNav({ profile: profile('admin'), feedPort: feed.port, bannerPort: banner.port })
    try {
      await view.waitFor(
        () => view.container.querySelector('button[aria-label="账号菜单"]') !== null,
        'admin account trigger',
      )
      await view.click(view.container.querySelector('button[aria-label="账号菜单"]'))
      await view.waitFor(() => view.menuItem('后台') !== undefined, 'admin menu item')
      await view.click(view.menuItem('后台'))
      await view.waitFor(
        () => view.container.querySelector('output[data-path]')?.getAttribute('data-path') === '/admin',
        'admin navigates to /admin',
      )
    } finally {
      await view.cleanup()
    }
  })

  test('游客：公开横幅展示、不请求 feed、无钱包/推广中心入口，登录链接保留', async () => {
    const feed = makeFeedPort({ status: 'ok', feed: { items: [UNREAD], unreadCount: 1 } })
    const banner = makeBannerPort({
      status: 'ok',
      banners: [{ id: 'b1', title: '公开横幅', link: '', noticeType: 'notice' }],
    })
    const view = await renderTopNav({ profile: null, feedPort: feed.port, bannerPort: banner.port })
    try {
      await view.waitFor(
        () =>
          view.container.querySelector('[data-announcements-banner]') !== null &&
          view.container.querySelector('a[aria-label="登录"]') !== null,
        'guest banner + login link',
      )
      await view.flush()
      expect(view.container.querySelector('[data-announcements-banner]')?.textContent).toContain('公开横幅')
      expect(view.container.querySelector('[data-announcements-entry]')).toBeNull()
      expect(feed.spy.loads).toBe(0)
      expect(banner.calls()).toBe(1)
      expect(view.container.querySelector('a[aria-label="登录"]')?.getAttribute('href')).toBe('/login')
      expect(view.container.querySelector('button[aria-label="账号菜单"]')).toBeNull()
      expect(win.document.querySelector('[role="menuitem"]')).toBeNull()
      const labels = [...view.container.querySelectorAll('button[aria-haspopup="menu"]')].map((node) =>
        node.getAttribute('aria-label'),
      )
      expect(labels).toContain('外观')
      expect(labels).toContain('语言')
    } finally {
      await view.cleanup()
    }
  })

  test('会话失效（feed 返回 unauthenticated）：入口安静隐藏，横幅仍展示且无错误文案', async () => {
    const feed = makeFeedPort({ status: 'unauthenticated' })
    const banner = makeBannerPort({
      status: 'ok',
      banners: [{ id: 'b1', title: '公开横幅', link: '', noticeType: 'notice' }],
    })
    const view = await renderTopNav({ profile: profile('viewer'), feedPort: feed.port, bannerPort: banner.port })
    try {
      await view.waitFor(() => feed.spy.loads === 1, 'feed attempted once')
      await view.waitFor(
        () => view.container.querySelector('[data-announcements-banner]') !== null,
        'banner still shown',
      )
      await view.flush()
      expect(view.container.querySelector('[data-announcements-entry]')).toBeNull()
      expect(view.container.textContent ?? '').not.toContain('公告暂时无法加载')
    } finally {
      await view.cleanup()
    }
  })
})
