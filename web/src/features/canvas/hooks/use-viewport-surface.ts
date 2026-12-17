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
 * - 宿主：`--vp-scale` / `--vp-inv-scale`（屏显尺寸不变的子件在 CSS 里消费）。
 *
 * 帧内只写合成属性 / CSS 变量，不读布局、不读 `getComputedStyle`。
 * `--canvas-*` 前缀是设计 token 保留名（守卫 G15 要求 styles.css 声明），
 * 这两个运行期变量待集成者在 styles.css 声明后改名。
 */

export const VIEWPORT_SURFACE_TASK = 'viewport-surface'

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
    targets.host.style.setProperty('--vp-scale', String(pose.scale))
    targets.host.style.setProperty('--vp-inv-scale', String(1 / pose.scale))
  }
}

export function useViewportSurface(args: ViewportSurfaceArgs): void {
  const argsRef = useRef(args)
  argsRef.current = args

  useEffect(() => {
    const apply = () => {
      const { controller, hostRef, worldRef, gridRef, gridMode } = argsRef.current
      applyViewportSurface(controller.getPose(), {
        host: hostRef.current,
        world: worldRef.current,
        grid: gridRef.current,
        gridMode,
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