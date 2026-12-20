/**
 * 主题的 DOM 落点与系统偏好订阅（唯一落点）。
 *
 * 纪律：落点是 `<html>` 上的 `dark` class + `color-scheme`，不引入 `data-theme`；
 * 非 React 读取器（首屏脚本、画布层）只读 `documentElement.classList`，不另建 store。
 * 这里不持有状态、不碰 storage——`ThemeMode` 的读写归 `theme-storage.ts`。
 */
import type { ThemeMode } from './theme-storage'

export const THEME_DARK_CLASS = 'dark'

export type ResolvedTheme = 'light' | 'dark'

/** 系统是否偏好深色。无 matchMedia 的环境（测试、老浏览器）按浅色处理。 */
export function prefersDarkNow(): boolean {
  if (typeof window === 'undefined' || typeof window.matchMedia !== 'function') return false
  try {
    return window.matchMedia('(prefers-color-scheme: dark)').matches
  } catch {
    return false
  }
}

export function resolveTheme(mode: ThemeMode, prefersDark: boolean): ResolvedTheme {
  if (mode === 'system') return prefersDark ? 'dark' : 'light'
  return mode
}

/** 唯一主题落点：`<html class="dark">` + `color-scheme`。 */
export function applyResolvedTheme(resolved: ResolvedTheme, root?: HTMLElement): void {
  const target = root ?? (typeof document === 'undefined' ? null : document.documentElement)
  if (!target) return
  target.classList.toggle(THEME_DARK_CLASS, resolved === 'dark')
  target.style.colorScheme = resolved
}

/** 订阅系统配色变更；`system` 档靠它跟随，其他档不受影响。 */
export function subscribeSystemTheme(listener: () => void): () => void {
  if (typeof window === 'undefined' || typeof window.matchMedia !== 'function') return () => {}
  const query = window.matchMedia('(prefers-color-scheme: dark)')
  if (typeof query.addEventListener !== 'function') {
    // 老 Safari 只有 addListener；保持同一语义，不引入第二套监听路径。
    query.addListener(listener)
    return () => query.removeListener(listener)
  }
  query.addEventListener('change', listener)
  return () => query.removeEventListener('change', listener)
}

/**
 * Legacy animated-theme-toggler reveal, hosted by the runtime owner so no
 * component or shared primitive reads theme DOM/class state directly.
 */
export type ThemeTransitionVariant = 'circle' | 'square' | 'triangle' | 'diamond' | 'hexagon' | 'rectangle' | 'star'

export interface ThemeToggleOrigin {
  x: number
  y: number
}

export interface ThemeTransitionOptions {
  origin?: ThemeToggleOrigin
  variant?: ThemeTransitionVariant
  duration?: number
  fromCenter?: boolean
}

interface ViewTransitionHandle {
  finished: Promise<void>
  ready: Promise<void>
}

type DocumentWithViewTransition = Document & {
  startViewTransition?: (update: () => void) => ViewTransitionHandle
}

let revealLocked = false
let revealAnimation: Animation | null = null

function prefersReducedMotionNow(): boolean {
  if (typeof window === 'undefined' || typeof window.matchMedia !== 'function') return false
  try {
    return window.matchMedia('(prefers-reduced-motion: reduce)').matches
  } catch {
    return false
  }
}

function viewportSize(): { width: number; height: number } {
  if (typeof window === 'undefined') return { width: 0, height: 0 }
  return {
    width: window.visualViewport?.width ?? window.innerWidth,
    height: window.visualViewport?.height ?? window.innerHeight,
  }
}

function originPoint(origin: ThemeToggleOrigin | undefined, fromCenter: boolean): ThemeToggleOrigin {
  const viewport = viewportSize()
  if (fromCenter || !origin) return { x: viewport.width / 2, y: viewport.height / 2 }
  return origin
}

function reach(point: ThemeToggleOrigin): number {
  const viewport = viewportSize()
  return Math.hypot(Math.max(point.x, viewport.width - point.x), Math.max(point.y, viewport.height - point.y))
}

function collapsed(point: ThemeToggleOrigin, count: number): string {
  const vertex = `${point.x}px ${point.y}px`
  return `polygon(${Array.from({ length: count }, () => vertex).join(', ')})`
}

function polygonAt(point: ThemeToggleOrigin, vertices: ThemeToggleOrigin[]): string {
  return `polygon(${vertices.map((vertex) => `${vertex.x}px ${vertex.y}px`).join(', ')})`
}

function regularVertices(
  point: ThemeToggleOrigin,
  radius: number,
  count: number,
  rotation = -Math.PI / 2,
): ThemeToggleOrigin[] {
  return Array.from({ length: count }, (_, index) => {
    const angle = rotation + (index * Math.PI * 2) / count
    return {
      x: point.x + radius * Math.cos(angle),
      y: point.y + radius * Math.sin(angle),
    }
  })
}

function starVertices(point: ThemeToggleOrigin, radius: number): ThemeToggleOrigin[] {
  const inner = radius * 0.42
  return Array.from({ length: 5 }, (_, index) => {
    const outerAngle = -Math.PI / 2 + (index * Math.PI * 2) / 5
    const innerAngle = outerAngle + Math.PI / 5
    return [
      {
        x: point.x + radius * Math.cos(outerAngle),
        y: point.y + radius * Math.sin(outerAngle),
      },
      {
        x: point.x + inner * Math.cos(innerAngle),
        y: point.y + inner * Math.sin(innerAngle),
      },
    ]
  }).flat()
}

function revealFrames(
  variant: ThemeTransitionVariant,
  point: ThemeToggleOrigin,
  radius: number,
  viewport: { width: number; height: number },
): [string, string] {
  if (variant === 'circle') {
    return [`circle(0px at ${point.x}px ${point.y}px)`, `circle(${radius}px at ${point.x}px ${point.y}px)`]
  }
  if (variant === 'square' || variant === 'rectangle') {
    const halfWidth = Math.max(point.x, viewport.width - point.x)
    const halfHeight = Math.max(point.y, viewport.height - point.y)
    const side = variant === 'square' ? Math.max(halfWidth, halfHeight) * 1.05 : 0
    const spanX = variant === 'square' ? side : halfWidth
    const spanY = variant === 'square' ? side : halfHeight
    return [
      collapsed(point, 4),
      polygonAt(point, [
        { x: point.x - spanX, y: point.y - spanY },
        { x: point.x + spanX, y: point.y - spanY },
        { x: point.x + spanX, y: point.y + spanY },
        { x: point.x - spanX, y: point.y + spanY },
      ]),
    ]
  }
  if (variant === 'triangle') {
    const scale = radius * 2.2
    const dx = (Math.sqrt(3) / 2) * scale
    return [
      collapsed(point, 3),
      polygonAt(point, [
        { x: point.x, y: point.y - scale },
        { x: point.x + dx, y: point.y + scale / 2 },
        { x: point.x - dx, y: point.y + scale / 2 },
      ]),
    ]
  }
  if (variant === 'diamond') {
    return [collapsed(point, 4), polygonAt(point, regularVertices(point, radius * Math.SQRT2, 4))]
  }
  if (variant === 'hexagon') {
    return [collapsed(point, 6), polygonAt(point, regularVertices(point, radius * Math.SQRT2, 6))]
  }
  const outer = radius * Math.SQRT2 * 1.03
  return [
    polygonAt(point, starVertices(point, Math.max(2, outer * 0.025))),
    polygonAt(point, starVertices(point, outer)),
  ]
}

/**
 * Runs the legacy geometric clip-path reveal around the supplied theme apply
 * callback. Falls back to an immediate, transition-suppressed switch for
 * reduced motion, an open canvas world layer, or missing View Transitions.
 */
export function runAnimatedThemeReveal(
  _next: ResolvedTheme,
  apply: () => void,
  options: ThemeTransitionOptions = {},
): boolean {
  if (typeof document === 'undefined') {
    apply()
    return true
  }
  const root = document.documentElement
  const duration = options.duration ?? 400
  const variant = options.variant ?? 'circle'
  const immediate = () => {
    root.dataset.themeSwitching = 'true'
    try {
      apply()
    } finally {
      requestAnimationFrame(() => {
        delete root.dataset.themeSwitching
      })
    }
    return true
  }
  const startViewTransition = (document as DocumentWithViewTransition).startViewTransition
  const canvasOpen = root.querySelector('[data-canvas-world-layer]') !== null
  if (canvasOpen || prefersReducedMotionNow() || typeof startViewTransition !== 'function') {
    return immediate()
  }
  if (revealLocked) return false

  revealLocked = true
  const viewport = viewportSize()
  const point = originPoint(options.origin, options.fromCenter === true)
  const frames = revealFrames(variant, point, reach(point), viewport)
  root.dataset.magicuiThemeVt = 'active'
  root.style.setProperty('--magicui-theme-toggle-vt-duration', `${duration}ms`)
  root.style.setProperty('--magicui-theme-vt-clip-from', frames[0])
  let closed = false
  const finish = () => {
    if (closed) return
    closed = true
    revealAnimation?.cancel()
    revealAnimation = null
    revealLocked = false
    delete root.dataset.magicuiThemeVt
    root.style.removeProperty('--magicui-theme-toggle-vt-duration')
    root.style.removeProperty('--magicui-theme-vt-clip-from')
  }

  let transition: ViewTransitionHandle
  try {
    transition = startViewTransition.call(document, apply)
  } catch {
    finish()
    return immediate()
  }
  void transition.finished.then(finish, finish)
  void transition.ready
    .then(() => {
      if (closed) return
      revealAnimation = root.animate({ clipPath: frames }, {
        duration,
        easing: variant === 'star' ? 'linear' : 'ease-in-out',
        fill: 'forwards',
        pseudoElement: '::view-transition-new(root)',
      } as KeyframeAnimationOptions)
    })
    .catch(() => undefined)
  return true
}
