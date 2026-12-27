import { useCallback, useEffect, useMemo, useState } from 'react'
import type { TasksPorts } from '../model/ports'
import { applyCatalogNames } from '../model/catalog'
import { toTaskFailure, type TaskFailure } from '../model/errors'
import {
  distinctCanvases,
  distinctModels,
  groupTasks,
  matchesKeyword,
} from '../model/filters'
import type {
  CanvasOption,
  ModelOption,
  TaskFilters,
  TaskGroup,
  TaskItem,
} from '../model/types'
import { TASK_PAGE_SIZE, emptyFilters } from '../model/types'
import { summarizeTasks, type TaskStats } from '../model/stats'

export interface TasksListApi {
  /** 当前页经关键词本地过滤后的任务（后端无 keyword 查询，显式降级为页内过滤）。 */
  items: TaskItem[]
  groups: TaskGroup[]
  canvases: CanvasOption[]
  models: ModelOption[]
  loading: boolean
  error: TaskFailure | null
  filters: TaskFilters
  page: number
  total: number
  hasNext: boolean
  /** 顶部统计卡：总数取服务端 total，分桶由已加载集合本地派生。 */
  stats: TaskStats
  setFilter: (patch: Partial<TaskFilters>) => void
  reload: () => void
  prevPage: () => void
  nextPage: () => void
}

/**
 * 任务中心读模型：目录 / 画布候选 / 模型候选经端口读取。
 *
 * 列表走服务端分页与精确筛选（status / canvas_id / type / logical_model_id），
 * 分页与筛选变化会重新请求当前页；关键词不触发服务端请求，只过滤当前页并在页面
 * 显式说明。账号切换（`ports` 变化）时先清空上一账号的页数据，旧请求由
 * AbortController 取消，旧回调不写新账号状态。
 */
export function useTasks(ports: TasksPorts): TasksListApi {
  const [rawItems, setRawItems] = useState<TaskItem[]>([])
  const [metaCanvases, setMetaCanvases] = useState<CanvasOption[]>([])
  const [metaModels, setMetaModels] = useState<ModelOption[]>([])
  const [total, setTotal] = useState(0)
  const [page, setPage] = useState(1)
  const [hasNext, setHasNext] = useState(false)
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState<TaskFailure | null>(null)
  const [filters, setFilters] = useState<TaskFilters>(emptyFilters)
  const [reloadTick, setReloadTick] = useState(0)

  const { status, canvasId, kind, modelId, keyword } = filters

  // 账号作用域切换：先丢弃上一账号的结果与分页位置。
  useEffect(() => {
    setRawItems([])
    setMetaCanvases([])
    setMetaModels([])
    setTotal(0)
    setHasNext(false)
    setPage(1)
    setError(null)
    setLoading(false)
  }, [ports])

  // 列表页：服务端分页 + 精确筛选；关键词 / 分组 / 视图切换不触发请求。
  useEffect(() => {
    if (!ports.available || !ports.availability.list) {
      setRawItems([])
      setTotal(0)
      setHasNext(false)
      setLoading(false)
      setError(null)
      return
    }
    const controller = new AbortController()
    const serverFilters: TaskFilters = { ...emptyFilters(), status, canvasId, kind, modelId }
    setLoading(true)
    setError(null)
    ports.catalog
      .list(serverFilters, { page, pageSize: TASK_PAGE_SIZE }, controller.signal)
      .then((result) => {
        if (controller.signal.aborted) return
        setRawItems(result.items)
        setTotal(result.total)
        setHasNext(result.hasNext)
      })
      .catch((reason: unknown) => {
        if (controller.signal.aborted) return
        setRawItems([])
        setTotal(0)
        setHasNext(false)
        setError(toTaskFailure(reason))
      })
      .finally(() => {
        if (!controller.signal.aborted) setLoading(false)
      })
    return () => controller.abort()
  }, [ports, status, canvasId, kind, modelId, page, reloadTick])

  // 目录候选：失败只降级为从当前页已有任务派生，不拖垮任务列表。
  useEffect(() => {
    if (!ports.available) {
      setMetaCanvases([])
      setMetaModels([])
      return
    }
    const controller = new AbortController()
    const { signal } = controller
    const canvasesPromise = ports.availability.canvases
      ? ports.meta.listCanvases(signal)
      : Promise.resolve<CanvasOption[]>([])
    const modelsPromise = ports.availability.models
      ? ports.meta.listModels(signal)
      : Promise.resolve<ModelOption[]>([])
    Promise.allSettled([canvasesPromise, modelsPromise])
      .then(([canvasesResult, modelsResult]) => {
        if (signal.aborted) return
        setMetaCanvases(canvasesResult.status === 'fulfilled' ? canvasesResult.value : [])
        setMetaModels(modelsResult.status === 'fulfilled' ? modelsResult.value : [])
      })
      .catch(() => {
        if (!signal.aborted) {
          setMetaCanvases([])
          setMetaModels([])
        }
      })
    return () => controller.abort()
  }, [ports, reloadTick])

  const resolvedItems = useMemo(
    () => applyCatalogNames(rawItems, metaModels, metaCanvases),
    [rawItems, metaModels, metaCanvases],
  )

  const canvases = useMemo(
    () => (metaCanvases.length > 0 ? metaCanvases : distinctCanvases(resolvedItems)),
    [metaCanvases, resolvedItems],
  )
  const models = useMemo(
    () => (metaModels.length > 0 ? metaModels : distinctModels(resolvedItems)),
    [metaModels, resolvedItems],
  )

  const visibleItems = useMemo(
    () => (keyword.trim() === '' ? resolvedItems : resolvedItems.filter((item) => matchesKeyword(item, keyword))),
    [resolvedItems, keyword],
  )

  const groups = useMemo(() => groupTasks(visibleItems, filters), [visibleItems, filters])

  const stats = useMemo<TaskStats>(() => ({ total, ...summarizeTasks(rawItems) }), [rawItems, total])

  const setFilter = useCallback((patch: Partial<TaskFilters>) => {
    setFilters((prev) => ({ ...prev, ...patch }))
    // 只有服务端筛选字段变化才回到第一页；关键词 / 分组 / 视图保持当前页。
    if (
      'status' in patch ||
      'canvasId' in patch ||
      'kind' in patch ||
      'modelId' in patch
    ) {
      setPage(1)
    }
  }, [])

  const reload = useCallback(() => setReloadTick((tick) => tick + 1), [])

  const prevPage = useCallback(() => {
    setPage((current) => (current > 1 ? current - 1 : 1))
  }, [])

  const nextPage = useCallback(() => {
    setPage((current) => (hasNext ? current + 1 : current))
  }, [hasNext])

  return {
    items: visibleItems,
    groups,
    canvases,
    models,
    loading,
    error,
    filters,
    page,
    total,
    hasNext,
    stats,
    setFilter,
    reload,
    prevPage,
    nextPage,
  }
}
