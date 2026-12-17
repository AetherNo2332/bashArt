import { useRef } from 'react'
import type { MouseEvent as ReactMouseEvent, ReactNode, RefObject } from 'react'
import type { PointerEvent as ReactPointerEvent } from 'react'
import { useT } from '@/i18n/react'
import { cn } from '@/shared/ui/cn'
import type { CanvasViewportApi } from '../hooks/use-canvas-viewport'
import type { MarqueeApi } from '../hooks/use-canvas-marquee'
import { useFrameScheduler } from '../hooks/use-frame-scheduler'
import { useViewportSurface } from '../hooks/use-viewport-surface'
import type { GridMode } from '../model/viewport'
import { screenToWorld } from '../model/geometry'
import { resolvePointerIntent } from '../model/pointer-intent'
import { CanvasGrid } from './canvas-grid'

/**
 * 视口外壳：网格层 + 世界层（translate3d + scale）。
 *
 * 本组件只做布局与事件转发：不渲染节点 / 连线 / 小地图 / 缩放控件，
 * 那些由页面挂在兄弟位置；手势规则在 `use-canvas-viewport`，框选在 `use-canvas-marquee`。
 *
 * 世界层 `transform`、网格 `backgroundSize/Position`、宿主 `--canvas-vp-scale/--canvas-inv-scale`
 * 与缩放百分比读数由 `useViewportSurface` 在调度器帧任务里直写 DOM：手势期本组件不重渲染。
 */
export function CanvasViewport(props: {
  viewport: CanvasViewportApi
  gridMode: GridMode
  /** select 工具=框选优先；hand 工具=无修饰左键平移。对齐老项目 canvasTool 分流。 */
  panMode: 'select' | 'hand'
  marquee: MarqueeApi
  onBackgroundContextMenu: (
    world: { x: number; y: number },
    client: { x: number; y: number },
  ) => void
  children: ReactNode
}) {
  const t = useT()
  const { viewport, marquee } = props
  const scheduler = useFrameScheduler()
  const worldRef = useRef<HTMLDivElement | null>(null)
  const gridRef = useRef<HTMLDivElement | null>(null)

  useViewportSurface({
    controller: viewport.controller,
    scheduler,
    hostRef: viewport.containerRef,
    worldRef,
    gridRef,
    gridMode: props.gridMode,
  })

  const onPointerDown = (event: ReactPointerEvent<HTMLElement>) => {
    const target = event.target as HTMLElement
    const background = target.closest('[data-node]') === null
    // 指针意图分流对齐老项目 resolveCanvasPointerIntent：select 走框选，pan 走平移，
    // 节点上的手势交给节点自己（ignore）。hand 工具=boxSelectEnabled=false。
    const intent = resolvePointerIntent({
      button: event.button,
      pointerType: event.pointerType,
      background,
      boxSelectEnabled: props.panMode === 'select',
      spacePressed: viewport.spaceHeld,
      altKey: event.altKey,
      ctrlKey: event.ctrlKey,
      metaKey: event.metaKey,
      shiftKey: event.shiftKey,
    })
    if (intent === 'select') marquee.start(event)
    else if (intent === 'pan') viewport.onPointerDownPan(event, props.panMode === 'hand')
  }

  const onContextMenu = (event: ReactMouseEvent<HTMLElement>) => {
    const target = event.target as HTMLElement
    if (target.closest('[data-node]')) return
    event.preventDefault()
    props.onBackgroundContextMenu(
      screenToWorld(viewport.controller.getPose(), viewport.origin, {
        clientX: event.clientX,
        clientY: event.clientY,
      }),
      { x: event.clientX, y: event.clientY },
    )
  }

  const cursor = viewport.panning ? 'cursor-grabbing' : viewport.spaceHeld ? 'cursor-grab' : 'cursor-default'

  return (
    <div
      ref={viewport.containerRef as RefObject<HTMLDivElement>}
      data-canvas-viewport
      role="application"
      aria-label={t('canvas.a11y.viewport')}
      className={cn(
        'relative h-full w-full select-none overflow-hidden bg-canvas touch-none',
        cursor,
      )}
      onWheel={viewport.onWheel}
      onPointerDown={onPointerDown}
      onPointerMove={viewport.onPointerMovePan}
      onPointerUp={viewport.onPointerUpPan}
      onPointerCancel={viewport.onPointerUpPan}
      onContextMenu={onContextMenu}
    >
      <CanvasGrid mode={props.gridMode} gridRef={gridRef} />

      <div
        ref={worldRef}
        data-canvas-world
        className="absolute left-0 top-0 origin-top-left will-change-transform"
      >
        {props.children}
      </div>
    </div>
  )
}