import { useCallback, useEffect, useRef, useState } from 'react'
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

/**
 * 视口控制器：平移 / 缩放 / 适配。
 *
 * 规则来源：`docs/build/recon/old-canvas-frontend-recon-2026-12-14.md` §4.1/§4.2
 * - 滚轮一律缩放（不是只有 ctrl），ctrl/meta 按 pinch 档位取增量；
 * - 锚点 = 指针位置（`zoomAtPoint`），按钮缩放锚点 = 容器中心；
 * - 平移 = 中键，或空格按住时左键；输入框内按空格不算；
 * - 手势期用 rAF 合帧，同一帧只提交一次视口状态；
 * - `document.body.style.cursor` 只在平移期改写，卸载时恢复。
 */

export interface CanvasViewportApi {
  viewport: ViewportState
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
  /** 屏幕增量平移（小地图拖动 / 键盘平移用）。 */
  panBy(dx: number, dy: number): void
  onWheel(event: React.WheelEvent<HTMLElement>): void
  /** allowBareLeft：hand 工具下无修饰左键也可平移（意图已由装配层判定）。 */
  onPointerDownPan(event: React.PointerEvent<HTMLElement>, allowBareLeft?: boolean): void
  onPointerMovePan(event: React.PointerEvent<HTMLElement>): void
  onPointerUpPan(event: React.PointerEvent<HTMLElement>): void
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
): CanvasViewportApi {
  const fallbackRef = useRef<HTMLDivElement | null>(null)
  const ref = containerRef ?? fallbackRef

  const [viewport, setViewport] = useState<ViewportState>({ x: 0, y: 0, scale: 1 })
  const [origin, setOrigin] = useState({ left: 0, top: 0 })
  const [panning, setPanning] = useState(false)
  const [spaceHeld, setSpaceHeld] = useState(false)

  const viewportRef = useRef(viewport)
  viewportRef.current = viewport
  const originRef = useRef(origin)
  originRef.current = origin
  const sizeRef = useRef<Size>({ width: 0, height: 0 })

  const panRef = useRef<PanState | null>(null)
  const spaceRef = useRef(false)
  const frameRef = useRef<number | null>(null)
  const pendingRef = useRef<ViewportState | null>(null)

  /** 帧预算合帧：同帧内多次指针移动合并成一次渲染。 */
  const flush = useCallback(() => {
    frameRef.current = null
    const next = pendingRef.current
    pendingRef.current = null
    if (next) setViewport(next)
  }, [])

  const schedule = useCallback(
    (next: ViewportState) => {
      pendingRef.current = next
      if (frameRef.current === null) frameRef.current = requestAnimationFrame(flush)
    },
    [flush],
  )

  // 容器尺寸与屏幕原点：ResizeObserver + window resize/scroll 刷新。
  useEffect(() => {
    const el = ref.current
    if (!el) return
    const measure = () => {
      const rect = el.getBoundingClientRect()
      sizeRef.current = { width: el.clientWidth, height: el.clientHeight }
      setOrigin({ left: rect.left, top: rect.top })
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

  // 卸载：取消合帧、恢复 body 光标、清平移态。
  useEffect(
    () => () => {
      if (frameRef.current !== null) cancelAnimationFrame(frameRef.current)
      panRef.current = null
      document.body.style.cursor = ''
    },
    [],
  )

  const zoomAtCenter = useCallback((nextScale: number) => {
    setViewport((current) => {
      const size = sizeRef.current
      const localX = size.width / 2
      const localY = size.height / 2
      const worldX = (localX - current.x) / current.scale
      const worldY = (localY - current.y) / current.scale
      return {
        scale: nextScale,
        x: localX - worldX * nextScale,
        y: localY - worldY * nextScale,
      }
    })
  }, [])

  const zoomIn = useCallback(() => {
    const next = stepScale(viewportRef.current.scale, 1)
    zoomAtCenter(next)
  }, [zoomAtCenter])

  const zoomOut = useCallback(() => {
    const next = stepScale(viewportRef.current.scale, -1)
    zoomAtCenter(next)
  }, [zoomAtCenter])

  const setScale = useCallback(
    (scale: number) => {
      zoomAtCenter(clampScale(scale))
    },
    [zoomAtCenter],
  )

  const reset = useCallback(() => {
    const size = sizeRef.current
    setViewport(
      size.width > 0 && size.height > 0 ? centeredViewport(size) : { x: 0, y: 0, scale: 1 },
    )
  }, [])

  const fit = useCallback((bounds: WorldRect | null) => {
    const next = fitToBounds(bounds, sizeRef.current, FIT_MAX_SCALE)
    if (next) setViewport(next)
  }, [])

  const fitSelection = useCallback((bounds: WorldRect | null) => {
    const next = fitToBounds(bounds, sizeRef.current, FIT_SELECTION_MAX_SCALE)
    if (next) setViewport(next)
  }, [])

  const centerOn = useCallback((point: { x: number; y: number }) => {
    setViewport((current) => {
      const size = sizeRef.current
      return {
        ...current,
        x: size.width / 2 - point.x * current.scale,
        y: size.height / 2 - point.y * current.scale,
      }
    })
  }, [])

  const panBy = useCallback((dx: number, dy: number) => {
    setViewport((current) => ({ ...current, x: current.x + dx, y: current.y + dy }))
  }, [])

  const onWheel = useCallback((event: React.WheelEvent<HTMLElement>) => {
    const target = event.target as HTMLElement | null
    if (target?.closest?.(WHEEL_IGNORE_SELECTOR)) return
    event.preventDefault()
    const factor = zoomFactorFromWheel(event.deltaY, event.ctrlKey || event.metaKey)
    setViewport((current) =>
      zoomAtPoint(
        current,
        originRef.current,
        { clientX: event.clientX, clientY: event.clientY },
        factor,
      ),
    )
  }, [])

  const onPointerDownPan = useCallback(
    (event: React.PointerEvent<HTMLElement>, allowBareLeft = false) => {
      const isMiddle = event.button === 1
      // hand 工具下无修饰左键也平移；其余情况仅空格+左键平移（对齐老项目 intent 分流）。
      const isLeft = event.button === 0 && (spaceRef.current || allowBareLeft)
      if (!isMiddle && !isLeft) return
      event.preventDefault()
      event.currentTarget.setPointerCapture(event.pointerId)
      const current = viewportRef.current
      panRef.current = {
        pointerId: event.pointerId,
        startX: event.clientX,
        startY: event.clientY,
        originX: current.x,
        originY: current.y,
      }
      setPanning(true)
      document.body.style.cursor = 'grabbing'
    },
    [],
  )

  const onPointerMovePan = useCallback(
    (event: React.PointerEvent<HTMLElement>) => {
      const pan = panRef.current
      if (!pan || pan.pointerId !== event.pointerId) return
      const current = viewportRef.current
      schedule({
        scale: current.scale,
        x: pan.originX + (event.clientX - pan.startX),
        y: pan.originY + (event.clientY - pan.startY),
      })
    },
    [schedule],
  )

  const endPan = useCallback((event: React.PointerEvent<HTMLElement>) => {
    const pan = panRef.current
    if (!pan || pan.pointerId !== event.pointerId) return
    panRef.current = null
    if (event.currentTarget.hasPointerCapture(event.pointerId)) {
      event.currentTarget.releasePointerCapture(event.pointerId)
    }
    setPanning(false)
    document.body.style.cursor = ''
  }, [])

  return {
    viewport,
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
    onWheel,
    onPointerDownPan,
    onPointerMovePan,
    onPointerUpPan: endPan,
  }
}
