import { useCallback, useEffect, useRef, useState, type PointerEvent as ReactPointerEvent } from 'react'
import type { AlignmentGuide } from '../model/alignment'
import { nodeRect, unionRects } from '../model/geometry'
import { useCanvasStore } from '../model/store'
import type { CanvasNode } from '../model/types'
import { useCanvasAlignment } from './use-canvas-alignment'

/** 点击判定阈值：屏幕 3px 内视为点击，不提交位移。 */
const DRAG_CLICK_THRESHOLD_PX = 3

interface DragOrigin {
  x: number
  y: number
}

interface DragState {
  pointerId: number
  startClientX: number
  startClientY: number
  origins: Map<string, DragOrigin>
  draggedIds: string[]
  /** 指针按下的那个节点（多选拖拽时与 `draggedIds[0]` 未必同源）。 */
  originId: string
  moved: boolean
  /** 按下时带 shift / meta / ctrl：多选手势，松手不唤出面板（老 selection-controller 同口径）。 */
  modifier: boolean
}

export interface NodeDragApi {
  offsetFor(nodeId: string): { dx: number; dy: number } | undefined
  dragging: boolean
  guides: AlignmentGuide[]
  onPointerDown(event: ReactPointerEvent<HTMLElement>, node: CanvasNode): void
  onPointerMove(event: ReactPointerEvent<HTMLElement>): void
  onPointerUp(event: ReactPointerEvent<HTMLElement>): void
}

function isLocked(node: CanvasNode): boolean {
  return node.fields['locked'] === true
}

/**
 * 节点指针手势：拖动 + 点击。
 *
 * 手势期只跑交互帧偏移（世界增量 = 指针位移 / scale），松手时一次 `onCommit`
 * 把多节点新坐标落同一条命令；吸附位移在帧内叠加到偏移上。
 * **点击与拖动共用同一个 3px 阈值**（`DRAG_CLICK_THRESHOLD_PX`）：未越过阈值即视为点击，
 * 松手回调 `onActivate`；越过阈值即拖动，落盘后同样回调 `onActivate`——老项目的创作面板
 * 就是绑在"最近一次被点/被拖的节点"上（`use-canvas-selection-controller.ts:245`、`:279-287`），
 * 所以两条路径都开面板，只有多选修饰键手势例外（`modifier`）。
 * 锁定节点不可拖；`Escape` 取消（清偏移、不提交、不唤面板）；move / up / 取消监听挂在 window，卸载清理。
 */
export function useNodeDrag(args: {
  scale: number
  nodes: readonly CanvasNode[]
  /** 保留入参形状供装配层传入；拖拽集合在 pointerdown 里从 store 同步锁定，不读这里。 */
  selection: readonly string[]
  onCommit: (moves: Array<{ nodeId: string; x: number; y: number }>) => void
  /** 手势结束（点击或拖动松手）后回传被按下的节点；装配层据此把面板绑到该节点。 */
  onActivate: (nodeId: string) => void
}): NodeDragApi {
  const { compute } = useCanvasAlignment()
  const [dragging, setDragging] = useState(false)
  const [offset, setOffset] = useState<{ dx: number; dy: number } | null>(null)
  const [guides, setGuides] = useState<AlignmentGuide[]>([])

  const dragRef = useRef<DragState | null>(null)
  const offsetRef = useRef<{ dx: number; dy: number } | null>(null)
  const propsRef = useRef(args)
  propsRef.current = args

  const clearDrag = useCallback(() => {
    dragRef.current = null
    offsetRef.current = null
    setDragging(false)
    setOffset(null)
    setGuides([])
  }, [])

  const handleMove = useCallback(
    (pointerId: number, clientX: number, clientY: number) => {
      const drag = dragRef.current
      if (!drag || drag.pointerId !== pointerId) return
      const { scale, nodes } = propsRef.current

      if (!drag.moved) {
        const withinClick =
          Math.abs(clientX - drag.startClientX) <= DRAG_CLICK_THRESHOLD_PX &&
          Math.abs(clientY - drag.startClientY) <= DRAG_CLICK_THRESHOLD_PX
        if (withinClick) return
        drag.moved = true
      }

      const rawDx = (clientX - drag.startClientX) / scale
      const rawDy = (clientY - drag.startClientY) / scale
      const movingRects = drag.draggedIds.map((id) => {
        const node = nodes.find((candidate) => candidate.id === id)
        const base = node ? nodeRect(node) : { x: 0, y: 0, width: 1, height: 1 }
        return { x: base.x + rawDx, y: base.y + rawDy, width: base.width, height: base.height }
      })
      const moving = unionRects(movingRects)
      if (!moving) return

      const others = nodes
        .filter((node) => !drag.draggedIds.includes(node.id))
        .map((node) => nodeRect(node))
      const snap = compute(moving, others)
      const next = { dx: rawDx + snap.dx, dy: rawDy + snap.dy }
      offsetRef.current = next
      setOffset(next)
      setGuides(snap.guides)
    },
    [compute],
  )

  const handleUp = useCallback(
    (pointerId: number) => {
      const drag = dragRef.current
      if (!drag || drag.pointerId !== pointerId) return
      const wasMoved = drag.moved
      const finalOffset = offsetRef.current ?? { dx: 0, dy: 0 }
      const origins = drag.origins
      const originId = drag.originId
      const activator = drag.modifier ? null : propsRef.current.onActivate
      clearDrag()
      if (wasMoved) {
        const moves = drag.draggedIds.map((id) => {
          const origin = origins.get(id) ?? { x: 0, y: 0 }
          return {
            nodeId: id,
            x: Math.round(origin.x + finalOffset.dx),
            y: Math.round(origin.y + finalOffset.dy),
          }
        })
        propsRef.current.onCommit(moves)
      }
      // 点击（未越过阈值）与拖动（已落盘）都以同一个节点收尾。
      activator?.(originId)
    },
    [clearDrag],
  )

  useEffect(() => {
    const onPointerMove = (event: PointerEvent) => handleMove(event.pointerId, event.clientX, event.clientY)
    const onPointerUp = (event: PointerEvent) => handleUp(event.pointerId)
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape' && dragRef.current) clearDrag()
    }
    window.addEventListener('pointermove', onPointerMove)
    window.addEventListener('pointerup', onPointerUp)
    window.addEventListener('keydown', onKeyDown)
    return () => {
      window.removeEventListener('pointermove', onPointerMove)
      window.removeEventListener('pointerup', onPointerUp)
      window.removeEventListener('keydown', onKeyDown)
    }
  }, [handleMove, handleUp, clearDrag])

  const onPointerDown = useCallback(
    (event: ReactPointerEvent<HTMLElement>, node: CanvasNode) => {
      if (event.button !== 0) return
      if (isLocked(node)) return
      // 减选手势（alt）不进入拖动：老 selection-controller 在减选后直接返回，
      // 既不起拖也不唤面板（`use-canvas-selection-controller.ts:194-197`）。
      if (event.altKey) return

      const { nodes } = propsRef.current
      // 按下瞬间锁定拖拽集合：canvas-node 在同一次 pointerdown 里先 `onSelect`（同步写
      // zustand store），若从 propsRef.current.selection 读会拿到尚未重渲染的旧值，导致
      // 成组拖拽集合随 React 批处理时序漂移。`getState()` 同步读、不受批处理影响，
      // 与老项目 handleNodeMouseDown 里一次性算好 dragNodeIds 的口径一致。
      const selection = useCanvasStore.getState().selection
      const selected = new Set(selection)
      const draggedIds = selected.has(node.id)
        ? nodes
            .filter((candidate) => selected.has(candidate.id) && !isLocked(candidate))
            .map((candidate) => candidate.id)
        : [node.id]
      if (draggedIds.length === 0) return

      const origins = new Map<string, DragOrigin>()
      for (const id of draggedIds) {
        const candidate = nodes.find((item) => item.id === id)
        const rect = candidate ? nodeRect(candidate) : { x: 0, y: 0, width: 1, height: 1 }
        origins.set(id, { x: rect.x, y: rect.y })
      }

      dragRef.current = {
        pointerId: event.pointerId,
        startClientX: event.clientX,
        startClientY: event.clientY,
        origins,
        draggedIds,
        originId: node.id,
        moved: false,
        modifier: event.metaKey || event.ctrlKey || event.shiftKey,
      }
      offsetRef.current = null
      setDragging(true)
      setOffset(null)
      setGuides([])
    },
    [],
  )

  const onPointerMove = useCallback(
    (event: ReactPointerEvent<HTMLElement>) => handleMove(event.pointerId, event.clientX, event.clientY),
    [handleMove],
  )

  const onPointerUp = useCallback(
    (event: ReactPointerEvent<HTMLElement>) => handleUp(event.pointerId),
    [handleUp],
  )

  const offsetFor = useCallback(
    (nodeId: string): { dx: number; dy: number } | undefined => {
      if (!offset || !dragRef.current?.draggedIds.includes(nodeId)) return undefined
      return { dx: offset.dx, dy: offset.dy }
    },
    [offset],
  )

  return { offsetFor, dragging, guides, onPointerDown, onPointerMove, onPointerUp }
}
