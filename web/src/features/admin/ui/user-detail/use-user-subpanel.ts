import { useCallback, useEffect, useState } from 'react'

/**
 * 用户详情子面板通用取数状态。
 *
 * - `unavailable`：端口返回 null（未接通 / 实体缺失），展示明确不可用空态，不造假数据；
 * - `failed`：端口抛错，提供 `reload` 重试；
 * - `ready`：端口返回真实投影。
 */
export type UserSubpanelStatus = 'loading' | 'ready' | 'unavailable' | 'failed'

export interface UserSubpanelState<T> {
  status: UserSubpanelStatus
  data: T | null
  reload: () => void
}

/**
 * 通用分页 / 加载 / 失败 / 重试 hook。
 *
 * 调用方用 `useCallback` 把 userId + 筛选条件 + `AdminPorts` 读端口封装为 `load`；
 * 每次 `load` 变化即作废旧请求（`cancelled`），避免切用户 / 改筛选时的竞态覆盖。
 * 只消费注入端口，不直接访问 services / 存储。
 */
export function useUserSubpanel<T>(load: (() => Promise<T | null>) | null): UserSubpanelState<T> {
  const [status, setStatus] = useState<UserSubpanelStatus>(load === null ? 'unavailable' : 'loading')
  const [data, setData] = useState<T | null>(null)
  const [reloadTick, setReloadTick] = useState(0)
  const reload = useCallback(() => setReloadTick((tick) => tick + 1), [])

  useEffect(() => {
    if (load === null) {
      setStatus('unavailable')
      setData(null)
      return
    }
    let cancelled = false
    setStatus('loading')
    setData(null)
    load()
      .then((result) => {
        if (cancelled) return
        setData(result)
        setStatus(result === null ? 'unavailable' : 'ready')
      })
      .catch(() => {
        if (cancelled) return
        setData(null)
        setStatus('failed')
      })
    return () => {
      cancelled = true
    }
  }, [load, reloadTick])

  return { status, data, reload }
}
