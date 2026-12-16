import { localeChunks, type MessageKey, type Messages } from './generated/registry'
import {
  LOCALE_LABELS,
  LOCALE_STORAGE_KEY,
  SUPPORTED_LOCALES,
  isLocale,
  resolveLocale,
  type Locale,
} from './locales'

export type { Locale, MessageKey }
export { LOCALE_LABELS, SUPPORTED_LOCALES, isLocale }

/**
 * 全应用唯一 i18n 实例。
 *
 * 纪律（docs/gen2 前端施工单 §5）：
 * - 单一 locale 状态，`changeLocale` 是唯一入口；
 * - 缺 key 显示 key 字符串（`fallbackLng: false` 的等价语义），永不跨语言兜底；
 * - 语言 chunk 按需加载，只加载当前语言；
 * - 切语言**不 reload**：加载成功后原地通知订阅者重渲染；
 * - 禁止模块级 `t()`：本模块被 import 时不做任何翻译求值。
 */

const loaded = new Map<Locale, Messages>()
let activeLocale: Locale = 'zh-CN'
let ready = false
let revision = 0
const listeners = new Set<() => void>()

function notify(): void {
  revision += 1
  for (const listener of listeners) listener()
}

function readStoredLocale(): string | null {
  try {
    return window.localStorage.getItem(LOCALE_STORAGE_KEY)
  } catch {
    return null
  }
}

function persistLocale(locale: Locale): void {
  try {
    window.localStorage.setItem(LOCALE_STORAGE_KEY, locale)
  } catch {
    // 存储不可用时保持内存态；语言切换本身不受阻。
  }
}

async function loadLocaleTable(locale: Locale): Promise<Messages> {
  const cached = loaded.get(locale)
  if (cached) return cached
  const chunks = localeChunks[locale]
  if (!chunks) throw new Error(`unsupported locale: ${locale}`)
  const parts = await Promise.all(chunks.map((load) => load()))
  const merged = Object.assign({}, ...parts.map((part) => part.default)) as Messages
  loaded.set(locale, merged)
  return merged
}

/**
 * 启动门：T2 之前 await 它。失败也从源语言继续，绝不阻塞首屏。
 */
export async function initI18n(): Promise<Locale> {
  if (ready) return activeLocale
  const candidate = resolveLocale({
    search: window.location.search,
    stored: readStoredLocale(),
    navigatorLanguages: navigator.languages?.length ? navigator.languages : [navigator.language],
  })
  try {
    await loadLocaleTable(candidate)
    activeLocale = candidate
  } catch {
    try {
      await loadLocaleTable(activeLocale)
    } catch {
      // 文案 chunk 全失败：保持空表，界面显示 key 字符串（可观测），不白屏。
    }
  }
  ready = true
  notify()
  return activeLocale
}

/** 唯一翻译出口。只能在渲染期或事件处理内调用。 */
export function t(key: MessageKey, params?: Record<string, string | number>): string {
  const table = loaded.get(activeLocale)
  const raw = table?.[key]
  if (raw === undefined) return key
  if (!params) return raw
  return raw.replace(/\{([a-zA-Z0-9_]+)\}/g, (whole, name: string) => {
    const value = params[name]
    return value === undefined ? whole : String(value)
  })
}

export function currentLocale(): Locale {
  return activeLocale
}

export function isI18nReady(): boolean {
  return ready
}

export function subscribeLocale(listener: () => void): () => void {
  listeners.add(listener)
  return () => listeners.delete(listener)
}

export function getLocaleRevision(): number {
  return revision
}

/**
 * 切语言：先加载目标语言 chunk，成功才切换并通知；失败维持原语言并返回错误。
 * 不触发 reload，不重建组件树，不重置任何业务状态。
 */
export async function changeLocale(
  next: Locale,
): Promise<{ ok: true } | { ok: false; error: string }> {
  if (next === activeLocale && ready) return { ok: true }
  try {
    await loadLocaleTable(next)
  } catch (error) {
    return { ok: false, error: error instanceof Error ? error.message : String(error) }
  }
  activeLocale = next
  persistLocale(next)
  notify()
  return { ok: true }
}

export function formatNumber(value: number, options?: Intl.NumberFormatOptions): string {
  return new Intl.NumberFormat(activeLocale, options).format(value)
}

export function formatDateTime(value: number | Date, options?: Intl.DateTimeFormatOptions): string {
  return new Intl.DateTimeFormat(activeLocale, options).format(value)
}