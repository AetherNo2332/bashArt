import { useCallback, useEffect, useMemo, useState } from 'react'
import {
  EMPTY_INSPIRATION_CATALOG,
  filterInspirations,
  toggleFavoriteId,
  type InspirationCatalog,
  type InspirationCategoryFilter,
  type InspirationItem,
  type InspirationPorts,
} from '../model/inspirations'

export interface InspirationsApi {
  catalog: InspirationCatalog
  items: InspirationItem[]
  loading: boolean
  loaded: boolean
  error: string | null
  category: InspirationCategoryFilter
  setCategory: (category: InspirationCategoryFilter) => void
  keyword: string
  setKeyword: (keyword: string) => void
  favoriteIds: ReadonlySet<string>
  favoriteCount: number
  toggleFavorite: (id: string) => void
  copyPrompt: (prompt: string) => Promise<boolean>
  ensureLoaded: () => void
  reload: () => void
  resetFilters: () => void
}

/**
 * 灵感大厅状态编排：目录按需加载（首次切换到灵感大厅 Tab 才触发拉取），
 * 收藏与剪贴板均经可选注入端口完成，未注入时安全退化为内存态。
 */
export function useInspirations(ports?: InspirationPorts): InspirationsApi {
  const [catalog, setCatalog] = useState<InspirationCatalog>(EMPTY_INSPIRATION_CATALOG)
  const [loading, setLoading] = useState(false)
  const [loaded, setLoaded] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [loadTrigger, setLoadTrigger] = useState(0)
  const [requested, setRequested] = useState(false)
  const [category, setCategory] = useState<InspirationCategoryFilter>('all')
  const [keyword, setKeyword] = useState('')
  const [favorites, setFavorites] = useState<string[]>(() => ports?.readFavorites?.() ?? [])

  const favoriteIds = useMemo(() => new Set(favorites), [favorites])

  const loadCatalogFn = ports?.loadCatalog

  useEffect(() => {
    if (!requested || !loadCatalogFn) return
    let active = true
    setLoading(true)
    setLoaded(false)
    setCatalog(EMPTY_INSPIRATION_CATALOG)
    setError(null)
    loadCatalogFn()
      .then((next) => {
        if (!active) return
        setCatalog(next)
        setLoaded(true)
      })
      .catch((failure: unknown) => {
        if (!active) return
        setError(failure instanceof Error && failure.message ? failure.message : 'GitHub')
      })
      .finally(() => {
        if (active) setLoading(false)
      })
    return () => {
      active = false
    }
  }, [requested, loadTrigger, loadCatalogFn])

  const ensureLoaded = useCallback(() => {
    setRequested(true)
  }, [])

  const reload = useCallback(() => {
    setRequested(true)
    setLoadTrigger((value) => value + 1)
  }, [])

  const toggleFavorite = useCallback(
    (id: string) => {
      setFavorites((prev) => {
        const next = toggleFavoriteId(prev, id)
        ports?.writeFavorites?.(next)
        return next
      })
    },
    [ports],
  )

  const copyPrompt = useCallback(
    async (prompt: string): Promise<boolean> => {
      if (!ports?.copyText) return false
      try {
        return await ports.copyText(prompt)
      } catch {
        return false
      }
    },
    [ports],
  )

  const resetFilters = useCallback(() => {
    setCategory('all')
    setKeyword('')
  }, [])

  const items = useMemo(
    () => filterInspirations(catalog.items, category, keyword, favoriteIds),
    [catalog.items, category, keyword, favoriteIds],
  )

  return {
    catalog,
    items,
    loading,
    loaded,
    error,
    category,
    setCategory,
    keyword,
    setKeyword,
    favoriteIds,
    favoriteCount: favoriteIds.size,
    toggleFavorite,
    copyPrompt,
    ensureLoaded,
    reload,
    resetFilters,
  }
}
