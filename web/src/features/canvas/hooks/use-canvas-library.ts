import { useCallback, useEffect, useRef, useState } from 'react'
import type {
  CanvasCreateResult,
  CanvasSummary,
  CanvasWriteResult,
} from '../model/library'
import type { CanvasLibraryPorts } from '../model/ports'

/**
 * 画布目录列表读模型：经端口读取摘要，本地持有加载 / 错误状态与命令结果分类。
 *
 * - 账号切换（`ports.accountScope` 变化）或 reload 时重拉；进行中的请求由
 *   AbortController 取消，旧回调不写新账号状态；
 * - `available=false` 时清空列表、不进入加载态；
 * - 命令异常统一归为 `unknown`，不抛到视图；写操作不返回 boolean / null。
 */
export interface CanvasLibraryApi {
  canvases: CanvasSummary[]
  loading: boolean
  error: string | null
  available: boolean
  reload: () => void
  createCanvas: (title: string) => Promise<CanvasCreateResult>
  renameCanvas: (canvasId: string, title: string) => Promise<CanvasWriteResult>
  deleteCanvas: (canvasId: string) => Promise<CanvasWriteResult>
}

export function useCanvasLibrary(ports: CanvasLibraryPorts): CanvasLibraryApi {
  const [canvases, setCanvases] = useState<CanvasSummary[]>([])
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const controllerRef = useRef<AbortController | null>(null)

  const reload = useCallback(() => {
    if (ports.status !== 'ready') {
      controllerRef.current?.abort()
      setCanvases([])
      setError(null)
      setLoading(false)
      return
    }

    controllerRef.current?.abort()
    const controller = new AbortController()
    controllerRef.current = controller
    setLoading(true)
    setError(null)

    ports.read
      .list(controller.signal)
      .then((list) => {
        if (controller.signal.aborted) return
        setCanvases(list)
      })
      .catch((reason: unknown) => {
        if (controller.signal.aborted) return
        setError(reason instanceof Error ? reason.message : null)
      })
      .finally(() => {
        if (!controller.signal.aborted) setLoading(false)
      })
  }, [ports])

  useEffect(() => {
    reload()
    return () => controllerRef.current?.abort()
  }, [reload])

  const createCanvas = useCallback(
    async (title: string): Promise<CanvasCreateResult> => {
      const trimmed = title.trim()
      if (!trimmed) return { ok: false, reason: 'invalid' }
      try {
        const result = await ports.command.create(trimmed)
        if (result.ok) reload()
        return result
      } catch {
        return { ok: false, reason: 'unknown' }
      }
    },
    [ports, reload],
  )

  const renameCanvas = useCallback(
    async (canvasId: string, title: string): Promise<CanvasWriteResult> => {
      const trimmed = title.trim()
      if (!trimmed) return { ok: false, reason: 'invalid' }
      try {
        const result = await ports.command.rename(canvasId, trimmed)
        if (result.ok) reload()
        return result
      } catch {
        return { ok: false, reason: 'unknown' }
      }
    },
    [ports, reload],
  )

  const deleteCanvas = useCallback(
    async (canvasId: string): Promise<CanvasWriteResult> => {
      try {
        const result = await ports.command.remove(canvasId)
        if (result.ok) reload()
        return result
      } catch {
        return { ok: false, reason: 'unknown' }
      }
    },
    [ports, reload],
  )

  return {
    canvases,
    loading,
    error,
    available: ports.status === 'ready',
    reload,
    createCanvas,
    renameCanvas,
    deleteCanvas,
  }
}
