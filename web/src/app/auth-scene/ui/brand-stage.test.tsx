import { describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import {
  EMPTY_APPEARANCE_UPDATES,
  type FeaturesProjection,
  type PublicAppearance,
} from '@/capabilities/policysettings'

/**
 * BrandStage 公开外观消费：登录影片自动播放属性由 `loginAutoplay` 显式驱动，
 * 默认不自动播放；视频仍保持 `preload="none"`（不预取）。
 */

const win = new Window({ url: 'http://localhost/?lang=zh-CN' })
const scope = globalThis as unknown as Record<string, unknown>
scope.window = win
scope.document = win.document
scope.navigator = win.navigator
scope.localStorage = win.localStorage
scope.HTMLElement = win.HTMLElement
scope.SVGElement = win.SVGElement
scope.Element = win.Element
scope.Node = win.Node
scope.Event = win.Event
scope.IS_REACT_ACT_ENVIRONMENT = true

const FEATURES: FeaturesProjection = {
  configured: true,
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

function appearance(overrides: Partial<PublicAppearance> = {}): PublicAppearance {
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
    updates: EMPTY_APPEARANCE_UPDATES,
    ...overrides,
  }
}

async function mountStage(overrides: Partial<PublicAppearance>) {
  const { act, createElement } = await import('react')
  const { createRoot } = await import('react-dom/client')
  const { QueryClient, QueryClientProvider } = await import('@tanstack/react-query')
  const { initI18n } = await import('@/i18n')
  const { PublicSettingsProvider } = await import('../../providers/public-settings-provider')
  const { BrandStage } = await import('./brand-stage')
  await initI18n()

  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const root = createRoot(host as unknown as HTMLDivElement)
  await act(async () => {
    root.render(
      createElement(
        QueryClientProvider,
        { client },
        createElement(PublicSettingsProvider, {
          loadSettings: async () => ({ appearance: appearance(overrides), features: FEATURES }),
          children: createElement(BrandStage, { variant: 'scene' }),
        }),
      ),
    )
  })
  await act(async () => {
    await new Promise<void>((resolve) => setTimeout(resolve, 0))
  })
  return {
    host,
    cleanup: async () => {
      await act(async () => root.unmount())
      host.remove()
      client.clear()
    },
  }
}

describe('BrandStage loginAutoplay', () => {
  test('loginAutoplay=true 时视频带 autoplay 属性，仍保持 preload=none 且 muted', async () => {
    const view = await mountStage({ loginVideo: '/login-stage.mp4', loginAutoplay: true })
    try {
      const video = view.host.querySelector('video')
      expect(video).not.toBeNull()
      expect(video?.hasAttribute('autoplay')).toBe(true)
      expect(video?.getAttribute('preload')).toBe('none')
      expect(video?.hasAttribute('muted')).toBe(true)
    } finally {
      await view.cleanup()
    }
  })

  test('loginAutoplay 缺省 / false 时不自动播放', async () => {
    const view = await mountStage({ loginVideo: '/login-stage.mp4', loginAutoplay: false })
    try {
      const video = view.host.querySelector('video')
      expect(video).not.toBeNull()
      expect(video?.hasAttribute('autoplay')).toBe(false)
    } finally {
      await view.cleanup()
    }
  })
})

describe('BrandStage ASCII 回退舞台', () => {
  test('无登录视频/海报时渲染字符艺术舞台，不渲染假媒体', async () => {
    const view = await mountStage({})
    try {
      expect(view.host.querySelector('[data-brand-stage]')?.getAttribute('data-brand-stage')).toBe('scene')
      const stage = view.host.querySelector('[data-ascii-brand-stage]')
      expect(stage).not.toBeNull()
      expect(['canvas', 'static']).toContain(stage?.getAttribute('data-ascii-brand-stage') ?? '')
      expect(view.host.querySelector('video')).toBeNull()
      expect(view.host.querySelector('img')).toBeNull()
    } finally {
      await view.cleanup()
    }
  })
})