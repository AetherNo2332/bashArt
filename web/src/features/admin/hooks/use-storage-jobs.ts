import { useCallback, useEffect, useState } from 'react'
import type { AdminPorts } from '../model/ports'
import type { AdminStorageJobQuery, AdminStorageJobRow } from '../model/types'

/**
 * 卸载 / 删除 outbox 作业读轴：两条链路各自分页，`status` 空串匹配全部。
 *
 * 视图只收 rows / loading / loadFailed 与状态筛选；不直接触碰 fetch 或持久化。
 * `enabled` 为 false（区域未展开）时不发请求，避免隐藏面板产生无效 IO。
 */

export interface StorageJobsState {
  offload: AdminStorageJobRow[]
  deletion: AdminStorageJobRow[]
  status: string
  setStatus: (value: string) => void
  loading: boolean
  loadFailed: boolean
  reload: () => void
}

const JOB_PAGE_SIZE = 20

export function useStorageJobs(ports: AdminPorts, enabled: boolean): StorageJobsState {
  const [offload, setOffload] = useState<AdminStorageJobRow[]>([])
  const [deletion, setDeletion] = useState<AdminStorageJobRow[]>([])
  const [status, setStatus] = useState('')
  const [loading, setLoading] = useState(false)
  const [loadFailed, setLoadFailed] = useState(false)
  const [reloadKey, setReloadKey] = useState(0)

  useEffect(() => {
    if (!enabled) return
    let alive = true
    const query: AdminStorageJobQuery = {
      status: status || undefined,
      page: 1,
      pageSize: JOB_PAGE_SIZE,
    }
    setLoading(true)
    setLoadFailed(false)
    void Promise.all([ports.listOffloadJobs(query), ports.listDeletionJobs(query)])
      .then(([offloadPage, deletionPage]) => {
        if (!alive) return
        setOffload(offloadPage?.rows ?? [])
        setDeletion(deletionPage?.rows ?? [])
      })
      .catch(() => {
        if (!alive) return
        setOffload([])
        setDeletion([])
        setLoadFailed(true)
      })
      .finally(() => {
        if (alive) setLoading(false)
      })
    return () => {
      alive = false
    }
  }, [ports, status, reloadKey, enabled])

  const reload = useCallback(() => setReloadKey((key) => key + 1), [])

  return { offload, deletion, status, setStatus, loading, loadFailed, reload }
}
