import { useCallback, useEffect, useRef, useState } from 'react'
import type { RefObject } from 'react'
import type { CanvasViewportApi } from './use-canvas-viewport'
import type { CanvasNode } from '../model/types'
import type { WorldRect } from '../model/geometry'
import { rectFromPoints, screenToWorld } from '../model/geometry'
import {
  applySelectionStrategy,
  nodeIdsHit,
  resolveBlankClickSelection,
  resolveHitMode,
  resolveSelectionStrategy,
  type SelectionStrategy,
} from '../model/selection-strategy'
import { useCanvasStore } from '../model/store'
import { MARQUEE_DRAG_THRESHOLD } from '../model/viewport'

/**
 * 框选：背景左键拖动拉出世界矩形，松开时把**最终选区**交给选择 API。
 *
 * 规则来源：老项目 canvas-selection.ts / use-canvas-selection-controller.ts
 * - 仅左键；空格按住时不进框选（让位给平移）；命中节点的事件交给节点自己；
 * - 拖动阈值 `4/k` 世界坐标；未过阈值视为空白单击：仅 replace 清空，其余策略不清空；
 * - 策略在 pointerdown 按下瞬间锁定（alt→subtract / ctrl|meta→toggle / shift→add / 无→replace），
 *   同时用 store 同步快照初始选区，松手时修饰键变化不影响本次结果；
 * - 命中模式只看 X 方向：向右（含原地）contain（四边全包），向左 intersect（严格相交）；
 * - move / up 走 window 监听，卸载时成对移除；预览只走 setRect（不做 DOM 直写优化）。
 */

export type MarqueeMode = SelectionStrategy

export interface MarqueeApi {
  /** 世界坐标矩形；未在拖动时为 null。 */
  rect: WorldRect | null
  active: boolean
  start(event: React.PointerEvent<HTMLElement>): void
}

interface MarqueeDrag {
  pointerId: number
  start: { x: number; y: number }
  active: boolean
  /** pointerdown 瞬间锁定，松手时修饰键变化不改变它。 */
  strategy: SelectionStrategy
  /** pointerdown 瞬间的 store 同步快照，供最终集合一次性算清。 */
  initialSelection: string[]
}

const NODE_SELECTOR = '[data-node]'

export function useCanvasMarquee(args: {
  containerRef: RefObject<HTMLElement | null>
  viewport: CanvasViewportApi
  nodes: readonly CanvasNode[]
  onSelect: (ids: string[], mode: MarqueeMode) => void
}): MarqueeApi {
  const [rect, setRect] = useState<WorldRect | null>(null)
  const [active, setActive] = useState(false)

  const dragRef = useRef<MarqueeDrag | null>(null)
  const viewportRef = useRef(args.viewport)
  viewportRef.current = args.viewport
  const nodesRef = useRef(args.nodes)
  nodesRef.current = args.nodes
  const onSelectRef = useRef(args.onSelect)
  onSelectRef.current = args.onSelect

  const endDrag = useCallback((event: PointerEvent, commit: boolean) => {
    const drag = dragRef.current
    if (!drag || drag.pointerId !== event.pointerId) return
    dragRef.current = null
    setRect(null)
    setActive(false)
    if (!commit) return

    if (!drag.active) {
      // 空白单击：只有 replace 清空；其余策略回传初始选区快照（不清空）。
      const blank = resolveBlankClickSelection(drag.initialSelection, drag.strategy)
      onSelectRef.current(blank.ids, blank.mode)
      return
    }

    // 以 pointerup 的世界坐标提交最后一帧，方向与命中都取自按下锁定的起点 X。
    const viewport = viewportRef.current
    const world = screenToWorld(viewport.viewport, viewport.origin, {
      clientX: event.clientX,
      clientY: event.clientY,
    })
    const hitMode = resolveHitMode(drag.start.x, world.x)
    const finalRect = rectFromPoints(drag.start, world)
    const hits = nodeIdsHit(nodesRef.current, finalRect, hitMode)
    const finalIds = applySelectionStrategy(drag.initialSelection, hits, drag.strategy)
    onSelectRef.current(finalIds, drag.strategy)
  }, [])

  useEffect(() => {
    const onMove = (event: PointerEvent) => {
      const drag = dragRef.current
      if (!drag || drag.pointerId !== event.pointerId) return
      const viewport = viewportRef.current
      const world = screenToWorld(viewport.viewport, viewport.origin, {
        clientX: event.clientX,
        clientY: event.clientY,
      })
      const threshold = MARQUEE_DRAG_THRESHOLD / viewport.viewport.scale
      if (!drag.active) {
        const beyondX = Math.abs(world.x - drag.start.x) >= threshold
        const beyondY = Math.abs(world.y - drag.start.y) >= threshold
        if (!beyondX && !beyondY) return
        drag.active = true
        setActive(true)
      }
      setRect(rectFromPoints(drag.start, world))
    }
    const onUp = (event: PointerEvent) => endDrag(event, true)
    const onCancel = (event: PointerEvent) => endDrag(event, false)

    window.addEventListener('pointermove', onMove)
    window.addEventListener('pointerup', onUp)
    window.addEventListener('pointercancel', onCancel)
    return () => {
      window.removeEventListener('pointermove', onMove)
      window.removeEventListener('pointerup', onUp)
      window.removeEventListener('pointercancel', onCancel)
    }
  }, [endDrag])

  const start = useCallback((event: React.PointerEvent<HTMLElement>) => {
    if (event.button !== 0) return
    if (viewportRef.current.spaceHeld) return
    const target = event.target as HTMLElement | null
    if (target?.closest?.(NODE_SELECTOR)) return
    const viewport = viewportRef.current
    const world = screenToWorld(viewport.viewport, viewport.origin, {
      clientX: event.clientX,
      clientY: event.clientY,
    })
    // 修饰键与选区都在按下瞬间锁定；store 是同步读，不依赖 React props 的异步更新。
    const strategy = resolveSelectionStrategy(event)
    const initialSelection = [...useCanvasStore.getState().selection]
    dragRef.current = {
      pointerId: event.pointerId,
      start: world,
      active: false,
      strategy,
      initialSelection,
    }
  }, [])

  return { rect, active, start }
}
