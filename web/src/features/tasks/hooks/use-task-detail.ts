import { useCallback, useEffect, useState } from 'react'
import { mergeTaskDetail } from '../model/catalog'
import { toTaskFailure, type TaskFailure } from '../model/errors'
import type { TasksPorts } from '../model/ports'
import type { TaskItem, TaskLogEntry } from '../model/types'

export interface TaskDetailApi {
  task: TaskItem | null
  logs: TaskLogEntry[]
  loading: boolean
  error: TaskFailure | null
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
 * 列表项保留。日志轴经 `GET /api/tasks/{id}/logs` 读取第一页（最新在前）；
 * availability.logs=false 时不请求、保持空数组，页面按缺口说明展示；日志读取
 * 失败不覆盖快照结果；快照读取失败时保留列表投影并展示分类错误。
 */
export function useTaskDetail(ports: TasksPorts): TaskDetailApi {
  const [selectedId, setSelectedId] = useState<string | null>(null)
  const [base, setBase] = useState<TaskItem | null>(null)
  const [task, setTask] = useState<TaskItem | null>(null)
  const [logs, setLogs] = useState<TaskLogEntry[]>([])
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState<TaskFailure | null>(null)
  const [reloadTick, setReloadTick] = useState(0)

  const open = useCallback((next: TaskItem) => {
    setBase(next)
    setSelectedId(next.id)
    setTask(next)
    setLogs([])
    setError(null)
    // 先以列表投影即时展示，同时标记加载中，等待统一快照刷新。
    setLoading(true)
  }, [])

  const close = useCallback(() => {
    setSelectedId(null)
    setBase(null)
    setTask(null)
    setLogs([])
    setError(null)
    setLoading(false)
  }, [])

  const reload = useCallback(() => setReloadTick((tick) => tick + 1), [])

  useEffect(() => {
    if (selectedId === null) {
      setLoading(false)
      return
    }
    if (!ports.available || !ports.availability.detail) {
      setLoading(false)
      setTask(null)
      setLogs([])
      setError(null)
      return
    }
    const controller = new AbortController()
    const { signal } = controller
    setLoading(true)
    setError(null)
    const snapshotPromise = ports.catalog.get(selectedId, signal)
    // 日志轴不可用时不发起任何日志请求，保持诚实空数组。
    const logsPromise: Promise<TaskLogEntry[]> = ports.availability.logs
      ? ports.catalog.logs(selectedId, signal)
      : Promise.resolve([])
    Promise.allSettled([snapshotPromise, logsPromise])
      .then(([snapshotResult, logsResult]) => {
        if (signal.aborted) return
        if (snapshotResult.status === 'fulfilled') {
          setTask(mergeTaskDetail(base, snapshotResult.value))
        } else {
          setError(toTaskFailure(snapshotResult.reason))
        }
        setLogs(logsResult.status === 'fulfilled' ? logsResult.value : [])
      })
      .finally(() => {
        if (!signal.aborted) setLoading(false)
      })
    return () => controller.abort()
  }, [ports, selectedId, base, reloadTick])

  return { task, logs, loading, error, open, close, reload }
}
