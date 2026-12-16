import { useEffect, useMemo, useRef } from 'react'
import type { PointerEvent as ReactPointerEvent } from 'react'
import { useT } from '@/i18n/react'
import { Tooltip } from '@/shared/ui/tooltip'
import type { CanvasNode } from '../model/types'
import type { Size, WorldRect } from '../model/geometry'
import { boundsOfNodes, nodeRect, unionRects } from '../model/geometry'
import type { ViewportState } from '../model/viewport'

/**
 * 小地图：canvas 2d 绘制节点缩略方块 + 当前视口框。
 *
 * 规则来源：recon §4.5（125–128）
 * - 尺寸 240×160，右下角浮层，cursor-crosshair；
 * - 世界范围 = 节点包围盒 ∪ 当前视口世界矩形，留 10% 边距；
 * - 视口框可拖（回调传世界增量），点击空白把视口居中到该世界点；
 * - 颜色一律从 `--canvas-*` 变量读取，不写色值字面量。
 */

const MINIMAP_WIDTH = 240
const MINIMAP_HEIGHT = 160
const BOUNDS_PADDING_RATIO = 0.1
const VIEWPORT_FRAME_LINE = 1.5

function viewportWorldRect(viewport: ViewportState, size: Size): WorldRect | null {
  if (size.width <= 0 || size.height <= 0 || viewport.scale <= 0) return null
  return {
    x: -viewport.x / viewport.scale,
    y: -viewport.y / viewport.scale,
    width: size.width / viewport.scale,
    height: size.height / viewport.scale,
  }
}

function paddedBounds(bounds: WorldRect): WorldRect {
  const padX = bounds.width * BOUNDS_PADDING_RATIO
  const padY = bounds.height * BOUNDS_PADDING_RATIO
  return {
    x: bounds.x - padX,
    y: bounds.y - padY,
    width: bounds.width + padX * 2,
    height: bounds.height + padY * 2,
  }
}

function worldBounds(nodes: readonly CanvasNode[], viewport: ViewportState, size: Size): WorldRect {
  const rects: WorldRect[] = []
  const nodeBounds = boundsOfNodes(nodes)
  if (nodeBounds) rects.push(nodeBounds)
  const vpRect = viewportWorldRect(viewport, size)
  if (vpRect) rects.push(vpRect)
  const union = unionRects(rects)
  return union ? paddedBounds(union) : { x: -500, y: -500, width: 1000, height: 1000 }
}

export function CanvasMiniMap(props: {
  nodes: readonly CanvasNode[]
  selection: readonly string[]
  viewport: ViewportState
  containerSize: Size
  /** 主题签名：canvas 2d 读到的 CSS 变量不会自动重绘，主题切换要显式重画一次。 */
  themeSignature: string
  onDragViewport: (dxWorld: number, dyWorld: number) => void
  onCenterAt: (world: { x: number; y: number }) => void
}) {
  const t = useT()
  const canvasRef = useRef<HTMLCanvasElement | null>(null)
  const containerRef = useRef<HTMLDivElement | null>(null)
  const dragRef = useRef<{ lastX: number; lastY: number } | null>(null)

  const onDragViewportRef = useRef(props.onDragViewport)
  onDragViewportRef.current = props.onDragViewport
  const onCenterAtRef = useRef(props.onCenterAt)
  onCenterAtRef.current = props.onCenterAt

  const mapping = useMemo(() => {
    const bounds = worldBounds(props.nodes, props.viewport, props.containerSize)
    const scale = Math.min(
      MINIMAP_WIDTH / Math.max(1, bounds.width),
      MINIMAP_HEIGHT / Math.max(1, bounds.height),
    )
    const offsetX = (MINIMAP_WIDTH - bounds.width * scale) / 2 - bounds.x * scale
    const offsetY = (MINIMAP_HEIGHT - bounds.height * scale) / 2 - bounds.y * scale
    return {
      toMap: (wx: number, wy: number) => ({ x: wx * scale + offsetX, y: wy * scale + offsetY }),
      toWorld: (mx: number, my: number) => ({
        x: (mx - offsetX) / scale + bounds.x,
        y: (my - offsetY) / scale + bounds.y,
      }),
    }
  }, [props.nodes, props.viewport, props.containerSize])

  useEffect(() => {
    const canvas = canvasRef.current
    if (!canvas) return
    const dpr = window.devicePixelRatio || 1
    canvas.width = MINIMAP_WIDTH * dpr
    canvas.height = MINIMAP_HEIGHT * dpr
    const ctx = canvas.getContext('2d')
    if (!ctx) return
    ctx.setTransform(dpr, 0, 0, dpr, 0, 0)
    ctx.clearRect(0, 0, MINIMAP_WIDTH, MINIMAP_HEIGHT)

    const styles = getComputedStyle(document.documentElement)
    const strokeNode = styles.getPropertyValue('--canvas-panel-stroke').trim()
    const strokeActive = styles.getPropertyValue('--canvas-node-active-stroke').trim()
    const fillSelection = styles.getPropertyValue('--canvas-selection-fill').trim()
    const strokeSelection = styles.getPropertyValue('--canvas-selection-stroke').trim()

    const selected = new Set(props.selection)
    for (const node of props.nodes) {
      const rect = nodeRect(node)
      const a = mapping.toMap(rect.x, rect.y)
      const b = mapping.toMap(rect.x + rect.width, rect.y + rect.height)
      ctx.strokeStyle = selected.has(node.id) ? strokeActive : strokeNode
      ctx.lineWidth = 1
      ctx.strokeRect(a.x, a.y, b.x - a.x, b.y - a.y)
    }

    const vpRect = viewportWorldRect(props.viewport, props.containerSize)
    if (vpRect) {
      const a = mapping.toMap(vpRect.x, vpRect.y)
      const b = mapping.toMap(vpRect.x + vpRect.width, vpRect.y + vpRect.height)
      ctx.fillStyle = fillSelection
      ctx.fillRect(a.x, a.y, b.x - a.x, b.y - a.y)
      ctx.strokeStyle = strokeSelection
      ctx.lineWidth = VIEWPORT_FRAME_LINE
      ctx.strokeRect(a.x, a.y, b.x - a.x, b.y - a.y)
    }
  }, [mapping, props.nodes, props.selection, props.viewport, props.containerSize, props.themeSignature])

  const localPoint = (event: ReactPointerEvent<HTMLElement>) => {
    const rect = containerRef.current?.getBoundingClientRect()
    if (!rect) return null
    return { mx: event.clientX - rect.left, my: event.clientY - rect.top }
  }

  const onPointerDown = (event: ReactPointerEvent<HTMLElement>) => {
    const point = localPoint(event)
    if (!point) return
    const world = mapping.toWorld(point.mx, point.my)
    const vpRect = viewportWorldRect(props.viewport, props.containerSize)
    const inside =
      vpRect !== null &&
      world.x >= vpRect.x &&
      world.x <= vpRect.x + vpRect.width &&
      world.y >= vpRect.y &&
      world.y <= vpRect.y + vpRect.height
    event.currentTarget.setPointerCapture(event.pointerId)
    if (inside) {
      dragRef.current = { lastX: world.x, lastY: world.y }
    } else {
      onCenterAtRef.current(world)
    }
  }

  const onPointerMove = (event: ReactPointerEvent<HTMLElement>) => {
    const drag = dragRef.current
    if (!drag) return
    const point = localPoint(event)
    if (!point) return
    const world = mapping.toWorld(point.mx, point.my)
    onDragViewportRef.current(world.x - drag.lastX, world.y - drag.lastY)
    drag.lastX = world.x
    drag.lastY = world.y
  }

  const endDrag = () => {
    dragRef.current = null
  }

  return (
    <Tooltip label={t('canvas.minimap.hint')}>
      <div
        ref={containerRef}
        data-canvas-minimap
        className="surface-float absolute bottom-inset-y right-inset-x z-panel cursor-crosshair overflow-hidden rounded-2xl"
        style={{ width: MINIMAP_WIDTH, height: MINIMAP_HEIGHT }}
        onPointerDown={onPointerDown}
        onPointerMove={onPointerMove}
        onPointerUp={endDrag}
        onPointerCancel={endDrag}
      >
        <canvas
          ref={canvasRef}
          aria-label={t('canvas.a11y.minimap')}
          className="block size-full"
          width={MINIMAP_WIDTH}
          height={MINIMAP_HEIGHT}
        />
      </div>
    </Tooltip>
  )
}
