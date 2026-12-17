import { useCallback, useEffect, useRef } from 'react'
import type { PointerEvent as ReactPointerEvent } from 'react'
import { useShallow } from 'zustand/react/shallow'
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
import { selectNodeList } from '../model/selectors'
import { useCanvasStore } from '../model/store'
import { useFrameScheduler } from '../hooks/use-frame-scheduler'

/**
 * 小地图分层（设计 §6 / D3 / D8）：
 *
 * - **静态底图 canvas**（240×160×dpr）：节点缩略方块 + 选中态。仅在
 *   `nodes / selection / themeSignature` 变化，或视口走出缓存包围盒（`minimapBounds`
 *   重新适配）时重画；主题色从 `getComputedStyle` 读取后按主题签名缓存，不在每次绘制里读。
 * - **视口框 DOM 元素**：叠加在 canvas 上；帧任务用 `controller.getPose()` + 当前 mapping
 *   写 `style.left/top/width/height`。平移/缩放期间静态 canvas 零重画，React 不因 live
 *   pose 重渲染；提交位姿回调只做命令式重适配判定，**不触发组件重渲染**。
 * - **指针交互**：命中视口框 → `beginGesture('minimap')` + live 平移，`pointerup/
 *   pointercancel` → `endGesture()` 一次提交；点空白 → `onCenterAt`（离散提交）。
 *   mapping 在静态包围盒重适配前保持稳定，不在每帧 / 每 move 重建。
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

  // 回调与数据快照引用：帧任务 / 命令式提交回调读取最新值，不把组件重渲染引回来。
  const onDragViewportRef = useRef(props.onDragViewport)
  onDragViewportRef.current = props.onDragViewport
  const onCenterAtRef = useRef(props.onCenterAt)
  onCenterAtRef.current = props.onCenterAt
  const containerSizeRef = useRef(containerSize)
  containerSizeRef.current = containerSize
  const nodesRef = useRef(nodes)
  nodesRef.current = nodes
  const selectionRef = useRef(selection)
  selectionRef.current = selection
  const themeSignatureRef = useRef(themeSignature)
  themeSignatureRef.current = themeSignature

  /** 视口走出缓存包围盒时重适配 mapping（命令式，无 setState）。返回是否重建。 */
  const syncMappingForPose = useCallback((pose: { x: number; y: number; scale: number }) => {
    const nodesNow = nodesRef.current
    const vpRect = viewportWorldRect(pose, containerSizeRef.current)
    const nodeBounds = boundsOfNodes(nodesNow)
    let bounds = boundsRef.current
    const inside = bounds !== null && vpRect !== null && isViewportInside(bounds, vpRect)
    if (bounds && inside) return false
    bounds = minimapBounds(nodeBounds, vpRect)
    boundsRef.current = bounds
    mappingRef.current = minimapMapping(bounds, MINIMAP_WIDTH, MINIMAP_HEIGHT)
    return true
  }, [])

  /** 静态底图重画：按签名去重，节点 / 选中 / 主题 / 包围盒变化才真正重画。 */
  const drawBase = useCallback(() => {
    const nodesNow = nodesRef.current
    const selectionNow = selectionRef.current
    const themeNow = themeSignatureRef.current
    const bounds = boundsRef.current
    if (!bounds) return
    const mapping = mappingRef.current
    if (!mapping) return

    // 主题签名变化 → 重读 CSS 变量并缓存（帧外读取）。
    if (colorsSigRef.current !== themeNow) {
      colorsRef.current = readColors()
      colorsSigRef.current = themeNow
    }
    const colors = colorsRef.current

    const nodeSig = nodesNow
      .map((node) => {
        const rect = nodeRect(node)
        return `${node.id}:${rect.x},${rect.y},${rect.width},${rect.height}`
      })
      .join(';')
    const sig = [nodeSig, selectionNow.join(','), themeNow, bounds.x, bounds.y, bounds.width, bounds.height].join('|')
    if (sig === lastDrawRef.current) return
    lastDrawRef.current = sig

    const start = performance.now()
    const canvas = canvasRef.current
    if (!canvas || !colors) return

    const dpr = window.devicePixelRatio || 1
    if (canvas.width !== MINIMAP_WIDTH * dpr || canvas.height !== MINIMAP_HEIGHT * dpr) {
      canvas.width = MINIMAP_WIDTH * dpr
      canvas.height = MINIMAP_HEIGHT * dpr
    }
    const ctx = canvas.getContext('2d')
    if (!ctx) return
    ctx.setTransform(dpr, 0, 0, dpr, 0, 0)
    ctx.clearRect(0, 0, MINIMAP_WIDTH, MINIMAP_HEIGHT)

    const selected = new Set(selectionNow)
    for (const node of nodesNow) {
      const rect = nodeRect(node)
      const a = mapping.toMap(rect.x, rect.y)
      const b = mapping.toMap(rect.x + rect.width, rect.y + rect.height)
      ctx.strokeStyle = selected.has(node.id) ? colors.strokeActive : colors.strokeNode
      ctx.lineWidth = 1
      ctx.strokeRect(a.x, a.y, b.x - a.x, b.y - a.y)
    }

    // 视口框颜色 / 背景随主题缓存；位置由帧任务写。
    const frame = frameRef.current
    if (frame) {
      frame.style.border = `${VIEWPORT_FRAME_LINE}px solid ${colors.strokeSelection}`
      frame.style.background = colors.fillSelection
    }

    activePerfMetrics().recordMinimap(performance.now() - start)
  }, [])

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

  // 静态底图 / 映射更新：节点、选中、主题、容器尺寸变化时同步一次（内部按签名去重）。
  useEffect(() => {
    syncMappingForPose(controller.getCommittedPose())
    drawBase()
  }, [nodes, selection, themeSignature, containerSize, controller, syncMappingForPose, drawBase])

  // 提交位姿只做命令式重适配（不订阅 React state）：视口走出包围盒时重建 mapping 并重画。
  useEffect(
    () =>
      controller.subscribeCommitted((pose) => {
        if (syncMappingForPose(pose)) {
          drawBase()
          scheduler.invalidate()
        }
      }),
    [controller, syncMappingForPose, drawBase, scheduler],
  )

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

/**
 * 小地图装配壳：自己按节点粒度订阅 store，页面不因节点/选区变化重渲染。
 * 底图重画只跟 `nodes` 引用、选中集合与主题签名走；单节点内容编辑只重画小地图本身，
 * 不牵动画布内容层。
 */
export function CanvasMiniMapConnected(props: {
  controller: ViewportController
  containerSize: Size
  themeSignature: string
  onDragViewport: (dxWorld: number, dyWorld: number) => void
  onCenterAt: (world: { x: number; y: number }) => void
}) {
  const nodes = useCanvasStore(useShallow(selectNodeList))
  const selection = useCanvasStore((state) => state.selection)
  return <CanvasMiniMap nodes={nodes} selection={selection} {...props} />
}
