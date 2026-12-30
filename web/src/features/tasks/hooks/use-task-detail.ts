import { useCallback, useEffect, useRef, useState } from 'react'
import { mergeTaskDetail } from '../model/catalog'
import { toTaskFailure, type TaskFailure } from '../model/errors'
import type { TaskLogPage, TasksPorts } from '../model/ports'
import { TASK_LOG_PAGE_SIZE } from '../model/types'
import type { TaskItem, TaskLogEntry } from '../model/types'

export interface TaskDetailApi {
  task: TaskItem | null
  logs: TaskLogEntry[]
  loading: boolean
  error: TaskFailure | null
  /** 日志是否还有下一页（后端 total 与已加载条数比较得出）。 */
  logsHasNext: boolean
  /** “加载更多”请求进行中（不影响首屏快照 loading）。 */
  logsLoadingMore: boolean
  /** 追加加载日志下一页；无下一页或请求进行中时为空操作。 */
  loadMoreLogs: () => void
  /** 打开详情：先把列表项作为即时投影展示，再用统一快照刷新。 */
  open: (task: TaskItem) => void
  close: () => void
  reload: () => void
}

/**
 * 任务详情读模型：`GET /api/tasks/{id}` 统一快照 + 日志端口读取。
 *
 * 快照是执行 / 计费 / 资源 / 动作提示的权威；快照合同不含的冻结提交身份
 * （logical model / routed model / 画布 / operation）由 `mergeTaskDetail` 从打开时的
 * 列表项保留。日志轴经 `GET /api/tasks/{id}/logs` 分页读取（最新在前）；
 * availability.logs=false 时不请求、保持空页，页面按缺口说明展示；日志读取
 * 失败不覆盖快照结果；快照读取失败时保留列表投影并展示分类错误。翻页只追加
 * 已加载日志，不做轮询、不自动续拉。
 */
export function useTaskDetail(ports: TasksPorts): TaskDetailApi {
  const [selectedId, setSelectedId] = useState<string | null>(null)
  const [base, setBase] = useState<TaskItem | null>(null)
  const [task, setTask] = useState<TaskItem | null>(null)
  const [logs, setLogs] = useState<TaskLogEntry[]>([])
  const [logPage, setLogPage] = useState(1)
  const [logsHasNext, setLogsHasNext] = useState(false)
  const [logsLoadingMore, setLogsLoadingMore] = useState(false)
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState<TaskFailure | null>(null)
  const [reloadTick, setReloadTick] = useState(0)
  const logControllerRef = useRef<AbortController | null>(null)

  const resetLogs = useCallback(() => {
    logControllerRef.current?.abort()
    logControllerRef.current = null
    setLogs([])
    setLogPage(1)
    setLogsHasNext(false)
    setLogsLoadingMore(false)
  }, [])

  const open = useCallback((next: TaskItem) => {
    setBase(next)
    setSelectedId(next.id)
    setTask(next)
    resetLogs()
    setError(null)
    // 先以列表投影即时展示，同时标记加载中，等待统一快照刷新。
    setLoading(true)
  }, [resetLogs])

  const close = useCallback(() => {
    setSelectedId(null)
    setBase(null)
    setTask(null)
    resetLogs()
    setError(null)
    setLoading(false)
  }, [resetLogs])

  const reload = useCallback(() => setReloadTick((tick) => tick + 1), [])

  useEffect(() => {
    if (selectedId === null) {
      setLoading(false)
      return
    }
    if (!ports.available || !ports.availability.detail) {
      setLoading(false)
      setTask(null)
      resetLogs()
      setError(null)
      return
    }
    const controller = new AbortController()
    const { signal } = controller
    setLoading(true)
    setError(null)
    const snapshotPromise = ports.catalog.get(selectedId, signal)
    // 日志轴不可用时不发起任何日志请求，保持诚实空页。
    const logsPromise: Promise<TaskLogPage> = ports.availability.logs
      ? ports.catalog.logs(selectedId, { page: 1, pageSize: TASK_LOG_PAGE_SIZE }, signal)
      : Promise.resolve({ items: [], total: 0, page: 1, pageSize: TASK_LOG_PAGE_SIZE, hasNext: false })
    Promise.allSettled([snapshotPromise, logsPromise])
      .then(([snapshotResult, logsResult]) => {
        if (signal.aborted) return
        if (snapshotResult.status === 'fulfilled') {
          setTask(mergeTaskDetail(base, snapshotResult.value))
        } else {
          setError(toTaskFailure(snapshotResult.reason))
        }
        if (logsResult.status === 'fulfilled') {
          setLogs(logsResult.value.items)
          setLogPage(logsResult.value.page)
          setLogsHasNext(logsResult.value.hasNext)
        } else {
          setLogs([])
          setLogsHasNext(false)
        }
      })
      .finally(() => {
        if (!signal.aborted) setLoading(false)
      })
    return () => controller.abort()
  }, [ports, selectedId, base, reloadTick, resetLogs])

  const loadMoreLogs = useCallback(() => {
    if (selectedId === null || !logsHasNext || logsLoadingMore) return
    if (!ports.available || !ports.availability.logs) return
    logControllerRef.current?.abort()
    const controller = new AbortController()
    logControllerRef.current = controller
    const { signal } = controller
    setLogsLoadingMore(true)
    ports.catalog
      .logs(selectedId, { page: logPage + 1, pageSize: TASK_LOG_PAGE_SIZE }, signal)
      .then((nextPage) => {
        if (signal.aborted) return
        setLogs((prev) => [...prev, ...nextPage.items])
        setLogPage(nextPage.page)
        setLogsHasNext(nextPage.hasNext)
      })
      .catch((reason: unknown) => {
        if (signal.aborted) return
        // 追加失败不丢弃已加载日志；错误归到详情快照错误口径由页面统一展示。
        setError(toTaskFailure(reason))
      })
      .finally(() => {
        if (!signal.aborted) setLogsLoadingMore(false)
      })
  }, [ports, selectedId, logPage, logsHasNext, logsLoadingMore])

  return { task, logs, loading, error, logsHasNext, logsLoadingMore, loadMoreLogs, open, close, reload }
}
