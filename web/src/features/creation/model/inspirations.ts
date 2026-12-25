import type { TemplateCategory } from './types'

/** 灵感大厅筛选项：四类复用 TemplateCategory，外加「全部」与「已收藏」。 */
export type InspirationCategoryFilter = TemplateCategory | 'all' | 'favorites'

export interface InspirationSource {
  id: string
  name: string
  repository: string
  license: string
}

export interface InspirationItem {
  id: string
  sourceId: string
  category: TemplateCategory
  title: string
  summary: string
  prompt: string
  author: string
  sourceUrl: string
  coverUrl?: string
  tags: string[]
}

export interface InspirationCatalog {
  version: number
  generatedAt: string
  sources: InspirationSource[]
  items: InspirationItem[]
}

/** 灵感大厅持久化端口（可选注入；未注入时自动退化为内存收藏态）。 */
export interface InspirationPorts {
  loadCatalog: () => Promise<InspirationCatalog>
  readFavorites?: () => string[]
  writeFavorites?: (ids: readonly string[]) => void
  copyText?: (text: string) => Promise<boolean> | boolean
}

export const INSPIRATION_FAVORITES_KEY = 'bashart:inspiration-favorites'

export const EMPTY_INSPIRATION_CATALOG: InspirationCatalog = {
  version: 1,
  generatedAt: '',
  sources: [],
  items: [],
}

/**
 * 纯筛选：按分类 / 收藏集 + 关键词（标题、摘要、提示词、作者、标签）即时过滤。
 */
export function filterInspirations(
  items: readonly InspirationItem[],
  category: InspirationCategoryFilter,
  keyword: string,
  favoriteIds: ReadonlySet<string>,
): InspirationItem[] {
  const normalized = keyword.trim().toLowerCase()
  return items.filter((item) => {
    if (category === 'favorites') {
      if (!favoriteIds.has(item.id)) return false
    } else if (category !== 'all' && item.category !== category) {
      return false
    }
    if (normalized === '') return true
    const haystack = [item.title, item.summary, item.prompt, item.author, ...item.tags]
      .join(' ')
      .toLowerCase()
    return haystack.includes(normalized)
  })
}

export function parseFavoriteIds(raw: string | null | undefined): string[] {
  if (!raw) return []
  try {
    const parsed: unknown = JSON.parse(raw)
    if (!Array.isArray(parsed)) return []
    return parsed.filter((value): value is string => typeof value === 'string' && value.length > 0)
  } catch {
    return []
  }
}

export function serializeFavoriteIds(ids: readonly string[]): string {
  return JSON.stringify([...new Set(ids)])
}

export function toggleFavoriteId(ids: readonly string[], targetId: string): string[] {
  if (ids.includes(targetId)) return ids.filter((id) => id !== targetId)
  return [...ids, targetId]
}

export function safeExternalUrl(raw: string): string | null {
  try {
    const parsed = new URL(raw.trim())
    if (parsed.protocol !== 'https:' && parsed.protocol !== 'http:') return null
    return parsed.toString()
  } catch {
    return null
  }
}
