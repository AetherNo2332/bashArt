import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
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
 * 加载态：首次加载与每次 reload 期间 `loading` 为 true；失败写入 `error`（错误 message，
 * 重试开始清空）。`stale` 仅在「本次刷新失败且已有上次成功数据」时置位，刷新成功清除；
 * 首次就失败为 false，视图显示错误态而非旧数据。进行中的请求由 AbortController 取消，
 * abort 后回调不写状态。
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
  /** 首次加载与每次 reload 期间为 true；读轴未接入时保持 false。 */
  loading: boolean
  /** 读取失败的错误 message；重试开始清空。未失败为 null。 */
  error: string | null
  /** 本次刷新失败且已有上次成功数据时为 true；首次失败 / 刷新成功均为 false。 */
  stale: boolean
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
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [stale, setStale] = useState(false)
  const lastLoadedRef = useRef<DramaProject[]>([])

  const reload = useCallback(() => {
    if (!projectRead) return
    const controller = new AbortController()
    setLoading(true)
    setError(null)
    setStale(false)
    projectRead
      .listProjects()
      .then((list) => {
        if (controller.signal.aborted) return
        lastLoadedRef.current = list
        setProjects(list)
        setError(null)
        setStale(false)
      })
      .catch((reason: unknown) => {
        if (controller.signal.aborted) return
        setError(reason instanceof Error ? reason.message : null)
        setStale(lastLoadedRef.current.length > 0)
      })
      .finally(() => {
        if (!controller.signal.aborted) setLoading(false)
      })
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
    loading,
    error,
    stale,
    readAvailable: projectRead != null,
    commandAvailable: projectCommand != null,
  }
}
