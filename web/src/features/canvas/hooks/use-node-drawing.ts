import { useCallback, useRef, useState, type PointerEvent as ReactPointerEvent } from 'react'
import { serializeDrawing, type DrawingPoint, type DrawingStroke } from '../model/drawing'

/** 归一化坐标上界（0..1000）。 */
const MAX_COORD = 1000

interface ActiveStroke {
  pointerId: number
  points: DrawingPoint[]
}

export interface UseNodeDrawingArgs {
  nodeId: string
  /** 已落库笔画（归一化 0..1000）。 */
  strokes: readonly DrawingStroke[]
  locked: boolean
  onCommitDrawing(nodeId: string, value: string): void
}

export interface NodeDrawingHandlers {
  /** 当前未落库的笔画，供 SVG 实时渲染。 */
  activeStroke: DrawingStroke | null
  onPointerDown(event: ReactPointerEvent<HTMLElement>): void
  onPointerMove(event: ReactPointerEvent<HTMLElement>): void
  onPointerUp(event: ReactPointerEvent<HTMLElement>): void
  onPointerCancel(event: ReactPointerEvent<HTMLElement>): void
}

function toNormalized(event: ReactPointerEvent<HTMLElement>): DrawingPoint | null {
  const rect = event.currentTarget.getBoundingClientRect()
  if (rect.width <= 0 || rect.height <= 0) return null
  const x = Math.min(MAX_COORD, Math.max(0, ((event.clientX - rect.left) / rect.width) * MAX_COORD))
  const y = Math.min(MAX_COORD, Math.max(0, ((event.clientY - rect.top) / rect.height) * MAX_COORD))
  return { x, y }
}

/**
 * 节点绘图指针逻辑：元素级 `setPointerCapture` 落笔，归一化 0..1000 坐标序列化成 JSON
 * 交 `onCommitDrawing` 落 `drawing` 字段。不注册任何 `window` / `document` 监听；
 * 笔画解析 / 序列化在 `model/drawing.ts`，本 hook 不碰 DOM 真源。
 */
export function useNodeDrawing(args: UseNodeDrawingArgs): NodeDrawingHandlers {
  const { nodeId, locked, onCommitDrawing } = args
  const activeRef = useRef<ActiveStroke | null>(null)
  const [activeStroke, setActiveStroke] = useState<DrawingStroke | null>(null)
  const strokesRef = useRef(args.strokes)
  strokesRef.current = args.strokes
  const commitRef = useRef(onCommitDrawing)
  commitRef.current = onCommitDrawing

  const finish = useCallback(
    (event: ReactPointerEvent<HTMLElement>, commit: boolean) => {
      const active = activeRef.current
      if (!active || active.pointerId !== event.pointerId) return
      activeRef.current = null
      setActiveStroke(null)
      if (commit && active.points.length > 0) {
        const next = [...strokesRef.current, active.points]
        commitRef.current(nodeId, serializeDrawing(next))
      }
    },
    [nodeId],
  )

  const onPointerDown = useCallback(
    (event: ReactPointerEvent<HTMLElement>) => {
      if (locked || event.button !== 0) return
      const point = toNormalized(event)
      if (!point) return
      event.currentTarget.setPointerCapture(event.pointerId)
      activeRef.current = { pointerId: event.pointerId, points: [point] }
      setActiveStroke([point])
    },
    [locked],
  )

  const onPointerMove = useCallback((event: ReactPointerEvent<HTMLElement>) => {
    const active = activeRef.current
    if (!active || active.pointerId !== event.pointerId) return
    const point = toNormalized(event)
    if (!point) return
    active.points = [...active.points, point]
    setActiveStroke(active.points)
  }, [])

  const onPointerUp = useCallback((event: ReactPointerEvent<HTMLElement>) => finish(event, true), [finish])
  const onPointerCancel = useCallback((event: ReactPointerEvent<HTMLElement>) => finish(event, false), [finish])

  return { activeStroke, onPointerDown, onPointerMove, onPointerUp, onPointerCancel }
}
