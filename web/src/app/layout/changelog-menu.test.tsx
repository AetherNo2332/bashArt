import { describe, expect, test } from 'bun:test'
import type { ReactElement } from 'react'
import { createElement } from 'react'
import { Window } from 'happy-dom'
import type { FeaturesProjection, PublicAppearance } from '@/capabilities/policysettings'

/**
 * 公开端更新日志入口窄测：
 * - 仅当外观 updates 开启时渲染触发按钮；关闭 / 空公告不渲染入口；
 * - 打开下拉后按序展示发布标题与文本块；不挂已读 / 本地存储语义。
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
scope.EventTarget = win.EventTarget
scope.CustomEvent = win.CustomEvent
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

function appearanceWith(enabled: boolean): PublicAppearance {
  return {
    brandName: '',
    loginTitle: '',
    loginDescription: '',
    logoLight: '',
    logoDark: '',
    loginVideo: '',
    loginPoster: '',
    loginAutoplay: false,
    seoTitle: '',
    seoDescription: '',
    seoKeywords: '',
    footerCopyright: '',
    icpEnabled: false,
    icpNumber: '',
    purchaseLink: '',
    updates: {
      enabled,
      currentVersion: 'v1.0.0',
      releases: [
        {
          id: 'r1',
          version: 'v1.0.0',
          title: '首次发布',
          date: '2026-12-20',
          blocks: [
            { id: 'b1', type: 'text', text: '更新内容', mediaUrl: '', caption: '', layout: 'full' },
          ],
        },
      ],
    },
  }
}

const features: FeaturesProjection = {
  configured: false,
  features: {
    welcomeEnabled: false,
    creditsEnabled: false,
    customChannelsEnabled: false,
    frontendModelsEnabled: false,
    taskCenterEnabled: false,
    pluginCenterEnabled: false,
    systemPluginsVisibleToUsers: false,
    inspirationSourcesVisible: false,
    timelineTranscriptionEnabled: false,
    shortDramaEnabled: false,
    imageWorkbenchEnabled: false,
    videoWorkbenchEnabled: false,
    ecommerceEnabled: false,
    ecommerceVideoEnabled: false,
  },
}

async function mount(enabled: boolean) {
  const { act } = await import('react')
  const { createRoot } = await import('react-dom/client')
  const { QueryClient, QueryClientProvider } = await import('@tanstack/react-query')
  const { initI18n, changeLocale } = await import('@/i18n')
  const { PublicSettingsProvider } = await import('../providers/public-settings-provider')
  const { ChangelogMenu } = await import('./changelog-menu')

  await initI18n()
  await changeLocale('zh-CN')

  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  const appearance = appearanceWith(enabled)
  const element: ReactElement = createElement(
    QueryClientProvider,
    { client: queryClient },
    createElement(PublicSettingsProvider, {
      loadSettings: async () => ({ appearance, features }),
      children: createElement(ChangelogMenu),
    }),
  )

  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const root = createRoot(host as unknown as HTMLDivElement)
  await act(async () => {
    root.render(element)
  })
  const settle = async () => {
    await act(async () => {
      await new Promise((resolve) => setTimeout(resolve, 0))
    })
  }
  await settle()

  const trigger = () =>
    win.document.querySelector('[aria-label="更新日志"]') as HTMLButtonElement | null
  const click = async () => {
    await act(async () => {
      const sink = trigger() as unknown as { dispatchEvent(event: Event): boolean } | null
      sink?.dispatchEvent(new win.MouseEvent('pointerdown', { bubbles: true, button: 0 }) as unknown as Event)
      sink?.dispatchEvent(new win.MouseEvent('click', { bubbles: true }) as unknown as Event)
    })
    await settle()
  }
  return {
    trigger,
    click,
    text: () => win.document.body.textContent ?? '',
    cleanup: async () => {
      await act(async () => root.unmount())
      host.remove()
    },
  }
}

describe('ChangelogMenu', () => {
  test('开启展示时渲染触发入口；点击后展示发布与文本块', async () => {
    const view = await mount(true)
    try {
      expect(view.trigger()).not.toBeNull()
      await view.click()
      expect(view.text()).toContain('首次发布')
      expect(view.text()).toContain('更新内容')
    } finally {
      await view.cleanup()
    }
  })

  test('关闭展示时不渲染入口', async () => {
    const view = await mount(false)
    try {
      expect(view.trigger()).toBeNull()
      expect(view.text()).not.toContain('首次发布')
    } finally {
      await view.cleanup()
    }
  })
})
