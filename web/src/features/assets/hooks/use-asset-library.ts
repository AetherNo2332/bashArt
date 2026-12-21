import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import type { AssetsPorts } from '../model/ports'
import { categoriesOf, foldersWithCount } from '../model/filters'
import type { AssetFilter, AssetFolder, AssetItem, QuotaStatus } from '../model/types'
import { emptyFilter, unknownQuota } from '../model/types'

/**
 * 素材库读模型：资源分页列表 / 回收站 / 文件夹分页 / 配额经端口读取，筛选与分页状态本地持有。
 *
 * - 服务端负责 keyword / kind / 状态（活跃 vs 回收站）/ scope / sort / 分页；本地只对后端
 *   没有字段的 category / folderId 做收窄（映射资源两者恒为空 / null，不会假命中）。
 * - 账号切换丢弃旧结果：以 `ports.accountScope` 为依赖，scope 变化先清空旧账号数据再重拉；
 *   进行中的请求由 AbortController 取消，旧回调不写新账号状态。
 * - 读取失败清空列表并暴露 error（由页面渲染错误态 + 重试），不保留过期列表冒充当前结果。
 */
export interface AssetLibraryApi {
  /** 当前页（服务端返回）原始条目。 */
  items: AssetItem[]
  /** 应用本地 category / folderId 收窄后的可见条目。 */
  filtered: AssetItem[]
  total: number
  folders: AssetFolder[]
  categories: string[]
  quota: QuotaStatus
  loading: boolean
  error: string | null
  filter: AssetFilter
  setFilter: (patch: Partial<AssetFilter>) => void
  reload: () => void
}

/** 文件夹列表一次拉取上限（后端 page_size 上限 100）。 */
const FOLDER_PAGE_SIZE = 100

export function useAssetLibrary(ports: AssetsPorts): AssetLibraryApi {
  const [items, setItems] = useState<AssetItem[]>([])
  const [total, setTotal] = useState(0)
  const [folders, setFolders] = useState<AssetFolder[]>([])
  const [quota, setQuota] = useState<QuotaStatus>(unknownQuota())
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [filter, setFilterState] = useState<AssetFilter>(emptyFilter())
  const [reloadKey, setReloadKey] = useState(0)
  const scopeRef = useRef(ports.accountScope)

  const reload = useCallback(() => setReloadKey((key) => key + 1), [])

  // 账号切换：先清空旧账号的行 / 文件夹 / 配额，避免新账号首帧看到旧账号数据。
  useEffect(() => {
    if (scopeRef.current === ports.accountScope) return
    scopeRef.current = ports.accountScope
    setItems([])
    setTotal(0)
    setFolders([])
    setQuota(unknownQuota())
  }, [ports.accountScope])

  useEffect(() => {
    if (!ports.available) {
      setItems([])
      setTotal(0)
      setFolders([])
      setQuota(unknownQuota())
      setLoading(false)
      return
    }
    const controller = new AbortController()
    setLoading(true)
    setError(null)
    Promise.all([
      ports.catalog.list(filter, controller.signal),
      ports.catalog.folders({ page: 1, pageSize: FOLDER_PAGE_SIZE }, controller.signal),
      ports.quota.status(controller.signal),
    ])
      .then(([page, folderPage, quotaStatus]) => {
        if (controller.signal.aborted) return
        setItems(page.items)
        setTotal(page.total)
        setFolders(foldersWithCount(page.items, folderPage.items))
        setQuota(quotaStatus)
      })
      .catch((reason: unknown) => {
        if (controller.signal.aborted) return
        setError(reason instanceof Error ? reason.message : String(reason))
        setItems([])
        setTotal(0)
        setFolders([])
      })
      .finally(() => {
        if (!controller.signal.aborted) setLoading(false)
      })
    return () => controller.abort()
  }, [ports, filter, reloadKey])

  const setFilter = useCallback((patch: Partial<AssetFilter>) => {
    // 任何筛选变化回到第 1 页；显式给 page 时按给定页（翻页不改其它条件）。
    setFilterState((prev) => ({ ...prev, ...patch, page: patch.page ?? 1 }))
  }, [])

  const filtered = useMemo(() => {
    let visible = items
    if (filter.category !== null) visible = visible.filter((asset) => asset.category === filter.category)
    if (filter.folderId !== null) visible = visible.filter((asset) => asset.folderId === filter.folderId)
    return visible
  }, [items, filter.category, filter.folderId])

  const categories = useMemo(() => categoriesOf(items), [items])

  return {
    items,
    filtered,
    total,
    folders,
    categories,
    quota,
    loading,
    error,
    filter,
    setFilter,
    reload,
  }
}
