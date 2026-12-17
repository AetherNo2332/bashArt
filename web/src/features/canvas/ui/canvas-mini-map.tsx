import { useEffect, useRef, useSyncExternalStore } from 'react'
import type { PointerEvent as ReactPointerEvent } from 'react'
import { useT } from '@/i18n/react'
import { Tooltip } from '@/shared/ui/tooltip'
import type { CanvasNode } from '../model/types'
import type { Size, WorldRect } from '../model/geometry'
import { boundsOfNodes, nodeRect } from '../model/geometry'
import {
  MINIMAP_HEIGHT,
  MINIMAP_WIDTH,
  isViewportInside,
  minimapBounds,
  minimapMapping,
  viewportWorldRect,
  type MinimapMapping,
} from '../model/minimap'
import type { ViewportController } from '../model/viewport-controller'
import { activePerfMetrics } from '../model/perf-metrics'
import { useFrameScheduler } from '../hooks/use-frame-scheduler'

/**
 * 小地图分层（设计 §6 / D3 / D8）：
 *
 * - **静态底图 canvas**（240×160×dpr）：节点缩略方块 + 选中态。仅在
 *   `nodes / selection / themeSignature` 变化，或视口走出缓存包围盒（`minimapBounds`
 *   重新适配）时重画；主题色从 `getComputedStyle` 读取后按主题签名缓存，不在每次绘制里读。
 * - **视口框 DOM 元素**：叠加在 canvas 上；帧任务用 `controller.getPose()` + 当前 mapping
 *   写 `style.left/top/width/height`。平移/缩放期间静态 canvas 零重画，React 不因 live
 *   pose 重渲染（只订阅 committed，用于触发重适配判定）。
 * - **指针交互**：命中视口框 → `beginGesture('minimap')` + live 平移，`pointerup/
 *   pointercancel` → `endGesture()` 一次提交；点空白 → `onCenterAt`（离散提交）。
 *   mapping 在静态包围盒重适配前保持稳定，不在每帧/每 move 重建。
 *
 * 双通道硬边界（§3.1）：小地图只读 controller（live 在帧任务/事件里命令式读，committed
 * 仅用于重适配判定/展示），不写 store/commands/document；相机位姿不落库；帧调度器只是
 * 共享时钟，不传状态。
 */

const VIEWPORT_FRAME_LINE = 1.5

interface MinimapColors {
  strokeNode: string
  strokeActive: string
  fillSelection: string
  strokeSelection: string
}

/** 帧外读一次 CSS 变量；按主题签名缓存（帧内不读布局/计算样式）。 */
function readColors(): MinimapColors {
  const styles = getComputedStyle(document.documentElement)
  return {
    strokeNode: styles.getPropertyValue('--canvas-panel-stroke').trim(),
    strokeActive: styles.getPropertyValue('--canvas-node-active-stroke').trim(),
    fillSelection: styles.getPropertyValue('--canvas-selection-fill').trim(),
    strokeSelection: styles.getPropertyValue('--canvas-selection-stroke').trim(),
  }
}

export function CanvasMiniMap(props: {
  nodes: readonly CanvasNode[]
  selection: readonly string[]
  /** 视口控制器：live 位姿由帧任务/事件命令式读；committed 仅订阅用于重适配判定。 */
  controller: ViewportController
  containerSize: Size
  /** 主题签名：canvas 2d 读到的 CSS 变量不会自动重绘，主题切换要显式重画一次。 */
  themeSignature: string
  onDragViewport: (dxWorld: number, dyWorld: number) => void
  onCenterAt: (world: { x: number; y: number }) => void
}) {
  const t = useT()
  const { controller, containerSize, nodes, selection, themeSignature } = props

  const committed = useSyncExternalStore(
    controller.subscribeCommitted,
    controller.getCommittedPose,
    controller.getCommittedPose,
  )

  const canvasRef = useRef<HTMLCanvasElement | null>(null)
  const frameRef = useRef<HTMLDivElement | null>(null)
  const containerRef = useRef<HTMLDivElement | null>(null)

  const mappingRef = useRef<MinimapMapping | null>(null)
  const boundsRef = useRef<WorldRect | null>(null)
  const colorsRef = useRef<MinimapColors | null>(null)
  const colorsSigRef = useRef('')
  const lastDrawRef = useRef<string>('')
  const dragRef = useRef<{ pointerId: number; lastWorld: { x: number; y: number } } | null>(null)

  const scheduler = useFrameScheduler()

  // 回调引用：事件处理读到最新接线（canvas-page 接线不可改）。
  const onDragViewportRef = useRef(props.onDragViewport)
  onDragViewportRef.current = props.onDragViewport
  const onCenterAtRef = useRef(props.onCenterAt)
  onCenterAtRef.current = props.onCenterAt

  // 容器尺寸放 ref：帧任务不随 prop 重建。
  const containerSizeRef = useRef(containerSize)
  containerSizeRef.current = containerSize

  // 帧任务：live 位姿 → 视口框 DOM 样式；不读 committed、不读布局、不重建 mapping。
  useEffect(() => {
    const applyFrame = () => {
      const mapping = mappingRef.current
      const frame = frameRef.current
      if (!mapping || !frame) return
      const vpRect = viewportWorldRect(controller.getPose(), containerSizeRef.current)
      if (!vpRect) {
        frame.style.display = 'none'
        return
      }
      frame.style.display = ''
      const a = mapping.toMap(vpRect.x, vpRect.y)
      const b = mapping.toMap(vpRect.x + vpRect.width, vpRect.y + vpRect.height)
      frame.style.left = `${a.x}px`
      frame.style.top = `${a.y}px`
      frame.style.width = `${Math.max(0, b.x - a.x)}px`
      frame.style.height = `${Math.max(0, b.y - a.y)}px`
    }
    const unregister = scheduler.register('minimap-viewport-frame', applyFrame)
    applyFrame()
    scheduler.invalidate()
    return unregister
  }, [controller, scheduler])

  // 静态底图重画：仅在节点/选中/主题/包围盒适配变化时执行；平移缩放不触发。
  useEffect(() => {
    const nodeBounds = boundsOfNodes(nodes)
    const vpRect = viewportWorldRect(committed, containerSizeRef.current)

    let bounds = boundsRef.current
    const inside = bounds !== null && vpRect !== null && isViewportInside(bounds, vpRect)
    if (!bounds || !inside) {
      bounds = minimapBounds(nodeBounds, vpRect)
      boundsRef.current = bounds
      mappingRef.current = minimapMapping(bounds, MINIMAP_WIDTH, MINIMAP_HEIGHT)
    }

    // 主题签名变化 → 重读 CSS 变量并缓存（帧外读取）。
    if (colorsSigRef.current !== themeSignature) {
      colorsRef.current = readColors()
      colorsSigRef.current = themeSignature
    }
    const colors = colorsRef.current

    const sig = [
      nodes,
      selection,
      themeSignature,
      bounds.x,
      bounds.y,
      bounds.width,
      bounds.height,
    ].join('|')
    if (sig === lastDrawRef.current) return
    lastDrawRef.current = sig

    const start = performance.now()
    const canvas = canvasRef.current
    const mapping = mappingRef.current
    if (!canvas || !mapping || !colors) return

    const dpr = window.devicePixelRatio || 1
    if (canvas.width !== MINIMAP_WIDTH * dpr || canvas.height !== MINIMAP_HEIGHT * dpr) {
      canvas.width = MINIMAP_WIDTH * dpr
      canvas.height = MINIMAP_HEIGHT * dpr
    }
    const ctx = canvas.getContext('2d')
    if (!ctx) return
    ctx.setTransform(dpr, 0, 0, dpr, 0, 0)
    ctx.clearRect(0, 0, MINIMAP_WIDTH, MINIMAP_HEIGHT)

    const selected = new Set(selection)
    for (const node of nodes) {
      const rect = nodeRect(node)
      const a = mapping.toMap(rect.x, rect.y)
      const b = mapping.toMap(rect.x + rect.width, rect.y + rect.height)
      ctx.strokeStyle = selected.has(node.id) ? colors.strokeActive : colors.strokeNode
      ctx.lineWidth = 1
      ctx.strokeRect(a.x, a.y, b.x - a.x, b.y - a.y)
    }

    // 视口框颜色/背景随主题缓存；位置由帧任务写。
    const frame = frameRef.current
    if (frame) {
      frame.style.border = `${VIEWPORT_FRAME_LINE}px solid ${colors.strokeSelection}`
      frame.style.background = colors.fillSelection
    }

    activePerfMetrics().recordMinimap(performance.now() - start)
  }, [nodes, selection, committed, themeSignature, containerSize])

  const localPoint = (event: ReactPointerEvent<HTMLElement>) => {
    const rect = containerRef.current?.getBoundingClientRect()
    if (!rect) return null
    return { mx: event.clientX - rect.left, my: event.clientY - rect.top }
  }

  const hitViewport = (world: { x: number; y: number }) => {
    const vpRect = viewportWorldRect(controller.getPose(), containerSizeRef.current)
    if (!vpRect) return false
    return (
      world.x >= vpRect.x &&
      world.x <= vpRect.x + vpRect.width &&
      world.y >= vpRect.y &&
      world.y <= vpRect.y + vpRect.height
    )
  }

  const onPointerDown = (event: ReactPointerEvent<HTMLElement>) => {
    const point = localPoint(event)
    const mapping = mappingRef.current
    if (!point || !mapping) return
    const world = mapping.toWorld(point.mx, point.my)
    if (hitViewport(world)) {
      event.currentTarget.setPointerCapture(event.pointerId)
      controller.beginGesture('minimap')
      dragRef.current = { pointerId: event.pointerId, lastWorld: world }
    } else {
      onCenterAtRef.current(world)
    }
  }

  const onPointerMove = (event: ReactPointerEvent<HTMLElement>) => {
    const drag = dragRef.current
    if (!drag || drag.pointerId !== event.pointerId) return
    const point = localPoint(event)
    const mapping = mappingRef.current
    if (!point || !mapping) return
    const world = mapping.toWorld(point.mx, point.my)
    onDragViewportRef.current(world.x - drag.lastWorld.x, world.y - drag.lastWorld.y)
    drag.lastWorld = world
  }

  const endDrag = (event: ReactPointerEvent<HTMLElement>) => {
    const drag = dragRef.current
    if (!drag || drag.pointerId !== event.pointerId) return
    dragRef.current = null
    controller.endGesture()
    const target = event.currentTarget
    if (typeof target.hasPointerCapture === 'function' && target.hasPointerCapture(event.pointerId)) {
      target.releasePointerCapture(event.pointerId)
    }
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
        <div
          ref={frameRef}
          data-canvas-minimap-frame
          className="absolute"
        />
      </div>
    </Tooltip>
  )
}
