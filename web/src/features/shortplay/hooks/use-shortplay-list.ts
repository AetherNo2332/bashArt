import { useCallback, useEffect, useState } from 'react'
import type { ShortplayPorts } from '../model/ports'
import type { ShortplayProject } from '../model/types'

/**
 * 作品列表读模型：容器行经端口读取，本地持有筛选 / 删除状态。
 * 后端未接入时列表为空，页面仍完整渲染外壳与空态。
 *
 * 账号切换丢弃旧结果：以 `ports.accountScope` 为依赖重拉；进行中的请求由
 * AbortController 取消，旧回调不写新账号状态。
 */
export interface ShortplayListApi {
  projects: ShortplayProject[]
  loading: boolean
  error: string | null
  reload: () => void
  remove: (projectId: string) => Promise<void>
}

export function useShortplayList(ports: ShortplayPorts): ShortplayListApi {
  const [projects, setProjects] = useState<ShortplayProject[]>([])
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState<string | null>(null)

  const reload = useCallback(() => {
    if (!ports.available) return
    const controller = new AbortController()
    setLoading(true)
    setError(null)
    ports.projects
      .listProjects(controller.signal)
      .then((list) => setProjects(list))
      .catch((reason: unknown) => {
        if (controller.signal.aborted) return
        setError(reason instanceof Error ? reason.message : null)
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

  const remove = useCallback(
    async (projectId: string) => {
      await ports.projects.deleteProject(projectId)
      reload()
    },
    [ports, reload],
  )

  return { projects, loading, error, reload, remove }
}
