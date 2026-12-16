import { useCallback, useEffect, useRef, useState } from 'react'
import type { RefObject } from 'react'
import type { CanvasViewportApi } from './use-canvas-viewport'
import type { CanvasNode } from '../model/types'
import type { WorldRect } from '../model/geometry'
import { nodeIdsWithin, rectFromPoints, screenToWorld } from '../model/geometry'
import { MARQUEE_DRAG_THRESHOLD } from '../model/viewport'

/**
 * 框选：背景左键拖动拉出世界矩形，松开时命中集合交给选择 API。
 *
 * 规则来源：recon §6（191–194）
 * - 仅左键；空格按住时不进框选（让位给平移）；命中节点的事件交给节点自己；
 * - 拖动阈值 `4/k` 世界坐标；未过阈值视为点击 → 清空选择（replace 空集）；
 * - `meta/ctrl/shift` 加入选择，`alt` 减去选择，否则替换；
 * - move / up 走 window 监听，卸载时移除。
 */

export type MarqueeMode = 'replace' | 'add' | 'subtract'

export interface MarqueeApi {
  /** 世界坐标矩形；未在拖动时为 null。 */
  rect: WorldRect | null
  active: boolean
  start(event: React.PointerEvent<HTMLElement>): void
}

interface MarqueeDrag {
  pointerId: number
  start: { x: number; y: number }
  rect: WorldRect | null
  active: boolean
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

  const endDrag = useCallback(
    (event: PointerEvent, commit: boolean) => {
      const drag = dragRef.current
      if (!drag || drag.pointerId !== event.pointerId) return
      dragRef.current = null
      setRect(null)
      setActive(false)
      if (!commit) return
      if (!drag.active || !drag.rect) {
        onSelectRef.current([], 'replace')
        return
      }
      const ids = nodeIdsWithin(nodesRef.current, drag.rect)
      const mode: MarqueeMode = event.altKey
        ? 'subtract'
        : event.metaKey || event.ctrlKey || event.shiftKey
          ? 'add'
          : 'replace'
      onSelectRef.current(ids, mode)
    },
    [],
  )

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
      const next = rectFromPoints(drag.start, world)
      drag.rect = next
      setRect(next)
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
    dragRef.current = { pointerId: event.pointerId, start: world, rect: null, active: false }
  }, [])

  return { rect, active, start }
}
