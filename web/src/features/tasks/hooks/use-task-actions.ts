import { useCallback, useState } from 'react'
import { toTaskFailure, type TaskFailure } from '../model/errors'
import type {
  TaskCancelResult,
  TaskRetryGateResult,
  TasksPorts,
} from '../model/ports'
import type { TaskRescueResult } from '../model/types'

export interface TaskActionsApi {
  busy: boolean
  lastError: TaskFailure | null
  /** 重试授权门禁的最近结果（授权信息，不代表任务已重跑 / 已改变状态）。 */
  lastRetry: TaskRetryGateResult | null
  /** 取消请求的最近回执（区分已取消 / 已请求取消）。 */
  lastCancel: TaskCancelResult | null
  /** 主人端重存的最近回执（只含 recovered / replayed 与产物资源，不伪造 TaskItem）。 */
  lastRescue: TaskRescueResult | null
  /** 最近一次本地快照上游事实查询结果；null = 尚未查询。 */
  lastProviderQuery: Record<string, string> | null
  retry: (taskId: string) => Promise<TaskRetryGateResult | null>
  cancel: (taskId: string) => Promise<TaskCancelResult | null>
  recoverMedia: (taskId: string) => Promise<TaskRescueResult | null>
  queryProvider: (taskId: string) => Promise<Record<string, string> | null>
  exportDiagnostics: (taskId: string) => Promise<string | null>
  clearFeedback: () => void
}

/**
 * 任务写动作：重试授权门禁 / 取消 / 主人端重存 / 缺口动作，经端口执行。
 *
 * 每个动作失败都归一化为分类失败（TaskFailure）；成功只记录真实回执：
 * - retry 只保存重试授权结果，不把任务状态改成“重跑成功”，也不在本地改写任务；
 * - cancel 保存 Handle 投影，页面据此区分“已取消”与“已请求取消”；
 * - recoverMedia 保存重存回执（recovered / replayed + 产物资源），不伪造完整 TaskItem；
 * - queryProvider 保存只读本地快照事实（不向上游发请求、不改任务状态）；
 * - 缺口动作（导出诊断）由端口诚实拒绝或返回空结果，这里不造本地假成功回执。
 */
export function useTaskActions(ports: TasksPorts): TaskActionsApi {
  const [busy, setBusy] = useState(false)
  const [lastError, setLastError] = useState<TaskFailure | null>(null)
  const [lastRetry, setLastRetry] = useState<TaskRetryGateResult | null>(null)
  const [lastCancel, setLastCancel] = useState<TaskCancelResult | null>(null)
  const [lastRescue, setLastRescue] = useState<TaskRescueResult | null>(null)
  const [lastProviderQuery, setLastProviderQuery] = useState<Record<string, string> | null>(null)

  const clearFeedback = useCallback(() => {
    setLastError(null)
    setLastRetry(null)
    setLastCancel(null)
    setLastRescue(null)
    setLastProviderQuery(null)
  }, [])

  const retry = useCallback(
    async (taskId: string): Promise<TaskRetryGateResult | null> => {
      if (busy) return null
      setBusy(true)
      setLastError(null)
      setLastRetry(null)
      setLastCancel(null)
      setLastRescue(null)
      setLastProviderQuery(null)
      try {
        const result = await ports.actions.retry(taskId)
        setLastRetry(result)
        return result
      } catch (reason: unknown) {
        setLastError(toTaskFailure(reason))
        return null
      } finally {
        setBusy(false)
      }
    },
    [ports, busy],
  )

  const cancel = useCallback(
    async (taskId: string): Promise<TaskCancelResult | null> => {
      if (busy) return null
      setBusy(true)
      setLastError(null)
      setLastRetry(null)
      setLastCancel(null)
      setLastRescue(null)
      setLastProviderQuery(null)
      try {
        const result = await ports.actions.cancel(taskId)
        setLastCancel(result)
        return result
      } catch (reason: unknown) {
        setLastError(toTaskFailure(reason))
        return null
      } finally {
        setBusy(false)
      }
    },
    [ports, busy],
  )

  const recoverMedia = useCallback(
    async (taskId: string): Promise<TaskRescueResult | null> => {
      if (busy) return null
      setBusy(true)
      setLastError(null)
      setLastRetry(null)
      setLastCancel(null)
      setLastRescue(null)
      setLastProviderQuery(null)
      try {
        const result = await ports.actions.recoverMedia(taskId)
        setLastRescue(result)
        return result
      } catch (reason: unknown) {
        setLastError(toTaskFailure(reason))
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
      setLastRetry(null)
      setLastCancel(null)
      setLastRescue(null)
      setLastProviderQuery(null)
      try {
        const facts = await ports.actions.queryProvider(taskId)
        setLastProviderQuery(facts)
        return facts
      } catch (reason: unknown) {
        setLastError(toTaskFailure(reason))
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
      setLastRetry(null)
      setLastCancel(null)
      setLastRescue(null)
      setLastProviderQuery(null)
      try {
        const bundle = await ports.actions.exportDiagnostics(taskId)
        return bundle?.bundleId ?? null
      } catch (reason: unknown) {
        setLastError(toTaskFailure(reason))
        return null
      } finally {
        setBusy(false)
      }
    },
    [ports, busy],
  )

  return {
    busy,
    lastError,
    lastRetry,
    lastCancel,
    lastRescue,
    lastProviderQuery,
    retry,
    cancel,
    recoverMedia,
    queryProvider,
    exportDiagnostics,
    clearFeedback,
  }
}
