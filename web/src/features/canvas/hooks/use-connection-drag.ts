import { useCallback, useEffect, useRef, useState, type PointerEvent as ReactPointerEvent } from 'react'
import type { Point, PortSide } from '../model/connections'
import { findSnapTarget, snapRadiusWorld } from '../model/connections'
import { screenToWorld } from '../model/geometry'
import type { CanvasProjectionStore } from '../model/ports'
import { persistVisualEdges, withVisualEdge, withoutVisualEdge } from '../model/projection'
import { useCanvasStore } from '../model/store'
import type { CanvasNode } from '../model/types'

/**
 * 连线拖拽状态机（本地视觉投影，不落库、不进 Command）。
 *
 * 对齐老 `use-canvas-connection-controller.ts`：
 * - 端口 `pointerdown` 起拖：preventDefault / stopPropagation，记录 pointerId 与起点；
 * - window `pointermove` 只留最新事件，rAF 每帧 flush（老 :822-828 合帧）；
 * - 吸附半径 56/k（k 下限 0.05）；松手命中可连且非自连 → 写本地投影；
 * - 空白 / 不可连投递只取消草稿；新建节点菜单见 DEBT-C-01。
 *
 * // DEBT-C-07（硬门禁）：松手只写本地视觉投影，**没有**物化成槽位的落库路径；
 * `edges` 不落库、不进 Command，刷新即丢。UI 不得把它伪装成已持久化。
 *
 * 全局监听成对挂载卸载；本 hook 不持有兄弟节点实例，不碰 transport / 导出 / 快照。
 */

export interface ConnectionDraft {
  sourceNodeId: string
  side: PortSide
  free: Point
  targetNodeId: string | null
}

export interface ConnectionDragApi {
  draft: ConnectionDraft | null
  targetNodeId: string | null
  isConnecting: boolean
  selectedEdgeId: string | null
  onPortPointerDown(event: ReactPointerEvent<HTMLElement>, nodeId: string, side: PortSide): void
  selectEdge(edgeId: string | null): void
  deleteSelectedEdge(): void
}

interface ConnectionDragArgs {
  nodes: readonly CanvasNode[]
  viewport: { x: number; y: number; scale: number }
  origin: { left: number; top: number }
  projection: CanvasProjectionStore
  accountScope: string
  canvasId: string
}

export function useConnectionDrag(args: ConnectionDragArgs): ConnectionDragApi {
  const argsRef = useRef(args)
  argsRef.current = args

  const [draft, setDraft] = useState<ConnectionDraft | null>(null)
  const draftRef = useRef<ConnectionDraft | null>(null)
  const pointerIdRef = useRef<number | null>(null)
  const frameRef = useRef<number | null>(null)
  const pendingRef = useRef<{ x: number; y: number } | null>(null)

  const patchDraft = useCallback((next: ConnectionDraft | null) => {
    draftRef.current = next
    setDraft(next)
  }, [])

  const onPortPointerDown = useCallback(
    (event: ReactPointerEvent<HTMLElement>, nodeId: string, side: PortSide) => {
      if (event.button !== 0) return
      event.preventDefault()
      event.stopPropagation()
      const { nodes, viewport, origin } = argsRef.current
      const node = nodes.find((candidate) => candidate.id === nodeId)
      if (!node) return
      const free = screenToWorld(viewport, origin, {
        clientX: event.clientX,
        clientY: event.clientY,
      })
      pointerIdRef.current = event.pointerId
      patchDraft({ sourceNodeId: nodeId, side, free, targetNodeId: null })
      useCanvasStore.getState().setSelectedEdgeId(null)
    },
    [patchDraft],
  )

  useEffect(() => {
    const flush = () => {
      frameRef.current = null
      const pending = pendingRef.current
      pendingRef.current = null
      const current = draftRef.current
      if (!pending || !current) return
      const { nodes, viewport, origin } = argsRef.current
      const free = screenToWorld(viewport, origin, { clientX: pending.x, clientY: pending.y })
      const targetNodeId = findSnapTarget(
        nodes,
        free,
        snapRadiusWorld(viewport.scale),
        current.sourceNodeId,
        current.side,
      )
      patchDraft({ ...current, free, targetNodeId })
    }

    const onPointerMove = (event: PointerEvent) => {
      if (pointerIdRef.current !== event.pointerId) return
      pendingRef.current = { x: event.clientX, y: event.clientY }
      if (frameRef.current === null) frameRef.current = requestAnimationFrame(flush)
    }

    const endDraft = (event: PointerEvent) => {
      if (pointerIdRef.current !== event.pointerId) return
      const current = draftRef.current
      pointerIdRef.current = null
      if (frameRef.current !== null) {
        cancelAnimationFrame(frameRef.current)
        frameRef.current = null
      }
      pendingRef.current = null
      if (!current) return
      if (current.targetNodeId !== null && current.targetNodeId !== current.sourceNodeId) {
        const state = useCanvasStore.getState()
        const next = withVisualEdge(state.visualEdges, current.sourceNodeId, current.targetNodeId)
        state.setVisualEdges(next)
        const { projection, accountScope, canvasId } = argsRef.current
        void persistVisualEdges(projection, accountScope, canvasId, next)
      }
      patchDraft(null)
    }

    window.addEventListener('pointermove', onPointerMove)
    window.addEventListener('pointerup', endDraft)
    window.addEventListener('pointercancel', endDraft)
    return () => {
      window.removeEventListener('pointermove', onPointerMove)
      window.removeEventListener('pointerup', endDraft)
      window.removeEventListener('pointercancel', endDraft)
    }
  }, [patchDraft])

  const selectedEdgeId = useCanvasStore((state) => state.selectedEdgeId)

  const selectEdge = useCallback((edgeId: string | null) => {
    useCanvasStore.getState().setSelectedEdgeId(edgeId)
  }, [])

  const deleteSelectedEdge = useCallback(() => {
    const state = useCanvasStore.getState()
    const id = state.selectedEdgeId
    if (id === null) return
    const next = withoutVisualEdge(state.visualEdges, id)
    state.setVisualEdges(next)
    state.setSelectedEdgeId(null)
    const { projection, accountScope, canvasId } = argsRef.current
    void persistVisualEdges(projection, accountScope, canvasId, next)
  }, [])

  return {
    draft,
    targetNodeId: draft?.targetNodeId ?? null,
    isConnecting: draft !== null,
    selectedEdgeId,
    onPortPointerDown,
    selectEdge,
    deleteSelectedEdge,
  }
}
