import { useEffect, useRef, type RefObject } from 'react'
import { GRID_BASE, gridMetrics } from '../model/viewport'
import type { GridMode, ViewportState } from '../model/viewport'
import type { ViewportController } from '../model/viewport-controller'
import type { FrameScheduler } from './use-frame-scheduler'

/**
 * 视口表面：帧内把 live 位姿写成 DOM 样式（唯一写者，设计 §4.3）。
 *
 * - 世界层：`transform = translate3d(x px, y px, 0) scale(s)`；
 * - 网格层：`backgroundSize / backgroundPosition`（`gridMetrics`）；
 * - 宿主：`--canvas-vp-scale` / `--canvas-inv-scale`（屏显尺寸不变的子件在 CSS 里消费）；
 * - 缩放百分比读数：`[data-viewport-zoom-label]` 文本（React 不在缩放提交时重渲染）。
 *
 * 帧内只写合成属性 / CSS 变量 / 文本，不读布局、不读 `getComputedStyle`。
 */

export const VIEWPORT_SURFACE_TASK = 'viewport-surface'

export const VIEWPORT_SCALE_VAR = '--canvas-vp-scale'
export const VIEWPORT_INV_SCALE_VAR = '--canvas-inv-scale'
export const VIEWPORT_ZOOM_LABEL_SELECTOR = '[data-viewport-zoom-label]'

export interface ViewportSurfaceArgs {
  controller: ViewportController
  scheduler: FrameScheduler
  hostRef: RefObject<HTMLElement | null>
  worldRef: RefObject<HTMLElement | null>
  gridRef: RefObject<HTMLElement | null>
  gridMode: GridMode
}

export interface ViewportSurfaceTargets {
  host: HTMLElement | null
  world: HTMLElement | null
  grid: HTMLElement | null
  gridMode: GridMode
  /** 缩放百分比读数元素（同一画布可能有多个，如 dock 与左下缩放条）。 */
  zoomLabels?: readonly HTMLElement[]
}

export function applyViewportSurface(pose: ViewportState, targets: ViewportSurfaceTargets): void {
  if (targets.world) {
    targets.world.style.transform = `translate3d(${pose.x}px, ${pose.y}px, 0px) scale(${pose.scale})`
  }
  if (targets.grid && targets.gridMode !== 'blank') {
    const { step, offsetX, offsetY } = gridMetrics(pose, GRID_BASE[targets.gridMode])
    targets.grid.style.backgroundSize = `${step}px ${step}px`
    targets.grid.style.backgroundPosition = `${offsetX}px ${offsetY}px`
  }
  if (targets.host) {
    targets.host.style.setProperty(VIEWPORT_SCALE_VAR, String(pose.scale))
    targets.host.style.setProperty(VIEWPORT_INV_SCALE_VAR, String(1 / pose.scale))
  }
  if (targets.zoomLabels && targets.zoomLabels.length > 0) {
    const text = `${Math.round(pose.scale * 100)}%`
    for (const label of targets.zoomLabels) {
      if (label.textContent !== text) label.textContent = text
    }
  }
}

export function useViewportSurface(args: ViewportSurfaceArgs): void {
  const argsRef = useRef(args)
  argsRef.current = args
  const zoomLabelsRef = useRef<HTMLElement[]>([])

  useEffect(() => {
    const apply = () => {
      const { controller, hostRef, worldRef, gridRef, gridMode } = argsRef.current
      const host = hostRef.current
      if (host) {
        const cached = zoomLabelsRef.current
        if (cached.length === 0 || cached.some((el) => !el.isConnected)) {
          // 缩放读数（dock / 左下缩放条）与视口容器是兄弟节点：在画布根内查找，
          // 找不到根时退回 host 自身（单测里可只挂视口 + 读数）。
          const scope = host.closest('[data-canvas-root]') ?? host
          zoomLabelsRef.current = Array.from(
            scope.querySelectorAll<HTMLElement>(VIEWPORT_ZOOM_LABEL_SELECTOR),
          )
        }
      }
      applyViewportSurface(controller.getPose(), {
        host,
        world: worldRef.current,
        grid: gridRef.current,
        gridMode,
        zoomLabels: zoomLabelsRef.current,
      })
    }
    const unregister = argsRef.current.scheduler.register(VIEWPORT_SURFACE_TASK, apply)
    apply()
    argsRef.current.scheduler.invalidate()
    return unregister
  }, [])

  // 网格模式切换：React 只换背景图/透明度，尺寸与偏移由 surface 按新模式重算。
  useEffect(() => {
    argsRef.current.scheduler.invalidate()
  }, [args.gridMode])
}