import { useCallback, useEffect, useMemo, useState } from 'react'
import type { AssetsPorts } from '../model/ports'
import { categoriesOf, filterAssets, foldersWithCount } from '../model/filters'
import type { AssetFilter, AssetFolder, AssetItem, QuotaStatus } from '../model/types'
import { emptyFilter, unknownQuota } from '../model/types'

/**
 * 素材库读模型：目录 / 文件夹 / 配额经端口读取，筛选状态本地持有。
 * 账号切换丢弃旧结果：本 hook 以 `ports.accountScope` 为依赖，scope 变化后重新拉取；
 * 进行中的请求由 AbortController 取消，旧回调不写新账号状态。
 */
export interface AssetLibraryApi {
  items: AssetItem[]
  filtered: AssetItem[]
  folders: AssetFolder[]
  categories: string[]
  quota: QuotaStatus
  loading: boolean
  error: string | null
  filter: AssetFilter
  setFilter: (patch: Partial<AssetFilter>) => void
  reload: () => void
}

export function useAssetLibrary(ports: AssetsPorts): AssetLibraryApi {
  const [items, setItems] = useState<AssetItem[]>([])
  const [folders, setFolders] = useState<AssetFolder[]>([])
  const [quota, setQuota] = useState<QuotaStatus>(unknownQuota())
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [filter, setFilterState] = useState<AssetFilter>(emptyFilter())

  const reload = useCallback(() => {
    if (!ports.available) return
    const controller = new AbortController()
    setLoading(true)
    setError(null)
    Promise.all([
      ports.catalog.list(filter, controller.signal),
      ports.catalog.folders(controller.signal),
      ports.quota.status(controller.signal),
    ])
      .then(([list, folderList, quotaStatus]) => {
        setItems(list)
        setFolders(folderList)
        setQuota(quotaStatus)
      })
      .catch((reason: unknown) => {
        if (controller.signal.aborted) return
        setError(reason instanceof Error ? reason.message : null)
      })
      .finally(() => {
        if (!controller.signal.aborted) setLoading(false)
      })
    return () => controller.abort()
  }, [ports, filter])

  useEffect(() => {
    const dispose = reload()
    return dispose ?? undefined
  }, [reload])

  const setFilter = useCallback((patch: Partial<AssetFilter>) => {
    setFilterState((prev) => ({ ...prev, ...patch }))
  }, [])

  const filtered = useMemo(() => filterAssets(items, filter), [items, filter])
  const categories = useMemo(() => categoriesOf(items), [items])
  const folderTree = useMemo(() => foldersWithCount(items, folders), [items, folders])

  return {
    items,
    filtered,
    folders: folderTree,
    categories,
    quota,
    loading,
    error,
    filter,
    setFilter,
    reload,
  }
}
