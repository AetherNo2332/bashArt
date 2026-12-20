import { describe, expect, test } from 'bun:test'
import { Window } from 'happy-dom'
import type { FeaturesProjection, PublicAppearance } from '@/capabilities/policysettings'

/**
 * 公开策略快照 provider 窄测：外观 / 特性投影经注入 loader 透传；
 * 失败 / 缺行 / 未挂 provider 时 fail-closed 为空外观 + 全关闭开关，不抛错打断外壳。
 */

const win = new Window({ url: 'http://localhost/' })
const scope = globalThis as unknown as Record<string, unknown>
scope.window = win
scope.document = win.document
scope.navigator = win.navigator
scope.HTMLElement = win.HTMLElement
scope.Element = win.Element
scope.Node = win.Node
scope.IS_REACT_ACT_ENVIRONMENT = true

const EMPTY_APPEARANCE: PublicAppearance = {
  brandName: '',
  brandSlug: '',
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
}

function disabledFeatures(): FeaturesProjection['features'] {
  return {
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
    shortplayEnabled: false,
    imageWorkbenchEnabled: false,
    videoWorkbenchEnabled: false,
    ecommerceEnabled: false,
    ecommerceVideoEnabled: false,
  }
}

interface Snapshot {
  appearance: PublicAppearance
  flags: FeaturesProjection['features']
  configured: boolean
}

async function mountProvider(load: () => Promise<{ appearance: PublicAppearance; features: FeaturesProjection }>) {
  const { act, createElement } = await import('react')
  const { createRoot } = await import('react-dom/client')
  const { QueryClient, QueryClientProvider } = await import('@tanstack/react-query')
  const { PublicSettingsProvider, usePublicAppearance, usePublicFeatures, usePublicFeatureFlags } =
    await import('./public-settings-provider')

  const snapshot: Snapshot = { appearance: EMPTY_APPEARANCE, flags: disabledFeatures(), configured: false }
  function Probe() {
    snapshot.appearance = usePublicAppearance()
    const projection = usePublicFeatures()
    snapshot.configured = projection.configured
    snapshot.flags = usePublicFeatureFlags()
    return createElement('span', null, 'probe')
  }

  const host = win.document.createElement('div')
  win.document.body.appendChild(host)
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  const root = createRoot(host as unknown as HTMLDivElement)
  await act(async () => {
    root.render(
      createElement(
        QueryClientProvider,
        { client },
        createElement(PublicSettingsProvider, { loadSettings: load, children: createElement(Probe) }),
      ),
    )
  })
  return {
    snapshot,
    host,
    settle: async () => {
      await act(async () => {
        await new Promise<void>((resolve) => setTimeout(resolve, 0))
      })
    },
    cleanup: async () => act(async () => root.unmount()),
  }
}

describe('PublicSettingsProvider', () => {
  test('外观与特性投影经 loader 透传；SEO 标题写进 document.title', async () => {
    const appearance: PublicAppearance = {
      ...EMPTY_APPEARANCE,
      brandName: 'Demo',
      loginTitle: '欢迎登录',
      footerCopyright: '© 2026 Demo',
      purchaseLink: 'https://example.com/buy',
      seoTitle: 'Demo SEO',
    }
    const features: FeaturesProjection = {
      configured: true,
      features: { ...disabledFeatures(), taskCenterEnabled: true, creditsEnabled: true },
    }
    const { snapshot, host, settle, cleanup } = await mountProvider(async () => ({ appearance, features }))
    await settle()
    expect(snapshot.appearance.brandName).toBe('Demo')
    expect(snapshot.appearance.footerCopyright).toBe('© 2026 Demo')
    expect(snapshot.configured).toBe(true)
    expect(snapshot.flags.taskCenterEnabled).toBe(true)
    expect(snapshot.flags.creditsEnabled).toBe(true)
    expect(snapshot.flags.ecommerceEnabled).toBe(false)
    expect(win.document.title).toBe('Demo SEO')
    host.remove()
    await cleanup()
  })

  test('loader 失败：fail-closed 空外观 + 全关闭开关，不抛错', async () => {
    const { snapshot, host, cleanup } = await mountProvider(async () => {
      throw new Error('network down')
    })
    expect(snapshot.appearance).toEqual(EMPTY_APPEARANCE)
    expect(snapshot.flags).toEqual(disabledFeatures())
    expect(snapshot.configured).toBe(false)
    host.remove()
    await cleanup()
  })

  test('未挂 provider：hooks 回退 fail-closed 空态', async () => {
    const { act, createElement } = await import('react')
    const { usePublicAppearance, usePublicFeatureFlags } = await import('./public-settings-provider')
    let appearance: PublicAppearance | undefined
    let flags: ReturnType<typeof usePublicFeatureFlags> | undefined
    function Probe() {
      appearance = usePublicAppearance()
      flags = usePublicFeatureFlags()
      return createElement('span', null, 'probe')
    }
    const { createRoot } = await import('react-dom/client')
    const host = win.document.createElement('div')
    win.document.body.appendChild(host)
    const root = createRoot(host as unknown as HTMLDivElement)
    await act(async () => root.render(createElement(Probe)))
    expect(appearance).toEqual(EMPTY_APPEARANCE)
    expect(flags).toEqual(disabledFeatures())
    host.remove()
    await act(async () => root.unmount())
  })
})
