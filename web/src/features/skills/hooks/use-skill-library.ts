import { useCallback, useEffect, useMemo, useState } from 'react'
import type { SkillsPorts } from '../model/ports'
import { sortSkills } from '../model/filters'
import {
  emptySkillFilter,
  SKILL_PAGE_SIZES,
} from '../model/types'
import type {
  SkillFilter,
  SkillItem,
  SkillLibraryCategory,
  SkillScope,
  SkillSort,
} from '../model/types'

export type SkillLibraryStatus = 'loading' | 'ready' | 'error'

export interface SkillLibrary {
  status: SkillLibraryStatus
  error: string | null
  scope: SkillScope
  filter: SkillFilter
  sort: SkillSort
  page: number
  pageSize: number
  categories: SkillLibraryCategory[]
  counts: Record<SkillScope, number>
  items: SkillItem[]
  total: number
  pageCount: number
  reload: () => void
  changeScope: (scope: SkillScope) => void
  patchFilter: (patch: Partial<SkillFilter>) => void
  changeSort: (sort: SkillSort) => void
  changePage: (page: number) => void
  changePageSize: (pageSize: number) => void
}

const ZERO_COUNTS: Record<SkillScope, number> = {
  public: 0,
  mine: 0,
  created: 0,
  favorites: 0,
}

/**
 * 技能库读模型：目录 / 分类经端口服务端查询，counts 来自服务端响应且独立于搜索/分类。
 * 目录加载失败时进入 `error` 状态，不再静默伪装为空数组。
 */
export function useSkillLibrary(ports: SkillsPorts): SkillLibrary {
  const [skills, setSkills] = useState<SkillItem[]>([])
  const [total, setTotal] = useState(0)
  const [counts, setCounts] = useState<Record<SkillScope, number>>(ZERO_COUNTS)
  const [categories, setCategories] = useState<SkillLibraryCategory[]>([])
  const [status, setStatus] = useState<SkillLibraryStatus>('loading')
  const [error, setError] = useState<string | null>(null)
  const [scope, setScope] = useState<SkillScope>('public')
  const [filter, setFilter] = useState<SkillFilter>(emptySkillFilter())
  const [sort, setSort] = useState<SkillSort>('updated')
  const [page, setPage] = useState(1)
  const [pageSize, setPageSize] = useState<number>(SKILL_PAGE_SIZES[0] ?? 20)
  const [reloadToken, setReloadToken] = useState(0)

  useEffect(() => {
    const controller = new AbortController()
    let alive = true
    setStatus('loading')
    setError(null)
    Promise.all([
      ports.listSkills(
        {
          scope,
          keyword: filter.keyword,
          categoryId: filter.categoryId,
          page,
          pageSize,
        },
        controller.signal,
      ),
      ports.listCategories(scope, controller.signal).catch(() => [] as SkillLibraryCategory[]),
    ])
      .then(([result, categoryList]) => {
        if (!alive) return
        setSkills(result.items)
        setTotal(result.total)
        setCounts(result.counts)
        setCategories(categoryList)
        setStatus('ready')
      })
      .catch((reason: unknown) => {
        if (!alive || controller.signal.aborted) return
        setSkills([])
        setTotal(0)
        setError(reason instanceof Error ? reason.message : 'load_failed')
        setStatus('error')
      })
    return () => {
      alive = false
      controller.abort()
    }
  }, [ports, scope, filter.keyword, filter.categoryId, page, pageSize, reloadToken])

  const reload = useCallback(() => setReloadToken((token) => token + 1), [])

  const changeScope = useCallback((next: SkillScope) => {
    setScope(next)
    setFilter(emptySkillFilter())
    setPage(1)
  }, [])

  const patchFilter = useCallback((patch: Partial<SkillFilter>) => {
    setFilter((prev) => ({ ...prev, ...patch }))
    setPage(1)
  }, [])

  const changeSort = useCallback((next: SkillSort) => {
    setSort(next)
  }, [])

  const changePage = useCallback((next: number) => setPage(next), [])

  const changePageSize = useCallback((next: number) => {
    setPageSize(next)
    setPage(1)
  }, [])

  const sorted = useMemo(() => sortSkills(skills, sort), [skills, sort])
  const pageCount = Math.max(1, Math.ceil(total / pageSize))

  return {
    status,
    error,
    scope,
    filter,
    sort,
    page,
    pageSize,
    categories,
    counts,
    items: sorted,
    total,
    pageCount,
    reload,
    changeScope,
    patchFilter,
    changeSort,
    changePage,
    changePageSize,
  }
}
