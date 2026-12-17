import { useCallback, useEffect, useMemo, useState } from 'react'
import type {
  DeleteProjectResult,
  DramaProjectCommandPort,
  DramaProjectReadPort,
} from '../model/ports'
import type { DramaProject, DramaProjectStatus } from '../model/types'
import type { ProjectFilter } from '../model/rules'
import { countByStatus, emptyProjectFilter, filterProjects, sortProjects } from '../model/rules'

/**
 * 短剧列表读模型：项目列表 / 状态筛选 / 关键词经项目读轴读取，本地持有筛选状态。
 * 后端未接入（B-06 drama module 读模型合同）时列表为空，删除动作 disabled。
 *
 * 写动作返回分类结果：未接入轴返回 `unavailable`，真实链路失败由适配器按 reason 分类；
 * 不抛到视图、不吞成 boolean / null（§7.12）。
 */
export interface DramaListApi {
  projects: DramaProject[]
  counts: Record<DramaProjectStatus | 'all', number>
  filter: ProjectFilter
  setFilter: (patch: Partial<ProjectFilter>) => void
  reload: () => void
  deleteProject: (projectId: string) => Promise<DeleteProjectResult>
  /** 项目读轴是否接入；未接入时列表为空、读相关占位 disabled。 */
  readAvailable: boolean
  /** 项目命令轴是否接入；未接入时删除返回 unavailable。 */
  commandAvailable: boolean
}

export function useDramaList(
  projectRead?: DramaProjectReadPort,
  projectCommand?: DramaProjectCommandPort,
): DramaListApi {
  const [projects, setProjects] = useState<DramaProject[]>([])
  const [filter, setFilterState] = useState<ProjectFilter>(emptyProjectFilter())

  const reload = useCallback(() => {
    if (!projectRead) return
    const controller = new AbortController()
    projectRead
      .listProjects()
      .then((list) => {
        if (!controller.signal.aborted) setProjects(list)
      })
      .catch(() => undefined)
    return () => controller.abort()
  }, [projectRead])

  useEffect(() => {
    const dispose = reload()
    return dispose ?? undefined
  }, [reload])

  const setFilter = useCallback((patch: Partial<ProjectFilter>) => {
    setFilterState((prev) => ({ ...prev, ...patch }))
  }, [])

  const deleteProject = useCallback(
    async (projectId: string): Promise<DeleteProjectResult> => {
      if (!projectCommand) return { ok: false, reason: 'unavailable' }
      try {
        const result = await projectCommand.deleteProject(projectId)
        if (result.ok) reload()
        return result
      } catch {
        return { ok: false, reason: 'unknown' }
      }
    },
    [projectCommand, reload],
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
    readAvailable: projectRead != null,
    commandAvailable: projectCommand != null,
  }
}
