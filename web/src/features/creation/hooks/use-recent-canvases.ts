import { useCallback, useEffect, useRef, useState } from 'react'
import type { CanvasLibraryPorts, CanvasSummary } from '@/features/canvas'
import { RECENT_CANVAS_LIMIT, selectRecentCanvases } from '../model/recent'

export interface RecentCanvasesApi {
  canvases: CanvasSummary[]
  loading: boolean
  error: boolean
  available: boolean
  reload: () => void
}

/**
 * 首页最近画布投影：仅调用 `CanvasLibraryPorts.read.list`，按 updatedAt 倒序截取。
 * 端口未接线时保持 available=false，不进入加载态也不制造摘要；失败时清空列表并允许重试。
 */
export function useRecentCanvases(
  ports: CanvasLibraryPorts | undefined,
  limit: number = RECENT_CANVAS_LIMIT,
): RecentCanvasesApi {
  const accountScope = ports?.accountScope ?? ''
  const available = ports?.status === 'ready'
  const [canvases, setCanvases] = useState<CanvasSummary[]>([])
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState(false)
  const controllerRef = useRef<AbortController | null>(null)

  const reload = useCallback(() => {
    controllerRef.current?.abort()
    if (!ports || ports.status !== 'ready') {
      setCanvases([])
      setLoading(false)
      setError(false)
      return
    }
    const controller = new AbortController()
    controllerRef.current = controller
    // 账号切换 / 端口重建后先清空旧账号摘要，避免新请求返回前短暂展示上一账号画布。
    setCanvases([])
    setLoading(true)
    setError(false)
    ports.read
      .list(controller.signal)
      .then((list) => {
        if (controller.signal.aborted) return
        setCanvases(selectRecentCanvases(list, limit))
      })
      .catch(() => {
        if (controller.signal.aborted) return
        setCanvases([])
        setError(true)
      })
      .finally(() => {
        if (!controller.signal.aborted) setLoading(false)
      })
  }, [ports, accountScope, limit])

  useEffect(() => {
    reload()
    return () => controllerRef.current?.abort()
  }, [reload])

  return { canvases, loading, error, available, reload }
}
