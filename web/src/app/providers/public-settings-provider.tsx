import { useQuery } from '@tanstack/react-query'
import { createContext, useContext, useEffect, useMemo, type ReactNode } from 'react'
import { EMPTY_APPEARANCE_UPDATES, type FeaturesProjection, type PublicAppearance, type PublicFeatures } from '@/capabilities/policysettings'

/**
 * 公开策略快照的单一读取口径：站点外观 + 特性开关投影（`/public/appearance`、`/features`）。
 *
 * - 会话无关，匿名可读；TanStack Query 持有缓存，外壳 / 登录面 / 页脚 / 导航读同一份投影，
 *   不各自发起第二份请求；
 * - fail-closed：适配器在失败 / 缺行时返回安全空外观与全关闭开关，本层不抛错、不伪造品牌；
 * - 不引入第二份本地配置副本；后端快照是唯一真源（AGENTS §7.4）。
 */
export const PUBLIC_SETTINGS_QUERY_KEY = ['policysettings', 'public'] as const

interface PublicSettingsState {
  appearance: PublicAppearance
  features: FeaturesProjection
  /** 特性开关集合（便捷投影）；加载 / 失败时全部 false。 */
  flags: PublicFeatures
  isLoading: boolean
}

/** 安全空外观：失败 / 缺行 / 未挂 provider 时的 fail-closed 投影。 */
const EMPTY_APPEARANCE: PublicAppearance = {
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
  updates: { ...EMPTY_APPEARANCE_UPDATES, releases: [] },
}

function disabledFlags(): PublicFeatures {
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
    imageWorkbenchEnabled: false,
    videoWorkbenchEnabled: false,
    ecommerceEnabled: false,
    ecommerceVideoEnabled: false,
  }
}

const EMPTY_PUBLIC_SETTINGS: PublicSettingsState = {
  appearance: EMPTY_APPEARANCE,
  features: { configured: false, features: disabledFlags() },
  flags: disabledFlags(),
  isLoading: false,
}

const PublicSettingsContext = createContext<PublicSettingsState | null>(null)

/** 公开快照加载器：测试可注入 fake；生产经装配层单例适配器动态加载。 */
export type PublicSettingsLoader = () => Promise<{
  appearance: PublicAppearance
  features: FeaturesProjection
}>

async function defaultLoader(): Promise<{ appearance: PublicAppearance; features: FeaturesProjection }> {
  // 与 identity 会话 provider 同款做法：把懒 chunk 边界留在装配层，避免把策略适配器打进首屏外壳。
  const { appPolicySettingsAdapter } = await import('../adapters/policysettings-runtime')
  const [appearance, features] = await Promise.all([
    appPolicySettingsAdapter.getPublicAppearance(),
    appPolicySettingsAdapter.getFeatures(),
  ])
  return { appearance, features }
}

/** 把站点外观写进浏览器标签页标题 / 描述 / 关键词；空字段不覆盖 HTML 默认值。 */
function applyDocumentMeta(appearance: PublicAppearance): void {
  if (typeof document === 'undefined') return
  // 标题优先 SEO 标题；仅 seoTitle 为空时回退 brandName，二者皆空保留 HTML 默认 title。
  const title = appearance.seoTitle.trim() || appearance.brandName.trim()
  if (title) document.title = title

  const setMeta = (name: string, content: string) => {
    const value = content.trim()
    if (!value) return
    let node = document.head.querySelector<HTMLMetaElement>(`meta[name="${name}"]`)
    if (!node) {
      node = document.createElement('meta')
      node.setAttribute('name', name)
      document.head.appendChild(node)
    }
    node.content = value
  }
  setMeta('description', appearance.seoDescription)
  setMeta('keywords', appearance.seoKeywords)
}

export function PublicSettingsProvider({
  children,
  loadSettings = defaultLoader,
}: {
  children: ReactNode
  loadSettings?: PublicSettingsLoader
}) {
  const query = useQuery({
    queryKey: PUBLIC_SETTINGS_QUERY_KEY,
    queryFn: loadSettings,
    retry: false,
  })

  const state = useMemo<PublicSettingsState>(() => {
    const appearance = query.data?.appearance
    const features = query.data?.features
    return {
      appearance: appearance ?? EMPTY_APPEARANCE,
      features: features ?? { configured: false, features: disabledFlags() },
      flags: features?.features ?? disabledFlags(),
      isLoading: query.isPending,
    }
  }, [query.data, query.isPending])

  useEffect(() => {
    applyDocumentMeta(state.appearance)
  }, [state.appearance])

  return <PublicSettingsContext.Provider value={state}>{children}</PublicSettingsContext.Provider>
}

function usePublicSettings(): PublicSettingsState {
  const state = useContext(PublicSettingsContext)
  // 未挂 provider（如独立挂载的测试 / 预览）时回退 fail-closed 空态：空外观 + 全关闭开关，
  // 不抛错打断外壳渲染；生产链路始终由 AppProviders 注入真实快照。
  return state ?? EMPTY_PUBLIC_SETTINGS
}

/** 站点外观投影（空串表示未配置，消费方不得伪造品牌）。 */
export function usePublicAppearance(): PublicAppearance {
  return usePublicSettings().appearance
}

/** 特性开关投影；`configured` 表示后端是否落过配置。 */
export function usePublicFeatures(): FeaturesProjection {
  return usePublicSettings().features
}

/** 特性开关布尔集合；加载 / 失败时全 false（fail-closed 隐藏入口）。 */
export function usePublicFeatureFlags(): PublicFeatures {
  return usePublicSettings().flags
}

export interface PublicFeatureState {
  /** 后端是否已落过特性配置；未配置时消费方按 fail-closed 阻断。 */
  configured: boolean
  /** 特性开关布尔集合；加载 / 未配置 / 失败时全 false。 */
  flags: PublicFeatures
  /** 公开快照是否仍在首次加载。 */
  isLoading: boolean
}

/**
 * 路由守卫读取的公开特性状态：`configured` + `flags` + `isLoading` 出自同一份 provider 状态，
 * 不另立 Query / 本地存储；未挂 provider 时回退 `EMPTY_PUBLIC_SETTINGS`（configured=false、全 false、isLoading=false）。
 */
export function usePublicFeatureState(): PublicFeatureState {
  const { features, flags, isLoading } = usePublicSettings()
  return { configured: features.configured, flags, isLoading }
}
