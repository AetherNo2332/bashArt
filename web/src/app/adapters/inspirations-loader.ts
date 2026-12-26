import {
  INSPIRATION_FAVORITES_KEY,
  parseFavoriteIds,
  serializeFavoriteIds,
  type InspirationCatalog,
  type InspirationItem,
  type InspirationSource,
} from '@/features/creation'

const VALID_CATEGORIES = new Set(['video', 'image', 'film', 'text'])

function isSource(value: unknown): value is InspirationSource {
  if (!value || typeof value !== 'object') return false
  const rec = value as Record<string, unknown>
  return (
    typeof rec.id === 'string' &&
    typeof rec.name === 'string' &&
    typeof rec.repository === 'string' &&
    typeof rec.license === 'string'
  )
}

function isItem(value: unknown): value is InspirationItem {
  if (!value || typeof value !== 'object') return false
  const rec = value as Record<string, unknown>
  return (
    typeof rec.id === 'string' &&
    typeof rec.sourceId === 'string' &&
    typeof rec.category === 'string' &&
    VALID_CATEGORIES.has(rec.category) &&
    typeof rec.title === 'string' &&
    typeof rec.summary === 'string' &&
    typeof rec.prompt === 'string' &&
    typeof rec.author === 'string' &&
    typeof rec.sourceUrl === 'string' &&
    Array.isArray(rec.tags)
  )
}

let cachedCatalog: Promise<InspirationCatalog> | null = null

/**
 * 读取前端静态灵感目录 `/inspirations/catalog.json`（按需加载，不进首屏 JS）。
 * 放在 app/adapters/ 层以遵守 guard G4（features 内禁直调 fetch）。
 */
export function loadStaticInspirationCatalog(): Promise<InspirationCatalog> {
  if (cachedCatalog) return cachedCatalog
  const pending = fetch('/inspirations/catalog.json', { credentials: 'omit' })
    .then(async (response) => {
      if (!response.ok) throw new Error(`Failed to load inspirations catalog: HTTP ${response.status}`)
      const raw: unknown = await response.json()
      if (!raw || typeof raw !== 'object') throw new Error('Invalid inspirations catalog payload')
      const rec = raw as Record<string, unknown>
      const sources = Array.isArray(rec.sources) ? rec.sources.filter(isSource) : []
      const items = Array.isArray(rec.items) ? rec.items.filter(isItem) : []
      return {
        version: typeof rec.version === 'number' ? rec.version : 1,
        generatedAt: typeof rec.generatedAt === 'string' ? rec.generatedAt : '',
        sources,
        items,
      }
    })
    .catch((error: unknown) => {
      // 失败时不缓存拒绝态，以便用户在点击「重试」时能重新发起请求。
      cachedCatalog = null
      throw error
    })
  cachedCatalog = pending
  return pending
}

export function readStoredInspirationFavorites(): string[] {
  try {
    return parseFavoriteIds(window.localStorage.getItem(INSPIRATION_FAVORITES_KEY))
  } catch {
    return []
  }
}

export function writeStoredInspirationFavorites(ids: readonly string[]): void {
  try {
    window.localStorage.setItem(INSPIRATION_FAVORITES_KEY, serializeFavoriteIds(ids))
  } catch {
    // 隐私模式 / 配额满时静默忽略，仅影响跨刷新记忆。
  }
}
