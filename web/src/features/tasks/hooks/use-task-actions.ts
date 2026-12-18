import { useCallback, useState } from 'react'
import type { TasksPorts } from '../model/ports'
import type { TaskItem } from '../model/types'

export interface TaskActionsApi {
  busy: boolean
  lastError: string | null
  retry: (taskId: string) => Promise<TaskItem | null>
  cancel: (taskId: string) => Promise<boolean>
  recoverMedia: (taskId: string) => Promise<TaskItem | null>
  queryProvider: (taskId: string) => Promise<Record<string, string> | null>
  exportDiagnostics: (taskId: string) => Promise<string | null>
  clearError: () => void
}

/**
 * 任务写动作：重试 / 取消 / 恢复媒体 / 查询上游 / 导出诊断，经端口执行。
 * 端口未接入时调用拒绝并记录最后错误；这里不造本地假成功回执。
 */
export function useTaskActions(ports: TasksPorts): TaskActionsApi {
  const [busy, setBusy] = useState(false)
  const [lastError, setLastError] = useState<string | null>(null)

  const clearError = useCallback(() => setLastError(null), [])

  const retry = useCallback(
    async (taskId: string): Promise<TaskItem | null> => {
      if (busy) return null
      setBusy(true)
      setLastError(null)
      try {
        return await ports.actions.retry(taskId)
      } catch (reason: unknown) {
        setLastError(reason instanceof Error ? reason.message : null)
        return null
      } finally {
        setBusy(false)
      }
    },
    [ports, busy],
  )

  const cancel = useCallback(
    async (taskId: string): Promise<boolean> => {
      if (busy) return false
      setBusy(true)
      setLastError(null)
      try {
        await ports.actions.cancel(taskId)
        return true
      } catch (reason: unknown) {
        setLastError(reason instanceof Error ? reason.message : null)
        return false
      } finally {
        setBusy(false)
      }
    },
    [ports, busy],
  )

  const recoverMedia = useCallback(
    async (taskId: string): Promise<TaskItem | null> => {
      if (busy) return null
      setBusy(true)
      setLastError(null)
      try {
        return await ports.actions.recoverMedia(taskId)
      } catch (reason: unknown) {
        setLastError(reason instanceof Error ? reason.message : null)
        return null
      } finally {
        setBusy(false)
      }
    },
    [ports, busy],
  )

  const queryProvider = useCallback(
    async (taskId: string): Promise<Record<string, string> | null> => {
      if (busy) return null
      setBusy(true)
      setLastError(null)
      try {
        return await ports.actions.queryProvider(taskId)
      } catch (reason: unknown) {
        setLastError(reason instanceof Error ? reason.message : null)
        return null
      } finally {
        setBusy(false)
      }
    },
    [ports, busy],
  )

  const exportDiagnostics = useCallback(
    async (taskId: string): Promise<string | null> => {
      if (busy) return null
      setBusy(true)
      setLastError(null)
      try {
        const bundle = await ports.actions.exportDiagnostics(taskId)
        return bundle?.bundleId ?? null
      } catch (reason: unknown) {
        setLastError(reason instanceof Error ? reason.message : null)
        return null
      } finally {
        setBusy(false)
      }
    },
    [ports, busy],
  )

  return { busy, lastError, retry, cancel, recoverMedia, queryProvider, exportDiagnostics, clearError }
}
