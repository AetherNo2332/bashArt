import { useCallback, useEffect, useMemo, useRef, useState, type PointerEvent as ReactPointerEvent, type RefObject } from 'react'
import type { Point, PortSide } from '../model/connections'
import { draftPath, findSnapTarget, portAnchor, snapRadiusWorld } from '../model/connections'
import { nodeRect, screenToWorld } from '../model/geometry'
import type { CanvasProjectionStore } from '../model/ports'
import { persistVisualEdges, withVisualEdge, withoutVisualEdge } from '../model/projection'
import { useCanvasStore } from '../model/store'
import type { CanvasNode } from '../model/types'
import type { ViewportController } from '../model/viewport-controller'
import { useFrameScheduler } from './use-frame-scheduler'

/**
 * 连线拖拽状态机（本地视觉投影，不落库、不进 Command；视口/交互通道，设计 §3.1 / §5）。
 *
 * 对齐老 `use-canvas-connection-controller.ts`：
 * - 端口 `pointerdown` 起拖：preventDefault / stopPropagation，记录 pointerId 与起点；
 * - window `pointermove` 只留最新候选指针，经共享帧调度器合帧；帧任务直写草稿 `<path d>`
 *   与端点圆坐标；吸附命中用 live free + `controller.getPose()` 计算；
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

interface InternalDraft extends ConnectionDraft {
  /** 源端口锚点（世界坐标），起拖时锁定，草稿线起点。 */
  origin: Point
}

export interface ConnectionDraftSurface {
  pathRef: RefObject<SVGPathElement | null>
  startCircleRef: RefObject<SVGCircleElement | null>
  endCircleRef: RefObject<SVGCircleElement | null>
}

export interface ConnectionDragApi {
  isConnecting: boolean
  targetNodeId: string | null
  /** 非响应式：供 EdgeLayer 渲染期读取草稿源 / 目标节点做强调（不随帧提交 React）。 */
  draftSourceNodeId: string | null
  draftTargetNodeId: string | null
  surface: ConnectionDraftSurface
  onPortPointerDown(event: ReactPointerEvent<HTMLElement>, nodeId: string, side: PortSide): void
  selectEdge(edgeId: string | null): void
  deleteSelectedEdge(): void
}

interface ConnectionDragArgs {
  controller: ViewportController
  origin: { left: number; top: number }
  projection: CanvasProjectionStore
  accountScope: string
  canvasId: string
}

/** 帧任务在调度器里的注册键（一画布一个 job）。 */
const CONNECTION_SURFACE_TASK = 'connection-draft-surface'

export function useConnectionDrag(args: ConnectionDragArgs): ConnectionDragApi {
  const argsRef = useRef(args)
  argsRef.current = args

  const scheduler = useFrameScheduler()
  const [isConnecting, setIsConnecting] = useState(false)

  const draftRef = useRef<InternalDraft | null>(null)
  const pointerIdRef = useRef<number | null>(null)
  const pendingRef = useRef<{ x: number; y: number } | null>(null)

  const pathRef = useRef<SVGPathElement | null>(null)
  const startCircleRef = useRef<SVGCircleElement | null>(null)
  const endCircleRef = useRef<SVGCircleElement | null>(null)

  const clearSurface = useCallback(() => {
    if (pathRef.current) {
      pathRef.current.setAttribute('d', '')
      pathRef.current.style.display = 'none'
    }
    if (startCircleRef.current) startCircleRef.current.style.display = 'none'
    if (endCircleRef.current) endCircleRef.current.style.display = 'none'
  }, [])

  const writeSurface = useCallback(() => {
    const current = draftRef.current
    const pending = pendingRef.current
    if (!current) return
    const { controller, origin } = argsRef.current
    const pose = controller.getPose()
    const free = pending
      ? screenToWorld(pose, origin, { clientX: pending.x, clientY: pending.y })
      : current.free
    const targetNodeId = findSnapTarget(
      Object.values(useCanvasStore.getState().document.nodes),
      free,
      snapRadiusWorld(pose.scale),
      current.sourceNodeId,
      current.side,
    )
    draftRef.current = { ...current, free, targetNodeId }

    const d = draftPath(current.origin, free, current.side)
    const path = pathRef.current
    if (path) {
      path.setAttribute('d', d)
      path.style.display = ''
    }
    const start = startCircleRef.current
    if (start) {
      start.setAttribute('cx', String(current.origin.x))
      start.setAttribute('cy', String(current.origin.y))
      start.style.display = ''
    }
    const end = endCircleRef.current
    if (end) {
      end.setAttribute('cx', String(free.x))
      end.setAttribute('cy', String(free.y))
      end.style.display = ''
    }
  }, [])

  useEffect(() => {
    const unregister = scheduler.register(CONNECTION_SURFACE_TASK, writeSurface)
    return unregister
  }, [scheduler, writeSurface])

  const onPortPointerDown = useCallback(
    (event: ReactPointerEvent<HTMLElement>, nodeId: string, side: PortSide) => {
      if (event.button !== 0) return
      event.preventDefault()
      event.stopPropagation()
      const { controller, origin } = argsRef.current
      const node = useCanvasStore.getState().document.nodes[nodeId]
      if (!node) return
      const free = screenToWorld(controller.getPose(), origin, {
        clientX: event.clientX,
        clientY: event.clientY,
      })
      pointerIdRef.current = event.pointerId
      draftRef.current = {
        sourceNodeId: nodeId,
        side,
        free,
        targetNodeId: null,
        origin: portAnchor(nodeRect(node), side),
      }
      pendingRef.current = null
      setIsConnecting(true)
      useCanvasStore.getState().setSelectedEdgeId(null)
      scheduler.invalidate()
    },
    [scheduler],
  )

  useEffect(() => {
    const onPointerMove = (event: PointerEvent) => {
      if (pointerIdRef.current !== event.pointerId) return
      pendingRef.current = { x: event.clientX, y: event.clientY }
      scheduler.invalidate()
    }

    const endDraft = (event: PointerEvent) => {
      if (pointerIdRef.current !== event.pointerId) return
      const current = draftRef.current
      pointerIdRef.current = null
      pendingRef.current = null
      if (!current) return
      if (current.targetNodeId !== null && current.targetNodeId !== current.sourceNodeId) {
        const state = useCanvasStore.getState()
        const next = withVisualEdge(state.visualEdges, current.sourceNodeId, current.targetNodeId)
        state.setVisualEdges(next)
        const { projection, accountScope, canvasId } = argsRef.current
        void persistVisualEdges(projection, accountScope, canvasId, next)
      }
      draftRef.current = null
      setIsConnecting(false)
      clearSurface()
    }

    window.addEventListener('pointermove', onPointerMove)
    window.addEventListener('pointerup', endDraft)
    window.addEventListener('pointercancel', endDraft)
    return () => {
      window.removeEventListener('pointermove', onPointerMove)
      window.removeEventListener('pointerup', endDraft)
      window.removeEventListener('pointercancel', endDraft)
    }
  }, [scheduler, clearSurface])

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

  const current = draftRef.current

  return useMemo(
    () => ({
      isConnecting,
      targetNodeId: current?.targetNodeId ?? null,
      draftSourceNodeId: current?.sourceNodeId ?? null,
      draftTargetNodeId: current?.targetNodeId ?? null,
      surface: { pathRef, startCircleRef, endCircleRef },
      onPortPointerDown,
      selectEdge,
      deleteSelectedEdge,
    }),
    // draftRef 非响应式；随 isConnecting 状态变化时重算草稿端点快照（与原返回口径一致）。
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [isConnecting, onPortPointerDown, selectEdge, deleteSelectedEdge],
  )
}
