import {
  useCallback,
  useEffect,
  useRef,
  useState,
  type PointerEvent as ReactPointerEvent,
  type RefObject,
} from 'react'
import type { AlignmentGuide } from '../model/alignment'
import { nodeRect, unionRects, type WorldRect } from '../model/geometry'
import { buildSpatialGrid } from '../model/spatial-grid'
import { useCanvasStore } from '../model/store'
import type { CanvasNode } from '../model/types'
import type { ViewportController } from '../model/viewport-controller'
import { useFrameScheduler } from './use-frame-scheduler'
import { useCanvasAlignment } from './use-canvas-alignment'

/** 点击判定阈值：屏幕 3px 内视为点击，不提交位移。 */
const DRAG_CLICK_THRESHOLD_PX = 3

/** 帧任务在调度器里的注册键（一画布一个 job）。 */
const DRAG_SURFACE_TASK = 'node-drag-surface'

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
  /** 对齐线元素引用（SelectionLayer 常驻元素，帧任务直写位置 / 显隐）。 */
  guideXRef: RefObject<HTMLDivElement | null>
  guideYRef: RefObject<HTMLDivElement | null>
  onPointerDown(event: ReactPointerEvent<HTMLElement>, node: CanvasNode): void
  onPointerMove(event: ReactPointerEvent<HTMLElement>): void
  onPointerUp(event: ReactPointerEvent<HTMLElement>): void
}

function isLocked(node: CanvasNode): boolean {
  return node.fields['locked'] === true
}

interface LiveDrag {
  offset: { dx: number; dy: number } | null
  guides: AlignmentGuide[]
}

/**
 * 节点指针手势：拖动 + 点击（视口/交互通道，设计 §3.1 / §5）。
 *
 * 手势期 live 值（偏移 / 对齐线 / 候选指针）全部放 ref，不进 React state；帧任务经
 * 共享调度器把偏移直写到被拖节点元素 transform、对齐线元素与浮动面板锚点。
 * `pointerup` 一次 `onCommit(moves)` 提交世界坐标纯值；`pointercancel` / `Escape` 中止并清理。
 *
 * **点击与拖动共用同一个 3px 阈值**（`DRAG_CLICK_THRESHOLD_PX`）：未越过阈值即视为点击，
 * 松手回调 `onActivate`；越过阈值即拖动，落盘后同样回调 `onActivate`——老项目的创作面板
 * 就是绑在"最近一次被点/被拖的节点"上，所以两条路径都开面板，只有多选修饰键手势例外。
 * 锁定节点不可拖；编辑框内输入不触发拖拽的既有判断由调用方选择器排除。
 */
export function useNodeDrag(args: {
  controller: ViewportController
  nodes: readonly CanvasNode[]
  /** 保留入参形状供装配层传入；拖拽集合在 pointerdown 里从 store 同步锁定，不读这里。 */
  selection: readonly string[]
  onCommit: (moves: Array<{ nodeId: string; x: number; y: number }>) => void
  /** 手势结束（点击或拖动松手）后回传被按下的节点；装配层据此把面板绑到该节点。 */
  onActivate: (nodeId: string) => void
}): NodeDragApi {
  const { compute } = useCanvasAlignment()
  const scheduler = useFrameScheduler()

  const [dragging, setDragging] = useState(false)

  const dragRef = useRef<DragState | null>(null)
  const offsetRef = useRef<{ dx: number; dy: number } | null>(null)
  const guidesRef = useRef<AlignmentGuide[]>([])
  const pendingRef = useRef<{ x: number; y: number } | null>(null)
  const nodeElCache = useRef(new Map<string, HTMLElement>())
  const panelElRef = useRef<HTMLElement | null>(null)

  const guideXRef = useRef<HTMLDivElement | null>(null)
  const guideYRef = useRef<HTMLDivElement | null>(null)

  const propsRef = useRef(args)
  propsRef.current = args
  const nodesRef = useRef(args.nodes)
  nodesRef.current = args.nodes
  const gridRef = useRef<{
    nodes: readonly CanvasNode[]
    grid: ReturnType<typeof buildSpatialGrid>
  } | null>(null)

  const candidatesFor = (moving: WorldRect): CanvasNode[] => {
    const nodes = nodesRef.current
    if (!gridRef.current || gridRef.current.nodes !== nodes) {
      gridRef.current = { nodes, grid: buildSpatialGrid(nodes) }
    }
    const ids = gridRef.current.grid.queryRect(moving)
    return ids
      .map((id) => nodes.find((item) => item.id === id))
      .filter((item): item is CanvasNode => item !== undefined)
  }

  const nodeEl = (id: string): HTMLElement | null => {
    const cached = nodeElCache.current.get(id)
    if (cached && cached.isConnected) return cached
    const el =
      typeof document !== 'undefined'
        ? (document.querySelector(`[data-node-id="${id}"]`) as HTMLElement | null)
        : null
    if (el) nodeElCache.current.set(id, el)
    return el
  }

  const resolvePanel = (): HTMLElement | null => {
    if (panelElRef.current && panelElRef.current.isConnected) return panelElRef.current
    panelElRef.current =
      typeof document !== 'undefined'
        ? (document.querySelector('[data-node-panel]') as HTMLElement | null)
        : null
    return panelElRef.current
  }

  const applyGuide = (el: HTMLDivElement | null, guide: AlignmentGuide | undefined) => {
    if (!el) return
    if (!guide) {
      el.style.display = 'none'
      return
    }
    if (guide.orientation === 'x') {
      el.style.left = `${guide.position}px`
      el.style.top = `${guide.start}px`
      el.style.width = '1px'
      el.style.height = `${guide.end - guide.start}px`
    } else {
      el.style.top = `${guide.position}px`
      el.style.left = `${guide.start}px`
      el.style.height = '1px'
      el.style.width = `${guide.end - guide.start}px`
    }
    el.style.display = ''
  }

  /** 由最新候选指针同步 live 偏移与对齐线（帧任务与松手兜底各调一次，同帧最多一次）。 */
  const computeLive = (): LiveDrag => {
    const drag = dragRef.current
    const pending = pendingRef.current
    if (!drag) return { offset: offsetRef.current, guides: guidesRef.current }
    if (!pending) return { offset: offsetRef.current, guides: guidesRef.current }

    if (!drag.moved) {
      const withinClick =
        Math.abs(pending.x - drag.startClientX) <= DRAG_CLICK_THRESHOLD_PX &&
        Math.abs(pending.y - drag.startClientY) <= DRAG_CLICK_THRESHOLD_PX
      if (withinClick) return { offset: null, guides: [] }
      drag.moved = true
    }

    const pose = propsRef.current.controller.getPose()
    const scale = pose.scale > 0 ? pose.scale : 1
    const rawDx = (pending.x - drag.startClientX) / scale
    const rawDy = (pending.y - drag.startClientY) / scale
    const nodes = nodesRef.current
    const movingRects = drag.draggedIds.map((id) => {
      const node = nodes.find((candidate) => candidate.id === id)
      const base = node ? nodeRect(node) : { x: 0, y: 0, width: 1, height: 1 }
      return { x: base.x + rawDx, y: base.y + rawDy, width: base.width, height: base.height }
    })
    const moving = unionRects(movingRects)
    if (!moving) return { offset: offsetRef.current, guides: guidesRef.current }

    const others = candidatesFor(moving)
      .filter((node) => !drag.draggedIds.includes(node.id))
      .map((node) => nodeRect(node))
    const snap = compute(moving, others)
    return {
      offset: { dx: rawDx + snap.dx, dy: rawDy + snap.dy },
      guides: snap.guides,
    }
  }

  const writeGesture = useCallback(() => {
    const drag = dragRef.current
    if (!drag) return
    const offset = offsetRef.current
    for (const id of drag.draggedIds) {
      const el = nodeEl(id)
      if (!el) continue
      if (offset) {
        el.style.transform = `translate3d(${offset.dx}px, ${offset.dy}px, 0)`
      } else {
        el.style.transform = ''
      }
    }

    const guides = guidesRef.current
    applyGuide(guideXRef.current, guides.find((guide) => guide.orientation === 'x'))
    applyGuide(guideYRef.current, guides.find((guide) => guide.orientation === 'y'))

    const panel = resolvePanel()
    if (panel) {
      if (!offset) {
        panel.style.transform = ''
      } else {
        const pose = propsRef.current.controller.getPose()
        panel.style.transform = `translate3d(${offset.dx * pose.scale}px, ${offset.dy * pose.scale}px, 0)`
      }
    }
  }, [])

  const clearDrag = useCallback((commit: boolean) => {
    const drag = dragRef.current
    if (!drag) return
    const finalOffset = offsetRef.current ?? { dx: 0, dy: 0 }
    const origins = drag.origins
    const originId = drag.originId
    const wasMoved = drag.moved
    const modifier = drag.modifier

    for (const id of drag.draggedIds) {
      const el = nodeElCache.current.get(id)
      if (el) el.style.transform = ''
    }
    const panel = panelElRef.current
    if (panel) panel.style.transform = ''
    applyGuide(guideXRef.current, undefined)
    applyGuide(guideYRef.current, undefined)

    dragRef.current = null
    offsetRef.current = null
    guidesRef.current = []
    pendingRef.current = null
    setDragging(false)

    if (!commit) return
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
    if (!modifier) propsRef.current.onActivate(originId)
  }, [])

  const handleUp = useCallback(
    (pointerId: number) => {
      const drag = dragRef.current
      if (!drag || drag.pointerId !== pointerId) return
      // 兜底：末帧可能尚未 flush，松手前同步一次 live 值，保证提交负载与现状一致。
      const live = computeLive()
      offsetRef.current = live.offset
      guidesRef.current = live.guides
      clearDrag(true)
    },
    [clearDrag],
  )

  useEffect(() => {
    const onPointerMove = (event: PointerEvent) => {
      if (!dragRef.current || dragRef.current.pointerId !== event.pointerId) return
      pendingRef.current = { x: event.clientX, y: event.clientY }
      scheduler.invalidate()
    }
    const onPointerUp = (event: PointerEvent) => handleUp(event.pointerId)
    const onPointerCancel = (event: PointerEvent) => {
      if (dragRef.current?.pointerId === event.pointerId) clearDrag(false)
    }
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape' && dragRef.current) clearDrag(false)
    }
    window.addEventListener('pointermove', onPointerMove)
    window.addEventListener('pointerup', onPointerUp)
    window.addEventListener('pointercancel', onPointerCancel)
    window.addEventListener('keydown', onKeyDown)
    return () => {
      window.removeEventListener('pointermove', onPointerMove)
      window.removeEventListener('pointerup', onPointerUp)
      window.removeEventListener('pointercancel', onPointerCancel)
      window.removeEventListener('keydown', onKeyDown)
    }
  }, [handleUp, clearDrag, scheduler])

  // 帧任务：读 live refs，把偏移 / 对齐线 / 面板锚点直写 DOM（不通知 React）。
  useEffect(() => {
    const job = () => {
      if (!dragRef.current) return
      const live = computeLive()
      offsetRef.current = live.offset
      guidesRef.current = live.guides
      writeGesture()
    }
    const unregister = scheduler.register(DRAG_SURFACE_TASK, job)
    return unregister
  }, [scheduler, writeGesture])

  const onPointerDown = useCallback(
    (event: ReactPointerEvent<HTMLElement>, node: CanvasNode) => {
      if (event.button !== 0) return
      if (isLocked(node)) return
      // 减选手势（alt）不进入拖动：老 selection-controller 在减选后直接返回，
      // 既不起拖也不唤面板。
      if (event.altKey) return

      const { nodes } = propsRef.current
      // 按下瞬间锁定拖拽集合：canvas-node 在同一次 pointerdown 里先 `onSelect`（同步写
      // zustand store），若从 propsRef.current.selection 读会拿到尚未重渲染的旧值，导致
      // 成组拖拽集合随 React 批处理时序漂移。`getState()` 同步读、不受批处理影响。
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
      guidesRef.current = []
      pendingRef.current = null
      setDragging(true)
    },
    [],
  )

  const onPointerMove = useCallback(
    (event: ReactPointerEvent<HTMLElement>) => {
      if (!dragRef.current || dragRef.current.pointerId !== event.pointerId) return
      pendingRef.current = { x: event.clientX, y: event.clientY }
      scheduler.invalidate()
    },
    [scheduler],
  )

  const onPointerUp = useCallback(
    (event: ReactPointerEvent<HTMLElement>) => handleUp(event.pointerId),
    [handleUp],
  )

  const offsetFor = useCallback(
    (nodeId: string): { dx: number; dy: number } | undefined => {
      if (!dragRef.current?.draggedIds.includes(nodeId)) return undefined
      return offsetRef.current ?? undefined
    },
    [],
  )

  return { offsetFor, dragging, guideXRef, guideYRef, onPointerDown, onPointerMove, onPointerUp }
}
