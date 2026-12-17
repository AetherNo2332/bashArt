import { useCallback, useEffect, useMemo, useState } from 'react'
import type { SkillsPorts } from '../model/ports'
import { filterSkills, paginateSkills, sortSkills } from '../model/filters'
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

/**
 * 技能库读模型：目录 / 分类经端口读取，范围 / 分类 / 关键词 / 排序 / 分页状态本地持有。
 * 端口未接入时整体保持空态外壳；单项失败不拖垮整页。
 */
export function useSkillLibrary(ports: SkillsPorts): SkillLibrary {
  const [skills, setSkills] = useState<SkillItem[]>([])
  const [categories, setCategories] = useState<SkillLibraryCategory[]>([])
  const [status, setStatus] = useState<SkillLibraryStatus>('loading')
  const [error, setError] = useState<string | null>(null)
  const [scope, setScope] = useState<SkillScope>('public')
  const [filter, setFilter] = useState<SkillFilter>(emptySkillFilter())
  const [sort, setSort] = useState<SkillSort>('mostAdded')
  const [page, setPage] = useState(1)
  const [pageSize, setPageSize] = useState<number>(SKILL_PAGE_SIZES[0] ?? 20)
  const [reloadToken, setReloadToken] = useState(0)

  useEffect(() => {
    let alive = true
    setStatus('loading')
    setError(null)
    Promise.all([
      ports.listSkills(scope).catch(() => [] as SkillItem[]),
      ports.listCategories(scope).catch(() => [] as SkillLibraryCategory[]),
    ])
      .then(([list, categoryList]) => {
        if (!alive) return
        setSkills(list)
        setCategories(categoryList)
        setStatus('ready')
      })
      .catch((reason: unknown) => {
        if (!alive) return
        setError(reason instanceof Error ? reason.message : null)
        setStatus('error')
      })
    return () => {
      alive = false
    }
  }, [ports, scope, reloadToken])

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
    setPage(1)
  }, [])

  const changePage = useCallback((next: number) => setPage(next), [])

  const changePageSize = useCallback((next: number) => {
    setPageSize(next)
    setPage(1)
  }, [])

  const filtered = useMemo(() => filterSkills(skills, filter), [skills, filter])
  const sorted = useMemo(() => sortSkills(filtered, sort), [filtered, sort])
  const pageResult = useMemo(() => paginateSkills(sorted, page, pageSize), [sorted, page, pageSize])

  const counts = useMemo<Record<SkillScope, number>>(
    () => ({ public: 0, mine: 0, created: 0, favorites: 0, [scope]: skills.length }),
    [skills, scope],
  )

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
    items: pageResult.items,
    total: pageResult.total,
    pageCount: pageResult.pageCount,
    reload,
    changeScope,
    patchFilter,
    changeSort,
    changePage,
    changePageSize,
  }
}
