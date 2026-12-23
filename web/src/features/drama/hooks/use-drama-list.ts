import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { keys } from './queries'
import { failureReason } from '../model/errors.rules'
import {
  countByStatus,
  emptyProjectFilter,
  filterProjects,
  sortProjects,
  type ProjectFilter,
} from '../model/projects.rules'
import type { DramaProjectReadPort } from '../model/ports'
import type { DramaProject, DramaProjectStatus } from '../model/types'
export interface DramaListApi {
  projects: DramaProject[]
  counts: Record<DramaProjectStatus | 'all', number>
  filter: ProjectFilter
  setFilter: (patch: Partial<ProjectFilter>) => void
  reload: () => void
  /** 首次加载与每次 reload 期间为 true；读轴未接入时保持 false。 */
  loading: boolean
  /** 读取失败的错误 message；重试开始清空。未失败为 null。 */
  error: string | null
  featureDisabled: boolean
  /** 本次刷新失败且已有上次成功数据时为 true；首次失败 / 刷新成功均为 false。 */
  stale: boolean
  /** 项目读轴是否接入；未接入时列表为空、读相关占位 disabled。 */
  readAvailable: boolean
}

export function useDramaList(projectRead?: DramaProjectReadPort, user = 'isolated'): DramaListApi {
  const [filter, set] = useState(emptyProjectFilter)
  const q = useQuery({
    queryKey: keys.list(user),
    enabled: !!projectRead,
    retry: false,
    queryFn: ({ signal }) => projectRead!.listProjects(signal),
  })
  const reason = failureReason(q.error)
  const featureDisabled = reason === 'featureDisabled'
  const rows =
    featureDisabled || reason === 'denied' || reason === 'unauthenticated' ? [] : (q.data ?? [])
  return {
    projects: sortProjects(filterProjects(rows, filter)),
    filter,
    setFilter: (patch) => set((old) => ({ ...old, ...patch })),
    counts: countByStatus(rows),
    readAvailable: !!projectRead,
    loading: q.isFetching,
    error: q.error?.message ?? null,
    featureDisabled,
    stale: !!q.error && rows.length > 0,
    reload: () => {
      if (projectRead) void q.refetch()
    },
  }
}
