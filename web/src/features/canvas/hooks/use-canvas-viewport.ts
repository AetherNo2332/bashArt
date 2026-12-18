import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import type { RefObject } from 'react'
import type { Size, WorldRect } from '../model/geometry'
import {
  centeredViewport,
  clampScale,
  fitToBounds,
  stepScale,
  zoomAtPoint,
  zoomFactorFromWheel,
  FIT_MAX_SCALE,
  FIT_SELECTION_MAX_SCALE,
} from '../model/viewport'
import type { ViewportState } from '../model/viewport'
import { createViewportController } from '../model/viewport-controller'
import type { ViewportController } from '../model/viewport-controller'
import { useFrameScheduler } from './use-frame-scheduler'

/**
 * 视口控制器：平移 / 缩放 / 适配（视口/交互通道，设计 §3.1 / §4.3）。
 *
 * 规则来源：`docs/build/recon/old-canvas-frontend-recon-2026-12-14.md` §4.1/§4.2
 * - 滚轮一律缩放（不是只有 ctrl），ctrl/meta 按 pinch 档位取增量；
 * - 锚点 = 指针位置（`zoomAtPoint`），按钮缩放锚点 = 容器中心；
 * - 平移 = 中键，或空格按住时左键；输入框内按空格不算；
 * - 手势期只写 controller 的 live 位姿并 `onDirty → scheduler.invalidate()`，帧内由
 *   `use-viewport-surface` 写 DOM；本 hook **不订阅 committed pose**（不把视口位姿引回页面
 *   React 树），需要提交位姿的叶子组件用 `useViewportCommitted(controller, selector)` 按需订阅；
 * - 滚轮手势：首个 wheel `beginGesture('wheel')`，尾随 120ms 静置 `endGesture()`；
 *   监听以原生 `addEventListener('wheel', handler, { passive: false })` 绑在视口容器上
 *   （React 17+ 根委托对 wheel 是 passive，合成事件里 `preventDefault()` 无效并告警）；
 * - `document.body.style.cursor` 只在平移期改写，卸载时恢复。
 */

export interface CanvasViewportApi {
  controller: ViewportController
  /** 容器屏幕原点（getBoundingClientRect），resize / scroll 时刷新。 */
  origin: { left: number; top: number }
  panning: boolean
  spaceHeld: boolean
  /** 容器 DOM 引用（装配层传入或 hook 内部兜底），供视口组件挂到外层 div。 */
  containerRef: RefObject<HTMLElement | null>
  zoomIn(): void
  zoomOut(): void
  /** 夹取到 [0.05, 2]，锚点 = 容器中心。 */
  setScale(scale: number): void
  /** 1:1 且世界原点居中。 */
  reset(): void
  fit(bounds: WorldRect | null): void
  fitSelection(bounds: WorldRect | null): void
  centerOn(point: { x: number; y: number }): void
  /** 屏幕增量平移（小地图拖动 / 键盘平移用）；进行中手势走 live 通道，空闲时直接提交。 */
  panBy(dx: number, dy: number): void
  /** allowBareLeft：hand 工具下无修饰左键也可平移（意图已由装配层判定）。 */
  onPointerDownPan(event: React.PointerEvent<HTMLElement>, allowBareLeft?: boolean): void
  onPointerMovePan(event: React.PointerEvent<HTMLElement>): void
  onPointerUpPan(event: React.PointerEvent<HTMLElement>): void
}

/** 滚轮手势静置提交窗口（ms）。 */
export const WHEEL_GESTURE_IDLE_MS = 120

const DEFAULT_VIEWPORT: ViewportState = { x: 0, y: 0, scale: 1 }

export interface CanvasViewportOptions {
  /** 初始位姿（装配层本机偏好注入；null/undefined 回退 {0,0,1}）。只在首帧读取一次。 */
  initial?: ViewportState | null
  /** 提交位姿回调（手势结束 / 离散操作）：供装配层写回本机偏好，不参与每帧。 */
  onCommit?: (pose: ViewportState) => void
}

/** 滚轮跳过的可编辑 / 自定义滚动目标（recon §4.1 忽略选择器，去掉 antd 弹窗部分）。 */
const WHEEL_IGNORE_SELECTOR =
  "input,textarea,select,[contenteditable]:not([contenteditable='false']),[data-canvas-no-zoom],[data-canvas-wheel-scroll]"

const EDITABLE_SELECTOR = "input,textarea,select,[contenteditable]:not([contenteditable='false'])"

interface PanState {
  pointerId: number
  startX: number
  startY: number
  originX: number
  originY: number
}

function isEditableTarget(target: EventTarget | null): boolean {
  const element = target as HTMLElement | null
  if (!element || typeof element.closest !== 'function') return false
  return element.closest(EDITABLE_SELECTOR) !== null
}

export function useCanvasViewport(
  containerRef?: RefObject<HTMLElement | null>,
  options?: CanvasViewportOptions,
): CanvasViewportApi {
  const fallbackRef = useRef<HTMLDivElement | null>(null)
  const ref = containerRef ?? fallbackRef
  const scheduler = useFrameScheduler()

  const controllerRef = useRef<ViewportController | null>(null)
  if (controllerRef.current === null) {
    controllerRef.current = createViewportController({
      initial: options?.initial ?? DEFAULT_VIEWPORT,
      onDirty: () => scheduler.invalidate(),
    })
  }
  const controller = controllerRef.current

  // 提交位姿写回外部（本机偏好）：手势结束/离散操作才触发，不参与每帧 live 通道。
  const onCommitRef = useRef(options?.onCommit)
  onCommitRef.current = options?.onCommit
  useEffect(
    () => controller.subscribeCommitted((pose) => onCommitRef.current?.(pose)),
    [controller],
  )

  const [origin, setOrigin] = useState({ left: 0, top: 0 })
  const originRef = useRef(origin)
  const [panning, setPanning] = useState(false)
  const [spaceHeld, setSpaceHeld] = useState(false)

  const sizeRef = useRef<Size>({ width: 0, height: 0 })
  const panRef = useRef<PanState | null>(null)
  const spaceRef = useRef(false)
  const wheelTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null)

  // 容器尺寸与屏幕原点：ResizeObserver + window resize/scroll 刷新（帧外测量）。
  useEffect(() => {
    const el = ref.current
    if (!el) return
    const measure = () => {
      const rect = el.getBoundingClientRect()
      sizeRef.current = { width: el.clientWidth, height: el.clientHeight }
      const next = { left: rect.left, top: rect.top }
      originRef.current = next
      setOrigin((prev) => (prev.left === next.left && prev.top === next.top ? prev : next))
    }
    measure()
    const observer =
      typeof ResizeObserver === 'undefined' ? null : new ResizeObserver(measure)
    observer?.observe(el)
    window.addEventListener('resize', measure)
    window.addEventListener('scroll', measure, true)
    return () => {
      observer?.disconnect()
      window.removeEventListener('resize', measure)
      window.removeEventListener('scroll', measure, true)
    }
  }, [ref])

  // 空格按住 / 松开：window 监听；输入框内按空格不算；blur 复位。
  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.code !== 'Space') return
      if (isEditableTarget(event.target)) return
      event.preventDefault()
      spaceRef.current = true
      setSpaceHeld(true)
    }
    const onKeyUp = (event: KeyboardEvent) => {
      if (event.code !== 'Space') return
      spaceRef.current = false
      setSpaceHeld(false)
    }
    const onBlur = () => {
      spaceRef.current = false
      setSpaceHeld(false)
    }
    window.addEventListener('keydown', onKeyDown)
    window.addEventListener('keyup', onKeyUp)
    window.addEventListener('blur', onBlur)
    return () => {
      window.removeEventListener('keydown', onKeyDown)
      window.removeEventListener('keyup', onKeyUp)
      window.removeEventListener('blur', onBlur)
    }
  }, [])

  // 卸载：清平移态、恢复 body 光标、取消滚轮静置定时器（视图订阅在各自 effect 清理）。
  useEffect(
    () => () => {
      panRef.current = null
      spaceRef.current = false
      if (wheelTimerRef.current !== null) {
        clearTimeout(wheelTimerRef.current)
        wheelTimerRef.current = null
      }
      document.body.style.cursor = ''
    },
    [],
  )

  const zoomAtCenter = useCallback(
    (nextScale: number) => {
      const current = controller.getPose()
      const size = sizeRef.current
      const localX = size.width / 2
      const localY = size.height / 2
      const worldX = (localX - current.x) / current.scale
      const worldY = (localY - current.y) / current.scale
      controller.applyCommitted({
        scale: nextScale,
        x: localX - worldX * nextScale,
        y: localY - worldY * nextScale,
      })
    },
    [controller],
  )

  const zoomIn = useCallback(() => {
    zoomAtCenter(stepScale(controller.getPose().scale, 1))
  }, [controller, zoomAtCenter])

  const zoomOut = useCallback(() => {
    zoomAtCenter(stepScale(controller.getPose().scale, -1))
  }, [controller, zoomAtCenter])

  const setScale = useCallback(
    (scale: number) => {
      zoomAtCenter(clampScale(scale))
    },
    [zoomAtCenter],
  )

  const reset = useCallback(() => {
    const size = sizeRef.current
    controller.applyCommitted(
      size.width > 0 && size.height > 0 ? centeredViewport(size) : { x: 0, y: 0, scale: 1 },
    )
  }, [controller])

  const fit = useCallback(
    (bounds: WorldRect | null) => {
      const next = fitToBounds(bounds, sizeRef.current, FIT_MAX_SCALE)
      if (next) controller.applyCommitted(next)
    },
    [controller],
  )

  const fitSelection = useCallback(
    (bounds: WorldRect | null) => {
      const next = fitToBounds(bounds, sizeRef.current, FIT_SELECTION_MAX_SCALE)
      if (next) controller.applyCommitted(next)
    },
    [controller],
  )

  const centerOn = useCallback(
    (point: { x: number; y: number }) => {
      const current = controller.getPose()
      const size = sizeRef.current
      controller.applyCommitted({
        ...current,
        x: size.width / 2 - point.x * current.scale,
        y: size.height / 2 - point.y * current.scale,
      })
    },
    [controller],
  )

  const panBy = useCallback(
    (dx: number, dy: number) => {
      if (dx === 0 && dy === 0) return
      if (controller.isInteracting()) {
        controller.panBy(dx, dy)
        return
      }
      const current = controller.getPose()
      controller.applyCommitted({ ...current, x: current.x + dx, y: current.y + dy })
    },
    [controller],
  )

  const handleWheel = useCallback(
    (event: WheelEvent) => {
      const target = event.target as Element | null
      if (target?.closest?.(WHEEL_IGNORE_SELECTOR)) return
      event.preventDefault()
      const factor = zoomFactorFromWheel(event.deltaY, event.ctrlKey || event.metaKey)
      const current = controller.getPose()
      const next = zoomAtPoint(
        current,
        originRef.current,
        { clientX: event.clientX, clientY: event.clientY },
        factor,
      )
      if (wheelTimerRef.current === null) controller.beginGesture('wheel')
      else clearTimeout(wheelTimerRef.current)
      if (next !== current) controller.setPose(next)
      wheelTimerRef.current = setTimeout(() => {
        wheelTimerRef.current = null
        controller.endGesture()
      }, WHEEL_GESTURE_IDLE_MS)
    },
    [controller],
  )

  // 滚轮缩放必须原生非 passive 监听：React 根容器对 wheel 的委托是 passive，
  // 合成事件里 preventDefault 不会生效（浏览器告警且页面/pinch 默认滚动拦不住）。
  // 只绑在视口容器自身（不挂 window/document），忽略选择器提前放行输入框与
  // data-canvas-wheel-scroll 等可滚动目标，避免劫持其原生滚动；卸载时移除。
  useEffect(() => {
    const el = ref.current
    if (!el) return
    el.addEventListener('wheel', handleWheel, { passive: false })
    return () => {
      el.removeEventListener('wheel', handleWheel)
    }
  }, [ref, handleWheel])

  const onPointerDownPan = useCallback(
    (event: React.PointerEvent<HTMLElement>, allowBareLeft = false) => {
      const isMiddle = event.button === 1
      // hand 工具下无修饰左键也平移；其余情况仅空格+左键平移（对齐老项目 intent 分流）。
      const isLeft = event.button === 0 && (spaceRef.current || allowBareLeft)
      if (!isMiddle && !isLeft) return
      event.preventDefault()
      event.currentTarget.setPointerCapture(event.pointerId)
      const current = controller.getPose()
      panRef.current = {
        pointerId: event.pointerId,
        startX: event.clientX,
        startY: event.clientY,
        originX: current.x,
        originY: current.y,
      }
      controller.beginGesture('pan')
      setPanning(true)
      document.body.style.cursor = 'grabbing'
    },
    [controller],
  )

  const onPointerMovePan = useCallback(
    (event: React.PointerEvent<HTMLElement>) => {
      const pan = panRef.current
      if (!pan || pan.pointerId !== event.pointerId) return
      const current = controller.getPose()
      controller.setPose({
        scale: current.scale,
        x: pan.originX + (event.clientX - pan.startX),
        y: pan.originY + (event.clientY - pan.startY),
      })
    },
    [controller],
  )

  const endPan = useCallback(
    (event: React.PointerEvent<HTMLElement>) => {
      const pan = panRef.current
      if (!pan || pan.pointerId !== event.pointerId) return
      panRef.current = null
      const target = event.currentTarget
      if (typeof target.hasPointerCapture === 'function' && target.hasPointerCapture(event.pointerId)) {
        target.releasePointerCapture(event.pointerId)
      }
      controller.endGesture()
      setPanning(false)
      document.body.style.cursor = ''
    },
    [controller],
  )

  return useMemo(
    () => ({
      controller,
      origin,
      panning,
      spaceHeld,
      containerRef: ref,
      zoomIn,
      zoomOut,
      setScale,
      reset,
      fit,
      fitSelection,
      centerOn,
      panBy,
      onPointerDownPan,
      onPointerMovePan,
      onPointerUpPan: endPan,
    }),
    [
      controller,
      origin,
      panning,
      spaceHeld,
      ref,
      zoomIn,
      zoomOut,
      setScale,
      reset,
      fit,
      fitSelection,
      centerOn,
      panBy,
      onPointerDownPan,
      onPointerMovePan,
      endPan,
    ],
  )
}