import { useCallback, useEffect, useState } from 'react'
import type { TasksPorts } from '../model/ports'
import type { MediaSyncMode, MediaSyncState } from '../model/types'
import { emptySyncState } from '../model/types'

export interface TaskSyncApi {
  state: MediaSyncState
  loading: boolean
  setMode: (mode: MediaSyncMode) => Promise<boolean>
  refresh: () => void
}

/**
 * 媒体云同步规则读模型：当前级别 / 本机缓存状态经端口读取。
 * B-04 未接入时保持未接入状态；写规则经端口执行后刷新，不在本地伪造副本状态。
 */
export function useTaskSync(ports: TasksPorts, taskId: string | null): TaskSyncApi {
  const [state, setState] = useState<MediaSyncState>(emptySyncState())
  const [loading, setLoading] = useState(false)

  const refresh = useCallback(() => {
    if (taskId === null || !ports.available) {
      setState(emptySyncState())
      setLoading(false)
      return
    }
    const controller = new AbortController()
    setLoading(true)
    ports.sync
      .getSync(taskId, controller.signal)
      .then((next) => setState(next))
      .catch(() => setState(emptySyncState()))
      .finally(() => {
        if (!controller.signal.aborted) setLoading(false)
      })
    return () => controller.abort()
  }, [ports, taskId])

  useEffect(() => {
    const dispose = refresh()
    return dispose ?? undefined
  }, [refresh])

  const setMode = useCallback(
    async (mode: MediaSyncMode): Promise<boolean> => {
      if (taskId === null || !ports.available) return false
      try {
        const next = await ports.sync.setSync(taskId, mode)
        setState(next)
        return true
      } catch {
        return false
      }
    },
    [ports, taskId],
  )

  return { state, loading, setMode, refresh }
}
