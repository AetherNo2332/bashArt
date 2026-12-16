/**
 * 语言常量。zh-CN 是**源语言**（译文从它出），不是运行时 fallback：
 * 缺 key 时显示 key 字符串，永不回退到另一种语言（fallbackLng=false 的等价语义）。
 */
export const SOURCE_LOCALE = 'zh-CN' as const

export const SUPPORTED_LOCALES = ['zh-CN', 'en-US'] as const

export type Locale = (typeof SUPPORTED_LOCALES)[number]

export const LOCALE_STORAGE_KEY = 'bashcanvas.locale'

/** 语言自称，不参与翻译。 */
export const LOCALE_LABELS: Record<Locale, string> = {
  'zh-CN': '简体中文',
  'en-US': 'English',
}

export function isLocale(value: unknown): value is Locale {
  return typeof value === 'string' && (SUPPORTED_LOCALES as readonly string[]).includes(value)
}

/**
 * 初始语言解析（唯一口径）：URL `?lang=` > 存储值 > 浏览器 primary tag > 源语言。
 * 只按 primary tag 匹配，命中不了就用源语言。
 */
export function resolveLocale(input: {
  search: string
  stored: string | null
  navigatorLanguages: readonly string[]
}): Locale {
  const fromUrl = new URLSearchParams(input.search).get('lang')
  if (isLocale(fromUrl)) return fromUrl
  if (isLocale(input.stored)) return input.stored
  for (const raw of input.navigatorLanguages) {
    const primary = raw.toLowerCase()
    if (primary.startsWith('zh')) return 'zh-CN'
    if (primary.startsWith('en')) return 'en-US'
  }
  return SOURCE_LOCALE
}