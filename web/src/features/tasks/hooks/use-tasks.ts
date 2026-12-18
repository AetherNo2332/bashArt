import { useCallback, useEffect, useMemo, useState } from 'react'
import type { TasksPorts } from '../model/ports'
import { distinctCanvases, distinctModels, groupTasks } from '../model/filters'
import { countByStatus, filterByStatus } from '../model/status'
import type {
  CanvasOption,
  ModelOption,
  TaskFilters,
  TaskGroup,
  TaskItem,
  TaskStatusFilter,
} from '../model/types'
import { emptyFilters } from '../model/types'

export interface TasksListApi {
  items: TaskItem[]
  groups: TaskGroup[]
  counts: Record<TaskStatusFilter, number>
  canvases: CanvasOption[]
  models: ModelOption[]
  loading: boolean
  error: string | null
  filters: TaskFilters
  setFilter: (patch: Partial<TaskFilters>) => void
  reload: () => void
}

/**
 * 任务中心读模型：目录 / 画布候选 / 模型候选经端口读取，筛选与视图态本地持有。
 *
 * 端口未接入时整体保持空态外壳；进行中的请求由 AbortController 取消，
 * 账号切换（`ports.accountScope` 变化）后旧回调不写新账号状态。
 */
export function useTasks(ports: TasksPorts): TasksListApi {
  const [items, setItems] = useState<TaskItem[]>([])
  const [metaCanvases, setMetaCanvases] = useState<CanvasOption[]>([])
  const [metaModels, setMetaModels] = useState<ModelOption[]>([])
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [filters, setFilters] = useState<TaskFilters>(emptyFilters)

  const reload = useCallback(() => {
    if (!ports.available) {
      setItems([])
      setMetaCanvases([])
      setMetaModels([])
      setError(null)
      setLoading(false)
      return
    }
    const controller = new AbortController()
    setLoading(true)
    setError(null)
    Promise.all([
      ports.catalog.list(filters, controller.signal),
      ports.meta.listCanvases(controller.signal),
      ports.meta.listModels(controller.signal),
    ])
      .then(([list, canvasList, modelList]) => {
        setItems(list)
        setMetaCanvases(canvasList)
        setMetaModels(modelList)
      })
      .catch((reason: unknown) => {
        if (controller.signal.aborted) return
        setError(reason instanceof Error ? reason.message : null)
      })
      .finally(() => {
        if (!controller.signal.aborted) setLoading(false)
      })
    return () => controller.abort()
  }, [ports, filters])

  useEffect(() => {
    const dispose = reload()
    return dispose ?? undefined
  }, [reload])

  const setFilter = useCallback((patch: Partial<TaskFilters>) => {
    setFilters((prev) => ({ ...prev, ...patch }))
  }, [])

  const statusFiltered = useMemo(() => filterByStatus(items, filters.status), [items, filters.status])
  const counts = useMemo(() => countByStatus(items), [items])
  const groups = useMemo(() => groupTasks(statusFiltered, filters), [statusFiltered, filters])

  const canvases = metaCanvases.length > 0 ? metaCanvases : distinctCanvases(items)
  const models = metaModels.length > 0 ? metaModels : distinctModels(items)

  return {
    items: statusFiltered,
    groups,
    counts,
    canvases,
    models,
    loading,
    error,
    filters,
    setFilter,
    reload,
  }
}
