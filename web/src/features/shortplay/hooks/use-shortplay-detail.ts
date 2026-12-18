import { useCallback, useEffect, useState } from 'react'
import type { ShortplayPorts } from '../model/ports'
import type { ShortplayDetail } from '../model/types'

/**
 * 作品详情读模型：作品 + 分集 + 资产 + 设置经端口读取；本地持有详情与加载态。
 * 后端未接入时详情为空，页面仍完整渲染三标签外壳与空态。
 *
 * 轮询 / 订阅（B-02 eventbus）未接入：不在组件内散落 setInterval，
 * 待后端合同到位后由 Query 层统一管理。
 */
export interface ShortplayDetailApi {
  detail: ShortplayDetail | null
  loading: boolean
  error: string | null
  reload: () => void
  /** 按需进入集画布；端口不可用或失败时返回 null，由视图展示缺口文案。 */
  openEpisodeCanvas: (episodeId: string) => Promise<string | null>
}

export function useShortplayDetail(ports: ShortplayPorts, projectId: string): ShortplayDetailApi {
  const [detail, setDetail] = useState<ShortplayDetail | null>(null)
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState<string | null>(null)

  const reload = useCallback(() => {
    if (!ports.available || projectId === '') return
    const controller = new AbortController()
    setLoading(true)
    setError(null)
    ports.projects
      .getProject(projectId, controller.signal)
      .then((next) => setDetail(next))
      .catch((reason: unknown) => {
        if (controller.signal.aborted) return
        setError(reason instanceof Error ? reason.message : null)
      })
      .finally(() => {
        if (!controller.signal.aborted) setLoading(false)
      })
    return () => controller.abort()
  }, [ports, projectId])

  useEffect(() => {
    const dispose = reload()
    return dispose ?? undefined
  }, [reload])

  const openEpisodeCanvas = useCallback(
    async (episodeId: string) => {
      if (!ports.available) return null
      try {
        const result = await ports.canvas.ensureEpisodeCanvas(projectId, episodeId)
        return result.canvasId
      } catch {
        return null
      }
    },
    [ports, projectId],
  )

  return { detail, loading, error, reload, openEpisodeCanvas }
}
