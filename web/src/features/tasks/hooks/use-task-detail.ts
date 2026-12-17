import { useCallback, useEffect, useState } from 'react'
import type { TasksPorts } from '../model/ports'
import type { TaskItem, TaskLogEntry } from '../model/types'

export interface TaskDetailApi {
  task: TaskItem | null
  logs: TaskLogEntry[]
  loading: boolean
  error: string | null
  open: (taskId: string) => void
  close: () => void
}

/**
 * 任务详情读模型：详情 + 运行日志经端口读取。
 * 未接入时保持空详情；请求随选中任务切换取消，旧回调不覆盖新详情。
 */
export function useTaskDetail(ports: TasksPorts): TaskDetailApi {
  const [selectedId, setSelectedId] = useState<string | null>(null)
  const [task, setTask] = useState<TaskItem | null>(null)
  const [logs, setLogs] = useState<TaskLogEntry[]>([])
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState<string | null>(null)

  const open = useCallback((taskId: string) => setSelectedId(taskId), [])
  const close = useCallback(() => setSelectedId(null), [])

  useEffect(() => {
    if (selectedId === null || !ports.available) {
      setTask(null)
      setLogs([])
      setError(null)
      setLoading(false)
      return
    }
    const controller = new AbortController()
    setLoading(true)
    setError(null)
    Promise.all([
      ports.catalog.get(selectedId, controller.signal),
      ports.catalog.logs(selectedId, controller.signal),
    ])
      .then(([detail, taskLogs]) => {
        setTask(detail)
        setLogs(taskLogs)
      })
      .catch((reason: unknown) => {
        if (controller.signal.aborted) return
        setError(reason instanceof Error ? reason.message : null)
        setTask(null)
      })
      .finally(() => {
        if (!controller.signal.aborted) setLoading(false)
      })
    return () => controller.abort()
  }, [ports, selectedId])

  return { task, logs, loading, error, open, close }
}
