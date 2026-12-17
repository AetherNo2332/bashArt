import { useCallback, useEffect, useState } from 'react'
import type { EcommercePorts } from '../model/ports'
import type { EcommerceDraft, EcommerceProjectSummary } from '../model/types'

/**
 * 草稿 / 历史项目读模型：项目列表经端口读取；载入与删除动作失败不抛到视图。
 * 后端未接入（B-06：无 modules/ecommerce）时列表为空，动作全部 disabled。
 */
export interface EcommerceHistoryApi {
  projects: EcommerceProjectSummary[]
  loading: boolean
  reload: () => void
  load: (projectId: string) => Promise<EcommerceDraft | null>
  remove: (projectId: string) => void
  unavailable: boolean
}

export function useEcommerceHistory(ports: EcommercePorts): EcommerceHistoryApi {
  const [projects, setProjects] = useState<EcommerceProjectSummary[]>([])
  const [loading, setLoading] = useState(false)

  const reload = useCallback(() => {
    if (!ports.available) return
    const controller = new AbortController()
    setLoading(true)
    ports.generation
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
  }, [ports])

  useEffect(() => {
    const dispose = reload()
    return dispose ?? undefined
  }, [reload])

  const load = useCallback(
    async (projectId: string): Promise<EcommerceDraft | null> => {
      try {
        return await ports.generation.loadProject(projectId)
      } catch {
        return null
      }
    },
    [ports],
  )

  const remove = useCallback(
    (projectId: string) => {
      void ports.generation
        .deleteProject(projectId)
        .then(() => reload())
        .catch(() => undefined)
    },
    [ports, reload],
  )

  return { projects, loading, reload, load, remove, unavailable: !ports.available }
}
