import { useCallback, useEffect, useState } from 'react'
import type {
  EcommerceFailure,
  EcommerceProjectPort,
  EcommerceResult,
} from '../model/ports'
import type { EcommerceDraft, EcommerceProjectSummary } from '../model/types'

/**
 * 草稿 / 历史项目读模型：项目列表经端口读取；载入与删除动作返回可分类结果，
 * 不抛到视图、不用 null / boolean 吞失败。
 * 后端未接入（B-06：无 modules/ecommerce）时列表为空，动作全部 disabled。
 */
export interface EcommerceHistoryApi {
  projects: EcommerceProjectSummary[]
  loading: boolean
  reload: () => void
  load: (projectId: string) => Promise<EcommerceResult<EcommerceDraft>>
  remove: (projectId: string) => Promise<EcommerceResult<void>>
  unavailable: boolean
}

const unavailableFailure: EcommerceFailure = { reason: 'unavailable' }

function unknownFailure(reason: unknown): EcommerceFailure {
  return {
    reason: 'unknown',
    message: reason instanceof Error ? reason.message : undefined,
  }
}

export function useEcommerceHistory(project?: EcommerceProjectPort): EcommerceHistoryApi {
  const [projects, setProjects] = useState<EcommerceProjectSummary[]>([])
  const [loading, setLoading] = useState(false)

  const reload = useCallback(() => {
    if (!project) {
      setProjects([])
      setLoading(false)
      return
    }
    const controller = new AbortController()
    setLoading(true)
    project
      .listProjects(controller.signal)
      .then((list) => {
        if (!controller.signal.aborted) setProjects(list)
      })
      .catch(() => {
        // 列表读失败保持上一次结果；缺口由空态文案表达。
      })
      .finally(() => {
        if (!controller.signal.aborted) setLoading(false)
      })
    return () => controller.abort()
  }, [project])

  useEffect(() => {
    const dispose = reload()
    return dispose ?? undefined
  }, [reload])

  const load = useCallback(
    async (projectId: string): Promise<EcommerceResult<EcommerceDraft>> => {
      if (!project) return { ok: false, failure: unavailableFailure }
      try {
        return await project.loadProject(projectId)
      } catch (reason) {
        return { ok: false, failure: unknownFailure(reason) }
      }
    },
    [project],
  )

  const remove = useCallback(
    async (projectId: string): Promise<EcommerceResult<void>> => {
      if (!project) return { ok: false, failure: unavailableFailure }
      try {
        const result = await project.deleteProject(projectId)
        if (result.ok) reload()
        return result
      } catch (reason) {
        return { ok: false, failure: unknownFailure(reason) }
      }
    },
    [project, reload],
  )

  return { projects, loading, reload, load, remove, unavailable: project === undefined }
}
