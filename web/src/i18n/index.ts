import {
  LOCALE_AREAS,
  localeChunks,
  type LocaleArea,
  type MessageKey,
  type Messages,
} from './generated/registry'
import {
  LOCALE_LABELS,
  LOCALE_STORAGE_KEY,
  SOURCE_LOCALE,
  SUPPORTED_LOCALES,
  isLocale,
  resolveLocale,
  type Locale,
} from './locales'

export type { Locale, MessageKey, LocaleArea }
export { LOCALE_LABELS, SUPPORTED_LOCALES, isLocale }

/**
 * 全应用唯一 i18n 实例。
 *
 * 纪律（docs/gen2 前端施工单 §5）：
 * - 单一 locale 状态，`changeLocale` 是唯一入口；
 * - 缺 key 显示 key 字符串（`fallbackLng: false` 的等价语义），永不跨语言兜底；
 * - 文案 chunk 按「当前语言 × 文案域」按需加载：启动门只加载 app + 当前路由域，
 *   其余域随路由预热/空闲预取补齐；切语言时把已请求域补成目标语言，不整包加载；
 * - 切语言**不 reload**：加载成功后原地通知订阅者重渲染；
 * - 禁止模块级 `t()`：本模块被 import 时不做任何翻译求值。
 */

/** 每个 locale 一份只增不改的合并表；域 chunk 到货后 Object.assign 并入。 */
const tables = new Map<Locale, Partial<Messages>>()
const loadedAreas = new Map<Locale, Set<LocaleArea>>()
const pendingAreas = new Map<string, Promise<void>>()
/** 当前语言下已经请求过的域；切语言时只需要把这一组补成目标语言。 */
let requestedAreas = new Set<LocaleArea>()
let activeLocale: Locale = SOURCE_LOCALE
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

function loadedSetFor(locale: Locale): Set<LocaleArea> {
  let set = loadedAreas.get(locale)
  if (!set) {
    set = new Set()
    loadedAreas.set(locale, set)
  }
  return set
}

function tableFor(locale: Locale): Partial<Messages> {
  let table = tables.get(locale)
  if (!table) {
    table = {}
    tables.set(locale, table)
  }
  return table
}

/** 加载一个「语言 × 域」chunk；同域并发请求合并成一个 Promise，失败后允许重试。 */
function loadArea(locale: Locale, area: LocaleArea): Promise<void> {
  const areaSet = loadedSetFor(locale)
  if (areaSet.has(area)) return Promise.resolve()
  const key = `${locale}:${area}`
  const inflight = pendingAreas.get(key)
  if (inflight) return inflight
  const loader = localeChunks[locale]?.[area]
  if (!loader) return Promise.reject(new Error(`missing locale chunk: ${locale}/${area}`))
  const promise = loader()
    .then((chunk) => {
      Object.assign(tableFor(locale), chunk.default)
      areaSet.add(area)
    })
    .finally(() => {
      pendingAreas.delete(key)
    })
  pendingAreas.set(key, promise)
  return promise
}

function normalizeAreas(areas: readonly LocaleArea[] | undefined): LocaleArea[] {
  const set = new Set<LocaleArea>(areas ?? LOCALE_AREAS)
  // 装配层外壳文案（导航、错误页、通用按钮）任何路由都要；缺了它就是裸 key。
  set.add('app')
  return [...set]
}

/**
 * 启动门：T2 之前 await 它。默认加载全量域（单测/独立挂载直接可用）；
 * 生产入口传 `areas`，只等 app + 当前路由域。失败也从源语言继续，绝不阻塞首屏。
 */
export async function initI18n(options?: { areas?: readonly LocaleArea[] }): Promise<Locale> {
  if (ready) return activeLocale
  const areas = normalizeAreas(options?.areas)
  const candidate = resolveLocale({
    search: window.location.search,
    stored: readStoredLocale(),
    navigatorLanguages: navigator.languages?.length ? navigator.languages : [navigator.language],
  })
  requestedAreas = new Set(areas)
  // 先钉住候选语言：并行的路由预热会立刻调用 ensureLocaleAreas，必须落到同一语言。
  activeLocale = candidate
  try {
    await Promise.all(areas.map((area) => loadArea(candidate, area)))
  } catch {
    if (candidate !== SOURCE_LOCALE) {
      activeLocale = SOURCE_LOCALE
      try {
        await Promise.all(areas.map((area) => loadArea(SOURCE_LOCALE, area)))
      } catch {
        // 文案 chunk 全失败：保持空表，界面显示 key 字符串（可观测），不白屏。
      }
    }
  }
  ready = true
  notify()
  return activeLocale
}

/**
 * 为当前语言补齐指定域的文案。路由懒加载/预取调用；单个域失败不抛错——
 * 页面照常渲染，缺的 key 显示 key 字符串（可观测），真正的打开动作会再次尝试加载。
 */
export async function ensureLocaleAreas(areas: readonly LocaleArea[]): Promise<void> {
  const locale = activeLocale
  for (const area of areas) requestedAreas.add(area)
  await Promise.all(areas.map((area) => loadArea(locale, area).catch(() => undefined)))
}

/** 唯一翻译出口。只能在渲染期或事件处理内调用。 */
export function t(key: MessageKey, params?: Record<string, string | number>): string {
  const raw = tables.get(activeLocale)?.[key]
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
 * 切语言：只加载「当前语言下已请求过的域」在目标语言的 chunk，全部成功才切换并通知；
 * 失败维持原语言并返回错误。不触发 reload，不重建组件树，不重置任何业务状态。
 */
export async function changeLocale(
  next: Locale,
): Promise<{ ok: true } | { ok: false; error: string }> {
  if (next === activeLocale && ready) return { ok: true }
  try {
    // 加载期间路由预热可能又请求了新域：补到没有遗漏为止（正常最多两轮）。
    for (let round = 0; round < 3; round += 1) {
      const missing = normalizeAreas([...requestedAreas]).filter((area) => !loadedSetFor(next).has(area))
      if (missing.length === 0) break
      await Promise.all(missing.map((area) => loadArea(next, area)))
    }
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