import { useCallback, useEffect, useMemo, useState } from 'react'
import type { DramaPorts } from '../model/ports'
import type { DramaProject, DramaProjectStatus } from '../model/types'
import type { ProjectFilter } from '../model/rules'
import { countByStatus, emptyProjectFilter, filterProjects, sortProjects } from '../model/rules'

/**
 * 短剧列表读模型：项目列表 / 状态筛选 / 关键词经端口读取，本地持有筛选状态。
 * 后端未接入（B-06 drama module 读模型合同）时列表为空，删除动作 disabled。
 *
 * 动作失败不抛到视图：未接入端口返回明确错误，由 `unavailable` 状态统一标注缺口；
 * 真实链路的删除 / 重试由装配层注入的适配器实现。
 */
export interface DramaListApi {
  projects: DramaProject[]
  counts: Record<DramaProjectStatus | 'all', number>
  filter: ProjectFilter
  setFilter: (patch: Partial<ProjectFilter>) => void
  reload: () => void
  deleteProject: (projectId: string) => void
  unavailable: boolean
}

export function useDramaList(ports: DramaPorts): DramaListApi {
  const [projects, setProjects] = useState<DramaProject[]>([])
  const [filter, setFilterState] = useState<ProjectFilter>(emptyProjectFilter())

  const reload = useCallback(() => {
    if (!ports.available) return
    const controller = new AbortController()
    ports
      .listProjects()
      .then((list) => {
        if (!controller.signal.aborted) setProjects(list)
      })
      .catch(() => undefined)
    return () => controller.abort()
  }, [ports])

  useEffect(() => {
    const dispose = reload()
    return dispose ?? undefined
  }, [reload])

  const setFilter = useCallback((patch: Partial<ProjectFilter>) => {
    setFilterState((prev) => ({ ...prev, ...patch }))
  }, [])

  const deleteProject = useCallback(
    (projectId: string) => {
      void ports
        .deleteProject(projectId)
        .then(() => reload())
        .catch(() => undefined)
    },
    [ports, reload],
  )

  const filtered = useMemo(() => sortProjects(filterProjects(projects, filter)), [projects, filter])
  const counts = useMemo(() => countByStatus(projects), [projects])

  return {
    projects: filtered,
    counts,
    filter,
    setFilter,
    reload,
    deleteProject,
    unavailable: !ports.available,
  }
}
