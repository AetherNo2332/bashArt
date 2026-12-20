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
 *
 * 后端没有同步端点（`availability.sync=false`）：保持诚实不可用空态，不发请求、
 * 不接受本地假保存。真实同步端点接入后，写规则经端口执行再刷新，不在本地伪造副本状态。
 */
export function useTaskSync(ports: TasksPorts, taskId: string | null): TaskSyncApi {
  const [state, setState] = useState<MediaSyncState>(emptySyncState())
  const [loading, setLoading] = useState(false)
  const syncUsable = ports.available && ports.availability.sync

  const refresh = useCallback(() => {
    if (taskId === null || !syncUsable) {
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
  }, [ports, taskId, syncUsable])

  useEffect(() => {
    const dispose = refresh()
    return dispose ?? undefined
  }, [refresh])

  const setMode = useCallback(
    async (mode: MediaSyncMode): Promise<boolean> => {
      if (taskId === null || !syncUsable) return false
      try {
        const next = await ports.sync.setSync(taskId, mode)
        setState(next)
        return true
      } catch {
        return false
      }
    },
    [ports, taskId, syncUsable],
  )

  return { state, loading, setMode, refresh }
}
